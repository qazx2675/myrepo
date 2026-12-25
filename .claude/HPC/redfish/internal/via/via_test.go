package via

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// fakeJump 는 프로세스 안의 가짜 경유 서버입니다 (direct-tcpip 만 처리).
type fakeJump struct {
	ln     net.Listener
	host   ssh.Signer
	allow  ssh.PublicKey
	deny   atomic.Bool // AllowTcpForwarding no
	logins int32
	conns  chan *ssh.ServerConn
}

func newKey(t *testing.T) (ssh.Signer, []byte) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := ssh.NewSignerFromKey(priv)
	b, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	return s, pem.EncodeToMemory(b)
}

func startJump(t *testing.T) (*fakeJump, *tunnel) {
	t.Helper()
	home := t.TempDir()
	cs, cpem := newKey(t)
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_ed25519"), cpem, 0o600); err != nil {
		t.Fatal(err)
	}
	hs, _ := newKey(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	j := &fakeJump{ln: ln, host: hs, allow: cs.PublicKey(), conns: make(chan *ssh.ServerConn, 10)}
	t.Cleanup(func() { ln.Close() })
	go j.serve()
	return j, &tunnel{name: "jumphost", addr: ln.Addr().String(), home: home}
}

func (j *fakeJump) serve() {
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if c.User() != "root" || string(k.Marshal()) != string(j.allow.Marshal()) {
			return nil, errors.New("no")
		}
		return nil, nil
	}}
	cfg.AddHostKey(j.host)
	for {
		c, err := j.ln.Accept()
		if err != nil {
			return
		}
		go func() {
			sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
			if err != nil {
				return
			}
			atomic.AddInt32(&j.logins, 1)
			j.conns <- sc
			go ssh.DiscardRequests(reqs)
			for nc := range chans {
				if j.deny.Load() {
					nc.Reject(ssh.Prohibited, "open failed")
					continue
				}
				var d struct {
					Host  string
					Port  uint32
					OHost string
					OPort uint32
				}
				ssh.Unmarshal(nc.ExtraData(), &d)
				go func(nc ssh.NewChannel) {
					if d.Port == 1 { // 응답 없는 BMC
						time.Sleep(3 * time.Second)
					}
					b, err := net.Dial("tcp", net.JoinHostPort(d.Host, itoa(d.Port)))
					if err != nil {
						nc.Reject(ssh.ConnectionFailed, "Connection refused")
						return
					}
					ch, rq, err := nc.Accept()
					if err != nil {
						b.Close()
						return
					}
					go ssh.DiscardRequests(rq)
					go func() { io.Copy(ch, b); ch.Close() }()
					io.Copy(b, ch)
					b.Close()
				}(nc)
			}
		}()
	}
}

func itoa(n uint32) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func echo(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	return ln.Addr().String()
}

func ping(c net.Conn) error {
	defer c.Close()
	if _, err := c.Write([]byte("hello")); err != nil {
		return err
	}
	b := make([]byte, 5)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "hello" {
		return errors.New("echo 실패")
	}
	return nil
}

func TestTakeArg(t *testing.T) {
	for _, c := range []struct {
		in, rest []string
		host     string
		bad      bool
	}{
		{in: []string{"-plain", "-user", "u"}, rest: []string{"-plain", "-user", "u"}},
		{in: []string{"-J", "jumphost", "-plain"}, rest: []string{"-plain"}, host: "jumphost"},
		{in: []string{"a", "-J=root@jumphost:22", "b"}, rest: []string{"a", "b"}, host: "jumphost"},
		{in: []string{"-j", "50"}, rest: []string{"-j", "50"}}, // 동시 실행 수 -j 와 섞이지 않음
		{in: []string{"-J"}, bad: true},
		{in: []string{"-J", ""}, bad: true},
		{in: []string{"-J", "-plain"}, bad: true},
		{in: []string{"-J", "admin@jumphost"}, bad: true},
		{in: []string{"-J", "jumphost:2222"}, bad: true},
	} {
		rest, host, err := TakeArg(c.in)
		if (err != nil) != c.bad || !c.bad && (host != c.host || !reflect.DeepEqual(rest, c.rest)) {
			t.Errorf("TakeArg(%q) = %q %q %v", c.in, rest, host, err)
		}
	}
}

func TestDirectWhenNotSet(t *testing.T) {
	Set("")
	c, err := Dial(echo(t), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.(*net.TCPConn); !ok {
		t.Errorf("-J 가 없으면 직접 TCP 접속이어야 함: %T", c)
	}
	if err := ping(c); err != nil {
		t.Error(err)
	}
}

func TestTunnelSharesOneLogin(t *testing.T) {
	j, tn := startJump(t)
	addr := echo(t)
	errs := make(chan error, 100)
	for i := 0; i < 100; i++ {
		go func() {
			c, err := tn.dial(context.Background(), addr)
			if err == nil {
				err = ping(c)
			}
			errs <- err
		}()
	}
	for i := 0; i < 100; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if n := atomic.LoadInt32(&j.logins); n != 1 {
		t.Errorf("경유 서버 로그인 %d회, 1회여야 함", n)
	}
	// 끊기면 다음 접속이 다시 로그인한다
	(<-j.conns).Close()
	c, err := tn.dial(context.Background(), addr)
	if err != nil {
		t.Fatalf("끊긴 뒤 재접속: %v", err)
	}
	if err := ping(c); err != nil {
		t.Error(err)
	}
}

func TestErrorKinds(t *testing.T) {
	j, tn := startJump(t)
	_, err := tn.dial(context.Background(), "127.0.0.1:2")
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("BMC 거부가 직접 접속과 다른 오류: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err = tn.dial(ctx, "127.0.0.1:1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("응답 없는 BMC 는 시간 초과여야 함: %v", err)
	}
	j.deny.Store(true)
	if _, err = tn.dial(context.Background(), echo(t)); err == nil || !strings.Contains(err.Error(), "AllowTcpForwarding") {
		t.Errorf("전달을 막은 경유 서버 안내가 없음: %v", err)
	}
}

func TestLoginRefusedOnlyOnce(t *testing.T) {
	j, tn := startJump(t)
	other, _ := newKey(t)
	j.allow = other.PublicKey()
	for i := 0; i < 3; i++ {
		_, err := tn.dial(context.Background(), "127.0.0.1:2")
		var je *JumpError
		if !errors.As(err, &je) || !strings.Contains(err.Error(), "로그인 거부") {
			t.Fatalf("로그인 거부 안내가 없음: %v", err)
		}
	}
	if tn.fatal == nil {
		t.Error("거부를 기억하지 않아 BMC 마다 다시 로그인하게 됨")
	}
}

func TestNoKey(t *testing.T) {
	_, tn := startJump(t)
	os.Remove(filepath.Join(tn.home, ".ssh", "id_ed25519"))
	if _, err := tn.connect(); err == nil || !strings.Contains(err.Error(), "SSH 키가 없습니다") {
		t.Errorf("%v", err)
	}
}

func TestDownJumpFailsFast(t *testing.T) {
	j, tn := startJump(t)
	j.ln.Close()
	if _, err := tn.connect(); err == nil {
		t.Fatal("닫힌 경유 서버에 접속됨")
	}
	first := tn.lastAt
	tn.connect()
	if tn.lastAt != first {
		t.Error("실패 직후 다시 접속을 시도함")
	}
}

func TestKnownHosts(t *testing.T) {
	j, tn := startJump(t)
	kh := filepath.Join(tn.home, ".ssh", "known_hosts")
	write := func(k ssh.PublicKey, host string) {
		if err := os.WriteFile(kh, []byte(knownhosts.Line([]string{knownhosts.Normalize(host)}, k)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(j.host.PublicKey(), tn.addr)
	if _, err := tn.connect(); err != nil {
		t.Fatalf("같은 키인데 거부: %v", err)
	}
	other, _ := newKey(t)
	write(other.PublicKey(), "other:22")
	t2 := &tunnel{name: tn.name, addr: tn.addr, home: tn.home}
	if _, err := t2.connect(); err != nil {
		t.Fatalf("처음 보는 서버인데 거부: %v", err)
	}
	write(other.PublicKey(), tn.addr)
	t3 := &tunnel{name: tn.name, addr: tn.addr, home: tn.home}
	if _, err := t3.connect(); err == nil || !strings.Contains(err.Error(), "known_hosts") {
		t.Errorf("바뀐 호스트 키를 받아들임: %v", err)
	}
}
