package main

import (
	"os"
	"path/filepath"
	"testing"
)

// bash -c 러너로 로컬 fixture를 원격 호스트처럼 다뤄 전체 로그 파이프라인을 검증한다.
func TestCheckHostLogs(t *testing.T) {
	dir := t.TempDir()
	msg := filepath.Join(dir, "messages")
	content := `Dec 11 10:00:01 host kernel: usb 1-1: new high-speed USB device
Dec 11 10:01:00 host kernel: mce: [Hardware Error]: Machine check events logged
Dec 11 10:02:00 host kernel: EXT4-fs error (device sda1): ext4_find_entry: reading directory
Dec 11 10:03:00 host kernel: Linux version 4.18.0-513.el8.x86_64
Dec 11 10:03:05 host kernel: Out of memory: Killed process 1234 (java), oom-killer invoked
Dec 11 10:03:10 host kernel: ata1.00: error: { UNC } during READ FPDMA QUEUED
Dec 11 10:04:00 host systemd[1]: Startup finished in 3.210s.
Dec 11 10:05:00 host sshd[999]: Accepted password for root
`
	if err := os.WriteFile(msg, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := defaultConfig()
	cfg.Runner = []string{"bash", "-c", "{cmd}"}
	cfg.MessagesPath = msg
	cfg.TimeoutSec = 30
	if err := cfg.compile(); err != nil {
		t.Fatal(err)
	}

	opt := Options{RebootDepth: 3, NoSar: true, Date: "2026-12-11"}
	if err := opt.resolveDates(); err != nil {
		t.Fatal(err)
	}

	r := checkHost(cfg, opt, "localhost")
	if r.Err != nil {
		t.Fatalf("checkHost err: %v", r.Err)
	}

	// mce, EXT4-fs, Out of memory/oom-killer, ata1 => 최소 4건
	if len(r.ProblemsMessages) < 4 {
		t.Errorf("ProblemsMessages=%d, want >=4; got %+v", len(r.ProblemsMessages), r.ProblemsMessages)
	}
	if !hasGroup(r.ProblemsMessages, "hardware") {
		t.Error("hardware 그룹 미검출")
	}
	if !hasGroup(r.ProblemsMessages, "filesystem") {
		t.Error("filesystem 그룹 미검출")
	}
	if !hasGroup(r.ProblemsMessages, "critical_os") {
		t.Error("critical_os 그룹 미검출")
	}

	// 부팅 마커 2개(Linux version, Startup finished), 기본은 최근 1회
	if len(r.Reboots) != 1 {
		t.Fatalf("Reboots=%d, want 1 (최근 1회)", len(r.Reboots))
	}
	// 최근 부팅(systemd Startup finished) 전후 3줄에 oom/ata 이상이 잡혀야 함
	var probCount int
	for _, c := range r.Reboots[0].Context {
		if c.Problem {
			probCount++
		}
	}
	if probCount == 0 {
		t.Error("재부팅 전후 이상 패턴 미검출")
	}

	// 날짜 검사: Dec 11 로그 존재 + 이상
	if r.Date == nil || !r.Date.Present {
		t.Error("날짜 로그 존재 미검출")
	}
	if r.Date != nil && len(r.Date.Problems) < 4 {
		t.Errorf("날짜 이상=%d, want >=4", len(r.Date.Problems))
	}
}

func TestAllReboots(t *testing.T) {
	dir := t.TempDir()
	msg := filepath.Join(dir, "messages")
	content := `Dec 01 09:00:00 host kernel: Linux version 4.18.0
Dec 05 09:00:00 host kernel: normal line
Dec 10 09:00:00 host kernel: Linux version 4.18.0
`
	os.WriteFile(msg, []byte(content), 0644)
	cfg := defaultConfig()
	cfg.Runner = []string{"bash", "-c", "{cmd}"}
	cfg.MessagesPath = msg
	cfg.TimeoutSec = 30
	cfg.compile()
	opt := Options{RebootDepth: 1, NoSar: true, AllReboots: true}
	opt.resolveDates()
	r := checkHost(cfg, opt, "localhost")
	if len(r.Reboots) != 2 {
		t.Fatalf("Reboots=%d, want 2 (전체)", len(r.Reboots))
	}
}
