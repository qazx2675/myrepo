package main

// 터미널 raw 모드와 키 입력 읽기.

import (
	"bytes"
	"strings"
	"unicode/utf8"

	tty "gosh/internal/term"
)

type keyKind int

const (
	kNone keyKind = iota
	kRune
	kEnter
	kBack
	kDel
	kTab
	kEsc
	kCtrlC
	kCtrlU
	kUp
	kDown
	kLeft
	kRight
	kPgUp
	kPgDn
	kHome
	kEnd
	kPaste // 괄호 붙여넣기 하나. text 에 내용
	kF     // 기능 키. r 에 번호

	// 아래는 입력 바이트가 아닌 사건이다.
	kResize
	kSignal // r 에 신호 번호
	kDone   // 기다리던 작업이 끝났다
)

type key struct {
	kind keyKind
	r    rune
	text string
	more bool // 같은 읽기에 뒤따르는 입력이 있다(괄호 표시 없는 붙여넣기)
}

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
	maxPaste   = 1 << 20
)

var escKeys = map[string]keyKind{
	"[A": kUp, "[B": kDown, "[C": kRight, "[D": kLeft, "OA": kUp, "OB": kDown, "OC": kRight, "OD": kLeft,
	"[H": kHome, "[F": kEnd, "OH": kHome, "OF": kEnd, "[1~": kHome, "[4~": kEnd, "[7~": kHome, "[8~": kEnd,
	"[3~": kDel, "[5~": kPgUp, "[6~": kPgDn,
}

// fKeys 는 기능 키다: xterm SS3(F1-F4), CSI ~ 꼴, 리눅스 콘솔([[A-[[E).
var fKeys = map[string]rune{
	"OP": 1, "OQ": 2, "OR": 3, "OS": 4, "[[A": 1, "[[B": 2, "[[C": 3, "[[D": 4, "[[E": 5,
	"[11~": 1, "[12~": 2, "[13~": 3, "[14~": 4, "[15~": 5, "[17~": 6, "[18~": 7, "[19~": 8,
	"[20~": 9, "[21~": 10, "[23~": 11, "[24~": 12,
}

func pasted(b []byte) key {
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	return key{kind: kPaste, text: strings.ReplaceAll(s, "\r", "\n")}
}

// decode 는 b 앞의 키 하나를 읽는다. n == 0 이면 입력이 더 필요하다.
// final 은 더 기다려도 오지 않았다는 뜻이며, 이때는 반드시 n > 0 이다.
func decode(b []byte, final bool) (key, int) {
	switch c := b[0]; {
	case c == 0x1b:
		if bytes.HasPrefix(b, []byte(pasteStart)) {
			body := b[len(pasteStart):]
			if i := bytes.Index(body, []byte(pasteEnd)); i >= 0 {
				return pasted(body[:i]), len(pasteStart) + i + len(pasteEnd)
			}
			if final || len(body) > maxPaste {
				return pasted(body), len(b)
			}
			return key{}, 0
		}
		if len(b) == 1 {
			if final {
				return key{kind: kEsc}, 1
			}
			return key{}, 0
		}
		if b[1] != '[' && b[1] != 'O' {
			return key{kind: kEsc}, 1
		}
		start := 2
		if len(b) > 2 && b[1] == '[' && b[2] == '[' {
			start = 3 // 리눅스 콘솔의 F1-F5
		}
		for i := start; i < len(b); i++ {
			if b[i] >= 0x40 && b[i] <= 0x7e {
				seq := string(b[1 : i+1])
				if n := fKeys[seq]; n != 0 {
					return key{kind: kF, r: n}, i + 1
				}
				return key{kind: escKeys[seq]}, i + 1
			}
			if b[i] < 0x20 {
				return key{}, i // 깨진 열
			}
		}
		if final {
			return key{}, len(b)
		}
		return key{}, 0
	case c == '\r':
		if len(b) > 1 && b[1] == '\n' {
			return key{kind: kEnter}, 2
		}
		return key{kind: kEnter}, 1
	case c == '\n':
		return key{kind: kEnter}, 1
	case c == 0x7f || c == 0x08:
		return key{kind: kBack}, 1
	case c == '\t':
		return key{kind: kTab}, 1
	case c == 0x03:
		return key{kind: kCtrlC}, 1
	case c == 0x15:
		return key{kind: kCtrlU}, 1
	case c < 0x20:
		return key{}, 1
	}
	if !utf8.FullRune(b) && !final {
		return key{}, 0
	}
	r, n := utf8.DecodeRune(b)
	if r == utf8.RuneError && n <= 1 {
		return key{}, 1
	}
	return key{kind: kRune, r: r}, n
}

// 터미널 설정·읽기는 internal/term 을 같이 쓴다.
var (
	makeRaw   = tty.MakeRaw
	readInput = tty.ReadInput
	winSize   = tty.WinSize
)
