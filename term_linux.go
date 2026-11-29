//go:build linux

package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

var origStdinReader = stdinReader

const confirmPasteWait = 200

func readConfirmTTY() (lines []string, ok bool) {
	if stdinReader != origStdinReader || stdinReader.Buffered() > 0 {
		return nil, false
	}
	fd := int(os.Stdin.Fd())
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, false
	}
	t := *old
	t.Lflag &^= unix.ICANON | unix.ECHO | unix.ISIG
	t.Iflag &^= unix.ICRNL | unix.INLCR | unix.IGNCR
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &t); err != nil {
		return nil, false
	}
	toTTY := true
	if _, err := unix.Write(fd, []byte("\x1b[?2004h")); err != nil {
		toTTY = false
	}
	echo := func(s string) {
		if s == "" {
			return
		}
		if !toTTY {
			fmt.Fprint(os.Stderr, s)
		} else if _, err := unix.Write(fd, []byte(s)); err != nil {
			toTTY = false
			fmt.Fprint(os.Stderr, s)
		}
	}
	var restoreOnce sync.Once
	restore := func() {
		restoreOnce.Do(func() {
			if toTTY {
				_, _ = unix.Write(fd, []byte("\x1b[?2004l"))
			}
			_ = unix.IoctlSetTermios(fd, unix.TCSETSF, old)
		})
	}
	defer restore()
	cancel := func(code int) {
		restore()
		fmt.Fprintln(os.Stderr, "\n작업이 취소되었습니다.")
		os.Exit(code)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	done := make(chan struct{})
	defer func() { signal.Stop(sigCh); close(done) }()
	go func() {
		select {
		case s := <-sigCh:
			code := 130
			if s == syscall.SIGTERM {
				code = 143
			} else if s == syscall.SIGHUP {
				code = 129
			}
			cancel(code)
		case <-done:
		}
	}()

	var ed confirmLineEditor
	buf := make([]byte, 4096)
	pendingBlank := false
	for {
		n, err := unix.Read(fd, buf)
		if err == unix.EINTR {
			continue
		}
		if n <= 0 || err != nil {
			return ed.finish(), true
		}
		var out strings.Builder
		for i := 0; i < n; i++ {
			e, ev := ed.feed(buf[i])
			out.WriteString(e)
			switch {
			case ev == confirmIntr:
				echo(out.String())
				cancel(130)
			case ev == confirmEOF:
				echo(out.String())
				return ed.finish(), true
			case ev == confirmBlank:
				pendingBlank = true
			case e != "":
				pendingBlank = false
			}
		}
		echo(out.String())
		if pendingBlank && !ed.inPaste && !pasteContinues(fd, confirmPasteWait) {
			return ed.finish(), true
		}
	}
}

func pasteContinues(fd, ms int) bool {
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, ms)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n <= 0 {
			return false
		}
		avail, err := unix.IoctlGetInt(fd, unix.TIOCINQ)
		return err == nil && avail > 1
	}
}

func terminalSize(fd int) (cols, rows int) {
	ws, err := unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0
	}
	return int(ws.Col), int(ws.Row)
}

func enableCbreak(fd int) (restore func(), err error) {
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	t := *old
	t.Lflag &^= unix.ICANON | unix.ECHO
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &t); err != nil {
		return nil, err
	}
	return func() { _ = unix.IoctlSetTermios(fd, unix.TCSETS, old) }, nil
}

func promptPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	fd := int(os.Stdin.Fd())
	if old, err := unix.IoctlGetTermios(fd, unix.TCGETS); err == nil {
		t := *old
		t.Lflag &^= unix.ECHO
		t.Lflag |= unix.ICANON | unix.ISIG
		if err := unix.IoctlSetTermios(fd, unix.TCSETS, &t); err == nil {
			defer func() {
				_ = unix.IoctlSetTermios(fd, unix.TCSETS, old)
				fmt.Fprintln(os.Stderr)
			}()
		}
	}
	s, err := stdinReader.ReadString('\n')
	if err != nil && s == "" {
		return "", err
	}
	return strings.TrimRight(s, "\r\n"), nil
}
