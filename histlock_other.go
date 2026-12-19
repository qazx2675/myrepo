//go:build !(linux || darwin || freebsd)

package main

import "os"

// No lock on this system: one O_APPEND write is the only protection.
func histLock(f *os.File) error { return nil }

func histUnlock(f *os.File) {}
