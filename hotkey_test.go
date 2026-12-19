package main

import "testing"

func TestHotKey(t *testing.T) {
	for in, label := range map[string]string{"f2": "F2", "F9": "F9", "ctrl-space": "Ctrl+Space", "Ctrl+G": "Ctrl+G"} {
		k, err := parseHotKey(in)
		if err != nil || k.Label() != label {
			t.Errorf("%s: %v %s", in, err, k.Label())
		}
	}
	for _, in := range []string{"f1", "f10", "ctrl-c", "ctrl-m", "x", ""} {
		if k, err := parseHotKey(in); err == nil || k != defaultHotKey {
			t.Errorf("%q should fail", in)
		}
	}
	var z hotKey
	if !z.MatchFn(2) || z.MatchFn(3) {
		t.Error("zero key acts as F2")
	}
}
