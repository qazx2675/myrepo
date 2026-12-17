package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseFlags(t *testing.T) {
	o, rest, err := parseFlags([]string{"--conf", "/c", "--rec", "/r", "--cd-file", "/f", "--mode", "list", "--no-mouse", "-r", "gossh", "1"})
	if err != nil {
		t.Fatal(err)
	}
	if o.conf != "/c" || o.rec != "/r" || o.cdFile != "/f" || o.mode != "list" || !o.noMouse {
		t.Errorf("opts = %#v", o)
	}
	if !reflect.DeepEqual(rest, []string{"-r", "gossh", "1"}) {
		t.Errorf("rest = %v", rest)
	}
}

func TestParseFlagsStops(t *testing.T) {
	_, rest, _ := parseFlags([]string{"--mode", "tui", "-l", "--mode", "list"})
	if !reflect.DeepEqual(rest, []string{"-l", "--mode", "list"}) {
		t.Errorf("must stop at first non-toolhub arg: %v", rest)
	}
	_, rest, _ = parseFlags([]string{"--mode", "list", "--", "--conf", "x"})
	if !reflect.DeepEqual(rest, []string{"--conf", "x"}) {
		t.Errorf("after --: %v", rest)
	}
	_, rest, _ = parseFlags([]string{"--mode", "list"})
	if len(rest) != 0 {
		t.Errorf("rest = %v", rest)
	}
	// a user keyword that looks like a number or a help flag stays a user arg
	_, rest, _ = parseFlags([]string{"--mode", "list", "3"})
	if !reflect.DeepEqual(rest, []string{"3"}) {
		t.Errorf("rest = %v", rest)
	}
}

func TestParseFlagsErrors(t *testing.T) {
	for _, a := range [][]string{{"--conf"}, {"--mode", "weird"}, {"--cd-file"}} {
		if _, _, err := parseFlags(a); err == nil {
			t.Errorf("%v: want error", a)
		}
	}
}

func runMain(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := run(args, nil, &out, &errb)
	return rc, out.String(), errb.String()
}

func TestRunListModeEndToEnd(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "dir.conf")
	os.WriteFile(conf, []byte("[A]\n/x/y | one\n/x/z | two\n"), 0o644)
	cd := filepath.Join(dir, "cd")
	base := []string{"--conf", conf, "--rec", filepath.Join(dir, "recommend.conf"), "--cd-file", cd, "--mode", "list"}

	rc, out, _ := runMain(t, append(append([]string{}, base...), "-l")...)
	if rc != 0 || !strings.Contains(out, " - [2] /x/z\n") {
		t.Errorf("-l: rc=%d out=%q", rc, out)
	}
	rc, out, _ = runMain(t, append(append([]string{}, base...), "2")...)
	if rc != 0 || out != "이동: /x/z\n" {
		t.Errorf("2: rc=%d out=%q", rc, out)
	}
	if b, _ := os.ReadFile(cd); string(b) != "cd \"/x/z\"\n" {
		t.Errorf("cd = %q", b)
	}
	rc, _, _ = runMain(t, append(append([]string{}, base...), "nomatch")...)
	if rc != 1 {
		t.Errorf("nomatch rc = %d", rc)
	}
	// tui mode with arguments behaves like list; non-terminal stdout also gives the list
	tui := append([]string{}, base...)
	tui[len(tui)-1] = "tui"
	rc, out, _ = runMain(t, append(append([]string{}, tui...), "1")...)
	if rc != 0 || out != "이동: /x/y\n" {
		t.Errorf("tui+arg: rc=%d out=%q", rc, out)
	}
	rc, out, _ = runMain(t, tui...)
	if rc != 0 || !strings.Contains(out, "[1] /x/y") {
		t.Errorf("tui no tty: rc=%d out=%q", rc, out)
	}
}

func TestRunMissingConfEmptyList(t *testing.T) {
	rc, out, errb := runMain(t, "--conf", "/nonexistent/dir.conf", "--cd-file", "/tmp/x", "--mode", "list", "-l")
	if rc != 0 || out != "" || !strings.Contains(errb, "/nonexistent/dir.conf") || !strings.Contains(errb, "목록이 비어") {
		t.Errorf("rc=%d out=%q err=%q", rc, out, errb)
	}
	// a number cannot move with an empty list, but the tasks still answer
	rc, _, _ = runMain(t, "--conf", "/nonexistent/dir.conf", "--cd-file", "/tmp/x", "--mode", "list", "1")
	if rc != 1 {
		t.Errorf("number rc=%d", rc)
	}
}

func TestResolveConfOrder(t *testing.T) {
	d := t.TempDir()
	if p, tr := resolveConf("/f", "/e", d); p != "/f" || len(tr) != 1 {
		t.Errorf("flag: %s %v", p, tr)
	}
	if p, tr := resolveConf("", "/e", d); p != "/e" || len(tr) != 1 {
		t.Errorf("env: %s %v", p, tr)
	}
	side := filepath.Join(d, "dir.conf")
	p, tr := resolveConf("", "", d)
	if len(tr) != 2 || tr[0] != side || tr[1] != etcConf {
		t.Errorf("tried = %v", tr)
	}
	if !fileExists(etcConf) && p != side {
		t.Errorf("nothing found: path = %s, want %s", p, side)
	}
	if err := os.WriteFile(side, []byte("/x | x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, _ := resolveConf("", "", d); p != side {
		t.Errorf("next to binary: %s", p)
	}
	if p, tr := resolveConf("", "", ""); p != etcConf || len(tr) != 1 {
		t.Errorf("no exe dir: %s %v", p, tr)
	}
}

func TestResolveRec(t *testing.T) {
	d, b := t.TempDir(), t.TempDir()
	conf := filepath.Join(d, "dir.conf")
	if r := resolveRec("/r", conf, true, b); r != "/r" {
		t.Errorf("flag: %s", r)
	}
	if r := resolveRec("", conf, true, b); r != filepath.Join(d, "recommend.conf") {
		t.Errorf("found conf: %s", r)
	}
	side := filepath.Join(b, "recommend.conf")
	if err := os.WriteFile(side, []byte("[x]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := resolveRec("", conf, false, b); r != side {
		t.Errorf("missing conf: %s, want %s", r, side)
	}
}

func TestMissingLines(t *testing.T) {
	c := missingConf("/a/dir.conf", []string{"/a/dir.conf", etcConf}, os.ErrNotExist)
	ml := c.MissingLines()
	if len(ml) != 4 || !strings.Contains(ml[1], "/a/dir.conf, "+etcConf) || !strings.Contains(c.MissingNote(), "/a/dir.conf") {
		t.Errorf("lines = %q", ml)
	}
	if (&Conf{}).MissingLines() != nil {
		t.Error("found conf must give no lines")
	}
}

func TestRunHelpWorksWithoutConf(t *testing.T) {
	rc, out, _ := runMain(t, "--conf", "/nonexistent/dir.conf", "--rec", "/nonexistent/r.conf", "--cd-file", "/tmp/x", "--mode", "tui", "-h")
	if rc != 0 || !strings.Contains(out, "(없음) 찾아본 곳: /nonexistent/dir.conf") || !strings.Contains(out, "/nonexistent/r.conf") {
		t.Errorf("rc=%d out=%q", rc, out)
	}
}

func TestRunBadArgs(t *testing.T) {
	rc, _, errb := runMain(t, "--mode", "nope")
	if rc != 1 || errb == "" {
		t.Errorf("rc=%d err=%q", rc, errb)
	}
}
