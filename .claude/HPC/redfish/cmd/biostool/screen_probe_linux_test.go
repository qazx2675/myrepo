//go:build linux

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
	"unsafe"

	"biostool/internal/koterm"
)

// fakeTerm 은 시험용 터미널입니다: 글자 방식마다 커서를 다르게 옮기고 ESC[6n 에 답합니다.
type fakeTerm struct {
	kind             string // utf8, euckr, latin1, putty(ESC%G 로 UTF-8 로 바뀌는 Latin-1), silent
	cols, r, c       int
	sr, sc           int
	cell             map[[2]int]string
	utf8On, sawProbe bool
	wrap             bool
}

func (f *fakeTerm) put(s string, w int) {
	if f.wrap || f.c+w-1 > f.cols {
		f.r, f.c, f.wrap = f.r+1, 1, false
	}
	f.cell[[2]int{f.r, f.c}] = s
	if f.c += w; f.c > f.cols {
		f.c, f.wrap = f.cols, true
	}
	f.sawProbe = true
}

// feed 는 받은 글자를 처리하고 터미널의 답을 돌려줍니다.
func (f *fakeTerm) feed(b []byte) (reply string) {
	for i := 0; i < len(b); {
		if b[i] == 0x1b && i+1 < len(b) {
			switch b[i+1] {
			case '7':
				f.sr, f.sc = f.r, f.c
				i += 2
			case '8':
				f.r, f.c, f.wrap = f.sr, f.sc, false
				i += 2
			case '%':
				if f.kind == "putty" {
					f.utf8On = b[i+2] == 'G'
				}
				i += 3
			case '[':
				j := i + 2
				for b[j] < '@' {
					j++
				}
				n := 0
				fmt.Sscanf(string(b[i+2:j]), "%d", &n)
				switch b[j] {
				case 'n':
					if f.kind != "silent" {
						reply += fmt.Sprintf("\x1b[%d;%dR", f.r, f.c)
					}
				case 'K':
					for k := range f.cell {
						if k[0] == f.r && k[1] >= f.c {
							delete(f.cell, k)
						}
					}
				case 'G':
					f.c, f.wrap = n, false
				case 'A':
					f.r, f.wrap = f.r-1, false
				}
				i = j + 1
			}
			continue
		}
		switch {
		case b[i] == '\r':
			f.c, f.wrap = 1, false
			i++
		case b[i] == '\n':
			f.r++
			i++
		case b[i] < 0x80:
			f.put(string(b[i:i+1]), 1)
			i++
		case f.kind == "euckr":
			f.put(string(b[i:i+2]), 2)
			i += 2
		case f.kind == "utf8" || f.kind == "silent" || f.utf8On:
			r, n := utf8.DecodeRune(b[i:])
			if r == utf8.RuneError {
				n = 1
			}
			f.put(string(b[i:i+n]), map[bool]int{true: 2, false: 1}[n == 3])
			i += n
		default:
			f.put(string(b[i:i+1]), 1)
			i++
		}
	}
	return reply
}

func TestProbeChild(t *testing.T) {
	if os.Getenv("PROBE_CHILD") == "" {
		t.Skip("TestProbeScreen 이 부름")
	}
	out := os.NewFile(3, "out")
	fmt.Fprintf(out, "%s\n", probeScreen())
	var s syscall.Termios
	ioctl(0, syscall.TCGETS, unsafe.Pointer(&s))
	fmt.Fprintf(out, "cooked=%v\n", s.Lflag&(syscall.ICANON|syscall.ECHO) == syscall.ICANON|syscall.ECHO)
	if os.Getenv("PROBE_CHILD") == "read" {
		b := make([]byte, 64)
		n, _ := os.Stdin.Read(b)
		fmt.Fprintf(out, "read=%q\n", b[:n])
	}
	out.Close()
	os.Exit(0)
}

func runProbe(t *testing.T, f *fakeTerm, home, typed string) (string, time.Duration) {
	t.Helper()
	m, s, err := openPty()
	if err != nil {
		t.Skip("pty 없음:", err)
	}
	defer m.Close()
	ws := winsize{Row: 24, Col: uint16(f.cols)}
	ioctl(m.Fd(), syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
	r, w, _ := os.Pipe()
	c := exec.Command(os.Args[0], "-test.run=^TestProbeChild$")
	c.Env = append(os.Environ(), "PROBE_CHILD=1", "TERM=xterm", "TMUX=", "STY=", "DISPLAY=", "HOME="+home, "XDG_CONFIG_HOME="+home)
	if typed != "" {
		c.Env = append(c.Env, "PROBE_CHILD=read")
		m.Write([]byte(typed))
	}
	c.Stdin, c.Stdout, c.Stderr, c.ExtraFiles = s, s, s, []*os.File{w}
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	begin := time.Now()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	w.Close()
	fin := make(chan struct{})
	go func() {
		defer close(fin)
		b := make([]byte, 4096)
		for {
			n, err := m.Read(b)
			if err != nil {
				return
			}
			if a := f.feed(b[:n]); a != "" {
				m.Write([]byte(a))
			}
		}
	}()
	var o bytes.Buffer
	o.ReadFrom(r)
	c.Wait()
	<-fin
	return o.String(), time.Since(begin)
}

func TestProbeScreen(t *testing.T) {
	for kind, want := range map[string]string{"utf8": koterm.UTF8, "euckr": koterm.EUCKR, "latin1": koterm.ASCII, "putty": koterm.Switch, "silent": ""} {
		home := t.TempDir()
		f := &fakeTerm{kind: kind, cols: 80, r: 5, c: 1, cell: map[[2]int]string{}}
		o, d := runProbe(t, f, home, "")
		if o != want+"\ncooked=true\n" {
			t.Errorf("%s: %q, 기대 %q", kind, o, want)
		}
		if len(f.cell) != 0 || f.r != 5 || f.c != 1 || f.utf8On {
			t.Errorf("%s: 자국이 남음 %v, 커서 %d;%d", kind, f.cell, f.r, f.c)
		}
		if kind != "silent" && d > 900*time.Millisecond {
			t.Errorf("%s: %v 걸림", kind, d)
		}
		if b, _ := os.ReadFile(filepath.Join(home, "biostool", "seen")); kind == "silent" != strings.Contains(string(b), "answer=no") {
			t.Errorf("%s: 기록 %q", kind, b)
		}
	}
}

// 미리 친 글자가 있으면 재지 않고 그 글자를 그대로 남긴다.
func TestProbeKeepsTyped(t *testing.T) {
	f := &fakeTerm{kind: "utf8", cols: 80, r: 5, c: 1, cell: map[[2]int]string{}}
	if o, _ := runProbe(t, f, t.TempDir(), "yes\r"); !strings.Contains(o, `read="yes\n"`) {
		t.Errorf("%q", o)
	}
}

func TestFindCPR(t *testing.T) {
	for in, want := range map[string]string{"\x1b[5;7R": "0 6 [5 7]", "ab\x1b[A\x1b[12;80Rz": "5 13 [12 80]", "\x1b[5;": "-1 0 [0 0]", "\x1b[5;7H": "-1 0 [0 0]", "x": "-1 0 [0 0]"} {
		i, j, rc := findCPR([]byte(in))
		if i < 0 {
			j = 0
		}
		if got := fmt.Sprint(i, j, rc); got != want {
			t.Errorf("%q → %s, 기대 %s", in, got, want)
		}
	}
}
