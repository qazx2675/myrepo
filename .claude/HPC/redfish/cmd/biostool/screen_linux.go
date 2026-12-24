//go:build linux

package main

// screen_linux.go — 가상 터미널(pty) 안에서 명령을 돌리고, 화면과 입력의 한글을 이 터미널에 맞게 바꿉니다.
// 안에서 도는 툴은 UTF-8 터미널이라고 보므로 고칠 곳이 없습니다. 표준 라이브러리 syscall 만 씁니다 (RHEL6 도 동작).

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"unsafe"

	"biostool/internal/koterm"
)

type winsize struct{ Row, Col, X, Y uint16 }

func ioctl(fd uintptr, req uintptr, p unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(p)); e != 0 {
		return e
	}
	return nil
}

func openPty() (m, s *os.File, err error) {
	if m, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0); err != nil {
		return nil, nil, err
	}
	var n, unlock int32
	if err = ioctl(m.Fd(), syscall.TIOCGPTN, unsafe.Pointer(&n)); err == nil {
		err = ioctl(m.Fd(), syscall.TIOCSPTLCK, unsafe.Pointer(&unlock))
	}
	if err == nil {
		s, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	}
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	return m, s, nil
}

// relayScreen 은 args 를 pty 에서 돌리고 종료 코드를 돌려줍니다.
func relayScreen(mode string, args []string) (int, error) {
	in, out := os.Stdin, os.Stdout
	if !ttyIsTerminal(int(in.Fd())) || !ttyIsTerminal(int(out.Fd())) {
		return 0, errors.New("screen -mode 는 터미널에서만 씁니다")
	}
	m, s, err := openPty()
	if err != nil {
		return 0, err
	}
	defer m.Close()
	size := func() {
		var ws winsize
		if ioctl(out.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)) == nil {
			ioctl(m.Fd(), syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
		}
	}
	size()
	// 안쪽 터미널은 지금 터미널의 설정(지우기 키 등)을 이어받고, 글자 폭은 UTF-8 로 센다.
	var t syscall.Termios
	if ioctl(in.Fd(), syscall.TCGETS, unsafe.Pointer(&t)) == nil {
		t.Iflag |= syscall.IUTF8
		ioctl(s.Fd(), syscall.TCSETS, unsafe.Pointer(&t))
	}
	c := exec.Command(args[0], args[1:]...)
	c.Stdin, c.Stdout, c.Stderr = s, s, s
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := c.Start(); err != nil {
		s.Close()
		return 0, err
	}
	s.Close()
	restore, err := tuiMakeRaw(int(in.Fd()))
	if err != nil {
		restore = func() {}
	}
	defer restore()
	if mode == koterm.Switch {
		io.WriteString(out, vtUTF8On)
		defer io.WriteString(out, vtUTF8Off)
	}
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGWINCH, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for x := range sig {
			if x == syscall.SIGWINCH {
				size()
				continue
			}
			syscall.Kill(-c.Process.Pid, x.(syscall.Signal)) // 안쪽 프로세스 묶음에 그대로 전한다
		}
	}()
	go func() { // 입력
		dec := &koterm.Decoder{}
		buf := make([]byte, 4096)
		for {
			n, err := in.Read(buf)
			if n > 0 {
				b := buf[:n]
				if mode == koterm.EUCKR {
					b = dec.Decode(b)
				}
				if _, err := m.Write(b); err != nil {
					return
				}
			}
			if err != nil {
				syscall.Kill(-c.Process.Pid, syscall.SIGHUP) // 창이 닫힘
				return
			}
		}
	}()
	enc := &koterm.Encoder{Mode: mode, Width: func() int { w, _ := tuiTermSize(int(out.Fd())); return w }}
	buf := make([]byte, 32*1024)
	for { // 출력: 안쪽이 모두 끝나면 EIO
		n, err := m.Read(buf)
		if n > 0 {
			b := buf[:n]
			if mode != koterm.Switch {
				b = enc.Encode(b)
			}
			if _, werr := out.Write(b); werr != nil {
				syscall.Kill(-c.Process.Pid, syscall.SIGHUP)
				break
			}
		}
		if err != nil {
			break
		}
	}
	err = c.Wait()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal()), nil
		}
		return ee.ExitCode(), nil
	}
	return 0, err
}

// startWindow 는 창을 이 터미널과 떼어 띄웁니다.
func startWindow(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}
