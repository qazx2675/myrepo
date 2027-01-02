package main

import (
	"gosh/internal/rundir"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/sess"
)

// 여기의 모든 시험은 자기 GOSH_HOME·TMPDIR 을 쓰고 GOSH_DOCTOR_PIDS 로 자기가 띄운 세션만 대상으로 한다.

// upHome 은 old·new 두 버전을 만들고 bin/gosh 에 old 를 둔다. 두 번째 값은 bin 에 새 파일을 놓는 함수다 (install.sh 와 같은 mv).
func upHome(t *testing.T) (home, tmp string, install func(src string)) {
	t.Helper()
	base := buildHome(t)
	home, tmp = t.TempDir(), t.TempDir()
	upRun = rundir.Path(home)
	os.Chmod(home, 0755)
	exec.Command("cp", "-a", filepath.Join(base, "etc"), filepath.Join(base, "var"), home).Run()
	os.Mkdir(filepath.Join(home, "bin"), 0755)
	for _, v := range []string{"8.0.1", "8.0.2"} {
		c := exec.Command("go", "build", "-ldflags", "-X main.Version="+v, "-o", filepath.Join(home, v), ".")
		c.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, out)
		}
	}
	install = func(src string) {
		t.Helper()
		dst := filepath.Join(home, "bin", "gosh")
		if out, err := exec.Command("cp", filepath.Join(home, src), dst+".new").CombinedOutput(); err != nil {
			t.Fatalf("cp: %s", out)
		}
		os.Chmod(dst+".new", 0755)
		if _, err := os.Stat(dst); err == nil {
			os.Rename(dst, dst+".old")
		}
		if err := os.Rename(dst+".new", dst); err != nil {
			t.Fatal(err)
		}
	}
	install("8.0.1")
	return
}

type procID struct {
	pid   int
	start string
	state string
	ppid  int
}

func procOf(pid int) (p procID) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return
	}
	f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
	p.pid, p.state, p.start = pid, f[0], f[19]
	p.ppid, _ = strconv.Atoi(f[1])
	return
}

// childOf 는 이름이 name 인 자식을 찾는다.
func childOf(t *testing.T, pid int, name string) procID {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		ds, _ := filepath.Glob("/proc/[0-9]*")
		for _, d := range ds {
			n, _ := strconv.Atoi(filepath.Base(d))
			if p := procOf(n); p.pid > 0 && p.ppid == pid && p.state != "Z" {
				if c, _ := os.ReadFile(d + "/comm"); strings.TrimSpace(string(c)) == name {
					return p
				}
			}
		}
	}
	t.Fatalf("%d 의 자식 %s 없음", pid, name)
	return procID{}
}

func sameProc(t *testing.T, what string, p procID) {
	t.Helper()
	if n := procOf(p.pid); n.start != p.start || n.state == "Z" {
		t.Errorf("%s 가 바뀌거나 끝남: %+v → %+v", what, p, n)
	}
}

// upRun 은 upHome 이 만든 설치 폴더의 실행 파일 자리이다.
var upRun string

func markerOf(tmp string, pid int) string {
	b, _ := os.ReadFile(filepath.Join(upRun, fmt.Sprintf("gosh_ver_%d_%d", os.Getuid(), pid)))
	return string(b)
}

func waitMarker(t *testing.T, tmp string, pid int, want string, d time.Duration, ps ...*pterm) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); {
		if strings.Contains(markerOf(tmp, pid), want) {
			return
		}
		if len(ps) == 0 {
			time.Sleep(50 * time.Millisecond)
		}
		for _, p := range ps {
			p.pump(50 * time.Millisecond)
		}
	}
	out := ""
	if len(ps) > 0 {
		out = ps[0].out.String()
	}
	t.Fatalf("표지에 %q 없음: %q\n%q", want, markerOf(tmp, pid), out)
}

// startDoctor 는 pids 만 볼 수 있는 대시보드를 새 PTY 에 띄운다.
func startDoctor(t *testing.T, home, tmp string, pids ...int) *pterm {
	t.Helper()
	var l []string
	for _, p := range pids {
		l = append(l, strconv.Itoa(p))
	}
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
	unix.IoctlSetWinsize(int(sl.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 30, Col: 100})
	c := exec.Command(filepath.Join(home, "bin", "gosh"), "-doctor")
	c.Env = append(os.Environ(), "TMPDIR="+tmp, "GOSH_DOCTOR_PIDS="+strings.Join(l, ","), "GOSH_ACTIVE=", "NO_COLOR=", "TERM=xterm")
	c.Stdin, c.Stdout, c.Stderr = sl, sl, sl
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	sl.Close()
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
	t.Cleanup(func() { c.Process.Kill(); m.Close() })
	p.key("", "[R] 새로고침")
	return p
}

func (p *pterm) key(k, want string) {
	p.t.Helper()
	m := p.mark()
	if k != "" {
		p.send(k)
	}
	if !p.waitFor2(m, want, 9*time.Second) {
		p.t.Fatalf("%q 뒤에 %q 없음:\n%q", k, want, p.since(m))
	}
}

func fdList(t *testing.T, pid int) string {
	t.Helper()
	ds, _ := os.ReadDir("/proc/" + strconv.Itoa(pid) + "/fd")
	var l []string
	for _, d := range ds {
		n, _ := os.Readlink("/proc/" + strconv.Itoa(pid) + "/fd/" + d.Name())
		l = append(l, d.Name()+"="+regexp.MustCompile(`\d+`).ReplaceAllString(n, "N"))
	}
	return strings.Join(l, " ")
}

func envOf(pid int) string {
	b, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	return string(b)
}

func TestE2EUpgradeInPlace(t *testing.T) {
	home, tmp, install := upHome(t)
	s := startGoshAt(t, home, 24, 90, "TMPDIR="+tmp)
	pid := s.cmd.Process.Pid
	sh := childOf(t, pid, "tcsh")
	if m := markerOf(tmp, pid); !strings.Contains(m, "version=8.0.1\n") || !strings.Contains(m, "caps=upgrade,save,find\n") {
		t.Fatalf("표지: %q", m)
	}
	work := t.TempDir()
	s.run("cd "+work, work)
	s.run("alias zz 'echo alias-kept'; set v1=var-kept; echo set-ok", "set-ok")
	s.run("sleep 321 &", "[1]")
	job := childOf(t, sh.pid, "sleep")
	kinds := func() string { // 번호는 여는 순서에 따라 달라지므로 종류와 수만 본다
		l := strings.Fields(regexp.MustCompile(`\d+=`).ReplaceAllString(fdList(t, pid), ""))
		sort.Strings(l)
		return strings.Join(l, " ")
	}
	fds := kinds()
	s.run("echo before-swap", "\nbefore-swap")
	install("8.0.2")
	// vim 이 열려 있는 동안에는 바뀌지 않는다
	s.send("vim -u NONE keep.txt\r")
	s.pump(700 * time.Millisecond)
	s.send("iunsaved text")
	vim := childOf(t, sh.pid, "vim")
	d := startDoctor(t, home, tmp, pid)
	d.key("u", "세션 1개를 바꿀까요?")
	d.key("y", "대기 중")
	waitMarker(t, tmp, pid, "state=waiting", time.Second, s)
	s.pump(1500 * time.Millisecond)
	sameProc(t, "vim", vim)
	if m := markerOf(tmp, pid); !strings.Contains(m, "version=8.0.1\n") {
		t.Fatalf("vim 이 열려 있는데 바뀜: %q", m)
	}
	s.send("\x1b")
	s.pump(200 * time.Millisecond)
	s.send(":wq\r")
	waitMarker(t, tmp, pid, "state=done", 8*time.Second, s)
	s.pump(400 * time.Millisecond)
	d.key("", "바뀜 → 8.0.2")
	d.send("q")
	if b, _ := os.ReadFile(filepath.Join(work, "keep.txt")); string(b) != "unsaved text\n" {
		t.Errorf("vim 내용: %q", b)
	}

	if m := markerOf(tmp, pid); !strings.Contains(m, "version=8.0.2\n") || !strings.Contains(m, "caps=upgrade,save,find\n") {
		t.Errorf("표지: %q", m)
	}
	if e, _ := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe"); e != filepath.Join(home, "bin", "gosh") {
		t.Errorf("실행 파일: %q", e)
	}
	if c, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm"); string(c) != "gosh\n" {
		t.Errorf("프로세스 이름: %q", c)
	}
	sameProc(t, "tcsh", sh)
	sameProc(t, "작업", job)
	if p := procOf(sh.pid); p.ppid != pid {
		t.Errorf("tcsh 의 부모: %d", p.ppid)
	}

	// 바꾸기 전에 친 기록: 첫 ↑ 는 vim, 두 번째는 그 앞 명령
	mh := s.mark()
	s.send("\x1b[A")
	s.send("\x1b[A")
	if !s.waitFor2(mh, "echo before-swap", 2*time.Second) {
		t.Errorf("기록이 이어지지 않음: %q", s.since(mh))
	}
	s.run("", "\nbefore-swap")
	s.run("zz", "alias-kept")
	s.run("echo $v1", "var-kept")
	s.run("pwd", work)
	s.run("jobs", "sleep 321")

	// 크기 변경
	m := s.mark()
	unix.IoctlSetWinsize(int(s.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 120})
	s.cmd.Process.Signal(syscall.SIGWINCH)
	s.pump(900 * time.Millisecond)
	if out := s.run("stty size", " 120"); strings.Contains(out, " 90\r") {
		t.Errorf("크기: %q", s.since(m))
	}

	// Ctrl+C, 새 자식의 fd·환경에 넘겨주기 흔적이 없음
	s.send("sleep 323\r")
	var fg procID
	for i := 0; i < 40 && fg.pid == 0; i++ {
		ds, _ := filepath.Glob("/proc/[0-9]*")
		for _, x := range ds {
			n, _ := strconv.Atoi(filepath.Base(x))
			if c, _ := os.ReadFile(x + "/cmdline"); string(c) == "sleep\x00323\x00" && procOf(n).ppid == sh.pid {
				fg = procOf(n)
			}
		}
		s.pump(50 * time.Millisecond)
	}
	if fg.pid == 0 {
		t.Fatal("sleep 323 없음")
	}
	if a, b := fdList(t, job.pid), fdList(t, fg.pid); a != b {
		t.Errorf("자식의 fd 가 달라짐: 전 %s / 후 %s", a, b)
	}
	for _, w := range []string{"handoff", "HANDOFF", "resume"} {
		if strings.Contains(envOf(fg.pid)+envOf(pid), w) {
			t.Errorf("환경에 %s", w)
		}
	}
	if l := kinds(); l != fds {
		t.Errorf("gosh 의 fd 가 달라짐: 전 %s / 후 %s", fds, l)
	}
	mk := s.mark()
	s.send("\x03")
	if !s.waitPrompt(mk) || procOf(fg.pid).start == fg.start && procOf(fg.pid).state != "Z" {
		t.Errorf("Ctrl+C 가 안 됨: %q", s.since(mk))
	}

	// 한 번 더 (이미 새 버전): 아무 일도 없어야 한다
	s.cmd.Process.Signal(syscall.SIGUSR1)
	waitMarker(t, tmp, pid, "seq=2\nstate=done", 5*time.Second, s)
	s.run("echo again-ok", "again-ok")

	s.run("kill %1", "")
	s.pump(300 * time.Millisecond)
	s.send("exit\r")
	if c, ok := s.exitCode(8 * time.Second); !ok {
		t.Fatalf("exit 안 됨: %v %d\n%q", ok, c, s.out.String())
	}
	if markerOf(tmp, pid) != "" {
		t.Error("종료 뒤 표지가 남음")
	}
	// 터미널 설정이 처음(새 PTY 의 기본값)으로 돌아왔는지
	now, err := unix.IoctlGetTermios(int(s.m.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	m2, _ := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	defer m2.Close()
	def, _ := unix.IoctlGetTermios(int(m2.Fd()), unix.TCGETS)
	if now.Iflag != def.Iflag || now.Oflag != def.Oflag || now.Lflag != def.Lflag || now.Cflag != def.Cflag || now.Cc != def.Cc {
		t.Errorf("stty 가 돌아오지 않음: %+v / %+v", now, def)
	}
	if l, _ := filepath.Glob(filepath.Join(tmp, "gosh*")); len(l) > 0 {
		t.Errorf("임시 파일이 남음: %v", l)
	}
}

// TestE2EUpgradeScreen: 바뀌는 순간 화면(프롬프트·바)과 커서가 그대로인지, 그 사이에 친 글자를 잃지 않는지.
func TestE2EUpgradeScreen(t *testing.T) {
	home, tmp, install := upHome(t)
	s := startGoshAt(t, home, 24, 90, "TMPDIR="+tmp)
	pid := s.cmd.Process.Pid
	s.run("echo one; echo two", "two")
	snap := func() (l []string, r, c int) {
		x := newScreen(24, 90)
		x.feed(s.out.Bytes())
		return x.lines(), x.r, x.c
	}
	install("8.0.2")
	a, r1, c1 := snap()
	s.cmd.Process.Signal(syscall.SIGUSR1)
	waitMarker(t, tmp, pid, "state=done", 8*time.Second, s)
	s.pump(300 * time.Millisecond)
	b, r2, c2 := snap()
	if r1 != r2 || c1 != c2 {
		t.Errorf("커서: %d,%d → %d,%d", r1, c1, r2, c2)
	}
	diff := 0
	for i := range a {
		if a[i] != b[i] {
			diff++
			if !strings.Contains(strings.ReplaceAll(b[i], "\x00", ""), "새 버전 8.0.2") {
				t.Errorf("%d 줄: %q → %q", i, a[i], b[i])
			}
		}
	}
	if diff != 1 {
		t.Errorf("바뀐 줄 %d\n%s", diff, strings.Join(b, "\n"))
	}

	// 되풀이하며 바꾸는 동안 계속 친다: 한 글자도 잃거나 겹치지 않아야 한다
	for i := 0; i < 6; i++ {
		install([]string{"8.0.1", "8.0.2"}[i%2])
		m := s.mark()
		word := fmt.Sprintf("echo typed-%d-abcdefghijklmnopqrstuvwxyz", i)
		s.cmd.Process.Signal(syscall.SIGUSR1)
		time.Sleep(time.Duration(i*45) * time.Millisecond)
		for _, c := range word {
			s.m.Write([]byte(string(c)))
			time.Sleep(4 * time.Millisecond)
		}
		s.send("\r")
		if !s.waitFor2(m, "\ntyped-"+strconv.Itoa(i)+"-abcdefghijklmnopqrstuvwxyz\r", 5*time.Second) {
			t.Fatalf("%d: 글자를 잃음\n%q", i, s.since(m))
		}
		waitMarker(t, tmp, pid, fmt.Sprintf("seq=%d\nstate=done", i+2), 8*time.Second, s)
	}
	s.send("exit\r")
	if _, ok := s.exitCode(8 * time.Second); !ok {
		t.Fatalf("exit 안 됨:\n%q", s.out.String())
	}
}

func TestE2EUpgradeFailure(t *testing.T) {
	home, tmp, install := upHome(t)
	s := startGoshAt(t, home, 24, 90, "TMPDIR="+tmp)
	pid := s.cmd.Process.Pid
	sh := childOf(t, pid, "tcsh")
	bin := filepath.Join(home, "bin", "gosh")
	os.WriteFile(filepath.Join(home, "bad"), []byte("not a program"), 0755)
	// 시험 실행(-handoff-check)은 통과하지만 exec 하면 세션이 끊기는 감싸개
	os.WriteFile(filepath.Join(home, "wrap"), []byte("#!/bin/sh\nexec "+home+"/8.0.2 \"$@\"\n"), 0755)
	src := filepath.Join(t.TempDir(), "slow.go")
	os.WriteFile(src, []byte("package main\n\nimport \"time\"\n\nfunc main() { time.Sleep(20 * time.Second) }\n"), 0644)
	if out, err := exec.Command("go", "build", "-o", filepath.Join(home, "slow"), src).CombinedOutput(); err != nil {
		t.Fatalf("build: %s", out)
	}
	exec.Command("cp", mustLook("sleep"), filepath.Join(home, "other")).Run()
	good := func() { install("8.0.2") }
	for i, c := range []struct {
		prep func()
		want string
	}{
		{func() { install("bad") }, "실행 파일이 아님"},
		{func() { install("wrap") }, "실행 파일이 아님"},
		{func() { install("slow") }, "응답하지 않음"},
		{func() { install("other") }, "이어받을 수 없는"},
		{func() { good(); os.Chmod(bin, 0777) }, "다른 사용자가"},
		{func() { good(); os.Rename(bin, bin+".x"); os.Symlink(bin+".x", bin) }, "열 수 없음"},
		{func() { os.Remove(bin); good(); os.Chmod(filepath.Join(home, "bin"), 0777) }, "설치 폴더를"},
	} {
		c.prep()
		s.cmd.Process.Signal(syscall.SIGUSR1)
		waitMarker(t, tmp, pid, fmt.Sprintf("seq=%d\nstate=failed", i+1), 9*time.Second, s)
		if m := markerOf(tmp, pid); !strings.Contains(m, c.want) || !strings.Contains(m, "version=8.0.1\n") {
			t.Errorf("%d: %q", i, m)
		}
		s.run(fmt.Sprintf("echo alive-%d", i), fmt.Sprintf("\nalive-%d", i))
		sameProc(t, "tcsh", sh)
	}
	os.Chmod(filepath.Join(home, "bin"), 0755)
	// 대시보드에도 이유가 나온다 (대시보드는 정상 파일로 띄운다)
	good()
	os.Chmod(bin, 0777)
	d := startDoctor(t, home, tmp, pid)
	d.key("u", "세션 1개를 바꿀까요?")
	d.key("y", "바꾸지 못함: 새 파일을 다른 사용자가")
	d.send("q")
	// 고치면 그다음 요청은 된다
	os.Chmod(bin, 0755)
	s.cmd.Process.Signal(syscall.SIGUSR1)
	waitMarker(t, tmp, pid, "state=done", 8*time.Second, s)
	sameProc(t, "tcsh", sh)
	s.run("echo fine", "\nfine")
	s.send("exit\r")
	if _, ok := s.exitCode(8 * time.Second); !ok {
		t.Fatalf("exit 안 됨:\n%q", s.out.String())
	}
}

// handoffWrap 은 새 버전인 척하는 프로그램이다. 시험 실행은 통과시키고, exec 뒤에는 상태를 망가뜨려 진짜 새 버전에 넘긴다.
const handoffWrap = `package main

import (
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	home := os.Getenv("WRAP_HOME")
	if os.Args[1] == "-handoff-check" {
		b, _ := io.ReadAll(os.Stdin)
		os.WriteFile(home+"/checked", b, 0600)
		if mode, _ := os.ReadFile(home + "/mode"); string(mode) == "slow" {
			f, _ := os.OpenFile(home+"/checks", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			f.WriteString("x")
			f.Close()
			time.Sleep(700 * time.Millisecond)
		}
		os.Stdout.WriteString("handoff-ok 8.0.2\n")
		return
	}
	fd, _ := strconv.Atoi(os.Args[2])
	b, _ := io.ReadAll(os.NewFile(uintptr(fd), "h"))
	os.WriteFile(home+"/handed", b, 0600)
	s := string(b)
	mode, _ := os.ReadFile(home + "/mode")
	switch string(mode) {
	case "cut":
		s = s[:len(s)/2]
	case "pid":
		s = regexp.MustCompile("\"PID\":[0-9]+").ReplaceAllString(s, "\"PID\":1")
	case "panic":
		s = regexp.MustCompile("\"LayCur\":[0-9]+").ReplaceAllString(s, "\"LayCur\":999999")
		s = strings.Replace(s, "\"Cols\":90", "\"Cols\":95", 1)
	}
	var p [2]int
	syscall.Pipe(p[:])
	syscall.Write(p[1], []byte(s))
	syscall.Close(p[1])
	syscall.Dup3(p[0], fd, 0)
	if p[0] != fd {
		syscall.Close(p[0])
	}
	syscall.Exec(home+"/8.0.2", append([]string{"gosh"}, os.Args[1:]...), os.Environ())
}
`

// TestE2EUpgradeRescue: exec 뒤에 이어받지 못해도 stty 는 원래대로 돌아오고, PTY 를 알 수 있으면 하위 셸이 살아 있다.
func TestE2EUpgradeRescue(t *testing.T) {
	home, tmp, install := upHome(t)
	src := filepath.Join(t.TempDir(), "wrap.go")
	os.WriteFile(src, []byte(handoffWrap), 0644)
	if out, err := exec.Command("go", "build", "-o", filepath.Join(home, "wrapelf"), src).CombinedOutput(); err != nil {
		t.Fatalf("build: %s", out)
	}
	for _, mode := range []string{"cut", "pid", "panic"} {
		t.Run(mode, func(t *testing.T) {
			install("8.0.1")
			os.WriteFile(filepath.Join(home, "mode"), []byte(mode), 0644)
			s := startGoshAt(t, home, 24, 90, "TMPDIR="+tmp, "WRAP_HOME="+home)
			pid := s.cmd.Process.Pid
			sh := childOf(t, pid, "tcsh")
			s.run("set v1=var-kept; echo set-ok", "set-ok")
			// 앞의 세션이 물려받기 전 설정 = 새 PTY 의 기본값
			m2, _ := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
			defer m2.Close()
			def, _ := unix.IoctlGetTermios(int(m2.Fd()), unix.TCGETS)
			if raw, _ := unix.IoctlGetTermios(int(s.m.Fd()), unix.TCGETS); raw.Lflag&unix.ICANON != 0 {
				t.Fatal("시험 전에 raw 가 아님")
			}
			install("wrapelf")
			m := s.mark()
			s.cmd.Process.Signal(syscall.SIGUSR1)
			if mode != "cut" {
				if !s.waitFor2(m, "이어받지 못했습니다", 8*time.Second) {
					t.Fatalf("안내가 없음: %q", s.since(m))
				}
				waitMarker(t, tmp, pid, "state=failed 이어받지", 3*time.Second, s)
				if k := markerOf(tmp, pid); !strings.Contains(k, "version=8.0.2\n") || !strings.Contains(k, "caps=\n") {
					t.Errorf("표지: %q", k)
				}
				sameProc(t, "tcsh", sh)
				m = s.mark()
				s.send("echo $v1; stty size\r")
				if !s.waitFor2(m, "\nvar-kept", 4*time.Second) || !s.waitFor2(m, "24 90", 2*time.Second) {
					t.Errorf("셸이 이어지지 않음: %q", s.since(m))
				}
				m = s.mark()
				s.send("sleep 322\r")
				s.pump(400 * time.Millisecond)
				s.send("\x03")
				s.send("echo after-int\r")
				if !s.waitFor2(m, "\nafter-int", 4*time.Second) {
					t.Errorf("Ctrl+C 가 안 됨: %q", s.since(m))
				}
				s.send("exit 3\r")
			}
			code, ok := s.exitCode(8 * time.Second)
			if want := map[string]int{"cut": 1, "pid": 3, "panic": 3}[mode]; !ok || code != want {
				t.Fatalf("종료 %v %d (원함 %d)\n%q", ok, code, want, s.since(m))
			}
			s.pump(100 * time.Millisecond)
			if mode == "cut" && !strings.Contains(s.since(m), "이어받지 못했습니다") {
				t.Errorf("안내가 없음: %q", s.since(m))
			}
			now, err := unix.IoctlGetTermios(int(s.m.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}
			const l = unix.ISIG | unix.ICANON | unix.IEXTEN | unix.ECHO | unix.ECHOE | unix.ECHOK
			if now.Lflag&l != l || now.Iflag&(unix.ICRNL|unix.IXON) != unix.ICRNL|unix.IXON || now.Oflag&(unix.OPOST|unix.ONLCR) != unix.OPOST|unix.ONLCR {
				t.Errorf("stty 가 정상이 아님: %+v", now)
			}
			if mode != "cut" && (now.Iflag != def.Iflag || now.Oflag != def.Oflag || now.Lflag != def.Lflag || now.Cflag != def.Cflag || now.Cc != def.Cc) {
				t.Errorf("stty 가 처음과 다름: %+v / %+v", now, def)
			}
			a, _ := os.ReadFile(filepath.Join(home, "checked"))
			b, _ := os.ReadFile(filepath.Join(home, "handed"))
			if len(a) == 0 || string(a) != string(b) {
				t.Errorf("시험한 상태와 넘긴 상태가 다름:\n%s\n%s", a, b)
			}
			if l, _ := filepath.Glob(filepath.Join(tmp, "gosh*")); len(l) > 0 {
				t.Errorf("임시 파일이 남음: %v", l)
			}
		})
	}
}

// TestE2EUpgradeMoved: 새 파일이 확인하는 사이 화면 크기가 바뀌면, 바뀐 상태로 다시 확인한 뒤에 넘긴다.
func TestE2EUpgradeMoved(t *testing.T) {
	home, tmp, install := upHome(t)
	src := filepath.Join(t.TempDir(), "wrap.go")
	os.WriteFile(src, []byte(handoffWrap), 0644)
	if out, err := exec.Command("go", "build", "-o", filepath.Join(home, "wrapelf"), src).CombinedOutput(); err != nil {
		t.Fatalf("build: %s", out)
	}
	install("8.0.1")
	os.WriteFile(filepath.Join(home, "mode"), []byte("slow"), 0644)
	s := startGoshAt(t, home, 24, 90, "TMPDIR="+tmp, "WRAP_HOME="+home)
	pid := s.cmd.Process.Pid
	sh := childOf(t, pid, "tcsh")
	install("wrapelf")
	s.cmd.Process.Signal(syscall.SIGUSR1)
	checks := func() int { b, _ := os.ReadFile(filepath.Join(home, "checks")); return len(b) }
	for i := 0; i < 80 && checks() == 0; i++ {
		s.pump(50 * time.Millisecond)
	}
	unix.IoctlSetWinsize(int(s.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 31, Col: 97})
	waitMarker(t, tmp, pid, "state=done", 12*time.Second, s)
	sameProc(t, "tcsh", sh)
	if n := checks(); n != 2 {
		t.Errorf("확인 횟수 %d (원함 2)", n)
	}
	a, _ := os.ReadFile(filepath.Join(home, "checked"))
	b, _ := os.ReadFile(filepath.Join(home, "handed"))
	if string(a) != string(b) || !strings.Contains(string(b), "\"Rows\":31") || !strings.Contains(string(b), "\"Cols\":97") {
		t.Errorf("넘긴 상태:\n%s\n%s", a, b)
	}
	s.send("exit\r")
	s.exitCode(8 * time.Second)
}

// TestE2EUpgradeOwner: 세션을 시작한 실행 파일의 주인은 교체를 거듭해도 이어진다. 그룹이 쓸 수 있거나 다른 주인이면 거절.
func TestE2EUpgradeOwner(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("주인을 바꾸려면 root 가 필요")
	}
	const admin, other = 54321, 54322 // 계정을 만들지 않고 번호만 쓴다
	home, tmp, install := upHome(t)
	bin := filepath.Join(home, "bin", "gosh")
	put := func(src string, uid int, mode os.FileMode) {
		install(src)
		os.Chown(bin, uid, 0)
		os.Chmod(bin, mode)
	}
	os.Chown(home, admin, 0)
	os.Chown(filepath.Join(home, "bin"), admin, 0)
	put("8.0.1", admin, 0755)
	s := startGoshAt(t, home, 24, 90, "TMPDIR="+tmp)
	pid := s.cmd.Process.Pid
	sh := childOf(t, pid, "tcsh")
	for i, c := range []struct {
		src  string
		uid  int
		mode os.FileMode
		want string
	}{
		{"8.0.2", 0, 0755, "state=done"},
		{"8.0.1", admin, 0755, "state=done"}, // 앞의 교체로 실행 파일은 root 것이 되었지만 처음 주인을 기억한다
		{"8.0.2", admin, 0775, "state=failed 새 파일을 다른 사용자가"},
		{"8.0.2", admin, 0757, "state=failed 새 파일을 다른 사용자가"},
		{"8.0.2", other, 0755, "state=failed 새 파일을 다른 사용자가"},
		{"8.0.2", admin, 0755, "state=done"},
	} {
		put(c.src, c.uid, c.mode)
		s.cmd.Process.Signal(syscall.SIGUSR1)
		waitMarker(t, tmp, pid, fmt.Sprintf("seq=%d\n%s", i+1, c.want), 9*time.Second, s)
		sameProc(t, "tcsh", sh)
	}
	if k := markerOf(tmp, pid); !strings.Contains(k, "version=8.0.2\n") {
		t.Errorf("표지: %q", k)
	}
	s.send("exit\r")
	s.exitCode(8 * time.Second)
}

// TestE2EDoctorNotSession: 다른 터미널에서 도는 gosh ipinfo·kspart·-doctor·-autostart-check 는 세션으로 보이지 않는다.
func TestE2EDoctorNotSession(t *testing.T) {
	home, tmp, _ := upHome(t)
	bin := filepath.Join(home, "bin", "gosh")
	if out, err := exec.Command("go", "build", "-o", filepath.Join(home, "bin", "kspart"), "./cmd/kspart").CombinedOutput(); err != nil {
		t.Fatalf("build: %s", out)
	}
	s := startGoshAt(t, home, 24, 90, "TMPDIR="+tmp)
	want := s.cmd.Process.Pid
	for _, args := range [][]string{{bin, "ipinfo"}, {filepath.Join(home, "bin", "kspart")}, {bin, "-doctor"}, {bin, "-autostart-check"}} {
		seen := 0
		for i := 0; i < 5; i++ {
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
			c := exec.Command(args[0], args[1:]...)
			// 세션 안의 셸에서 물려받을 수 있는 값까지 넣는다
			c.Env = append(os.Environ(), "TMPDIR="+tmp, "HOME="+tmp, "TERM=xterm", "GOSH_ACTIVE=1", "GOSH_HOME="+home, "GOSH_PID="+strconv.Itoa(want), "GOSH_DOCTOR_PIDS=1")
			c.Stdin, c.Stdout, c.Stderr = sl, sl, sl
			c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			sl.Close()
			done := make(chan struct{})
			go func() { c.Wait(); close(done) }()
			for end := time.Now().Add(400 * time.Millisecond); time.Now().Before(end); {
				p := procOf(c.Process.Pid)
				sn := sess.Collect(sess.Opts{ProcRoot: "/proc", DevRoot: "/dev", Home: home, Version: "8.0.1",
					Only: map[int]bool{want: true, c.Process.Pid: true}})
				if len(sn.Sessions) != 1 || sn.Sessions[0].PID != want {
					t.Errorf("%v: %+v", args, sn.Sessions)
				}
				if p.pid == 0 || p.state == "Z" {
					break
				}
				seen++
			}
			c.Process.Kill()
			<-done
			m.Close()
		}
		t.Logf("%v: 떠 있는 동안 %d번 봄", args[1:], seen)
		if seen == 0 {
			t.Errorf("%v: 떠 있는 동안 한 번도 보지 못함", args)
		}
	}
	s.send("exit\r")
	s.exitCode(8 * time.Second)
}

// TestE2EDoctorStop: 표지가 없는(교체를 모르는) 세션만 종료되고, 확인 글자가 틀리면 아무것도 종료하지 않는다.
func TestE2EDoctorStop(t *testing.T) {
	home, tmp, install := upHome(t)
	mk := func() (*pterm, int) {
		p := startGoshAt(t, home, 24, 90, "TMPDIR="+tmp)
		return p, p.cmd.Process.Pid
	}
	a, pa := mk()
	b, pb := mk()
	install("8.0.2") // a·b 는 옛 버전이 된다
	c, pc := mk()    // 새 버전: 대상이 아님
	for _, p := range []int{pa, pb} {
		os.Remove(filepath.Join(upRun, fmt.Sprintf("gosh_ver_%d_%d", os.Getuid(), p)))
	}
	aSh, bSh, cSh := childOf(t, pa, "tcsh"), childOf(t, pb, "tcsh"), childOf(t, pc, "tcsh")

	d := startDoctor(t, home, tmp, pa, pb, pc)
	d.key("u", "직접 exit 후 다시 접속해야 합니다")
	if strings.Contains(d.out.String(), "바꿀까요") {
		t.Error("바꿀 세션이 없는데 물어봄")
	}
	d.key("\x1b", "[R] 새로고침")
	d.key("f", "종료 를 입력하고 Enter")
	for _, w := range []string{"stop\r", "\r", "종료하지마\r", "y\r"} {
		d.key(w, "아무것도 종료하지 않았습니다")
	}
	for _, p := range []procID{aSh, bSh, cSh, procOf(pa), procOf(pb)} {
		sameProc(t, "세션", p)
	}
	d.key("\x1b", "[R] 새로고침")
	d.send("q")

	// a 안에서 대시보드를 띄운다: b 를 먼저, 자기(a)는 맨 마지막
	a.run(fmt.Sprintf("setenv GOSH_DOCTOR_PIDS %d,%d,%d; echo env-ok", pa, pb, pc), "\nenv-ok")
	a.send(filepath.Join(home, "bin", "gosh") + " -doctor\r")
	a.key("", "[R] 새로고침")
	a.key("ㄹ", "맨 마지막에 종료")
	a.key("whdfy", "> whdfy_")
	m := a.mark()
	a.send("\r")
	if _, ok := a.exitCode(12 * time.Second); !ok {
		t.Fatalf("a 가 끝나지 않음:\n%q", a.since(m))
	}
	a.pump(300 * time.Millisecond)
	if out := a.since(m); !strings.Contains(out, "종료함") || !strings.Contains(out, "마지막으로 종료합니다") {
		t.Errorf("결과가 안 보임: %q", out)
	}
	if _, ok := b.exitCode(time.Second); !ok {
		t.Error("b 가 끝나지 않음")
	}
	for _, p := range []procID{aSh, bSh} {
		if n := procOf(p.pid); n.start == p.start && n.state != "Z" {
			t.Errorf("셸이 남음: %+v", n)
		}
	}
	sameProc(t, "c", procOf(pc))
	sameProc(t, "c 의 셸", cSh)
	c.run("echo c-alive", "\nc-alive")
	c.send("exit\r")
	c.exitCode(8 * time.Second)
}

// 다른 설치 경로의 세션과 새 버전 세션은 어느 쪽 대상도 아니다.
func TestSplitOld(t *testing.T) {
	up := []string{sess.CapUpgrade}
	can, cannot := splitOld([]sess.Session{
		{PID: 1, Old: true, Current: true},
		{PID: 2, Old: true, Caps: up},
		{PID: 3, Old: true, OtherHome: true, Caps: up},
		{PID: 4, Old: true, OtherHome: true},
		{PID: 5, Caps: up},
		{PID: 6, Old: true},
		{PID: 7, Old: true, Unsure: true},
	})
	if len(can) != 1 || can[0].PID != 2 || len(cannot) != 2 || cannot[0].PID != 6 || cannot[1].PID != 1 {
		t.Fatalf("%+v / %+v", can, cannot)
	}
}
