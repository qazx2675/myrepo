//go:build acctonly

package main

// auth_info 쪽: bios.sh 가 넘긴 목록으로 계정을 만든다 (cmdHandoff).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

import ()

func TestHandoffCreates(t *testing.T) {
	made, _, denied, o, _ := linkEnv(t)
	fastCheck(t)
	dir := t.TempDir() // auth_info 폴더 (결과·상태는 여기에)
	wd, _ := os.Getwd()
	must(t, os.Chdir(dir))
	defer os.Chdir(wd)
	t.Setenv("AUTH_INFO_HOME", dir)
	list, changed := filepath.Join(dir, "l.tsv"), filepath.Join(dir, "c.txt")
	h := func(s *mockbmc.Server, st, src string) *hostCheck {
		c := newHostCheck(checkRCFor(t, 1, "", s.URL()).Targets[0])
		c.Status, c.CredSource, c.Target.Tag = st, src, "svr"
		return c
	}
	must(t, writeHandoff(list, linkSet{Fallback: []*hostCheck{h(made, "", credFallback)}, AuthFail: []*hostCheck{h(denied, StatusAuthFail, "")}}))
	args := []string{"-list", list, "-changed", changed, "-conf", o.conf, "-rf-conf", o.rfConf}
	run := func(in string, extra ...string) string {
		t.Helper()
		old := os.Stdin
		os.Stdin = feedStdin(t, in)
		defer func() { os.Stdin = old }()
		return captureStdout(t, func() error { return cmdHandoff(append(append([]string(nil), args...), extra...)) })
	}
	out := run("", "-dry-run")
	if made.Writes() != 0 || !strings.Contains(out, "dry-run") {
		t.Fatalf("dry-run 이 씀 (%d)\n%s", made.Writes(), out)
	}
	n := denied.CallCount()
	out = run("\ny\n") // 관리자 ID 는 빈 입력으로 건너뜀
	if _, ok := findMockAcct(made, testUser); !ok {
		t.Errorf("user1 이 만들어지지 않음\n%s", out)
	}
	if strings.Contains(out, "계정을 만들까요") {
		t.Errorf("같은 질문을 다시 함\n%s", out)
	}
	if denied.CallCount() != n+0 && denied.Writes() != 0 {
		t.Errorf("거부된 서버에 씀")
	}
	b, err := os.ReadFile(changed)
	must(t, err)
	if !strings.Contains(string(b), strings.TrimPrefix(made.URL(), "https://")) || strings.Contains(string(b), strings.TrimPrefix(denied.URL(), "https://")) {
		t.Errorf("바뀐 목록:\n%s", b)
	}
	if !strings.Contains(string(b), "/account_result.tsv\n") {
		t.Errorf("결과 파일 경로가 없음:\n%s", b)
	}
	noSecretsUnder(t, dir, out)
}

// user1 이 거부된 서버에 user1 로 다시 로그인하지 않는다 (계정 잠금 방지).
func TestHandoffDoesNotRetryUser1(t *testing.T) {
	_, _, denied, o, _ := linkEnv(t)
	dir := t.TempDir()
	list := filepath.Join(dir, "l.tsv")
	c := newHostCheck(checkRCFor(t, 1, "", denied.URL()).Targets[0])
	c.Status = StatusAuthFail
	must(t, writeHandoff(list, linkSet{AuthFail: []*hostCheck{c}}))
	wd, _ := os.Getwd()
	must(t, os.Chdir(dir))
	defer os.Chdir(wd)
	old := os.Stdin
	os.Stdin = feedStdin(t, "\ny\n")
	defer func() { os.Stdin = old }()
	captureStdout(t, func() error {
		return cmdHandoff([]string{"-list", list, "-conf", o.conf, "-rf-conf", o.rfConf})
	})
	if n := denied.LoginFails(testUser); n != 0 {
		t.Errorf("user1 로그인 %d번", n)
	}
}

func TestHandoffUser2(t *testing.T) {
	_, okSrv, _, o, _ := linkEnv(t)
	dir := t.TempDir()
	cb, _ := os.ReadFile(o.conf)
	must(t, os.WriteFile(o.conf, append(cb, "user2="+user2Name+"\nuser2_role=Operator\n"...), 0o600))
	conf, err := loadConf(o.conf)
	must(t, err)
	must(t, encryptFromReader(strings.NewReader(user2Pass), conf.Pass2File, conf.KeyFile))
	list := filepath.Join(dir, "l.tsv")
	c := newHostCheck(checkRCFor(t, 1, "", okSrv.URL()).Targets[0])
	c.CredSource = credPrimary
	must(t, writeHandoff(list, linkSet{Primary: []*hostCheck{c}}))
	wd, _ := os.Getwd()
	must(t, os.Chdir(dir))
	defer os.Chdir(wd)
	for _, x := range []struct {
		in   string
		made bool
	}{{"n\n", false}, {"y\n", true}} {
		old := os.Stdin
		os.Stdin = feedStdin(t, x.in)
		out := captureStdout(t, func() error {
			return cmdHandoff([]string{"-list", list, "-user2", "-conf", o.conf, "-rf-conf", o.rfConf})
		})
		os.Stdin = old
		if _, ok := findMockAcct(okSrv, user2Name); ok != x.made || !strings.Contains(out, "계정을 만들까요") {
			t.Errorf("%q: 만들어짐 %v\n%s", x.in, ok, out)
		}
	}
}

// captureStdout 은 fn 이 표준출력에 쓴 글입니다.
func captureStdout(t *testing.T, fn func() error) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "out")
	must(t, err)
	defer f.Close()
	old := os.Stdout
	os.Stdout = f
	err = fn()
	os.Stdout = old
	b, _ := os.ReadFile(f.Name())
	if err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	return string(b)
}

// acctFlowSetup 은 A(Dell, 1순위 있음·user2 없음) + B(HPE, 1순위 없음 → rf.conf 로 점검) 두 대와
// user2·rf.conf 가 설정된 대화형 흐름 옵션입니다 (mixedRun 과 같은 혼합 케이스).
func acctFlowSetup(t *testing.T) (a, b *mockbmc.Server, o *commonOpts) {
	t.Helper()
	e, o := flowEnv(t, "")
	a = acctMock(t, "dell-r660", &mockbmc.AccountOptions{Slots: dellPrimarySlots(), SlotStyle: true})
	b = acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{})
	pass2 := filepath.Join(e.dir, "pass2.enc")
	must(t, encryptFromReader(strings.NewReader(user2Pass), pass2, filepath.Join(e.dir, "key.bin")))
	conf, err := os.ReadFile(e.conf)
	must(t, err)
	must(t, os.WriteFile(e.conf, append(conf, []byte(fmt.Sprintf("user2=%s\npass2_file=%s\nuser2_role=%s\n", user2Name, pass2, roleOperator))...), 0o600))
	o.rfConf = e.writeFile("rf.conf", strings.Split(strings.TrimRight(fbConf("hpe"), "\n"), "\n")...)
	o.user = e.writeFile("targets.txt", strings.TrimPrefix(a.URL(), "https://"), strings.TrimPrefix(b.URL(), "https://"))
	o.profile = "VM"
	auth := t.TempDir()
	must(t, os.WriteFile(filepath.Join(auth, "auth_info.sh"), nil, 0o755))
	must(t, os.WriteFile(filepath.Join(auth, linkVersionFile), []byte(linkVersion), 0o644))
	conf, err = os.ReadFile(e.conf)
	must(t, err)
	must(t, os.WriteFile(e.conf, append(conf, "auth_info_dir="+auth+"\n"...), 0o600))
	return a, b, o
}

// inProcessLink 는 auth_info 를 실행하는 대신 같은 프로세스에서 cmdHandoff 를 부릅니다 (넘기기부터 재점검까지 끝에서 끝까지).
func inProcessLink(t *testing.T) {
	t.Helper()
	t.Setenv(envLink, "")
	home := t.TempDir()
	t.Setenv("AUTH_INFO_HOME", home)
	old := linkRun
	linkRun = func(dir string, args []string, in *os.File) error {
		oldIn := os.Stdin
		os.Stdin = feedStdin(t, "y\ny\n")
		defer func() { os.Stdin = oldIn }()
		captureStdout(t, func() error { return cmdHandoff(args[1:]) })
		return nil
	}
	t.Cleanup(func() { linkRun = old })
}

// A(user2 없음)와 B(1순위 없음, rf.conf)의 계정을 TUI 안에서 만들면 두 호스트를 모두 다시 점검해 결과 탭에 합친다.
func TestTUIAccountStepRechecksAllChanged(t *testing.T) {
	a, b, o := acctFlowSetup(t)
	inProcessLink(t)
	script := []flowStep{
		{"profile-result", "qq"}, // 점검 결과를 보고 끝 → 계정 추가 단계
		{"profile-result", "qq"}, // 재점검 결과를 합친 화면
	}
	var h0, h1 *hostCheck
	fr, err := runFlowAcct(t, biosTUIArgs{O: o, UserSet: true, User2: true}, script, []string{"y"}, func(i int, f *biosFlow) {
		switch i {
		case 0:
			h0, h1 = f.u.Check.Hosts[0], f.u.Check.Hosts[1]
			if h0.CredSource != credPrimary || h1.CredSource != credFallback {
				t.Errorf("준비가 틀림: A src %q, B src %q", h0.CredSource, h1.CredSource)
			}
		case 1:
			if f.u.Check.Hosts[0] == h0 || f.u.Check.Hosts[1] == h1 {
				t.Error("A(user2 만 만듦)·B 둘 다 재점검 결과로 바뀌어야 함")
			}
			for i, h := range f.u.Check.Hosts {
				if h.Status != "" || hostProgTag(h) == progTagErr { // 1순위 계정으로 로그인해 점검됨 (프로파일 판정은 모델에 따라 OK/N/A)
					t.Errorf("재점검 뒤 호스트 %d: status %q tag %s (기대 점검 완료)", i, h.Status, hostProgTag(h))
				}
			}
		}
	})
	if err != nil {
		t.Fatalf("흐름 오류: %v", err)
	}
	if _, ok := findMockAcct(a, user2Name); !ok {
		t.Errorf("A 에 user2 가 만들어지지 않음 %+v", a.Accounts())
	}
	for _, n := range []string{testUser, user2Name} {
		if _, ok := findMockAcct(b, n); !ok {
			t.Errorf("B 에 %s 가 만들어지지 않음 %+v", n, b.Accounts())
		}
	}
	sc := fr.screen()
	for _, w := range []string{"계정 생성", "재점검 (설정을 보낸 호스트)"} {
		if !strings.Contains(sc, w) {
			t.Errorf("TUI 화면에 %q 없음", w)
		}
	}
	// 요약: 재점검 결과가 건수에 반영되고(오류 0), 설정 줄에 재점검 안내가 섞이지 않는다.
	out := fr.out.String()
	if !strings.Contains(out, "대상 2대 점검 —") || !strings.Contains(out, "오류 0") {
		t.Errorf("요약이 틀림:\n%s", out)
	}
	if strings.Contains(out, "재점검") {
		t.Errorf("설정 줄에 재점검 안내가 섞임:\n%s", out)
	}
	if strings.Contains(out, "비밀번호") && strings.Contains(out, user2Pass) {
		t.Error("출력에 비밀번호가 있음")
	}
}
