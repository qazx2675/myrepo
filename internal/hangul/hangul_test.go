package hangul

import "testing"

func typeAll(s string) string {
	var a Automaton
	out := ""
	for _, r := range s {
		c, ok := a.Feed(r)
		if !ok {
			out += a.Flush() + string(r)
			continue
		}
		out += c
	}
	return out + a.Flush()
}

func TestCompose(t *testing.T) {
	cases := map[string]string{
		"gksrmf":       "한글",
		"dkssudgktpdy": "안녕하세요",
		"rkqt":         "값",
		"rkqtdl":       "값이",
		"ekfr":         "닭",
		"ekfrdl":       "닭이",
		"dhk":          "와",
		"dhkdy":        "와요",
		"Rkcl":         "까치",
		"rr":           "ㄱㄱ",
		"k":            "ㅏ",
		"hk":           "ㅘ",
		"wkd tjd":      "장 성",
		"EK":           "따",
		"dkE":          "아ㄸ",
		"qhdEk":        "봉따",
		"tmdtma":       "승슴",
		"ghl":          "회",
		"dmlwk":        "의자",
		"rnjs":         "권",
	}
	for in, want := range cases {
		if got := typeAll(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestBackspace(t *testing.T) {
	var a Automaton
	for _, r := range "rkqt" { // 값
		a.Feed(r)
	}
	if a.Preedit() != "값" {
		t.Fatalf("preedit %q", a.Preedit())
	}
	steps := []string{"갑", "가", "ㄱ", ""}
	for _, w := range steps {
		if !a.Backspace() {
			t.Fatal("backspace false")
		}
		if a.Preedit() != w {
			t.Fatalf("after bs got %q want %q", a.Preedit(), w)
		}
	}
	if a.Backspace() {
		t.Fatal("backspace on empty should be false")
	}
}

func TestNonLetter(t *testing.T) {
	var a Automaton
	a.Feed('g')
	if _, ok := a.Feed('1'); ok {
		t.Fatal("digit should not be handled")
	}
	if a.Preedit() != "ㅎ" {
		t.Fatal("state changed")
	}
	if !IsHangul('한') || IsHangul('a') {
		t.Fatal("IsHangul")
	}
}
