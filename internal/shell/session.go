// Package shell 은 csh/tcsh 를 PTY 로 감싸는 gosh 본체이다.
// 프롬프트 입력은 Go 라인 에디터가 맡고, 명령이 실행되는 동안에는 키 입력을 그대로 PTY 로 넘긴다.
package shell

import (
	"gosh/internal/rundir"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/hangul"
	"gosh/internal/history"
	"gosh/internal/hl"

	"gosh/internal/autostart"
)

// Config 는 세션 설정이다.
type Config struct {
	Home     string // GOSH_HOME
	Shell    string // 하위 셸 경로
	Version  string
	HistPath string
	NoStatus bool
	Login    bool   // 하위 셸을 로그인 셸로 (ssh 로 이어 띄운 원격 gosh: ~/.login 등 평소 로그인과 같게)
	Guard    string // root(기본) | all | off
	Debug    string // 디버그 로그 파일 (비면 끔)
	// InitScript 는 바이너리에 든 gosh.csh 기본본. etc/gosh.csh 가 없거나 비었을 때 쓴다.
	InitScript []byte
	VimRC      []byte // vimrc 기본본 (같은 용도)
	Resume     *Saved // gosh -r: 저장한 화면을 먼저 보여 주고 이어서 저장한다
	ResumeDir  string // 그 저장 폴더
	Auto       bool   // 자동 실행으로 뜬 세션 (교체 뒤에도 같은 비상 처리를 하려고 넘겨준다)
}

type smode int

const (
	mStartup smode = iota
	mPrompt
	mRunning
)

type uiMode int

const (
	uiNormal uiMode = iota
	uiSearch
	uiConfirm
	uiPaste
)

// Session 은 gosh 실행 하나의 모든 상태이다. 메인 루프 고루틴 하나만 만진다.
type Session struct {
	cfg       Config
	ptm       *os.File
	slaveName string
	ptmFd     int      // ptm 의 원시 fd (Fd() 를 부르면 블로킹 모드가 되므로 한 번만 얻어 둔다)
	tty       *os.File // /dev/tty 를 새로 연 것 (논블로킹·poller, 부모 셸의 fd 0 설정은 건드리지 않음)
	ttyFd     int
	shellPid  int
	oldTerm   *unix.Termios
	rows      int
	cols      int
	statusOn  bool
	handedOff bool // ssh 로 넘어간 동안 화면 아래 줄을 원격 gosh 에 넘김 (상태창 겹침 방지)
	out       bytes.Buffer
	debug     *os.File

	vt        vtParser
	hlf       hl.Filter
	hlEntries []hlEntry
	hlCwd     string
	hlOther   bool // 실행 중인 명령이 다른 디렉토리를 가리킴 → 이름 강조 멈춤
	hlHold    []byte
	hlTime    time.Time

	mode      smode
	startBuf  bytes.Buffer
	initPath  string // 하위 셸이 source 할 초기화 파일
	cleanInit func()
	vimrcPath string
	startWait bool // 로그인 셸이 늦어 상태창 없이 기다리는 중 (ssh 로 이어 뜬 gosh)
	startAt   time.Time
	initCmd   string
	capturing bool
	promptBuf []byte
	prompt    []byte // 마지막으로 완성된 프롬프트
	promptOK  bool   // 프롬프트 표지를 한 번이라도 받았는지
	echo      []byte // 걸러낼 커널 에코
	hidden    bool   // 다음 프롬프트까지 출력 숨김 (내부 명령)
	alt       bool
	exiting   bool         // exit/logout 을 보냄: tcsh 가 찍는 마지막 프롬프트·"exit" 를 숨긴다
	exitBuf   bytes.Buffer // 셸이 끝나지 않으면 다시 보여 줄 출력
	exitAt    time.Time    // 프롬프트를 받은 시각 (이후 잠시 기다려 본다)
	tail      []byte       // 마지막 출력 꼬리 (계속 프롬프트 "? " 감지용)

	needStatus bool
	needRegion bool
	settleAt   time.Time // 크기 변경이 멎으면 한 번 더 맞출 시각
	barsShown  bool      // 상태창이 지금 화면에 그려져 있음
	noWrap     bool      // 하위 프로그램이 자동 줄바꿈(DECAWM)을 껐음
	lay        layout    // 마지막으로 그린 프롬프트+입력의 폭 (접힌 첫 줄 찾기)

	// 편집기
	buf         lineBuf
	ghost       string
	ui          uiMode
	navIdx      int
	navPrefix   string
	navSaved    string
	kr          bool
	imeSys      bool
	imeEnvHint  string
	ham         hangul.Automaton
	curRow      int // 렌더한 커서 줄 (프롬프트 마지막 줄 기준)
	endRow      int
	endCol      int
	panelRows   int
	drawn       bool
	search      searchState
	searchReq   *string // ghist 가 연 검색 화면 요청 (검색어)
	confirm     confirmState
	pending     string   // 프롬프트를 벗어날 때 남은 입력 (다음 프롬프트에서 복원)
	pendFront   bool     // pending 을 넣은 뒤 커서를 맨 앞에 (cmdpick 이 붙여넣은 글에서 고른 필터)
	queue       []string // 여러 줄 붙여넣기 대기열
	setVars    map[string]bool // set·@ 로 만든 csh 셸 변수 이름
	pastedTail bool // pending 이 붙여넣기의 마지막 조각이다
	pasteFiles []string // 붙여넣은 블록을 source 한 임시 파일 (다음 프롬프트에서 지움)
	pst         pasteState
	escAt       time.Time       // 직전 Esc (Esc 두 번 = 완성)
	lkArmAt     time.Time       // Esc 뒤 바로가기 번호를 기다리는 중
	noGhost     bool            // GOSH_GHOST=off: 회색 제안 끔
	envSet      map[string]bool // 이 세션에서 setenv 한 이름
	jumpVal     string          // 하위 셸의 GOSH_SSH_JUMP (경유 서버, 비면 경유 안 함)
	jumpOff     bool            // F3 으로 이 창의 경유를 끔 (새 창은 켜짐)
	watch       *sshWatch       // 접속 중인 대화형 ssh (셸이 뜰 때까지만 봄)
	watchOff    bool            // F4 로 멈춤 감지를 끔 (새 창은 켜짐)
	minNext     string          // 다음 프롬프트에서 최소 셸로 다시 접속할 ssh 줄
	probeCh     chan probeResult
	probes      int // 진행 중인 원인 확인 수
	complMode   string
	cshHistFile string // tcsh $histfile (없으면 ~/.history)
	lk          lkState
	hls         hlStore  // hl 지정 목록 저장 파일
	lkN         int      // 상태줄 아래 바로가기 줄 수
	lkLines     []string // 그려 둘 바로가기 줄
	lkCwd       string   // tcsh complete 변수 (enhance / igncase 면 대소문자 무시 완성)
	rawTyped    []rune   // 실행 중 정규 모드로 미리 친 글자
	interrupt   time.Time

	hist      *history.History
	shellPATH string
	aliases   map[string]bool
	cmds      *cmdCache

	typeahead []byte
	lastOut   time.Time
	here      Here
	title     string // 안의 프로그램이 마지막으로 정한 창 제목 (제어열 그대로)
	altAt     time.Time // 전체 화면 프로그램이 켜진 때
	nudgeAt   time.Time // 크기 변경을 한 번 더 알릴 시각 (나눈 화면)
	sizeHeld  bool // 글자 중간에 온 크기 변경: 글자가 끝나면 맞춘다

	keys     keyParser
	writeMu  sync.Mutex
	writeBuf []byte        // PTY 로 아직 못 쓴 입력 (순서대로)
	writing  bool          // ptyWriter 가 꺼내 쓰는 중 (writeMu)
	writeSig chan struct{} // writeBuf 에 새로 담겼다는 알림
	ptyCh    chan []byte
	ptyAck   chan struct{}
	inCh     chan []byte
	exited   bool
	sigCh    chan os.Signal

	statusMsg   string
	statusUntil time.Time
	exitCode    int
	user, host  string

	up upgrade // 접속을 끊지 않는 교체 (upgrade.go)
	asked bool // 내장 명령이 셸에 무언가를 보냈거나 물음을 열어, 프롬프트를 다시 그리지 않는다
	sv saveState // 화면 저장·다시 보기 (save.go)
	sp splitState // 나눈 화면의 칸·작업 기록 (split.go)
}

// newSession 은 세션의 환경에서 다시 만들 수 있는 부분을 채운다 (처음 시작과 교체 뒤 이어 가기가 같이 쓴다).
func newSession(cfg Config) *Session {
	s := &Session{cfg: cfg, aliases: map[string]bool{}, writeSig: make(chan struct{}, 1)}
	if cfg.Debug != "" {
		s.debug, _ = os.OpenFile(cfg.Debug, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	}
	s.hist = history.Load(cfg.HistPath)
	s.navIdx = -1
	s.user = os.Getenv("USER")
	if s.user == "" {
		if u, err := user.Current(); err == nil {
			s.user = u.Username
		} else {
			s.user = strconv.Itoa(os.Getuid())
		}
	}
	s.host, _ = os.Hostname()
	if i := strings.Index(s.host, "."); i > 0 {
		s.host = s.host[:i]
	}
	s.imeEnvHint = detectIME()
	s.hlf.SetItems(nil)
	s.hlf.Boundary = true
	s.shellPATH = os.Getenv("PATH")
	s.cmds = newCmdCache()
	switch strings.ToLower(os.Getenv("GOSH_GHOST")) {
	case "off", "0", "no", "false":
		s.noGhost = true
	}

	if t, err := os.OpenFile("/dev/tty", os.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0); err == nil {
		s.tty = t
	} else {
		s.tty = os.Stdin
	}
	s.ttyFd = rawFd(s.tty)
	s.saveInit()
	s.splitInit()
	return s
}

func (s *Session) closeTTY() {
	if s.tty != os.Stdin {
		s.tty.Close()
	}
}

// Run 은 gosh 세션을 시작하고, 하위 셸이 끝나면 종료 코드를 돌려준다.
func Run(cfg Config) (int, error) {
	if !isTerminal(0) || !isTerminal(1) {
		return 1, errors.New("gosh 는 터미널에서만 실행할 수 있습니다 (표준입력/출력이 터미널이 아님)")
	}
	rundir.Set(rundir.Prepare(cfg.Home))
	go sweepRuntime(rundir.Current())
	s := newSession(cfg)
	s.up.owner = exeOwner()
	defer s.closeTTY()
	rows, cols, err := getWinsize(s.ttyFd)
	if err != nil || rows == 0 {
		rows, cols = 24, 80
	}
	s.rows, s.cols = rows, cols
	s.statusOn = !s.cfg.NoStatus && rows >= 4
	s.recordSize()
	s.lkLoad()
	s.hlLoadSaved()
	s.lkCwd, _ = os.Getwd()
	s.lkLines = s.lkRows()
	if s.statusOn {
		s.lkN = len(s.lkLines)
	}

	m, sl, err := openPTY()
	if err != nil {
		return 1, fmt.Errorf("PTY 를 열 수 없습니다: %w", err)
	}
	s.ptm = m
	s.ptmFd = rawFd(m)
	s.slaveName = sl.Name()
	defer m.Close()
	slFd := rawFd(sl)
	copyTermios(s.ttyFd, slFd)
	setWinsize(slFd, s.childRows(), cols)

	initPath, cleanup := prepareInit(cfg.Home, cfg.InitScript)
	s.initPath = initPath
	defer cleanup()
	s.cleanInit = cleanup
	vimPath, vimDone := prepareEtc(cfg.Home, "vimrc", cfg.VimRC)
	s.vimrcPath = vimPath
	defer vimDone()

	cmd := exec.Command(cfg.Shell)
	if cfg.Login {
		cmd.Args[0] = "-" + filepath.Base(cfg.Shell)
	}
	cmd.Env = s.childEnv()
	resumeDir := s.resumeDir()
	if resumeDir != "" {
		cmd.Dir = resumeDir
		cmd.Env = append(cmd.Env, "PWD="+resumeDir)
		s.lkCwd = resumeDir
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = sl, sl, sl
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		sl.Close()
		return 1, fmt.Errorf("하위 셸(%s) 실행 실패: %w", cfg.Shell, err)
	}
	sl.Close()
	s.shellPid = cmd.Process.Pid

	old, err := makeRaw(s.ttyFd)
	if err != nil {
		cmd.Process.Kill()
		return 1, fmt.Errorf("터미널 raw 모드 전환 실패: %w", err)
	}
	s.oldTerm = old
	defer s.cleanup()

	// 하단(상태줄 + 바로가기 줄)을 비우고 스크롤 영역 설정
	if s.statusOn {
		n := s.bar()
		s.out.WriteString(strings.Repeat("\n", n) + fmt.Sprintf("\x1b[%dA", n))
		s.applyRegion()
		if !cfg.Login {
			// ssh 로 이어 뜬 gosh 는 하위 로그인 셸이 뜬 뒤에 그린다: 로그인 설정에서 멈추면
			// 화면에 아무것도 없어야 접속한 쪽 gosh 가 "셸이 안 뜸" 을 알아챈다 (sshwatch.go)
			s.drawStatus()
		}
	}
	if r := cfg.Resume; r != nil {
		s.replay(r)
		if s.sv.rec != nil {
			s.saveUse(cfg.ResumeDir, r.Name)
		}
		if resumeDir == "" && r.Host == s.host && r.Dir != "" {
			s.saveWarn("마지막 폴더 " + r.Dir + " 이(가) 없거나 응답하지 않아 옮기지 않았습니다")
		}
	}
	s.flush()

	s.initCmd = `source $GOSH_INIT` // 짧게: 좁은 터미널에서도 에코가 줄바꿈되지 않도록
	s.startAt = time.Now()
	s.mode = mStartup
	s.writePTY([]byte(s.initCmd + "\n"))

	return s.serve(), nil
}

// serve 는 읽고 쓰는 고루틴과 신호를 켜고 세션이 끝날 때까지 돈다.
func (s *Session) serve() int {
	go s.ptyWriter()
	s.upInit()
	s.ptyCh = make(chan []byte)
	s.ptyAck = make(chan struct{})
	go s.ptyReader()
	s.probeCh = make(chan probeResult, 4)
	s.inCh = make(chan []byte)
	go s.stdinReader()
	s.sigCh = make(chan os.Signal, 16)
	signal.Notify(s.sigCh, syscall.SIGWINCH, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGCHLD, upgradeSignal)
	defer signal.Stop(s.sigCh)
	if r, c, err := getWinsize(s.ttyFd); err == nil && r > 0 && (r != s.rows || c != s.cols) {
		s.sigCh <- syscall.SIGWINCH // 신호를 받을 준비를 하기 전에 크기가 바뀌었다
	}
	// 표지는 신호를 받을 준비가 된 뒤에 남긴다: gosh -doctor 는 표지에 upgrade 가 있는 세션에만 교체를 요청한다 (cleanup 이 지움)
	s.upMark()

	code := s.loop()
	s.saveLast()
	s.sp.rec.Close()
	return code
}

func (s *Session) childRows() int {
	return s.rows - s.bar()
}

func (s *Session) childEnv() []string {
	var env []string
	path := os.Getenv("PATH")
	for _, e := range os.Environ() {
		k := e
		if i := strings.Index(e, "="); i >= 0 {
			k = e[:i]
		}
		switch k {
		case SplitVia, "LINES", "COLUMNS", "GOSH_HOME", "GOSH_PID", "GOSH_ACTIVE", "GOSH_INIT", "GOSH_E", "GOSH_B", "GOSH_VIMRC", rundir.Env, outerEnv, "PATH", "VIMINIT", "GOMAXPROCS":
			continue
		}
		env = append(env, e)
	}
	bin := filepath.Join(s.cfg.Home, "bin")
	if !pathHas(path, bin) {
		if path == "" {
			path = bin
		} else {
			path = path + ":" + bin
		}
	}
	if s.sp.via {
		env = append(env, SplitEnv+"=ssh") // gosh.csh 가 끝 코드를 함께 알리게
	}
	env = append(env,
		"PATH="+path,
		"GOSH_HOME="+s.cfg.Home,
		"GOSH_PID="+strconv.Itoa(os.Getpid()),
		"GOSH_ACTIVE=1",
		"GOSH_INIT="+s.initFile(),
		"GOSH_E=\x1b", // gosh.csh 가 표지를 만들 때 쓴다 (printf 에 기대지 않도록)
		"GOSH_B=\x07",
		"VIMINIT=source "+vimEscape(s.vimrc()),
		"GOSH_VIMRC="+vimEscape(s.vimrc()), // gosh.csh 가 VIMINIT 을 다시 정할 때 쓴다
	)
	// 자동으로 뜬 세션(경유 접속·autostart)에서만 gosh.csh 가 grep·egrep 을 rgrep 으로 바꾼다
	if s.cfg.Auto {
		env = append(env, "GOSH_RGREP=1")
	}
	if d := rundir.Current(); d != "" {
		env = append(env, rundir.Env+"="+d)
	}
	return env
}

func vimEscape(p string) string {
	return strings.NewReplacer(" ", `\ `, "|", `\|`, `"`, `\"`).Replace(p)
}

func pathHas(path, dir string) bool {
	for _, p := range strings.Split(path, ":") {
		if p == dir {
			return true
		}
	}
	return false
}

func (s *Session) ptyWriter() {
	for range s.writeSig {
		s.writeMu.Lock()
		b := s.writeBuf
		s.writeBuf = nil
		s.writing = len(b) > 0
		s.writeMu.Unlock()
		for len(b) > 0 {
			n, err := s.ptm.Write(b)
			if err != nil {
				return
			}
			b = b[n:]
		}
		s.writeMu.Lock()
		s.writing = false
		s.writeMu.Unlock()
	}
}

func (s *Session) writePTY(b []byte) {
	if len(b) == 0 {
		return
	}
	// 메인 루프는 멈추지 않고, 쓰는 순서는 부른 순서 그대로여야 한다
	s.writeMu.Lock()
	s.writeBuf = append(s.writeBuf, b...)
	s.writeMu.Unlock()
	select {
	case s.writeSig <- struct{}{}:
	default:
	}
}

// ptyReader 는 32KB 고정 버퍼 하나로 읽는다. 메인 루프가 다 쓸 때까지 기다렸다가 다시 읽는다.
func (s *Session) ptyReader() {
	buf := make([]byte, 32*1024)
	for {
		n, err := s.ptm.Read(buf)
		if n > 0 {
			s.ptyCh <- buf[:n]
			<-s.ptyAck
		}
		if s.upPark(err) {
			continue
		}
		if err != nil {
			close(s.ptyCh)
			return
		}
	}
}

func (s *Session) stdinReader() {
	buf := make([]byte, 4096)
	for {
		n, err := s.tty.Read(buf)
		if n > 0 {
			c := append([]byte(nil), buf[:n]...)
			s.inCh <- c
		}
		if s.upPark(err) {
			continue
		}
		if err != nil {
			close(s.inCh)
			return
		}
	}
}

func (s *Session) dbg(format string, a ...interface{}) {
	if s.debug != nil {
		fmt.Fprintf(s.debug, time.Now().Format("15:04:05.000 ")+format+"\n", a...)
	}
}

func (s *Session) loop() int {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	ptyCh := s.ptyCh
	inCh := s.inCh
	shellDone := false
	var doneAt time.Time
	for {
		next := s.nextDeadline()
		if shellDone {
			d := time.Until(doneAt.Add(150 * time.Millisecond))
			if d < time.Until(next) {
				next = doneAt.Add(150 * time.Millisecond)
			}
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		d := time.Until(next)
		if d < 0 {
			d = 0
		}
		timer.Reset(d)
		select {
		case b, ok := <-ptyCh:
			if !ok {
				ptyCh = nil
				if !shellDone {
					// PTY 가 닫혔다 = 셸이 끝났을 가능성이 크다. 잠시 기다리며 거둔다
					for i := 0; i < 50 && !s.reap(); i++ {
						time.Sleep(10 * time.Millisecond)
					}
					shellDone = s.exited
					doneAt = time.Now()
				}
				if shellDone {
					s.flush()
					return s.exitCode
				}
				continue
			}
			s.handleOutput(b)
			s.ptyAck <- struct{}{}
		case b, ok := <-inCh:
			if !ok {
				inCh = nil
				s.saveLast()
				s.hangup()
				continue
			}
			if Touched(b) {
				s.hereEnd()
			}
			s.handleInput(b)
		case r := <-s.probeCh:
			s.probes--
			s.watchProbed(r)
		case <-s.up.parkCh:
			s.upParked()
		case r := <-s.sv.ch:
			s.saveDone(r)
		case c := <-s.up.res:
			s.upChecked(c)
		case sig := <-s.sigCh:
			switch sig {
			case syscall.SIGCHLD:
				if !shellDone && s.reap() {
					shellDone = true
					doneAt = time.Now()
					if ptyCh == nil {
						s.flush()
						return s.exitCode
					}
				}
			case syscall.SIGWINCH:
				s.winch()
			case syscall.SIGHUP, syscall.SIGTERM:
				s.saveLast() // 창이 닫혔다: 셸을 끝내느라 기다리기 전에 먼저
				s.hangup()
				return 129
			case upgradeSignal:
				s.upAsk()
			default:
				// raw 모드라 터미널에서는 오지 않음. kill -INT 로 온 경우 하위 셸에 전달
				syscall.Kill(s.shellPid, sig.(syscall.Signal))
			}
		case <-timer.C:
			if !shellDone && s.reap() {
				shellDone = true
				doneAt = time.Now()
			}
			if shellDone && time.Since(doneAt) >= 150*time.Millisecond {
				// 백그라운드 작업이 PTY 를 잡고 있어도 셸이 끝났으면 나간다
				s.flush()
				return s.exitCode
			}
			s.onTimer()
		}
		s.splitSync()
		s.flush()
		s.saveStep()
		s.upStep()
	}
}

// reap 은 하위 셸이 끝났으면 거두고 종료 코드를 기록한다 (블로킹 wait 스레드를 만들지 않으려고 WNOHANG).
func (s *Session) reap() bool {
	if s.exited {
		return true
	}
	var ws syscall.WaitStatus
	pid, err := syscall.Wait4(s.shellPid, &ws, syscall.WNOHANG, nil)
	if err == syscall.ECHILD {
		s.exited = true
		return true
	}
	if pid != s.shellPid {
		return false
	}
	s.exited = true
	if ws.Signaled() {
		s.exitCode = 128 + int(ws.Signal())
	} else {
		s.exitCode = ws.ExitStatus()
	}
	return true
}

func rawFd(f *os.File) int {
	fd := -1
	if rc, err := f.SyscallConn(); err == nil {
		rc.Control(func(u uintptr) { fd = int(u) })
	}
	return fd
}

func (s *Session) hangup() {
	if s.shellPid <= 0 || s.exited {
		return
	}
	syscall.Kill(-s.shellPid, syscall.SIGHUP)
	syscall.Kill(s.shellPid, syscall.SIGHUP)
	for i := 0; i < 200 && !s.reap(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !s.exited {
		syscall.Kill(-s.shellPid, syscall.SIGKILL)
		syscall.Kill(s.shellPid, syscall.SIGKILL)
		for i := 0; i < 100 && !s.reap(); i++ {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// removeRuntime 은 이 세션의 임시 파일과 표지를 지운다.
func removeRuntime() {
	for _, k := range []string{"hlstate", "hl", "cd", "pick", "ver", "sess"} {
		os.Remove(RuntimeFile(k))
	}
}

func (s *Session) cleanup() {
	removeRuntime()
	if s.here.On() {
		s.out.WriteString(s.here.Stop(s.title))
	}
	s.out.WriteString("\x1b[?2004l")
	if s.statusOn {
		// 스크롤 영역 해제, 상태바 지우기
		s.out.WriteString("\x1b7\x1b[r\x1b8")
		for r := s.rows - s.bar() + 1; r <= s.rows; r++ {
			s.out.WriteString("\x1b7\x1b[" + strconv.Itoa(r) + ";1H\x1b[0m\x1b[2K\x1b8")
		}
	}
	s.out.WriteString("\x1b[0m")
	s.flush()
	restoreTerm(s.ttyFd, s.oldTerm)
	if s.debug != nil {
		s.debug.Close()
	}
}

func (s *Session) flush() {
	if s.out.Len() == 0 {
		return
	}
	b := s.out.Bytes()
	s.record(b)
	for len(b) > 0 {
		n, err := s.tty.Write(b)
		if err != nil {
			break
		}
		b = b[n:]
	}
	s.out.Reset()
}

func (s *Session) nextDeadline() time.Time {
	now := time.Now()
	next := now.Add(time.Hour)
	set := func(t time.Time) {
		if t.Before(next) {
			next = t
		}
	}
	if len(s.hlHold) > 0 {
		set(s.hlTime.Add(15 * time.Millisecond))
	}
	if s.mode == mStartup {
		set(s.startAt.Add(5 * time.Second))
	}
	if len(s.typeahead) > 0 && s.mode == mRunning {
		set(s.lastOut.Add(400 * time.Millisecond))
	}
	if !s.statusUntil.IsZero() {
		set(s.statusUntil)
	}
	if !s.interrupt.IsZero() {
		set(s.interrupt.Add(80 * time.Millisecond))
	}
	if !s.settleAt.IsZero() {
		set(s.settleAt)
	}
	if !s.nudgeAt.IsZero() {
		set(s.nudgeAt)
	}
	if s.here.On() {
		if t := s.here.At(); s.between() {
			set(t)
		} else {
			set(now.Add(10 * time.Millisecond))
		}
	}
	if s.needStatus && s.vt.need > 0 {
		set(s.lastOut.Add(midWait))
	}
	if s.exiting && !s.exitAt.IsZero() {
		set(s.exitAt.Add(300 * time.Millisecond))
	}
	if t, ok := s.watchNext(); ok {
		set(t)
	}
	if t, ok := s.upNext(); ok {
		set(t)
	}
	if !s.up.markAt.IsZero() {
		set(s.up.markAt)
	}
	if !s.sv.due.IsZero() {
		set(s.sv.due)
	}
	if s.statusOn {
		// 시계: 다음 분
		t := now.Truncate(time.Minute).Add(time.Minute)
		set(t)
	}
	return next
}

func (s *Session) onTimer() {
	now := time.Now()
	s.watchTimer()
	s.saveTimer()
	s.hereTick()
	s.nudge(now)
	if !s.up.markAt.IsZero() && !now.Before(s.up.markAt) {
		s.upMark()
	}
	if len(s.hlHold) > 0 && now.Sub(s.hlTime) >= 15*time.Millisecond {
		s.hlFlushHold()
		s.afterOutput()
	}
	if !s.settleAt.IsZero() && !now.Before(s.settleAt) {
		s.settle()
	}
	if s.mode == mStartup && now.Sub(s.startAt) >= 5*time.Second {
		// 프롬프트 표지를 받지 못함: 초기화 찌꺼기를 지우고 안내한 뒤 패스스루로 동작
		s.dbg("startup timeout")
		b := s.startBuf.Bytes()
		s.startBuf = bytes.Buffer{}
		s.mode = mRunning
		if s.cfg.Login && !shellSpoke(b, s.initCmd) {
			// 로그인 셸이 아직 ~/.cshrc·~/.login 을 읽는 중(느리거나 멈춤): 상태창 없이 그대로 보여 주며 기다린다.
			// 초기화 명령은 이미 보내 두었으니 셸이 뜨면 평소처럼 프롬프트로 들어간다
			s.startWait = true
			s.handOff()
			var tmp vtParser
			tmp.feed(cleanStartup(b, s.initCmd, ""), s)
			return
		}
		b = cleanStartup(b, s.initCmd, startupHelp(s.cfg.Home, s.cfg.Shell))
		var tmp vtParser
		tmp.feed(b, s)
		s.cleanInit()
		s.setStatusMsg("프롬프트를 감지하지 못해 기본(패스스루) 모드로 동작합니다 — gosh -doctor 로 확인", 15*time.Second)
	}
	if len(s.typeahead) > 0 && now.Sub(s.lastOut) >= 400*time.Millisecond {
		// 프롬프트가 오지 않았으니 셸이 직접 읽도록 넘긴다
		if s.mode == mRunning {
			s.flushTypeahead()
		}
	}
	if s.exiting && !s.exitAt.IsZero() && now.Sub(s.exitAt) >= 300*time.Millisecond {
		// 셸이 끝나지 않았다 (예: 멈춘 작업이 있음) → 숨긴 출력을 보여 주고 프롬프트로
		s.exiting = false
		s.exitAt = time.Time{}
		s.out.Write(s.exitBuf.Bytes())
		s.exitBuf.Reset()
		s.enterPrompt()
	}
	if !s.statusUntil.IsZero() && !now.Before(s.statusUntil) {
		s.statusMsg = ""
		s.statusUntil = time.Time{}
		s.needStatus = true
	}
	if !s.interrupt.IsZero() && now.Sub(s.interrupt) >= 80*time.Millisecond {
		s.interrupt = time.Time{}
		if s.mode == mPrompt && foreground(s.ptmFd) == s.shellPid {
			// 비동기 알림 출력 뒤 프롬프트·입력 다시 그리기
			s.out.WriteString("\r\n")
			s.out.Write(s.prompt)
			s.drawn = false
			s.render()
		}
	}
	if s.statusOn && (s.mode == mPrompt || s.mode == mRunning && s.between() && !s.alt) {
		s.needStatus = true
	}
	s.afterOutput()
}

func (s *Session) setStatusMsg(m string, d time.Duration) {
	s.statusMsg = m
	s.statusUntil = time.Now().Add(d)
	s.needStatus = true
}

// ---------------- 출력 ----------------

func (s *Session) handleOutput(b []byte) {
	s.lastOut = time.Now()
	s.watchOutput(b)
	s.vt.feed(b, s)
	if len(b) >= 2 {
		s.tail = append(s.tail[:0], b[len(b)-2:]...)
	} else {
		s.tail = append(s.tail, b...)
		if len(s.tail) > 2 {
			s.tail = s.tail[len(s.tail)-2:]
		}
	}
	if s.sizeHeld && s.between() {
		s.resize()
	}
	s.afterOutput()
}

// midWait 는 글자가 끝나지 않은 채 출력이 멈췄을 때(다른 글자 체계 등) 나머지를 기다리는 시간이다.
const midWait = 200 * time.Millisecond

// between 은 지금 화면에 끼어들어도 되는지이다. 출력은 아무 데서나 잘려 오므로 글자 중간에 쓰면 그 글자가 사라진다.
func (s *Session) between() bool {
	return s.vt.inGround() && (s.vt.need == 0 || time.Since(s.lastOut) >= midWait)
}

// afterOutput 은 제어열 중간이 아닐 때 상태바·스크롤 영역을 다시 그린다.
func (s *Session) afterOutput() {
	if !s.between() || len(s.hlHold) > 0 || s.mode == mStartup {
		return
	}
	if s.barsHeld() {
		return // 크기 변경이 멎으면 settle 이 자리를 내고 그린다
	}
	if s.needRegion && s.statusOn {
		s.applyRegion()
	}
	if s.needStatus && s.statusOn {
		s.drawStatus()
	}
	s.needRegion, s.needStatus = false, false
}

func (s *Session) onSeg(b []byte, k segKind) {
	if s.mode == mStartup {
		s.startBuf.Write(b)
		return
	}
	if s.hidden {
		return
	}
	if len(s.echo) > 0 {
		b = s.filterEcho(b)
		if len(b) == 0 {
			return
		}
	}
	if s.exiting {
		if s.capturing {
			s.promptBuf = append(s.promptBuf, b...)
		}
		s.exitBuf.Write(b)
		return
	}
	if s.capturing {
		s.promptBuf = append(s.promptBuf, b...)
	} else if s.mode == mPrompt {
		// 프롬프트에서 입력 중에 출력이 옴 (백그라운드 작업 알림 등)
		s.clearEditor()
		s.mode = mRunning
		s.pending = s.buf.String()
		s.interrupt = time.Now()
		s.out.WriteString("\x1b[?2004l")
	}
	if k == segText && len(s.hlEntries) > 0 && !s.alt {
		s.hlCheckCwd()
	}
	if k == segText && s.hlf.Active() && !s.alt {
		s.hlEmit(b)
		return
	}
	s.hlFlushHold()
	if k == segCtrl && IsTitle(b) {
		s.title = string(b)
	}
	if k == segCtrl && len(b) > 0 && b[0] != 0x1b {
		// 탭·줄바꿈 뒤는 이름의 시작이 될 수 있다 (색 제어열은 경계를 바꾸지 않음)
		s.hlf.Sep()
	}
	s.out.Write(b)
}

func (s *Session) hlEmit(b []byte) {
	if len(s.hlHold) > 0 {
		b = append(s.hlHold, b...)
		s.hlHold = nil
	}
	keep := s.hlf.TailKeep(b)
	s.hlf.EmitText(b[:len(b)-keep], &s.out)
	if keep > 0 {
		s.hlHold = append([]byte(nil), b[len(b)-keep:]...)
		s.hlTime = time.Now()
	}
}

func (s *Session) hlFlushHold() {
	if len(s.hlHold) > 0 {
		h := s.hlHold
		s.hlHold = nil
		s.hlf.EmitText(h, &s.out)
	}
}

// filterEcho 는 PTY 커널 에코(방금 보낸 줄)를 앞에서부터 맞춰 지운다. 다르면 거르기를 그만둔다.
func (s *Session) filterEcho(b []byte) []byte {
	i := 0
	for i < len(b) && len(s.echo) > 0 {
		if b[i] != s.echo[0] {
			s.echo = nil
			break
		}
		i++
		s.echo = s.echo[1:]
	}
	return b[i:]
}

func (s *Session) onMarker(p string) {
	switch {
	case p == "A" || strings.HasPrefix(p, "A;"):
		if len(p) > 2 { // 나눈 칸에서만: 마지막 명령의 끝 코드 (gosh.csh 의 _gx)
			n, err := strconv.Atoi(p[2:])
			s.sp.code, s.sp.codeOK = n, err == nil
		}
		if s.mode == mStartup {
			s.finishStartup()
		}
		if s.startWait {
			s.startWait = false
			s.cleanInit()
		}
		s.echo = nil
		s.hlFlushHold()
		s.hidden = false
		s.capturing = true
		s.promptBuf = s.promptBuf[:0]
	case p == "B":
		if !s.capturing {
			return
		}
		s.capturing = false
		s.prompt = append(s.prompt[:0], s.promptBuf...)
		s.promptOK = true
		if s.exiting {
			// 셸이 곧 끝날 수 있으니 잠시 기다린다 (onTimer 에서 처리)
			s.exitAt = time.Now()
			return
		}
		s.enterPrompt()
	case strings.HasPrefix(p, "L;"):
		for _, a := range strings.Fields(p[2:]) {
			s.aliases[a] = true
		}
	case strings.HasPrefix(p, "H;"):
		s.cshHistFile = strings.TrimSpace(p[2:])
	case strings.HasPrefix(p, "C;"):
		s.complMode = strings.TrimSpace(p[2:])
	case strings.HasPrefix(p, "J;"):
		s.jumpVal = strings.TrimSpace(p[2:]) // 하위 셸의 GOSH_SSH_JUMP (.cshrc·setenv)
	case strings.HasPrefix(p, "S;"):
		// ssh 로 이어 간 원격 gosh 에서 친 save. 대화형 ssh 중이 아니면 프로그램이 흉내 낸 것이므로 무시한다
		if s.handedOff && s.mode == mRunning && !s.alt {
			s.hlFlushHold()
			s.saveCommand(strings.Fields(oneLine(p[2:])), false)
		}
	case strings.HasPrefix(p, "P;"):
		if v := p[2:]; v != s.shellPATH {
			s.shellPATH = v
			s.cmds.invalidate()
		}
	}
}

func (s *Session) onCSI(seq []byte, params string, priv byte, final byte) []byte {
	switch {
	case (final == 'H' || final == 'f' || final == 'd') && priv == 0 && s.statusOn:
		// top 처럼 "화면 맨 아래 + 1" 줄로 커서를 보내는 프로그램이 있다 (끝낼 때 \e[행+1;1H).
		// 하위 셸 화면(rows-bar) 밖이면 상태줄·lk 줄로 내려가므로 하위 셸 마지막 줄로 붙잡는다.
		ps := parseParams(params)
		if len(ps) == 0 || ps[0] <= 0 {
			return nil
		}
		last := s.rows - s.bar()
		if ps[0] <= last {
			return nil
		}
		if final == 'd' {
			return []byte(fmt.Sprintf("\x1b[%dd", last))
		}
		col := 1
		if len(ps) >= 2 && ps[1] > 0 {
			col = ps[1]
		}
		return []byte(fmt.Sprintf("\x1b[%d;%d%c", last, col, final))
	case final == 'r' && priv == 0 && s.statusOn:
		ps := parseParams(params)
		top, bot := 1, s.rows-s.bar()
		if len(ps) >= 1 && ps[0] > 0 {
			top = ps[0]
		}
		if len(ps) >= 2 && ps[1] > 0 && ps[1] < bot {
			bot = ps[1]
		}
		if top >= bot {
			top = 1
		}
		return []byte(fmt.Sprintf("\x1b[%d;%dr", top, bot))
	case priv == '?' && (final == 'h' || final == 'l'):
		pre, post := "", ""
		for _, n := range parseParams(params) {
			if n == 7 {
				s.noWrap = final == 'l'
			}
			if n == 1049 || n == 1047 || n == 47 {
				was := s.alt
				if final == 'h' && !s.alt {
					s.altAt = time.Now()
				}
				s.alt = final == 'h'
				if s.alt != was {
					s.hlFlushHold()
					s.needStatus = true
					if s.alt {
						// 원래 화면에서 상태창을 걷고 넘어간다: vim·less 중에 크기가 바뀌면 원래 화면에 남은
						// 상태창이 어디로 옮겨질지 알 수 없다. 돌아오면 다시 그린다
						pre = s.barsErase()
					} else {
						s.barsShown = false // 원래 화면에는 걷고 갔다
						// 되돌아온 커서가 상태창 자리일 수 있으니 자리를 낸 뒤에 그린다 (뒤따르는 출력·프롬프트가 가려지지 않게)
						if s.statusOn {
							post = s.barsRoom()
						}
						s.needRegion = true
						if s.kr {
							s.flushPreeditPTY()
						}
					}
				}
			}
		}
		if pre != "" || post != "" {
			return []byte(pre + string(seq) + post)
		}
	case final == 'p' && bytes.Contains(seq, []byte("!p")):
		// DECSTR(소프트 리셋, tput init·reset 이 보냄)은 스크롤 영역을 화면 전체로 되돌린다 → 다시 잡기
		s.needRegion = true
		s.needStatus = true
	case final == 'J' && priv == 0:
		ps := parseParams(params)
		s.needStatus = true // \e[J 도 커서 아래 상태창까지 지운다
		if (len(ps) == 0 || ps[0] == 0 || ps[0] == 2) && !s.alt {
			// clear: 화면을 스크롤백으로 넘기는 터미널(VTE·tmux 등)에서 상태창이 위쪽 기록에 찍혀 남지 않게 먼저 걷는다
			return append([]byte(s.barsErase()), seq...)
		}
	}
	return nil
}

func (s *Session) onRIS() {
	s.noWrap = false
	s.needRegion = true
	s.needStatus = true
	s.alt = false
}

// finishStartup 은 첫 프롬프트 전까지 모은 출력에서 초기화 명령 에코와 원래 프롬프트를 지우고 내보낸다.
func (s *Session) finishStartup() {
	b := s.startBuf.Bytes()
	s.startBuf = bytes.Buffer{}
	s.mode = mRunning
	s.cleanInit()
	b = cutInitEcho(b, s.initCmd)
	var tmp vtParser
	tmp.feed(b, s)
}

// cutInitEcho 는 시작 출력에서 초기화 명령 에코를 지운다.
//  1. 커널 에코: 셸이 뜨기 전에 써 넣은 줄이라 맨 앞에 "명령\r\n" 으로 나온다
//  2. tcsh 에코: 원래 프롬프트 뒤에 다시 그린다 → 그 줄 시작부터 끝까지 지운다
//     (그 뒤에는 gosh.csh 출력만 있는데 보통 비어 있다)
func cutInitEcho(b []byte, cmd string) []byte {
	b = bytes.TrimPrefix(b, []byte(cmd+"\r\n"))
	key := cmd
	if len(key) > 8 {
		key = key[:8]
	}
	if i := bytes.LastIndex(b, []byte(key)); i >= 0 {
		return b[:bytes.LastIndexByte(b[:i], '\n')+1]
	}
	// 에코를 못 찾으면 마지막 줄(원래 프롬프트)만 지운다
	if j := bytes.LastIndexByte(b, '\n'); j >= 0 {
		return b[:j+1]
	}
	return nil
}

// enterPrompt 는 프롬프트가 완성되면 편집기를 연다.
func (s *Session) enterPrompt() {
	s.mode = mPrompt
	s.sp.bypass = false
	s.workEnd()
	s.watch = nil
	s.removePasteFiles()
	if !s.takeBack() {
		s.keepAboveBar()
	}
	s.interrupt = time.Time{}
	if s.checkSideFiles() {
		return
	}
	s.hlLoadSaved() // 다른 창에서 바꾼 hl 목록
	s.refreshHL()
	s.lkRefresh()
	s.ui = uiNormal
	s.needStatus = true
	s.buf.reset()
	s.navIdx = -1
	s.drawn = false
	s.curRow, s.endRow, s.panelRows = 0, 0, 0
	if s.minNext != "" {
		// 멈춘 ssh 에서 y 를 눌렀다: 같은 서버에 최소 셸로 다시 접속
		line := s.minNext
		s.minNext = ""
		host, _ := autostart.SSHTarget(line)
		if cmd, h, why := s.minCommand(line, host); why == "" {
			s.mode = mRunning
			s.rawTyped, s.typeahead = s.rawTyped[:0], nil
			s.runMin(cmd, h)
			return
		} else {
			s.out.WriteString("\x1b[33m[gosh] " + why + "\x1b[0m\r\n")
		}
	}
	s.out.WriteString("\x1b[?2004h")
	if len(s.queue) > 0 {
		s.runQueued()
		return
	}
	s.pickSideFile()
	if s.pending != "" {
		s.buf.set(s.pending)
		if s.pendFront {
			s.buf.cur = 0
		}
		s.pending, s.pendFront = "", false
		s.pastedTail = false
	}
	if len(s.rawTyped) > 0 {
		// 실행 중에 친 글자가 아직 셸 입력 대기열에 있으면 비우고 편집기로 가져온다
		s.flushShellInput()
		s.buf.insert(string(s.rawTyped))
		s.rawTyped = s.rawTyped[:0]
	}
	s.needStatus = true
	if s.pst.running {
		// 실행 중에 붙여넣고 아직 답하지 않은 내용: 프롬프트에서 다시 묻는다
		s.pst.running = false
		s.pst.saved, s.pst.cur = s.buf.String(), s.buf.cur
		s.typeahead = nil
		s.setStatusMsg("", 0)
		s.showPaste()
		return
	}
	ta := s.typeahead
	s.typeahead = nil
	s.render()
	if len(ta) > 0 {
		s.handleInput(ta)
	}
}

// sendHidden 은 화면에 보이지 않게 셸에 명령을 보낸다 (다음 프롬프트까지 출력 숨김).
func (s *Session) sendHidden(cmd string) {
	if hasCtl(cmd) {
		return
	}
	s.hidden = true
	s.mode = mRunning
	s.out.WriteString("\x1b[?2004l")
	s.writePTY([]byte(cmd + "\n"))
}

// flushShellInput 는 셸이 아직 읽지 않은 입력(정규 모드 줄 버퍼)을 버린다.
// 줄 버퍼는 슬레이브 쪽 line discipline 에 있으므로 슬레이브를 잠깐 열어 TCIFLUSH 한다.
func (s *Session) flushShellInput() {
	unix.IoctlSetInt(s.ptmFd, unix.TCFLSH, unix.TCOFLUSH)
	if s.slaveName == "" {
		return
	}
	f, err := os.OpenFile(s.slaveName, os.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		s.dbg("flush open: %v", err)
		return
	}
	unix.IoctlSetInt(int(f.Fd()), unix.TCFLSH, unix.TCIFLUSH)
	f.Close()
}

func (s *Session) applyRegion() {
	s.out.WriteString(s.regionSeq())
}

func detectIME() string {
	var found []string
	for _, k := range []string{"GTK_IM_MODULE", "QT_IM_MODULE", "XMODIFIERS"} {
		if v := os.Getenv(k); v != "" {
			found = append(found, k+"="+v)
		}
	}
	if len(found) == 0 {
		return ""
	}
	return strings.Join(found, " ")
}
