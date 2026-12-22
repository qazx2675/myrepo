package main

import (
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
func runHost(host, pw string, timeout time.Duration, o dialOpts) (string, bool, error) {
	cfg := newSSHClientConfig("u", []ssh.AuthMethod{ssh.Password(pw)}, timeout)
	client, via, err := connectTarget(host, "22", cfg, timeout, o)
	if err != nil {
		return "", false, err
	}
	defer client.Close()
	sess, err := client.NewSession()
	if err != nil {
		return "", via, err
	}
	defer sess.Close()
	out, err := sess.Output("echo")
	return string(out), via, err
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

// 직접 접속이 되는 호스트는 점프 서버를 건드리지 않는다(점프 접속 0회, 직접 슬롯 반납 호출 없음).
func TestJumpDirectSuccessNoJump(t *testing.T) {
	target := startTarget(t, echoOK)
	fj := startJump(t, false, nil)
	j, msgs := setJump(t, fj.addr, 50, 3*time.Second)
	called := false
	out, via, err := runHost(target, testPW, 3*time.Second, dialOpts{beforeJump: func() { called = true }})
	if err != nil || out != "ok\n" || via {
		t.Fatalf("직접 접속 결과 out=%q via=%v err=%v", out, via, err)
	}
	if atomic.LoadInt32(&fj.accepts) != 0 || atomic.LoadInt32(&j.dials) != 0 || called || len(msgs()) != 0 {
		t.Errorf("직접 성공인데 점프를 건드림: accepts=%d dials=%d beforeJump=%v msgs=%v", fj.accepts, j.dials, called, msgs())
	}
}

// 직접 접속이 안 되는(Refused) 호스트는 점프 경유로 성공하고, 점프 접속은 여러 호스트가 한 번만 같이 쓴다.
func TestJumpDirectFailJumpSuccess(t *testing.T) {
	target := startTarget(t, echoOK)
	remap := map[string]string{}
	var hosts []string
	for i := 0; i < 3; i++ {
		c := closedAddr(t)
		remap[c] = target
		hosts = append(hosts, c)
	}
	fj := startJump(t, false, remap)
	j, msgs := setJump(t, fj.addr, 50, 3*time.Second)
	for _, h := range hosts {
		called := false
		out, via, err := runHost(h, testPW, 3*time.Second, dialOpts{beforeJump: func() { called = true }})
		if err != nil || out != "ok\n" || !via || !called {
			t.Fatalf("%s: 점프 경유 결과 out=%q via=%v beforeJump=%v err=%v", h, out, via, called, err)
		}
	}
	if atomic.LoadInt32(&fj.accepts) != 1 || atomic.LoadInt32(&j.dials) != 1 {
		t.Errorf("점프 접속은 한 번이어야 함: accepts=%d dials=%d", fj.accepts, j.dials)
	}
	if len(msgs()) != 0 {
		t.Errorf("성공인데 [점프] 안내가 나옴: %v", msgs())
	}
}

// DNS 조회가 안 되는 이름은 점프 서버에 이름 그대로 넘겨서(점프 서버가 해석) 접속한다.
func TestJumpDNSFailViaJump(t *testing.T) {
	const name = "gossh-jump-test.invalid"
	if _, err := net.LookupHost(name); err == nil {
		t.Skip("테스트 이름이 이 환경에서 해석됨")
	}
	target := startTarget(t, echoOK)
	fj := startJump(t, false, map[string]string{name + ":2200": target})
	setJump(t, fj.addr, 50, 3*time.Second)
	out, via, err := runHost(name+":2200", testPW, 3*time.Second, dialOpts{dnsSem: make(chan struct{}, 1)})
	if err != nil || out != "ok\n" || !via {
		t.Fatalf("DNS 실패 → 점프 경유 결과 out=%q via=%v err=%v", out, via, err)
	}
}

// 점프 서버가 포워딩을 거부하면 안내는 한 번만, 호스트들은 접속불가(직접 오류는 Refused 그대로).
func TestJumpForwardDenied(t *testing.T) {
	fj := startJump(t, true, nil)
	_, msgs := setJump(t, fj.addr, 50, 3*time.Second)
	for i := 0; i < 3; i++ {
		_, via, err := runHost(closedAddr(t), testPW, 3*time.Second, dialOpts{})
		var jf *jumpFailErr
		if err == nil || via || !errors.As(err, &jf) {
			t.Fatalf("포워딩 거부인데 결과 via=%v err=%v", via, err)
		}
		if !strings.Contains(directErr(err).Error(), "connection refused") {
			t.Errorf("직접 오류가 Refused 여야 함: %v", directErr(err))
		}
	}
	if m := msgs(); len(m) != 1 || m[0] != jumpNoForwardMsg {
		t.Errorf("포워딩 거부 안내는 한 번: %q", m)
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
			if _, via, err := runHost(closedAddr(t), testPW, 2*time.Second, dialOpts{}); err == nil || via {
				t.Errorf("점프 접속 실패인데 성공: via=%v", via)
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

// -Jc 2: 점프 경유 세션은 동시에 2개를 넘지 않는다(세션이 끝날 때까지 슬롯을 잡음).
func TestJumpConcurrencyLimit(t *testing.T) {
	var cur, max int32
	target := startTarget(t, func(string) string {
		n := atomic.AddInt32(&cur, 1)
		for {
			m := atomic.LoadInt32(&max)
			if n <= m || atomic.CompareAndSwapInt32(&max, m, n) {
				break
			}
		}
		time.Sleep(300 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return "ok\n"
	})
	remap := map[string]string{}
	var hosts []string
	for i := 0; i < 6; i++ {
		c := closedAddr(t)
		remap[c] = target
		hosts = append(hosts, c)
	}
	fj := startJump(t, false, remap)
	j, _ := setJump(t, fj.addr, 2, 5*time.Second)
	var wg sync.WaitGroup
	var okN int32
	start := time.Now()
	for _, h := range hosts {
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			if out, via, err := runHost(h, testPW, 5*time.Second, dialOpts{}); err == nil && via && out == "ok\n" {
				atomic.AddInt32(&okN, 1)
			} else {
				t.Errorf("%s: out=%q via=%v err=%v", h, out, via, err)
			}
		}(h)
	}
	wg.Wait()
	if okN != 6 {
		t.Fatalf("성공 %d/6", okN)
	}
	if m := atomic.LoadInt32(&max); m > 2 || m < 1 {
		t.Errorf("동시 점프 경유 세션 최대 = %d, 2 이하여야 함", m)
	}
	if el := time.Since(start); el < 850*time.Millisecond {
		t.Errorf("6개를 2개씩(300ms) 하면 0.9초 이상 걸려야 함: %v", el)
	}
	// 세션이 모두 끝나면 슬롯이 모두 반납된다(client.Wait 고루틴은 비동기라 잠깐 기다림)
	deadline := time.Now().Add(2 * time.Second)
	for len(j.sem) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := len(j.sem); n != 0 {
		t.Errorf("끝난 뒤 -Jc 슬롯 %d개가 남음", n)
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
		_, via, err := runHost(h, testPW, time.Second, dialOpts{})
		el := time.Since(start)
		if err == nil || via {
			t.Errorf("%s: 무응답 대상인데 성공", h)
		}
		if el > 3*time.Second {
			t.Errorf("%s: -t 1초인데 %v 걸림", h, el)
		}
		t.Logf("%s: %v 후 실패: %v", h, el.Round(time.Millisecond), err)
	}
	if n := len(j.sem); n != 0 {
		t.Errorf("실패 뒤 -Jc 슬롯 %d개가 남음", n)
	}
}

// 인증 실패는 접속 단계 실패가 아니므로 점프로 다시 시도하지 않는다.
func TestJumpAuthFailNotRetried(t *testing.T) {
	target := startTarget(t, echoOK)
	fj := startJump(t, false, nil)
	j, _ := setJump(t, fj.addr, 50, 3*time.Second)
	_, via, err := runHost(target, "wrong", 3*time.Second, dialOpts{})
	if err == nil || via || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("인증 실패 결과 via=%v err=%v", via, err)
	}
	if atomic.LoadInt32(&fj.accepts) != 0 || atomic.LoadInt32(&j.dials) != 0 {
		t.Errorf("인증 실패인데 점프를 시도함: accepts=%d dials=%d", fj.accepts, j.dials)
	}
}

// -J 가 없으면 접속 실패 오류는 예전과 같다(DNS 문구, Refused 원문, 점프 문구 없음).
func TestNoJumpErrorsUnchanged(t *testing.T) {
	activeJump = nil
	c := closedAddr(t)
	_, _, err := runHost(c, testPW, time.Second, dialOpts{})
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

// ---------------------------------------------------------------- 재검증(2차)은 직접만 / 옵션 값 검사 / 대화형 점프 로그인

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

// 재검증에서 점프를 다시 쓰는 경우는 1차 직접 실패가 DNS 조회 실패일 때뿐이다.
func TestJumpRetryAllowed(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"DNS 조회 실패", &dnsLookupErr{errors.New("lookup x: no such host")}, true},
		{"DNS 조회 실패를 감싼 오류", &jumpFailErr{&dnsLookupErr{errors.New("no such host")}, errors.New("x"), "j"}, true},
		{"TCP 시간초과", &tcpDialErr{errors.New("dial tcp 1.2.3.4:22: i/o timeout")}, false},
		{"Refused", &tcpDialErr{errors.New("connect: connection refused")}, false},
		{"핸드셰이크 EOF", errors.New("ssh: handshake failed: EOF"), false},
		{"없음", nil, false},
	}
	for _, c := range cases {
		if got := jumpRetryAllowed(c.err); got != c.want {
			t.Errorf("%s: jumpRetryAllowed = %v, %v 여야 함", c.name, got, c.want)
		}
	}
}

// 1차에서 직접·점프가 모두 실패한 호스트는 재검증에서 점프 서버를 건드리지 않고 직접만 시도한다.
// 1차를 거치지 않은 호스트나 재검증이 아닌 접속은 그대로 점프를 쓴다.
func TestJumpRetryDirectOnly(t *testing.T) {
	fj := startJump(t, false, nil) // 점프 서버는 있지만 대상(닫힌 포트)에 못 닿음 → 점프도 실패
	setJump(t, fj.addr, 50, 2*time.Second)
	host := closedAddr(t)

	_, via, err := runHost(host, testPW, 2*time.Second, dialOpts{})
	var jf *jumpFailErr
	if err == nil || via || !errors.As(err, &jf) || atomic.LoadInt32(&fj.opens) != 1 {
		t.Fatalf("1차: via=%v opens=%d err=%v (점프까지 한 번 시도하고 실패해야 함)", via, fj.opens, err)
	}
	firstMsg := err.Error()

	// 재검증: 직접만. 점프 채널을 더 열지 않고, 오류는 1차와 같은 형식(직접 사유 + 1차 점프 사유).
	_, via, err = runHost(host, testPW, 2*time.Second, dialOpts{retry: true})
	if err == nil || via || !errors.As(err, &jf) {
		t.Fatalf("재검증: via=%v err=%v", via, err)
	}
	if n := atomic.LoadInt32(&fj.opens); n != 1 {
		t.Errorf("재검증이 점프를 다시 시도함: 채널 열기 %d회, 1회여야 함", n)
	}
	if !strings.Contains(directErr(err).Error(), "connection refused") || !strings.Contains(err.Error(), "경유도 실패") {
		t.Errorf("재검증 오류 형식이 1차와 달라짐: %v (1차: %s)", err, firstMsg)
	}

	// 재검증이 아닌 접속은 기록과 상관없이 점프를 쓴다(예: -sv 를 같은 호스트 목록으로 다시 실행).
	if _, _, err = runHost(host, testPW, 2*time.Second, dialOpts{}); err == nil || atomic.LoadInt32(&fj.opens) != 2 {
		t.Errorf("재검증이 아닌 접속은 점프를 써야 함: opens=%d err=%v", fj.opens, err)
	}

	// 1차 기록이 없는 호스트는 재검증이어도 점프를 쓴다(1차에서 인증 실패 등 점프 전에 끝난 호스트).
	if _, _, err = runHost(closedAddr(t), testPW, 2*time.Second, dialOpts{retry: true}); err == nil || atomic.LoadInt32(&fj.opens) != 3 {
		t.Errorf("1차 기록이 없는 호스트는 점프를 써야 함: opens=%d err=%v", fj.opens, err)
	}
}

// 1차 직접 실패가 DNS 조회 실패였으면 재검증은 직접을 다시 보고, 접속 단계에서 또 실패하면 점프도 다시 쓴다(직접→점프→직접→점프).
func TestJumpRetryAfterDNSFailUsesJumpAgain(t *testing.T) {
	const name = "gossh-jump-retry.invalid"
	if _, err := net.LookupHost(name); err == nil {
		t.Skip("테스트 이름이 이 환경에서 해석됨")
	}
	fj := startJump(t, false, nil) // 이름을 점프 서버도 못 풀어서 점프 실패
	setJump(t, fj.addr, 50, 2*time.Second)
	host := name + ":2200"
	o := dialOpts{dnsSem: make(chan struct{}, 1)}

	if _, _, err := runHost(host, testPW, 2*time.Second, o); err == nil || atomic.LoadInt32(&fj.opens) != 1 {
		t.Fatalf("1차: opens=%d err=%v", fj.opens, err)
	}
	o.retry = true
	_, _, err := runHost(host, testPW, 2*time.Second, o)
	if err == nil || atomic.LoadInt32(&fj.opens) != 2 {
		t.Fatalf("DNS 실패였으면 재검증도 점프를 써야 함: opens=%d err=%v", fj.opens, err)
	}
	var de *dnsLookupErr
	if !errors.As(err, &de) {
		t.Errorf("재검증 직접 오류도 DNS 조회 실패여야 함: %v", err)
	}
}

// 1차 직접 실패가 DNS 였던 호스트가 재검증 때 DNS 가 풀려 직접 접속되면 그대로 성공한다(점프 미사용).
func TestJumpRetryDirectRecovers(t *testing.T) {
	target := startTarget(t, echoOK)
	fj := startJump(t, false, nil)
	j, _ := setJump(t, fj.addr, 50, 2*time.Second)
	j.markFail(target, &dnsLookupErr{errors.New("no such host")}, errors.New("점프도 실패"))
	out, via, err := runHost(target, testPW, 2*time.Second, dialOpts{retry: true})
	if err != nil || via || out != "ok\n" || atomic.LoadInt32(&fj.opens) != 0 {
		t.Fatalf("재검증 직접 성공: out=%q via=%v opens=%d err=%v", out, via, fj.opens, err)
	}
	if _, ok := j.takeFail(target); ok {
		t.Errorf("접속이 끝난 뒤에는 지난 실패 기록이 남아 있으면 안 됨")
	}
}

// -J 가 없으면 재검증 표시(retry)가 있어도 아무것도 달라지지 않는다.
func TestJumpRetryNoJumpUnchanged(t *testing.T) {
	activeJump = nil
	c := closedAddr(t)
	_, via, err := runHost(c, testPW, time.Second, dialOpts{retry: true})
	var jf *jumpFailErr
	if err == nil || via || errors.As(err, &jf) || !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("-J 없는 재검증 오류 = %v", err)
	}
}

// 본 명령(runSSHCommand)의 재검증 호출: 1차는 점프까지, 재검증(retry)은 직접만. 접속불가 분류는 직접 접속 결과 기준.
func TestRunSSHCommandRetryDirectOnly(t *testing.T) {
	fj := startJump(t, false, nil)
	setJump(t, fj.addr, 50, 2*time.Second)
	host := closedAddr(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var okN int
	var failed, refused, osInst, noSvr []string
	var completed int64
	auth := []ssh.AuthMethod{ssh.Password(testPW)}
	run := func(retry bool) {
		failed, refused = nil, nil
		wg.Add(1)
		runSSHCommand(host, "echo", "u", auth, "22", 2*time.Second, false, false, map[string]string{}, &wg,
			make(chan struct{}, 1), make(chan struct{}, 1), &okN, &failed, &refused, &osInst, &noSvr, &mu, &completed, retry)
		wg.Wait()
	}
	run(false)
	if len(refused) != 1 || atomic.LoadInt32(&fj.opens) != 1 {
		t.Fatalf("1차: refused=%v failed=%v opens=%d", refused, failed, fj.opens)
	}
	run(true)
	if len(refused) != 1 || atomic.LoadInt32(&fj.opens) != 1 {
		t.Errorf("재검증: refused=%v failed=%v opens=%d (점프 채널 열기는 1회 그대로여야 함)", refused, failed, fj.opens)
	}
}

// -sv·-lu 의 재검증도 같다: 1차에서 직접·점프가 모두 실패한 호스트는 재검증에서 점프를 다시 시도하지 않는다.
func TestSurveyRetryDirectOnly(t *testing.T) {
	fj := startJump(t, false, nil)
	setJump(t, fj.addr, 50, 2*time.Second)
	host := closedAddr(t)
	o := surveyOpts{user: "u", auth: []ssh.AuthMethod{ssh.Password(testPW)}, port: "22", timeout: 2 * time.Second, concurrency: 4}
	res := o.run([]string{host}, []string{"echo"}, true)
	if res[host].reachable {
		t.Fatalf("닫힌 포트인데 접속됨: %+v", res[host])
	}
	if n := atomic.LoadInt32(&fj.opens); n != 1 {
		t.Errorf("1차 + 재검증에서 점프 채널 열기 %d회, 1회(1차만)여야 함", n)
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
