package main

// hostname·서비스 IP·관리 IP 표시와 hosts 파일 선택 (DNS 는 쓰지 않는다).

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const testHosts = "# 주석\n10.0.1.1 web1 web1.lab\n10.0.2.1\tweb1-m web1-m.lab\n10.0.1.2 web2\n10.0.2.2 bmc2 WEB2-m\n10.0.2.3 db3-m.lab # x\n"

var esc = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func withHosts(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "myhosts")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := useHosts(p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hosts = hostsTable{} })
	return p
}

func hostRow(host, ip, account, res, detail string) string {
	return strings.Join([]string{host, ip, "hpe", "DL360", account, res, detail}, "\t")
}

func TestThreeNames(t *testing.T) {
	withHosts(t, testHosts)
	tb := rrTable(t,
		hostRow("web1", "10.0.2.1", "u1", "TIMEOUT", "-"),
		hostRow("10.0.2.2", "10.0.2.2", "u1", "TIMEOUT", "-"),
		hostRow("10.0.2.3:8443", "10.0.2.3", "u1", "TIMEOUT", "-"),
		hostRow("10.0.2.9", "10.0.2.9", "u1", "TIMEOUT", "-"),
		hostRow("10.0.2.9:8443", "10.0.2.9", "u1", "TIMEOUT", "-"),
		hostRow("[fd00::9]:8443", "fd00::9", "u1", "TIMEOUT", "-"),
		hostRow("app5", "10.0.2.5", "u1", "TIMEOUT", "-"),
		hostRow("web7", "-", "u1", "NO_HOSTS_ENTRY", noHostsDetail+"bmc7-m"),
		hostRow("web8", "-", "u1", "NO_HOSTS_ENTRY", "-"))
	all := itemOf(tb, keyAll).rows
	want := []string{"web1 10.0.1.1 10.0.2.1", "WEB2 10.0.1.2 10.0.2.2", "db3.lab:8443 - 10.0.2.3", "- - 10.0.2.9", "- - 10.0.2.9:8443", "- - [fd00::9]:8443", "app5 - 10.0.2.5", "web7 - -", "web8 - -"}
	// 재실행 목록: "접속대상 hostname". 접속대상은 실제로 접속한 BMC
	lines := []string{"10.0.2.1 web1", "10.0.2.2 WEB2", "10.0.2.3:8443 db3.lab", "10.0.2.9", "10.0.2.9:8443", "[fd00::9]:8443", "10.0.2.5 app5", "bmc7-m web7", "web8"}
	var targets []string
	for i, r := range all {
		if got := r.host + " " + r.svc + " " + r.ip; got != want[i] {
			t.Errorf("%q, 기대 %q", got, want[i])
		}
		targets = append(targets, r.srv)
	}
	if got := strings.Join(targetLines(tb.rows, targets), "|"); got != strings.Join(lines, "|") {
		t.Error(got)
	}
	for q, n := range map[string]int{"WEB2": 1, "10.0.1.2": 1, "10.0.2.2": 1, "10.0.1": 2, "없음x": 0} {
		if got := len(items(tb.rows, q)[0].rows); got != n {
			t.Errorf("검색 %q: %d대, 기대 %d", q, got, n)
		}
	}
	if s := targetTable(tb.rows, targets); !strings.Contains(s, "대상 9대") || !strings.Contains(s, "외 4대") ||
		strings.Join(strings.Fields(strings.Split(s, "\n")[2]), " ") != "web1 10.0.1.1 10.0.2.1" {
		t.Error(s)
	}

	d := t.TempDir()
	s := newState(tb, d)
	s.sel, s.right = keyAll, true
	// 80칸: hostname·서비스 IP·관리 IP 가 모두 보이고 벤더·상세는 없음. 잘린 상태는 맨 아래 줄에.
	out := s.render(80, 30)
	screen := esc.ReplaceAllString(strings.Join(out, "\n"), "")
	for _, x := range []string{"web1", "10.0.1.1", "10.0.2.1", "user1 시간 초과"} {
		if !strings.Contains(screen, x) {
			t.Errorf("80칸에 %q 없음\n%s", x, screen)
		}
	}
	if strings.Contains(screen, "DL360") {
		t.Error(screen)
	}
	if out := strings.Join(s.render(160, 30), "\n"); !strings.Contains(out, "DL360") {
		t.Error("넓은 창에 모델 없음")
	}
	s.key(tuiKey{k: tkEnter})
	if out := strings.Join(s.render(100, 30), "\n"); !strings.Contains(out, "서비스 IP   : 10.0.1.1") || !strings.Contains(out, "관리 IP     : 10.0.2.1") {
		t.Error(out)
	}
	s.key(tuiKey{k: tkEsc})
	s.key(tuiKey{k: tkRune, r: 'S'})
	b, _ := os.ReadFile(filepath.Join(d, "auth_info_out", "summary.tsv"))
	if !strings.HasPrefix(string(b), "web1\t10.0.1.1\t10.0.2.1\t[") || !strings.Contains(string(b), "\n-\t-\t10.0.2.9\t[") {
		t.Errorf("%s", b)
	}
	s.key(tuiKey{k: tkRune, r: 's'})
	if b, _ := os.ReadFile(filepath.Join(d, "account_result_전체.tsv")); !strings.HasPrefix(string(b), "hostname\tservice_ip\tmgmt_ip\tstatus\tdetail\nweb1\t10.0.1.1\t10.0.2.1\tuser1=TIMEOUT\t") {
		t.Errorf("%s", b)
	}
}

// 상태가 잘리는 좁은 창에서는 고른 서버의 상태를 맨 아래 줄에 보인다.
func TestNarrowStatusLine(t *testing.T) {
	withHosts(t, "192.168.100.101 longhost0001\n192.168.200.101 longhost0001-m\n")
	tb := rrTable(t, hostRow("longhost0001", "192.168.200.101", "u1", "PRESENT", "-"), hostRow("longhost0001", "192.168.200.101", "u2", "NEED_CREATE", "-"))
	s := newState(tb, t.TempDir())
	s.sel = keyAll
	out := esc.ReplaceAllString(strings.Join(s.render(80, 24), "\n"), "")
	if !strings.Contains(out, "→ longhost0001  user1 정상 · user2 생성 필요") || !strings.Contains(out, "192.168.100.101") || !strings.Contains(out, "192.168.200.101") {
		t.Error(out)
	}
}

// 다시 실행한 결과에서 이름·IP 가 새로 알려져도 같은 서버로 이어지고, 이름만 같은 다른 서버와 섞이지 않는다.
func TestRerunKeepsServer(t *testing.T) {
	withHosts(t, testHosts)
	tb := rrTable(t, hostRow("10.0.2.2", "10.0.2.2", "u1", "TIMEOUT", "-"), hostRow("web7", "-", "u1", "NO_HOSTS_ENTRY", noHostsDetail+"bmc7-m"),
		hostRow("rack", "10.0.3.1", "u1", "TIMEOUT", "-"), hostRow("rack", "10.0.3.2", "u1", "TIMEOUT", "-"))
	var files []string
	j, calls := rrJob(t, tb, func(n int, _ []string) string {
		if n == 1 {
			return rrHead + hostRow("WEB2", "10.0.2.2", "u1", "CREATED", "-") + "\n" + hostRow("web7", "10.0.2.7", "u1", "CREATED", "-") + "\n" +
				hostRow("rack", "10.0.3.2", "u1", "CREATED", "-") + "\n" + hostRow("rack", "10.0.3.1", "u1", "TIMEOUT", "-")
		}
		return rrHead + hostRow("rack", "10.0.3.1", "u1", "CREATED", "-")
	})
	run := j.run
	j.run = func(f string) error {
		b, _ := os.ReadFile(f)
		files = append(files, string(b))
		return run(f)
	}
	j.loop(rerunTargets(tb.rows, itemOf(tb, keyAll).rows))
	if len(*calls) != 2 || files[0] != "10.0.2.2 WEB2\nbmc7-m web7\n10.0.3.1 rack\n10.0.3.2 rack\n" || files[1] != "10.0.3.1 rack\n" {
		t.Fatalf("%q", files)
	}
	if len(j.t.rows) != 4 || len(doneHosts(j.t.rows)) != 4 {
		t.Fatal(j.t.rows)
	}
}

func TestUseHosts(t *testing.T) {
	p := withHosts(t, testHosts)
	if a := hostsArgs(); len(a) != 2 || a[0] != "-hosts" || a[1] != p || !strings.Contains(targetTable(nil, nil), p) {
		t.Error(a)
	}
	if err := useHosts(filepath.Join(t.TempDir(), "none")); err == nil || hosts.path != p {
		t.Error("없는 파일인데 바뀜", err)
	}
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(filepath.Dir(p))
	if err := useHosts("myhosts"); err != nil || !filepath.IsAbs(hosts.path) {
		t.Error(err, hosts.path)
	}
	if err := useHosts(defaultHosts); err != nil || hostsArgs() != nil {
		t.Error(err)
	}
	if err := run([]string{"-hosts", filepath.Join(t.TempDir(), "none"), "-w", "x"}); err == nil || !strings.Contains(err.Error(), "hosts 파일") {
		t.Error(err)
	}
}
