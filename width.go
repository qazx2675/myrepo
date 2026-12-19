// width.go - display width helpers (Hangul/CJK/fullwidth = 2 columns). Based on toolhub width.go.
package main

import "strings"

// runeWidth returns the terminal column count of r (control/combining/zero-width 0, Hangul/CJK/fullwidth 2, other 1).
func runeWidth(r rune) int {
	switch {
	case r < 0x20 || (r >= 0x7f && r < 0xa0):
		return 0
	case r >= 0x0300 && r <= 0x036f,
		r >= 0x1160 && r <= 0x11ff, // Hangul vowels and finals of decomposed text
		r >= 0xfe00 && r <= 0xfe0f,
		isFormatRune(r):
		return 0
	case r >= 0x1100 && r <= 0x115f, // Hangul Jamo
		r >= 0x2e80 && r <= 0x303e, // CJK radicals, symbols
		r >= 0x3041 && r <= 0x33ff, // Kana, Hangul compatibility Jamo, CJK compatibility
		r >= 0x3400 && r <= 0x4dbf,
		r >= 0x4e00 && r <= 0x9fff, // CJK unified ideographs
		r >= 0xa000 && r <= 0xa4cf,
		r >= 0xa960 && r <= 0xa97f,
		r >= 0xac00 && r <= 0xd7a3, // Hangul syllables
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60, // fullwidth forms
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1f64f,
		r >= 0x1f680 && r <= 0x1f6ff,
		r >= 0x1f900 && r <= 0x1f9ff,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

// isFormatRune reports invisible direction, joiner and separator characters. They are never drawn.
func isFormatRune(r rune) bool {
	return r >= 0x200b && r <= 0x200f || r >= 0x2028 && r <= 0x202e || r >= 0x2060 && r <= 0x206f || r == 0xfeff
}

// strWidth returns the display width of s.
func strWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

func isControl(r rune) bool { return r < 0x20 || (r >= 0x7f && r < 0xa0) }

// cleanText replaces control characters (ESC included) with '?' and removes format characters,
// so that text from a file cannot inject terminal sequences or break the column count.
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case isControl(r):
			return '?'
		case isFormatRune(r):
			return -1
		}
		return r
	}, s)
}

// truncW cuts s to display width w; a cut string ends with "…".
func truncW(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if strWidth(s) <= w {
		return s
	}
	var sb strings.Builder
	used := 0
	for _, r := range s {
		rw := runeWidth(r)
		if used+rw > w-1 {
			break
		}
		sb.WriteRune(r)
		used += rw
	}
	sb.WriteString("…")
	return sb.String()
}

// padR cuts s to width w (with …) and pads it with spaces on the right to exactly w columns.
func padR(s string, w int) string {
	s = truncW(cleanText(s), w)
	if n := w - strWidth(s); n > 0 {
		s += strings.Repeat(" ", n)
	}
	return s
}
