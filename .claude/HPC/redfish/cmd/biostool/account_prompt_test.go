package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// account_prompt_test.go — acctPrompter 리팩터 시험.
//   - TestTermPrompterSameOutput: 혼합 시나리오들의 터미널 출력이 리팩터 전(현재 코드로 만든) 골든 testdata/offer_mixed.golden 과 같다.
//   - TestTUIInputSecretNoEcho / TestOfferReturnsChangedIncludesUser2Only (같은 파일 아래).

const offerGolden = "testdata/offer_mixed.golden"

var (
	reGoldenAddr    = regexp.MustCompile(`127\.0\.0\.1:\d+`)
	reGoldenRecheck = regexp.MustCompile(`recheck/[0-9A-Za-z_\-]+`)
)

// maskOffer 는 실행마다 달라지는 값(임시 폴더·mock 포트·재점검 폴더 이름)을 항상 같은 글자로 바꿉니다.
func maskOffer(s, runDir string) string {
	for _, d := range []string{runDir, filepath.ToSlash(runDir)} {
		s = strings.ReplaceAll(s, d, "<RUN>")
	}
	s = reGoldenAddr.ReplaceAllString(s, "<ADDR>")
	s = reGoldenRecheck.ReplaceAllString(s, "recheck/<TS>")
	// 호스트 이름만 나열한 줄은 완료 순서가 실행마다 달라 칸을 정렬해 둔다.
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, "  <ADDR>") {
			continue
		}
		fs := strings.Split(strings.TrimSpace(l), "  ")
		only := true
		for _, f := range fs {
			if !strings.HasPrefix(f, "<ADDR>") {
				only = false
			}
		}
		if only {
			sort.Strings(fs)
			lines[i] = "  " + strings.Join(fs, "  ")
		}
	}
	return strings.Join(lines, "\n")
}

// offerScenarios 는 골든에 들어가는 시나리오들입니다 (이름, 출력). offerAccountCreate 를 그대로 부릅니다.
func offerScenarios(t *testing.T) []string {
	t.Helper()
	var parts []string
	add := func(name string, out *bytes.Buffer, runDir string) {
		parts = append(parts, fmt.Sprintf("===== %s =====\n%s", name, maskOffer(out.String(), runDir)))
	}

	t.Run("수동입력 혼합", func(t *testing.T) {
		_, _, rc, run := mixedRun(t, true, "", "")
		fakeAdminPassword(t, mgrPass)
		var out bytes.Buffer
		must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "2\ny\n"+mgrUser+"\n2\ny\n"), &out, reportOpts{}))
		add("manual-mixed", &out, run.Dir)
	})
	t.Run("rf.conf 혼합", func(t *testing.T) {
		_, _, rc, run := mixedRun(t, false, fbConf("hpe"), roleOperator)
		var out bytes.Buffer
		must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "\n"), &out, reportOpts{}))
		add("fallback-mixed", &out, run.Dir)
	})
	t.Run("빈 관리자 ID", func(t *testing.T) {
		fastCheck(t)
		s := adminMock(t, mgrUser, mgrPass, &mockbmc.AccountOptions{})
		rc := checkRCFor(t, 1, "", s.URL())
		rc.Fallback = fbCreds(t, fbConf("hpe"))
		run, err := doCheck(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow})
		must(t, err)
		fakeAdminPassword(t, mgrPass)
		var out bytes.Buffer
		must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "\nn\n\ny\n"), &out, reportOpts{}))
		add("blank-admin-skip", &out, run.Dir)
	})
	t.Run("권한 질문 실패", func(t *testing.T) {
		_, _, rc, run := mixedRun(t, true, "", "")
		fakeAdminPassword(t, mgrPass)
		var out bytes.Buffer
		must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, strings.Repeat("x\n", maxRoleTry)+"\n"), &out, reportOpts{}))
		add("role-ask-fail", &out, run.Dir)
	})
	t.Run("user2 권한 변경", func(t *testing.T) {
		fastCheck(t)
		s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: roleSeed("Operator")})
		rc := checkRCFor(t, 1, "", s.URL())
		rc.Fallback = fbCreds(t, fbConf("hpe"))
		withUser2(t, rc)
		rc.Conf.User2Roles = map[string]string{"hpe": roleAdministrator}
		run, err := doCheck(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow, ProbeUser2: true})
		must(t, err)
		var out bytes.Buffer
		must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "\n"), &out, reportOpts{}))
		add("role-update", &out, run.Dir)
	})
	t.Run("user2 비밀번호 재설정", func(t *testing.T) {
		_, rc, run := verifyCheckRun(t, "different")
		var out bytes.Buffer
		must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "y\n"), &out, reportOpts{}))
		add("user2-reset-yes", &out, run.Dir)
	})
	t.Run("비대화형 -no-prompt", func(t *testing.T) {
		_, _, rc, run := mixedRun(t, true, "", roleOperator)
		var out bytes.Buffer
		must(t, offerAccountCreate(rc, run, false, true, false, feedStdin(t, ""), &out, reportOpts{}))
		add("no-prompt", &out, run.Dir)
	})
	return parts
}

func TestTermPrompterSameOutput(t *testing.T) {
	got := strings.Join(offerScenarios(t), "\n")
	if os.Getenv("BIOS_GOLDEN_UPDATE") == "1" {
		must(t, os.MkdirAll("testdata", 0o755))
		must(t, os.WriteFile(offerGolden, []byte(got), 0o644))
		t.Skip("골든을 새로 썼습니다")
	}
	want, err := os.ReadFile(offerGolden)
	must(t, err)
	if string(want) != got {
		wl, gl := strings.Split(string(want), "\n"), strings.Split(got, "\n")
		for i := 0; i < len(wl) && i < len(gl); i++ {
			if wl[i] != gl[i] {
				t.Fatalf("골든과 다름 (줄 %d)\n골든: %q\n현재: %q", i+1, wl[i], gl[i])
			}
		}
		t.Fatalf("골든과 줄 수가 다름: 골든 %d줄, 현재 %d줄", len(wl), len(gl))
	}
}

// ---- TUI 가려진 입력 ----

// 입력한 글자는 화면에 * 로만 나오고 반환값은 원문입니다 (화면 출력 어디에도 원문이 없음).
func TestTUIInputSecretNoEcho(t *testing.T) {
	u, r := newTUIRig(t, "abc\r")
	got, ok := u.InputSecret("관리자 비밀번호")
	if !ok || got != "abc" {
		t.Fatalf("InputSecret = %q, %v (기대 abc, true)", got, ok)
	}
	o := r.out.String()
	if strings.Contains(o, "abc") {
		t.Errorf("화면에 입력 원문이 나옴:\n%q", o)
	}
	if !strings.Contains(o, "***") {
		t.Errorf("글자 수만큼 * 가 나오지 않음:\n%q", o)
	}
	// 같은 상자에서 Backspace·한글도 원문 그대로 돌려주고 보이지 않는다.
	u2, r2 := newTUIRig(t, "p w\x7f가\r")
	got2, ok2 := u2.InputSecret("관리자 비밀번호")
	if !ok2 || got2 != "p 가" {
		t.Fatalf("InputSecret = %q, %v (기대 %q, true)", got2, ok2, "p 가")
	}
	if o2 := r2.out.String(); strings.Contains(o2, "가") || strings.Contains(o2, "p w") {
		t.Errorf("화면에 입력 원문이 나옴:\n%q", o2)
	}
	// Ctrl+X 는 취소: 빈 값과 false.
	u3, _ := newTUIRig(t, "ab\x18")
	if s, ok := u3.InputSecret("관리자 비밀번호"); ok || s != "" {
		t.Errorf("취소했는데 %q, %v", s, ok)
	}
}

// ---- 바뀐 호스트 목록 ----

// user2 만 만든 호스트(A)와 user1·user2 를 만든 호스트(B)가 모두 changed 에 있고 만들지 않은 경우는 비어 있다.
func TestOfferReturnsChangedIncludesUser2Only(t *testing.T) {
	a, b, rc, run := mixedRun(t, false, fbConf("hpe"), roleOperator)
	var out bytes.Buffer
	changed, err := offerAccountCreateP(rc, run, false, false, newTermPrompter(feedStdin(t, "\n"), &out, false), reportOpts{})
	must(t, err)
	if _, ok := findMockAcct(a, user2Name); !ok {
		t.Fatalf("A 에 user2 가 만들어지지 않음\n%s", out.String())
	}
	if _, ok := findMockAcct(b, testUser); !ok {
		t.Fatalf("B 에 1순위 계정이 만들어지지 않음\n%s", out.String())
	}
	if len(changed) != 2 || changed[0].Input == changed[1].Input {
		t.Fatalf("changed %d대 %+v (기대: A·B 2대)", len(changed), changed)
	}
	got := map[string]bool{}
	for _, c := range changed {
		got[c.Input] = true
	}
	if !got[run.Hosts[0].Target.Input] || !got[run.Hosts[1].Target.Input] {
		t.Errorf("changed 에 A(user2 만 만듦)·B 가 모두 없음: %+v", changed)
	}

	// 만들지 않으면(n) 바뀐 호스트가 없다. dry-run 도 같다.
	_, _, rc2, run2 := mixedRun(t, false, fbConf("hpe"), roleOperator)
	out.Reset()
	changed, err = offerAccountCreateP(rc2, run2, false, false, newTermPrompter(feedStdin(t, "n\n"), &out, false), reportOpts{})
	must(t, err)
	if len(changed) != 0 {
		t.Errorf("n 인데 changed %+v", changed)
	}
}

// TUI 구현으로도 같은 흐름이 돈다: 확인은 TUI 질문(y)이고, 목록·결과는 글 보기("계정 추가")에 쌓이며, changed 가 같다.
func TestOfferWithTUIPrompter(t *testing.T) {
	_, _, rc, run := mixedRun(t, false, fbConf("hpe"), roleOperator)
	u, _ := newTUIRig(t, "y")
	u.SetResults("점검", nil)
	changed, err := offerAccountCreateP(rc, run, false, false, newTUIPrompter(u), reportOpts{})
	must(t, err)
	if len(changed) != 2 {
		t.Fatalf("changed %d대 (기대 2대)", len(changed))
	}
	text := strings.Join(u.text, "\n")
	if !u.textMode || u.title != tuiAcctTitle || !strings.Contains(text, "["+acctCreated+"]") || strings.Contains(text, "\x1b") {
		t.Errorf("글 보기에 결과가 올라가지 않음 (textMode %v, 제목 %q):\n%s", u.textMode, u.title, text)
	}
	noSecretsUnder(t, run.Dir, text)
}

// 터미널 Choose: 번호 목록을 보여 주고 잘못된 입력은 다시 묻는다.
func TestTermPrompterChoose(t *testing.T) {
	var out bytes.Buffer
	pr := newTermPrompter(feedStdin(t, "x\n9\n2\n"), &out, false)
	i, err := pr.Choose("권한", []string{"가", "나", "다"})
	if err != nil || i != 1 {
		t.Fatalf("Choose = %d, %v (기대 1, nil)\n%s", i, err, out.String())
	}
	if o := out.String(); !strings.Contains(o, "  1 가\n  2 나\n  3 다\n") || strings.Count(o, "선택 [1-3]: ") != 3 {
		t.Errorf("출력:\n%s", o)
	}
	if _, err := newTermPrompter(feedStdin(t, ""), &out, false).Choose("권한", []string{"가"}); err == nil {
		t.Error("입력이 끝났는데 오류가 없음")
	}
}
