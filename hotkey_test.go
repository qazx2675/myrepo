package main

import "testing"

func TestParseHotKey(t *testing.T) {
	ok := map[string]hotKey{
		"f2": {fn: 2}, "F9": {fn: 9}, " f5 ": {fn: 5},
		"ctrl-space": {ctrl: ' '}, "Ctrl+Space": {ctrl: ' '},
		"ctrl-g": {ctrl: 'g'}, "CTRL+z": {ctrl: 'z'}, "ctrl-s": {ctrl: 's'},
	}
	for in, want := range ok {
		got, err := parseHotKey(in)
		if err != nil || got != want {
			t.Errorf("%q: got %+v %v, want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"f1", "f10", "ctrl-c", "ctrl-h", "ctrl-i", "ctrl-j", "ctrl-m", "shift-space", "", "ctrl-1", "ctrl-", "g", "alt-g"} {
		if got, err := parseHotKey(in); err == nil || got != defaultHotKey {
			t.Errorf("%q: got %+v %v, want error and F2", in, got, err)
		}
	}
}

func TestHotKeyLabelMatch(t *testing.T) {
	labels := map[hotKey]string{{fn: 2}: "F2", {fn: 7}: "F7", {ctrl: ' '}: "Ctrl+Space", {ctrl: 'g'}: "Ctrl+G", {}: "F2"}
	for k, want := range labels {
		if got := k.Label(); got != want {
			t.Errorf("%+v: label %q, want %q", k, got, want)
		}
	}
	f2, cg := hotKey{fn: 2}, hotKey{ctrl: 'g'}
	if !f2.Match(Event{Kind: evFn, N: 2}) || f2.Match(Event{Kind: evFn, N: 3}) || f2.Match(Event{Kind: evCtrl, R: 'b'}) {
		t.Error("F2 match wrong")
	}
	if !cg.Match(Event{Kind: evCtrl, R: 'g'}) || cg.Match(Event{Kind: evCtrl, R: 'h'}) || cg.Match(Event{Kind: evFn, N: 2}) {
		t.Error("Ctrl+G match wrong")
	}
	if !(hotKey{}).Match(Event{Kind: evFn, N: 2}) {
		t.Error("zero hotKey must act as F2")
	}
}

func TestResolveHotKey(t *testing.T) {
	if k, w := resolveHotKey("", ""); k != defaultHotKey || w != "" {
		t.Errorf("default: %+v %q", k, w)
	}
	if k, w := resolveHotKey("", "f3"); k.fn != 3 || w != "" {
		t.Errorf("env: %+v %q", k, w)
	}
	if k, w := resolveHotKey("ctrl-g", "f3"); k.ctrl != 'g' || w != "" {
		t.Errorf("flag wins: %+v %q", k, w)
	}
	k, w := resolveHotKey("shift-space", "")
	if k != defaultHotKey || w == "" {
		t.Fatalf("bad value: %+v %q", k, w)
	}
	want := "MN_HANGUL_KEY 값 'shift-space' 은(는) 쓸 수 없어 F2 를 씁니다 (허용: f2~f9, ctrl-space, ctrl-영문자 단 c h i j m 제외)"
	if w != want {
		t.Errorf("warning %q", w)
	}
}
