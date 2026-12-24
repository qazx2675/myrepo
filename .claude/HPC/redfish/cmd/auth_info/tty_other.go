//go:build !linux

package main

// 리눅스가 아닌 환경(개발용 빌드)용 자리 채움. TUI 는 열리지 않는다.

import (
	"errors"
	"os"
)

func tuiMakeRaw(fd int) (func(), error) {
	return nil, errors.New("이 플랫폼에서는 TUI 를 지원하지 않습니다 (리눅스에서 실행하십시오)")
}

func tuiTermSize(fd int) (int, int) { return 80, 24 }

func tuiNotifyResize(c chan<- os.Signal) {}

func tuiQuitSignals() []os.Signal { return []os.Signal{os.Interrupt} }

func isTTY(fd int) bool { return true }

func flushInput(fd int) {}

func keepOwner(path string, fi os.FileInfo) {}
