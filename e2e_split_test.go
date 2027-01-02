package main

// e2e_split_test.go — gosh -split 을 PTY 로 띄우고, 바깥 터미널 자리에 internal/vt 를 놓아 보이는 화면을 확인한다.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/vt"
)

const f8 = "\x1b[19~"

type sterm struct {
	t    *testing.T
	m    *os.File
	cmd  *exec.Cmd
	scr  *vt.Screen
	data chan []byte
	done chan struct{}
	home string
}

func startSplit(t *testing.T, rows, cols int, home string, args ...string) *sterm {
	t.Helper()
	bin := buildHome(t)
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0)
	n, _ := unix.IoctlGetInt(int(m.Fd()), unix.TIOCGPTN)
	sl, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	unix.IoctlSetWinsize(int(sl.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)})
	if home == "" {
		home = t.TempDir()
	}
	cmd := exec.Command(filepath.Join(bin, "bin", "gosh"), append([]string{"-split"}, args...)...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "SHELL=/bin/tcsh", "TERM=xterm-256color", "PATH=" + os.Getenv("PATH"),
		"GOSH_SHELL=" + mustLook("tcsh"), "GOSH_HISTORY=" + filepath.Join(home, "hist"), "LANG=C.UTF-8", "USER=tester"}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = sl, sl, sl
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sl.Close()
	p := &sterm{t: t, m: m, cmd: cmd, scr: vt.New(rows, cols), data: make(chan []byte, 256), done: make(chan struct{}), home: home}
	go func() {
		for {
			b := make([]byte, 32768)
			n, err := m.Read(b)
			if n > 0 {
				p.data <- b[:n]
			}
			if err != nil {
				return
			}
		}
	}()
	go func() { cmd.Wait(); close(p.done) }()
	t.Cleanup(func() {
		cmd.Process.Signal(syscall.SIGHUP)
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
		}
		m.Close()
	})
	return p
}

func (p *sterm) text() string {
	rows, _ := p.scr.Size()
	var l []string
	for y := 0; y < rows; y++ {
		l = append(l, p.scr.RowText(y))
	}
	return strings.Join(l, "\n")
}

func (p *sterm) pump(d time.Duration) {
	end := time.After(d)
	for {
		select {
		case b := <-p.data:
			p.scr.Write(b)
		case <-end:
			return
		}
	}
}

// until 은 화면이 f 를 만족할 때까지 기다린다.
func (p *sterm) until(what string, f func(string) bool) {
	p.t.Helper()
	end := time.Now().Add(8 * time.Second)
	for time.Now().Before(end) {
		if f(p.text()) {
			return
		}
		p.pump(20 * time.Millisecond)
	}
	p.t.Fatalf("%s: 화면이 기대와 다름\n%s", what, p.text())
}

func (p *sterm) has(s string) { p.t.Helper(); p.until(s, func(t string) bool { return strings.Contains(t, s) }) }
func (p *sterm) hasNot(s string) {
	p.t.Helper()
	p.until("없어야 함: "+s, func(t string) bool { return !strings.Contains(t, s) })
}

func (p *sterm) send(s ...string) {
	for _, k := range s {
		p.m.Write([]byte(k))
		p.pump(40 * time.Millisecond)
	}
}

func (p *sterm) ready(n int) {
	p.t.Helper()
	p.until("칸 "+strconv.Itoa(n)+"개의 프롬프트", func(t string) bool { return strings.Count(t, "대기") >= n && strings.Count(t, "#")+strings.Count(t, ">") >= n })
}

func (p *sterm) kids() []int {
	var out []int
	ds, _ := os.ReadDir("/proc")
	for _, d := range ds {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		b, _ := os.ReadFile("/proc/" + d.Name() + "/environ")
		if strings.Contains(string(b), "HOME="+p.home+"\x00") {
			out = append(out, pid)
		}
	}
	return out
}

func TestE2ESplitBasic(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send("echo on''e\r")
	p.has("one")
	p.has("성공")
	p.send("ls /none\r")
	p.has("실패 2")
	// 2번 칸으로 옮겨도 친 글은 2번에만 간다
	p.send(f8, "2", "echo tw''o\r")
	p.until("둘째 칸", func(s string) bool {
		for _, l := range strings.Split(s, "\n") {
			if strings.Contains(l, "two") {
				return strings.Index(l, "two") > strings.LastIndex(l, "│")-1 && strings.Count(l, "│") == 2
			}
		}
		return false
	})
	// F8 두 번: 크게, 다시 두 번: 원래대로
	p.send(f8, f8)
	p.has("F8 두 번: 나눈 화면으로")
	p.hasNot("이 창의 터미널")
	p.send(f8, f8)
	p.has("이 창의 터미널")
	// 크기 물음이 칸 크기로 나온다
	p.send("stty size\r")
	p.has("19 80")
}

func TestE2ESplitAutoBig(t *testing.T) {
	buildHome(t)
	t.Parallel()
	if _, err := exec.LookPath("vim"); err != nil {
		t.Skip("vim 없음")
	}
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send("vim a.txt\r")
	p.has("F8 두 번: 나눈 화면으로")
	p.send(f8, f8) // 작게 두기
	p.has("이 창의 터미널")
	p.has("vim 쓰는 중")
	p.send(f8, f8)
	p.hasNot("이 창의 터미널")
	p.send("\x1b:q!\r")
	p.has("이 창의 터미널")
}

func TestE2ESplitOpenClose(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send(f8, "\r")
	p.ready(5)
	p.send("exit\r")
	p.until("다시 네 개", func(s string) bool { return !strings.Contains(s, " 5 ") })
	p.send("sleep 50\r")
	p.has("sleep")
	p.send(f8, "x")
	p.has("터미널을 닫을까요?")
	p.send("n")
	p.hasNot("터미널을 닫을까요?")
	p.send(f8, "x", "y")
	p.hasNot("sleep")
	for i := 0; i < 3; i++ {
		p.send("exit\r")
		p.pump(300 * time.Millisecond)
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatalf("마지막 exit 뒤에도 안 끝남\n%s", p.text())
	}
	p.pump(50 * time.Millisecond)
	if p.scr.Alt() || p.scr.Mouse != 0 || p.scr.HideCursor || p.scr.Bracket {
		t.Errorf("끝난 뒤 터미널 모드가 남음: alt=%v mouse=%d hide=%v paste=%v", p.scr.Alt(), p.scr.Mouse, p.scr.HideCursor, p.scr.Bracket)
	}
	if k := p.kids(); len(k) != 0 {
		t.Errorf("남은 프로세스 %v", k)
	}
}

// 창을 닫으면(SIGHUP) 칸들의 작업도 모두 끝나고, -r 로 배치와 화면을 다시 본다.
func TestE2ESplitHangupResume(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send(f8, "n", "\x00", "wkrdjq", "\t", "\x00", "memo1", "\r")
	p.has("1 작업")
	p.has("memo1")
	p.send("echo keep''me\r")
	p.has("keepme")
	p.send("sleep 77\r")
	p.has("sleep")
	p.send(f8, "l", "3")
	p.pump(300 * time.Millisecond)
	p.cmd.Process.Signal(syscall.SIGHUP)
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("SIGHUP 뒤에도 안 끝남")
	}
	time.Sleep(200 * time.Millisecond)
	if k := p.kids(); len(k) != 0 {
		t.Errorf("남은 프로세스 %v", k)
	}
	q := startSplit(t, 42, 189, p.home, "-r")
	q.ready(3)
	q.has("1 작업")
	q.has("memo1")
	q.has("숨김")
	q.pump(300 * time.Millisecond)
	q.send("\x1b[5~")
	q.has("keepme")
	q.has("줄 위")
	q.send("\x1b")
	q.hasNot("줄 위")
}

// 마우스는 F8 을 눌렀을 때만 받는다 (평소에는 끌어서 복사가 그대로 된다).
func TestE2ESplitMouse(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	if p.scr.Mouse != 0 {
		t.Fatal("평소에 마우스를 받고 있음")
	}
	p.send(f8)
	if p.scr.Mouse != 1002 || !p.scr.MouseSGR {
		t.Errorf("F8 뒤 마우스 %d", p.scr.Mouse)
	}
	p.send("\x1b[<0;109;5M", "\x1b[<32;130;5M", "\x1b[<0;130;5m", "\x1b")
	p.pump(200 * time.Millisecond)
	if p.scr.Mouse != 0 {
		t.Error("Esc 뒤에도 마우스를 받음")
	}
	p.send("stty size\r")
	p.has("19 101")
	p.send(f8, "\x1b[<0;150;30M") // 4번 칸 누르기
	p.pump(100 * time.Millisecond)
	if p.scr.Mouse != 0 {
		t.Error("칸을 누른 뒤에도 마우스를 받음")
	}
	p.send("echo in''4\r")
	p.until("4번 칸에 씀", func(s string) bool {
		for i, l := range strings.Split(s, "\n") {
			if strings.Contains(l, "in4") {
				return i > 20 && strings.Index(l, "in4") > strings.LastIndex(l, "│")-1
			}
		}
		return false
	})
}

func TestE2ESplitFind(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send("echo No sp''ace left\r")
	p.has("No space left")
	p.send("cd /usr/lib\r")
	p.has(":/usr/lib")
	p.send(f8, "3")
	p.pump(300 * time.Millisecond)
	p.send(f8, "/")
	p.has("작업 찾기")
	p.send("no space")
	p.has("줄에서 찾음")
	p.send("\x1b[C")
	p.has("그때 나온 출력")
	p.send("\x1b", "\x15", "cd /usr")
	p.has("cd /usr/lib")
	p.send("\r")
	p.has("그 칸으로 옮겼습니다")
}

// 평소 gosh 안에서도 켤 수 있고, 칸 안에서는 또 켤 수 없다. 평소 gosh 는 나눈 화면의 신호를 보내지 않는다.
func TestE2ESplitInsideGosh(t *testing.T) {
	p := startGosh(t, 42, 189)
	n := p.out.Len()
	p.send("echo hi\r")
	p.waitPrompt(n)
	if strings.Contains(p.out.String(), "7717;") {
		t.Error("평소 gosh 가 나눈 화면 신호를 보냄")
	}
	s := &sterm{t: t, m: p.m, cmd: p.cmd, scr: vt.New(42, 189), data: p.data, done: p.done}
	s.send("gosh -split\r")
	s.has("이 창의 터미널")
	s.ready(4)
	s.send("gosh -split\r")
	s.has("이미 나눈 화면 안입니다")
	s.send(f8, "q", "y")
	s.until("평소 gosh 로 돌아옴", func(x string) bool { return !s.scr.Alt() && strings.Contains(x, "F2 도구") })
	s.send("echo ba''ck\r")
	s.has("back")
}
