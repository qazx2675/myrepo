//go:build linux

package main

import (
	"os"
	"os/signal"
	"syscall"
	"time"
	"unsafe"
)

// ttyForeground 는 이 프로그램이 터미널의 앞(foreground)에서 도는지 봅니다. 뒤에서 설정을 바꾸거나 읽으면 멈추기 때문입니다.
func ttyForeground(fd int) bool {
	var pg int32
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), uintptr(syscall.TIOCGPGRP), uintptr(unsafe.Pointer(&pg)))
	return e == 0 && int(pg) == syscall.Getpgrp()
}

// ttyCooked 는 터미널이 줄 단위 입력 상태인지 봅니다 (Ctrl+Z 뒤 fg 하면 셸이 되돌려 놓는다).
func ttyCooked(fd int) bool {
	var t syscall.Termios
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&t)))
	return e == 0 && t.Lflag&syscall.ICANON != 0
}

// paceListen 은 처리하는 동안 표준입력의 키를 받습니다. 받을 수 없으면(터미널이 아님, 뒤에서 도는 중) nil 입니다.
// Ctrl+C·Ctrl+Z 로 멈출 때도 터미널을 먼저 되돌립니다. 돌려주는 함수가 끝내기입니다.
func paceListen() func() {
	fd := int(os.Stdin.Fd())
	if os.Getenv("TERM") == "dumb" || !ttyIsTerminal(fd) || !ttyForeground(fd) ||
		!ttyIsTerminal(int(os.Stderr.Fd())) && !ttyIsTerminal(int(os.Stdout.Fd())) {
		return nil
	}
	restore, err := ttyMakeRaw(fd)
	if err != nil {
		return nil
	}
	quit, fin := make(chan struct{}), make(chan struct{})
	sigs := make(chan os.Signal, 4)
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGTSTP} {
		if !signal.Ignored(s) { // 무시하도록 실행된 신호는 그대로 무시한다
			signal.Notify(sigs, s)
		}
	}
	go func() {
		defer close(fin)
		raw := true
		back := func() {
			if raw && ttyForeground(fd) {
				restore()
			}
			raw = false
		}
		defer back()
		buf := make([]byte, 64)
		eof := false
		for {
			select {
			case <-quit:
				return
			case s := <-sigs:
				back()
				if s == syscall.SIGTSTP {
					syscall.Kill(os.Getpid(), syscall.SIGSTOP) // fg 로 돌아오면 이어서
					continue
				}
				signal.Reset(s)
				syscall.Kill(os.Getpid(), s.(syscall.Signal))
				time.Sleep(time.Second) // 여기서 끝난다
				continue
			default:
			}
			if eof || !ttyForeground(fd) {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			if !raw || ttyCooked(fd) {
				if _, err := ttyMakeRaw(fd); err != nil {
					eof = true
					continue
				}
				raw = true
			}
			var set syscall.FdSet
			set.Bits[fd/64] |= 1 << (uint(fd) % 64)
			tv := syscall.NsecToTimeval(int64(50 * time.Millisecond))
			if n, err := syscall.Select(fd+1, &set, nil, nil, &tv); err != nil || n == 0 {
				continue
			}
			n, err := syscall.Read(fd, buf)
			if n <= 0 {
				eof = err != syscall.EINTR && err != syscall.EAGAIN
				continue
			}
			paceBytes(buf[:n])
		}
	}()
	return func() {
		close(quit)
		<-fin
		signal.Stop(sigs)
	}
}

// paceBytes 는 읽은 글자를 처리합니다. 방향키 같은 ESC 묶음은 통째로 버립니다.
func paceBytes(b []byte) {
	if b[0] == paceEsc && len(b) > 1 {
		return
	}
	for _, c := range b {
		if c < 0x80 {
			paceKey(rune(c))
		}
	}
}
