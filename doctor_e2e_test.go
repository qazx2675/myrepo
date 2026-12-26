package main

import (
	"gosh/internal/rundir"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestDoctorKeys(t *testing.T) {
	got := docKeys([]byte("lLㅣ uㅕfㄹrㄱqㅂ\x1b[A\x1b[B\x1b[5~\x1b[6~\x1b[99zx\x03\x1b"))
	want := strings.Fields("l l l u u f f r r q q up down pgup pgdn q esc")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}

// TestE2EDoctor: 시험이 띄운 세션만 보이게 제한하고 대시보드·화면·-line 을 확인한다.
func TestE2EDoctor(t *testing.T) {
	home := buildHome(t)
	tmp := t.TempDir()
	s := startGoshAt(t, home, 30, 100, "TMPDIR="+tmp)
	pid := s.cmd.Process.Pid
	marker := filepath.Join(rundir.Path(home), "gosh_ver_"+strconv.Itoa(os.Getuid())+"_"+strconv.Itoa(pid))
	b, err := os.ReadFile(marker)
	if err != nil || !strings.HasPrefix(string(b), "gosh-session 1\nversion=") || !strings.Contains(string(b), "\nhome="+home+"\n") {
		t.Fatalf("표지: %v %q", err, b)
	}
	s.send("sleep 47\r")
	s.pump(700 * time.Millisecond)

	env := append(os.Environ(), "TMPDIR="+tmp, "GOSH_DOCTOR_PIDS="+strconv.Itoa(pid), "GOSH_ACTIVE=", "NO_COLOR=")
	run := func(args ...string) string {
		c := exec.Command(filepath.Join(home, "bin", "gosh"), args...)
		c.Env = env
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	line := run("-doctor", "-line")
	for _, w := range []string{" sessions=1 ", " users=1 ", " procs=3 ", " old=0 ", " stale_tmp=0 ", " orphan=0 ", " bundle=unknown"} {
		if !strings.Contains(line, w) {
			t.Errorf("-line 에 %q 없음: %q", w, line)
		}
	}
	if strings.Contains(line, "\x1b") || strings.Count(line, "\n") != 1 {
		t.Errorf("-line 형식: %q", line)
	}
	once := run("--doctor") // 터미널이 아니면 한 번 출력
	for _, w := range []string{"대시보드", strconv.Itoa(pid), " sleep", "GOSH_HOME   : " + home, "etc/gosh.csh: 정상", "하위 셸     :"} {
		if !strings.Contains(once, w) {
			t.Errorf("%q 없음:\n%s", w, once)
		}
	}
	if strings.Contains(once, "sleep 47") {
		t.Errorf("인자가 보임:\n%s", once)
	}
	if strings.Contains(once, "\x1b") {
		t.Errorf("색이 들어감: %q", once)
	}
	if out, err := exec.Command(filepath.Join(home, "bin", "gosh"), "-line").CombinedOutput(); err == nil {
		t.Errorf("-line 만 쓰면 실패해야 함: %s", out)
	}

	// 화면: 80x24
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0)
	n, _ := unix.IoctlGetInt(int(m.Fd()), unix.TIOCGPTN)
	sl, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	unix.IoctlSetWinsize(int(sl.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80})
	c := exec.Command(filepath.Join(home, "bin", "gosh"), "-doctor")
	c.Env = append(env, "TERM=xterm")
	c.Stdin, c.Stdout, c.Stderr = sl, sl, sl
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	sl.Close()
	defer c.Process.Kill() // 이 시험이 띄운 것
	p := &pterm{t: t, m: m, cmd: c, done: make(chan struct{}), data: make(chan []byte, 256)}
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
	go func() { c.Wait(); close(p.done) }()
	step := func(key, want string) {
		t.Helper()
		mark := p.mark()
		p.send(key)
		if !p.waitFor2(mark, want, 5*time.Second) {
			t.Fatalf("%q 뒤에 %q 없음:\n%q", key, want, p.since(mark))
		}
	}
	step("", "[R] 새로고침")
	step("l", "sessions=1")
	step("\x1b", "대시보드")
	step("ㅕ", "새 버전 "+Version+" 로 바꿀 세션")
	step("\x1b", "[R] 새로고침")
	step("f", "종료 대상")
	step("ㄱ", "종료 대상")
	step("\x1b", "[R] 새로고침")
	step("\x1b[6~", "터미널      :")
	p.send("ㅂ")
	if code, ok := p.exitCode(5 * time.Second); !ok || code != 0 {
		t.Fatalf("Q 로 끝나지 않음: %v %d", ok, code)
	}

	// 점검은 세션을 건드리지 않는다
	select {
	case <-s.done:
		t.Fatal("세션이 끝남")
	default:
	}
	s.send("\x03")
	s.pump(400 * time.Millisecond)
	s.send("exit\r")
	if _, ok := s.exitCode(8 * time.Second); !ok {
		t.Fatalf("exit 안 됨:\n%q", s.out.String())
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Errorf("종료 뒤 표지가 남음: %v", err)
	}
}
