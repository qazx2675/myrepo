package main

import "testing"

func TestRuneWidth(t *testing.T) {
	cases := map[rune]int{'a': 1, ' ': 1, '가': 2, '힣': 2, 'ㄱ': 2, '漢': 2, 'Ａ': 2, '─': 1, '…': 1, '\x1b': 0, '\t': 0, 0x0301: 0}
	for r, w := range cases {
		if got := runeWidth(r); got != w {
			t.Errorf("runeWidth(%U) = %d, want %d", r, got, w)
		}
	}
	if got := strWidth("a한b글"); got != 6 {
		t.Errorf("strWidth = %d", got)
	}
}

func TestTruncAndPadNeverExceedWidth(t *testing.T) {
	for _, s := range []string{"", "abc", "한글한글", "a한b글c", "가나다라마바사"} {
		for w := 0; w <= 12; w++ {
			tr := truncW(s, w)
			if sw := strWidth(tr); sw > w {
				t.Errorf("truncW(%q,%d) = %q width %d", s, w, tr, sw)
			}
			if strWidth(s) <= w && tr != s {
				t.Errorf("truncW(%q,%d) cut a string that fits: %q", s, w, tr)
			}
			p := padR(s, w)
			if sw := strWidth(p); sw != w {
				t.Errorf("padR(%q,%d) = %q width %d", s, w, p, sw)
			}
		}
	}
	if got := truncW("한글", 3); got != "한…" {
		t.Errorf("cut inside a Hangul rune: %q", got)
	}
	if got := truncW("한글", 1); got != "…" {
		t.Errorf("w=1: %q", got)
	}
}

func TestCleanText(t *testing.T) {
	if got := cleanText("a\x1b[2Jb\tc"); got != "a?[2Jb?c" {
		t.Errorf("cleanText = %q", got)
	}
	s := "그대로"
	if got := cleanText(s); got != s {
		t.Errorf("clean text changed: %q", got)
	}
}
