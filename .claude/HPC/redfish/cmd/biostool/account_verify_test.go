package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// user2 실제 로그인 확인(probeVerify) 시험. 실제 BMC 없이 mockbmc 계정 서비스만 쓴다.

func verifySeed(user2Pw string, withUser2 bool) []mockbmc.Account {
	seed := []mockbmc.Account{{UserName: testUser, Password: testPass, RoleID: "Administrator", Enabled: true}}
	if withUser2 {
		seed = append(seed, mockbmc.Account{UserName: user2Name, Password: user2Pw, RoleID: "Operator", Enabled: true})
	}
	return seed
}

func TestVerifyUser2LoginOK(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed(user2Pass, true)})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	hs := env.probeVerify(acctTarget(t, s))
	if hs[0].Status != acctPrimaryOK || hs[1].Login != acctLoginOK {
		t.Fatalf("status %s / login %q (%s)", hs[0].Status, hs[1].Login, hs[1].Detail)
	}
}

func TestVerifyUser2LoginFail(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("different", true)})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	hs := env.probeVerify(acctTarget(t, s))
	if hs[1].Status != acctPresent || hs[1].Login != acctLoginFail {
		t.Fatalf("status %s / login %q (%s)", hs[1].Status, hs[1].Login, hs[1].Detail)
	}
}

func TestVerifyUser2Missing(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("", false)})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	hs := env.probeVerify(acctTarget(t, s))
	if hs[1].Status != acctNeedCreate || hs[1].Login != "" {
		t.Fatalf("status %s / login %q", hs[1].Status, hs[1].Login)
	}
	if n := s.LoginFails(user2Name); n != 0 {
		t.Errorf("없는 계정인데 로그인 시도 %d회", n)
	}
}

// 목록을 읽은 뒤(1순위 세션 1개) 두 번째 세션 생성부터 연결을 끊는다 → 통신 오류는 LOGIN_FAIL 이 아니라 LOGIN_UNKNOWN.
func TestVerifyUser2LoginUnknownOnNetErr(t *testing.T) {
	s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot = fbUser, fbPass, true
		o.Accounts = &mockbmc.AccountOptions{Slots: verifySeed(user2Pass, true)}
		o.Fail = map[string]mockbmc.Fault{"POST /redfish/v1/SessionService/Sessions": {Drop: true, Skip: 1}}
	})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	hs := env.probeVerify(acctTarget(t, s))
	if hs[0].Status != acctPrimaryOK {
		t.Fatalf("1순위 status %s (%s)", hs[0].Status, hs[0].Detail)
	}
	if hs[1].Login != acctLoginUnknown || hs[1].Detail == "" {
		t.Fatalf("login %q detail %q", hs[1].Login, hs[1].Detail)
	}
}

func TestVerifyUser2TriedOnce(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("different", true)})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	hs := env.probeVerify(acctTarget(t, s))
	if hs[1].Login != acctLoginFail {
		t.Fatalf("login %q", hs[1].Login)
	}
	if n := s.LoginFails(user2Name); n != 1 {
		t.Errorf("user2 로그인 시도 %d회 (기대 1)", n)
	}
}

// ---- user2 비밀번호 재설정(resetUser2Pass) ----

// resetCell 은 env 의 두 번째 계정(user2) 칸입니다 (reset 대상).
func resetCell(t *testing.T, env *acctEnv, s *mockbmc.Server) *acctHost {
	t.Helper()
	h := newAcctHost(acctTarget(t, s), "reset")
	h.spec, h.User = &env.specs[1], env.specs[1].User
	return h
}

func TestResetUser2Success(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("different", true)})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	h := resetCell(t, env, s)
	env.resetUser2Pass(h)
	if h.Status != acctPassReset || h.Op != "reset" || h.Rollback != "-" {
		t.Fatalf("status %s op %s rollback %s (%s)", h.Status, h.Op, h.Rollback, h.Detail)
	}
	if a, ok := findMockAcct(s, user2Name); !ok || a.Password != user2Pass {
		t.Fatalf("mock user2 비밀번호가 pass2 로 바뀌지 않음")
	}
	if n := s.LoginFails(testUser); n != 0 {
		t.Errorf("1순위 로그인 실패 %d회", n)
	}
}

func TestResetUser2DryRun(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("different", true)})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	env.dryRun = true
	h := resetCell(t, env, s)
	env.resetUser2Pass(h)
	if h.Status != acctWouldReset || !strings.HasPrefix(h.Method, "PATCH ") {
		t.Fatalf("status %s method %q (%s)", h.Status, h.Method, h.Detail)
	}
	if a, _ := findMockAcct(s, user2Name); a.Password != "different" {
		t.Fatalf("dry-run 인데 비밀번호가 바뀜")
	}
	if n := s.Count("PATCH", "/redfish/v1/AccountService"); n != 0 {
		t.Fatalf("dry-run 인데 PATCH %d회", n)
	}
}

func TestResetUser2DisabledStillFails(t *testing.T) {
	seed := verifySeed("different", true)
	seed[1].Enabled = false
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: seed})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	h := resetCell(t, env, s)
	env.resetUser2Pass(h)
	if h.Status != acctResetFail || !strings.Contains(h.Detail, "비활성") || h.Rollback != "-" {
		t.Fatalf("status %s rollback %s detail %q", h.Status, h.Rollback, h.Detail)
	}
	if n := s.LoginFails(user2Name); n != 1 {
		t.Errorf("재설정 뒤 user2 검증 로그인 %d회 (기대 1)", n)
	}
	if a, _ := findMockAcct(s, user2Name); a.Enabled {
		t.Errorf("Enabled 를 바꾸면 안 됨")
	}
}

func TestResetUser2CaseMismatchSkips(t *testing.T) {
	seed := verifySeed("different", false)
	seed = append(seed, mockbmc.Account{UserName: "OPERATOR1", Password: "different", RoleID: "Operator", Enabled: true})
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: seed})
	env := acctEnvFor(t, "hpe")
	env.specs = []acctSpec{
		{User: testUser, Pass: testPass, Role: roleAdministrator},
		{User: "operator1", Pass: user2Pass, Role: roleOperator, Second: true},
	}
	h := resetCell(t, env, s)
	env.resetUser2Pass(h)
	if h.Status != acctNoAccount {
		t.Fatalf("status %s (%s)", h.Status, h.Detail)
	}
	if n := s.Count("PATCH", "/redfish/v1/AccountService"); n != 0 {
		t.Fatalf("이름이 대소문자만 다른 계정에 PATCH %d회", n)
	}
	if a, _ := findMockAcct(s, "OPERATOR1"); a.Password != "different" {
		t.Fatalf("다른 계정 비밀번호가 바뀜")
	}
}

func TestResetUser2NoSecretInDetail(t *testing.T) {
	cases := []struct {
		name  string
		dry   bool
		seed  func() []mockbmc.Account
		user1 string
	}{
		{"success", false, func() []mockbmc.Account { return verifySeed("different", true) }, testPass},
		{"dry-run", true, func() []mockbmc.Account { return verifySeed("different", true) }, testPass},
		{"disabled", false, func() []mockbmc.Account {
			sd := verifySeed("different", true)
			sd[1].Enabled = false
			return sd
		}, testPass},
		{"missing", false, func() []mockbmc.Account { return verifySeed("", false) }, testPass},
		{"user1-fail", false, func() []mockbmc.Account { return verifySeed("different", true) }, "wrong-pass"},
	}
	for _, c := range cases {
		s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: c.seed()})
		env := acctEnvFor(t, "hpe")
		twoSpecs(env, roleOperator)
		env.dryRun, env.password = c.dry, c.user1
		h := resetCell(t, env, s)
		env.resetUser2Pass(h)
		if h.Status == "" {
			t.Errorf("%s: 상태가 비었음", c.name)
		}
		for _, f := range []string{h.Status, h.Detail, h.Method, h.Warn, strings.Join(h.row(), "\t")} {
			if strings.Contains(f, user2Pass) || strings.Contains(f, testPass) {
				t.Errorf("%s: 비밀번호가 결과에 나옴: %q", c.name, f)
			}
		}
	}
}

// ---- account verify 명령 (runAccountVerify) ----

// verifyRun 은 mock 들에 runAccountVerify 를 돌립니다 (stdin 은 터미널로 보이는 파이프, 기본 N).
func verifyRun(t *testing.T, stdin string, servers ...*mockbmc.Server) (out, dir string, err error) {
	t.Helper()
	var urls []string
	for _, s := range servers {
		urls = append(urls, s.URL())
	}
	rc := checkRCFor(t, 1, "", urls...)
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	af := &accountFlags{stdinOK: true, listMax: 20, defaultNo: true}
	dir = t.TempDir()
	in := feedStdin(t, stdin)
	var buf bytes.Buffer
	err = runAccountVerify(rc, env, af, dir, 4, painter{}, in, &buf)
	return buf.String(), dir, err
}

func readVerifyTSV(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "account_verify.tsv"))
	must(t, err)
	return string(b)
}

func TestRunVerifyRequiresUser2(t *testing.T) {
	env := newRTEnv(t, 0, "")
	user := env.writeFile("user.txt", "127.0.0.1:1")
	err := cmdAccount([]string{"verify", "-user2", "-conf", env.conf, "-hosts", env.hosts, "-user", user, "-rf-conf", filepath.Join(env.dir, "none")})
	if err == nil || !strings.Contains(err.Error(), "user2") {
		t.Fatalf("user2 없는 설정인데 오류가 아님: %v", err)
	}
}

func TestRunVerifyAllOK(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed(user2Pass, true)})
	out, dir, err := verifyRun(t, "", s)
	must(t, err)
	if strings.Contains(out, "[y/N]") {
		t.Errorf("모두 되는데 질문이 나옴\n%s", out)
	}
	tsv := readVerifyTSV(t, dir)
	if !strings.Contains(tsv, "OK\tOK") {
		t.Errorf("account_verify.tsv:\n%s", tsv)
	}
	fi, err := os.Stat(filepath.Join(dir, "account_verify.tsv"))
	must(t, err)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("account_verify.tsv 권한 %v", fi.Mode().Perm())
	}
	noSecretsUnder(t, dir, out)
}

func TestRunVerifyDefaultNo(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("different", true)})
	out, dir, err := verifyRun(t, "\n", s)
	must(t, err)
	if !strings.Contains(out, "[y/N]") {
		t.Errorf("[y/N] 질문이 없음\n%s", out)
	}
	if a, _ := findMockAcct(s, user2Name); a.Password != "different" {
		t.Error("빈 입력인데 비밀번호가 바뀜")
	}
	if tsv := readVerifyTSV(t, dir); !strings.Contains(tsv, "OK\tFAIL") {
		t.Errorf("account_verify.tsv:\n%s", tsv)
	}
	noSecretsUnder(t, dir, out)
}

func TestRunVerifyResetOnYes(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("different", true)})
	out, dir, err := verifyRun(t, "y\n", s)
	must(t, err)
	if a, _ := findMockAcct(s, user2Name); a.Password != user2Pass {
		t.Errorf("비밀번호가 재설정되지 않음\n%s", out)
	}
	if !strings.Contains(out, acctPassReset) {
		t.Errorf("결과에 %s 없음\n%s", acctPassReset, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "account_result.tsv"))
	must(t, err)
	if !strings.Contains(string(b), "\treset\t") || !strings.Contains(string(b), acctPassReset) {
		t.Errorf("account_result.tsv:\n%s", b)
	}
	noSecretsUnder(t, dir, out)
}

func TestRunVerifyCreateMissingUser2OnYes(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("", false)})
	out, dir, err := verifyRun(t, "y\n", s)
	must(t, err)
	if a, ok := findMockAcct(s, user2Name); !ok || a.Password != user2Pass {
		t.Fatalf("user2 가 만들어지지 않음\n%s", out)
	}
	if !strings.Contains(out, acctCreated) {
		t.Errorf("결과에 %s 없음\n%s", acctCreated, out)
	}
	if tsv := readVerifyTSV(t, dir); !strings.Contains(tsv, "OK\tMISSING") {
		t.Errorf("account_verify.tsv:\n%s", tsv)
	}
	noSecretsUnder(t, dir, out)
}

// user1 이 없어 2순위로만 붙은 호스트의 user2 실패는 재설정하지 않고 안내만 한다.
func TestRunVerifyFallbackHostUser2FailNotReset(t *testing.T) {
	seed := []mockbmc.Account{{UserName: user2Name, Password: "different", RoleID: "Operator", Enabled: true}}
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: seed})
	out, dir, err := verifyRun(t, "\n", s)
	must(t, err)
	if strings.Contains(out, "재설정할까요") {
		t.Errorf("2순위로만 붙은 호스트인데 재설정을 물음\n%s", out)
	}
	if !strings.Contains(out, "1순위 계정을 만든 뒤") {
		t.Errorf("안내 문구가 없음\n%s", out)
	}
	if a, _ := findMockAcct(s, user2Name); a.Password != "different" {
		t.Error("비밀번호가 바뀜")
	}
	if tsv := readVerifyTSV(t, dir); !strings.Contains(tsv, "FALLBACK\tFAIL") {
		t.Errorf("account_verify.tsv:\n%s", tsv)
	}
	noSecretsUnder(t, dir, out)
}

func TestConfirmCreateDefaultNo(t *testing.T) {
	var buf bytes.Buffer
	af := &accountFlags{stdinOK: true, defaultNo: true}
	if ok, _ := confirmCreate(feedStdin(t, "\n"), &buf, "ops1(Operator) 1대", af); ok {
		t.Error("defaultNo 인데 빈 입력이 예로 읽힘")
	}
	if !strings.Contains(buf.String(), "[y/N]") {
		t.Errorf("질문: %s", buf.String())
	}
	if ok, _ := confirmCreate(feedStdin(t, "y\n"), &buf, "ops1(Operator) 1대", af); !ok {
		t.Error("y 가 예로 읽히지 않음")
	}
	buf.Reset()
	af.defaultNo = false
	if ok, _ := confirmCreate(feedStdin(t, "\n"), &buf, "ops1(Operator) 1대", af); !ok || !strings.Contains(buf.String(), "[Y/n]") {
		t.Errorf("기본 Y 가 바뀜: %v %s", ok, buf.String())
	}
}
