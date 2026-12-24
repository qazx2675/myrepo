//go:build !windows

package main

import "syscall"

// openFilesNow 는 이 프로그램이 열 수 있는 파일 수입니다 (모르면 0). soft 가 hard 보다 낮게 남아 있으면 hard 까지 올립니다 (이 프로그램만).
func openFilesNow() int {
	var r syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &r) != nil {
		return 0
	}
	if r.Cur < r.Max {
		up := r
		if up.Cur = up.Max; syscall.Setrlimit(syscall.RLIMIT_NOFILE, &up) == nil {
			r = up
		}
	}
	if r.Cur > 1<<30 {
		return 1 << 30
	}
	return int(r.Cur)
}
