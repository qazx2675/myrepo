// Package vt 는 나눈 칸 하나의 터미널 화면이다 (gosh -split).
//
// internal/screen(save 가 쓰는 것)에서 갈라져 나왔다. 다른 점:
//   - 전체 화면 프로그램(Alt-Screen: vim·less·top)의 화면도 기억한다
//   - 커서·마우스·붙여넣기 모드와 커서 위치를 묻는 물음(DSR·DA)에 대답한다
//   - 칸 안의 gosh 가 보내는 신호(OSC 7717)를 골라 준다
//
// save 가 쓰는 코드는 바꾸지 않으려고 따로 두었다.
package vt

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"gosh/internal/width"
)

const (
	// MaxLines·MaxBytes 를 넘으면 오래된 줄부터 버린다.
	MaxLines = 5000
	MaxBytes = 2 << 20

	maxOSC  = 64 << 10
	maxJoin = 16 << 10 // 접힌 줄을 이어 붙이는 한도
	maxExt  = 4096     // 결합 문자가 붙은 글자를 따로 적는 표의 크기
	extBase = 0x110000
	wideR   = -1 // 두 칸 글자의 오른쪽 칸
)

const (
	Bold = 1 << iota
	Dim
	Italic
	Under
	Blink
	Reverse
	Hide
	Strike
)

// Style 의 색: 0 기본, 1+n 은 256색 n, 1<<24|rgb 는 24비트 색.
type Style struct {
	FG, BG int32
	At     uint8
}

type Cell struct {
	r  rune // 0 = 쓴 적 없는 칸
	st Style
}

type row struct {
	c    []Cell
	wrap bool // 다음 줄로 이어짐 (자동 줄바꿈)
	n    int  // 여기부터 뒤는 쓴 적 없는 칸 (지우기·읽기를 줄인다)
}

type saved struct {
	x, y int
	st   Style
	g0   bool
}

// Screen 은 터미널 하나의 화면이다. 한 고루틴에서만 쓴다.
type Screen struct {
	rows, cols int
	g          []row
	x, y       int
	pend       bool // 마지막 칸에 썼고 다음 글자에서 줄이 바뀐다
	top, bot   int  // 스크롤 영역 [top, bot)
	st         Style
	noWrap     bool
	ins        bool // 끼워 넣기 모드 (IRM)
	origin     bool
	line       bool // G0 이 선 그리기 문자
	sv         saved
	alt        bool
	main       *buffer // Alt-Screen 동안의 원래 화면
	last       rune

	hist  []string
	bytes int
	join  bool // hist 마지막 줄이 다음 줄로 이어짐

	ext []string

	state int
	seq   []byte
	u8    []byte

	dirty bool
	base  int // 버린 줄 수 (줄 번호가 되돌아가지 않게)
	osc   []byte

	// 프로그램이 켠 모드
	HideCursor bool
	AppCursor  bool // ?1
	AppKeypad  bool
	Bracket    bool // ?2004
	Mouse      int  // 0 · 9 · 1000 · 1002 · 1003
	MouseSGR   bool
	Shape      int // DECSCUSR
	Bell       bool
	Printed    int  // 원래 화면에 쓴 글자가 있을 때마다 늘어난다
	Cleared    bool // 화면을 통째로 지웠다 (top 알아보기)
	was        int  // 크기를 바꾸기 전의 줄 수. 프로그램이 화면을 새로 지우면 0
	Gone       int  // 위로 밀려난 화면 줄의 수. 화면 y 번째 줄의 번호는 Gone+y 다
	Wiped      int  // 이 번호보다 앞의 줄은 clear 로 지워졌다

	Reply  func(string) // 프로그램에 보낼 대답
	Signal func(string) // OSC 7717 내용
}

// buffer 는 Alt-Screen 에 들어가며 접어 둔 원래 화면이다.
type buffer struct {
	g    []row
	x, y int
	pend bool
	sv   saved
}

const (
	sGround = iota
	sEsc
	sCSI
	sStr // OSC·DCS 등: 끝날 때까지 버린다
	sStrEsc
	sSet
	sOSC
	sOSCEsc
)

// New 는 빈 화면을 만든다.
func New(rows, cols int) *Screen {
	s := &Screen{}
	s.alloc(rows, cols)
	return s
}

func (s *Screen) alloc(rows, cols int) {
	if rows < 1 {
		rows = 1
	}
	if cols < 2 {
		cols = 2
	}
	s.rows, s.cols = rows, cols
	s.g = make([]row, rows)
	for i := range s.g {
		s.g[i].c = make([]Cell, cols)
	}
	s.top, s.bot = 0, rows
	s.x, s.y, s.pend = 0, 0, false
}

// Reset 은 기억한 줄과 화면을 모두 비운다.
func (s *Screen) Reset() {
	s.alloc(s.rows, s.cols)
	s.base += len(s.hist)
	s.hist, s.bytes, s.join, s.ext = nil, 0, false, nil
	s.alt, s.main = false, nil
	s.st = Style{}
	s.sv = saved{}
	s.dirty = true
}

// Dirty 는 마지막 Clean 뒤로 내용(스크롤 영역 안)이 바뀌었는지 알려준다.
func (s *Screen) Dirty() bool { return s.dirty }

// Clean 은 바뀜 표시를 지운다.
func (s *Screen) Clean() { s.dirty = false }

// ---------------- 읽기 ----------------

// Write 는 터미널로 나간 글자를 읽는다. 제어열과 글자가 중간에 잘려 들어와도 된다.
func (s *Screen) Write(p []byte) {
	for i := 0; i < len(p); {
		c := p[i]
		if s.state != sGround {
			i++
			s.step(c)
			continue
		}
		if len(s.u8) > 0 {
			if c&0xC0 == 0x80 {
				s.u8 = append(s.u8, c)
				i++
				if utf8.FullRune(s.u8) {
					r, _ := utf8.DecodeRune(s.u8)
					s.u8 = s.u8[:0]
					s.put(r)
				}
				continue
			}
			s.u8 = s.u8[:0]
			s.put(utf8.RuneError)
		}
		switch {
		case c == 0x1b:
			s.state = sEsc
			i++
		case c < 0x20 || c == 0x7f:
			s.ctl(c)
			i++
		case c < 0x80:
			j := i + 1
			for j < len(p) && p[j] >= 0x20 && p[j] < 0x7f {
				j++
			}
			s.ascii(p[i:j])
			i = j
		default:
			if !utf8.FullRune(p[i:]) {
				s.u8 = append(s.u8[:0], p[i:]...)
				return
			}
			r, n := utf8.DecodeRune(p[i:])
			s.put(r)
			i += n
		}
	}
}

func (s *Screen) step(c byte) {
	switch s.state {
	case sEsc:
		s.state = sGround
		switch c {
		case '[':
			s.state, s.seq = sCSI, s.seq[:0]
		case ']':
			s.state, s.osc = sOSC, s.osc[:0]
		case 'P', '_', '^', 'X':
			s.state = sStr
		case '(', ')', '*', '+', '#', '%', ' ':
			s.state, s.seq = sSet, append(s.seq[:0], c)
		case 0x1b:
			s.state = sEsc
		case '7':
			s.sv = s.cur()
		case '8':
			s.setCur(s.sv)
		case 'D':
			s.lf()
		case 'E':
			s.x, s.pend = 0, false
			s.lf()
		case 'M':
			s.ri()
		case '=':
			s.AppKeypad = true
		case '>':
			s.AppKeypad = false
		case 'c':
			s.leaveAlt()
			s.HideCursor, s.AppCursor, s.AppKeypad, s.Bracket, s.Mouse, s.MouseSGR, s.Shape = false, false, false, false, 0, false, 0
			s.keepScreen()
			s.top, s.bot, s.st, s.noWrap, s.origin, s.line, s.ins = 0, s.rows, Style{}, false, false, false, false
			s.x, s.y, s.pend = 0, 0, false
		}
	case sSet:
		s.state = sGround
		if s.seq[0] == '(' {
			s.line = c == '0'
		}
	case sCSI:
		switch {
		case c >= 0x40 && c <= 0x7e:
			s.state = sGround
			s.csi(c)
		case c == 0x1b:
			s.state = sEsc
		case c < 0x20:
			s.ctl(c)
		case len(s.seq) < 256:
			s.seq = append(s.seq, c)
		default:
			s.state = sGround
		}
	case sOSC:
		if c == 0x07 {
			s.endOSC()
		} else if c == 0x1b {
			s.state = sOSCEsc
		} else if len(s.osc) < maxOSC {
			s.osc = append(s.osc, c)
		}
	case sOSCEsc:
		if c == '\\' {
			s.endOSC()
		} else {
			s.state = sEsc
			s.step(c)
		}
	case sStr:
		if c == 0x07 {
			s.state = sGround
		} else if c == 0x1b {
			s.state = sStrEsc
		}
	case sStrEsc:
		s.state = sStr
		if c == '\\' {
			s.state = sGround
		} else if c == 0x1b {
			s.state = sStrEsc
		}
	}
}

func (s *Screen) endOSC() {
	s.state = sGround
	if b := string(s.osc); strings.HasPrefix(b, SignalPrefix) && s.Signal != nil {
		s.Signal(b[len(SignalPrefix):])
	}
	s.osc = s.osc[:0]
}

// SignalPrefix 는 칸 안의 gosh 가 바깥에 보내는 신호의 머리이다.
const SignalPrefix = "7717;"

func (s *Screen) ctl(c byte) {
	switch c {
	case 0x07:
		s.Bell = true
	case '\n', '\v', '\f':
		s.lf()
	case '\r':
		s.x, s.pend = 0, false
	case '\b':
		if s.x > 0 && !s.pend {
			s.x--
		}
		s.pend = false
	case '\t':
		if s.pend {
			return
		}
		s.x = (s.x/8 + 1) * 8
		if s.x >= s.cols {
			s.x = s.cols - 1
		}
		s.pend = false
	}
}

func (s *Screen) cur() saved { return saved{s.x, s.y, s.st, s.line} }

func (s *Screen) setCur(v saved) {
	s.x, s.y, s.st, s.line, s.pend = clamp(v.x, 0, s.cols-1), clamp(v.y, 0, s.rows-1), v.st, v.g0, false
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (s *Screen) touch(y int) {
	if y < s.bot {
		s.dirty = true
	}
}

func (s *Screen) lf() {
	s.pend = false
	if s.y == s.bot-1 {
		s.up(s.top, 1)
	} else if s.y < s.rows-1 {
		s.y++
	}
}

func (s *Screen) ri() {
	s.pend = false
	if s.y == s.top {
		s.down(s.top, 1)
	} else if s.y > 0 {
		s.y--
	}
}

// up 은 [from, bot) 을 n 줄 올린다. 화면 첫 줄부터 밀리면 기억한다.
func (s *Screen) up(from, n int) {
	if from >= s.bot {
		return
	}
	n = clamp(n, 0, s.bot-from)
	for ; n > 0; n-- {
		if from == 0 && !s.alt {
			s.push(&s.g[0])
		}
		r := s.g[from]
		copy(s.g[from:s.bot-1], s.g[from+1:s.bot])
		s.g[s.bot-1] = r
		s.blank(s.bot - 1)
	}
	s.dirty = true
}

func (s *Screen) down(from, n int) {
	if from >= s.bot {
		return
	}
	n = clamp(n, 0, s.bot-from)
	for ; n > 0; n-- {
		r := s.g[s.bot-1]
		copy(s.g[from+1:s.bot], s.g[from:s.bot-1])
		s.g[from] = r
		s.blank(from)
	}
	s.dirty = true
}

func (s *Screen) blank(y int) { s.erase(y, 0, s.cols) }

func (s *Screen) erase(y, a, b int) {
	if y < 0 || y >= s.rows {
		return
	}
	c := s.g[y].c
	b = clamp(b, 0, s.cols)
	if a < b {
		s.split(y, a)
		if b < s.cols {
			s.split(y, b)
		}
	}
	r := &s.g[y]
	if e := (Cell{st: Style{BG: s.st.BG}}); e != (Cell{}) {
		for i := a; i < b; i++ {
			c[i] = e
		}
		r.n = max(r.n, b)
	} else {
		if m := min(b, r.n); a < m {
			z := c[a:m]
			for i := range z {
				z[i] = Cell{}
			}
		}
		if b >= r.n && a < r.n {
			r.n = a
		}
	}
	if b == s.cols && a < b {
		s.g[y].wrap = false
	}
	s.touch(y)
}

// split 은 x 가 두 칸 글자의 가운데를 가르면 그 글자를 지운다.
func (s *Screen) split(y, x int) {
	c := s.g[y].c
	if x > 0 && x < s.cols && c[x].r == wideR {
		c[x-1].r, c[x].r = ' ', ' '
	}
}

// open 은 커서 자리에 빈 칸 n 개를 끼워 넣는다. 밀려난 글자는 줄 끝에서 사라진다.
func (s *Screen) open(n int) {
	c := s.g[s.y].c
	s.split(s.y, s.x)
	s.split(s.y, s.cols-n)
	copy(c[s.x+n:], c[s.x:s.cols-n])
	for i := s.x; i < s.x+n; i++ {
		c[i] = Cell{st: Style{BG: s.st.BG}}
	}
	s.g[s.y].wrap, s.g[s.y].n = false, s.cols
	s.touch(s.y)
}

// ---------------- 글자 ----------------

func (s *Screen) ascii(b []byte) {
	s.last = rune(b[len(b)-1])
	s.Printed++
	if s.line || s.ins {
		for _, c := range b {
			s.put(rune(c))
		}
		return
	}
	for len(b) > 0 {
		if s.pend {
			s.wrapLine()
		}
		n := s.cols - s.x
		if n > len(b) {
			n = len(b)
		}
		c := s.g[s.y].c
		if c[s.x].r == wideR {
			s.split(s.y, s.x)
		}
		if s.x+n < s.cols && c[s.x+n].r == wideR {
			s.split(s.y, s.x+n)
		}
		dst := c[s.x : s.x+n]
		for i := range dst {
			dst[i] = Cell{rune(b[i]), s.st}
		}
		if s.g[s.y].n < s.x+n {
			s.g[s.y].n = s.x + n
		}
		s.touch(s.y)
		s.x += n
		b = b[n:]
		if s.x == s.cols {
			s.x--
			if s.noWrap {
				if len(b) > 0 { // 줄바꿈을 끄면 마지막 칸에 덮어쓴다
					c[s.x] = Cell{rune(b[len(b)-1]), s.st}
				}
				return
			}
			s.pend = true
		}
	}
}

func (s *Screen) wrapLine() {
	s.g[s.y].wrap = true
	s.x = 0
	s.lf()
}

// 선 그리기 문자 (ESC ( 0): ` a … ~
var lineChars = []rune("◆▒␉␌␍␊°±␤␋┘┐┌└┼⎺⎻─⎼⎽├┤┴┬│≤≥π≠£·")

func (s *Screen) put(r rune) {
	if s.line && r >= 0x60 && r <= 0x7e {
		r = lineChars[r-0x60]
	}
	if r >= 0x80 && r < 0xa0 {
		return
	}
	s.last = r
	s.Printed++
	w := width.Rune(r)
	if w == 0 {
		s.combine(r)
		return
	}
	if s.pend || w == 2 && s.x == s.cols-1 {
		if s.noWrap {
			if w == 2 {
				return
			}
		} else {
			if !s.pend { // 두 칸 글자가 마지막 한 칸에 안 들어감
				s.erase(s.y, s.x, s.cols)
			}
			s.wrapLine()
		}
	}
	c := s.g[s.y].c
	if s.ins {
		s.open(w)
	}
	s.split(s.y, s.x)
	s.split(s.y, s.x+w)
	c[s.x] = Cell{r, s.st}
	if w == 2 {
		c[s.x+1] = Cell{wideR, s.st}
	}
	s.g[s.y].n = max(s.g[s.y].n, s.x+w)
	s.touch(s.y)
	s.x += w
	if s.x >= s.cols {
		s.x, s.pend = s.cols-1, !s.noWrap
	}
}

// combine 은 폭이 없는 글자(결합 문자, 풀어 쓴 한글의 모음·받침)를 앞 글자에 붙인다.
func (s *Screen) combine(r rune) {
	x := s.x - 1
	if s.pend {
		x = s.x
	}
	c := s.g[s.y].c
	if x > 0 && c[x].r == wideR {
		x--
	}
	if x < 0 || c[x].r <= 0 || len(s.ext) >= maxExt {
		return
	}
	t := s.text(c[x].r)
	if len(t) > 32 {
		return
	}
	s.ext = append(s.ext, t+string(r))
	c[x].r = extBase + rune(len(s.ext)-1)
	s.touch(s.y)
}

func (s *Screen) text(r rune) string {
	if r >= extBase {
		return s.ext[r-extBase]
	}
	return string(r)
}

// ---------------- 제어열 ----------------

func (s *Screen) csi(f byte) {
	b := string(s.seq)
	var priv byte
	if b != "" && b[0] >= '<' && b[0] <= '?' {
		priv, b = b[0], b[1:]
	}
	if f == 'm' {
		if priv == 0 {
			s.sgr(b)
		}
		return
	}
	if i := strings.IndexFunc(b, func(r rune) bool { return r >= 0x20 && r < 0x30 }); i >= 0 {
		if f == 'q' && b[i:] == " " { // DECSCUSR
			s.Shape, _ = strconv.Atoi(b[:i])
			s.Shape = clamp(s.Shape, 0, 6)
			s.dirty = true
		}
		if f == 'p' && b[i:] == "!" { // DECSTR
			s.top, s.bot, s.st, s.noWrap, s.origin, s.line, s.ins = 0, s.rows, Style{}, false, false, false, false
		}
		return
	}
	var ps []int
	for _, v := range strings.Split(b, ";") {
		n, _ := strconv.Atoi(v)
		ps = append(ps, clamp(n, 0, 1<<20))
	}
	p := func(i, def int) int {
		if i < len(ps) && ps[i] > 0 {
			return ps[i]
		}
		return def
	}
	if priv == '?' {
		if f == 'h' || f == 'l' {
			for _, n := range ps {
				s.mode(n, f == 'h')
			}
		}
		return
	}
	if s.Reply != nil {
		switch {
		case priv == 0 && f == 'n' && ps[0] == 5:
			s.Reply("\x1b[0n")
		case priv == 0 && f == 'n' && ps[0] == 6:
			y := s.y
			if s.origin {
				y -= s.top
			}
			s.Reply("\x1b[" + strconv.Itoa(y+1) + ";" + strconv.Itoa(s.x+1) + "R")
		case priv == 0 && f == 'c' && ps[0] == 0:
			s.Reply("\x1b[?62;c") // GNOME Terminal(RHEL 8)과 같은 대답
		case priv == '>' && f == 'c' && ps[0] == 0:
			s.Reply("\x1b[>1;5202;0c")
		}
	}
	if priv != 0 {
		return
	}
	n := p(0, 1)
	// 마지막 칸까지 쓰고 줄바꿈을 기다리는 동안 커서는 그 글자 뒤에 있다 (GNOME Terminal·tmux): 그 글자는 지우지 않는다
	ex := s.x
	if s.pend {
		ex = s.cols
	}
	switch f {
	case 'A', 'F':
		lim := 0
		if s.y >= s.top {
			lim = s.top
		}
		s.moveTo(s.x, clamp(s.y-n, lim, s.rows-1))
		if f == 'F' {
			s.x = 0
		}
	case 'B', 'e', 'E':
		lim := s.rows - 1
		if s.y < s.bot {
			lim = s.bot - 1
		}
		s.moveTo(s.x, clamp(s.y+n, 0, lim))
		if f == 'E' {
			s.x = 0
		}
	case 'C', 'a':
		s.moveTo(s.x+n, s.y)
	case 'D':
		s.moveTo(ex-n, s.y)
	case 'G', '`':
		s.moveTo(n-1, s.y)
	case 'd':
		s.goRow(s.x, n-1)
	case 'H', 'f':
		s.goRow(p(1, 1)-1, n-1)
	case 'J':
		s.ed(ps[0], ex)
	case 'K':
		switch ps[0] {
		case 0:
			s.erase(s.y, ex, s.cols)
		case 1:
			s.erase(s.y, 0, s.x+1)
		case 2:
			s.erase(s.y, 0, s.cols)
		}
	case 'X':
		s.erase(s.y, ex, ex+n)
	case '@', 'P':
		c := s.g[s.y].c
		n = clamp(n, 0, s.cols-s.x)
		if f == '@' {
			s.open(n)
		} else {
			s.split(s.y, s.x)
			s.split(s.y, s.x+n)
			copy(c[s.x:], c[s.x+n:])
			for i := s.cols - n; i < s.cols; i++ {
				c[i] = Cell{st: Style{BG: s.st.BG}}
			}
			s.g[s.y].wrap, s.g[s.y].n = false, s.cols
			s.touch(s.y)
		}
	case 'L', 'M':
		if s.y < s.top || s.y >= s.bot {
			return
		}
		if f == 'L' {
			s.down(s.y, n)
		} else if s.y == 0 && !s.alt {
			// 첫 줄에서 지운 줄은 스크롤백으로 가지 않는다
			for i := 0; i < clamp(n, 0, s.bot); i++ {
				r := s.g[0]
				copy(s.g[:s.bot-1], s.g[1:s.bot])
				s.g[s.bot-1] = r
				s.blank(s.bot - 1)
			}
		} else {
			s.up(s.y, n)
		}
		s.x, s.pend = 0, false
	case 'S':
		s.up(s.top, n)
	case 'T':
		s.down(s.top, n)
	case 'b':
		if s.last > 0 {
			for i := 0; i < clamp(n, 0, s.cols*s.rows); i++ {
				s.put(s.last)
			}
		}
	case 'r':
		t, b := p(0, 1)-1, clamp(p(1, s.rows), 1, s.rows)
		if t == 0 && b == s.was { // 커지기 전의 화면 전체: 크기가 바뀐 것을 프로그램이 아직 모른다
			b = s.rows
		}
		if t >= b-1 {
			t, b = 0, s.rows
		}
		s.top, s.bot = t, b
		s.goRow(0, 0)
	case 'h', 'l':
		for _, n := range ps {
			if n == 4 { // IRM: 글자를 끼워 넣는다
				s.ins = f == 'h'
			}
		}
	case 's':
		s.sv = s.cur()
	case 'u':
		s.setCur(s.sv)
	}
}

func (s *Screen) enterAlt() {
	if s.alt {
		return
	}
	s.main = &buffer{s.g, s.x, s.y, s.pend, s.sv}
	hist, join, bytes, ext, x, y, top, bot := s.hist, s.join, s.bytes, s.ext, s.x, s.y, s.top, s.bot
	s.alloc(s.rows, s.cols)
	s.top, s.bot = top, bot // 스크롤 영역은 두 화면이 함께 쓴다 (xterm 과 같음)
	s.hist, s.join, s.bytes, s.ext = hist, join, bytes, ext
	s.x, s.y = x, y
	s.alt, s.dirty = true, true
}

func (s *Screen) leaveAlt() {
	if !s.alt {
		return
	}
	m := s.main
	s.g, s.x, s.y, s.pend, s.sv = m.g, m.x, m.y, m.pend, m.sv
	s.main, s.alt, s.dirty = nil, false, true
}

// Alt 는 전체 화면 프로그램이 떠 있는지 알려준다.
func (s *Screen) Alt() bool { return s.alt }

// Size 는 줄 수와 칸 수다.
func (s *Screen) Size() (rows, cols int) { return s.rows, s.cols }

// Cursor 는 커서 자리다.
func (s *Screen) Cursor() (x, y int) { return s.x, s.y }

func (s *Screen) moveTo(x, y int) {
	s.x, s.y, s.pend = clamp(x, 0, s.cols-1), clamp(y, 0, s.rows-1), false
}

func (s *Screen) goRow(x, y int) {
	if s.origin {
		y = clamp(y+s.top, s.top, s.bot-1)
	}
	s.moveTo(x, y)
}

func (s *Screen) ed(n, x int) {
	switch n {
	case 0:
		if s.y == 0 && x == 0 {
			s.Cleared, s.was = true, 0
		}
		s.erase(s.y, x, s.cols)
		for y := s.y + 1; y < s.rows; y++ {
			s.blank(y)
		}
	case 1:
		for y := 0; y < s.y; y++ {
			s.blank(y)
		}
		s.erase(s.y, 0, s.x+1)
	case 2:
		s.Cleared, s.was = true, 0
		if s.alt {
			for y := range s.g {
				s.blank(y)
			}
		} else {
			s.keepScreen()
		}
	case 3: // clear 가 보내는 "스크롤백까지 지우기": 터미널에서 못 보게 된 것은 여기서도 버린다
		if !s.alt {
			s.base += len(s.hist)
			s.hist, s.bytes, s.join = nil, 0, false
			s.Wiped, s.dirty = s.Gone, true
		}
	}
}

// keepScreen 은 화면을 비우기 전에 지금 내용을 기억한다 (GNOME Terminal 이 스크롤백으로 넘기는 것과 같다).
func (s *Screen) keepScreen() {
	end := s.used()
	for y := 0; y < end; y++ {
		s.push(&s.g[y])
	}
	s.join = false
	for y := range s.g {
		s.blank(y)
	}
}

// used 는 스크롤 영역 안에서 글자가 있는 마지막 줄 다음 번호다.
func (s *Screen) used() int {
	end := s.shown()
	for end > 0 && len(s.enc(&s.g[end-1])) == 0 {
		end--
	}
	return end
}

// shown 은 내용으로 치는 줄 수다. 화면 맨 위부터 시작하는 스크롤 영역 아래는 상태창이므로 뺀다.
func (s *Screen) shown() int {
	if s.top == 0 {
		return s.bot
	}
	return s.rows
}

func (s *Screen) mode(n int, on bool) {
	switch n {
	case 6:
		s.origin = on
		s.goRow(0, 0) // 커서는 처음 자리로 간다
	case 7:
		s.noWrap = !on
		if s.noWrap {
			s.pend = false
		}
	case 1:
		s.AppCursor = on
	case 25:
		s.HideCursor = !on
	case 2004:
		s.Bracket = on
	case 9, 1000, 1002, 1003:
		if on {
			s.Mouse = n
		} else {
			s.Mouse = 0
		}
	case 1006:
		s.MouseSGR = on
	case 47, 1047, 1049:
		if on {
			s.enterAlt()
		} else {
			s.leaveAlt()
		}
	case 1048:
		if on {
			s.sv = s.cur()
		} else {
			s.setCur(s.sv)
		}
	}
}

func (s *Screen) sgr(b string) {
	fs := strings.Split(b, ";")
	for i := 0; i < len(fs); i++ {
		f := fs[i]
		if j := strings.IndexByte(f, ':'); j >= 0 {
			sub := strings.Split(f, ":")
			if sub[0] == "38" || sub[0] == "48" {
				if len(sub) == 6 && sub[1] == "2" { // 38:2:<색공간>:r:g:b
					sub = append(sub[:2], sub[3:]...)
				}
				s.color(sub, 0)
				continue
			}
			f = sub[0]
			if f == "4" && sub[1] == "0" {
				f = "24"
			}
		}
		n, _ := strconv.Atoi(f)
		switch {
		case n == 0:
			s.st = Style{}
		case n >= 1 && n <= 5:
			s.st.At |= 1 << (n - 1)
		case n >= 7 && n <= 9:
			s.st.At |= 1 << (n - 2)
		case n == 21:
			s.st.At |= Under
		case n == 22:
			s.st.At &^= Bold | Dim
		case n >= 23 && n <= 25:
			s.st.At &^= 1 << (n - 21)
		case n >= 27 && n <= 29:
			s.st.At &^= 1 << (n - 22)
		case n >= 30 && n <= 37:
			s.st.FG = int32(n-30) + 1
		case n >= 40 && n <= 47:
			s.st.BG = int32(n-40) + 1
		case n >= 90 && n <= 97:
			s.st.FG = int32(n-90) + 9
		case n >= 100 && n <= 107:
			s.st.BG = int32(n-100) + 9
		case n == 39:
			s.st.FG = 0
		case n == 49:
			s.st.BG = 0
		case n == 38 || n == 48:
			i += s.color(fs, i)
		}
	}
}

// color 는 fs[i] 가 38·48 일 때 색을 읽고, 더 쓴 항목 수를 돌려준다.
func (s *Screen) color(fs []string, i int) int {
	at := func(k int) int32 {
		if i+k >= len(fs) {
			return 0
		}
		n, _ := strconv.Atoi(fs[i+k])
		return int32(clamp(n, 0, 255))
	}
	var c int32
	var used int
	switch at(1) {
	case 5:
		c, used = at(2)+1, 2
	case 2:
		c, used = 1<<24|at(2)<<16|at(3)<<8|at(4), 4
	default:
		return 1
	}
	if fs[i] == "38" {
		s.st.FG = c
	} else {
		s.st.BG = c
	}
	return used
}

// ---------------- 줄로 바꾸기 ----------------

func (st Style) seq(b []byte) []byte {
	b = append(b, "\x1b[0"...)
	for i, n := range [8]byte{'1', '2', '3', '4', '5', '7', '8', '9'} {
		if st.At&(1<<i) != 0 {
			b = append(b, ';', n)
		}
	}
	col := func(c int32, base int) {
		switch {
		case c == 0:
		case c >= 1<<24:
			b = append(b, ';')
			b = strconv.AppendInt(b, int64(base+8), 10)
			b = append(b, ";2;"...)
			b = strconv.AppendInt(b, int64(c>>16&255), 10)
			b = append(b, ';')
			b = strconv.AppendInt(b, int64(c>>8&255), 10)
			b = append(b, ';')
			b = strconv.AppendInt(b, int64(c&255), 10)
		case c <= 8:
			b = append(b, ';')
			b = strconv.AppendInt(b, int64(base)+int64(c-1), 10)
		case c <= 16:
			b = append(b, ';')
			b = strconv.AppendInt(b, int64(base+60)+int64(c-9), 10)
		default:
			b = append(b, ';')
			b = strconv.AppendInt(b, int64(base+8), 10)
			b = append(b, ";5;"...)
			b = strconv.AppendInt(b, int64(c-1), 10)
		}
	}
	col(st.FG, 30)
	col(st.BG, 40)
	return append(b, 'm')
}

// enc 는 한 줄을 글자와 색으로 바꾼다. 뒤쪽 빈칸은 버린다.
func (s *Screen) enc(r *row) string {
	n := r.n
	for n > 0 {
		c := &r.c[n-1]
		if c.st.BG != 0 || c.st.At&(Under|Reverse|Strike) != 0 && c.r != 0 || c.r != 0 && (c.r != ' ' || r.wrap) {
			break
		}
		n--
	}
	if n == 0 {
		return ""
	}
	b := make([]byte, 0, n+16)
	var cur Style
	for i := 0; i < n; i++ {
		c := &r.c[i]
		if c.r == wideR {
			continue
		}
		if c.st != cur {
			cur = c.st
			b = cur.seq(b)
		}
		switch {
		case c.r == 0:
			b = append(b, ' ')
		case c.r < 0x80:
			b = append(b, byte(c.r))
		case c.r >= extBase:
			b = append(b, s.ext[c.r-extBase]...)
		default:
			b = utf8.AppendRune(b, c.r)
		}
	}
	if cur != (Style{}) {
		b = append(b, "\x1b[0m"...)
	}
	return string(b)
}

func (s *Screen) push(r *row) {
	s.Gone++
	l := s.enc(r)
	if r.wrap { // 탭 뒤에서 접힌 줄: 빈칸도 채워야 다시 접을 때 같은 자리에서 접힌다
		n := len(r.c)
		for n > 0 && r.c[n-1].r == 0 {
			n--
		}
		if k := len(r.c) - 1 - n; k > 0 {
			l += strings.Repeat(" ", k)
		}
	}
	if n := len(s.hist); s.join && n > 0 && len(s.hist[n-1])+len(l) < maxJoin {
		s.hist[n-1] += l
	} else {
		s.hist = append(s.hist, l)
		s.bytes += 16
	}
	s.bytes += len(l)
	s.join = r.wrap
	s.trim()
}

func (s *Screen) trim() {
	// 한 줄마다 당기지 않고 여유를 두었다가 한꺼번에 버린다
	if len(s.hist) <= MaxLines+MaxLines/4 && s.bytes <= MaxBytes+MaxBytes/4 {
		return
	}
	i := 0
	for len(s.hist)-i > MaxLines || s.bytes > MaxBytes {
		s.bytes -= len(s.hist[i]) + 16
		i++
	}
	s.base += i
	s.hist = append(make([]string, 0, MaxLines+MaxLines/4+1), s.hist[i:]...)
}

// LineNo 는 커서가 있는 (이어 붙인) 줄의 번호다. 줄이 버려져도 되돌아가지 않는다.
func (s *Screen) LineNo() int {
	g, y := s.g, s.y
	if s.alt {
		g, y = s.main.g, s.main.y
	}
	n, join := s.base+len(s.hist), s.join
	if join {
		n--
	}
	for i := 0; i < y; i++ {
		if !g[i].wrap {
			n++
		}
	}
	return n
}

// Since 는 번호가 from 인 줄부터 커서 줄 앞까지다. tail 이면 커서 줄도 넣는다. 접힌 줄은 한 줄로 이어진다.
func (s *Screen) Since(from int, tail bool) []string {
	g, cy := s.g, s.y
	if s.alt {
		g, cy = s.main.g, s.main.y
	}
	if tail {
		cy++
	}
	n := s.base + len(s.hist)
	var out []string
	if i := clamp(from-s.base, 0, len(s.hist)); i < len(s.hist) {
		out = append(out, s.hist[i:]...)
	}
	join := s.join
	for y := 0; y < cy && y < len(g); y++ {
		l := s.enc(&g[y])
		switch {
		case !join:
			n++
			if n > from {
				out = append(out, l)
			}
		case n > from && len(out) > 0 && len(out[len(out)-1])+len(l) < maxJoin:
			out[len(out)-1] += l
		}
		join = g[y].wrap
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// Preload 는 지난 화면을 기억한 줄 앞에 넣는다 (gosh -split -r).
func (s *Screen) Preload(lines []string) {
	for _, l := range lines {
		l = Sanitize(l)
		s.hist = append(s.hist, l)
		s.bytes += len(l) + 16
	}
	s.join = false
	s.trim()
}

// Back 은 화면 위로 밀려난 줄을 지금 폭으로 접어 아래에서부터 n 줄까지 돌려준다 (위가 오래된 줄).
func (s *Screen) Back(n int) [][]Cell {
	l, _ := s.back(n)
	return l
}

func (s *Screen) back(n int) ([][]Cell, []bool) {
	var rev [][]Cell
	var wrap []bool
	s.Above(n, func(c []Cell, w bool) { rev, wrap = append(rev, c), append(wrap, w) })
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
		wrap[i], wrap[j] = wrap[j], wrap[i]
	}
	return rev, wrap
}

// Above 는 밀려난 줄을 아래에서 위로 n 줄까지 하나씩 넘겨준다 (길어도 한꺼번에 기억하지 않는다).
func (s *Screen) Above(n int, f func(c []Cell, wrap bool)) {
	for i := len(s.hist) - 1; i >= 0 && n > 0; i-- {
		l := s.hist[i]
		t := New(len(l)/s.cols+2, s.cols)
		t.ext = s.ext
		t.Write([]byte(l))
		s.ext = t.ext
		for y := t.y; y >= 0 && n > 0; y-- {
			f(t.g[y].c, t.g[y].wrap || y == t.y && s.join && i == len(s.hist)-1)
			n--
		}
	}
}

// Row 는 화면 y 번째 줄의 칸과, 다음 줄로 이어지는지이다.
func (s *Screen) Row(y int) ([]Cell, bool) { return s.g[y].c, s.g[y].wrap }

// ---------------- 크기 변경 ----------------

// Resize 는 창 크기가 바뀐 것을 따라간다. reflow 는 터미널이 긴 줄을 새 폭으로 다시 접는지이다.
// 터미널마다 옮기는 방식이 조금씩 다르므로, 내용이 빠지지 않는 쪽으로 맞춘다.
func (s *Screen) Resize(rows, cols int, reflow bool) {
	if rows < 1 || cols < 2 || rows == s.rows && cols == s.cols {
		return
	}
	defer func(n int) { s.was = n }(s.rows)
	if s.alt {
		// 원래 화면은 접어 다시 맞추고, 전체 화면 프로그램의 화면은 자르거나 늘리기만 한다 (프로그램이 다시 그린다)
		ag, ax, ay, asv := s.g, s.x, s.y, s.sv
		s.leaveAlt()
		s.Resize(rows, cols, reflow)
		s.enterAlt()
		for y := 0; y < rows && y < len(ag); y++ {
			n := copy(s.g[y].c, ag[y].c)
			if n < len(ag[y].c) && ag[y].c[n].r == wideR {
				s.g[y].c[n-1] = Cell{}
			}
			s.g[y].n = n
		}
		s.x, s.y, s.sv = clamp(ax, 0, cols-1), clamp(ay, 0, rows-1), asv
		return
	}
	cy, cx := s.y, s.x
	old := s.g
	end := s.used()
	if cy >= end {
		end = cy + 1
	}
	if end > len(old) {
		end = len(old)
	}
	var out []row
	ny, nx := 0, cx
	if !reflow || cols == s.cols {
		for y := 0; y < end; y++ {
			c := make([]Cell, cols)
			copy(c, old[y].c)
			if cols < s.cols && old[y].c[cols].r == wideR {
				c[cols-1] = Cell{}
			}
			out = append(out, row{c, old[y].wrap && cols == s.cols, cols})
		}
		ny = cy
	} else {
		for y := 0; y < end; {
			// 접힌 줄을 모아 한 줄로
			var l []Cell
			at := -1
			for {
				c := old[y].c
				n := len(c)
				if !old[y].wrap {
					for n > 0 && c[n-1] == (Cell{}) {
						n--
					}
				} else if n > 0 && c[n-1].r == 0 {
					n-- // 두 칸 글자가 안 들어가 남은 칸
				}
				if y == cy {
					at = len(l) + cx
				}
				l = append(l, c[:n]...)
				y++
				if !old[y-1].wrap || y >= end {
					break
				}
			}
			r := row{c: make([]Cell, cols), n: cols}
			x := 0
			for i := 0; i < len(l); i++ {
				w := 1
				if i+1 < len(l) && l[i+1].r == wideR {
					w = 2
				}
				if x+w > cols {
					r.wrap = true
					out = append(out, r)
					r, x = row{c: make([]Cell, cols), n: cols}, 0
				}
				if i == at || w == 2 && i+1 == at {
					ny, nx = len(out), x
				}
				copy(r.c[x:], l[i:i+w])
				x += w
				i += w - 1
			}
			out = append(out, r)
			if at >= len(l) {
				ny, nx = len(out)-1, x+at-len(l)
			}
		}
	}
	bar := s.rows - s.shown()
	hist, join, bytes, ext := s.hist, s.join, s.bytes, s.ext
	st, sv, noWrap, line, ins := s.st, s.sv, s.noWrap, s.line, s.ins
	s.alloc(rows, cols)
	s.hist, s.join, s.bytes, s.ext = hist, join, bytes, ext
	s.st, s.sv, s.noWrap, s.line, s.ins = st, sv, noWrap, line, ins
	// 커서 아래의 빈 줄은 버리고, 안 들어가는 만큼 위로 밀어낸다
	room := rows - bar
	if room < 1 {
		room = rows
	}
	skip := 0
	if len(out) > room {
		skip = len(out) - room
		if skip > ny {
			skip = ny
		}
	}
	for i := 0; i < skip; i++ {
		s.push(&out[i])
	}
	for i, r := range out[skip:] {
		if i < rows {
			s.g[i] = r
		}
	}
	nx, ny = clamp(nx, 0, cols-1), clamp(ny-skip, 0, rows-1)
	s.x, s.y = nx, ny
	s.dirty = true
}

// Sanitize 는 줄에 글자와 색(SGR)만 남긴다. 저장 파일이 바뀌었더라도 터미널을 조종하는 제어열은 나가지 않는다.
func Sanitize(l string) string {
	ok := true
	for i := 0; i < len(l); i++ {
		if l[i] < 0x20 || l[i] >= 0x7f {
			ok = false
			break
		}
	}
	if ok {
		return l
	}
	var b strings.Builder
	for i := 0; i < len(l); {
		if l[i] == 0x1b {
			j := i + 1
			if j < len(l) && l[j] == '[' {
				for j++; j < len(l) && (l[j] >= '0' && l[j] <= '9' || l[j] == ';'); j++ {
				}
				if j < len(l) && l[j] == 'm' {
					b.WriteString(l[i : j+1])
					i = j + 1
					continue
				}
			}
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(l[i:])
		if r >= 0x20 && r != 0x7f && !(r >= 0x80 && r < 0xa0) && !(r == utf8.RuneError && n == 1) {
			b.WriteString(l[i : i+n])
		}
		i += n
	}
	return b.String()
}

// Pushed 는 지금까지 화면 위로 밀려난 줄 수다 (버린 줄 포함). 올려 보는 자리를 붙들 때 쓴다.
func (s *Screen) Pushed() int { return s.base + len(s.hist) }

// Lines 는 기억한 줄과 지금 화면이다 (마지막 max 줄).
func (s *Screen) Lines(max int) []string {
	l := s.Since(0, true)
	if len(l) > max {
		l = l[len(l)-max:]
	}
	return l
}

// RowText 는 화면 y 번째 줄의 글자다 (뒤 빈칸은 뺀다).
func (s *Screen) RowText(y int) string {
	var b strings.Builder
	for _, c := range s.g[y].c {
		switch {
		case c.r == wideR:
		case c.r == 0:
			b.WriteByte(' ')
		case c.r >= extBase:
			b.WriteString(s.ext[c.r-extBase])
		default:
			b.WriteRune(c.r)
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// ---------------- 골라서 복사 ----------------

// View 는 지난 출력의 아래쪽 up 줄과 지금 화면을 복사해 돌려준다. wrap 은 그 줄이 다음 줄로 이어지는지이다.
func (s *Screen) View(up int) (lines [][]Cell, wrap []bool) {
	if up > 0 && !s.alt {
		back, w := s.back(up)
		lines, wrap = back, w
	}
	for i := range s.g {
		lines = append(lines, append([]Cell(nil), s.g[i].c...))
		wrap = append(wrap, s.g[i].wrap)
	}
	return lines, wrap
}

// Text 는 칸들의 글자다. 뒤쪽 빈칸도 그대로 둔다.
func (s *Screen) Text(c []Cell) string {
	var b strings.Builder
	for _, v := range c {
		switch {
		case v.r == wideR:
		case v.r == 0:
			b.WriteByte(' ')
		case v.r >= extBase:
			b.WriteString(s.ext[v.r-extBase])
		default:
			b.WriteRune(v.r)
		}
	}
	return b.String()
}

// Short 는 두 칸 글자가 들어가지 못해 비워 둔 채 접힌 줄에서 그 빈칸을 뺀다.
func Short(c []Cell, wrap bool) []Cell {
	if n := len(c); wrap && n > 0 && c[n-1].r == 0 {
		return c[:n-1]
	}
	return c
}

// Wide 는 x 가 두 칸 글자의 오른쪽 칸인지이다.
func Wide(c []Cell, x int) bool { return x >= 0 && x < len(c) && c[x].r == wideR }

// Mark 는 [a, b) 를 뒤집어 보이게 한 줄이다.
func Mark(c []Cell, a, b int) []Cell {
	m := append([]Cell(nil), c...)
	for i := max(a, 0); i < b && i < len(m); i++ {
		m[i].st.At ^= Reverse
	}
	return m
}
