package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ip-change/internal/dnscheck"
	"ip-change/internal/remote"
	"ip-change/internal/target"
)

func TestMachineDNSText(t *testing.T) {
	results := []dnscheck.Result{
		{Host: "free1", IP: "10.77.1.10", State: dnscheck.StateFree},
		{Host: "reg1", IP: "10.77.1.11", State: dnscheck.StateRegistered, Names: []string{"old1.example.test"}},
		{Host: "reg2", IP: "10.77.1.12", State: dnscheck.StateRegistered, Names: []string{"a.example.test", "b.example.test"}},
		{Host: "unk1", IP: "10.77.1.13", State: dnscheck.StateUnknown, Err: "조회 시간 초과"},
	}
	got := machineDNSText(results)
	want := strings.Join([]string{
		"IPC_DNS|reg1|10.77.1.11|REGISTERED|old1.example.test",
		"IPC_DNS|reg2|10.77.1.12|REGISTERED|a.example.test,b.example.test",
		"IPC_DNS|unk1|10.77.1.13|UNKNOWN|",
	}, "\n") + "\n"
	if got != want {
		t.Errorf("machineDNSText:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatDNSWarnings(t *testing.T) {
	if w := formatDNSWarnings([]dnscheck.Result{{Host: "h1", IP: "10.77.1.10", State: dnscheck.StateFree}}, false); w != "" {
		t.Fatalf("미등록만 있으면 경고가 비어야 합니다: %q", w)
	}

	results := []dnscheck.Result{
		{Host: "node01", IP: "10.77.1.11", State: dnscheck.StateRegistered, Names: []string{"node01.example.test"}},
		{Host: "node02", IP: "10.77.1.12", State: dnscheck.StateUnknown, Err: "DNS 오류 (SERVFAIL)"},
	}
	w := formatDNSWarnings(results, false)
	for _, needle := range []string{
		"[경고] DNS 에 이미 등록된 새 IP",
		"10.77.1.11 -> node01.example.test",
		"nslookup 10.77.1.11",
		"네트워크팀",
		"[확인 불가] DNS 조회에 실패한 새 IP",
		"10.77.1.12  확인 불가 (DNS 오류 (SERVFAIL))",
	} {
		if !strings.Contains(w, needle) {
			t.Errorf("경고 문구에 %q 가 없습니다:\n%s", needle, w)
		}
	}
	// 등록됨과 확인 불가가 별도 구간으로 구분되어 있어야 합니다.
	regIdx := strings.Index(w, "[경고]")
	unkIdx := strings.Index(w, "[확인 불가]")
	if regIdx < 0 || unkIdx < 0 || unkIdx <= regIdx {
		t.Errorf("등록됨과 확인 불가가 분리되어 있지 않습니다:\n%s", w)
	}
}

func TestConfirmDNSFlowMatrix(t *testing.T) {
	problems := []dnscheck.Result{
		{Host: "node01", IP: "10.77.1.11", State: dnscheck.StateRegistered, Names: []string{"old.example.test"}},
		{Host: "node02", IP: "10.77.1.12", State: dnscheck.StateUnknown, Err: "조회 시간 초과"},
	}
	freeOnly := []dnscheck.Result{
		{Host: "node01", IP: "10.77.1.11", State: dnscheck.StateFree},
	}

	t.Run("미등록만_사람출력_진행", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if !confirmDNS(freeOnly, runOpts{}, false, strings.NewReader(""), &out, &errOut) {
			t.Fatal("미등록이면 진행해야 합니다")
		}
		if strings.Contains(out.String(), "계속할까요") {
			t.Errorf("묻지 않아야 합니다: %s", out.String())
		}
	})

	t.Run("미등록만_기계출력_빈출력_진행", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if !confirmDNS(freeOnly, runOpts{machine: true}, false, strings.NewReader(""), &out, &errOut) {
			t.Fatal("미등록이면 진행해야 합니다")
		}
		if out.Len() != 0 {
			t.Errorf("문제 IP 없으면 IPC_DNS 줄을 내지 않아야 합니다: %q", out.String())
		}
	})

	t.Run("대화형_기본Enter는_N_중단", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if confirmDNS(problems, runOpts{}, true, strings.NewReader("\n"), &out, &errOut) {
			t.Fatal("기본 Enter 는 N(중단)이어야 합니다")
		}
		if !strings.Contains(out.String(), "계속할까요? [y/N]") {
			t.Errorf("확인 질문이 없습니다: %s", out.String())
		}
	})

	t.Run("대화형_n_중단", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if confirmDNS(problems, runOpts{}, true, strings.NewReader("n\n"), &out, &errOut) {
			t.Fatal("n 은 중단이어야 합니다")
		}
	})

	t.Run("대화형_y_진행", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if !confirmDNS(problems, runOpts{}, true, strings.NewReader("y\n"), &out, &errOut) {
			t.Fatal("y 는 진행해야 합니다")
		}
		if !strings.Contains(out.String(), "계속할까요? [y/N]") {
			t.Errorf("확인 질문이 없습니다: %s", out.String())
		}
	})

	t.Run("대화형_확인불가만_있어도_질문", func(t *testing.T) {
		onlyUnknown := []dnscheck.Result{{Host: "node02", IP: "10.77.1.12", State: dnscheck.StateUnknown, Err: "조회 시간 초과"}}
		var out, errOut bytes.Buffer
		if confirmDNS(onlyUnknown, runOpts{}, true, strings.NewReader("\n"), &out, &errOut) {
			t.Fatal("확인 불가만 있어도 확인이 필요하고 기본 N 으로 중단해야 합니다")
		}
		if !strings.Contains(out.String(), "확인 불가") || !strings.Contains(out.String(), "계속할까요? [y/N]") {
			t.Errorf("출력 확인 실패: %s", out.String())
		}
	})

	t.Run("비대화형_ignoreDNS없음_중단", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if confirmDNS(problems, runOpts{}, false, strings.NewReader("y\n"), &out, &errOut) {
			t.Fatal("터미널 없고 -ignore-dns 없으면 중단해야 합니다")
		}
		if strings.Contains(out.String(), "계속할까요") {
			t.Errorf("비대화형에서는 묻지 않아야 합니다: %s", out.String())
		}
		if !strings.Contains(errOut.String(), "-ignore-dns") {
			t.Errorf("표준오류에 -ignore-dns 안내가 없습니다: %s", errOut.String())
		}
	})

	t.Run("ignoreDNS_경고출력후_묻지않고진행", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if !confirmDNS(problems, runOpts{ignoreDNS: true}, false, strings.NewReader(""), &out, &errOut) {
			t.Fatal("-ignore-dns 는 진행해야 합니다")
		}
		if !strings.Contains(out.String(), "nslookup 10.77.1.11") || strings.Contains(out.String(), "계속할까요") {
			t.Errorf("경고 출력·질문 생략 확인 실패: %s", out.String())
		}
	})

	t.Run("check_경고출력후_묻지않고진행", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if !confirmDNS(problems, runOpts{check: true}, true, strings.NewReader(""), &out, &errOut) {
			t.Fatal("-check 는 묻지 않고 진행해야 합니다")
		}
		if !strings.Contains(out.String(), "nslookup 10.77.1.11") || strings.Contains(out.String(), "계속할까요") {
			t.Errorf("-check 출력 확인 실패: %s", out.String())
		}
	})

	t.Run("machine_ignoreDNS없음_IPC_DNS출력후_중단", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if confirmDNS(problems, runOpts{machine: true}, true, strings.NewReader("y\n"), &out, &errOut) {
			t.Fatal("-machine 에서 -ignore-dns 없으면 중단해야 합니다")
		}
		want := "IPC_DNS|node01|10.77.1.11|REGISTERED|old.example.test\nIPC_DNS|node02|10.77.1.12|UNKNOWN|\n"
		if out.String() != want {
			t.Errorf("machine 출력:\n%s\nwant:\n%s", out.String(), want)
		}
	})

	t.Run("machine_ignoreDNS있음_IPC_DNS출력후_진행", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if !confirmDNS(problems, runOpts{machine: true, ignoreDNS: true}, false, strings.NewReader(""), &out, &errOut) {
			t.Fatal("-machine -ignore-dns 는 진행해야 합니다")
		}
		if !strings.Contains(out.String(), "IPC_DNS|node01|10.77.1.11|REGISTERED|old.example.test") {
			t.Errorf("IPC_DNS 줄이 없습니다: %s", out.String())
		}
	})

	t.Run("machine_check_IPC_DNS출력후_진행", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if !confirmDNS(problems, runOpts{machine: true, check: true}, false, strings.NewReader(""), &out, &errOut) {
			t.Fatal("-machine -check 는 진행해야 합니다")
		}
		if !strings.Contains(out.String(), "IPC_DNS|node01|10.77.1.11|REGISTERED|old.example.test") {
			t.Errorf("IPC_DNS 줄이 없습니다: %s", out.String())
		}
	})
}

func makeFakeGossh(t *testing.T, markerPath, line string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("가짜 gossh 셸 스크립트 테스트는 Linux 에서 실행합니다")
	}
	p := filepath.Join(t.TempDir(), "gossh")
	script := "#!/bin/sh\necho invoked > " + markerPath + "\necho '" + line + "'\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunDNSBlocksBeforeGosshAndRollbackSkipsDNS(t *testing.T) {
	dir := t.TempDir()
	listFile := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(listFile, []byte("node01 10.77.1.11\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	marker := filepath.Join(dir, "gossh_called")
	gossh := makeFakeGossh(t, marker, "node01: RESULT|OK|node01|10.0.0.1|10.77.1.11|10.77.1.1|eth0|static|Rocky 8.10|/etc/f|BACKUP=1")

	origFn := dnsCheckFn
	defer func() { dnsCheckFn = origFn }()

	// 1. -machine 에서 REGISTERED 발견, -ignore-dns 없음 -> exit 3, gossh 미호출
	dnsCheckFn = func(entries []target.Entry, _ dnscheck.Options) []dnscheck.Result {
		return []dnscheck.Result{{Host: "node01", IP: "10.77.1.11", State: dnscheck.StateRegistered, Names: []string{"used.example.test"}}}
	}
	err := run(runOpts{
		list:    listFile,
		machine: true,
		remote:  remote.Options{GosshPath: gossh},
	})
	var ec exitError
	if !errors.As(err, &ec) || int(ec) != exitDNSConflict {
		t.Fatalf("기대 exitError(%d), 실제: %v", exitDNSConflict, err)
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatal("DNS 중단 시 gossh 를 실행하면 안 됩니다")
	}

	// 2. -machine -ignore-dns -> gossh 정상 호출
	if err := run(runOpts{
		list:      listFile,
		machine:   true,
		ignoreDNS: true,
		remote:    remote.Options{GosshPath: gossh},
	}); err != nil {
		t.Fatalf("-machine -ignore-dns 실패: %v", err)
	}
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatalf("-ignore-dns 에서 gossh 가 실행되지 않았습니다: %v", statErr)
	}

	// 3. -rollback -> DNS 조회 자체를 호출하지 않음
	dnsCalled := false
	dnsCheckFn = func(entries []target.Entry, _ dnscheck.Options) []dnscheck.Result {
		dnsCalled = true
		return nil
	}
	rbGossh := makeFakeGossh(t, filepath.Join(dir, "rb_called"), "node01: RESULT|OK|node01|20261225000000|1|0|복원=/etc/f")
	if err := run(runOpts{
		list:     listFile,
		rollback: true,
		machine:  true,
		remote:   remote.Options{GosshPath: rbGossh},
	}); err != nil {
		t.Fatalf("-rollback 실패: %v", err)
	}
	if dnsCalled {
		t.Fatal("-rollback 에서는 DNS 조회를 수행하면 안 됩니다")
	}

	// 4. -check 는 DNS 문제가 있어도 묻지 않고 gossh 를 실행합니다.
	dnsCheckFn = func(entries []target.Entry, _ dnscheck.Options) []dnscheck.Result {
		return []dnscheck.Result{{Host: "node01", IP: "10.77.1.11", State: dnscheck.StateRegistered, Names: []string{"used.example.test"}}}
	}
	checkMarker := filepath.Join(dir, "check_called")
	checkGossh := makeFakeGossh(t, checkMarker, "node01: RESULT|CHECK|node01|10.0.0.1|10.77.1.11|10.77.1.1|eth0|static|Rocky 8.10|/etc/f|")
	if err := run(runOpts{
		list:    listFile,
		check:   true,
		machine: true,
		remote:  remote.Options{GosshPath: checkGossh},
	}); err != nil {
		t.Fatalf("-machine -check 실패: %v", err)
	}
	if _, statErr := os.Stat(checkMarker); statErr != nil {
		t.Fatalf("-check 에서 gossh 가 실행되지 않았습니다: %v", statErr)
	}
}

// TestHelperMainDNS 는 실제 main() 의 종료 코드(3 vs 0)와 플래그 처리를 새 프로세스로 검증합니다.
func TestHelperMainDNS(t *testing.T) {
	if os.Getenv("IPC_DNS_HELPER") != "1" {
		t.Skip("helper only")
	}
	if srv := os.Getenv("IPC_TEST_DNS_SERVER"); srv != "" {
		defaultDNSOpts = dnscheck.Options{Servers: []string{srv}, Timeout: 250 * time.Millisecond}
	}
	args := []string{"ip-change-engine_os8"}
	if a := os.Getenv("IPC_DNS_ARGS"); a != "" {
		args = append(args, strings.Fields(a)...)
	}
	os.Args = args
	main()
	os.Exit(0)
}

func startTinyPTRServer(t *testing.T, answers map[string]string, dropQName string) string {
	t.Helper()
	addr, err := net.ResolveUDPAddr("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	go func() {
		buf := make([]byte, 2048)
		for {
			n, raddr, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if n < 12 {
				continue
			}
			id := binary.BigEndian.Uint16(buf[0:2])
			// QNAME 라벨 읽기
			off := 12
			var labels []string
			for off < n && buf[off] != 0 {
				l := int(buf[off])
				if off+1+l > n {
					break
				}
				labels = append(labels, string(buf[off+1:off+1+l]))
				off += 1 + l
			}
			if off+5 > n {
				continue
			}
			qRaw := buf[12 : off+5]
			qname := strings.ToLower(strings.Join(labels, "."))
			if qname == dropQName {
				continue
			}

			resp := make([]byte, 12)
			binary.BigEndian.PutUint16(resp[0:2], id)
			binary.BigEndian.PutUint16(resp[4:6], 1)
			ptr, ok := answers[qname]
			if !ok {
				binary.BigEndian.PutUint16(resp[2:4], 0x8183) // NXDOMAIN
				resp = append(resp, qRaw...)
			} else {
				binary.BigEndian.PutUint16(resp[2:4], 0x8180) // NOERROR
				binary.BigEndian.PutUint16(resp[6:8], 1)      // ANCOUNT=1
				resp = append(resp, qRaw...)
				// owner: pointer to 0x0C, TYPE=PTR(12), CLASS=IN(1), TTL=60
				var rdata []byte
				for _, lbl := range strings.Split(ptr, ".") {
					rdata = append(rdata, byte(len(lbl)))
					rdata = append(rdata, lbl...)
				}
				rdata = append(rdata, 0)
				rr := []byte{0xC0, 0x0C, 0x00, 0x0C, 0x00, 0x01, 0x00, 0x00, 0x00, 0x3C, byte(len(rdata) >> 8), byte(len(rdata))}
				resp = append(resp, rr...)
				resp = append(resp, rdata...)
			}
			_, _ = conn.WriteToUDP(resp, raddr)
		}
	}()
	return conn.LocalAddr().String()
}

func TestSubprocessMachineAndNonTTYExitCode3(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux 통합 서브프로세스 테스트")
	}
	srv := startTinyPTRServer(t, map[string]string{
		"11.1.77.10.in-addr.arpa": "existing.example.test",
	}, "12.1.77.10.in-addr.arpa")

	dir := t.TempDir()
	listFile := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(listFile, []byte("node01 10.77.1.11\nnode02 10.77.1.12\nnode03 10.77.1.13\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "called")
	gossh := makeFakeGossh(t, marker, "node01: RESULT|OK|node01|10.0.0.1|10.77.1.11|10.77.1.1|eth0|static|Rocky 8.10|/etc/f|BACKUP=1")

	runDNSProc := func(args string) (stdout, stderr string, code int) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperMainDNS$")
		cmd.Env = append(os.Environ(), "IPC_DNS_HELPER=1", "IPC_TEST_DNS_SERVER="+srv, "IPC_DNS_ARGS="+args)
		var so, se bytes.Buffer
		cmd.Stdout, cmd.Stderr = &so, &se
		err := cmd.Run()
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("실행 실패: %v", err)
		}
		return so.String(), se.String(), code
	}

	// 1. -machine (without -ignore-dns) -> exit 3, IPC_DNS lines only, gossh not called
	so, _, code := runDNSProc("-machine -gossh " + gossh + " " + listFile)
	if code != exitDNSConflict {
		t.Fatalf("-machine 종료 코드 = %d, 기대 %d (stdout=%q)", code, exitDNSConflict, so)
	}
	wantDNS := "IPC_DNS|node01|10.77.1.11|REGISTERED|existing.example.test\nIPC_DNS|node02|10.77.1.12|UNKNOWN|\n"
	if so != wantDNS {
		t.Errorf("-machine stdout:\n%s\nwant:\n%s", so, wantDNS)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("-machine 종료 코드 3 에서 gossh 가 실행되면 안 됩니다")
	}

	// 2. non-TTY human mode (without -ignore-dns) -> exit 3, warnings + stderr, gossh not called
	so, se, code := runDNSProc("-gossh " + gossh + " " + listFile)
	if code != exitDNSConflict {
		t.Fatalf("비대화형 종료 코드 = %d, 기대 %d", code, exitDNSConflict)
	}
	if !strings.Contains(so, "nslookup 10.77.1.11") || !strings.Contains(so, "확인 불가") {
		t.Errorf("비대화형 경고 출력 부족:\n%s", so)
	}
	if !strings.Contains(se, "-ignore-dns") {
		t.Errorf("비대화형 표준오류 안내 부족:\n%s", se)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("비대화형 중단 시 gossh 가 실행되면 안 됩니다")
	}

	// 3. -machine -ignore-dns -> IPC_DNS + IPC lines, gossh called
	so, _, _ = runDNSProc("-machine -ignore-dns -gossh " + gossh + " " + listFile)
	if !strings.Contains(so, "IPC_DNS|node01|10.77.1.11|REGISTERED|existing.example.test\n") ||
		!strings.Contains(so, "IPC|node01|OK|") {
		t.Errorf("-machine -ignore-dns 출력 확인 실패:\n%s", so)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("-machine -ignore-dns 에서 gossh 가 호출되지 않았습니다: %v", err)
	}
}
