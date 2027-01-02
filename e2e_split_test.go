package main

// e2e_split_test.go — gosh -split 을 PTY 로 띄우고, 바깥 터미널 자리에 internal/vt 를 놓아 보이는 화면을 확인한다.

import (
	"bytes"
	"fmt"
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
	"gosh/internal/xclip"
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
	all  []byte // 받은 것 그대로
}

func startSplit(t *testing.T, rows, cols int, home string, args ...string) *sterm {
	t.Helper()
	bin := buildHome(t)
	var env []string
	for len(args) > 0 && strings.HasPrefix(args[0], "DISPLAY=") {
		env, args = append(env, args[0]), args[1:]
	}
	return startTerm(t, rows, cols, home, env, filepath.Join(bin, "bin", "gosh"), append([]string{"-split"}, args...)...)
}

// startTerm 은 rows×cols 터미널에서 name 을 띄운다.
func startTerm(t *testing.T, rows, cols int, home string, env []string, name string, args ...string) *sterm {
	t.Helper()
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
	unix.IoctlSetWinsize(int(sl.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols), Xpixel: uint16(cols * 8), Ypixel: uint16(rows * 16)})
	if home == "" {
		home = t.TempDir()
	}
	cmd := exec.Command(name, args...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "SHELL=/bin/tcsh", "TERM=xterm-256color", "PATH=" + os.Getenv("PATH"),
		"GOSH_SHELL=" + mustLook("tcsh"), "GOSH_HISTORY=" + filepath.Join(home, "hist"), "LANG=C.UTF-8", "USER=tester"}
	cmd.Env = append(cmd.Env, env...)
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
			p.all = append(p.all, b...)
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

func (p *sterm) has(s string) {
	p.t.Helper()
	p.until(s, func(t string) bool { return strings.Contains(t, s) })
}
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
	p.until("칸 "+strconv.Itoa(n)+"개의 프롬프트", func(t string) bool {
		return strings.Count(t, "대기") >= n && strings.Count(t, "#")+strings.Count(t, ">") >= n
	})
	if p.pump(100 * time.Millisecond); strings.Contains(p.text(), "누가 쓰고 있나요?") {
		p.send("\x1b") // root 가 X 화면에서 처음 켜면 이름을 묻는다
		p.hasNot("누가 쓰고 있나요?")
	}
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

// F8 없이 Alt+방향키로 옆 칸에 간다. 친 글은 옮겨 간 칸에만 들어간다.
func TestE2ESplitAltArrow(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	where := func(mark string, right, low bool) {
		t.Helper()
		p.send("echo " + mark[:1] + "''" + mark[1:] + "\r")
		p.until(mark, func(s string) bool {
			for y, l := range strings.Split(s, "\n") {
				if i := strings.Index(l, mark); i >= 0 {
					return (i > strings.LastIndex(l, "│")) == right && (y > 20) == low
				}
			}
			return false
		})
	}
	p.send("\x1b[1;3C")
	where("aa1", true, false)
	p.send("\x1b[1;3B")
	where("bb2", true, true)
	p.m.Write([]byte("\x1b[1;3")) // 두 조각으로 온 키
	time.Sleep(5 * time.Millisecond)
	p.send("D")
	where("cc3", false, true)
	p.send("\x1b\x1b[A") // Alt 를 ESC 로 보내는 터미널
	where("dd4", false, false)
	p.send("\x1b[1;3A", "\x1b[1;3D") // 더 갈 칸이 없으면 그대로, 글자도 남지 않는다
	where("ee5", false, false)
	p.send("echo x\x1b[1;3Cecho y''z\r") // 한 번에 온 키도 차례대로
	p.until("yz", func(s string) bool {
		for _, l := range strings.Split(s, "\n") {
			if i := strings.Index(l, "yz"); i >= 0 {
				return i > strings.LastIndex(l, "│")
			}
		}
		return false
	})
	if strings.Contains(p.text(), "1;3") {
		t.Errorf("칸에 키가 글자로 남음\n%s", p.text())
	}
}

// 크게 본 프로그램에는 Alt+방향키가 그대로 간다. F8 F8 로 크게 본 셸에서는 칸을 옮긴다.
func TestE2ESplitAltArrowBig(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send("sh -c 'printf \"\\033[?1049h\"; stty raw -echo; dd bs=1 count=6 2>/dev/null | od -An -c; stty sane; sleep 1; printf \"\\033[?1049l\"'\r")
	p.has("F8 두 번: 나눈 화면으로")
	p.send("\x1b[1;3C")
	p.has("033   [   1   ;   3   C")
	p.has("이 창의 터미널")
	p.send(f8, f8)
	p.has("F8 두 번: 나눈 화면으로")
	p.send("\x1b[1;3C")
	p.has("이 창의 터미널")
	p.has("Alt+방향키 칸 옮기기")
}

// 처음 칸은 창 전체 크기로 떴다가 바로 작아진다. gosh 가 뜨는 사이에 크기가 바뀌어도 놓치지 않는다.
func TestE2ESplitSizeAtStart(t *testing.T) {
	buildHome(t)
	for i := 0; i < 12; i++ {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			p := startSplit(t, 42, 189, "")
			p.ready(4)
			p.send("stty size\r")
			p.has("19 80")
		})
	}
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

// 나눈 화면은 vim 이 켜진 바로 뒤에 칸을 키운다. 작은 크기를 보고 열지 않은 치트시트도 그때 열려야 한다.
func TestE2EVimGrow(t *testing.T) {
	home := buildHome(t)
	t.Parallel()
	vim, err := exec.LookPath("vim")
	if err != nil {
		t.Skip("vim 없음")
	}
	const sheet = "gosh Vim 치트시트"
	pane, off := "GOSH_SPLIT_PANE=1", "GOSH_CHEAT_AUTO=off"
	for _, c := range []struct {
		name string
		env  []string
		args string
		cols int // 켤 때의 폭
		keys string
		wait time.Duration // 켠 뒤 커질 때까지
		want bool
	}{
		{"나눈 화면", []string{pane}, "a", 79, "", 0, true},
		{"나눈 화면에서 ssh", []string{"SSH_CONNECTION=1"}, "a", 79, "", 0, true},
		{"vim -O", []string{pane}, "-O a b", 79, "", 0, true},
		{"평소 gosh", nil, "a", 79, "", 0, false},
		{"켠 지 오래", []string{pane}, "a", 79, "", 2200 * time.Millisecond, false},
		{"자동끔", []string{pane, off}, "a", 79, "", 0, false},
		{"vimdiff", []string{pane}, "-d a b", 79, "", 0, false},
		{"닫은 치트시트", []string{pane}, "a", 95, "\x1b[17~", 0, false},
	} {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := t.TempDir()
			for _, f := range []string{"a", "b"} {
				os.WriteFile(filepath.Join(d, f), []byte(strings.Repeat("내용 "+f+"\n", 60)), 0o644)
			}
			p := startTerm(t, 20, c.cols, d, append(c.env, "GOSH_HOME="+home), vim,
				append([]string{"-n", "-u", filepath.Join(home, "etc", "vimrc")}, strings.Fields(c.args)...)...)
			p.has("내용 a")
			if c.keys != "" {
				p.has(sheet)
				p.send(c.keys)
				p.hasNot(sheet)
			}
			p.pump(100*time.Millisecond + c.wait)
			p.scr.Resize(40, 189, false)
			unix.IoctlSetWinsize(int(p.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 189})
			p.pump(600 * time.Millisecond)
			if c.want {
				p.has(sheet)
			} else {
				p.hasNot(sheet)
			}
		})
	}
}

// vim 9 는 켜지는 사이에 온 크기 변경을 놓쳐 왼쪽 위에 작게 남는 일이 있다. 커진 뒤에 한 번 더 알린다.
func TestE2ESplitNudge(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	os.WriteFile(filepath.Join(p.home, "w.sh"), []byte("trap 'n=$((n+1)); echo 알림-$n' WINCH\nprintf '\\033[?1049h'\nfor i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do sleep 0.1; done\necho 모두-$n-끝\nsleep 9\n"), 0o644)
	p.send("sh w.sh\r")
	p.has("모두-2-끝")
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
	p.send(f8, "m", f8, "m") // 마우스를 터미널에 맡기면 F8 을 누른 동안만 받는다
	if p.scr.Mouse != 0 {
		t.Fatal("맡긴 뒤에도 마우스를 받고 있음")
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

// press·release·to 는 마우스다. 자리는 화면 왼쪽 위를 0,0 으로 센다.
func (p *sterm) mouse(b, x, y int, up string) {
	p.send("\x1b[<" + strconv.Itoa(b) + ";" + strconv.Itoa(x+1) + ";" + strconv.Itoa(y+1) + up)
}

func (p *sterm) click(x, y int) { p.mouse(0, x, y, "M"); p.mouse(0, x, y, "m") }
func (p *sterm) dragTo(x, y, x2, y2 int) {
	p.mouse(0, x, y, "M")
	p.mouse(32, (x+x2)/2, (y+y2)/2, "M")
	p.mouse(32, x2, y2, "M")
	p.mouse(0, x2, y2, "m")
}

// inPane 은 글이 그 칸(1 왼쪽 위 · 2 오른쪽 위 · 3 왼쪽 아래 · 4 오른쪽 아래)에 나오기를 기다린다.
func (p *sterm) inPane(n int, want string) {
	p.t.Helper()
	p.until(strconv.Itoa(n)+"번 칸의 "+want, func(s string) bool {
		for y, l := range strings.Split(s, "\n") {
			c := strings.Split(l, "│")
			if k := 1 + (n-1)%2; len(c) == 3 && strings.Contains(c[k], want) && (y > 20) == (n > 2) {
				return true
			}
		}
		return false
	})
}

// 아무 키도 누르지 않고 옆 칸을 누르면 그 칸에 바로 친다. 누른 것은 안의 프로그램에 가지 않는다.
func TestE2ESplitClick(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	if p.scr.Mouse != 1002 || strings.Contains(p.text(), "□") {
		t.Errorf("처음 마우스 %d. 제목 단추는 F8 을 눌러야 보인다\n%s", p.scr.Mouse, p.text())
	}
	p.click(150, 10)
	p.send("echo on''e\r")
	p.inPane(2, "one")
	p.click(60, 30)
	p.click(60, 30) // 지금 칸을 눌러도 아무 일이 없다
	p.send("echo tw''o\r")
	p.inPane(3, "two")
	p.click(150, 21) // 제목 줄
	p.send("echo fo''ur\r")
	p.inPane(4, "four")
	// 경계는 F8 없이 끌리지 않는다
	p.dragTo(108, 4, 130, 4)
	p.click(60, 5)
	p.send("stty size\r")
	p.has("19 80")
	if s := p.text(); strings.Contains(s, "<0;") || strings.Contains(s, "0;15") {
		t.Errorf("누른 것이 글자로 들어감\n%s", s)
	}
	// 마우스를 바라는 프로그램에도 F8 m 으로 켜기 전에는 넘기지 않는다
	p.click(150, 30)
	p.send("sh -c 'printf \"\\033[?1000h\\033[?1006h\"; stty raw -echo; dd bs=1 count=9 2>/dev/null | od -An -c; stty sane; printf \"\\033[?1000l\"'\r")
	p.pump(300 * time.Millisecond)
	p.click(150, 30)
	p.pump(200 * time.Millisecond)
	if strings.Contains(p.text(), "033   [   <") {
		t.Errorf("누른 것이 프로그램에 감\n%s", p.text())
	}
	p.send(f8, "m")
	p.has("마우스를 안의 프로그램에 넘깁니다")
	p.click(150, 30)
	p.has("033   [   <   0")
	// 크게 보면 터미널에 맡긴다
	p.send(f8, f8)
	p.has("F8 두 번: 나눈 화면으로")
	if p.scr.Mouse != 0 {
		t.Errorf("크게 본 셸에서 마우스 %d", p.scr.Mouse)
	}
}

// 끌면 누른 칸 안에서만 고른다. X 가 없어도 이 창 안에서는 가운데 단추로 붙인다.
func TestE2ESplitSelect(t *testing.T) {
	buildHome(t)
	t.Parallel()
	home := t.TempDir()
	p := startSplit(t, 42, 189, home)
	p.ready(4)
	p.send("echo on''e two-three.txt\r")
	p.inPane(1, "one two")
	p.click(150, 5)
	p.send("echo NEXT\r")
	p.inPane(2, "NEXT")
	// 1번 칸은 28열부터, 출력은 3번째 줄이다. 2번 칸까지 끌고 나가도 1번 칸에서 멈춘다
	p.dragTo(28, 2, 160, 2)
	p.has("복사했습니다")
	p.click(60, 30)
	p.send("echo '<")
	p.mouse(1, 60, 30, "M")
	p.send(">'\r")
	p.inPane(3, "<one two-three.txt>")
	// 두 번 누르면 단어
	p.click(150, 30)
	for i := 0; i < 2; i++ {
		p.click(36, 2)
	}
	p.click(150, 30)
	p.send("echo '[")
	p.mouse(1, 150, 30, "M")
	p.send("]'\r")
	p.inPane(4, "[two-three.txt]")
	// F8 m 두 번: 끄기. 다음에 켤 때도 그대로다
	p.send(f8, "m", f8, "m")
	p.has("마우스를 터미널에 맡깁니다")
	if p.scr.Mouse != 0 {
		t.Errorf("끈 뒤 마우스 %d", p.scr.Mouse)
	}
	p.send(f8, "q", "y")
	<-p.done
	p = startSplit(t, 42, 189, home)
	p.ready(4)
	if p.scr.Mouse != 0 {
		t.Errorf("끈 채로 다시 켰을 때 마우스 %d", p.scr.Mouse)
	}
}

// 고른 글은 X 의 두 자리(가운데 단추, Ctrl+Shift+V)에 모두 들어가고, 다른 창에서 복사한 글도 붙는다.
func TestE2ESplitClipboard(t *testing.T) {
	buildHome(t)
	x, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("Xvfb 없음")
	}
	t.Parallel()
	const disp = ":95"
	xs := exec.Command(x, disp, "-screen", "0", "200x200x24", "-nolisten", "tcp")
	if err := xs.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { xs.Process.Kill(); xs.Wait() }()
	other := &xclip.Clip{Display: disp}
	defer other.Close()
	for i := 0; i < 60 && other.Set("처음") != nil; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	p := startSplit(t, 42, 189, "", "DISPLAY="+disp)
	p.ready(4)
	long := strings.Repeat("0123456789", 20) // 칸(80)보다 길어 접힌다
	p.send("printf '%s\\n' a''1 '한글 둘' " + long + " end\r")
	p.inPane(1, "end")
	p.click(150, 10)
	p.send("seq 901 909\r")
	p.inPane(2, "909")
	var y0, y1 int
	for y, l := range strings.Split(p.text(), "\n") {
		c := strings.Split(l, "│")
		if len(c) == 3 && strings.TrimRight(c[1], " ") == "a1" {
			y0 = y
		}
		if len(c) == 3 && strings.TrimRight(c[1], " ") == "end" {
			y1 = y
		}
	}
	check := func(what, want string) {
		t.Helper()
		p.pump(300 * time.Millisecond)
		for _, pr := range []bool{true, false} {
			if s, err := other.Get(pr); s != want || err != nil {
				t.Errorf("%s (primary=%v): %q, 바란 것 %q (%v)", what, pr, s, want, err)
			}
		}
	}
	p.dragTo(28, y0, 31, y1)
	check("여러 줄", "a1\n한글 둘\n"+long+"\nend")
	p.dragTo(31, y1, 28, y0) // 아래에서 위로
	check("거꾸로", "a1\n한글 둘\n"+long+"\nend")
	p.dragTo(29, y0+1, 32, y0+1) // 두 칸 글자의 가운데에서 시작해도 글자째 고른다
	check("한글", "한글 ")
	for i := 0; i < 3; i++ {
		p.click(40, y0+3)
	}
	check("세 번 눌러 접힌 줄", long)
	// 다른 창에서 복사한 것
	other.Set("from-other")
	p.click(60, 30)
	p.send("echo '(")
	p.mouse(1, 60, 30, "M")
	p.pump(200 * time.Millisecond)
	p.send(")'\r")
	p.inPane(3, "(from-other)")
	// 오른쪽 단추 메뉴
	p.click(150, 30)
	p.send("echo '{")
	p.mouse(2, 150, 30, "M")
	p.mouse(2, 150, 30, "m")
	p.has("붙여넣기")
	p.send("p")
	p.pump(200 * time.Millisecond)
	p.send("}'\r")
	p.inPane(4, "{from-other}")
}

// 끈 채로 칸 위로 나가면 지난 출력까지 이어 고르고, 휠은 마우스가 있는 칸을 올린다.
func TestE2ESplitSelectScroll(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send("seq 1 60\r")
	p.inPane(1, "60")
	p.click(150, 10)
	p.mouse(64, 60, 10, "M")
	p.inPane(1, "3줄 위")
	p.send("echo he''re\r")
	p.inPane(2, "here")
	p.mouse(65, 60, 10, "M")
	p.mouse(0, 29, 10, "M")
	p.mouse(32, 28, 0, "M")
	p.pump(700 * time.Millisecond)
	p.mouse(0, 28, 0, "m")
	p.has("복사했습니다")
	p.hasNot("복사했습니다")
}

// "cat 파일" 뒤를 끌어 두고, 엔터를 치고, 출력 끝에서 Shift+누르기: 밀려난 출력까지 모두 골라진다.
// 터미널(VTE)은 Shift 를 누른 누르기를 알려 주지 않으므로, Shift 를 누른 채 멈춘 자리(39)로 안다.
func TestE2ESplitExtend(t *testing.T) {
	buildHome(t)
	x, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("Xvfb 없음")
	}
	t.Parallel()
	const disp = ":94"
	xs := exec.Command(x, disp, "-screen", "0", "200x200x24", "-nolisten", "tcp")
	if err := xs.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { xs.Process.Kill(); xs.Wait() }()
	other := &xclip.Clip{Display: disp}
	defer other.Close()
	for i := 0; i < 60 && other.Set("처음") != nil; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	home := t.TempDir()
	p := startSplit(t, 42, 189, home, "DISPLAY="+disp)
	var want []string
	for i := 1; i <= 70; i++ {
		want = append(want, fmt.Sprintf("%d 번째 줄 %s", i, strings.Repeat("긴", i)))
	}
	os.WriteFile(filepath.Join(home, "f.txt"), []byte(strings.Join(want, "\n")+"\n"), 0o644)
	p.ready(4)
	p.send("cat ~/f.txt")
	p.inPane(1, "cat ~/f.txt")
	if p.scr.Mouse != 1002 {
		t.Errorf("끌기 전 마우스 %d", p.scr.Mouse)
	}
	row := strings.Split(strings.Split(p.text(), "\n")[1], "│")[1]
	end := 28 + len(row[:strings.Index(row, "f.txt")]) + 5 // 명령 바로 뒤의 빈칸
	p.dragTo(end, 1, end+6, 1)
	p.pump(100 * time.Millisecond)
	if p.scr.Mouse != 1003 {
		t.Errorf("끌어 둔 뒤 마우스 %d", p.scr.Mouse)
	}
	p.send("\r")
	p.inPane(1, "70 번째 줄")
	p.pump(700 * time.Millisecond)
	y := 0
	for i, l := range strings.Split(p.text(), "\n") {
		if c := strings.Split(l, "│"); len(c) == 3 && strings.Contains(c[1], "긴") && i < 20 {
			y = i // 출력의 마지막 줄
		}
	}
	check := func(what, want string) {
		t.Helper()
		var s string
		for i := 0; i < 15; i++ {
			p.pump(100 * time.Millisecond)
			if s, _ = other.Get(false); s == want {
				return
			}
		}
		i := 0
		for i < len(s) && i < len(want) && s[i] == want[i] {
			i++
		}
		t.Errorf("%s: %d 바이트(바란 것 %d), %d 부터 다름: %.60q", what, len(s), len(want), i, s[i:])
	}
	all := strings.Join(want, "\n")
	p.mouse(35, 60, 10, "M")
	p.mouse(39, 100, y-1, "M")
	p.mouse(39, 106, y, "M")
	check("Shift 를 누른 채 끝에서 멈춤", all)
	// 잘못 눌렀으면 다른 자리에서 다시
	p.mouse(39, 106, y-2, "M")
	check("한 줄 위에서 다시", strings.Join(want[:69], "\n"))
	// Ctrl+누르기는 터미널이 그대로 알려 준다
	p.mouse(16, 106, y, "M")
	p.mouse(16, 106, y, "m")
	check("Ctrl+누르기", all)
	p.mouse(2, 106, y-2, "M")
	p.mouse(2, 106, y-2, "m")
	p.has("여기까지 고르기")
	p.send("s")
	check("오른쪽 단추 메뉴", strings.Join(want[:69], "\n"))
	// 대문자를 치다가 마우스가 흔들린 것은 누른 것이 아니다
	other.Set("그대로")
	p.send("A")
	p.mouse(39, 60, 5, "M")
	p.send("B")
	p.pump(400 * time.Millisecond)
	check("글자를 치는 동안", "그대로")
	// 그냥 누르면 풀린다
	p.click(60, 5)
	p.pump(100 * time.Millisecond)
	if p.scr.Mouse != 1002 {
		t.Errorf("푼 뒤 마우스 %d", p.scr.Mouse)
	}
}

// 안쪽 gosh 가 아래 줄에서 묻는 동안에는 바깥의 "복사했습니다" 가 그 물음을 가리지 않는다.
func TestE2ESplitAskOverMsg(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send("seq 1 9\r")
	p.inPane(1, "9")
	p.click(150, 10)
	p.send("cat\r")
	p.has("실행 중")
	p.click(60, 10)
	p.dragTo(28, 3, 40, 6)
	p.has("복사했습니다")
	p.click(150, 10)
	p.mouse(1, 150, 10, "M")
	p.pump(500 * time.Millisecond)
	if !strings.Contains(p.text(), "y 보내기") {
		t.Errorf("묻는 줄이 가려짐\n%s", p.text())
	}
	p.dragTo(110, 1, 114, 1) // 묻는 동안 다시 복사해도
	p.pump(200 * time.Millisecond)
	if !strings.Contains(p.text(), "y 보내기") {
		t.Errorf("다시 복사한 뒤 묻는 줄이 가려짐\n%s", p.text())
	}
	p.send("y")
	p.inPane(2, "5")
}

// 화면에는 터미널이 모르는 제어열을 쓰지 않는다 (RHEL 8 의 GNOME Terminal 은 OSC 52 를 글자로 찍는다).
func TestE2ESplitNoOSC52(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send("echo on''e\r")
	p.inPane(1, "one")
	p.dragTo(28, 2, 30, 2)
	p.has("복사했습니다")
	if bytes.Contains(p.all, []byte("\x1b]52")) {
		t.Error("OSC 52 를 보냄")
	}
}

// 출력이 쏟아지는 동안 끌어도 누른 순간에 보이던 글을 그대로 고른다.
func TestE2ESplitSelectLive(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send("sh -c 'i=1000; while :; do i=$((i+1)); echo line$i; sleep .01; done'\r")
	p.inPane(1, "line1040")
	p.click(150, 10) // 2번 칸에 있다가 바로 1번 칸을 끈다
	p.mouse(0, 28, 5, "M")
	p.pump(150 * time.Millisecond)
	p.mouse(32, 33, 7, "M")
	p.pump(300 * time.Millisecond)
	var want []string
	for _, l := range strings.Split(p.text(), "\n")[5:8] {
		want = append(want, strings.TrimSpace(strings.Split(l, "│")[1]))
	}
	p.mouse(0, 35, 7, "m")
	p.pump(200 * time.Millisecond)
	p.click(60, 30)
	p.mouse(1, 60, 30, "M") // 여러 줄은 gosh 가 물어보며 보여 준다
	want[2] = want[2][:6]   // 여섯째 글자까지 끌었다
	for i, l := range want {
		p.inPane(3, strconv.Itoa(i+1)+" "+l+" ")
	}
}

// 전체 화면 프로그램 위의 휠은 방향키로 바뀌고, F8 m 으로 넘기면 프로그램이 그대로 받는다.
func TestE2ESplitWheelAlt(t *testing.T) {
	buildHome(t)
	t.Parallel()
	p := startSplit(t, 42, 189, "")
	p.ready(4)
	p.send("sh -c 'printf \"\\033[?1049h\"; stty raw -echo; dd bs=1 count=9 2>/dev/null | od -An -c; sleep 1; printf \"\\033[?1049l\"; stty sane'\r")
	p.pump(500 * time.Millisecond)
	p.send(f8, f8)
	p.until("나눈 화면", func(s string) bool { return strings.Count(s, "│") > 30 })
	p.mouse(64, 60, 10, "M")
	p.has("033   [   A 033   [   A 033   [   A")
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
