package main

// 화면·저장 파일의 대수와 줄은 계정 행이 아니라 서버(IP) 단위여야 한다.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func groupOf(tb *table, g int) []row { return itemOf(tb, serverGroups[g].key).rows }

func itemOf(tb *table, key string) item {
	for _, it := range items(tb.rows, "") {
		if it.key == key {
			return it
		}
	}
	return item{}
}

func hostsOf(rows []row) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.host)
	}
	return strings.Join(out, " ")
}

// 계정이 여럿이어도 목록·머리줄·저장 파일은 서버당 한 줄이고, 해당하는 분류마다 한 번씩 나온다. 상세에는 원래 행이 모두 나온다.
func TestOneLinePerServer(t *testing.T) {
	tb := rrTable(t, rrLine("a", "u1", "PRESENT"), rrLine("a", "u2", "NEED_CREATE"),
		rrLine("b", "u1", "TIMEOUT"), rrLine("b", "u2", "REJECTED"),
		rrLine("c", "u1", "CREATED"), rrLine("c", "u2", "PRESENT"), rrLine("c", "root", "NO_ADMIN"))
	for key, want := range map[string]string{keyAll: "a b c", keyProblem: "a b c", catKey(catOK): "a c", catKey(catFail): "b c",
		catKey(catConn): "b", "PRESENT": "a c", "NEED_CREATE": "a"} {
		if got := hostsOf(itemOf(tb, key).rows); got != want {
			t.Errorf("%s: %s, 기대 %s", key, got, want)
		}
	}
	all := itemOf(tb, keyAll).rows
	for i, want := range []string{"user1=OK user2=NEED_CREATE", "user1=TIMEOUT user2=REJECTED", "user1=OK user2=OK root=NO_ADMIN"} {
		if all[i].result != want {
			t.Errorf("%q, 기대 %q", all[i].result, want)
		}
	}
	d := t.TempDir()
	s := newState(tb, d)
	if out := strings.Join(s.render(120, 30), "\n"); !strings.Contains(out, "전체 3대") || !strings.Contains(out, "문제 3대") || !strings.Contains(out, "정상 0대") {
		t.Error(out)
	}
	s.sel, s.right = keyAll, true
	s.key(tuiKey{k: tkEnter})
	if out := strings.Join(s.render(120, 30), "\n"); !strings.Contains(out, "PRESENT") || !strings.Contains(out, "NEED_CREATE") {
		t.Error("상세에 원래 행이 없음", out)
	}
	s.key(tuiKey{k: tkEsc})
	s.key(tuiKey{k: tkRune, r: 's'})
	b, _ := os.ReadFile(filepath.Join(d, "account_result_전체.tsv"))
	if strings.Count(string(b), "\n") != 4 || strings.Count(string(b), rrIP("a")+"\t") != 1 || !strings.Contains(s.msg, "(3대)") {
		t.Errorf("%s\n%s", b, s.msg)
	}
	s.key(tuiKey{k: tkRune, r: 'S'})
	for f, n := range map[string]int{"정상전체.tsv": 3, "summary.tsv": 3} {
		if b, _ := os.ReadFile(filepath.Join(d, "auth_info_out", f)); strings.Count(string(b), "\n") != n {
			t.Errorf("%s: %s", f, b)
		}
	}
}

// 같은 서버를 IP·이름·이름-m·대소문자·FQDN·다른 이름으로 적어도 IP 가 같으면 1대, IP 가 다르면 이름이 비슷해도 따로 센다.
func TestSameServerNames(t *testing.T) {
	l := func(host, ip, res string) string { return host + "\t" + ip + "\tv\tm\tu1\t" + res + "\t-" }
	for _, tc := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"같은 IP", []string{l("srv1", "10.1.0.1", "TIMEOUT"), l("10.1.0.1", "10.1.0.1", "TIMEOUT"), l("SRV1-m", "10.1.0.1", "TIMEOUT"),
			l("srv1.lab.local", "10.1.0.1", "TIMEOUT"), l("alias", "10.1.0.1", "TIMEOUT")}, "srv1"},
		{"IP 다름", []string{l("srv1", "10.1.0.1", "TIMEOUT"), l("srv1.other", "10.1.0.2", "TIMEOUT"), l("SRV1", "10.1.0.3", "TIMEOUT")}, "srv1 srv1.other SRV1"},
		{"이름 같고 IP 다름", []string{l("srv1", "10.1.0.1", "TIMEOUT"), l("srv1", "10.1.0.2", "TIMEOUT")}, "srv1 srv1|10.1.0.2|"},
		{"IP 없음", []string{l("srv2", "-", "NO_HOSTS_ENTRY"), l("SRV2-m", "-", "NO_HOSTS_ENTRY"), l("srv2.", "-", "NO_HOSTS_ENTRY"),
			l("srv2.lab", "-", "NO_HOSTS_ENTRY"), l("srv2-m.LAB.", "-", "NO_HOSTS_ENTRY")}, "srv2 srv2.lab"},
		{"한쪽만 IP", []string{l("Srv3-m", "-", "NO_HOSTS_ENTRY"), l("srv3", "10.1.0.9", "TIMEOUT")}, "Srv3-m"},
		{"포트", []string{l("10.1.0.1:8443", "10.1.0.1", "TIMEOUT"), l("10.1.0.1:9443", "10.1.0.1", "TIMEOUT"), l("10.1.0.1:443", "10.1.0.1", "TIMEOUT"),
			l("10.1.0.1", "10.1.0.1", "TIMEOUT")}, "10.1.0.1:8443 10.1.0.1:9443 10.1.0.1:443"},
		{"IPv6", []string{l("fd00::1", "fd00::1", "TIMEOUT"), l("x", "fd00:0:0::1", "TIMEOUT")}, "fd00::1"},
	} {
		tb := rrTable(t, tc.lines...)
		if got := len(itemOf(tb, keyAll).rows); got != len(strings.Fields(tc.want)) {
			t.Errorf("%s: %d대, 기대 %q", tc.name, got, tc.want)
		}
		if got := strings.Join(rerunTargets(tb.rows, itemOf(tb, keyAll).rows), " "); got != tc.want {
			t.Errorf("%s 대상: %q, 기대 %q", tc.name, got, tc.want)
		}
	}
	// hosts 에 없는 같은 IP 의 포트별 서버는 관리 IP 칸과 재실행 목록에서 포트로 구분된다.
	pt := rrTable(t, l("10.1.0.1:8443", "10.1.0.1", "TIMEOUT"), l("10.1.0.1:9443", "10.1.0.1", "TIMEOUT"), l("10.1.0.1", "10.1.0.1", "TIMEOUT"))
	all := itemOf(pt, keyAll).rows
	if got := all[0].ip + " " + all[1].ip + " " + all[2].ip; got != "10.1.0.1:8443 10.1.0.1:9443 10.1.0.1" {
		t.Error(got)
	}
	if got := strings.Join(targetLines(pt.rows, rerunTargets(pt.rows, all)), " "); got != "10.1.0.1:8443 10.1.0.1:9443 10.1.0.1" {
		t.Error(got)
	}
	// 다시 실행한 결과는 다른 이름으로 적힌 행까지 바꾼다.
	tb := rrTable(t, l("srv1", "10.1.0.1", "TIMEOUT"), l("alias", "10.1.0.1", "TIMEOUT"))
	m, err := mergeTable(tb, rrTable(t, l("srv1", "10.1.0.1", "CREATED")))
	if err != nil || len(m.rows) != 1 || m.rows[0].result != "CREATED" {
		t.Fatal(err, m)
	}
}
