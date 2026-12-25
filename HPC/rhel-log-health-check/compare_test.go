package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cmpHost(name string, cs ...TagIncident) *HostReport {
	return &HostReport{Host: name, Criticals: cs}
}

func TestCompareLast(t *testing.T) {
	path := filepath.Join(t.TempDir(), lastFileName)
	opt := Options{Rotated: -1, AllReboots: true}
	day := func(d int) time.Time { return time.Date(2026, 12, d, 7, 0, 0, 0, time.UTC) }
	run := func(d int, opt Options, rs ...*HostReport) string {
		t.Helper()
		l, err := loadLastRun(path)
		if err != nil {
			t.Fatal(err)
		}
		out := CompareLast(l, rs, opt, day(d))
		if err := l.save(path); err != nil {
			t.Fatal(err)
		}
		return stripANSI(out)
	}
	want := func(out string, subs ...string) {
		t.Helper()
		for _, s := range subs {
			if !strings.Contains(out, s) {
				t.Errorf("%q 가 없음\n%s", s, out)
			}
		}
	}
	disk := TagIncident{Tag: "HW:디스크-I/O(오류)", TotalCount: 3, LastTime: "Dec 19 03:11:22"}
	ecc := TagIncident{Tag: "HW:메모리-ECC(UE)", TotalCount: 1, LastTime: "Dec 18 01:00:00"}

	out := run(20, opt, cmpHost("h1", disk, ecc), cmpHost("h2", disk))
	want(out, "새로 생김 0건", "처음 점검한 서버 2대")

	// 같은 로그가 아직 남아 있는 것은 새 장애가 아니다
	out = run(21, opt, cmpHost("h1", disk, ecc), cmpHost("h2", disk))
	want(out, "새로 생김 0건 / 다시 발생 0건 / 없어짐 0건 / 그대로 3건")

	again := disk
	again.TotalCount, again.LastTime = 4, "Dec 21 10:00:00"
	h1 := cmpHost("h1", again, TagIncident{Tag: "OS:커널패닉", TotalCount: 1, LastTime: "Dec 21 11:00:00"})
	h2 := &HostReport{Host: "h2", Err: errors.New("timeout")}
	out = run(22, opt, h1, h2)
	want(out, "새로 생김 1건 / 다시 발생 1건 / 없어짐 1건 / 그대로 0건", "(지난 점검 2026-12-21 07:00:00)", "[OS:커널패닉] 크리티컬 1건", "비교하지 못한 서버 1대", "h2")

	// 접속하지 못한 동안의 기록은 그대로 남아, 다시 접속되면 그 전 점검과 비교한다
	h2 = cmpHost("h2", disk)
	h2.Warnings = []WarnIncident{{Tag: "OS:로그유실", Count: 2, LastTime: "Dec 22 01:00:00"}}
	out = run(23, opt, h1, h2)
	want(out, "새로 생김 1건 / 다시 발생 0건 / 없어짐 0건", "[OS:로그유실] 경고 2건")

	// 오래된 로그가 정리되어 횟수만 줄면 다시 난 것이 아니다. 경고가 크리티컬이 되면 알린다
	less := disk
	less.TotalCount = 1
	h2 = cmpHost("h2", less, TagIncident{Tag: "OS:로그유실", TotalCount: 9, LastTime: "Dec 22 01:00:00"})
	out = run(24, opt, h2)
	want(out, "새로 생김 1건 / 다시 발생 0건 / 없어짐 0건 / 그대로 1건", "경고→크리티컬")

	// 범위가 다른 점검은 서로 비교하지 않고, 원래 범위의 기록도 건드리지 않는다
	narrow := Options{Rotated: 0, AllReboots: true}
	want(run(24, narrow, cmpHost("h2")), "없어짐 0건", "처음 점검한 서버 1대")
	want(run(25, opt, h2), "그대로 2건")
}

func TestCompareYearEnd(t *testing.T) {
	l := &LastRun{Version: 1, Hosts: map[string]HostSnap{}}
	opt := Options{Rotated: -1}
	CompareLast(l, []*HostReport{cmpHost("h", TagIncident{Tag: "T", TotalCount: 1, LastTime: "Dec 31 23:00:00"})}, opt, time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC))
	out := CompareLast(l, []*HostReport{cmpHost("h", TagIncident{Tag: "T", TotalCount: 2, LastTime: "Jan  1 09:00:00"})}, opt, time.Date(2027, 1, 2, 7, 0, 0, 0, time.UTC))
	if !strings.Contains(out, "다시 발생 1건") {
		t.Errorf("해가 바뀐 재발을 놓침\n%s", out)
	}
}

func TestCompareBrokenFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), lastFileName)
	os.WriteFile(p, []byte("{깨짐"), 0644)
	l, err := loadLastRun(p)
	if err == nil || l == nil || len(l.Hosts) != 0 {
		t.Errorf("%v %+v", err, l)
	}
}
