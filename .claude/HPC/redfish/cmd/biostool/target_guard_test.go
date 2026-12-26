package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 지정한 대상과 다른 서버에 접속하지 않는지 봅니다.

func TestExtraArgsStopBeforeRun(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	user := fs.String("user", "user.txt", "")
	if err := fs.Parse([]string{"srv1", "-user", "list.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := noExtraArgs(fs); err == nil || *user != "user.txt" {
		t.Fatalf("남은 인자를 막지 않음: err=%v user=%s", err, *user)
	}
}

func TestRetryListKeepsXML(t *testing.T) {
	dir := t.TempDir()
	lines := []string{
		Target{Input: "10.0.0.1", XML: true}.ListLine(),
		Target{Input: "10.0.0.2", Tag: "web"}.ListLine(),
		Target{Input: "10.0.0.3", Tag: "db", XML: true}.ListLine(),
	}
	if err := writeLines(filepath.Join(dir, "retry.txt"), lines); err != nil {
		t.Fatal(err)
	}
	in, xml, err := loadRetryTargets(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(in, "|"); got != "10.0.0.1|10.0.0.2 web|10.0.0.3 db" {
		t.Fatalf("inputs=%q", got)
	}
	if got := strings.Join(xml, "|"); got != "10.0.0.1|10.0.0.3 db" {
		t.Fatalf("xml=%q", got)
	}
}

func TestRetryUserXMLNeverAddsTargets(t *testing.T) {
	got := retryXMLInputs([]string{"10.0.0.1", "10.0.0.2 web"}, []string{"10.0.0.1"},
		[]string{"10.0.0.1", "10.0.0.2", "10.0.0.9"})
	if s := strings.Join(got, "|"); s != "10.0.0.1|10.0.0.2" {
		t.Fatalf("xml=%q", s)
	}
}

func TestCallerPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(envCallerDir, dir)
	if got := callerPath("list.txt"); got != filepath.Join(dir, "list.txt") {
		t.Fatal(got)
	}
	abs := filepath.Join(dir, "a.txt")
	if callerPath(abs) != abs || callerPath("") != "" {
		t.Fatal("절대경로·빈 값은 그대로")
	}
	os.Unsetenv(envCallerDir)
	if callerPath("list.txt") != "list.txt" {
		t.Fatal("환경변수가 없으면 그대로")
	}
}

// 표시 붙은 retry.txt 를 -retry-from·-user 어느 쪽으로 다시 줘도 XML(읽기 전용) 대상으로 남는다.
func TestPrepareKeepsXMLMark(t *testing.T) {
	e := newRTEnv(t, 0, "")
	p := e.writeFile("retry.txt", "10.0.0.1 #user-xml", "10.0.0.2")
	for _, retry := range []string{p, ""} {
		o := &commonOpts{conf: e.conf, hosts: e.hosts, routeXML: true, noHistory: true, fromDump: e.dir}
		if retry == "" {
			o.user = p
		}
		rc, err := prepare(o, "", retry)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, x := range rc.Targets {
			got[x.Input] = x.XML
		}
		if len(got) != 2 || !got["10.0.0.1"] || got["10.0.0.2"] {
			t.Fatalf("retry=%q: %v", retry, got)
		}
	}
}

// 이번에 재시도하지 않은 XML 대상도 다음 재시도 목록에 표시가 남는다.
func TestKeepPrevLines(t *testing.T) {
	dir := t.TempDir()
	if err := writeLines(filepath.Join(dir, "retry.txt"), []string{"10.0.0.1 #user-xml", "10.0.0.2 web"}); err != nil {
		t.Fatal(err)
	}
	m := map[string]string{rowHostKey("10.0.0.2"): "10.0.0.2"}
	keepPrevLines(dir, m)
	if m[rowHostKey("10.0.0.1")] != "10.0.0.1 #user-xml" || m[rowHostKey("10.0.0.2")] != "10.0.0.2" {
		t.Fatalf("%v", m)
	}
}
