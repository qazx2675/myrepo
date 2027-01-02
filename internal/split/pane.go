package split

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"gosh/internal/shell"
	"gosh/internal/vt"
)

type state int

const (
	stIdle state = iota // 회색: 쉬는 중
	stRun               // 노랑 깜빡임: 실행 중
	stOK                // 초록: 성공으로 끝남
	stFail              // 빨강: 실패로 끝남
	stUse               // 파랑: ssh 로 들어가 있음·전체 화면 프로그램
)

// pane 은 터미널 하나다. 메인 루프만 만진다 (읽기·쓰기 고루틴은 따로).
type pane struct {
	n          int
	name, memo string
	scr        *vt.Screen
	ptm        *os.File
	fd, pid    int
	dead       bool
	deadAt     time.Time

	host, dir  string
	cmd, to    string // 도는 명령, ssh 로 들어간 서버
	rhost      string // ssh 너머 gosh 가 알려 준 서버와 폴더
	rdir, rcmd string
	running    bool
	remoteRun  bool
	st         state
	code       int
	since      time.Time // 명령을 시작한 때
	last       time.Time // 마지막으로 쓴 때
	id, rid    string

	status, lk string
	// ssh 너머 gosh 의 것 (있으면 이것을 보인다)
	rstatus, rlk string

	full      bool // 전체 화면을 쓰는 프로그램이 떴다
	small     bool // 그래도 작게 둔다 (끝날 때까지)
	stay      bool // 프롬프트가 돌아올 때까지 크게 둔다
	printed   int  // 명령을 시작할 때 쓴 글자 수
	altOff    time.Time
	scroll    int // 지난 출력을 올려 본 줄 수
	pushed    int
	outFrom   int // 이 명령의 출력이 시작된 줄 번호
	ready     bool
	rows, col int

	mu   sync.Mutex
	buf  []byte
	sig  chan struct{}
	ack  chan struct{}
	gone chan struct{} // 닫으면 읽기를 그만둔다
}

type event struct {
	p *pane
	b []byte // nil = 끝남
}

// childEnv 는 칸 안의 gosh 에 줄 환경이다.
func childEnv(tty string) []string {
	var env []string
	for _, e := range os.Environ() {
		k := e
		if i := strings.IndexByte(e, '='); i >= 0 {
			k = e[:i]
		}
		switch k {
		case "GOSH_ACTIVE", "GOSH_PID", "GOSH_INIT", "GOSH_E", "GOSH_B", "GOSH_VIMRC", "VIMINIT", "GOSH_RGREP", "GOSH_OUTER",
			"TERM", "VTE_VERSION", "XTERM_VERSION", "XTERM_SHELL", "XTERM_LOCALE", "KONSOLE_VERSION", "TMUX", "TMUX_PANE", "STY", "WINDOWID",
			"TERM_PROGRAM", "TERM_PROGRAM_VERSION", "GNOME_TERMINAL_SCREEN", "GNOME_TERMINAL_SERVICE",
			"LINES", "COLUMNS", shell.SplitVia, shell.SplitEnv:
			continue
		}
		env = append(env, e)
	}
	return append(env, "TERM=xterm-256color", "VTE_VERSION=5202", shell.SplitEnv+"="+tty)
}

// dirOK 는 폴더가 제때 대답하는지 본다: 멈춘 NFS 폴더에서 칸을 열다가 화면이 멈추지 않게.
func dirOK(d string) bool {
	if d == "" || d[0] != '/' {
		return false
	}
	c := make(chan bool, 1)
	go func() {
		fi, err := os.Stat(d)
		c <- err == nil && fi.IsDir()
	}()
	select {
	case ok := <-c:
		return ok
	case <-time.After(250 * time.Millisecond):
		return false
	}
}

// spawn 은 칸 하나에 gosh 를 띄운다.
func (a *App) spawn(n int, dir string, rows, cols int) (*pane, error) {
	m, sl, err := shell.OpenPTY()
	if err != nil {
		return nil, err
	}
	p := &pane{n: n, ptm: m, fd: shell.RawFd(m), rows: rows, col: cols, last: time.Now(), host: a.host,
		sig: make(chan struct{}, 1), ack: make(chan struct{}), gone: make(chan struct{})}
	p.scr = vt.New(rows, cols)
	p.scr.Reply = func(s string) { p.write([]byte(s)) }
	p.scr.Signal = func(s string) { a.signal(p, s) }
	shell.SetWinsize(shell.RawFd(sl), rows, cols)
	cmd := exec.Command(a.cfg.Exe, a.cfg.Args...)
	cmd.Env = childEnv(sl.Name())
	if dirOK(dir) {
		cmd.Dir = dir
		cmd.Env = append(cmd.Env, "PWD="+dir)
		p.dir = dir
	} else {
		p.dir, _ = os.Getwd()
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = sl, sl, sl
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	err = cmd.Start()
	sl.Close()
	if err != nil {
		m.Close()
		return nil, err
	}
	p.pid = cmd.Process.Pid
	cmd.Process.Release()
	go p.reader(a.ev)
	go p.writer()
	return p, nil
}

// reader 는 버퍼 하나로 읽는다. 메인 루프가 다 쓸 때까지 기다리므로 출력이 쏟아져도 쌓이지 않는다.
func (p *pane) reader(ev chan<- event) {
	buf := make([]byte, 32<<10)
	for {
		n, err := p.ptm.Read(buf)
		if n > 0 {
			select {
			case ev <- event{p, buf[:n]}:
			case <-p.gone:
				return
			}
			select {
			case <-p.ack:
			case <-p.gone:
				return
			}
		}
		if err != nil {
			select {
			case ev <- event{p, nil}:
			case <-p.gone:
			}
			return
		}
	}
}

func (p *pane) writer() {
	for range p.sig {
		p.mu.Lock()
		b := p.buf
		p.buf = nil
		p.mu.Unlock()
		for len(b) > 0 {
			n, err := p.ptm.Write(b)
			if err != nil {
				return
			}
			b = b[n:]
		}
	}
}

func (p *pane) write(b []byte) {
	if len(b) == 0 || p.dead {
		return
	}
	p.mu.Lock()
	p.buf = append(p.buf, b...)
	p.mu.Unlock()
	select {
	case p.sig <- struct{}{}:
	default:
	}
}

// resize 는 칸의 크기를 맞춘다.
func (p *pane) resize(rows, cols int) {
	if rows < 1 || cols < 2 || rows == p.rows && cols == p.col {
		return
	}
	p.rows, p.col = rows, cols
	p.scr.Resize(rows, cols, true)
	shell.SetWinsize(p.fd, rows, cols)
}

// fail 은 실패로 볼 끝 코드인지이다. grep·diff 의 1 은 "없음·다름" 이다.
func failed(cmd string, code int) bool {
	if code == 0 {
		return false
	}
	if code == 1 {
		f := strings.Fields(cmd)
		if i := strings.LastIndexByte(cmd, '|'); i >= 0 {
			f = strings.Fields(cmd[i+1:])
		}
		if len(f) > 0 {
			switch f[0][strings.LastIndexByte(f[0], '/')+1:] {
			case "grep", "egrep", "fgrep", "zgrep", "rgrep", "diff", "cmp", "test", "[", "which", "pgrep":
				return false
			}
		}
	}
	return true
}

// signal 은 칸 안의 gosh 가 보낸 신호를 처리한다.
func (a *App) signal(p *pane, s string) {
	i := strings.IndexByte(s, ';')
	if i < 0 {
		return
	}
	kind, body := s[:i], s[i+1:]
	switch kind {
	case "S", "L", "s", "l":
		var v string
		if json.Unmarshal([]byte(body), &v) != nil {
			return
		}
		switch kind {
		case "S":
			p.status = v
		case "L":
			p.lk = v
		case "s":
			p.rstatus = v
		case "l":
			p.rlk = v
		}
	case "U":
		a.scrollPage(p, 1)
	case "D":
		a.scrollPage(p, -1)
	case "R", "P":
		var g shell.Signal
		if json.Unmarshal([]byte(body), &g) != nil {
			return
		}
		if kind == "R" {
			a.started(p, g)
		} else {
			a.prompt(p, g)
		}
	}
	a.dirty = true
}

func (a *App) started(p *pane, g shell.Signal) {
	now := time.Now()
	p.last, p.since = now, now
	p.printed, p.outFrom = p.scr.Printed, p.scr.LineNo()
	p.scr.Cleared = false
	p.full, p.small, p.stay = false, false, false
	p.st = stRun
	if g.Via {
		p.remoteRun, p.rcmd, p.rhost, p.rdir, p.rid = true, g.Cmd, g.Host, g.Dir, g.ID
	} else {
		p.running, p.cmd, p.to, p.host, p.dir, p.id = true, g.Cmd, g.To, g.Host, g.Dir, g.ID
		p.rhost, p.rdir, p.rcmd = "", "", ""
		if g.To != "" {
			p.st = stUse
		}
	}
	a.logStart(p, g, now)
	a.wake()
}

func (a *App) prompt(p *pane, g shell.Signal) {
	now := time.Now()
	p.ready = true
	cmd, was := p.cmd, p.running
	if g.Via {
		cmd, was = p.rcmd, p.remoteRun
		p.remoteRun, p.rcmd, p.rhost, p.rdir = false, "", g.Host, g.Dir
	} else {
		p.running, p.cmd, p.to, p.host, p.dir = false, "", "", g.Host, g.Dir
		p.rstatus, p.rlk = "", ""
		p.remoteRun, p.rhost, p.rdir, p.rcmd = false, "", "", ""
	}
	if was {
		p.last = now
		switch {
		case !g.OK || g.Intr:
			p.st = stIdle
		case failed(cmd, g.Code):
			p.st, p.code = stFail, g.Code
		default:
			p.st = stOK
		}
		a.logEnd(p, g, cmd, now)
		if p != a.cur() && now.Sub(p.since) > 3*time.Second {
			w := "성공"
			if p.st == stFail {
				w = "실패 " + itoa(g.Code)
			} else if p.st == stIdle {
				w = "끝남"
			}
			a.say(itoa(p.n)+"번 "+p.label()+" 끝남: "+w, 6*time.Second)
		}
	}
	p.full, p.small, p.stay = false, false, false
	p.altOff = time.Time{}
	p.scr.Cleared = false
}

// label 은 목록·제목에 쓰는 이름이다.
func (p *pane) label() string {
	if p.name != "" {
		return p.name
	}
	return p.where()
}

// at 은 지금 있는 서버다.
func (p *pane) at() string {
	switch {
	case p.rhost != "":
		return p.rhost
	case p.to != "":
		return p.to
	}
	return p.host
}

// where 는 지금 있는 서버와 폴더다.
func (p *pane) where() string {
	switch {
	case p.rhost != "":
		return p.rhost + ":" + p.rdir
	case p.to != "":
		return p.to
	}
	return p.host + ":" + p.dir
}

// app 은 도는 프로그램 이름이다.
func (p *pane) app() string {
	c := p.cmd
	if p.to != "" || p.rhost != "" {
		c = p.rcmd
	}
	f := strings.Fields(c)
	if len(f) == 0 {
		return ""
	}
	return f[0][strings.LastIndexByte(f[0], '/')+1:]
}

// bar 는 지금 이 터미널의 상태줄과 lk 줄이다.
func (p *pane) bar() (status, lk string) {
	if p.rstatus != "" {
		return p.rstatus, p.rlk
	}
	return p.status, p.lk
}

func (p *pane) busy() bool { return p.running }

// watch 는 전체 화면 프로그램이 떴는지 본다 (출력이 온 뒤마다).
func (p *pane) watch(now time.Time) {
	if !p.ready || !p.running {
		return
	}
	alt := p.scr.Alt() || p.scr.HideCursor && p.scr.Cleared && p.scr.AppCursor // 뒤는 top: Alt-Screen 을 쓰지 않는다
	switch {
	case alt && !p.full:
		p.full = true
		// 시작하자마자 전체 화면이면 프로그램이 끝날 때까지 크게 둔다 (vim 의 :! 처럼 잠깐 나와도)
		p.stay = p.scr.Printed == p.printed && p.to == ""
		p.altOff = time.Time{}
	case alt:
		p.altOff = time.Time{}
	case p.full && !p.stay && p.altOff.IsZero():
		p.altOff = now // 잠깐 기다렸다가 돌아간다 (onTimer)
	}
}
