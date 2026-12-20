// Package hl 은 터미널 출력 스트림에서 지정한 단어를 고대비 배경색으로 강조한다.
// ANSI 제어열 안쪽은 건드리지 않고, 강조 뒤에는 원래 글자색(SGR)을 되살린다.
package hl

import (
	"bytes"
	"strings"
)

// MatchColor 는 파이프 필터(명령 | hl 단어)에서 경로가 아닌 단어에 쓰는 강조색이다.
const MatchColor = "\x1b[1;30;103m"

// Item 은 강조할 글자열 하나와 그 색이다.
type Item struct {
	Word  string
	Color string
}

const (
	stGround = iota
	stEsc
	stCSI
	stOSC
	stOSCEsc
	stStr
	stStrEsc
	stCharset
)

// Filter 는 스트림 강조 필터이다. 동시 사용은 호출부가 막는다.
type Filter struct {
	items  []Item
	maxLen int
	// Boundary 가 켜지면 단어 앞뒤가 이름 글자(영숫자 _ - . 와 앞쪽 /)가 아닐 때만 강조한다.
	// 그래서 /root 에서 지정한 auto_setup 이 /tmp/auto_setup 이나 auto_setup_old 에 칠해지지 않는다.
	Boundary bool
	prev     byte // 마지막으로 처리한 일반 글자 (경계 검사용)
	state    int
	seq      []byte // 진행 중인 제어열
	sgr      string // 현재 적용 중인 SGR (리셋 이후 누적)
	hold     []byte // 청크 끝에서 단어가 잘렸을 수 있어 보류한 바이트
}

// SetWords 는 강조 단어를 모두 같은 색(MatchColor)으로 바꾼다.
func (f *Filter) SetWords(ws []string) {
	var items []Item
	for _, w := range ws {
		items = append(items, Item{w, MatchColor})
	}
	f.SetItems(items)
}

// SetItems 는 강조 항목을 바꾼다. 같은 글자열은 처음 것만 쓴다.
func (f *Filter) SetItems(items []Item) {
	f.items = nil
	f.maxLen = 0
	seen := map[string]bool{}
	for _, it := range items {
		if it.Word == "" || seen[it.Word] {
			continue
		}
		seen[it.Word] = true
		f.items = append(f.items, it)
		if len(it.Word) > f.maxLen {
			f.maxLen = len(it.Word)
		}
	}
}

// Sep 는 글자 구간 사이에 탭·줄바꿈 같은 제어 문자가 지나갔음을 알린다 (다음 글자 앞은 경계).
func (f *Filter) Sep() { f.prev = ' ' }

// Items 는 현재 강조 항목을 돌려준다.
func (f *Filter) Items() []Item { return append([]Item(nil), f.items...) }

// Active 는 강조할 단어가 있는지 알려준다.
func (f *Filter) Active() bool { return len(f.items) > 0 }

// InGround 는 제어열 중간이 아닌지 알려준다 (상태바를 끼워 넣어도 되는 시점).
func (f *Filter) InGround() bool { return f.state == stGround && len(f.hold) == 0 }

// Track 은 강조 없이 제어열 상태만 따라간다 (Alt-Screen 동안 사용).
func (f *Filter) Track(p []byte) {
	for _, c := range p {
		f.step(c, nil)
	}
}

// step 은 바이트 하나로 제어열 상태를 진행한다. text 가 nil 이 아니면 일반 글자를 모은다.
func (f *Filter) step(c byte, text *[]byte) (isText bool) {
	switch f.state {
	case stGround:
		if c == 0x1b {
			f.state = stEsc
			f.seq = append(f.seq[:0], c)
			return false
		}
		return true
	case stEsc:
		f.seq = append(f.seq, c)
		switch c {
		case '[':
			f.state = stCSI
		case ']':
			f.state = stOSC
		case 'P', '_', '^', 'X':
			f.state = stStr
		case '(', ')', '*', '+', '#', '%':
			f.state = stCharset
		default:
			f.state = stGround
		}
	case stCSI:
		f.seq = append(f.seq, c)
		if c >= 0x40 && c <= 0x7e {
			if c == 'm' {
				f.trackSGR(f.seq)
			}
			f.state = stGround
		} else if len(f.seq) > 256 {
			f.state = stGround
		}
	case stOSC:
		if c == 0x07 {
			f.state = stGround
		} else if c == 0x1b {
			f.state = stOSCEsc
		}
	case stOSCEsc:
		f.state = stGround
		if c != '\\' {
			f.state = stOSC
		}
	case stStr:
		if c == 0x1b {
			f.state = stStrEsc
		}
	case stStrEsc:
		f.state = stGround
		if c != '\\' {
			f.state = stStr
		}
	case stCharset:
		f.state = stGround
	}
	return false
}

func (f *Filter) trackSGR(seq []byte) {
	p := string(seq[2 : len(seq)-1])
	if p == "" || p == "0" || p == "00" {
		f.sgr = ""
		return
	}
	if strings.HasPrefix(p, "0;") {
		f.sgr = ""
	}
	f.sgr += string(seq)
	if len(f.sgr) > 128 {
		f.sgr = f.sgr[len(f.sgr)-64:]
		if i := strings.Index(f.sgr, "\x1b"); i > 0 {
			f.sgr = f.sgr[i:]
		}
	}
}

// Process 는 p 를 강조해 out 에 붙인다. 단어가 청크 경계에 걸렸을 수 있는 꼬리는 보류한다.
func (f *Filter) Process(p []byte, out *bytes.Buffer) {
	if len(f.hold) > 0 {
		p = append(f.hold, p...)
		f.hold = nil
	}
	start := -1 // 일반 글자 구간 시작
	for i, c := range p {
		was := f.state
		if f.step(c, nil) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			f.EmitText(p[start:i], out)
			start = -1
		}
		_ = was
		out.WriteByte(c)
	}
	if start >= 0 {
		txt := p[start:]
		keep := f.TailKeep(txt)
		f.EmitText(txt[:len(txt)-keep], out)
		if keep > 0 {
			f.hold = append([]byte(nil), txt[len(txt)-keep:]...)
		}
	}
}

// Flush 는 보류한 꼬리를 내보낸다.
func (f *Filter) Flush(out *bytes.Buffer) {
	if len(f.hold) > 0 {
		h := f.hold
		f.hold = nil
		f.EmitText(h, out)
	}
}

// TailKeep 은 끝부분 중 어떤 단어의 앞부분(경계 검사 중이면 단어 전체 포함)과 같은 가장 긴 길이를 돌려준다.
func (f *Filter) TailKeep(txt []byte) int {
	if len(f.items) == 0 {
		return 0
	}
	max := f.maxLen
	if !f.Boundary {
		max--
	}
	if max > len(txt) {
		max = len(txt)
	}
	for k := max; k > 0; k-- {
		tail := txt[len(txt)-k:]
		for _, it := range f.items {
			if (len(it.Word) > k || (f.Boundary && len(it.Word) == k)) && strings.HasPrefix(it.Word, string(tail)) {
				return k
			}
		}
	}
	return 0
}

// nameByte 는 이름(파일·명령)을 이루는 글자인지 본다. 한글 등 UTF-8 바이트도 이름 글자로 본다.
func nameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' || c >= 0x80
}

// matchAt 은 txt[i:] 에서 시작하는 가장 긴 항목을 찾는다. prev 는 txt[i] 바로 앞 글자.
func (f *Filter) matchAt(txt []byte, i int, prev byte) (int, int) {
	best, bi := 0, -1
	for wi, it := range f.items {
		w := it.Word
		if len(w) <= best || len(w) > len(txt)-i || txt[i] != w[0] || string(txt[i:i+len(w)]) != w {
			continue
		}
		if f.Boundary {
			if nameByte(prev) || (prev == '/' && w[0] != '/') {
				continue
			}
			if e := i + len(w); e < len(txt) && nameByte(txt[e]) {
				continue
			}
		}
		best, bi = len(w), wi
	}
	return best, bi
}

// EmitText 는 제어열이 없는 글자 구간을 강조해 out 에 쓴다.
func (f *Filter) EmitText(txt []byte, out *bytes.Buffer) {
	if len(txt) == 0 {
		return
	}
	if len(f.items) == 0 {
		out.Write(txt)
		f.prev = txt[len(txt)-1]
		return
	}
	i := 0
	last := 0
	prev := f.prev
	for i < len(txt) {
		best, bi := f.matchAt(txt, i, prev)
		if bi < 0 {
			prev = txt[i]
			i++
			continue
		}
		out.Write(txt[last:i])
		out.WriteString(f.items[bi].Color)
		out.Write(txt[i : i+best])
		out.WriteString("\x1b[0m")
		out.WriteString(f.sgr)
		i += best
		prev = txt[i-1]
		last = i
	}
	out.Write(txt[last:])
	f.prev = prev
}

// Range 는 글자열 안에서 강조되는 구간(바이트 위치)이다.
type Range struct {
	Start, End int
	Color      string
}

// Ranges 는 제어열이 없는 짧은 글자열(입력 줄 등)에서 강조 구간을 찾는다.
func (f *Filter) Ranges(s string) []Range {
	var out []Range
	txt := []byte(s)
	prev := byte(' ')
	for i := 0; i < len(txt); {
		best, bi := f.matchAt(txt, i, prev)
		if bi < 0 {
			prev = txt[i]
			i++
			continue
		}
		out = append(out, Range{i, i + best, f.items[bi].Color})
		i += best
		prev = txt[i-1]
	}
	return out
}

// HighlightString 은 제어열이 없는 짧은 문자열(입력 줄 등)을 강조한다.
func HighlightString(s string, words []string, base string) string {
	if len(words) == 0 {
		return s
	}
	var f Filter
	f.SetWords(words)
	f.prev = ' '
	f.sgr = base
	var b bytes.Buffer
	f.EmitText([]byte(s), &b)
	return b.String()
}
