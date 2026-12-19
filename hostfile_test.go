package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExpandHosts(t *testing.T) {
	for in, want := range map[string]string{
		"# c\n\n  # d\na,b c\r\na\n": "a b c",
		"n[001-003]":                 "n001 n002 n003",
		"n[9-11]":                    "n9 n10 n11",
		"n[3-1]":                     "n1 n2 n3",
		"n[01-02]e[1-2]":             "n01e1 n01e2 n02e1 n02e2",
		"n[05]":                      "n05",
		"n[a-b]":                     "na-b",
		"n[1,3]":                     "n[1 3]", // the same defect as in gossh
		"a b#c":                      "a b#c",
	} {
		got, err := expandHosts(in)
		if err != nil || strings.Join(got, " ") != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	for _, in := range []string{"n[1-999999999]", "n[1-9999]m[1-9999]"} {
		if _, err := expandHosts(in); err == nil {
			t.Error(in)
		}
	}
}

func TestHostFiles(t *testing.T) {
	inLab(t)
	files := func() int { m, _ := filepath.Glob("cmdpick_hosts_*"); return len(m) }
	spec := func(f string) LoopSpec {
		return LoopSpec{Template: tplHosts, Fields: map[string]string{"file": f, "command": "echo {}", "output": ""}}
	}
	// The names of a plain file need no new file, also with spaces and quotes in the path.
	write(t, "my 'h' $x.txt", "a\nb c\n")
	r := build(t, spec("my 'h' $x.txt"))
	if got := run(t, r.Text); got != "a\nb\nc" || files() != 0 {
		t.Error(got, files())
	}
	write(t, "-v", "a\n")
	if got := run(t, build(t, spec("-v")).Text); got != "a" {
		t.Error(got)
	}
	// Comments, empty lines, commas and ranges give the servers that gossh uses.
	text := "# c\n\n  # d\nnode[001-100]\nx,y\r\nx\n"
	write(t, "r.txt", text)
	want, _ := expandHosts(text)
	r = build(t, spec("r.txt"))
	if got := run(t, r.Text); got != strings.Join(want, "\n") || len(want) != 102 || files() != 1 || r.HostFile == "r.txt" {
		t.Errorf("%d hosts, %d files, %s", len(want), files(), got)
	}
	if got := run(t, r.FirstText); got != "node001" {
		t.Error(got)
	}
	g := build(t, LoopSpec{Template: tplGossh, Fields: map[string]string{"file": "r.txt", "command": "uptime"}})
	if g.Text != "gossh -w r.txt 'uptime'" {
		t.Error(g.Text)
	}
	// Typed names: only the last file stays.
	for _, f := range []string{"n1,", "n1,n", "n1,n2", "n[1-", "n[1-2]"} {
		g, _ = BuildLoop(LoopSpec{Template: tplGossh, Fields: map[string]string{"file": f, "command": "uptime"}})
	}
	data, err := os.ReadFile(g.HostFile)
	if err != nil || string(data) != "n1\nn2\n" || files() != 2 {
		t.Error(string(data), files(), err)
	}
	for _, f := range []string{"n[1,3]", "a*,b"} {
		if _, err := BuildLoop(spec(f)); err == nil {
			t.Error(f)
		}
	}
	// A file that does not exist gives a warning and no first value.
	if r := build(t, spec("none.txt")); len(r.Warnings) != 1 || r.FirstText != "" {
		t.Error(r)
	}
}
