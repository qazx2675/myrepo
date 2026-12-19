// Package home 은 실행 파일 위치로 <GOSH_HOME> 을 찾는다 (고정 경로 없음).
package home

import (
	"os"
	"path/filepath"
)

// Detect 는 os.Executable() 과 심볼릭 링크 해석으로 GOSH_HOME 을 돌려준다.
// 실행 파일이 <HOME>/bin/gosh 이면 <HOME>, 아니면 실행 파일이 있는 폴더.
func Detect() string {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	exe, _ = filepath.Abs(exe)
	dir := filepath.Dir(exe)
	if filepath.Base(dir) == "bin" {
		return filepath.Dir(dir)
	}
	return dir
}

// HistoryPath 는 쓸 수 있는 히스토리 파일 경로를 고른다.
// <HOME>/var/history 를 먼저 쓰고, 쓸 수 없으면 ~/.gosh/history 로 폴백한다.
func HistoryPath(home string) string {
	if p := os.Getenv("GOSH_HISTORY"); p != "" {
		return p
	}
	p := filepath.Join(home, "var", "history")
	if writable(p) {
		return p
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		d := filepath.Join(h, ".gosh")
		os.MkdirAll(d, 0700)
		q := filepath.Join(d, "history")
		if writable(q) {
			return q
		}
	}
	return ""
}

func writable(p string) bool {
	os.MkdirAll(filepath.Dir(p), 0755)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		return false
	}
	f.Close()
	return true
}
