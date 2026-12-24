//go:build acctonly

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// badAdmin 은 rf.conf 의 HPE 관리자 비밀번호를 틀리게 합니다.
func badAdmin(t *testing.T, env *acctEnv) {
	env.fb = fbCreds(t, "hpe_user="+fbUser+"\nhpe_pass=wrong-admin\n")
}

// 관리자 먼저: user1 이 목록에 없으면 user1 로 로그인하지 않고, 있으면 한 번만 한다. 관리자 로그인은 서버당 한 번.
func TestAdminFirstLoginCounts(t *testing.T) {
	u1, u1bad := acc(testUser, testPass, "Administrator"), acc(testUser, "old-1", "Administrator")
	u1off := u1bad
	u1off.Enabled = false
	u2, keep := acc(user2Name, user2Pass, "Operator"), acc("keep", "k", "ReadOnly")
	for _, ilo4 := range []bool{false, true} {
		for _, tc := range []struct {
			name       string
			seed       []mockbmc.Account
			posts, bad int
			want       string
		}{
			{"user1 없음", []mockbmc.Account{keep, u2}, 1, 0, acctNeedCreate},
			{"둘 다 없음", []mockbmc.Account{keep}, 1, 0, acctNeedCreate},
			{"user1 정상", []mockbmc.Account{keep, u1, u2}, 2, 0, acctPrimaryOK},
			{"user1 정상, user2 없음", []mockbmc.Account{keep, u1}, 2, 0, acctPrimaryOK},
			{"user1 비밀번호 다름", []mockbmc.Account{keep, u1bad, u2}, 2, 1, acctNeedReset},
			{"user1 비활성", []mockbmc.Account{keep, u1off, u2}, 2, 1, acctDisabled},
		} {
			s, env := owMock(t, ilo4, tc.seed...)
			hs := env.probeCreateAll(acctTarget(t, s))
			ss := s.Sessions()
			if hs[0].Status != tc.want || ss.Created+ss.LoginFailed != tc.posts || ss.LoginFailed != tc.bad || ss.Deleted != ss.Created {
				t.Errorf("%s ilo4=%t: %s, 세션 %+v", tc.name, ilo4, hs[0].Status, ss)
			}
			if off := strings.Contains(hs[0].Detail, "비활성"); off != (tc.name == "user1 비활성") {
				t.Errorf("%s: 비활성 표시 %t", tc.name, off)
			}
			if hs[0].Vendor == "" || hs[1].Vendor == "" {
				t.Errorf("%s: 벤더 없음", tc.name)
			}
		}
	}
}

// 관리자가 안 되는 서버는 user1 로 확인한다. 둘 다 안 되면 AUTH_FAIL. 관리자에 다시 로그인하지 않는다.
func TestAdminFirstFallback(t *testing.T) {
	u1, u2 := acc(testUser, testPass, "Administrator"), acc(user2Name, user2Pass, "Operator")
	for _, ilo4 := range []bool{false, true} {
		s, env := owMock(t, ilo4, u1, u2)
		badAdmin(t, env)
		hs := env.probeCreateAll(acctTarget(t, s))
		if ss := s.Sessions(); hs[0].Status != acctPrimaryOK || hs[1].Status != acctPresent || ss.LoginFailed != 1 || ss.Created != 1 {
			t.Errorf("관리자 실패·user1 정상: %s/%s %+v", hs[0].Status, hs[1].Status, ss)
		}
		// user2 가 안 보여도 없다고 단정하지 않는다
		s, env = owMock(t, ilo4, u1)
		badAdmin(t, env)
		hs = env.probeCreateAll(acctTarget(t, s))
		if ss := s.Sessions(); hs[0].Status != acctPrimaryOK || hs[1].Status != acctNeedCreate || hs[1].Detail != acctNoAdminView || ss.LoginFailed != 1 {
			t.Errorf("user2 안 보임: %s/%s %q %+v", hs[0].Status, hs[1].Status, hs[1].Detail, ss)
		}
		s, env = owMock(t, ilo4, u2)
		badAdmin(t, env)
		hs = env.probeCreateAll(acctTarget(t, s))
		if ss := s.Sessions(); hs[0].Status != StatusAuthFail || hs[1].Status != StatusAuthFail || !strings.Contains(hs[0].Detail, "2순위 계정도 실패 (HPE)") || ss.LoginFailed != 2 || ss.Created != 0 {
			t.Errorf("둘 다 실패: %s %q %+v", hs[0].Status, hs[0].Detail, ss)
		}
		// rf.conf 에 이 벤더가 없음: 관리자 시도 없이 user1 만
		s, env = owMock(t, ilo4, u1, u2)
		env.fb = fbCreds(t, fbConf("dell"))
		hs = env.probeCreateAll(acctTarget(t, s))
		if ss := s.Sessions(); hs[0].Status != acctPrimaryOK || ss.LoginFailed != 0 || ss.Created != 1 {
			t.Errorf("벤더 계정 없음: %s %+v", hs[0].Status, ss)
		}
	}
	// 서버별 관리자 계정이 벤더 계정보다 우선한다
	s, env := owMock(t, false, acc("keep", "k", "ReadOnly"), acc(hostAdmUser, hostAdmPass, "Administrator"))
	tg := acctTarget(t, s)
	env.fb = fbCreds(t, "hpe_user=x\nhpe_pass=wrong\nhost:"+tg.Input+"_user="+hostAdmUser+"\nhost:"+tg.Input+"_pass="+hostAdmPass+"\n")
	if hs, ss := env.probeCreateAll(tg), s.Sessions; hs[0].Status != acctNeedCreate || ss().LoginFailed != 0 {
		t.Errorf("서버별 계정: %s %+v", hs[0].Status, ss())
	}
}

// 관리자 목록을 못 읽거나 일부만 읽으면 없다고 단정하지 않는다: user1 로 확인하고, 있는 쪽을 덮어쓰지 않는다.
func TestAdminFirstIncompleteList(t *testing.T) {
	const coll = "/redfish/v1/AccountService/Accounts"
	keep, u2 := acc("keep", "k", "ReadOnly"), acc(user2Name, "old-2", "Operator")
	for _, path := range []string{coll, coll + "/1"} {
		for _, u1ok := range []bool{true, false} {
			seed := []mockbmc.Account{keep, u2}
			if u1ok {
				seed = append(seed, acc(testUser, testPass, "Administrator"))
			}
			s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
				o.User, o.Pass, o.OpenServiceRoot, o.Accounts = fbUser, fbPass, true, &mockbmc.AccountOptions{Slots: seed}
				o.Fail = map[string]mockbmc.Fault{"GET " + path: {Status: 500}}
			})
			env := acctEnvFor(t, "hpe")
			twoSpecs(env, roleOperator)
			env.createMode = true
			hs := env.probeCreateAll(acctTarget(t, s))
			want := acctPrimaryOK
			if !u1ok {
				want = acctNeedCreate
			}
			if hs[0].Status != want || hs[0].reset || hs[1].reset || hs[1].Status == acctNeedReset {
				t.Errorf("%s u1ok=%t: %s/%s reset %t/%t", path, u1ok, hs[0].Status, hs[1].Status, hs[0].reset, hs[1].reset)
			}
			if !u1ok && path != coll && hs[0].Detail != acctListPartial {
				t.Errorf("일부 실패 사유 %q", hs[0].Detail)
			}
			if path == coll && hs[1].Detail == "" {
				t.Error("목록을 못 읽었는데 user2 사유가 없음")
			}
		}
	}
}

// user1 이 있는데 로그인 확인이 통신 오류면 비밀번호가 다르다고 보지 않는다.
func TestAdminFirstUser1CommError(t *testing.T) {
	s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot = fbUser, fbPass, true
		o.Accounts = &mockbmc.AccountOptions{Slots: []mockbmc.Account{acc(testUser, testPass, "Administrator")}}
		o.Fail = map[string]mockbmc.Fault{"POST /redfish/v1/SessionService/Sessions": {Drop: true, Skip: 1}}
	})
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	env.createMode = true
	hs := env.probeCreateAll(acctTarget(t, s))
	if len(needCreateGroups([][]*acctHost{hs})) != 0 || hs[0].Status == acctPrimaryOK || hs[0].reset || hs[0].Source == "" {
		t.Errorf("%s/%s (%s)", hs[0].Status, hs[1].Status, hs[0].Detail)
	}
}

func runCreateHosts(t *testing.T, conc int, badPass bool, servers []*mockbmc.Server) (out, result string) {
	var urls []string
	for _, s := range servers {
		urls = append(urls, s.URL())
	}
	rc := checkRCFor(t, conc, "", urls...)
	rc.Conf.AuthFailStop = 3
	env := acctEnvFor(t, "hpe")
	env.conf = rc.Conf
	twoSpecs(env, roleOperator)
	env.createMode, env.dryRun = true, true
	if badPass {
		badAdmin(t, env)
	}
	dir := t.TempDir()
	out, err := rtCapture(t, func() error {
		return runAccountCreate(rc, env, &accountFlags{listMax: 20}, dir, conc, painter{})
	})
	must(t, err)
	b, err := os.ReadFile(filepath.Join(dir, "account_result.tsv"))
	must(t, err)
	return out, string(b)
}

func owServers(t *testing.T, n int, seed ...mockbmc.Account) (out []*mockbmc.Server) {
	for i := 0; i < n; i++ {
		s, _ := owMock(t, i%2 == 1, seed...)
		out = append(out, s)
	}
	return out
}

// 관리자 비밀번호가 모든 서버에서 틀리고 user1 도 없으면 차단기가 auth_fail_stop 대에서 멈춘다.
func TestAdminFirstBreakerStops(t *testing.T) {
	ss := owServers(t, 8, acc("keep", "k", "ReadOnly"))
	out, res := runCreateHosts(t, 4, true, ss)
	if strings.Count(res, StatusSkippedAuthStop) != 10 { // 5대 × 계정 2칸
		t.Errorf("차단 안 됨:\n%s\n%s", out, res)
	}
	for i, s := range ss {
		want := 0
		if i < 3 {
			want = 2 // 관리자 1회 + user1 1회
		}
		if n := s.Sessions().LoginFailed; n != want {
			t.Errorf("%d번째 서버 실패 로그인 %d회 (기대 %d)", i, n, want)
		}
	}
}

// 관리자 비밀번호가 모든 서버에서 틀리지만 user1 은 되면: 멈추지 않고, 관리자는 auth_fail_stop 번만 시도하고 user1 먼저로 바꾼다.
func TestAdminFirstGate(t *testing.T) {
	u1, u2 := acc(testUser, testPass, "Administrator"), acc(user2Name, user2Pass, "Operator")
	ss := owServers(t, 12, u1, u2)
	out, res := runCreateHosts(t, 6, true, ss)
	bad := 0
	for _, s := range ss {
		bad += s.Sessions().LoginFailed
	}
	if bad != 3 || strings.Contains(res, StatusSkippedAuthStop) || strings.Count(res, acctPrimaryOK) != 12 {
		t.Errorf("관리자 실패 로그인 %d회 (기대 3)\n%s", bad, res)
	}
	if !strings.Contains(out, "HPE 관리자 로그인이 3대에서 거부") {
		t.Errorf("안내 없음:\n%s", out)
	}
	// 그 뒤에 user1 이 없는 서버가 이어지면 (둘 다 거부) 차단기가 멈춘다
	ss = append(owServers(t, 4, u1, u2), owServers(t, 8, acc("keep", "k", "ReadOnly"))...)
	if _, res = runCreateHosts(t, 1, true, ss); strings.Count(res, StatusSkippedAuthStop) != 10 {
		t.Errorf("user1 먼저로 바꾼 뒤 차단 안 됨:\n%s", res)
	}
	// 관리자가 대체로 맞으면 그대로 관리자 먼저: user1 이 없는 서버에 실패 로그인이 없다
	ss = owServers(t, 6, acc("keep", "k", "ReadOnly"))
	out, _ = runCreateHosts(t, 3, false, ss)
	for _, s := range ss {
		if n := s.Sessions().LoginFailed; n != 0 {
			t.Errorf("실패 로그인 %d회", n)
		}
	}
	if strings.Contains(out, "거부되어") {
		t.Errorf("필요 없는 안내:\n%s", out)
	}
}

// 기록상 관리자로 안 되던 서버는 뒤로 미루고 차단기·관리자 거부 수에 세지 않는다. 기록이 없으면 예전처럼 멈춘다.
func TestAdminFirstKnownAdminFail(t *testing.T) {
	keep := acc("keep", "k", "ReadOnly")
	for _, known := range []bool{true, false} {
		var urls []string
		var ss []*mockbmc.Server
		for i := 0; i < 6; i++ {
			s := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
				o.User, o.Pass, o.OpenServiceRoot, o.Accounts = fbUser, fbPass, true, &mockbmc.AccountOptions{Slots: []mockbmc.Account{keep}}
				if i < 4 { // 공장 기본값 서버
					o.User, o.Pass = hostAdmUser, hostAdmPass
				}
			})
			ss, urls = append(ss, s), append(urls, s.URL())
		}
		rc := checkRCFor(t, 2, "", urls...)
		rc.Conf.AuthFailStop = 3
		env := acctEnvFor(t, "hpe")
		env.conf = rc.Conf
		twoSpecs(env, roleOperator)
		env.createMode, env.dryRun = true, true
		af := &accountFlags{listMax: 20, adminFail: map[string]bool{}}
		for _, tg := range rc.Targets[:4] {
			af.adminFail[normalizeAcctKey(tg.Input)] = known
		}
		dir := t.TempDir()
		out, err := rtCapture(t, func() error { return runAccountCreate(rc, env, af, dir, 2, painter{}) })
		must(t, err)
		b, err := os.ReadFile(filepath.Join(dir, "account_result.tsv"))
		must(t, err)
		if stopped := strings.Contains(string(b), StatusSkippedAuthStop); stopped == known {
			t.Errorf("기록 %t: 멈춤 %t\n%s", known, stopped, b)
		}
		if !known {
			continue
		}
		for i, s := range ss[:4] {
			if n := s.Sessions().LoginFailed; n != 2 {
				t.Errorf("%d번째 실패 로그인 %d회 (기대 2)", i, n)
			}
		}
		if strings.Count(string(b), "2순위 계정도 실패 (HPE)") != 8 || strings.Count(string(b), acctWouldCreate) != 4 || strings.Contains(out, "거부되어") {
			t.Errorf("결과:\n%s\n%s", b, out)
		}
	}
	// 서버별 계정이 틀림: 벤더 계정으로 바꿔 시도하지 않는다
	s, env := owMock(t, true, keep)
	tg := acctTarget(t, s)
	env.fb = fbCreds(t, fbConf("hpe")+"host:"+tg.Input+"_user=wrong\nhost:"+tg.Input+"_pass=wrong-pw\n")
	h := env.probeCreateAll(tg)[0]
	if h.Status != StatusAuthFail || !strings.Contains(h.Detail, "서버별 계정") || s.Sessions().LoginFailed != 2 {
		t.Errorf("틀린 서버별 계정: %s %q %+v", h.Status, h.Detail, s.Sessions())
	}
}
