//go:build acctonly

package main

// 같은 서버(BMC IP)는 어떻게 적어도 한 번만 처리하고 한 대로 센다.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func inputsOf(ts []Target) string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Input)
	}
	return strings.Join(out, " ")
}

func TestDedupeTargetNames(t *testing.T) {
	hosts := filepath.Join(t.TempDir(), "hosts")
	must(t, os.WriteFile(hosts, []byte("10.0.0.1 srv1-m srv1-m.lab.local alias-m\n10.0.0.2 srv1-m.other\n10.0.0.3 srv1.lab2-m\n"), 0o600))
	in := strings.Fields("10.0.0.1 srv1 SRV1-m srv1.lab.local srv1-m.LAB.local. alias srv1.other srv1.lab2 none NONE-m none. none.lab none-m.lab 10.0.0.1:8443 10.0.0.1:443")
	ts, err := resolveTargets(in, hosts)
	must(t, err)
	for i, want := range []string{"10.0.0.1", "10.0.0.1", "10.0.0.1", "10.0.0.1", "10.0.0.1", "10.0.0.1", "10.0.0.2", "10.0.0.3", "", "", "", "", "", "10.0.0.1", "10.0.0.1"} {
		if ts[i].IP != want || (want == "") != (ts[i].Err == StatusNoHostsEntry) {
			t.Errorf("%s: %+v, 기대 %q", in[i], ts[i], want)
		}
	}
	var out bytes.Buffer
	keep, dup := dedupeTargets(&out, ts)
	if got := inputsOf(keep); got != "10.0.0.1 srv1.other srv1.lab2 none none.lab 10.0.0.1:8443" || len(dup) != 9 {
		t.Errorf("%s / %s", got, inputsOf(dup))
	}
	if !strings.Contains(out.String(), "9줄을 뺐습니다: srv1(=10.0.0.1)") {
		t.Error(out.String())
	}
	out.Reset()
	if dedupeTargets(&out, keep); out.Len() != 0 {
		t.Error("중복이 없는데 안내", out.String())
	}
}

// 요약·대상 목록은 계정 칸이 아니라 서버 단위로 센다.
func TestReportCountsServers(t *testing.T) {
	var hs []*acctHost
	for _, x := range cronTargets(3) {
		for _, h := range newCreateHosts(x, []acctSpec{{User: "admin1", Role: "Administrator"}, {User: "ops1", Role: "Operator", Second: true}}) {
			h.Status = acctCreated
			hs = append(hs, h)
		}
	}
	var out bytes.Buffer
	writeAcctReport(&out, hs, 2, painter{})
	if s := out.String(); !strings.Contains(s, "[CREATED] 3대") || !strings.Contains(s, "외 1대") || strings.Count(s, "node00000") != 1 ||
		!strings.Contains(s, "node00000(admin1, ops1/Operator)") {
		t.Error(s)
	}
	out.Reset()
	for _, h := range hs {
		h.Status = acctNeedCreate
	}
	printAcctTargets(&out, hs, 2)
	if s := out.String(); strings.Count(s, "\n") != 3 || !strings.Contains(s, "외 1대") || !strings.Contains(s, "admin1 권한 Administrator, ops1 권한 Operator") {
		t.Error(s)
	}
}

// cron 은 같은 서버를 한 번만 확인하고, 다른 이름으로 남은 상태 행·todo 줄을 정리한다.
func TestCronProbesServerOnce(t *testing.T) {
	ts := cronTargets(2)
	ts = append(ts, Target{Input: "alias", Hostname: "alias", IP: ts[0].IP})
	dir := t.TempDir()
	must(t, saveAcctState(acctStatePath(dir), map[string]*acctState{"alias": {Host: "alias", Checked: "2026-12-01", Result: acctResLogin, IP: ts[0].IP}}))
	var n int64
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(cronRC(ts), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: okProbe(&n), CycleDays: 1, cancel: make(chan struct{})})
	must(t, err)
	if n != 2 || sum.Due != 2 {
		t.Errorf("확인 %d회 예정 %d", n, sum.Due)
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	if st["alias"] != nil || st["node00000"] == nil || st["node00000"].Result != acctResOK {
		t.Errorf("%+v", st)
	}
}

// 조치(fix)는 todo 에 같은 서버가 두 이름으로 있어도 한 번만 하고, 다른 이름의 줄도 남기지 않는다.
func TestFixServerOnce(t *testing.T) {
	c1 := fixMockNoU1(t)
	rc, env, dir := fixSetup(t, c1.URL())
	alias := rc.Targets[0]
	alias.Input, alias.Hostname = "alias", "alias:"+alias.Port
	rc.Targets = append(rc.Targets, alias)
	todo := filepath.Join(dir, acctTodoName)
	must(t, os.WriteFile(todo, []byte(inputOf(c1)+"\t127.0.0.1\t"+acctResNoU1+"\t-\nalias\t127.0.0.1\t"+acctResNoU1+"\t-\n"), 0o600))
	must(t, saveAcctState(acctStatePath(dir), map[string]*acctState{"alias": {Host: "alias", Checked: "2026-12-01", Result: acctResNoU1}}))
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{yes: true}, dir, fixPr(t, "", &out))
	must(t, err)
	if len(res.Rows) != 1 || res.Rows[0].Result != fixResOK || !strings.Contains(out.String(), "조치 대상: 1대") {
		t.Errorf("%+v\n%s", res.Rows, out.String())
	}
	if b, _ := os.ReadFile(todo); strings.Contains(string(b), "alias") {
		t.Errorf("todo: %s", b)
	}
}

// 2번째 칸은 hostname 이고 접속 대상은 바꾸지 않는다. 없으면 hosts 파일에서만 찾는다.
func TestNameTargets(t *testing.T) {
	d := t.TempDir()
	hosts, user := filepath.Join(d, "hosts"), filepath.Join(d, "user.txt")
	must(t, os.WriteFile(hosts, []byte("10.0.1.1 web1\n10.0.2.1 bmc1 web1-m\n10.0.2.2 web2-m.lab\n10.0.2.3 plain3\n"), 0o600))
	must(t, os.WriteFile(user, []byte("web1-m front1\n10.0.2.9 app9\n"), 0o600))
	in := []string{"web1-m", "10.0.2.1", "10.0.2.2:8443", "10.0.2.3", "10.0.2.8", "10.0.2.9", "none-m web9", "none2 web9"}
	ts, err := resolveTargets(in, hosts)
	must(t, err)
	// 저장한 답: front1·web9 는 호스트 이름, app9 는 태그
	c := &colReader{path: filepath.Join(d, "state", colAnswerName)}
	must(t, c.save("front1", "host"))
	must(t, c.save("app9", "tag"))
	must(t, c.save("WEB9", "host"))
	nameTargets(ts, hosts, user, c)
	for i, want := range []string{"front1 10.0.2.1", "web1 10.0.2.1", "web2.lab:8443 10.0.2.2", "plain3 10.0.2.3", "10.0.2.8 10.0.2.8", "10.0.2.9 10.0.2.9", "web9 ", "web9 "} {
		if got := ts[i].Hostname + " " + ts[i].IP; got != want {
			t.Errorf("%s: %q, 기대 %q", in[i], got, want)
		}
	}
	// 같은 hostname 을 적었어도 찾는 이름이 다르면 다른 서버. 뒤에 적은 hostname 은 이어받는다.
	keep, dup := dedupeTargets(&bytes.Buffer{}, append(ts, Target{Input: "x", Hostname: "x", IP: "10.0.2.8", Tag: "x"}))
	if len(dup) != 2 || len(keep) != 7 || keep[3].Input != "10.0.2.8" || keep[3].Hostname != "x" || keep[3].ListLine() != "10.0.2.8 x" {
		t.Errorf("%+v / %+v", keep, dup)
	}
	// 서버별 관리자(host:bmc1)는 IP·hostname 으로 적은 재실행 목록에서도 찾는다.
	fb := &fallbackCreds{hosts: func() map[string]fallbackAcct { return map[string]fallbackAcct{"bmc1": {}} }}
	re := []Target{{Input: "10.0.2.1", Hostname: "10.0.2.1", IP: "10.0.2.1", Tag: "front1"}}
	nameTargets(re, hosts, "", nil)
	if !fb.forTarget(re[0]).hostSet() {
		t.Error("서버별 관리자를 찾지 못함", re[0].keys())
	}
	// 결과 행: 찾지 못한 이름을 detail 에 남긴다
	h := &acctHost{Target: ts[6], Status: StatusNoHostsEntry}
	if r := h.row(); r[0] != "web9" || r[8] != noHostsDetail+"none-m" {
		t.Error(r)
	}
}

// 재실행 목록(account_retry.txt)에도 hostname 이 남는다.
func TestRetryKeepsHostname(t *testing.T) {
	d := t.TempDir()
	h := &acctHost{Target: Target{Input: "10.0.0.1", Hostname: "web1", IP: "10.0.0.1", Tag: "web1"}, Status: StatusTimeout}
	var out bytes.Buffer
	printCreateTail(&out, d, [][]*acctHost{{h}}, true, "/tmp/h1")
	if !strings.Contains(out.String(), " -hosts '/tmp/h1' -verify") && !strings.Contains(out.String(), " -hosts /tmp/h1 -verify") {
		t.Error(out.String())
	}
	if got := readFileT(t, filepath.Join(d, acctRetryFile)); got != "10.0.0.1 web1\n" {
		t.Errorf("%q", got)
	}
}
