package main

// e2e_test.go — 실제 tcsh 위에서 gosh 를 PTY 로 띄워 기능을 확인한다.
// tcsh 가 없거나 -short 이면 건너뛴다.  실행: go test -mod=vendor -run E2E -v .

import (
	"gosh/internal/rundir"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?<>=]*[ -/]*[@-~]|\x1b\][^\x07]*(\x07|\x1b\\)|\x1b[()][0-9A-B]|\x1b[78=>c]`)

func strip(b []byte) string { return ansiRe.ReplaceAllString(string(b), "") }

var e2eHome string

// buildHome 는 시험용 <GOSH_HOME> 을 만든다 (bin/gosh + 링크 + etc).
func buildHome(t *testing.T) string {
	t.Helper()
	if e2eHome != "" {
		return e2eHome
	}
	if testing.Short() {
		t.Skip("short 모드")
	}
	if _, err := exec.LookPath("tcsh"); err != nil {
		t.Skip("tcsh 없음")
	}
	dir, err := os.MkdirTemp("", "gosh-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"bin", "etc", "var"} {
		os.MkdirAll(filepath.Join(dir, d), 0755)
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(dir, "bin", "gosh"), ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, f := range []string{"gosh.csh", "vimrc", "help.txt"} {
		b, err := os.ReadFile(filepath.Join("share", "etc", f))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, "etc", f), b, 0644)
	}
	for _, n := range []string{"ipinfo", "unzi", "hl"} {
		os.Symlink("gosh", filepath.Join(dir, "bin", n))
	}
	e2eHome = dir
	return dir
}

type pterm struct {
	t    *testing.T
	m    *os.File
	cmd  *exec.Cmd
	out  bytes.Buffer
	done chan struct{}
	data chan []byte
}

func startGosh(t *testing.T, rows, cols int, extraEnv ...string) *pterm {
	t.Helper()
	return startGoshAt(t, buildHome(t), rows, cols, extraEnv...)
}

func startGoshAt(t *testing.T, home string, rows, cols int, extraEnv ...string) *pterm {
	t.Helper()
	return startGoshArgs(t, home, rows, cols, nil, extraEnv...)
}

func startGoshArgs(t *testing.T, home string, rows, cols int, args []string, extraEnv ...string) *pterm {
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
	unix.IoctlSetWinsize(int(sl.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)})
	hdir := t.TempDir()
	cmd := exec.Command(filepath.Join(home, "bin", "gosh"), args...)
	cmd.Dir = hdir
	cmd.Env = append([]string{"HOME=" + hdir, "SHELL=/bin/tcsh", "TERM=xterm-256color", "PATH=" + os.Getenv("PATH"),
		"GOSH_SHELL=" + mustLook("tcsh"), "GOSH_HISTORY=" + filepath.Join(hdir, "hist"), "LANG=C.UTF-8", "USER=tester"}, extraEnv...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = sl, sl, sl
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sl.Close()
	p := &pterm{t: t, m: m, cmd: cmd, done: make(chan struct{}), data: make(chan []byte, 256)}
	go func() {
		buf := make([]byte, 32768)
		for {
			n, err := m.Read(buf)
			if n > 0 {
				p.data <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				close(p.data)
				return
			}
		}
	}()
	go func() { cmd.Wait(); close(p.done) }()
	t.Cleanup(func() { cmd.Process.Kill(); m.Close() })
	if !p.waitPrompt(0) {
		t.Fatalf("프롬프트가 나오지 않음:\n%q", p.out.String())
	}
	p.pump(150 * time.Millisecond)
	return p
}

func mustLook(n string) string {
	p, _ := exec.LookPath(n)
	return p
}

func (p *pterm) pump(d time.Duration) {
	end := time.After(d)
	for {
		select {
		case b, ok := <-p.data:
			if !ok {
				return
			}
			p.out.Write(b)
		case <-end:
			return
		}
	}
}

func (p *pterm) waitFor(s string, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if strings.Contains(strip(p.out.Bytes()), s) {
			return true
		}
		p.pump(50 * time.Millisecond)
	}
	return strings.Contains(strip(p.out.Bytes()), s)
}

// since 는 표시 이후 출력만 본다.
func (p *pterm) mark() int { return p.out.Len() }
func (p *pterm) since(m int) string {
	return strip(p.out.Bytes()[m:])
}

func (p *pterm) send(s string) {
	p.m.Write([]byte(s))
	p.pump(60 * time.Millisecond)
}

func (p *pterm) run(cmdline string, want string) string {
	p.t.Helper()
	m := p.mark()
	p.send(cmdline + "\r")
	if !p.waitFor2(m, want, 4*time.Second) {
		p.t.Fatalf("%q 실행 결과에 %q 없음:\n%s", cmdline, want, p.since(m))
	}
	p.pump(150 * time.Millisecond)
	return p.since(m)
}

func (p *pterm) waitFor2(m int, s string, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if strings.Contains(p.since(m), s) {
			return true
		}
		p.pump(50 * time.Millisecond)
	}
	return false
}

// waitPrompt 는 다음 프롬프트(root "# ", 일반 사용자 "> ")를 기다린다.
func (p *pterm) waitPrompt(m int) bool {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s := p.since(m)
		if strings.Contains(s, "# ") || strings.Contains(s, "> ") || strings.Contains(s, "% ") {
			return true
		}
		p.pump(50 * time.Millisecond)
	}
	return false
}

func (p *pterm) exitCode(d time.Duration) (int, bool) {
	select {
	case <-p.done:
		return p.cmd.ProcessState.ExitCode(), true
	case <-time.After(d):
		return -1, false
	}
}

func TestE2EBasic(t *testing.T) {
	p := startGosh(t, 24, 100)
	if strings.Contains(strip(p.out.Bytes()), "gosh.csh") {
		t.Errorf("초기화 명령 에코가 보임:\n%s", strip(p.out.Bytes()))
	}
	if !bytes.Contains(p.out.Bytes(), []byte("\x1b[1;23r")) {
		t.Errorf("상태바 스크롤 영역(DECSTBM) 설정 없음")
	}
	out := p.run("stty size", "23 100")
	_ = out
	out = p.run("echo hello-gosh", "hello-gosh")
	if strings.Contains(out, "echo hello-gosh\r\necho hello-gosh") {
		t.Errorf("입력 줄이 두 번 보임(에코 거르기 실패):\n%s", out)
	}
	p.run("export GFOO=bar1", "setenv GFOO")
	p.run("echo $GFOO", "bar1")
	// unset 은 csh 그대로(셸 변수만) 두고, 환경변수는 unsetenv 하라고 안내만 한다
	p.run("unset GFOO", "unsetenv GFOO")
	p.run("echo $GFOO", "bar1")
	p.run("unsetenv GFOO", "")
	p.run("echo $(echo sub)-ok 2>&1", "sub-ok")
	p.run("X=5", "set X")
	p.run("echo x=$X", "x=5")
	p.run(`:b echo "bash:$BASH_VERSION" | cut -c1-5`, "bash:")
	p.run("setenv C_OK yes; echo $C_OK", "yes")
	p.send("exit 3\r")
	code, ok := p.exitCode(3 * time.Second)
	if !ok || code != 3 {
		t.Fatalf("종료 코드 %d (끝남=%v), 3 이어야 함", code, ok)
	}
	if s := strip(p.out.Bytes()); strings.Contains(s[strings.LastIndex(s, "exit 3"):], "exit\r\n") {
		t.Errorf("exit 뒤 tcsh 의 'exit' 출력이 보임")
	}
}

func TestE2EHighlightAndRedirect(t *testing.T) {
	p := startGosh(t, 24, 100)
	d1, d2 := t.TempDir(), t.TempDir()
	os.Mkdir(filepath.Join(d1, "auto_setup"), 0755)
	os.Mkdir(filepath.Join(d2, "auto_setup"), 0755)
	os.WriteFile(filepath.Join(d1, "run.sh"), []byte("echo"), 0755)
	dirBadge := "\x1b[1;97;44m"
	p.run("cd "+d1, "")
	m0 := p.mark()
	p.run("hl auto_setup run.sh", "지금 디렉토리에서")
	if raw := p.out.Bytes()[m0:]; !bytes.Contains(raw, []byte(dirBadge+"auto_setup")) || !bytes.Contains(raw, []byte("\x1b[1;30;102mrun.sh")) {
		t.Errorf("hl 목록 색이 종류별이 아님: %q", raw)
	}
	// 입력 줄 표시는 빼고, Enter 뒤 실행 출력만 본다
	hit := func(cmd, want string) bool {
		p.send(cmd)
		p.pump(150 * time.Millisecond)
		m := p.mark()
		p.send("\r")
		p.waitFor2(m, want, 3*time.Second)
		p.pump(200 * time.Millisecond)
		raw := p.out.Bytes()[m:]
		i := bytes.Index(raw, []byte(dirBadge))
		return i >= 0 && bytes.Contains(raw[i:], []byte("auto_setup\x1b[0m"))
	}
	if !hit("echo auto_setup ok1", "ok1") {
		t.Errorf("지정한 디렉토리에서 강조 안 됨")
	}
	if hit("echo "+d2+"/auto_setup ok2", "ok2") {
		t.Errorf("다른 경로의 같은 이름이 강조됨")
	}
	if !hit("echo "+d1+"/auto_setup ok3", "ok3") {
		t.Errorf("절대 경로가 강조 안 됨")
	}
	if !hit("printf 'x\\tauto_setup ok6\\n'", "ok6") {
		t.Errorf("탭 뒤 이름이 강조 안 됨")
	}
	if !hit("echo first; echo auto_setup ok7", "ok7") {
		t.Errorf("줄 첫머리 이름이 강조 안 됨")
	}
	if hit("ls "+d2+"; echo ok8", "ok8") {
		t.Errorf("다른 디렉토리 목록의 같은 이름이 강조됨")
	}
	if !hit("ls; echo ok9", "ok9") {
		t.Errorf("지금 디렉토리 목록에서 강조 안 됨")
	}
	if hit("echo auto_setup_old ok4", "ok4") {
		t.Errorf("이름 일부가 강조됨")
	}
	p.run("cd "+d2, "")
	if hit("echo auto_setup ok5", "ok5") {
		t.Errorf("다른 디렉토리에서 이름만으로 강조됨")
	}
	if strings.Contains(p.since(0), "hl:") && strings.Contains(p.since(0), " hl: ") {
		t.Errorf("상태바에 hl 이 보임")
	}
	f := filepath.Join(t.TempDir(), "o.txt")
	p.run("cd "+d1, "")
	p.run("echo auto_setup > "+f+"; cat "+f+" | wc -c", "11")
	b, _ := os.ReadFile(f)
	if string(b) != "auto_setup\n" {
		t.Errorf("리다이렉션 파일에 제어 문자가 들어감: %q", b)
	}
	// 파이프 필터: 파일이면 색 없음
	p.run("echo aa node01 | hl node01 > "+f+"; echo done", "done")
	b, _ = os.ReadFile(f)
	if string(b) != "aa node01\n" {
		t.Errorf("hl 필터가 파일에 색을 넣음: %q", b)
	}
	p.run("hl -c", "강조 없음")
}

// hl 로 지정한 항목은 화면에 바로 나오는 ls 위에 한 줄로 먼저 보인다. ls 출력·파이프·파일은 그대로
func TestE2EHlLsHeader(t *testing.T) {
	p := startGosh(t, 24, 100)
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "auto_setup"), 0755)
	os.WriteFile(filepath.Join(d, "run.sh"), []byte("echo"), 0755)
	os.WriteFile(filepath.Join(d, "zz.txt"), []byte("x"), 0644)
	p.run("cd "+d, "")
	p.run("hl auto_setup run.sh", "지금 디렉토리에서")
	out := p.run("ls", "zz.txt")
	if !strings.Contains(out, "★ hl: auto_setup  run.sh") {
		t.Errorf("ls 위에 hl 줄이 없음: %q", out)
	}
	if i, j := strings.Index(out, "★ hl:"), strings.Index(out, "zz.txt"); i < 0 || i > j {
		t.Errorf("hl 줄이 ls 출력보다 앞이 아님: %q", out)
	}
	out = p.run("ls -l", "zz.txt")
	if !strings.Contains(out, "★ hl:") {
		t.Errorf("ls -l 위에 hl 줄이 없음: %q", out)
	}
	out = p.run("ls "+d, "zz.txt")
	if !strings.Contains(out, "★ hl:") {
		t.Errorf("ls 폴더 위에 hl 줄이 없음: %q", out)
	}
	out = p.run("ls / ; echo ok1", "ok1")
	if strings.Contains(out, "★ hl:") {
		t.Errorf("여러 명령인데 hl 줄이 나옴: %q", out)
	}
	out = p.run("ls | cat", "zz.txt")
	if strings.Contains(out, "★ hl:") {
		t.Errorf("파이프인데 hl 줄이 나옴: %q", out)
	}
	f := filepath.Join(t.TempDir(), "o.txt")
	p.run("ls > "+f+"; echo ok2", "ok2")
	if b, _ := os.ReadFile(f); strings.Contains(string(b), "hl") || strings.Contains(string(b), "\x1b") {
		t.Errorf("파일에 hl 줄이나 제어 문자가 들어감: %q", b)
	}
	out = p.run("ls /tmp >& /dev/null; echo ok3", "ok3")
	if strings.Contains(out, "★ hl:") {
		t.Errorf("다른 폴더인데 hl 줄이 나옴: %q", out)
	}
	p.run("cd /", "")
	out = p.run("ls", "")
	if strings.Contains(out, "★ hl:") {
		t.Errorf("hl 항목이 없는 폴더에서 hl 줄이 나옴: %q", out)
	}
}

// hl 지정 목록은 exit 뒤 다시 들어와도 남아 있고, 다른 창에서 바꾼 것도 다음 프롬프트에 반영된다
func TestE2EHlPersist(t *testing.T) {
	home := buildHome(t)
	shared := t.TempDir()
	env := "GOSH_HISTORY=" + filepath.Join(shared, "hist")
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "auto_setup"), 0755)
	p := startGoshAt(t, home, 24, 100, env)
	p.run("cd "+d, "")
	p.run("hl auto_setup", "지금 디렉토리에서")
	// 같은 기록 폴더를 쓰는 두 번째 창
	q := startGoshAt(t, home, 24, 100, env)
	out := q.run("hl", "auto_setup")
	if !strings.Contains(out, filepath.Join(d, "auto_setup")) {
		t.Errorf("다른 창에서 hl 목록이 안 보임: %q", out)
	}
	p.send("exit\r")
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("exit 안 됨")
	}
	b, err := os.ReadFile(filepath.Join(shared, "hl.tester"))
	if err != nil || !strings.Contains(string(b), "path\t"+filepath.Join(d, "auto_setup")) {
		t.Fatalf("hl 저장 파일이 없거나 내용이 다름: %v %q", err, b)
	}
	r := startGoshAt(t, home, 24, 100, env)
	out = r.run("hl", "auto_setup")
	if !strings.Contains(out, filepath.Join(d, "auto_setup")) {
		t.Errorf("exit 뒤 다시 들어오니 hl 이 사라짐: %q", out)
	}
	r.run("cd "+d, "")
	if out = r.run("ls", "auto_setup"); !strings.Contains(out, "★ hl: auto_setup") {
		t.Errorf("다시 들어온 뒤 ls 위 hl 줄이 없음: %q", out)
	}
	// 지우기도 다른 창에 반영
	r.run("hl -c", "강조 없음")
	if out = q.run("hl", ""); !strings.Contains(out, "강조 없음") {
		t.Errorf("다른 창에서 지운 hl 이 남아 있음: %q", out)
	}
	// v1.8.2: 프롬프트가 이미 떠 있는 창도 다른 창(다른 서버)에서 지정한 hl 을 바로 다음 명령부터 반영
	q.run("cd "+d, "")
	r.run("hl auto_setup", "지금 디렉토리에서")
	if out = q.run("ls", "auto_setup"); !strings.Contains(out, "★ hl: auto_setup") {
		t.Errorf("떠 있던 창의 첫 ls 에 다른 창 hl 이 안 보임: %q", out)
	}
}

func TestE2EGuard(t *testing.T) {
	p := startGosh(t, 24, 100, "GOSH_GUARD=all")
	m := p.mark()
	p.send("mkfs.goshtest /dev/null-x\r")
	if !p.waitFor2(m, "[GUARD]", 3*time.Second) {
		t.Fatalf("가드가 뜨지 않음: %s", p.since(m))
	}
	p.run("no", "취소했습니다")
	m = p.mark()
	p.send("mkfs.goshtest /dev/null-x\r")
	p.waitFor2(m, "[GUARD]", 3*time.Second)
	p.run("yes", "yes 뒤에 실행할 명령")
	p.run("\x15yes mkfs.goshtest /dev/other", "실행하려는 명령과 다릅니다")
	p.run("\x15yes   mkfs.goshtest    /dev/null-x", "mkfs.goshtest: Command not found")
	// 스크립트 안의 명령은 막지 않는다
	sc := filepath.Join(t.TempDir(), "s.sh")
	os.WriteFile(sc, []byte("#!/bin/sh\necho mkfs.inside-script\n"), 0755)
	out := p.run("sh "+sc, "mkfs.inside-script")
	if strings.Contains(out, "[GUARD]") {
		t.Errorf("스크립트 실행을 가드가 막음")
	}
}

func TestE2EHangulAndIME(t *testing.T) {
	p := startGosh(t, 24, 100)
	p.send("echo ")
	p.send("\x00") // Ctrl+Space
	p.send("gksrmf")
	p.send("\x00")
	out := p.run("", "한글")
	if !strings.Contains(out, "한글") {
		t.Fatal(out)
	}
	m := p.mark()
	p.send("echo 시스템")
	p.pump(200 * time.Millisecond)
	if !strings.Contains(p.since(m), "IME:SYS") {
		t.Errorf("IME:SYS 배지 없음: %s", p.since(m))
	}
	p.run("", "시스템")
}

func TestE2EPasteAndTypeahead(t *testing.T) {
	p := startGosh(t, 24, 100)
	m := p.mark()
	p.send("\x1b[200~echo p-one\necho p-two\nec\x1b[201~")
	if !p.waitFor2(m, "3줄을 붙여넣었습니다", 2*time.Second) {
		t.Fatalf("여러 줄 붙여넣기 확인 창이 없음: %s", p.since(m))
	}
	p.pump(200 * time.Millisecond)
	if strings.Contains(p.since(m), "\np-one\r\n") {
		t.Fatalf("확인 전에 실행됨: %s", p.since(m))
	}
	p.send("y")
	if !p.waitFor2(m, "p-two\r\n", 3*time.Second) {
		t.Fatalf("y 뒤 붙여넣은 둘째 줄이 실행되지 않음: %s", p.since(m))
	}
	p.send("ho p-three\r")
	if !p.waitFor2(m, "p-three\r\n", 3*time.Second) {
		t.Fatalf("남은 조각이 편집기에 남지 않음: %s", p.since(m))
	}
	p.pump(200 * time.Millisecond)
	m = p.mark()
	p.send("sleep 0.6; echo slept\r")
	time.Sleep(150 * time.Millisecond)
	p.send("echo ahead")
	p.waitFor2(m, "slept", 3*time.Second)
	p.pump(400 * time.Millisecond)
	p.send("\r")
	if !p.waitFor2(m, "ahead\r\n", 3*time.Second) {
		t.Fatalf("미리 친 명령이 실행되지 않음: %s", p.since(m))
	}
	p.pump(200 * time.Millisecond)
	if strings.Contains(p.since(m), "aheadecho") {
		t.Errorf("미리 친 글자가 두 번 들어감: %s", p.since(m))
	}
}

// 붙여넣기 안전장치: 여러 줄은 묻고, 취소가 기본, 한 줄 + 줄바꿈은 Enter 를 기다린다
func TestE2EPasteGuard(t *testing.T) {
	p := startGosh(t, 24, 100)
	// Esc 취소: 아무것도 실행하지 않음
	m := p.mark()
	p.send("\x1b[200~echo nope-1\necho nope-2\n\x1b[201~")
	if !p.waitFor2(m, "2줄을 붙여넣었습니다", 2*time.Second) {
		t.Fatalf("확인 창 없음: %s", p.since(m))
	}
	p.send("\x1b")
	p.pump(300 * time.Millisecond)
	if !strings.Contains(p.since(m), "취소했습니다") || strings.Contains(p.since(m), "\nnope-1\r\n") {
		t.Fatalf("Esc 취소가 안 됨: %s", p.since(m))
	}
	// Enter 도 취소 (실수로 누른 Enter 가 실행하지 않게)
	m = p.mark()
	p.send("\x1b[200~echo nope-3\necho nope-4\x1b[201~")
	p.waitFor2(m, "붙여넣었습니다", 2*time.Second)
	p.send("\r")
	p.pump(300 * time.Millisecond)
	if strings.Contains(p.since(m), "\nnope-3\r\n") {
		t.Fatalf("Enter 로 실행됨: %s", p.since(m))
	}
	// e: 탭·줄바꿈을 공백으로 한 줄에 합쳐 입력줄에 (실행은 Enter)
	m = p.mark()
	p.send("echo ")
	p.send("\x1b[200~host-a\thost-b\r\nhost-c\r\n\x1b[201~")
	if !p.waitFor2(m, "엑셀", 2*time.Second) {
		t.Errorf("탭 있는 붙여넣기에 표 안내가 없음: %s", p.since(m))
	}
	p.send("e")
	p.pump(200 * time.Millisecond)
	if strings.Contains(p.since(m), "\nhost-a host-b host-c\r\n") {
		t.Fatalf("e 뒤 Enter 없이 실행됨: %s", p.since(m))
	}
	p.run("", "host-a host-b host-c\r\n")
	// 한 줄 + 끝 줄바꿈: 입력줄에만, Enter 로 실행
	m = p.mark()
	p.send("\x1b[200~echo single-x\n\x1b[201~")
	p.pump(300 * time.Millisecond)
	if strings.Contains(p.since(m), "\nsingle-x\r\n") {
		t.Fatalf("한 줄 붙여넣기가 바로 실행됨: %s", p.since(m))
	}
	p.run("", "single-x\r\n")
	// 붙여넣기 표시 없이 한 번에 몰려 온 여러 줄도 붙여넣기로 봄
	m = p.mark()
	p.send("echo raw-a\necho raw-b\n")
	if !p.waitFor2(m, "2줄을 붙여넣었습니다", 2*time.Second) {
		t.Fatalf("표시 없는 여러 줄을 못 알아챔: %s", p.since(m))
	}
	p.send("n")
	p.pump(300 * time.Millisecond)
	if strings.Contains(p.since(m), "\nraw-a\r\n") {
		t.Fatalf("n 인데 실행됨: %s", p.since(m))
	}
	// 실행 중 붙여넣기: 묻고, 버리면 나중에도 실행되지 않음
	m = p.mark()
	p.send("sleep 0.8\r")
	time.Sleep(200 * time.Millisecond)
	p.send("echo run-a\necho run-b\n")
	p.pump(200 * time.Millisecond)
	if !strings.Contains(p.out.String()[m:], "실행 중에 2줄을 붙여넣었습니다") {
		t.Errorf("실행 중 붙여넣기 안내 없음: %q", p.out.String()[m:])
	}
	p.send("n")
	p.pump(1200 * time.Millisecond)
	if strings.Contains(p.since(m), "\nrun-a\r\n") {
		t.Fatalf("버린 붙여넣기가 실행됨: %s", p.since(m))
	}
	p.run("echo still-ok", "still-ok\r\n")
	// 위험 명령은 y 뒤에도 가드 확인 (일반 사용자는 GOSH 가드 all 일 때)
}

// 붙여넣기를 y 로 실행해도 위험 명령은 가드가 한 번 더 묻는다
func TestE2EPasteGuardDanger(t *testing.T) {
	// 안전: 진짜 shutdown 이 아니라 글자만 찍는 가짜 명령을 PATH 맨 앞에 둔다
	fake := t.TempDir()
	os.WriteFile(filepath.Join(fake, "shutdown"), []byte("#!/bin/sh\necho FAKE-SHUTDOWN-RAN\n"), 0755)
	p := startGosh(t, 24, 100, "GOSH_GUARD=all", "PATH="+fake+":"+os.Getenv("PATH"))
	p.run("which shutdown", fake)
	m := p.mark()
	p.send("\x1b[200~echo safe-1\nshutdown -h now\necho after-2\n\x1b[201~")
	p.waitFor2(m, "3줄을 붙여넣었습니다", 2*time.Second)
	p.send("y")
	if !p.waitFor2(m, "[GUARD]", 3*time.Second) {
		t.Fatalf("y 뒤 위험 명령 가드가 없음: %s", p.since(m))
	}
	if strings.Count(p.since(m), "safe-1\r\n") < 2 { // 미리보기 1번 + 실행 결과
		t.Errorf("앞 줄이 실행되지 않음: %s", p.since(m))
	}
	p.send("\x1b")
	p.pump(400 * time.Millisecond)
	if strings.Contains(p.since(m), "\nafter-2\r\n") || strings.Contains(p.since(m), "FAKE-SHUTDOWN-RAN") {
		t.Fatalf("가드 취소 뒤 실행됨: %s", p.since(m))
	}
}

// csh·tcsh 기존 사용감: 배열 개수, unset, Esc 두 번 완성, 줄 끝 Ctrl+D 목록, ↑ 순서, 대소문자 무시 완성
func TestE2ECshCompat(t *testing.T) {
	p := startGosh(t, 24, 100, "GOSH_KEEP_ENV_X=1")
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "alpha.conf"), nil, 0644)
	os.WriteFile(filepath.Join(d, "alpine.txt"), nil, 0644)
	os.WriteFile(filepath.Join(d, "Documents-list"), nil, 0644)
	p.run("cd "+d, "")
	// 1) ${#배열} 은 csh 가 처리 (bash 로 넘기지 않음)
	p.run("set arr=(a b c)", "")
	out := p.run("echo cnt-${#arr}", "cnt-")
	if !strings.Contains(out, "cnt-3") || strings.Contains(out, "[bridge]") {
		t.Errorf("${#arr} 가 csh 로 처리되지 않음: %s", out)
	}
	// 2) unset 은 셸 변수만, 환경변수는 남는다 (안내 한 줄)
	p.run("setenv GOSH_KEEP_ENV_X envval; set GOSH_KEEP_ENV_X=shval", "")
	out = p.run("unset GOSH_KEEP_ENV_X", "unsetenv")
	if strings.Contains(out, "[bridge]") {
		t.Errorf("unset 이 바뀌어 실행됨: %s", out)
	}
	p.run("echo v-$GOSH_KEEP_ENV_X", "v-envval")
	// 3) Esc 두 번 = 완성
	m := p.mark()
	p.send("ls alph")
	p.send("\x1b")
	p.send("\x1b")
	p.pump(200 * time.Millisecond)
	p.run("", "alpha.conf")
	// 4) 줄 끝 Ctrl+D = 후보 목록 (줄은 그대로)
	m = p.mark()
	p.send("ls alp\x04")
	if !p.waitFor2(m, "alpine.txt", 2*time.Second) || !strings.Contains(p.since(m), "alpha.conf") {
		t.Errorf("Ctrl+D 후보 목록 없음: %s", p.since(m))
	}
	p.send("\x03")
	p.pump(150 * time.Millisecond)
	// 5) ↑ 는 친 글자와 상관없이 바로 앞 명령, Alt+P 는 앞부분 찾기
	p.run("echo first-cmd", "first-cmd")
	p.run("echo second-cmd", "second-cmd")
	m = p.mark()
	p.send("echo f\x1b[A")
	p.pump(150 * time.Millisecond)
	p.send("\r")
	if !p.waitFor2(m, "\nsecond-cmd\r\n", 2*time.Second) {
		t.Errorf("↑ 가 바로 앞 명령이 아님: %s", p.since(m))
	}
	p.pump(150 * time.Millisecond)
	m = p.mark()
	p.send("echo f\x1bp")
	p.pump(150 * time.Millisecond)
	p.send("\r")
	if !p.waitFor2(m, "\nfirst-cmd\r\n", 2*time.Second) {
		t.Errorf("Alt+P 앞부분 찾기 안 됨: %s", p.since(m))
	}
	p.pump(150 * time.Millisecond)
	// 7) tcsh complete=enhance 면 대소문자 무시 완성
	p.run("set complete=enhance", "")
	m = p.mark()
	p.send("ls docu\t")
	p.pump(200 * time.Millisecond)
	p.run("", "Documents-list")
	p.run("unset complete", "")
	m = p.mark()
	p.send("ls docu\t")
	p.pump(200 * time.Millisecond)
	out = p.run("", "No such file")
	_ = out
}

// lk 바로가기: 등록하면 상태줄 아래에 보이고, lk 이름으로 이동, 하위 셸 화면 줄 수도 줄어든다
func TestE2ELk(t *testing.T) {
	p := startGosh(t, 24, 100)
	out := p.run("stty size", "100")
	if !strings.Contains(out, "23 100") {
		t.Fatalf("바로가기 없을 때 하위 셸 줄 수가 23 이 아님: %s", out)
	}
	p.run("lk", "바로가기가 없습니다")
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "proj"), 0755)
	p.run("cd "+filepath.Join(d, "proj"), "")
	m := p.mark()
	p.send("lk -s pj\r")
	if !p.waitFor2(m, "pj → ", 2*time.Second) {
		t.Fatalf("lk -s 안내 없음: %s", p.since(m))
	}
	p.pump(300 * time.Millisecond)
	if !strings.Contains(p.out.String()[m:], "lk(Esc+번호)› ") {
		t.Errorf("상태줄 아래 바로가기 줄이 없음: %q", p.out.String()[m:])
	}
	out = p.run("stty size", "100")
	if !strings.Contains(out, "22 100") {
		t.Errorf("바로가기 한 줄 뒤 하위 셸 줄 수가 22 가 아님: %s", out)
	}
	p.run("cd /", "")
	p.run("lk pj", "")
	p.run("pwd", filepath.Join(d, "proj"))
	// 이름 완성
	m = p.mark()
	p.send("lk p\t")
	p.pump(200 * time.Millisecond)
	p.send("\x15")
	p.pump(100 * time.Millisecond)
	// 잘못된 이름
	p.run("lk -s 'a b'", "쓸 수 없습니다")
	p.run("lk nope", "없는 바로가기")
	// 여러 개면 여러 줄
	for i := 0; i < 30; i++ {
		p.run(fmt.Sprintf("lk -s name%02d", i), fmt.Sprintf("name%02d", i))
	}
	out = p.run("stty size", "100")
	if !strings.Contains(out, "21 100") && !strings.Contains(out, "20 100") {
		t.Errorf("바로가기가 많을 때 여러 줄이 아님: %s", out)
	}
	out = p.run("lk", "name29")
	if !strings.Contains(out, "pj") {
		t.Errorf("목록에 pj 없음: %s", out)
	}
	// 지우기 → 다시 한 줄도 없음
	var names []string
	for i := 0; i < 30; i++ {
		names = append(names, fmt.Sprintf("name%02d", i))
	}
	p.run("lk -d pj "+strings.Join(names, " "), "지웠습니다")
	out = p.run("stty size", "100")
	if !strings.Contains(out, "23 100") {
		t.Errorf("모두 지운 뒤 하위 셸 줄 수가 23 이 아님: %s", out)
	}
}

// lk 바로가기는 빈 줄에서 Esc 를 누른 뒤 번호로 이동한다 (터미널이 보내 주면 Alt+번호도). 숫자가 아니면 평소 입력
func TestE2ELkAltNumber(t *testing.T) {
	p := startGosh(t, 24, 100)
	d := t.TempDir()
	for _, n := range []string{"one", "two"} {
		os.Mkdir(filepath.Join(d, n), 0755)
		p.run("cd "+filepath.Join(d, n), "")
		p.run("lk -s "+n, n)
	}
	m := p.mark()
	p.run("cd /", "")
	if !strings.Contains(p.out.String()[m:], "1 ") {
		t.Logf("번호 표시 확인용 출력: %q", p.since(m))
	}
	// 1) Alt+2 동시에 (ESC 2 가 한 번에 옴)
	p.send("\x1b2")
	p.pump(400 * time.Millisecond)
	p.run("pwd", filepath.Join(d, "two"))
	// 2) Esc 따로 → 1
	p.send("\x1b")
	p.pump(150 * time.Millisecond)
	p.send("1")
	p.pump(400 * time.Millisecond)
	p.run("pwd", filepath.Join(d, "one"))
	// 3) Esc 따로 → 숫자 아닌 키 = 평소 입력 (이동 안 함)
	p.send("\x1b")
	p.pump(150 * time.Millisecond)
	p.send("echo stay-here-42\r")
	p.pump(300 * time.Millisecond)
	out := p.run("pwd", "/")
	if !strings.Contains(p.out.String(), "stay-here-42") || !strings.Contains(out, filepath.Join(d, "one")) {
		t.Errorf("Esc 뒤 일반 키가 평소대로 처리되지 않음: %s", out)
	}
	// 4) 취소 뒤 숫자는 그냥 숫자
	p.send("\x1b")
	p.pump(150 * time.Millisecond)
	p.send("x")
	p.send("\x7f")
	p.send("echo 2x9\r")
	p.pump(300 * time.Millisecond)
	out = p.run("pwd", "/")
	if !strings.Contains(out, filepath.Join(d, "one")) {
		t.Errorf("취소 뒤 숫자가 이동으로 처리됨: %s", out)
	}
	// 5) 치던 줄은 Alt+번호 이동 뒤 그대로 돌아온다
	p.send("echo kept")
	p.send("\x1b2")
	p.pump(500 * time.Millisecond)
	p.send("\r")
	p.run("pwd", filepath.Join(d, "two"))
	if !strings.Contains(p.out.String(), "kept") {
		t.Errorf("치던 줄이 돌아오지 않음")
	}
	// 번호 바꾸기: two 를 1번으로 → Esc+1 은 two
	p.run("lk -n two 1", "1 칸으로 옮겼습니다")
	p.run("cd /", "")
	p.send("\x1b")
	p.pump(150 * time.Millisecond)
	p.send("1")
	p.pump(400 * time.Millisecond)
	p.run("pwd", filepath.Join(d, "two"))
	p.run("lk -n two ?", "칸은 1~9 또는 A~Z")
	p.run("lk -n nope 1", "없는 이름")
	// 6) 없는 번호는 안내만
	p.run("", "")
	m = p.mark()
	p.send("\x1b9")
	p.pump(300 * time.Millisecond)
	if !strings.Contains(p.since(m), "9 칸 바로가기가 없습니다") {
		t.Errorf("없는 번호 안내 없음: %q", p.since(m))
	}
}

// 10번째 바로가기부터는 A~Z 칸: 빈 줄에서 Esc 누르고 대문자로 이동, 소문자는 평소 입력
func TestE2ELkLetterSlots(t *testing.T) {
	p := startGosh(t, 30, 120)
	d := t.TempDir()
	for i := 1; i <= 11; i++ {
		dir := filepath.Join(d, fmt.Sprintf("d%02d", i))
		os.Mkdir(dir, 0755)
		p.run(fmt.Sprintf("lk -s s%02d %s", i, dir), fmt.Sprintf("s%02d", i))
	}
	out := p.run("lk", "s11")
	if !strings.Contains(out, "A s10") || !strings.Contains(out, "B s11") || !strings.Contains(out, "9 s09") {
		t.Errorf("목록에 A·B 칸 표시가 없음: %q", out)
	}
	p.run("cd /", "")
	p.send("\x1b")
	p.pump(150 * time.Millisecond)
	p.send("A")
	p.pump(400 * time.Millisecond)
	p.run("pwd", filepath.Join(d, "d10"))
	// 한꺼번에 들어온 Esc+대문자도
	p.send("\x1bB")
	p.pump(400 * time.Millisecond)
	p.run("pwd", filepath.Join(d, "d11"))
	// Esc 뒤 소문자는 평소 입력 (이동하지 않음)
	p.send("\x1b")
	p.pump(150 * time.Millisecond)
	p.send("echo low-ok\r")
	out = p.run("pwd", "/")
	if !strings.Contains(out, filepath.Join(d, "d11")) || !strings.Contains(p.out.String(), "low-ok") {
		t.Errorf("Esc 뒤 소문자가 평소 입력이 아님: %q", out)
	}
	// 없는 칸 대문자는 그냥 글자
	p.send("\x1b")
	p.pump(150 * time.Millisecond)
	p.send("Z")
	p.send("\x15")
	p.run("pwd", filepath.Join(d, "d11"))
	// lk -n 으로 글자 칸 지정 (소문자로 적어도 됨)
	p.run("lk -n s01 a", "A 칸으로 옮겼습니다")
	out = p.run("lk", "s01")
	if !strings.Contains(out, "A s01") || !strings.Contains(out, "9 s10") {
		t.Errorf("lk -n 글자 칸이 반영 안 됨: %q", out)
	}
	p.run("lk -n s01 ?", "칸은 1~9 또는 A~Z")
}

// Ctrl+R 은 tcsh ~/.history 에 있던 예전 기록까지 찾는다
func TestE2ECtrlRCshHistory(t *testing.T) {
	p := startGosh(t, 24, 100)
	home := strings.TrimSpace(strings.Split(p.run("echo $HOME", "/"), "\n")[1])
	home = strings.TrimSpace(strings.TrimPrefix(home, "\r"))
	if err := os.WriteFile(filepath.Join(home, ".history"), []byte("#+1700000000\necho from-old-csh-777\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m := p.mark()
	p.send("\x12")
	p.send("oldcsh777")
	p.pump(300 * time.Millisecond)
	if !strings.Contains(p.since(m), "from-old-csh-777") {
		t.Fatalf("Ctrl+R 이 ~/.history 기록을 못 찾음: %s", p.since(m))
	}
	p.send("\r")
	p.run("", "from-old-csh-777")
}

// GOSH_GHOST=off 면 회색 제안을 그리지 않는다
func TestE2ENoGhost(t *testing.T) {
	p := startGosh(t, 24, 100, "GOSH_GHOST=off")
	p.run("echo ghost-src-777", "ghost-src-777")
	m := p.mark()
	p.send("echo gh")
	p.pump(200 * time.Millisecond)
	if bytes.Contains(p.out.Bytes()[m:], []byte("\x1b[90most-src")) {
		t.Errorf("GOSH_GHOST=off 인데 회색 제안이 보임")
	}
	p.send("\x03")
}

// GOSH_PASTE=run 이면 예전처럼 바로 실행
func TestE2EPasteRunMode(t *testing.T) {
	p := startGosh(t, 24, 100, "GOSH_PASTE=run")
	m := p.mark()
	p.send("\x1b[200~echo old-1\necho old-2\n\x1b[201~")
	if !p.waitFor2(m, "old-2\r\n", 3*time.Second) {
		t.Fatalf("GOSH_PASTE=run 인데 실행 안 됨: %s", p.since(m))
	}
}

func TestE2EEditorFeatures(t *testing.T) {
	p := startGosh(t, 24, 100)
	p.run("echo ghost-source-123", "ghost-source-123")
	m := p.mark()
	p.send("echo gho")
	p.pump(150 * time.Millisecond)
	if !bytes.Contains(p.out.Bytes()[m:], []byte("\x1b[90mst-source-123")) {
		t.Errorf("고스트 제안이 보이지 않음: %q", p.out.Bytes()[m:])
	}
	p.send("\x1b[C") // →
	p.run("", "ghost-source-123\r\n")
	// Ctrl+R
	m = p.mark()
	p.send("\x12")
	p.send("gs123")
	p.pump(200 * time.Millisecond)
	if !strings.Contains(p.since(m), "검색›") {
		t.Errorf("검색 창 없음: %s", p.since(m))
	}
	p.send("\r")
	p.run("", "ghost-source-123")
	// Tab 완성 (현재 폴더 기준)
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "uniqdir-abc"), 0755)
	p.run("cd "+d, "")
	m = p.mark()
	p.send("ls -d uniqd\t")
	p.pump(200 * time.Millisecond)
	p.run("", "uniqdir-abc")
	// 회색 제안이 떠 있어도 Tab 은 파일 이름 완성 (예전 명령을 넣지 않음)
	os.WriteFile(filepath.Join(d, "other-conf.txt"), []byte("other-conf-body\n"), 0644)
	os.WriteFile(filepath.Join(d, "first.conf"), []byte("first-body\n"), 0644)
	p.run("cat first.conf", "first-body")
	m = p.mark()
	p.send("cat ")
	p.pump(150 * time.Millisecond)
	if !bytes.Contains(p.out.Bytes()[m:], []byte("\x1b[90mfirst.conf")) {
		t.Errorf("cat 뒤 회색 제안이 안 보임: %q", p.out.Bytes()[m:])
	}
	p.send("\t") // 빈 단어에서 Tab: 예전 명령 대신 이 폴더 파일 목록
	p.pump(250 * time.Millisecond)
	if !strings.Contains(p.since(m), "other-conf.txt") {
		t.Errorf("cat 뒤 Tab 에 파일 목록이 안 나옴: %s", p.since(m))
	}
	p.send("oth\t")
	p.pump(200 * time.Millisecond)
	out := p.run("", "other-conf-body")
	if strings.Contains(out, "first-body") {
		t.Errorf("Tab 이 회색 제안을 넣음: %s", out)
	}
	// End / Ctrl+E 도 제안을 넣지 않고 줄 끝으로만
	m = p.mark()
	p.send("cat ")
	p.pump(100 * time.Millisecond)
	p.send("\x05\x1b[Fother-conf.txt")
	out = p.run("", "other-conf-body")
	if strings.Contains(out, "first-body") {
		t.Errorf("End/Ctrl+E 가 회색 제안을 넣음: %s", out)
	}
	// Ctrl+C 는 입력을 버린다
	m = p.mark()
	p.send("echo should-not-run\x03")
	p.run("echo after-cancel", "after-cancel")
	if strings.Contains(p.since(m), "should-not-run\r\nshould") {
		t.Errorf("Ctrl+C 뒤에도 실행됨")
	}
	// 기록 파일
	p.pump(100 * time.Millisecond)
	// F2 도움말
	m = p.mark()
	p.send("\x1bOQ")
	if !p.waitFor2(m, "도구 도움말", 2*time.Second) || !p.waitFor2(m, "99. 스크립트 페이지", 3*time.Second) ||
		strings.Contains(p.since(m), "== 입력 편집") || strings.Contains(p.since(m), "== 경로") {
		t.Errorf("F2 도구 도움말이 다름: %s", p.since(m))
	}
}

func TestE2EDashH(t *testing.T) {
	out, err := exec.Command(filepath.Join(buildHome(t), "bin", "gosh"), "-h").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"사용법: gosh", "-paths", "== 입력 편집", "== 도구", "== 안전", "== 설정 파일"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("gosh -h 에 %q 없음", want)
		}
	}
}

func TestE2EVimAndStatus(t *testing.T) {
	if _, err := exec.LookPath("vim"); err != nil {
		t.Skip("vim 없음")
	}
	p := startGosh(t, 24, 100)
	f := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(f, []byte("aa bb cc\n"), 0644)
	m := p.mark()
	p.send("vim " + f + "\r")
	if !p.waitFor2(m, "Vim: F3", 3*time.Second) {
		t.Fatalf("Vim 상태바 안내 없음: %s", p.since(m))
	}
	p.send("\\v")
	p.send(":wq\r")
	p.waitPrompt(m)
	p.pump(300 * time.Millisecond)
	b, _ := os.ReadFile(f)
	if string(b) != "aa\nbb\ncc\n" {
		t.Errorf("\\v 세로 펴기 결과: %q", b)
	}
	// Vim 안 한글 → ESC 자동 영문
	m = p.mark()
	p.send("vim " + f + "\r")
	p.waitFor2(m, "Vim: F3", 3*time.Second)
	p.send("O")
	p.send("\x00")
	p.send("gksrmf")
	p.send("\x1b")
	p.pump(200 * time.Millisecond)
	p.send(":wq\r")
	p.waitPrompt(m)
	p.pump(300 * time.Millisecond)
	b, _ = os.ReadFile(f)
	if !strings.HasPrefix(string(b), "한글\n") {
		t.Errorf("Vim 한글 입력 결과: %q", b)
	}
	if strings.Contains(p.since(m)[strings.LastIndex(p.since(m), "Vim"):], "[KR]") {
		t.Errorf("ESC 뒤에도 KR 상태")
	}
}

func TestE2EMnCdFile(t *testing.T) {
	p := startGosh(t, 24, 100)
	d := t.TempDir()
	cdf := filepath.Join(rundir.Path(buildHome(t)), fmt.Sprintf("gosh_cd_%d_%d", os.Getuid(), p.cmd.Process.Pid))
	os.WriteFile(cdf, []byte(`cd "`+d+`"`+"\n"), 0600)
	p.run("", "[mn] → "+d)
	p.run("pwd", d)
}

func TestE2ESuspendedExit(t *testing.T) {
	p := startGosh(t, 24, 100)
	m := p.mark()
	p.send("sleep 30\r")
	time.Sleep(300 * time.Millisecond)
	p.send("\x1a") // Ctrl+Z
	p.waitFor2(m, "Suspended", 3*time.Second)
	p.pump(300 * time.Millisecond)
	p.run("exit", "suspended jobs")
	p.run("echo still-here", "still-here")
	p.send("kill -9 %1\r")
	p.pump(300 * time.Millisecond)
}

func TestE2EHangupNoZombie(t *testing.T) {
	p := startGosh(t, 24, 100)
	p.run("echo $$ > "+filepath.Join(os.TempDir(), "gosh-e2e-shellpid"), "")
	b, _ := os.ReadFile(filepath.Join(os.TempDir(), "gosh-e2e-shellpid"))
	shpid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	p.cmd.Process.Signal(syscall.SIGHUP)
	if _, ok := p.exitCode(4 * time.Second); !ok {
		t.Fatal("SIGHUP 뒤 gosh 가 끝나지 않음")
	}
	if shpid > 0 {
		time.Sleep(200 * time.Millisecond)
		if st, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", shpid)); err == nil && !strings.Contains(string(st), ") Z") {
			t.Errorf("하위 셸이 살아 있음: %s", st)
		}
	}
}

func TestE2EResize(t *testing.T) {
	p := startGosh(t, 24, 100)
	unix.IoctlSetWinsize(int(p.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 30, Col: 90})
	p.cmd.Process.Signal(syscall.SIGWINCH)
	p.pump(200 * time.Millisecond)
	p.run("stty size", "29 90")
}

// TestVimrc 는 Vim F1~F4·:T·:V·:q 동작을 vim 을 직접 돌려 시험한다.
// Windows 를 거쳐 CRLF 가 된 설정 파일 + bash 로그인 셸에서도 정상 모드로 들어가야 한다 (.58 사례).
func TestE2ECRLFConfigFromBash(t *testing.T) {
	src := buildHome(t)
	home := t.TempDir()
	for _, d := range []string{"bin", "etc", "var"} {
		os.MkdirAll(filepath.Join(home, d), 0755)
	}
	b, _ := os.ReadFile(filepath.Join(src, "bin", "gosh"))
	os.WriteFile(filepath.Join(home, "bin", "gosh"), b, 0755)
	for _, f := range []string{"gosh.csh", "vimrc", "help.txt"} {
		b, _ := os.ReadFile(filepath.Join(src, "etc", f))
		b = bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
		os.WriteFile(filepath.Join(home, "etc", f), b, 0644)
	}
	p := startGoshAt(t, home, 24, 100, "SHELL=/bin/bash", "GOSH_SHELL=")
	out := p.run("echo crlf-ok", "crlf-ok")
	p.pump(300 * time.Millisecond)
	all := strip(p.out.Bytes())
	for _, bad := range []string{"7766", "^M", "패스스루", "GOSH_INIT"} {
		if strings.Contains(all, bad) {
			t.Fatalf("%q 가 보임:\n%s", bad, all)
		}
	}
	// vim 도 CR 을 뺀 vimrc 를 쓴다
	m := p.mark()
	out = p.run(`echo "$VIMINIT"`, "source")
	if strings.Contains(p.since(m), home+"/etc/vimrc") {
		t.Fatalf("CRLF vimrc 를 그대로 씀: %s", out)
	}
	p.send("exit\r")
	if _, ok := p.exitCode(3 * time.Second); !ok {
		t.Fatal("exit 안 됨")
	}
	if m, _ := filepath.Glob(filepath.Join(rundir.Path(home), "gosh-init-*")); len(m) > 0 {
		t.Fatalf("임시 사본이 남음: %v", m)
	}
}

func TestVimrc(t *testing.T) {
	if _, err := exec.LookPath("vim"); err != nil {
		t.Skip("vim 없음")
	}
	home := buildHome(t)
	out := filepath.Join(t.TempDir(), "vt.out")
	script, _ := filepath.Abs(filepath.Join("test", "vimrc_test.vim"))
	cmd := exec.Command("vim", "-Nu", "NONE", "-es", "-S", script)
	cmd.Env = append(os.Environ(), "GOSH_HOME="+home, "VT_OUT="+out, "HOME="+t.TempDir())
	cmd.Run()
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("vim 시험 결과 없음: %v", err)
	}
	if strings.TrimSpace(string(b)) != "PASS" {
		t.Fatalf("vimrc 시험 실패:\n%s", b)
	}
	// :q 한 번으로 도움말 창과 함께 끝나는지 (팝업·아래 창 두 방식)
	for _, nopop := range []string{"0", "1"} {
		q := filepath.Join(t.TempDir(), "q.vim")
		os.WriteFile(q, []byte("source $GOSH_HOME/etc/vimrc\nlet g:gosh_no_popup = "+nopop+"\ncall GoshCheat()\ncall GoshPaths()\nquit\ncall writefile(['STILL'], $VT_OUT)\nqa!\n"), 0644)
		os.Remove(out)
		c := exec.Command("vim", "-Nu", "NONE", "-es", "-S", q)
		c.Env = append(os.Environ(), "GOSH_HOME="+home, "VT_OUT="+out, "HOME="+t.TempDir())
		c.Run()
		if _, err := os.Stat(out); err == nil {
			t.Errorf(":q 한 번에 끝나지 않음 (no_popup=%s)", nopop)
		}
	}
}

// TestDistInstallInSync 는 dist/gosh/install.sh 가 최상위 install.sh 와 같은지 본다 (setup.sh 를 다시 돌렸는지).
func TestDistInstallInSync(t *testing.T) {
	a, err1 := os.ReadFile("install.sh")
	b, err2 := os.ReadFile(filepath.Join("dist", "gosh", "install.sh"))
	if err1 != nil || err2 != nil {
		t.Skip("install.sh 없음")
	}
	if string(a) != string(b) {
		t.Fatal("dist/gosh/install.sh 가 install.sh 와 다릅니다. bash setup.sh 를 다시 실행하십시오")
	}
}

// TestE2ECursorClampAboveBar 는 top·less 처럼 셸 영역 아래로 커서를 옮기는 출력이
// 상태줄·lk 줄로 내려가지 않고 셸 영역 마지막 줄에 머무는지 본다 (v1.6.0).
func TestE2ECursorClampAboveBar(t *testing.T) {
	p := startGosh(t, 24, 100)
	m := p.mark()
	p.send("printf '\\033[24;5HX\\033[40dY\\033[30fZ\\033[3;2HW\\n'\r")
	if !p.waitPrompt(m) {
		t.Fatalf("prompt not back: %q", p.since(m))
	}
	out := string(p.out.Bytes()[m:])
	for _, want := range []string{"\x1b[23;5HX", "\x1b[23dY", "\x1b[23;1fZ", "\x1b[3;2HW"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in %q", want, out)
		}
	}
	for _, bad := range []string{"\x1b[24;5H", "\x1b[40d", "\x1b[30f"} {
		if strings.Contains(out, bad) {
			t.Errorf("unclamped %q in output", bad)
		}
	}
}

// TestE2ESSHHandoff 는 autostart.conf 패턴 서버로 ssh 하는 동안 우리 상태창을 내려
// 원격 gosh 상태창과 겹치지 않고, 끝나면 다시 띄우는지 본다 (v1.6.1). ssh 는 가짜 스크립트.
func TestE2ESSHHandoff(t *testing.T) {
	home := buildHome(t)
	os.WriteFile(filepath.Join(home, "etc", "autostart.conf"), []byte("fakehost*\n"), 0644)
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\necho FAKESSH rows=$(stty size)\n"), 0755)
	p := startGoshAt(t, home, 24, 100, "PATH="+bin+":"+os.Getenv("PATH"))
	p.run("stty size", "23 100")
	m := p.mark()
	p.send("ssh fakehost1\r")
	if !p.waitPrompt(m) {
		t.Fatalf("prompt not back: %q", p.since(m))
	}
	out := p.since(m)
	if !strings.Contains(out, "FAKESSH rows=24 100") {
		t.Errorf("ssh 동안 화면 전체를 넘겨야 함: %q", out)
	}
	p.run("stty size", "23 100")
	// v1.8.1: 패턴 밖 서버도 접속한 동안 상태창을 내림
	m = p.mark()
	p.send("ssh otherhost\r")
	p.waitPrompt(m)
	if out := p.since(m); !strings.Contains(out, "FAKESSH rows=24 100") {
		t.Errorf("패턴 밖 서버도 화면 전체를 넘겨야 함: %q", out)
	}
	p.run("stty size", "23 100")
	// 원격 명령이 붙은 ssh 는 그대로
	m = p.mark()
	p.send("ssh otherhost uptime\r")
	p.waitPrompt(m)
	if out := p.since(m); !strings.Contains(out, "FAKESSH rows=23 100") {
		t.Errorf("원격 명령 ssh 는 상태창 그대로여야 함: %q", out)
	}
	p.run("stty size", "23 100")
}

// TestE2EArgComplete 는 Tab 으로 하위 명령·옵션이 완성되고, 파일 완성은 그대로인지 본다 (v1.7.0).
func TestE2EArgComplete(t *testing.T) {
	home := buildHome(t)
	os.WriteFile(filepath.Join(home, "etc", "complete.conf"), []byte("zztool : deploy-all rollback --zz-env=\n"), 0644)
	defer os.Remove(filepath.Join(home, "etc", "complete.conf"))
	bin := t.TempDir()
	for _, n := range []string{"systemctl", "zztool"} {
		os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\necho ARGS: \"$@\"\n"), 0755)
	}
	p := startGoshAt(t, home, 24, 100, "PATH="+bin+":"+os.Getenv("PATH"))
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "stat-file.txt"), nil, 0644)
	p.run("cd "+d, "")
	p.send("systemctl --no-pa\t")
	p.send("stat\t")
	p.run("", "ARGS: --no-pager status")
	p.send("zztool dep\t")
	p.send("--zz-e\tprod")
	p.run("", "ARGS: deploy-all --zz-env=prod")
	// 표에 없는 자리는 예전처럼 파일 이름
	p.send("zztool deploy-all stat-\t")
	p.run("", "ARGS: deploy-all stat-file.txt")
	p.send("echo stat-\t")
	p.run("", "stat-file.txt")
	// A: 목록에 설명, D: 짧은 옵션 먼저 한 줄, B: 붙여 쓴 짧은 옵션 확정
	m := p.mark()
	p.send("systemctl st\t")
	p.pump(250 * time.Millisecond)
	if out := p.since(m); !strings.Contains(out, "상태 보기") || !strings.Contains(out, "멈춤") {
		t.Errorf("설명이 안 보임: %q", out)
	}
	p.send("\x15")
	p.pump(100 * time.Millisecond)
	p.send("systemctl -la\t")
	p.send("--no-pa\t")
	p.run("", "ARGS: -la --no-pager")
}

// TestE2ERemoteQuoteComplete 는 gossh 로 보내는 따옴표 안에서 Tab 으로 완성한 줄이 csh 에서 그대로 한 인자로 넘어가는지 본다 (v1.16.0).
func TestE2ERemoteQuoteComplete(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "gossh"), []byte("#!/bin/sh\necho \"N=$# LAST=[$3]\"\n"), 0755)
	os.WriteFile(filepath.Join(bin, "zzremotecmd"), []byte("#!/bin/sh\n"), 0755)
	p := startGosh(t, 24, 100, "PATH="+bin+":"+os.Getenv("PATH"))
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "my file.txt"), nil, 0644)
	os.WriteFile(filepath.Join(d, "hosts.txt"), nil, 0644)
	p.run("cd "+d, "")
	for _, q := range []string{`"`, "'"} {
		p.send("gossh -w ho\t" + q + "zzrem\t-x my\t| zzrem")
		p.send("\x1b\x1b")
		p.send(q)
		p.run("", `N=3 LAST=[zzremotecmd -x my\ file.txt | zzremotecmd ]`)
	}
}

// TestE2EVarComplete 는 $변수 를 Tab 으로 완성한 줄이 실제 csh 에서 값으로 풀리는지 본다 (v1.16.1).
func TestE2EVarComplete(t *testing.T) {
	p := startGosh(t, 24, 100, "ZZVAR_ONE=val-ok")
	p.send("echo $ZZV\t")
	p.run("", "val-ok")
	p.send("echo \"$ZZV\t")
	p.run("\"-q", "val-ok-q")
	p.send("echo '$ZZV\t")
	p.run("'", "\n$ZZVAR_ONE")
}

// TestE2EPromptAboveBar 는 프롬프트마다 커서를 셸 영역 안으로 되돌리는 순서열을 보내고,
// 소프트 리셋(\e[!p)으로 풀린 스크롤 영역을 다시 잡는지 본다 (v1.8.3).
// less·top 실행 중 창 크기가 바뀌면 끝날 때 커서가 상태줄 자리에 놓여 프롬프트가 가려지던 문제.
func TestE2EPromptAboveBar(t *testing.T) {
	p := startGosh(t, 24, 100)
	m := p.mark()
	p.run("echo ok", "ok")
	if out := string(p.out.Bytes()[m:]); !strings.Contains(out, "\x1b7\x1b[r\x1b8\n\x1b[1A\x1b7\x1b[1;23r\x1b8") {
		t.Errorf("프롬프트에서 커서를 셸 영역으로 되돌리지 않음: %q", out)
	}
	m = p.mark()
	p.send("printf '\\033[\\041p'\r") // csh 의 ! 기록 치환을 피해 8진수로
	if !p.waitPrompt(m) {
		t.Fatalf("prompt not back: %q", p.since(m))
	}
	out := string(p.out.Bytes()[m:])
	i := strings.Index(out, "\x1b[!p")
	if i < 0 || !strings.Contains(out[i:], "\x1b[1;23r") {
		t.Errorf("소프트 리셋 뒤 스크롤 영역을 다시 잡지 않음: %q", out)
	}
	p.run("stty size", "23 100")
}

// TestE2ELkMnStats 는 Esc+번호 이동이 mn "자주 검색됨" 기록(mn_stats.log)에 한 줄씩 더해지고,
// 기록 파일이 없거나 쓸 수 없거나 여러 창이 함께 써도 이동·입력은 그대로인지 본다 (v1.9.0).
func TestE2ELkMnStats(t *testing.T) {
	home := buildHome(t)
	sd := t.TempDir()
	d := t.TempDir()
	for _, n := range []string{"one", "two"} {
		os.Mkdir(filepath.Join(d, n), 0755)
	}
	one, two := filepath.Join(d, "one"), filepath.Join(d, "two")
	conf := filepath.Join(sd, "dir.conf")
	os.WriteFile(conf, []byte("[시험]\n"+one+" | 하나\n"), 0644) // two 는 dir.conf 에 없음
	stats := filepath.Join(sd, "mn_stats.log")
	os.WriteFile(stats, nil, 0666)
	env := []string{"MN_CONF=" + conf, "MN_STATS=" + stats, "GOSH_HISTORY=" + filepath.Join(sd, "hist")}
	p := startGoshAt(t, home, 24, 100, env...)
	for _, n := range []string{"one", "two"} {
		p.run("cd "+filepath.Join(d, n), "")
		p.run("lk -s "+n, n)
	}
	p.run("cd /", "")
	jump := func(p *pterm, k, want string) {
		t.Helper()
		p.send("\x1b")
		p.pump(150 * time.Millisecond)
		p.send(k)
		p.pump(400 * time.Millisecond)
		p.run("pwd", want)
	}
	count := func() int {
		b, _ := os.ReadFile(stats)
		n := 0
		for _, l := range strings.Split(string(b), "\n") {
			if l == "" {
				continue
			}
			f := strings.SplitN(l, "\t", 2)
			if len(f) != 2 || len(f[0]) != 16 || f[1] != one {
				t.Errorf("기록 줄 형식이 다름: %q", l)
			}
			n++
		}
		return n
	}
	jump(p, "1", one)
	time.Sleep(200 * time.Millisecond)
	if n := count(); n != 1 {
		t.Fatalf("Esc+1 이동 뒤 기록 1줄이어야 함: %d", n)
	}
	jump(p, "2", two) // dir.conf 에 없는 폴더는 세지 않음
	p.run("lk one", "")
	p.run("pwd", one) // lk 이름 이동은 세지 않음 (Esc 이동만)
	time.Sleep(200 * time.Millisecond)
	if n := count(); n != 1 {
		t.Errorf("dir.conf 밖·lk 이름 이동은 세지 않아야 함: %d", n)
	}
	// 여러 창이 함께 기록
	q := startGoshAt(t, home, 24, 100, env...)
	q.run("cd /", "")
	for i := 0; i < 5; i++ {
		jump(p, "1", one)
		jump(q, "1", one)
		jump(p, "2", two)
		jump(q, "2", two)
	}
	time.Sleep(300 * time.Millisecond)
	if n := count(); n != 11 {
		t.Errorf("두 창 10번 이동 뒤 기록이 11줄이어야 함: %d", n)
	}
	// 기록 파일이 폴더(쓸 수 없음)·없음이어도 이동·입력 그대로
	os.Remove(stats)
	jump(p, "1", one)
	if _, err := os.Stat(stats); err == nil {
		t.Errorf("없는 기록 파일을 만들었음")
	}
	os.Mkdir(stats, 0755)
	jump(p, "2", two)
	jump(p, "1", one)
	p.run("echo after-mnstats-ok", "after-mnstats-ok")
}

// TestE2ESSHJump 는 GOSH_SSH_JUMP(경유 서버)가 있을 때 ping 으로 직접 닿지 않는 서버만 ssh -J·scp -o ProxyJump 로
// 바꾸고, 변수가 없거나 이미 경유가 있거나 gossh 면 그대로인지 본다 (v1.10.0). ssh·scp·ping 은 가짜 스크립트.
func TestE2ESSHJump(t *testing.T) {
	home := buildHome(t)
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "ssh"), []byte(`#!/bin/sh
if [ "$1" = "-G" ]; then
  for a; do last=$a; done
  case "$last" in myalias) echo "hostname far9" ;; *) echo "hostname ${last#*@}" ;; esac
  echo "proxyjump none"; exit 0
fi
echo "SSHARGS: $*"
`), 0755)
	os.WriteFile(filepath.Join(bin, "scp"), []byte("#!/bin/sh\necho \"SCPARGS: $*\"\n"), 0755)
	os.WriteFile(filepath.Join(bin, "gossh"), []byte("#!/bin/sh\necho \"GOSSHARGS: $*\"\n"), 0755)
	os.WriteFile(filepath.Join(bin, "ping"), []byte(`#!/bin/sh
for a; do last=$a; done
case "$last" in far*|jumphost*) exit 1 ;; esac
exit 0
`), 0755)
	env := "PATH=" + bin + ":" + os.Getenv("PATH")
	p := startGoshAt(t, home, 24, 120, env)
	// 변수가 없으면 지금과 같음
	out := p.run("ssh far1", "SSHARGS:")
	if !strings.Contains(out, "SSHARGS: far1") || strings.Contains(out, "경유로 접속") {
		t.Errorf("변수 없을 때 그대로여야 함: %q", out)
	}
	p.run("setenv GOSH_SSH_JUMP jumphost", "")
	out = p.run("ssh near1", "SSHARGS:")
	if !strings.Contains(out, "SSHARGS: near1") || strings.Contains(out, "경유로 접속") {
		t.Errorf("닿는 서버는 직접: %q", out)
	}
	out = p.run("ssh far1", "SSHARGS:")
	if !strings.Contains(out, "SSHARGS: -J jumphost far1") || !strings.Contains(out, "far1 에 직접 닿지 않아 jumphost 경유로 접속합니다") ||
		!strings.Contains(out, "끄기: F3") {
		t.Errorf("닿지 않는 서버는 -J: %q", out)
	}
	out = p.run("ssh -p 2222 root@far2 'df -h | awk '\\''NR==2{print $2}'\\'''", "SSHARGS:")
	if !strings.Contains(out, "SSHARGS: -J jumphost -p 2222 root@far2 df -h | awk 'NR==2{print $2}'") {
		t.Errorf("원격 명령 ssh: %q", out)
	}
	if out = p.run("ssh myalias", "SSHARGS:"); !strings.Contains(out, "SSHARGS: -J jumphost myalias") {
		t.Errorf("ssh 설정 별칭은 실제 이름(far9)으로 ping: %q", out)
	}
	if out = p.run("scp /etc/hosts far3:/tmp/", "SCPARGS:"); !strings.Contains(out, "SCPARGS: -o ProxyJump=jumphost /etc/hosts far3:/tmp/") {
		t.Errorf("scp 는 -o ProxyJump: %q", out)
	}
	if out = p.run("scp /etc/hosts near3:/tmp/", "SCPARGS:"); !strings.Contains(out, "SCPARGS: /etc/hosts near3:/tmp/") {
		t.Errorf("scp 닿는 서버는 그대로: %q", out)
	}
	for _, c := range []struct{ line, want string }{
		{"ssh -J other far1", "SSHARGS: -J other far1"},
		{"ssh jumphost", "SSHARGS: jumphost"},
		{"gossh -w hosts uptime", "GOSSHARGS: -w hosts uptime"},
	} {
		if out = p.run(c.line, c.want); strings.Contains(out, "경유로 접속") {
			t.Errorf("%s 는 그대로여야 함: %q", c.line, out)
		}
	}
	// alias ssh 는 건드리지 않음
	p.run("alias ssh 'echo ALIASED'", "")
	if out = p.run("ssh far1", "ALIASED"); strings.Contains(out, "경유로 접속") {
		t.Errorf("alias 는 그대로: %q", out)
	}
	p.run("unalias ssh", "")
	// 끄기
	p.run("unsetenv GOSH_SSH_JUMP", "")
	if out = p.run("ssh far1", "SSHARGS:"); !strings.Contains(out, "SSHARGS: far1") || strings.Contains(out, "경유로 접속") {
		t.Errorf("unsetenv 뒤 그대로: %q", out)
	}
	p.run("echo after-jump-ok", "after-jump-ok")
	p.run("stty size", "23 120")
	// 변수가 없을 때 F3 은 넣는 법만 알려 주고 줄은 그대로
	m := p.mark()
	p.send("echo nojump-line\x1bOR")
	if !p.waitFor2(m, "경유 서버가 없습니다", 2*time.Second) {
		t.Errorf("변수 없을 때 F3 안내 없음: %q", p.since(m))
	}
	if out = p.run("", "nojump-line"); !strings.Contains(out, "nojump-line") {
		t.Errorf("F3 뒤 친 줄이 없어짐: %q", out)
	}

	// ~/.cshrc 의 setenv 도 처음부터 반영 (gosh.csh 가 알려 줌), 사용자 precmd 가 있어도
	hdir := t.TempDir()
	os.WriteFile(filepath.Join(hdir, ".cshrc"), []byte("setenv GOSH_SSH_JUMP jumphost\nalias precmd 'true'\n"), 0644)
	q := startGoshAt(t, home, 24, 200, env, "HOME="+hdir) // 넓게: 긴 호스트 이름에도 상태바 안내 끝(F3)이 보이게
	if out = q.run("ssh far5", "SSHARGS:"); !strings.Contains(out, "SSHARGS: -J jumphost far5") {
		t.Errorf(".cshrc 설정이 반영 안 됨: %q", out)
	}

	// F3: 이 창의 경유 끄기·켜기 (v1.11.0). 치던 줄·커서는 그대로, 하위 셸에는 흔적 없음
	if !q.waitFor("F3 경유 끄기", 2*time.Second) {
		t.Errorf("상태바에 F3 안내 없음")
	}
	m = q.mark()
	q.send("ssh far6\x1bOR")
	if !q.waitFor2(m, "ssh·scp 경유 끔 (이 창)", 2*time.Second) || !q.waitFor2(m, "예전처럼 jumphost 에 먼저 접속해야 합니다", time.Second) {
		t.Errorf("F3 끔 메시지 없음: %q", q.since(m))
	}
	if !q.waitFor2(m, "F3 경유 켜기", 2*time.Second) {
		t.Errorf("상태바가 켜기로 안 바뀜: %q", q.since(m))
	}
	if out = q.run("", "SSHARGS:"); !strings.Contains(out, "SSHARGS: far6") || strings.Contains(out, "-J") {
		t.Errorf("F3 끈 뒤 친 줄이 그대로 직접 실행돼야 함: %q", out)
	}
	if out = q.run("printenv GOSH_SSH_JUMP", "jumphost"); !strings.Contains(out, "jumphost") {
		t.Errorf("F3 이 셸 변수를 바꾸면 안 됨: %q", out)
	}
	if out = q.run("history 3", "printenv"); !regexp.MustCompile(`\t\S+\tssh far6\r\n\s+\d+\t\S+\tprintenv GOSH_SSH_JUMP\r\n`).MatchString(out) {
		t.Errorf("F3 이 하위 셸에 무언가 보냄 (기록): %q", out)
	}
	// 커서 가운데서 F3 → 다시 켬, 커서 위치 유지
	m = q.mark()
	q.send("echo ab\x1b[D\x1bOR")
	if !q.waitFor2(m, "ssh·scp 경유 켬 (이 창)", 2*time.Second) || !q.waitFor2(m, "jumphost 경유로 접속합니다. 끄기: F3", time.Second) {
		t.Errorf("F3 켬 메시지 없음: %q", q.since(m))
	}
	q.send("X")
	if out = q.run("", "aXb"); !strings.Contains(out, "aXb") {
		t.Errorf("F3 뒤 커서가 옮겨짐: %q", out)
	}
	if out = q.run("ssh far7", "SSHARGS:"); !strings.Contains(out, "SSHARGS: -J jumphost far7") {
		t.Errorf("다시 켠 뒤 경유 안 됨: %q", out)
	}
	// 다른 프로그램이 떠 있으면 F3 은 그 프로그램 몫
	m = q.mark()
	q.send("cat -v\r")
	q.pump(300 * time.Millisecond)
	q.send("\x1bOR\r")
	if !q.waitFor2(m, "^[OR", 2*time.Second) {
		t.Errorf("실행 중 F3 이 프로그램에 안 감: %q", q.since(m))
	}
	q.send("\x04")
	q.pump(300 * time.Millisecond)
	if strings.Contains(q.since(m), "경유 끔") {
		t.Errorf("실행 중 F3 을 gosh 가 가로챔: %q", q.since(m))
	}
	if out = q.run("ssh far8", "SSHARGS:"); !strings.Contains(out, "SSHARGS: -J jumphost far8") {
		t.Errorf("실행 중 F3 뒤 상태가 바뀜: %q", out)
	}
	// 직접 setenv 하면 다시 켜짐
	q.send("\x1bOR")
	q.pump(300 * time.Millisecond)
	q.run("setenv GOSH_SSH_JUMP jumphost", "")
	if out = q.run("ssh far9x", "SSHARGS:"); !strings.Contains(out, "SSHARGS: -J jumphost far9x") {
		t.Errorf("setenv 뒤 켜져야 함: %q", out)
	}
	q.run("stty size", "23 200")
}

// ghist 는 검색 화면을 열고, Esc 는 빈 줄을 남기며, Enter 는 입력줄에 넣기만 한다. -l 은 목록.
func TestE2EGhistSearch(t *testing.T) {
	p := startGosh(t, 24, 80)
	p.run("echo zz$$.one", "zz") // 기록에 남길 줄
	p.run("expr 4000 + 321", "4321")
	// 빈 검색 화면: 회색 안내, 방금 친 ghist 는 결과에 없음
	m := p.mark()
	p.send("ghist\r")
	if !p.waitFor2(m, "찾을 낱말을 입력", 3*time.Second) || !p.waitFor2(m, "ESC 취소", time.Second) {
		t.Fatalf("검색 화면이 안 열림: %q", p.since(m))
	}
	p.pump(200 * time.Millisecond)
	if strings.Contains(p.since(m), "› ghist") {
		t.Errorf("방금 친 ghist 가 결과에 있음: %q", p.since(m))
	}
	// Esc: 빈 줄, 아무것도 실행하지 않음
	m = p.mark()
	p.send("\x1b")
	p.pump(300 * time.Millisecond)
	if strings.Contains(p.since(m), "4321") {
		t.Errorf("Esc 뒤에 명령이 실행됨: %q", p.since(m))
	}
	p.run("awk 'BEGIN{print 5000+432}'", "5432") // 남은 글자나 열린 검색 화면이 있으면 실패
	// 낱말을 미리 넣고, Enter 는 입력줄에 넣기만
	m = p.mark()
	p.send("ghist expr\r")
	if !p.waitFor2(m, "› expr 4000 + 321", 3*time.Second) {
		t.Fatalf("미리 넣은 낱말로 검색이 안 됨: %q", p.since(m))
	}
	m = p.mark()
	p.send("\r")
	p.pump(500 * time.Millisecond)
	if strings.Contains(p.since(m), "4321") {
		t.Errorf("Enter 가 바로 실행함: %q", p.since(m))
	}
	p.run("", "4321") // 한 번 더 Enter 면 실행
	// -l 은 화면 없이 목록
	m = p.mark()
	out := p.run("ghist -l expr", "기록 파일:")
	if !strings.Contains(out, "expr 4000 + 321") || strings.Contains(p.since(m), "기록 검색›") {
		t.Errorf("ghist -l 목록이 다름: %q", out)
	}
}
