// Package width 는 터미널 표시 폭(셀 수)을 계산한다.
// 한글·한자·전각 문자는 2칸, 결합 문자는 0칸, 나머지는 1칸으로 센다.
package width

import "unicode/utf8"

// wide 는 동아시아 전각(W/F) 범위 중 실제 터미널에서 자주 쓰이는 구간이다.
var wide = [][2]rune{
	{0x1100, 0x115F}, {0x231A, 0x231B}, {0x2329, 0x232A}, {0x23E9, 0x23EC},
	{0x23F0, 0x23F0}, {0x23F3, 0x23F3}, {0x25FD, 0x25FE}, {0x2614, 0x2615},
	{0x2648, 0x2653}, {0x267F, 0x267F}, {0x2693, 0x2693}, {0x26A1, 0x26A1},
	{0x26AA, 0x26AB}, {0x26BD, 0x26BE}, {0x26C4, 0x26C5}, {0x26CE, 0x26CE},
	{0x26D4, 0x26D4}, {0x26EA, 0x26EA}, {0x26F2, 0x26F3}, {0x26F5, 0x26F5},
	{0x26FA, 0x26FA}, {0x26FD, 0x26FD}, {0x2705, 0x2705}, {0x270A, 0x270B},
	{0x2728, 0x2728}, {0x274C, 0x274C}, {0x274E, 0x274E}, {0x2753, 0x2755},
	{0x2757, 0x2757}, {0x2795, 0x2797}, {0x27B0, 0x27B0}, {0x27BF, 0x27BF},
	{0x2B1B, 0x2B1C}, {0x2B50, 0x2B50}, {0x2B55, 0x2B55}, {0x2E80, 0x303E},
	{0x3041, 0x33FF}, {0x3400, 0x4DBF}, {0x4E00, 0x9FFF}, {0xA000, 0xA4CF},
	{0xA960, 0xA97F}, {0xAC00, 0xD7A3}, {0xF900, 0xFAFF}, {0xFE10, 0xFE19},
	{0xFE30, 0xFE6F}, {0xFF00, 0xFF60}, {0xFFE0, 0xFFE6}, {0x1F300, 0x1F64F},
	{0x1F900, 0x1F9FF}, {0x20000, 0x2FFFD}, {0x30000, 0x3FFFD},
}

// zero 는 폭이 0인 결합 문자 범위이다.
var zero = [][2]rune{
	{0x0300, 0x036F}, {0x0483, 0x0489}, {0x0591, 0x05BD}, {0x0610, 0x061A},
	{0x064B, 0x065F}, {0x200B, 0x200F}, {0x20D0, 0x20FF}, {0xD7B0, 0xD7FF},
	{0xFE00, 0xFE0F}, {0xFE20, 0xFE2F}, {0x1160, 0x11FF},
}

func in(r rune, t [][2]rune) bool {
	lo, hi := 0, len(t)-1
	for lo <= hi {
		m := (lo + hi) / 2
		if r < t[m][0] {
			hi = m - 1
		} else if r > t[m][1] {
			lo = m + 1
		} else {
			return true
		}
	}
	return false
}

// Rune 은 문자 하나의 표시 폭을 돌려준다.
func Rune(r rune) int {
	if r == 0 {
		return 0
	}
	if r < 32 || (r >= 0x7f && r < 0xa0) {
		return 0
	}
	if r < 0x300 {
		return 1
	}
	if in(r, zero) {
		return 0
	}
	if in(r, wide) {
		return 2
	}
	return 1
}

// Runes 는 문자열(룬 슬라이스)의 표시 폭 합을 돌려준다.
func Runes(rs []rune) int {
	n := 0
	for _, r := range rs {
		n += Rune(r)
	}
	return n
}

// String 은 문자열의 표시 폭을 돌려준다.
func String(s string) int {
	n := 0
	for _, r := range s {
		n += Rune(r)
	}
	return n
}

// StripANSI 는 ESC 로 시작하는 제어열(CSI, OSC, 단일 ESC 시퀀스)을 지운 문자열을 돌려준다.
func StripANSI(s string) string {
	out := make([]byte, 0, len(s))
	i := 0
	for i < len(s) {
		c := s[i]
		if c != 0x1b {
			out = append(out, c)
			i++
			continue
		}
		i++
		if i >= len(s) {
			break
		}
		switch s[i] {
		case '[':
			i++
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
			i++
		case ']', 'P', '_', '^':
			i++
			for i < len(s) {
				if s[i] == 0x07 {
					i++
					break
				}
				if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
					i += 2
					break
				}
				i++
			}
		case '(', ')', '*', '+', '#':
			i += 2
		default:
			i++
		}
	}
	return string(out)
}

// Truncate 는 표시 폭이 w 를 넘지 않도록 자른다.
func Truncate(s string, w int) string {
	n := 0
	for i, r := range s {
		rw := Rune(r)
		if n+rw > w {
			return s[:i]
		}
		n += rw
	}
	return s
}

// ValidUTF8Prefix 는 b 끝에 잘린 UTF-8 조각이 있으면 그 앞까지의 길이를 돌려준다.
func ValidUTF8Prefix(b []byte) int {
	n := len(b)
	for k := 1; k <= 3 && k <= n; k++ {
		c := b[n-k]
		if c&0xC0 == 0x80 {
			continue
		}
		if c >= 0xC0 {
			need := 2
			if c >= 0xF0 {
				need = 4
			} else if c >= 0xE0 {
				need = 3
			}
			if k < need {
				return n - k
			}
		}
		break
	}
	_ = utf8.RuneError
	return n
}
