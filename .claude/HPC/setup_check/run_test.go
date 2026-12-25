package main

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// runHarness 는 임시 작업 경로(cwd)에서 가짜 의존성으로 runEntry 를 돌린다.
type runHarness struct {
	t        *testing.T
	dir      string // 작업 경로
	alive    bool
	yes      bool
	started  int
	picked   int
	asked    int
	shown    int
	userGot  string
	errBuf   bytes.Buffer
	startErr error
	lines    []string // askLine 이 차례로 돌려줄 입력(다 쓰면 입력 끝)
	prompts  []string // askLine 이 받은 질문
}

func newHarness(t *testing.T) *runHarness {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	if err := os.WriteFile("hosts.txt", []byte("ev01\nev02\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("new_setup.conf", []byte("# 시험\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &runHarness{t: t, dir: tmp}
}

func (h *runHarness) deps() runDeps {
	return runDeps{
		alive: func(string) bool { return h.alive },
		start: func(string) (int, error) {
			h.started++
			return 4242, h.startErr
		},
		pickUser: func(c config, u string) (string, error) {
			h.picked++
			h.userGot = u
			return "tester", nil
		},
		confirm: func(string) bool { h.asked++; return h.yes },
		askLine: func(p string) (string, bool) {
			h.prompts = append(h.prompts, p)
			if len(h.lines) == 0 {
				return "", false
			}
			l := h.lines[0]
			h.lines = h.lines[1:]
			return l, true
		},
		show: func(string) { h.shown++ },
		tty:  true,
		out:  &bytes.Buffer{},
		err:  &h.errBuf,
	}
}

func (h *runHarness) writeState(stage int, stopped bool) string {
	h.t.Helper()
	dir := stateDirFor("hosts.txt")
	st, err := newRunState("hosts.txt", "", "", "olduser")
	if err != nil {
		h.t.Fatal(err)
	}
	st.Stage, st.Stopped = stage, stopped
	if err := saveState(dir, st); err != nil {
		h.t.Fatal(err)
	}
	return dir
}

// (a) 상태 없음: 사용자 선택 → 상태 생성 → 워커 기동 → 화면
func TestRunCaseNew(t *testing.T) {
	h := newHarness(t)
	if code := runEntry("hosts.txt", "", "", "u1", h.deps()); code != 0 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	if h.picked != 1 || h.userGot != "u1" || h.started != 1 || h.asked != 0 || h.shown != 1 {
		t.Errorf("picked=%d user=%q started=%d asked=%d shown=%d", h.picked, h.userGot, h.started, h.asked, h.shown)
	}
	st, err := loadState(filepath.Join(h.dir, "hosts.txt_run"))
	if err != nil || st.User != "tester" || st.Stage != stageJudge || st.ConfPath != filepath.Join(h.dir, "new_setup.conf") {
		t.Errorf("상태: %v %+v", err, st)
	}
	if !strings.Contains(h.errBuf.String(), "설정 파일") && !strings.Contains(h.errBuf.String(), "워커 시작") {
		t.Errorf("안내 없음: %s", h.errBuf.String())
	}
}

func TestRunCaseNewErrors(t *testing.T) {
	h := newHarness(t)
	if code := runEntry("nohost.txt", "", "", "", h.deps()); code != 2 || h.started != 0 {
		t.Errorf("없는 호스트 파일: code=%d started=%d", code, h.started)
	}
	os.WriteFile("empty.txt", []byte("# 없음\n"), 0o644)
	if code := runEntry("empty.txt", "", "", "", h.deps()); code != 2 || h.started != 0 {
		t.Errorf("빈 호스트 파일: code=%d", code)
	}
	if code := runEntry("hosts.txt", "nope.conf", "", "", h.deps()); code != 2 || h.started != 0 {
		t.Errorf("없는 -c: code=%d", code)
	}
	if code := runEntry("hosts.txt", "", "nope.txt", "", h.deps()); code != 2 || h.started != 0 {
		t.Errorf("없는 -er: code=%d", code)
	}
	h.startErr = os.ErrPermission
	if code := runEntry("hosts.txt", "", "", "", h.deps()); code != 2 {
		t.Errorf("워커 기동 실패: code=%d", code)
	}
	if h.shown != 0 {
		t.Error("오류인데 화면을 보임")
	}
	// 깨진 상태 파일
	dir := stateDirFor("hosts.txt")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, stateFile), []byte("{깨짐"), 0o644)
	if code := runEntry("hosts.txt", "", "", "", h.deps()); code != 2 {
		t.Errorf("깨진 상태: code=%d", code)
	}
}

// (b) 워커 살아 있음: 화면만 붙고 user 는 다시 묻지 않는다(-user 가 다르면 알림)
func TestRunCaseAttach(t *testing.T) {
	h := newHarness(t)
	h.writeState(stageLoad, false)
	h.alive = true
	if code := runEntry("hosts.txt", "", "", "other", h.deps()); code != 0 {
		t.Fatal(code)
	}
	if h.started != 0 || h.picked != 0 || h.asked != 1 || h.shown != 1 { // tty 이므로 중복 실행 질문 1번(N)
		t.Errorf("started=%d picked=%d asked=%d shown=%d", h.started, h.picked, h.asked, h.shown)
	}
	if !strings.Contains(h.errBuf.String(), "-user 는 무시") || !strings.Contains(h.errBuf.String(), "olduser") {
		t.Errorf("-user 무시 알림이 없음: %s", h.errBuf.String())
	}
	if !strings.Contains(h.errBuf.String(), "다시 붙으려면") {
		t.Errorf("재접속 안내가 없음: %s", h.errBuf.String())
	}
}

// (c) 워커 없음 + 미완료: y 면 재기동, N 이면 마지막 상태만
func TestRunCaseResume(t *testing.T) {
	h := newHarness(t)
	h.writeState(stageLoad, false)
	h.yes = true
	if code := runEntry("hosts.txt", "", "", "", h.deps()); code != 0 {
		t.Fatal(code)
	}
	if h.asked != 1 || h.started != 1 || h.shown != 1 || h.picked != 0 {
		t.Errorf("y: asked=%d started=%d shown=%d picked=%d", h.asked, h.started, h.shown, h.picked)
	}
	h2 := newHarness(t)
	h2.writeState(stageFix, false)
	h2.yes = false
	if code := runEntry("hosts.txt", "", "", "", h2.deps()); code != 0 {
		t.Fatal(code)
	}
	if h2.asked != 1 || h2.started != 0 || h2.shown != 1 {
		t.Errorf("N: asked=%d started=%d shown=%d", h2.asked, h2.started, h2.shown)
	}
	if !strings.Contains(h2.errBuf.String(), "-new") {
		t.Errorf("처음부터 다시 하는 법 안내가 없음: %s", h2.errBuf.String())
	}
}

// (d) 완료·중지됨: 묻지 않고 결과 화면, 결과 파일 경로 안내
func TestRunCaseFinished(t *testing.T) {
	for _, tc := range []struct {
		stage   int
		stopped bool
	}{{stageFinish, false}, {stageLoad, true}} {
		h := newHarness(t)
		dir := h.writeState(tc.stage, tc.stopped)
		if code := runEntry("hosts.txt", "", "", "", h.deps()); code != 0 {
			t.Fatal(code)
		}
		if h.asked != 0 || h.started != 0 || h.shown != 1 {
			t.Errorf("stage=%d: asked=%d started=%d shown=%d", tc.stage, h.asked, h.started, h.shown)
		}
		if !strings.Contains(h.errBuf.String(), filepath.Join(dir, resultFile)) {
			t.Errorf("결과 파일 경로 안내가 없음: %s", h.errBuf.String())
		}
	}
}

// tty 가 아니면 화면 뒤 안내(재접속 방법 등)를 내지 않는다
func TestRunNonTTYNoFooter(t *testing.T) {
	h := newHarness(t)
	h.writeState(stageLoad, false)
	h.alive = true
	d := h.deps()
	d.tty = false
	runEntry("hosts.txt", "", "", "", d)
	if strings.Contains(h.errBuf.String(), "다시 붙으려면") {
		t.Errorf("tty 가 아닌데 안내를 냄: %s", h.errBuf.String())
	}
}

func TestPrintPlain(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageFix, false)
	var b bytes.Buffer
	printPlain(&b, dir, func(string) bool { return true })
	if !strings.Contains(b.String(), "단계: 2 설정수정") || !strings.Contains(b.String(), header) {
		t.Errorf("글 출력:\n%s", b.String())
	}
	b.Reset()
	printPlain(&b, filepath.Join(h.dir, "없음"), func(string) bool { return false })
	if !strings.Contains(b.String(), "상태를 읽을 수 없습니다") {
		t.Errorf("오류 출력: %s", b.String())
	}
}

// user 선택: USER_ROUTE 가 없으면 -user → $USER
func TestSelectUserFlagAndEnv(t *testing.T) {
	if u, err := selectUser(config{}, "kim"); err != nil || u != "kim" {
		t.Errorf("-user: %q %v", u, err)
	}
	old := os.Getenv("USER")
	defer os.Setenv("USER", old)
	os.Setenv("USER", "envuser")
	if u, err := selectUser(config{}, ""); err != nil || u != "envuser" {
		t.Errorf("$USER: %q %v", u, err)
	}
	os.Setenv("USER", "")
	if _, err := selectUser(config{}, ""); err == nil {
		t.Error("user 를 알 수 없으면 오류여야 함")
	}
}

// user 선택: USER_ROUTE 의 info_mn.sh / info.sh 를 stress_run.sh 처럼 쓴다
func TestUserFromRoute(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("리눅스에서만 시험")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 없음")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "info_mn.sh"), []byte("echo '1) kim'\necho '2) lee'\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "info.sh"), []byte("case $1 in 1) echo kim;; 2) echo '  lee  ';; esac\n"), 0o644)
	var out bytes.Buffer
	u, err := userFromRoute(dir, bufio.NewReader(strings.NewReader("2\n")), &out, &out)
	if err != nil || u != "lee" {
		t.Errorf("user=%q err=%v", u, err)
	}
	if !strings.Contains(out.String(), "1) kim") || !strings.Contains(out.String(), "Input Number: ") {
		t.Errorf("메뉴 출력: %q", out.String())
	}
	// 잘못된 번호 → 빈 값 → 오류
	if _, err := userFromRoute(dir, bufio.NewReader(strings.NewReader("9\n")), &out, &out); err == nil {
		t.Error("빈 user 는 오류여야 함")
	}
	// selectUser 는 USER_ROUTE 가 있으면 -user 보다 우선(여기서는 stdin 을 못 바꾸므로 경로 유무만 확인)
	if _, err := userFromRoute(filepath.Join(dir, "없음"), bufio.NewReader(strings.NewReader("")), &out, &out); err == nil {
		t.Error("없는 폴더는 오류여야 함")
	}
}

func TestLoadConfAndErrList(t *testing.T) {
	h := newHarness(t)
	_, p, err := loadConf("")
	if err != nil || p != filepath.Join(h.dir, "new_setup.conf") {
		t.Errorf("자동 탐색: %q %v", p, err)
	}
	os.WriteFile("x.conf", []byte("GOSSH=/bin/true\n"), 0o644)
	c, p, err := loadConf("x.conf")
	if err != nil || p != filepath.Join(h.dir, "x.conf") || c.Gossh != "/bin/true" {
		t.Errorf("-c: %q %v %+v", p, err, c)
	}
	if _, _, err := loadConf("nope.conf"); err == nil {
		t.Error("-c 가 없으면 오류")
	}
	if _, p, err := loadErrList(""); err != nil || p != "" {
		t.Errorf("error_list 없음: %q %v", p, err)
	}
	os.WriteFile("error_list.txt", []byte("ev01\t팬\n"), 0o644)
	n, p, err := loadErrList("")
	if err != nil || p != filepath.Join(h.dir, "error_list.txt") || n["ev01"] != "팬" {
		t.Errorf("자동: %q %v %v", p, err, n)
	}
	if _, _, err := loadErrList("nope.txt"); err == nil {
		t.Error("-er 가 없으면 오류")
	}
}

// -std: 새 작업을 -std 없이 시작할 때의 질문과 -std 처리
func (h *runHarness) writeStdFile(name, body string) string {
	h.t.Helper()
	p := filepath.Join(h.dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		h.t.Fatal(err)
	}
	return p
}

func (h *runHarness) stateStd() string {
	h.t.Helper()
	st, err := loadState(stateDirFor("hosts.txt"))
	if err != nil {
		h.t.Fatal(err)
	}
	return st.StdFile
}

func TestRunStdAskNo(t *testing.T) {
	h := newHarness(t)
	h.lines = []string{"x", "n"} // 알 수 없는 입력은 다시 묻는다
	if code := runEntry("hosts.txt", "", "", "", h.deps()); code != 0 || h.started != 1 {
		t.Fatalf("code=%d started=%d err=%s", code, h.started, h.errBuf.String())
	}
	if len(h.prompts) != 2 || !strings.Contains(h.errBuf.String(), "정상값 파일(-std)이 지정되지 않았습니다") {
		t.Errorf("질문 prompts=%v err=%s", h.prompts, h.errBuf.String())
	}
	if got := h.stateStd(); got != "" {
		t.Errorf("StdFile=%q", got)
	}
}

func TestRunStdAskYesRetry(t *testing.T) {
	h := newHarness(t)
	bad := h.writeStdFile("bad.txt", "ev01 4.18 MAYBE\n")
	good := h.writeStdFile("good.txt", "ev01 4.18.0-553.el8 ON\n")
	h.lines = []string{"y", bad, filepath.Join(h.dir, "없음.txt"), good}
	if code := runEntry("hosts.txt", "", "", "", h.deps()); code != 0 || h.started != 1 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	if got := h.stateStd(); got != good || !filepath.IsAbs(got) {
		t.Errorf("StdFile=%q want %q", got, good)
	}
	if strings.Count(h.errBuf.String(), "오류:") != 2 {
		t.Errorf("오류 안내 2번 기대: %s", h.errBuf.String())
	}
}

func TestRunStdAskYesEmpty(t *testing.T) {
	h := newHarness(t)
	h.lines = []string{"y", ""}
	if code := runEntry("hosts.txt", "", "", "", h.deps()); code != 0 || h.started != 1 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	if got := h.stateStd(); got != "" {
		t.Errorf("빈 입력인데 StdFile=%q", got)
	}
}

func TestRunStdNoTTYWarns(t *testing.T) {
	h := newHarness(t)
	d := h.deps()
	d.tty = false
	if code := runEntry("hosts.txt", "", "", "", d); code != 0 || h.started != 1 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	if len(h.prompts) != 0 || !strings.Contains(h.errBuf.String(), "경고: 정상값 파일(-std)이 지정되지 않아") {
		t.Errorf("tty 아님: prompts=%v err=%s", h.prompts, h.errBuf.String())
	}
	// -auto 도 같다
	d.auto = true
	d.fresh = true
	if code := runEntry("hosts.txt", "", "", "", d); code != 0 || len(h.prompts) != 0 {
		t.Errorf("auto: code=%d prompts=%v", code, h.prompts)
	}
}

func TestRunStdFlag(t *testing.T) {
	h := newHarness(t)
	h.writeStdFile("good.txt", "ev01 4.18.0-553.el8 ON\n")
	d := h.deps()
	d.std = "good.txt" // 상대경로 → 절대경로로 저장
	if code := runEntry("hosts.txt", "", "", "", d); code != 0 || h.started != 1 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	if got, want := h.stateStd(), filepath.Join(h.dir, "good.txt"); got != want {
		t.Errorf("StdFile=%q want %q", got, want)
	}
	if len(h.prompts) != 0 {
		t.Errorf("-std 를 줬는데 질문함: %v", h.prompts)
	}
}

func TestRunStdFlagBadFile(t *testing.T) {
	h := newHarness(t)
	h.writeStdFile("bad.txt", "ev01 4.18 MAYBE\n")
	for _, p := range []string{"bad.txt", "없음.txt"} {
		d := h.deps()
		d.std = p
		if code := runEntry("hosts.txt", "", "", "", d); code != 2 || h.started != 0 || h.picked != 0 {
			t.Errorf("%s: code=%d started=%d picked=%d", p, code, h.started, h.picked)
		}
	}
	if _, err := os.Stat(stateDirFor("hosts.txt")); err == nil {
		t.Error("상태 폴더가 만들어짐")
	}
	// -new 라도 오류면 이전 상태를 보관(이름 바꿈)하지 않는다
	dir := h.writeState(stageFix, true)
	d := h.deps()
	d.std, d.fresh = "bad.txt", true
	if code := runEntry("hosts.txt", "", "", "", d); code != 2 {
		t.Errorf("code=%d", code)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("이전 상태가 사라짐: %v", err)
	}
}

func TestRunStdReattachNoAsk(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageFix, false)
	h.alive = true
	if code := runEntry("hosts.txt", "", "", "", h.deps()); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if len(h.prompts) != 0 || strings.Contains(h.errBuf.String(), "정상값") || rejudgeRequested(dir) != true {
		t.Errorf("다시 붙기에서 질문/안내: prompts=%v err=%s", h.prompts, h.errBuf.String())
	}
	if _, ok := takeStdReq(dir); ok {
		t.Error("std.req 가 생김")
	}
}

func TestRunStdExistingAlive(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageFix, false)
	h.alive = true
	good := h.writeStdFile("good.txt", "ev01 4.18.0-553.el8 ON\n")
	d := h.deps()
	d.std = good
	if code := runEntry("hosts.txt", "", "", "", d); code != 0 || h.started != 0 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	if p, ok := takeStdReq(dir); !ok || p != good {
		t.Errorf("std.req=%q ok=%v", p, ok)
	}
	if !rejudgeRequested(dir) {
		t.Error("rejudge.req 없음")
	}
	if got := h.stateStd(); got != "" {
		t.Errorf("살아 있는 워커의 상태를 직접 씀: %q", got)
	}
	if len(h.prompts) != 0 {
		t.Errorf("질문함: %v", h.prompts)
	}
}

func TestRunStdExistingDead(t *testing.T) {
	h := newHarness(t)
	h.writeState(stageFix, true)
	good := h.writeStdFile("good.txt", "ev01 4.18.0-553.el8 ON\n")
	d := h.deps()
	d.std = good
	if code := runEntry("hosts.txt", "", "", "", d); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if got := h.stateStd(); got != good {
		t.Errorf("StdFile=%q want %q", got, good)
	}
	if len(h.prompts) != 0 {
		t.Errorf("질문함: %v", h.prompts)
	}
}

func TestStdReqRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, ok := takeStdReq(dir); ok {
		t.Fatal("없는데 있음")
	}
	if err := writeStdReq(dir, "/x/std.txt"); err != nil {
		t.Fatal(err)
	}
	if p, ok := takeStdReq(dir); !ok || p != "/x/std.txt" {
		t.Errorf("p=%q ok=%v", p, ok)
	}
	if _, ok := takeStdReq(dir); ok {
		t.Error("지워지지 않음")
	}
}

// 중복 실행 Y/N(워커가 살아 있는 작업을 다시 -run). 시험에서 sleep 이 호출될 때마다 센다.
func (h *runHarness) dupDeps(sleeps *int, dieAfter int) runDeps {
	d := h.deps()
	d.sleep = func(time.Duration) {
		*sleeps++
		if dieAfter > 0 && *sleeps >= dieAfter {
			h.alive = false
		}
	}
	return d
}

// 이 호스트파일의 .old-* 보관 폴더(없으면 "")
func oldStateDir(t *testing.T) string {
	t.Helper()
	m, err := filepath.Glob("hosts.txt_run.old-*")
	if err != nil || len(m) == 0 {
		return ""
	}
	return m[0]
}

// y: stop.req → 워커 종료 대기 → .old 보관 → 새 상태 → 워커 기동 → 화면. 사용자는 다시 묻지 않고 기존 것을 쓴다.
func TestRunDupYes(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageLoad, false)
	h.alive, h.yes = true, true
	sleeps := 0
	if code := runEntry("hosts.txt", "", "", "other", h.dupDeps(&sleeps, 3)); code != 0 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	if sleeps != 3 || h.asked != 1 || h.started != 1 || h.shown != 1 || h.picked != 0 {
		t.Errorf("sleeps=%d asked=%d started=%d shown=%d picked=%d", sleeps, h.asked, h.started, h.shown, h.picked)
	}
	old := oldStateDir(t)
	if old == "" {
		t.Fatal(".old 보관 폴더가 없음")
	}
	if _, err := os.Stat(filepath.Join(old, stopReqFile)); err != nil {
		t.Errorf("stop.req 가 보관본에 없음(중지 요청을 쓰지 않음): %v", err)
	}
	st, err := loadState(dir)
	if err != nil || st.User != "olduser" || st.Stage != stageJudge || st.Auto != nil {
		t.Errorf("새 상태: %v %+v", err, st)
	}
	if stopRequested(dir) {
		t.Error("새 상태 폴더에 stop.req 가 남음")
	}
	if !strings.Contains(h.errBuf.String(), "-user 는 무시") {
		t.Errorf("-user 무시 알림이 없음: %s", h.errBuf.String())
	}
}

// N: 기존 동작(재판정 요청 후 화면에 붙기). 중지 요청·보관 없음.
func TestRunDupNo(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageLoad, false)
	h.alive = true
	sleeps := 0
	if code := runEntry("hosts.txt", "", "", "", h.dupDeps(&sleeps, 0)); code != 0 {
		t.Fatal(code)
	}
	if h.asked != 1 || h.started != 0 || h.shown != 1 || sleeps != 0 || !rejudgeRequested(dir) || stopRequested(dir) || oldStateDir(t) != "" {
		t.Errorf("asked=%d started=%d shown=%d sleeps=%d rejudge=%v stop=%v old=%q", h.asked, h.started, h.shown, sleeps, rejudgeRequested(dir), stopRequested(dir), oldStateDir(t))
	}
}

// tty 가 아니면 묻지 않고 기존 동작
func TestRunDupNonTTYNoAsk(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageLoad, false)
	h.alive, h.yes = true, true
	d := h.deps()
	d.tty = false
	if code := runEntry("hosts.txt", "", "", "", d); code != 0 {
		t.Fatal(code)
	}
	if h.asked != 0 || h.started != 0 || h.shown != 1 || !rejudgeRequested(dir) || oldStateDir(t) != "" {
		t.Errorf("asked=%d started=%d shown=%d", h.asked, h.started, h.shown)
	}
}

// 120초 안에 안 멈추면 코드 2, 상태 폴더는 그대로(.old 없음), 새 작업 없음
func TestRunDupTimeout(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageLoad, false)
	h.alive, h.yes = true, true
	sleeps := 0
	if code := runEntry("hosts.txt", "", "", "", h.dupDeps(&sleeps, 0)); code != 2 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	if sleeps != stopWaitSecs || h.started != 0 || h.shown != 0 || oldStateDir(t) != "" {
		t.Errorf("sleeps=%d started=%d shown=%d old=%q", sleeps, h.started, h.shown, oldStateDir(t))
	}
	if st, err := loadState(dir); err != nil || st.User != "olduser" || st.Stage != stageLoad {
		t.Errorf("상태가 바뀜: %v %+v", err, st)
	}
	e := h.errBuf.String()
	if !strings.Contains(e, "120초 안에 멈추지 않았습니다") || !strings.Contains(e, "기다리는 중") {
		t.Errorf("안내: %s", e)
	}
}

// -auto 는 기존 작업이 -auto 였으면 유지하고, -std 는 안 주면 기존 것을 이어받는다
func TestRunDupInheritsAutoStd(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageLoad, false)
	good := h.writeStdFile("good.txt", "ev01 4.18.0-553.el8 ON\n")
	st, err := loadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	st.Auto, st.StdFile = &autoState{}, good
	if err := saveState(dir, st); err != nil {
		t.Fatal(err)
	}
	h.alive, h.yes = true, true
	sleeps := 0
	if code := runEntry("hosts.txt", "", "", "", h.dupDeps(&sleeps, 1)); code != 0 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	ns, err := loadState(dir)
	if err != nil || ns.Auto == nil || ns.StdFile != good || len(h.prompts) != 0 || h.started != 1 {
		t.Errorf("이어받기: %v %+v prompts=%v started=%d", err, ns, h.prompts, h.started)
	}
}

// 이번에 -auto/-std 를 줬으면 그것을 쓴다(기존 작업이 -auto 가 아니어도 -auto 로)
func TestRunDupFlagsWin(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageLoad, false)
	old := h.writeStdFile("old.txt", "ev01 4.18.0-553.el8 ON\n")
	cur := h.writeStdFile("new.txt", "ev02 4.18.0-553.el8 ON\n")
	st, _ := loadState(dir)
	st.StdFile = old
	if err := saveState(dir, st); err != nil {
		t.Fatal(err)
	}
	h.alive, h.yes = true, true
	sleeps := 0
	d := h.dupDeps(&sleeps, 1)
	d.auto, d.std = true, cur
	if code := runEntry("hosts.txt", "", "", "", d); code != 0 {
		t.Fatalf("code=%d err=%s", code, h.errBuf.String())
	}
	ns, err := loadState(dir)
	if err != nil || ns.Auto == nil || ns.StdFile != cur {
		t.Errorf("플래그 우선: %v %+v", err, ns)
	}
}

// -new 로 들어오면 질문 없이 기존처럼 거절(종료코드 2)
func TestRunDupFreshNoAsk(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageLoad, false)
	h.alive, h.yes = true, true
	d := h.deps()
	d.fresh = true
	if code := runEntry("hosts.txt", "", "", "", d); code != 2 || h.asked != 0 || oldStateDir(t) != "" || stopRequested(dir) {
		t.Errorf("code=%d asked=%d", code, h.asked)
	}
}
