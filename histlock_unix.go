//go:build linux || darwin || freebsd

package main

import (
	"os"
	"syscall"
)

// histLock takes an exclusive advisory lock on the history file.
func histLock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }

func histUnlock(f *os.File) { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
