package screen

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func text(s *Screen) string { return strings.Join(s.Lines(-1), "\n") }

func TestLines(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"기본", "a\r\nb\r\n", "a\nb"},
		{"색", "\x1b[1;31mred\x1b[0m x\r\n", "\x1b[0;1;31mred\x1b[0m x"},
		{"256·24비트 색", "\x1b[38;5;200mA\x1b[48;2;1;2;3mB\x1b[m", "\x1b[0;38;5;199mA"[:0] + "\x1b[0;38;5;200mA\x1b[0;38;5;200;48;2;1;2;3mB\x1b[0m"},
		{"진행률", "10%\r50%\r100%\r\ndone", "100%\ndone"},
		{"접힌 줄은 한 줄", "0123456789abcdefghijXYZ\r\nq", "0123456789abcdefghijXYZ\nq"},
		{"한글 접힘", "가나다라마바사아자a카타\r\n", "가나다라마바사아자a카타"},
		{"alt 화면은 안 남음", "one\r\n\x1b[?1049h\x1b[2J\x1b[Hvim body\x1b[?1049ltwo", "one\ntwo"},
		{"OSC 제목은 안 남음", "\x1b]0;title\x07a\x1b]2;t\x1b\\b", "ab"},
		{"탭", "a\tb\r\n\tc", "a       b\n        c"},
		{"지우기", "abcdef\x1b[3D\x1b[K\r\n", "abc"},
		{"두 칸 글자 반쪽 덮기", "가나\r\x1b[Cx", " x나"},
		{"선 그리기", "\x1b(0lqk\x1b(B", "┌─┐"},
		{"풀어 쓴 한글", "\u1112\u1161\u11ab!", "\u1112\u1161\u11ab!"},
		{"clear 는 기억하고 지움", "old\r\n\x1b[H\x1b[2Jnew", "old\nnew"},
		{"clear 가 스크롤백까지 지우면 버림", "old\r\n\x1b[H\x1b[2J\x1b[3Jnew", "new"},
	}
	for _, c := range cases {
		for _, step := range []int{1, 1000} { // 한 바이트씩 잘려 들어와도 같아야 한다
			s := New(5, 20)
			for i := 0; i < len(c.in); i += step {
				e := i + step
				if e > len(c.in) {
					e = len(c.in)
				}
				s.Write([]byte(c.in[i:e]))
			}
			if got := text(s); got != c.want {
				t.Errorf("%s (%d씩): %q, 바라는 값 %q", c.name, step, got, c.want)
			}
		}
	}
}

func TestScrollbackAndRegion(t *testing.T) {
	s := New(6, 20)
	s.Write([]byte("\x1b7\x1b[1;5r\x1b8\x1b7\x1b[9999;1HSTATUS\x1b8"))
	for i := 0; i < 50; i++ {
		s.Write([]byte(fmt.Sprintf("line%d\r\n", i)))
	}
	l := s.Lines(-1)
	if len(l) != 50 || l[0] != "line0" || l[49] != "line49" || strings.Contains(text(s), "STATUS") {
		t.Fatalf("%d줄 %q", len(l), l)
	}
	s.Clean()
	s.Write([]byte("\x1b7\x1b[9999;1HSTATUS 10:01\x1b8"))
	if s.Dirty() {
		t.Error("상태창만 바뀌었는데 내용이 바뀐 것으로 봄")
	}
	s.Write([]byte("# ls"))
	if !s.Dirty() {
		t.Error("내용이 바뀐 것을 모름")
	}
	if got := s.Lines(0); got[len(got)-1] != "line49" {
		t.Errorf("입력 줄이 빠지지 않음: %q", got[len(got)-1])
	}
}

func TestLimits(t *testing.T) {
	s := New(10, 200)
	for i := 0; i < 3*MaxLines; i++ {
		s.Write([]byte(fmt.Sprintf("n%d\r\n", i)))
	}
	l := s.Lines(-1)
	if len(l) != MaxLines || l[len(l)-1] != fmt.Sprintf("n%d", 3*MaxLines-1) {
		t.Errorf("줄 수 %d, 마지막 %q", len(l), l[len(l)-1])
	}
	long := strings.Repeat("x", 199)
	for i := 0; i < 20000; i++ {
		s.Write([]byte(long + "\r\n"))
	}
	n := 0
	for _, x := range s.Lines(-1) {
		n += len(x) + 1
	}
	if n > MaxBytes || s.bytes > MaxBytes*3/2 {
		t.Errorf("크기 한도를 넘음: %d, %d", n, s.bytes)
	}
}

func TestResize(t *testing.T) {
	s := New(6, 20)
	s.Write([]byte("0123456789abcdefghijXYZ\r\n가나다라마바사\r\nend\r\n# "))
	want := "0123456789abcdefghijXYZ\n가나다라마바사\nend\n#"
	for _, z := range [][2]int{{6, 9}, {3, 9}, {10, 40}, {6, 20}, {4, 7}, {30, 100}} {
		s.Resize(z[0], z[1], true)
		if got := text(s); got != want {
			t.Errorf("%v: %q", z, got)
		}
		s.Write([]byte("\r# ")) // 커서가 프롬프트 줄에 있어야 한다
		if got := text(s); got != want {
			t.Errorf("%v 뒤 커서 줄이 다름: %q", z, got)
		}
	}
}

func TestState(t *testing.T) {
	s := New(4, 12)
	s.Write([]byte("\x1b[1;3r\x1b[1;1H\x1b[32m초록\x1b[0m 0123456789abc\r\nb\r\nc\r\n# x"))
	n := Load(s.State())
	if !reflect.DeepEqual(n.Lines(-1), s.Lines(-1)) || n.x != s.x || n.y != s.y || n.bot != 3 {
		t.Errorf("%q\n%q", n.Lines(-1), s.Lines(-1))
	}
	s.Write([]byte("y\r\nz"))
	n.Write([]byte("y\r\nz"))
	if text(n) != text(s) {
		t.Errorf("이어 쓴 뒤 다름: %q / %q", text(n), text(s))
	}
}

func TestSanitize(t *testing.T) {
	in := "\x1b[31mred\x1b[0m\x1b]0;x\x07\x1b[2J\x1b[6n가\u009b5n\xffok\r\n\x1bP1\x1b\\"
	got := Sanitize(in)
	if strings.ContainsAny(strings.NewReplacer("\x1b[31m", "", "\x1b[0m", "").Replace(got), "\x1b\x07\r\n\u009b") || !strings.Contains(got, "가") {
		t.Errorf("%q", got)
	}
}

// 어떤 바이트가 와도 멈추거나 죽지 않아야 한다.
func TestRandomBytes(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	al := []byte("\x1b\x1b\x1b[[[;;?0123456789HJKmrLMPSTXABCDhlb@d\r\n\t\b가나abc x\x07]P\\(0")
	for n := 0; n < 300; n++ {
		s := New(1+r.Intn(8), 2+r.Intn(12))
		for k := 0; k < 40; k++ {
			b := make([]byte, r.Intn(60))
			for i := range b {
				if r.Intn(20) == 0 {
					b[i] = byte(r.Intn(256))
				} else {
					b[i] = al[r.Intn(len(al))]
				}
			}
			s.Write(b)
			if r.Intn(4) == 0 {
				s.Resize(1+r.Intn(8), 2+r.Intn(12), r.Intn(2) == 0)
			}
			s.Lines(r.Intn(4) - 1)
			if !s.alt {
				Load(s.State())
			}
		}
	}
}

// 실제 터미널(tmux)과 같은 화면이 되는지 임의의 출력으로 견준다.
func TestAgainstTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil || testing.Short() {
		t.Skip("tmux 없음")
	}
	d := t.TempDir()
	sock := filepath.Join(d, "s")
	tm := func(a ...string) string {
		c := exec.Command("tmux", append([]string{"-S", sock, "-f", "/dev/null"}, a...)...)
		c.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "TMUX=")
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", a, err, o)
		}
		return string(o)
	}
	defer exec.Command("tmux", "-S", sock, "kill-server").Run()
	tm("new-session", "-d", "-s", "keep", "sleep 300") // 마지막 세션이 끝나면 tmux 서버도 끝난다
	r := rand.New(rand.NewSource(7))
	// 줄 넣기·지우기(L·M), 줄 끝의 \b, 두 칸 글자를 반으로 가르는 지우기는 tmux 가 xterm·GNOME Terminal 과 달라 뺀다.
	// 탭은 새 tmux(3.6)가 빈칸 대신 탭 글자로 돌려주므로 TestLines 에서 따로 본다
	ops := []string{"abc", "x", "0123456789012345", "-long-", "\r\n", "\r\n", "\n", "\r",
		"\x1b[K", "\x1b[2K", "\x1b[J", "\x1b[A", "\x1b[2A", "\x1b[B", "\x1b[3C", "\x1b[2D", "\x1b[3;5H", "\x1b[H", "\x1b[9999;1H",
		"\x1b[2;6r", "\x1b[1;7r", "\x1b[r", "\x1b7", "\x1b8", "\x1b[2P", "\x1b[2@", "\x1b[3X", "\x1bM", "\x1bD", "\x1b[S",
		"\x1b[31m", "\x1b[0m", "\x1b[4G", "\x1b[5d", "\x1b[?7l", "\x1b[?7h"}
	wide := []string{"abc", "가나", "한글 글", "일이삼사오육칠팔구", "x", "\r\n", "\r\n", "\x1b[2K\r", "\x1b[J", "\x1b[H", "\x1b[1;7r", "\x1b[r", "\x1b[2;6r", "\x1b[9999;1H"}
	serial := 0
	diff := func(in string) (g, w string) {
		serial++
		f := filepath.Join(d, fmt.Sprint("in", serial))
		os.WriteFile(f, []byte(in), 0600)
		name := fmt.Sprint("t", serial)
		tm("new-session", "-d", "-s", name, "-x", "20", "-y", "8", "stty raw -echo; cat "+f+"; touch "+f+".done; sleep 60")
		for i := 0; i < 200; i++ {
			if _, err := os.Stat(f + ".done"); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(40 * time.Millisecond)
		want := strings.Split(tm("capture-pane", "-p", "-t", name), "\n")
		tm("kill-session", "-t", name)
		s := New(8, 20)
		s.Write([]byte(in))
		var got []string
		for y := range s.g {
			got = append(got, strings.TrimRight(plain(s.enc(&s.g[y])), " "))
		}
		for i := range want {
			want[i] = strings.TrimRight(want[i], " ")
		}
		return strings.TrimRight(strings.Join(got, "|"), "|"), strings.TrimRight(strings.Join(want, "|"), "|")
	}
	for n := 0; n < 20; n++ {
		words := ops
		if n%2 == 1 {
			words = wide
		}
		var in []string
		for i := 0; i < 120; i++ {
			in = append(in, words[r.Intn(len(words))])
		}
		if g, w := diff(strings.Join(in, "")); g == w {
			continue
		}
		for i := len(in) - 1; i >= 0; i-- { // 다른 까닭만 남게 줄인다
			less := append(append([]string{}, in[:i]...), in[i+1:]...)
			if g, w := diff(strings.Join(less, "")); g != w {
				in = less
			}
		}
		g, w := diff(strings.Join(in, ""))
		t.Fatalf("%d: tmux 와 다름 %q\n여기 %q\ntmux %q", n, in, g, w)
	}
}

func plain(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func BenchmarkCat(b *testing.B) {
	line := []byte("-rw-r--r-- 1 root root 430381 Jan  1 01:59 some-file-name-here.log\r\n")
	buf := []byte(strings.Repeat(string(line), 450))
	s := New(50, 160)
	b.SetBytes(int64(len(buf)))
	for i := 0; i < b.N; i++ {
		s.Write(buf)
	}
}
