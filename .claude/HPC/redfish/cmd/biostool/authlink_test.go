package main

// 점검 끝에 auth_info 로 넘기고(authlink.go) 돌아온 서버를 다시 점검해 합치는 흐름 시험.

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

import ()

// runFlowAcct 는 runFlowTC 와 같되, 단계 이름이 없는 질문(계정 추가 확인 등)용 키를 extra 에서 하나씩 넣습니다
// (단계 키가 없을 때 TUI 가 키를 기다리기 시작하면 다음 것).
func runFlowAcct(t *testing.T, a biosTUIArgs, script []flowStep, extra []string, check func(i int, f *biosFlow)) (*flowRig, error) {
	t.Helper()
	pr, pw := io.Pipe()
	t.Cleanup(func() { pw.Close() })
	pending := ""
	var ui *TUI
	u, r := newTUIRigReader(t, pr, func(e *tuiEnv, _ *tuiRig) {
		e.Ready = func() {
			if k := pending; k != "" {
				pending = ""
				pw.Write([]byte(k))
			} else if len(extra) > 0 && ui != nil && ui.prompt != nil { // 진행 화면이 아니라 질문 상자가 떠 있을 때만
				k, rest := extra[0], extra[1:]
				extra = rest
				pw.Write([]byte(k))
			}
		}
	})
	ui = u
	fr := &flowRig{r: r}
	next := 0
	f := &biosFlow{ui: u, a: a}
	f.step = func(name string) {
		fr.steps = append(fr.steps, name)
		if next >= len(script) || script[next].name != name {
			t.Errorf("예상 밖 단계 %q (지나온 단계 %v)", name, fr.steps)
			pw.Close()
			return
		}
		if check != nil {
			check(next, f)
		}
		pending += script[next].keys
		next++
	}
	err := f.runAll(&fr.out, &fr.errOut)
	if next < len(script) {
		t.Errorf("지나가지 않은 단계 %v (지나온 단계 %v)", script[next:], fr.steps)
	}
	fr.f = f
	return fr, err
}

// 결과 폴더의 파일을 *_before.* 로 옮기고 합친 결과로 다시 쓴다. 두 번째 바꿈은 처음 것을 지킨다.
func TestReplaceRunResultsKeepsBefore(t *testing.T) {
	_, ua := startAllSrv(t, "hpe-dl360gen11", nil)
	_, ub := startAllSrv(t, "hpe-dl360gen11", nil)
	rc := checkRCFor(t, 2, "", ua, ub)
	fastCheck(t)
	run, err := doCheck(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow})
	must(t, err)
	_, err = writeResultCSVs(run.Dir, "profile_", profileLines(run.Hosts))
	must(t, err)
	read := func(n string) string {
		b, err := os.ReadFile(filepath.Join(run.Dir, n))
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		return string(b)
	}
	orig := read("result.tsv")
	origCSV := read("profile_summary.csv")
	if strings.Contains(orig, "MARK1") {
		t.Fatal("준비가 틀림")
	}

	merged := append([]*hostCheck(nil), run.Hosts...)
	h := *merged[0]
	h.Items = append([]itemResult(nil), h.Items...)
	h.Items[0].Current = "MARK1"
	merged[0] = &h
	paths, err := replaceRunResults(run.Dir, merged)
	must(t, err)
	if read("result_before.tsv") != orig || read("profile_summary_before.csv") != origCSV {
		t.Error("이전 파일이 *_before.* 로 보관되지 않음")
	}
	if got := read("result.tsv"); !strings.Contains(got, "MARK1") {
		t.Errorf("새 result.tsv 에 재점검 행이 없음:\n%s", got)
	}
	for _, n := range []string{"ok.txt", "fail.tsv", "ok_before.txt", "fail_before.tsv", "result.tsv", "result_before.tsv", "profile_summary.csv", "profile_summary_before.csv"} {
		st, err := os.Stat(filepath.Join(run.Dir, n))
		if err != nil {
			t.Errorf("%s 없음: %v", n, err)
		} else if st.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s 권한 %v (0600 이어야 함)", n, st.Mode().Perm())
		}
	}
	has := func(base string) bool {
		for _, p := range paths {
			if filepath.Base(p) == base {
				return true
			}
		}
		return false
	}
	if !has("result.tsv") || !has("ok.txt") || !has("fail.tsv") || !has("profile_summary.csv") {
		t.Errorf("돌려준 경로에 새 파일이 없음: %v", paths)
	}

	// 두 번째 바꿈: 처음 점검 결과(_before)는 그대로, result.tsv 는 두 번째 것.
	h2 := h
	h2.Items = append([]itemResult(nil), h.Items...)
	h2.Items[0].Current = "MARK2"
	merged[0] = &h2
	_, err = replaceRunResults(run.Dir, merged)
	must(t, err)
	if read("result_before.tsv") != orig {
		t.Error("두 번째 바꿈이 처음 점검 결과(_before)를 덮어씀")
	}
	if got := read("result.tsv"); !strings.Contains(got, "MARK2") || strings.Contains(got, "MARK1") {
		t.Errorf("두 번째 result.tsv 가 틀림:\n%s", got)
	}
}

// linkSrv 는 user1 이 없어 rf.conf 관리자로만 로그인되는 HPE 1대, 정상 1대, 둘 다 거부되는 1대, 응답 없는 1대입니다.
func linkEnv(t *testing.T) (made, okSrv, denied *mockbmc.Server, o *commonOpts, auth string) {
	t.Helper()
	t.Setenv(envLink, "")
	e, o := flowEnv(t, "")
	made = acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{})
	okSrv = acctMock(t, "dell-r660", &mockbmc.AccountOptions{Slots: dellPrimarySlots(), SlotStyle: true})
	denied = startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) { o.User, o.Pass, o.OpenServiceRoot = "someone", "else", true })
	auth = t.TempDir()
	must(t, os.WriteFile(filepath.Join(auth, "auth_info.sh"), nil, 0o755))
	must(t, os.WriteFile(filepath.Join(auth, linkVersionFile), []byte(linkVersion+"\n"), 0o644))
	conf, err := os.ReadFile(e.conf)
	must(t, err)
	must(t, os.WriteFile(e.conf, append(conf, "auth_info_dir="+auth+"\n"...), 0o600))
	o.rfConf = e.writeFile("rf.conf", strings.Split(strings.TrimRight(fbConf("hpe"), "\n"), "\n")...)
	h := func(s *mockbmc.Server) string { return strings.TrimPrefix(s.URL(), "https://") }
	o.user = e.writeFile("targets.txt", h(okSrv)+" ser", h(made)+" svr", h(denied), "127.0.0.1:1", h(made))
	o.profile = "VM"
	return
}

type linkCall struct {
	dir  string
	args []string
	list string
	n    int
}

// swapLink 는 auth_info 대신 fn 을 부르게 합니다.
func swapLink(t *testing.T, fn func(list, changed string) error) *linkCall {
	t.Helper()
	c := &linkCall{}
	old := linkRun
	linkRun = func(dir string, args []string, in *os.File) error {
		c.n++
		c.dir, c.args = dir, args
		get := func(k string) string {
			for i, a := range args {
				if a == k {
					return args[i+1]
				}
			}
			return ""
		}
		b, err := os.ReadFile(get("-list"))
		if err != nil {
			return err
		}
		c.list = string(b)
		return fn(get("-list"), get("-changed"))
	}
	t.Cleanup(func() { linkRun = old })
	return c
}

// 만들지 묻고 → auth_info 가 만든 서버만 다시 점검해 원래 결과 파일까지 합친다. biostool 은 계정을 쓰지 않는다.
func TestAccountLinkTUI(t *testing.T) {
	made, okSrv, denied, o, auth := linkEnv(t)
	c := swapLink(t, func(list, changed string) error {
		rows, err := readHandoff(list)
		must(t, err)
		var done []Target
		for _, r := range rows {
			if r.Why == linkFallback {
				made.AddAccount(mockbmc.Account{UserName: testUser, Password: testPass, RoleID: "Administrator", Enabled: true})
				done = append(done, r.Target)
			}
		}
		return writeLinkResult(changed, "/x/account_result.tsv", done)
	})
	script := []flowStep{{"profile-result", "qq"}, {"profile-result", "qq"}}
	var okCalls int
	fr, err := runFlowAcct(t, biosTUIArgs{O: o, UserSet: true}, script, []string{"y"}, func(i int, f *biosFlow) {
		switch i {
		case 0:
			okCalls = okSrv.CallCount() + denied.CallCount()
		case 1:
			if n := okSrv.CallCount() + denied.CallCount(); n != okCalls {
				t.Errorf("바뀌지 않은 서버에 다시 접속함 (%d → %d)", okCalls, n)
			}
			for _, h := range f.u.Check.Hosts {
				if strings.HasSuffix(made.URL(), ":"+h.Target.Port) && h.CredSource != credPrimary {
					t.Errorf("재점검 결과가 합쳐지지 않음: %s %s", h.Status, h.CredSource)
				}
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.n != 1 || c.dir != auth || c.args[0] != "handoff" {
		t.Errorf("연결 %d번 %s %v", c.n, c.dir, c.args)
	}
	rows := strings.Split(strings.TrimSpace(c.list), "\n")[2:]
	if len(rows) != 2 || !strings.Contains(rows[0], "\tsvr\t"+linkFallback) || !strings.Contains(rows[1], linkAuthFail) { // 응답 없음·정상·두 번 적은 서버는 넘기지 않음
		t.Errorf("넘긴 목록:\n%s", c.list)
	}
	for _, s := range append(append([]string{c.list}, c.args...), fr.out.String(), fr.screen()) {
		if strings.Contains(s, testPass) || strings.Contains(s, fbPass) || strings.Contains(s, fbUser) {
			t.Error("비밀번호·관리자 이름이 보임")
		}
	}
	sc, out := fr.screen(), fr.out.String()
	for _, w := range []string{"user1 으로 로그인되지 않은 서버 2대", "만들 수 있음", "관리자 입력 필요", "접속하지 못한 서버 1대", "계정은 auth_info 가 만듭니다", "계정을 만들까요? [user1 1대]"} {
		if !strings.Contains(sc, w) {
			t.Errorf("화면에 %q 없음", w)
		}
	}
	dir := filepath.ToSlash(fr.f.u.Check.Dir)
	for _, w := range []string{"결과 저장: " + dir + "/result.tsv", "계정 결과: /x/account_result.tsv"} {
		if !strings.Contains(out, w) {
			t.Errorf("출력에 %q 없음:\n%s", w, out)
		}
	}
	if _, err := os.Stat(filepath.Join(fr.f.u.Check.Dir, "result_before.tsv")); err != nil {
		t.Error(err)
	}
	for _, s := range []*mockbmc.Server{made, okSrv, denied} {
		if n := s.Writes(); n != 0 {
			t.Errorf("점검이 BMC 에 씀 %d건", n)
		}
		if n := s.Count("GET", "/redfish/v1/AccountService"); n != 0 {
			t.Errorf("biostool 이 계정 목록을 읽음 %d건", n)
		}
	}
}

// n 이면 넘기지 않고, 넘길 서버가 없으면 묻지도 않는다.
func TestAccountLinkDeclineOrNothing(t *testing.T) {
	_, okSrv, _, o, _ := linkEnv(t)
	c := swapLink(t, func(string, string) error { return nil })
	fr, err := runFlowAcct(t, biosTUIArgs{O: o, UserSet: true}, []flowStep{{"profile-result", "qq"}}, []string{"n"}, nil)
	must(t, err)
	if c.n != 0 || !strings.Contains(fr.errOut.String(), "bash bios.sh account") {
		t.Errorf("연결 %d번, 안내: %s", c.n, fr.errOut.String())
	}
	o.rfPicked = nil
	must(t, os.WriteFile(o.user, []byte(strings.TrimPrefix(okSrv.URL(), "https://")+"\n"), 0o600))
	fr, err = runFlowAcct(t, biosTUIArgs{O: o, UserSet: true}, []flowStep{{"profile-result", "qq"}}, nil, nil)
	must(t, err)
	if c.n != 0 || strings.Contains(fr.screen(), "계정 생성") {
		t.Error("넘길 서버가 없는데 물음")
	}
}

// 터미널(-plain) 쪽: 묻는 조건, 되부르기 막기, auth_info 가 없을 때.
func TestAccountLinkTerminal(t *testing.T) {
	made, _, _, o, auth := linkEnv(t)
	fastCheck(t)
	rc, err := prepare(o, "", "")
	must(t, err)
	run, err := doCheck(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow})
	must(t, err)
	c := swapLink(t, func(list, changed string) error { return writeLinkResult(changed, "", nil) })
	offer := func(in string, mod func(l *linkOpts)) string {
		t.Helper()
		var out bytes.Buffer
		l := o.link(false, false)
		if mod != nil {
			mod(&l)
		}
		c.n = 0
		must(t, offerAccountLink(rc, run, l, feedStdin(t, in), &out, false))
		return out.String()
	}
	if out := offer("\n", nil); c.n != 1 || !strings.Contains(out, "[Y/n]") {
		t.Errorf("빈 입력은 예 (예전과 같음): %d\n%s", c.n, out)
	}
	if !strings.Contains(strings.Join(c.args, " "), "-rf-conf "+o.rfConf) { // -rf-conf 로 준 파일은 그대로 넘긴다
		t.Errorf("인자 %v", c.args)
	}
	if out := offer("n\n", nil); c.n != 0 || !strings.Contains(out, linkLater) {
		t.Errorf("n: %d\n%s", c.n, out)
	}
	if out := offer("", nil); c.n != 0 || !strings.Contains(out, linkLater) {
		t.Errorf("입력 끝: %d\n%s", c.n, out)
	}
	if out := offer("y\n", func(l *linkOpts) { l.NoAsk = true }); c.n != 0 || strings.Contains(out, "만들까요") {
		t.Errorf("-no-prompt: %d\n%s", c.n, out)
	}
	if offer("", func(l *linkOpts) { l.DryRun = true }); c.n != 1 || !strings.Contains(strings.Join(c.args, " "), "-dry-run") {
		t.Errorf("-dry-run: %d %v", c.n, c.args)
	}
	old := stdinIsTerminal
	in := feedStdin(t, "y\n")
	stdinIsTerminal = func(*os.File) bool { return false }
	var b bytes.Buffer
	c.n = 0
	must(t, offerAccountLink(rc, run, o.link(false, false), in, &b, false))
	stdinIsTerminal = old
	if c.n != 0 || !strings.Contains(b.String(), "묻지 않습니다") {
		t.Errorf("터미널 아님: %d\n%s", c.n, b.String())
	}
	t.Setenv(envLink, "1") // auth_info 에서 온 실행
	if out := offer("y\n", nil); c.n != 0 || out != "" {
		t.Errorf("되부름: %d %q", c.n, out)
	}
	if _, err := handOff(auth, run, collectLink(run, false), o.link(false, false), os.Stdin); err == nil || c.n != 0 {
		t.Errorf("되부름을 막지 않음: %v", err)
	}
	t.Setenv(envLink, "")
	must(t, os.Remove(filepath.Join(auth, "auth_info.sh")))
	if out := offer("y\n", nil); c.n != 0 || !strings.Contains(out, "bash install.sh") {
		t.Errorf("auth_info 없음: %d\n%s", c.n, out)
	}
	if made.Writes() != 0 {
		t.Error("biostool 이 BMC 에 씀")
	}
}

func TestAuthDirProblem(t *testing.T) {
	d, tool := t.TempDir(), t.TempDir()
	w := func(n, v string) { must(t, os.WriteFile(filepath.Join(d, n), []byte(v), 0o644)) }
	check := func(want string) {
		t.Helper()
		if got := authDirProblem(d, tool); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%q, 기대 %q", got, want)
		}
	}
	check("설치 폴더가 아님")
	w("auth_info.sh", "")
	check("예전 판")
	w(linkVersionFile, "0\n")
	check("버전이 맞지 않음")
	w(linkVersionFile, linkVersion+"\n")
	check("")
	tool = d
	check("같은 폴더")
	d = filepath.Join(d, "none")
	check("없음")
}

func TestAskAuthDir(t *testing.T) {
	good := t.TempDir()
	must(t, os.WriteFile(filepath.Join(good, "auth_info.sh"), nil, 0o644))
	must(t, os.WriteFile(filepath.Join(good, linkVersionFile), []byte(linkVersion), 0o644))
	_, conf, c := rfTree(t, nil)
	a, out := askWith("1\nrel\n/none\n" + good + "/\n")
	d, err := askAuthDir(a, c, conf, "/opt/x", "없음")
	if err != nil || d != good || !strings.Contains(out.String(), "전체 경로를 입력") || !strings.Contains(out.String(), "쓸 수 없습니다: 없음") {
		t.Errorf("%q %v\n%s", d, err, out)
	}
	if c2, err := loadConf(conf); err != nil || c2.AuthInfoDir != good {
		t.Errorf("저장: %v %+v", err, c2)
	}
	for in, w := range map[string]string{"2\n": "bash install.sh", "3\n": "취소했습니다", "": "취소했습니다"} {
		a, out := askWith(in)
		if d, err := askAuthDir(a, c, conf, "/opt/x", "없음"); d != "" || err != nil || !strings.Contains(out.String(), w) {
			t.Errorf("%q: %q %v\n%s", in, d, err, out)
		}
	}
}

func TestReadHandoffRejects(t *testing.T) {
	p := filepath.Join(t.TempDir(), "l")
	for _, s := range []string{"", "# auth_info handoff 0\n", handoffHeader + "\na\tb\n", handoffHeader + "\nbad host\t1\t-\t-\t-\tFALLBACK\t-\t-\t-\t-\n",
		handoffHeader + "\nh\t1\t-\t-\t-\tOTHER\t-\t-\t-\t-\n"} {
		must(t, os.WriteFile(p, []byte(s), 0o600))
		if r, err := readHandoff(p); err == nil {
			t.Errorf("%q 를 받아들임: %+v", s, r)
		}
	}
}
