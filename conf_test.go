package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseConfBasics(t *testing.T) {
	text := "# comment\n" +
		"[A]\n" +
		"/p/one | desc one\n" +
		"  more one\n" +
		"\tmore two\n" +
		"plain | pdesc\n" +
		"\n" +
		"[B/sub]\n" +
		"~/x|d\n" +
		"/p/three\n"
	c := confFrom(t, text)
	want := []Item{
		{Section: []string{"A"}, Name: "/p/one", Key: "/p/one", Desc: "desc one", More: []string{"more one", "more two"}, IsPath: true, Num: 1, Line: 3},
		{Section: []string{"A"}, Name: "plain", Key: "plain", Desc: "pdesc", Line: 6},
		{Section: []string{"B", "sub"}, Name: "/home/u/x", Key: "~/x", Desc: "d", IsPath: true, Num: 2, Line: 9},
		{Section: []string{"B", "sub"}, Name: "/p/three", Key: "/p/three", IsPath: true, Num: 3, Line: 10},
	}
	if !reflect.DeepEqual(c.Items, want) {
		t.Fatalf("items mismatch\n got: %#v\nwant: %#v", c.Items, want)
	}
	if c.PathCount() != 3 {
		t.Errorf("PathCount = %d", c.PathCount())
	}
	if c.PathItem(2) != 2 || c.PathItem(0) != -1 || c.PathItem(4) != -1 {
		t.Errorf("PathItem lookup wrong: %d %d %d", c.PathItem(2), c.PathItem(0), c.PathItem(4))
	}
}

func TestParseConfBeforeFirstSection(t *testing.T) {
	c := confFrom(t, "/a/b | first\nplain\n[X]\n/c\n")
	if len(c.Items) != 3 {
		t.Fatalf("items = %d", len(c.Items))
	}
	if !reflect.DeepEqual(c.Items[0].Section, []string{"기타"}) || !reflect.DeepEqual(c.Items[1].Section, []string{"기타"}) {
		t.Errorf("sections: %v %v", c.Items[0].Section, c.Items[1].Section)
	}
	if c.Items[2].Num != 2 {
		t.Errorf("path numbers must run across sections: %d", c.Items[2].Num)
	}
}

func TestParseConfCRLFAndNoTrailingNewline(t *testing.T) {
	c := confFrom(t, "[S]\r\n/p/a | d\r\n  m\r\n/p/b | last")
	if len(c.Items) != 2 {
		t.Fatalf("items = %d", len(c.Items))
	}
	if c.Items[0].Name != "/p/a" || c.Items[0].Desc != "d" || !reflect.DeepEqual(c.Items[0].More, []string{"m"}) {
		t.Errorf("CRLF item: %#v", c.Items[0])
	}
	if c.Items[1].Desc != "last" {
		t.Errorf("last line without newline lost: %#v", c.Items[1])
	}
}

func TestParseConfContinuationRules(t *testing.T) {
	// continuation right after a section header has no item: ignored
	// continuation after a skipped nameless line attaches to the previous item
	// an indented "#" line is a continuation line, not a comment
	text := "[S]\n  orphan\n/p/a | d\n| nameless\n  after nameless\n  # indented hash\n"
	c := confFrom(t, text)
	if len(c.Items) != 1 {
		t.Fatalf("items = %d: %#v", len(c.Items), c.Items)
	}
	want := []string{"after nameless", "# indented hash"}
	if !reflect.DeepEqual(c.Items[0].More, want) {
		t.Errorf("More = %#v, want %#v", c.Items[0].More, want)
	}
}

func TestDescLinesWhenDescEmpty(t *testing.T) {
	c := confFrom(t, "[S]\nplain |\n  line1\n  line2\n/p | d\n  l\n")
	if got := c.Items[0].DescLines(); !reflect.DeepEqual(got, []string{"line1", "line2"}) {
		t.Errorf("empty desc: first continuation becomes first line, got %#v", got)
	}
	if got := c.Items[1].DescLines(); !reflect.DeepEqual(got, []string{"d", "l"}) {
		t.Errorf("DescLines = %#v", got)
	}
}

func TestParseConfPipeAndTrim(t *testing.T) {
	c := confFrom(t, "[ a / b ]\n  \nname  |  x | y  \n[]\nk\n")
	if len(c.Items) != 2 {
		t.Fatalf("items = %#v", c.Items)
	}
	if !reflect.DeepEqual(c.Items[0].Section, []string{"a ", " b"}) {
		t.Errorf("section parts are not trimmed individually (old mn): %#v", c.Items[0].Section)
	}
	if c.Items[0].Name != "name" || c.Items[0].Desc != "x | y" {
		t.Errorf("split at first pipe: %#v", c.Items[0])
	}
	if !reflect.DeepEqual(c.Items[1].Section, []string{""}) {
		t.Errorf("empty section: %#v", c.Items[1].Section)
	}
}

func TestParseConfTilde(t *testing.T) {
	c := confFrom(t, "~/a\n~\n~user/z\nrel/path\n")
	got := []string{c.Items[0].Name, c.Items[1].Name, c.Items[2].Name, c.Items[3].Name}
	want := []string{"/home/u/a", "/home/u", "/home/uuser/z", "rel/path"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	if c.Items[3].IsPath || c.Items[3].Num != 0 {
		t.Errorf("relative name must be a plain item")
	}
}

func TestParseConfEmptyAndCommentOnly(t *testing.T) {
	for _, text := range []string{"", "\n\n", "# a\n#b\n   \n"} {
		c := confFrom(t, text)
		if len(c.Items) != 0 {
			t.Errorf("%q: items = %d", text, len(c.Items))
		}
	}
}

func TestLoadConfErrors(t *testing.T) {
	if _, err := LoadConf("/nonexistent/dir.conf"); err == nil {
		t.Error("missing file must be an error")
	}
	if _, err := LoadConf(t.TempDir()); err == nil {
		t.Error("directory must be an error")
	}
}

func TestParseConfTestdata(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	for _, f := range []string{"crlf.conf", "nosection.conf", "nested.conf", "continuation.conf", "tilde.conf", "weird.conf", "unsafe.conf", "korean.conf", "empty.conf"} {
		c, err := LoadConf("testdata/" + f)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		n := 0
		for _, it := range c.Items {
			if it.IsPath {
				n++
				if it.Num != n {
					t.Errorf("%s: path numbering broken at %q", f, it.Name)
				}
			}
			if strings.TrimSpace(it.Name) == "" {
				t.Errorf("%s: empty name", f)
			}
		}
	}
}
