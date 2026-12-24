//go:build acctonly

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func day(y int, m time.Month, d, h, mi int) time.Time {
	return time.Date(y, m, d, h, mi, 0, 0, time.Local)
}

func inputs(ts []Target) []string {
	var o []string
	for _, t := range ts {
		o = append(o, t.Input)
	}
	return o
}

func TestDueNewAndExpired(t *testing.T) {
	today := day(2026, 12, 18, 0, 0)
	ts := []Target{{Input: "new1"}, {Input: "old"}, {Input: "older"}, {Input: "fresh"}, {Input: "new2"}}
	m := map[string]*acctState{
		"old":   {Host: "old", Checked: "2026-11-18"},
		"older": {Host: "older", Checked: "2026-10-01"},
		"fresh": {Host: "fresh", Checked: "2026-11-19"},
	}
	got := inputs(dueTargets(ts, m, today, 30))
	want := []string{"new1", "new2", "older", "old"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestDueCalendarNotTimestamp(t *testing.T) {
	m := map[string]*acctState{"h": {Host: "h", Checked: "2026-11-18"}}
	ts := []Target{{Input: "h"}}
	// 11-18 23:59 확인 → 12-18 00:00 에 예정 (달력 날짜 30일 차이)
	if n := len(dueTargets(ts, m, day(2026, 12, 18, 0, 0), 30)); n != 1 {
		t.Fatalf("due=%d want 1", n)
	}
	if n := len(dueTargets(ts, m, day(2026, 12, 17, 23, 59), 30)); n != 0 {
		t.Fatalf("due=%d want 0", n)
	}
	// cycleDays<=0 → 30
	if n := len(dueTargets(ts, m, day(2026, 12, 18, 0, 0), 0)); n != 1 {
		t.Fatalf("default cycle due=%d want 1", n)
	}
}

func TestDueDedupInputs(t *testing.T) {
	ts := []Target{{Input: " Host1 "}, {Input: "host1"}, {Input: "HOST1"}, {Input: "host2"}}
	got := dueTargets(ts, map[string]*acctState{}, day(2026, 12, 18, 0, 0), 30)
	if len(got) != 2 || got[0].Input != " Host1 " || got[1].Input != "host2" {
		t.Fatalf("got %v", inputs(got))
	}
}

func TestStateSavePartialAtomic(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	p := filepath.Join(dir, "account_check.tsv")
	m := map[string]*acctState{"a": {Host: "a", Checked: "2026-12-01", Result: "OK"}}
	if err := saveAcctState(p, m); err != nil {
		t.Fatal(err)
	}
	// 저장 도중 죽어 tmp 만 남은 상황
	if err := os.WriteFile(p+".tmp", []byte("# biostool account state v1\nb\t2026"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "account_check.tsv.12345.tmp"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadAcctState(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["a"] == nil || got["a"].Checked != "2026-12-01" {
		t.Fatalf("got %+v", got)
	}
	// 다시 저장해도 성공하고 tmp 가 남지 않음
	m["c"] = &acctState{Host: "c", Checked: "2026-12-02", Result: "OK"}
	if err := saveAcctState(p, m); err != nil {
		t.Fatal(err)
	}
	got, _ = loadAcctState(p)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("perm %v %v", st, err)
	}
}

func TestStateKeepsRemovedHosts(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s", "x.tsv")
	m := map[string]*acctState{
		"gone": {Host: "gone", Checked: "2026-10-01", Result: "OK", FixFails: 2, Muted: true},
		"here": {Host: "here"},
	}
	if err := saveAcctState(p, m); err != nil {
		t.Fatal(err)
	}
	got, err := loadAcctState(p)
	if err != nil {
		t.Fatal(err)
	}
	// 리스트에 gone 이 없어도 due 계산 뒤 저장해도 행 유지
	_ = dueTargets([]Target{{Input: "here"}}, got, day(2026, 12, 18, 0, 0), 30)
	if err := saveAcctState(p, got); err != nil {
		t.Fatal(err)
	}
	got, _ = loadAcctState(p)
	g := got["gone"]
	if g == nil || g.Checked != "2026-10-01" || g.FixFails != 2 || !g.Muted || g.Result != "OK" {
		t.Fatalf("gone=%+v", g)
	}
	if got["here"] == nil {
		t.Fatalf("here lost")
	}
}

func TestStateUnreachableKeepsDate(t *testing.T) {
	today := day(2026, 12, 18, 3, 0)
	m := map[string]*acctState{"h": {Host: "h", Checked: "2026-12-01", Result: "OK"}}
	recordAcctResult(m, "h", "통신불가", today)
	if m["h"].Checked != "2026-12-01" || m["h"].Result != "통신불가" {
		t.Fatalf("%+v", m["h"])
	}
	// 새 호스트: 통신불가면 Checked 빈 채 → 내일도 예정
	recordAcctResult(m, "new", "통신불가", today)
	if m["new"] == nil || m["new"].Checked != "" || m["new"].Result != "통신불가" {
		t.Fatalf("%+v", m["new"])
	}
	if n := len(dueTargets([]Target{{Input: "new"}}, m, today.AddDate(0, 0, 1), 30)); n != 1 {
		t.Fatalf("due=%d", n)
	}
	// 로그인실패는 날짜를 넣는다
	recordAcctResult(m, "lf", "로그인실패", today)
	if m["lf"].Checked != "2026-12-18" {
		t.Fatalf("%+v", m["lf"])
	}
}

func TestRecordOKClearsMute(t *testing.T) {
	today := day(2026, 12, 18, 3, 0)
	m := map[string]*acctState{"h": {Host: "h", Checked: "2026-11-01", Result: "user2없음", FixFails: 2, Muted: true}}
	recordAcctResult(m, " H ", "user2없음", today)
	if !m["h"].Muted || m["h"].FixFails != 2 || m["h"].Checked != "2026-12-18" {
		t.Fatalf("%+v", m["h"])
	}
	recordAcctResult(m, "h", "OK", today)
	if m["h"].Muted || m["h"].FixFails != 0 || m["h"].Result != "OK" || m["h"].Checked != "2026-12-18" {
		t.Fatalf("%+v", m["h"])
	}
}

func TestLoadSkipsMalformed(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.tsv")
	body := "# biostool account state v1\n" +
		"good\t2026-12-01\tOK\t1\ttrue\n" +
		"\n" +
		"short\tline\n" +
		"badnum\t2026-12-01\tOK\tx\tfalse\n" +
		"\t2026-12-01\tOK\t0\tfalse\n" +
		"Good2\t\t통신불가\t0\tfalse\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := loadAcctState(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m["good"] == nil || !m["good"].Muted || m["good"].FixFails != 1 || m["good2"] == nil {
		t.Fatalf("%+v", m)
	}
	if m2, err := loadAcctState(filepath.Join(t.TempDir(), "none")); err != nil || len(m2) != 0 {
		t.Fatalf("missing: %v %v", m2, err)
	}
}
