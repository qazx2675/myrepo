// Package screen 은 터미널로 나가는 글자를 한 벌 더 읽어, 지금 화면과 위로 밀려난 줄을 기억한다 (save·resume 용).
//
// 원시 출력을 녹화하지 않는 까닭: 커서 이동은 그때의 창 크기에서만 맞으므로, 크기가 다른 창에서 다시 틀면 깨진다.
// 여기서는 커서·스크롤 영역·줄 접힘을 터미널처럼 따라간 뒤, 완성된 줄을 "글자 + 색" 으로만 남긴다.
// 접힌 줄은 한 줄로 이어 두므로 다시 보여 줄 때 새 창 폭에 맞춰 접힌다.
//
//	기억하지 않는 것: 전체 화면 프로그램(Alt-Screen: vim·less·top), 스크롤 영역 아래의 줄(gosh 상태창)
//
// 읽기만 한다. 여기서 무엇이 잘못되어도 화면에 나가는 글자는 바뀌지 않는다.
package screen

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

	maxJoin = 16 << 10 // 접힌 줄을 이어 붙이는 한도
	maxExt  = 4096     // 결합 문자가 붙은 글자를 따로 적는 표의 크기
	extBase = 0x110000
	wideR   = -1 // 두 칸 글자의 오른쪽 칸
)

const (
	aBold = 1 << iota
	aDim
	aItalic
	aUnder
	aBlink
	aRev
	aHide
	aStrike
)

// style 의 색: 0 기본, 1+n 은 256색 n, 1<<24|rgb 는 24비트 색.
type style struct {
	fg, bg int32
	at     uint8
}

type cell struct {
	r  rune // 0 = 쓴 적 없는 칸
	st style
}

type row struct {
	c    []cell
	wrap bool // 다음 줄로 이어짐 (자동 줄바꿈)
	n    int  // 여기부터 뒤는 쓴 적 없는 칸 (지우기·읽기를 줄인다)
}

type saved struct {
	x, y int
	st   style
	g0   bool
}

// Screen 은 터미널 하나의 화면이다. 한 고루틴에서만 쓴다.
type Screen struct {
	rows, cols int
	g          []row
	x, y       int
	pend       bool // 마지막 칸에 썼고 다음 글자에서 줄이 바뀐다
	top, bot   int  // 스크롤 영역 [top, bot)
	st         style
	noWrap     bool
	origin     bool
	line       bool // G0 이 선 그리기 문자
	sv         saved
	alt        bool
	altSv      saved
	last       rune

	hist  []string
	bytes int
	join  bool // hist 마지막 줄이 다음 줄로 이어짐

	ext []string

	state int
	seq   []byte
	u8    []byte

	dirty bool
}

const (
	sGround = iota
	sEsc
	sCSI
	sStr // OSC·DCS 등: 끝날 때까지 버린다
	sStrEsc
	sSet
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
		s.g[i].c = make([]cell, cols)
	}
	s.top, s.bot = 0, rows
	s.x, s.y, s.pend = 0, 0, false
}

// Reset 은 기억한 줄과 화면을 모두 비운다.
func (s *Screen) Reset() {
	s.alloc(s.rows, s.cols)
	s.hist, s.bytes, s.join, s.ext = nil, 0, false, nil
	s.st = style{}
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
		case ']', 'P', '_', '^', 'X':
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
		case 'c':
			s.alt = false
			s.keepScreen()
			s.top, s.bot, s.st, s.noWrap, s.origin, s.line = 0, s.rows, style{}, false, false, false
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

func (s *Screen) ctl(c byte) {
	switch c {
	case '\n', '\v', '\f':
		s.lf()
	case '\r':
		s.x, s.pend = 0, false
	case '\b':
		if s.x > 0 {
			s.x--
		}
		s.pend = false
	case '\t':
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
	if s.alt || from >= s.bot {
		return
	}
	n = clamp(n, 0, s.bot-from)
	for ; n > 0; n-- {
		if from == 0 {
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
	if s.alt || from >= s.bot {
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
	if s.alt || y < 0 || y >= s.rows {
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
	if e := (cell{st: style{bg: s.st.bg}}); e != (cell{}) {
		for i := a; i < b; i++ {
			c[i] = e
		}
		r.n = max(r.n, b)
	} else {
		if m := min(b, r.n); a < m {
			z := c[a:m]
			for i := range z {
				z[i] = cell{}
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

// ---------------- 글자 ----------------

func (s *Screen) ascii(b []byte) {
	s.last = rune(b[len(b)-1])
	if s.alt {
		return
	}
	if s.line {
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
			dst[i] = cell{rune(b[i]), s.st}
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
					c[s.x] = cell{rune(b[len(b)-1]), s.st}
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
	if s.alt {
		return
	}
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
	s.split(s.y, s.x)
	s.split(s.y, s.x+w)
	c[s.x] = cell{r, s.st}
	if w == 2 {
		c[s.x+1] = cell{wideR, s.st}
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
		if f == 'p' && b[i:] == "!" { // DECSTR
			s.top, s.bot, s.st, s.noWrap, s.origin, s.line = 0, s.rows, style{}, false, false, false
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
		s.moveTo(s.x-n, s.y)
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
		if s.alt {
			return
		}
		c := s.g[s.y].c
		n = clamp(n, 0, s.cols-s.x)
		s.split(s.y, s.x)
		if f == '@' {
			s.split(s.y, s.cols-n)
			copy(c[s.x+n:], c[s.x:s.cols-n])
			for i := s.x; i < s.x+n; i++ {
				c[i] = cell{st: style{bg: s.st.bg}}
			}
		} else {
			s.split(s.y, s.x+n)
			copy(c[s.x:], c[s.x+n:])
			for i := s.cols - n; i < s.cols; i++ {
				c[i] = cell{st: style{bg: s.st.bg}}
			}
		}
		s.g[s.y].wrap, s.g[s.y].n = false, s.cols
		s.touch(s.y)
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
		if t >= b-1 {
			t, b = 0, s.rows
		}
		s.top, s.bot = t, b
		s.goRow(0, 0)
	case 's':
		s.sv = s.cur()
	case 'u':
		s.setCur(s.sv)
	}
}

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
		if !s.alt {
			s.keepScreen()
		}
	case 3: // clear 가 보내는 "스크롤백까지 지우기": 터미널에서 못 보게 된 것은 여기서도 버린다
		if !s.alt {
			s.hist, s.bytes, s.join = nil, 0, false
			s.dirty = true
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
	case 7:
		s.noWrap = !on
		if s.noWrap {
			s.pend = false
		}
	case 47, 1047, 1049:
		if on && !s.alt {
			s.altSv = s.cur()
			s.alt = true
		} else if !on && s.alt {
			s.alt = false
			s.setCur(s.altSv)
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
			s.st = style{}
		case n >= 1 && n <= 5:
			s.st.at |= 1 << (n - 1)
		case n >= 7 && n <= 9:
			s.st.at |= 1 << (n - 2)
		case n == 21:
			s.st.at |= aUnder
		case n == 22:
			s.st.at &^= aBold | aDim
		case n >= 23 && n <= 25:
			s.st.at &^= 1 << (n - 21)
		case n >= 27 && n <= 29:
			s.st.at &^= 1 << (n - 22)
		case n >= 30 && n <= 37:
			s.st.fg = int32(n-30) + 1
		case n >= 40 && n <= 47:
			s.st.bg = int32(n-40) + 1
		case n >= 90 && n <= 97:
			s.st.fg = int32(n-90) + 9
		case n >= 100 && n <= 107:
			s.st.bg = int32(n-100) + 9
		case n == 39:
			s.st.fg = 0
		case n == 49:
			s.st.bg = 0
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
		s.st.fg = c
	} else {
		s.st.bg = c
	}
	return used
}

// ---------------- 줄로 바꾸기 ----------------

func (st style) seq(b []byte) []byte {
	b = append(b, "\x1b[0"...)
	for i, n := range [8]byte{'1', '2', '3', '4', '5', '7', '8', '9'} {
		if st.at&(1<<i) != 0 {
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
	col(st.fg, 30)
	col(st.bg, 40)
	return append(b, 'm')
}

// enc 는 한 줄을 글자와 색으로 바꾼다. 뒤쪽 빈칸은 버린다.
func (s *Screen) enc(r *row) string {
	n := r.n
	for n > 0 {
		c := &r.c[n-1]
		if c.st.bg != 0 || c.st.at&(aUnder|aRev|aStrike) != 0 && c.r != 0 || c.r != 0 && (c.r != ' ' || r.wrap) {
			break
		}
		n--
	}
	if n == 0 {
		return ""
	}
	b := make([]byte, 0, n+16)
	var cur style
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
	if cur != (style{}) {
		b = append(b, "\x1b[0m"...)
	}
	return string(b)
}

func (s *Screen) push(r *row) {
	l := s.enc(r)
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
	s.hist = append(make([]string, 0, MaxLines+MaxLines/4+1), s.hist[i:]...)
}

// Lines 는 기억한 줄과 지금 화면의 줄이다. 커서 줄에서 drop 줄 위부터는 뺀다 (drop < 0 이면 모두 넣는다).
// 접힌 줄은 한 줄로 이어진다.
func (s *Screen) Lines(drop int) []string {
	out := append([]string(nil), s.hist...)
	end := s.used()
	if y := s.curY() - drop; drop >= 0 && y < end {
		end = clamp(y, 0, end)
	}
	join := s.join
	for y := 0; y < end; y++ {
		l := s.enc(&s.g[y])
		if n := len(out); join && n > 0 && len(out[n-1])+len(l) < maxJoin {
			out[n-1] += l
		} else {
			out = append(out, l)
		}
		join = s.g[y].wrap
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return Trim(out)
}

func (s *Screen) curY() int {
	if s.alt {
		return s.altSv.y
	}
	return s.y
}

// Trim 은 한도를 넘는 오래된 줄을 버린다.
func Trim(l []string) []string {
	n, i := 0, len(l)
	for i > 0 && len(l)-i < MaxLines && n+len(l[i-1])+1 <= MaxBytes {
		i--
		n += len(l[i]) + 1
	}
	return l[i:]
}

// ---------------- 크기 변경 ----------------

// Resize 는 창 크기가 바뀐 것을 따라간다. reflow 는 터미널이 긴 줄을 새 폭으로 다시 접는지이다.
// 터미널마다 옮기는 방식이 조금씩 다르므로, 내용이 빠지지 않는 쪽으로 맞춘다.
func (s *Screen) Resize(rows, cols int, reflow bool) {
	if rows < 1 || cols < 2 || rows == s.rows && cols == s.cols {
		return
	}
	cy, cx := s.y, s.x
	if s.alt {
		cy, cx = s.altSv.y, s.altSv.x
	}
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
			c := make([]cell, cols)
			copy(c, old[y].c)
			if cols < s.cols && old[y].c[cols].r == wideR {
				c[cols-1] = cell{}
			}
			out = append(out, row{c, old[y].wrap && cols == s.cols, cols})
		}
		ny = cy
	} else {
		for y := 0; y < end; {
			// 접힌 줄을 모아 한 줄로
			var l []cell
			at := -1
			for {
				c := old[y].c
				n := len(c)
				if !old[y].wrap {
					for n > 0 && c[n-1] == (cell{}) {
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
			r := row{c: make([]cell, cols), n: cols}
			x := 0
			for i := 0; i < len(l); i++ {
				w := 1
				if i+1 < len(l) && l[i+1].r == wideR {
					w = 2
				}
				if x+w > cols {
					r.wrap = true
					out = append(out, r)
					r, x = row{c: make([]cell, cols), n: cols}, 0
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
	st, sv, alt, altSv, noWrap, line := s.st, s.sv, s.alt, s.altSv, s.noWrap, s.line
	s.alloc(rows, cols)
	s.hist, s.join, s.bytes, s.ext = hist, join, bytes, ext
	s.st, s.sv, s.alt, s.altSv, s.noWrap, s.line = st, sv, alt, altSv, noWrap, line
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
	if s.alt {
		s.altSv.x, s.altSv.y = nx, ny
	} else {
		s.x, s.y = nx, ny
	}
	s.dirty = true
}

// ---------------- 넘기기 (gosh 교체) ----------------

// State 는 새 버전의 gosh 에 넘기는 내용이다. 항목은 더하기만 한다.
type State struct {
	Rows, Cols, Top, Bot int
	X, Y                 int
	NoWrap               bool
	Hist                 []string
	Join                 bool
	Screen               []string
	Wrap                 []bool
}

// State 는 지금 내용을 담는다. 전체 화면 프로그램이 떠 있지 않을 때만 부른다.
func (s *Screen) State() *State {
	st := &State{Rows: s.rows, Cols: s.cols, Top: s.top, Bot: s.bot, X: s.x, Y: s.y, NoWrap: s.noWrap, Hist: s.hist, Join: s.join}
	for y := 0; y < s.shown(); y++ {
		st.Screen = append(st.Screen, s.enc(&s.g[y]))
		st.Wrap = append(st.Wrap, s.g[y].wrap)
	}
	return st
}

// Load 는 State 로 화면을 다시 만든다.
func Load(st *State) *Screen {
	s := New(clamp(st.Rows, 1, 1000), clamp(st.Cols, 2, 4000))
	for _, l := range st.Hist {
		l = Sanitize(l)
		s.hist = append(s.hist, l)
		s.bytes += len(l) + 16
	}
	s.trim()
	s.join = st.Join
	s.noWrap = true
	for y, l := range st.Screen {
		if y >= s.rows {
			break
		}
		s.moveTo(0, y)
		s.Write([]byte(Sanitize(l)))
		s.st = style{}
		s.g[y].wrap = y < len(st.Wrap) && st.Wrap[y]
	}
	s.noWrap = st.NoWrap
	if st.Top >= 0 && st.Bot <= s.rows && st.Top < st.Bot {
		s.top, s.bot = st.Top, st.Bot
	}
	s.moveTo(st.X, st.Y)
	return s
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
