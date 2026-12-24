//go:build !linux
// +build !linux

package main

import "os"

// 리눅스가 아니면 잠그지 않고 소유자도 보지 않습니다 (개발용).
func lockFile(path string) (func(), error)          { return func() {}, nil }
func tryLockFile(path string) (func(), bool, error) { return func() {}, true, nil }
func keepOwner(path string, st os.FileInfo)         {}
func ownerOK(st os.FileInfo) bool                   { return true }
