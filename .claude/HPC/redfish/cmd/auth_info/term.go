package main

// 키 파서·표시 폭·색 (cmd/biostool 의 tui_keys.go·tui_render.go 에서 필요한 부분만 옮김).

import (
	"os"
	"strings"
	"unicode/utf8"
)

type tuiKeyKind int

const (
	tkUp tuiKeyKind = iota + 1
	tkDown
	tkLeft
	tkRight
	tkEnter
	tkEsc
	tkRune // 일반 문자·Ctrl 키·Tab·Backspace (r 에 값)
	tkEOF  // 입력 끝 (터미널이 닫힘)
	tkPgUp
	tkPgDn
	tkBackTab // Shift+Tab
)

type tuiKey struct {
	k tuiKeyKind
	r rune
}

const (
	tuiCtrlC     = 0x03
	tuiTab       = '\t'
	tuiBackspace = 0x7f
)

// isRune 은 키가 문자 r 인지 봅니다.
func (k tuiKey) isRune(r rune) bool { return k.k == tkRune && k.r == r }

// tuiParseKeys 는 읽은 바이트를 키 이벤트로 바꿉니다. 모르는 ESC 시퀀스는 버립니다.
func tuiParseKeys(b []byte) []tuiKey {
	var out []tuiKey
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == 0x1b:
			if i+1 < len(b) && (b[i+1] == '[' || b[i+1] == 'O') {
				j := i + 2
				for j < len(b) && (b[j] < 0x40 || b[j] > 0x7e) {
					j++
				}
				if j >= len(b) { // 끝이 잘린 시퀀스는 버림
					return out
				}
				var k tuiKeyKind
				switch b[j] {
				case '~':
					switch string(b[i+2 : j]) {
					case "5":
						k = tkPgUp
					case "6":
						k = tkPgDn
					}
				case 'A':
					k = tkUp
				case 'B':
					k = tkDown
				case 'C':
					k = tkRight
				case 'D':
					k = tkLeft
				case 'Z':
					k = tkBackTab
				}
				if k != 0 {
					out = append(out, tuiKey{k: k})
				}
				i = j + 1
				continue
			}
			out = append(out, tuiKey{k: tkEsc})
			i++
		case c == '\r' || c == '\n':
			out = append(out, tuiKey{k: tkEnter})
			i++
			if c == '\r' && i < len(b) && b[i] == '\n' {
				i++
			}
		case c == 0x7f || c == 0x08:
			out = append(out, tuiKey{k: tkRune, r: tuiBackspace})
			i++
		default:
			r, n := utf8.DecodeRune(b[i:])
			out = append(out, tuiKey{k: tkRune, r: r})
			i += n
		}
	}
	return out
}

// incompleteTail 은 b 끝의 잘린 ESC [ 시퀀스나 잘린 UTF-8 글자의 시작 위치입니다 (없으면 len(b)).
// 혼자 온 ESC 는 Esc 키로 봅니다.
func incompleteTail(b []byte) int {
	for i := len(b) - 1; i >= 0 && i >= len(b)-16; i-- {
		if b[i] == 0x1b {
			if i+1 < len(b) && (b[i+1] == '[' || b[i+1] == 'O') {
				for _, c := range b[i+2:] {
					if c >= 0x40 && c <= 0x7e {
						return len(b)
					}
				}
				return i
			}
			break
		}
	}
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return i
			}
			break
		}
	}
	return len(b)
}

// readKeys 는 표준 입력을 읽어 키 묶음으로 보냅니다.
func readKeys(ch chan<- []tuiKey, next <-chan struct{}) {
	buf := make([]byte, 4096) // 그리는 동안 밀린 키를 한 번에 받아, 다 처리한 뒤 한 번만 그린다
	var rest []byte
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			b := append(rest, buf[:n]...)
			cut := incompleteTail(b)
			ch <- tuiParseKeys(b[:cut])
			rest = append([]byte(nil), b[cut:]...)
			if err == nil {
				<-next
			}
		}
		if err != nil {
			ch <- []tuiKey{{k: tkEOF}}
			return
		}
	}
}

// tuiRuneWidth 는 터미널 표시 칸 수입니다 (제어·결합·제로폭 0, 한글/CJK/전각 2, 나머지 1).
func tuiRuneWidth(r rune) int {
	switch {
	case r < 0x20 || (r >= 0x7f && r < 0xa0):
		return 0
	case r >= 0x0300 && r <= 0x036f, r >= 0x200b && r <= 0x200f, r >= 0xfe00 && r <= 0xfe0f, r == 0xfeff:
		return 0
	case r >= 0x1100 && r <= 0x115f,
		r >= 0x2e80 && r <= 0x303e,
		r >= 0x3041 && r <= 0x33ff,
		r >= 0x3400 && r <= 0x4dbf,
		r >= 0x4e00 && r <= 0x9fff,
		r >= 0xa000 && r <= 0xa4cf,
		r >= 0xa960 && r <= 0xa97f,
		r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1f64f,
		r >= 0x1f900 && r <= 0x1f9ff,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

func tuiStrWidth(s string) int {
	w := 0
	for _, r := range s {
		w += tuiRuneWidth(r)
	}
	return w
}

// tuiTrunc 는 표시 폭 w 안으로 줄이고 잘렸으면 끝을 … 로 바꿉니다.
func tuiTrunc(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if tuiStrWidth(s) <= w {
		return s
	}
	var sb strings.Builder
	used := 0
	for _, r := range s {
		rw := tuiRuneWidth(r)
		if used+rw > w-1 {
			break
		}
		sb.WriteRune(r)
		used += rw
	}
	return sb.String() + "…"
}

// tuiPadR 는 폭 w 로 줄이고(…) 오른쪽을 공백으로 채웁니다.
func tuiPadR(s string, w int) string {
	s = tuiTrunc(s, w)
	if n := w - tuiStrWidth(s); n > 0 {
		s += strings.Repeat(" ", n)
	}
	return s
}

func tuiPaint(color bool, st, t string) string {
	if !color || st == "" || t == "" {
		return t
	}
	return "\x1b[" + st + "m" + t + "\x1b[0m"
}

// tuiSeg 는 색 하나를 가진 글자 조각입니다.
type tuiSeg struct{ t, st string }

// tuiSegLine 은 조각들을 폭 width 안으로 줄여 한 줄로 만듭니다.
func tuiSegLine(color bool, width int, segs ...tuiSeg) string {
	var sb strings.Builder
	left := width
	for _, s := range segs {
		if left <= 0 {
			break
		}
		t := tuiTrunc(clean(s.t), left)
		sb.WriteString(tuiPaint(color, s.st, t))
		if t != clean(s.t) {
			break
		}
		left -= tuiStrWidth(t)
	}
	return sb.String()
}
