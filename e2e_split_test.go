package main

// e2e_split_test.go — gosh -split 을 PTY 로 띄우고, 바깥 터미널 자리에 internal/vt 를 놓아 보이는 화면을 확인한다.

import (
	"encoding/binary"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
	unix.IoctlSetWinsize(int(sl.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols), Xpixel: uint16(cols * 8), Ypixel: uint16(rows * 16)})
	if home == "" {
		home = t.TempDir()
	}
	var env []string
	for len(args) > 0 && strings.HasPrefix(args[0], "DISPLAY=") {
		env, args = append(env, args[0]), args[1:]
	}
	cmd := exec.Command(filepath.Join(bin, "bin", "gosh"), append([]string{"-split"}, args...)...)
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
		t.Fatal("평소에 마우스를 받고 있음") // DISPLAY 가 없으면 마우스 자리를 알 수 없어 F8 을 누른 동안만 받는다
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

// fakeX 는 마우스 자리만 알려 주는 X 서버다 (접속 인사와 QueryPointer 만 안다).
type fakeX struct {
	l    net.Listener
	mu   sync.Mutex
	x, y int
	mask int
	n    int      // 물어본 횟수
	xi   bool     // XInput2 를 안다: 움직이면 알려 준다
	mute bool     // 알려 주겠다고 하고는 알리지 않는다 (가상 마우스 등)
	sel  net.Conn // 알려 달라고 한 접속
}

func startX(t *testing.T, xi bool) (*fakeX, string) {
	t.Helper()
	for n := 400 + os.Getpid()%5000; n < 50000; n += 7 {
		l, err := net.Listen("tcp", "localhost:"+strconv.Itoa(6000+n))
		if err != nil {
			continue
		}
		f := &fakeX{l: l, xi: xi}
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go f.serve(c)
			}
		}()
		t.Cleanup(func() { l.Close() })
		return f, "localhost:" + strconv.Itoa(n) + ".0"
	}
	t.Fatal("빈 포트가 없음")
	return nil, ""
}

func (f *fakeX) serve(c net.Conn) {
	defer c.Close()
	h := make([]byte, 12)
	if _, err := io.ReadFull(c, h); err != nil {
		return
	}
	le := binary.LittleEndian
	pad := func(n int) int { return (n + 3) &^ 3 }
	io.CopyN(io.Discard, c, int64(pad(int(le.Uint16(h[6:])))+pad(int(le.Uint16(h[8:])))))
	r := make([]byte, 8+32+4+8+40)
	r[0] = 1
	le.PutUint16(r[2:], 11)
	le.PutUint16(r[6:], uint16((len(r)-8)/4))
	le.PutUint16(r[24:], 3) // 만든 곳 이름 길이
	r[28], r[29] = 1, 1     // 화면 하나, 형식 하나
	le.PutUint32(r[52:], 0x1d7)
	c.Write(r)
	seq := 0
	for {
		q := make([]byte, 4)
		if _, err := io.ReadFull(c, q); err != nil {
			return
		}
		q = append(q, make([]byte, 4*int(le.Uint16(q[2:]))-4)...)
		if _, err := io.ReadFull(c, q[4:]); err != nil {
			return
		}
		seq++
		a := make([]byte, 32)
		a[0] = 1
		le.PutUint16(a[2:], uint16(seq))
		f.mu.Lock()
		switch {
		case q[0] == 38 && le.Uint32(q[4:]) == 0x1d7:
			a[1] = 1
			f.n++
			le.PutUint16(a[16:], uint16(f.x))
			le.PutUint16(a[18:], uint16(f.y))
			le.PutUint16(a[24:], uint16(f.mask))
		case q[0] == 98 && strings.HasPrefix(string(q[8:]), "XInputExtension"):
			if f.xi {
				a[8], a[9] = 1, 131
			}
		case q[0] == 131 && q[1] == 47:
			le.PutUint16(a[8:], 2)
		case q[0] == 131 && q[1] == 46: // 답이 없는 요청
			f.sel = nil
			if le.Uint32(q[16:]) == 1<<17 {
				f.sel = c
			}
			a = nil
		default:
			a[0] = 0
		}
		c.Write(a)
		f.mu.Unlock()
	}
}

// hand 는 마우스를 글자 자리(0부터)로 옮긴다. 터미널처럼 모드가 켜져 있을 때만 프로그램에 알린다.
type hand struct {
	p *sterm
	f *fakeX
}

func (h hand) to(x, y int) {
	h.f.mu.Lock()
	h.f.x, h.f.y = 300+x*8+3, 100+y*16+7 // 창은 화면의 (300,100) 에 있고 글자 하나는 8×16 이다
	if h.f.sel != nil && !h.f.mute {
		e := make([]byte, 36)
		e[0], e[1], e[4], e[8] = 35, 131, 1, 17
		h.f.sel.Write(e)
	}
	h.f.mu.Unlock()
	h.p.pump(30 * time.Millisecond)
	if h.p.scr.Mouse == 1003 {
		h.p.send("\x1b[<35;" + strconv.Itoa(x+1) + ";" + strconv.Itoa(y+1) + "M")
	}
	h.p.pump(120 * time.Millisecond)
}

func (h hand) click(x, y int) {
	if h.p.scr.Mouse != 0 {
		at := strconv.Itoa(x+1) + ";" + strconv.Itoa(y+1)
		h.p.send("\x1b[<0;" + at + "M")
		if h.p.scr.Mouse != 0 {
			h.p.send("\x1b[<0;" + at + "m")
		}
	}
	h.p.pump(100 * time.Millisecond)
}

func (h hand) native(what string, want bool) {
	h.p.t.Helper()
	h.p.pump(150 * time.Millisecond)
	if (h.p.scr.Mouse == 0) != want {
		h.p.t.Errorf("%s: 마우스 모드 %d", what, h.p.scr.Mouse)
	}
}

// 옆 칸을 처음 누르면 칸만 옮긴다. 마우스가 지금 칸 위에 있으면 터미널에 맡겨, 누르고 끄는 것이 평소와 같다.
func TestE2ESplitClick(t *testing.T) {
	buildHome(t)
	t.Parallel()
	f, disp := startX(t, true)
	home := t.TempDir()
	p := startSplit(t, 42, 189, home, "DISPLAY="+disp)
	p.ready(4)
	h := hand{p, f}
	p.until("마우스 기다림", func(string) bool { return p.scr.Mouse == 1003 })
	h.to(60, 5)
	h.native("1번 칸 위", true)
	h.to(70, 9)
	h.native("1번 칸 안에서 움직임", true)
	p.pump(1300 * time.Millisecond)
	h.to(72, 9) // 움직임 알림이 실제로 오는 것을 본 뒤부터는 거의 묻지 않는다
	p.pump(1500 * time.Millisecond)
	f.mu.Lock()
	n := f.n
	f.mu.Unlock()
	p.pump(time.Second)
	if f.mu.Lock(); f.n > n+2 {
		t.Errorf("마우스가 쉬는데 1초에 %d번 물음", f.n-n)
	}
	f.mu.Unlock()
	h.to(150, 30)
	h.native("4번 칸 위", false)
	h.click(150, 30)
	h.native("4번 칸을 누른 뒤", true)
	p.send("echo in''4\r")
	p.until("4번 칸에 씀", func(s string) bool {
		for i, l := range strings.Split(s, "\n") {
			if strings.Contains(l, "in4") {
				return i > 20 && strings.Index(l, "in4") > strings.LastIndex(l, "│")-1
			}
		}
		return false
	})
	if s := p.text(); strings.Contains(s, "<0;") || strings.Contains(s, "<35;") {
		t.Errorf("마우스가 글자로 들어감\n%s", s)
	}
	// 지금 칸에서 누른 채 밖으로 끄는 동안에는 건드리지 않는다
	f.mu.Lock()
	f.mask = 0x100
	f.mu.Unlock()
	h.to(60, 5)
	h.native("끌고 있는 동안", true)
	f.mu.Lock()
	f.mask = 0
	f.mu.Unlock()
	h.native("놓은 뒤 1번 칸 위", false)
	// 키로 칸을 옮겨도 마우스 자리를 따라간다
	p.send("\x1b[1;3A", "\x1b[1;3D")
	h.native("Alt+방향키로 1번 칸에 온 뒤", true)
	// 경계는 F8 없이 끌리지 않는다
	h.to(108, 4)
	p.send("\x1b[<0;109;5M", "\x1b[<32;130;5M", "\x1b[<0;130;5m", "stty size\r")
	p.has("19 80")
	// 크게 보면 터미널에 맡긴다
	h.to(150, 30)
	p.send(f8, f8)
	p.has("F8 두 번: 나눈 화면으로")
	h.native("크게", true)
	p.send(f8, f8)
	p.has("이 창의 터미널")
	h.native("다시 나눈 뒤", false)
	// 창 크기를 바꾼 뒤에도 지금 칸에 들어갔다가 나온 것을 바로 안다
	h.to(150, 30)
	h.click(150, 30)
	for _, c := range []int{180, 189} {
		unix.IoctlSetWinsize(int(p.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 42, Col: uint16(c), Xpixel: uint16(c * 8), Ypixel: 42 * 16})
		p.scr.Resize(42, c, false)
		p.pump(300 * time.Millisecond)
		h.to(150, 31)
		h.native("크기를 바꾼 뒤 4번 칸 위", true)
		h.to(60, 5)
		h.native("크기를 바꾼 뒤 1번 칸 위", false)
	}
	h.click(60, 5)
	// 왼쪽 목록을 눌러도 옮긴다
	h.to(5, 3)
	h.click(5, 3)
	h.native("목록 위", false)
	// F8 m: 늘 켜기 → 끄기. 고른 것은 다음에도 그대로다
	p.send(f8, "m")
	p.has("마우스를 늘 켰습니다")
	p.has("복사 Shift+끌기")
	if p.scr.Mouse != 1002 {
		t.Errorf("늘 켠 뒤 %d", p.scr.Mouse)
	}
	p.send("\x1b[<0;109;5M", "\x1b[<32;130;5M", "\x1b[<0;130;5m", "\x1b[<0;60;5M", "\x1b[<0;60;5m")
	p.pump(200 * time.Millisecond)
	p.send("stty size\r")
	p.has("19 101")
	p.send(f8, "m")
	p.has("마우스를 껐습니다")
	h.native("끈 뒤", true)
	p.send(f8, "q", "y")
	<-p.done
	p = startSplit(t, 42, 189, home, "DISPLAY="+disp)
	p.ready(4)
	hand{p, f}.native("끈 채로 다시 시작", true)
}

// XInput2 가 없거나, 있어도 움직임을 알려 주지 않는 X 서버에서는 때맞춰 묻는다.
func TestE2ESplitClickOldX(t *testing.T) {
	buildHome(t)
	t.Parallel()
	for _, xi := range []bool{false, true} {
		t.Run(strconv.FormatBool(xi), func(t *testing.T) { testOldX(t, xi) })
	}
}

func testOldX(t *testing.T, xi bool) {
	f, disp := startX(t, xi)
	f.mute = true
	p := startSplit(t, 42, 189, "", "DISPLAY="+disp)
	p.ready(4)
	h := hand{p, f}
	p.until("마우스 기다림", func(string) bool { return p.scr.Mouse == 1003 })
	h.to(60, 5)
	p.pump(2 * time.Second)
	h.native("1번 칸 위", true)
	h.to(150, 30)
	h.native("4번 칸 위", false)
}

// X 가 마우스 자리를 모르면 (Wayland 창 등) 마우스를 받지 않고 평소대로 둔다.
func TestE2ESplitClickNoPointer(t *testing.T) {
	buildHome(t)
	t.Parallel()
	_, disp := startX(t, false)
	p := startSplit(t, 42, 189, "", "DISPLAY="+disp)
	p.ready(4)
	p.until("마우스 기다림", func(string) bool { return p.scr.Mouse == 1003 })
	for x := 112; x < 186; x += 4 {
		if p.scr.Mouse == 1003 {
			p.send("\x1b[<35;" + strconv.Itoa(x) + ";30M")
		}
	}
	p.until("그만둠", func(string) bool { return p.scr.Mouse == 0 })
	p = startSplit(t, 42, 189, "", "DISPLAY=localhost:1")
	p.ready(4)
	hand{p, nil}.native("X 가 없음", true)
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
