package main

import "testing"

func typeStr(t *TextField, s string) {
	for _, r := range s {
		t.Insert(r)
	}
}

func TestTextFieldEnglish(t *testing.T) {
	var f TextField
	typeStr(&f, "abc")
	f.Left()
	f.Insert('X')
	if f.String() != "abXc" {
		t.Fatal(f.String())
	}
	f.Backspace()
	f.Delete()
	if f.String() != "ab" {
		t.Fatal(f.String())
	}
	f.Home()
	f.Insert('Z')
	f.End()
	f.Insert('!')
	if f.String() != "Zab!" {
		t.Fatal(f.String())
	}
	f.Insert('\n') // ignored
	if f.String() != "Zab!" {
		t.Fatal(f.String())
	}
}

func TestTextFieldHangul(t *testing.T) {
	var f TextField
	f.ToggleHangul()
	typeStr(&f, "gks") // ㅎㅏㄴ
	if f.String() != "한" || !f.Composing() || f.Committed() != "" {
		t.Fatalf("%q %q", f.String(), f.Committed())
	}
	f.Backspace() // one jamo
	if f.String() != "하" {
		t.Fatal(f.String())
	}
	typeStr(&f, "sr") // 한 + ㄱ
	if f.String() != "한ㄱ" {
		t.Fatal(f.String())
	}
	typeStr(&f, "mf") // 한 글
	if f.String() != "한글" {
		t.Fatal(f.String())
	}
	f.Insert(' ')
	if f.Composing() || f.Committed() != "한글 " {
		t.Fatalf("%q", f.Committed())
	}
	f.ToggleHangul()
	typeStr(&f, "ls")
	if f.String() != "한글 ls" {
		t.Fatal(f.String())
	}
}

func TestTextFieldCursorCommits(t *testing.T) {
	var f TextField
	f.SetHangul(true)
	typeStr(&f, "rk") // 가
	f.Left()          // commits, cursor moves before 가
	if f.Composing() || f.Committed() != "가" {
		t.Fatalf("%q", f.Committed())
	}
	typeStr(&f, "s") // ㄴ before 가
	if f.String() != "ㄴ가" {
		t.Fatal(f.String())
	}
	f.End()
	if f.Committed() != "ㄴ가" {
		t.Fatal(f.Committed())
	}
	// syllable in progress in the middle of text
	f.Home()
	typeStr(&f, "dk") // 아 at start
	if f.String() != "아ㄴ가" {
		t.Fatal(f.String())
	}
	f.Right()
	if f.Committed() != "아ㄴ가" {
		t.Fatal(f.Committed())
	}
}

func TestTextFieldComposedFinalMovesToNextSyllable(t *testing.T) {
	var f TextField
	f.SetHangul(true)
	typeStr(&f, "gksk") // 한 + ㅏ -> 하나
	if f.String() != "하나" {
		t.Fatal(f.String())
	}
}

func TestTextFieldView(t *testing.T) {
	var f TextField
	typeStr(&f, "abc")
	s, c := f.View(10)
	if s != "abc" || c != 3 {
		t.Fatalf("%q %d", s, c)
	}
	f.Left()
	_, c = f.View(10)
	if c != 2 {
		t.Fatal(c)
	}
	// wide characters
	f.SetText("한글ab")
	s, c = f.View(10)
	if s != "한글ab" || c != 6 {
		t.Fatalf("%q %d", s, c)
	}
	f.Home()
	f.Right()
	_, c = f.View(10)
	if c != 2 {
		t.Fatal(c)
	}
	// narrow view: cursor at end must be visible
	f.End()
	s, c = f.View(5)
	if s != "글ab" || c != 4 {
		t.Fatalf("%q %d", s, c)
	}
	for _, width := range []int{1, 2, 3, 4, 5, 6, 7} {
		f.End()
		s, c = f.View(width)
		cells := 0
		for _, r := range s {
			cells += tfRuneWidth(r)
		}
		if cells > width || c < 0 || c >= width+0 && c > width-1 {
			t.Fatalf("width %d: %q cells %d cursor %d", width, s, cells, c)
		}
		f.Home()
		s, c = f.View(width)
		if c != 0 {
			t.Fatalf("home width %d cursor %d", width, c)
		}
	}
	// preedit is shown and the cursor sits after it
	var g TextField
	g.SetHangul(true)
	typeStr(&g, "gks")
	s, c = g.View(10)
	if s != "한" || c != 2 {
		t.Fatalf("%q %d", s, c)
	}
}

func TestTextFieldViewScrollsBack(t *testing.T) {
	var f TextField
	f.SetText("0123456789")
	f.View(5)
	f.Home()
	s, c := f.View(5)
	if s != "01234" || c != 0 {
		t.Fatalf("%q %d", s, c)
	}
}
