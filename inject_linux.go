//go:build linux

package main

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// stuff pushes text into the terminal input queue, byte by byte (TIOCSTI). Echo is off while it pushes,
// so the letters are not printed twice: the shell draws them itself when it reads them.
func stuff(tty *os.File, text string) error {
	fd := tty.Fd()
	var old syscall.Termios
	if err := ioctl(fd, syscall.TCGETS, unsafe.Pointer(&old)); err == nil {
		t := old
		t.Lflag &^= syscall.ECHO | syscall.ECHOCTL
		if ioctl(fd, syscall.TCSETS, unsafe.Pointer(&t)) == nil {
			defer ioctl(fd, syscall.TCSETS, unsafe.Pointer(&old))
		}
	}
	for i := 0; i < len(text); i++ {
		b := text[i]
		if err := ioctl(fd, syscall.TIOCSTI, unsafe.Pointer(&b)); err != nil {
			if i == 0 {
				return errors.New("터미널이 글자 넣기(TIOCSTI)를 막았습니다")
			}
			return errors.New("입력줄에 일부만 들어갔습니다")
		}
	}
	return nil
}
