package main

import (
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// bash -c 러너로 로컬 fixture(일반 + .gz 로테이션 + OS설치일 + 재부팅 클러스터링)를 검증한다.
func TestCheckHostLogsRotatedAndInstallDate(t *testing.T) {
	dir := t.TempDir()
	msg := filepath.Join(dir, "messages")
	rotGz := msg + "-20261210.gz"
	instFile := filepath.Join(dir, "anaconda.log")

	if err := os.WriteFile(instFile, []byte("anaconda install log\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 로테이션(.gz) 로그에 과거 XFS 강제 셧다운 포함
	f, err := os.Create(rotGz)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	if _, err := gw.Write([]byte("Dec 10 23:50:00 host kernel: XFS (dm-1): xfs_force_shutdown(0x8) called\n")); err != nil {
		t.Fatal(err)
	}
	gw.Close()
	f.Close()

	// 현재 messages: 오탐 로그 + MCE 치명 + OOM + 1회 부팅(마커 3개가 연속 -> 1회로 묶여야 함)
	content := `Dec 11 10:00:01 host app: debug: checking BUG: trace
Dec 11 10:01:00 host kernel: mce: [Hardware Error]: Machine check events logged
Dec 11 10:02:00 host kernel: EXT4-fs error (device sda1): ext4_find_entry: reading directory
Dec 11 10:03:00 host kernel: Out of memory: Killed process 1234 (java), oom-killer invoked
Dec 11 10:03:10 host kernel: Linux version 4.18.0-553.el8_10.x86_64
Dec 11 10:03:11 host kernel: Command line: BOOT_IMAGE=/vmlinuz
Dec 11 10:03:20 host systemd[1]: Startup finished in 3.210s.
Dec 11 10:05:00 host sshd[999]: Accepted password for root
`
	if err := os.WriteFile(msg, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := defaultConfig()
	cfg.RunnerMode = "per_host"
	cfg.Runner = []string{"bash", "-c", "{cmd}"}
	cfg.MessagesPath = msg
	cfg.InstallDatePaths = []string{instFile}
	cfg.TimeoutSec = 30
	if err := cfg.compile(); err != nil {
		t.Fatal(err)
	}

	opt := Options{
		RebootDepth: 5,
		Rotated:     1,
		NoSar:       true,
		Date:        "2026-12-11",
		Concurrency: 1,
	}
	if err := opt.resolveDates(); err != nil {
		t.Fatal(err)
	}

	reports := checkAllHosts(cfg, opt, []string{"localhost"})
	if len(reports) != 1 || reports[0].Err != nil {
		t.Fatalf("checkAllHosts failed: %+v", reports)
	}
	r := reports[0]

	// OS 설치일 확인
	if r.OSInstall.Date == "" {
		t.Errorf("OSInstall.Date is empty")
	}

	// .gz 로테이션(XFS) + 현재 messages 크리티컬(MCE/EXT4/OOM) 검출 확인
	if len(r.Criticals) < 3 {
		t.Errorf("Criticals=%d, want >=3; got %+v", len(r.Criticals), r.Criticals)
	}
	if r.FilteredCount == 0 {
		t.Error("expected debug line to be counted in FilteredCount")
	}

	// 연속 3개 부팅 마커가 1회의 재부팅으로 클러스터링되어야 함
	if len(r.Reboots) != 1 {
		t.Fatalf("Reboots=%d, want 1 (clustered)", len(r.Reboots))
	}
	if r.Reboots[0].StartLine >= r.Reboots[0].EndLine {
		t.Errorf("expected clustered StartLine < EndLine, got %d~%d", r.Reboots[0].StartLine, r.Reboots[0].EndLine)
	}

	// 재부팅 직전 OOM이 컨텍스트 내 문제로 잡혀야 함
	var probCount int
	for _, c := range r.Reboots[0].Context {
		if c.Problem {
			probCount++
		}
	}
	if probCount == 0 {
		t.Error("재부팅 전후 크리티컬 패턴 미검출")
	}

	// 특정일(Dec 11) 검사
	if r.Date == nil || !r.Date.Present || len(r.Date.Criticals) == 0 {
		t.Errorf("Date check unexpected: %+v", r.Date)
	}
}

func TestAnalyzeOSInstallTamperDetection(t *testing.T) {
	baseTS := time.Date(2025, 6, 22, 10, 0, 0, 0, time.Local).Unix()
	tamperedTS := time.Date(2026, 12, 1, 15, 0, 0, 0, time.Local).Unix()

	// 1. 정상 케이스: anaconda.log와 basesystem 일치 (경고 0건)
	clean := analyzeOSInstall([]string{
		fmt.Sprintf("FILE|/var/log/anaconda/anaconda.log|%d|%d|%d", baseTS+120, baseTS+120, baseTS+120),
		fmt.Sprintf("RPM|basesystem|%d", baseTS),
	})
	if clean.Date != "2025-06-22" {
		t.Errorf("clean Date=%q, want 2025-06-22", clean.Date)
	}
	if len(clean.Warnings) != 0 {
		t.Errorf("expected 0 warnings for clean install files, got %+v", clean.Warnings)
	}

	// 2. 변조 의심 케이스: /root/anaconda-ks.cfg 날짜가 임의 수정되고 ctime도 변경됨
	tampered := analyzeOSInstall([]string{
		fmt.Sprintf("FILE|/var/log/anaconda/anaconda.log|%d|%d|%d", baseTS+60, baseTS+60, baseTS+60),
		fmt.Sprintf("FILE|/root/anaconda-ks.cfg|%d|%d|%d", tamperedTS, tamperedTS+7200, baseTS+60),
		fmt.Sprintf("RPM|basesystem|%d", baseTS),
	})
	if tampered.Date != "2025-06-22" {
		t.Errorf("tampered baseline Date=%q, want 2025-06-22", tampered.Date)
	}
	if len(tampered.Warnings) != 1 || tampered.Warnings[0].Path != "/root/anaconda-ks.cfg" {
		t.Fatalf("expected warning on /root/anaconda-ks.cfg, got %+v", tampered.Warnings)
	}
}

func TestParseGosshOutput(t *testing.T) {
	raw := `web01: ===OSINSTALL===
web01: RPM|basesystem|1784342095
db01: ===OSINSTALL===
db01: FILE|/var/log/anaconda/anaconda.log|1784342709|1784342709|1784342709
web01: ===PROBLEMS===
===LOGFILE /var/log/messages===
db01: ===PROBLEMS===
db01: ===LOGFILE /var/log/messages===
db01: 42:Dec 11 10:00:00 db01 kernel: Kernel panic - not syncing
진행: 2/3 (67%)
`
	hosts := []string{"web01", "db01", "dead01"}
	outMap, _ := parseGosshOutput(raw, hosts)

	if !strings.Contains(outMap["web01"], "===LOGFILE /var/log/messages===") {
		t.Errorf("web01 multi-line continuation mismatch: %q", outMap["web01"])
	}
	if !strings.Contains(outMap["db01"], "42:Dec 11 10:00:00 db01 kernel: Kernel panic") {
		t.Errorf("db01 output mismatch: %q", outMap["db01"])
	}
	if outMap["dead01"] != "" {
		t.Errorf("dead01 should be empty, got %q", outMap["dead01"])
	}
}

func TestAllRebootsClustered(t *testing.T) {
	markers := []bootMarker{
		{FileOrder: 1, File: "/var/log/messages", Line: 10, Text: "Linux version 4.18.0"},
		{FileOrder: 1, File: "/var/log/messages", Line: 11, Text: "Command line:"},
		{FileOrder: 1, File: "/var/log/messages", Line: 45, Text: "Startup finished"},
		{FileOrder: 1, File: "/var/log/messages", Line: 1000, Text: "Linux version 4.18.0"},
		{FileOrder: 1, File: "/var/log/messages", Line: 1030, Text: "Startup finished"},
	}
	wins := clusterReboots(markers, true)
	if len(wins) != 2 {
		t.Fatalf("clustered Reboots=%d, want 2", len(wins))
	}
	latestOnly := clusterReboots(markers, false)
	if len(latestOnly) != 1 || latestOnly[0].StartLine != 1000 {
		t.Fatalf("latest reboot unexpected: %+v", latestOnly)
	}
}
