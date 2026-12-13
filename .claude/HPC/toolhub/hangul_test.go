package main

import "testing"

// typeHan feeds keys one by one and returns every commit plus the preedit.
func typeHan(c *hanComposer, keys string) string {
	var out []rune
	for _, k := range keys {
		commit, used := c.Feed(k)
		if !used {
			out = append(out, c.Flush()...)
			out = append(out, k)
			continue
		}
		out = append(out, commit...)
	}
	if p := c.Preedit(); p != 0 {
		out = append(out, p)
	}
	return string(out)
}

func TestCompose(t *testing.T) {
	cases := map[string]string{
		"tjfwjd": "설정", "dkssud": "안녕", "tkfkd": "사랑", "rkqt": "값", "ekfrdl": "닭이",
		"ekfrl": "달기", "dhk": "와", "dml": "의", "Rk": "까", "Tk": "싸", "QWERT": "ㅃㅉㄸㄲㅆ",
		"O": "ㅒ", "P": "ㅖ", "A": "ㅁ", "k": "ㅏ", "rr": "ㄱㄱ", "gkrrhk": "학과",
		"tjfwjd 1": "설정 1", "dkssudgktpdy": "안녕하세요", "Ekd": "땅", "ekEk": "다따", "hk": "ㅘ",
		"rmfnq": "그룹", "vkdlf": "파일", "qlry": "비교",
	}
	for keys, want := range cases {
		var c hanComposer
		if got := typeHan(&c, keys); got != want {
			t.Errorf("%q: got %q, want %q", keys, got, want)
		}
	}
}

func TestBackspace(t *testing.T) {
	var c hanComposer
	typeHan(&c, "rkqt")
	for _, want := range []rune{'갑', '가', 'ㄱ', 0} {
		if !c.Backspace() {
			t.Fatal("Backspace returned false too early")
		}
		if got := c.Preedit(); got != want {
			t.Fatalf("preedit %q, want %q", got, want)
		}
	}
	if c.Backspace() {
		t.Error("Backspace on empty must return false")
	}
	c = hanComposer{}
	typeHan(&c, "dhk")
	c.Backspace()
	if c.Preedit() != '오' {
		t.Errorf("dhk + BS: %q", c.Preedit())
	}
	c = hanComposer{}
	typeHan(&c, "ekfr")
	c.Backspace()
	if c.Preedit() != '달' {
		t.Errorf("ekfr + BS: %q", c.Preedit())
	}
}

func TestNonLetter(t *testing.T) {
	var c hanComposer
	for _, r := range []rune{'1', ' ', '-', '/', '설'} {
		if _, used := c.Feed(r); used {
			t.Errorf("%q must not be used", r)
		}
	}
	typeHan(&c, "tj")
	if got := string(c.Flush()); got != "서" || c.Preedit() != 0 {
		t.Errorf("flush %q preedit %q", got, c.Preedit())
	}
}
