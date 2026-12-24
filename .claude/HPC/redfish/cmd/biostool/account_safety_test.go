//go:build acctonly

package main

// 기존 계정을 잘못 덮어쓰거나 로그인 실패를 쌓지 않게 막는 규칙의 회귀 시험.

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// recPrompter 는 부른 순서를 남기는 질문 구현입니다.
type recPrompter struct {
	out  bytes.Buffer
	log  []string
	yes  bool
	line string
}

func (p *recPrompter) Out() io.Writer { return &p.out }
func (p *recPrompter) Confirm(q string, d bool) (bool, error) {
	p.log = append(p.log, "confirm")
	return p.yes, nil
}
func (p *recPrompter) Choose(string, []string) (int, error) { return 0, nil }
func (p *recPrompter) Line(q string) (string, error) {
	p.log = append(p.log, "line")
	return p.line, nil
}
func (p *recPrompter) Secret(string) (string, error) { return "", nil }
func (p *recPrompter) Progress(_ string, fn func())  { fn() }
func (p *recPrompter) flushInput()                   { p.log = append(p.log, "flush") }

// 덮어쓰기 질문 바로 앞에서 밀린 입력을 비운다 (점검 중 친 y 가 답이 되지 않게). 생성 질문이 없을 때도.
func TestOverwriteConfirmFlushes(t *testing.T) {
	need := [][]*acctHost{{{Status: acctNeedReset, reset: true}}, {{Status: acctNeedReset, reset: true}}}
	for _, tc := range []struct {
		suspect, yes bool
		line, log    string
		want         bool
	}{
		{false, true, "", "flush confirm", true},
		{false, false, "", "flush confirm", false},
		{true, true, "y", "flush line", false},
		{true, true, "3", "flush line", false},
		{true, false, "2", "flush line", true},
	} {
		p := &recPrompter{yes: tc.yes, line: tc.line}
		if got := confirmOverwrite(p, &accountFlags{}, need, tc.suspect); got != tc.want || strings.Join(p.log, " ") != tc.log {
			t.Errorf("%+v: %t %v", tc, got, p.log)
		}
	}
}

// runCreateReal 은 실제 쓰기로 account create 를 돌립니다 (auth_fail_stop 3, 입력 input).
func runCreateReal(t *testing.T, af accountFlags, input string, servers []*mockbmc.Server) (out, result string) {
	var urls []string
	for _, s := range servers {
		urls = append(urls, s.URL())
	}
	rc := checkRCFor(t, 2, "", urls...)
	rc.Conf.AuthFailStop = 3
	env := acctEnvFor(t, "hpe")
	env.conf = rc.Conf
	twoSpecs(env, roleOperator)
	env.createMode = true
	af.listMax = 20
	dir := t.TempDir()
	old := os.Stdin
	os.Stdin = feedText(t, input)
	defer func() { os.Stdin = old }()
	out, err := rtCapture(t, func() error { return runAccountCreate(rc, env, &af, dir, 2, painter{}) })
	must(t, err)
	b, err := os.ReadFile(filepath.Join(dir, "account_result.tsv"))
	must(t, err)
	return out, string(b)
}

func countPass(ss []*mockbmc.Server, name, pass string) int {
	n := 0
	for _, s := range ss {
		if a, _ := findMockAcct(s, name); a.Password == pass {
			n++
		}
	}
	return n
}

// 1순위 비밀번호 오타: 모든 서버가 거부하면 y 나 -y -overwrite 로는 덮어쓰지 않고, 서버 수를 그대로 입력해야 한다.
func TestMistypedUser1Password(t *testing.T) {
	bad, good := acc(testUser, "real-1", "Administrator"), acc(testUser, testPass, "Administrator")
	u2 := acc(user2Name, user2Pass, "Operator")
	for _, tc := range []struct {
		name  string
		af    accountFlags
		input string
		n     int
		mixed bool // 한 대는 1순위 계정으로 로그인됨 → 의심하지 않음
		want  int  // 덮어쓴 서버 수
		warn  bool
	}{
		{"-y -overwrite", accountFlags{yes: true, overwrite: true}, "", 4, false, 0, true},
		{"y", accountFlags{stdinOK: true}, "y\n", 4, false, 0, true},
		{"다른 수", accountFlags{stdinOK: true}, "3\n", 4, false, 0, true},
		{"서버 수", accountFlags{stdinOK: true}, "4\n", 4, false, 4, true},
		{"auth_fail_stop 미만", accountFlags{yes: true, overwrite: true}, "", 2, false, 2, false},
		{"한 대는 됨", accountFlags{yes: true, overwrite: true}, "", 4, true, 4, false},
	} {
		ss := owServers(t, tc.n, bad, u2)
		all := ss
		if tc.mixed {
			all = append(owServers(t, 1, good, u2), ss...)
		}
		out, res := runCreateReal(t, tc.af, tc.input, all)
		if n := countPass(ss, testUser, testPass); n != tc.want {
			t.Errorf("%s: 덮어쓴 서버 %d (기대 %d)\n%s", tc.name, n, tc.want, out)
		}
		if warn := strings.Contains(out, "pass.enc)가 틀렸을 수"); warn != tc.warn {
			t.Errorf("%s: 경고 %t\n%s", tc.name, warn, out)
		}
		if left := strings.Count(res, acctNeedReset); left != tc.n-tc.want {
			t.Errorf("%s: NEED_RESET %d\n%s", tc.name, left, res)
		}
	}
	// 없는 계정을 만들 때도 (둘 다 있는 서버 3대가 거부, 1대는 user1 없음): y 다음 서버 수, -y 는 user1 을 만들지 않는다
	for _, tc := range []struct {
		af    accountFlags
		input string
		made  bool
	}{
		{accountFlags{stdinOK: true}, "y\ny\n\n", false},
		{accountFlags{stdinOK: true}, "y\n1\n\n", true},
		{accountFlags{yes: true}, "", false},
	} {
		none := owServers(t, 1, acc("keep", "k", "ReadOnly"))
		rej := owServers(t, 3, bad, u2)
		out, _ := runCreateReal(t, tc.af, tc.input, append(append([]*mockbmc.Server{}, rej...), none...))
		if made := countPass(none, testUser, testPass) == 1; made != tc.made || countPass(rej, testUser, testPass) != 0 || !strings.Contains(out, "pass.enc)가 틀렸을 수") {
			t.Errorf("%q yes=%t: 만듦 %t\n%s", tc.input, tc.af.yes, made, out)
		}
	}
	// 섞인 서버군에서 -y -overwrite 를 두 번 실행해도 틀린 비밀번호가 퍼지지 않는다
	none := owServers(t, 3, acc("keep", "k", "ReadOnly"))
	rej := owServers(t, 12, bad, u2)
	all := append(append([]*mockbmc.Server{}, rej...), none...)
	for run := 1; run <= 2; run++ {
		out, _ := runCreateReal(t, accountFlags{yes: true, overwrite: true}, "", all)
		if countPass(rej, testUser, testPass) != 0 || countPass(none, testUser, testPass) != 0 {
			t.Fatalf("%d회차: 의심 비밀번호가 적용됨\n%s", run, out)
		}
	}
	// 계정이 아예 없는 서버뿐이면 (새 설치) 의심하지 않는다
	if out, _ := runCreateReal(t, accountFlags{yes: true}, "", owServers(t, 4, acc("keep", "k", "ReadOnly"))); strings.Contains(out, "틀렸을 수") {
		t.Errorf("새 설치인데 경고:\n%s", out)
	}
}

// rf.conf 의 벤더 관리자·서버별 관리자와 이름이 같은 계정은(대소문자 무시) 비밀번호도 권한도 바꾸지 않는다. 벤더를 모를 때도.
func TestNeverModifyAdminAccount(t *testing.T) {
	hostFB := func(tg Target, vendorUser, hostUser string) string {
		return "hpe_user=" + vendorUser + "\nhpe_pass=x\nhost:" + tg.Input + "_user=" + hostUser + "\nhost:" + tg.Input + "_pass=" + hostAdmPass + "\n"
	}
	seedAdm := acc(hostAdmUser, hostAdmPass, "Administrator")
	u1, u2 := acc(testUser, testPass, "Administrator"), acc(user2Name, "old-2", "Administrator")

	// user2 = 벤더 관리자 이름, 로그인은 서버별 계정으로: 권한(Administrator → Operator)·비밀번호 그대로
	for _, u1seed := range [][]mockbmc.Account{{u1}, nil} {
		s, env := owMock(t, false, append(u1seed, u2, seedAdm)...)
		tg := acctTarget(t, s)
		env.fb = fbCreds(t, hostFB(tg, strings.ToUpper(user2Name), hostAdmUser))
		hs := env.probeCreateAll(tg)
		for _, g := range needCreateGroups([][]*acctHost{hs}) {
			env.applyGroup(g)
		}
		if a, _ := findMockAcct(s, user2Name); a.Password != "old-2" || a.RoleID != "Administrator" {
			t.Errorf("벤더 관리자가 바뀜: %s 상태 %s (%s)", a.RoleID, hs[1].Status, hs[1].Detail)
		}
		if hs[1].Status != acctPresent || !strings.Contains(hs[1].Detail, "관리자 계정 이름과 같아") {
			t.Errorf("상태 %s (%s)", hs[1].Status, hs[1].Detail)
		}
	}

	// 점검을 거치지 않고 바로 불러도 막는다
	s, env := owMock(t, false, acc(testUser, "old-1", "Administrator"), u2, seedAdm)
	tg := acctTarget(t, s)
	vendorOnly := func(user string) *fallbackCreds { return fbCreds(t, hostFB(tg, user, hostAdmUser)) }
	h := newCreateHosts(tg, env.accounts())
	env.fb = vendorOnly(strings.ToUpper(testUser))
	env.resetUser1Pass(h[0])
	if a, _ := findMockAcct(s, testUser); h[0].Status != acctResetFail || a.Password != "old-1" {
		t.Errorf("resetUser1Pass: %s (%s)", h[0].Status, h[0].Detail)
	}
	env.fb = vendorOnly(strings.ToUpper(user2Name))
	h[1].Status = acctNeedRoleUpdate
	env.createGroup(h[1:])
	if a, _ := findMockAcct(s, user2Name); h[1].Status != acctExists || a.RoleID != "Administrator" {
		t.Errorf("updateRole: %s (%s) %s", h[1].Status, h[1].Detail, a.RoleID)
	}
	s, env = owMock(t, false, u1, u2)
	tg = acctTarget(t, s)
	for _, conf := range []string{hostFB(tg, strings.ToUpper(user2Name), hostAdmUser), hostFB(tg, "x", strings.ToUpper(user2Name))} {
		env.fb = fbCreds(t, conf)
		h = newCreateHosts(tg, env.accounts())
		env.resetUser2Pass(h[1])
		if a, _ := findMockAcct(s, user2Name); h[1].Status != acctResetFail || a.Password != "old-2" {
			t.Errorf("resetUser2Pass: %s (%s)", h[1].Status, h[1].Detail)
		}
	}

	if env.keepReason(tg, "", "someone") == "" || env.keepReason(tg, "Unknown Inc.", "someone") == "" {
		t.Error("벤더를 모르는데 바꿔도 된다고 함")
	}
	if why := env.keepReason(tg, "HPE", "someone"); why != "" {
		t.Error(why)
	}
}

// 비활성 계정과 대소문자만 다른 계정은 점검 때 따로 표시하고 덮어쓰지 않는다. user1 을 못 쓰면 user2 도 시도하지 않는다.
func TestCheckDisabledAndCaseDiff(t *testing.T) {
	off := func(a mockbmc.Account) mockbmc.Account { a.Enabled = false; return a }
	u1, u1bad := acc(testUser, testPass, "Administrator"), acc(testUser, "old-1", "Administrator")
	u1case := acc(strings.ToUpper(testUser), "old-1", "Administrator")
	u2, u2bad := acc(user2Name, user2Pass, "Operator"), acc(user2Name, "old-2", "Operator")
	u2case := acc(strings.ToUpper(user2Name), "old-2", "Operator")
	for _, tc := range []struct {
		name         string
		seed         []mockbmc.Account
		want1, want2 string
	}{
		{"user1 비활성", []mockbmc.Account{off(u1bad), u2}, acctDisabled, acctPresent},
		{"user2 비활성", []mockbmc.Account{u1, off(u2)}, acctPrimaryOK, acctDisabled},
		{"user1 비활성, user2 다름", []mockbmc.Account{off(u1bad), u2bad}, acctDisabled, acctNeedReset},
		{"user1 대소문자", []mockbmc.Account{u1case, u2}, acctCaseDiff, acctPresent},
		{"user2 대소문자", []mockbmc.Account{u1, u2case}, acctPrimaryOK, acctCaseDiff},
	} {
		s, env := owMock(t, false, tc.seed...)
		env.loginCheck = true
		hs := env.probeCreateAll(acctTarget(t, s))
		if hs[0].Status != tc.want1 || hs[1].Status != tc.want2 || hs[0].reset || hs[1].reset {
			t.Errorf("%s: %s/%s reset %t/%t (%s | %s)", tc.name, hs[0].Status, hs[1].Status, hs[0].reset, hs[1].reset, hs[0].Detail, hs[1].Detail)
		}
		if need := needCreateGroups([][]*acctHost{hs}); len(need) != 0 {
			t.Errorf("%s: 대상으로 남음", tc.name)
		}
	}
}

// user1 덮어쓰기가 실패하면 user1 로 로그인하는 user2 덮어쓰기는 하지 않는다. RESET_FAIL 은 웜업 실패로 센다.
func TestUser1ResetFailSkipsUser2(t *testing.T) {
	s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot = fbUser, fbPass, true
		o.Accounts = &mockbmc.AccountOptions{DenyNewLogin: true, Slots: []mockbmc.Account{acc(testUser, "old-1", "Administrator"), acc(user2Name, "old-2", "Operator")}}
	})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	env.createMode, env.loginCheck = true, true
	hs := env.probeCreateAll(acctTarget(t, s))
	if !hs[0].reset || !hs[1].reset {
		t.Fatalf("점검 %s/%s", hs[0].Status, hs[1].Status)
	}
	before := s.Sessions().LoginFailed
	env.applyGroup(hs)
	if n := s.Sessions().LoginFailed - before; hs[0].Status != acctResetFail || hs[1].Status != acctNeedReset || hs[1].Detail != acctNoUser1 || n != 1 {
		t.Errorf("%s/%s (%s) 실패 로그인 %d회", hs[0].Status, hs[1].Status, hs[1].Detail, n)
	}
	if !isAcctFailure(acctResetFail) {
		t.Error("RESET_FAIL 을 실패로 세지 않음")
	}
}

// 결과 파일의 hostname(srv01)로 다시 실행해도 rf.conf 의 host:srv01-m 계정을 찾는다.
func TestHostAdminMgmtName(t *testing.T) {
	fb := fbCreds(t, fmt.Sprintf("host:srv01-m_user=%s\nhost:srv01-m_pass=%s\n", hostAdmUser, hostAdmPass))
	if !fb.forTarget(Target{Input: "srv01", Hostname: "srv01", IP: "10.0.0.1"}).hostSet() {
		t.Error("srv01 → host:srv01-m 을 찾지 못함")
	}
	if fb.forTarget(Target{Input: "srv02", Hostname: "srv02"}).hostSet() || fb.forTarget(Target{Input: "10.0.0.1"}).hostSet() {
		t.Error("다른 서버에 붙음")
	}
}

// 점검 때 목록을 못 읽어 user1 을 "없음"으로 봤는데 생성 때 있으면, 로그인되지 않은 계정이므로 SKIP_EXISTS(완료)가 아니라 NEED_RESET.
func TestUser1FoundLateNotDone(t *testing.T) {
	s, env := owMock(t, false, acc(testUser, "old-1", "Administrator"), acc(user2Name, user2Pass, "Operator"))
	hs := newCreateHosts(acctTarget(t, s), env.accounts())
	hs[0].Status, hs[0].Source, hs[0].u1ListErr = acctNeedCreate, credFallback, true
	hs[1].Status, hs[1].Detail = acctNeedCreate, "계정 목록을 읽지 못함"
	env.applyGroup(hs)
	if hs[0].Status != acctNeedReset || hs[1].Status != acctExists {
		t.Errorf("%s/%s (%s)", hs[0].Status, hs[1].Status, hs[0].Detail)
	}
	if a, _ := findMockAcct(s, testUser); a.Password != "old-1" {
		t.Error("묻지 않고 덮어씀")
	}
}

// 세션이 없는(Basic 만) BMC 에서도 틀린 비밀번호는 로그인 실패로 본다.
func TestBasicOnlyWrongPassword(t *testing.T) {
	for _, tc := range []struct {
		pass1, pass2 string
		want1, want2 string
	}{
		{testPass, user2Pass, acctPrimaryOK, acctPresent},
		{"old-1", user2Pass, acctNeedReset, acctPresent},
		{testPass, "old-2", acctPrimaryOK, acctNeedReset},
	} {
		s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
			o.User, o.Pass, o.OpenServiceRoot, o.NoSessions = fbUser, fbPass, true, true
			o.Accounts = &mockbmc.AccountOptions{Slots: []mockbmc.Account{acc(testUser, tc.pass1, "Administrator"), acc(user2Name, tc.pass2, "Operator")}}
		})
		env := acctEnvFor(t, "hpe")
		twoSpecs(env, roleOperator)
		env.createMode, env.loginCheck = true, true
		tg := acctTarget(t, s)
		hs := env.probeCreateAll(tg)
		if hs[0].Status != tc.want1 || hs[1].Status != tc.want2 {
			t.Errorf("%+v: %s/%s (%s | %s)", tc, hs[0].Status, hs[1].Status, hs[0].Detail, hs[1].Detail)
		}
		// 관리자를 쓸 수 없어 user1 먼저 볼 때도
		c, li, err := loginWithFallback(env.opts(tg, testUser, testPass, ModeReadOnly, 0), env.fb)
		c.Close()
		want := credPrimary
		if tc.pass1 != testPass {
			want = credFallback
		}
		if err != nil || li.Source != want {
			t.Errorf("loginWithFallback: %s %v", li.Source, err)
		}
	}
}
