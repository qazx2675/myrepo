//go:build !linux

// tty_other.go - stub for non-linux builds (vet and build on a dev PC only): no raw tty.
package main

import (
	"errors"
	"os"
)

func makeRaw(f *os.File) (func(), error) {
	return nil, errors.New("raw tty 는 linux 에서만 지원")
}

func flushInput(f *os.File) {}

func execShell(dir string) error { return errors.New("linux 에서만 지원") }

func ttySize(f *os.File) (int, int) { return 80, 24 }

func notifyResize(c chan<- os.Signal) {}

func ignoreSuspend() func() { return func() {} }
