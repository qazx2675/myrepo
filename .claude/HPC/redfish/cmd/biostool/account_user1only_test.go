package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"biostool/internal/mockbmc"
)

// 로그인 확인 경로(access·-cron·fix·점검 끝 계정 단계)는 기본 user1 만 확인하고 -user2 일 때만 user2 를 본다.
// 실제 BMC 없이 mockbmc 만 쓴다.

// u1OnlyEnv 는 user1 만 확인하는 계정 환경입니다 (acctScopeEnv(rc, _, false) 와 같은 모양).
func u1OnlyEnv(t *testing.T) *acctEnv {
	t.Helper()
	env := acctEnvFor(t, "hpe")
	env.u1Only = true
	return env
}

// u1OnlyRC 는 bios.conf 에 user2 가 있는 rc 를 acctScope 로 user1 만 보게 한 것입니다.
func u1OnlyRC(t *testing.T, urls ...string) *runContext {
	t.Helper()
	rc := checkRCFor(t, 1, "", urls...)
	rc.Conf.User2, rc.Conf.User2Role = user2Name, roleOperator
	return acctScope(rc, false, false)
}

func TestAcctScope(t *testing.T) {
	rc := checkRCFor(t, 1, "", "127.0.0.1:1")
	rc.Conf.User2, rc.Conf.User2Role, rc.Conf.Pass2File = user2Name, roleOperator, filepath.Join(t.TempDir(), "없는-pass2.enc")
	if got := acctScope(rc, true, true); got.Conf.User2 != user2Name || got.Conf.roleOff || !got.Conf.u1Role || rc.Conf.u1Role {
		t.Error("-user2 -role 이면 user2 설정 그대로·권한 비교 켬, 원본은 그대로여야 함")
	}
	if got := acctScope(rc, true, false); got.Conf.User2 != user2Name || !got.Conf.roleOff || got.Conf.u1Role {
		t.Error("-user2 만이면 user2 설정 그대로·권한 비교 끔")
	}
	s := acctScope(rc, false, false)
	if s.Conf.User2 != "" || s.Conf.User2Role != "" || rc.Conf.User2 != user2Name {
		t.Fatalf("scope user2 %q / 원본 %q", s.Conf.User2, rc.Conf.User2)
	}
	// pass2.enc 가 없어도 user1 만 볼 때는 읽지 않으므로 오류가 아니다
	_, env, err := acctScopeEnv(rc, false, false, false)
	if err != nil || len(env.accounts()) != 1 || !env.u1Only {
		t.Fatalf("user1 만: err %v specs %d u1Only %t", err, len(env.accounts()), env != nil && env.u1Only)
	}
	if _, _, err := acctScopeEnv(rc, false, true, true); err == nil {
		t.Error("-user2 인데 pass2.enc 가 없어도 오류가 아님")
	}
}

// 기본(user1 만): user2 가 있고 비밀번호가 달라도 user2 로그인을 시도하지 않고 정상으로 본다.
func TestVerifyDefaultUser1Only(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("different", true)})
	rc := u1OnlyRC(t, s.URL())
	af := &accountFlags{stdinOK: true, listMax: 20, defaultNo: true}
	dir := t.TempDir()
	var buf bytes.Buffer
	must(t, runAccountVerify(rc, u1OnlyEnv(t), af, dir, 4, painter{}, feedStdin(t, ""), &buf))
	out := buf.String()
	if n := s.LoginFails(user2Name); n != 0 {
		t.Errorf("user2 로그인 시도 %d회", n)
	}
	if n := s.Count("POST", "/redfish/v1/SessionService/Sessions"); n != 1 {
		t.Errorf("세션 생성 %d회 (기대 user1 1회)", n)
	}
	if strings.Contains(out, "[y/N]") || !strings.Contains(out, "모든 호스트에서 user1 이 로그인됩니다") {
		t.Errorf("out:\n%s", out)
	}
	if strings.Contains(out, user2Name) || !strings.Contains(out, "user2 는 확인하지 않았습니다") {
		t.Errorf("user2 줄:\n%s", out)
	}
	if tsv := readVerifyTSV(t, dir); !strings.Contains(tsv, "OK\t-\t") {
		t.Errorf("account_verify.tsv:\n%s", tsv)
	}
	if a, _ := findMockAcct(s, user2Name); a.Password != "different" {
		t.Error("user2 가 바뀜")
	}
	noSecretsUnder(t, dir, out)
}

// 기본: user1 이 없으면 user1 만 만들자고 하고, y 면 user1 만 만든다 (user2 는 만들지 않음).
func TestVerifyDefaultCreatesOnlyUser1(t *testing.T) {
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{})
	rc := u1OnlyRC(t, s.URL())
	env := u1OnlyEnv(t)
	af := &accountFlags{stdinOK: true, listMax: 20, defaultNo: true}
	var buf bytes.Buffer
	must(t, runAccountVerify(rc, env, af, t.TempDir(), 4, painter{}, feedStdin(t, "y\n"), &buf))
	if _, ok := findMockAcct(s, testUser); !ok {
		t.Fatalf("user1 이 만들어지지 않음\n%s", buf.String())
	}
	if _, ok := findMockAcct(s, user2Name); ok {
		t.Errorf("user2 가 만들어짐\n%s", buf.String())
	}
	if strings.Contains(buf.String(), user2Name) {
		t.Errorf("user2 이름이 출력됨\n%s", buf.String())
	}
}

// cmdAccount verify: user2 설정이 없어도 -user2 가 없으면 오류가 아니다.
func TestCmdVerifyWithoutUser2Conf(t *testing.T) {
	env := newRTEnv(t, 0, "")
	user := env.writeFile("user.txt", "127.0.0.1:1")
	_, err := rtCapture(t, func() error {
		return cmdAccount([]string{"verify", "-no-prompt", "-conf", env.conf, "-hosts", env.hosts, "-user", user, "-rf-conf", filepath.Join(env.dir, "none")})
	})
	if err != nil && strings.Contains(err.Error(), "user2") {
		t.Fatalf("-user2 없이 user2 를 요구함: %v", err)
	}
}

// 기본 user1 만: 2순위로만 붙은 호스트는 같은 세션에서 계정 목록을 읽어 user1 없음 / 로그인실패 / 확인불가 를 가른다.
func TestCronUser1OnlyClassifyFallback(t *testing.T) {
	u2 := mockbmc.Account{UserName: user2Name, Password: user2Pass, RoleID: "Operator", Enabled: true}
	noU1 := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: []mockbmc.Account{u2}})
	badU1 := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: []mockbmc.Account{
		{UserName: testUser, Password: "different", RoleID: "Administrator", Enabled: true}, u2}})
	noList := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot = fbUser, fbPass, true
		o.Accounts = &mockbmc.AccountOptions{Slots: []mockbmc.Account{u2}}
		o.Fail = map[string]mockbmc.Fault{"GET /redfish/v1/AccountService/Accounts": {Status: 500}}
	})
	okU2Bad := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("different", true)})
	noU2 := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("", false)})
	rc := u1OnlyRC(t, noU1.URL(), badU1.URL(), noList.URL(), okU2Bad.URL(), noU2.URL())
	dir := t.TempDir()
	sum, err := runAccountCron(rc, u1OnlyEnv(t), cronOpts{Dir: dir, cancel: make(chan struct{}), User1Only: true})
	must(t, err)
	if sum.Done != 5 {
		t.Fatalf("done %d", sum.Done)
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	for i, w := range []string{acctResNoU1, acctResLogin, acctResUnknown, acctResOK, acctResOK} {
		s := st[normalizeAcctKey(rc.Targets[i].Input)]
		if s == nil || s.Result != w {
			t.Errorf("%d: 기대 %s, 상태 %+v", i, w, s)
		}
	}
	for _, s := range []*mockbmc.Server{noU1, badU1, noList, okU2Bad, noU2} {
		if n := s.LoginFails(user2Name); n != 0 {
			t.Errorf("user2 로그인 시도 %d회", n)
		}
		if s.Writes() != 0 {
			t.Errorf("mock 쓰기 %d건", s.Writes())
		}
	}
	logb := readFileT(t, filepath.Join(dir, "mgmt_account.log"))
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	for _, bad := range []string{acctResNoU2, acctResRole, "user2("} {
		if strings.Contains(logb, bad) || strings.Contains(todo, bad) {
			t.Errorf("user2 관련 %q 가 남음\nlog:\n%s\ntodo:\n%s", bad, logb, todo)
		}
	}
	noSecretsUnder(t, dir, "")
}

// 기본 cron(~20대): user2 가 없거나 비밀번호가 달라도 로그·todo 에 user2 줄이 없다.
func TestCronUser1OnlyManyHosts(t *testing.T) {
	var urls []string
	var ss []*mockbmc.Server
	for i := 0; i < 20; i++ {
		seed := verifySeed("different", i%2 == 0) // 짝수: user2 비밀번호 다름, 홀수: user2 없음
		s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: seed})
		ss = append(ss, s)
		urls = append(urls, s.URL())
	}
	rc := u1OnlyRC(t, urls...)
	dir := t.TempDir()
	sum, err := runAccountCron(rc, u1OnlyEnv(t), cronOpts{Dir: dir, cancel: make(chan struct{}), User1Only: true})
	must(t, err)
	if sum.Done != 20 || sum.Abnormal != 0 {
		t.Fatalf("done %d abnormal %d", sum.Done, sum.Abnormal)
	}
	for i, s := range ss {
		if n := s.LoginFails(user2Name); n != 0 {
			t.Errorf("%d: user2 로그인 시도 %d회", i, n)
		}
	}
	logb := readFileT(t, filepath.Join(dir, "mgmt_account.log"))
	if strings.Contains(logb, "user2") {
		t.Errorf("로그에 user2:\n%s", logb)
	}
}

// -user2 없이 돌리면 상태 파일의 user2 관련 행은 미확인으로 되돌아가 이번에 다시 확인되고 todo 에 남지 않는다.
// user1 로그인실패 행·5열 옛 행은 그대로 읽힌다.
func TestCronUser1OnlyResetsUser2States(t *testing.T) {
	ts := cronTargets(6)
	dir := t.TempDir()
	recent := cronAt(18, 1, 0, 0).Format(acctDateLayout)
	rows := []string{
		ts[0].Input + "\t" + recent + "\t" + acctResNoU2 + "\t0\t0\t" + ts[0].IP + "\t-",
		ts[1].Input + "\t" + recent + "\t" + acctResRole + "\t1\t1\t" + ts[1].IP + "\tuser2(ops1) 권한 ReadOnly",
		ts[2].Input + "\t" + recent + "\t" + acctResLogin + "\t0\t0\t" + ts[2].IP + "\tuser2(ops1) 로그인 거부",
		ts[3].Input + "\t" + recent + "\t" + acctResLogin + "\t0\t0\t" + ts[3].IP + "\tuser1(admin) 비밀번호 다름",
		ts[4].Input + "\t" + recent + "\t" + acctResNoU2 + "\t0\t0", // 5열 옛 행
		ts[5].Input + "\t" + recent + "\t" + acctResOK + "\t0\t0\t" + ts[5].IP + "\t-",
	}
	must(t, os.MkdirAll(filepath.Dir(acctStatePath(dir)), 0o700))
	must(t, os.WriteFile(acctStatePath(dir), []byte(acctStateHeader+"\n"+strings.Join(rows, "\n")+"\n"), 0o600))
	m := map[string]int{}
	var mu sync.Mutex // probe 는 워커 여러 개에서 동시에 불린다
	probe := func(tg Target) []*acctHost {
		mu.Lock()
		m[tg.Input]++
		mu.Unlock()
		return cronGroup(tg, acctResOK)[:1] // user1 만 확인한 결과
	}
	clk := newCronClock(cronAt(19, 0, 0, 1))
	_, err := runAccountCron(cronRC(ts), u1OnlyEnv(t), cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{}), User1Only: true})
	must(t, err)
	for _, i := range []int{0, 1, 2, 4} {
		if m[ts[i].Input] != 1 {
			t.Errorf("%s: user2 행인데 다시 확인되지 않음 (%d회)", ts[i].Input, m[ts[i].Input])
		}
	}
	for _, i := range []int{3, 5} {
		if m[ts[i].Input] != 0 {
			t.Errorf("%s: 최근 확인한 user1 행인데 다시 확인됨", ts[i].Input)
		}
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	if s := st[normalizeAcctKey(ts[3].Input)]; s == nil || s.Result != acctResLogin {
		t.Errorf("user1 로그인실패 행이 바뀜: %+v", s)
	}
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	for _, i := range []int{0, 1, 2, 4} {
		if strings.Contains(todo, ts[i].Input+"\t") {
			t.Errorf("todo 에 user2 행 %s:\n%s", ts[i].Input, todo)
		}
	}
	if !strings.Contains(todo, ts[3].Input) {
		t.Errorf("todo 에 user1 로그인실패 행이 없음:\n%s", todo)
	}
}

func TestAcctUser2State(t *testing.T) {
	cases := []struct {
		st   acctState
		want bool
	}{
		{acctState{Result: acctResNoU2}, true},
		{acctState{Result: acctResRole}, true},
		{acctState{Result: acctResLogin, Detail: "user2(ops1) 로그인 거부"}, true},
		{acctState{Result: acctResLogin, Detail: "user1(admin) 비밀번호 다름"}, false},
		{acctState{Result: acctResNoU1}, false},
		{acctState{Result: acctResOK}, false},
	}
	for _, c := range cases {
		st := c.st
		if got := acctUser2State(&st); got != c.want {
			t.Errorf("%+v: %t", c.st, got)
		}
	}
	// 두 계정 cron 이 실제로 남기는 사유로도 확인 (user2 로그인실패·권한다름·user2없음 → true, user1 쪽 → false)
	tg := cronTargets(1)[0]
	for _, w := range []struct {
		res  string
		want bool
	}{{acctResLogin, true}, {acctResRole, true}, {acctResNoU2, true}, {acctResNoU1, false}, {acctResOK, false}} {
		res, det := classifyVerifyDetail(cronGroup(tg, w.res))
		if got := acctUser2State(&acctState{Result: res, Detail: det}); res != w.res || got != w.want {
			t.Errorf("%s: 분류 %s %q → %t", w.res, res, det, got)
		}
	}
}

// fix 기본(user1 만): user2 케이스(2·3·권한) 가 없고, user1 이 정상인 호스트는 이미 정상으로 todo 에서 빠진다.
func TestFixDefaultUser1Only(t *testing.T) {
	c1, c2, c3, c4 := fixMockNoU1(t), fixMockNoU2(t), fixMockBadU2(t), fixMockBadU1(t)
	noList := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) { // 2순위로만 접속 + 목록 못 읽음 → 확인불가
		o.User, o.Pass, o.OpenServiceRoot = fbUser, fbPass, true
		o.Accounts = &mockbmc.AccountOptions{Slots: []mockbmc.Account{fixU2()}}
		o.Fail = map[string]mockbmc.Fault{"GET /redfish/v1/AccountService/Accounts": {Status: 500}}
	})
	rc, _, dir := fixSetup(t, c1.URL(), c2.URL(), c3.URL(), c4.URL(), noList.URL())
	rc = acctScope(rc, false, false)
	var out bytes.Buffer
	res, err := runAccountFix(rc, u1OnlyEnv(t), &accountFlags{}, dir, fixPr(t, "y\nn\n", &out))
	must(t, err)
	want := []struct {
		in string
		cs int
	}{
		{inputOf(c1), fixCaseNoU1},
		{inputOf(c2), fixCaseOK},
		{inputOf(c3), fixCaseOK},
		{inputOf(c4), fixCaseU1Login},
		{inputOf(noList), fixCaseUnknown},
	}
	for _, w := range want {
		if r := fixRowFor(t, res, w.in); r.Case != w.cs {
			t.Errorf("%s: 케이스 %d (기대 %d) — %s", w.in, r.Case, w.cs, r.Detail)
		}
	}
	if _, ok := findMockAcct(c1, testUser); !ok {
		t.Error("케이스 1: user1 이 만들어지지 않음")
	}
	if n := noList.Writes(); n != 0 {
		t.Errorf("확인불가 호스트에 쓰기 %d건", n)
	}
	if _, ok := findMockAcct(c1, user2Name); !ok { // c1 에는 원래 user2 가 있었음 (그대로)
		t.Error("c1 의 user2 가 사라짐")
	}
	if _, ok := findMockAcct(c2, user2Name); ok {
		t.Error("user2 가 만들어짐")
	}
	if a, _ := findMockAcct(c3, user2Name); a.Password != "Wr0ng-pass" {
		t.Error("user2 비밀번호가 재설정됨")
	}
	for _, s := range []*mockbmc.Server{c1, c2, c3, c4} {
		if n := s.LoginFails(user2Name); n != 0 {
			t.Errorf("user2 로그인 시도 %d회", n)
		}
	}
	o := out.String()
	if !strings.Contains(o, fixCaseNoU1User1Only) || strings.Contains(o, fixCaseTitle[fixCaseU2]) || strings.Contains(o, fixCaseTitle[fixCaseU2Login]) {
		t.Errorf("묶음 제목:\n%s", o)
	}
	if strings.Contains(o, "user1+user2") {
		t.Errorf("user2 생성 안내가 나옴:\n%s", o)
	}
	noSecretsUnder(t, dir, o)
}

func TestFixManualTextUser1Only(t *testing.T) {
	r := fixRow{Case: fixCaseNoU1}
	txt := fixManualText(r, testUser, "", "")
	if strings.Contains(txt, "pass2") || strings.Contains(txt, "2. ") {
		t.Errorf("user2 안내가 나옴:\n%s", txt)
	}
	r.Case = fixCaseUnknown
	if txt := fixManualText(r, testUser, "", ""); strings.Contains(txt, "pass2") {
		t.Errorf("user2 안내가 나옴:\n%s", txt)
	}
}

// cmdAccount fix: -user2 없이 user2없음 todo 행은 user1 만 확인해 이미 정상으로 빠지고 user2 는 만들지 않는다.
func TestCmdAccountFixDefaultUser1Only(t *testing.T) {
	s := fixMockNoU2(t)
	env := newRTEnv(t, 0, "")
	f, err := os.OpenFile(env.conf, os.O_APPEND|os.O_WRONLY, 0o600)
	must(t, err)
	// pass2.enc 는 없다 — user1 만 볼 때는 읽지 않아야 함
	_, err = fmt.Fprintf(f, "user2=%s\npass2_file=%s\nuser2_role=Operator\ninsecure=true\n", user2Name, filepath.Join(env.dir, "none.enc"))
	must(t, err)
	must(t, f.Close())
	host := inputOf(s)
	env.writeFile(acctTodoName, "# 조치 필요 (bash bios.sh fix)", host+"\t127.0.0.1\tuser2없음\t-")
	out, err := rtCapture(t, func() error {
		return cmdAccount([]string{"fix", "-y", "-conf", env.conf, "-hosts", env.hosts, "-user", filepath.Join(env.dir, "no-user.txt"), "-rf-conf", filepath.Join(env.dir, "none")})
	})
	must(t, err)
	if _, ok := findMockAcct(s, user2Name); ok {
		t.Errorf("user2 가 만들어짐\n%s", out)
	}
	if n := s.LoginFails(user2Name); n != 0 {
		t.Errorf("user2 로그인 시도 %d회", n)
	}
	if todo := readFileT(t, filepath.Join(env.dir, acctTodoName)); strings.Contains(todo, host) {
		t.Errorf("이미 정상인데 todo 에 남음:\n%s", todo)
	}
	if !strings.Contains(out, "user1 만 확인·조치") {
		t.Errorf("out:\n%s", out)
	}
}

// TUI 기본: 점검 끝 계정 단계에서 user2 는 확인·생성하지 않고 user1 이 없는 호스트에 user1 만 만든다.
func TestTUIAccountStepDefaultUser1Only(t *testing.T) {
	a, b, o := acctFlowSetup(t)
	script := []flowStep{
		{"profile-result", "qq"},
		{"profile-result", "qq"},
	}
	_, err := runFlowAcct(t, biosTUIArgs{O: o, UserSet: true}, script, []string{"y"}, func(i int, f *biosFlow) {
		if i == 0 {
			if h := f.u.Check.Hosts[0]; h.user2 != "" {
				t.Errorf("A user2 를 확인함: %q", h.user2)
			}
		}
	})
	if err != nil {
		t.Fatalf("흐름 오류: %v", err)
	}
	if _, ok := findMockAcct(a, user2Name); ok {
		t.Errorf("A 에 user2 가 만들어짐")
	}
	if _, ok := findMockAcct(b, testUser); !ok {
		t.Errorf("B 에 user1 이 만들어지지 않음 %+v", b.Accounts())
	}
	if _, ok := findMockAcct(b, user2Name); ok {
		t.Errorf("B 에 user2 가 만들어짐")
	}
}

// 2026-12-21 통합: 서버별 관리자 계정(rf.conf host:<호스트>_user)도 user1 만 확인할 때 그대로 쓴다.
// 벤더 계정이 안 되는 서버에서 1순위가 거부되면 서버별 계정 1회로 접속해 같은 세션의 목록으로 user1 없음/비밀번호 다름을 가르고,
// user2 로그인은 하지 않는다 (세션 생성 = 1순위 1회 + 서버별 계정 1회).
func TestUser1OnlyHostAdmin(t *testing.T) {
	badU1 := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot = hostAdmUser, hostAdmPass, true
		o.Accounts = &mockbmc.AccountOptions{Slots: []mockbmc.Account{
			{UserName: testUser, Password: "different", RoleID: "Administrator", Enabled: true},
			{UserName: user2Name, Password: "whatever", RoleID: roleOperator, Enabled: true}}}
	})
	noU1 := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot, o.Accounts = hostAdmUser, hostAdmPass, true, &mockbmc.AccountOptions{}
	})
	tb, tn := acctTarget(t, badU1), acctTarget(t, noU1)
	env := u1OnlyEnv(t)
	env.fb = fbCreds(t, fbConf("hpe")+
		"host:"+tb.Input+"_user="+hostAdmUser+"\nhost:"+tb.Input+"_pass="+hostAdmPass+"\n"+
		"host:"+tn.Input+"_user="+hostAdmUser+"\nhost:"+tn.Input+"_pass="+hostAdmPass+"\n")

	for _, c := range []struct {
		name   string
		s      *mockbmc.Server
		tg     Target
		st     string
		fixCs  int
		listed bool
	}{
		{"user1 비밀번호 다름", badU1, tb, acctResLogin, fixCaseU1Login, true},
		{"user1 없음", noU1, tn, acctResNoU1, fixCaseNoU1, false},
	} {
		before := sessCount(c.s)
		g := env.probeVerify(c.tg)
		if len(g) != 1 {
			t.Fatalf("%s: user1 만 확인이면 칸 1개 (%d)", c.name, len(g))
		}
		h := g[0]
		if h.Source != credFallback || h.u1Listed != c.listed {
			t.Errorf("%s: Source=%q u1Listed=%t Status=%s Detail=%q", c.name, h.Source, h.u1Listed, h.Status, h.Detail)
		}
		if st, d := classifyVerifyDetail(g); st != c.st || strings.Contains(d, "user2") {
			t.Errorf("%s: 분류 %s %q", c.name, st, d)
		}
		if cs, _, _, _ := classifyFix(g); cs != c.fixCs {
			t.Errorf("%s: fix 케이스 %d (기대 %d)", c.name, cs, c.fixCs)
		}
		if d := sessCount(c.s) - before; d != 2 {
			t.Errorf("%s: 세션 생성 %d회 (기대 2: 1순위 + 서버별 계정, user2 없음)", c.name, d)
		}
	}
}

// crontab 줄: 바꾼 rf.conf 경로(RF_TOOL_CONF=)와 -user2 가 함께 들어간다.
func TestCronLineRFConfAndUser2(t *testing.T) {
	want := "0 0 * * * cd /opt/tool && RF_TOOL_CONF=/opt/tool/rf.conf bash account_verify.sh -cron -user2 >/dev/null 2>&1"
	if got := cronLineText("/opt/tool", "/opt/tool/rf.conf", true, false); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if got := cronLineText("/opt/tool", defaultRFConf, false, false); got != "0 0 * * * cd /opt/tool && bash account_verify.sh -cron >/dev/null 2>&1" {
		t.Errorf("기본 %q", got)
	}
}
