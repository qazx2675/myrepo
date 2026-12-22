package main

// ★ -J 점프 서버 경유 접속 (ssh -J 와 같은 TCP 포워딩 방식).
// 공용 관리 서버에서 직접 닿지 않는 대역이 있어서, 직접 접속을 먼저 지금과 똑같이 시도하고
// 접속 단계(DNS·TCP·핸드셰이크 시간초과/EOF)에서 실패한 호스트만 점프 서버를 거쳐 한 번 더 접속한다.
// 점프 서버에 SSH 로 한 번 접속해 두고(처음 필요할 때 한 번만), 호스트마다 그 연결 위에
// direct-tcpip 채널을 열어 대상 호스트:포트로 이은 뒤 그 채널 위에서 평소와 같은 SSH 핸드셰이크를 한다.
// 점프 서버에는 아무것도 설치하지 않는다. 인증 실패나 로그인 뒤 실패는 점프로 다시 시도하지 않는다.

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

// 점프 서버 경유 동시 접속 수 기본값(-Jc). 직접 접속의 -c 와는 따로 센다.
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
	name             string // 안내에 쓰는 이름(포트가 22 가 아니면 호스트:포트)
	auth             []ssh.AuthMethod
	timeout          time.Duration
	jc               int           // -Jc 값 그대로
	limit            int           // 실제 점프 경유 동시 수 = min(-Jc, 실제 -c) (capTo)
	sem              chan struct{} // 점프 경유 세션 수 제한(경유를 시작해서 그 호스트 세션이 끝날 때까지 잡음)
	semMu            sync.Mutex    // sem·limit 교체(capTo)와 읽기
	notify           func(string)  // [점프] 안내 한 줄 출력(테스트에서 바꿈)
	noLoginLimit     bool          // -i 대화형: 점프 서버 비밀번호를 사람이 치는 동안 기다려야 해서 점프 서버 로그인에 -t 제한을 두지 않음(TCP 연결 -t 는 그대로)

	// 점프 접속은 처음 필요할 때 한 번만 한다(connMu 를 잡고 접속하므로 동시에 온 호스트는 그 한 번을 기다림).
	// 실패도 기억해서 호스트마다 다시 하지 않는다. 단 재검증 시작(beginRecheck) 때 일시적 실패(시간초과·EOF 등)는
	// 한 번 더 접속해 본다. 점프 서버 인증 실패는 끝까지 기억한다.
	connMu       sync.Mutex
	client       *ssh.Client
	err          error
	closed       bool
	failNotified bool
	stopKA       chan struct{}
	fwdOnce      sync.Once
	dials        int32 // 점프 서버 접속 시도 횟수(테스트 확인용)
	attempts     int32 // 점프 경유를 시도한 호스트 수(작업 요약에 점프 줄을 찍을지)

	mu      sync.Mutex
	okHosts []string               // 점프 경유로 성공한 호스트(작업 요약용)
	failed  map[string]jumpFailRec // 직접·점프 모두 실패한 호스트의 마지막 실패(재검증이 점프를 건너뛸지 정하는 데 씀)
}

// jumpFailRec는 한 호스트의 가장 최근 접속에서 직접 접속도 점프 경유도 실패했다는 기록이다.
type jumpFailRec struct {
	direct, jump error
}

// markFail은 직접·점프가 모두 실패했음을 기록한다(호스트마다 마지막 한 건만).
func (j *jumpConfig) markFail(host string, direct, jump error) {
	j.mu.Lock()
	if j.failed == nil {
		j.failed = map[string]jumpFailRec{}
	}
	j.failed[host] = jumpFailRec{direct, jump}
	j.mu.Unlock()
}

// takeFail은 호스트의 지난 실패 기록을 꺼내고 지운다. 접속을 시작할 때마다 불러서, 기록은 항상 바로 앞 접속의 것만 남는다.
func (j *jumpConfig) takeFail(host string) (jumpFailRec, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	r, ok := j.failed[host]
	delete(j.failed, host)
	return r, ok
}

// jumpRetryAllowed는 재검증(2차)에서 점프를 다시 쓸지다. 1차에서 직접·점프가 모두 실패했으면 재검증은 직접만 하는 게 맞다
// (대기가 직접→점프→직접 으로 3번). 단 1차 직접 실패가 DNS 조회 실패였으면 일시적일 수 있어서 점프도 다시 쓴다.
func jumpRetryAllowed(firstDirect error) bool {
	var de *dnsLookupErr
	return errors.As(firstDirect, &de)
}

// parseJumpSpec은 -J 값 "[계정@]호스트[:포트]" 를 나눈다. 계정이 없으면 defUser(-u), 포트가 없으면 22.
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

// newJumpConfig는 나눈 -J 값으로 점프 설정을 만든다(접속은 처음 필요할 때 한다).
func newJumpConfig(user, host, port string, auth []ssh.AuthMethod, timeout time.Duration, limit int) *jumpConfig {
	if limit < 1 {
		limit = 1
	}
	name := host
	if port != "22" {
		name = net.JoinHostPort(host, port)
	}
	return &jumpConfig{
		user: user, host: host, port: port,
		addr: net.JoinHostPort(host, port), name: name,
		auth: auth, timeout: timeout, jc: limit, limit: limit,
		sem:    make(chan struct{}, limit),
		notify: func(s string) { emit(os.Stderr, colorize(colorYellow, s)+"\n") },
	}
}

// capTo는 점프 경유 동시 수를 min(-Jc, n) 으로 맞춘다(n = 실제 -c: -cf 또는 /user/ 자동 제한 450 반영).
// 점프 경유 세션도 -c 를 넘지 않게 하기 위해서다. 호스트 실행 전에 부른다(이미 잡힌 슬롯은 잡은 채널에 반납됨).
func (j *jumpConfig) capTo(n int) {
	if j == nil {
		return
	}
	l := j.jc
	if n >= 1 && n < l {
		l = n
	}
	j.semMu.Lock()
	if l != j.limit {
		j.limit = l
		j.sem = make(chan struct{}, l)
	}
	j.semMu.Unlock()
}

// slots는 지금의 점프 경유 슬롯 채널을 돌려준다.
func (j *jumpConfig) slots() chan struct{} {
	j.semMu.Lock()
	defer j.semMu.Unlock()
	return j.sem
}

// effLimit는 실제 점프 경유 동시 수다(작업 요약용).
func (j *jumpConfig) effLimit() int {
	j.semMu.Lock()
	defer j.semMu.Unlock()
	return j.limit
}

// used는 점프 경유를 한 호스트라도 시도했는지다(작업 요약에 점프 줄을 찍을지).
func (j *jumpConfig) used() bool {
	return j != nil && atomic.LoadInt32(&j.attempts) > 0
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
	d := net.Dialer{Timeout: j.timeout}
	conn, err := d.Dial("tcp", j.addr)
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
			j.client = ssh.NewClient(c, chans, reqs)
			j.stopKA = make(chan struct{})
			go j.keepAlive(j.client, j.stopKA)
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

// keepAlive는 점프 연결이 쓰이는 동안 30초마다 keepalive 요청을 보낸다(close 에서 멈춤).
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

// close는 실행이 끝날 때 keepalive 를 멈추고 점프 연결을 닫는다(nil 이어도 됨).
func (j *jumpConfig) close() {
	if j == nil {
		return
	}
	j.connMu.Lock()
	defer j.connMu.Unlock()
	if j.closed {
		return
	}
	j.closed = true
	if j.client == nil {
		j.err = errors.New("점프 연결 종료됨") // 아직 접속 안 했으면 이후 접속하지 않게
	}
	if j.stopKA != nil {
		close(j.stopKA)
	}
	if j.client != nil {
		j.client.Close()
	}
}

// dialVia는 점프 서버에서 target(호스트:포트)으로 TCP 채널을 연다. 이름 해석은 점프 서버가 한다.
// 채널 열기도 -t 안에 끝나야 한다. 포워딩 거부(administratively prohibited)면 안내를 한 번만 찍는다.
func (j *jumpConfig) dialVia(ctx context.Context, target string, timeout time.Duration) (net.Conn, error) {
	client, err := j.connect()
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

func (j *jumpConfig) recordOK(host string) {
	j.mu.Lock()
	j.okHosts = append(j.okHosts, host)
	j.mu.Unlock()
}

// okHostsInOrder는 점프 경유로 성공한 호스트를 호스트 파일 순서로 돌려준다.
func (j *jumpConfig) okHostsInOrder(hosts []string) []string {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	ok := map[string]bool{}
	for _, h := range j.okHosts {
		ok[h] = true
	}
	j.mu.Unlock()
	var out []string
	for _, h := range hosts {
		if ok[h] {
			out = append(out, h)
		}
	}
	return out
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
// 이 경우는 대상 호스트 탓이 아니라서 재검증에서 점프를 다시 쓴다(markViaFailed 안 함).
type jumpConnErr struct{ err error }

func (e *jumpConnErr) Error() string { return "점프 서버 접속 실패: " + e.err.Error() }
func (e *jumpConnErr) Unwrap() error { return e.err }

// jumpFailErr는 직접 접속도 점프 경유도 실패한 경우다. 접속불가/Refused 분류는 직접 접속 오류(Unwrap)로 한다.
type jumpFailErr struct {
	direct, jump error
	via          string
}

func (e *jumpFailErr) Error() string {
	return fmt.Sprintf("%v (점프 서버 %s 경유도 실패: %v)", e.direct, e.via, e.jump)
}
func (e *jumpFailErr) Unwrap() error { return e.direct }

// directErr는 직접 접속 단계의 오류만 돌려준다(Refused 분류용).
func directErr(err error) error {
	var jf *jumpFailErr
	if errors.As(err, &jf) {
		return jf.direct
	}
	return err
}

// hostConnectErr는 본 명령·-sv·-lu 의 접속 실패 문구다: DNS 실패는 그대로, 나머지는 "SSH 접속 실패: ...".
func hostConnectErr(err error) error {
	var de *dnsLookupErr
	if errors.As(err, &de) {
		return err
	}
	return connectFailErr(err)
}

// isConnLevelErr는 점프로 다시 시도할 접속 단계 실패인지 본다: DNS 실패, TCP 연결 실패(시간초과·거부·경로 없음),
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
	beforeJump   func()        // 점프 경유 직전에 부름(직접 접속 동시 실행 슬롯 반납, -i 안내)
	retry        bool          // 재검증(2차) 접속: 1차에서 직접·점프가 모두 실패한 호스트는 직접만 시도(1차 직접 실패가 DNS 였으면 점프도)
}

// connectTarget은 대상 호스트에 접속하는 공용 함수다. 직접 접속을 지금과 똑같이(DNS 선행 조회 → TCP → 핸드셰이크·인증,
// -t 는 로그인까지만) 시도하고, -J 가 있고 접속 단계에서 실패했으면 점프 서버 경유로 한 번 더 접속한다.
// 돌려주는 bool 은 점프 경유 여부. 점프 경유 세션 슬롯(-Jc)은 돌려준 client 가 닫힐 때 반납된다.
func connectTarget(host, port string, cfg *ssh.ClientConfig, timeout time.Duration, o dialOpts) (*ssh.Client, bool, error) {
	ctx := context.Background()
	if o.ctl != nil {
		ctx = o.ctl.ctx
	}
	canceled := func() bool { return ctx.Err() != nil || (o.ctl != nil && o.ctl.wasCanceled()) }
	target := targetAddr(host, port)

	j := activeJump
	var prev jumpFailRec // 바로 앞 접속(1차)에서 직접·점프가 모두 실패했다는 기록
	var hadPrev bool
	if j != nil {
		prev, hadPrev = j.takeFail(host)
	}

	var derr error
	if o.dnsSem != nil {
		if err := lookupHostWithRetry(ctx, o.dnsSem, host); err != nil {
			derr = &dnsLookupErr{err}
		}
	}
	// ★ -J 일 때만: 직접 접속이 키 교환(서버 호스트 키 받기)까지 갔는지 기록한다. 거기까지 갔으면 직접 닿는 서버라서
	// 그 뒤의 실패(인증 실패 지연으로 인한 핸드셰이크 시간초과 등)는 점프로 다시 시도하지 않는다.
	var kexReached int32
	dcfg := cfg
	if j != nil && cfg.HostKeyCallback != nil {
		c2 := *cfg
		orig := cfg.HostKeyCallback
		c2.HostKeyCallback = func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			atomic.StoreInt32(&kexReached, 1)
			return orig(hostname, remote, key)
		}
		dcfg = &c2
	}
	if derr == nil {
		client, err := dialDirect(ctx, target, dcfg, timeout, o)
		if err == nil {
			return client, false, nil
		}
		derr = err
	}
	if j == nil || canceled() || !isConnLevelErr(derr) || atomic.LoadInt32(&kexReached) == 1 {
		return nil, false, derr
	}
	// ★ 재검증: 1차에서 직접·점프가 모두 실패한 호스트는 직접만 다시 본다(대기 3번: 직접→점프→직접). 1차 직접 실패가
	// DNS 조회 실패였으면 일시적일 수 있어서 점프도 다시 쓴다. 돌려주는 오류는 1차와 같은 형식(점프 사유는 1차 것).
	if o.retry && hadPrev && !jumpRetryAllowed(prev.direct) {
		return nil, false, &jumpFailErr{derr, prev.jump, j.name}
	}
	atomic.AddInt32(&j.attempts, 1)

	// ★ 점프 경유: 직접 접속용 슬롯을 먼저 반납하고(-c 슬롯을 잡은 채 점프 슬롯을 기다리지 않음) 점프 슬롯을 잡는다.
	// 점프 슬롯 수는 min(-Jc, 실제 -c) 라서(capTo) 점프 경유 세션도 -c 를 넘지 않는다. 슬롯은 잡은 채널에 반납한다.
	if o.beforeJump != nil {
		o.beforeJump()
	}
	sem := j.slots()
	select {
	case sem <- struct{}{}:
	case <-ctx.Done():
		return nil, false, derr
	}
	var relOnce sync.Once
	release := func() { relOnce.Do(func() { <-sem }) }

	conn, err := j.dialVia(ctx, target, timeout)
	if err != nil {
		release()
		// 점프 서버 자체에 접속하지 못한 경우는 기록하지 않는다: 재검증 때 점프 서버에 다시 접속해 볼 수 있어야 한다(beginRecheck).
		var jce *jumpConnErr
		if !errors.As(err, &jce) {
			j.markFail(host, derr, err)
		}
		return nil, false, &jumpFailErr{derr, err, j.name}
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
	c, chans, reqs, herr := ssh.NewClientConn(conn, target, cfg)
	if timer != nil && !timer.Stop() && atomic.LoadInt32(&fired) == 1 {
		if herr == nil {
			c.Close()
		}
		herr = fmt.Errorf("점프 경유 로그인 시간 초과(%v)", timeout)
	}
	if herr != nil {
		conn.Close()
		release()
		j.markFail(host, derr, herr)
		return nil, false, &jumpFailErr{derr, herr, j.name}
	}
	client := ssh.NewClient(c, chans, reqs)
	go func() {
		client.Wait() // 이 호스트 세션이 끝나(client.Close) 연결이 닫히면 -Jc 슬롯 반납
		release()
	}()
	return client, true, nil
}

// dialDirect는 예전과 같은 직접 접속이다: TCP 연결 후 SSH 핸드셰이크, -t 는 로그인 완료까지만.
func dialDirect(ctx context.Context, target string, cfg *ssh.ClientConfig, timeout time.Duration, o dialOpts) (*ssh.Client, error) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", target)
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
