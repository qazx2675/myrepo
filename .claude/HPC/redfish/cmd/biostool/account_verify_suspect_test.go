//go:build acctonly

package main

import (
	"bytes"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// user1 비밀번호를 잘못 저장한 채 access 의 생성 질문에 y 하면, user1 이 없는 서버에 틀린 비밀번호로 계정이 생기던 문제의 회귀 시험.
// (그 서버에 로그인이 되므로 다음 account create 의 의심 경고까지 풀린다)

func verifySuspectRun(t *testing.T, input, toolDir string, stop int, noPrompt bool, ss ...*mockbmc.Server) string {
	t.Helper()
	var urls []string
	for _, s := range ss {
		urls = append(urls, s.URL())
	}
	rc := u1OnlyRC(t, urls...)
	rc.Conf.AuthFailStop = stop
	af := &accountFlags{stdinOK: true, listMax: 20, defaultNo: true, noPrompt: noPrompt, toolDir: toolDir}
	var buf bytes.Buffer
	must(t, runAccountVerify(rc, u1OnlyEnv(t), af, t.TempDir(), 4, painter{}, feedStdin(t, input), &buf))
	return buf.String()
}

func TestVerifySuspectBlocksCreate(t *testing.T) {
	for _, input := range []string{"y\n", "\n", "3\n"} {
		ss, _ := fixSuspectFleet(t, 3, 1)
		out := verifySuspectRun(t, input, "", 3, false, ss...)
		if n := fixWrites(ss); n != 0 || !strings.Contains(out, fixWarnText) {
			t.Errorf("입력 %q: 쓰기 %d건\n%s", input, n, out)
		}
	}
}

func TestVerifySuspectCountProceeds(t *testing.T) {
	ss, _ := fixSuspectFleet(t, 3, 1)
	out := verifySuspectRun(t, "4\n", "", 3, false, ss...)
	if a, ok := findMockAcct(ss[3], testUser); !ok || a.Password != testPass {
		t.Errorf("서버 수를 입력했는데 user1 이 없음\n%s", out)
	}
	if a, _ := findMockAcct(ss[0], testUser); a.Password != "different" {
		t.Errorf("이미 있는 계정이 바뀜")
	}
}

// 관리자 직접 입력(rf.conf 도 거부)도 의심되면 서버 수를 먼저 받는다.
func TestVerifySuspectGuardsManual(t *testing.T) {
	var ss []*mockbmc.Server
	for i := 0; i < 3; i++ {
		ss = append(ss, acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{}))
	}
	var urls []string
	for _, s := range ss {
		urls = append(urls, s.URL())
	}
	rc := u1OnlyRC(t, urls...)
	rc.Conf.AuthFailStop = 3
	env := u1OnlyEnv(t)
	env.fb = nil // rf.conf 없음 → AUTH_FAIL
	af := &accountFlags{stdinOK: true, listMax: 20, defaultNo: true}
	var buf bytes.Buffer
	must(t, runAccountVerify(rc, env, af, t.TempDir(), 1, painter{}, feedStdin(t, "y\n"+fbUser+"\n"+fbPass+"\ny\n"), &buf))
	if n := fixWrites(ss); n != 0 || !strings.Contains(buf.String(), fixWarnText) || strings.Contains(buf.String(), "관리자 비밀번호: ") {
		t.Errorf("쓰기 %d건\n%s", n, buf.String())
	}
}

// 비밀번호가 맞으면 평소처럼 y 로 만든다: 되는 서버가 있거나, 전에 정상이던 서버에 로그인되거나, 새 서버뿐일 때.
func TestVerifyNoSuspectPlainYes(t *testing.T) {
	for _, c := range []struct {
		name      string
		bad, none int
		loggedIn  bool
		canary    bool
	}{{"되는 서버 있음", 3, 1, true, false}, {"전에 정상이던 서버 로그인됨", 3, 1, false, true}, {"모두 새 서버", 0, 4, false, false}} {
		t.Run(c.name, func(t *testing.T) {
			ss, _ := fixSuspectFleet(t, c.bad, c.none)
			all, dir := ss, ""
			if c.loggedIn {
				all = append(all[:len(all):len(all)], fixMockOK(t))
			}
			if c.canary {
				dir = t.TempDir()
				fixSeedOK(t, dir, fixMockOK(t))
			}
			out := verifySuspectRun(t, "y\n", dir, 3, false, all...)
			if _, ok := findMockAcct(ss[len(ss)-1], testUser); !ok || strings.Contains(out, fixWarnText) {
				t.Errorf("평소처럼 만들지 않음\n%s", out)
			}
		})
	}
}

// 거부가 적어도 전에 정상이던 서버가 거부하면 멈춘다. -no-prompt 는 목록에 없는 서버에 접속하지 않는다.
func TestVerifyCanary(t *testing.T) {
	ss, _ := fixSuspectFleet(t, 1, 1)
	dir, canary := t.TempDir(), fixMockBadU1(t)
	fixSeedOK(t, dir, canary)
	if out := verifySuspectRun(t, "y\n", dir, 3, false, ss...); fixWrites(ss) != 0 || !strings.Contains(out, fixWarnText) {
		t.Errorf("쓰기 %d건\n%s", fixWrites(ss), out)
	}
	n := len(canary.Calls())
	verifySuspectRun(t, "", dir, 3, true, ss...)
	if len(canary.Calls()) != n {
		t.Errorf("-no-prompt 인데 목록에 없는 서버에 접속함")
	}
}
