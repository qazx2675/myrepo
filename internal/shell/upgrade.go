package shell

import (
	"gosh/internal/rundir"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/history"
	"gosh/internal/sess"
	"gosh/internal/width"
)

// 접속을 끊지 않고 새 버전으로 바꾸기 (gosh -doctor 의 U).
//
//	요청  : 표지(caps=upgrade)를 남긴 세션에 SIGUSR1. 1.18·1.19 의 gosh 는 이 신호를 받아도 아무 일이 없다 (실측).
//	기다림: 빈 프롬프트일 때만 바꾼다. 명령 실행 중이거나 입력 중이면 그때까지 미룬다.
//	확인  : <GOSH_HOME>/bin/gosh 를 열어 주인·권한을 보고, 그 파일을 "-handoff-check" 로 먼저 돌려 본다.
//	넘기기: 읽는 고루틴을 세우고, 상태를 파이프에 담아 그 파일로 exec 한다. PID 가 같으므로 하위 셸은 계속 우리 자식이고,
//	        아직 읽지 않은 입력·출력은 커널에 남아 새 버전이 이어 읽는다.
//
// exec 전까지의 모든 실패는 "세션 그대로" 로 끝난다. exec 뒤의 실패는 Rescue 가 터미널을 되돌리고 하위 셸을 이어 준다.

const (
	upgradeSignal = syscall.SIGUSR1

	handoffHead = "gosh-handoff 1\n" // 형식이 호환되지 않게 바뀌면 숫자를 올린다. 모르는 JSON 항목은 무시한다
	handoffMax  = 60000              // 파이프 기본 크기(64KB) 안

	upCheckMax = 3 * time.Second // 새 파일을 시험 실행하는 시간
	upStuckMax = 8 * time.Second // 파일 열기까지 멈춘 경우 (NFS)
	upParkMax  = 2 * time.Second
	upMovedMax = 5

	// markEvery 마다 표지를 다시 쓴다. /tmp 청소(systemd-tmpfiles, 보통 10일)로 지워지면 -doctor 가 옛 세션으로 잘못 본다
	markEvery = 10 * time.Minute
)

type upgrade struct {
	can      bool // 읽기를 멈췄다 이을 수 있음
	seq      int
	state    string
	pending  bool
	retryAt  time.Time
	res      chan upCheck // nil 이 아니면 확인 중
	checkAt  time.Time
	bin      *os.File // 확인을 통과한 새 파일
	ver      string
	data     []byte // 새 파일이 읽어 본 상태. 이것과 똑같은 것만 넘긴다
	owner    int    // 세션을 처음 시작한 실행 파일의 주인
	markAt   time.Time
	moved    int // 확인한 뒤 상태가 바뀌어 다시 확인한 횟수
	parking  bool
	parkAt   time.Time
	parked   int
	parkCh   chan struct{}
	resumeCh chan struct{}
}

type upCheck struct {
	bin  *os.File
	ver  string
	same bool // 이미 그 파일로 실행 중
	err  error
}

// Handoff 는 새 버전에 넘기는 상태다. 다시 만들 수 있는 것(기록 파일, lk·hl 목록, 명령 목록)은 넣지 않는다.
type Handoff struct {
	From     string
	Seq      int
	PID      int
	ShellPID int
	PTM      int
	Slave    string
	Term     unix.Termios // 원래 터미널 설정. 지금은 raw 라 다시 읽을 수 없다

	Home, Shell, Guard, HistPath, Debug string
	NoStatus, Login, Auto               bool

	Rows, Cols, Bar     int
	Prompt              []byte
	LayW                []byte
	LayCur              int
	LayNL               bool
	CurRow, EndRow      int
	EndCol, PanelRows   int
	BarsShown, NoWrap   bool
	KR, ImeSys          bool
	JumpVal             string
	JumpOff, WatchOff   bool
	Aliases, EnvSet     []string
	ShellPATH, ComplMod string
	CshHist, VimRC      string
	Hist                []string `json:",omitempty"` // 기록 파일이 없을 때만
	Owner               int      // 세션을 처음 시작한 실행 파일의 주인 (없으면 0 = root)
	SaveDir, SaveName   string   `json:",omitempty"` // save 로 저장하는 중인 이름
	SaveTok             string   `json:",omitempty"`
	Outer               bool     `json:",omitempty"` // save 를 바깥 gosh 에 맡기는 원격 gosh
	RecFD               int      `json:",omitempty"` // 지금까지의 화면 (save.go 의 savePass). 없으면 빈 화면부터
	RunDir              string   `json:",omitempty"` // 실행 파일 자리 (비면 /tmp — 1.24.0 까지의 세션)
}

// ---------------- 요청·상태 ----------------

func (s *Session) upInit() {
	s.up.parkCh = make(chan struct{}, 2)
	s.up.resumeCh = make(chan struct{}, 2)
	// 표준입력을 그대로 쓰는 경우 등 읽기를 세울 수 없으면 교체를 지원하지 않는다
	s.up.can = s.tty != os.Stdin && s.tty.SetReadDeadline(time.Time{}) == nil && s.ptm.SetReadDeadline(time.Time{}) == nil
}

// upMark 는 표지를 다시 쓴다. 새 파일을 만들어 이름을 바꾸므로 지워졌으면 되살아나고, 그 자리의 링크는 따라가지 않는다.
func (s *Session) upMark() {
	m := sess.Marker{Version: s.cfg.Version, Home: s.cfg.Home, Seq: s.up.seq, State: s.up.state}
	if s.up.can {
		m.Caps = []string{sess.CapUpgrade}
	}
	m.Caps = append(m.Caps, sess.CapSave, sess.CapFind)
	sess.WriteMarker(m)
	s.up.markAt = time.Now().Add(markEvery)
}

func (s *Session) upAsk() {
	if !s.up.can || s.exited {
		return
	}
	s.up.seq++
	s.up.state = sess.StateWaiting
	s.up.pending = true
	s.up.moved = 0
	s.up.retryAt = time.Time{}
	s.upMark()
}

// upEnd 는 교체를 그만두고 지금 세션을 그대로 쓴다. why 가 비면 이미 새 파일로 실행 중인 것이다.
func (s *Session) upEnd(why string) {
	s.upUnpark()
	s.upDropBin()
	s.up.pending, s.up.res = false, nil
	s.saveFDClose()
	s.up.state = sess.StateDone
	if why != "" {
		s.dbg("upgrade failed: %s", why)
		s.up.state = sess.StateFailed + " " + why
		s.setStatusMsg("새 버전으로 바꾸지 못했습니다 ("+why+") — 이 세션은 그대로 계속됩니다", 10*time.Second)
		s.afterOutput()
		s.flush()
	}
	s.upMark()
}

func (s *Session) upDropBin() {
	if s.up.bin != nil {
		s.up.bin.Close()
		s.up.bin = nil
	}
}

// upIdle 은 넘길 수 없는 상태(입력 중, 조합 중, 명령 실행 중 …)가 하나도 없는지 본다.
func (s *Session) upIdle() bool {
	if s.mode != mPrompt || !s.promptOK || !s.drawn || s.ui != uiNormal || s.exited ||
		!s.buf.empty() || s.ham.Composing() || len(s.keys.pend) > 0 || s.keys.pasting ||
		s.pending != "" || len(s.queue) > 0 || s.minNext != "" || s.searchReq != nil || s.pst.text != "" || s.pst.running ||
		len(s.typeahead) > 0 || len(s.rawTyped) > 0 || len(s.echo) > 0 || len(s.hlHold) > 0 ||
		s.sv.busy || s.capturing || s.hidden || s.alt || s.exiting || s.startWait || s.handedOff || s.here.On() || !s.vt.inGround() ||
		!s.settleAt.IsZero() || !s.interrupt.IsZero() || s.watch != nil || s.probes > 0 || mnStatBusy.Load() ||
		time.Since(s.escAt) < time.Second || time.Since(s.lkArmAt) < lkArmWindow {
		return false
	}
	s.writeMu.Lock()
	busy := s.writing || len(s.writeBuf) > 0
	s.writeMu.Unlock()
	return !busy && foreground(s.ptmFd) == s.shellPid
}

// upNext 는 다시 볼 시각이다. 명령 실행 중·입력 중에는 그 일이 끝날 때 어차피 깨어나므로 시계를 두지 않는다.
func (s *Session) upNext() (time.Time, bool) {
	switch {
	case !s.up.pending:
		return time.Time{}, false
	case s.up.parking:
		return s.up.parkAt.Add(upParkMax), true
	case s.up.res != nil:
		return s.up.checkAt.Add(upStuckMax), true
	case s.mode == mPrompt && s.buf.empty():
		return time.Now().Add(500 * time.Millisecond), true
	}
	return time.Time{}, false
}

// upStep 은 메인 루프가 한 바퀴 돌 때마다 불린다. 요청이 없으면 바로 돌아온다.
func (s *Session) upStep() {
	if !s.up.pending {
		return
	}
	switch {
	case s.up.parking:
		if s.up.parked >= 2 {
			s.upExec()
		} else if time.Since(s.up.parkAt) > upParkMax {
			s.upUnpark()
			s.up.retryAt = time.Now().Add(time.Second)
		}
	case s.up.res != nil:
		if time.Since(s.up.checkAt) > upStuckMax {
			s.upEnd("새 파일 확인이 끝나지 않음")
		}
	case !s.upIdle():
		s.upDropBin() // 다음에 비었을 때는 그때의 파일을 다시 확인한다
	case time.Now().Before(s.up.retryAt):
	case s.up.bin == nil:
		data, err := s.handoff().encode()
		if err != nil {
			s.upEnd(err.Error())
			return
		}
		// NFS 에서 멈출 수 있으므로 화면·입력과 따로 돌린다
		ch := make(chan upCheck, 1)
		s.up.res, s.up.checkAt = ch, time.Now()
		s.up.data = data
		home, ver, owner := s.cfg.Home, s.cfg.Version, s.up.owner
		go func() { ch <- checkBinary(home, ver, owner, data) }()
	default:
		s.up.parking, s.up.parkAt = true, time.Now()
		past := time.Unix(1, 0)
		s.ptm.SetReadDeadline(past)
		s.tty.SetReadDeadline(past)
	}
}

func (s *Session) upChecked(c upCheck) {
	s.up.res = nil
	switch {
	case c.err != nil:
		s.upEnd(c.err.Error())
	case c.same:
		s.upEnd("")
	default:
		s.up.bin, s.up.ver = c.bin, c.ver
	}
}

// ---------------- 읽기 세우기 ----------------

// upPark 는 읽는 고루틴에서 불린다. 시한이 지난 읽기는 커널에서 아무것도 가져오지 않았으므로 잃는 글자가 없다.
func (s *Session) upPark(err error) bool {
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		return false
	}
	s.up.parkCh <- struct{}{}
	<-s.up.resumeCh
	return true
}

func (s *Session) upParked() {
	if !s.up.parking {
		s.up.resumeCh <- struct{}{} // 그만둔 뒤에 뒤늦게 멈춘 것
		return
	}
	s.up.parked++
}

func (s *Session) upUnpark() {
	if !s.up.parking {
		return
	}
	s.ptm.SetReadDeadline(time.Time{})
	s.tty.SetReadDeadline(time.Time{})
	for ; s.up.parked > 0; s.up.parked-- {
		s.up.resumeCh <- struct{}{}
	}
	s.up.parking = false
}

// ---------------- 확인 ----------------

// checkBinary 는 새 파일을 열어 믿을 수 있는지 보고, 넘길 상태를 읽을 수 있는지 그 파일로 직접 시험한다.
// 시험한 그 파일(같은 fd)로만 exec 하므로 그 사이 이름이 바뀌어도 다른 것이 실행되지 않는다.
func checkBinary(home, ver string, owner int, data []byte) (c upCheck) {
	f, err := openTrusted(home, os.Getuid(), owner)
	if err != nil {
		return upCheck{err: err}
	}
	defer func() {
		if c.bin == nil {
			f.Close()
		}
	}()
	if a, e1 := f.Stat(); e1 == nil {
		if b, e2 := os.Stat("/proc/self/exe"); e2 == nil && os.SameFile(a, b) {
			return upCheck{same: true}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), upCheckMax)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/proc/self/fd/3", "-handoff-check")
	cmd.Args[0] = "gosh"
	cmd.ExtraFiles = []*os.File{f}
	cmd.Stdin = strings.NewReader(string(data))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // 이 터미널을 건드리지 못하게
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return upCheck{err: errors.New("새 파일이 응답하지 않음")}
	}
	l := strings.Fields(string(out))
	if err != nil || len(l) != 2 || l[0] != "handoff-ok" {
		return upCheck{err: errors.New("새 파일이 이어받을 수 없는 버전이거나 실행되지 않음")}
	}
	return upCheck{bin: f, ver: width.Truncate(sess.Clean(l[1]), 20)}
}

// exeOwner 는 지금 실행 파일의 주인이다. 알 수 없으면 0 (root 는 언제나 믿으므로 더 믿는 것이 없다).
func exeOwner() int {
	var st unix.Stat_t
	if unix.Stat("/proc/self/exe", &st) != nil {
		return 0
	}
	return int(st.Uid)
}

// openTrusted 는 <home>/bin/gosh 를 연다. 파일과 두 폴더의 주인이 root, 이 사용자(uid),
// 세션을 시작한 실행 파일의 주인(owner: 관리자 계정이 NFS 에 설치한 경우) 중 하나이고 아무나 쓸 수 없어야 한다.
func openTrusted(home string, uid, owner int) (*os.File, error) {
	bad := func(st *unix.Stat_t) bool {
		return (st.Uid != 0 && int(st.Uid) != uid && int(st.Uid) != owner) || st.Mode&0o002 != 0
	}
	var st unix.Stat_t
	for _, d := range []string{home, filepath.Join(home, "bin")} {
		if err := unix.Stat(d, &st); err != nil {
			return nil, errors.New("설치 폴더를 읽을 수 없음")
		}
		if bad(&st) {
			return nil, errors.New("설치 폴더를 다른 사용자가 바꿀 수 있음")
		}
	}
	fd, err := unix.Open(filepath.Join(home, "bin", "gosh"), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, errors.New("새 파일을 열 수 없음")
	}
	why, magic := "", make([]byte, 4)
	n, _ := unix.Pread(fd, magic, 0)
	if err := unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0o111 == 0 {
		why = "새 파일이 실행 파일이 아님"
	} else if n != 4 || string(magic) != "\x7fELF" {
		// 스크립트는 시험 실행은 되어도 exec 뒤 해석기가 (닫힌) fd 를 다시 열지 못해 세션이 끊긴다
		why = "새 파일이 실행 파일이 아님"
	} else if bad(&st) || (uid == 0 || st.Uid != 0 && int(st.Uid) != uid) && st.Mode&0o020 != 0 {
		// root 로 실행할 파일과 다른 사용자(owner)의 파일은 그룹(ACL 포함)도 바꿀 수 없어야 한다
		why = "새 파일을 다른 사용자가 바꿀 수 있음"
	}
	if why != "" {
		unix.Close(fd)
		return nil, errors.New(why)
	}
	return os.NewFile(uintptr(fd), "gosh"), nil
}

// ---------------- 넘기기 ----------------

func keysOf(m map[string]bool) (out []string) {
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *Session) handoff() *Handoff {
	h := &Handoff{
		From: s.cfg.Version, Seq: s.up.seq, PID: os.Getpid(), ShellPID: s.shellPid, PTM: s.ptmFd, Slave: s.slaveName, Term: *s.oldTerm,
		Home: s.cfg.Home, Shell: s.cfg.Shell, Guard: s.cfg.Guard, HistPath: s.cfg.HistPath, Debug: s.cfg.Debug,
		NoStatus: s.cfg.NoStatus, Login: s.cfg.Login, Auto: s.cfg.Auto,
		Rows: s.rows, Cols: s.cols, Bar: s.bar(), Prompt: s.prompt, LayW: s.lay.w, LayCur: s.lay.cur, LayNL: s.lay.nl,
		CurRow: s.curRow, EndRow: s.endRow, EndCol: s.endCol, PanelRows: s.panelRows, BarsShown: s.barsShown, NoWrap: s.noWrap,
		KR: s.kr, ImeSys: s.imeSys, JumpVal: s.jumpVal, JumpOff: s.jumpOff, WatchOff: s.watchOff,
		Aliases: keysOf(s.aliases), EnvSet: keysOf(s.envSet),
		ShellPATH: s.shellPATH, ComplMod: s.complMode, CshHist: s.cshHistFile, VimRC: s.vimrcPath,
		Owner: s.up.owner, RunDir: rundir.Current(),
		SaveDir: s.sv.dir, SaveName: s.sv.name, SaveTok: s.sv.tok, Outer: s.sv.outer, RecFD: s.saveFD(),
	}
	if s.cfg.HistPath == "" {
		n, i := 0, len(s.hist.Entries)
		for ; i > 0 && n+len(s.hist.Entries[i-1]) < handoffMax/4; i-- {
			n += len(s.hist.Entries[i-1]) + 4
		}
		h.Hist = s.hist.Entries[i:]
	}
	return h
}

func (h *Handoff) encode() ([]byte, error) {
	b, err := json.Marshal(h)
	if err == nil && len(b) > handoffMax {
		err = errors.New("넘길 상태가 너무 큼")
	}
	return append([]byte(handoffHead), b...), err
}

// decodeHandoff 는 상태를 읽고 확인한다. exec 전의 시험(-handoff-check)과 exec 뒤의 이어받기가 같이 쓴다. pid 는 넘기는 세션이다.
// JSON 은 읽혔는데 내용이 틀리면 오류와 함께 읽은 것도 돌려준다 (원래 터미널 설정을 되돌리는 데 쓴다).
func decodeHandoff(r io.Reader, pid int) (*Handoff, error) {
	b, err := io.ReadAll(io.LimitReader(r, handoffMax+int64(len(handoffHead))+1))
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(string(b), handoffHead) {
		return nil, errors.New("모르는 넘겨주기 형식")
	}
	h := &Handoff{}
	if err := json.Unmarshal(b[len(handoffHead):], h); err != nil {
		return nil, err
	}
	if h.PID <= 0 || h.ShellPID <= 1 || h.PTM <= 2 || h.Home == "" || h.Shell == "" || h.Rows <= 0 || h.Cols <= 0 || h.Term.Cflag == 0 {
		return h, errors.New("넘겨받은 상태가 온전하지 않음")
	}
	if h.PID != pid {
		return h, errors.New("다른 프로세스의 상태")
	}
	return h, nil
}

// CheckHandoff 는 숨은 옵션 -handoff-check 다: 옛 세션이 exec 전에 이 버전이 상태를 읽을 수 있는지 물어본다.
func CheckHandoff(r io.Reader, w io.Writer, version string) int {
	if _, err := decodeHandoff(r, os.Getppid()); err != nil {
		return 1
	}
	fmt.Fprintln(w, "handoff-ok "+version)
	return 0
}

func setCloexec(fd int, on bool) {
	f := 0
	if on {
		f = unix.FD_CLOEXEC
	}
	unix.FcntlInt(uintptr(fd), unix.F_SETFD, f)
}

// upExec 는 두 읽기가 모두 멈춘 뒤 새 파일로 바꾼다. 성공하면 돌아오지 않는다.
func (s *Session) upExec() {
	if !s.upIdle() || len(s.sigCh) > 0 {
		// 멈추는 사이에 키나 출력이 왔다. 처리한 뒤 다시 기다린다
		s.upUnpark()
		return
	}
	if data, err := s.handoff().encode(); err != nil || !bytes.Equal(data, s.up.data) {
		// 확인한 뒤에 상태가 바뀌었다 (크기 변경 등). 바뀐 상태로 다시 확인한다
		if s.up.moved++; s.up.moved > upMovedMax {
			s.upEnd("화면 상태가 계속 바뀜")
			return
		}
		s.upUnpark()
		s.upDropBin()
		s.up.retryAt = time.Now().Add(time.Second)
		return
	}
	r, w, err := os.Pipe()
	if err != nil {
		s.upEnd("파이프를 만들 수 없음")
		return
	}
	defer r.Close()
	w.SetWriteDeadline(time.Now().Add(time.Second)) // 파이프 크기가 줄어든 시스템에서 멈추지 않게
	_, err = w.Write(s.up.data)
	w.Close()
	if err != nil {
		s.upEnd("상태를 넘길 수 없음")
		return
	}
	s.flush()
	s.savePass()
	rfd := rawFd(r)
	argv := []string{filepath.Join(s.cfg.Home, "bin", "gosh"), "-resume-fd", strconv.Itoa(rfd)}

	// 새 프로그램이 준비되기 전에 온 요청 신호의 기본 동작은 "종료" 다. 무시는 exec 뒤에도 이어진다
	signal.Ignore(upgradeSignal)
	// 이 구간에 다른 자식이 태어나 fd 를 물려받지 않게 막는다
	syscall.ForkLock.Lock()
	setCloexec(s.ptmFd, false)
	setCloexec(rfd, false)
	if s.sv.memfd > 0 {
		setCloexec(s.sv.memfd, false)
	}
	err = syscall.Exec("/proc/self/fd/"+strconv.Itoa(rawFd(s.up.bin)), argv, os.Environ())
	setCloexec(s.ptmFd, true)
	setCloexec(rfd, true)
	if s.sv.memfd > 0 {
		setCloexec(s.sv.memfd, true)
	}
	syscall.ForkLock.Unlock()
	signal.Notify(s.sigCh, upgradeSignal)
	s.upEnd("실행 실패: " + err.Error())
}

// ---------------- 이어받기 ----------------

// LoadHandoff 는 숨은 옵션 -resume-fd 다: exec 로 넘어온 상태를 읽는다. 물려받은 fd 는 먼저 자식에게 새지 않게 막는다.
// 오류여도 읽은 상태가 있으면 같이 돌려준다. 오류면 Rescue 를 불러야 한다.
func LoadHandoff(arg string) (*Handoff, error) {
	fd, err := strconv.Atoi(arg)
	if err != nil || fd <= 2 {
		return nil, errors.New("잘못된 -resume-fd")
	}
	setCloexec(fd, true)
	r := os.NewFile(uintptr(fd), "handoff")
	if r == nil {
		return nil, errors.New("잘못된 -resume-fd")
	}
	defer r.Close()
	h, err := decodeHandoff(r, os.Getpid())
	if h != nil && h.PTM > 2 {
		setCloexec(h.PTM, true)
	}
	if h != nil && h.RecFD > 2 {
		setCloexec(h.RecFD, true)
	}
	// /proc/self/fd/N 으로 실행하면 프로세스 이름이 숫자가 된다. gosh 를 이름으로 찾는 곳(겹침 확인, ps)을 위해 되돌린다
	os.WriteFile("/proc/self/comm", []byte("gosh"), 0)
	if err == nil && !h.ptyOK() {
		err = errors.New("PTY 를 이어받지 못함")
	}
	return h, err
}

// ptyOK 는 PTM 이 정말 이 세션의 PTY 인지 본다.
func (h *Handoff) ptyOK() bool {
	n, err := unix.IoctlGetInt(h.PTM, unix.TIOCGPTN)
	return err == nil && h.Slave == "/dev/pts/"+strconv.Itoa(n)
}

// Resume 은 넘겨받은 세션을 이어 간다. 하위 셸·실행 중인 작업·화면은 그대로다.
// 여기서는 되돌아갈 옛 프로그램이 없으므로 무엇이 안 되더라도 세션을 끝내지 않고 계속한다. 오류면 터미널은 이미 되돌려져 있다.
func Resume(h *Handoff, version string) (int, error) {
	// 바이너리에 든 vimrc 사본을 쓰던 세션이면 끝날 때 지우는 일도 이어받는다
	if d := filepath.Dir(h.VimRC); strings.HasPrefix(filepath.Base(d), "gosh-init-") {
		defer os.RemoveAll(d)
	}
	// 준비하다 실패하면 PTM 이 닫힐 수 있으므로 (os.File 의 정리) 하나 더 쥐고 있는다
	keep, _ := unix.FcntlInt(uintptr(h.PTM), unix.F_DUPFD_CLOEXEC, 3)
	s, err := resumeSetup(h, version)
	if err != nil {
		h.PTM = keep
		return Rescue(h, version, err)
	}
	unix.Close(keep)
	defer s.closeTTY()
	defer s.ptm.Close()
	defer s.cleanup()
	return s.serve(), nil
}

// resumeSetup 은 넘겨받은 상태로 세션을 만들고 화면을 맞춘다. panic 은 오류로 바꾼다.
func resumeSetup(h *Handoff, version string) (_ *Session, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("이어받는 중 오류: %v", r)
		}
	}()
	cfg := Config{Home: h.Home, Shell: h.Shell, Version: version, HistPath: h.HistPath, NoStatus: h.NoStatus,
		Login: h.Login, Guard: h.Guard, Debug: h.Debug, Auto: h.Auto}
	rundir.Set(h.RunDir)
	s := newSession(cfg)
	unix.SetNonblock(h.PTM, true)
	s.ptm, s.ptmFd, s.slaveName, s.shellPid = os.NewFile(uintptr(h.PTM), "/dev/ptmx"), h.PTM, h.Slave, h.ShellPID
	if h.HistPath == "" {
		s.hist = &history.History{Entries: h.Hist}
	}
	s.vimrcPath = h.VimRC
	s.cleanInit = func() {}

	s.rows, s.cols = h.Rows, h.Cols
	s.saveTake(h)
	s.statusOn = !cfg.NoStatus && h.Rows >= 4
	s.prompt, s.promptOK, s.mode, s.drawn = h.Prompt, true, mPrompt, true
	s.lay = layout{w: h.LayW, cur: h.LayCur, cols: h.Cols, nl: h.LayNL}
	s.curRow, s.endRow, s.endCol, s.panelRows = h.CurRow, h.EndRow, h.EndCol, h.PanelRows
	s.barsShown, s.noWrap = h.BarsShown, h.NoWrap
	s.kr, s.imeSys = h.KR, h.ImeSys
	s.jumpVal, s.jumpOff, s.watchOff = h.JumpVal, h.JumpOff, h.WatchOff
	for _, a := range h.Aliases {
		s.aliases[a] = true
	}
	if len(h.EnvSet) > 0 {
		s.envSet = map[string]bool{}
		for _, v := range h.EnvSet {
			s.envSet[v] = true
		}
	}
	s.shellPATH, s.complMode, s.cshHistFile = h.ShellPATH, h.ComplMod, h.CshHist

	s.lkLoad()
	s.hlLoadSaved()
	s.lkCwd = s.shellCwd()
	if s.statusOn && h.Bar > 0 {
		s.lkN = h.Bar - 1 // 화면에 지금 잡혀 있는 줄 수
	}
	s.refreshHL()

	old := h.Term
	s.oldTerm = &old
	makeRaw(s.ttyFd)

	s.up.owner = h.Owner
	s.up.seq, s.up.state = h.Seq, sess.StateDone
	s.setStatusMsg(fmt.Sprintf("새 버전 %s 로 바뀌었습니다 (이전 %s · 접속과 작업은 그대로)", version, h.From), 8*time.Second)
	s.lkLines = s.lkRows()
	if n := len(s.lkLines); s.statusOn && n != s.lkN {
		// 그새 다른 창에서 바로가기를 바꿨다: 프롬프트 아래를 통째로 다시 놓는다
		s.lkN = n
		setWinsize(s.ptmFd, s.childRows(), s.cols)
		s.refitPrompt(true)
	}
	if rows, cols, err := getWinsize(s.ttyFd); err == nil && rows > 0 && (rows != h.Rows || cols != h.Cols) {
		s.resize() // 바꾸는 사이에 온 크기 변경 신호는 사라졌다
	}
	s.render()
	s.afterOutput()
	s.flush()
	return s, nil
}

// saneTerm 은 원래 설정을 모를 때 쓰는 보통 설정이다 (makeRaw 가 끈 것을 다시 켠다).
func saneTerm(fd int) *unix.Termios {
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil
	}
	t.Iflag |= unix.BRKINT | unix.ICRNL | unix.IXON
	t.Oflag |= unix.OPOST | unix.ONLCR
	t.Lflag |= unix.ISIG | unix.ICANON | unix.IEXTEN | unix.ECHO | unix.ECHOE | unix.ECHOK
	return t
}

// Rescue 는 exec 뒤에 이어받지 못했을 때 터미널을 원래대로 되돌린다. h 는 nil 일 수 있다.
// PTY 와 하위 셸이 우리 것으로 확인되면, 되돌리기 전에 셸이 끝날 때까지 글자를 그대로 옮겨 준다 (상태창·입력 도움 없음).
// 그렇지 못하면 cause 를 돌려준다.
func Rescue(h *Handoff, version string, cause error) (int, error) {
	defer removeRuntime()
	tty := os.Stdin
	if t, err := os.OpenFile("/dev/tty", os.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0); err == nil {
		tty = t
		defer t.Close()
	}
	fd := rawFd(tty)
	var term *unix.Termios
	if h != nil && h.Term.Cflag != 0 {
		term = &h.Term
	} else {
		term = saneTerm(fd)
	}
	defer restoreTerm(fd, term)
	// 스크롤 영역·괄호 붙여넣기를 풀고 아래의 상태창을 지운다
	tty.WriteString("\x1b[?2004l\x1b7\x1b[r\x1b8\x1b[0m" + eraseBelow + "\r\n")

	s := &Session{}
	if h != nil {
		s.shellPid = h.ShellPID
	}
	if h == nil || h.PTM <= 2 || h.ShellPID <= 1 || !h.ptyOK() || s.reap() { // reap: 우리 자식이 아니거나 이미 끝남
		return 1, cause
	}
	makeRaw(fd)
	unix.SetNonblock(h.PTM, true)
	ptm := os.NewFile(uintptr(h.PTM), "/dev/ptmx")
	defer ptm.Close()
	size := func() {
		if rows, cols, err := getWinsize(fd); err == nil && rows > 0 {
			setWinsize(h.PTM, rows, cols)
		}
	}
	rundir.Set(h.RunDir)
	mark := func() {
		sess.WriteMarker(sess.Marker{Version: version, Home: h.Home, Seq: h.Seq, State: sess.StateFailed + " 이어받지 못해 기본 화면으로 계속함"})
	}
	sig := make(chan os.Signal, 16)
	signal.Notify(sig, syscall.SIGWINCH, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGCHLD)
	defer signal.Stop(sig)
	size()
	mark()
	tty.WriteString("[gosh] 새 버전이 화면을 이어받지 못했습니다 (" + sess.Clean(cause.Error()) + ").\r\n" +
		"[gosh] 셸과 작업은 그대로이고 상태창·입력 도움만 없습니다. exit 후 gosh 를 다시 실행하면 됩니다.\r\n")
	relay := func(dst, src *os.File) chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			buf := make([]byte, 32*1024)
			for {
				n, err := src.Read(buf)
				if n > 0 {
					if _, werr := dst.Write(buf[:n]); werr != nil {
						return
					}
				}
				if err != nil {
					return
				}
			}
		}()
		return done
	}
	out, in := relay(tty, ptm), relay(ptm, tty)
	ptm.WriteString("\n") // 빈 프롬프트에서만 넘기므로, 셸이 프롬프트를 다시 찍게 한다
	tick := time.NewTicker(markEvery)
	defer tick.Stop()
	for !s.reap() {
		select {
		case <-out:
			out = nil // 셸이 끝나는 중이면 SIGCHLD 가 온다
		case <-in:
			in = nil
			s.hangup()
		case <-tick.C:
			mark()
		case g := <-sig:
			switch g {
			case syscall.SIGWINCH:
				size()
			case syscall.SIGHUP, syscall.SIGTERM:
				s.hangup()
				return 129, nil
			}
		}
	}
	if out != nil {
		select { // 마지막 출력
		case <-out:
		case <-time.After(150 * time.Millisecond):
		}
	}
	return s.exitCode, nil
}
