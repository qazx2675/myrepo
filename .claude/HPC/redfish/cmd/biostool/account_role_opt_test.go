package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// 2026-12-21: 로그인 확인 경로의 기본 조사는 user1 계정 유무·로그인뿐이고, 권한은 -role 을 줄 때만 비교한다.
// 실제 BMC 없이 mockbmc 만 쓴다.

const acctCollPath = "/redfish/v1/AccountService/Accounts"

// roleScopeEnv 는 acctScopeEnv(rc, _, withUser2, withRole) 와 같은 모양의 환경입니다 (user2 비밀번호는 시험 값).
func roleScopeEnv(t *testing.T, withUser2, withRole bool) *acctEnv {
	t.Helper()
	env := acctEnvFor(t, "hpe")
	if withUser2 {
		twoSpecs(env, roleOperator)
	}
	env.u1Only, env.skipRole, env.u1Role = !withUser2, !withRole, withRole
	return env
}

// 기본(옵션 없음): user1 권한이 Operator 여도 권한을 읽지 않고(계정 목록 GET 0회) 정상. -role 이면 권한다름(user1, 수동 조치).
func TestUser1RoleOnlyWithRoleFlag(t *testing.T) {
	seed := []mockbmc.Account{{UserName: testUser, Password: testPass, RoleID: "Operator", Enabled: true}}
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: seed})
	tg := acctTarget(t, s)

	g := roleScopeEnv(t, false, false).probeVerify(tg)
	if n := s.Count("GET", acctCollPath); n != 0 {
		t.Errorf("기본: 계정 목록 GET %d회 (기대 0)", n)
	}
	if len(g) != 1 || g[0].u1RoleDiff || verifyUser1Text(g[0]) != "OK" {
		t.Fatalf("기본: %d칸 u1RoleDiff=%t %s", len(g), g[0].u1RoleDiff, verifyUser1Text(g[0]))
	}
	if st, d := classifyVerifyDetail(g); st != acctResOK {
		t.Errorf("기본 분류 %s %q", st, d)
	}
	sess := s.Count("POST", "/redfish/v1/SessionService/Sessions")

	g = roleScopeEnv(t, false, true).probeVerify(tg)
	if d := s.Count("POST", "/redfish/v1/SessionService/Sessions") - sess; d != 1 {
		t.Errorf("-role: 세션 생성 %d회 (기대 1, 로그인 횟수 늘지 않음)", d)
	}
	if !g[0].u1RoleDiff || verifyUser1Text(g[0]) != "ROLE(Operator)" {
		t.Fatalf("-role: u1RoleDiff=%t %s", g[0].u1RoleDiff, verifyUser1Text(g[0]))
	}
	st, d := classifyVerifyDetail(g)
	if st != acctResRole || !strings.HasPrefix(d, "user1(") || !strings.Contains(d, "Operator → Administrator") {
		t.Errorf("-role 분류 %s %q", st, d)
	}
	if cs, txt, _, _ := classifyFix(g); cs != fixCaseUnknown || !strings.Contains(txt, "user1 권한 다름") {
		t.Errorf("-role fix 케이스 %d %q", cs, txt)
	}
	if a, _ := findMockAcct(s, testUser); a.RoleID != "Operator" {
		t.Error("user1 권한이 바뀜 (보고만 해야 함)")
	}
}

// -user2 만: user2 권한이 설정과 달라도 권한다름이 아니다 (있고 로그인되면 정상). -user2 -role 이면 예전처럼 권한다름·권한 변경 대상.
func TestUser2RoleOnlyWithRoleFlag(t *testing.T) {
	seed := []mockbmc.Account{
		{UserName: testUser, Password: testPass, RoleID: "Administrator", Enabled: true},
		{UserName: user2Name, Password: user2Pass, RoleID: "ReadOnly", Enabled: true}}
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: seed})
	tg := acctTarget(t, s)

	g := roleScopeEnv(t, true, false).probeVerify(tg)
	if len(g) != 2 || g[1].Status != acctPresent || g[1].Login != acctLoginOK {
		t.Fatalf("-user2: %+v", g[1])
	}
	if st, d := classifyVerifyDetail(g); st != acctResOK {
		t.Errorf("-user2 분류 %s %q", st, d)
	}
	// -user2 만이면 이미 있는 user2 의 권한은 생성 단계에서도 바꾸지 않는다
	env := roleScopeEnv(t, true, false)
	h := newAcctHost(tg, "create")
	h.User, h.Status = user2Name, acctExists
	env.updateRole(nil, h, &acctMember{RoleID: "ReadOnly"}, acctSpec{User: user2Name, Role: roleOperator, Second: true}, "hpe")
	if h.Status != acctExists {
		t.Errorf("-user2 만: updateRole 이 동작함 %s", h.Status)
	}

	g = roleScopeEnv(t, true, true).probeVerify(tg)
	if g[1].Status != acctNeedRoleUpdate {
		t.Fatalf("-user2 -role: %s", g[1].Status)
	}
	if st, d := classifyVerifyDetail(g); st != acctResRole || !strings.HasPrefix(d, "user2(") {
		t.Errorf("-user2 -role 분류 %s %q", st, d)
	}
}

// -role 없는 cron 은 상태 파일의 권한다름 행(user1·user2)을 미확인으로 되돌린다. -role 이면 그대로.
// -user2 없이 -role 만이면 user1 권한다름 행은 user2 행이 아니므로 남는다.
func TestResetScopeStatesRole(t *testing.T) {
	mk := func() map[string]*acctState {
		return map[string]*acctState{
			"a": {Host: "a", Checked: "2026-12-19", Result: acctResRole, Detail: "user1(admin) 권한 Operator → Administrator"},
			"b": {Host: "b", Checked: "2026-12-19", Result: acctResRole, Detail: "user2(ops1) 권한 ReadOnly → Operator"},
			"c": {Host: "c", Checked: "2026-12-19", Result: acctResLogin, Detail: "user1(admin) 계정은 있으나 비밀번호 다름"},
			"d": {Host: "d", Checked: "2026-12-19", Result: acctResLogin, Detail: "user2(ops1) " + acctDisabledText},
		}
	}
	m := mk()
	if n := resetScopeStates(m, false, true); n != 2 || m["a"].Result != "" || m["b"].Result != "" || m["c"].Result != acctResLogin || m["d"].Result != acctResLogin {
		t.Errorf("-user2 만(권한 끔): %d %+v", n, m)
	}
	m = mk()
	if n := resetScopeStates(m, true, false); n != 2 || m["a"].Result != acctResRole || m["b"].Result != "" || m["d"].Result != "" {
		t.Errorf("-role 만(user2 끔): %d a=%q b=%q d=%q", n, m["a"].Result, m["b"].Result, m["d"].Result)
	}
	m = mk()
	if n := resetScopeStates(m, true, true); n != 3 || m["c"].Result != acctResLogin {
		t.Errorf("기본: %d %+v", n, m)
	}
	if n := resetScopeStates(mk(), false, false); n != 0 {
		t.Errorf("-user2 -role: %d", n)
	}
}

// 기본 cron 은 시작할 때 권한다름 행을 되돌려 다시 확인하고, todo 에 권한다름이 남지 않는다.
func TestCronDefaultResetsRoleStates(t *testing.T) {
	ts := cronTargets(2)
	dir := t.TempDir()
	recent := cronAt(18, 1, 0, 0).Format(acctDateLayout)
	rows := []string{
		ts[0].Input + "\t" + recent + "\t" + acctResRole + "\t0\t0\t" + ts[0].IP + "\tuser1(admin) 권한 Operator → Administrator",
		ts[1].Input + "\t" + recent + "\t" + acctResOK + "\t0\t0\t" + ts[1].IP + "\t-",
	}
	must(t, os.MkdirAll(filepath.Dir(acctStatePath(dir)), 0o700))
	must(t, os.WriteFile(acctStatePath(dir), []byte(acctStateHeader+"\n"+strings.Join(rows, "\n")+"\n"), 0o600))
	probe := func(tg Target) []*acctHost { return cronGroup(tg, acctResOK)[:1] }
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(cronRC(ts), roleScopeEnv(t, false, false), cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{}), User1Only: true, NoRole: true})
	must(t, err)
	if sum.Done != 1 || sum.Abnormal != 0 {
		t.Errorf("완료 %d 정상 외 %d (기대 1, 0)", sum.Done, sum.Abnormal)
	}
	if todo := readFileT(t, filepath.Join(dir, acctTodoName)); strings.Contains(todo, acctResRole) {
		t.Errorf("todo 에 권한다름:\n%s", todo)
	}
}

// verify -from 을 user1 만(기본)으로 돌리면 user2 행 호스트도 user1 이 정상이면 상태 파일에서 정상으로 바뀐다
// (fix 기본과 같은 규칙 — user2 까지 보려면 access -from ... -user2).
func TestSyncVerifyOKUser1OnlyClearsUser2Row(t *testing.T) {
	ts := cronTargets(1)
	dir := t.TempDir()
	k := normalizeAcctKey(ts[0].Input)
	must(t, os.MkdirAll(filepath.Dir(acctStatePath(dir)), 0o700))
	must(t, os.WriteFile(acctStatePath(dir), []byte(acctStateHeader+"\n"+ts[0].Input+"\t2026-12-18\t"+acctResNoU2+"\t0\t0\t"+ts[0].IP+"\tuser2(ops1) 없음\n"), 0o600))
	var out strings.Builder
	syncVerifyOK(dir, ts, [][]*acctHost{cronGroup(ts[0], acctResOK)[:1]}, &out)
	m, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	if m[k] == nil || m[k].Result != acctResOK {
		t.Errorf("상태 %+v\n%s", m[k], out.String())
	}
}

// crontab 줄: -user2·-role 이 함께 들어간다.
func TestCronLineRole(t *testing.T) {
	if got := cronLineText("/opt/tool", "", true, true); got != "0 0 * * * cd /opt/tool && bash account_verify.sh -cron -user2 -role >/dev/null 2>&1" {
		t.Errorf("%q", got)
	}
	if got := cronLineText("/opt/tool", "", false, true); got != "0 0 * * * cd /opt/tool && bash account_verify.sh -cron -role >/dev/null 2>&1" {
		t.Errorf("%q", got)
	}
}

// -role 은 verify·fix 에서만 쓴다.
func TestRoleFlagOnlyVerifyFix(t *testing.T) {
	dir := t.TempDir()
	err := cmdAccount([]string{"create", "-role", "-conf", filepath.Join(dir, "bios.conf")})
	if err == nil || !strings.Contains(err.Error(), "-role") {
		t.Errorf("create -role: %v", err)
	}
}

// -role 인데 user1 권한을 판정하지 못하면(목록 실패·목록에 없음·RoleId 모름) 정상이 아니라 확인불가.
func TestU1RoleCheckUnknown(t *testing.T) {
	adm := []acctMember{{UserName: testUser, RoleID: "Administrator"}}
	if d, e, _ := u1RoleCheck(nil, errors.New("HTTP 403"), testUser); d || !strings.Contains(e, "계정 목록을 읽지 못함") {
		t.Errorf("목록 실패: %t %q", d, e)
	}
	if d, e, _ := u1RoleCheck(adm, nil, "other"); d || !strings.Contains(e, "보이지 않음") {
		t.Errorf("목록에 없음: %t %q", d, e)
	}
	if d, e, _ := u1RoleCheck([]acctMember{{UserName: testUser, RoleID: "CustomRole"}}, nil, testUser); d || !strings.Contains(e, "RoleId CustomRole") {
		t.Errorf("RoleId 모름: %t %q", d, e)
	}
	if d, e, _ := u1RoleCheck(adm, nil, testUser); d || e != "" {
		t.Errorf("Administrator: %t %q", d, e)
	}
	if d, e, c := u1RoleCheck([]acctMember{{UserName: testUser, RoleID: "ReadOnly"}}, nil, testUser); !d || e != "" || c != "ReadOnly" {
		t.Errorf("ReadOnly: %t %q %q", d, e, c)
	}
	h := &acctHost{User: testUser, Status: acctPrimaryOK, u1RoleErr: "권한 확인 못 함 — 계정 목록에 보이지 않음"}
	if st, d := classifyVerifyDetail([]*acctHost{h}); st != acctResUnknown || !strings.HasPrefix(d, "user1(") {
		t.Errorf("분류 %s %q", st, d)
	}
	if verifyUser1Text(h) != "ROLE(?)" {
		t.Errorf("user1 칸 %s", verifyUser1Text(h))
	}
	// mock: user1 이 Administrator 면 -role 이어도 정상
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: []mockbmc.Account{{UserName: testUser, Password: testPass, RoleID: "Administrator", Enabled: true}}})
	if g := roleScopeEnv(t, false, true).probeVerify(acctTarget(t, s)); g[0].u1RoleErr != "" || g[0].u1RoleDiff {
		t.Errorf("Administrator 인데 %q %t", g[0].u1RoleErr, g[0].u1RoleDiff)
	}
}

// 대화형 access -role: user1 권한다름 호스트는 생성·재설정 질문 없이 보고만 하고 BMC 쓰기도 없다.
func TestVerifyRoleInteractiveNoWrites(t *testing.T) {
	seed := []mockbmc.Account{{UserName: testUser, Password: testPass, RoleID: "Operator", Enabled: true}}
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: seed})
	rc := u1OnlyRC(t, s.URL())
	af := &accountFlags{stdinOK: true, listMax: 20, defaultNo: true, role: true}
	dir := t.TempDir()
	var buf bytes.Buffer
	must(t, runAccountVerify(rc, roleScopeEnv(t, false, true), af, dir, 4, painter{}, feedStdin(t, "y\ny\ny\n"), &buf))
	out := buf.String()
	if strings.Contains(out, "[y/N]") || strings.Contains(out, "[Y/n]") {
		t.Errorf("질문이 나옴:\n%s", out)
	}
	if !strings.Contains(out, "user1=ROLE(Operator)") || !strings.Contains(out, "Administrator 아님 1") {
		t.Errorf("out:\n%s", out)
	}
	for _, m := range []string{"POST", "PATCH", "DELETE", "PUT"} {
		if n := s.Count(m, acctCollPath); n != 0 {
			t.Errorf("%s %s %d회", m, acctCollPath, n)
		}
	}
	if a, _ := findMockAcct(s, testUser); a.RoleID != "Operator" {
		t.Error("user1 권한이 바뀜")
	}
}

// 점검 끝 계정 단계: -user2 만이면 user2 권한 제안·PATCH 없음, -user2 -role 이면 예전처럼 권한 변경 계획.
func TestOfferAccountCreateRoleScope(t *testing.T) {
	fastCheck(t)
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: roleSeed("Operator")})
	rc := checkRCFor(t, 1, "", s.URL())
	rc.Fallback = fbCreds(t, fbConf("hpe"))
	withUser2(t, rc)
	rc.Conf.User2Roles = map[string]string{"hpe": roleAdministrator}

	noRole := acctScope(rc, true, false)
	run, err := doCheck(noRole, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow, ProbeUser2: true})
	must(t, err)
	var out bytes.Buffer
	must(t, offerAccountCreate(noRole, run, false, false, false, feedStdin(t, "\n"), &out, reportOpts{}))
	if len(patchCalls(s)) != 0 || strings.Contains(out.String(), "권한이 설정") || strings.Contains(out.String(), "권한 변경") {
		t.Errorf("-user2 만인데 권한 제안·PATCH:\n%s", out.String())
	}
	if a, _ := findMockAcct(s, user2Name); a.RoleID != "Operator" {
		t.Errorf("user2 권한이 바뀜 %+v", a)
	}

	withRole := acctScope(rc, true, true)
	run, err = doCheck(withRole, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow, ProbeUser2: true})
	must(t, err)
	var dry bytes.Buffer
	must(t, offerAccountCreate(withRole, run, true, false, false, feedStdin(t, ""), &dry, reportOpts{}))
	if !strings.Contains(dry.String(), "["+acctWouldRoleUpdate+"] 1대") {
		t.Errorf("-user2 -role 인데 권한 변경 계획 없음:\n%s", dry.String())
	}
}
