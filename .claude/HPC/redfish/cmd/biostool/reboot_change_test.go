package main

import (
	"bytes"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// 현재값은 표준값과 같지만 Pending 이 달라 재부팅하면 표준에서 벗어나는 항목: 판정은 OK 그대로, 비고·요약·리포트에 표시한다.
func TestRebootChangeShown(t *testing.T) {
	const hpeSettings = "/redfish/v1/systems/1/bios/settings/"
	cases := []struct {
		name, tree, attr, val, set string
		setup                      func(s *mockbmc.Server)
		note, sum                  string // 비고 / 요약 비고 ("" 이면 표시 없음)
	}{
		{"HPE", "hpe-dl360gen10", "ProcHyperthreading", "Disabled", hpeSettings, nil, "OK (재부팅 후 Disabled)", "재부팅하면 바뀔 값 1건"},
		{"Dell Job 있음", "dell-r660", "LogicalProc", "Disabled", dellSettings, func(s *mockbmc.Server) { s.AddJob(dellJobs, dellSettings, "", "") },
			"OK (재부팅 후 Disabled)", "재부팅하면 바뀔 값 1건"},
		{"Dell Job 없음", "dell-r660", "LogicalProc", "Disabled", dellSettings, nil, "OK (Pending Disabled, 적용 Job 없음)", "적용 Job 없는 Pending 1건"},
		{"Dell Job 확인 불가", "dell-r660", "LogicalProc", "Disabled", dellSettings, func(s *mockbmc.Server) { s.SetFault("GET "+dellJobs, mockbmc.Fault{Status: 500}) },
			"OK (재부팅 후 Disabled, Job 확인 필요)", "재부팅하면 바뀔 값 1건"},
		{"Pending 이 현재값과 같음", "dell-r660", "LogicalProc", "Enabled", dellSettings, nil, "OK", ""},
		{"Pending 이 다른 허용값", "hpe-dl360gen11", "WorkloadProfile", "GeneralThroughputCompute", hpeSettings, nil, "OK", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := startMockTree(t, c.tree, nil)
			if c.attr == "WorkloadProfile" {
				must(t, s.SetBiosAttr(c.attr, "GeneralPowerEfficientCompute"))
			}
			setPending(t, s, c.set, map[string]interface{}{c.attr: c.val})
			if c.setup != nil {
				c.setup(s)
			}
			run := runCheckT(t, checkRCFor(t, 1, "", s.URL()), "")
			lines := profileLines(run.Hosts)
			var got *ResultLine
			for i := range lines {
				if lines[i].Attr == c.attr {
					got = &lines[i]
				} else if strings.Contains(lines[i].Note, "재부팅") {
					t.Errorf("다른 항목에 표시: %+v", lines[i])
				}
			}
			if got == nil {
				t.Fatalf("%s 줄 없음: %+v", c.attr, lines)
			}
			if got.Tag != TagOK || got.Note != c.note {
				t.Errorf("태그=%s 비고=%q, 기대 OK %q", got.Tag, got.Note, c.note)
			}
			wantCol := tuiStYellow
			if c.sum == "" {
				wantCol = tuiStGreen
			}
			if r := tuiLineRow(*got); r[len(r)-1].st != wantCol || r[0].st != tuiStGreen {
				t.Errorf("비고 색 %q 태그 색 %q", r[len(r)-1].st, r[0].st)
			}
			g := groupLines(lines)[0].Groups[0]
			sr := tuiSummaryRow(tuiSummarize(g)[0])
			if last := sr[len(sr)-1]; last.t != c.sum || (c.sum != "" && last.st != tuiStYellow) {
				t.Errorf("요약 비고 = %+v, 기대 %q", last, c.sum)
			}
			// 자동 결과 파일의 판정 줄은 그대로다
			if l := checkResLine("h", lines); !strings.HasPrefix(l, "h: OK") || strings.Contains(l, "재부팅") {
				t.Errorf("check.res 줄: %s", l)
			}
			var rep bytes.Buffer
			writeReport(&rep, run, testROpts)
			if has := strings.Contains(rep.String(), "[재부팅하면 바뀔 값]"); has != (c.sum != "") {
				t.Errorf("리포트:\n%s", rep.String())
			}
			assertClean(t, s)
		})
	}
}

// 화면 제목 줄은 어느 보기(전체·difference·N/A)에서도 재부팅하면 바뀔 값 건수를 보인다.
func TestRebootChangeTitle(t *testing.T) {
	mk := func(reboot string) []VendorGroups {
		return groupLines([]ResultLine{{Kind: KindProfile, Tag: TagOK, Host: "h1", Vendor: "HPE", MgmtModel: "iLO 5", Attr: "A", Expected: "E", Current: "E", Note: "OK", Reboot: reboot}})
	}
	for _, f := range []rune{tuiFilterDiff, tuiFilterSum} {
		u := &TUI{title: "T", filter: f, vgs: mk("재부팅하면 X")}
		if l := u.titleLine(200, u.group(), 0, 0); !strings.Contains(l, "재부팅하면 바뀔 값 1") {
			t.Errorf("제목 줄: %q", l)
		}
		u = &TUI{title: "T", filter: f, vgs: mk("")}
		if l := u.titleLine(200, u.group(), 0, 0); strings.Contains(l, "재부팅") {
			t.Errorf("제목 줄: %q", l)
		}
	}
}

// 폭이 좁아 칸을 줄일 때도 비고의 바뀔 값이 잘려 안 보이면 안 된다 (100·150칸).
func TestRebootChangeNotCut(t *testing.T) {
	l := ResultLine{Kind: KindProfile, Tag: TagOK, Host: "hpe-node-0001", IP: "192.0.2.101", Vendor: "HPE", Model: "ProLiant DL360 Gen10", BiosVersion: "U32 v2.80 (07/15/2023)",
		Attr: "ProcHyperthreading", Expected: "GeneralPeakFrequencyCompute", Current: "GeneralPeakFrequencyCompute", Note: "OK (재부팅 후 Disabled)", Reboot: "재부팅 후 Disabled"}
	for _, w := range []int{100, 150, 220} {
		out := tuiLineTable(false, w, []ResultLine{l})
		if !strings.Contains(out[1], "OK (재부팅 후 Disabled)") {
			t.Errorf("폭 %d: %q", w, out[1])
		}
		for _, s := range out {
			if tuiStrWidth(s) > w {
				t.Errorf("폭 %d 를 넘음(%d): %q", w, tuiStrWidth(s), s)
			}
		}
	}
}
