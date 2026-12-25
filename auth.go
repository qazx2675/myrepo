package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	dnsLookupConcurrency = 50
	retryConnectTimeout  = 8 * time.Second
)

var sshCiphers = []string{
	"aes128-gcm@openssh.com", "aes256-gcm@openssh.com", "chacha20-poly1305@openssh.com",
	"aes128-ctr", "aes192-ctr", "aes256-ctr",
	"aes128-cbc", "3des-cbc", "arcfour256", "arcfour128", "arcfour",
}

var sshKeyExchanges = []string{
	"curve25519-sha256", "curve25519-sha256@libssh.org",
	"ecdh-sha2-nistp256", "ecdh-sha2-nistp384", "ecdh-sha2-nistp521",
	"diffie-hellman-group14-sha256", "diffie-hellman-group14-sha1",
	"diffie-hellman-group16-sha512", "diffie-hellman-group-exchange-sha256",
	"diffie-hellman-group-exchange-sha1", "diffie-hellman-group1-sha1",
}

func newSSHClientConfig(user string, auth []ssh.AuthMethod, timeout time.Duration) *ssh.ClientConfig {
	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            auth,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         timeout,
	}
	cfg.Ciphers = sshCiphers
	cfg.KeyExchanges = sshKeyExchanges
	return cfg
}

// loadKeySigners는 -i 지정 키 또는 ~/.ssh/id_ed25519 -> id_ecdsa -> id_rsa 를 읽는다.
// 명시적 -i 경로가 열리지 않거나 파싱에 실패하면 에러를 돌려준다.
func loadKeySigners(keyPath string) ([]ssh.Signer, error) {
	home, _ := os.UserHomeDir()
	var paths []string
	explicit := keyPath != ""
	if explicit {
		if strings.HasPrefix(keyPath, "~/") {
			paths = []string{filepath.Join(home, keyPath[2:])}
		} else {
			paths = []string{keyPath}
		}
	} else if home != "" {
		paths = []string{
			filepath.Join(home, ".ssh", "id_ed25519"),
			filepath.Join(home, ".ssh", "id_ecdsa"),
			filepath.Join(home, ".ssh", "id_rsa"),
		}
	}

	var signers []ssh.Signer
	for _, p := range paths {
		key, err := os.ReadFile(p)
		if err != nil {
			if explicit {
				return nil, fmt.Errorf("SSH 키 파일을 읽을 수 없습니다 (%s): %w", p, err)
			}
			continue
		}
		signer, err := ssh.ParsePrivateKey(key)
		if err != nil {
			if explicit {
				return nil, fmt.Errorf("SSH 키를 해석할 수 없습니다 (%s): %w", p, err)
			}
			continue
		}
		signers = append(signers, signer)
	}
	return signers, nil
}

// getAuthMethods는 gossh와 동일한 키 최우선 정책을 적용한다:
// 1) SSH 개인키 인증을 항상 먼저 시도하고,
// 2) password가 지정된 경우에만 Password + KeyboardInteractive 폴백을 추가한다.
// 키가 하나도 없더라도 password가 있으면 정상 동작한다.
func getAuthMethods(keyPath string, password string) ([]ssh.AuthMethod, error) {
	signers, err := loadKeySigners(keyPath)
	if err != nil {
		return nil, err
	}

	var methods []ssh.AuthMethod
	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
	}
	if password != "" {
		methods = append(methods, passwordAuthMethods(password)...)
	}
	if len(methods) == 0 {
		return nil, fmt.Errorf("사용 가능한 SSH 키를 찾을 수 없고 -p 비밀번호도 지정되지 않았습니다 (~/.ssh/ 확인 또는 -p/-askpass 사용)")
	}
	return methods, nil
}

// getPasswordOnlyAuthMethods는 키 인증이 이미 실패한 호스트들을 비밀번호로 재시도할 때 사용한다.
func getPasswordOnlyAuthMethods(password string) []ssh.AuthMethod {
	return passwordAuthMethods(password)
}

func passwordAuthMethods(password string) []ssh.AuthMethod {
	return []ssh.AuthMethod{
		ssh.Password(password),
		ssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range questions {
				answers[i] = password
			}
			return answers, nil
		}),
	}
}

// getAuthMethodsAllowEmpty는 -p 미지정 상태에서도 호스트 목록에 대해 키 인증을 먼저 시도하고,
// 키 파일이 전혀 없는 환경에서도 실행 자체가 막히지 않게(대화형 비밀번호 구제 가능하도록) 인증 목록을 구성한다.
// -script 모드거나 비대화형일 때 키도 없고 -p도 없으면 호출 측에서 오류 처리할 수 있도록 keyCount도 반환한다.
func getAuthMethodsWithCount(keyPath string, password string) (methods []ssh.AuthMethod, hasKeys bool, err error) {
	signers, err := loadKeySigners(keyPath)
	if err != nil {
		return nil, false, err
	}
	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
		hasKeys = true
	}
	if password != "" {
		methods = append(methods, passwordAuthMethods(password)...)
	}
	return methods, hasKeys, nil
}

func resolveHostTarget(host, defaultPort string) string {
	if net.ParseIP(host) != nil || !strings.Contains(host, ":") {
		return net.JoinHostPort(host, defaultPort)
	}
	return host
}

func lookupHostWithRetry(ctx context.Context, dnsSem chan struct{}, host string) error {
	if net.ParseIP(host) != nil {
		return nil
	}
	hostOnly := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostOnly = h
	}
	if net.ParseIP(hostOnly) != nil {
		return nil
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		select {
		case dnsSem <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		lctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, lastErr = net.DefaultResolver.LookupHost(lctx, hostOnly)
		cancel()
		<-dnsSem
		if lastErr == nil {
			return nil
		}
		if attempt < 2 {
			select {
			case <-time.After(250 * time.Millisecond):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return lastErr
}

func isRefusedError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") || strings.Contains(msg, "actively refused")
}

func isAuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unable to authenticate") ||
		strings.Contains(msg, "no supported methods remain") ||
		strings.Contains(msg, "permission denied")
}

// sshHandshake는 이미 이어진 conn 위에서 SSH 로그인을 하며, timeout 은 로그인 완료까지만 적용한다.
// 점프 서버 경유 채널은 SetDeadline 을 지원하지 않아서 시간이 지나면 conn 을 닫는 타이머를 쓴다.
func sshHandshake(conn net.Conn, target string, config *ssh.ClientConfig, timeout time.Duration) (*ssh.Client, error) {
	timer := time.AfterFunc(timeout, func() { conn.Close() })
	c, chans, reqs, err := ssh.NewClientConn(conn, target, config)
	if !timer.Stop() {
		err = fmt.Errorf("로그인 시간 초과(%v): i/o timeout", timeout)
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return ssh.NewClient(c, chans, reqs), nil
}

// dialSSH는 DNS 선행 조회, TCP 연결, 로그인 타임아웃(성공 후 즉시 해제), Ctrl+C 취소를 통합 처리한다.
// jump 가 있으면(-J) 직접 접속하지 않고 바로 점프 서버를 거친다.
func dialSSH(ctl *hostCtl, dnsSem chan struct{}, host, port, user string, auth []ssh.AuthMethod, timeout time.Duration, jump *jumpConfig) (*ssh.Client, error) {
	target := resolveHostTarget(host, port)

	if jump != nil {
		conn, err := jump.dialVia(ctl.ctx, target, timeout)
		if err != nil {
			return nil, err
		}
		ctl.setConn(conn)
		client, err := sshHandshake(conn, target, newSSHClientConfig(user, auth, timeout), timeout)
		if err != nil {
			return nil, jump.viaErr(err)
		}
		return client, nil
	}

	if len(auth) == 0 {
		return nil, errors.New("ssh: unable to authenticate, attempted methods [none], no supported methods remain")
	}
	if err := lookupHostWithRetry(ctl.ctx, dnsSem, host); err != nil {
		return nil, fmt.Errorf("DNS 조회 실패: %w", err)
	}

	config := newSSHClientConfig(user, auth, timeout)
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctl.ctx, "tcp", target)
	if err != nil {
		return nil, err
	}
	ctl.setConn(conn)
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c, chans, reqs, herr := ssh.NewClientConn(conn, target, config)
	if herr != nil {
		conn.Close()
		return nil, herr
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}
