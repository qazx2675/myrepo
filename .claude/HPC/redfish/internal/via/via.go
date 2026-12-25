// Package via 는 BMC 접속을 SSH 경유 서버(-J)로 보내는 통로입니다.
//
// -J 를 주지 않으면 Dialer 는 net.Dialer 를 그대로 쓰므로 예전과 똑같이 직접 접속합니다.
// -J 를 주면 경유 서버에 SSH 로 한 번 접속해 두고, BMC 마다 그 연결 위에 통로(direct-tcpip)를 열어 HTTPS 를 흘립니다.
// TLS 는 이 프로그램과 BMC 사이에서 맺어지므로 경유 서버에는 아무것도 설치하지 않고, 비밀번호·명령·파일을 보내지 않습니다.
// 계정·포트·키는 gossh 의 -J 와 같습니다: root, 22, ~/.ssh/id_ed25519 → id_ecdsa → id_rsa (비밀번호 없는 키).
//
// 이름은 이쪽의 hosts 파일로 찾아 IP 로 접속합니다 (gossh -J 는 경유 서버가 이름을 찾는 것과 다름).
package via

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Env 는 고른 경유 서버를 래퍼·이어서 실행하는 툴에 넘기는 환경변수입니다 (사용자가 직접 적는 값이 아님).
const Env = "BIOS_JUMP"

const (
	user        = "root"
	defaultPort = "22"
	loginLimit  = 15 * time.Second // 경유 서버 접속·로그인 제한
	keepAlive   = 30 * time.Second
	failHold    = 5 * time.Second
)

// DialFunc 는 http.Transport.DialContext 와 같은 모양입니다.
type DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error)

// ParseHost 는 -J 값에서 호스트를 뽑습니다. root@호스트, 호스트:22 는 받고 다른 계정·포트는 오류입니다 (gossh -J 와 같은 규칙).
func ParseHost(spec string) (string, error) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", errors.New("-J 에는 경유 서버 이름이 필요합니다")
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		if s[:i] != user {
			return "", fmt.Errorf("경유 서버 계정은 %s 만 쓸 수 있습니다: %q", user, s[:i])
		}
		s = s[i+1:]
	}
	if strings.Count(s, ":") == 1 {
		h, p, _ := strings.Cut(s, ":")
		if p != defaultPort {
			return "", fmt.Errorf("경유 서버 포트는 %s 만 쓸 수 있습니다: %q", defaultPort, p)
		}
		s = h
	}
	if s == "" || strings.HasPrefix(s, "-") || strings.ContainsAny(s, " \t\r\n@[]/,'\"") {
		return "", fmt.Errorf("경유 서버 이름이 올바르지 않습니다: %q", spec)
	}
	return s, nil
}

// TakeArg 는 인자에서 -J 를 떼어 냅니다 (-J 값, --J 값, -J=값). 없으면 host 는 "" 입니다.
func TakeArg(args []string) (rest []string, host string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-J" || a == "--J":
			if i+1 >= len(args) {
				return nil, "", errors.New("-J 에는 경유 서버 이름이 필요합니다")
			}
			i++
			host, err = ParseHost(args[i])
		case strings.HasPrefix(a, "-J=") || strings.HasPrefix(a, "--J="):
			_, v, _ := strings.Cut(a, "=")
			host, err = ParseHost(v)
		default:
			rest = append(rest, a)
		}
		if err != nil {
			return nil, "", err
		}
	}
	return rest, host, nil
}

// tunnel 은 경유 서버 하나로 가는 공유 연결입니다.
type tunnel struct {
	name, addr string
	home       string // ~/.ssh 를 찾을 홈 (시험에서 바꿈)

	mu     sync.Mutex
	client *ssh.Client
	denied bool  // 경유 서버가 통로를 막은 적이 있음
	fatal  error // 다시 해도 같은 실패 (키 없음, 로그인 거부, 호스트 키 다름)
	last   error // 방금 난 접속 실패. failHold 동안은 다시 접속하지 않고 돌려준다 (BMC 마다 loginLimit 씩 기다리지 않게)
	lastAt time.Time
}

var (
	curMu sync.Mutex
	cur   *tunnel
)

// Set 은 경유 서버를 정합니다 ("" 이면 직접 접속). 접속은 Check 나 첫 통신 때 합니다.
func Set(host string) {
	curMu.Lock()
	defer curMu.Unlock()
	cur = nil
	if host != "" {
		home, _ := os.UserHomeDir()
		cur = &tunnel{name: host, addr: net.JoinHostPort(host, defaultPort), home: home}
	}
}

func current() *tunnel {
	curMu.Lock()
	defer curMu.Unlock()
	return cur
}

// Name 은 지금 정해진 경유 서버입니다 (직접 접속이면 "").
func Name() string {
	if t := current(); t != nil {
		return t.name
	}
	return ""
}

// Check 는 경유 서버에 미리 접속해 봅니다. 경유 서버가 안 되는데 모든 BMC 가 접속 불가로 보이는 것을 막습니다.
func Check() error {
	t := current()
	if t == nil {
		return nil
	}
	_, err := t.connect()
	return err
}

// Notice 는 실행이 끝난 뒤 한 번 보여 줄 안내입니다: 경유 서버가 통로를 막았으면 그 까닭 (아니면 "").
func Notice() string {
	t := current()
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.denied {
		return ""
	}
	return "주의: 경유 서버 " + t.name + " 가 SSH 통로(TCP 전달)를 막아 접속하지 못한 BMC 가 있습니다. " +
		"그 서버의 sshd_config 에서 AllowTcpForwarding, PermitOpen 을 확인하십시오"
}

// Dialer 는 d 대로 직접 접속하거나, 경유 서버가 정해져 있으면 그 서버를 거치는 DialContext 입니다.
func Dialer(d *net.Dialer) DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		t := current()
		if t == nil {
			return d.DialContext(ctx, network, addr)
		}
		if d.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, d.Timeout)
			defer cancel()
		}
		return t.dial(ctx, addr)
	}
}

// Dial 은 net.DialTimeout("tcp", ...) 자리에 씁니다.
func Dial(addr string, timeout time.Duration) (net.Conn, error) {
	return Dialer(&net.Dialer{Timeout: timeout})(context.Background(), "tcp", addr)
}

// JumpError 는 BMC 가 아니라 경유 서버 쪽 실패입니다.
type JumpError struct {
	Host string
	Err  error
}

func (e *JumpError) Error() string { return "경유 서버 " + e.Host + ": " + e.Err.Error() }
func (e *JumpError) Unwrap() error { return e.Err }

func (t *tunnel) fail(err error) error { return &JumpError{t.name, err} }

// dial 은 경유 서버에서 addr 로 통로를 엽니다. 끊긴 연결이었으면 한 번 다시 접속합니다.
// BMC 쪽 실패는 직접 접속했을 때와 같은 종류의 오류(거부·경로 없음·시간 초과)로 돌려줍니다.
func (t *tunnel) dial(ctx context.Context, addr string) (net.Conn, error) {
	for try := 0; ; try++ {
		c, err := t.connect()
		if err != nil {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: err}
		}
		conn, err := c.DialContext(ctx, "tcp", addr)
		if err == nil {
			return conn, nil
		}
		var oe *ssh.OpenChannelError
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case errors.As(err, &oe):
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: t.channelErr(oe)}
		case try > 0:
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: t.fail(fmt.Errorf("연결이 끊겼습니다 (%v)", err))}
		}
		t.drop(c)
	}
}

// channelErr 는 경유 서버의 sshd 가 알려 준 사유를 직접 접속 때의 오류로 바꿉니다.
func (t *tunnel) channelErr(oe *ssh.OpenChannelError) error {
	if oe.Reason == ssh.Prohibited {
		t.mu.Lock()
		t.denied = true
		t.mu.Unlock()
		return t.fail(errors.New("SSH 통로(TCP 전달)를 허용하지 않습니다 (sshd_config 의 AllowTcpForwarding, PermitOpen)"))
	}
	m := strings.ToLower(oe.Message)
	for _, x := range []struct {
		text string
		err  error
	}{
		{"refused", syscall.ECONNREFUSED},
		{"no route", syscall.EHOSTUNREACH},
		{"network is unreachable", syscall.ENETUNREACH},
		{"timed out", syscall.ETIMEDOUT},
	} {
		if strings.Contains(m, x.text) {
			return os.NewSyscallError("connect", x.err)
		}
	}
	return t.fail(fmt.Errorf("BMC 로 이어 주지 못했습니다 (%s)", oe.Message))
}

func (t *tunnel) drop(c *ssh.Client) {
	t.mu.Lock()
	if t.client == c {
		t.client = nil
	}
	t.mu.Unlock()
	c.Close()
}

// connect 는 공유 연결을 돌려줍니다. 동시에 부르면 첫 접속 하나를 함께 기다립니다.
func (t *tunnel) connect() (*ssh.Client, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fatal != nil {
		return nil, t.fatal
	}
	if t.client != nil {
		return t.client, nil
	}
	if t.last != nil && time.Since(t.lastAt) < failHold {
		return nil, t.last
	}
	soft := func(err error) (*ssh.Client, error) {
		t.last, t.lastAt = t.fail(err), time.Now()
		return nil, t.last
	}
	keys, err := t.keys()
	if err != nil {
		t.fatal = t.fail(err)
		return nil, t.fatal
	}
	verify, algos, err := t.hostKeys()
	if err != nil {
		t.fatal = t.fail(err)
		return nil, t.fatal
	}
	conn, err := net.DialTimeout("tcp", t.addr, loginLimit)
	if err != nil {
		return soft(fmt.Errorf("SSH 접속 실패: %w", err))
	}
	_ = conn.SetDeadline(time.Now().Add(loginLimit))
	sc, chans, reqs, err := ssh.NewClientConn(conn, t.addr, &ssh.ClientConfig{
		User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(keys...)}, HostKeyCallback: verify, HostKeyAlgorithms: algos, Timeout: loginLimit,
	})
	if err != nil {
		conn.Close()
		var ke *knownhosts.KeyError
		switch {
		case errors.As(err, &ke):
			t.fatal = t.fail(errors.New("호스트 키가 ~/.ssh/known_hosts 에 적힌 것과 다릅니다. 서버를 다시 설치한 것이면 ssh-keygen -R " + t.name + " 로 옛 키를 지운 뒤 ssh 로 한 번 접속하십시오"))
			return nil, t.fatal
		case strings.Contains(err.Error(), "unable to authenticate"):
			t.fatal = t.fail(errors.New("SSH 로그인 거부 (root 의 SSH 키가 등록되어 있는지 확인하십시오)"))
			return nil, t.fatal
		}
		return soft(fmt.Errorf("SSH 로그인 실패: %w", err))
	}
	_ = conn.SetDeadline(time.Time{})
	c := ssh.NewClient(sc, chans, reqs)
	t.client, t.last = c, nil
	go t.watch(c)
	return c, nil
}

// watch 는 30초마다 살아 있는지 묻고, 답이 없으면 끊어 다음 접속이 새로 연결하게 합니다.
func (t *tunnel) watch(c *ssh.Client) {
	gone := make(chan struct{})
	go func() { _ = c.Wait(); close(gone) }()
	tick := time.NewTicker(keepAlive)
	defer tick.Stop()
	for {
		select {
		case <-gone:
			t.drop(c)
			return
		case <-tick.C:
			ok := make(chan error, 1)
			go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); ok <- err }()
			select {
			case err := <-ok:
				if err == nil {
					continue
				}
			case <-time.After(loginLimit):
			}
			t.drop(c)
			return
		}
	}
}

func (t *tunnel) keys() ([]ssh.Signer, error) {
	var out []ssh.Signer
	var locked []string
	for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		p := filepath.Join(t.home, ".ssh", n)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		s, err := ssh.ParsePrivateKey(b)
		if err != nil {
			locked = append(locked, p)
			continue
		}
		out = append(out, s)
	}
	if len(out) > 0 {
		return out, nil
	}
	if len(locked) > 0 {
		return nil, errors.New("SSH 키를 읽을 수 없습니다 (비밀번호가 걸린 키는 쓸 수 없음): " + strings.Join(locked, ", "))
	}
	return nil, errors.New("SSH 키가 없습니다 (" + filepath.Join(t.home, ".ssh") + " 의 id_ed25519, id_ecdsa, id_rsa)")
}

// hostKeys 는 경유 서버의 호스트 키 확인 방법입니다. known_hosts 에 있으면 그 키와 같아야 하고, 처음 보는 서버면 받아들입니다
// (gossh 처럼 묻지 않음). 적힌 키의 종류를 먼저 요청해, 종류만 다른 키를 "바뀐 키"로 잘못 보지 않게 합니다.
func (t *tunnel) hostKeys() (ssh.HostKeyCallback, []string, error) {
	var files []string
	for _, f := range []string{filepath.Join(t.home, ".ssh", "known_hosts"), "/etc/ssh/ssh_known_hosts"} {
		if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() {
			files = append(files, f)
		}
	}
	accept := func(string, net.Addr, ssh.PublicKey) error { return nil }
	if len(files) == 0 {
		return accept, nil, nil
	}
	known, err := knownhosts.New(files...)
	if err != nil {
		return nil, nil, fmt.Errorf("known_hosts 를 읽지 못했습니다: %w", err)
	}
	want := knownKeys(known, t.addr)
	if len(want) == 0 {
		return accept, nil, nil
	}
	var algos []string
	for _, k := range want {
		if k.Key.Type() == ssh.KeyAlgoRSA {
			algos = append(algos, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256)
		}
		algos = append(algos, k.Key.Type())
	}
	return known, algos, nil
}

type noAddr struct{}

func (noAddr) Network() string { return "tcp" }
func (noAddr) String() string  { return "0.0.0.0:22" }

type probeKey struct{}

func (probeKey) Type() string                        { return "probe" }
func (probeKey) Marshal() []byte                     { return []byte("probe") }
func (probeKey) Verify([]byte, *ssh.Signature) error { return errors.New("probe") }

func knownKeys(known ssh.HostKeyCallback, addr string) []knownhosts.KnownKey {
	var ke *knownhosts.KeyError
	if errors.As(known(addr, noAddr{}, probeKey{}), &ke) {
		return ke.Want
	}
	return nil
}
