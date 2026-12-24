package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"biostool/internal/dirlock"
)

func putFile(t *testing.T, p string, n int) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, bytes.Repeat([]byte("x"), n), 0o600); err != nil {
		t.Fatal(err)
	}
}

func there(p string) bool { _, err := os.Lstat(p); return err == nil }

// 오래된 실행부터 한도 아래로 내려올 때까지만 지우고, 기록·설정·남의 폴더·쓰는 폴더는 남긴다.
func TestCleanLogs(t *testing.T) {
	d := t.TempDir()
	r := filepath.Join(d, "results")
	const k = 1 << 20
	putFile(t, filepath.Join(r, "20261101_090000", "a.tsv"), 3*k)
	putFile(t, filepath.Join(r, "20261102_090000_all", "attrs", "a.json"), 2*k) // 쓰는 중
	putFile(t, filepath.Join(r, "20261103_090000_2", "result.tsv"), 3*k)        // BIOS 를 바꾼 실행
	for f := range applyRecords {
		putFile(t, filepath.Join(r, "20261103_090000_2", f), 10)
	}
	putFile(t, filepath.Join(r, "20261103_090000_2", "recheck", "20261103_091000", "applied.txt"), 10)
	putFile(t, filepath.Join(r, "20261104_090000_trs", "trs_report.txt"), 1*k)
	putFile(t, filepath.Join(r, "20261105_090000", "b.tsv"), 3*k)
	putFile(t, filepath.Join(r, "내 폴더", "x"), 5*k)
	putFile(t, filepath.Join(r, "20261100_keep_mine", "x"), 5*k)
	putFile(t, filepath.Join(d, "real", "x"), 9*k)
	os.Symlink(filepath.Join(d, "real"), filepath.Join(r, "20261001_000000"))
	for _, f := range []string{historyName, "mgmt_account.log", "user.txt", "pass.enc", "state/account_check.tsv", "profiles/VM.tsv", "dumps/x"} {
		putFile(t, filepath.Join(d, f), k)
	}
	old := filepath.Join(d, "mgmt_account_202610.log")
	putFile(t, old, k)
	os.Chtimes(old, time.Date(2026, 10, 31, 0, 0, 0, 0, time.Local), time.Date(2026, 10, 31, 0, 0, 0, 0, time.Local))
	busy := filepath.Join(r, "20261102_090000_all")
	dirlock.Hold(busy)
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.Local)

	var out bytes.Buffer
	cleanLogs(&out, d, r, 100*k, now)
	if out.Len() != 0 || !there(old) {
		t.Fatalf("한도 아래인데 지움: %s", out.String())
	}
	// 모두 14MB (3+2+3+1+3+지난달 로그 1+이번 달 로그 1) → 8MB 아래로: 202610 로그 1, 1101 3, 1103 3
	cleanLogs(&out, d, r, 8*k, now)
	s := out.String()
	if !strings.Contains(s, "로그 정리: 14MB → 7MB (기준 8MB, 오래된 실행 3개 삭제)") || !strings.Contains(s, "BIOS 변경 기록은 남김") {
		t.Errorf("안내\n%s", s)
	}
	for _, p := range []string{old, filepath.Join(r, "20261101_090000"), filepath.Join(r, "20261103_090000_2", "result.tsv"), filepath.Join(r, "20261103_090000_2", "recheck")} {
		if there(p) {
			t.Errorf("남아 있음: %s", p)
		}
	}
	keep := []string{busy, filepath.Join(r, "20261104_090000_trs"), filepath.Join(r, "20261105_090000"), filepath.Join(r, "내 폴더", "x"),
		filepath.Join(r, "20261100_keep_mine", "x"), filepath.Join(r, "20261001_000000"), filepath.Join(d, "real", "x")}
	for f := range applyRecords {
		keep = append(keep, filepath.Join(r, "20261103_090000_2", f))
	}
	for _, f := range []string{historyName, "mgmt_account.log", "user.txt", "pass.enc", "state/account_check.tsv", "profiles/VM.tsv", "dumps/x"} {
		keep = append(keep, filepath.Join(d, f))
	}
	for _, p := range keep {
		if !there(p) {
			t.Errorf("지워짐: %s", p)
		}
	}
	// 더 지울 것이 없으면 경고만 하고, 변경 기록과 쓰는 폴더는 끝까지 남긴다
	out.Reset()
	cleanLogs(&out, d, r, 2*k, now)
	if s := out.String(); !strings.Contains(s, "경고: 결과와 로그가 3MB") || !there(busy) || !there(filepath.Join(r, "20261103_090000_2", "applied.txt")) {
		t.Errorf("%s", s)
	}
	// 막 만든 폴더와, 다른 정리가 도는 중
	putFile(t, filepath.Join(r, "20261224_085900", "a"), 9*k)
	out.Reset()
	cleanLogs(&out, d, r, 2*k, now)
	if !there(filepath.Join(r, "20261224_085900")) {
		t.Error("막 만든 폴더를 지움")
	}
	putFile(t, filepath.Join(r, "20261110_000000", "a"), k)
	rel, _ := dirlock.Take(r)
	cleanLogs(&out, d, r, 2*k, now)
	rel()
	if !there(filepath.Join(r, "20261110_000000")) {
		t.Error("다른 정리가 도는데 지움")
	}
}

// 서버 한 대에 한 줄: 이름을 알면 이름, 모르면 IP. 두 번 적은 서버는 한 줄, 접속하지 못하는 이름은 뺀다.
func TestAddHistory(t *testing.T) {
	d := t.TempDir()
	hosts := writeHosts(t, "192.0.2.11 svr001-m\n192.0.2.12 svr002-m\n192.0.2.21 svr001\n")
	ts, err := resolveTargets([]string{"192.0.2.11", "svr002", "192.0.2.33", "svr001", "nohost"}, hosts)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 23, 4, 0, 0, time.Local)
	addHistory(d, hosts, ts, now)
	addHistory(d, hosts, ts, now) // 같은 실행에서 다시 준비해도 늘지 않음
	addHistory(d, hosts, ts[:1], now.Add(time.Hour))
	b, _ := os.ReadFile(filepath.Join(d, historyName))
	if string(b) != "202612242304 svr001\n202612242304 svr002\n202612242304 192.0.2.33\n202612250004 svr001\n" {
		t.Errorf("%q", b)
	}
	if fi, _ := os.Stat(filepath.Join(d, historyName)); fi.Mode().Perm() != 0o600 {
		t.Error(fi.Mode())
	}
}
