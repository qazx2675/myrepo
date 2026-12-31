package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os/exec"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type mockNode struct {
	t              *testing.T
	rootDir        string
	homeDir        string
	addr           string
	port           string
	listener       net.Listener
	hostSigner     ssh.Signer
	allowedPubKey  ssh.PublicKey
	password       string
	kbInteractive  bool
	fakeDiskKB     int64  // >0 이면 가용 용량(KB) 시뮬레이션
	fakeFSType     string // 비어있지 않으면 df -PT 파일시스템 타입 시뮬레이션
	corruptOnWrite bool   // true면 파일 수신 시 내용 변조(해시 불일치 테스트)

	mu       sync.Mutex
	authHits []string
}

func generateTestKeyPair(t *testing.T) (privPEM []byte, signer ssh.Signer) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("키 생성 실패: %v", err)
	}
	_ = pub
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatalf("키 마샬링 실패: %v", err)
	}
	privPEM = pem.EncodeToMemory(block)
	signer, err = ssh.ParsePrivateKey(privPEM)
	if err != nil {
		t.Fatalf("키 파싱 실패: %v", err)
	}
	return privPEM, signer
}

func startMockNode(t *testing.T, allowedPub ssh.PublicKey, password string, opts ...func(*mockNode)) *mockNode {
	t.Helper()
	_, hostSigner := generateTestKeyPair(t)
	rootDir := t.TempDir()
	homeDir := filepath.Join(rootDir, "home", "root")
	if err := os.MkdirAll(homeDir, 0755); err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("리슨 실패: %v", err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())

	n := &mockNode{
		t:             t,
		rootDir:       rootDir,
		homeDir:       homeDir,
		addr:          ln.Addr().String(),
		port:          port,
		listener:      ln,
		hostSigner:    hostSigner,
		allowedPubKey: allowedPub,
		password:      password,
	}
	for _, fn := range opts {
		fn(n)
	}

	t.Cleanup(func() {
		_ = ln.Close()
	})

	go n.serve()
	return n
}

func (n *mockNode) serve() {
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, pubKey ssh.PublicKey) (*ssh.Permissions, error) {
			n.mu.Lock()
			n.authHits = append(n.authHits, "publickey")
			n.mu.Unlock()
			if n.allowedPubKey != nil && bytes.Equal(pubKey.Marshal(), n.allowedPubKey.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("public key rejected")
		},
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			n.mu.Lock()
			n.authHits = append(n.authHits, "password")
			n.mu.Unlock()
			if !n.kbInteractive && n.password != "" && string(pass) == n.password {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("password rejected")
		},
		KeyboardInteractiveCallback: func(c ssh.ConnMetadata, client ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			n.mu.Lock()
			n.authHits = append(n.authHits, "keyboard-interactive")
			n.mu.Unlock()
			if !n.kbInteractive || n.password == "" {
				return nil, fmt.Errorf("keyboard-interactive disabled")
			}
			ans, err := client("auth", "", []string{"Password: "}, []bool{false})
			if err == nil && len(ans) == 1 && ans[0] == n.password {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("keyboard-interactive rejected")
		},
	}
	cfg.AddHostKey(n.hostSigner)

	for {
		conn, err := n.listener.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			sConn, chans, reqs, err := ssh.NewServerConn(c, cfg)
			if err != nil {
				_ = c.Close()
				return
			}
			defer sConn.Close()
			go ssh.DiscardRequests(reqs)
			for newCh := range chans {
				if newCh.ChannelType() != "session" {
					_ = newCh.Reject(ssh.UnknownChannelType, "unknown")
					continue
				}
				ch, reqs, err := newCh.Accept()
				if err != nil {
					continue
				}
				go n.handleSession(ch, reqs)
			}
		}(conn)
	}
}

func (n *mockNode) mapPath(remotePosix string) string {
	cleaned := path.Clean("/" + strings.TrimPrefix(remotePosix, "/"))
	return filepath.Join(n.rootDir, filepath.FromSlash(cleaned))
}

func (n *mockNode) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "exec" {
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
			continue
		}
		if len(req.Payload) < 4 {
			_ = req.Reply(false, nil)
			return
		}
		cmdLen := int(req.Payload[0])<<24 | int(req.Payload[1])<<16 | int(req.Payload[2])<<8 | int(req.Payload[3])
		cmd := string(req.Payload[4 : 4+cmdLen])
		_ = req.Reply(true, nil)

		script := unwrapShC(cmd)
		var exitCode uint32
		switch {
		case strings.Contains(script, "GOSCP_PRE:"):
			exitCode = n.execPreflight(script, ch)
		case strings.Contains(script, "tar -xf - -C"):
			exitCode = n.execMultiTar(script, ch)
		case strings.Contains(script, `TMP="$DIR/.goscp.`):
			exitCode = n.execSingleFile(script, ch)
		default:
			exitCode = 1
		}
		_, _ = ch.SendRequest("exit-status", false, []byte{
			byte(exitCode >> 24), byte(exitCode >> 16), byte(exitCode >> 8), byte(exitCode),
		})
		return
	}
}

func unwrapShC(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	const b64Prefix = "sh -c 'exec 3<&0; command -v base64 >/dev/null 2>&1 || base64() { openssl base64 -d -A; }; printf %s "
	const b64Suffix = " | base64 -d | sh'"
	if strings.HasPrefix(cmd, b64Prefix) && strings.HasSuffix(cmd, b64Suffix) {
		b64 := strings.TrimSuffix(strings.TrimPrefix(cmd, b64Prefix), b64Suffix)
		if decoded, err := base64.StdEncoding.DecodeString(b64); err == nil {
			return string(decoded)
		}
	}
	if !strings.HasPrefix(cmd, "sh -c ") {
		return cmd
	}
	rest := strings.TrimSpace(strings.TrimPrefix(cmd, "sh -c "))
	if strings.HasPrefix(rest, "'") && strings.HasSuffix(rest, "'") && len(rest) >= 2 {
		inner := rest[1 : len(rest)-1]
		return strings.ReplaceAll(inner, `'\''`, `'`)
	}
	return rest
}

func extractAssign(script, key string) string {
	re := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(key) + `=(.+)$`)
	m := re.FindStringSubmatch(script)
	if m == nil {
		return ""
	}
	val := strings.TrimSpace(m[1])
	if val == `"$HOME"` {
		return "/home/root"
	}
	if strings.HasPrefix(val, `"$HOME/"'`) && strings.HasSuffix(val, `'`) {
		inner := val[len(`"$HOME/"'`):len(val)-1]
		return "/home/root/" + strings.ReplaceAll(inner, `'\''`, `'`)
	}
	if strings.HasPrefix(val, "'") && strings.HasSuffix(val, "'") && len(val) >= 2 {
		return strings.ReplaceAll(val[1:len(val)-1], `'\''`, `'`)
	}
	return val
}

func (n *mockNode) execPreflight(script string, ch ssh.Channel) uint32 {
	raw := extractAssign(script, "RAW")
	trail := extractAssign(script, "TRAIL") == "1"
	allowMk := extractAssign(script, "ALLOW_MK") == "1"
	chkShared := extractAssign(script, "CHK_SHARED") == "1"
	reqKB, _ := strconv.ParseInt(extractAssign(script, "REQ_KB"), 10, 64)
	mode := extractAssign(script, "MODE")
	name := extractAssign(script, "NAME")

	if trail && raw != "/" {
		raw = strings.TrimSuffix(raw, "/")
	}

	rawLocal := n.mapPath(raw)
	rawInfo, rawErr := os.Stat(rawLocal)

	var targetDir, finalDst string
	switch mode {
	case "single_file":
		if trail {
			if rawErr == nil && !rawInfo.IsDir() {
				fmt.Fprintf(ch, "GOSCP_ERR:NOT_DIR:%s\n", raw)
				return 2
			}
			targetDir = raw
			finalDst = path.Join(targetDir, name)
		} else if rawErr == nil && rawInfo.IsDir() {
			targetDir = raw
			finalDst = path.Join(targetDir, name)
		} else {
			targetDir = path.Dir(raw)
			finalDst = raw
		}
	case "single_dir":
		if trail {
			if rawErr == nil && !rawInfo.IsDir() {
				fmt.Fprintf(ch, "GOSCP_ERR:NOT_DIR:%s\n", raw)
				return 2
			}
			targetDir = raw
			finalDst = path.Join(targetDir, name)
		} else if rawErr == nil && rawInfo.IsDir() {
			targetDir = raw
			finalDst = path.Join(targetDir, name)
		} else if rawErr == nil {
			fmt.Fprintf(ch, "GOSCP_ERR:NOT_DIR:%s\n", raw)
			return 2
		} else {
			targetDir = path.Dir(raw)
			finalDst = raw
		}
	default:
		if rawErr == nil && !rawInfo.IsDir() {
			fmt.Fprintf(ch, "GOSCP_ERR:NOT_DIR:%s\n", raw)
			return 2
		}
		targetDir = raw
		finalDst = raw
	}

	targetLocal := n.mapPath(targetDir)
	if _, err := os.Stat(targetLocal); err != nil {
		if !allowMk {
			fmt.Fprintf(ch, "GOSCP_ERR:MISSING_DIR:%s\n", targetDir)
			return 2
		}
	}

	if chkShared {
		if finalDst == "/user" || strings.HasPrefix(finalDst, "/user/") {
			fmt.Fprintf(ch, "GOSCP_ERR:SHARED_FS:/user/(autofs)\n")
			return 2
		}
		if n.fakeFSType != "" {
			fmt.Fprintf(ch, "GOSCP_ERR:SHARED_FS:%s\n", n.fakeFSType)
			return 2
		}
	}

	if n.fakeDiskKB > 0 && n.fakeDiskKB < reqKB {
		fmt.Fprintf(ch, "GOSCP_ERR:DISK_FULL:%dMB/%dMB\n", n.fakeDiskKB/1024, reqKB/1024)
		return 2
	}

	if allowMk {
		if err := os.MkdirAll(targetLocal, 0755); err != nil {
			fmt.Fprintf(ch.Stderr(), "mkdir failed: %v\n", err)
			return 1
		}
	}
	if mode == "single_dir" {
		_ = os.MkdirAll(n.mapPath(finalDst), 0755)
	}

	fmt.Fprintf(ch, "GOSCP_PRE:%s|%s|1\n", path.Clean(targetDir), path.Clean(finalDst))
	return 0
}

func (n *mockNode) execSingleFile(script string, ch ssh.Channel) uint32 {
	dst := extractAssign(script, "DST")
	bakStamp := extractAssign(script, "BAK_STAMP")

	reExpect := regexp.MustCompile(`if \[ "\$SZ" != "(\d+)" \]; then[\s\S]*?if \[ "\$SHA" != "([0-9a-f]+)" \]; then[\s\S]*?chmod ([0-7]+) "\$TMP"`)
	m := reExpect.FindStringSubmatch(script)
	if m == nil {
		fmt.Fprintf(ch.Stderr(), "mock parse error\n")
		return 1
	}
	wantSZ, _ := strconv.ParseInt(m[1], 10, 64)
	wantSHA := m[2]

	data, err := io.ReadAll(ch)
	if err != nil {
		return 1
	}
	if n.corruptOnWrite && len(data) > 0 {
		data[0] ^= 0xff
	}
	if int64(len(data)) != wantSZ {
		fmt.Fprintf(ch, "GOSCP_ERR:SIZE_MISMATCH:got=%d want=%d\n", len(data), wantSZ)
		return 3
	}
	sum := sha256.Sum256(data)
	gotSHA := hex.EncodeToString(sum[:])
	if gotSHA != wantSHA {
		fmt.Fprintf(ch, "GOSCP_ERR:HASH_MISMATCH:got=%s want=%s\n", gotSHA, wantSHA)
		return 3
	}

	dstLocal := n.mapPath(dst)
	bak := ""
	if bakStamp != "" {
		if oldBytes, err := os.ReadFile(dstLocal); err == nil {
			_ = os.WriteFile(dstLocal+"."+bakStamp+".bak", oldBytes, 0644)
			bak = path.Base(dst) + "." + bakStamp + ".bak"
		}
	}
	if err := os.WriteFile(dstLocal, data, 0644); err != nil {
		fmt.Fprintf(ch.Stderr(), "write failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(ch, "GOSCP_OK:%s|%d|%s|%s\n", dst, len(data), gotSHA, bak)
	return 0
}

func (n *mockNode) execMultiTar(script string, ch ssh.Channel) uint32 {
	destRoot := extractAssign(script, "DEST_ROOT")
	bakStamp := extractAssign(script, "BAK_STAMP")

	destLocal := n.mapPath(destRoot)
	if err := os.MkdirAll(destLocal, 0755); err != nil {
		return 1
	}

	tr := tar.NewReader(ch)
	bakCnt := 0
	fileCnt := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 1
		}
		target := filepath.Join(destLocal, filepath.FromSlash(hdr.Name))
		if hdr.Typeflag == tar.TypeDir {
			_ = os.MkdirAll(target, 0755)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(target), 0755)
		b, err := io.ReadAll(tr)
		if err != nil {
			return 1
		}
		if bakStamp != "" {
			if oldBytes, err := os.ReadFile(target); err == nil {
				_ = os.WriteFile(target+"."+bakStamp+".bak", oldBytes, 0644)
				bakCnt++
			}
		}
		if err := os.WriteFile(target, b, 0644); err != nil {
			return 1
		}
		fileCnt++
	}
	fmt.Fprintf(ch, "GOSCP_OK:%s|%d|%d\n", destRoot, fileCnt, bakCnt)
	return 0
}

func writeTempFile(t *testing.T, dir, name string, content []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, content, 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParallelSCPAndIntegrity(t *testing.T) {
	privPEM, signer := generateTestKeyPair(t)
	tmp := t.TempDir()
	keyPath := writeTempFile(t, tmp, "id_ed25519", privPEM)
	srcFile := writeTempFile(t, tmp, "app.conf", []byte("hello goscp parallel world\nline2\n"))

	// 디렉토리 구조 준비 (-r 테스트용)
	pkgDir := filepath.Join(tmp, "pkg")
	writeTempFile(t, pkgDir, "a.sh", []byte("#!/bin/sh\necho A\n"))
	writeTempFile(t, pkgDir, "sub/b.conf", []byte("key=value\n"))

	var nodes []*mockNode
	var hostLines []string
	for i := 0; i < 6; i++ {
		n := startMockNode(t, signer.PublicKey(), "")
		nodes = append(nodes, n)
		hostLines = append(hostLines, n.addr)
		// 미리 대상 디렉토리 생성해 둠
		_ = os.MkdirAll(n.mapPath("/opt/app"), 0755)
		_ = os.MkdirAll(n.mapPath("/opt/pkg"), 0755)
	}
	hostFile := writeTempFile(t, tmp, "hosts.txt", []byte(strings.Join(hostLines, "\n")+"\n"))

	// 1) 단일 파일 병렬 SCP (/opt/app 디렉토리에 복사 -> /opt/app/app.conf)
	code := runCLI([]string{"goscp", "-script", "-i", keyPath, "-w", hostFile, srcFile, "/opt/app"})
	if code != 0 {
		t.Fatalf("병렬 단일 파일 SCP 실패: exit=%d", code)
	}
	for idx, n := range nodes {
		got, err := os.ReadFile(n.mapPath("/opt/app/app.conf"))
		if err != nil {
			t.Fatalf("노드 %d 도착 파일 없음: %v", idx, err)
		}
		if string(got) != "hello goscp parallel world\nline2\n" {
			t.Fatalf("노드 %d 내용 불일치: %q", idx, string(got))
		}
	}

	// 2) 동일 경로 재전송 시 .bak 자동 생성 검증
	srcFileV2 := writeTempFile(t, tmp, "app.conf", []byte("version2 content\n"))
	code = runCLI([]string{"goscp", "-script", "-i", keyPath, "-w", hostFile, srcFileV2, "/opt/app/app.conf"})
	if code != 0 {
		t.Fatalf("재전송 실패: exit=%d", code)
	}
	for idx, n := range nodes {
		baks, _ := filepath.Glob(n.mapPath("/opt/app/app.conf.*.bak"))
		if len(baks) != 1 || !regexp.MustCompile(`app\.conf\.\d{6}_\d{4}\.bak$`).MatchString(baks[0]) {
			t.Fatalf("노드 %d 백업 파일 이름: %v", idx, baks)
		}
		bak, _ := os.ReadFile(baks[0])
		if string(bak) != "hello goscp parallel world\nline2\n" {
			t.Fatalf("노드 %d .bak 내용 불일치: %q", idx, string(bak))
		}
		cur, _ := os.ReadFile(n.mapPath("/opt/app/app.conf"))
		if string(cur) != "version2 content\n" {
			t.Fatalf("노드 %d 갱신 내용 불일치: %q", idx, string(cur))
		}
	}

	// 3) -r 디렉토리 재귀 병렬 SCP
	code = runCLI([]string{"goscp", "-script", "-r", "-i", keyPath, "-w", hostFile, pkgDir, "/opt/pkg"})
	if code != 0 {
		t.Fatalf("병렬 디렉토리(-r) SCP 실패: exit=%d", code)
	}
	for idx, n := range nodes {
		gotA, err := os.ReadFile(n.mapPath("/opt/pkg/pkg/a.sh"))
		if err != nil || string(gotA) != "#!/bin/sh\necho A\n" {
			t.Fatalf("노드 %d pkg/a.sh 확인 실패: err=%v got=%q", idx, err, string(gotA))
		}
		gotB, err := os.ReadFile(n.mapPath("/opt/pkg/pkg/sub/b.conf"))
		if err != nil || string(gotB) != "key=value\n" {
			t.Fatalf("노드 %d pkg/sub/b.conf 확인 실패: err=%v got=%q", idx, err, string(gotB))
		}
	}
}

func TestSingleStandardSCPMode(t *testing.T) {
	privPEM, signer := generateTestKeyPair(t)
	tmp := t.TempDir()
	keyPath := writeTempFile(t, tmp, "id_ed25519", privPEM)
	srcFile := writeTempFile(t, tmp, "single.txt", []byte("single mode fast payload"))

	n := startMockNode(t, signer.PublicKey(), "")
	_ = os.MkdirAll(n.mapPath("/root"), 0755)

	// goscp -P <port> single.txt root@127.0.0.1:/root -> /root/single.txt
	code := runCLI([]string{"goscp", "-script", "-i", keyPath, "-P", n.port, srcFile, "root@127.0.0.1:/root"})
	if code != 0 {
		t.Fatalf("단일 scp 모드 실패: exit=%d", code)
	}
	got, err := os.ReadFile(n.mapPath("/root/single.txt"))
	if err != nil || string(got) != "single mode fast payload" {
		t.Fatalf("단일 scp 도착 파일 불일치: err=%v got=%q", err, string(got))
	}

	// goscp -P <port> single.txt 127.0.0.1: -> $HOME/single.txt (/home/root/single.txt)
	code = runCLI([]string{"goscp", "-script", "-i", keyPath, "-P", n.port, srcFile, "127.0.0.1:"})
	if code != 0 {
		t.Fatalf("단일 scp 홈(:) 모드 실패: exit=%d", code)
	}
	gotHome, err := os.ReadFile(n.mapPath("/home/root/single.txt"))
	if err != nil || string(gotHome) != "single mode fast payload" {
		t.Fatalf("홈(:) 도착 파일 불일치: err=%v got=%q", err, string(gotHome))
	}
}

func TestPasswordFallbackAndKeyPriority(t *testing.T) {
	privPEM, signer := generateTestKeyPair(t)
	tmp := t.TempDir()
	keyPath := writeTempFile(t, tmp, "id_ed25519", privPEM)
	srcFile := writeTempFile(t, tmp, "secret.conf", []byte("pw fallback ok"))

	// 노드1: 키 인증만 허용
	nKey := startMockNode(t, signer.PublicKey(), "")
	_ = os.MkdirAll(nKey.mapPath("/tmp"), 0755)
	// 노드2: 키 거부 + Password 인증만 허용
	nPass := startMockNode(t, nil, "mySecret123")
	_ = os.MkdirAll(nPass.mapPath("/tmp"), 0755)
	// 노드3: 키 거부 + KeyboardInteractive(PAM) 인증만 허용
	nKB := startMockNode(t, nil, "mySecret123", func(n *mockNode) { n.kbInteractive = true })
	_ = os.MkdirAll(nKB.mapPath("/tmp"), 0755)

	hostFile := writeTempFile(t, tmp, "hosts_pw.txt", []byte(strings.Join([]string{nKey.addr, nPass.addr, nKB.addr}, "\n")))

	// -p 지정 시 키 인증 노드는 키로만 인증하고 비밀번호를 쓰지 않으며, 나머지 노드는 비밀번호로 성공해야 함
	code := runCLI([]string{"goscp", "-script", "-i", keyPath, "-p", "mySecret123", "-w", hostFile, srcFile, "/tmp"})
	if code != 0 {
		t.Fatalf("패스워드 폴백 병렬 SCP 실패: exit=%d", code)
	}
	for _, n := range []*mockNode{nKey, nPass, nKB} {
		got, err := os.ReadFile(n.mapPath("/tmp/secret.conf"))
		if err != nil || string(got) != "pw fallback ok" {
			t.Fatalf("노드(%s) 파일 확인 실패: err=%v", n.addr, err)
		}
	}
	for _, hit := range nKey.authHits {
		if hit != "publickey" {
			t.Fatalf("키 인증 성공 노드에 비밀번호가 시도됨: hits=%v", nKey.authHits)
		}
	}

	// -p 미지정 시 키 실패 노드들에 대해 대화형 비밀번호 입력 후 재전송 구제 테스트
	hostFileRescue := writeTempFile(t, tmp, "hosts_rescue.txt", []byte(nPass.addr+"\n"))
	_ = os.Remove(nPass.mapPath("/tmp/secret.conf"))
	stdinReader = bufio.NewReader(strings.NewReader("mySecret123\n"))
	t.Cleanup(func() { stdinReader = bufio.NewReader(os.Stdin) })

	code = runCLI([]string{"goscp", "-i", keyPath, "-w", hostFileRescue, srcFile, "/tmp"})
	if code != 0 {
		t.Fatalf("비밀번호 대화형 구제 실패: exit=%d", code)
	}
	got, err := os.ReadFile(nPass.mapPath("/tmp/secret.conf"))
	if err != nil || string(got) != "pw fallback ok" {
		t.Fatalf("구제 후 파일 확인 실패: err=%v", err)
	}
}

func TestMissingDirInteractiveAndResultFiles(t *testing.T) {
	privPEM, signer := generateTestKeyPair(t)
	tmp := t.TempDir()
	keyPath := writeTempFile(t, tmp, "id_ed25519", privPEM)
	srcFile := writeTempFile(t, tmp, "deploy.cfg", []byte("cfg=1"))

	// 1) 디렉토리 부재 노드 -> 'y' 입력 시 mkdir 후 재전송 성공
	nMissing := startMockNode(t, signer.PublicKey(), "")
	hfMissing := writeTempFile(t, tmp, "hosts_missing.txt", []byte(nMissing.addr+"\n"))
	stdinReader = bufio.NewReader(strings.NewReader("y\n"))
	t.Cleanup(func() { stdinReader = bufio.NewReader(os.Stdin) })

	code := runCLI([]string{"goscp", "-i", keyPath, "-w", hfMissing, srcFile, "/opt/notyet/sub/deploy.cfg"})
	if code != 0 {
		t.Fatalf("디렉토리 생성 재전송 실패: exit=%d", code)
	}
	if got, err := os.ReadFile(nMissing.mapPath("/opt/notyet/sub/deploy.cfg")); err != nil || string(got) != "cfg=1" {
		t.Fatalf("재전송 도착 파일 없음: err=%v", err)
	}

	// 2) 결과 파일 분리 검증: _res_refsed (포트 닫힘), _res_off (인증 실패), _res_fail (디스크 부족 / 해시 불일치)
	nAuthFail := startMockNode(t, nil, "otherpw")
	nDiskFull := startMockNode(t, signer.PublicKey(), "", func(n *mockNode) {
		n.fakeDiskKB = 100 // 50MB 여유 미만 -> DISK_FULL
	})
	_ = os.MkdirAll(nDiskFull.mapPath("/tmp"), 0755)
	nCorrupt := startMockNode(t, signer.PublicKey(), "", func(n *mockNode) {
		n.corruptOnWrite = true
	})
	_ = os.MkdirAll(nCorrupt.mapPath("/tmp"), 0755)

	// 닫힌 포트 확보
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := closedLn.Addr().String()
	_ = closedLn.Close()

	hfMixed := writeTempFile(t, tmp, "hosts_mixed.txt", []byte(strings.Join([]string{
		closedAddr,
		nAuthFail.addr,
		nDiskFull.addr,
		nCorrupt.addr,
	}, "\n")))

	code = runCLI([]string{"goscp", "-script", "-t", "2", "-i", keyPath, "-w", hfMixed, srcFile, "/tmp"})
	if code == 0 {
		t.Fatalf("실패 호스트가 있는데 exit 0 이 반환됨")
	}

	refusedData, _ := os.ReadFile(hfMixed + sufResRefused)
	if !strings.Contains(string(refusedData), closedAddr) {
		t.Fatalf("_res_refsed 누락: %q", string(refusedData))
	}
	offData, _ := os.ReadFile(hfMixed + sufResOff)
	if !strings.Contains(string(offData), nAuthFail.addr) {
		t.Fatalf("_res_off 누락: %q", string(offData))
	}
	failData, _ := os.ReadFile(hfMixed + sufResFail)
	if !strings.Contains(string(failData), nDiskFull.addr) || !strings.Contains(string(failData), nCorrupt.addr) {
		t.Fatalf("_res_fail 누락 (diskfull/corrupt): %q", string(failData))
	}
}

func TestSafetyGuards(t *testing.T) {
	// 1) 용량별 동시성 자동 제한
	cases := []struct {
		req, force int
		bytes      int64
		srcs       []string
		want       int
	}{
		{200, 0, 100, []string{"a.txt"}, 200},
		{500, 0, 100, []string{"a.txt"}, 200},
		{200, 0, 5 << 20, []string{"a.bin"}, 50},
		{200, 0, 100 << 20, []string{"a.bin"}, 10},
		{200, 0, 700 << 20, []string{"a.iso"}, 3},
		{200, 80, 700 << 20, []string{"a.iso"}, 80},
		{300, 0, 512, []string{"/user/data/a.txt"}, 200},
	}
	for _, tc := range cases {
		got, _ := calcEffectiveConcurrency(tc.req, tc.force, tc.bytes, tc.srcs)
		if got != tc.want {
			t.Errorf("calcEffectiveConcurrency(%d,%d,%d,%v) = %d, want %d", tc.req, tc.force, tc.bytes, tc.srcs, got, tc.want)
		}
	}

	// 2) 0바이트 파일 차단 및 -allow-empty 허용
	tmp := t.TempDir()
	emptyF := writeTempFile(t, tmp, "empty.txt", []byte{})
	if _, err := prepareSources([]string{emptyF}, false, false); err == nil {
		t.Fatalf("0바이트 파일이 차단되지 않음")
	}
	if _, err := prepareSources([]string{emptyF}, false, true); err != nil {
		t.Fatalf("-allow-empty 시에도 실패: %v", err)
	}

	// 3) parseRemoteTarget (Windows 드라이브 경로와 원격 경로 구분)
	if _, ok := parseRemoteTarget(`C:\Users\test\file.txt`); ok {
		t.Errorf("Windows 경로를 원격 경로로 오인함")
	}
	if rt, ok := parseRemoteTarget("admin@node01:/opt/app"); !ok || rt.User != "admin" || rt.Host != "node01" || rt.Path != "/opt/app" {
		t.Errorf("parseRemoteTarget 실패: %+v ok=%v", rt, ok)
	}
	if rt, ok := parseRemoteTarget("scp://ops@192.168.0.60:2222/tmp/x"); !ok || rt.User != "ops" || rt.Host != "192.168.0.60" || rt.Port != "2222" || rt.Path != "/tmp/x" {
		t.Errorf("parseRemoteTarget scp:// 실패: %+v ok=%v", rt, ok)
	}
}

func TestLoadingBarAndByteProgress(t *testing.T) {
	// 1) 로딩바 렌더링 검증
	if got := formatLoadingBar(0, 20); got != "[                    ]" {
		t.Errorf("0%% bar = %q", got)
	}
	if got := formatLoadingBar(2, 20); got != "[>                   ]" {
		t.Errorf("2%% bar = %q", got)
	}
	if got := formatLoadingBar(50, 20); got != "[=========>          ]" {
		t.Errorf("50%% bar = %q", got)
	}
	if got := formatLoadingBar(100, 20); got != "[====================]" {
		t.Errorf("100%% bar = %q", got)
	}

	// 2) 단일 모드 바이트 스트리밍 기반 진행률 계산 (전송 중 0% -> 중간% -> 95% cap -> 완료 100%)
	ptSingle := newProgressTracker(1, 1000, "bigfile.bin", true)
	pct0, _, sent0, total0, _, _ := ptSingle.snapshot()
	if pct0 != 0 || sent0 != 0 || total0 != 1000 {
		t.Fatalf("초기 상태 오류: pct=%d sent=%d total=%d", pct0, sent0, total0)
	}
	ptSingle.addBytes(0, 500)
	pctMid, _, sentMid, _, _, _ := ptSingle.snapshot()
	if pctMid != 50 || sentMid != 500 {
		t.Fatalf("500B 전송 후 상태 오류: pct=%d sent=%d", pctMid, sentMid)
	}
	lineMid := ptSingle.formatLine()
	if !strings.Contains(lineMid, "bigfile.bin") || !strings.Contains(lineMid, "[=========>          ]") || !strings.Contains(lineMid, "50%") {
		t.Fatalf("단일 로딩바 출력 형식 오류: %q", lineMid)
	}
	ptSingle.addBytes(0, 500)
	pctCap, _, _, _, _, _ := ptSingle.snapshot()
	if pctCap != 95 {
		t.Fatalf("검증 대기 중 상한(95%%) 오류: pct=%d", pctCap)
	}
	ptSingle.markDone(0)
	pctDone, doneCnt, _, _, _, _ := ptSingle.snapshot()
	if pctDone != 100 || doneCnt != 1 {
		t.Fatalf("완료 후 상태 오류: pct=%d done=%d", pctDone, doneCnt)
	}

	// 3) 병렬 모드 다수 호스트 합산 진행률 + 실제 SSH 전송 시 onBytes 호출 검증
	ptPar := newProgressTracker(2, 1000, "pkg.tar", false)
	ptPar.addBytes(0, 1000)
	ptPar.markDone(0)
	ptPar.addBytes(1, 500)
	pctPar, donePar, sentPar, totalPar, _, _ := ptPar.snapshot()
	// host0 = 1.0, host1 = 0.5 -> (1.5 / 2) * 100 = 75%
	if pctPar != 75 || donePar != 1 || sentPar != 1500 || totalPar != 2000 {
		t.Fatalf("병렬 진행률 계산 오류: pct=%d done=%d sent=%d total=%d", pctPar, donePar, sentPar, totalPar)
	}
	linePar := ptPar.formatLine()
	if !strings.Contains(linePar, "1/2대") || !strings.Contains(linePar, "75%") {
		t.Fatalf("병렬 로딩바 출력 형식 오류: %q", linePar)
	}

	// 4) 실제 로컬 루프백 SSH 전송 중 countingReader 가 전체 바이트를 정확히 보고하는지 검증
	privPEM, signer := generateTestKeyPair(t)
	tmp := t.TempDir()
	keyPath := writeTempFile(t, tmp, "id_ed25519", privPEM)
	payload := bytes.Repeat([]byte("A"), 256*1024) // 256KB
	src := writeTempFile(t, tmp, "stream.bin", payload)

	n := startMockNode(t, signer.PublicKey(), "")
	_ = os.MkdirAll(n.mapPath("/tmp"), 0755)
	auth, err := getAuthMethods(keyPath, "")
	if err != nil {
		t.Fatal(err)
	}
	m, err := prepareSources([]string{src}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	var streamed int64
	res := transferToHost(n.addr, m, "", "/tmp/stream.bin", transferOpts{
		user:        "root",
		port:        "22",
		timeout:     5e9,
		authMethods: auth,
	}, make(chan struct{}, 4), func(delta int64) {
		streamed += delta
	})
	if res.outcome != outcomeOK {
		t.Fatalf("스트리밍 전송 실패: %s", res.message)
	}
	if streamed != int64(len(payload)) {
		t.Fatalf("전송 바이트 콜백 합계 불일치: got=%d want=%d", streamed, len(payload))
	}
}

func TestHostRangeCommaInBrackets(t *testing.T) {
	want := []string{"qwer2660", "qwer2671", "qwer2826", "qwer2827", "a1", "b2"}
	f := writeTempFile(t, t.TempDir(), "hosts", []byte("qwer[2660,2671,2826-2827],a1 b2\n"))
	got, err := loadHostsFile(f)
	if err != nil || strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("loadHostsFile = %q (err=%v), want %q", got, err, want)
	}
	// 닫히지 않은 대괄호는 이전처럼 쉼표에서 나눈다.
	if got := splitHostTokens("a[1,b2", ","); strings.Join(got, " ") != "a[1 b2" {
		t.Errorf("닫히지 않은 대괄호 = %q", got)
	}
}

func TestPrepareSourcesDirSymlinkAndDotDot(t *testing.T) {
	tmp := t.TempDir()
	real := filepath.Join(tmp, "real")
	tree := filepath.Join(tmp, "tree")
	for _, d := range []string{filepath.Join(real, "sub"), tree} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeTempFile(t, real, "f1", []byte("1"))
	writeTempFile(t, filepath.Join(real, "sub"), "f2", []byte("2"))
	writeTempFile(t, tree, "z", []byte("z"))
	link := filepath.Join(tmp, "lnk")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("심볼릭 링크를 만들 수 없음: %v", err)
	}
	if err := os.Symlink(real, filepath.Join(tree, "inner")); err != nil {
		t.Fatal(err)
	}
	for src, want := range map[string]string{link: "f1 sub/f2", tree: "inner/f1 inner/sub/f2 z"} {
		m, err := prepareSources([]string{src}, true, false)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		var got []string
		for _, f := range m.files {
			got = append(got, f.relPath)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: 파일 = %q, want %q", src, got, want)
		}
	}

	// 상위를 가리키는 링크는 끝없이 돌지 않고 오류로 끝난다.
	if err := os.Symlink(tree, filepath.Join(tree, "loop")); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareSources([]string{tree}, true, false); err == nil || !strings.Contains(err.Error(), "순환") {
		t.Errorf("순환 링크 오류 없음: %v", err)
	}

	// 이름이 .. 인 원본은 대상의 상위 폴더에 쓰게 되므로 거부한다.
	for _, p := range []string{"..", "../..", "./../"} {
		if _, err := prepareSources([]string{p}, true, true); err == nil || !strings.Contains(err.Error(), "유효하지 않은 원본") {
			t.Errorf("%s 가 거부되지 않음: %v", p, err)
		}
	}
}

// -r·여러 파일(tar 경로)로 보낸 파일은 원본의 수정 시각을 그대로 가져야 한다(예전엔 1970-01-01).
func TestMultiTarKeepsModTime(t *testing.T) {
	tarBin, err := exec.LookPath("tar")
	if err != nil {
		t.Skip("tar 없음")
	}
	tmp := t.TempDir()
	src := filepath.Join(tmp, "pkg")
	writeTempFile(t, src, "a.sh", []byte("#!/bin/sh\necho A\n"))
	writeTempFile(t, src, "sub/b.conf", []byte("key=value\n"))
	want := map[string]time.Time{
		"a.sh":       time.Date(2024, 3, 5, 6, 7, 8, 0, time.UTC),
		"sub/b.conf": time.Date(2021, 11, 12, 13, 14, 15, 0, time.UTC),
	}
	for rel, mt := range want {
		if err := os.Chtimes(filepath.Join(src, rel), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	m, err := prepareSources([]string{src}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := writeManifestTar(&buf, m, nil); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "out")
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(tarBin, "-xf", "-", "-C", out)
	cmd.Stdin = &buf
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tar -xf 실패: %v %s", err, b)
	}
	for rel, mt := range want {
		fi, err := os.Stat(filepath.Join(out, rel))
		if err != nil {
			t.Fatal(err)
		}
		if !fi.ModTime().Equal(mt) {
			t.Errorf("%s 수정 시각 = %v, want %v", rel, fi.ModTime().UTC(), mt)
		}
	}
}

// 같은 분에 여러 번 백업해도 이름이 겹치지 않고 예전 백업이 모두 남아야 한다(실제 sh 로 확인).
func TestBackupNeverOverwrites(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh 없음")
	}
	dst := filepath.Join(t.TempDir(), "my app.conf")
	for _, v := range []string{"v1", "v2", "v3"} {
		if err := os.WriteFile(dst, []byte(v), 0640); err != nil {
			t.Fatal(err)
		}
		script := "set -e\nBAK_STAMP='261225_0920'\n" + bakShHelper + "goscp_bak " + shellQuote(dst)
		if out, err := exec.Command(sh, "-c", script).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	for suffix, want := range map[string]string{"": "v1", "_2": "v2", "_3": "v3"} {
		if b, _ := os.ReadFile(dst + ".261225_0920" + suffix + ".bak"); string(b) != want {
			t.Errorf("백업%s 내용 %q, 기대 %q", suffix, b, want)
		}
	}
}
