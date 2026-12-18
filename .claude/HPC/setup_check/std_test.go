package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeStd(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "std.txt")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseStdFile(t *testing.T) {
	p := writeStd(t, "# 주석\n\nn1 4.18.0-553 ON\r\nN2\t\t5.14  off\n  # 들여쓴 주석\n")
	m, err := parseStdFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m["n1"] != (stdVal{"4.18.0-553", "ON"}) || m["n2"] != (stdVal{"5.14", "OFF"}) {
		t.Errorf("파싱 결과 %v", m)
	}
}

func TestParseStdFileErrors(t *testing.T) {
	for _, c := range []struct{ body, want string }{
		{"n1 4.18 ON\nn2 4.18\n", ":2:"},
		{"n1 4.18 ON extra\n", ":1:"},
		{"\n\nn1 4.18 maybe\n", ":3:"},
		{"n1 4.18 ON\nN1 5.14 OFF\n", ":2:"},
	} {
		_, err := parseStdFile(writeStd(t, c.body))
		if err == nil || !strings.Contains(err.Error(), "std.txt"+c.want) {
			t.Errorf("%q: 오류 %v (%q 포함 기대)", c.body, err, c.want)
		}
	}
	if _, err := parseStdFile(filepath.Join(t.TempDir(), "없음")); err == nil {
		t.Error("없는 파일은 오류여야 한다")
	}
}

func TestStdNote(t *testing.T) {
	v := stdVal{"4.18", "ON"}
	for _, c := range []struct {
		ok     bool
		os, ht string
		want   string
	}{
		{true, "4.18", "ON", ""},
		{false, "9.9", "OFF", ""},
		{true, "5.14", "ON", "정상값 불일치(커널 기대 4.18 실제 5.14)"},
		{true, "4.18", "OFF", "정상값 불일치(H/T 기대 ON 실제 OFF)"},
		{true, "5.14", "OFF", "정상값 불일치(커널 기대 4.18 실제 5.14, H/T 기대 ON 실제 OFF)"},
		{true, "-", "ON", "정상값 확인불가(커널)"},
		{true, "4.18", "-", "정상값 확인불가(H/T)"},
		{true, "-", "-", "정상값 확인불가(커널, H/T)"},
		{true, "5.14", "-", "정상값 불일치(커널 기대 4.18 실제 5.14), 확인불가(H/T)"},
	} {
		got := stdNote(v, c.ok, c.os, c.ht)
		if got != c.want || strings.Contains(got, "|") {
			t.Errorf("stdNote(%v,%q,%q)=%q (%q 기대)", c.ok, c.os, c.ht, got, c.want)
		}
	}
}

// 완료인 호스트만, 파일에 있는 호스트만 비고가 붙고, result.txt 는 8열을 유지한다. reload 때 파일 변경을 반영한다.
func TestApplyStdNoteAndReload(t *testing.T) {
	p := writeStd(t, "a 4.18 ON\nb 4.18 ON\nc 4.18 ON\n")
	st := &runState{StdFile: p}
	logb := &strings.Builder{}
	w := newWorker(t.TempDir(), st, newFake(t, nil, nil), testConf(), map[string]string{"a": "팬 소음"}, logb)
	w.loadStd()
	jr := &judgeResult{Hosts: []hostResult{
		{Host: "a", Status: stDone, Check: "O", HT: "OFF", OS: "4.18", CheckNote: usb0Note},
		{Host: "b", Status: stDone, Check: "X", HT: "ON", OS: "4.18"},
		{Host: "c", Status: stUnreach, Check: "-", HT: "-", OS: "-"},
		{Host: "d", Status: stDone, Check: "O", HT: "OFF", OS: "9.9"},
	}}
	w.apply(w.st, jr)
	for h, want := range map[string]string{"a": "팬 소음, usb0 무시, 정상값 불일치(H/T 기대 ON 실제 OFF)", "b": "", "c": "", "d": ""} {
		if got := w.st.row(h).Note; got != want {
			t.Errorf("%s 비고 %q (%q 기대)", h, got, want)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(resultText(w.st)), "\n") {
		if n := strings.Count(line, "|"); n != 7 {
			t.Errorf("result 한 줄이 8필드가 아님(%d개 '|'): %q", n, line)
		}
	}

	// 파일을 고치면 reload 때 다시 읽는다.
	if err := os.WriteFile(p, []byte("a 4.18 OFF\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.loadStd()
	w.apply(w.st, jr)
	if got := w.st.row("a").Note; got != "팬 소음, usb0 무시" {
		t.Errorf("reload 후 a 비고 %q", got)
	}

	// 읽기 실패: 비교를 건너뛰고 경고는 한 번만.
	if err := os.WriteFile(p, []byte("a 4.18\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.loadStd()
	w.loadStd()
	w.apply(w.st, jr)
	if got := w.st.row("a").Note; got != "팬 소음, usb0 무시" {
		t.Errorf("오류 후 a 비고 %q", got)
	}
	if n := strings.Count(logb.String(), "정상값 파일"); n != 1 {
		t.Errorf("경고 %d번(1번 기대): %s", n, logb.String())
	}
}

// std 가 nil 이면(판정만 모드 기본) 비고는 그대로다.
func TestStdNoteForNil(t *testing.T) {
	if got := (hostResult{Host: "a", Status: stDone, HT: "OFF", OS: "1"}).stdNoteFor(nil); got != "" {
		t.Errorf("nil 이면 빈 문구여야 함: %q", got)
	}
}
