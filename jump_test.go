package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestParseJumpHost(t *testing.T) {
	for in, want := range map[string]string{
		"jumphost": "jumphost", " jumphost ": "jumphost", "root@jumphost": "jumphost", "jumphost:22": "jumphost",
		"10.0.0.5": "10.0.0.5", "fd00::5": "fd00::5", "[fd00::5]:22": "fd00::5",
	} {
		if got, err := parseJumpHost(in); err != nil || got != want {
			t.Errorf("%q -> %q, %v (기대 %q)", in, got, err, want)
		}
	}
	for _, in := range []string{"", " ", "admin@jumphost", "@jumphost", "jumphost:2222", "jumphost:", "a b", "a,b", "-w"} {
		if got, err := parseJumpHost(in); err == nil {
			t.Errorf("%q 는 오류여야 하는데 %q", in, got)
		}
	}
}

// startMockJump는 direct-tcpip 를 지원하는 점프 서버다. names 로 대상 이름을 실제 주소로 바꾼다
// (점프 서버만 아는 이름을 흉내 내어, 직접 접속으로는 닿을 수 없음을 확인한다).
func startMockJump(t *testing.T, password string, deny bool, names map[string]string) string {
	t.Helper()
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if c.User() == jumpUser && string(pw) == password {
			return nil, nil
		}
		return nil, fmt.Errorf("rejected")
	}}
	_, signer := generateTestKeyPair(t)
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					c.Close()
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					var p struct {
						Host  string
						Port  uint32
						OHost string
						OPort uint32
					}
					ssh.Unmarshal(nc.ExtraData(), &p)
					if deny {
						nc.Reject(ssh.Prohibited, "open failed")
						continue
					}
					up, err := net.Dial("tcp", names[p.Host])
					if err != nil {
						nc.Reject(ssh.ConnectionFailed, "Connection refused")
						continue
					}
					ch, creqs, _ := nc.Accept()
					go ssh.DiscardRequests(creqs)
					go func() { io.Copy(ch, up); ch.Close() }()
					go func() { io.Copy(up, ch); up.Close() }()
				}
			}()
		}
	}()
	return l.Addr().String()
}

func testJump(addr, password string) (*jumpConfig, *[]string) {
	host, port, _ := net.SplitHostPort(addr)
	j := newJumpConfig(host, port, passwordAuthMethods(password), 3*time.Second)
	var notes []string
	j.notify = func(s string) { notes = append(notes, s) }
	return j, &notes
}

func runViaJump(t *testing.T, j *jumpConfig, hosts ...string) []hostResult {
	t.Helper()
	resetExecState()
	m, err := prepareSources([]string{writeTempFile(t, t.TempDir(), "a.conf", []byte("via jump\n"))}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	var jobs []sendJob
	for _, h := range hosts {
		jobs = append(jobs, sendJob{host: h, manifest: m, dest: "/opt/a.conf"})
	}
	opts := transferOpts{user: "root", port: "22", timeout: 3 * time.Second, authMethods: passwordAuthMethods("pw"), allowMkdir: true, jump: j}
	return runBatchTransfer(jobs, opts, 10, make(chan struct{}, 1), false, false)
}

func TestJumpTransfer(t *testing.T) {
	n1, n2 := startMockNode(t, nil, "pw"), startMockNode(t, nil, "pw")
	j, notes := testJump(startMockJump(t, "pw", false, map[string]string{"only-jump-1": n1.addr, "only-jump-2": n2.addr, "down": "127.0.0.1:1"}), "pw")
	defer j.close()

	res := runViaJump(t, j, "only-jump-1", "only-jump-2", "down")
	for i, n := range []*mockNode{n1, n2} {
		if res[i].outcome != outcomeOK {
			t.Fatalf("경유 전송 실패: %+v", res[i])
		}
		if b, _ := os.ReadFile(n.mapPath("/opt/a.conf")); string(b) != "via jump\n" {
			t.Errorf("내용 불일치: %q", b)
		}
	}
	if res[2].outcome != outcomeRefused {
		t.Errorf("점프 서버에서 거부된 대상은 Refused 여야 함: %+v", res[2])
	}
	if d := atomic.LoadInt32(&j.dials); d != 1 {
		t.Errorf("점프 서버 접속은 한 번이어야 함: %d", d)
	}
	if len(*notes) != 0 {
		t.Errorf("안내가 없어야 함: %v", *notes)
	}
}

func TestJumpFailures(t *testing.T) {
	n := startMockNode(t, nil, "pw")
	names := map[string]string{"a": n.addr, "b": n.addr}

	// 포워딩 거부: 안내 한 번, 대상은 접속불가
	j, notes := testJump(startMockJump(t, "pw", true, names), "pw")
	defer j.close()
	for _, r := range runViaJump(t, j, "a", "b") {
		if r.outcome != outcomeNetFail {
			t.Errorf("포워딩 거부는 접속불가여야 함: %+v", r)
		}
	}
	if len(*notes) != 1 || (*notes)[0] != jumpNoForwardMsg {
		t.Errorf("포워딩 안내는 한 번: %v", *notes)
	}

	// 점프 서버 인증 실패: 대상 인증 실패로 분류하지 않고(비밀번호를 되묻지 않게), 재검증 때도 다시 접속하지 않음
	j, notes = testJump(startMockJump(t, "other", false, names), "pw")
	for round := 0; round < 2; round++ {
		for _, r := range runViaJump(t, j, "a", "b") {
			if r.outcome != outcomeNetFail || !strings.Contains(r.message, "점프 서버 접속 실패") {
				t.Errorf("점프 인증 실패 분류: %+v", r)
			}
		}
		j.beginRecheck()
	}
	if d := atomic.LoadInt32(&j.dials); d != 1 || len(*notes) != 1 {
		t.Errorf("접속 %d번, 안내 %v", d, *notes)
	}

	// 점프 서버 포트 닫힘: 대상 Refused 가 아니라 접속불가, 재검증 때 한 번 더 접속
	j, _ = testJump("127.0.0.1:1", "pw")
	if r := runViaJump(t, j, "a")[0]; r.outcome != outcomeNetFail {
		t.Errorf("점프 서버 Refused 분류: %+v", r)
	}
	j.beginRecheck()
	runViaJump(t, j, "a")
	if d := atomic.LoadInt32(&j.dials); d != 2 {
		t.Errorf("재검증 때 한 번 더 접속해야 함: %d", d)
	}
}

func TestJumpBadValueSendsNothing(t *testing.T) {
	for _, v := range []string{"", "admin@jumphost", "jumphost:2222"} {
		var code int
		out := captureOutput(func() { code = runCLI([]string{"goscp", "-J", v, "x", "svr1:/tmp"}) })
		if code != 1 || !strings.Contains(out, "-J 값이 올바르지 않습니다") {
			t.Errorf("-J %q: 종료코드 %d, 출력 %q", v, code, out)
		}
	}
}
