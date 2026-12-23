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
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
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
	cmd.Env = []string{"HOME=" + h10, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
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
