package main

// ★ -J 점프 서버 경유 접속 (ssh -J 와 같은 TCP 포워딩 방식): gossh -w <호스트파일> -J <점프호스트> "명령어"
// -J 를 주면 직접 접속을 해 보지 않고 모든 대상 호스트에 바로 점프 서버를 거쳐 접속한다.
// (직접 닿지 않는 대역에서 직접 접속이 -t 만큼 시간초과되기를 기다린 뒤 경유하던 것이 느린 원인이었다)
// 점프 서버에 SSH 로 한 번 접속해 두고, 호스트마다 그 연결 위에 direct-tcpip 채널을 열어 대상 호스트:포트로
// 이은 뒤 그 채널 위에서 평소와 같은 SSH 핸드셰이크를 한다. 점프 서버 계정은 root, 포트는 22 만 쓴다.
// 점프 서버에는 아무것도 설치하지 않는다. 대상 이름은 점프 서버가 해석한다.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

// 점프 서버 경유 동시 접속 수 기본값(-Jc).
const defaultJumpConcurrency = 50

// 점프 서버 연결이 쓰이는 동안 보내는 keepalive 간격.
const jumpKeepAliveInterval = 30 * time.Second

// 점프 서버가 포워딩을 거부할 때 한 번만 찍는 안내.
const jumpNoForwardMsg = "[점프] 점프 서버가 TCP 포워딩을 허용하지 않습니다 (AllowTcpForwarding)"

// jumpConnectFailMsg는 점프 서버 접속 자체가 실패했을 때 한 번만 찍는 안내다(-h -J 예시와 같이 씀).
func jumpConnectFailMsg(err error) string {
	return fmt.Sprintf("[점프] 점프 서버 접속 실패: %v", err)
}

// activeJump는 -J 를 줬을 때만 nil 이 아니다(접속하는 모든 곳이 connectTarget 으로 같이 쓴다).
var activeJump *jumpConfig

// jumpConfig는 -J 점프 서버 설정과 공유 연결 상태다.
type jumpConfig struct {
	user, host, port string
	addr             string // 접속 주소(IPv6 는 [주소]:포트)
	name             string // 안내에 쓰는 이름
	auth             []ssh.AuthMethod
	timeout          time.Duration
	jc               int          // -Jc 값(실제 동시 수는 capConc)
	notify           func(string) // [점프] 안내 한 줄 출력(테스트에서 바꿈)
	noLoginLimit     bool         // -i 대화형: 점프 서버 비밀번호를 사람이 치는 동안 기다려야 해서 점프 서버 로그인에 -t 제한을 두지 않음(TCP 연결 -t 는 그대로)

	// 점프 접속은 처음 필요할 때 한 번만 한다(connMu 를 잡고 접속하므로 동시에 온 호스트는 그 한 번을 기다림).
	// 실패도 기억해서 호스트마다 다시 하지 않는다. 단 재검증 시작(beginRecheck) 때 일시적 실패(시간초과·EOF 등)는
	// 한 번 더 접속해 본다. 점프 서버 인증 실패는 끝까지 기억한다. 쓰던 연결이 끊기면 다음 호스트가 다시 접속한다.
	connMu       sync.Mutex
	client       *ssh.Client
	err          error
	closed       bool
	failNotified bool
	fwdOnce      sync.Once
	dials        int32 // 점프 서버 접속 시도 횟수(테스트 확인용)
}

// 점프 서버는 이 계정·포트만 쓴다(-u/-P 와 상관없음).
const (
	jumpUser = "root"
	jumpPort = "22"
)

// parseJumpHost는 -J 값에서 점프 호스트를 뽑는다. 계정은 root, 포트는 22 만 쓰므로 호스트만 적으면 된다.
// 같은 뜻인 root@호스트, 호스트:22 는 받고, 다른 계정·포트는 조용히 무시하지 않고 오류로 돌려준다.
func parseJumpHost(spec string) (string, error) {
	user, host, port, err := parseJumpSpec(spec, jumpUser)
	switch {
	case err != nil:
		return "", err
	case user != jumpUser:
		return "", fmt.Errorf("점프 서버 계정은 %s 만 쓸 수 있습니다: %q", jumpUser, user)
	case port != jumpPort:
		return "", fmt.Errorf("점프 서버 포트는 %s 만 쓸 수 있습니다: %q", jumpPort, port)
	}
	return host, nil
}

// parseJumpSpec은 -J 값 "[계정@]호스트[:포트]" 를 나눈다. 계정이 없으면 defUser, 포트가 없으면 22.
// IPv6 는 [주소] 또는 [주소]:포트 로 쓴다(괄호 없는 IPv6 주소는 포트 없이 주소로 본다).
func parseJumpSpec(spec, defUser string) (user, host, port string, err error) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", "", "", errors.New("값이 비어 있습니다")
	}
	user = defUser
	if i := strings.LastIndex(s, "@"); i >= 0 {
		user = s[:i]
		s = s[i+1:]
		if user == "" {
			return "", "", "", errors.New("@ 앞의 계정이 비어 있습니다")
		}
	}
	port = "22"
	switch {
	case strings.HasPrefix(s, "["):
		end := strings.Index(s, "]")
		if end < 0 {
			return "", "", "", errors.New("[ 로 시작한 주소에 ] 가 없습니다")
		}
		host = s[1:end]
		rest := s[end+1:]
		if rest != "" {
			if !strings.HasPrefix(rest, ":") {
				return "", "", "", fmt.Errorf("] 뒤에는 :포트 만 올 수 있습니다: %q", rest)
			}
			port = rest[1:]
		}
	case strings.Count(s, ":") == 1:
		host, port = s[:strings.Index(s, ":")], s[strings.Index(s, ":")+1:]
	default:
		host = s // 일반 호스트명·IPv4, 또는 괄호 없는 IPv6 주소
	}
	if host == "" {
		return "", "", "", errors.New("호스트가 비어 있습니다")
	}
	if strings.ContainsAny(host, " \t@[]") {
		return "", "", "", fmt.Errorf("호스트에 쓸 수 없는 글자가 있습니다: %q", host)
	}
	if n, perr := strconv.Atoi(port); perr != nil || n < 1 || n > 65535 {
		return "", "", "", fmt.Errorf("포트가 올바르지 않습니다: %q", port)
	}
	return user, host, port, nil
}

// newJumpConfig는 점프 설정을 만든다(접속은 처음 필요할 때 한다).
func newJumpConfig(user, host, port string, auth []ssh.AuthMethod, timeout time.Duration, jc int) *jumpConfig {
	return &jumpConfig{
		user: user, host: host, port: port,
		addr: net.JoinHostPort(host, port), name: host,
		auth: auth, timeout: timeout, jc: jc,
		notify: func(s string) { emit(os.Stderr, colorize(colorYellow, s)+"\n") },
	}
}

// capConc는 실제 동시 접속 수다: -J 를 줬으면 모든 호스트가 점프 서버를 거치므로 min(-Jc, n), 아니면 n 그대로.
func (j *jumpConfig) capConc(n int) int {
	if j != nil && j.jc < n {
		return j.jc
	}
	return n
}

// beginRecheck는 재검증을 시작하기 전에 부른다.
// 점프 서버 접속이 일시적 이유(시간초과·EOF·끊김·Refused 등)로 실패해 있었으면 한 번 더 접속해 보게 기억을 지운다.
// 점프 서버 인증 실패 같은 실패는 그대로 기억한다(호스트마다 다시 접속하지 않음).
func (j *jumpConfig) beginRecheck() {
	if j == nil {
		return
	}
	j.connMu.Lock()
	if !j.closed && j.client == nil && j.err != nil && isConnLevelErr(j.err) {
		j.err = nil
	}
	j.connMu.Unlock()
}

// interactiveJumpAuth는 -i <호스트> 대화형 접속에서 점프 서버 인증 방법이다(키 자동 탐색 → -p, -p 가 없으면 물어봄).
func interactiveJumpAuth(password, user, host string) []ssh.AuthMethod {
	auth, _ := getAuthMethods("", password)
	if password == "" {
		auth = append(auth, ssh.PasswordCallback(func() (string, error) {
			return promptPassword(fmt.Sprintf("%s@%s's password: ", user, host))
		}))
	}
	return auth
}

// connect는 점프 서버에 한 번만 접속한다. 실패하면 [점프] 안내를 한 번 찍고 그 실패를 계속 돌려준다
// (beginRecheck 가 일시적 실패 기억을 지웠으면 한 번 더 접속한다).
func (j *jumpConfig) connect() (*ssh.Client, error) {
	j.connMu.Lock()
	defer j.connMu.Unlock()
	if j.client != nil || j.err != nil {
		return j.client, j.err
	}
	atomic.AddInt32(&j.dials, 1)
	var conn net.Conn
	addr, err := resolveAddr(context.Background(), net.DefaultResolver, make(chan struct{}, 1), j.addr)
	if err == nil {
		d := net.Dialer{Timeout: j.timeout}
		conn, err = d.Dial("tcp", addr)
	}
	if err == nil {
		if !j.noLoginLimit {
			conn.SetDeadline(time.Now().Add(j.timeout)) // 점프 서버 로그인에도 -t 적용(-i 대화형은 사람이 비밀번호를 쳐서 제외)
		}
		c, chans, reqs, herr := ssh.NewClientConn(conn, j.addr, newSSHClientConfig(j.user, j.auth, j.timeout))
		if herr != nil {
			conn.Close()
			err = herr
		} else {
			conn.SetDeadline(time.Time{})
			client := ssh.NewClient(c, chans, reqs)
			j.client = client
			stop := make(chan struct{})
			go j.keepAlive(client, stop)
			go func() {
				client.Wait() // 연결이 끝나면 keepalive 를 멈추고, 도중에 끊긴 것이면 다음 호스트가 다시 접속하게 한다
				close(stop)
				j.connMu.Lock()
				if !j.closed {
					j.client = nil
				}
				j.connMu.Unlock()
			}()
		}
	}
	if err != nil {
		j.err = err
		if !j.failNotified {
			j.failNotified = true
			j.notify(jumpConnectFailMsg(err))
		}
	}
	return j.client, j.err
}

// keepAlive는 점프 연결이 쓰이는 동안 30초마다 keepalive 요청을 보낸다.
func (j *jumpConfig) keepAlive(c *ssh.Client, stop chan struct{}) {
	t := time.NewTicker(jumpKeepAliveInterval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); err != nil {
				return
			}
		case <-stop:
			return
		}
	}
}

// close는 실행이 끝날 때 점프 연결을 닫는다(nil 이어도 됨). Ctrl+C 로 끝낼 때 아직 점프 서버에
// 접속하는 중이면 기다리지 않는다(바로 프로그램이 끝남).
func (j *jumpConfig) close() {
	if j == nil || !j.connMu.TryLock() {
		return
	}
	defer j.connMu.Unlock()
	if j.closed {
		return
	}
	j.closed = true
	if j.client == nil {
		j.err = errors.New("점프 연결 종료됨") // 아직 접속 안 했으면 이후 접속하지 않게
	}
	if j.client != nil {
		j.client.Close()
	}
}

// dialVia는 점프 서버에서 target(호스트:포트)으로 TCP 채널을 연다. 이름 해석은 점프 서버가 한다.
// 채널 열기도 -t 안에 끝나야 한다. 포워딩 거부(administratively prohibited)면 안내를 한 번만 찍는다.
func (j *jumpConfig) dialVia(ctx context.Context, target string, timeout time.Duration) (net.Conn, error) {
	// 점프 서버 접속을 기다리는 동안에도 Ctrl+C 취소가 바로 되게 따로 돌린다.
	var client *ssh.Client
	var err error
	ready := make(chan struct{})
	go func() {
		client, err = j.connect()
		close(ready)
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, &jumpConnErr{err}
	}
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := client.DialContext(dctx, "tcp", target)
	if err != nil {
		var oe *ssh.OpenChannelError
		if errors.As(err, &oe) && oe.Reason == ssh.Prohibited {
			j.fwdOnce.Do(func() { j.notify(jumpNoForwardMsg) })
		}
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			err = fmt.Errorf("점프 서버에서 %s 연결 시간 초과", target)
		}
		return nil, err
	}
	return conn, nil
}

// ---------------------------------------------------------------- 공용 접속 함수

// dnsLookupErr는 DNS 선행 조회 실패다(문구는 예전 "DNS 조회 실패: ..." 그대로).
type dnsLookupErr struct{ err error }

func (e *dnsLookupErr) Error() string { return "DNS 조회 실패: " + e.err.Error() }
func (e *dnsLookupErr) Unwrap() error { return e.err }

// tcpDialErr는 TCP 연결 단계 실패다(문구는 원래 오류 그대로, 단계만 표시).
type tcpDialErr struct{ err error }

func (e *tcpDialErr) Error() string { return e.err.Error() }
func (e *tcpDialErr) Unwrap() error { return e.err }

// jumpConnErr는 점프 서버 접속 자체가 실패한 경우다(문구는 예전 "점프 서버 접속 실패: ..." 그대로).
// 대상 호스트 탓이 아니므로 Refused 로 분류하지 않는다(isRefusedErr).
type jumpConnErr struct{ err error }

func (e *jumpConnErr) Error() string { return "점프 서버 접속 실패: " + e.err.Error() }
func (e *jumpConnErr) Unwrap() error { return e.err }

// jumpViaErr는 점프 서버까지는 됐지만 대상 호스트에 경유 접속하지 못한 경우다.
type jumpViaErr struct {
	via string
	err error
}

func (e *jumpViaErr) Error() string {
	return fmt.Sprintf("점프 서버 %s 경유 실패: %v", e.via, e.err)
}
func (e *jumpViaErr) Unwrap() error { return e.err }

// isRefusedErr는 대상 호스트가 접속을 거부(포트 닫힘)했는지다. 점프 경유면 점프 서버가 알려 준 사유로 본다.
func isRefusedErr(err error) bool {
	var jce *jumpConnErr
	return !errors.As(err, &jce) && strings.Contains(strings.ToLower(err.Error()), "connection refused")
}

// hostConnectErr는 본 명령·-sv·-lu 의 접속 실패 문구다: DNS 실패는 그대로, 나머지는 "SSH 접속 실패: ...".
func hostConnectErr(err error) error {
	var de *dnsLookupErr
	if errors.As(err, &de) {
		return err
	}
	return connectFailErr(err)
}

// isConnLevelErr는 재검증 때 점프 서버에 다시 접속해 볼 접속 단계 실패인지 본다: DNS 실패, TCP 연결 실패(시간초과·거부·경로 없음),
// 인증 전 핸드셰이크 시간초과·EOF·끊김. 인증 실패(unable to authenticate)는 아니다.
func isConnLevelErr(err error) bool {
	if err == nil {
		return false
	}
	var de *dnsLookupErr
	var te *tcpDialErr
	if errors.As(err, &de) || errors.As(err, &te) {
		return true
	}
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "unable to authenticate") || strings.Contains(s, "no supported methods remain") {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	for _, k := range []string{"eof", "i/o timeout", "connection reset", "connection refused", "no route to host", "network is unreachable", "broken pipe"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// targetAddr는 "host:port" 표기는 그대로, 그 외(호스트명/IPv4/IPv6)는 port 를 붙인다(IPv6 는 [주소]:포트).
func targetAddr(host, port string) string {
	if net.ParseIP(host) != nil || !strings.Contains(host, ":") {
		return net.JoinHostPort(host, port)
	}
	return host
}

// dialOpts는 접속하는 곳마다 다른 부분이다(예전 동작·문구를 그대로 두기 위해).
type dialOpts struct {
	ctl          *hostCtl      // nil 이면 Ctrl+C 연동 없음
	dnsSem       chan struct{} // nil 이면 DNS 선행 조회를 하지 않음(-tmp/-limit/-rpm 비교서버, -i)
	noLoginLimit bool          // -i 대화형: 사람이 비밀번호를 치는 동안 기다려야 해서 로그인에 제한시간 없음
}

// connectTarget은 대상 호스트에 접속하는 공용 함수다. -J 가 없으면 직접 접속한다(DNS 선행 조회 → TCP → 핸드셰이크·인증,
// -t 는 로그인까지만). -J 가 있으면 직접 접속은 하지 않고 바로 점프 서버를 거쳐 접속한다.
func connectTarget(host, port string, cfg *ssh.ClientConfig, timeout time.Duration, o dialOpts) (*ssh.Client, error) {
	ctx := context.Background()
	if o.ctl != nil {
		ctx = o.ctl.ctx
	}
	target := targetAddr(host, port)
	if activeJump != nil {
		return activeJump.connectVia(ctx, target, cfg, timeout, o)
	}
	addr := target
	if o.dnsSem != nil {
		var err error
		if addr, err = resolveAddr(ctx, net.DefaultResolver, o.dnsSem, target); err != nil {
			return nil, err
		}
	}
	return dialDirect(ctx, addr, target, cfg, timeout, o)
}

// connectVia는 점프 서버를 거쳐 target(호스트:포트)에 접속한다.
func (j *jumpConfig) connectVia(ctx context.Context, target string, cfg *ssh.ClientConfig, timeout time.Duration, o dialOpts) (*ssh.Client, error) {
	conn, err := j.dialVia(ctx, target, timeout)
	if err != nil {
		var jce *jumpConnErr
		if errors.As(err, &jce) {
			return nil, err
		}
		return nil, &jumpViaErr{j.name, err}
	}
	if o.ctl != nil {
		o.ctl.setConn(conn) // Ctrl+C 두 번이면 이 채널을 닫아 걸린 접속·명령을 끝낸다
	}
	// ★ 포워딩 채널은 SetDeadline 을 지원하지 않아서, -t 가 지나면 채널을 닫는 타이머로 로그인 제한시간을 둔다.
	var timer *time.Timer
	var fired int32
	if !o.noLoginLimit {
		timer = time.AfterFunc(timeout, func() {
			atomic.StoreInt32(&fired, 1)
			conn.Close()
		})
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, target, cfg)
	if timer != nil && !timer.Stop() && atomic.LoadInt32(&fired) == 1 {
		if err == nil {
			c.Close()
		}
		err = fmt.Errorf("로그인 시간 초과(%v)", timeout)
	}
	if err != nil {
		conn.Close()
		return nil, &jumpViaErr{j.name, err}
	}
	return ssh.NewClient(c, chans, reqs), nil
}

// dialDirect는 직접 접속이다: addr 로 TCP 연결 후 SSH 핸드셰이크, -t 는 로그인 완료까지만.
// addr 는 target 과 같거나, DNS 선행 조회로 이미 얻은 IP 주소다.
func dialDirect(ctx context.Context, addr, target string, cfg *ssh.ClientConfig, timeout time.Duration, o dialOpts) (*ssh.Client, error) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, &tcpDialErr{err}
	}
	if o.ctl != nil {
		o.ctl.setConn(conn)
	}
	if !o.noLoginLimit {
		conn.SetDeadline(time.Now().Add(timeout))
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, target, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if !o.noLoginLimit {
		conn.SetDeadline(time.Time{})
	}
	return ssh.NewClient(c, chans, reqs), nil
}
