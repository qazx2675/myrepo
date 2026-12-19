package main

import (
	"reflect"
	"strings"
	"testing"
)

// columns of mixed: a=0, tab=1..7, 한=8-9, 글=10-11, bad byte=12, é (e + accent)=13, b=14
const mixed = "a\t한글\xffe\u0301b"

func TestDocCells(t *testing.T) {
	d := Doc{Lines: []string{mixed, "", "가\tx"}}
	if w := d.Width(0); w != 15 {
		t.Fatalf("width %d", w)
	}
	if w := d.Width(2); w != 9 {
		t.Fatalf("tab after a wide character: width %d", w)
	}
	for _, c := range []struct {
		from, to int
		want     string
	}{
		{0, 1, "a"}, {3, 4, "\t"}, {8, 9, "한"}, {9, 10, "한"}, {9, 11, "한글"}, {12, 13, "\xff"},
		{13, 14, "e\u0301"}, {14, 99, "b"}, {15, 99, ""}, {-3, 0, ""}, {0, 99, mixed},
	} {
		s, e := d.ByteRange(0, c.from, c.to)
		if got := mixed[s:e]; got != c.want {
			t.Errorf("cells %d-%d: %q, want %q", c.from, c.to, got, c.want)
		}
	}
	i := strings.Index(mixed, "글")
	if f, to := d.CellRange(0, i, i+3); f != 10 || to != 12 {
		t.Errorf("CellRange %d-%d", f, to)
	}
	if s, w, ok := d.CellAt(0, 11); s != 10 || w != 2 || !ok {
		t.Errorf("CellAt %d %d %v", s, w, ok)
	}
	if _, _, ok := d.CellAt(0, 15); ok {
		t.Error("CellAt after the end")
	}
	if s, e := d.ByteRange(9, 0, 5); s != e || d.Width(-1) != 0 {
		t.Error("line out of range")
	}
}

func TestDocRender(t *testing.T) {
	d := Doc{Lines: []string{mixed}}
	for from := 0; from < 17; from++ { // every window has the exact width, also when it cuts a wide character
		for width := 0; width < 18; width++ {
			if got := strWidth(d.Render(0, from, width, nil, "", "")); got != width {
				t.Fatalf("from %d width %d: %d cells", from, width, got)
			}
		}
	}
	if got := d.Render(0, 9, 5, nil, "", ""); got != " 글?e\u0301" {
		t.Errorf("%q", got)
	}
	i := strings.Index(mixed, "글")
	if got := d.Render(0, 8, 6, []Area{{0, i, i + 3}}, "", "\x1b[7m"); got != "한\x1b[0m\x1b[7m글\x1b[0m?e\u0301" {
		t.Errorf("%q", got)
	}
}

func selText(lines []string, sh Shape, a, b Pos) (Selection, string) {
	c := Capture{Lines: lines}
	s := buildSelection(newDoc(c), sh, a, b)
	return s, selectionText(c, s)
}

func TestSelectionShapes(t *testing.T) {
	lines := []string{"이름\t크기 값", "disk 1  20 x", "ab", "", "긴이름 abc 9"}
	// cells 8..11: 크기 | "20 x" | (short) | (empty) | "bc 9"
	s, got := selText(lines, ShapeColumn, Pos{4, 11}, Pos{0, 8})
	if got != "크기\n20 x\nbc 9" || len(s.Areas) != 3 || s.Areas[2].Line != 4 {
		t.Errorf("column %q %v", got, s)
	}
	if _, got = selText(lines, ShapePart, Pos{0, 13}, Pos{0, 8}); got != "크기 값" { // 8-9 크 10-11 기 12 space 13-14 값
		t.Errorf("part %q", got)
	}
	if s, got = selText(lines, ShapeLines, Pos{4, 3}, Pos{2, 50}); got != "ab\n\n긴이름 abc 9" || len(s.Areas) != 3 {
		t.Errorf("lines %q", got)
	}
	for _, p := range [][2]Pos{{{2, 5}, {2, 9}}, {{3, 0}, {3, 4}}, {{-5, 0}, {-2, 3}}, {{7, 0}, {9, 3}}, {{0, -4}, {0, -1}}} {
		if s, _ := selText(lines, dragShape(p[0], p[1]), p[0], p[1]); len(s.Areas) != 0 {
			t.Errorf("%v: %v", p, s)
		}
	}
	if s, _ := selText(lines, ShapePart, Pos{1, 6}, Pos{1, 7}); !selectionBlank(Capture{Lines: lines}, s) {
		t.Error("spaces are not blank")
	}
	if s, _ := selText(nil, ShapeLines, Pos{0, 0}, Pos{3, 3}); len(s.Areas) != 0 {
		t.Error("selection in an empty output")
	}
}

func TestSelectionAdd(t *testing.T) {
	lines := []string{"root 101 x /bin/sh", "bin 7 y"}
	c := Capture{Lines: lines}
	d := newDoc(c)
	s := addSelection(Selection{}, buildSelection(d, ShapePart, Pos{0, 11}, Pos{0, 17}))
	if s.Shape != ShapePart {
		t.Error("first area changes the shape")
	}
	s = addSelection(s, buildSelection(d, ShapePart, Pos{1, 0}, Pos{1, 2}))
	s = addSelection(s, buildSelection(d, ShapePart, Pos{0, 0}, Pos{0, 3}))
	if got := selectionText(c, s); got != "root /bin/sh\nbin" || s.Shape != ShapeAreas {
		t.Errorf("%q %v", got, s)
	}
	s = addSelection(s, buildSelection(d, ShapePart, Pos{0, 2}, Pos{0, 5}))
	if want := []Area{{0, 0, 6}, {0, 11, 18}, {1, 0, 3}}; !reflect.DeepEqual(s.Areas, want) {
		t.Errorf("%v", s.Areas)
	}
}

// Selected text equals the source text: every cell range of every line gives a substring at character borders.
func TestSelectionRoundTrip(t *testing.T) {
	d := Doc{Lines: []string{mixed}}
	for a := 0; a < 15; a++ {
		for b := a; b < 15; b++ {
			s, e := d.ByteRange(0, a, b+1)
			f, to := d.CellRange(0, s, e)
			if f > a || to <= b {
				t.Fatalf("%d-%d gives cells %d-%d", a, b, f, to)
			}
			if s2, e2 := d.ByteRange(0, f, to); s2 != s || e2 != e {
				t.Fatalf("%d-%d: bytes %d-%d then %d-%d", a, b, s, e, s2, e2)
			}
		}
	}
}
