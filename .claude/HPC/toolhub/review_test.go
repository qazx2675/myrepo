package main

// review_test.go - tests for the problems found in the v0.2.0 final review.

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

// A file task with the same Q and only K lines adds keywords and keeps A and D.
func TestMergeKeepsCommandForKOnly(t *testing.T) {
	builtinRec = "[gossh]\nQ 같은 명령 실행\nK 동시에\nA gossh -w h \"uptime\"\nD 기본 설명\n"
	defer func() { builtinRec = "" }()
	r := recFrom(t, "[gossh]\nQ 같은 명령 실행\nK 추가어\n", &Conf{})
	tk := r.Tools[0].Tasks[0]
	if len(tk.A) != 1 || tk.A[0] != `gossh -w h "uptime"` || len(tk.D) != 1 || strings.Join(tk.K, "|") != "동시에|추가어" {
		t.Fatalf("task %+v", tk)
	}
}

// An O line with U+3000 keeps whole characters (strings.Fields also splits there).
func TestOptLineIdeographicSpace(t *testing.T) {
	tools, _ := parseRecText("[x]\nO \u3000-w 설명\nO -b\u3000묶기 설명\n", "t")
	if len(tools) != 1 || len(tools[0].Opts) != 2 {
		t.Fatalf("opts %+v", tools)
	}
	for _, o := range tools[0].Opts {
		if !utf8.ValidString(o.Flag) || !utf8.ValidString(o.Desc) || o.Desc != "설명" {
			t.Fatalf("opt %q %q", o.Flag, o.Desc)
		}
	}
}

// "-r RHEL 8" means the tool "RHEL 8" when it exists.
func TestRecToolNameEndsWithNumber(t *testing.T) {
	a := newTestApp(t, tuiConf, "[RHEL 8]\nQ 설치\nA install8\n")
	var errb strings.Builder
	if rc := Dispatch(a, &errb, []string{"-r", "RHEL", "8"}); rc != 0 || !strings.HasPrefix(a.Out.(*bytes.Buffer).String(), "RHEL 8\n") {
		t.Fatalf("rc=%d out=%q err=%q", rc, a.Out, errb.String())
	}
	b := newTestApp(t, tuiConf, "[RHEL 8]\nQ 설치\nA install8\n")
	if rc := Dispatch(b, &errb, []string{"-r", "RHEL", "8", "1"}); rc != 0 || b.Out.(*bytes.Buffer).String() != "install8\n" {
		t.Fatalf("rc=%d out=%q", rc, b.Out)
	}
}

// Linux console / PuTTY "Linux" mode send F2 as ESC [ [ B.
func TestParseLinuxConsoleF2(t *testing.T) {
	evs, p := feedAll("\x1b[[B", "\x1b[[A", "\x1b[", "[E")
	if len(evs) != 2 || evs[0].Kind != evFn || evs[0].N != 2 || evs[1].Kind != evFn || evs[1].N != 5 || p.Pending() {
		t.Fatalf("events %+v", evs)
	}
}
