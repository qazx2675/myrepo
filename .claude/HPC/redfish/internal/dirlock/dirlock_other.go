//go:build !linux

// Package dirlock 은 결과 폴더가 쓰이는 중인지 표시합니다 (리눅스에서만).
package dirlock

// Hold 는 아무것도 하지 않습니다.
func Hold(string) {}

// Take 는 늘 실패합니다 (정리를 하지 않음).
func Take(string) (func(), bool) { return nil, false }
