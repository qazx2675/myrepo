package main

import (
	"fmt"
	"os"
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
			checkFrame(t, sz+" candidates", a)
		}
		a.out.cap.Pasted = true
		checkFrame(t, sz+" pasted candidates", a)
		a.out.clearSel()
		for _, danger := range []bool{false, true} {
			a.confirmRun(plan{label: longKo, text: strings.Repeat(longKo+"\n", 40), danger: danger, notes: []string{longKo}})
			a.dlg.note = longKo
			checkFrame(t, sz+" preview", a)
		}
		a.dlg = nil
	}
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

func typeText(a *app, s string) {
	for _, r := range s {
		a.handle(Event{Kind: evRune, R: r})
	}
}

func TestLetterKeysAreTextInFields(t *testing.T) {
	a := newApp()
	a.w, a.h = 80, 24
	typeText(a, "qspvalg")
	if a.quit || a.dlg != nil || a.command.String() != "qspvalg" {
		t.Error(a.command.String())
	}
	a.handle(Event{Kind: evPaste, Text: "ls\nreboot\n"})
	if a.command.String() != "qspvalg" || !a.bad || a.out.cap != nil {
		t.Error("a paste of two lines must be refused while the command is not empty")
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

// v0.2.0: with an empty command, a paste of several lines goes to the output, and a picked filter goes
// to the command line alone with the cursor in front.
func TestPasteAndPick(t *testing.T) {
	a := newApp()
	a.w, a.h = 80, 24
	a.handle(Event{Kind: evPaste, Text: "12-20 node01 91% warn\n12-20 node02 45% ok\n"})
	if a.out.cap == nil || !a.out.cap.Pasted || len(a.out.doc.Lines) != 2 || a.focus.kind != fOut {
		t.Fatalf("paste did not open: %+v", a.out.cap)
	}
	if !strings.Contains(a.outTitle(), "붙여넣은 글 2줄") {
		t.Error(a.outTitle())
	}
	text, front := a.pickedText(Candidate{Filter: "awk '{print $2}'"})
	if text != " | awk '{print $2}'" || !front {
		t.Errorf("%q %v", text, front)
	}
	a.out.cands = []Candidate{{Label: "열", Filter: "awk '{print $2}'"}}
	a.focus = focus{fCands, 0}
	a.handle(Event{Kind: evEnter})
	if !a.quit || a.picked != " | awk '{print $2}'" || !a.pasted {
		t.Errorf("Enter: quit=%v picked=%q pasted=%v", a.quit, a.picked, a.pasted)
	}
	// a normal command keeps the command in front of the filter
	b := newApp()
	b.out.set(Capture{Command: "cat df.txt", Lines: []string{"a b"}}, "cat df.txt")
	if text, front := b.pickedText(Candidate{Filter: "awk '{print $2}'"}); text != "cat df.txt | awk '{print $2}'" || front {
		t.Errorf("%q %v", text, front)
	}
}

func TestRemovedKeysDoNothing(t *testing.T) {
	a := newApp()
	a.w, a.h = 80, 24
	a.out.set(Capture{Command: "x", Lines: []string{"a b c"}}, "x")
	a.out.cands = []Candidate{{Label: "열", Filter: "awk '{print $2}'"}}
	a.focus = focus{fCands, 0}
	for _, r := range "lgspvo" {
		a.handle(Event{Kind: evRune, R: r})
	}
	for _, n := range []int{6, 7, 8} {
		a.handle(Event{Kind: evFn, N: n})
	}
	if a.quit || a.dlg != nil || a.picked != "" {
		t.Errorf("removed keys did something: quit=%v dlg=%v picked=%q", a.quit, a.dlg != nil, a.picked)
	}
	a.handle(Event{Kind: evRune, R: 'a'})
	if !a.out.adding {
		t.Error("A must start adding an area")
	}
}

func TestCtrlDragAdds(t *testing.T) {
	m, ok := parseSGRMouse([]byte("16;5;3"), 'M')
	if !ok || !m.Ctrl || m.Btn != btnLeft || m.Kind != mousePress {
		t.Fatalf("%+v %v", m, ok)
	}
	if m, _ := parseSGRMouse([]byte("0;5;3"), 'M'); m.Ctrl {
		t.Error("no ctrl")
	}
	if m, _ := parseSGRMouse([]byte("48;6;3"), 'M'); !m.Ctrl || m.Kind != mouseDrag {
		t.Errorf("ctrl drag %+v", m)
	}
}

func TestSimilarTitle(t *testing.T) {
	a := newApp()
	a.w, a.h = 80, 24
	a.out.set(Capture{Command: "x", Lines: []string{"a b c"}}, "x")
	a.out.cands = []Candidate{{Label: "비슷함: 열 전체", Filter: "awk '{print $2}'", Similar: true}}
	if s := checkFrame(t, "similar", a); !strings.Contains(s, "비슷한 후보 1개 (딱 맞는 명령 없음)") {
		t.Error(s)
	}
}

// R 은 gossh·pdsh 로 보낼 수 있게 명령 전체를 한 단어로 넣는다 (v0.3.1, 안은 따옴표 없이 v0.3.2)
func TestRemoteText(t *testing.T) {
	a := &app{}
	a.out.cap = &Capture{Command: "df -h"}
	got, err := a.remoteText(Candidate{Filter: "awk 'NR==6{print $2,$3,$4}'"})
	want := ` 'df -h | awk NR==6\{print\ \$2,\$3,\$4\}'` // 원격에 갈 글에 따옴표가 없음
	if err != nil || got != want {
		t.Fatalf("got %q %v, want %q", got, err, want)
	}
	a.out.cap = &Capture{Command: "dmesg"}
	if _, err := a.remoteText(Candidate{Filter: "grep -v 'a!b'"}); err == nil {
		t.Errorf("! 가 든 명령은 원격용 불가여야 함 (원격 csh 기록 치환)")
	}
	a.out.cap = &Capture{Pasted: true}
	if _, err := a.remoteText(Candidate{Filter: "awk '{print $1}'"}); err == nil {
		t.Error("붙여넣은 글은 원격용 불가여야 함")
	}
	a.out.cap = &Capture{Command: "cat <<E\nx\nE"}
	if _, err := a.remoteText(Candidate{Filter: "awk '{print $1}'"}); err == nil {
		t.Error("여러 줄은 불가여야 함")
	}
}
