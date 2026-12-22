package main

import (
	"reflect"
	"strings"
	"testing"
)

func demoItems(t *testing.T) []Item {
	t.Helper()
	its, err := Load("demo/run.sh", "demo/run.txt", "demo/scripts")
	if err != nil {
		t.Fatal(err)
	}
	return its
}

func TestSummaryDemo(t *testing.T) {
	want := []string{
		"1 selinux | /etc/selinux/config | SELINUX=disabled",
		"2 chrony | systemctl is-active chronyd | active",
		"3 ulimit | /etc/security/limits.conf | nofile>=65536",
		"4 ldap_site | /etc/sssd/sssd.conf | ldap_uri 값 있음",
		"5 kdump | /sys/kernel/kexec_crash_size | ?get_kdump_size",
	}
	var got []string
	for _, it := range demoItems(t) {
		got = append(got, SummaryLines(it)...)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func mkItem(no int, name, src string, env map[string]string) Item {
	return Item{Entry{No: no, Name: name, Src: src}, Analyze(src, env)}
}

func TestSummaryShapes(t *testing.T) {
	two := mkItem(1, "check_two.sh", "f=/etc/a\n[ -f $f ] || echo \"FAIL aa\"\n[ -d /etc/b ] || echo \"FAIL bb\"\n", nil)
	got := SummaryLines(two)
	if len(got) != 2 || !strings.HasPrefix(got[0], "1-1 aa | ") || !strings.HasPrefix(got[1], "1-2 bb | ") {
		t.Fatalf("two: %q", got)
	}
	none := mkItem(2, "check_none.sh", "cat /etc/hosts\n", nil)
	if g := SummaryLines(none); len(g) != 1 || g[0] != "2 none | /etc/hosts | ?FAIL 출력 없음" {
		t.Fatalf("none: %q", g)
	}
	empty := mkItem(3, "check_e.sh", "", nil)
	if g := SummaryLines(empty); len(g) != 1 || g[0] != "3 e | - | ?FAIL 출력 없음" {
		t.Fatalf("empty: %q", g)
	}
	bad := mkItem(4, "check_bad.sh", "if then fi (\n", nil)
	if g := SummaryLines(bad); len(g) != 1 || !strings.HasPrefix(g[0], "4 bad | ") || !strings.Contains(g[0], " | ?문법 오류 ") {
		t.Fatalf("bad: %q", g)
	}
	le := Item{Entry: Entry{No: 5, Name: "check_x.sh", Err: "파일 없음: /x"}}
	if g := SummaryLines(le); len(g) != 1 || g[0] != "5 check_x.sh | - | ?파일 없음: /x" {
		t.Fatalf("load err: %q", g)
	}
	bare := mkItem(6, "check_bare.sh", "echo FAIL\n", nil)
	if g := SummaryLines(bare); len(g) != 1 || !strings.HasPrefix(g[0], "6 bare | ") {
		t.Fatalf("bare: %q", g)
	}
}

func TestPrompt(t *testing.T) {
	its := demoItems(t)
	want := "아래 체크를 bash로 작성. 스크립트마다 뼈대 통일.\n" +
		"정상=OK, 비정상=FAIL 항목 값\n" +
		"1 selinux | /etc/selinux/config | SELINUX=disabled\n" +
		"3 ulimit | /etc/security/limits.conf | nofile>=65536\n" +
		"메모 3: soft/hard 둘 다 확인\n"
	got := Prompt(its, map[int]bool{1: true, 3: true}, map[int]string{3: "soft/hard 둘 다 확인", 2: "안 고름"}, 2)
	if got != want {
		t.Fatalf("got %q", got)
	}
	cur := Prompt(its, nil, nil, 2)
	if !strings.Contains(cur, "2 chrony | ") || strings.Contains(cur, "1 selinux") {
		t.Fatalf("cur only: %q", cur)
	}
}

func TestMatchResultDemo(t *testing.T) {
	b := readFile(t, "demo/result.txt")
	rows := MatchResult(DecodeText(b), demoItems(t))
	want := []ResultRow{
		{"OK", "selinux", "-", "-", 1},
		{"FAIL", "chrony", "inactive", "systemctl is-active chronyd | active", 2},
		{"FAIL", "ulimit", "1024", "/etc/security/limits.conf | nofile>=65536", 3},
		{"OK", "ldap_site", "ldap://siteA", "-", 4},
		{"OK", "kdump", "-", "-", 5},
		{"FAIL", "연결 안 됨", "FAIL ntp_drift 3.2s", "해당 문구를 가진 스크립트 없음", 0},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got %+v", rows)
	}
	tsv := ResultTSV(rows)
	if !strings.HasPrefix(tsv, "결과\t항목\t현재 값\t확인할 곳과 기준\n") || !strings.Contains(tsv, "FAIL\tchrony\tinactive\tsystemctl is-active chronyd | active\n") {
		t.Fatalf("tsv %q", tsv)
	}
}

func TestMatchResultPrefixAnsi(t *testing.T) {
	its := demoItems(t)
	out := "host01: \x1b[31mFAIL chrony dead\x1b[0m\nhost01 : FAIL ulimit nofile \n"
	rows := MatchResult(out, its)
	if rows[1].Status != "FAIL" || rows[1].Value != "dead" {
		t.Fatalf("chrony %+v", rows[1])
	}
	if rows[2].Status != "FAIL" || rows[2].Value != "-" {
		t.Fatalf("ulimit %+v", rows[2])
	}
}

func TestMatchResultSeveralChecks(t *testing.T) {
	two := mkItem(1, "check_two.sh", "[ -f /etc/a ] || echo \"FAIL aa\"\n[ -d /etc/b ] || echo \"FAIL bb\"\n", nil)
	rows := MatchResult("FAIL bb\n", []Item{two})
	if len(rows) != 2 || rows[0].Status != "OK" || rows[1].Status != "FAIL" || rows[1].Item != "bb" {
		t.Fatalf("%+v", rows)
	}
	// Item 이 맞지 않으면 첫 체크
	s := mkItem(1, "check_v.sh", "[ -f /etc/a ] || echo \"FAIL aa $x\"\n[ -d /etc/b ] || echo \"FAIL bb\"\n", nil)
	rows = MatchResult("FAIL aa 7\n", []Item{s})
	if rows[0].Status != "FAIL" || rows[0].Value != "7" || rows[1].Status != "OK" {
		t.Fatalf("%+v", rows)
	}
}

func TestResultText(t *testing.T) {
	if _, err := ResultText(" \n", demoItems(t)); err == nil || err.Error() != "결과 파일이 비어 있습니다" {
		t.Fatalf("err %v", err)
	}
}
