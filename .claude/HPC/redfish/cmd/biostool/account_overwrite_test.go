package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// ilo4 면 현장의 HPE iLO4 처럼 끝 "/" 없는 요청에 308, 틀린 로그인에 400 을 돌려주는 모의 서버를 씁니다.
func owMock(t *testing.T, ilo4 bool, seed ...mockbmc.Account) (*mockbmc.Server, *acctEnv) {
	s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot, o.Accounts = fbUser, fbPass, true, &mockbmc.AccountOptions{Slots: seed}
		o.SlashRedirect, o.BadLogin400 = ilo4, ilo4
	})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	env.createMode = true
	return s, env
}

func acc(name, pass, role string) mockbmc.Account {
	return mockbmc.Account{UserName: name, Password: pass, RoleID: role, Enabled: true}
}

// user1·user2 상태 조합마다 점검 판정과, 적용한 뒤 두 계정이 설정 비밀번호로 남는지 봅니다.
func TestPlanOverwrite(t *testing.T) {
	u1ok, u1bad := acc(testUser, testPass, "Administrator"), acc(testUser, "old-1", "Administrator")
	u2ok, u2bad := acc(user2Name, user2Pass, "Operator"), acc(user2Name, "old-2", "Operator")
	cases := []struct {
		name   string
		seed   []mockbmc.Account
		verify bool
		want1  string
		want2  string
		both   bool   // 적용 뒤 두 계정 모두 설정 비밀번호
		after  string // 적용 뒤 두 칸 상태
	}{
		{"둘 다 정상", []mockbmc.Account{u1ok, u2ok}, false, acctPrimaryOK, acctPresent, true, ""},
		{"user2 비밀번호 다름, 확인 안 함", []mockbmc.Account{u1ok, u2bad}, false, acctPrimaryOK, acctPresent, false, ""},
		{"user2 비밀번호 다름, -verify", []mockbmc.Account{u1ok, u2bad}, true, acctPrimaryOK, acctNeedReset, true, "PRIMARY_OK PASS_RESET"},
		{"user1 비밀번호 다름", []mockbmc.Account{u1bad, u2ok}, false, acctNeedReset, acctPresent, true, "PASS_RESET PRESENT"},
		{"user1 없음", []mockbmc.Account{u2bad}, false, acctNeedCreate, acctNeedReset, true, "CREATED PASS_RESET"},
		{"user2 없음", []mockbmc.Account{u1ok}, false, acctPrimaryOK, acctNeedCreate, true, "PRIMARY_OK CREATED"},
		{"user1 다름 + user2 없음", []mockbmc.Account{u1bad}, false, acctNeedReset, acctNeedCreate, true, "PASS_RESET CREATED"},
		{"둘 다 없음", nil, false, acctNeedCreate, acctNeedCreate, true, "CREATED CREATED"},
	}
	for i := 0; i < 2*len(cases); i++ {
		tc, ilo4 := cases[i%len(cases)], i >= len(cases)
		if ilo4 {
			tc.name += " (iLO4)"
		}
		s, env := owMock(t, ilo4, append([]mockbmc.Account{acc("keep", "keep-pass", "ReadOnly")}, tc.seed...)...)
		env.loginCheck = tc.verify
		hs := env.probeCreateAll(acctTarget(t, s))
		if hs[0].Status != tc.want1 || hs[1].Status != tc.want2 {
			t.Errorf("%s: 점검 %s / %s (%s | %s)", tc.name, hs[0].Status, hs[1].Status, hs[0].Detail, hs[1].Detail)
			continue
		}
		if need := needCreateGroups([][]*acctHost{hs}); len(need) == 1 {
			env.applyGroup(need[0])
			if got := hs[0].Status + " " + hs[1].Status; got != tc.after {
				t.Errorf("%s: 적용 후 %s (%s | %s)", tc.name, got, hs[0].Detail, hs[1].Detail)
			}
		} else if tc.after != "" {
			t.Errorf("%s: 대상이 없음", tc.name)
		}
		a1, _ := findMockAcct(s, testUser)
		a2, _ := findMockAcct(s, user2Name)
		if ok := a1.Password == testPass && a2.Password == user2Pass; ok != tc.both {
			t.Errorf("%s: 두 계정 설정 비밀번호 %t (기대 %t)", tc.name, ok, tc.both)
		}
		if k, _ := findMockAcct(s, "keep"); k.Password != "keep-pass" {
			t.Errorf("%s: 다른 계정이 바뀜", tc.name)
		}
	}
}

// 덮어쓰기는 두 번째 질문에 y 해야만 합니다 (빈 입력·n 은 덮어쓰지 않고 생성만).
func TestCreateAsksBeforeOverwrite(t *testing.T) {
	for _, tc := range []struct {
		input string
		reset bool
		ilo4  bool
	}{{"y\ny\n", true, false}, {"y\n\n", false, false}, {"y\nn\n", false, false}, {"y\ny\n", true, true}} {
		s, env := owMock(t, tc.ilo4, acc(testUser, "old-1", "Administrator"))
		dir := t.TempDir()
		in := filepath.Join(dir, "in")
		if err := os.WriteFile(in, []byte(tc.input), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(in)
		if err != nil {
			t.Fatal(err)
		}
		old := os.Stdin
		os.Stdin = f
		rc := &runContext{Conf: env.conf, Targets: []Target{acctTarget(t, s)}}
		err = runAccountCreate(rc, env, &accountFlags{stdinOK: true, listMax: 20}, dir, 1, painter{})
		os.Stdin = old
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		a1, _ := findMockAcct(s, testUser)
		a2, ok2 := findMockAcct(s, user2Name)
		if (a1.Password == testPass) != tc.reset || !ok2 || a2.Password != user2Pass {
			t.Errorf("%q: user1 덮어씀=%t user2=%t", tc.input, a1.Password == testPass, ok2)
		}
	}
}

func TestCreateTailRetryList(t *testing.T) {
	dir := t.TempDir()
	mk := func(name, st string) []*acctHost {
		return []*acctHost{{Target: Target{Input: name}, Status: st}}
	}
	var out strings.Builder
	printCreateTail(&out, dir, [][]*acctHost{mk("a", StatusSkippedAuthStop), mk("b", StatusAuthFail), mk("c", StatusTimeout), mk("d", acctPrimaryOK)}, false)
	b, err := os.ReadFile(filepath.Join(dir, acctRetryFile))
	if err != nil || string(b) != "a\nc\n" {
		t.Fatalf("%q %v", b, err)
	}
	if s := out.String(); !strings.Contains(s, "-user ") || !strings.Contains(s, "account_create.sh -verify") {
		t.Errorf("안내: %s", s)
	}
}
