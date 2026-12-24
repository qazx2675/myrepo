package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"gosh/internal/width"
)

// screen 은 크기 변경 시험에 쓰는 작은 터미널이다. RHEL 8 GNOME Terminal(VTE 0.52)에서 본 동작을 흉내 낸다:
// 크기가 바뀌면 스크롤 영역을 풀고, 늘리면 스크롤백에서 줄을 끌어내리고, 줄이면 커서 줄이 보이도록 위로 밀며
// (커서 아래 줄은 잘라 냄), \e[2J 는 화면을 스크롤백으로 넘긴다. 폭이 바뀔 때 줄을 다시 접지는 않는다.
type screen struct {
	rows, cols int
	sb         []string
	g          [][]rune
	r, c       int
	top, bot   int // 스크롤 영역 (0부터, bot 포함)
	sr, sc     int
	pend       []byte
}

func newScreen(rows, cols int) *screen {
	s := &screen{rows: rows, cols: cols, bot: rows - 1}
	for i := 0; i < rows; i++ {
		s.g = append(s.g, nil)
	}
	return s
}

func (s *screen) resize(rows, cols int) {
	for len(s.g) > rows {
		if s.r < len(s.g)-1 {
			s.g = s.g[:len(s.g)-1]
		} else {
			s.sb = append(s.sb, string(s.g[0]))
			s.g = s.g[1:]
			s.r--
		}
	}
	for len(s.g) < rows {
		if n := len(s.sb); n > 0 {
			s.g = append([][]rune{[]rune(s.sb[n-1])}, s.g...)
			s.sb = s.sb[:n-1]
			s.r++
		} else {
			s.g = append(s.g, nil)
		}
	}
	s.rows, s.cols, s.top, s.bot = rows, cols, 0, rows-1
	if s.c >= cols {
		s.c = cols - 1
	}
}

func (s *screen) lf() {
	switch {
	case s.r == s.bot:
		if s.top == 0 {
			s.sb = append(s.sb, string(s.g[0]))
		}
		copy(s.g[s.top:s.bot], s.g[s.top+1:s.bot+1])
		s.g[s.bot] = nil
	case s.r < s.rows-1:
		s.r++
	}
}

func (s *screen) put(r rune) {
	w := width.Rune(r)
	if w == 0 {
		return
	}
	if s.c+w > s.cols {
		s.c = 0
		s.lf()
	}
	l := s.g[s.r]
	for len(l) < s.c+w {
		l = append(l, ' ')
	}
	l[s.c] = r
	if w == 2 {
		l[s.c+1] = 0
	}
	s.g[s.r] = l
	s.c += w
}

var csiRe = regexp.MustCompile(`^\x1b\[([?>!]?)([0-9;]*)([@-~])`)

func (s *screen) feed(b []byte) {
	b = append(s.pend, b...)
	s.pend = nil
	for len(b) > 0 {
		c := b[0]
		if c == 0x1b {
			if len(b) < 2 {
				break
			}
			switch b[1] {
			case '[':
				m := csiRe.FindSubmatch(b)
				if m == nil {
					if len(b) < 40 {
						s.pend = append([]byte(nil), b...)
						return
					}
					b = b[2:]
					continue
				}
				if len(m[1]) == 0 {
					s.csi(string(m[2]), m[3][0])
				}
				b = b[len(m[0]):]
			case ']':
				i := strings.IndexByte(string(b), 7)
				if i < 0 {
					s.pend = append([]byte(nil), b...)
					return
				}
				b = b[i+1:]
			case '7':
				s.sr, s.sc = s.r, s.c
				b = b[2:]
			case '8':
				s.r, s.c = s.sr, s.sc
				b = b[2:]
			default:
				b = b[2:]
			}
			continue
		}
		switch {
		case c == '\n':
			s.lf()
		case c == '\r':
			s.c = 0
		case c == 8 && s.c > 0:
			s.c--
		case c >= 0x20 && c != 0x7f:
			if !utf8.FullRune(b) {
				s.pend = append([]byte(nil), b...)
				return
			}
			r, n := utf8.DecodeRune(b)
			s.put(r)
			b = b[n:]
			continue
		}
		b = b[1:]
	}
	s.pend = append([]byte(nil), b...)
}

func (s *screen) csi(ps string, f byte) {
	var a [2]int
	for i, x := range strings.SplitN(ps, ";", 3) {
		if i < 2 {
			a[i], _ = strconv.Atoi(x)
		}
	}
	n := a[0]
	if n == 0 {
		n = 1
	}
	clamp := func(v, lo, hi int) int {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	switch f {
	case 'A':
		s.r = clamp(s.r-n, s.top, s.rows-1)
	case 'B':
		s.r = clamp(s.r+n, 0, s.bot) // VTE 0.52: 영역 아래에서도 영역 끝으로 붙는다
	case 'C':
		s.c = clamp(s.c+n, 0, s.cols-1)
	case 'D':
		s.c = clamp(s.c-n, 0, s.cols-1)
	case 'H', 'f':
		c := a[1]
		if c == 0 {
			c = 1
		}
		s.r, s.c = clamp(n-1, 0, s.rows-1), clamp(c-1, 0, s.cols-1)
	case 'r':
		b := a[1]
		if b == 0 || b > s.rows {
			b = s.rows
		}
		s.top, s.bot, s.r, s.c = n-1, b-1, 0, 0
	case 'K':
		if a[0] == 2 {
			s.g[s.r] = nil
		} else if a[0] == 0 && len(s.g[s.r]) > s.c {
			s.g[s.r] = s.g[s.r][:s.c]
		}
	case 'J':
		if a[0] == 0 {
			if len(s.g[s.r]) > s.c {
				s.g[s.r] = s.g[s.r][:s.c]
			}
			for i := s.r + 1; i < s.rows; i++ {
				s.g[i] = nil
			}
		}
		if a[0] == 2 {
			for i := range s.g {
				s.sb = append(s.sb, string(s.g[i]))
				s.g[i] = nil
			}
		}
	}
}

func (s *screen) lines() []string {
	out := append([]string(nil), s.sb...)
	for _, l := range s.g {
		out = append(out, string(l))
	}
	return out
}

// check 는 상태줄이 화면 맨 아래에 한 벌만 있고, 커서가 그 위에 있고, 출력 줄이 모두 그대로인지 본다.
func (s *screen) check(t *testing.T, what string, n int) {
	t.Helper()
	all := s.lines()
	dump := func() string { return strings.Join(all, "\n") }
	var bars []int
	for i, l := range all {
		if strings.Contains(l, "│") {
			bars = append(bars, i)
		}
	}
	if len(bars) != 1 || bars[0] != len(all)-1 {
		t.Errorf("%s: 상태줄 자리 %v (정상 %d)\n%s", what, bars, len(all)-1, dump())
	}
	if s.r >= s.rows-1 {
		t.Errorf("%s: 커서가 상태줄 자리 (%d/%d)\n%s", what, s.r, s.rows, dump())
	}
	if n > 0 {
		next := 1
		for _, l := range all {
			if strings.TrimSpace(l) == fmt.Sprintf("L%04d", next) {
				next++
			}
		}
		if next != n+1 {
			t.Errorf("%s: 출력 줄이 L%04d 에서 끊김\n%s", what, next, dump())
		}
	}
}

// TestE2EResizeBars 는 크기를 바꿔도 상태줄이 맨 아래에 한 벌만 있고 앞의 출력이 그대로인지 본다 (v1.17.0).
func TestE2EResizeBars(t *testing.T) {
	start := func(rows int) (*pterm, *screen, func(time.Duration), func(int, int)) {
		p := startGosh(t, rows, 100, "VTE_VERSION=5204")
		s := newScreen(rows, 100)
		fed := 0
		sync := func(d time.Duration) {
			p.pump(d)
			s.feed(p.out.Bytes()[fed:])
			fed = p.out.Len()
		}
		sync(0)
		size := func(r, c int) {
			sync(0)
			s.resize(r, c)
			unix.IoctlSetWinsize(int(p.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(r), Col: uint16(c)})
			sync(8 * time.Millisecond)
		}
		return p, s, sync, size
	}
	for _, n := range []int{0, 8, 60} { // 프롬프트가 맨 위·중간·맨 아래
		p, s, sync, size := start(24)
		if n > 0 {
			p.run(fmt.Sprintf(`seq -f "L%%04g" 1 %d`, n), fmt.Sprintf("L%04d", n))
		}
		size(34, 100)
		sync(300 * time.Millisecond)
		s.check(t, fmt.Sprintf("%d줄 늘리기", n), n)
		size(12, 100)
		sync(300 * time.Millisecond)
		s.check(t, fmt.Sprintf("%d줄 줄이기", n), n)
		for r := 12; r < 40; r++ {
			size(r, 100-r)
		}
		for r := 40; r >= 20; r-- {
			size(r, 60+r)
		}
		sync(300 * time.Millisecond)
		s.check(t, fmt.Sprintf("%d줄 끌기", n), n)
	}

	// 명령이 도는 중: 끄는 동안에는 상태줄을 걷어 두고, 멎으면 다시 그린다
	p, s, sync, size := start(24)
	p.run(`seq -f "L%04g" 1 60`, "L0060")
	p.send("sleep 2\r")
	sync(200 * time.Millisecond)
	for r := 24; r > 10; r-- {
		size(r, 100)
	}
	for r := 10; r < 36; r++ {
		size(r, 100)
	}
	sync(400 * time.Millisecond)
	s.check(t, "실행 중 끌기", 60)
	if !p.waitFor2(p.mark(), "# ", 4*time.Second) && !p.waitFor2(0, "# ", time.Second) {
		t.Error("prompt not back")
	}
	sync(200 * time.Millisecond)
	s.check(t, "실행 뒤 프롬프트", 60)

	// 화면 지우기: 상태줄이 스크롤백에 남지 않는다
	p.send("\x0c")
	sync(300 * time.Millisecond)
	s.check(t, "Ctrl+L", 60)
	p.send("printf '\\033[H\\033[2J'\r")
	sync(500 * time.Millisecond)
	s.check(t, "clear", 60)
	p.run("stty size", "34 100")
}
