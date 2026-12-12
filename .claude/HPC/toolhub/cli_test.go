package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleConf = "# c\n" +
	"[HPC]\n" +
	"/path/OS_config_check | os점검 스크립트\n" +
	"/path/NEW_LDAP_CH | ldap변경 스크립트 (개발중)\n" +
	"\n" +
	"[툴사용법/공통]\n" +
	"gossh | gossh -w a \"uptime\" 옵션, 기타 설명\n" +
	"  둘째 줄\n" +
	"\n" +
	"[VM]\n" +
	"/path/VMsetup | 설정 이동\n"

func newApp(t *testing.T, conf string) (*App, *bytes.Buffer, *bytes.Buffer, string) {
	t.Helper()
	c := confFrom(t, conf)
	cd := filepath.Join(t.TempDir(), ".mn_cd")
	out := &bytes.Buffer{}
	return &App{Conf: c, Rec: &Rec{}, CdFile: cd, Out: out}, out, &bytes.Buffer{}, cd
}

func TestListAll(t *testing.T) {
	want := "HPC\n" +
		" - [1] /path/OS_config_check\n" +
		"      |_ os점검 스크립트\n" +
		" - [2] /path/NEW_LDAP_CH\n" +
		"      |_ ldap변경 스크립트 (개발중)\n" +
		"툴사용법\n" +
		" 공통\n" +
		"   - gossh\n" +
		"        |_ gossh -w a \"uptime\" 옵션, 기타 설명\n" +
		"           둘째 줄\n" +
		"VM\n" +
		" - [3] /path/VMsetup\n" +
		"      |_ 설정 이동\n"
	for _, args := range [][]string{nil, {"ls"}, {"-l"}, {""}, {"-l", "extra"}, {"", "foo"}} {
		a, out, errb, _ := newApp(t, sampleConf)
		if rc := RunList(a, errb, args); rc != 0 {
			t.Fatalf("%v: rc = %d, err=%s", args, rc, errb)
		}
		if out.String() != want {
			t.Errorf("%v:\n got:\n%s\nwant:\n%s", args, out, want)
		}
		if errb.Len() != 0 {
			t.Errorf("%v: stderr = %q", args, errb)
		}
	}
}

func TestListEmptyConf(t *testing.T) {
	a, out, errb, _ := newApp(t, "# nothing\n")
	if rc := RunList(a, errb, nil); rc != 0 || out.Len() != 0 {
		t.Errorf("rc=%d out=%q", rc, out)
	}
}

func TestListSectionHeaderRules(t *testing.T) {
	// top header only when top changes; sub header when section changes and sub is not empty
	conf := "[A]\n/1\n[A/x]\n/2\n[A]\n/3\n[A/x]\n/4\n/5\n"
	a, out, errb, _ := newApp(t, conf)
	RunList(a, errb, nil)
	want := "A\n - [1] /1\n x\n   - [2] /2\n - [3] /3\n x\n   - [4] /4\n   - [5] /5\n"
	// old mn: "A" printed once, back to "A" prints nothing, re-entering A/x prints " x" again
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestGoNumber(t *testing.T) {
	a, out, errb, cd := newApp(t, sampleConf)
	if rc := RunList(a, errb, []string{"2"}); rc != 0 {
		t.Fatalf("rc=%d %s", rc, errb)
	}
	if out.String() != "이동: /path/NEW_LDAP_CH\n" {
		t.Errorf("out = %q", out)
	}
	if b, _ := os.ReadFile(cd); string(b) != "cd \"/path/NEW_LDAP_CH\"\n" {
		t.Errorf("cd file = %q", b)
	}
	// leading zeros are decimal
	a, out, errb, cd = newApp(t, sampleConf)
	if rc := RunList(a, errb, []string{"003"}); rc != 0 || out.String() != "이동: /path/VMsetup\n" {
		t.Errorf("003: rc=%d out=%q", rc, out)
	}
}

func TestGoNumberErrors(t *testing.T) {
	cases := []struct{ arg, msg string }{
		{"0", "오류: 번호 0 은(는) 범위를 벗어났습니다 (1~3).\n"},
		{"4", "오류: 번호 4 은(는) 범위를 벗어났습니다 (1~3).\n"},
		{"000", "오류: 번호 000 은(는) 범위를 벗어났습니다 (1~3).\n"},
		{"1234567890", "오류: 번호가 범위를 벗어났습니다 (1~3).\n"},
		{"999999999", "오류: 번호 999999999 은(는) 범위를 벗어났습니다 (1~3).\n"},
	}
	for _, c := range cases {
		a, out, errb, cd := newApp(t, sampleConf)
		if rc := RunList(a, errb, []string{c.arg}); rc != 1 {
			t.Errorf("%s: rc = %d", c.arg, rc)
		}
		if errb.String() != c.msg || out.Len() != 0 {
			t.Errorf("%s: stderr=%q stdout=%q", c.arg, errb, out)
		}
		if _, err := os.Stat(cd); err == nil {
			t.Errorf("%s: cd file must not be written", c.arg)
		}
	}
}

func TestSearchSingleMatchMoves(t *testing.T) {
	a, out, errb, cd := newApp(t, sampleConf)
	if rc := RunList(a, errb, []string{"LDAP"}); rc != 0 {
		t.Fatalf("rc=%d %s", rc, errb)
	}
	if out.String() != "이동: /path/NEW_LDAP_CH\n" {
		t.Errorf("out = %q", out)
	}
	if b, _ := os.ReadFile(cd); string(b) != "cd \"/path/NEW_LDAP_CH\"\n" {
		t.Errorf("cd = %q", b)
	}
}

func TestSearchMultiMatchListsWithHint(t *testing.T) {
	a, out, errb, cd := newApp(t, sampleConf)
	if rc := RunList(a, errb, []string{"스크립트"}); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	want := "HPC\n" +
		" - [1] /path/OS_config_check\n" +
		"      |_ os점검 스크립트\n" +
		" - [2] /path/NEW_LDAP_CH\n" +
		"      |_ ldap변경 스크립트 (개발중)\n" +
		"번호로 이동: mnc <번호>\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
	if _, err := os.Stat(cd); err == nil {
		t.Error("multi match must not write cd file")
	}
}

func TestSearchPlainMatchNoHintWhenNoPath(t *testing.T) {
	a, out, errb, _ := newApp(t, sampleConf)
	RunList(a, errb, []string{"gossh"})
	want := "툴사용법\n 공통\n   - gossh\n        |_ gossh -w a \"uptime\" 옵션, 기타 설명\n           둘째 줄\n"
	if out.String() != want {
		t.Errorf("got:\n%s", out)
	}
}

func TestSearchOnePathPlusPlainListsAll(t *testing.T) {
	// "설정" matches path item VMsetup (desc "설정 이동") only -> moves. "ssh" matches plain only.
	// One path + one plain match must list, not move.
	conf := "[A]\n/p/foo | tool\nfoo plain | tool two\n"
	a, out, errb, cd := newApp(t, conf)
	RunList(a, errb, []string{"foo"})
	if !strings.HasSuffix(out.String(), "번호로 이동: mnc <번호>\n") || strings.Contains(out.String(), "이동: /p/foo\n") {
		t.Errorf("out = %q", out)
	}
	if _, err := os.Stat(cd); err == nil {
		t.Error("must not move")
	}
}

func TestSearchMultiWordAndCase(t *testing.T) {
	a, out, errb, _ := newApp(t, sampleConf)
	// args join with one space; matches "name desc" haystack
	if rc := RunList(a, errb, []string{"OS_CONFIG_CHECK", "os점검"}); rc != 0 || out.String() != "이동: /path/OS_config_check\n" {
		t.Errorf("rc=%d out=%q err=%q", rc, out, errb)
	}
	// ASCII-only case folding: Hangul/others untouched
	a, out, errb, _ = newApp(t, "[A]\n/p/Ünï | ÜNÏ desc\n")
	if rc := RunList(a, errb, []string{"ünï"}); rc != 1 {
		t.Errorf("non-ASCII case must not fold: rc=%d out=%q", rc, out)
	}
}

func TestSearchNoMatch(t *testing.T) {
	a, out, errb, _ := newApp(t, sampleConf)
	if rc := RunList(a, errb, []string{"zzz", "qqq"}); rc != 1 {
		t.Errorf("rc = %d", rc)
	}
	if errb.String() != "일치하는 항목이 없습니다: zzz qqq\n" || out.Len() != 0 {
		t.Errorf("stderr=%q stdout=%q", errb, out)
	}
}

func TestCdUnsafePathRefused(t *testing.T) {
	a, out, errb, cd := newApp(t, "[A]\n/u/a$b | x\n")
	if rc := RunList(a, errb, []string{"1"}); rc != 1 {
		t.Errorf("rc = %d", rc)
	}
	want := "오류: 경로에 사용할 수 없는 문자(\" ` $ \\ 줄바꿈)가 있어 이동하지 않습니다: /u/a$b\n"
	if errb.String() != want || out.Len() != 0 {
		t.Errorf("stderr=%q stdout=%q", errb, out)
	}
	if _, err := os.Stat(cd); err == nil {
		t.Error("cd file must not be written")
	}
}

func TestCdUnwritable(t *testing.T) {
	a, _, errb, _ := newApp(t, sampleConf)
	a.CdFile = "/nonexistent/dir/.mn_cd"
	if rc := RunList(a, errb, []string{"1"}); rc != 1 {
		t.Errorf("rc = %d", rc)
	}
	if !strings.HasPrefix(errb.String(), "오류: /nonexistent/dir/.mn_cd 파일에 기록할 수 없습니다.") {
		t.Errorf("stderr = %q", errb)
	}
}

func TestColorPalette(t *testing.T) {
	a, out, _, _ := newApp(t, "[HPC]\n/p/a | d\n  m\nplain\n")
	var errb bytes.Buffer
	listRun(a, &errb, nil, ansiPalette)
	want := "\x1b[1;33mHPC\x1b[0m\n" +
		" - \x1b[35m[1]\x1b[0m \x1b[36m/p/a\x1b[0m\n" +
		"      \x1b[2m|_\x1b[0m \x1b[32md\x1b[0m\n" +
		"         \x1b[32mm\x1b[0m\n" +
		" - \x1b[94mplain\x1b[0m\n"
	if out.String() != want {
		t.Errorf("got %q\nwant %q", out.String(), want)
	}
	out.Reset()
	listRun(a, &errb, []string{"1"}, ansiPalette)
	if out.String() != "이동: \x1b[36m/p/a\x1b[0m\n" {
		t.Errorf("move line = %q", out.String())
	}
}

func TestPaletteForRespectsNoColorAndNonTTY(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	if paletteFor(&bytes.Buffer{}) != plainPalette {
		t.Error("non-file writer must be plain")
	}
	f, _ := os.CreateTemp(t.TempDir(), "x")
	defer f.Close()
	if paletteFor(f) != plainPalette {
		t.Error("regular file must be plain")
	}
	if useColor(true, "1") || !useColor(true, "") || useColor(false, "") {
		t.Error("useColor rules: tty and NO_COLOR empty")
	}
}

// ---- recommended tasks: -r ----

const recText = "[gossh]\nQ Run on many servers\nA gossh -w a \"uptime\"\nD -w is the host file.\nD a is the group.\n\nQ Copy a file\nA gossh -w a -c /tmp/x.sh /tmp/\nA echo second\n[nolink]\nQ q\nA true\n"

func recApp(t *testing.T) (*App, *bytes.Buffer, *bytes.Buffer) {
	a, out, errb, _ := newApp(t, "[T]\n/appl/tools/gossh | g\n")
	a.Rec = recFrom(t, recText, a.Conf)
	return a, out, errb
}

func TestRecList(t *testing.T) {
	a, out, errb := recApp(t)
	if rc := Dispatch(a, errb, []string{"-r"}); rc != 0 {
		t.Fatalf("rc=%d %s", rc, errb)
	}
	want := "[1] gossh (2개)\n[2] nolink (1개) (목록에 없음)\n"
	if out.String() != want {
		t.Errorf("got %q want %q", out, want)
	}
}

func TestRecTool(t *testing.T) {
	a, out, errb := recApp(t)
	if rc := Dispatch(a, errb, []string{"-r", "GOSSH"}); rc != 0 {
		t.Fatalf("rc=%d %s", rc, errb)
	}
	want := "gossh\n" +
		"[1] Run on many servers\n" +
		"    $ gossh -w a \"uptime\"\n" +
		"    # -w is the host file.\n" +
		"    # a is the group.\n" +
		"[2] Copy a file\n" +
		"    $ gossh -w a -c /tmp/x.sh /tmp/\n" +
		"    $ echo second\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestRecEntryCommandOnly(t *testing.T) {
	a, out, errb := recApp(t)
	if rc := Dispatch(a, errb, []string{"-r", "gossh", "1"}); rc != 0 {
		t.Fatalf("rc=%d %s", rc, errb)
	}
	if out.String() != "gossh -w a \"uptime\"\n" {
		t.Errorf("got %q", out)
	}
	out.Reset()
	Dispatch(a, errb, []string{"-r", "gossh", "2"})
	if out.String() != "gossh -w a -c /tmp/x.sh /tmp/\necho second\n" {
		t.Errorf("multi-line A: %q", out)
	}
}

func TestRecErrors(t *testing.T) {
	cases := [][]string{
		{"-r", "nosuchtool"},
		{"-r", "gossh", "0"},
		{"-r", "gossh", "3"},
		{"-r", "gossh", "x"},
		{"-r", "gossh", "1", "extra"},
	}
	for _, args := range cases {
		a, out, errb := recApp(t)
		if rc := Dispatch(a, errb, args); rc != 1 {
			t.Errorf("%v: rc = %d", args, rc)
		}
		if out.Len() != 0 || errb.Len() == 0 {
			t.Errorf("%v: stdout=%q stderr=%q", args, out, errb)
		}
	}
}

func TestRecMissingFile(t *testing.T) {
	a, out, errb, _ := newApp(t, sampleConf)
	a.Rec = &Rec{Path: "/etc/dir/recommend.conf"}
	if rc := Dispatch(a, errb, []string{"-r"}); rc != 1 {
		t.Errorf("rc = %d", rc)
	}
	if !strings.Contains(errb.String(), "/etc/dir/recommend.conf") || out.Len() != 0 {
		t.Errorf("stderr=%q", errb)
	}
}

func TestHelp(t *testing.T) {
	a, out, errb, _ := newApp(t, sampleConf)
	a.Rec = &Rec{Path: "/r/recommend.conf"}
	for _, h := range []string{"-h", "--help", "help"} {
		out.Reset()
		if rc := Dispatch(a, errb, []string{h}); rc != 0 {
			t.Errorf("%s: rc = %d", h, rc)
		}
		s := out.String()
		for _, must := range []string{"mnc", "mn ", a.Conf.Path, "/r/recommend.conf", "-r"} {
			if !strings.Contains(s, must) {
				t.Errorf("%s: help lacks %q", h, must)
			}
		}
	}
}
