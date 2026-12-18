//go:build !linux
// +build !linux

package main

// sampleLoad 는 리눅스가 아니면 측정하지 않습니다 (0, 0).
func sampleLoad() (cpuSec float64, rssMB float64) { return 0, 0 }

// pidAlive 는 리눅스가 아니면 확인할 방법이 없어 살아 있다고 봅니다 (잠금은 24시간이 지나야 회수).
func pidAlive(pid int) bool { return pid > 0 }
