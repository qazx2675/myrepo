package main

import (
	"regexp"
	"strings"
	"testing"
)

var sgrSeq = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestFieldHint(t *testing.T) {
	var f TextField
	check := func(on, want bool) {
		t.Helper()
		s := fieldView(&f, 40, on, "안내 글자를 여기에")
		plain := sgrSeq.ReplaceAllString(s, "")
		if strWidth(plain) != 40 || strings.Contains(plain, "안내") != want {
			t.Fatalf("on=%v want=%v: %q", on, want, s)
		}
		if on && want && !strings.Contains(s, "["+sgrReset+sgrReverse+" "+sgrReset+sgrGrey) {
			t.Fatalf("cursor is not in cell 0: %q", s)
		}
	}
	for _, on := range []bool{true, false} {
		check(on, true)
		f.Insert('a')
		check(on, false)
		f.Backspace()
		check(on, true)
	}
	f.ToggleHangul()
	f.Insert('r') // ㄱ in progress
	check(true, false)
	f.Backspace()
	check(true, true)
	if f.String() != "" {
		t.Fatalf("value %q", f.String())
	}
}

func TestHintsFit80(t *testing.T) {
	a := newApp()
	a.w, a.h, a.host = 80, 24, "node01"
	for _, k := range []fkind{fCommand, fOut} {
		for _, cmd := range []string{"", "df -h"} {
			a.focus = focus{k, 0}
			a.command.SetText(cmd)
			s := sgrSeq.ReplaceAllString(strings.Join(a.frame()[1:21], "\n"), "")
			if strings.Contains(s, "…") {
				t.Errorf("focus %d command %q: cut\n%s", k, cmd, s)
			}
		}
	}
	a.confirmRun(plan{label: "reboot", text: "reboot"})
	s := sgrSeq.ReplaceAllString(strings.Join(a.frame(), "\n"), "")
	if !strings.Contains(s, "예: node01 · Enter:실행") {
		t.Errorf("dialog hint:\n%s", s)
	}
}
