package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// hostCommands는 점검 스크립트가 부르는 명령 가운데 결과가 실행하는 컴퓨터마다 다른 것이다.
var hostCommands = []string{"dmesg", "last", "rpm", "sar"}

// TestMain은 위 명령을 아무것도 내지 않는 가짜로 바꾼다. 그대로 두면 시험을 돌리는 컴퓨터의
// 커널 로그나 재부팅 기록이 결과에 섞여, 코드와 상관없이 실패할 수 있다.
func TestMain(m *testing.M) {
	os.Exit(runIsolated(m))
}

func runIsolated(m *testing.M) int {
	dir, err := os.MkdirTemp("", "hc-stub-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	for _, c := range hostCommands {
		if err := os.WriteFile(filepath.Join(dir, c), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return m.Run()
}

func TestHostCommandsAreStubbed(t *testing.T) {
	for _, c := range hostCommands {
		out, err := exec.Command("bash", "-c", c+" -T 2>&1").CombinedOutput()
		if err != nil || len(out) != 0 {
			t.Errorf("%s 가 이 컴퓨터의 실제 명령으로 실행됨: %v %q", c, err, out)
		}
	}
	if cfg := setupHost(t, rotationFiles()); cfg.CrashDir == "" {
		t.Error("시험 설정이 이 컴퓨터의 커널 덤프 위치를 봄")
	}
}
