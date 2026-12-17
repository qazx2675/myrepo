package main

import (
	"testing"
	"time"
)

func click(x, y int) []Event {
	return []Event{
		{Kind: evMouse, Mouse: MouseEvt{Btn: btnLeft, X: x, Y: y, Press: true}},
		{Kind: evMouse, Mouse: MouseEvt{Btn: btnLeft, X: x, Y: y, Press: false}},
	}
}

// The header " [ 툴 목록 ]  [ 추천작업 ]" has Hangul: columns are display columns, not bytes or runes.
func TestHitTestHangulHeader(t *testing.T) {
	u := testTUI(t, 80, 24)
	cases := []struct {
		x    int
		want regKind
	}{
		{0, 0},           // leading space
		{1, regTabList},  // "["
		{11, regTabList}, // "]" of "[ 툴 목록 ]" (width 11: 1..11)
		{12, 0},          // gap
		{13, 0},          // gap
		{14, regTabRec},  // "[" of "[ 추천작업 ]" (width 12: 14..25)
		{25, regTabRec},
		{26, 0},
	}
	for _, c := range cases {
		r := hitTest(u.regs, c.x, 0)
		var got regKind
		if r != nil {
			got = r.Kind
		}
		if got != c.want {
			t.Errorf("x=%d: got %v want %v", c.x, got, c.want)
		}
	}
	// The byte offset of "[ 추천작업 ]" is 16 ("[ 툴 목록 ]" is 14 bytes): a byte-based hit-test would miss col 14.
	send(u, click(14, 0)...)
	if u.screen != scrRec {
		t.Fatal("click on 추천작업 tab did not open it")
	}
	send(u, click(3, 0)...)
	if u.screen != scrList {
		t.Fatal("click on 툴 목록 tab did not open it")
	}
}

func rowY(t *testing.T, u *tui, pos int) int {
	t.Helper()
	ri := u.itemRows[pos]
	for _, r := range u.regs {
		if r.Kind == regRow && r.Idx == ri {
			return r.Y
		}
	}
	t.Fatalf("row of item %d not on screen", pos)
	return -1
}

func TestClickRowSelectsThenRuns(t *testing.T) {
	u := testTUI(t, 80, 24)
	y := rowY(t, u, 4) // "   - [3] /appl/한글경로/설치도구"
	// column 15 is inside the Hangul path text
	if send(u, click(15, y)...) {
		t.Fatal("first click must only select")
	}
	if u.selPos != 4 {
		t.Fatalf("selPos %d", u.selPos)
	}
	if !send(u, click(30, y)...) {
		t.Fatal("second click on the selected row must run the action")
	}
	if u.out.kind != outMove || u.out.path != "/appl/한글경로/설치도구" {
		t.Fatalf("out %+v", u.out)
	}
}

func TestClickSectionHeaderDoesNothing(t *testing.T) {
	u := testTUI(t, 80, 24)
	if send(u, click(2, 2)...) || u.selPos != 0 { // row 0 is " HPC"
		t.Fatalf("header click: selPos %d", u.selPos)
	}
}

func TestDoubleClickWindow(t *testing.T) {
	u := testTUI(t, 80, 24)
	now := time.Unix(1000, 0)
	u.now = func() time.Time { return now }
	y := rowY(t, u, 2) // gossh: plain item with tasks
	send(u, click(5, y)...)
	send(u, ru('k')) // selection moves away
	now = now.Add(300 * time.Millisecond)
	send(u, click(5, y)...) // double click within 400 ms: runs although not selected
	if u.screen != scrRec || u.tool != 0 {
		t.Fatalf("double click: screen %v tool %d", u.screen, u.tool)
	}

	u = testTUI(t, 80, 24)
	u.now = func() time.Time { return now }
	send(u, click(5, y)...)
	send(u, ru('k'))
	now = now.Add(500 * time.Millisecond)
	send(u, click(5, y)...) // too late: only selects
	if u.screen != scrList || u.selPos != 2 {
		t.Fatalf("slow click: screen %v selPos %d", u.screen, u.selPos)
	}
}

func TestClickButtons(t *testing.T) {
	u := testTUI(t, 80, 24)
	var mv, rc *region
	for i := range u.regs {
		switch u.regs[i].Kind {
		case regBtnMove:
			mv = &u.regs[i]
		case regBtnRec:
			rc = &u.regs[i]
		}
	}
	if mv == nil || rc == nil || mv.Y != 23 || rc.Y != 23 {
		t.Fatalf("buttons: %+v %+v", mv, rc)
	}
	rcx, rcy := rc.X0+1, rc.Y
	mvx, mvy := mv.X0+2, mv.Y
	send(u, ru('j'), ru('j')) // gossh
	send(u, click(rcx, rcy)...)
	if u.screen != scrRec || u.tool != 0 {
		t.Fatalf("[ 추천 ]: screen %v tool %d", u.screen, u.tool)
	}
	u = testTUI(t, 80, 24)
	if !send(u, click(mvx, mvy)...) || u.out.kind != outMove {
		t.Fatalf("[ 이동 ]: %+v", u.out)
	}
}

func TestClickToolTabAndTaskHangul(t *testing.T) {
	u := testTUI(t, 80, 24)
	send(u, key(evTab))
	// " < gossh >   pm_monitor     설치도구     (목록에 없음) foo  "
	// tab 0 "< gossh >" cols 1..9, tab 1 "  pm_monitor  " 11..24, tab 2 "  설치도구  " 26..37 (Hangul = 2 cols)
	want := map[int]int{1: 0, 9: 0, 11: 1, 24: 1, 26: 2, 37: 2, 39: 3}
	for x, tool := range want {
		r := hitTest(u.regs, x, 3)
		if r == nil || r.Kind != regToolTab || r.Idx != tool {
			t.Errorf("x=%d: got %+v want tool %d", x, r, tool)
		}
	}
	send(u, click(30, 3)...)
	if u.tool != 2 {
		t.Fatalf("tool tab click: %d", u.tool)
	}
	if !send(u, click(10, 5)...) { // task 1 is selected: a click runs it
		t.Fatal("click on the selected task must run it")
	}
	if u.out.kind != outTask || u.out.tool != 2 || u.out.task != 0 {
		t.Fatalf("out %+v", u.out)
	}
}

func TestMouseIgnoresReleaseAndOtherButtons(t *testing.T) {
	u := testTUI(t, 80, 24)
	y := rowY(t, u, 2)
	send(u, Event{Kind: evMouse, Mouse: MouseEvt{Btn: btnLeft, X: 5, Y: y, Press: false}})
	send(u, Event{Kind: evMouse, Mouse: MouseEvt{Btn: 2, X: 5, Y: y, Press: true}})
	if u.selPos != 0 {
		t.Fatalf("release/right click changed selection: %d", u.selPos)
	}
}

func TestClickHeaderQuitAndHelp(t *testing.T) {
	u := testTUI(t, 80, 24)
	var q, h *region
	for i := range u.regs {
		switch u.regs[i].Kind {
		case regQuit:
			q = &u.regs[i]
		case regHelp:
			h = &u.regs[i]
		}
	}
	if q == nil || h == nil {
		t.Fatal("no quit/help regions")
	}
	if q.X1 > 79 || h.X1 > 79 {
		t.Fatalf("regions past the usable width: %+v %+v", q, h)
	}
	hx, hy := h.X0, h.Y
	qx, qy := q.X0, q.Y
	send(u, click(hx, hy)...)
	if !u.help {
		t.Fatal("help click")
	}
	send(u, click(10, 10)...)
	if u.help {
		t.Fatal("click closes help")
	}
	if !send(u, click(qx, qy)...) || u.out.kind != outQuit {
		t.Fatal("quit click")
	}
}

// A double click that moves must finish on the button release, not the press: otherwise the
// release report arrives after the terminal is restored and the shell gets ^[[<0;x;ym as typed text.
func TestDoubleClickMoveWaitsForRelease(t *testing.T) {
	u := testTUI(t, 80, 24)
	now := time.Unix(1000, 0)
	u.now = func() time.Time { return now }
	y := rowY(t, u, 0) // path item 1
	press := Event{Kind: evMouse, Mouse: MouseEvt{Btn: btnLeft, X: 5, Y: y, Press: true}}
	release := Event{Kind: evMouse, Mouse: MouseEvt{Btn: btnLeft, X: 5, Y: y, Press: false}}
	send(u, ru('j')) // selection elsewhere, so only the double click moves
	if send(u, press, release) {
		t.Fatal("first click must only select")
	}
	send(u, ru('k'))
	now = now.Add(200 * time.Millisecond)
	if send(u, press) {
		t.Fatal("second press must not finish before its release")
	}
	if !u.relPend || u.out.kind != outMove {
		t.Fatalf("second press must choose the move: relPend %v out %+v", u.relPend, u.out)
	}
	wheel := Event{Kind: evMouse, Mouse: MouseEvt{Btn: btnWheelDown, Press: true}}
	if send(u, wheel) {
		t.Fatal("other mouse reports while waiting do nothing")
	}
	if !send(u, release) {
		t.Fatal("release must finish the move")
	}
	if u.out.kind != outMove {
		t.Fatalf("out %+v", u.out)
	}
}

// If the release is lost, the next key finishes the chosen action.
func TestReleaseLostKeyFinishes(t *testing.T) {
	u := testTUI(t, 80, 24)
	y := rowY(t, u, 0) // item 0 is selected at start: one press on it chooses the move
	if send(u, Event{Kind: evMouse, Mouse: MouseEvt{Btn: btnLeft, X: 5, Y: y, Press: true}}) || !u.relPend {
		t.Fatalf("press on the selected path row must wait for the release: relPend %v", u.relPend)
	}
	if !send(u, ru('x')) || u.out.kind != outMove {
		t.Fatalf("key while waiting must finish the move: %+v", u.out)
	}
}
