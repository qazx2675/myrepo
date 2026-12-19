//go:build linux
// +build linux

package main

import (
	"os"
	"strconv"
	"strings"
)

// clkTck 는 /proc/self/stat 의 utime·stime 단위(USER_HZ)입니다. 리눅스 x86_64·arm64 는 100 으로 고정입니다.
const clkTck = 100

// sampleLoad 는 이 프로세스가 지금까지 쓴 CPU 초(utime+stime)와 현재 RSS(MB)를 돌려줍니다. 읽지 못하면 0.
func sampleLoad() (cpuSec float64, rssMB float64) {
	if b, err := os.ReadFile("/proc/self/stat"); err == nil {
		s := string(b)
		// 2번째 칸 (comm) 은 괄호 안에 공백이 있을 수 있어 마지막 ')' 뒤부터 센다.
		if i := strings.LastIndexByte(s, ')'); i >= 0 {
			f := strings.Fields(s[i+1:])
			// ')' 뒤 첫 칸이 3번째(state) → utime=14번째, stime=15번째 → f[11], f[12]
			if len(f) > 12 {
				ut, e1 := strconv.ParseFloat(f[11], 64)
				st, e2 := strconv.ParseFloat(f[12], 64)
				if e1 == nil && e2 == nil {
					cpuSec = (ut + st) / clkTck
				}
			}
		}
	}
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if !strings.HasPrefix(line, "VmRSS:") {
				continue
			}
			f := strings.Fields(line[len("VmRSS:"):])
			if len(f) >= 1 {
				if kb, err := strconv.ParseFloat(f[0], 64); err == nil {
					rssMB = kb / 1024
				}
			}
			break
		}
	}
	return cpuSec, rssMB
}

// pidAlive 는 프로세스 pid 가 살아 있는지 /proc/<pid> 로 봅니다 (cron 잠금 회수용).
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	// 좀비(Z: 끝났지만 부모가 아직 거두지 않음)·죽음(X)은 살아 있는 것으로 보지 않는다 — kill -9 된 cron 이
	// 좀비로 남아 있는 동안 다음 실행이 잠금을 회수하지 못하고 "이미 실행 중" 으로 건너뛰지 않게.
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	// 형식: pid (comm) state ... — comm 에 괄호·공백이 있을 수 있어 마지막 ')' 뒤를 본다
	if i := strings.LastIndexByte(string(b), ')'); i >= 0 && i+2 < len(b) {
		switch b[i+2] {
		case 'Z', 'X', 'x':
			return false
		}
	}
	return true
}
