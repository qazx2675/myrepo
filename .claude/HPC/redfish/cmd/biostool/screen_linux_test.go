//go:build linux

package main

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"biostool/internal/koterm"
)

func runSetup(t *testing.T, s *screenSetup, in string) string {
	t.Helper()
	var out bytes.Buffer
	s.in, s.out = bufio.NewReader(strings.NewReader(in)), &out
	if s.run == nil {
		s.run = func(string, ...string) (string, error) { return "", nil }
	}
	if s.tool == "" {
		s.tool = "bash bios.sh"
	}
	if err := s.ask0(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String()
}

// 고른 방식은 터미널 종류마다 저장되고 다른 줄은 그대로 남는다. 취소하면 아무것도 쓰지 않는다.
func TestScreenSetupSave(t *testing.T) {
	f := filepath.Join(t.TempDir(), "biostool", "screen")
	read := func() string { b, _ := os.ReadFile(f); return string(b) }
	out := runSetup(t, &screenSetup{term: "xterm", file: f}, "2\n")
	if read() != "xterm=euckr\n" || !strings.Contains(out, sampleKO) || !strings.Contains(out, cp949(sampleKO)) {
		t.Errorf("%q\n%s", read(), out)
	}
	runSetup(t, &screenSetup{term: "linux", file: f}, "3\n1\n")
	runSetup(t, &screenSetup{term: "xterm", file: f}, "x\n1\n")
	if read() != "linux=ascii\nxterm=utf8\n" {
		t.Errorf("%q", read())
	}
	for _, in := range []string{"q\n", "", "3\n2\n", "3\n"} {
		runSetup(t, &screenSetup{term: "vt", file: f}, in)
	}
	if read() != "linux=ascii\nxterm=utf8\n" {
		t.Errorf("취소했는데 바뀜 %q", read())
	}
}

// 글꼴이 없고 X 화면이 있으면 함께 든 글꼴을 사용자 홈에만 넣는다.
func TestScreenSetupFont(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("PATH", t.TempDir()) // xterm 없음: 창을 띄우지 않고 안내만
	font := filepath.Join(t.TempDir(), "K.ttf")
	os.WriteFile(font, []byte("font"), 0o644)
	installed := false
	run := func(n string, a ...string) (string, error) {
		if n == "fc-cache" {
			installed = true
		}
		if n == "fc-list" && installed {
			return "NanumGothicCoding,나눔고딕코딩\n", nil
		}
		return "", nil
	}
	out := runSetup(t, &screenSetup{term: "xterm", file: filepath.Join(h, "s"), display: true, font: font, run: run}, "3\n1\n")
	if b, _ := os.ReadFile(filepath.Join(h, ".local", "share", "fonts", "K.ttf")); string(b) != "font" || !strings.Contains(out, "NanumGothicCoding") {
		t.Errorf("설치 안 됨\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(h, "s")); err == nil {
		t.Error("글꼴을 넣는 길에서는 방식을 저장하지 않는다")
	}
	for _, c := range []byte(strings.Replace(out, sampleKO, "", 1)) { // 견본 말고는 글꼴이 없어도 읽을 수 있어야 한다
		if c >= 0x80 && !strings.Contains(out, cp949(sampleKO)) {
			t.Fatal("ASCII 가 아닌 안내")
		}
	}
}

func TestRelayChild(t *testing.T) {
	if os.Getenv("RELAY_CHILD") == "" {
		t.Skip("TestRelayScreen 이 부름")
	}
	code, err := relayScreen(os.Getenv("RELAY_CHILD"), []string{"sh", "-c", `[ -t 0 ] && [ -t 1 ] && stty size; printf '정상 → 끝\n'; read x; printf '%s' "$x" | od -An -tx1; exit 7`})
	if err != nil {
		os.Exit(99)
	}
	os.Exit(code)
}

// 안쪽 명령은 진짜 터미널이라고 보고(창 크기 포함) UTF-8 로 쓰고 읽으며, 바깥에는 이 터미널의 글자로 나가고 종료 코드도 이어진다.
func TestRelayScreen(t *testing.T) {
	for mode, want := range map[string][]string{
		koterm.EUCKR: {"33 91", "\xc1\xa4\xbb\xf3 > \xb3\xa1", "ea b0 80"},
		koterm.ASCII: {"33 91", "jeongsang > kkeut", "b0 a1"},
	} {
		m, s, err := openPty()
		if err != nil {
			t.Skip("pty 없음:", err)
		}
		ws := winsize{Row: 33, Col: 91}
		ioctl(m.Fd(), syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
		c := exec.Command(os.Args[0], "-test.run=^TestRelayChild$")
		c.Env = append(os.Environ(), "RELAY_CHILD="+mode)
		c.Stdin, c.Stdout, c.Stderr = s, s, s
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		s.Close()
		go func() { time.Sleep(700 * time.Millisecond); m.Write([]byte("\xb0\xa1\r")) }()
		b, _ := io.ReadAll(m)
		c.Wait()
		m.Close()
		for _, w := range want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s: %q 없음 %q", mode, w, b)
			}
		}
		if c.ProcessState.ExitCode() != 7 {
			t.Errorf("%s: 종료 코드 %d", mode, c.ProcessState.ExitCode())
		}
	}
}
