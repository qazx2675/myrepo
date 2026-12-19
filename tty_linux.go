//go:build linux

// tty_linux.go - raw terminal, window size, input wait and process groups (standard library only).
// makeRaw and ttySize are based on toolhub tty_linux.go.
package main

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
	"unsafe"
)

const tcSetsFlush = 0x5404 // TCSETSF: set the mode and discard unread input

func notifyResize(c chan<- os.Signal) { signal.Notify(c, syscall.SIGWINCH) }

// ignoreSuspend keeps an external SIGTSTP from stopping the TUI. The returned function undoes it.
func ignoreSuspend() func() {
	signal.Ignore(syscall.SIGTSTP)
	return func() { signal.Reset(syscall.SIGTSTP) }
}

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

// makeRaw puts the terminal in raw mode and returns the function that restores the old mode.
// The restore also discards unread input: late mouse reports must not reach the shell or a y/N prompt.
func makeRaw(f *os.File) (func(), error) {
	fd := f.Fd()
	var old syscall.Termios
	if err := ioctl(fd, syscall.TCGETS, unsafe.Pointer(&old)); err != nil {
		return nil, err
	}
	t := old
	t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
		syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	t.Oflag &^= syscall.OPOST
	t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	t.Cflag &^= syscall.CSIZE | syscall.PARENB
	t.Cflag |= syscall.CS8
	t.Cc[syscall.VMIN] = 1
	t.Cc[syscall.VTIME] = 0
	if err := ioctl(fd, syscall.TCSETS, unsafe.Pointer(&t)); err != nil {
		return nil, err
	}
	return func() { _ = ioctl(fd, tcSetsFlush, unsafe.Pointer(&old)) }, nil
}

// ttySize returns the terminal columns and rows (80x24 on failure).
func ttySize(f *os.File) (int, int) {
	var ws struct{ Row, Col, X, Y uint16 }
	if err := ioctl(f.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil || ws.Row == 0 || ws.Col == 0 {
		return 80, 24
	}
	return int(ws.Col), int(ws.Row)
}

// waitInput waits until fd can be read, wake is closed or written, or the time is over (wait < 0: no limit).
func waitInput(fd, wake uintptr, wait time.Duration) waitResult {
	type pollFd struct {
		fd      int32
		events  int16
		revents int16
	}
	const pollIn = 1
	for {
		fds := [2]pollFd{{fd: int32(fd), events: pollIn}, {fd: int32(wake), events: pollIn}}
		var ts *syscall.Timespec
		if wait >= 0 {
			v := syscall.NsecToTimespec(int64(wait))
			ts = &v
		}
		n, _, e := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&fds[0])), 2,
			uintptr(unsafe.Pointer(ts)), 0, 0, 0)
		switch {
		case e == syscall.EINTR:
			continue
		case e != 0 || fds[1].revents != 0:
			return waitStop
		case n == 0:
			return waitTimeout
		}
		return waitReady
	}
}

// setGroup makes cmd the leader of a new process group without a terminal. So it cannot read the keys of
// cmdpick or write on its screen through /dev/tty. Call it before Start.
func setGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// killGroup kills the process group of a command that setGroup prepared. Call it before Wait.
func killGroup(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
