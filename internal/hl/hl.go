// Package hl 은 터미널 출력 스트림에서 지정한 단어를 고대비 배경색으로 강조한다.
// ANSI 제어열 안쪽은 건드리지 않고, 강조 뒤에는 원래 글자색(SGR)을 되살린다.
package hl

import (
	"bytes"
	"strings"
)

// Palette 는 단어별 강조색 (전경/배경 조합)이다.
var Palette = []string{
	"\x1b[1;30;103m", // 밝은 노랑
	"\x1b[1;30;106m", // 밝은 청록
	"\x1b[1;97;45m",  // 자주
	"\x1b[1;30;102m", // 밝은 초록
	"\x1b[1;97;41m",  // 빨강
	"\x1b[1;97;44m",  // 파랑
	"\x1b[1;30;47m",  // 흰색
	"\x1b[1;30;43m",  // 노랑
}

// Color 는 i 번째 단어의 강조색이다.
func Color(i int) string { return Palette[i%len(Palette)] }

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
	words  []string
	maxLen int
	state  int
	seq    []byte // 진행 중인 제어열
	sgr    string // 현재 적용 중인 SGR (리셋 이후 누적)
	hold   []byte // 청크 끝에서 단어가 잘렸을 수 있어 보류한 바이트
}

// SetWords 는 강조 단어를 바꾼다.
func (f *Filter) SetWords(ws []string) {
	f.words = nil
	f.maxLen = 0
	for _, w := range ws {
		if w == "" {
			continue
		}
		f.words = append(f.words, w)
		if len(w) > f.maxLen {
			f.maxLen = len(w)
		}
	}
}

// Words 는 현재 단어 목록을 돌려준다.
func (f *Filter) Words() []string { return append([]string(nil), f.words...) }

// Active 는 강조할 단어가 있는지 알려준다.
func (f *Filter) Active() bool { return len(f.words) > 0 }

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

// TailKeep 은 끝부분 중 어떤 단어의 앞부분과 같은 가장 긴 길이를 돌려준다.
func (f *Filter) TailKeep(txt []byte) int {
	if len(f.words) == 0 {
		return 0
	}
	max := f.maxLen - 1
	if max > len(txt) {
		max = len(txt)
	}
	for k := max; k > 0; k-- {
		tail := txt[len(txt)-k:]
		for _, w := range f.words {
			if len(w) > k && bytes.HasPrefix([]byte(w), tail) {
				return k
			}
		}
	}
	return 0
}

// EmitText 는 제어열이 없는 글자 구간을 강조해 out 에 쓴다.
func (f *Filter) EmitText(txt []byte, out *bytes.Buffer) {
	if len(f.words) == 0 || len(txt) == 0 {
		out.Write(txt)
		return
	}
	i := 0
	last := 0
	for i < len(txt) {
		best, bi := 0, -1
		for wi, w := range f.words {
			if len(w) > best && len(w) <= len(txt)-i && txt[i] == w[0] && bytes.HasPrefix(txt[i:], []byte(w)) {
				best, bi = len(w), wi
			}
		}
		if bi < 0 {
			i++
			continue
		}
		out.Write(txt[last:i])
		out.WriteString(Color(bi))
		out.Write(txt[i : i+best])
		out.WriteString("\x1b[0m")
		out.WriteString(f.sgr)
		i += best
		last = i
	}
	out.Write(txt[last:])
}

// HighlightString 은 제어열이 없는 짧은 문자열(입력 줄 등)을 강조한다.
func HighlightString(s string, words []string, base string) string {
	if len(words) == 0 {
		return s
	}
	var f Filter
	f.SetWords(words)
	f.sgr = base
	var b bytes.Buffer
	f.EmitText([]byte(s), &b)
	return b.String()
}
