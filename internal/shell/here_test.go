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

// 안 보이는 데 있는 창은 제목과 같은 동안 깜빡이고, 그래도 마지막에는 색을 되돌린다.
func TestHereLong(t *testing.T) {
	t.Setenv("VTE_VERSION", "7600")
	run := func(at int) string {
		var h Here
		h.Start()
		g, now := "", time.Now()
		for i := 0; h.On() && i < 100; i++ {
			if i == at {
				h.Long()
			}
			g += h.Step(now, "")
			now = now.Add(hereStep)
		}
		return g
	}
	for _, at := range []int{0, 1, 4, 9} { // 자리를 늦게 알아내도 이어진다
		g := run(at)
		n := strings.Count(g, "\x1b[?5h")
		if at < hereFlash && n != 13 || at == 9 && n != 11 {
			t.Errorf("%d 걸음째에 늘림: %d 번", at, n)
		}
		if strings.LastIndex(g, "\x1b[?5l") < strings.LastIndex(g, "\x1b[?5h") {
			t.Errorf("뒤집힌 채 끝남: %q", g)
		}
	}
	if n := strings.Count(run(-1), "\x1b[?5h"); n != 3 {
		t.Errorf("늘리지 않았는데 %d 번", n)
	}
	var h Here
	h.Long() // 그새 키를 쳐 끝난 창은 다시 시작하지 않는다
	if h.On() {
		t.Error("끝난 표시가 다시 시작됨")
	}
	h.Start()
	h.Long()
	h.End()
	if g := h.Step(time.Now(), ""); h.On() || !strings.HasPrefix(g, "\x1b[?5l") {
		t.Errorf("키를 쳐도 계속됨: %q", g)
	}
	h.Start()
	if h.long {
		t.Error("지난번의 길이가 남음")
	}
}

// 창으로 옮겨 오기만 해도 오는 신호(초점, 마우스 지나감)와 터미널의 대답에는 표시를 끝내지 않는다.
func TestTouched(t *testing.T) {
	for s, want := range map[string]bool{
		"\x1b[I": false, "\x1b[O": false, "\x1b[<35;10;5M": false, "\x1b[<39;10;5M": false, "\x1b[<35;1;2M\x1b[<35;2;2M\x1b[I": false,
		"\x1b[?65;1;9c": false, "\x1b[>65;7600;1c": false, "": false,
		"a": true, "\r": true, "\x1b": true, "\x1b[A": true, "\x1bOP": true, "\x1b[<0;10;5M": true, "\x1b[<0;10;5m": true, "\x1b[<32;3;3M": true,
		"\x1b[<64;3;3M": true, "\x1b[Ia": true, "\x1b[<35;1;2Mq": true, "\x1b[M !!": true, "한": true,
	} {
		if g := Touched([]byte(s)); g != want {
			t.Errorf("%q: %v", s, g)
		}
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
