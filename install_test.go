package main

import (
	"bytes"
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
)

// ipty 는 install.sh 를 터미널(/dev/tty 있음)에서 돌리는 작은 도우미다.
type ipty struct {
	t    *testing.T
	m    *os.File
	cmd  *exec.Cmd
	mu   sync.Mutex
	out  bytes.Buffer
	done chan struct{}
}

func runInstallPty(t *testing.T, home string, args ...string) *ipty {
	t.Helper()
	// 시험 기계의 /usr/local/bin 은 보지 않게 빈 폴더를 준다
	return runInstallPtyEnv(t, home, []string{"GOSH_SYSBIN_DIR=" + t.TempDir()}, args...)
}

func runInstallPtyEnv(t *testing.T, home string, env []string, args ...string) *ipty {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip("pty 없음")
	}
	unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0)
	n, _ := unix.IoctlGetInt(int(m.Fd()), unix.TIOCGPTN)
	sl, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", append([]string{"install.sh"}, args...)...)
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}, env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = sl, sl, sl
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sl.Close()
	p := &ipty{t: t, m: m, cmd: cmd, done: make(chan struct{})}
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := m.Read(buf)
			if n > 0 {
				p.mu.Lock()
				p.out.Write(buf[:n])
				p.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() { cmd.Wait(); close(p.done) }()
	t.Cleanup(func() { cmd.Process.Kill(); m.Close() })
	return p
}

func (p *ipty) text() string { p.mu.Lock(); defer p.mu.Unlock(); return p.out.String() }

func (p *ipty) expect(s string) {
	p.t.Helper()
	end := time.Now().Add(20 * time.Second)
	for time.Now().Before(end) {
		if strings.Contains(p.text(), s) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.t.Fatalf("%q 이(가) 나오지 않음:\n%s", s, p.text())
}

func (p *ipty) send(s string) { p.m.WriteString(s) }

func (p *ipty) wait() string {
	p.t.Helper()
	select {
	case <-p.done:
	case <-time.After(60 * time.Second):
		p.t.Fatalf("install.sh 가 끝나지 않음:\n%s", p.text())
	}
	time.Sleep(50 * time.Millisecond)
	return p.text()
}

const jumpQ = "경유 서버 이름 (Enter=넣지 않음): "

const pxeQ = "PXE 서버 이름 (Enter=넣지 않음): "

// skipPXE 는 경유 질문 뒤에 나오는 PXE 서버 질문을 Enter 로 넘긴다.
func skipPXE(p *ipty) {
	p.t.Helper()
	p.expect(pxeQ)
	p.send("\r")
}

func readFile(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestInstallCshrcJump 는 install.sh 가 ~/.cshrc 에 경유 줄을 한 줄만, 묻고 나서, 기존 내용을 그대로 두고 더하는지 본다 (v1.12.0).
func TestInstallCshrcJump(t *testing.T) {
	if _, err := os.Stat(filepath.Join("dist", "gosh", "bin", "gosh")); err != nil {
		t.Skip("dist/gosh 없음")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 없음")
	}

	// 0) 기본값 없음: 그냥 Enter → 넣지 않고 넣을 줄만 안내
	h0 := t.TempDir()
	p := runInstallPty(t, h0, filepath.Join(t.TempDir(), "g"))
	p.expect("설치할까요?")
	p.send("\r")
	p.expect(jumpQ)
	p.send("\r")
	skipPXE(p)
	out := p.wait()
	if _, err := os.Stat(filepath.Join(h0, ".cshrc")); err == nil || !strings.Contains(out, "넣지 않았습니다") || !strings.Contains(out, "setenv GOSH_SSH_JUMP 경유서버이름") {
		t.Errorf("Enter 인데 .cshrc 를 만듦 또는 안내 없음: %s", out)
	}

	// 1) .cshrc 없음 → 이름 입력 → 그 한 줄로 새로 만듦
	h1, d1 := t.TempDir(), filepath.Join(t.TempDir(), "g")
	p = runInstallPty(t, h1, d1)
	p.expect("설치할까요?")
	p.send("\r")
	p.expect(jumpQ)
	p.send("jumphost\r")
	skipPXE(p)
	out = p.wait()
	if got := readFile(t, filepath.Join(h1, ".cshrc")); got != "setenv GOSH_SSH_JUMP jumphost\n" {
		t.Errorf("새 .cshrc 내용: %q\n%s", got, out)
	}

	// 2) 기존 .cshrc(끝 줄바꿈 없음, 600) → 이름 입력 → 한 줄만 더함, 권한·내용 그대로, 백업
	h2, d2 := t.TempDir(), filepath.Join(t.TempDir(), "g")
	rc := filepath.Join(h2, ".cshrc")
	orig := "if ( ! $?prompt ) exit\nalias ll 'ls -l'"
	os.WriteFile(rc, []byte(orig), 0600)
	p = runInstallPty(t, h2, d2)
	p.expect("설치할까요?")
	p.send("\r")
	p.expect(jumpQ)
	p.send("admin@jump9\r")
	skipPXE(p)
	out = p.wait()
	if got := readFile(t, rc); got != orig+"\nsetenv GOSH_SSH_JUMP admin@jump9\n" {
		t.Errorf("더한 .cshrc: %q\n%s", got, out)
	}
	if st, _ := os.Stat(rc); st.Mode().Perm() != 0600 {
		t.Errorf(".cshrc 권한이 바뀜: %v", st.Mode())
	}
	baks, _ := filepath.Glob(rc + ".gosh-bak.*")
	if len(baks) != 1 || readFile(t, baks[0]) != orig {
		t.Errorf("백업이 없거나 다름: %v", baks)
	}
	// 같은 곳에 다시 설치(바꿀 것 없음) → 묻지 않고 그대로, 줄은 하나
	p = runInstallPty(t, h2, d2)
	skipPXE(p)
	out = p.wait()
	if strings.Contains(out, jumpQ) || !strings.Contains(out, "이미 있어 그대로") {
		t.Errorf("두 번째 설치에서 또 물음: %s", out)
	}
	if got := readFile(t, rc); strings.Count(got, "GOSH_SSH_JUMP") != 1 {
		t.Errorf("줄이 둘: %q", got)
	}

	// 3) n → 그대로
	h3 := t.TempDir()
	os.WriteFile(filepath.Join(h3, ".cshrc"), []byte("set a=1\n"), 0644)
	p = runInstallPty(t, h3, filepath.Join(t.TempDir(), "g"))
	p.expect("설치할까요?")
	p.send("\r")
	p.expect(jumpQ)
	p.send("n\r")
	skipPXE(p)
	out = p.wait()
	if got := readFile(t, filepath.Join(h3, ".cshrc")); got != "set a=1\n" || !strings.Contains(out, "넣지 않았습니다") {
		t.Errorf("n 인데 바뀜: %q", got)
	}
	if baks, _ := filepath.Glob(filepath.Join(h3, ".cshrc.gosh-bak.*")); len(baks) != 0 {
		t.Errorf("n 인데 백업이 생김")
	}

	// 4) 주석으로 꺼 둔 줄 → 묻지 않음
	h4 := t.TempDir()
	os.WriteFile(filepath.Join(h4, ".cshrc"), []byte("#setenv GOSH_SSH_JUMP old\n"), 0644)
	p = runInstallPty(t, h4, filepath.Join(t.TempDir(), "g"))
	p.expect("설치할까요?")
	p.send("\r")
	skipPXE(p)
	out = p.wait()
	if strings.Contains(out, jumpQ) || readFile(t, filepath.Join(h4, ".cshrc")) != "#setenv GOSH_SSH_JUMP old\n" {
		t.Errorf("주석 줄이 있는데 물음/바뀜: %s", out)
	}

	// 5) 링크 → 고치지 않음
	h5 := t.TempDir()
	target := filepath.Join(t.TempDir(), "shared.cshrc")
	os.WriteFile(target, []byte("set shared=1\n"), 0644)
	os.Symlink(target, filepath.Join(h5, ".cshrc"))
	p = runInstallPty(t, h5, filepath.Join(t.TempDir(), "g"))
	p.expect("설치할까요?")
	p.send("\r")
	p.expect(jumpQ)
	p.send("jumphost\r")
	skipPXE(p)
	out = p.wait()
	if readFile(t, target) != "set shared=1\n" || !strings.Contains(out, "링크라") {
		t.Errorf("링크 대상이 바뀜: %s", out)
	}

	// 6) .tcshrc 가 있으면 tcsh 가 읽는 그쪽에
	h6 := t.TempDir()
	os.WriteFile(filepath.Join(h6, ".tcshrc"), []byte("set t=1\n"), 0644)
	p = runInstallPty(t, h6, filepath.Join(t.TempDir(), "g"))
	p.expect("설치할까요?")
	p.send("\r")
	p.expect(jumpQ)
	p.send("jumphost\r")
	skipPXE(p)
	p.wait()
	if readFile(t, filepath.Join(h6, ".tcshrc")) != "set t=1\nsetenv GOSH_SSH_JUMP jumphost\n" {
		t.Errorf(".tcshrc 에 안 들어감")
	}
	if _, err := os.Stat(filepath.Join(h6, ".cshrc")); err == nil {
		t.Errorf(".tcshrc 가 있는데 .cshrc 를 만듦")
	}

	// 7) 쓸 수 없는 이름 → 넣지 않음, 설치는 끝까지
	h7 := t.TempDir()
	p = runInstallPty(t, h7, filepath.Join(t.TempDir(), "g"))
	p.expect("설치할까요?")
	p.send("\r")
	p.expect(jumpQ)
	p.send("bad;name\r")
	skipPXE(p)
	out = p.wait()
	if _, err := os.Stat(filepath.Join(h7, ".cshrc")); err == nil || !strings.Contains(out, "설치 완료") {
		t.Errorf("잘못된 이름이 들어감 또는 설치 중단: %s", out)
	}

	// 8) 쓸 수 없는 .cshrc (root 는 건너뜀) → 설치는 계속
	if os.Geteuid() != 0 {
		h8 := t.TempDir()
		os.WriteFile(filepath.Join(h8, ".cshrc"), []byte("set r=1\n"), 0444)
		p = runInstallPty(t, h8, filepath.Join(t.TempDir(), "g"))
		p.expect("설치할까요?")
		p.send("\r")
		p.expect(jumpQ)
		p.send("jumphost\r")
		skipPXE(p)
		out = p.wait()
		if readFile(t, filepath.Join(h8, ".cshrc")) != "set r=1\n" || !strings.Contains(out, "쓸 수 없어") || !strings.Contains(out, "설치 완료") {
			t.Errorf("쓸 수 없는 .cshrc: %s", out)
		}
	}

	// 9) -y 와 터미널 없음 → 건드리지 않고 줄만 안내
	h9 := t.TempDir()
	p = runInstallPty(t, h9, "-y", filepath.Join(t.TempDir(), "g"))
	out = p.wait()
	if _, err := os.Stat(filepath.Join(h9, ".cshrc")); err == nil || !strings.Contains(out, "setenv GOSH_SSH_JUMP 경유서버이름") {
		t.Errorf("-y 인데 고침 또는 안내 없음: %s", out)
	}
	h10 := t.TempDir()
	cmd := exec.Command("bash", "install.sh", filepath.Join(t.TempDir(), "g"))
	cmd.Env = []string{"HOME=" + h10, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8", "GOSH_SYSBIN_DIR=" + t.TempDir()}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // 제어 터미널 없음
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("터미널 없는 설치 실패: %v\n%s", err, b)
	}
	if _, err := os.Stat(filepath.Join(h10, ".cshrc")); err == nil || !strings.Contains(string(b), "setenv GOSH_SSH_JUMP 경유서버이름") {
		t.Errorf("터미널 없을 때 고침 또는 안내 없음: %s", b)
	}

	// 10) 일찍 exit 하는 .cshrc(2번) 끝에 넣은 값도 gosh 가 읽음, gosh 없는 비대화형 csh 는 그대로
	if tc, err := exec.LookPath("tcsh"); err == nil {
		q := startGoshAt(t, d2, 24, 120, "HOME="+h2)
		if out := q.run("printenv GOSH_SSH_JUMP", "admin@jump9"); !strings.Contains(out, "admin@jump9") {
			t.Errorf("gosh 가 .cshrc 끝의 값을 못 읽음: %q", out)
		}
		c := exec.Command(tc, "-c", "printenv GOSH_SSH_JUMP; echo rc=$status")
		c.Env = []string{"HOME=" + h2, "PATH=" + os.Getenv("PATH")}
		b, _ := c.CombinedOutput()
		if !strings.Contains(string(b), "rc=1") {
			t.Errorf("비대화형 csh 는 .cshrc 앞에서 exit 해야 함: %s", b)
		}
	}
}

// TestInstallCshrcPXE 는 PXE 서버 질문(v1.20.0)이 경유 질문과 같은 약속을 지키는지,
// 두 줄을 한 번에 더해도 백업은 하나이고 원본 그대로인지 본다.
func TestInstallCshrcPXE(t *testing.T) {
	if _, err := os.Stat(filepath.Join("dist", "gosh", "bin", "gosh")); err != nil {
		t.Skip("dist/gosh 없음")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 없음")
	}
	install := func(home, dest, jump, pxe string) string {
		p := runInstallPty(t, home, dest)
		if _, err := os.Stat(filepath.Join(dest, "bin", "gosh")); err != nil {
			p.expect("설치할까요?")
			p.send("\r")
		}
		if jump != "-" {
			p.expect(jumpQ)
			p.send(jump + "\r")
		}
		if pxe != "-" {
			p.expect(pxeQ)
			p.send(pxe + "\r")
		}
		return p.wait()
	}

	// 두 질문에 모두 답함 → 두 줄, 백업 하나(원본 그대로)
	h, d := t.TempDir(), filepath.Join(t.TempDir(), "g")
	rc := filepath.Join(h, ".cshrc")
	orig := "set a=1\n"
	os.WriteFile(rc, []byte(orig), 0600)
	out := install(h, d, "jumphost", "pxe01, pxe02")
	want := orig + "setenv GOSH_SSH_JUMP jumphost\nsetenv GOSH_PXE_SERVERS pxe01,pxe02\n"
	if got := readFile(t, rc); got != want {
		t.Errorf(".cshrc: %q\n%s", got, out)
	}
	baks, _ := filepath.Glob(rc + ".gosh-bak.*")
	if len(baks) != 1 || readFile(t, baks[0]) != orig {
		t.Errorf("백업이 하나가 아니거나 원본과 다름: %v\n%s", baks, out)
	}
	// 다시 설치 → 둘 다 묻지 않음
	out = install(h, d, "-", "-")
	if strings.Contains(out, pxeQ) || readFile(t, rc) != want {
		t.Errorf("두 번째 설치에서 또 물음/바뀜: %s", out)
	}

	// 쓸 수 없는 이름 → 넣지 않고 설치는 끝까지
	for _, bad := range []string{"pxe01;reboot", "root@pxe01", "-pxe", "pxe01,,pxe02", "a!b"} {
		h := t.TempDir()
		out := install(h, filepath.Join(t.TempDir(), "g"), "", bad)
		if _, err := os.Stat(filepath.Join(h, ".cshrc")); err == nil || !strings.Contains(out, "설치 완료") {
			t.Errorf("%q 이(가) 들어감 또는 설치 중단: %s", bad, out)
		}
	}

	// 바꿀 것이 없는 업그레이드에서도 묻는다
	h2, d2 := t.TempDir(), filepath.Join(t.TempDir(), "g")
	install(h2, d2, "", "")
	out = install(h2, d2, "", "pxe01")
	if got := readFile(t, filepath.Join(h2, ".cshrc")); got != "setenv GOSH_PXE_SERVERS pxe01\n" || !strings.Contains(out, "바꿀 것이 없어") {
		t.Errorf("재설치 때 PXE 줄: %q\n%s", got, out)
	}

	// -y → 건드리지 않고 줄만 안내
	h3 := t.TempDir()
	p := runInstallPty(t, h3, "-y", filepath.Join(t.TempDir(), "g"))
	out = p.wait()
	if _, err := os.Stat(filepath.Join(h3, ".cshrc")); err == nil || !strings.Contains(out, "setenv GOSH_PXE_SERVERS pxe01,pxe02") {
		t.Errorf("-y 인데 고침 또는 안내 없음: %s", out)
	}
}

const sysbinQ = "를 번들 판으로 바꿀까요? (예전 파일은 백업) [y/N] "

// TestInstallSysbin 은 /usr/local/bin(시험에선 GOSH_SYSBIN_DIR)에 이미 있는 gossh·goscp 가 번들과 다를 때
// 한 번 묻고, 예일 때만 백업을 남기고 권한을 그대로 둔 채 바꾸는지, Enter·-y·링크·없는 파일은 그대로인지 본다 (v1.14.2).
func TestInstallSysbin(t *testing.T) {
	bundle := filepath.Join("dist", "gosh", "bin")
	if _, err := os.Stat(filepath.Join(bundle, "gossh")); err != nil {
		t.Skip("dist/gosh 없음")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 없음")
	}
	sleepBin, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep 없음")
	}
	sb := t.TempDir()
	env := []string{"GOSH_SYSBIN_DIR=" + sb}
	oldBytes, _ := os.ReadFile(sleepBin) // 다른 내용의 실행 파일 (실행 중 바꾸기도 본다)
	gossh := filepath.Join(sb, "gossh")
	if err := os.WriteFile(gossh, oldBytes, 0750); err != nil {
		t.Fatal(err)
	}
	os.Chmod(gossh, 0750)
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	os.Chtimes(gossh, old, old)
	// goscp 는 링크 (고치지 않음), toolhub 처럼 목록에 없는 건 보지 않음
	os.WriteFile(filepath.Join(sb, "real-goscp"), []byte("#!/bin/sh\necho old\n"), 0755)
	os.Symlink(filepath.Join(sb, "real-goscp"), filepath.Join(sb, "goscp"))
	dest := filepath.Join(t.TempDir(), "g")
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, ".cshrc"), []byte("#setenv GOSH_SSH_JUMP x\n#setenv GOSH_PXE_SERVERS x\n"), 0644) // 경유·PXE 질문은 건너뜀

	// 0) -y: 바꾸지 않고 명령만 안내
	p := runInstallPtyEnv(t, home, env, "-y", dest)
	out := p.wait()
	if b, _ := os.ReadFile(gossh); !bytes.Equal(b, oldBytes) || !strings.Contains(out, "이번 설치에서는 바꾸지 않았습니다") || strings.Contains(out, sysbinQ) {
		t.Fatalf("-y 인데 바꿈 또는 안내 없음:\n%s", out)
	}
	if !strings.Contains(out, "는 링크(") || !strings.Contains(out, "2026-01-02 03:04") {
		t.Errorf("링크 안내나 지금 파일 날짜가 없음:\n%s", out)
	}

	// 1) Enter: 바꾸지 않고, 다음 설치에서는 다시 묻지 않음
	p = runInstallPtyEnv(t, home, env, dest)
	p.expect(sysbinQ)
	p.send("\r")
	out = p.wait()
	if b, _ := os.ReadFile(gossh); !bytes.Equal(b, oldBytes) || !strings.Contains(out, "바꾸지 않았습니다") {
		t.Fatalf("Enter 인데 바꿈:\n%s", out)
	}
	p = runInstallPtyEnv(t, home, env, dest)
	out = p.wait()
	if strings.Contains(out, sysbinQ) || !strings.Contains(out, "지난번에 바꾸지 않기로 해") {
		t.Fatalf("Enter 한 두 파일을 다시 물음:\n%s", out)
	}

	// 2) 내용이 또 달라지면 다시 묻고, 예 → 실행 중이어도 바꾸고, 권한 그대로, 백업은 실행 권한 없이
	oldBytes = append(oldBytes, 0)
	os.WriteFile(gossh, oldBytes, 0750)
	run := exec.Command(gossh, "30")
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { run.Process.Kill(); run.Wait() })
	p = runInstallPtyEnv(t, home, env, dest)
	p.expect(sysbinQ)
	p.send("y\r")
	out = p.wait()
	want, _ := os.ReadFile(filepath.Join(dest, "bin", "gossh"))
	got, _ := os.ReadFile(gossh)
	if !bytes.Equal(got, want) || !strings.Contains(out, "바꿨습니다: "+gossh) {
		t.Fatalf("예 인데 바뀌지 않음:\n%s", out)
	}
	if fi, _ := os.Stat(gossh); fi.Mode().Perm() != 0750 {
		t.Errorf("권한이 바뀜: %v", fi.Mode().Perm())
	}
	baks, _ := filepath.Glob(filepath.Join(sb, ".gossh.gosh-bak.*"))
	if len(baks) != 1 {
		t.Fatalf("백업 %d 개:\n%s", len(baks), out)
	}
	if fi, _ := os.Stat(baks[0]); fi.Mode().Perm()&0111 != 0 {
		t.Errorf("백업에 실행 권한이 남음: %v", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(baks[0]); !bytes.Equal(b, oldBytes) {
		t.Errorf("백업 내용이 예전 파일과 다름")
	}
	if left, _ := filepath.Glob(filepath.Join(sb, ".gossh.gosh-new.*")); len(left) != 0 {
		t.Errorf("임시 파일이 남음: %v", left)
	}
	if b, _ := os.ReadFile(filepath.Join(sb, "real-goscp")); string(b) != "#!/bin/sh\necho old\n" {
		t.Errorf("링크 대상이 바뀜")
	}

	// 3) 같아졌으면 다시 묻지도 알리지도 않음. 없는 파일은 만들지 않음
	os.Remove(filepath.Join(sb, "goscp"))
	p = runInstallPtyEnv(t, home, env, dest)
	out = p.wait()
	if strings.Contains(out, "서버에 따로 설치된") {
		t.Errorf("같은데 다시 알림:\n%s", out)
	}
	if _, err := os.Lstat(filepath.Join(sb, "goscp")); err == nil {
		t.Errorf("없던 goscp 를 만듦")
	}
}
