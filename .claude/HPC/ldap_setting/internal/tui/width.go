package tui

import (
	"strings"
	"unicode"
)

// wide 는 터미널에서 두 칸을 차지하는 글자의 범위입니다(한글, 한자, 전각 기호, 이모지).
// 폭이 터미널마다 다른 글자(가로줄, 화살표 등)는 화면에 쓰지 않습니다.
var wide = [][2]rune{
	{0x1100, 0x115f}, {0x2e80, 0x303e}, {0x3041, 0x33ff}, {0x3400, 0x4dbf}, {0x4e00, 0x9fff},
	{0xa000, 0xa4cf}, {0xa960, 0xa97f}, {0xac00, 0xd7a3}, {0xf900, 0xfaff}, {0xfe30, 0xfe6f},
	{0xff00, 0xff60}, {0xffe0, 0xffe6}, {0x1f300, 0x1f64f}, {0x1f680, 0x1f6ff},
	{0x1f900, 0x1f9ff}, {0x20000, 0x3fffd},
}

func runeWidth(r rune) int {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) || r >= 0x1160 && r <= 0x11ff {
		return 0
	}
	for _, w := range wide {
		if r >= w[0] && r <= w[1] {
			return 2
		}
	}
	return 1
}

func width(s string) int {
	n := 0
	for _, r := range s {
		n += runeWidth(r)
	}
	return n
}

// cut 은 폭 w 를 넘는 부분을 자르고 끝에 > 를 붙입니다.
func cut(s string, w int) string {
	if width(s) <= w {
		return s
	}
	if w < 1 {
		return ""
	}
	n := 0
	for i, r := range s {
		if n += runeWidth(r); n > w-1 {
			return s[:i] + ">"
		}
	}
	return s
}

func pad(s string, w int) string {
	if n := w - width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// wrap 은 폭 w 에 맞춰 줄을 나눕니다. 되도록 공백에서 나누고, 다음 줄은 indent 로 시작합니다.
func wrap(s string, w int, indent string) []string {
	var out []string
	for width(s) > w {
		n, at, space := 0, 0, -1
		for i, r := range s {
			if r == ' ' && strings.TrimSpace(s[:i]) != "" {
				space = i
			}
			if n += runeWidth(r); n > w {
				at = i
				break
			}
		}
		if at == 0 {
			break
		}
		if space > 0 {
			out = append(out, s[:space])
			s = indent + s[space+1:]
		} else {
			out = append(out, s[:at])
			s = indent + s[at:]
		}
		if len(indent) >= w {
			break
		}
	}
	return append(out, s)
}

// window 는 폭 w 인 입력칸에 보일 부분과 그 안의 커서 위치(칸)를 돌려줍니다.
// 앞이나 뒤가 가려졌으면 < 와 > 로 표시합니다.
func window(val []rune, cur, w int) (string, int) {
	start, left := 0, 0
	room := w - 1
	if cur < len(val) { // 커서가 놓인 글자(최대 두 칸)와 > 자리를 남깁니다.
		room = w - 3
	}
	for left+width(string(val[start:cur])) > room {
		start++
		left = 1
	}
	s := ""
	if left == 1 {
		s = "<"
	}
	col := left + width(string(val[start:cur]))
	rest := string(val[start:])
	if width(s+rest) > w {
		n := width(s)
		for _, r := range rest {
			if n+runeWidth(r) > w-1 {
				break
			}
			s += string(r)
			n += runeWidth(r)
		}
		return pad(s, w-1) + ">", col
	}
	return pad(s+rest, w), col
}
