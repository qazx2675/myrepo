//go:build linux

package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func typed(s string) []Event {
	var evs []Event
	for _, r := range s {
		evs = append(evs, ru(r))
	}
	return evs
}

// stripANSI removes CSI and OSC sequences.
func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) {
			switch s[i+1] {
			case '[':
				j := i + 2
				for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
					j++
				}
				i = j
				continue
			case ']':
				j := i + 2
				for j < len(s) && s[j] != '\a' {
					j++
				}
				i = j
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func plainFrame(u *tui) []string {
	lines := u.frame()
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = stripANSI(l)
	}
	return out
}

func checkWidth(t *testing.T, label string, lines []string, w, h int) {
	t.Helper()
	if len(lines) != h {
		t.Errorf("%s: %d lines, want %d", label, len(lines), h)
	}
	for i, l := range lines {
		if sw := strWidth(stripANSI(l)); sw > w-1 && sw > 0 {
			t.Errorf("%s line %d: width %d > %d: %q", label, i, sw, w-1, stripANSI(l))
		}
	}
}

func contains(lines []string, s string) bool {
	for _, l := range lines {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

func TestLayoutGolden80x24(t *testing.T) {
	u := testTUI(t, 80, 24)
	pl := plainFrame(u)
	checkWidth(t, "list", u.frame(), 80, 24)
	for _, want := range []string{"[ 툴 목록 ]  [ 추천작업 ]", "q 종료  ? 도움말", " HPC", "  - [1] /appl/tools/OS_config_check",
		"  - [2] /appl/tools/pm_monitor", "  공통", "   - gossh", "[ 이동 ] [ 추천 ]", "번호+Enter: 이동"} {
		if !contains(pl, want) {
			t.Errorf("list screen misses %q:\n%s", want, strings.Join(pl, "\n"))
		}
	}
	if !strings.HasPrefix(pl[1], "───") {
		t.Errorf("line 1 is not the separator: %q", pl[1])
	}
	// detail area of the selected row (item 1)
	if !contains(pl, " [1] /appl/tools/OS_config_check") || !contains(pl, " os 체크 스크립트") {
		t.Errorf("detail area:\n%s", strings.Join(pl, "\n"))
	}

	send(u, key(evTab))
	pl = plainFrame(u)
	checkWidth(t, "rec", u.frame(), 80, 24)
	for _, want := range []string{"< gossh >", "pm_monitor", "설치도구", "(목록에 없음) foo", " 1. Q 여러 서버에", " 2. Q 파일을", ` A  gossh -w a "uptime"`, " D  -w 는 호스트 파일", "Shift+드래그: 복사"} {
		if !contains(pl, want) {
			t.Errorf("rec screen misses %q:\n%s", want, strings.Join(pl, "\n"))
		}
	}
	send(u, ru('?'))
	pl = plainFrame(u)
	checkWidth(t, "help", u.frame(), 80, 24)
	for _, want := range []string{"Shift+드래그", "--no-mouse"} {
		if !contains(pl, want) {
			t.Errorf("help misses %q", want)
		}
	}
}

func TestLayoutLongTextNeverPastLastColumn(t *testing.T) {
	long := strings.Repeat("가나다라", 40)
	conf := "[섹션]\n/appl/" + long + " | " + long + "\n" + strings.Repeat("x", 200) + " | " + long + "\n"
	rec := "[x]\nQ " + long + "\nA " + long + "\nD " + long + "\n[" + long + "]\nQ q\n"
	a := newTestApp(t, conf, rec)
	for _, sz := range [][2]int{{80, 24}, {120, 40}, {41, 12}, {30, 8}, {31, 9}} {
		u := newTUI(a, sz[0], sz[1])
		label := fmt.Sprintf("%dx%d", sz[0], sz[1])
		checkWidth(t, label+" list", u.frame(), sz[0], sz[1])
		send(u, ru('/'), ru('가'))
		checkWidth(t, label+" search", u.frame(), sz[0], sz[1])
		send(u, key(evEnter), key(evTab))
		checkWidth(t, label+" rec", u.frame(), sz[0], sz[1])
		send(u, key(evRight))
		checkWidth(t, label+" rec2", u.frame(), sz[0], sz[1])
		send(u, ru('?'))
		checkWidth(t, label+" help", u.frame(), sz[0], sz[1])
	}
}

func TestTinySizesNoPanic(t *testing.T) {
	for _, sz := range [][2]int{{1, 1}, {10, 3}, {29, 7}, {30, 8}, {31, 9}, {40, 10}, {200, 8}, {30, 100}} {
		u := testTUI(t, sz[0], sz[1])
		label := fmt.Sprintf("%dx%d", sz[0], sz[1])
		checkWidth(t, label, u.frame(), sz[0], sz[1])
		send(u, key(evDown), key(evPgDn), key(evEnd), key(evTab), key(evRight), key(evPgDn), Event{Kind: evMouse, Mouse: MouseEvt{Btn: btnWheelDown, Press: true}})
		checkWidth(t, label+" rec", u.frame(), sz[0], sz[1])
		send(u, ru('?'), key(evDown))
		checkWidth(t, label+" help", u.frame(), sz[0], sz[1])
	}
}

func TestNumberEntry(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, ru('2'))
	if u.num != "2" || !contains(plainFrame(u), "번호: 2") {
		t.Fatalf("typed number not shown: %q", u.num)
	}
	send(u, key(evBackspace))
	if u.num != "" {
		t.Fatalf("backspace: %q", u.num)
	}
	send(u, ru('3'), key(evEsc))
	if u.num != "" || u.out.kind != outNone {
		t.Fatalf("Esc must clear the number only: num=%q out=%v", u.num, u.out.kind)
	}
	for _, bad := range []string{"9", "0", "99999999999"} {
		if send(u, append(typed(bad), key(evEnter))...) {
			t.Fatalf("%s: out-of-range number stopped the TUI", bad)
		}
		if !strings.Contains(u.msg, "범위를 벗어났습니다 (1~3)") || !contains(plainFrame(u), "범위를 벗어났습니다") {
			t.Fatalf("%s: msg %q", bad, u.msg)
		}
		if len(u.num) != 0 {
			t.Fatalf("number not cleared after Enter")
		}
	}
	send(u, typed("12345678901")...)
	if len(u.num) != maxDigit {
		t.Fatalf("digit cap: %q", u.num)
	}
	send(u, key(evEsc))
	if !send(u, ru('0'), ru('2'), key(evEnter)) {
		t.Fatal("02 + Enter must move")
	}
	if u.out.kind != outMove || u.out.path != "/appl/tools/pm_monitor" {
		t.Fatalf("out = %+v", u.out)
	}
}

func TestNumberEntryRecTab(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, key(evTab)) // first item has no tool: tool tab 0 (gossh)
	if u.screen != scrRec || u.tool != 0 {
		t.Fatalf("screen %v tool %d", u.screen, u.tool)
	}
	if send(u, ru('3'), key(evEnter)) {
		t.Fatal("task 3 of gossh does not exist")
	}
	if !strings.Contains(u.msg, "(1~2)") {
		t.Fatalf("msg %q", u.msg)
	}
	if !send(u, ru('2'), key(evEnter)) || u.out.kind != outTask || u.out.tool != 0 || u.out.task != 1 {
		t.Fatalf("out = %+v", u.out)
	}
}

func TestNavigationKeys(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, ru('j'), key(evDown))
	if u.selPos != 2 || u.selView().name != "gossh" {
		t.Fatalf("selPos %d", u.selPos)
	}
	send(u, ru('k'))
	if u.selPos != 1 {
		t.Fatalf("k: %d", u.selPos)
	}
	send(u, ru('G'))
	if u.selPos != 4 {
		t.Fatalf("G: %d", u.selPos)
	}
	send(u, ru('g'))
	if u.selPos != 0 {
		t.Fatalf("g: %d", u.selPos)
	}
	send(u, key(evEnd), key(evDown))
	if u.selPos != 4 {
		t.Fatalf("End: %d", u.selPos)
	}
	send(u, key(evHome), key(evUp))
	if u.selPos != 0 {
		t.Fatalf("Home: %d", u.selPos)
	}
	send(u, key(evPgDn))
	if u.selPos != 4 {
		t.Fatalf("PgDn: %d", u.selPos)
	}
	send(u, key(evPgUp))
	if u.selPos != 0 {
		t.Fatalf("PgUp: %d", u.selPos)
	}
}

func TestScrollKeepsSelectionVisible(t *testing.T) {
	var b strings.Builder
	for s := 0; s < 10; s++ {
		fmt.Fprintf(&b, "[sec%d]\n", s)
		for i := 0; i < 10; i++ {
			fmt.Fprintf(&b, "/p/s%d/i%d | d\n", s, i)
		}
	}
	u := newTUI(newTestApp(t, b.String(), ""), 80, 24)
	u.frame()
	for i := 0; i < 99; i++ {
		send(u, key(evDown))
		sr := u.itemRows[u.selPos]
		if sr < u.top || sr >= u.top+u.listH {
			t.Fatalf("step %d: selected row %d outside [%d,%d)", i, sr, u.top, u.top+u.listH)
		}
	}
	send(u, key(evHome))
	if u.top != 0 {
		t.Fatalf("Home: top %d (section header must show)", u.top)
	}
	// wheel: 3 rows per step, selection follows into the view
	send(u, Event{Kind: evMouse, Mouse: MouseEvt{Btn: btnWheelDown, Press: true}})
	if u.top != 3 {
		t.Fatalf("wheel down: top %d", u.top)
	}
	if sr := u.itemRows[u.selPos]; sr < 3 {
		t.Fatalf("wheel: selection row %d left the view", sr)
	}
	send(u, Event{Kind: evMouse, Mouse: MouseEvt{Btn: btnWheelUp, Press: true}})
	if u.top != 0 {
		t.Fatalf("wheel up: top %d", u.top)
	}
}

func TestRowActions(t *testing.T) {
	u := testTUI(t, 80, 24)
	if !send(u, key(evEnter)) || u.out.kind != outMove || u.out.path != "/appl/tools/OS_config_check" {
		t.Fatalf("path item: %+v", u.out)
	}
	u = testTUI(t, 80, 24)
	send(u, ru('j'), ru('j')) // gossh: plain item with tasks
	if send(u, key(evEnter)) {
		t.Fatal("plain item must not stop")
	}
	if u.screen != scrRec || u.tool != 0 {
		t.Fatalf("plain item with tasks: screen %v tool %d", u.screen, u.tool)
	}
	send(u, key(evDown))
	if !send(u, key(evEnter)) || u.out.kind != outTask || u.out.tool != 0 || u.out.task != 1 {
		t.Fatalf("task: %+v", u.out)
	}
	u = testTUI(t, 80, 24)
	send(u, ru('j'), ru('j'), ru('j')) // 메모: plain, no tasks
	if send(u, key(evEnter)) || u.screen != scrList || u.msg == "" {
		t.Fatalf("plain item without tasks: screen %v msg %q", u.screen, u.msg)
	}
	if !contains(plainFrame(u), "추천 없는 일반 항목") {
		t.Fatal("description not shown")
	}
}

func TestTabArrowsAndR(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, ru('j'), ru('r')) // pm_monitor -> its tab
	if u.screen != scrRec || u.tool != 1 {
		t.Fatalf("r: screen %v tool %d", u.screen, u.tool)
	}
	send(u, key(evRight), key(evRight), key(evRight), key(evRight))
	if u.tool != 3 {
		t.Fatalf("→: tool %d", u.tool)
	}
	send(u, key(evLeft))
	if u.tool != 2 {
		t.Fatalf("←: tool %d", u.tool)
	}
	send(u, key(evTab))
	if u.screen != scrList {
		t.Fatal("Tab back")
	}
	send(u, ru('j'), ru('j'), ru('r')) // 메모: no tasks
	if u.screen != scrList || !strings.Contains(u.msg, "추천 작업이 없습니다") {
		t.Fatalf("r on item without tasks: %v %q", u.screen, u.msg)
	}
}

func TestSearchFilter(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, ru('/'))
	send(u, typed("GOq")...)
	if !u.searching || u.box.String() != "GOq" || u.out.kind != outNone {
		t.Fatalf("q in search must be text: %q", u.box.String())
	}
	if len(u.itemRows) != 0 || !contains(plainFrame(u), "일치하는 항목이 없습니다") {
		t.Fatalf("no match expected, got %d", len(u.itemRows))
	}
	send(u, key(evBackspace))
	if len(u.itemRows) != 1 || u.selView().name != "gossh" {
		t.Fatalf("filter GO: %d rows", len(u.itemRows))
	}
	pl := plainFrame(u)
	if !contains(pl, "검색[영]: GO") || !contains(pl, "   - gossh") || contains(pl, "pm_monitor") {
		t.Fatalf("filtered screen:\n%s", strings.Join(pl, "\n"))
	}
	send(u, key(evEnter))
	if u.searching || u.filter != "go" {
		t.Fatalf("Enter keeps the filter: searching=%v filter=%q", u.searching, u.filter)
	}
	if send(u, key(evEsc)) || u.filter != "" || len(u.itemRows) != 5 {
		t.Fatalf("Esc clears the kept filter: %q", u.filter)
	}
	// Hangul query matches name and description
	send(u, ru('/'))
	send(u, typed("한글")...)
	if len(u.itemRows) != 1 || u.selView().num != "[3]" {
		t.Fatalf("Hangul search: %d rows", len(u.itemRows))
	}
	send(u, key(evEsc))
	if u.searching || u.filter != "" {
		t.Fatal("Esc in search input clears")
	}
	if !send(u, key(evEsc)) || u.out.kind != outQuit {
		t.Fatal("Esc on the first page quits")
	}
}

// Hangul typed in search, end to end: terminal bytes (split at every byte) -> parser -> search filter.
func TestSearchHangulBytesThroughParser(t *testing.T) {
	stream := []byte("/한글")
	for i := 1; i < len(stream); i++ {
		u := testTUI(t, 80, 24)
		var p inputParser
		send(u, p.Feed(stream[:i])...)
		send(u, p.Feed(stream[i:])...)
		if !u.searching || u.box.String() != "한글" || len(u.itemRows) != 1 || u.selView().num != "[3]" {
			t.Fatalf("split %d: query %q rows %d", i, u.box.String(), len(u.itemRows))
		}
		if !contains(plainFrame(u), "검색[영]: 한글") {
			t.Fatalf("split %d: status line", i)
		}
	}
}

func TestEscAndQBack(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, key(evTab))
	if send(u, ru('q')) || u.screen != scrList {
		t.Fatal("q in rec goes back")
	}
	send(u, ru('?'))
	if send(u, key(evEsc)) || u.help {
		t.Fatal("Esc closes help")
	}
	if !send(u, ru('q')) || u.out.kind != outQuit {
		t.Fatal("q on first page quits")
	}
	u = testTUI(t, 80, 24)
	if !send(u, key(evCtrlC)) || u.out.kind != outQuit {
		t.Fatal("Ctrl+C quits")
	}
}

func TestRecWarningsAndMissingFile(t *testing.T) {
	a := newTestApp(t, tuiConf, "[gossh]\nQ x\nA y\nbad line\n")
	u := newTUI(a, 80, 24)
	if !contains(plainFrame(u), "recommend.conf:4") {
		t.Fatalf("warning not on the status line:\n%s", strings.Join(plainFrame(u), "\n"))
	}
	a = newTestApp(t, tuiConf, "")
	u = newTUI(a, 80, 24)
	u.frame()
	send(u, key(evTab))
	if !contains(plainFrame(u), "recommend.conf 가 없습니다: ") {
		t.Fatalf("missing rec file:\n%s", strings.Join(plainFrame(u), "\n"))
	}
}

// ---- row action output after the TUI (finishAction) ----

func TestFinishActionMove(t *testing.T) {
	a := newTestApp(t, tuiConf, tuiRec)
	var errw bytes.Buffer
	if rc := finishAction(a, outcome{kind: outMove, path: "/appl/tools/pm_monitor"}, &errw); rc != 0 {
		t.Fatalf("rc %d: %s", rc, errw.String())
	}
	b, _ := os.ReadFile(a.CdFile)
	if string(b) != "cd \"/appl/tools/pm_monitor\"\n" {
		t.Fatalf("cd file %q", b)
	}
	if got := a.Out.(*bytes.Buffer).String(); got != "이동: /appl/tools/pm_monitor\n" {
		t.Fatalf("message %q", got)
	}
}

func TestFinishActionUnsafe(t *testing.T) {
	a := newTestApp(t, tuiConf, tuiRec)
	var errw bytes.Buffer
	if rc := finishAction(a, outcome{kind: outMove, path: "/p/$x"}, &errw); rc != 1 {
		t.Fatalf("rc %d", rc)
	}
	if !strings.Contains(errw.String(), "직접 cd 하세요") || !strings.Contains(errw.String(), "/p/$x") {
		t.Fatalf("stderr %q", errw.String())
	}
	if _, err := os.Stat(a.CdFile); err == nil {
		t.Fatal("cd file written for an unsafe path")
	}
}

func TestFinishActionTask(t *testing.T) {
	a := newTestApp(t, tuiConf, tuiRec)
	if rc := finishAction(a, outcome{kind: outTask, tool: 0, task: 1}, io.Discard); rc != 0 {
		t.Fatal(rc)
	}
	got := a.Out.(*bytes.Buffer).String()
	want := "# [gossh] 파일을 복사하려면?\ngossh -w a -c /tmp/x /tmp/\necho done\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if _, err := os.Stat(a.CdFile); err == nil {
		t.Fatal("task must not write the cd file")
	}
	a.Out = &bytes.Buffer{}
	finishAction(a, outcome{kind: outTask, tool: 0, task: 0}, io.Discard)
	if got := a.Out.(*bytes.Buffer).String(); !strings.Contains(got, "# -w 는 호스트 파일\ngossh -w a \"uptime\"\n") {
		t.Fatalf("D lines: %q", got)
	}
	a.Out = &bytes.Buffer{}
	if rc := finishAction(a, outcome{kind: outQuit}, io.Discard); rc != 0 || a.Out.(*bytes.Buffer).Len() != 0 {
		t.Fatal("quit prints nothing")
	}
}

// ---- loop through a fake terminal ----

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func waitFor(t *testing.T, sb *syncBuf, s string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(sb.String(), s) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timeout waiting for %q", s)
}

type loopRig struct {
	w      *io.PipeWriter
	out    *syncBuf
	resize chan os.Signal
	sig    chan os.Signal
	res    chan outcome
	sigRes chan os.Signal
	size   [2]int
	mu     sync.Mutex
}

func startLoop(t *testing.T, mark bool) (*loopRig, *tui) {
	u := newTUI(newTestApp(t, tuiConf, tuiRec), 80, 24)
	r, w := io.Pipe()
	rig := &loopRig{w: w, out: &syncBuf{}, resize: make(chan os.Signal, 1), sig: make(chan os.Signal, 1),
		res: make(chan outcome, 1), sigRes: make(chan os.Signal, 1), size: [2]int{80, 24}}
	env := termEnv{In: r, Out: rig.out, Resize: rig.resize, Signals: rig.sig, Mark: mark,
		Size: func() (int, int) { rig.mu.Lock(); defer rig.mu.Unlock(); return rig.size[0], rig.size[1] }}
	go func() {
		o, s := runLoop(u, env)
		rig.res <- o
		rig.sigRes <- s
	}()
	t.Cleanup(func() { w.Close() })
	return rig, u
}

func (r *loopRig) wait(t *testing.T) (outcome, os.Signal) {
	t.Helper()
	select {
	case o := <-r.res:
		return o, <-r.sigRes
	case <-time.After(3 * time.Second):
		t.Fatal("loop did not stop")
	}
	return outcome{}, nil
}

func TestLoopNumberMove(t *testing.T) {
	rig, _ := startLoop(t, false)
	rig.w.Write([]byte("2"))
	rig.w.Write([]byte("\r"))
	o, s := rig.wait(t)
	if s != nil || o.kind != outMove || o.path != "/appl/tools/pm_monitor" {
		t.Fatalf("got %+v %v", o, s)
	}
	out := rig.out.String()
	if strings.Contains(out, "\x1b]9999") {
		t.Fatal("marker without MN_FRAME_MARK")
	}
	// "2" and Enter may arrive in one batch (one frame or none in between): only the first frame is sure
	if !strings.Contains(stripANSI(out), "[ 툴 목록 ]") {
		t.Fatalf("frames missing: %q", out)
	}
}

func TestLoopMarkerAndLoneEsc(t *testing.T) {
	rig, _ := startLoop(t, true)
	waitFor(t, rig.out, "\x1b]9999;1\a") // first frame
	rig.w.Write([]byte("G"))
	waitFor(t, rig.out, "\x1b]9999;2\a")
	before := len(rig.out.String())
	rig.w.Write([]byte("G")) // already on the last row: no line changes, marker only
	waitFor(t, rig.out, "\x1b]9999;3\a")
	if got := rig.out.String()[before:]; got != "\x1b]9999;3\a" {
		t.Fatalf("unchanged frame wrote %q", got)
	}
	rig.w.Write([]byte("/x"))
	waitFor(t, rig.out, "\x1b]9999;4\a")
	t0 := time.Now()
	rig.w.Write([]byte{0x1b}) // lone ESC: no marker until the 25 ms timer
	waitFor(t, rig.out, "\x1b]9999;5\a")
	if d := time.Since(t0); d < 20*time.Millisecond {
		t.Fatalf("Esc frame after %v: the lone ESC did not wait", d)
	}
	if !strings.Contains(stripANSI(rig.out.String()[strings.Index(rig.out.String(), "\x1b]9999;4\a"):]), "번호+Enter: 이동") {
		t.Fatal("Esc did not clear the search")
	}
	// ESC split from the rest of an arrow: one marker for the joined key
	rig.w.Write([]byte{0x1b})
	rig.w.Write([]byte("[A"))
	waitFor(t, rig.out, "\x1b]9999;6\a")
	time.Sleep(50 * time.Millisecond)
	if strings.Contains(rig.out.String(), "\x1b]9999;7\a") {
		t.Fatal("split arrow gave two frames")
	}
	rig.w.Write([]byte("q"))
	if o, _ := rig.wait(t); o.kind != outQuit {
		t.Fatalf("q: %+v", o)
	}
}

func TestLoopBurstOneFrame(t *testing.T) {
	rig, _ := startLoop(t, true)
	waitFor(t, rig.out, "\x1b]9999;1\a")
	rig.w.Write([]byte("jjjjkkkk\x1b[<65;5;5M\x1b[<64;5;5M")) // one read: one frame
	waitFor(t, rig.out, "\x1b]9999;2\a")
	time.Sleep(30 * time.Millisecond)
	if strings.Contains(rig.out.String(), "\x1b]9999;3\a") {
		t.Fatal("one read made more than one frame")
	}
	rig.w.Close()
	if o, _ := rig.wait(t); o.kind != outQuit {
		t.Fatalf("EOF: %+v", o)
	}
}

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("boom") }

// A panic in the reader goroutine reaches Protect (runTUI restores the terminal there, then panics again).
func TestLoopReaderPanicCallsProtect(t *testing.T) {
	u := newTUI(newTestApp(t, tuiConf, tuiRec), 80, 24)
	got := make(chan interface{}, 1)
	sig := make(chan os.Signal, 1)
	env := termEnv{In: panicReader{}, Out: io.Discard, Signals: sig,
		Size:    func() (int, int) { return 80, 24 },
		Protect: func() { got <- recover() }}
	done := make(chan struct{})
	go func() { runLoop(u, env); close(done) }()
	select {
	case r := <-got:
		if r != "boom" {
			t.Fatalf("recovered %v", r)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Protect not called")
	}
	sig <- syscall.SIGTERM
	<-done
}

func TestLoopResizeAndSignal(t *testing.T) {
	rig, _ := startLoop(t, true)
	waitFor(t, rig.out, "\x1b]9999;1\a")
	rig.mu.Lock()
	rig.size = [2]int{100, 30}
	rig.mu.Unlock()
	before := len(rig.out.String())
	rig.resize <- syscall.SIGWINCH
	waitFor(t, rig.out, "\x1b]9999;2\a")
	if !strings.Contains(rig.out.String()[before:], "\x1b[2J") {
		t.Fatal("resize must redraw the full screen")
	}
	rig.sig <- syscall.SIGTERM
	o, s := rig.wait(t)
	if s != syscall.SIGTERM || o.kind != outNone {
		t.Fatalf("signal: %+v %v", o, s)
	}
}

func TestTUIHangulSearch(t *testing.T) {
	u := testTUI(t, 80, 24)
	f2 := Event{Kind: evFn, N: 2}
	send(u, ru('/'), f2)
	send(u, typed("dhtm")...) // 오스 (no item has it)
	if u.box.String() != "오스" || !contains(plainFrame(u), "검색[한]: 오스") {
		t.Fatalf("Korean mode: %q\n%s", u.box.String(), strings.Join(plainFrame(u), "\n"))
	}
	send(u, key(evEsc), ru('/'))
	if !u.korean {
		t.Fatal("the mode stays after Esc")
	}
	send(u, typed("gksrmf")...) // 한글
	if u.box.String() != "한글" || len(u.itemRows) != 1 || u.selView().num != "[3]" {
		t.Fatalf("한글 filter: %q rows %d", u.box.String(), len(u.itemRows))
	}
	send(u, f2, ru('x'))
	pl := plainFrame(u)
	if u.korean || u.box.String() != "한글x" || !contains(pl, "검색[영]: 한글x") || !contains(pl, "F2: 한/영") {
		t.Fatalf("back to English: %q\n%s", u.box.String(), strings.Join(pl, "\n"))
	}
	// Backspace deletes the syllable being composed jamo by jamo, then whole runes
	send(u, key(evBackspace), f2)
	send(u, typed("rkqt")...)
	send(u, key(evBackspace), key(evBackspace))
	if u.box.String() != "한글가" {
		t.Fatalf("jamo backspace: %q", u.box.String())
	}
	send(u, key(evBackspace), key(evBackspace), key(evBackspace))
	if u.box.String() != "한" {
		t.Fatalf("rune backspace: %q", u.box.String())
	}
}

func TestTUICommitOnLeave(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, ru('/'), Event{Kind: evFn, N: 2})
	send(u, typed("gks")...) // 한 (composing)
	send(u, key(evEnter))
	if u.searching || u.box.String() != "한" || u.box.han.Preedit() != 0 || u.filter != "한" {
		t.Fatalf("Enter commits: %q filter %q", u.box.String(), u.filter)
	}
	send(u, ru('/'))
	send(u, typed("gks")...)
	send(u, key(evDown)) // other keys commit and keep the text
	if !u.searching || u.box.han.Preedit() != 0 || u.box.String() != "한" {
		t.Fatalf("arrow commits: %q", u.box.String())
	}
	send(u, typed("rmf")...) // 글 composing
	send(u, Event{Kind: evMouse, Mouse: MouseEvt{Btn: btnLeft, Press: true, X: 5, Y: 1}})
	if u.box.han.Preedit() != 0 || u.box.String() != "한글" {
		t.Fatalf("click commits: %q", u.box.String())
	}
	send(u, ru('/'), key(evEsc))
	if u.searching || !u.box.Empty() || u.filter != "" {
		t.Fatal("Esc clears")
	}
}

func TestTUIHotKeyCustom(t *testing.T) {
	a := newTestApp(t, tuiConf, tuiRec)
	a.HotKey = hotKey{ctrl: 'g'}
	u := newTUI(a, 80, 24)
	u.frame()
	send(u, ru('/'), Event{Kind: evFn, N: 2}) // F2 is not the key now: ignored
	if u.korean {
		t.Fatal("F2 must not toggle when Ctrl+G is set")
	}
	send(u, Event{Kind: evCtrl, R: 'g'})
	send(u, typed("gks")...)
	if u.box.String() != "한" || !contains(plainFrame(u), "Ctrl+G: 한/영") {
		t.Fatalf("Ctrl+G toggle: %q", u.box.String())
	}
}

func TestTUIKeyWarn(t *testing.T) {
	a := newTestApp(t, tuiConf, tuiRec)
	a.HotKey, a.KeyWarn = resolveHotKey("shift-space", "")
	u := newTUI(a, 120, 24)
	if !contains(plainFrame(u), "MN_HANGUL_KEY 값 'shift-space' 은(는) 쓸 수 없어 F2 를 씁니다") {
		t.Fatalf("warning not shown:\n%s", strings.Join(plainFrame(u), "\n"))
	}
}

// statsTUI builds a list screen over six path items (alpha, beta, gamma, delta,
// epsilon, zeta) whose move counts are the given numbers, in that order.
func statsTUI(t *testing.T, w, h int, counts ...int) *tui {
	t.Helper()
	const conf = "[A]\n/appl/a/alpha | a\n/appl/a/beta | b\n/appl/a/gamma | c\n/appl/a/delta | d\n/appl/a/epsilon | e\n/appl/a/zeta | f\n"
	a := newTestApp(t, conf, tuiRec)
	var b strings.Builder
	for i, n := range counts {
		for j := 0; j < n; j++ {
			b.WriteString("2026-12-13T08:49\t" + a.Conf.Items[i].Key + "\n")
		}
	}
	a.Stats = LoadStats(statsFile(t, b.String()))
	u := newTUI(a, w, h)
	u.frame()
	return u
}

func lineIndex(lines []string, s string) int {
	for i, l := range lines {
		if strings.Contains(l, s) {
			return i
		}
	}
	return -1
}

func TestListNoRecommendMark(t *testing.T) {
	u := testTUI(t, 160, 30)
	pl := plainFrame(u)
	if contains(pl, "★추천") {
		t.Errorf("the recommend mark is still drawn:\n%s", strings.Join(pl, "\n"))
	}
	if !contains(pl, "[1] /appl/tools/OS_config_check") {
		t.Errorf("list rows are gone:\n%s", strings.Join(pl, "\n"))
	}
}

func TestListTopPanel(t *testing.T) {
	u := statsTUI(t, 160, 30, 5, 3, 8, 1, 2, 4) // total 23
	pl := plainFrame(u)
	checkWidth(t, "panel", u.frame(), 160, 30)
	y := lineIndex(pl, "자주 검색됨")
	if y != 30-(4+2) {
		t.Fatalf("title on line %d, want %d:\n%s", y, 30-(4+2), strings.Join(pl, "\n"))
	}
	if !strings.Contains(pl[y], "자주 검색됨  (총 23건)") {
		t.Errorf("title: %q", pl[y])
	}
	want := []string{
		"1. gamma   8건 ███░░░░░░░ 35%",
		"2. alpha   5건 ██░░░░░░░░ 22%",
		"3. zeta    4건 ██░░░░░░░░ 17%",
		"4. beta    3건 █░░░░░░░░░ 13%",
		"5. epsilon 2건 █░░░░░░░░░  9%",
	}
	for k, w := range want {
		if !strings.Contains(pl[y+1+k], w) {
			t.Errorf("rank %d line %q misses %q", k+1, pl[y+1+k], w)
		}
	}
	if contains(pl, "delta   1건") {
		t.Error("the 6th place must not be shown")
	}
	// the panel is on the right: the left part of those rows stays the detail, status and buttons
	if !strings.Contains(pl[28], "번호+Enter: 이동") || !strings.Contains(pl[29], "[ 이동 ] [ 추천 ]") {
		t.Errorf("status/button lines:\n%q\n%q", pl[28], pl[29])
	}
	var tops []region
	for _, r := range u.regs {
		if r.Kind == regTop {
			tops = append(tops, r)
		}
	}
	if len(tops) != 5 || tops[0].Y != y+1 || tops[0].Idx != 2 || tops[1].Idx != 0 {
		t.Errorf("regTop regions: %+v", tops)
	}
}

func TestListTopEmpty(t *testing.T) {
	u := statsTUI(t, 160, 30)
	pl := plainFrame(u)
	y := lineIndex(pl, "자주 검색됨")
	if y < 0 || !strings.Contains(pl[y+1], "아직 기록 없음") {
		t.Fatalf("empty panel:\n%s", strings.Join(pl, "\n"))
	}
	u.a.Stats = nil // no stats at all works the same
	pl = plainFrame(u)
	if !contains(pl, "아직 기록 없음") {
		t.Errorf("nil Stats:\n%s", strings.Join(pl, "\n"))
	}
}

func TestListTopNarrow(t *testing.T) {
	u := statsTUI(t, 90, 30, 5, 3, 8, 1, 2, 4)
	pl := plainFrame(u)
	if contains(pl, "자주 검색됨") {
		t.Errorf("the panel must be hidden when the status hint would not fit:\n%s", strings.Join(pl, "\n"))
	}
	if !contains(pl, "번호+Enter: 이동") {
		t.Error("status hint missing")
	}
	for _, r := range u.regs {
		if r.Kind == regTop {
			t.Errorf("regTop without a panel: %+v", r)
		}
	}
}

func TestListTopClick(t *testing.T) {
	u := statsTUI(t, 160, 30, 5, 3, 8, 1, 2, 4)
	var r2 region
	for _, r := range u.regs {
		if r.Kind == regTop && r.Idx == 5 { // zeta, 3rd place
			r2 = r
		}
	}
	if r2.Kind != regTop {
		t.Fatal("no region for the 3rd place")
	}
	if send(u, click(r2.X0+2, r2.Y)...) {
		t.Fatal("a click on a rank must not stop the TUI")
	}
	if v := u.selView(); v == nil || v.idx != 5 {
		t.Fatalf("selected %+v, want zeta", v)
	}
	// an item hidden by the filter: the filter is cleared first
	send(u, ru('/'))
	send(u, typed("alpha")...)
	send(u, key(evEnter))
	if len(u.itemRows) != 1 || u.filter != "alpha" {
		t.Fatalf("filter: rows %d %q", len(u.itemRows), u.filter)
	}
	var r3 region
	for _, r := range u.regs {
		if r.Kind == regTop && r.Idx == 2 { // gamma
			r3 = r
		}
	}
	if r3.Kind != regTop {
		t.Fatal("no region for gamma")
	}
	send(u, click(r3.X0+2, r3.Y)...)
	if u.filter != "" || !u.box.Empty() || u.searching {
		t.Errorf("filter not cleared: %q", u.filter)
	}
	if v := u.selView(); v == nil || v.idx != 2 {
		t.Fatalf("selected %+v, want gamma", v)
	}
}

func TestSearchHint(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, ru('/'), ru('a'))
	pl := plainFrame(u)
	i := lineIndex(pl, "검색[영]: a▏  (F2: 한/영)")
	if i < 0 {
		t.Fatalf("hint after the input is missing:\n%s", strings.Join(pl, "\n"))
	}
	if n := strings.Count(strings.Join(pl, "\n"), "한/영"); n != 1 {
		t.Errorf("한/영 appears %d times:\n%s", n, strings.Join(pl, "\n"))
	}
	if !strings.Contains(pl[i], "건   Enter: 유지  Esc: 해제") {
		t.Errorf("rest of the hint: %q", pl[i])
	}

	a := newTestApp(t, tuiConf, tuiRec)
	a.HotKey = hotKey{fn: 3}
	u = newTUI(a, 80, 24)
	u.frame()
	send(u, ru('/'))
	if !contains(plainFrame(u), "검색[영]: ▏낱말을 입력 (한글 검색은 F3)") {
		t.Errorf("F3 label:\n%s", strings.Join(plainFrame(u), "\n"))
	}

	// the recommendation screen
	u = testTUI(t, 80, 24)
	send(u, key(evTab), ru('/'), ru('x'))
	pl = plainFrame(u)
	if !contains(pl, "검색[영]: x▏  (F2: 한/영)") {
		t.Errorf("rec screen hint:\n%s", strings.Join(pl, "\n"))
	}
	if n := strings.Count(strings.Join(pl, "\n"), "한/영"); n != 1 {
		t.Errorf("rec screen: 한/영 appears %d times:\n%s", n, strings.Join(pl, "\n"))
	}
}

// The empty box shows guidance: gone after the first rune or jamo, never part of the
// value, and cut to the width of a narrow terminal.
func TestSearchEmptyHint(t *testing.T) {
	for _, c := range []struct {
		open []Event
		what string
	}{
		{[]Event{ru('/')}, "낱말을 입력"},
		{[]Event{key(evTab), ru('/')}, "질문이나 낱말을 입력"},
	} {
		u := testTUI(t, 80, 24)
		send(u, c.open...)
		en := "검색[영]: ▏" + c.what + " (한글 검색은 F2)"
		if !contains(plainFrame(u), en) || u.box.String() != "" || u.qbox.String() != "" {
			t.Errorf("empty box, want %q:\n%s", en, strings.Join(plainFrame(u), "\n"))
		}
		send(u, ru('a'))
		if contains(plainFrame(u), "검색은 F2") {
			t.Errorf("hint stays after a rune:\n%s", strings.Join(plainFrame(u), "\n"))
		}
		send(u, key(evBackspace), Event{Kind: evFn, N: 2})
		ko := "검색[한]: ▏" + c.what + " (영문 검색은 F2)"
		if !contains(plainFrame(u), ko) {
			t.Errorf("want %q:\n%s", ko, strings.Join(plainFrame(u), "\n"))
		}
		send(u, ru('r'))
		if contains(plainFrame(u), "검색은 F2") {
			t.Errorf("hint stays while composing:\n%s", strings.Join(plainFrame(u), "\n"))
		}

		u = testTUI(t, 30, 24)
		send(u, c.open...)
		for _, l := range plainFrame(u) {
			if strWidth(l) > 30 {
				t.Errorf("line wider than the terminal: %q", l)
			}
		}
	}
}

// With a two-digit count the list search line still fits 80 columns.
func TestSearchEmptyHint80(t *testing.T) {
	conf := "[HPC]\n"
	for i := 10; i < 40; i++ {
		conf += fmt.Sprintf("tool%d | d\n", i)
	}
	u := newTUI(newTestApp(t, conf, ""), 80, 24)
	u.frame()
	send(u, ru('/'))
	pl := plainFrame(u)
	i := lineIndex(pl, "검색[영]: ▏낱말을 입력")
	if i < 0 || !strings.Contains(pl[i], "30건   Enter: 유지  Esc: 해제") {
		t.Errorf("status line cut:\n%s", strings.Join(pl, "\n"))
	}
}

func TestRecUpToSearch(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, key(evTab))
	if u.screen != scrRec || u.task != 0 || u.searching {
		t.Fatalf("start: screen %v task %d searching %v", u.screen, u.task, u.searching)
	}
	send(u, key(evUp))
	if !u.searching || u.qix == nil {
		t.Fatal("Up on the first task must open the search box")
	}
	send(u, key(evEsc))
	if u.searching {
		t.Fatal("Esc closes the box")
	}
	send(u, key(evDown), key(evUp))
	if u.searching || u.task != 0 {
		t.Fatalf("Up on the 2nd task only moves: searching %v task %d", u.searching, u.task)
	}
	send(u, key(evUp))
	if !u.searching {
		t.Fatal("Up on the first task again must open the box")
	}
	// while the box is open, Up does not reopen anything
	send(u, typed("gossh")...)
	send(u, key(evUp))
	if !u.searching || u.qsel != 0 {
		t.Fatalf("Up inside the box: searching %v qsel %d", u.searching, u.qsel)
	}
	// results kept: Up on the first result opens the box again
	send(u, key(evEnter))
	if u.searching || !u.qActive() {
		t.Fatal("Enter keeps the results")
	}
	send(u, key(evUp))
	if !u.searching {
		t.Fatal("Up on the first result must open the box")
	}
	// the tool list screen is not affected
	u = testTUI(t, 80, 24)
	send(u, key(evUp))
	if u.searching {
		t.Fatal("Up on the tool list must not open a search")
	}
}

func TestTUIMissingConfShowsGuidance(t *testing.T) {
	a := newTestApp(t, "", "")
	a.Conf = missingConf("/nfs/th/dir.conf", []string{"/nfs/th/dir.conf", etcConf}, os.ErrNotExist)
	u := newTUI(a, 120, 24)
	scr := strings.Join(u.frame(), "\n")
	for _, want := range []string{"dir.conf 가 없어 빈 목록입니다", "찾아본 곳: /nfs/th/dir.conf", "'경로 | 설명'"} {
		if !strings.Contains(stripANSI(scr), want) {
			t.Errorf("missing %q in screen:\n%s", want, stripANSI(scr))
		}
	}
	if send(u, key(evTab)) {
		t.Fatal("tab must not stop")
	}
}
