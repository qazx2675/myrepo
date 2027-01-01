package shell

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/screen"
)

// save·resume: 이 창의 화면을 이름으로 저장하고, 다른 터미널에서 그 이름으로 다시 본다.
//
//   - 되살리는 것은 화면의 글자와 색이다. ssh 접속이나 실행 중이던 명령은 되살리지 않는다.
//   - 터미널로 나가는 글자(flush)를 한 벌 더 읽을 뿐 바꾸지 않는다. 읽다가 잘못되면 기록만 끄고 셸은 계속한다.
//   - 이름을 붙이지 않은 창은 메모리에만 두고 파일을 만들지 않는다.
//   - 파일 쓰기는 따로 돌린다 (NFS 가 느려도 입력·출력이 기다리지 않게). 끝날 때만 잠깐(saveWait) 기다린다.
//   - 진짜 save·resume 명령(PATH·alias)이 있는 서버에서는 가로채지 않는다 → gosh -save 이름, gosh -r
//
// ssh 로 이어 간 원격 gosh 에서 친 save 는 표지(OSC 7766;S;)로 바깥 gosh 에 전한다. 바깥이 그 기능을 아는지는
// ssh 로 띄울 때 GOSH_OUTER=save 로 알린다 (sshRewrite).

const (
	saveEnv    = "GOSH_SAVE"  // off 면 화면을 기억하지 않는다
	outerEnv   = "GOSH_OUTER" // 바깥 gosh 가 할 줄 아는 것
	outerSave  = "save"
	saveRun    = 30 * time.Second // 명령이 도는 동안 저장하는 간격
	savePrompt = 3 * time.Second  // 프롬프트마다 저장할 때의 최소 간격
	saveWait   = 3 * time.Second  // 끝날 때 기다리는 한도
)

type saveState struct {
	rec    *screen.Screen // nil 이면 기억하지 않음
	outer  bool           // 바깥 gosh 에 맡긴다
	dir    string
	name   string
	tok    string
	wrote  bool      // 이 이름으로 한 번이라도 썼음 (그 뒤로는 내 파일인지 보고 쓴다)
	due    time.Time // 다음에 저장할 시각
	last   time.Time
	prompt bool // 앞서 볼 때 프롬프트였음
	busy   bool
	ch     chan saveResult
	memfd  int // 교체할 때 화면을 넘길 파일
}

type saveResult struct {
	tok string
	err error
}

func (s *Session) saveInit() {
	s.sv.ch = make(chan saveResult, 4)
	// tmux·screen 안에서는 표지가 바깥 gosh 에 닿지 않는다
	s.sv.outer = os.Getenv(outerEnv) == outerSave && os.Getenv("TMUX") == "" && os.Getenv("STY") == ""
	switch strings.ToLower(os.Getenv(saveEnv)) {
	case "off", "0", "no", "false":
		return
	}
	s.sv.rec = screen.New(24, 80)
}

// record 는 터미널로 나간 글자를 읽는다.
func (s *Session) record(b []byte) {
	if s.sv.rec == nil {
		return
	}
	defer s.recordGuard()
	s.sv.rec.Write(b)
}

func (s *Session) recordSize() {
	if s.sv.rec == nil {
		return
	}
	defer s.recordGuard()
	s.sv.rec.Resize(s.rows, s.cols, termReflow() != reflowNo)
}

// recordGuard: 기록이 잘못되어도 셸은 계속한다.
func (s *Session) recordGuard() {
	if r := recover(); r != nil {
		s.sv.rec = nil
		s.dbg("record: %v", r)
		if s.sv.name != "" {
			s.saveStop("화면을 기억하지 못해 저장을 멈췄습니다")
		}
	}
}

// ---------------- 언제 저장할지 ----------------

// saveStep 은 메인 루프가 한 바퀴 돌 때마다 다음 저장 시각을 정한다. 이름이 없으면 아무것도 하지 않는다.
func (s *Session) saveStep() {
	if s.sv.name == "" || s.sv.rec == nil {
		return
	}
	at := s.mode == mPrompt
	if at != s.sv.prompt {
		s.sv.prompt = at
		if at && s.sv.rec.Dirty() {
			s.sv.due = later(time.Now().Add(200*time.Millisecond), s.sv.last.Add(savePrompt))
		}
	}
	if !at && s.sv.due.IsZero() && s.sv.rec.Dirty() {
		s.sv.due = later(time.Now(), s.sv.last).Add(saveRun)
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (s *Session) saveTimer() {
	if s.sv.due.IsZero() || time.Now().Before(s.sv.due) {
		return
	}
	s.saveNow()
}

// saveNow 는 지금 화면을 저장하기 시작한다.
func (s *Session) saveNow() {
	if s.sv.name == "" || s.sv.rec == nil {
		s.sv.due = time.Time{}
		return
	}
	if s.sv.busy {
		s.sv.due = time.Now().Add(savePrompt) // 앞의 쓰기가 아직 안 끝남
		return
	}
	m, text, ok := s.saveShot()
	if !ok {
		return
	}
	s.sv.due, s.sv.last, s.sv.busy = time.Time{}, time.Now(), true
	dir, mine, ch := s.sv.dir, s.sv.wrote, s.sv.ch
	s.sv.wrote = true
	go func() { ch <- saveResult{m.Token, writeSaved(dir, m, text, mine)} }()
}

func (s *Session) saveShot() (m SavedMeta, text []string, ok bool) {
	defer s.recordGuard()
	drop := -1
	if s.mode == mPrompt && s.drawn {
		// 비어 있는(또는 치는 중인) 프롬프트는 빼고 그 앞까지
		drop = s.curRow + bytes.Count(s.prompt, []byte("\n"))
	}
	text = s.sv.rec.Lines(drop)
	s.sv.rec.Clean()
	return SavedMeta{Name: s.sv.name, Token: s.sv.tok, Host: s.host, Dir: s.shellCwd(), Time: time.Now()}, text, true
}

func (s *Session) saveDone(r saveResult) {
	s.sv.busy = false
	if r.err == nil || r.tok != s.sv.tok {
		return
	}
	n := s.sv.name
	switch {
	case errors.Is(r.err, errSavedTaken):
		s.saveStop(n + " 저장은 다른 창으로 넘어갔습니다")
	case errors.Is(r.err, errSavedGone):
		s.saveStop(n + " 이(가) 지워져 저장을 멈췄습니다")
	default:
		s.dbg("save: %v", r.err)
		s.saveStop(n + " 을(를) 저장하지 못해 멈췄습니다 (" + oneLine(r.err.Error()) + ")")
	}
}

func (s *Session) saveStop(why string) {
	s.sv.name, s.sv.tok, s.sv.wrote, s.sv.due = "", "", false, time.Time{}
	s.needStatus = true
	if why != "" {
		s.setStatusMsg(why, 10*time.Second)
		if s.mode == mPrompt || s.mode == mRunning {
			s.afterOutput()
			s.flush()
		}
	}
}

// saveLast 는 창이 닫히거나 다른 이름으로 넘어가기 전에 마지막으로 저장한다. saveWait 까지만 기다린다.
func (s *Session) saveLast() {
	if s.sv.name == "" || s.sv.rec == nil {
		return
	}
	limit := time.After(saveWait)
	if s.sv.busy {
		select {
		case r := <-s.sv.ch:
			s.saveDone(r)
		case <-limit:
			return
		}
	}
	if s.sv.name == "" || !s.sv.rec.Dirty() && s.sv.wrote {
		return
	}
	s.saveNow()
	if !s.sv.busy {
		return
	}
	select {
	case r := <-s.sv.ch:
		s.saveDone(r)
	case <-limit:
	}
}

func (s *Session) saveHint() string {
	if s.sv.name == "" {
		return ""
	}
	return "저장: " + s.sv.name + " · "
}

// ---------------- 명령 ----------------

// ownCmd 는 gosh 의 save·resume 인지 본다. 서버에 진짜 그 이름의 명령이나 alias 가 있으면 그쪽이 먼저다.
func (s *Session) ownCmd(name string) bool {
	if name != "save" && name != "resume" || s.aliases[name] {
		return false
	}
	s.cmds.load(s.shellPATH)
	return !s.cmds.real[name]
}

func (s *Session) saveSay(msg string) {
	s.out.WriteString("\x1b[2;36m[gosh] " + msg + "\x1b[0m\r\n")
}

func (s *Session) saveWarn(msg string) {
	s.out.WriteString("\x1b[33m[gosh] " + msg + "\x1b[0m\r\n")
}

const saveUsage = "사용법: save 이름 (이 창의 화면을 계속 저장) · save -off (그만두기) · 다시 보기: resume, 새 터미널에서는 gosh -r"

// saveCommand 는 save 를 처리한다. 묻는 화면을 열었으면 true (프롬프트를 다시 그리지 않는다).
// ask 가 거짓이면 (ssh 안에서 온 요청) 묻지 않고 방법만 알린다.
func (s *Session) saveCommand(args []string, ask bool) bool {
	if s.sv.outer {
		// 맨 바깥 gosh 가 창 전체를 저장한다. 답은 바깥 gosh 가 이 자리에 이어 쓴다
		a := oneLine(strings.Join(args, " "))
		if len(a) > 400 {
			a = a[:400]
		}
		s.out.WriteString("\x1b]7766;S;" + a + "\x07")
		return false
	}
	if s.sv.rec == nil {
		s.saveWarn("화면 저장이 꺼져 있습니다 (" + saveEnv + "=off). gosh 를 시작하기 전에 unsetenv " + saveEnv + " 로 켭니다")
		return false
	}
	force := len(args) == 2 && args[0] == "-f"
	if force {
		args = args[1:]
	}
	switch {
	case len(args) == 0 && s.sv.name != "":
		s.sv.due = time.Now()
		s.saveSay(s.sv.name + " 에 저장하고 있습니다 (" + filepath.Join(s.sv.dir, s.sv.name+savedExt) + "). 그만두기: save -off")
		return false
	case len(args) == 1 && args[0] == "-off":
		if s.sv.name == "" {
			s.saveSay("저장하고 있지 않습니다")
			return false
		}
		n := s.sv.name
		s.saveLast()
		s.saveStop("")
		s.saveSay(n + " 저장을 그만둡니다. 지금까지 저장한 것은 남아 있습니다")
		return false
	case len(args) != 1 || strings.HasPrefix(args[0], "-"):
		s.saveSay(saveUsage)
		return false
	}
	name := args[0]
	if why := savedNameErr(name); why != "" {
		s.saveWarn(why + ". 저장하지 않았습니다")
		return false
	}
	if name == s.sv.name {
		s.sv.due = time.Now()
		s.saveSay("이미 " + name + " 에 저장하고 있습니다")
		return false
	}
	dir := SavedDir(s.cfg.HistPath, true)
	if dir == "" {
		s.saveWarn("저장할 곳이 없습니다 (설치 폴더 var/ 와 ~/.gosh 를 모두 쓸 수 없음)")
		return false
	}
	if !force && savedExists(dir, name) {
		if !ask {
			s.saveWarn(name + " 은(는) 이미 있습니다. 덮어쓰려면: save -f " + name + " · 이어서 쓰려면 새 터미널에서: gosh -r " + name)
			return false
		}
		s.confirm = confirmState{line: "save " + name, why: "", suggest: "save -f " + name}
		s.out.WriteString("\x1b[33m[gosh] " + name + " 은(는) 이미 있습니다. 지금 화면으로 덮어쓸까요? (이어서 쓰려면 취소하고 resume " + name + ") [y/N]\x1b[0m\r\n")
		s.confirmRedraw()
		return true
	}
	s.saveLast() // 다른 이름으로 저장하던 것을 마무리
	s.saveUse(dir, name)
	s.saveSay(name + " 으로 저장합니다. 이제부터 이 창의 화면이 계속 저장됩니다. 그만두기: save -off")
	s.saveSay("다시 보기: 새 터미널에서 gosh -r " + name)
	return false
}

// saveUse 는 이 창이 name 에 저장하게 한다. 이미 있는 것은 이어받는다.
func (s *Session) saveUse(dir, name string) {
	s.sv.dir, s.sv.name, s.sv.tok, s.sv.wrote = dir, name, newToken(), false
	s.sv.due = time.Now()
	s.needStatus = true
}

// resumeCommand 는 resume 을 처리한다. 셸에 무언가를 보냈으면 true.
func (s *Session) resumeCommand(args []string) bool {
	if s.sv.outer {
		s.saveSay("resume 은 맨 바깥 창에서 씁니다. exit 로 나온 뒤 resume, 또는 새 터미널에서 gosh -r")
		return false
	}
	if s.sv.rec == nil {
		return s.saveCommand(nil, false) // 꺼져 있다는 안내
	}
	dir := SavedDir(s.cfg.HistPath, false)
	switch {
	case len(args) > 1 || len(args) == 1 && strings.HasPrefix(args[0], "-"):
		s.saveSay("사용법: resume (목록에서 고르기) · resume 이름")
		return false
	case dir == "" || len(args) == 0 && len(ListSaved(dir)) == 0:
		s.saveSay("저장한 것이 없습니다. save 이름 으로 저장합니다")
		return false
	case len(args) == 0:
		// 고르는 화면은 따로 도는 gosh -r 이 띄우고, 고른 이름은 다음 프롬프트에서 받는다 (saveSideFile)
		cmd := `"$GOSH_HOME/bin/gosh" -r`
		s.echo = []byte(cmd + "\r\n")
		s.writePTY([]byte(cmd + "\n"))
		return true
	}
	return s.resumeInto(dir, args[0], false)
}

// resumeInto 는 이 창에 저장한 화면을 보여 주고 이어서 저장한다.
func (s *Session) resumeInto(dir, name string, fresh bool) bool {
	if name == s.sv.name {
		s.saveSay(name + " 은(는) 이 창에서 저장하고 있는 것입니다")
		return false
	}
	sv, why := OpenSaved(dir, name)
	if sv == nil {
		s.saveWarn(why)
		return false
	}
	s.saveLast()
	// 지금 화면은 터미널의 지난 기록으로 넘기고 새로 시작한다
	s.out.WriteString(s.barsErase() + "\x1b[H\x1b[2J")
	s.flush()
	s.sv.rec.Reset()
	if s.statusOn {
		s.applyRegion()
		s.drawStatus()
	}
	s.out.WriteString("\x1b[H")
	s.replay(sv)
	s.saveUse(dir, name)
	if sv.Host == s.host && sv.Dir != "" && sv.Dir != s.shellCwd() && !hasCtl(sv.Dir) {
		if dirReady(sv.Dir) {
			s.sendHidden("cd " + cshQuote(sv.Dir))
			return true
		}
		s.saveWarn("마지막 폴더 " + sv.Dir + " 이(가) 없거나 응답하지 않아 옮기지 않았습니다")
	}
	return false
}

// replay 는 저장한 줄과 구분선을 쓴다.
func (s *Session) replay(sv *Saved) {
	for _, l := range sv.Text {
		s.out.WriteString(l)
		s.out.WriteString("\x1b[0m\r\n")
	}
	s.out.WriteString(sv.divider() + "\r\n")
	if sv.Host != "" && sv.Host != s.host {
		s.saveSay("이 화면은 " + sv.Host + " 의 " + sv.Dir + " 에서 저장한 것입니다. 지금 서버는 " + s.host + " 입니다")
	}
}

// dirReady 는 폴더가 있는지 본다. 멈춘 NFS 에서 gosh 가 같이 멈추지 않게 2초만 기다린다.
func dirReady(d string) bool {
	ch := make(chan bool, 1)
	go func() {
		fi, err := os.Stat(d)
		ch <- err == nil && fi.IsDir() && unix.Access(d, unix.X_OK) == nil
	}()
	select {
	case ok := <-ch:
		return ok
	case <-time.After(2 * time.Second):
		return false
	}
}

// saveSideFile 은 이 안에서 실행한 gosh -r·gosh -save 가 남긴 요청을 처리한다. 셸에 명령을 보냈으면 true.
func (s *Session) saveSideFile() bool {
	b, ok := readRuntime("sess")
	if !ok {
		return false
	}
	f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
	if len(f) != 2 && !(len(f) == 1 && f[0] == "save") {
		return false
	}
	s.out.WriteString("\r\x1b[K")
	switch f[0] {
	case "save":
		s.saveCommand(f[1:], false)
	case "resume":
		if s.sv.rec == nil || s.sv.outer {
			s.resumeCommand(f[1:])
		} else if s.resumeInto(SavedDir(s.cfg.HistPath, false), f[1], false) {
			return true
		}
	}
	s.sendHidden("") // 프롬프트를 새로 받는다
	return true
}

// SendToParent 는 gosh 안에서 실행된 gosh -r·gosh -save 가 그 창의 gosh 에 요청을 남긴다.
func SendToParent(req string) error {
	p := ClientRuntimeFile("sess")
	os.Remove(p)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(req + "\n")
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

// ---------------- 새 버전으로 교체할 때 ----------------

// saveFD 는 화면을 넘길 메모리 파일이다 (넘기는 JSON 은 60KB 까지라 따로 둔다). 만들 수 없으면 0.
func (s *Session) saveFD() int {
	if s.sv.rec == nil {
		return 0
	}
	if s.sv.memfd == 0 {
		fd, err := unix.MemfdCreate("gosh-screen", unix.MFD_CLOEXEC)
		if err != nil || fd <= 2 {
			return 0 // 옛 커널
		}
		s.sv.memfd = fd
	}
	return s.sv.memfd
}

func (s *Session) saveFDClose() {
	if s.sv.memfd > 0 {
		unix.Close(s.sv.memfd)
		s.sv.memfd = 0
	}
}

// savePass 는 exec 직전에 화면을 메모리 파일에 적는다. 안 되면 비워 두고, 새 버전은 빈 화면부터 모은다.
func (s *Session) savePass() {
	defer func() { recover() }()
	if s.sv.memfd == 0 || s.sv.rec == nil {
		return
	}
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	if json.NewEncoder(z).Encode(s.sv.rec.State()) != nil || z.Close() != nil {
		return
	}
	unix.Ftruncate(s.sv.memfd, 0)
	if n, err := unix.Pwrite(s.sv.memfd, b.Bytes(), 0); err != nil || n != b.Len() {
		unix.Ftruncate(s.sv.memfd, 0)
	}
}

// saveTake 는 교체 뒤에 화면과 저장 이름을 이어받는다.
func (s *Session) saveTake(h *Handoff) {
	s.sv.outer = h.Outer
	s.sv.dir, s.sv.name, s.sv.tok, s.sv.wrote = h.SaveDir, h.SaveName, h.SaveTok, h.SaveName != ""
	if s.sv.rec == nil {
		s.sv.name = ""
		return
	}
	s.sv.rec = screen.New(h.Rows, h.Cols)
	// 화면을 못 받으면 프롬프트만 있는 화면으로 본다
	s.sv.rec.Write([]byte(strings.Repeat("\n", h.CurRow)))
	if h.RecFD > 2 {
		if st := readScreenFD(h.RecFD); st != nil && st.Rows == h.Rows && st.Cols == h.Cols {
			s.sv.rec = screen.Load(st)
		}
	}
	s.sv.rec.Clean()
}

func readScreenFD(fd int) (st *screen.State) {
	defer func() {
		if recover() != nil {
			st = nil
		}
	}()
	// 정말 우리가 만든 메모리 파일인지 이름으로 본다
	if l, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd)); err != nil || !strings.HasPrefix(l, "/memfd:gosh-screen") {
		return nil
	}
	f := os.NewFile(uintptr(fd), "gosh-screen")
	defer f.Close()
	z, err := gzip.NewReader(io.NewSectionReader(f, 0, 64<<20))
	if err != nil {
		return nil
	}
	st = &screen.State{}
	if json.NewDecoder(io.LimitReader(z, 64<<20)).Decode(st) != nil {
		return nil
	}
	return st
}

// SaveHelp 는 gosh -save 를 잘못 썼을 때의 안내다.
func SaveHelp() string { return fmt.Sprint(saveUsage) }

// resumeDir 는 gosh -r 로 시작할 때 하위 셸이 시작할 폴더다. 다른 서버에서 저장했거나 폴더를 쓸 수 없으면 "".
func (s *Session) resumeDir() string {
	r := s.cfg.Resume
	if r == nil || r.Host != s.host || !filepath.IsAbs(r.Dir) || !dirReady(r.Dir) {
		return ""
	}
	return r.Dir
}
