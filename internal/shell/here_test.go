package shell

import (
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// 찾는 표시는 글자를 쓰지 않고, 끝나면 화면 색과 제목을 되돌린다.
func TestHere(t *testing.T) {
	t.Setenv("VTE_VERSION", "5202")
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer m.Close()
	fd := int(m.Fd())
	setWinsize(fd, 24, 80)
	s := &Session{mode: mRunning, rows: 24, cols: 80, ttyFd: fd, ptmFd: fd}
	s.handleOutput([]byte("\x1b]0;내 제목\x07ab\xea"))
	s.out.Reset()
	s.here.Start()
	s.hereTick()
	if s.out.Len() > 0 {
		t.Fatal("글자 중간에 끼어듦")
	}
	s.handleOutput([]byte("\xb0\x80"))
	s.out.Reset()
	s.hereTick()
	if g := s.out.String(); !strings.Contains(g, "\x1b[?5h") || !strings.Contains(g, "● 이 창") {
		t.Errorf("시작: %q", g)
	}
	now := time.Now()
	for i := 0; s.here.On(); i++ {
		if i > 100 {
			t.Fatal("끝나지 않음")
		}
		now = now.Add(hereStep)
		s.out.WriteString(s.here.Step(now, s.title))
	}
	g := s.out.String()
	if strings.Count(g, "\x1b[?5h") != 3 || strings.Count(g, "\x1b[?5l") != 4 || !strings.HasSuffix(g, "\x1b[23;2t\x1b]0;내 제목\x07") {
		t.Errorf("끝: %q", g)
	}
	// 키를 치면 바로 끝난다
	s.here.Start()
	s.hereTick()
	s.hereEnd()
	s.out.Reset()
	s.hereTick()
	if s.here.On() || !strings.HasPrefix(s.out.String(), "\x1b[?5l") {
		t.Errorf("키를 쳐도 계속됨: %q", s.out.String())
	}
}

func TestBareTitle(t *testing.T) {
	for _, c := range []struct{ vte, xt, want string }{{"5202", "", "\x1b]2;\x07"}, {"7600", "", ""}, {"", "XTerm(379)", ""}, {"", "", "\x1b]2;u@"}} {
		g := bareTitle(func(k string) string {
			return map[string]string{"VTE_VERSION": c.vte, "XTERM_VERSION": c.xt, "USER": "u"}[k]
		})
		if c.want == "" && g != "" || !strings.HasPrefix(g, c.want) {
			t.Errorf("%+v: %q", c, g)
		}
	}
}
