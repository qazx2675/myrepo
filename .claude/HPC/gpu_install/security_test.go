package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testFixed = "580.196.11 595.112.13 620.70.10"

// GI_FAKE_GOSSH 가 있으면 테스트 바이너리가 gossh 대신 실행된 것이다:
// 부른 횟수를 그 파일에 남기고 GPU 1개짜리 gpu01 의 현황을 출력한다.
func init() {
	if p := os.Getenv("GI_FAKE_GOSSH"); p != "" {
		f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			os.Exit(1)
		}
		fmt.Fprintln(f, "call")
		f.Close()
		fmt.Print("gpu01: GI_BEGIN\ngpu01: GI_OS=8\ngpu01: GI_GPU=1\ngpu01: GI_END\n")
		os.Exit(0)
	}
}

func testSecurity(t *testing.T) *Security {
	t.Helper()
	s, err := ParseSecurity(testFixed, "2026-12 공지")
	if err != nil || s == nil {
		t.Fatalf("%+v %v", s, err)
	}
	return s
}

func TestSecurityTag(t *testing.T) {
	s := testSecurity(t)
	const none = "[취약 - 이 브랜치는 수정 버전 없음]"
	for v, want := range map[string]string{
		"580.196.11": "[조치됨]",
		"595.112.13": "[조치됨]",
		"620.70.10":  "[조치됨]",
		"580.200":    "[조치됨]",
		"580.178.04": "[취약 - 580.196.11 이상 필요]",
		"595.91.07":  "[취약 - 595.112.13 이상 필요]",
		"580.99.99":  "[취약 - 580.196.11 이상 필요]", // 문자열이 아니라 숫자로 비교
		"535.1":      none,
		"570.172.08": none,
		"610.1":      none,
		"615.1":      none,
		"625.1":      "[확인 필요]",
	} {
		if got := s.tag(v); got != want {
			t.Errorf("%s: %s (기대 %s)", v, got, want)
		}
	}
}

func TestParseSecurity(t *testing.T) {
	for _, empty := range []string{"", "  "} {
		if s, err := ParseSecurity(empty, "n"); s != nil || err != nil {
			t.Errorf("%q: %+v %v", empty, s, err)
		}
	}
	for _, bad := range []string{"580", "580.196.11,595.112.13", "abc", "580.196.11 v595.1", "580.1 580.2"} {
		if _, err := ParseArgs([]string{"/a", "-security-fixed", bad}); err == nil {
			t.Errorf("%q: 오류여야 함", bad)
		}
	}
	c, err := ParseArgs([]string{"/a", "-security-fixed", "620.70.10 580.196.11", "-security-note", "공지"})
	if err != nil || c.Security == nil || c.Security.Note != "공지" || strings.Join(c.Security.Fixed, " ") != "580.196.11 620.70.10" {
		t.Errorf("%+v %v", c, err)
	}
}

func TestAskVersionSecurityTag(t *testing.T) {
	var out bytes.Buffer
	v, err := AskVersion(bufio.NewReader(strings.NewReader("2\n")), &out, []string{"570.172.08", "580.196.11"}, testSecurity(t))
	if err != nil || v != "580.196.11" {
		t.Fatal(v, err)
	}
	for _, want := range []string{"  1) 570.172.08   [취약 - 이 브랜치는 수정 버전 없음]\n", "  2) 580.196.11   [조치됨]\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q 없음:\n%s", want, out.String())
		}
	}
}

func secTarget(host, ver, osMajor string) *Target {
	return &Target{Entry: Entry{host, ver}, Status: &HostStatus{OSMajor: osMajor, GPUs: 1}}
}

func TestConfirmSecurity(t *testing.T) {
	s := testSecurity(t)
	skipped := secTarget("skip01", "570.1", "7")
	skipped.Skip = "재설치 안 함"
	failed := secTarget("fail01", "570.1", "7")
	failed.Fail = "응답 없음"
	noGPU := secTarget("nogpu01", "570.1", "7")
	noGPU.Status.GPUs = 0
	vuln := []*Target{secTarget("gpu01", "580.178.04", "8"), secTarget("gpu02", "580.178.04", "8"), skipped, failed, noGPU}

	for in, want := range map[string]bool{"y\n": true, "Y\n": true, "n\n": false, "\n": false, "yes\n": false, "": false} {
		var out bytes.Buffer
		if got := ConfirmSecurity(bufio.NewReader(strings.NewReader(in)), &out, s, vuln); got != want {
			t.Errorf("입력 %q: %v", in, got)
		}
		o := out.String()
		for _, w := range []string{red, "[보안 경고] 2026-12 공지 에 조치되지 않는 버전입니다.", "580.178.04 : 2대 (gpu01 gpu02)",
			"조치 버전: 580.196.11 / 595.112.13 / 620.70.10 이상", "그래도 설치할까요? (y/n):"} {
			if !strings.Contains(o, w) {
				t.Errorf("%q 없음:\n%s", w, o)
			}
		}
		if strings.Contains(o, "570.1") || strings.Contains(o, "RHEL7") { // 건너뛰는 서버는 빼고 본다
			t.Errorf("설치하지 않는 서버가 나옴:\n%s", o)
		}
	}

	// 조치됨·확인 필요만 있거나 판정을 끈 경우에는 묻지 않는다
	for _, c := range []struct {
		s  *Security
		ts []*Target
	}{
		{s, []*Target{secTarget("a", "580.196.11", "8"), secTarget("b", "625.1", "9"), skipped}},
		{nil, vuln},
	} {
		var out bytes.Buffer
		if !ConfirmSecurity(bufio.NewReader(strings.NewReader("")), &out, c.s, c.ts) || out.Len() != 0 {
			t.Errorf("질문이 없어야 함: %s", out.String())
		}
	}

	// RHEL7 은 안내만 한다
	var out bytes.Buffer
	ts := []*Target{secTarget("gpu07", "580.196.11", "7"), secTarget("gpu08", "580.196.11", "7")}
	if !ConfirmSecurity(bufio.NewReader(strings.NewReader("")), &out, s, ts) {
		t.Error("RHEL7 안내만으로 중단하면 안 됨")
	}
	if o := out.String(); !strings.Contains(o, "[안내] RHEL7 서버 2대 (gpu07 gpu08): 조치 버전(580 이상)은") || strings.Contains(o, "(y/n)") {
		t.Errorf("%s", o)
	}
}

func TestSurveyOSMajor(t *testing.T) {
	st := parseSurvey("a: GI_BEGIN\na: GI_OS=7\na: GI_END\n", "", []string{"a"})["a"]
	if st.OSMajor != "7" || !strings.Contains(buildSurveyScript("/a", "", nil), "GI_OS=") {
		t.Errorf("%+v", st)
	}
}

// 취약 버전에서 n 을 입력하면 현황 수집 뒤에는 아무것도 실행하지 않는다.
func TestRunSecurityNoInstallsNothing(t *testing.T) {
	f := &fakeHost{}
	f.use(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	calls := filepath.Join(dir, "calls")
	t.Setenv("GI_FAKE_GOSSH", calls)
	for name, body := range map[string]string{"list": "gpu01 580.178.04\n", runPrefix + "580.178.04" + runSuffix: "x", "in": "y\nn\n"} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	in, err := os.Open("in")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	old := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = old }()

	if err := run([]string{dir, "list", "-gossh", self, "-security-fixed", testFixed}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(calls); string(b) != "call\n" {
		t.Errorf("gossh 는 현황 수집 한 번만: %q", b)
	}
	if len(f.scripts) != 0 || len(f.copied) != 0 {
		t.Errorf("설치 명령이 실행됨: %q %q", f.kinds(), f.copied)
	}
	if _, err := os.Stat("logs"); err == nil {
		t.Error("설치 단계로 넘어감 (logs 생성)")
	}
}
