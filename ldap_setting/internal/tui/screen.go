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
	Title: "\x1b[1;36m", Focus: "\x1b[1;32m", Error: "\x1b[1;31m", Notice: "\x1b[33m", Dim: "\x1b[2m",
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
		l := f.Lines[i]
		if c := colors[l.Style]; color && c != "" {
			b.WriteString(c + l.Text + "\x1b[0m")
		} else {
			b.WriteString(l.Text)
		}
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
