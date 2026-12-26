package main

import (
	"strings"
	"testing"
)

func TestParseList(t *testing.T) {
	ok := "2026-12-12,M1,DELL,h1,web,A,on,n"
	for _, c := range []struct {
		name, in string
		rows     int
		err      string
	}{
		{"쉼표, 8열, 소문자", ok, 1, ""},
		{"탭, 비고에 쉼표, 빈 끝 열", "2026.12.12\tM1\tDELL\th1\tweb\tA\tON\tY\ta,b\t\t\r\n", 1, ""},
		{"머리글·주석·BOM", "\ufeff서비스일자,a\n# x\n\n" + ok, 1, ""},
		{"열 부족", "2026-12-12,M1,DELL", 0, "1번째 줄: 열이 8개 또는 9개여야 합니다 (3개)"},
		{"빈 열", "2026-12-12,M1,,h1,web,A,ON,N", 0, "1번째 줄: 3번째 열이 비어 있습니다"},
		{"날짜 형식", "12-12,M1,DELL,h1,web,A,ON,N", 0, "서비스일자는"},
		{"없는 날짜", "2026-02-30,M1,DELL,h1,web,A,ON,N", 0, "서비스일자는"},
		{"HT", "2026-12-12,M1,DELL,h1,web,A,O,N", 0, "HT 는 ON 또는 OFF"},
		{"투입", "2026-12-12,M1,DELL,h1,web,A,ON,X", 0, "투입여부는"},
		{"중복", ok + "\n" + ok, 1, "2번째 줄: hostname 이 중복됩니다: h1"},
		{"hostname 문자", "2026-12-12,M1,DELL,h[1-3],web,A,ON,N", 0, "쓸 수 없는 문자"},
		{"hostname 쉼표", "2026-12-12\tM1\tDELL\th1,h2\tweb\tA\tON\tN", 0, "쓸 수 없는 문자"},
		{"EUC-KR", ok + "\n# \xb0\xa1\xb3\xaa", 0, "파일이 UTF-8 이 아닙니다"},
		{"빈 파일", "# only\n", 0, "읽을 수 있는 서버가 없습니다"},
	} {
		rows, errs := ParseList(c.in)
		joined := strings.Join(errs, "|")
		if len(rows) != c.rows || (c.err == "") != (len(errs) == 0) || !strings.Contains(joined, c.err) {
			t.Errorf("%s: rows=%d errs=%q", c.name, len(rows), joined)
		}
	}
}

func TestParseSort(t *testing.T) {
	rows, _ := ParseList("2026-12-19,2,HPE,b,j,u,ON,N\n2026-12-12,2,HPE,a,j,u,ON,N\n2026-12-12,1,dell,c,j,u,ON,N\n2026-12-12,1,LENOVO,d,j,u,ON,N")
	var got []string
	for _, r := range rows {
		got = append(got, r.Host)
	}
	if strings.Join(got, "") != "cadb" {
		t.Fatal(got)
	}
}

func TestStatus(t *testing.T) {
	past, today, future := "2026-12-25", "2026-12-26", "2026-12-28"
	for i, c := range []struct {
		date, yn string
		d        HostData
		want     Status
		fault    bool
	}{
		{past, "N", HostData{}, Down, true},
		{past, "N", HostData{Reach: true}, Ready, true},
		{past, "N", HostData{Confirmed: true}, Incident, true},
		{past, "Y", HostData{}, Done, false},
		{past, "N", HostData{IDate: today}, Need, false},
		{past, "N", HostData{IDate: today, Inc: "INC"}, Done, false},
		{today, "N", HostData{}, Plan, false},
		{future, "N", HostData{Reach: true}, PlanOK, false},
	} {
		h := Host{Row: Row{Date: c.date, YN: c.yn}, HostData: c.d}
		h.Status = statusOf(h.Row, c.d, today)
		if h.Status != c.want || h.Fault() != c.fault {
			t.Errorf("%d: %s fault=%v", i, h.Status, h.Fault())
		}
	}
	for d, want := range map[string]string{past: "D+1", today: "D-Day", future: "D-2"} {
		if got := DPlus(today, d); got != want {
			t.Error(d, got)
		}
	}
}
