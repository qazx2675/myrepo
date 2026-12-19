package shell

import (
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"
)

type keyKind int

const (
	kRune keyKind = iota
	kEnter
	kBackspace
	kTab
	kCtrl // r 에 'a'..'z' 등
	kEsc
	kUp
	kDown
	kLeft
	kRight
	kHome
	kEnd
	kDelete
	kInsert
	kPgUp
	kPgDn
	kFn // n 에 번호
	kAlt
	kAltBackspace
	kCtrlLeft
	kCtrlRight
	kCtrlSpace
	kShiftTab
	kPaste // text 에 붙여넣은 내용
	kUnknown
)

type key struct {
	kind keyKind
	r    rune
	n    int
	text string // kPaste 내용
	raw  string // 원래 바이트 (패스스루용)
}

// keyParser 는 표준입력 바이트를 키 입력으로 바꾼다. 청크 경계에 걸친 조각을 보관한다.
type keyParser struct {
	pend    []byte
	pasting bool
	paste   bytes.Buffer
}

const pasteEnd = "\x1b[201~"

func (p *keyParser) feed(b []byte) []key {
	data := append(p.pend, b...)
	p.pend = nil
	var out []key
	i := 0
	for i < len(data) {
		if p.pasting {
			j := bytes.Index(data[i:], []byte(pasteEnd))
			if j < 0 {
				// 끝 표시 일부가 잘려 있을 수 있으므로 꼬리를 남긴다
				keep := 0
				for k := len(pasteEnd) - 1; k > 0; k-- {
					if bytes.HasSuffix(data[i:], []byte(pasteEnd[:k])) {
						keep = k
						break
					}
				}
				p.paste.Write(data[i : len(data)-keep])
				p.pend = append([]byte(nil), data[len(data)-keep:]...)
				return out
			}
			p.paste.Write(data[i : i+j])
			out = append(out, key{kind: kPaste, text: p.paste.String(), raw: p.paste.String()})
			p.paste.Reset()
			p.pasting = false
			i += j + len(pasteEnd)
			continue
		}
		c := data[i]
		switch {
		case c == 0x1b:
			k, n, incomplete := parseEsc(data[i:])
			if incomplete {
				p.pend = append([]byte(nil), data[i:]...)
				return out
			}
			if k.kind == kUnknown && k.raw == "\x1b[200~" {
				p.pasting = true
				i += n
				continue
			}
			out = append(out, k)
			i += n
		case c == '\r' || c == '\n':
			out = append(out, key{kind: kEnter, raw: string(c)})
			i++
		case c == 0x7f || c == 0x08:
			out = append(out, key{kind: kBackspace, raw: string(c)})
			i++
		case c == '\t':
			out = append(out, key{kind: kTab, raw: "\t"})
			i++
		case c == 0:
			out = append(out, key{kind: kCtrlSpace, raw: "\x00"})
			i++
		case c < 0x20:
			out = append(out, key{kind: kCtrl, r: rune(c + 'a' - 1), raw: string(c)})
			i++
		case c < 0x80:
			out = append(out, key{kind: kRune, r: rune(c), raw: string(c)})
			i++
		default:
			if !utf8.FullRune(data[i:]) {
				if len(data)-i < 4 {
					p.pend = append([]byte(nil), data[i:]...)
					return out
				}
			}
			r, n := utf8.DecodeRune(data[i:])
			out = append(out, key{kind: kRune, r: r, raw: string(data[i : i+n])})
			i += n
		}
	}
	return out
}

// parseEsc 는 ESC 로 시작하는 입력 하나를 해석한다. 시퀀스가 잘렸으면 incomplete.
func parseEsc(d []byte) (key, int, bool) {
	if len(d) == 1 {
		return key{kind: kEsc, raw: "\x1b"}, 1, false
	}
	switch d[1] {
	case '[':
		j := 2
		for j < len(d) && (d[j] < 0x40 || d[j] > 0x7e) {
			j++
		}
		if j >= len(d) {
			if len(d) > 32 {
				return key{kind: kUnknown, raw: string(d)}, len(d), false
			}
			return key{}, 0, true
		}
		raw := string(d[:j+1])
		return csiKey(string(d[2:j]), d[j], raw), j + 1, false
	case 'O':
		if len(d) < 3 {
			return key{}, 0, true
		}
		raw := string(d[:3])
		switch d[2] {
		case 'P', 'Q', 'R', 'S':
			return key{kind: kFn, n: int(d[2]-'P') + 1, raw: raw}, 3, false
		case 'A':
			return key{kind: kUp, raw: raw}, 3, false
		case 'B':
			return key{kind: kDown, raw: raw}, 3, false
		case 'C':
			return key{kind: kRight, raw: raw}, 3, false
		case 'D':
			return key{kind: kLeft, raw: raw}, 3, false
		case 'H':
			return key{kind: kHome, raw: raw}, 3, false
		case 'F':
			return key{kind: kEnd, raw: raw}, 3, false
		}
		return key{kind: kUnknown, raw: raw}, 3, false
	case 0x7f, 0x08:
		return key{kind: kAltBackspace, raw: string(d[:2])}, 2, false
	case 0x1b:
		return key{kind: kEsc, raw: "\x1b"}, 1, false
	}
	r, n := utf8.DecodeRune(d[1:])
	return key{kind: kAlt, r: r, raw: string(d[:1+n])}, 1 + n, false
}

func csiKey(params string, final byte, raw string) key {
	mod := 0
	parts := strings.Split(params, ";")
	if len(parts) > 1 {
		mod, _ = strconv.Atoi(parts[1])
	}
	ctrl := mod == 5 || mod == 6
	alt := mod == 3
	switch final {
	case 'A':
		return key{kind: kUp, raw: raw}
	case 'B':
		return key{kind: kDown, raw: raw}
	case 'C':
		if ctrl || alt {
			return key{kind: kCtrlRight, raw: raw}
		}
		return key{kind: kRight, raw: raw}
	case 'D':
		if ctrl || alt {
			return key{kind: kCtrlLeft, raw: raw}
		}
		return key{kind: kLeft, raw: raw}
	case 'H':
		return key{kind: kHome, raw: raw}
	case 'F':
		return key{kind: kEnd, raw: raw}
	case 'Z':
		return key{kind: kShiftTab, raw: raw}
	case 'P', 'Q', 'R', 'S':
		if params == "1" || strings.HasPrefix(params, "1;") {
			return key{kind: kFn, n: int(final-'P') + 1, raw: raw}
		}
	case '~':
		n, _ := strconv.Atoi(parts[0])
		switch n {
		case 1, 7:
			return key{kind: kHome, raw: raw}
		case 4, 8:
			return key{kind: kEnd, raw: raw}
		case 2:
			return key{kind: kInsert, raw: raw}
		case 3:
			return key{kind: kDelete, raw: raw}
		case 5:
			return key{kind: kPgUp, raw: raw}
		case 6:
			return key{kind: kPgDn, raw: raw}
		case 11, 12, 13, 14, 15:
			return key{kind: kFn, n: n - 10, raw: raw}
		case 17, 18, 19, 20, 21:
			return key{kind: kFn, n: n - 11, raw: raw}
		case 23, 24:
			return key{kind: kFn, n: n - 12, raw: raw}
		}
	}
	return key{kind: kUnknown, raw: raw}
}
