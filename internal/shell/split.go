package shell

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	"gosh/internal/autostart"
	"gosh/internal/recent"
	"gosh/internal/vt"
	"gosh/internal/width"

	"golang.org/x/sys/unix"
)

// 나눈 화면(gosh -split)의 칸 안에서 도는 gosh 가 바깥에 알리는 것과, 작업 기록.
//
// 칸 안에서는 상태줄·lk 줄을 직접 그리지 않고 글로 보낸다. 바깥이 맨 아래에 지금 칸 것 한 벌만 그린다.
// 신호는 OSC 7717 이라 화면에는 보이지 않는다. 평소 gosh(GOSH_SPLIT 없음)는 아무것도 보내지 않는다.

const (
	// SplitEnv 는 바깥이 칸마다 넣는 변수다 (칸의 터미널 이름, 예: /dev/pts/7).
	SplitEnv = "GOSH_SPLIT_PANE"
	// SplitVia 는 ssh 로 이어 간 원격 gosh 에 "바깥에 알려도 된다" 를 전한다.
	SplitVia = "GOSH_SPLIT_VIA"
)

type splitState struct {
	on, via  bool
	status   string // 마지막으로 보낸 상태줄
	lk       string
	bypass   bool // gosh -split 이 이 창에서 도는 중: 키를 손대지 않고 넘긴다
	rec      *recent.Writer
	id       string
	n        int
	at       time.Time
	intr     bool // Ctrl+C 를 눌렀다
	code     int
	codeOK   bool
	started  bool
	lastLine string
}

// Signal 은 바깥에 보내는 내용이다. 항목은 더하기만 한다.
type Signal struct {
	Cmd  string `json:"c,omitempty"`
	Dir  string `json:"d,omitempty"`
	Host string `json:"h,omitempty"`
	To   string `json:"to,omitempty"`
	Code int    `json:"x"`
	OK   bool   `json:"ok,omitempty"` // Code 를 안다
	Intr bool   `json:"i,omitempty"`
	Via  bool   `json:"v,omitempty"` // ssh 로 들어간 서버의 gosh 가 보냈다
	ID   string `json:"id,omitempty"`
}

func (s *Session) splitInit() {
	s.sp.via = os.Getenv(SplitVia) != ""
	s.sp.on = s.sp.via || paneTTY() != ""
	if s.sp.on {
		s.cfg.NoStatus = true
		return // 작업 기록은 바깥이 신호를 받아 쓴다
	}
	s.sp.rec = recent.NewWriter(recent.Dir(s.cfg.HistPath), "", s.host)
}

// paneTTY 는 지금 터미널이 나눈 화면의 칸이면 그 이름이다.
// 칸에서 띄운 xterm·tmux 안의 gosh 는 변수를 물려받아도 터미널이 달라 칸으로 치지 않는다.
func paneTTY() string {
	v := os.Getenv(SplitEnv)
	if v == "" {
		return ""
	}
	if t, err := os.Readlink("/proc/self/fd/0"); err != nil || t != v {
		return ""
	}
	return v
}

// InPane 은 나눈 화면의 칸 안인지이다 (칸의 gosh 가 띄운 셸에서 쳤거나, 칸 터미널 자체).
func InPane() bool {
	return paneTTY() != "" || os.Getenv(SplitEnv) != "" && os.Getenv("GOSH_ACTIVE") == "1"
}

// kind 는 신호 이름이다. ssh 너머 gosh 의 것은 소문자로 보내 이 서버의 것과 섞이지 않게 한다.
func (p *splitState) kind(k string) string {
	if p.via {
		return strings.ToLower(k)
	}
	return k
}

func (s *Session) splitSend(kind string, v interface{}) {
	if !s.sp.on {
		return
	}
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.out.WriteString("\x1b]" + vt.SignalPrefix + kind + ";" + string(b) + "\x07")
}

// splitSync 는 상태줄 내용이 바뀌었으면 바깥에 보낸다. 제어열 중간에는 보내지 않는다.
func (s *Session) splitSync() {
	if !s.sp.on || !s.vt.inGround() || len(s.hlHold) > 0 || s.mode == mStartup {
		return
	}
	var b strings.Builder
	for _, p := range s.statusParts() {
		st := strings.TrimSuffix(p.style, "\x00hint")
		b.WriteString(st + p.text + statusBG)
	}
	if v := b.String(); v != s.sp.status {
		s.sp.status = v
		s.splitSend(s.sp.kind("S"), v)
	}
}

// splitLK 는 lk 바로가기 줄을 보낸다 (프롬프트마다, 바뀌었을 때만).
func (s *Session) splitLK() {
	if !s.sp.on {
		return
	}
	rows, cols := s.rows, s.cols
	s.rows, s.cols = 60, 400
	l := s.lkRows()
	s.rows, s.cols = rows, cols
	v := ""
	if len(l) > 0 {
		v = strings.TrimRight(width.Truncate(l[0], 4000), " ")
	}
	if v != s.sp.lk {
		s.sp.lk = v
		s.splitSend(s.sp.kind("L"), v)
	}
}

// workStart 는 csh 에 보낸 줄을 알리고 기록한다. 빈칸으로 시작한 줄은 기록하지 않는다 (명령 기록과 같음).
func (s *Session) workStart(line string) {
	trim := strings.TrimSpace(line)
	s.sp.started = trim != ""
	s.sp.intr = false
	if trim == "" {
		return
	}
	hide := line[0] == ' ' || line[0] == '\t'
	to, _ := autostart.SSHTarget(line)
	s.sp.n++
	s.sp.at = time.Now()
	s.sp.id = strconv.FormatInt(s.sp.at.UnixMilli(), 36) + "-" + strconv.Itoa(os.Getpid()) + "-" + strconv.Itoa(s.sp.n)
	dir := s.shellCwd()
	sig := Signal{Dir: dir, Host: s.host, To: to, Via: s.sp.via, ID: s.sp.id}
	if !hide {
		sig.Cmd = trim
	}
	s.splitSend("R", sig)
	if hide {
		s.sp.id = ""
		return
	}
	s.sp.rec.Add(recent.Event{K: "S", T: s.sp.at.UnixMilli(), ID: s.sp.id, PID: os.Getpid(), Host: s.host, Dir: dir, Cmd: trim, To: to, Disp: recent.Screen()})
}

// workEnd 는 프롬프트가 돌아왔음을 알린다.
func (s *Session) workEnd() {
	if s.sp.started && s.sp.id != "" {
		e := recent.Event{K: "E", T: time.Now().UnixMilli(), ID: s.sp.id, PID: os.Getpid(), Ms: time.Since(s.sp.at).Milliseconds()}
		if s.sp.codeOK {
			c := s.sp.code
			e.Code = &c
		}
		s.sp.rec.Add(e)
	}
	s.splitLK()
	s.splitSend("P", Signal{Dir: s.shellCwd(), Host: s.host, Code: s.sp.code, OK: s.sp.codeOK && s.sp.started, Intr: s.sp.intr, Via: s.sp.via, ID: s.sp.id})
	s.sp.started, s.sp.id = false, ""
}

// splitScroll 은 PgUp·PgDn 을 누른 것이 지난 출력을 보려는 것이면 바깥에 넘긴다.
// 프로그램이 키를 직접 읽는 중(vim·less)이면 그 프로그램의 키다.
func (s *Session) splitScroll(k key) bool {
	if !s.sp.on || k.kind != kPgUp && k.kind != kPgDn {
		return false
	}
	if s.mode == mRunning {
		t, err := unix.IoctlGetTermios(s.ptmFd, unix.TCGETS)
		if s.alt || err != nil || t.Lflag&unix.ICANON == 0 {
			return false
		}
	}
	dir := "U"
	if k.kind == kPgDn {
		dir = "D"
	}
	s.out.WriteString("\x1b]" + vt.SignalPrefix + dir + ";\x07")
	return true
}

// splitLine 은 이 줄이 나눈 화면을 켜는 명령인지 본다.
func splitLine(line string) bool {
	f := strings.Fields(line)
	if len(f) < 2 || strings.ContainsAny(line, "|><;&`") {
		return false
	}
	if f[0] != "gosh" && !strings.HasSuffix(f[0], "/gosh") {
		return false
	}
	for _, a := range f[1:] {
		if a == "-split" || a == "--split" {
			return true
		}
	}
	return false
}

func (s *Session) splitHint() string {
	if !s.sp.on {
		return ""
	}
	return "F8 배치와 메뉴 · Alt+방향키 칸 옮기기 · F8 두 번 크게 · "
}

// 나눈 화면의 바깥(internal/split)이 함께 쓰는 터미널 다루기.

// OpenPTY 는 칸 하나의 (master, slave) 를 연다.
func OpenPTY() (*os.File, *os.File, error) { return openPTY() }

// RawFd 는 파일의 번호다 (논블로킹을 풀지 않는다).
func RawFd(f *os.File) int { return rawFd(f) }

// Winsize 는 터미널 크기다.
func Winsize(fd int) (rows, cols int, err error) { return getWinsize(fd) }

// WinPixels 는 터미널의 글자 자리 전체의 픽셀 크기다. 알려 주지 않는 터미널이면 0 이다.
func WinPixels(fd int) (w, h int) {
	ws, err := unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0
	}
	return int(ws.Xpixel), int(ws.Ypixel)
}

// SetWinsize 는 터미널 크기를 바꾼다.
func SetWinsize(fd, rows, cols int) error { return setWinsize(fd, rows, cols) }

// MakeRaw 는 터미널을 raw 모드로 바꾸고 이전 상태를 돌려준다.
func MakeRaw(fd int) (*unix.Termios, error) { return makeRaw(fd) }

// RestoreTerm 은 터미널을 이전 상태로 돌린다.
func RestoreTerm(fd int, t *unix.Termios) { restoreTerm(fd, t) }

// IsTerminal 은 fd 가 터미널인지이다.
func IsTerminal(fd int) bool { return isTerminal(fd) }
