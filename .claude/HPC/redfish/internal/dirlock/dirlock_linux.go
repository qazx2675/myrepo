//go:build linux

// Package dirlock 은 결과 폴더가 "쓰이는 중"인지 폴더 자체의 flock 으로 표시합니다 (표시 파일을 만들지 않고, 프로그램이 죽으면 저절로 풀림).
package dirlock

import (
	"os"
	"sync"
	"syscall"
)

var (
	mu   sync.Mutex
	held = map[string]*os.File{} // 프로그램이 끝날 때까지 열어 둠
)

// Hold 는 dir 를 이 프로그램이 끝날 때까지 쓰는 중으로 표시합니다. 실패해도 무시합니다 (정리가 최근 폴더를 따로 지킴).
func Hold(dir string) {
	mu.Lock()
	defer mu.Unlock()
	if held[dir] != nil {
		return
	}
	f, err := os.Open(dir)
	if err != nil {
		return
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil {
		f.Close()
		return
	}
	held[dir] = f
}

// Take 는 아무도 쓰지 않는 dir 를 잠급니다. 쓰는 중이거나 잠글 수 없는 파일시스템이면 ok=false 입니다.
func Take(dir string) (release func(), ok bool) {
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, false
	}
	return func() { f.Close() }, true
}
