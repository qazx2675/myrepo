package shell

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/term"
	"gosh/internal/width"
)

// gosh -r 의 목록 화면. 전체 화면(Alt-Screen)에 그리고, 끝나면 원래 화면으로 돌아간다.

type picker struct {
	dir   string
	all   []SavedMeta
	show  []SavedMeta
	query []rune
	sel   int
	top   int
	ask   bool // 지울지 묻는 중
	msg   string
	prev  map[string][]string
}

// PickSaved 는 목록에서 하나를 고르게 한다. 고르지 않으면 "".
func PickSaved(dir string) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	defer tty.Close()
	fd := rawFd(tty)
	old, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	tty.WriteString("\x1b[?1049h\x1b[?25l")
	defer func() {
		tty.WriteString("\x1b[0m\x1b[?25h\x1b[?1049l")
		term.Restore(fd, old)
	}()
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGWINCH, syscall.SIGHUP, syscall.SIGTERM)
	defer signal.Stop(sig)
	in := make(chan []byte)
	go term.ReadInput(tty, in)

	p := &picker{dir: dir, all: ListSaved(dir), prev: map[string][]string{}}
	p.filter()
	var keys keyParser
	for {
		rows, cols := term.WinSize(fd)
		tty.WriteString(p.draw(rows, cols))
		select {
		case b, ok := <-in:
			if !ok {
				return "", nil
			}
			for _, k := range keys.feed(b) {
				if name, done := p.key(k, rows); done {
					return name, nil
				}
			}
		case g := <-sig:
			if g != syscall.SIGWINCH {
				return "", nil
			}
		}
	}
}

func (p *picker) filter() {
	q := strings.ToLower(string(p.query))
	p.show = p.show[:0]
	for _, m := range p.all {
		if strings.Contains(strings.ToLower(m.Name), q) {
			p.show = append(p.show, m)
		}
	}
	if p.sel >= len(p.show) {
		p.sel = len(p.show) - 1
	}
	if p.sel < 0 {
		p.sel = 0
	}
}

func (p *picker) key(k key, rows int) (string, bool) {
	p.msg = ""
	if p.ask {
		p.ask = false
		if k.kind == kRune && (k.r == 'y' || k.r == 'Y' || k.r == 'ㅛ') {
			n := p.show[p.sel].Name
			if err := RemoveSaved(p.dir, n); err != nil {
				p.msg = "지우지 못했습니다: " + oneLine(err.Error())
			} else {
				p.msg = n + " 을(를) 지웠습니다"
			}
			p.all = ListSaved(p.dir)
			p.filter()
		}
		return "", false
	}
	move := func(d int) {
		p.sel += d
		if p.sel >= len(p.show) {
			p.sel = len(p.show) - 1
		}
		if p.sel < 0 {
			p.sel = 0
		}
	}
	switch k.kind {
	case kEnter:
		if len(p.show) > 0 {
			return p.show[p.sel].Name, true
		}
	case kEsc:
		return "", true
	case kUp:
		move(-1)
	case kDown:
		move(1)
	case kPgUp:
		move(-rows / 3)
	case kPgDn:
		move(rows / 3)
	case kDelete:
		p.ask = len(p.show) > 0
	case kBackspace:
		if n := len(p.query); n > 0 {
			p.query = p.query[:n-1]
			p.filter()
		}
	case kRune:
		p.query, p.sel = append(p.query, k.r), 0
		p.filter()
	case kCtrl:
		switch k.r {
		case 'c', 'g', 'd':
			return "", true
		case 'p':
			move(-1)
		case 'n':
			move(1)
		case 'u':
			p.query = nil
			p.filter()
		}
	}
	return "", false
}

func (p *picker) preview(name string) []string {
	if l, ok := p.prev[name]; ok {
		return l
	}
	s, err := LoadSaved(p.dir, name)
	l := []string{"(읽을 수 없음)"}
	if err == nil {
		l = s.Text
		if len(l) > 200 {
			l = l[len(l)-200:]
		}
	}
	p.prev[name] = l
	return l
}

func pad(s string, w int) string {
	s = width.Truncate(s, w)
	return s + strings.Repeat(" ", w-width.String(s))
}

// draw 는 화면 전체를 다시 그리는 글자다.
func (p *picker) draw(rows, cols int) string {
	w := cols - 1
	var out []string
	add := func(style, s string) { out = append(out, style+width.Truncate(s, w)+"\x1b[0m") }
	add("\x1b[1m", " 저장한 세션     ↑↓ 고르기 · Enter 열기 · 글자로 찾기 · Del 지우기 · Esc 닫기")
	if len(p.query) > 0 {
		add("\x1b[33m", " 찾기: "+string(p.query))
	} else {
		add("", "")
	}
	nw, hw := 4, 4
	for _, m := range p.show {
		nw, hw = maxInt(nw, width.String(m.Name)), maxInt(hw, width.String(m.Host))
	}
	nw, hw = minInt(nw, 40), minInt(hw, 20)
	list := minInt(len(p.show), maxInt(3, (rows-5)/2))
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+list {
		p.top = p.sel - list + 1
	}
	if p.top > len(p.show)-list {
		p.top = len(p.show) - list
	}
	for i := p.top; i < p.top+list; i++ {
		m := p.show[i]
		l := " " + pad(m.Name, nw) + "  " + pad(savedWhen(m.Time), 15) + "  " + pad(m.Host, hw) + "  " + m.Dir
		if i == p.sel {
			add("\x1b[7m", pad(l, w))
		} else {
			add("", l)
		}
	}
	if len(p.show) == 0 {
		add("\x1b[2m", " 없음")
	}
	switch {
	case p.ask:
		add("\x1b[1;33m", " "+p.show[p.sel].Name+" 을(를) 지울까요? y 지우기 · 다른 키 취소")
	case p.msg != "":
		add("\x1b[33m", " "+p.msg)
	default:
		add("", "")
	}
	if len(p.show) > 0 {
		if room := rows - len(out) - 1; room > 0 {
			add("\x1b[2m", fmt.Sprintf(" ─ 마지막 화면 (%d줄) ─", p.show[p.sel].Lines))
			l := p.preview(p.show[p.sel].Name)
			if len(l) > room {
				l = l[len(l)-room:]
			}
			for _, x := range l {
				out = append(out, " "+truncANSI(x, w-1)+"\x1b[0m")
			}
		}
	}
	if len(out) > rows {
		out = out[:rows]
	}
	return "\x1b[H" + strings.Join(out, "\x1b[K\r\n") + "\x1b[K\x1b[J"
}

// SavedList 는 터미널이 아닐 때의 목록이다 (한 줄에 이름·시각·서버·폴더).
func SavedList(dir string) string {
	var b strings.Builder
	for _, m := range ListSaved(dir) {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\n", m.Name, m.Time.Local().Format(time.RFC3339), m.Host, m.Dir)
	}
	return b.String()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
