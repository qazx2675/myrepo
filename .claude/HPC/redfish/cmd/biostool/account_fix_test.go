package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"biostool/internal/mockbmc"
)

// account fix 시험. 케이스별 mock:
//   1 user1 없음        : user2 만 있음 → rf.conf 관리자로 user1 생성
//   2 user2 없음        : user1 만 있음 → user1 세션으로 user2 생성
//   3 user2 로그인 실패 : user2 비밀번호가 다름 → user2 재설정
//   4 user1 로그인 실패 : user1 비밀번호가 다름 → rf.conf 관리자로 user1 재설정 (따로 확인)
//   5 통신불가          : 닫힌 포트

func fixU2() mockbmc.Account {
	return mockbmc.Account{UserName: user2Name, Password: user2Pass, RoleID: "Operator", Enabled: true}
}

func fixMockNoU1(t *testing.T) *mockbmc.Server {
	return acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: []mockbmc.Account{fixU2()}})
}
func fixMockNoU2(t *testing.T) *mockbmc.Server {
	return acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed(user2Pass, false)})
}
func fixMockBadU2(t *testing.T) *mockbmc.Server {
	return acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("Wr0ng-pass", true)})
}
func fixMockBadU1(t *testing.T) *mockbmc.Server {
	return acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: []mockbmc.Account{
		{UserName: testUser, Password: "different", RoleID: "Administrator", Enabled: true}, fixU2()}})
}

const fixUnreach = "127.0.0.1:1" // 닫힌 포트 → 통신불가

// fixSetup 은 inputs(mock URL 또는 주소)를 대상으로 하는 rc·env 와 그 대상을 모두 적은 todo 가 있는 툴 폴더를 만듭니다.
func fixSetup(t *testing.T, inputs ...string) (*runContext, *acctEnv, string) {
	t.Helper()
	rc := checkRCFor(t, 1, "", inputs...)
	rc.Conf.User2 = user2Name
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("# 조치 필요 (bash bios.sh fix)\n# host\tip\t상태\tdetail\n")
	for _, tg := range rc.Targets {
		b.WriteString(tg.Input + "\t" + tg.IP + "\t로그인실패\t-\n")
	}
	must(t, os.WriteFile(filepath.Join(dir, acctTodoName), []byte(b.String()), 0o600))
	return rc, env, dir
}

func fixPr(t *testing.T, input string, out *bytes.Buffer) acctPrompter {
	t.Helper()
	return newTermPrompter(feedStdin(t, input), out, true)
}

func fixRowFor(t *testing.T, res fixResult, input string) fixRow {
	t.Helper()
	for _, r := range res.Rows {
		if r.Key == normalizeAcctKey(input) {
			return r
		}
	}
	t.Fatalf("결과에 %s 없음: %+v", input, res.Rows)
	return fixRow{}
}

func inputOf(s *mockbmc.Server) string { return strings.TrimPrefix(s.URL(), "https://") }

func TestFixCasesGrouped(t *testing.T) {
	c1, c2, c3, c4 := fixMockNoU1(t), fixMockNoU2(t), fixMockBadU2(t), fixMockBadU1(t)
	rc, env, dir := fixSetup(t, c1.URL(), c2.URL(), c3.URL(), c4.URL(), fixUnreach)
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{}, dir, fixPr(t, "y\nn\n", &out))
	must(t, err)
	want := []struct {
		in       string
		cs       int
		res      string
		mockWrit bool
	}{
		{inputOf(c1), fixCaseNoU1, fixResOK, true},
		{inputOf(c2), fixCaseU2, fixResOK, true},
		{inputOf(c3), fixCaseU2Login, fixResOK, true},
		{inputOf(c4), fixCaseU1Login, fixResHold, false},
		{fixUnreach, fixCaseUnreach, fixResUnreach, false},
	}
	for _, w := range want {
		r := fixRowFor(t, res, w.in)
		if r.Case != w.cs || r.Result != w.res {
			t.Errorf("%s: 케이스 %d 결과 %s (기대 %d %s) — %s", w.in, r.Case, r.Result, w.cs, w.res, r.Detail)
		}
	}
	if n := c4.Writes(); n != 0 {
		t.Errorf("보류한 user1 호스트에 쓰기 %d건", n)
	}
	if a, ok := findMockAcct(c1, testUser); !ok || a.Password != testPass {
		t.Errorf("케이스 1: user1 이 만들어지지 않음 %+v", a)
	}
	if a, ok := findMockAcct(c2, user2Name); !ok || a.Password != user2Pass {
		t.Errorf("케이스 2: user2 가 만들어지지 않음 %+v", a)
	}
	if a, _ := findMockAcct(c3, user2Name); a.Password != user2Pass {
		t.Errorf("케이스 3: user2 비밀번호가 재설정되지 않음")
	}
	o := out.String()
	for _, cs := range []int{fixCaseNoU1, fixCaseU2, fixCaseU2Login, fixCaseU1Login, fixCaseUnreach} {
		if !strings.Contains(o, fixCaseTitle[cs]) {
			t.Errorf("묶음 제목 없음: %s", fixCaseTitle[cs])
		}
	}
	// 목록은 케이스 순서대로
	if i1, i4 := strings.Index(o, fixCaseTitle[fixCaseNoU1]), strings.Index(o, fixCaseTitle[fixCaseU1Login]); i1 < 0 || i4 < i1 {
		t.Errorf("케이스 순서가 다름")
	}
	noSecretsUnder(t, dir, o)
}

func TestFixUser1ResetSeparateAsk(t *testing.T) {
	c2, c4 := fixMockNoU2(t), fixMockBadU1(t)
	rc, env, dir := fixSetup(t, c2.URL(), c4.URL())
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{}, dir, fixPr(t, "y\nn\n", &out))
	must(t, err)
	o := out.String()
	if strings.Count(o, fixUser1Question+" [y/N]") != 1 {
		t.Errorf("user1 재설정 질문이 따로 한 번 나오지 않음:\n%s", o)
	}
	if i, j := strings.Index(o, "1~3 케이스"), strings.Index(o, fixUser1Question); i < 0 || j < i {
		t.Errorf("1~3 질문 뒤에 user1 질문이 와야 함")
	}
	if r := fixRowFor(t, res, inputOf(c2)); r.Result != fixResOK {
		t.Errorf("케이스 2 결과 %s (%s)", r.Result, r.Detail)
	}
	if r := fixRowFor(t, res, inputOf(c4)); r.Result != fixResHold {
		t.Errorf("케이스 4 결과 %s", r.Result)
	}
	if n := c4.Writes(); n != 0 {
		t.Errorf("N 인데 user1 호스트에 쓰기 %d건", n)
	}
	hold := readFileT(t, filepath.Join(dir, acctHoldName))
	if !strings.HasPrefix(hold, acctHoldHeader+"\n") || !strings.Contains(hold, inputOf(c4)+"\t") || strings.Contains(hold, inputOf(c2)) {
		t.Errorf("보류 파일:\n%s", hold)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(dir, acctHoldName))
		must(t, err)
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("보류 파일 권한 %v", fi.Mode().Perm())
		}
	}
	// todo 에서 성공 호스트는 빠지고, 보류 호스트는 남는다
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	if strings.Contains(todo, inputOf(c2)) || !strings.Contains(todo, inputOf(c4)) {
		t.Errorf("todo:\n%s", todo)
	}

	// 다시 실행: 보류 파일에서도 읽고, 기본(빈 입력)은 N 이라 그대로 보류
	var out2 bytes.Buffer
	res2, err := runAccountFix(rc, env, &accountFlags{}, dir, fixPr(t, "\n", &out2))
	must(t, err)
	if len(res2.Rows) != 1 || res2.Rows[0].Result != fixResHold {
		t.Errorf("재실행 결과 %+v", res2.Rows)
	}
	noSecretsUnder(t, dir, o+out2.String())
}

func TestFixUser1ResetYes(t *testing.T) {
	c4 := fixMockBadU1(t)
	rc, env, dir := fixSetup(t, c4.URL())
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{yes: true}, dir, fixPr(t, "", &out))
	must(t, err)
	r := fixRowFor(t, res, inputOf(c4))
	if r.Case != fixCaseU1Login || r.Result != fixResOK {
		t.Fatalf("결과 %d %s (%s)\n%s", r.Case, r.Result, r.Detail, out.String())
	}
	var patches []mockbmc.Call
	for _, c := range c4.Calls() {
		if c.Method == "PATCH" {
			patches = append(patches, c)
		}
		if c.Method == "POST" && !strings.Contains(c.Path, "Sessions") {
			t.Errorf("POST 가 있으면 안 됨: %s", c.Path)
		}
		if c.Method == "DELETE" && !strings.Contains(c.Path, "Sessions") {
			t.Errorf("DELETE 가 있으면 안 됨: %s", c.Path)
		}
	}
	if len(patches) != 1 {
		t.Fatalf("PATCH %d건 (기대 1)", len(patches))
	}
	var body map[string]interface{}
	must(t, json.Unmarshal([]byte(patches[0].Body), &body))
	if len(body) != 1 || body["Password"] == nil {
		t.Errorf("PATCH 본문 키가 Password 하나가 아님: %v", keysOf(body))
	}
	if a, _ := findMockAcct(c4, testUser); a.Password != testPass {
		t.Errorf("user1 비밀번호가 바뀌지 않음")
	}
	if a, _ := findMockAcct(c4, fbUser); a.UserName != "" && a.Password != fbPass {
		t.Errorf("rf.conf 관리자 비밀번호가 바뀜")
	}
	if !strings.Contains(out.String(), "(-y)") {
		t.Errorf("-y 응답 표시 없음")
	}
	if _, err := os.Stat(filepath.Join(dir, acctHoldName)); !os.IsNotExist(err) {
		t.Errorf("성공했는데 보류 파일이 남음")
	}
	noSecretsUnder(t, dir, out.String())
}

func keysOf(m map[string]interface{}) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	return k
}

func TestFixUser1ResetNoAdmin(t *testing.T) {
	// resetUser1Pass 자체: rf.conf 에 그 벤더 관리자가 없으면 RESET_FAIL + 사유
	c4 := fixMockBadU1(t)
	env := acctEnvFor(t, "dell")
	twoSpecs(env, roleOperator)
	h := newAcctHost(acctTarget(t, c4), "reset1")
	env.resetUser1Pass(h)
	if h.Status != acctResetFail || !strings.Contains(h.Detail, "rf.conf 에") || !strings.Contains(h.Detail, "관리자 계정 없음") {
		t.Errorf("status %s detail %q", h.Status, h.Detail)
	}
	if n := c4.Writes(); n != 0 {
		t.Errorf("쓰기 %d건", n)
	}
}

func TestFixSuccessUpdatesState(t *testing.T) {
	c2 := fixMockNoU2(t)
	bad := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot = fbUser, fbPass, true
		o.Accounts = &mockbmc.AccountOptions{Slots: verifySeed("Wr0ng-pass", true)}
		o.Fail = map[string]mockbmc.Fault{"PATCH /redfish/v1/AccountService/Accounts/*": {Status: 400}}
	})
	rc, env, dir := fixSetup(t, c2.URL(), bad.URL())
	k2, kb := normalizeAcctKey(inputOf(c2)), normalizeAcctKey(inputOf(bad))
	old := time.Now().AddDate(0, -2, 0).Format("2006-01-02")
	m := map[string]*acctState{
		k2: {Host: k2, Checked: old, Result: acctResNoU2, FixFails: 1},
		kb: {Host: kb, Checked: old, Result: acctResLogin, FixFails: 1},
	}
	must(t, saveAcctState(acctStatePath(dir), m))
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{yes: true}, dir, fixPr(t, "", &out))
	must(t, err)
	if r := fixRowFor(t, res, inputOf(bad)); r.Result != fixResFail {
		t.Fatalf("실패 호스트 결과 %s (%s)", r.Result, r.Detail)
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	s2 := st[k2]
	today := time.Now().Format("2006-01-02")
	if s2 == nil || s2.Result != acctResOK || s2.FixFails != 0 || s2.Checked != today {
		t.Errorf("성공 호스트 상태 %+v", s2)
	}
	if sb := st[kb]; sb == nil || sb.FixFails != 2 || sb.Result == acctResOK {
		t.Errorf("실패 호스트 상태 %+v", sb)
	}
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	if strings.Contains(todo, inputOf(c2)) || !strings.Contains(todo, inputOf(bad)) {
		t.Errorf("todo:\n%s", todo)
	}
	if len(res.Failed()) != 1 || res.Failed()[0] != kb {
		t.Errorf("Failed() = %v", res.Failed())
	}
	noSecretsUnder(t, dir, out.String())
}

func TestFixResultTableReadable(t *testing.T) {
	c2, c4 := fixMockNoU2(t), fixMockBadU1(t)
	rc, env, dir := fixSetup(t, c2.URL(), c4.URL(), fixUnreach)
	fixNow = func() time.Time { return time.Date(2026, 12, 18, 9, 30, 5, 0, time.Local) }
	t.Cleanup(func() { fixNow = time.Now })
	var out bytes.Buffer
	_, err := runAccountFix(rc, env, &accountFlags{}, dir, fixPr(t, "y\nn\n", &out))
	must(t, err)
	o := out.String()
	t.Logf("출력:\n%s", o)
	res := o[strings.Index(o, "== 조치 결과"):]
	if !strings.Contains(res, "성공 1 / 실패 0 / 보류 1 / 통신불가 1") {
		t.Errorf("요약줄 없음:\n%s", res)
	}
	// 머리줄과 각 줄의 "결과" 칸 시작 위치(표시 폭)가 같다
	lines := strings.Split(res, "\n")
	for i, l := range lines {
		if !strings.Contains(l, "호스트") || !strings.Contains(l, "결과") {
			continue
		}
		col := dispWidth(l[:strings.Index(l, "결과")])
		row := lines[i+1]
		at := -1 // 결과 값이 머리 "결과" 와 같은 표시 폭 위치에 있는가 (케이스 칸의 "통신불가" 는 건너뜀)
		for _, w := range []string{fixResOK, fixResHold, fixResUnreach} {
			for off := 0; ; {
				j := strings.Index(row[off:], w)
				if j < 0 {
					break
				}
				if d := dispWidth(row[:off+j]); d == col {
					at = d
				}
				off += j + len(w)
			}
		}
		if at != col {
			t.Errorf("결과 칸이 맞지 않음 (머리 %d, 줄 %d):\n%s\n%s", col, at, l, row)
		}
	}
	if strings.Contains(o, "\x1b[") {
		t.Errorf("색 끔인데 색 코드가 있음")
	}
	p := filepath.Join(dir, "account_fix_20261218_093005.tsv")
	tsv := readFileT(t, p)
	if !strings.HasPrefix(tsv, "host\tip\tcase\taction\tresult\tdetail\n") || strings.Count(tsv, "\n") != 4 {
		t.Errorf("tsv:\n%s", tsv)
	}
	if !strings.Contains(o, "account_fix_20261218_093005.tsv") {
		t.Errorf("결과 파일 경로를 출력하지 않음")
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(p)
		must(t, err)
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("tsv 권한 %v", fi.Mode().Perm())
		}
	}
	// 색을 켜면 성공 초록·보류 노랑
	var b bytes.Buffer
	printFixTable(&b, []fixRow{{Host: "a", Case: 2, CaseText: "x", Action: "y", Result: fixResOK}, {Host: "b", Case: 4, CaseText: "x", Action: "y", Result: fixResHold}, {Host: "c", Case: 3, CaseText: "x", Action: "y", Result: fixResFail}}, painter{true}, 0, true)
	pt := painter{true}
	for _, s := range []string{pt.green(fixResOK), pt.yellow(fixResHold), pt.red(fixResFail)} {
		if !strings.Contains(b.String(), strings.TrimSuffix(s, "\x1b[0m")) {
			t.Errorf("색 없음: %q in\n%q", s, b.String())
		}
	}
	noSecretsUnder(t, dir, o)
}

func TestFixReadsDirtyTodo(t *testing.T) {
	c2 := fixMockNoU2(t)
	rc, env, dir := fixSetup(t, c2.URL())
	in := inputOf(c2)
	muted := "muted-host-m"
	dirty := "\ufeff# 조치 필요 (bash bios.sh fix)\r\n" +
		"\r\n" +
		"   \n" +
		"#muted\tother-m\t-\t로그인실패\t-\n" +
		"\x00\x01garbage line\n" +
		"한글호스트\t-\t로그인실패\t-\n" +
		in + "\t127.0.0.1\t로그인실패\tuser2(ops1) 로그인 거부\r\n" +
		in + "\n" + // 중복
		muted + "\t10.0.0.9\t로그인실패\t-\n"
	must(t, os.WriteFile(filepath.Join(dir, acctTodoName), []byte(dirty), 0o600))
	km := normalizeAcctKey(muted)
	must(t, saveAcctState(acctStatePath(dir), map[string]*acctState{km: {Host: km, Muted: true, Result: acctResLogin}}))

	es, skipped, err := readFixEntries(dir)
	must(t, err)
	if len(es) != 2 || es[0].Input != in || es[0].IP != "127.0.0.1" || skipped != 2 {
		t.Fatalf("항목 %+v, 건너뜀 %d", es, skipped)
	}
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{yes: true}, dir, fixPr(t, "", &out))
	must(t, err)
	if len(res.Rows) != 1 || res.Rows[0].Result != fixResOK {
		t.Errorf("결과 %+v\n%s", res.Rows, out.String())
	}
	if !strings.Contains(out.String(), "제안 중지 1대 제외") || !strings.Contains(out.String(), "읽을 수 없는 줄 2개") {
		t.Errorf("제외·건너뜀 안내 없음:\n%s", out.String())
	}

	// user.txt(rc.Targets)에 없는 호스트도 파일의 IP 열로 접속한다 (여기선 닫힌 443 → 통신불가)
	ts := fixTargets(&runContext{}, []fixEntry{{Key: "nohost-m", Input: "nohost-m", IP: "127.0.0.1"}})
	if ts[0].IP != "127.0.0.1" || ts[0].Err != "" || ts[0].Input != "nohost-m" {
		t.Errorf("IP 열 대체 %+v", ts[0])
	}
	// 파일이 둘 다 없으면 오류 없이 대상 0
	es, _, err = readFixEntries(t.TempDir())
	if err != nil || len(es) != 0 {
		t.Errorf("빈 폴더: %v %v", es, err)
	}
}

func TestFixNoPromptListsOnly(t *testing.T) {
	c2, c4 := fixMockNoU2(t), fixMockBadU1(t)
	rc, env, dir := fixSetup(t, c2.URL(), c4.URL())
	before := readFileT(t, filepath.Join(dir, acctTodoName))
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{noPrompt: true, yes: true}, dir, fixPr(t, "y\ny\n", &out))
	must(t, err)
	if c2.Writes()+c4.Writes() != 0 {
		t.Errorf("-no-prompt 인데 BMC 쓰기")
	}
	if strings.Contains(out.String(), "[y/N]") {
		t.Errorf("-no-prompt 인데 물음")
	}
	if len(res.Rows) != 2 || !strings.Contains(out.String(), fixCaseTitle[fixCaseU1Login]) {
		t.Errorf("목록 %+v", res.Rows)
	}
	fixNoFileChanges(t, dir, before)
}

func TestFixDryRunNoWrites(t *testing.T) {
	c1, c2, c3, c4 := fixMockNoU1(t), fixMockNoU2(t), fixMockBadU2(t), fixMockBadU1(t)
	rc, env, dir := fixSetup(t, c1.URL(), c2.URL(), c3.URL(), c4.URL())
	env.dryRun = true
	before := readFileT(t, filepath.Join(dir, acctTodoName))
	var out bytes.Buffer
	res, err := runAccountFix(rc, env, &accountFlags{}, dir, fixPr(t, "", &out))
	must(t, err)
	for _, s := range []*mockbmc.Server{c1, c2, c3, c4} {
		if n := s.Writes(); n != 0 {
			t.Errorf("dry-run 인데 쓰기 %d건", n)
		}
	}
	for _, r := range res.Rows {
		if r.Result != fixResPlan {
			t.Errorf("%s: 결과 %s (%s)", r.Host, r.Result, r.Detail)
		}
	}
	if strings.Contains(out.String(), "[y/N]") {
		t.Errorf("dry-run 인데 물음")
	}
	fixNoFileChanges(t, dir, before)
	noSecretsUnder(t, dir, out.String())
}

// fixNoFileChanges 는 todo 가 그대로이고 상태·보류·결과 파일이 생기지 않았는지 봅니다.
func fixNoFileChanges(t *testing.T, dir, todoBefore string) {
	t.Helper()
	if got := readFileT(t, filepath.Join(dir, acctTodoName)); got != todoBefore {
		t.Errorf("todo 가 바뀜:\n%s", got)
	}
	for _, p := range []string{acctStatePath(dir), filepath.Join(dir, acctHoldName)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s 가 생김", p)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "account_fix_*.tsv")); len(m) != 0 {
		t.Errorf("결과 파일이 생김: %v", m)
	}
}
