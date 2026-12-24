//go:build acctonly

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/mockbmc"
)

// 점검 끝 4단계: 1순위 계정으로 접속한 호스트의 user2 로그인 확인 + [y/N] 비밀번호 재설정 시험.

// verifyCheckRun 은 user2 가 있는 mock 1대를 점검한 결과와 rc 를 돌려줍니다 (user2 권한은 설정과 같아 권한 변경 대상 아님).
func verifyCheckRun(t *testing.T, user2Pw string) (*mockbmc.Server, *runContext, *checkRun) {
	t.Helper()
	fastCheck(t)
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed(user2Pw, true)})
	rc := checkRCFor(t, 1, "", s.URL())
	rc.Fallback = fbCreds(t, fbConf("hpe"))
	withUser2(t, rc)
	run, err := checkAndProbe(rc, checkOpts{Profile: testProf(t), ResultDir: t.TempDir(), Now: checkNow})
	must(t, err)
	h := run.Hosts[0]
	if h.Status != "" || h.CredSource != credPrimary || h.user2 != acctPresent {
		t.Fatalf("점검 준비가 틀림: status %q src %q user2 %q", h.Status, h.CredSource, h.user2)
	}
	return s, rc, run
}

func TestOfferAccountUser2LoginFailAsksResetDefaultNo(t *testing.T) {
	s, rc, run := verifyCheckRun(t, "different")
	var out bytes.Buffer
	must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "\n"), &out, reportOpts{}))
	o := out.String()
	if !strings.Contains(o, "[y/N]") || !strings.Contains(o, acctLoginFail) {
		t.Errorf("재설정 질문이 없음:\n%s", o)
	}
	if a, _ := findMockAcct(s, user2Name); a.Password != "different" {
		t.Error("빈 입력인데 user2 비밀번호가 바뀜")
	}
	if strings.Contains(o, "[Y/n]") {
		t.Errorf("생성 질문이 나옴:\n%s", o)
	}
	noSecretsUnder(t, run.Dir, o)
}

func TestOfferAccountUser2LoginFailResetYes(t *testing.T) {
	s, rc, run := verifyCheckRun(t, "different")
	var out bytes.Buffer
	must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "y\n"), &out, reportOpts{}))
	o := out.String()
	if a, _ := findMockAcct(s, user2Name); a.Password != user2Pass {
		t.Errorf("user2 비밀번호가 재설정되지 않음\n%s", o)
	}
	b, err := os.ReadFile(filepath.Join(run.Dir, "account_result.tsv"))
	must(t, err)
	if !strings.Contains(string(b), acctPassReset) {
		t.Errorf("account_result.tsv 에 %s 없음:\n%s", acctPassReset, b)
	}
	lf := filepath.Join(run.Dir, "account_user2_loginfail.txt")
	fi, err := os.Stat(lf)
	must(t, err)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("%s 권한 %v (기대 0600)", lf, fi.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(run.Dir, "recheck")); err != nil {
		t.Errorf("user2 비밀번호를 재설정한 호스트도 다시 점검해야 함 (D14): %v", err)
	}
	noSecretsUnder(t, run.Dir, o)
	t.Logf("단계 4 출력:\n%s", o)
}

func TestOfferAccountUser2LoginOKNoQuestion(t *testing.T) {
	s, rc, run := verifyCheckRun(t, user2Pass)
	before := s.Count("PATCH", "/redfish/v1/AccountService/Accounts/2")
	var out bytes.Buffer
	must(t, offerAccountCreate(rc, run, false, false, false, feedStdin(t, "y\n"), &out, reportOpts{}))
	o := out.String()
	if strings.Contains(o, "[y/N]") || strings.Contains(o, acctLoginFail) {
		t.Errorf("정상인데 재설정 질문이 나옴:\n%s", o)
	}
	if _, err := os.Stat(filepath.Join(run.Dir, "account_user2_loginfail.txt")); err == nil {
		t.Error("정상인데 loginfail 목록이 생김")
	}
	if n := s.Count("PATCH", "/redfish/v1/AccountService/Accounts/2"); n != before {
		t.Errorf("정상인데 PATCH %d회", n-before)
	}
}
