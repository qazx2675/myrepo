package shell

import (
	"strings"
	"unicode"
)

// lineBuf 는 프롬프트 입력 줄의 편집 상태이다 (화면 출력과 분리되어 있어 단위 시험이 쉽다).
type lineBuf struct {
	quoteJoins func(string) bool // 닫지 않은 따옴표 뒤의 내용이 파일 이름의 앞부분인지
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

// splitCommand 는 r 에서 마지막 명령(; | & ` ( 뒤)의 끝난 단어들과, 아직 치고 있는 단어의
// 시작 위치(없으면 len(r))를 돌려준다. 닫힌 따옴표 안이나 \ 뒤의 공백·구분자는 단어를 나누지 않는다.
// 아직 닫지 않은 따옴표는 joins 가 참일 때(그 내용으로 시작하는 파일이 있을 때)만 한 단어로 본다.
// 그 밖에는 gossh -w … "cat /var/<Tab> 처럼 안의 명령을 나눠서 완성한다.
func splitCommand(r []rune, joins func(string) bool) (words []string, start int) {
	begin := -1
	var q rune
	for i := 0; i < len(r); i++ {
		c := r[i]
		if q != 0 {
			if c == q {
				q = 0
			}
			continue
		}
		if isSpaceRune(c) || isCmdSep(c) {
			if begin >= 0 {
				words = append(words, string(r[begin:i]))
				begin = -1
			}
			if isCmdSep(c) {
				words = nil
			}
			continue
		}
		if begin < 0 {
			begin = i
		}
		switch c {
		case '\\':
			i++
		case '"', '\'':
			if strings.ContainsRune(string(r[i+1:]), c) || joins != nil && joins(string(r[i+1:])) {
				q = c
			}
		}
	}
	if begin < 0 {
		return words, len(r)
	}
	return words, begin
}

// quotedFields 는 line 을 csh 처럼 (따옴표·\ 를 지키며) 공백으로 나눠 푼다.
func quotedFields(line string) []string {
	var out []string
	r := []rune(line)
	begin := -1
	var q rune
	add := func(end int) {
		if begin >= 0 {
			out = append(out, unescapeWord(string(r[begin:end])))
			begin = -1
		}
	}
	for i := 0; i < len(r); i++ {
		c := r[i]
		if q != 0 {
			if c == q {
				q = 0
			}
			continue
		}
		if isSpaceRune(c) {
			add(i)
			continue
		}
		if begin < 0 {
			begin = i
		}
		switch c {
		case '\\':
			i++
		case '"', '\'':
			q = c
		}
	}
	add(len(r))
	return out
}

// currentWord 는 커서가 있는 단어와 그 시작 위치, 단어 번호를 돌려준다.
func (b *lineBuf) currentWord() (word string, start int, index int) {
	words, start := splitCommand(b.r[:b.cur], b.quoteJoins)
	return string(b.r[start:b.cur]), start, len(words)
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
