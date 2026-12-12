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

func TestRunConfigErrorExit2(t *testing.T) {
	rc, out, errb := runMain(t, "--conf", "/nonexistent/dir.conf", "--cd-file", "/tmp/x", "--mode", "list", "-l")
	if rc != 2 || out != "" || !strings.Contains(errb, "/nonexistent/dir.conf") {
		t.Errorf("rc=%d out=%q err=%q", rc, out, errb)
	}
}

func TestRunHelpWorksWithoutConf(t *testing.T) {
	rc, out, _ := runMain(t, "--conf", "/nonexistent/dir.conf", "--rec", "/nonexistent/r.conf", "--cd-file", "/tmp/x", "--mode", "tui", "-h")
	if rc != 0 || !strings.Contains(out, "/nonexistent/dir.conf") || !strings.Contains(out, "/nonexistent/r.conf") {
		t.Errorf("rc=%d out=%q", rc, out)
	}
}

func TestRunBadArgs(t *testing.T) {
	rc, _, errb := runMain(t, "--mode", "nope")
	if rc != 1 || errb == "" {
		t.Errorf("rc=%d err=%q", rc, errb)
	}
}
