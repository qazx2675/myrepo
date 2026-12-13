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

func TestParseKO(t *testing.T) {
	tools, warns := parseRecText(`[gossh]
K 여러서버, 원격 , ,병렬
O -w 호스트 목록 파일
Q 같은 명령을 여러 서버에서 실행
K 동시에, 한번에
A gossh -w hosts.txt "uptime"
O -b 결과가 같은 호스트를 묶는다
O -x
`, "recommend.conf")
	if len(tools) != 1 {
		t.Fatalf("tools %d", len(tools))
	}
	g := tools[0]
	if strings.Join(g.K, "|") != "여러서버|원격|병렬" {
		t.Errorf("tool K %q", g.K)
	}
	if len(g.Opts) != 2 || g.Opts[0] != (Opt{"-w", "호스트 목록 파일"}) || g.Opts[1] != (Opt{"-b", "결과가 같은 호스트를 묶는다"}) {
		t.Errorf("opts %+v", g.Opts)
	}
	if strings.Join(g.Tasks[0].K, "|") != "동시에|한번에" {
		t.Errorf("task K %q", g.Tasks[0].K)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "recommend.conf:8: O 줄에 옵션 설명이 없어") {
		t.Errorf("warnings %q", warns)
	}
}

func TestEmbeddedClean(t *testing.T) {
	tools, warns := parseRecText(defaultRec, builtinLabel)
	if len(warns) != 0 || len(tools) == 0 {
		t.Fatalf("built-in catalogue: %d tools, warnings %q", len(tools), warns)
	}
}

func TestMergeByQ(t *testing.T) {
	builtinRec = `[gossh]
K 여러서버
O -w 호스트 파일
O -b 묶기
Q 같은 명령 실행
K 동시에
A gossh -w h "uptime"
D 기본 설명
`
	defer func() { builtinRec = "" }()
	r := recFrom(t, `[GOSSH]
K 대량
O -b 결과가 같은 호스트를 한 그룹으로
Q 같은 명령 실행
K 일괄
A gossh -w my.txt "uptime"
Q 새 작업
A gossh -w my.txt -b "date"
[xtool]
Q 다른 도구
A xtool
`, &Conf{})
	if len(r.Tools) != 2 || r.Tools[1].Name != "xtool" {
		t.Fatalf("tools %+v", r.Tools)
	}
	g := r.Tools[0]
	if g.Name != "gossh" || strings.Join(g.K, "|") != "여러서버|대량" {
		t.Errorf("tool %q K %q", g.Name, g.K)
	}
	if len(g.Opts) != 2 || g.Opts[1].Desc != "결과가 같은 호스트를 한 그룹으로" {
		t.Errorf("opts %+v", g.Opts)
	}
	if len(g.Tasks) != 2 || g.Tasks[0].A[0] != `gossh -w my.txt "uptime"` || len(g.Tasks[0].D) != 0 ||
		strings.Join(g.Tasks[0].K, "|") != "동시에|일괄" || g.Tasks[1].Q != "새 작업" {
		t.Errorf("tasks %+v", g.Tasks)
	}
}

func TestOldSampleKeepsKeywords(t *testing.T) {
	useBuiltin(t)
	base, _ := parseRecText(defaultRec, builtinLabel)
	r := LoadRec("testdata/old_recommend.conf", &Conf{})
	for _, bt := range base {
		for _, mt := range r.Tools {
			if mt.Name != bt.Name {
				continue
			}
			if len(mt.K) < len(bt.K) || len(mt.Opts) < len(bt.Opts) || len(mt.Tasks) < len(bt.Tasks) {
				t.Errorf("%s lost built-in lines: K %d/%d O %d/%d tasks %d/%d", bt.Name, len(mt.K), len(bt.K), len(mt.Opts), len(bt.Opts), len(mt.Tasks), len(bt.Tasks))
			}
		}
	}
	if len(r.Warnings) != 0 {
		t.Errorf("warnings %q", r.Warnings)
	}
}

func TestRecMissingFileBuiltin(t *testing.T) {
	useBuiltin(t)
	r := LoadRec("/nonexistent/recommend.conf", &Conf{})
	if !r.Found || len(r.Tools) == 0 {
		t.Fatalf("built-in tools must show without a file: found=%v tools=%d", r.Found, len(r.Tools))
	}
}
