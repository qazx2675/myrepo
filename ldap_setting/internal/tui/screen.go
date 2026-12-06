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

// Paint 는 화면을 터미널에 쓸 문자열로 바꿉니다. 줄마다 위치를 지정하므로 화면이 밀려 올라가지 않습니다.
func Paint(f Frame, h int, color bool) string {
	var b strings.Builder
	b.WriteString("\x1b[?25l")
	for i := 0; i < h; i++ {
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[2K", i+1)
		if i >= len(f.Lines) {
			continue
		}
		b.WriteString(paintLine(f.Lines[i], color))
	}
	if f.Row > 0 {
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[?25h", f.Row, f.Col)
	}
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
