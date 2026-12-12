package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestLoadRecTestdata(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	c := confFrom(t, "[T]\n/appl/tools/gossh/ | g\nplain pm_monitor | p\n/x/y/OTHER\n")
	r := LoadRec("testdata/recommend.conf", c)
	if !r.Found {
		t.Fatal("Found = false")
	}
	var names []string
	for _, tl := range r.Tools {
		names = append(names, tl.Name)
	}
	if !reflect.DeepEqual(names, []string{"gossh", "GOSSH-extra", "nolink", "pm_monitor"}) {
		t.Fatalf("tools = %v", names)
	}
	g := r.Tools[0]
	if len(g.Tasks) != 2 {
		t.Fatalf("gossh tasks = %d", len(g.Tasks))
	}
	want0 := Task{Q: "여러 서버에 같은 명령을 동시에 실행?", A: []string{`gossh -w a "uptime"`}, D: []string{"-w 는 호스트 파일, a 는 그룹명."}, Line: 3}
	if !reflect.DeepEqual(g.Tasks[0], want0) {
		t.Errorf("task0 = %#v\nwant   %#v", g.Tasks[0], want0)
	}
	want1 := Task{Q: "Copy a file to many servers?", A: []string{"gossh -w a -c /tmp/x.sh /tmp/", "echo second line"}, D: []string{"line one of D", "line two of D"}, Line: 7}
	if !reflect.DeepEqual(g.Tasks[1], want1) {
		t.Errorf("task1 = %#v\nwant   %#v", g.Tasks[1], want1)
	}
	if len(r.Tools[3].Tasks) != 1 || r.Tools[3].Tasks[0].Q != "real task" {
		t.Errorf("pm_monitor tasks = %#v", r.Tools[3].Tasks)
	}

	var lines []string
	for _, w := range r.Warnings {
		if !strings.HasPrefix(w, "recommend.conf:") {
			t.Errorf("warning format: %q", w)
			continue
		}
		var n int
		fmt.Sscanf(strings.TrimPrefix(w, "recommend.conf:"), "%d", &n)
		lines = append(lines, fmt.Sprint(n))
	}
	if got := strings.Join(lines, ","); got != "13,14,15,16,27,28,30" {
		t.Errorf("warning lines = %s\n%v", got, r.Warnings)
	}
}

func TestLoadRecLinks(t *testing.T) {
	c := confFrom(t, "[T]\n/appl/tools/gossh/ | g\nplain pm_monitor | p\nsetup_check | s\n/x/Auto_Setup | a\n/a/gossh | second\n")
	r := recFrom(t, "[GOSSH]\nQ q\nA a\n[setup_check]\nQ q\nA a\n[auto_setup]\nQ q\nA a\n[pm_monitor]\nQ q\nA a\n[none]\nQ q\nA a\n", c)
	got := map[string]int{}
	for _, tl := range r.Tools {
		got[tl.Name] = tl.Item
	}
	want := map[string]int{"GOSSH": 0, "setup_check": 2, "auto_setup": 3, "pm_monitor": -1, "none": -1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links = %v, want %v", got, want)
	}
}

func TestLinkPlainNameNeedsWholeName(t *testing.T) {
	// "plain pm_monitor" is a plain item: only its whole name links
	c := confFrom(t, "[T]\nplain pm_monitor\n")
	r := recFrom(t, "[plain pm_monitor]\nQ q\nA a\n", c)
	if r.Tools[0].Item != 0 {
		t.Errorf("plain whole name must link, item = %d", r.Tools[0].Item)
	}
}

func TestToolForItem(t *testing.T) {
	c := confFrom(t, "[T]\nother\n/appl/gossh | first\n/b/GOSSH | second\n")
	r := recFrom(t, "[gossh]\nQ q\nA a\n", c)
	if r.Tools[0].Item != 1 {
		t.Errorf("first matching item must win, got %d", r.Tools[0].Item)
	}
	if r.ToolForItem(0) != -1 {
		t.Errorf("item 0 has no tool")
	}
	if r.ToolForItem(1) != 0 || r.ToolForItem(2) != -1 {
		t.Errorf("only the first matching item links: %d %d", r.ToolForItem(1), r.ToolForItem(2))
	}
	if r.ToolForItem(-1) != -1 || r.ToolForItem(99) != -1 {
		t.Errorf("out of range must be -1")
	}
	var nilRec *Rec
	if nilRec.ToolForItem(0) != -1 {
		t.Errorf("nil Rec must give -1")
	}
}

func TestLoadRecMissingFile(t *testing.T) {
	r := LoadRec("/nonexistent/recommend.conf", &Conf{})
	if r == nil || r.Found || len(r.Tools) != 0 || r.Path != "/nonexistent/recommend.conf" {
		t.Errorf("missing file: %#v", r)
	}
	if len(r.Warnings) != 0 {
		t.Errorf("missing file is not a warning: %v", r.Warnings)
	}
}

func TestLoadRecNilConf(t *testing.T) {
	r := recFrom(t, "[a]\nQ q\nA x\n", nil)
	if !r.Found || r.Tools[0].Item != -1 {
		t.Errorf("%#v", r)
	}
}

func TestLoadRecMergesSameSection(t *testing.T) {
	r := recFrom(t, "[gossh]\nQ one\nA a\n[Gossh]\nQ two\nA b\n", nil)
	if len(r.Tools) != 1 || len(r.Tools[0].Tasks) != 2 {
		t.Errorf("duplicate section must merge: %#v", r.Tools)
	}
}

func TestLoadRecCRLFAndIndent(t *testing.T) {
	r := recFrom(t, "[t]\r\n  Q  spaced question \r\n\tA  cmd --x \r\n# c\r\n  D d\r\n", nil)
	if len(r.Warnings) != 0 {
		t.Fatalf("warnings: %v", r.Warnings)
	}
	tk := r.Tools[0].Tasks[0]
	if tk.Q != "spaced question" || tk.A[0] != "cmd --x" || tk.D[0] != "d" {
		t.Errorf("task = %#v", tk)
	}
}
