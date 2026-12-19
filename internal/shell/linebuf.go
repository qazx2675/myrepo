package shell

import (
	"strings"
	"unicode"
)

// lineBuf 는 프롬프트 입력 줄의 편집 상태이다 (화면 출력과 분리되어 있어 단위 시험이 쉽다).
type lineBuf struct {
	r    []rune
	cur  int
	kill []rune // Ctrl+K/U/W 로 지운 내용 (Ctrl+Y 로 붙임)
}

func (b *lineBuf) String() string { return string(b.r) }
func (b *lineBuf) set(s string)   { b.r = []rune(s); b.cur = len(b.r) }
func (b *lineBuf) reset()         { b.r = b.r[:0]; b.cur = 0 }

func (b *lineBuf) insert(s string) {
	rs := []rune(s)
	n := make([]rune, 0, len(b.r)+len(rs))
	n = append(n, b.r[:b.cur]...)
	n = append(n, rs...)
	n = append(n, b.r[b.cur:]...)
	b.r = n
	b.cur += len(rs)
}

func (b *lineBuf) backspace() bool {
	if b.cur == 0 {
		return false
	}
	b.r = append(b.r[:b.cur-1], b.r[b.cur:]...)
	b.cur--
	return true
}

func (b *lineBuf) del() bool {
	if b.cur >= len(b.r) {
		return false
	}
	b.r = append(b.r[:b.cur], b.r[b.cur+1:]...)
	return true
}

func (b *lineBuf) left() {
	if b.cur > 0 {
		b.cur--
	}
}
func (b *lineBuf) right() {
	if b.cur < len(b.r) {
		b.cur++
	}
}
func (b *lineBuf) home()       { b.cur = 0 }
func (b *lineBuf) end()        { b.cur = len(b.r) }
func (b *lineBuf) atEnd() bool { return b.cur == len(b.r) }
func isWordRune(r rune) bool   { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
func isSpaceRune(r rune) bool  { return r == ' ' || r == '\t' }
func (b *lineBuf) empty() bool { return len(b.r) == 0 }

func (b *lineBuf) wordLeft() {
	for b.cur > 0 && !isWordRune(b.r[b.cur-1]) {
		b.cur--
	}
	for b.cur > 0 && isWordRune(b.r[b.cur-1]) {
		b.cur--
	}
}

func (b *lineBuf) wordRight() {
	for b.cur < len(b.r) && !isWordRune(b.r[b.cur]) {
		b.cur++
	}
	for b.cur < len(b.r) && isWordRune(b.r[b.cur]) {
		b.cur++
	}
}

// killWordBack 은 Ctrl+W: 커서 앞 공백 단위 단어를 지운다.
func (b *lineBuf) killWordBack() {
	i := b.cur
	for i > 0 && isSpaceRune(b.r[i-1]) {
		i--
	}
	for i > 0 && !isSpaceRune(b.r[i-1]) {
		i--
	}
	b.kill = append([]rune(nil), b.r[i:b.cur]...)
	b.r = append(b.r[:i], b.r[b.cur:]...)
	b.cur = i
}

// killWordAltBack 은 Alt+Backspace: 영숫자 단위로 지운다.
func (b *lineBuf) killWordAltBack() {
	i := b.cur
	for i > 0 && !isWordRune(b.r[i-1]) {
		i--
	}
	for i > 0 && isWordRune(b.r[i-1]) {
		i--
	}
	b.kill = append([]rune(nil), b.r[i:b.cur]...)
	b.r = append(b.r[:i], b.r[b.cur:]...)
	b.cur = i
}

func (b *lineBuf) killToEnd() {
	b.kill = append([]rune(nil), b.r[b.cur:]...)
	b.r = b.r[:b.cur]
}

func (b *lineBuf) killToStart() {
	b.kill = append([]rune(nil), b.r[:b.cur]...)
	b.r = append([]rune(nil), b.r[b.cur:]...)
	b.cur = 0
}

func (b *lineBuf) yank() {
	if len(b.kill) > 0 {
		b.insert(string(b.kill))
	}
}

// currentWord 는 커서가 있는 (공백으로 나눈) 단어와 그 시작 위치, 단어 번호를 돌려준다.
func (b *lineBuf) currentWord() (word string, start int, index int) {
	start = b.cur
	for start > 0 && !isSpaceRune(b.r[start-1]) && !isCmdSep(b.r[start-1]) {
		start--
	}
	word = string(b.r[start:b.cur])
	// 명령 구분자(; | && ||) 뒤에서 몇 번째 단어인지
	seg := string(b.r[:start])
	if i := strings.LastIndexAny(seg, ";|&`("); i >= 0 {
		seg = seg[i+1:]
	}
	index = len(strings.Fields(seg))
	return
}

func isCmdSep(r rune) bool { return r == ';' || r == '|' || r == '&' || r == '`' || r == '(' }

// replaceWord 는 start..cur 를 s 로 바꾼다.
func (b *lineBuf) replaceWord(start int, s string) {
	rs := []rune(s)
	n := make([]rune, 0, len(b.r)+len(rs))
	n = append(n, b.r[:start]...)
	n = append(n, rs...)
	n = append(n, b.r[b.cur:]...)
	b.r = n
	b.cur = start + len(rs)
}

// lastArg 는 명령 줄의 마지막 단어를 돌려준다 (Alt+. 용).
func lastArg(line string) string {
	f := strings.Fields(line)
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}

// firstWord 는 첫 단어를 돌려준다.
func firstWord(line string) string {
	f := strings.Fields(line)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// ghostWord 는 고스트 제안에서 다음 한 단어만 떼어낸다 (Alt+F / Ctrl+→).
func ghostWord(ghost string) string {
	rs := []rune(ghost)
	i := 0
	for i < len(rs) && isSpaceRune(rs[i]) {
		i++
	}
	for i < len(rs) && !isSpaceRune(rs[i]) {
		i++
	}
	return string(rs[:i])
}
