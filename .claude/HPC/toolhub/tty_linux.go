//go:build linux

// tty_linux.go - raw terminal (termios ioctl TCGETS/TCSETS), window size (TIOCGWINSZ), SIGWINCH.
// Copied from pm_monitor tty_linux.go (standard library syscall only: static build, closed network).
// The pm_monitor waitReadable poll is not copied: the TUI blocks on Read while idle (plan 9 rule 5).
package main

import (
	"os"
	"os/signal"
	"syscall"
	"unsafe"
)

// notifyResize sends window size changes (SIGWINCH) to c.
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

// makeRaw puts the terminal in raw mode and returns the function that restores the old mode
// (same settings as x/term MakeRaw).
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
	return func() { _ = ioctl(fd, syscall.TCSETS, unsafe.Pointer(&old)) }, nil
}

// execShell replaces this process with the user's shell ($SHELL, else /bin/sh) in dir.
func execShell(dir string) error {
	if err := os.Chdir(dir); err != nil {
		return err
	}
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
	}
	return syscall.Exec(sh, []string{sh}, os.Environ())
}

const tcflsh = 0x540B // TCFLSH (linux; not in package syscall)

// flushInput drops input the program has not read yet (TCFLSH TCIFLUSH), e.g. a mouse release.
func flushInput(f *os.File) { _ = ioctl(f.Fd(), tcflsh, nil) } // arg 0 = TCIFLUSH

// ttySize returns the terminal columns and rows (80x24 on failure).
func ttySize(f *os.File) (int, int) {
	var ws struct{ Row, Col, X, Y uint16 }
	if err := ioctl(f.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil || ws.Row == 0 || ws.Col == 0 {
		return 80, 24
	}
	return int(ws.Col), int(ws.Row)
}
