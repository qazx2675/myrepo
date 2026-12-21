//go:build !linux

// tty_other.go - stubs so that the package compiles on other systems. cmdpick runs on linux only.
package main

import (
	"errors"
	"os"
	"os/exec"
	"time"
)

func makeRaw(f *os.File) (func(), error) {
	return nil, errors.New("리눅스에서만 사용할 수 있습니다")
}

func ttySize(f *os.File) (int, int) { return 80, 24 }

func notifyResize(c chan<- os.Signal) {}

func ignoreSuspend() func() { return func() {} }

func waitInput(fd, wake uintptr, wait time.Duration) waitResult { return waitStop }

func setGroup(cmd *exec.Cmd) {}

func killGroup(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

func stuff(tty *os.File, text string) error {
	return errors.New("리눅스에서만 사용할 수 있습니다")
}
