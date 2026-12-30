// newhost_lookup_test.go - hostname 만 붙여넣기: ipinfo 출력 해석, NIC MAC 채우기, 원격 스크립트 문법, 화면 흐름.
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewhostParseBareHost(t *testing.T) {
	for _, c := range []struct{ in, host, tpl string }{{"svr001", "svr001", ""}, {" svr001  A ", "svr001", "A"}} {
		if r := nhParseLine(c.in); r.Err != "" || !r.Lookup || r.Host != c.host || r.Tpl != c.tpl {
			t.Errorf("%q: %+v", c.in, r)
		}
	}
	for _, in := range []string{"10.0.0.1", "aa:bb:cc:dd:ee:01", "svr001 10.0.0.1", "svr001 aa:bb:cc:dd:ee:01"} {
		if r := nhParseLine(in); r.Err == "" || r.Lookup {
			t.Errorf("%q 는 오류여야 함: %+v", in, r)
		}
	}
}

func TestNewhostParseIPInfo(t *testing.T) {
	out := "svr001 10.0.0.1 AA:BB:CC:DD:EE:01\nsvr002 10.0.0.2 [NO_DHCP]\nsvr003 10.0.0.3 [NO_DHCP_FILE]\nsvr004 - [DNS_FAIL]\n"
	r := parseIPInfo(out, []string{"svr001", "svr002", "svr003", "svr004", "svr005"})
	if r[0].Kind != nhFromDHCP || r[0].MAC != "aa:bb:cc:dd:ee:01" || r[0].Unreg {
		t.Errorf("등록: %+v", r[0])
	}
	if !r[1].Unreg || r[1].IP != "10.0.0.2" || r[1].MAC != "" || !r[2].Unreg || r[2].Note == "" {
		t.Errorf("미등록: %+v %+v", r[1], r[2])
	}
	if r[3].Unreg || r[3].Note != "DNS 조회 실패" || r[4].Kind != nhFailed || r[4].Note != "ipinfo 결과에 없음" {
		t.Errorf("실패: %+v %+v", r[3], r[4])
	}

	a := r[1]
	applyNIC(&a, []string{"==NIC 10.0.0.2 bond0 ens1f0 AA:BB:CC:00:00:02", "==DONE"}, "")
	if a.Kind != nhFromNIC || a.MAC != "aa:bb:cc:00:00:02" || a.NIC != "bond0 → ens1f0" {
		t.Errorf("NIC: %+v", a)
	}
	z := r[1]
	applyNIC(&z, []string{"==NIC 10.0.0.2 tun0 tun0 00:00:00:00:00:00"}, "")
	if z.MAC != "" || z.Kind != nhFailed {
		t.Errorf("0 MAC: %+v", z)
	}
	b := r[1]
	applyNIC(&b, []string{"==DONE"}, "")
	if b.MAC != "" || !strings.Contains(b.Note, "NIC 이 없음") {
		t.Errorf("NIC 없음: %+v", b)
	}
	c := r[1]
	applyNIC(&c, nil, "SSH 접속 실패: timeout")
	if c.Note != "SSH 접속 실패: timeout" {
		t.Errorf("접속 실패: %+v", c)
	}
}

// 원격 스크립트가 bash 문법에 맞고, 가짜 ip 명령으로 그 IP 의 인터페이스 MAC 을 출력한다 (lo 의 /sys 사용)
func TestNewhostNICScript(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "ip"), []byte("#!/bin/sh\necho '1: lo    inet 10.9.9.9/24 brd 10.9.9.255 scope global lo'\n"), 0755)
	c := exec.Command("bash", "-c", nhNICScript([]string{"10.9.9.1", "10.9.9.9"}))
	c.Env = append(os.Environ(), "PATH="+d+":"+os.Getenv("PATH"))
	out, err := c.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "==NIC 10.9.9.9 lo lo 00:00:00:00:00:00") || !strings.Contains(string(out), "==DONE") {
		t.Fatalf("%v:\n%s", err, out)
	}
}

// ipinfo(가짜) + gossh(가짜) 를 실제로 실행: 미등록 서버만 gossh 로 조사
func TestNewhostLookupExec(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "ipinfo"), []byte("#!/bin/sh\n[ \"$1 $2\" = '-mac -w' ] || exit 2\necho 'svr001 10.0.0.1 aa:bb:cc:dd:ee:01'\necho 'svr002 10.0.0.2 [NO_DHCP]'\nexit 1\n"), 0755)
	os.WriteFile(filepath.Join(d, "gossh"), []byte("#!/bin/sh\ncat \"$4\" > "+d+"/targets\necho 'svr002: ==NIC 10.0.0.2 eth0 eth0 aa:bb:cc:dd:ee:02'\necho 'svr002: ==DONE'\n"), 0755)
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	old := os6_mgmt
	t.Cleanup(func() { os6_mgmt = old })
	os6_mgmt = ""
	r, err := lookupNewhosts([]string{"svr001", "svr002"})
	if err != nil {
		t.Fatal(err)
	}
	if r[0].Kind != nhFromDHCP || r[1].Kind != nhFromNIC || r[1].MAC != "aa:bb:cc:dd:ee:02" || !r[1].Unreg {
		t.Fatalf("%+v", r)
	}
	if b, _ := os.ReadFile(d + "/targets"); string(b) != "svr002\n" {
		t.Fatalf("gossh 대상: %q", b)
	}
}

func nhFakeLookup(t *testing.T, res map[string]nhFound) {
	old := newhostLookup
	t.Cleanup(func() { newhostLookup = old })
	newhostLookup = func(hosts []string) ([]nhFound, error) {
		out := make([]nhFound, len(hosts))
		for i, h := range hosts {
			x, ok := res[h]
			if !ok {
				x = nhFound{Kind: nhFailed, Note: "DNS 조회 실패"}
			}
			x.Host = h
			out[i] = x
		}
		return out, nil
	}
}

// hostname 만 → 조사 → 결과 화면 → 추천 템플릿 → 미리보기 → 저장
func TestNewhostFlowLookup(t *testing.T) {
	h := nhSetup(t, "alice")
	os.WriteFile(filepath.Join(h.awx, "old.txt"), []byte("tmp tmp sec svr000 10.0.0.9 aa:bb:cc:dd:ee:09 bond sda sda5 500 8.10 uefi\n"), 0644)
	nhFakeLookup(t, map[string]nhFound{
		"svr001": {IP: "10.0.0.1", MAC: "aa:bb:cc:dd:ee:01", Kind: nhFromDHCP},
		"svr002": {IP: "10.0.0.2", MAC: "aa:bb:cc:dd:ee:02", Kind: nhFromNIC, Unreg: true, NIC: "eth0"},
	})
	h.keys("w2")
	n := h.n()
	h.keys("svr001\rsvr002\rsvr404\r\r")
	h.waitStep(nhFoundAsk)
	f := h.frame()
	for _, s := range []string{"DHCP 에 등록되지 않았습니다 — 1대", "svr002 10.0.0.2 aa:bb:cc:dd:ee:02", "NIC eth0", "DHCP 에 등록된 서버 1대", "svr001 10.0.0.1 aa:bb:cc:dd:ee:01", "svr404  DNS 조회 실패"} {
		if !strings.Contains(f, s) {
			t.Errorf("결과 화면에 %q 없음:\n%s", s, f)
		}
	}
	h.keys("\r") // 실패 줄이 있으면 붙여넣기로
	if n.step != nhPaste || !n.msgErr || len(n.badRows()) != 1 {
		t.Fatalf("step=%d msg=%q", n.step, n.msg)
	}
	h.keys("d 3\r\r") // 지우고 다시 끝내기 — 이미 채운 줄은 다시 조사하지 않음
	if n.step != nhAssign {
		t.Fatalf("step=%d msg=%q", n.step, n.msg)
	}
	for _, r := range n.rows {
		if v := n.eff(r); v.Src != nhSrcRec || v.From != "svr000" {
			t.Errorf("추천: %s %+v", r.Host, v)
		}
	}
	h.keys("\r")
	h.waitStep(nhPreview)
	h.keys("y")
	b, _ := os.ReadFile(filepath.Join(h.awx, "alice.txt"))
	want := "tmp tmp sec svr001 10.0.0.1 aa:bb:cc:dd:ee:01 bond sda sda5 500 8.10 uefi\ntmp tmp sec svr002 10.0.0.2 aa:bb:cc:dd:ee:02 bond sda sda5 500 8.10 uefi\n"
	if string(b) != want {
		t.Fatalf("저장:\n%q", b)
	}
}
