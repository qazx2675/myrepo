package main

// -J 점프 서버 경유 전송 (gossh -J 와 같은 TCP 포워딩 방식).
// -J 를 주면 직접 접속을 해 보지 않고 모든 대상에 바로 점프 서버를 거쳐 접속한다.
// 점프 서버에는 SSH 로 한 번만 접속해 두고, 대상마다 그 연결 위에 direct-tcpip 채널을 열어 평소와 같은 SSH 접속을 한다.
// 파일은 점프 서버 디스크에 남지 않고 지나가기만 하며, 점프 서버에 설치할 것도 없다. 대상 이름은 점프 서버가 해석한다.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	jumpUser              = "root" // 점프 서버는 이 계정·포트만 쓴다(-u/-P 와 상관없음, gossh 와 같음)
	jumpPort              = "22"
	jumpConcurrencyCap    = 50 // 경유 전송의 동시 수 자동 상한(-cf 로 해제)
	jumpKeepAliveInterval = 30 * time.Second
	jumpNoForwardMsg      = "[점프] 점프 서버가 TCP 포워딩을 허용하지 않습니다 (AllowTcpForwarding)"
)

func jumpConnectFailMsg(err error) string {
	return fmt.Sprintf("[점프] 점프 서버 접속 실패: %v", err)
}

// parseJumpHost는 -J 값에서 점프 호스트를 뽑는다. 호스트만 적으면 되고 같은 뜻인 root@호스트, 호스트:22 도 받는다.
// 다른 계정·포트는 조용히 무시하지 않고 오류로 돌려준다.
func parseJumpHost(spec string) (string, error) {
	host := strings.TrimSpace(spec)
	if i := strings.LastIndex(host, "@"); i >= 0 {
		if user := host[:i]; user != jumpUser {
			return "", fmt.Errorf("점프 서버 계정은 %s 만 쓸 수 있습니다: %q", jumpUser, user)
		}
		host = host[i+1:]
	}
	if net.ParseIP(host) == nil { // 괄호 없는 IPv6 주소는 그대로 주소로 본다
		if h, port, err := net.SplitHostPort(host); err == nil {
			if port != jumpPort {
				return "", fmt.Errorf("점프 서버 포트는 %s 만 쓸 수 있습니다: %q", jumpPort, port)
			}
			host = h
		}
	}
	if host == "" {
		return "", errors.New("호스트가 비어 있습니다")
	}
	if strings.HasPrefix(host, "-") || (net.ParseIP(host) == nil && strings.ContainsAny(host, " \t,:/[]")) {
		return "", fmt.Errorf("호스트에 쓸 수 없는 글자가 있습니다: %q", host)
	}
	return host, nil
}

// jumpConfig는 -J 점프 서버 설정과 모든 대상이 함께 쓰는 연결이다.
type jumpConfig struct {
	name    string // 안내에 쓰는 이름
	addr    string // 접속 주소(호스트:포트)
	auth    []ssh.AuthMethod
	timeout time.Duration
	notify  func(string) // [점프] 안내 한 줄 출력(시험에서 바꿈)

	// 접속은 처음 필요할 때 한 번만 하고(동시에 온 대상은 그 한 번을 기다림) 실패도 기억한다.
	// 쓰던 연결이 끊기면 다음 대상이 다시 접속한다.
	mu        sync.Mutex
	client    *ssh.Client
	err       error
	failOnce  sync.Once
	noFwdOnce sync.Once
	dials     int32 // 점프 서버 접속 횟수(시험 확인용)
}

func newJumpConfig(host, port string, auth []ssh.AuthMethod, timeout time.Duration) *jumpConfig {
	return &jumpConfig{
		name: host, addr: net.JoinHostPort(host, port), auth: auth, timeout: timeout,
		notify: func(s string) { emit(os.Stderr, colorize(colorYellow, s)+"\n") },
	}
}

// jumpConnErr는 점프 서버 접속 자체가 실패한 경우다. 대상 탓이 아니므로 Refused·인증 실패로 분류하지 않는다.
type jumpConnErr struct{ err error }

func (e *jumpConnErr) Error() string { return "점프 서버 접속 실패: " + e.err.Error() }
func (e *jumpConnErr) Unwrap() error { return e.err }

func isJumpConnErr(err error) bool {
	var e *jumpConnErr
	return errors.As(err, &e)
}

func (j *jumpConfig) connect() (*ssh.Client, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.client != nil || j.err != nil {
		return j.client, j.err
	}
	client, err := j.dial()
	if err != nil {
		j.err = err
		j.failOnce.Do(func() { j.notify(jumpConnectFailMsg(err)) })
		return nil, err
	}
	j.client = client
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(jumpKeepAliveInterval)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
					return
				}
			case <-stop:
				return
			}
		}
	}()
	go func() {
		client.Wait()
		close(stop)
		j.mu.Lock()
		if j.client == client {
			j.client = nil
		}
		j.mu.Unlock()
	}()
	return client, nil
}

func (j *jumpConfig) dial() (*ssh.Client, error) {
	atomic.AddInt32(&j.dials, 1)
	if err := lookupHostWithRetry(context.Background(), make(chan struct{}, 1), j.name); err != nil {
		return nil, fmt.Errorf("DNS 조회 실패: %w", err)
	}
	conn, err := net.DialTimeout("tcp", j.addr, j.timeout)
	if err != nil {
		return nil, err
	}
	return sshHandshake(conn, j.addr, newSSHClientConfig(jumpUser, j.auth, j.timeout), j.timeout)
}

// beginRecheck는 재검증 전에 부른다. 점프 서버 접속이 일시적 이유(시간초과·끊김 등)로 실패해 있었으면
// 한 번 더 접속해 보게 기억을 지운다. 점프 서버 인증 실패는 다시 해도 같으므로 그대로 둔다.
func (j *jumpConfig) beginRecheck() {
	if j == nil {
		return
	}
	j.mu.Lock()
	if j.err != nil && !isAuthError(j.err) {
		j.err = nil
	}
	j.mu.Unlock()
}

func (j *jumpConfig) close() {
	if j == nil {
		return
	}
	j.mu.Lock()
	client := j.client
	j.mu.Unlock()
	if client != nil {
		client.Close()
	}
}

// dialVia는 점프 서버에서 target(호스트:포트)으로 TCP 채널을 연다. 채널 열기도 timeout 안에 끝나야 한다.
func (j *jumpConfig) dialVia(ctx context.Context, target string, timeout time.Duration) (net.Conn, error) {
	var client *ssh.Client
	var err error
	ready := make(chan struct{})
	go func() { // 점프 서버 접속을 기다리는 동안에도 Ctrl+C 취소가 바로 되게 따로 돌린다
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
			j.noFwdOnce.Do(func() { j.notify(jumpNoForwardMsg) })
		}
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			err = fmt.Errorf("%s 연결 시간 초과", target)
		}
		return nil, j.viaErr(err)
	}
	return conn, nil
}

func (j *jumpConfig) viaErr(err error) error {
	return fmt.Errorf("점프 서버 %s 경유 실패: %w", j.name, err)
}
