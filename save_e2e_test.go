package main

// save_e2e_test.go — save 로 화면을 저장하고 gosh -r·resume 으로 다시 보기.

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gosh/internal/shell"
)

type saveEnv struct {
	home, dir string
	env       []string
}

func newSaveEnv(t *testing.T) *saveEnv {
	h := t.TempDir()
	return &saveEnv{home: buildHome(t), dir: filepath.Join(h, "sessions."+itoa(os.Geteuid())),
		env: []string{"HOME=" + h, "GOSH_HISTORY=" + filepath.Join(h, "hist")}}
}

func itoa(n int) string { return strconv.Itoa(n) }

func (e *saveEnv) start(t *testing.T, args ...string) *pterm {
	t.Helper()
	return startGoshArgs(t, e.home, 24, 100, args, e.env...)
}

// saved 는 저장본에 want 가 들어올 때까지 기다려 글자만 돌려준다.
func (e *saveEnv) saved(t *testing.T, name, want string) string {
	t.Helper()
	var got string
	for i := 0; i < 80; i++ {
		if s, err := shell.LoadSaved(e.dir, name); err == nil {
			got = strip([]byte(strings.Join(s.Text, "\n")))
			if strings.Contains(got, want) {
				return got
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("저장본 %s 에 %q 없음:\n%s", name, want, got)
	return ""
}

// closeWindow 는 터미널 창을 닫은 것과 같다.
func (p *pterm) closeWindow() {
	p.t.Helper()
	syscall.Kill(p.cmd.Process.Pid, syscall.SIGHUP)
	if _, ok := p.exitCode(8 * time.Second); !ok {
		p.t.Fatal("창을 닫았는데 gosh 가 끝나지 않음")
	}
}

func TestE2ESaveAndReopen(t *testing.T) {
	e := newSaveEnv(t)
	work := filepath.Join(t.TempDir(), "작업 폴더")
	os.Mkdir(work, 0755)
	p := e.start(t)
	p.run("echo before-save", "before-save")
	p.run("cd '"+work+"'", "")
	p.run("save 디스크점검", "으로 저장합니다")
	p.run(`printf '\033[1;31m빨강\033[0m 끝\n'`, "빨강 끝")
	p.run(`printf '10%%\r55%%\r100%%\n'`, "100%")
	p.run("echo long-"+strings.Repeat("0123456789", 15), "")
	if !p.waitFor("저장: 디스크점검", 2*time.Second) {
		t.Error("상태창에 저장 이름이 없음")
	}
	// 명령이 도는 중에 창이 닫혀도 마지막 화면까지 남는다
	p.send("echo last-line; sleep 30\r")
	p.waitFor("last-line\r\nlast", time.Second)
	p.pump(300 * time.Millisecond)
	p.closeWindow()

	got := e.saved(t, "디스크점검", "last-line")
	for _, w := range []string{"# echo before-save\nbefore-save\n", "빨강 끝\n", "\n100%\n", "long-" + strings.Repeat("0123456789", 15) + "\n"} {
		if !strings.Contains(got, w) {
			t.Errorf("저장본에 %q 없음:\n%s", w, got)
		}
	}
	for _, w := range []string{"10%", "한영", "F2 도구", "GOSH_INIT", "7766"} {
		if strings.Contains(got, w) && !strings.Contains(w, "10%") || w == "10%" && strings.Contains(got, "\n10%") {
			t.Errorf("저장본에 %q 이 있음:\n%s", w, got)
		}
	}
	for path, want := range map[string]os.FileMode{e.dir: 0700, filepath.Join(e.dir, "디스크점검.screen"): 0600} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s 권한: %v %v", path, fi.Mode(), err)
		}
	}

	q := e.start(t, "-r", "디스크점검")
	s := strip(q.out.Bytes())
	i, j := strings.Index(s, "last-line"), strings.Index(s, "까지의 화면")
	if i < 0 || j < i || !strings.Contains(s, "before-save") {
		t.Fatalf("지난 화면이 나오지 않음:\n%s", s)
	}
	if !bytes.Contains(q.out.Bytes(), []byte("\x1b[0;1;31m빨강")) {
		t.Error("색이 되살아나지 않음")
	}
	q.run("pwd", work)
	q.run("echo second-day", "second-day")
	q.send("exit\r")
	if c, ok := q.exitCode(5 * time.Second); !ok || c != 0 {
		t.Errorf("종료 코드 %d %v", c, ok)
	}
	got = e.saved(t, "디스크점검", "second-day")
	if !strings.Contains(got, "before-save") || strings.Count(got, "까지의 화면") != 1 {
		t.Errorf("이어 쓴 저장본:\n%s", got)
	}
}

func TestE2ESaveOnlyNamed(t *testing.T) {
	e := newSaveEnv(t)
	p := e.start(t)
	p.run("echo secret-xyz", "secret-xyz")
	p.run("save", "사용법: save 이름")
	p.run("save a/x", "쓸 수 있습니다")
	p.run("save -off", "저장하고 있지 않습니다")
	p.run("resume", "저장한 것이 없습니다")
	p.closeWindow()
	if ents, _ := os.ReadDir(e.dir); len(ents) != 0 {
		t.Errorf("이름을 붙이지 않았는데 파일이 생김: %v", ents)
	}
}

func TestE2ESaveOverwriteAndOff(t *testing.T) {
	e := newSaveEnv(t)
	p := e.start(t)
	p.run("echo AAA1", "AAA1")
	p.run("save work", "으로 저장합니다")
	e.saved(t, "work", "AAA1")
	p.run("save -off", "그만둡니다")
	p.run("echo AFTER-OFF", "AFTER-OFF")
	p.pump(500 * time.Millisecond)
	p.closeWindow()
	if got := e.saved(t, "work", "AAA1"); strings.Contains(got, "AFTER-OFF") {
		t.Error("그만둔 뒤에도 저장됨")
	}
	q := e.start(t)
	q.run("echo BBB2", "BBB2")
	q.run("save work", "덮어쓸까요")
	q.run("n", "취소했습니다")
	if got := e.saved(t, "work", "AAA1"); strings.Contains(got, "BBB2") {
		t.Error("취소했는데 덮어씀")
	}
	q.run("save work", "덮어쓸까요")
	q.run("y", "으로 저장합니다")
	if got := e.saved(t, "work", "BBB2"); strings.Contains(got, "AAA1") {
		t.Error("덮어쓰지 않고 섞임")
	}
	q.run("echo still-ok", "still-ok")
}

// 나중에 연 창이 저장을 이어받고, 먼저 창은 멈춘다. 지운 것은 되살아나지 않는다.
func TestE2ESaveTakeoverAndDelete(t *testing.T) {
	e := newSaveEnv(t)
	p := e.start(t)
	p.run("save both", "으로 저장합니다")
	p.run("echo from-first", "from-first")
	e.saved(t, "both", "from-first")
	q := e.start(t, "-r", "both")
	q.run("echo from-second", "from-second")
	e.saved(t, "both", "from-second")
	p.run("echo first-again", "first-again")
	if !p.waitFor("다른 창으로 넘어갔습니다", 6*time.Second) {
		t.Error("먼저 창이 멈추지 않음")
	}
	if got := e.saved(t, "both", "from-second"); strings.Contains(got, "first-again") {
		t.Error("먼저 창이 덮어씀")
	}
	os.Remove(filepath.Join(e.dir, "both.screen"))
	q.run("echo after-rm", "after-rm")
	if !q.waitFor("지워져 저장을 멈췄습니다", 6*time.Second) {
		t.Error("지운 것을 모름")
	}
	q.closeWindow()
	if _, err := os.Stat(filepath.Join(e.dir, "both.screen")); err == nil {
		t.Error("지운 저장본이 되살아남")
	}
}

// 서버에 진짜 save 명령이 있으면 가로채지 않고, gosh -save 로 쓸 수 있다.
func TestE2ESaveRealCommand(t *testing.T) {
	e := newSaveEnv(t)
	b := t.TempDir()
	os.WriteFile(filepath.Join(b, "save"), []byte("#!/bin/sh\necho REAL-SAVE \"$@\"\n"), 0755)
	e.env = append(e.env, "PATH="+b+":"+os.Getenv("PATH"))
	p := e.start(t)
	p.run("save abc", "REAL-SAVE abc")
	p.run("echo mark1", "mark1")
	p.run("gosh -save abc", "으로 저장합니다")
	e.saved(t, "abc", "mark1")
	p.run("alias resume 'echo REAL-RESUME'", "")
	p.run("resume", "REAL-RESUME")
}

func TestE2EResumeInside(t *testing.T) {
	e := newSaveEnv(t)
	d1 := t.TempDir()
	p := e.start(t)
	p.run("cd "+d1, "")
	p.run("echo in-one", "in-one")
	p.run("save one", "으로 저장합니다")
	p.run("save -off", "그만둡니다")
	p.closeWindow()

	q := e.start(t)
	q.run("echo in-two", "in-two")
	q.run("save two", "으로 저장합니다")
	m := q.mark()
	q.send("resume\r")
	if !q.waitFor2(m, "저장한 세션", 4*time.Second) {
		t.Fatalf("목록이 안 뜸:\n%s", q.since(m))
	}
	q.pump(200 * time.Millisecond)
	if s := q.since(m); !strings.Contains(s, "one") || !strings.Contains(s, "two") || !strings.Contains(s, "마지막 화면") {
		t.Errorf("목록:\n%s", s)
	}
	q.send("on")
	q.pump(200 * time.Millisecond)
	m = q.mark()
	q.send("\r")
	if !q.waitFor2(m, "까지의 화면", 4*time.Second) || !strings.Contains(q.since(m), "in-one") {
		t.Fatalf("고른 화면이 안 나옴:\n%s", q.since(m))
	}
	q.waitPrompt(m)
	q.pump(300 * time.Millisecond)
	q.run("pwd", d1)
	q.run("echo more-one", "more-one")
	if got := e.saved(t, "one", "more-one"); strings.Contains(got, "in-two") || !strings.Contains(got, "in-one") {
		t.Errorf("one 저장본:\n%s", got)
	}
	if got := e.saved(t, "two", "in-two"); strings.Contains(got, "more-one") {
		t.Errorf("two 저장본:\n%s", got)
	}
	// Esc 로 닫으면 아무 일도 없다
	m = q.mark()
	q.send("gosh -r\r")
	q.waitFor2(m, "저장한 세션", 4*time.Second)
	q.send("\x1b")
	q.waitPrompt(m)
	q.run("echo esc-ok", "esc-ok")
	// Del → y 로 지우기
	m = q.mark()
	q.send("resume\r")
	q.waitFor2(m, "저장한 세션", 4*time.Second)
	q.send("two")
	q.send("\x1b[3~")
	if !q.waitFor2(m, "지울까요", 2*time.Second) {
		t.Error("지울지 묻지 않음")
	}
	q.send("y")
	q.pump(200 * time.Millisecond)
	q.send("\x1b")
	q.pump(200 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(e.dir, "two.screen")); err == nil {
		t.Error("지워지지 않음")
	}
	q.run("echo end-ok", "end-ok")
}

// ssh 로 이어 간 원격 gosh 에서 친 save 는 바깥 창 전체를 저장한다.
func TestE2ESaveFromRemote(t *testing.T) {
	e := newSaveEnv(t)
	b := t.TempDir()
	// 가짜 ssh: 원격 명령을 새 환경에서 sh 로 실행
	os.WriteFile(filepath.Join(b, "ssh"), []byte(`#!/bin/sh
for a; do last=$a; done
last=$(printf %s "$last" | sed "s/ -remote / -nested /") # 진짜 ssh 와 달리 조상이 gosh 라서
exec env -i HOME="$HOME" PATH="$PATH" TERM=xterm-256color USER=tester LANG=C.UTF-8 SHELL=/bin/sh GOSH_SHELL="$GOSH_SHELL" GOSH_HISTORY="$HOME/remote-hist" /bin/sh -c "$last"
`), 0755)
	os.WriteFile(filepath.Join(e.home, "etc", "autostart.conf"), []byte("*\n"), 0644)
	defer os.Remove(filepath.Join(e.home, "etc", "autostart.conf"))
	e.env = append(e.env, "PATH="+b+":"+os.Getenv("PATH"))
	p := e.start(t)
	p.run("echo outer-line", "outer-line")
	m := p.mark()
	p.send("ssh somehost\r")
	if !p.waitFor2(m, "한영", 8*time.Second) {
		t.Fatalf("원격 gosh 가 안 뜸:\n%s", p.since(m))
	}
	p.pump(500 * time.Millisecond)
	p.run("echo remote-line", "remote-line")
	p.run("resume", "맨 바깥 창에서")
	p.run("save far", "으로 저장합니다")
	p.run("echo remote-two", "remote-two")
	p.pump(300 * time.Millisecond)
	p.closeWindow()
	got := e.saved(t, "far", "remote-two")
	if !strings.Contains(got, "outer-line") || !strings.Contains(got, "remote-line") || strings.Contains(got, "한영") {
		t.Errorf("저장본:\n%s", got)
	}
}

// 프로그램 출력이 저장 요청을 흉내 내도 저장이 시작되지 않는다.
func TestE2ESaveMarkerForged(t *testing.T) {
	e := newSaveEnv(t)
	p := e.start(t)
	p.run(`printf '\033]7766;S;evil\007x\n'`, "x")
	p.run("echo ok1", "ok1")
	p.closeWindow()
	if ents, _ := os.ReadDir(e.dir); len(ents) != 0 {
		t.Errorf("파일이 생김: %v", ents)
	}
}

func TestE2ESaveAltScreen(t *testing.T) {
	e := newSaveEnv(t)
	p := e.start(t)
	p.run("save alt", "으로 저장합니다")
	p.run(`printf 'top\n\033[?1049h\033[2J\033[Hvim-body\033[?1049lbottom\n'`, "bottom")
	p.run("clear", "")
	p.run("echo after-clear", "after-clear")
	got := e.saved(t, "alt", "after-clear")
	if strings.Contains(got, "\nvim-body") {
		t.Errorf("전체 화면 내용이 저장됨:\n%s", got)
	}
}

// 새 버전으로 바꿔도 저장 이름과 지금까지의 화면이 이어진다. 기능이 없는 예전 버전에서 바꿔도 셸은 그대로다.
func TestE2ESaveAcrossUpgrade(t *testing.T) {
	home, tmp, install := upHome(t)
	e := newSaveEnv(t)
	e.home = home
	e.env = append(e.env, "TMPDIR="+tmp)
	p := e.start(t)
	p.run("echo named-before", "named-before")
	p.run("seq 1 60", "60")
	p.run("save up1", "으로 저장합니다")
	q := e.start(t)
	q.run("echo unnamed-before", "unnamed-before")
	install("8.0.2")
	for _, s := range []*pterm{p, q} {
		s.pump(300 * time.Millisecond)
		s.cmd.Process.Signal(syscall.SIGUSR1)
		waitMarker(t, tmp, s.cmd.Process.Pid, "version=8.0.2", 8*time.Second, s)
		s.pump(300 * time.Millisecond)
	}
	p.run("echo named-after", "named-after")
	q.run("save up2", "으로 저장합니다")
	q.run("echo unnamed-after", "unnamed-after")
	got := e.saved(t, "up1", "named-after")
	if !strings.Contains(got, "named-before\n") || !strings.Contains(got, "\n1\n2\n3\n") || strings.Count(got, "\n60\n") != 1 || strings.Contains(got, "한영") {
		t.Errorf("up1:\n%s", got)
	}
	if got = e.saved(t, "up2", "unnamed-after"); !strings.Contains(got, "unnamed-before\n") || strings.Count(got, "echo unnamed-before") != 1 {
		t.Errorf("up2:\n%s", got)
	}
}
