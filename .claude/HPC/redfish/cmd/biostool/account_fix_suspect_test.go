//go:build acctonly

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// user1 비밀번호를 잘못 저장한 채 fix 를 돌리면 모든 서버가 틀린 값으로 바뀌던 문제의 회귀 시험.

// fixSuspectFleet 은 user1 비밀번호가 다른 서버 bad 대와 user1 이 없는 서버 none 대입니다.
func fixSuspectFleet(t *testing.T, bad, none int) (all []*mockbmc.Server, urls []string) {
	for i := 0; i < bad; i++ {
		all = append(all, fixMockBadU1(t))
	}
	for i := 0; i < none; i++ {
		all = append(all, fixMockNoU1(t))
	}
	for _, s := range all {
		urls = append(urls, s.URL())
	}
	return all, urls
}

func fixWrites(ss []*mockbmc.Server) (n int) {
	for _, s := range ss {
		n += s.Writes()
	}
	return n
}

// fixSeedOK 는 상태 파일에 "전에 정상" 으로 s 를 적습니다.
func fixSeedOK(t *testing.T, dir string, ss ...*mockbmc.Server) {
	t.Helper()
	m := map[string]*acctState{}
	for _, s := range ss {
		k := normalizeAcctKey(inputOf(s))
		m[k] = &acctState{Host: k, Checked: "2026-12-20", Result: acctResOK, IP: "127.0.0.1"}
	}
	must(t, saveAcctState(acctStatePath(dir), m))
}

func fixMockOK(t *testing.T) *mockbmc.Server {
	return acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed(user2Pass, true)})
}

const fixWarnText = "비밀번호(pass.enc)가 틀렸을 수 있습니다"

func TestFixSuspectBlocksWrites(t *testing.T) {
	for _, c := range []struct {
		name, input string
		af          accountFlags
	}{
		{"y 로 답함", "y\ny\n", accountFlags{}},
		{"-y", "", accountFlags{yes: true}},
		{"다른 수", "2\n4\n", accountFlags{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ss, urls := fixSuspectFleet(t, 3, 1)
			rc, env, dir := fixSetup(t, urls...)
			rc.Conf.AuthFailStop = 3
			var out bytes.Buffer
			af := c.af
			res, err := runAccountFixLoop(rc, env, &af, dir, fixPr(t, c.input, &out))
			must(t, err)
			if n := fixWrites(ss); n != 0 {
				t.Errorf("의심되는데 쓰기 %d건\n%s", n, out.String())
			}
			if !strings.Contains(out.String(), fixWarnText) {
				t.Errorf("경고 없음:\n%s", out.String())
			}
			if n := res.Count(fixResHold); n != 3 {
				t.Errorf("보류 %d대 (기대 3)", n)
			}
			todo := readFileT(t, filepath.Join(dir, acctTodoName))
			for _, s := range ss {
				if !strings.Contains(todo, inputOf(s)) {
					t.Errorf("todo 에서 빠짐: %s", inputOf(s))
				}
			}
		})
	}
}

func TestFixSuspectCountProceeds(t *testing.T) {
	ss, urls := fixSuspectFleet(t, 3, 1)
	rc, env, dir := fixSetup(t, urls...)
	rc.Conf.AuthFailStop = 3
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{}, dir, fixPr(t, "1\n3\n", &out))
	must(t, err)
	if n := res.Count(fixResOK); n != 4 {
		t.Fatalf("성공 %d대 (기대 4)\n%s", n, out.String())
	}
	for _, s := range ss {
		if a, _ := findMockAcct(s, testUser); a.Password != testPass {
			t.Errorf("user1 이 설정값이 아님")
		}
	}
}

// 전에 정상이던 서버에 지금도 로그인되면 비밀번호는 맞으므로 평소처럼 [y/N]·-y 로 진행한다.
func TestFixCanaryLoginClearsSuspect(t *testing.T) {
	_, urls := fixSuspectFleet(t, 3, 1)
	rc, env, dir := fixSetup(t, urls...)
	rc.Conf.AuthFailStop = 3
	canary := fixMockOK(t)
	fixSeedOK(t, dir, canary)
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{yes: true}, dir, fixPr(t, "", &out))
	must(t, err)
	if n := res.Count(fixResOK); n != 4 || strings.Contains(out.String(), fixWarnText) {
		t.Fatalf("성공 %d대 (기대 4)\n%s", n, out.String())
	}
	if n := canary.Writes(); n != 0 {
		t.Errorf("확인용 서버에 쓰기 %d건", n)
	}
}

// 거부가 3대보다 적어도, 전에 정상이던 서버가 모두 거부하면 멈춘다 (auth_fail_stop=0 이어도).
func TestFixCanaryRejectSuspectsFewHosts(t *testing.T) {
	for _, stop := range []int{3, 0} {
		ss, urls := fixSuspectFleet(t, 1, 0)
		rc, env, dir := fixSetup(t, urls...)
		rc.Conf.AuthFailStop = stop
		fixSeedOK(t, dir, fixMockBadU1(t), fixMockBadU1(t))
		var out bytes.Buffer
		res, err := runAccountFix(rc, env, &accountFlags{yes: true}, dir, fixPr(t, "", &out))
		must(t, err)
		if fixWrites(ss) != 0 || res.Count(fixResHold) != 1 || !strings.Contains(out.String(), fixWarnText) {
			t.Errorf("auth_fail_stop=%d: 쓰기 %d건\n%s", stop, fixWrites(ss), out.String())
		}
	}
}

// 같은 목록에 user1 로 로그인되는 서버가 있으면 의심하지 않는다.
func TestFixLoggedInHostClearsSuspect(t *testing.T) {
	_, urls := fixSuspectFleet(t, 3, 0)
	rc, env, dir := fixSetup(t, append(urls, fixMockNoU2(t).URL())...)
	rc.Conf.AuthFailStop = 3
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{}, dir, fixPr(t, "y\ny\n", &out))
	must(t, err)
	if n := res.Count(fixResOK); n != 4 {
		t.Fatalf("성공 %d대 (기대 4)\n%s", n, out.String())
	}
}
