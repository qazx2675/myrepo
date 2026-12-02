//go:build linux

package main

import (
	"bufio"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

func promptPassword(prompt string, reader *bufio.Reader) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	fd := os.Stdin.Fd()
	var old syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&old)))
	if errno == 0 {
		t := old
		t.Lflag &^= syscall.ECHO
		t.Lflag |= syscall.ICANON | syscall.ISIG
		_, _, setErr := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TCSETS), uintptr(unsafe.Pointer(&t)))
		if setErr == 0 {
			var restoreOnce sync.Once
			restore := func() {
				restoreOnce.Do(func() {
					_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TCSETS), uintptr(unsafe.Pointer(&old)))
					fmt.Fprintln(os.Stderr)
				})
			}
			defer restore()

			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
			done := make(chan struct{})
			defer func() {
				signal.Stop(sigCh)
				close(done)
			}()
			go func() {
				select {
				case <-sigCh:
					restore()
					os.Exit(130)
				case <-done:
				}
			}()
		}
	}
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
