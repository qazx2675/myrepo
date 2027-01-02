package vt

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func text(s *Screen) []string {
	var out []string
	for y := 0; y < s.rows; y++ {
		var b strings.Builder
		for _, c := range s.g[y].c {
			switch {
			case c.r == wideR:
			case c.r <= 0:
				b.WriteByte(' ')
			case c.r >= extBase:
				b.WriteString(s.ext[c.r-extBase])
			default:
				b.WriteRune(c.r)
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return out
}

// tmuxShow 는 같은 바이트를 tmux 에 흘려 보이는 화면과 커서를 돌려준다.
func tmuxShow(t *testing.T, rows, cols int, raw []byte) ([]string, string) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux 없음")
	}
	d := t.TempDir()
	f := filepath.Join(d, "raw")
	os.WriteFile(f, raw, 0600)
	sock := filepath.Join(d, "s")
	run := func(a ...string) string {
		c := exec.Command("tmux", append([]string{"-f", "/dev/null", "-S", sock}, a...)...)
		c.Env = append(os.Environ(), "TERM=xterm-256color", "LC_ALL=C.UTF-8", "TMUX=")
		o, _ := c.CombinedOutput()
		return string(o)
	}
	run("new-session", "-d", "-x", fmt.Sprint(cols), "-y", fmt.Sprint(rows), "stty raw -echo; cat "+f+"; touch "+d+"/done; sleep 20")
	defer run("kill-server")
	run("set", "-g", "status", "off")
	run("resize-window", "-x", fmt.Sprint(cols), "-y", fmt.Sprint(rows))
	for i := 0; i < 200; i++ {
		if _, err := os.Stat(d + "/done"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(80 * time.Millisecond)
	l := strings.Split(strings.TrimSuffix(run("capture-pane", "-p"), "\n"), "\n")
	for len(l) < rows {
		l = append(l, "")
	}
	for i := range l {
		l[i] = strings.TrimRight(l[i], " ")
	}
	return l, strings.TrimSpace(run("display-message", "-p", "#{cursor_x},#{cursor_y}"))
}

func compare(t *testing.T, name string, rows, cols int, raw []byte, cursor bool) {
	t.Helper()
	s := New(rows, cols)
	s.Write(raw)
	want, cur := tmuxShow(t, rows, cols, raw)
	got := text(s)
	for y := range got {
		if got[y] != want[y] {
			t.Errorf("%s: %d번째 줄\n 나: %q\ntmux: %q", name, y, got[y], want[y])
			return
		}
	}
	if x := s.x; cursor {
		if s.pend {
			x++
		}
		if g := fmt.Sprintf("%d,%d", x, s.y); g != cur {
			t.Errorf("%s: 커서 %s, tmux %s", name, g, cur)
		}
	}
}

// 무작위 제어열을 tmux 와 같은 화면으로 그리는지 본다.
func TestRandomLikeTmux(t *testing.T) {
	for seed := int64(1); seed <= 30; seed++ {
		r := rand.New(rand.NewSource(seed))
		var b strings.Builder
		alt := false
		for i := 0; i < 400; i++ {
			n := func(m int) int { return r.Intn(m) + 1 }
			switch r.Intn(22) {
			case 0, 1, 2, 3, 4:
				b.WriteString(strings.Repeat(string(rune('a'+r.Intn(26))), n(30)))
			case 5:
				b.WriteString("한글" + string(rune('가'+r.Intn(200))))
			case 6, 7:
				b.WriteString("\r\n")
			case 8:
				fmt.Fprintf(&b, "\x1b[%d;%dH", n(12), n(40))
			case 9:
				fmt.Fprintf(&b, "\x1b[%d%c", n(4), "ABCD"[r.Intn(4)])
			case 10:
				fmt.Fprintf(&b, "\x1b[%dK", r.Intn(3))
			case 11:
				fmt.Fprintf(&b, "\x1b[%dJ", r.Intn(2))
			case 12:
				fmt.Fprintf(&b, "\x1b[r\x1b[%d;1H\x1b[%d%c", n(12), n(3), "LM"[r.Intn(2)]) // 뒤의 커서 칸은 터미널마다 달라 첫 칸에서만
			case 13:
				fmt.Fprintf(&b, "\x1b[%d%c", n(5), "@PX"[r.Intn(3)])
			case 14:
				a := n(6)
				fmt.Fprintf(&b, "\x1b[%d;%dr", a, a+n(6))
			case 15:
				b.WriteString("\x1b[r")
			case 16:
				b.WriteString([]string{"\x1bM", "\x1bD", "\x1bE", "\t", "\b"}[r.Intn(5)])
			case 17:
				if !alt { // tmux 는 저장한 커서를 두 화면이 함께 쓴다
					b.WriteString([]string{"\x1b7", "\x1b8"}[r.Intn(2)])
				}
			case 18:
				fmt.Fprintf(&b, "\x1b[%d%c", n(3), "ST"[r.Intn(2)])
			case 19:
				fmt.Fprintf(&b, "\x1b[%d;%dm", 30+r.Intn(8), r.Intn(8))
			case 20:
				fmt.Fprintf(&b, "\x1b[%dG", n(40))
			case 21:
				alt = !alt
				b.WriteString(map[bool]string{true: "\x1b[?1049h", false: "\x1b[?1049l"}[alt])
			}
		}
		compare(t, fmt.Sprint("seed ", seed), 12, 40, []byte(b.String()), false)
	}
}

// Draw 로 내보낸 것을 다시 읽으면 같은 화면이어야 한다 (바뀐 칸만 그려도).
func TestFrameRoundTrip(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	f := NewFrame(10, 40)
	out := New(10, 40)
	words := []string{"abc", "한글이", " ", "가", "x", "─│", "●", "e\u0301"}
	for i := 0; i < 400; i++ {
		f.Clear()
		src := New(10, 40)
		for k := 0; k < 12; k++ {
			fmt.Fprintf(writer{src}, "\x1b[%d;%dH\x1b[%dm%s", r.Intn(10)+1, r.Intn(40)+1, 30+r.Intn(18), strings.Repeat(words[r.Intn(len(words))], r.Intn(5)+1))
		}
		for y := 0; y < 10; y++ {
			c, w := src.Row(y)
			f.Cells(0, y, 40, c, src)
			if w && y < 9 {
				f.Wrap(y)
			}
		}
		out.Write(f.Draw(nil))
		for y := 0; y < 10; y++ {
			if a, b := text(src)[y], text(out)[y]; a != b {
				t.Fatalf("%d번째 그림 %d번째 줄\n원래 %q\n그림 %q", i, y, a, b)
			}
			for x := range src.g[y].c {
				a, b := src.g[y].c[x], out.g[y].c[x]
				if a.r > ' ' && a.st != b.st {
					t.Fatalf("색이 다름 %d,%d %v %v", x, y, a, b)
				}
			}
			if src.g[y].wrap && y < 9 && !out.g[y].wrap {
				t.Fatalf("이어진 줄 표시가 빠짐 (%d번째 그림 %d줄)", i, y)
			}
		}
	}
}

type writer struct{ s *Screen }

func (w writer) Write(p []byte) (int, error) { w.s.Write(p); return len(p), nil }

func TestAltKeepsMain(t *testing.T) {
	s := New(5, 20)
	s.Write([]byte("one\r\ntwo\x1b[?1049h\x1b[2J\x1b[Hfull"))
	if g := text(s)[0]; g != "full" || !s.Alt() {
		t.Fatalf("전체 화면: %q", g)
	}
	s.Resize(8, 30, true)
	if g := text(s)[0]; g != "full" {
		t.Fatalf("크기 바꾼 뒤: %q", g)
	}
	s.Write([]byte("\x1b[?1049l"))
	if g := text(s); g[0] != "one" || g[1] != "two" || s.y != 1 || s.x != 3 {
		t.Fatalf("돌아온 화면: %q %d,%d", g, s.x, s.y)
	}
}

func TestReplyAndSignal(t *testing.T) {
	s := New(5, 20)
	var rep, sig []string
	s.Reply = func(x string) { rep = append(rep, x) }
	s.Signal = func(x string) { sig = append(sig, x) }
	s.Write([]byte("ab\x1b[6n\x1b[c\x1b[>c\x1b]7717;P;{}\x07\x1b]0;title\x07\x1b]7717;K;1\x1b\\cd"))
	if fmt.Sprintf("%q", rep) != `["\x1b[1;3R" "\x1b[?62;c" "\x1b[>1;5202;0c"]` {
		t.Errorf("대답 %q", rep)
	}
	if fmt.Sprintf("%q", sig) != `["P;{}" "K;1"]` || text(s)[0] != "abcd" {
		t.Errorf("신호 %q 화면 %q", sig, text(s)[0])
	}
}

func TestSinceAndBack(t *testing.T) {
	s := New(4, 10)
	for i := 0; i < 20; i++ {
		fmt.Fprintf(writer{s}, "line%d\r\n", i)
	}
	n := s.LineNo()
	s.Write([]byte("$ cmd\r\nlongline-0123456789-abc\r\nend\r\n$ "))
	got := s.Since(n, false)
	if fmt.Sprintf("%q", got) != `["$ cmd" "longline-0123456789-abc" "end"]` {
		t.Errorf("Since %q", got)
	}
	s.Resize(6, 30, true)
	if g := s.Since(n, false); fmt.Sprintf("%q", g) != `["$ cmd" "longline-0123456789-abc" "end"]` {
		t.Errorf("크기 바꾼 뒤 Since %q", g)
	}
	s.Resize(4, 10, true)
	if b := s.Back(3); len(b) != 3 {
		t.Errorf("Back %d줄", len(b))
	}
}
