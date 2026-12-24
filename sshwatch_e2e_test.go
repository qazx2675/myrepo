package main

// ssh 멈춤 감지·취소·최소 셸 (v1.18.0). 진짜 ssh 대신 이름이 ssh 인 흉내 스크립트를 PATH 앞에 둔다.
// 흉내는 인증이 끝나면 진짜처럼 터미널을 raw 로 바꾸고, SIGTERM 을 받으면 되돌리고 끝난다.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fakeSSH = `#!/bin/sh
echo "ARGS $*" >> "$FAKE_LOG"
case "$*" in
  *BatchMode*) [ "$FAKE_PROBE" = stuck ] && exec sleep 60; echo "GOSH-PROBE:$FAKE_PROBE"; exit 0;;
esac
old=$(stty -g)
trap 'stty $old; exit 255' TERM INT
case "$*" in
  *preauth*) while :; do sleep 0.1; done;;
  *askpass*) printf 'password: '; stty -echo; while :; do sleep 0.1; done;;
  *refused*) echo "ssh: connect to host refused port 22: Connection refused" >&2; exit 255;;
esac
stty raw -echo
case "$*" in
  */bin/sh) printf '[min] svr1# ';;
  *good*) printf 'Last login: today\r\nsvr1# ';;
  *slow*) printf 'Last login: today\r\n'; sleep 4; printf 'svr1# ';;
  *) printf 'Last login: today\r\n';;
esac
while :; do
  c=$(dd bs=1 count=1 2>/dev/null | od -An -tx1 | tr -d ' ')
  case $c in
    03) printf 'GOT-INTR\r\nsvr1# ';;
    04) stty $old; exit 7;;
  esac
done
`

func startWatch(t *testing.T, probe string) (*pterm, func() string) {
	t.Helper()
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "ssh"), []byte(fakeSSH), 0755)
	log := filepath.Join(d, "log")
	p := startGosh(t, 24, 100, "PATH="+d+":"+os.Getenv("PATH"), "FAKE_LOG="+log, "FAKE_PROBE="+probe, "GOSH_SSH_WATCH_IDLE=1s")
	return p, func() string { b, _ := os.ReadFile(log); return string(b) }
}

func (p *pterm) until(t *testing.T, want string, d time.Duration) string {
	t.Helper()
	from := p.out.Len()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		p.pump(50 * time.Millisecond)
		if s := strip(p.out.Bytes()[from:]); strings.Contains(s, want) {
			return s
		}
	}
	t.Fatalf("%q 가 안 나옴:\n%q", want, strip(p.out.Bytes()[from:]))
	return ""
}

// 로컬 프롬프트로 돌아왔고 터미널이 멀쩡한지
func (p *pterm) backHome(t *testing.T) {
	t.Helper()
	p.m.WriteString("echo HO''ME\r")
	p.until(t, "HOME", 5*time.Second)
}

func TestE2ESSHWatchAsk(t *testing.T) {
	p, log := startWatch(t, "autofs")
	p.m.WriteString("ssh -p 2200 svr1\r")
	p.until(t, "autofs 응답을 기다리며", 8*time.Second)
	time.Sleep(900 * time.Millisecond)
	p.m.WriteString("y")
	p.until(t, "[min] svr1#", 8*time.Second)
	p.m.WriteString("\x04")
	p.pump(300 * time.Millisecond)
	p.backHome(t)
	l := log()
	if strings.Count(l, "ARGS") != 3 || !strings.Contains(l, "ARGS -p 2200 -t svr1 exec /usr/bin/env -i ") {
		t.Fatalf("ssh 호출이 다름:\n%s", l)
	}
	if !strings.HasPrefix(l, "ARGS -p 2200 svr1\n") {
		t.Fatalf("처음 ssh 줄이 바뀜:\n%s", l)
	}
}

func TestE2ESSHWatchCancel(t *testing.T) {
	p, log := startWatch(t, "autofs")
	p.m.WriteString("ssh svr1\r")
	p.until(t, "Last login", 5*time.Second)
	p.m.WriteString("\x03")
	if s := p.until(t, "취소했습니다", 3*time.Second); strings.Contains(s, "들어갈까요") {
		t.Fatalf("취소했는데 물음: %q", s)
	}
	p.backHome(t)
	p.pump(1500 * time.Millisecond)
	if strings.Count(log(), "ARGS") != 1 {
		t.Fatalf("취소 뒤 다른 접속이 있음:\n%s", log())
	}
}

func TestE2ESSHWatchHealthy(t *testing.T) {
	p, log := startWatch(t, "autofs")
	from := p.out.Len()
	p.m.WriteString("ssh good1\r")
	p.until(t, "svr1#", 5*time.Second)
	p.m.WriteString("\x03") // 셸이 뜬 뒤의 Ctrl+C 는 서버로
	p.until(t, "GOT-INTR", 3*time.Second)
	p.pump(2500 * time.Millisecond)
	p.m.WriteString("\x1bOS\x04") // F4 도 서버로
	p.pump(300 * time.Millisecond)
	p.m.WriteString("echo ST=$status\r")
	p.until(t, "ST=7", 5*time.Second)
	if s := strip(p.out.Bytes()[from:]); strings.Contains(s, "넘게") || strings.Contains(s, "취소했") || strings.Contains(s, "감지 끔") {
		t.Fatalf("정상 접속에 끼어듦: %q", s)
	}
	if strings.Count(log(), "ARGS") != 1 {
		t.Fatalf("정상 접속에 다른 접속이 생김:\n%s", log())
	}
}

func TestE2ESSHWatchLateShell(t *testing.T) {
	p, _ := startWatch(t, "none")
	p.m.WriteString("ssh slow1\r")
	p.until(t, "들어갈까요", 5*time.Second)
	from := p.out.Len()
	p.until(t, "svr1#", 6*time.Second)
	if !strings.Contains(string(p.out.Bytes()[from:]), "\x1b[2A\r\x1b[J\x1b[A") {
		t.Fatalf("물음을 거두지 않음: %q", p.out.Bytes()[from:])
	}
	p.m.WriteString("\x03")
	p.until(t, "GOT-INTR", 3*time.Second)
}

func TestE2ESSHWatchNoAuth(t *testing.T) {
	p, _ := startWatch(t, "autofs")
	p.m.WriteString("ssh preauth1\r")
	p.until(t, "넘게 응답이 없습니다", 5*time.Second)
	p.m.WriteString("\x03")
	p.pump(500 * time.Millisecond)
	p.backHome(t)
	p.m.WriteString("ssh askpass1\r")
	p.until(t, "password:", 5*time.Second)
	from := p.out.Len()
	p.pump(2500 * time.Millisecond)
	if s := strip(p.out.Bytes()[from:]); strings.Contains(s, "넘게") {
		t.Fatalf("비밀번호 물음 중에 끼어듦: %q", s)
	}
	p.m.WriteString("\x03")
	p.pump(500 * time.Millisecond)
	p.m.WriteString("ssh refused1\r")
	p.until(t, "Connection refused", 5*time.Second)
	p.m.WriteString("echo ST=$status\r")
	p.until(t, "ST=255", 5*time.Second)
}

func TestE2ESSHWatchOffAndMin(t *testing.T) {
	p, log := startWatch(t, "autofs")
	p.m.WriteString("echo abc\x1bOS") // 치던 줄은 그대로
	p.until(t, "멈춤 감지 끔", 3*time.Second)
	p.m.WriteString("def\r")
	p.until(t, "abcdef", 3*time.Second)
	p.m.WriteString("ssh svr1\r")
	p.until(t, "Last login", 5*time.Second)
	from := p.out.Len()
	p.pump(3 * time.Second)
	if s := strip(p.out.Bytes()[from:]); strings.Contains(s, "넘게") || strings.Count(log(), "ARGS") != 1 {
		t.Fatalf("껐는데 물음: %q", s)
	}
	p.m.WriteString("\x03")
	p.until(t, "취소했습니다", 3*time.Second)
	p.backHome(t)
	p.m.WriteString("ssh -min svr1\r")
	p.until(t, "[min] svr1#", 8*time.Second)
	p.m.WriteString("\x04")
	p.pump(300 * time.Millisecond)
	p.m.WriteString("ssh -min svr1 uptime\r")
	p.until(t, "사용법: ssh -min", 3*time.Second)
	p.backHome(t)
	p.m.WriteString("\x1bOS")
	p.until(t, "멈춤 감지 켬", 3*time.Second)
}
