// Package koterm 은 UTF-8 한글 화면을 한글이 안 되는 터미널에 맞게 바꿉니다.
//
//	euckr: EUC-KR(CP949) 터미널. 한글은 CP949 2바이트로, 줄·점·화살표는 폭이 같은 ASCII 로 바꿉니다.
//	ascii: 한글 글꼴이 없는 콘솔. 한글을 로마자로 적고, 늘어난 만큼 뒤의 빈칸을 줄이고 창 끝에서 자릅니다.
package koterm

import (
	_ "embed"
	"sort"
	"strings"
	"unicode/utf8"
)

// 화면 방식 이름 (BIOS_SCREEN 값)
const (
	UTF8  = "utf8"
	EUCKR = "euckr"
	ASCII = "ascii"

	Switch = "switch" // UTF-8 로 바꿀 수 있는 터미널: 쓰는 동안만 바꿔 둔다 (글자는 그대로 보냄). 스스로 잴 때만 나온다
)

// cp949.bin 은 (유니코드 2바이트, CP949 2바이트) 쌍을 유니코드 순으로 늘어놓은 표입니다.
//
//go:embed cp949.bin
var table string

func entry(i int) (u, c uint16) {
	b := table[i*4 : i*4+4]
	return uint16(b[0])<<8 | uint16(b[1]), uint16(b[2])<<8 | uint16(b[3])
}

// ToCP949 는 글자의 CP949 코드입니다.
func ToCP949(r rune) (uint16, bool) {
	n := len(table) / 4
	i := sort.Search(n, func(i int) bool { u, _ := entry(i); return rune(u) >= r })
	if i < n {
		if u, c := entry(i); rune(u) == r {
			return c, true
		}
	}
	return 0, false
}

var back map[uint16]rune // CP949 → 유니코드 (입력 변환을 처음 쓸 때 만듦)

func fromCP949(c uint16) (rune, bool) {
	if back == nil {
		back = make(map[uint16]rune, len(table)/4)
		for i := 0; i < len(table)/4; i++ {
			u, x := entry(i)
			back[x] = rune(u)
		}
	}
	r, ok := back[c]
	return r, ok
}

// marks 는 화면에 쓰는 1칸짜리 기호의 ASCII 모양입니다. EUC-KR 터미널에서는 이 기호들이 2칸이 되어 줄이 어긋나므로 두 방식 모두 바꿉니다.
var marks = map[rune]string{
	'─': "-", '━': "-", '│': "|", '┃': "|", '┌': "+", '┐': "+", '└': "+", '┘': "+", '├': "+", '┤': "+", '┬': "+", '┴': "+", '┼': "+",
	'·': "/", '•': "*", '●': "*", '○': "o", '■': "#", '□': "-", '▶': ">", '◀': "<", '▲': "^", '▼': "v",
	'→': ">", '←': "<", '↑': "^", '↓': "v", '↔': "=", '⇒': ">", '›': ">", '‹': "<", '»': ">", '«': "<",
	'…': "~", '—': "-", '–': "-", '―': "-", '‘': "'", '’': "'", '“': `"`, '”': `"`, '※': "*", '✓': "v", '✔': "v", '✗': "x", '×': "x",
	'≥': ">", '≤': "<", '≠': "!", '±': "~", '°': "'", '\u00a0': " ", '①': "1", '②': "2", '③': "3", '④': "4", '⑤': "5", '⑥': "6",
}

var (
	cho  = []string{"g", "kk", "n", "d", "tt", "r", "m", "b", "pp", "s", "ss", "", "j", "jj", "ch", "k", "t", "p", "h"}
	jung = []string{"a", "ae", "ya", "yae", "eo", "e", "yeo", "ye", "o", "wa", "wae", "oe", "yo", "u", "wo", "we", "wi", "yu", "eu", "ui", "i"}
	jong = []string{"", "k", "k", "k", "n", "n", "n", "t", "l", "k", "m", "l", "l", "l", "p", "l", "m", "p", "p", "t", "t", "ng", "t", "t", "k", "t", "p", "t"}
)

// Roman 은 한글 한 글자의 로마자입니다 (한글이 아니면 "").
func Roman(r rune) string {
	if r < 0xac00 || r > 0xd7a3 {
		return ""
	}
	i := int(r - 0xac00)
	return cho[i/588] + jung[i%588/28] + jong[i%28]
}

func wide(r rune) bool {
	return r >= 0x1100 && (r <= 0x115f || r >= 0x2e80 && r <= 0xa4cf || r >= 0xac00 && r <= 0xd7a3 || r >= 0xf900 && r <= 0xfaff ||
		r >= 0xfe30 && r <= 0xfe4f || r >= 0xff00 && r <= 0xff60 || r >= 0x1f300 && r <= 0x1faff)
}

// Encoder 는 화면으로 나가는 UTF-8 을 바꿉니다. 나뉘어 들어오는 글자와 이스케이프 시퀀스를 이어서 처리합니다.
type Encoder struct {
	Mode  string
	Width func() int // ascii: 창 폭 (넘는 글자는 버림, 0 이면 자르지 않음)

	rest  []byte // 끝까지 오지 않은 글자
	esc   int    // 이스케이프 안: 1 ESC 뒤, 2 CSI, 3 OSC
	debt  int    // ascii: 원래보다 늘어난 칸 수 (뒤의 빈칸에서 갚음)
	space int    // 바로 앞까지 이어진 빈칸 수
	col   int
	width int
}

// Encode 는 b 를 바꾼 바이트를 돌려줍니다.
func (e *Encoder) Encode(b []byte) []byte {
	if len(e.rest) > 0 {
		b = append(e.rest, b...)
		e.rest = nil
	}
	if e.Width != nil {
		e.width = e.Width()
	}
	out := make([]byte, 0, len(b)+len(b)/4)
	for len(b) > 0 {
		if !utf8.FullRune(b) {
			e.rest = append([]byte(nil), b...)
			break
		}
		r, n := utf8.DecodeRune(b)
		if e.esc != 0 {
			out = append(out, b[:n]...)
			e.escape(b[0])
			b = b[n:]
			continue
		}
		if r == utf8.RuneError && n == 1 {
			r = '?'
		}
		out = e.char(out, r)
		b = b[n:]
	}
	return out
}

func (e *Encoder) escape(c byte) {
	switch e.esc {
	case 1:
		switch c {
		case '[':
			e.esc = 2
		case ']':
			e.esc = 3
		case '(', ')':
			e.esc = 4 // 글자 집합 지정: 한 바이트 더
		default:
			e.esc = 0
		}
	case 2:
		if c >= 0x40 && c <= 0x7e {
			e.esc = 0
			if c == 'H' || c == 'f' || c == 'G' { // 커서를 옮기면 새 줄로 봄
				e.col, e.debt, e.space = 0, 0, 0
			}
		}
	case 3:
		if c == 7 || c == '\\' {
			e.esc = 0
		}
	case 4:
		e.esc = 0
	}
}

func (e *Encoder) char(out []byte, r rune) []byte {
	switch {
	case r == 0x1b:
		e.esc = 1
		return append(out, 0x1b)
	case r == '\n' || r == '\r':
		e.col, e.debt, e.space = 0, 0, 0
		return append(out, byte(r))
	case r == 8:
		if e.col > 0 {
			e.col--
		}
		return append(out, 8)
	case r < 0x20:
		return append(out, byte(r))
	}
	if m, ok := marks[r]; ok {
		return e.put(out, m, 1)
	}
	if r < 0x80 {
		if r == ' ' && e.Mode == ASCII && e.debt > 0 && e.space > 0 { // 두 번째 빈칸부터 줄인다
			e.debt--
			return out
		}
		return e.put(out, string(r), 1)
	}
	w := 1
	if wide(r) {
		w = 2
	}
	if e.Mode == ASCII {
		s := Roman(r)
		if s == "" {
			s = strings.Repeat("?", w)
		}
		return e.put(out, s, w)
	}
	if c, ok := ToCP949(r); ok && w == 2 {
		return e.raw(out, []byte{byte(c >> 8), byte(c)}, 2, 2)
	}
	return e.put(out, strings.Repeat("?", w), w)
}

func (e *Encoder) put(out []byte, s string, was int) []byte {
	return e.raw(out, []byte(s), len(s), was)
}

// raw 는 화면에서 w 칸인 b 를 씁니다. was 는 원래 글자의 칸 수입니다.
func (e *Encoder) raw(out, b []byte, w, was int) []byte {
	if len(b) == 1 && b[0] == ' ' {
		e.space++
	} else {
		e.space = 0
	}
	if e.Mode == ASCII {
		if e.debt += w - was; e.debt < 0 {
			e.debt = 0
		}
		if e.width > 0 && e.col+w > e.width {
			if room := e.width - e.col; room > 0 {
				out = append(out, b[:room]...)
			}
			e.col += w
			return out
		}
	}
	e.col += w
	return append(out, b...)
}

// Decoder 는 EUC-KR 터미널에서 친 글자를 UTF-8 로 바꿉니다.
type Decoder struct{ lead byte }

// Decode 는 b 를 바꾼 바이트를 돌려줍니다.
func (d *Decoder) Decode(b []byte) []byte {
	var out []byte
	for _, c := range b {
		switch {
		case d.lead != 0:
			if r, ok := fromCP949(uint16(d.lead)<<8 | uint16(c)); ok {
				out = append(out, string(r)...)
			} else {
				out = append(out, '?')
			}
			d.lead = 0
		case c >= 0x81 && c <= 0xfe:
			d.lead = c
		default:
			out = append(out, c)
		}
	}
	return out
}
