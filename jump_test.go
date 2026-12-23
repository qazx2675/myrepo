package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// ---------------------------------------------------------------- 테스트용 SSH 서버(같은 프로세스 안)

const testPW = "pw"

func testSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testServerConfig(t *testing.T) *ssh.ServerConfig {
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if string(pw) == testPW {
				return nil, nil
			}
			return nil, errors.New("wrong password")
		},
	}
	cfg.AddHostKey(testSigner(t))
	return cfg
}

func listenLocal(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

// closedAddr는 아무도 듣지 않는 로컬 주소다(직접 접속하면 바로 connection refused).
func closedAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := l.Addr().String()
	l.Close()
	return a
}

// startTarget은 exec 요청마다 onExec 결과를 돌려주는 대상 서버다.
func startTarget(t *testing.T, onExec func(cmd string) string) string {
	l := listenLocal(t)
	cfg := testServerConfig(t)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					c.Close()
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					if nc.ChannelType() != "session" {
						nc.Reject(ssh.UnknownChannelType, "")
						continue
					}
					ch, creqs, err := nc.Accept()
					if err != nil {
						continue
					}
					go func() {
						for req := range creqs {
							if req.Type != "exec" {
								req.Reply(false, nil)
								continue
							}
							req.Reply(true, nil)
							var p struct{ Cmd string }
							ssh.Unmarshal(req.Payload, &p)
							io.WriteString(ch, onExec(p.Cmd))
							ch.SendRequest("exit-status", false, ssh.Marshal(struct{ S uint32 }{0}))
							ch.Close()
							return
						}
					}()
				}
			}(c)
		}
	}()
	return l.Addr().String()
}

const blockOpen = "BLOCK" // 점프 서버가 채널 열기에 끝까지 답하지 않음

// fakeJump는 direct-tcpip 를 지원하는 점프 서버다. remap 으로 요청 주소를 실제 주소로 바꾸고(직접은 안 되고
// 점프 경유로만 되는 대상 흉내), deny 면 포워딩을 administratively prohibited 로 거부한다.
type fakeJump struct {
	addr    string
	accepts int32
	opens   int32
}

func startJump(t *testing.T, deny bool, remap map[string]string) *fakeJump {
	l := listenLocal(t)
	cfg := testServerConfig(t)
	j := &fakeJump{addr: l.Addr().String()}
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			atomic.AddInt32(&j.accepts, 1)
			go func(c net.Conn) {
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					c.Close()
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					if nc.ChannelType() != "direct-tcpip" {
						nc.Reject(ssh.UnknownChannelType, "")
						continue
					}
					atomic.AddInt32(&j.opens, 1)
					if deny {
						nc.Reject(ssh.Prohibited, "administratively prohibited: open failed")
						continue
					}
					go func(nc ssh.NewChannel) {
						var p struct {
							Host     string
							Port     uint32
							OrigHost string
							OrigPort uint32
						}
						ssh.Unmarshal(nc.ExtraData(), &p)
						dst := net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port)))
						if m, ok := remap[dst]; ok {
							dst = m
						}
						if dst == blockOpen {
							<-done
							return
						}
						tc, err := net.Dial("tcp", dst)
						if err != nil {
							nc.Reject(ssh.ConnectionFailed, "connect failed: "+err.Error())
							return
						}
						ch, creqs, err := nc.Accept()
						if err != nil {
							tc.Close()
							return
						}
						go ssh.DiscardRequests(creqs)
						go func() { io.Copy(ch, tc); ch.CloseWrite(); ch.Close() }()
						go func() { io.Copy(tc, ch); tc.Close() }()
					}(nc)
				}
			}(c)
		}
	}()
	return j
}

// setJump는 activeJump 를 테스트용으로 바꾸고 [점프] 안내를 모은다.
func setJump(t *testing.T, addr string, limit int, timeout time.Duration) (*jumpConfig, func() []string) {
	t.Helper()
	h, p, _ := net.SplitHostPort(addr)
	j := newJumpConfig("u", h, p, []ssh.AuthMethod{ssh.Password(testPW)}, timeout, limit)
	var mu sync.Mutex
	var msgs []string
	j.notify = func(s string) {
		mu.Lock()
		msgs = append(msgs, s)
		mu.Unlock()
	}
	activeJump = j
	t.Cleanup(func() {
		j.close()
		activeJump = nil
	})
	return j, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, msgs...)
	}
}

// runHost는 본 명령처럼 공용 접속 함수로 접속해 명령 하나를 실행한다.
func runHost(host, pw string, timeout time.Duration, o dialOpts) (string, error) {
	cfg := newSSHClientConfig("u", []ssh.AuthMethod{ssh.Password(pw)}, timeout)
	client, err := connectTarget(host, "22", cfg, timeout, o)
	if err != nil {
		return "", err
	}
	defer client.Close()
	sess, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	out, err := sess.Output("echo")
	return string(out), err
}

func echoOK(string) string { return "ok\n" }

// ---------------------------------------------------------------- 테스트

func TestParseJumpSpec(t *testing.T) {
	cases := []struct {
		in, user, host, port string
	}{
		{"jump01", "root", "jump01", "22"},
		{"admin@jump01", "admin", "jump01", "22"},
		{"jump01:2222", "root", "jump01", "2222"},
		{"admin@10.0.0.1:2200", "admin", "10.0.0.1", "2200"},
		{"[fe80::1]:2222", "root", "fe80::1", "2222"},
		{"admin@[2001:db8::1]", "admin", "2001:db8::1", "22"},
		{"2001:db8::1", "root", "2001:db8::1", "22"},
		{"  jump01  ", "root", "jump01", "22"},
		{"a@b@jump01", "a@b", "jump01", "22"},
	}
	for _, c := range cases {
		u, h, p, err := parseJumpSpec(c.in, "root")
		if err != nil || u != c.user || h != c.host || p != c.port {
			t.Errorf("parseJumpSpec(%q) = %q %q %q %v, want %q %q %q", c.in, u, h, p, err, c.user, c.host, c.port)
		}
	}
	for _, bad := range []string{"", "   ", "@jump01", "admin@", "jump01:", "jump01:abc", "jump01:0", "jump01:70000", "[fe80::1", "[fe80::1]x", "[]:22", ":22"} {
		if _, _, _, err := parseJumpSpec(bad, "root"); err == nil {
			t.Errorf("parseJumpSpec(%q) 오류가 나야 함", bad)
		}
	}
}

func TestIsConnLevelErr(t *testing.T) {
	yes := []error{
		&dnsLookupErr{errors.New("no such host")},
		&tcpDialErr{errors.New("dial tcp 1.2.3.4:22: i/o timeout")},
		&tcpDialErr{errors.New("connect: connection refused")},
		errors.New("ssh: handshake failed: EOF"),
		errors.New("read tcp: connection reset by peer"),
		io.EOF,
	}
	no := []error{
		nil,
		errors.New("ssh: handshake failed: ssh: unable to authenticate, attempted methods [none password], no supported methods remain"),
		errors.New("Process exited with status 1"),
	}
	for _, e := range yes {
		if !isConnLevelErr(e) {
			t.Errorf("isConnLevelErr(%v) = false, true 여야 함", e)
		}
	}
	for _, e := range no {
		if isConnLevelErr(e) {
			t.Errorf("isConnLevelErr(%v) = true, false 여야 함", e)
		}
	}
}

// -J 값: 호스트만 적는다. root·22 는 적어도 되고, 다른 계정·포트는 오류.
func TestParseJumpHost(t *testing.T) {
	for in, want := range map[string]string{
		"jumphost": "jumphost", "root@jumphost": "jumphost", "jumphost:22": "jumphost", " jumphost ": "jumphost",
		"10.0.0.1": "10.0.0.1", "[fe80::1]": "fe80::1", "fe80::1": "fe80::1",
	} {
		if got, err := parseJumpHost(in); err != nil || got != want {
			t.Errorf("parseJumpHost(%q) = %q %v, want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]string{
		"admin@jumphost": "계정은 root 만", "jumphost:2222": "포트는 22 만", "": "비어 있습니다", "jump host": "쓸 수 없는 글자",
	} {
		if _, err := parseJumpHost(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parseJumpHost(%q) 오류 = %v, %q 가 들어 있어야 함", in, err, want)
		}
	}
}

// -J 를 주면 직접 닿는 호스트도 직접 접속하지 않고 점프 서버를 거친다. 점프 접속은 여러 호스트가 한 번만 같이 쓴다.
func TestJumpAlwaysViaJump(t *testing.T) {
	target := startTarget(t, echoOK)
	fj := startJump(t, false, nil)
	j, msgs := setJump(t, fj.addr, 50, 3*time.Second)
	for i := 1; i <= 3; i++ {
		if out, err := runHost(target, testPW, 3*time.Second, dialOpts{}); err != nil || out != "ok\n" {
			t.Fatalf("out=%q err=%v", out, err)
		}
		if n := atomic.LoadInt32(&fj.opens); n != int32(i) {
			t.Errorf("경유 채널 %d개, %d개여야 함", n, i)
		}
	}
	if atomic.LoadInt32(&fj.accepts) != 1 || atomic.LoadInt32(&j.dials) != 1 || len(msgs()) != 0 {
		t.Errorf("점프 접속은 한 번, 안내 없음이어야 함: accepts=%d dials=%d msgs=%v", fj.accepts, j.dials, msgs())
	}
}

// 직접 접속이 응답 없는(직접은 -t 까지 기다려야 하는) 대상도 기다리지 않고 바로 경유한다.
// 이름은 여기서 조회하지 않고 그대로 넘겨 점프 서버가 해석한다.
func TestJumpNoWaitForDirect(t *testing.T) {
	const name = "gossh-jump-test.invalid"
	target := startTarget(t, echoOK)
	fj := startJump(t, false, map[string]string{name + ":22": target})
	setJump(t, fj.addr, 50, 3*time.Second)
	start := time.Now()
	out, err := runHost(name, testPW, 3*time.Second, dialOpts{dnsSem: make(chan struct{}, 1)})
	if err != nil || out != "ok\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if el := time.Since(start); el > 400*time.Millisecond { // DNS 재시도(250ms x 2)를 했다면 0.5초 이상
		t.Errorf("바로 경유해야 하는데 %v 걸림", el)
	}
}

// 점프 서버가 포워딩을 거부하면 안내는 한 번만, 호스트들은 접속불가.
func TestJumpForwardDenied(t *testing.T) {
	fj := startJump(t, true, nil)
	_, msgs := setJump(t, fj.addr, 50, 3*time.Second)
	for i := 0; i < 3; i++ {
		_, err := runHost(closedAddr(t), testPW, 3*time.Second, dialOpts{})
		var jv *jumpViaErr
		if !errors.As(err, &jv) || isRefusedErr(err) {
			t.Fatalf("포워딩 거부 오류 = %v", err)
		}
	}
	if m := msgs(); len(m) != 1 || m[0] != jumpNoForwardMsg {
		t.Errorf("포워딩 거부 안내는 한 번: %q", m)
	}
}

// Refused 분류: 대상의 포트가 닫힌 것만. 점프 서버 자체가 Refused 면 대상 탓이 아니라 접속불가다.
func TestJumpRefusedClass(t *testing.T) {
	fj := startJump(t, false, nil)
	setJump(t, fj.addr, 50, 2*time.Second)
	if _, err := runHost(closedAddr(t), testPW, 2*time.Second, dialOpts{}); !isRefusedErr(err) ||
		!strings.HasPrefix(hostConnectErr(err).Error(), "SSH 접속 실패: 점프 서버 127.0.0.1 경유 실패: ") {
		t.Errorf("대상 포트 닫힘 오류 = %v", err)
	}
	setJump(t, closedAddr(t), 50, 2*time.Second)
	if _, err := runHost(closedAddr(t), testPW, 2*time.Second, dialOpts{}); err == nil || isRefusedErr(err) {
		t.Errorf("점프 서버 Refused 오류 = %v", err)
	}
}

// 쓰던 점프 연결이 도중에 끊기면 다음 호스트가 다시 접속한다.
func TestJumpReconnectAfterDrop(t *testing.T) {
	target := startTarget(t, echoOK)
	fj := startJump(t, false, nil)
	j, _ := setJump(t, fj.addr, 50, 2*time.Second)
	c, err := j.connect()
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if out, err := runHost(target, testPW, 2*time.Second, dialOpts{}); err == nil && out == "ok\n" {
			if n := atomic.LoadInt32(&j.dials); n != 2 {
				t.Errorf("점프 접속 시도 = %d, 2 여야 함", n)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("끊긴 뒤 다시 접속하지 못함")
}

// 점프 서버가 응답하지 않아도 Ctrl+C 취소는 바로 된다.
func TestJumpCancelWhileConnecting(t *testing.T) {
	silent := listenLocal(t) // 받기만 하고 SSH 인사를 하지 않음
	setJump(t, silent.Addr().String(), 50, 5*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	ctl := &hostCtl{ctx: ctx, cancelFn: cancel}
	time.AfterFunc(200*time.Millisecond, ctl.cancel)
	start := time.Now()
	if _, err := runHost("x", testPW, 5*time.Second, dialOpts{ctl: ctl}); err == nil {
		t.Fatal("성공하면 안 됨")
	}
	if el := time.Since(start); el > time.Second {
		t.Errorf("취소까지 %v", el)
	}
}

// 실제 동시 수 = min(-Jc, -c). -J 가 없으면 -c 그대로.
func TestCapConc(t *testing.T) {
	j := &jumpConfig{jc: 50}
	for in, want := range map[int]int{1000: 50, 50: 50, 1: 1} {
		if got := j.capConc(in); got != want {
			t.Errorf("-Jc 50, -c %d → %d, %d 여야 함", in, got, want)
		}
	}
	if got := (*jumpConfig)(nil).capConc(1000); got != 1000 {
		t.Errorf("-J 없음: %d", got)
	}
}

// 본 명령과 -sv: 1차와 재검증 모두 점프 서버를 거치고, 대상 포트가 닫혔으면 Refused 로 분류한다.
func TestRunViaJumpAndRecheck(t *testing.T) {
	fj := startJump(t, false, nil)
	setJump(t, fj.addr, 50, 2*time.Second)
	host := closedAddr(t)
	auth := []ssh.AuthMethod{ssh.Password(testPW)}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var okN int
	var failed, refused, osInst, noSvr []string
	var completed int64
	wg.Add(1)
	runSSHCommand(host, "echo", "u", auth, "22", 2*time.Second, false, false, map[string]string{}, &wg,
		make(chan struct{}, 1), make(chan struct{}, 1), &okN, &failed, &refused, &osInst, &noSvr, &mu, &completed)
	if len(refused) != 1 || len(failed) != 0 || atomic.LoadInt32(&fj.opens) != 1 {
		t.Errorf("본 명령: refused=%v failed=%v opens=%d", refused, failed, fj.opens)
	}
	o := surveyOpts{user: "u", auth: auth, port: "22", timeout: 2 * time.Second, concurrency: 4}
	if res := o.run([]string{host}, []string{"echo"}, true); res[host].reachable {
		t.Errorf("닫힌 포트인데 접속됨: %+v", res[host])
	}
	if n := atomic.LoadInt32(&fj.opens); n != 3 {
		t.Errorf("-sv 1차 + 재검증 뒤 경유 채널 열기 %d회, 3회여야 함", n)
	}
}

// 점프 서버 접속이 실패하면 기억해 두고 호스트마다 다시 접속하지 않는다(안내도 한 번).
func TestJumpConnectFailRemembered(t *testing.T) {
	l := listenLocal(t)
	var accepts int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			atomic.AddInt32(&accepts, 1)
			c.Close() // 핸드셰이크 전에 끊음
		}
	}()
	_, msgs := setJump(t, l.Addr().String(), 50, 2*time.Second)
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := runHost(closedAddr(t), testPW, 2*time.Second, dialOpts{}); err == nil {
				t.Error("점프 접속 실패인데 성공")
			}
		}()
	}
	wg.Wait()
	if n := atomic.LoadInt32(&accepts); n != 1 {
		t.Errorf("점프 서버 접속 시도 = %d, 1 이어야 함", n)
	}
	if m := msgs(); len(m) != 1 || !strings.HasPrefix(m[0], "[점프] 점프 서버 접속 실패: ") {
		t.Errorf("점프 접속 실패 안내는 한 번: %q", m)
	}
}

// 점프 경유 대상이 응답하지 않으면(채널 열기 무응답 / 열린 뒤 SSH 무응답) -t 안에 실패한다.
func TestJumpBlackholeTimeout(t *testing.T) {
	silent := listenLocal(t)
	var held []net.Conn // 받기만 하고 아무 말도 하지 않음(GC 로 닫히지 않게 잡아 둠)
	var heldMu sync.Mutex
	t.Cleanup(func() {
		heldMu.Lock()
		for _, c := range held {
			c.Close()
		}
		heldMu.Unlock()
	})
	go func() {
		for {
			c, err := silent.Accept()
			if err != nil {
				return
			}
			heldMu.Lock()
			held = append(held, c)
			heldMu.Unlock()
		}
	}()
	openHang, sshHang := closedAddr(t), closedAddr(t)
	fj := startJump(t, false, map[string]string{openHang: blockOpen, sshHang: silent.Addr().String()})
	j, _ := setJump(t, fj.addr, 50, time.Second)
	if _, err := j.connect(); err != nil { // 점프 접속 시간은 빼고 잰다
		t.Fatal(err)
	}
	for _, h := range []string{openHang, sshHang} {
		start := time.Now()
		_, err := runHost(h, testPW, time.Second, dialOpts{})
		el := time.Since(start)
		if err == nil {
			t.Errorf("%s: 무응답 대상인데 성공", h)
		}
		if el > 3*time.Second {
			t.Errorf("%s: -t 1초인데 %v 걸림", h, el)
		}
		t.Logf("%s: %v 후 실패: %v", h, el.Round(time.Millisecond), err)
	}
}

// -J 가 없으면 접속 실패 오류는 예전과 같다(DNS 문구, Refused 원문, 점프 문구 없음).
func TestNoJumpErrorsUnchanged(t *testing.T) {
	activeJump = nil
	c := closedAddr(t)
	_, err := runHost(c, testPW, time.Second, dialOpts{})
	if err == nil || strings.Contains(err.Error(), "점프") || !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("Refused 오류 = %v", err)
	}
	if got := hostConnectErr(err).Error(); !strings.HasPrefix(got, "SSH 접속 실패: dial tcp ") {
		t.Errorf("문구 = %q", got)
	}
	de := hostConnectErr(&dnsLookupErr{errors.New("lookup x: no such host")})
	if de.Error() != "DNS 조회 실패: lookup x: no such host" {
		t.Errorf("DNS 문구 = %q", de.Error())
	}
}

// ---------------------------------------------------------------- 옵션 값 검사 / 대화형 점프 로그인

// -c/-t/-P 값 검사: 1 미만과 범위 밖·숫자가 아닌 포트는 한글 오류, 정상 값은 통과.
func TestCheckOptionValues(t *testing.T) {
	cases := []struct {
		name    string
		conc    int
		timeout int
		port    string
		wantErr string // "" 이면 통과, 아니면 오류 문구에 들어 있어야 할 글자
	}{
		{"기본값", 1000, 15, "22", ""},
		{"최솟값", 1, 1, "1", ""},
		{"최댓값 포트", 1, 1, "65535", ""},
		{"-c 0", 0, 15, "22", "-c 값이 올바르지 않습니다: 0 (1 이상)"},
		{"-c -1", -1, 15, "22", "-c 값이 올바르지 않습니다: -1 (1 이상)"},
		{"-t 0", 1000, 0, "22", "-t 값이 올바르지 않습니다: 0 (1 이상, 초 단위)"},
		{"-t -3", 1000, -3, "22", "-t 값이 올바르지 않습니다: -3 (1 이상, 초 단위)"},
		{"-P 0", 1000, 15, "0", `-P 값이 올바르지 않습니다: "0" (1~65535)`},
		{"-P 99999", 1000, 15, "99999", `-P 값이 올바르지 않습니다: "99999" (1~65535)`},
		{"-P 65536", 1000, 15, "65536", "-P 값이 올바르지 않습니다"},
		{"-P abc", 1000, 15, "abc", `-P 값이 올바르지 않습니다: "abc" (1~65535)`},
		{"-P -5", 1000, 15, "-5", `-P 값이 올바르지 않습니다: "-5" (1~65535)`},
		{"-P +22", 1000, 15, "+22", "-P 값이 올바르지 않습니다"},
		{"-P 빈 값", 1000, 15, "", "-P 값이 올바르지 않습니다"},
		{"-P 앞뒤 공백", 1000, 15, " 22", "-P 값이 올바르지 않습니다"},
	}
	for _, c := range cases {
		_, err := checkOptionValues(c.conc, false, "", c.timeout, c.port)
		if c.wantErr == "" {
			if err != nil {
				t.Errorf("%s: 통과해야 하는데 오류 %v", c.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: 오류 = %v, %q 가 들어 있어야 함", c.name, err, c.wantErr)
		}
	}
}

// -i 대화형: 점프 서버 비밀번호를 사람이 치는 시간(-t 보다 길어도)에는 제한을 두지 않는다. 그 외 경로는 -t 가 그대로 적용된다.
func TestJumpInteractiveNoLoginLimit(t *testing.T) {
	fj := startJump(t, false, nil)
	const timeout = 500 * time.Millisecond
	slow := func() []ssh.AuthMethod {
		return []ssh.AuthMethod{ssh.PasswordCallback(func() (string, error) {
			time.Sleep(1200 * time.Millisecond) // 사람이 천천히 입력
			return testPW, nil
		})}
	}
	cases := []struct {
		name         string
		noLoginLimit bool
		wantErr      bool
	}{
		{"비대화형은 -t 안에 로그인해야 함", false, true},
		{"대화형은 로그인 제한 없음", true, false},
	}
	for _, c := range cases {
		h, p, _ := net.SplitHostPort(fj.addr)
		j := newJumpConfig("u", h, p, slow(), timeout, 1)
		j.notify = func(string) {}
		j.noLoginLimit = c.noLoginLimit
		client, err := j.connect()
		if (err != nil) != c.wantErr || (err == nil && client == nil) {
			t.Errorf("%s: client=%v err=%v, 오류 여부 %v 여야 함", c.name, client != nil, err, c.wantErr)
		}
		if c.wantErr && err != nil && !strings.Contains(err.Error(), "timeout") {
			t.Errorf("%s: -t 시간 초과 오류여야 함: %v", c.name, err)
		}
		j.close()
	}
}
