//go:build linux
// +build linux

package main

import (
	"os"
	"syscall"
)

// lockFile 은 path 를 만들어 독점으로 잠급니다 (다른 쪽이 잡고 있으면 기다림). 프로그램이 죽으면 커널이 풀어 줍니다.
func lockFile(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// tryLockFile 은 lockFile 과 같지만 기다리지 않습니다. 다른 쪽이 잡고 있으면 ok=false.
func tryLockFile(path string) (unlock func(), ok bool, err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			err = nil
		}
		return nil, false, err
	}
	return func() { f.Close() }, true, nil
}

// keepOwner 는 새 파일의 소유자를 원래 파일과 같게 합니다 (root 가 아니면 못 바꿀 수 있어 실패는 무시).
func keepOwner(path string, st os.FileInfo) {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		_ = os.Chown(path, int(s.Uid), int(s.Gid))
	}
}

// ownerOK 는 파일 소유자가 root 나 지금 사용자인지 봅니다.
func ownerOK(st os.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return ok && (s.Uid == 0 || int(s.Uid) == os.Geteuid())
}
