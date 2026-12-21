package main

// tui_flow.go accountStep · account_check.go replaceRunResults 시험 (D14):
// TUI 안에서 계정을 만들고, 바뀐 호스트 전부를 다시 점검해 결과 탭에 합치고, 원래 결과 파일을 갱신하며, TUI 가 닫힌 뒤 경로를 찍는다.

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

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
	return a, b, o
}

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

// A(user2 없음)와 B(1순위 없음, rf.conf)의 계정을 TUI 안에서 만들면 두 호스트를 모두 다시 점검해 결과 탭에 합친다.
func TestTUIAccountStepRechecksAllChanged(t *testing.T) {
	a, b, o := acctFlowSetup(t)
	script := []flowStep{
		{"profile-result", "qq"}, // 점검 결과를 보고 끝 → 계정 추가 단계
		{"profile-result", "qq"}, // 재점검 결과를 합친 화면
	}
	var h0, h1 *hostCheck
	fr, err := runFlowAcct(t, biosTUIArgs{O: o, UserSet: true, User2: true}, script, []string{"y"}, func(i int, f *biosFlow) {
		switch i {
		case 0:
			h0, h1 = f.u.Check.Hosts[0], f.u.Check.Hosts[1]
			if h0.user2 != acctNeedCreate || h1.CredSource != credFallback {
				t.Errorf("준비가 틀림: A user2 %q, B src %q", h0.user2, h1.CredSource)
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
	for _, w := range []string{"계정 추가", "재점검 (설정을 보낸 호스트)"} {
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

// TUI 가 닫힌 뒤 갱신한 결과 파일과 account_result.tsv 경로를 찍는다. 계정을 바꾸지 않았으면 찍지 않는다.
func TestRunAllPrintsSavedPaths(t *testing.T) {
	_, _, o := acctFlowSetup(t)
	script := []flowStep{{"profile-result", "qq"}, {"profile-result", "qq"}}
	fr, err := runFlowAcct(t, biosTUIArgs{O: o, UserSet: true}, script, []string{"y"}, nil)
	if err != nil {
		t.Fatalf("흐름 오류: %v", err)
	}
	dir := filepath.ToSlash(fr.f.u.Check.Dir)
	out := fr.out.String()
	for _, w := range []string{"결과 저장: " + dir + "/result.tsv", "결과 저장: " + dir + "/ok.txt", "계정 결과: " + dir + "/account_result.tsv"} {
		if !strings.Contains(out, w) {
			t.Errorf("출력에 %q 없음:\n%s", w, out)
		}
	}
	// 줄 순서: 요약 다음에 경로
	if i, j := strings.Index(out, "결과 폴더:"), strings.Index(out, "결과 저장:"); i < 0 || j < i {
		t.Errorf("경로가 요약 뒤에 나오지 않음:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(fr.f.u.Check.Dir, "result_before.tsv")); err != nil {
		t.Errorf("result_before.tsv 없음: %v", err)
	}

	// 만들 계정이 없으면(덤프 아님, 대상 없음) 경로 줄도 없다.
	_, ua := startAllSrv(t, "hpe-dl360gen11", nil)
	e2, o2 := flowEnv(t, "")
	o2.user, o2.profile = e2.writeFile("targets.txt", ua), "VM"
	fr2, err := runFlowAcct(t, biosTUIArgs{O: o2, UserSet: true}, []flowStep{{"profile-result", "qq"}}, nil, nil)
	if err != nil {
		t.Fatalf("흐름 오류: %v", err)
	}
	var b2 bytes.Buffer
	b2.WriteString(fr2.out.String())
	if strings.Contains(b2.String(), "결과 저장:") || strings.Contains(b2.String(), "계정 결과:") {
		t.Errorf("바뀐 계정이 없는데 경로를 찍음:\n%s", b2.String())
	}
}
