package main

import (
	"bytes"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// 점검 끝 계정 추가의 혼합 케이스 시험 (D13):
//   ① 관리자 ID 빈 입력 → 바로 끝내지 않고 user1 없는 호스트를 건너뛸지 묻는다
//   ② user2 권한 질문이 실패해도 user1 없는 호스트 단계(3)·4단계는 계속한다
//   ③ 수동 입력으로 만든 호스트의 user2 가 "권한이 정해지지 않아" 거부되지 않는다

// dellPrimarySlots 는 1순위 계정(testUser)만 있고 user2 는 없는 Dell 슬롯 목록입니다.
func dellPrimarySlots() []mockbmc.Account {
	return []mockbmc.Account{
		{}, // 1: 익명
		{UserName: "root", Password: "calvin", RoleID: "Administrator", Enabled: true},
		{UserName: testUser, Password: testPass, RoleID: "Administrator", Enabled: true},
		{}, {}, {},
	}
}

// mixedRun 은 A(Dell, 1순위 접속, user2 없음) + B(HPE, 1순위 없음) 두 대를 점검한 결과입니다.
// bAdmin 이 true 면 B 는 rf.conf 로도 거부되는 관리자 계정(mgrUser) mock, false 면 rf.conf hpe 계정이 유효한 mock 입니다.
func mixedRun(t *testing.T, bAdmin bool, fb string, role string) (a, b *mockbmc.Server, rc *runContext, run *checkRun) {
	t.Helper()
	fastCheck(t)
	a = acctMock(t, "dell-r660", &mockbmc.AccountOptions{Slots: dellPrimarySlots(), SlotStyle: true})
	if bAdmin {
		b = adminMock(t, mgrUser, mgrPass, &mockbmc.AccountOptions{})
	} else {
		b = acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{})
	}
	rc = checkRCFor(t, 1, "", a.URL(), b.URL())
	if fb != "" {
		rc.Fallback = fbCreds(t, fb)
	}
	withUser2(t, rc)
	rc.Conf.User2Role = role
	run, err := doCheck(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow, ProbeUser2: true})
	must(t, err)
	ha, hb := run.Hosts[0], run.Hosts[1]
	if ha.Status != "" || ha.CredSource != credPrimary || ha.user2 != acctNeedCreate {
		t.Fatalf("A 점검 준비가 틀림: status %q src %q user2 %q", ha.Status, ha.CredSource, ha.user2)
	}
	if bAdmin {
		if hb.Status != StatusAuthFail {
			t.Fatalf("B 점검 준비가 틀림: status %q", hb.Status)
		}
	} else if hb.Status != "" || hb.CredSource != credFallback {
		t.Fatalf("B 점검 준비가 틀림: status %q src %q", hb.Status, hb.CredSource)
	}
	return a, b, rc, run
}

// A 에는 user2 만, B(rf.conf fallback) 에는 user1·user2 를 한 번의 확인으로 함께 만든다.
func TestOfferMixedFallbackProcessesBoth(t *testing.T) {
	a, b, rc, run := mixedRun(t, false, fbConf("hpe"), roleOperator)
	var out bytes.Buffer
	must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "\n"), &out, reportOpts{}))
	o := out.String()
	if _, ok := findMockAcct(a, user2Name); !ok {
		t.Errorf("A 에 user2 가 만들어지지 않음 %+v\n%s", a.Accounts(), o)
	}
	for _, name := range []string{testUser, user2Name} {
		if _, ok := findMockAcct(b, name); !ok {
			t.Errorf("B 에 %s 가 만들어지지 않음 %+v\n%s", name, b.Accounts(), o)
		}
	}
	noSecretsUnder(t, run.Dir, o)
}

// rf.conf 없음 + B AUTH_FAIL + user2_role 없음: 수동 입력한 관리자 계정으로 만든 B 의 user2 가 REJECTED 가 아니라 CREATED.
// B 의 권한 질문은 로그인 전에 비인증 ServiceRoot 로 확인한 벤더(HPE)로 묻는다.
func TestOfferMixedManualCreatesUser2(t *testing.T) {
	a, b, rc, run := mixedRun(t, true, "", "")
	calls := fakeAdminPassword(t, mgrPass)
	// A 권한(2) → 확인(y) → 관리자 ID → B 권한(2) → 확인(y)
	in := feedStdin(t, "2\ny\n"+mgrUser+"\n2\ny\n")
	var out bytes.Buffer
	must(t, offerAccountCreate(rc, run, false, false, false, in, &out, reportOpts{}))
	o := out.String()
	if *calls != 1 {
		t.Errorf("관리자 비밀번호 입력 %d회 (기대 1)", *calls)
	}
	if acc, ok := findMockAcct(a, user2Name); !ok || acc.RoleID != "Operator" {
		t.Errorf("A 의 user2 가 Operator 로 만들어지지 않음 %+v\n%s", a.Accounts(), o)
	}
	if _, ok := findMockAcct(b, user2Name); !ok {
		t.Errorf("B 의 user2 가 만들어지지 않음 %+v\n%s", b.Accounts(), o)
	}
	if _, ok := findMockAcct(b, testUser); !ok {
		t.Errorf("B 의 1순위 계정이 만들어지지 않음 %+v\n%s", b.Accounts(), o)
	}
	if strings.Contains(o, "권한이 정해지지 않아") {
		t.Errorf("user2 권한 미정으로 거부됨:\n%s", o)
	}
	if !strings.Contains(o, "벤더: HPE") {
		t.Errorf("B 권한 질문이 HPE 로 표시되지 않음:\n%s", o)
	}
	if strings.Contains(o, "벤더: 벤더 미확인") {
		t.Errorf("벤더 미확인으로 권한을 물음:\n%s", o)
	}
	noMgrSecret(t, run.Dir, o)
}

// 로그인 전에 벤더를 몰라 "벤더 미확인"(키 "")으로 받은 권한 답은 로그인 뒤 실제 벤더(hpe)로 옮겨 쓴다 (다시 묻지 않음).
func TestCreateGroupMigratesUnknownVendorRole(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, "")
	env.conf.User2 = user2Name
	env.asked = map[string]string{"": roleOperator}
	hs := newCreateHosts(acctTarget(t, s), env.accounts())
	env.setRoles(hs, "")
	if hs[1].Role != roleOperator || hs[1].vkey != "" {
		t.Fatalf("준비가 틀림: role %q vkey %q", hs[1].Role, hs[1].vkey)
	}
	env.createGroup(hs)
	if hs[1].Status != acctCreated {
		t.Fatalf("user2 status %s (%s)", hs[1].Status, hs[1].Detail)
	}
	if a, ok := findMockAcct(s, user2Name); !ok || a.RoleID != "Operator" {
		t.Errorf("user2 가 Operator 로 만들어지지 않음 %+v", s.Accounts())
	}
	if len(env.asked) != 1 {
		t.Errorf("asked 맵을 바꿈 %v", env.asked)
	}
}

// 관리자 ID 빈 입력: 바로 끝내지 않고 건너뛸지 묻는다. n 이면 ID 를 다시 받고, y 면 건너뜀과 남은 조치를 안내한다.
func TestOfferBlankAdminAsksSkip(t *testing.T) {
	setup := func(t *testing.T) (*mockbmc.Server, *runContext, *checkRun) {
		fastCheck(t)
		s := adminMock(t, mgrUser, mgrPass, &mockbmc.AccountOptions{})
		rc := checkRCFor(t, 1, "", s.URL())
		rc.Fallback = fbCreds(t, fbConf("hpe")) // hpe 계정이 있지만 거부됨 → AUTH_FAIL
		run, err := doCheck(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow})
		must(t, err)
		if run.Hosts[0].Status != StatusAuthFail {
			t.Fatalf("점검 준비가 틀림: %s", run.Hosts[0].Status)
		}
		return s, rc, run
	}
	const ask = "user1 없는 호스트 1대를 건너뛸까요? [y/N]"
	const idPrompt = "관리자 ID (빈 입력: 건너뜀): "

	t.Run("n 뒤 다시 빈 입력 후 y", func(t *testing.T) {
		s, rc, run := setup(t)
		calls := fakeAdminPassword(t, mgrPass)
		var out bytes.Buffer
		must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "\nn\n\ny\n"), &out, reportOpts{}))
		o := out.String()
		if n := strings.Count(o, ask); n != 2 {
			t.Errorf("건너뛸지 질문 %d회 (기대 2):\n%s", n, o)
		}
		if n := strings.Count(o, idPrompt); n != 2 {
			t.Errorf("관리자 ID 질문 %d회 (기대 2):\n%s", n, o)
		}
		if !strings.Contains(o, "건너뜀: 1대 (남은 조치: bash bios.sh fix)") {
			t.Errorf("건너뜀 안내 없음:\n%s", o)
		}
		if *calls != 0 || len(s.Accounts()) != 0 {
			t.Errorf("건너뛰었는데 비밀번호를 묻거나(%d) 계정을 만듦 %+v", *calls, s.Accounts())
		}
	})
	t.Run("n 뒤 ID 입력", func(t *testing.T) {
		s, rc, run := setup(t)
		calls := fakeAdminPassword(t, mgrPass)
		var out bytes.Buffer
		must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "\nn\n"+mgrUser+"\n\n"), &out, reportOpts{}))
		o := out.String()
		if n := strings.Count(o, ask); n != 1 {
			t.Errorf("건너뛸지 질문 %d회 (기대 1):\n%s", n, o)
		}
		if *calls != 1 {
			t.Errorf("관리자 비밀번호 입력 %d회 (기대 1)\n%s", *calls, o)
		}
		if _, ok := findMockAcct(s, testUser); !ok {
			t.Errorf("다시 받은 ID 로 1순위 계정을 만들지 않음 %+v\n%s", s.Accounts(), o)
		}
		if strings.Contains(o, "건너뜀: 1대") {
			t.Errorf("만들었는데 건너뜀 안내가 나옴:\n%s", o)
		}
		noMgrSecret(t, run.Dir, o)
	})
}

// user2 권한 질문에 잘못된 답 5회: 1·2 단계(user2)는 만들지 않지만 3단계 관리자 입력 프롬프트는 여전히 나온다.
func TestOfferRoleAskFailStillManual(t *testing.T) {
	a, _, rc, run := mixedRun(t, true, "", "")
	calls := fakeAdminPassword(t, mgrPass)
	in := feedStdin(t, strings.Repeat("x\n", maxRoleTry)+"\n")
	var out bytes.Buffer
	must(t, offerAccountCreate(rc, run, false, false, false, in, &out, reportOpts{}))
	o := out.String()
	if !strings.Contains(o, "권한 선택이 올바르지 않아 중단합니다") {
		t.Errorf("권한 질문 실패 안내 없음:\n%s", o)
	}
	if !strings.Contains(o, "관리자 ID (빈 입력: 건너뜀): ") {
		t.Errorf("권한 질문 실패 후 3단계 관리자 입력이 나오지 않음:\n%s", o)
	}
	if _, ok := findMockAcct(a, user2Name); ok {
		t.Errorf("권한 질문이 실패했는데 A 에 user2 를 만듦 %+v", a.Accounts())
	}
	if *calls != 0 {
		t.Errorf("빈 ID 인데 비밀번호를 물음 (%d)", *calls)
	}
	noMgrSecret(t, run.Dir, o)
}
