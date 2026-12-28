package main

// 실제 실행 파일을 PTY 에서 몬다.

import (
	"bytes"
	"fmt"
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

	"gosh/internal/width"
)

var (
	buildOnce sync.Once
	binPath   string
	binErr    error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if binPath != "" {
		os.RemoveAll(filepath.Dir(binPath))
	}
	os.Exit(code)
}

func binary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "kspart-bin")
		if err != nil {
			binErr = err
			return
		}
		binPath = filepath.Join(dir, "kspart")
		out, err := exec.Command("go", "build", "-mod=vendor", "-ldflags", "-X main.Version=9.9.9", "-o", binPath, ".").CombinedOutput()
		if err != nil {
			binErr = fmt.Errorf("%v: %s", err, out)
		}
	})
	if binErr != nil {
		t.Fatal(binErr)
	}
	return binPath
}

func TestFlagsAndNoTTY(t *testing.T) {
	bin := binary(t)
	run := func(args ...string) (string, int) {
		cmd := exec.Command(bin, args...)
		cmd.Stdin = strings.NewReader("1\n")
		out, err := cmd.CombinedOutput()
		if ee, ok := err.(*exec.ExitError); ok {
			return string(out), ee.ExitCode()
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(out), 0
	}
	if out, c := run("-version"); c != 0 || out != "kspart 9.9.9\n" {
		t.Errorf("-version: %d %q", c, out)
	}
	if out, c := run("-h"); c != 0 || !strings.Contains(out, "사용법") {
		t.Errorf("-h: %d %q", c, out)
	}
	if out, c := run(); c == 0 || !strings.Contains(out, "터미널") || strings.Contains(out, "\x1b") {
		t.Errorf("tty 아님: %d %q", c, out)
	}
	if _, c := run("a", "b"); c != 2 {
		t.Errorf("인자 둘: %d", c)
	}
}

type term struct {
	t      *testing.T
	m, s   *os.File
	cmd    *exec.Cmd
	before unix.Termios

	mu   sync.Mutex
	out  bytes.Buffer
	mark int
	done chan struct{}
}

func start(t *testing.T, env []string, args ...string) *term {
	t.Helper()
	bin := binary(t)
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("pty 가 없다: %v", err)
	}
	if err := unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(m.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	s, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	p := &term{t: t, m: m, s: s, done: make(chan struct{})}
	p.resize(24, 80)
	before, err := unix.IoctlGetTermios(int(s.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	p.before = *before
	p.cmd = exec.Command(bin, args...)
	p.cmd.Env = append(os.Environ(), append([]string{"TERM=xterm"}, env...)...)
	p.cmd.Stdin, p.cmd.Stdout, p.cmd.Stderr = s, s, s
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(p.done)
		buf := make([]byte, 4096)
		for {
			n, err := m.Read(buf)
			p.mu.Lock()
			p.out.Write(buf[:n])
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		p.cmd.Process.Kill()
		p.cmd.Process.Wait()
		s.Close()
		m.Close()
	})
	return p
}

func (p *term) resize(rows, cols int) {
	if err := unix.IoctlSetWinsize(int(p.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)}); err != nil {
		p.t.Fatal(err)
	}
}

// since 는 마지막 입력 뒤에 나온 글이다.
func (p *term) since() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()[p.mark:]
}

func (p *term) expect(want string) {
	p.t.Helper()
	for end := time.Now().Add(30 * time.Second); !strings.Contains(p.since(), want); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			s := p.since()
			if len(s) > 4000 {
				s = s[len(s)-4000:]
			}
			p.t.Fatalf("%q 가 나오지 않았다. 화면:\n%q", want, s)
		}
	}
}

func (p *term) send(s string) {
	p.t.Helper()
	p.mu.Lock()
	p.mark = p.out.Len()
	p.mu.Unlock()
	if _, err := p.m.WriteString(s); err != nil {
		p.t.Fatal(err)
	}
}

func (p *term) step(input, want string) {
	p.t.Helper()
	p.send(input)
	p.expect(want)
}

// typeSlow 는 사람이 치는 것처럼 한 글자씩 보낸다.
func (p *term) typeSlow(s string) {
	p.t.Helper()
	for _, r := range s {
		p.step(string(r), "_")
	}
}

// exit 는 끝난 코드를 확인하고 터미널 설정이 돌아왔는지 본다.
func (p *term) exit(code int) {
	p.t.Helper()
	waited := make(chan struct{})
	go func() { p.cmd.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(20 * time.Second):
		p.t.Fatalf("끝나지 않았다. 화면:\n%q", p.since())
	}
	if got := p.cmd.ProcessState.ExitCode(); got != code {
		p.t.Errorf("종료 코드 %d, want %d. 화면:\n%q", got, code, p.since())
	}
	now, err := unix.IoctlGetTermios(int(p.s.Fd()), unix.TCGETS)
	if err != nil {
		p.t.Fatal(err)
	}
	if *now != p.before {
		p.t.Errorf("터미널 설정이 돌아오지 않았다: %+v != %+v", *now, p.before)
	}
	p.expect("\x1b[?1049l")
}

// slowSSH 는 아무 답도 하지 않는 가짜 ssh 를 PATH 앞에 둔다.
func slowSSH(t *testing.T) []string {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\nsleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	hosts := filepath.Join(dir, "hosts")
	if err := os.WriteFile(hosts, []byte("192.0.2.11\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "GOSH_PXE_SERVERS=pxe-test", "GOSH_PXE_TFTP=", "GOSH_SSH_JUMP=", "HOSTS_FILE=" + hosts}
}

func TestExitRestoresTerminal(t *testing.T) {
	env := slowSSH(t)
	for _, c := range []struct {
		name string
		do   func(*term)
		code int
	}{
		{"q", func(p *term) { p.send("q") }, 0},
		{"F7", func(p *term) { p.send("\x1b[18~") }, 0},
		{"Ctrl+C", func(p *term) { p.send("\x03") }, 130},
		{"SIGINT", func(p *term) { p.cmd.Process.Signal(syscall.SIGINT) }, 130},
		{"SIGTERM", func(p *term) { p.cmd.Process.Signal(syscall.SIGTERM) }, 143},
		{"SIGHUP", func(p *term) { p.cmd.Process.Signal(syscall.SIGHUP) }, 129},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := start(t, env)
			p.expect("1) 파티션 변경")
			p.send("")
			c.do(p)
			p.exit(c.code)
		})
	}
}

func TestResizeAndCancel(t *testing.T) {
	env := slowSSH(t)
	hosts := strings.TrimPrefix(env[len(env)-1], "HOSTS_FILE=")
	p := start(t, env, hosts)
	p.expect("1) 파티션 변경")
	p.send("")
	p.resize(10, 40)
	p.expect("1) 파티션 변경") // 크기가 바뀌면 다시 그린다
	p.step("\r", "PXE 서버 선택")
	p.step("\r", "호스트 파일")
	p.step("\r", "부팅 방식")
	p.step("\x1b[B\x1b[B\r", "작업 중입니다")
	p.step("\x1b[18~", "스캔을 취소했습니다")
	p.step("\r", "부팅 방식")
	p.step("\x1b[B\x1b[B\r", "작업 중입니다")
	p.step("\x03", "스캔을 취소했습니다") // 작업 중 Ctrl+C 는 취소만 한다
	p.step("\r", "부팅 방식")
	p.step("\x1b[B\x1b[B\r", "작업 중입니다")
	p.cmd.Process.Signal(syscall.SIGTERM)
	p.exit(143)
}

const (
	f3  = "\x1bOR"
	f4  = "\x1bOS"
	f5  = "\x1b[15~"
	f6  = "\x1b[17~"
	f7  = "\x1b[18~"
	f8  = "\x1b[19~"
	f12 = "\x1b[24~"
)

const testKS = `#version=RHEL8
text
ignoredisk --only-use=sda
clearpart --all --initlabel --drives=sda
bootloader --location=mbr --boot-drive=sda
part biosboot --fstype=biosboot --size=1 --ondisk=sda
part /boot --fstype=xfs --size=500 --ondisk=sda
part swap --size=16384 --ondisk=sda
part / --fstype=ext4 --size=30720 --ondisk=sda
part /var --fstype=ext4 --size=20480 --ondisk=sda
part /tmp --fstype=ext4 --size=1 --grow --ondisk=sda
%packages
@core
%end
`

const testDF = `Filesystem      Size  Used Avail Use% Mounted on
devtmpfs        3.9G     0  3.9G   0% /dev
/dev/sda3        50G  3.2G   47G   7% /
/dev/sda2       495M  196M  300M  40% /boot
/dev/sda5        20G  2.1G   18G  11% /var
/dev/sda6       1.6T   40G  1.6T   3% /tmp
`

const testFree = "              total        used        free\r" +
	"Mem:           251Gi       3.0Gi       248Gi\r" +
	"Swap:          199Gi          0B       199Gi\r"

// 실제 ssh root@localhost 와 실제 /user 로 스캔부터 원복까지 한다. 자기 폴더 하나만 만들고 그것만 지운다.
func TestPTYFlow(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root 가 아니다")
	}
	if err := exec.Command("ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "root@localhost", "true").Run(); err != nil {
		t.Skipf("ssh root@localhost 가 되지 않는다: %v", err)
	}
	if _, err := os.ReadDir("/user"); err != nil {
		t.Skipf("/user 가 없다: %v", err)
	}
	dir := fmt.Sprintf("/user/kspart-pty-%d-%d", os.Getpid(), time.Now().UnixNano())
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Skipf("/user 에 폴더를 만들 수 없다: %v", err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	}()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(p string) string {
		t.Helper()
		b, err := os.ReadFile(p)
		must(err)
		return string(b)
	}
	ks, tftp := dir+"/a.cfg", dir+"/tftp"
	must(os.MkdirAll(tftp+"/pxelinux.cfg", 0o755))
	must(os.WriteFile(ks, []byte(testKS), 0o644))
	grub := "set timeout=5\nmenuentry 'r8' {\n  linuxefi vmlinuz inst.ks=nfs:192.0.2.1:" + ks + " ip=dhcp\n}\n"
	pxe := "label r8\n  kernel vmlinuz\n  append initrd=initrd.img ks=nfs:192.0.2.1:" + ks + "\n"
	orig := map[string]string{
		tftp + "/grub.cfg-C000020B":     grub,
		tftp + "/pxelinux.cfg/C000020B": pxe,
		tftp + "/pxelinux.cfg/C000020C": pxe,
		tftp + "/pxelinux.cfg/C000020D": strings.ReplaceAll(pxe, ks, dir+"/b.cfg"),
		tftp + "/pxelinux.cfg/C000020F": strings.ReplaceAll(pxe, ks, dir+"/c.cfg"),
	}
	// 다른 파일을 읽는 kickstart 는 거절하고 줄 번호를 보인다
	must(os.WriteFile(dir+"/b.cfg", []byte("#version=RHEL8\ntext\n%include /tmp/part\n"), 0o644))
	must(os.WriteFile(dir+"/c.cfg", []byte("#version=RHEL8\ntext\n%pre\necho 'part / --size=1' > /tmp/part\n%end\n"), 0o644))
	for p, s := range orig {
		must(os.WriteFile(p, []byte(s), 0o644))
	}
	unchanged := func() {
		t.Helper()
		for p, s := range orig {
			if read(p) != s {
				t.Fatalf("PXE 파일이 바뀌었다: %s\n%s", p, read(p))
			}
		}
		if read(ks) != testKS {
			t.Fatal("원본 kickstart 가 바뀌었다")
		}
	}
	hosts := filepath.Join(t.TempDir(), "hosts")
	must(os.WriteFile(hosts, []byte("# 시험\n192.0.2.11 data\n192.0.2.12\tdata\n192.0.2.13\n192.0.2.14\n192.0.2.15\n"), 0o644))

	p := start(t, []string{"GOSH_PXE_SERVERS=localhost", "GOSH_PXE_TFTP=" + tftp, "GOSH_SSH_JUMP="}, hosts)
	p.expect("1) 파티션 변경")
	p.step("\r", "PXE 서버 선택")
	p.step("\r", "호스트 파일")
	// 없는 파일은 한글로 알린다
	p.step("\x15/nonexistent-kspart\r", "파일이나 폴더가 없음")
	p.step("\x15"+hosts+"\r", "부팅 방식")
	p.step("\x1b[B\x1b[B\r", "대상 2/5")
	p.expect("3번째 줄: %include")
	p.expect("번째 줄: %pre")
	p.step(f12, "선택 2대")
	p.expect("전체 선택")
	p.step(f4, "선택 0대")
	p.step(f3, "선택 2대")
	p.step(f7, "대상 2/5")
	p.step("\r", "선택 2대")
	p.step(f12, "그룹 1/1")
	p.expect("행 추가")

	// 행 추가와 삭제, 루트 통짜
	p.step(f3, "/_")
	p.expect("마운트: 폴더 경로")
	p.step("data", "/data_")
	p.step("\x1b[C", "크기 필요")
	p.step("30720", "= 30720G") // 단위 없는 숫자의 해석값
	p.step("\r", "30720G")      // 칸을 벗어나면 단위가 붙는다
	p.step("\x15", "= 나머지 전부")  // 비우면 /tmp 가 크기를 잃는다
	p.expect("크기가 필요한 줄이 1개 있습니다: /tmp")
	p.step(f12, "아직 넘어갈 수 없습니다")
	p.step("\x1b[F", "나머지 전부")
	p.step(f4, "/data 행을 지웠습니다")
	p.step(f5, "루트 통짜:")
	p.step(f7, "선택 2대") // F7 은 뒤로
	p.step(f7, "대상 2/5")
	p.step(f7, "호스트 파일")
	p.step(f12, "부팅 방식")
	p.step("\r", "부팅 Legacy") // 첫 항목
	p.step(f7, "호스트 파일")
	p.step(f12, "부팅 방식")
	p.step("\x1b[B\r", "부팅 UEFI")
	p.step(f7, "호스트 파일")
	p.step(f12, "부팅 방식")
	p.step("\x1b[B\x1b[B\r", "대상 2/5") // 다시 스캔하면 표도 원본으로
	p.step(f12, "선택 2대")
	p.step(f12, "그룹 1/1")

	// 크기 고치기. 처음 치면 덮어쓰고, 단위가 없으면 G
	p.step("\x1b[B", "✓ F12")
	p.step("\x1b[C", "크기: 100G")
	p.step("4", "= 4G")
	p.step("0", "= 40G")
	p.step("\x1b[A", " 40G")
	// 낮고 좁은 창: 설정이 표 아래로 가고, 고른 칸은 늘 보인다
	p.send("")
	p.resize(15, 60)
	p.expect("> ")
	p.step("\x1b[F", "\x1b[1;7m나머지 전부")
	p.step("\t", "\x1b[1;7m원본 (sda)")
	p.step("\x1b[F", "\x1b[1;7m없음")
	p.step("\t", "\x1b[1;7m나머지 전부")
	p.send("")
	p.resize(24, 80)
	p.expect("설정")
	// 표의 붙여넣기는 무시한다
	p.step("\x1b[200~dddd\x1b[201~", "붙여넣기는")
	p.step("30\r40\r", "붙여넣기는")
	// df -h: 괄호 붙여넣기
	p.step(f6, "df -h 출력")
	p.step("\x1b[200~"+strings.ReplaceAll(testDF, "\n", "\r")+"\x1b[201~", "받은 줄 6")
	p.step("\r", "df sda 로 표를 채웠습니다")
	p.expect("50G ")
	// free -gh: 괄호 붙여넣기, 그리고 괄호 표시 없이 빠르게 들어오는 입력. 칸은 옮기지 않는다
	p.step("\t", "블랙리스트: 설치 때") // 설정에서 마지막에 있던 칸으로 간다
	p.step("\x1b[H", "디스크: 설치할")
	p.step("\x1b[B", "스왑: 숫자는 G")
	p.step("\x1b[200~"+testFree+"\x1b[201~", "스왑을 200G (줄 2개) 로 읽었습니다")
	p.step("0", "= 제거")
	p.step(testFree, "스왑을 200G (줄 2개) 로 읽었습니다")
	p.expect("스왑: 숫자는 G")
	p.step("\r", "블랙리스트: 설치 때")
	p.expect("\x1b[1;7m없음") // 붙여넣은 글이 넘어오지 않았다
	p.step("nouveau,ast", "nouveau,ast_")

	p.step(f12, "아직 아무것도 바꾸지 않았습니다")
	p.expect("넣음  # kspart: source=")
	p.step("\x1b[F", "cfg/C000020C")
	unchanged()
	p.step(f12, "적용 하려면 yes")
	p.step("\x1b[200~yes\x1b[201~", "붙여넣을 수 없습니다")
	p.step(f12, "아직 아무것도 바꾸지 않았습니다") // yes 를 치지 않으면 F12 도 아니오
	unchanged()
	p.step(f12, "적용 하려면 yes")
	p.typeSlow("yes")
	p.step("\r", "모두 끝났습니다")
	p.expect("[바뀜]")

	cp := dir + "/a_192.0.2.11.cfg"
	got := read(cp)
	for _, want := range []string{"# kspart: source=" + ks, "--size=51200", "part swap --size=102400", "part biosboot"} {
		if !strings.Contains(got, want) {
			t.Errorf("사본에 %q 가 없다:\n%s", want, got)
		}
	}
	if strings.Count(got, "part swap") != 2 {
		t.Errorf("swap 줄이 2개가 아니다:\n%s", got)
	}
	excluded := map[string]bool{tftp + "/pxelinux.cfg/C000020D": true, tftp + "/pxelinux.cfg/C000020F": true}
	for f := range excluded {
		if read(f) != orig[f] {
			t.Error("거절한 호스트의 PXE 파일이 바뀌었다:", f)
		}
	}
	for f, s := range orig {
		if excluded[f] {
			continue
		}
		if now := read(f); !strings.Contains(now, cp) || !strings.Contains(now, "modprobe.blacklist=nouveau,ast") {
			t.Errorf("%s:\n%s", f, now)
		}
		baks, err := filepath.Glob(f + ".bak-*")
		must(err)
		if len(baks) != 1 || read(baks[0]) != s {
			t.Errorf("%s 의 백업: %v", f, baks)
		}
	}
	if read(ks) != testKS {
		t.Error("원본 kickstart 가 바뀌었다")
	}

	p.step(f8, "1) 파티션 변경")
	p.step(f4, "PXE 서버 선택")
	p.step("\r", "고르기(PXE")
	p.step(" ", "[x]")
	p.step(" ", "[x]")
	p.step(" ", "[x]")
	p.step(f4, "고르기(PXE")
	p.step("\x1b[H", "> [ ]")
	p.step(" ", "[x]")
	p.step(" ", "[x]")
	p.step(" ", "[x]")
	p.step(f4, "[ ]") // 전체 해제
	p.step("\x1b[H", "> [ ]")
	p.step(" ", "[x]")
	p.step(" ", "[x]")
	p.step(" ", "[x]")
	p.step(f12, "원복 확인: PXE 파일 3개")
	p.expect("[바뀜]")
	p.expect("지움  ")
	p.step(f7, "고르기(PXE")
	p.step("\r", "원복 확인: PXE 파일 3개")
	p.typeSlow("yes")
	p.step("\r", "모두 끝났습니다")
	p.expect("[바뀜]")
	unchanged()
	if _, err := os.Stat(cp); err != nil {
		t.Error("kickstart 사본은 남아야 한다:", err)
	}
	p.step("\r", "1) 파티션 변경")
	p.expect("F7")
	p.send(f7)
	p.exit(0)
	// 결과와 되돌리는 명령은 일반 화면에 남는다
	_, after, found := strings.Cut(p.since(), "\x1b[?1049l")
	if !found || !strings.Contains(after, "kspart 적용 결과") || !strings.Contains(after, "cp -p '") {
		t.Errorf("끝낼 때 남긴 글:\n%s", after)
	}
}

// 빈 입력 칸에는 회색 안내가 있고, 첫 글자를 치면 사라지며 값에 들어가지 않는다.
func TestEmptyFieldHint(t *testing.T) {
	var out bytes.Buffer
	in := make(chan []byte, 8)
	u := &ui{in: in, out: &out, size: func() (int, int) { return 24, 80 }}
	h := hint{strings.Repeat("가", 60), []string{"예) /data"}}
	in <- []byte("x")
	in <- []byte("\r")
	got, ok := u.input(nil, "", "", h)
	if !ok || got != "x" {
		t.Fatalf("값 %q %v", got, ok)
	}
	frames := strings.Split(out.String(), "\x1b[?25l\x1b[H")[1:]
	first, last := frames[0], frames[len(frames)-1]
	if !strings.Contains(first, "> _\x1b[0m\x1b[90m 가") || !strings.Contains(first, "\x1b[90m예) /data") {
		t.Fatalf("빈 칸 안내가 없다: %q", first)
	}
	if strings.Contains(last, "\x1b[90m") {
		t.Fatalf("글자를 친 뒤에도 안내가 남았다: %q", last)
	}
	for _, l := range strings.Split(first, "\r\n") {
		if w := width.String(width.StripANSI(l)); w > 79 {
			t.Fatalf("폭 %d: %q", w, l)
		}
	}
	// 붙여넣기 칸
	out.Reset()
	time.AfterFunc(100*time.Millisecond, func() { in <- []byte("\r") }) // block 은 입력이 밀려 있으면 그리지 않는다
	if got, ok = u.block(nil, "", hint{what: "붙여 넣으세요"}); !ok || got != "" {
		t.Fatalf("값 %q %v", got, ok)
	}
	if !strings.Contains(out.String(), "\x1b[90m 붙여 넣으세요") {
		t.Fatalf("붙여넣기 칸 안내가 없다: %q", out.String())
	}
}
