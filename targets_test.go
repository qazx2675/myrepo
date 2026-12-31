package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseTargets(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.Local)
	text := strings.Join([]string{
		"2026-12-18\tINC-1",
		"INC-2   2026.12.18",
		"",
		"2026/12/18 INC-1",
		"20261218 INC-3",
		"12/18 INC-4",
		"2026-12-18 09:30:15 INC-5",
		"INC-6",
		"2026-02-30 INC-7",
		"날짜 인시던트번호",
		"2026-12-18",
		"20269999",
	}, "\n")
	items, warns := ParseTargets(text, now)
	want := []Target{
		{Date: "2026-12-18", No: "INC-1"},
		{Date: "2026-12-18", No: "INC-2"},
		{Date: "2026-12-18", No: "INC-1"},
		{Date: "2026-12-18", No: "INC-3"},
		{Date: "2026-12-18", No: "INC-4"},
		{Date: "2026-12-18", No: "INC-5"},
		{Date: "", No: "INC-6"},
		{Date: "", No: "INC-7"},
		{Date: "", No: "20269999"},
	}
	if len(items) != len(want) {
		t.Fatalf("items %d: %+v", len(items), items)
	}
	for i, w := range want {
		if items[i].Line == 0 {
			t.Errorf("%d: 줄 번호 없음", i)
		}
		items[i].Line = 0
		if items[i] != w {
			t.Errorf("%d: %+v want %+v", i, items[i], w)
		}
	}
	// 경고: INC-6(8줄), INC-7(9줄), 머리말(10줄), 날짜만(11줄), 20269999(12줄)
	if len(warns) != 5 {
		t.Fatalf("warns %d: %q", len(warns), warns)
	}
	for i, n := range []string{"8", "9", "10", "11", "12"} {
		if !strings.Contains(warns[i], n+"번째 줄") {
			t.Errorf("warn %d: %q", i, warns[i])
		}
	}
}

func TestParseTargetsShortDate(t *testing.T) {
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	for _, d := range []string{"12-18", "12.18", "12/18", "2026.12.18."} {
		items, warnings := ParseTargets(d+" REQ-1002", now)
		if len(items) != 1 || items[0] != (Target{Date: "2026-12-18", No: "REQ-1002", Line: 1}) || len(warnings) != 0 {
			t.Errorf("%s: %v %v", d, items, warnings)
		}
	}
}

func TestParseTargetsFindsReqNumber(t *testing.T) {
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	for _, line := range []string{"2026-12-18 REQ1112222", "REQ1112222\t2026-12-18", "2026-12-18 web01 REQ1112222 재기동", "1 2026-12-18 REQ1112222"} {
		items, _ := ParseTargets(line, now)
		if len(items) != 1 || items[0] != (Target{Date: "2026-12-18", No: "REQ1112222", Line: 1}) {
			t.Errorf("%q: %v", line, items)
		}
	}
}
