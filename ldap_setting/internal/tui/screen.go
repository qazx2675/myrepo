package tui

import (
	"fmt"
	"strings"

	"ldap-automation/internal/config"
)

// 대체 화면을 쓰므로 bindpw 가 터미널의 이전 화면(스크롤백)에 남지 않습니다. 닫기 전에도 화면을 지웁니다.
const (
	enterScreen = "\x1b[?1049h\x1b[?2004h\x1b[2J"
	leaveScreen = "\x1b[0m\x1b[2J\x1b[H\x1b[?2004l\x1b[?25h\x1b[?1049l"
	clearScreen = "\x1b[2J"
)

var colors = map[Style]string{
	Title: "\x1b[1;36m", Focus: "\x1b[1;32m", Error: "\x1b[1;31m", Notice: "\x1b[33m", Dim: "\x1b[2m", Hint: "\x1b[1;33m", Add: "\x1b[32m", Del: "\x1b[31m",
}

func paintLine(l Line, color bool) string {
	if !color {
		return l.Text
	}
	base := colors[l.Style]
	if len(l.Spans) == 0 {
		if base == "" {
			return l.Text
		}
		return base + l.Text + "\x1b[0m"
	}
	var b strings.Builder
	pos := 0
	for _, sp := range l.Spans {
		s, e := sp.Start, sp.End
		if s < pos {
			s = pos
		}
		if e > len(l.Text) {
			e = len(l.Text)
		}
		if s >= e {
			continue
		}
		if s > pos {
			if base != "" {
				b.WriteString(base)
			}
			b.WriteString(l.Text[pos:s])
			if base != "" {
				b.WriteString("\x1b[0m")
			}
		}
		if c := colors[sp.Style]; c != "" {
			b.WriteString(c)
			b.WriteString(l.Text[s:e])
			b.WriteString("\x1b[0m")
		} else {
			b.WriteString(l.Text[s:e])
		}
		pos = e
	}
	if pos < len(l.Text) {
		if base != "" {
			b.WriteString(base)
		}
		b.WriteString(l.Text[pos:])
		if base != "" {
			b.WriteString("\x1b[0m")
		}
	}
	return b.String()
}

// 지원하는 터미널은 이 사이의 출력을 한 번에 화면에 바꿔 깜빡이지 않습니다(모르는 터미널은 무시합니다).
const (
	syncStart = "\x1b[?2026h"
	syncEnd   = "\x1b[?2026l"
)

// Paint 는 화면 전체를 터미널에 쓸 문자열로 바꿉니다. 줄마다 위치를 지정하므로 화면이 밀려 올라가지 않습니다.
func Paint(f Frame, h int, color bool) string {
	var p painter
	return p.paint(f, h, 0, color)
}

// painter 는 마지막으로 그린 화면을 기억해 바뀐 줄만 다시 씁니다.
type painter struct {
	prev     []string // 줄마다 마지막으로 쓴 내용(색 포함)
	w        int
	ok       bool // prev 가 터미널 화면과 같음. false 면 모든 줄을 다시 씁니다
	clear    bool // 다음 그림 앞에서 화면을 지웁니다(Ctrl+L)
	cursor   bool // 커서가 보이는 상태
	row, col int
}

// reset 은 다음 그림에서 모든 줄을 다시 쓰게 합니다(창 크기 바뀜, 편집기에서 돌아옴).
func (p *painter) reset() { p.ok = false }

// redraw 는 화면을 지우고 모든 줄을 다시 쓰게 합니다(Ctrl+L).
func (p *painter) redraw() { p.ok, p.clear = false, true }

// paint 는 이전 그림과 달라진 줄만 터미널에 쓸 문자열로 바꿉니다. 바뀐 것이 없으면 빈 문자열입니다.
// 줄을 쓴 뒤 줄 끝까지 지웁니다(\x1b[K). 폭 w 를 다 채운 줄은 지우면 마지막 글자가 지워지는 터미널이 있어 지우지 않습니다.
// w 가 0 이면 폭을 모르는 것으로 보고 언제나 지웁니다.
func (p *painter) paint(f Frame, h, w int, color bool) string {
	var b strings.Builder
	full := !p.ok || len(p.prev) != h || p.w != w
	if full {
		p.prev = make([]string, h)
	}
	begin := func() {
		if b.Len() == 0 {
			b.WriteString(syncStart)
			if p.clear {
				b.WriteString(clearScreen)
			}
		}
	}
	for i := 0; i < h; i++ {
		s := ""
		if i < len(f.Lines) {
			s = paintLine(f.Lines[i], color)
		}
		if !full && s == p.prev[i] {
			continue
		}
		begin()
		fmt.Fprintf(&b, "\x1b[%d;1H", i+1)
		switch {
		case s == "":
			b.WriteString("\x1b[2K")
		case w > 0 && width(f.Lines[i].Text) >= w:
			b.WriteString(s)
		default:
			b.WriteString(s)
			b.WriteString("\x1b[K")
		}
		p.prev[i] = s
	}
	on := f.Row > 0
	switch {
	case on && (b.Len() > 0 || full || !p.cursor || f.Row != p.row || f.Col != p.col):
		begin()
		fmt.Fprintf(&b, "\x1b[%d;%dH", f.Row, f.Col)
		if full || !p.cursor {
			b.WriteString("\x1b[?25h")
		}
	case !on && (full || p.cursor):
		begin()
		b.WriteString("\x1b[?25l")
	}
	if b.Len() > 0 {
		b.WriteString(syncEnd)
	}
	p.ok, p.clear, p.w, p.cursor, p.row, p.col = true, false, w, on, f.Row, f.Col
	return b.String()
}

// Backend 는 저장하는 쪽입니다.
type Backend interface {
	Save(d config.Draft) error
	Once(d config.Draft) error
	Reload() (*config.Config, error)
}

// Do 는 저장하거나 임시 설정을 만듭니다. 실패하면 화면에 이유를 남기고 false 를 돌려줍니다.
func Do(m *Model, be Backend, act Action) bool {
	var err error
	if act == ActSave {
		err = be.Save(m.draft)
	} else {
		err = be.Once(m.draft)
	}
	if err == nil {
		return true
	}
	latest, rerr := be.Reload()
	if rerr != nil {
		latest = nil
	}
	m.Failed(err, latest, config.ErrorText(err))
	return false
}

// Saved 는 저장했거나 임시로 만든 인프라의 이름입니다.
func (m *Model) Saved() string { return m.draft.Infra.Name }
