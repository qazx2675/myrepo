package main

import (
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
