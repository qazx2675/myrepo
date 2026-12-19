package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// TestMain also serves test/e2e.py: with CMDPICK_TEST_PANIC the test binary is cmdpick that panics in a
// running screen. So the program itself needs no test hook.
func TestMain(m *testing.M) {
	where := os.Getenv("CMDPICK_TEST_PANIC")
	if where == "" {
		os.Exit(m.Run())
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		panic(err)
	}
	runTUI(tty, func(a *app) {
		boom := func() { panic("test panic") }
		if where == "worker" {
			go func() { defer a.t.Guard(); boom() }()
			return
		}
		go a.post(boom)
	})
}

var sgrCode = regexp.MustCompile("\x1b\\[[0-9;]*m")

func checkFrame(t *testing.T, name string, a *app) string {
	t.Helper()
	rows := a.frame()
	if len(rows) != a.h {
		t.Errorf("%s: %d rows, want %d", name, len(rows), a.h)
	}
	var plain []string
	for i, r := range rows {
		s := sgrCode.ReplaceAllString(r, "")
		plain = append(plain, s)
		if strings.ContainsAny(s, "\x1b\t\n") {
			t.Errorf("%s row %d: control character: %q", name, i, s)
		}
		if strWidth(s) != a.w {
			t.Errorf("%s row %d: width %d, want %d: %q", name, i, strWidth(s), a.w, s)
		}
		body := i > 1 && i < a.h-2
		if body && !strings.ContainsAny(s[:1]+s[len(s)-1:], "|+") {
			t.Errorf("%s row %d: no border: %q", name, i, s)
		}
	}
	return strings.Join(plain, "\n")
}

const longKo = "가나다라마바사아자차카타파하 한글 설명이 아주 길어서 화면의 경계를 넘어갑니다 ABC가나다라마바사아자차카타파하가나다라마바사아자차카타파하\t끝"

func TestFrameIsExact(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {81, 25}, {100, 30}, {120, 40}, {201, 60}} {
		a := newApp()
		a.w, a.h = size[0], size[1]
		sz := fmt.Sprint(size)
		checkFrame(t, sz+" start", a)
		c := Capture{Command: "echo " + longKo, ExitCode: 3, Stderr: strings.Repeat(longKo+"\n", 9)}
		for i := 0; i < 1200; i++ {
			c.Lines = append(c.Lines, strings.Repeat("a", i%7)+longKo)
		}
		a.command.SetText(longKo)
		a.target.SetText(longKo)
		a.fail(longKo)
		a.out.set(c, longKo)
		a.out.sel = buildSelection(a.out.doc, ShapeColumn, Pos{2, 4}, Pos{6, 31})
		for _, left := range []int{0, 1, 5} {
			a.out.left = left
			checkFrame(t, sz+" output", a)
		}
		a.out.errBig = true
		checkFrame(t, sz+" big error", a)
		for i := 0; i < 6; i++ {
			a.out.cands = append(a.out.cands, Candidate{Label: longKo, Filter: "awk '{print $1}' " + longKo, Output: strings.Repeat(longKo+"\n", i*4)})
		}
		for i := range a.out.cands {
			a.out.candSel, a.focus = i, focus{fCands, 0}
			a.tab = tabCmd
			checkFrame(t, sz+" candidates", a)
			a.tab = tabLoop
			checkFrame(t, sz+" loop candidates", a)
		}
		a.out.clearSel()
		for i, d := range a.loop.tpls {
			a.loop.choose(i)
			for _, cond := range append([]string{""}, d.Conds...) {
				a.loop.cond = cond
				for n, it := range a.loop.items() {
					if it.tf != nil && it.key != "file" {
						it.tf.SetText(longKo)
					}
					a.focus = focus{fItem, n}
					a.loop.build()
					checkFrame(t, sz+" "+d.ID+" "+cond, a)
				}
			}
		}
		a.loop.openText("for i in 1; do\n\techo " + longKo + "\ndone" + strings.Repeat("\n"+longKo, 30))
		a.focus = focus{fText, 0}
		for i := 0; i < 33; i++ {
			a.handle(Event{Kind: evDown})
			checkFrame(t, sz+" editor", a)
		}
		a.toFields(func() {})
		checkFrame(t, sz+" question", a)
		a.dlg = nil
		for _, danger := range []bool{false, true} {
			a.confirmRun(plan{label: longKo, text: strings.Repeat(longKo+"\n", 40), danger: danger, notes: []string{longKo}})
			a.dlg.note = longKo
			checkFrame(t, sz+" preview", a)
		}
		a.dlg = nil
		a.tab, a.focus = tabHist, focus{fHist, 0}
		checkFrame(t, sz+" empty history", a)
		a.hist.view = make([]Entry, 50)
		for i := range a.hist.view {
			a.hist.view[i] = Entry{Name: longKo, Desc: longKo, Target: longKo, Command: strings.Repeat(longKo+"\n", 30)}
		}
		a.hist.sel = 40
		checkFrame(t, sz+" history", a)
	}
	KeepHostFile()
}

func TestSmallScreen(t *testing.T) {
	a := newApp()
	for _, s := range [][2]int{{79, 24}, {80, 23}, {20, 5}, {1, 1}} {
		a.w, a.h = s[0], s[1]
		if f := a.frame(); len(f) != 1 || strWidth(f[0]) > a.w {
			t.Errorf("%v: %q", s, f)
		}
	}
}

func TestDangerous(t *testing.T) {
	for _, s := range []string{"reboot", "sudo mkfs.xfs /dev/sdb", "if true; then mkfs /dev/sdb; fi", "do wipefs -a /dev/sdb",
		"ssh node 'shutdown -h now'", "init 6"} {
		if !dangerous("echo", s) {
			t.Errorf("not dangerous: %s", s)
		}
	}
	for _, s := range []string{"df -h", "cat parted.log", "echo done", "nslookup dns.google"} {
		if dangerous(s) {
			t.Errorf("dangerous: %s", s)
		}
	}
}

func TestIsGossh(t *testing.T) {
	for _, s := range []string{`gossh hosts 'a; b | c'`, `gossh -b hosts "df -h"`, `gossh hosts 'it'\''s; x'`} {
		if !isGossh(s) {
			t.Errorf("must be gossh: %s", s)
		}
	}
	// gossh does not ask about the second command, so cmdpick must ask.
	for _, s := range []string{"gossh h 'ls'; reboot", "gossh h 'ls'\nreboot", "gossh h 'ls' && reboot", "gossh h ls | reboot",
		`gossh h "$(reboot)"`, "gossh h `reboot`", "reboot gossh h", "gosshx h reboot", `gossh h 'ls`, `gossh h \'; reboot; echo \'`} {
		if isGossh(s) {
			t.Errorf("must not be gossh: %s", s)
		}
	}
	if got := withConfirm("gossh h 'reboot'"); got != "gossh -dnlgjawkrdjqghkrdls h 'reboot'" {
		t.Error(got)
	}
}

func TestSyntaxError(t *testing.T) {
	if e := syntaxError("for i in 1 2; do echo $i; done"); e != "" {
		t.Error(e)
	}
	if e := syntaxError("echo a\nfor i in 1; echo $i\ndone"); !strings.HasPrefix(e, "2번째 줄: for i in 1; echo $i\n") {
		t.Error(e)
	}
	// bash -n does not read a heredoc body or the command for gossh.
	for _, s := range []string{"ssh node bash -s <<'EOF'\nfor i in 1\necho\nEOF", "gossh h 'if true; echo'"} {
		c := checksOf(s)
		if len(c) != 2 || syntaxError(c[0]) != "" || syntaxError(c[1]) == "" {
			t.Errorf("%q: %q", s, c)
		}
	}
}

func TestLoopServer(t *testing.T) {
	a := newApp()
	a.loop.setSpec(LoopSpec{Template: tplCount, Fields: map[string]string{"start": "1", "end": "2", "command": "echo {}"}, Remote: "node01"})
	if a.loop.err != nil {
		t.Fatal(a.loop.err)
	}
	for text, want := range map[string]string{a.loop.res.Text: "node01", "ssh -o BatchMode=yes root@n1 'df'": "root@n1",
		"for i in 1; do ssh n; done": "", "": "", withFilter(Capture{Target: "n2", Command: "a\nb"}, ""): "n2"} {
		if got := loopServer(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestLoopChoices(t *testing.T) {
	ids := func(cs []loopChoice) (out []string) {
		for _, c := range cs {
			out = append(out, c.spec.Template+"@"+c.spec.Remote)
		}
		return out
	}
	for _, c := range []struct {
		cap  Capture
		want []string
	}{
		{Capture{Command: "nslookup dns.google"}, []string{"hostfile@", "values"}},
		{Capture{Command: "getent hosts node"}, []string{"hostfile@"}},
		{Capture{Command: "df -h"}, []string{"vals@"}},
		{Capture{Command: "ls /tmp", Target: "n1"}, []string{"vals@n1", "vals@"}},
	} {
		got := ids(loopChoices(c.cap, "awk 'NR==1'"))
		if got[0] != c.want[0] {
			t.Errorf("%v: %v", c.cap, got)
		}
	}
	if w, sure := hostWords("getent hosts node"); !sure || w[0] != "node" {
		t.Error(w, sure)
	}
}

// Every template and condition must keep its values through the fields.
func TestSpecRoundTrip(t *testing.T) {
	a := newApp()
	for i, d := range a.loop.tpls {
		for _, cond := range append([]string{""}, d.Conds...) {
			a.loop.choose(i)
			a.loop.cond = cond
			for _, it := range a.loop.items() {
				if it.tf != nil {
					it.tf.SetText("v " + it.key)
				}
			}
			want := a.loop.spec()
			a.loop.setSpec(want)
			if got := a.loop.spec(); !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s: %+v\nwant %+v", d.ID, cond, got, want)
			}
		}
	}
}

func typeText(a *app, s string) {
	for _, r := range s {
		a.handle(Event{Kind: evRune, R: r})
	}
}

func TestEditor(t *testing.T) {
	a := newApp()
	a.w, a.h = 80, 24
	a.tab = tabLoop
	a.loop.openText("ab\n\tcd")
	a.focus = focus{fText, 0}
	a.handle(Event{Kind: evRight})
	a.handle(Event{Kind: evEnter})
	typeText(a, "q;")
	if got := a.loop.ed.String(); got != "a\nq;b\n\tcd" {
		t.Errorf("%q", got)
	}
	a.handle(Event{Kind: evHome})
	a.handle(Event{Kind: evBackspace})
	a.handle(Event{Kind: evEnd})
	a.handle(Event{Kind: evDelete})
	a.handle(Event{Kind: evPaste, Text: "1\n2"})
	if got := a.loop.ed.String(); got != "aq;b1\n2\tcd" {
		t.Errorf("%q", got)
	}
	a.handle(Event{Kind: evFn, N: 2})
	typeText(a, "gksrmf")
	if got := a.loop.ed.String(); got != "aq;b1\n2한글\tcd" {
		t.Errorf("%q", got)
	}
	// A discarded edit needs a confirmation.
	a.handle(Event{Kind: evEsc})
	a.handle(Event{Kind: evRune, R: 'r'})
	if a.dlg == nil || !a.loop.edited {
		t.Fatal("no question")
	}
	a.handle(Event{Kind: evEsc})
	if !a.loop.edited {
		t.Fatal("Esc discarded the edit")
	}
	a.handle(Event{Kind: evRune, R: 'r'})
	a.handle(Event{Kind: evEnter})
	if a.loop.edited || a.dlg != nil {
		t.Fatal("the fields must be back")
	}
}

// Live generation makes a host file again and again. Nothing may stay behind.
func TestNoStrayHostFiles(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(old)
	t.Setenv("TMPDIR", dir)
	a := newApp()
	a.w, a.h = 80, 24
	a.openSpec(templateFromFilter("nslookup dns.google", "awk 'NR==1'", "dns.google"), "file")
	a.field().Clear()
	typeText(a, "n1,n2,n3")
	a.goTab(tabCmd)
	a.goTab(tabLoop)
	a.stop()
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) > 0 {
		t.Error(left)
	}
	typedFile = ""
}

func TestLetterKeysAreTextInFields(t *testing.T) {
	a := newApp()
	a.w, a.h = 80, 24
	typeText(a, "qspvalg")
	if a.quit || a.dlg != nil || a.command.String() != "qspvalg" {
		t.Error(a.command.String())
	}
	a.handle(Event{Kind: evPaste, Text: "ls\nreboot\n"})
	if a.command.String() != "qspvalg" || !a.bad {
		t.Error("a paste of two lines must be refused")
	}
	a.handle(Event{Kind: evEsc})
	typeText(a, "q")
	if !a.quit {
		t.Error("Q must quit")
	}
}

func TestDangerNeedsName(t *testing.T) {
	a := newApp()
	a.w, a.h = 80, 24
	typeText(a, "reboot --cmdpick-unit-test") // nothing runs: startRun is never reached
	a.handle(Event{Kind: evEnter})
	if a.dlg == nil || a.run != nil {
		t.Fatal("no confirmation")
	}
	for _, s := range []string{"", "y", "yes", a.host + "x"} {
		a.dlg.fields[0].tf.SetText(s)
		a.handle(Event{Kind: evEnter})
		if a.dlg == nil || a.run != nil || a.dlg.note == "" {
			t.Fatalf("%q was accepted", s)
		}
	}
}
