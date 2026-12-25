// tui.go - the full-screen TUI of mn: state, actions (keyboard and mouse), layout, and the event loop.
// Plan sections 8 (screens, keys, mouse, row actions) and 9 (speed rules).
//
// Structure:
//   - tui.apply(Event) changes the state only (no I/O). It returns true when the TUI must stop; t.out says why.
//   - tui.frame() builds exactly h screen lines for the current size and records the click regions.
//   - runLoop reads input in one goroutine, applies every ready event, and draws one frame per batch.
//   - runTUI sets up the real terminal and restores it on every exit path, then runs the row action.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	dblClick = 400 * time.Millisecond
	// relWait: after a click chose an action (move, task, quit) the TUI waits for the button release
	// so the terminal does not send it to the shell after exit. With no release in this time it acts anyway.
	relWait = 500 * time.Millisecond
	// flushWait: time for mouse reports in flight to arrive before the input is flushed at exit.
	flushWait = 30 * time.Millisecond
	wheelN    = 3
	maxDigit  = 9

	minW = 30
	minH = 8

	enterAlt  = "\x1b[?1049h"
	mouseOn   = "\x1b[?1000h\x1b[?1006h"
	hideCur   = "\x1b[?25l"
	leaveSeq  = "\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l"
	sgrTabOn  = "\x1b[1;7m"
	markerEnv = "MN_FRAME_MARK"
)

type screenID int

const (
	scrList screenID = iota
	scrRec
)

type outKind int

const (
	outNone outKind = iota
	outQuit
	outMove
	outTask
)

// outcome is why the TUI stopped.
type outcome struct {
	kind       outKind
	path       string // outMove
	key        string // outMove: dir.conf key for the stats file
	tool, task int    // outTask
}

// itemView is one dir.conf item with its display strings and widths precomputed at start.
type itemView struct {
	idx    int // index into Conf.Items
	indent int // 2 in a top section, 3 in a sub-section
	num    string
	numW   int
	name   string
	nameW  int
	isPath bool
	desc   string // first description line
	descW  int
	descs  []string // every description line (clean)
	endW   int      // indent + "- " + "[n] " + name
	hay    string   // ASCII-lowered name + desc lines (same text as mnc search)
	tool   int      // linked tool index or -1
}

// dispRow is one row of the tool list: a section header or an item.
type dispRow struct {
	sec   bool
	text  string // section text
	textW int
	sub   bool
	view  int // index into views (item rows)
	pos   int // index into itemRows (item rows), -1 for headers
}

type clickRec struct {
	kind regKind
	idx  int
	at   time.Time
}

type tui struct {
	a     *App
	pal   palette
	views []itemView
	now   func() time.Time

	w, h int

	screen  screenID
	help    bool
	helpTop int

	// tool list
	rows     []dispRow
	itemRows []int // row index of every item row
	selPos   int   // index into itemRows, -1 when the list is empty
	top      int
	listH    int
	nameColW int // width for which nameCol is valid
	nameCol  int

	// search and number entry
	searching bool      // a search box has focus (tool list: box, recommendation screen: qbox)
	box       searchBox // tool list search
	korean    bool      // Korean/English mode of every search box (starts English, stays for the run)
	filter    string    // applied filter text (lowered)
	num       string
	msg       string

	// recommendation screen
	tool, task, taskTop, tabStart int
	taskH                         int
	qbox                          searchBox // question search box of the recommendation screen
	qix                           *qIndex   // built at the first search
	qhits                         []qHit    // results of qbox (empty box: none)
	qsel, qTop                    int       // selected result and first shown result

	regs      []region
	lastClick clickRec
	relPend   bool // a click chose an action: finish on the left button release (t.out is set)
	sepW      int
	sep       string

	out outcome
}

func newTUI(a *App, w, h int) *tui {
	t := &tui{a: a, now: time.Now, selPos: -1}
	if useColor(true, os.Getenv("NO_COLOR")) {
		t.pal = ansiPalette
	}
	c := a.Conf
	if c == nil {
		c = &Conf{}
		a.Conf = c
	}
	t.views = make([]itemView, len(c.Items))
	for i, it := range c.Items {
		v := &t.views[i]
		v.idx = i
		v.indent = 2
		if len(it.Section) > 1 {
			v.indent = 3
		}
		v.isPath = it.IsPath
		v.name = cleanText(it.Name)
		v.nameW = strWidth(v.name)
		v.endW = v.indent + 2 + v.nameW
		if it.IsPath {
			v.num = "[" + strconv.Itoa(it.Num) + "]"
			v.numW = len(v.num)
			v.endW += v.numW + 1
		}
		dl := it.DescLines()
		v.descs = make([]string, len(dl))
		for k, d := range dl {
			v.descs[k] = cleanText(d)
		}
		if len(v.descs) > 0 {
			v.desc = v.descs[0]
			v.descW = strWidth(v.desc)
		}
		v.hay = asciiLower(it.Name + " " + strings.Join(dl, "\n"))
		v.tool = a.Rec.ToolForItem(i)
	}
	t.applyFilter("")
	if a.Rec != nil && len(a.Rec.Warnings) > 0 {
		t.msg = a.Rec.Warnings[0]
		if n := len(a.Rec.Warnings) - 1; n > 0 {
			t.msg += " (경고 " + strconv.Itoa(n) + "건 더)"
		}
	}
	if ml := a.Conf.MissingLines(); ml != nil && t.msg == "" {
		t.msg = ml[0]
	}
	if a.KeyWarn != "" {
		t.msg = a.KeyWarn // a toggle key value that cannot be used is the first thing to fix
	}
	t.resize(w, h)
	return t
}

func (t *tui) resize(w, h int) {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	t.w, t.h = w, h
}

func (t *tui) tools() []Tool {
	if t.a.Rec == nil || !t.a.Rec.Found {
		return nil
	}
	return t.a.Rec.Tools
}

// ---- filter ----

// filterBox filters the list by the search box. While a syllable is being composed
// and the whole text matches nothing, it filters by the committed text only: "설ㅈ"
// on the way to "설정" then does not empty the list and lose the selection.
func (t *tui) filterBox() {
	q := asciiLower(t.box.String())
	if t.box.Composing() && !t.anyMatch(q) {
		q = asciiLower(t.box.Committed())
	}
	t.applyFilter(q)
}

// commitBox makes the composed syllable final and filters by the whole text.
func (t *tui) commitBox() {
	t.box.Commit()
	if q := asciiLower(t.box.String()); q != t.filter {
		t.applyFilter(q)
	}
}

// anyMatch reports whether an item contains the lowered query q.
func (t *tui) anyMatch(q string) bool {
	for i := range t.views {
		if strings.Contains(t.views[i].hay, q) {
			return true
		}
	}
	return false
}

// applyFilter rebuilds the rows for the lowered query q (in memory, plan 9 rule 7).
// The selected item stays selected when it still matches.
func (t *tui) applyFilter(q string) {
	keep := -1
	if v := t.selView(); v != nil {
		keep = v.idx
	}
	t.filter = q
	t.rows = t.rows[:0]
	t.itemRows = t.itemRows[:0]
	lastTop, lastSec := "", "\x01"
	for i := range t.views {
		v := &t.views[i]
		if q != "" && !strings.Contains(v.hay, q) {
			continue
		}
		it := &t.a.Conf.Items[v.idx]
		sec := it.SectionString()
		top, sub := sec, ""
		if k := strings.IndexByte(sec, '/'); k >= 0 {
			top, sub = sec[:k], sec[k+1:]
		}
		if top != lastTop {
			s := cleanText(top)
			t.rows = append(t.rows, dispRow{sec: true, text: s, textW: strWidth(s), pos: -1})
			lastTop = top
		}
		if sec != lastSec && sub != "" {
			s := cleanText(sub)
			t.rows = append(t.rows, dispRow{sec: true, text: s, textW: strWidth(s), sub: true, pos: -1})
		}
		lastSec = sec
		t.rows = append(t.rows, dispRow{view: i, pos: len(t.itemRows)})
		t.itemRows = append(t.itemRows, len(t.rows)-1)
	}
	t.selPos = -1
	if len(t.itemRows) > 0 {
		t.selPos = 0
		for p, ri := range t.itemRows {
			if t.views[t.rows[ri].view].idx == keep {
				t.selPos = p
				break
			}
		}
	}
	t.top = 0
}

func (t *tui) selView() *itemView {
	if t.selPos < 0 || t.selPos >= len(t.itemRows) {
		return nil
	}
	return &t.views[t.rows[t.itemRows[t.selPos]].view]
}

// ---- events ----

// apply handles one event. It returns true when the TUI must stop (t.out holds the reason).
func (t *tui) apply(ev Event) bool {
	if ev.Kind == evCtrlC || ev.Kind == evEOF {
		t.out = outcome{kind: outQuit}
		return true
	}
	if t.relPend { // the action is chosen: a key means the release was lost, so finish now
		return ev.Kind != evMouse || (ev.Mouse.Btn == btnLeft && !ev.Mouse.Press)
	}
	if ev.Kind == evMouse {
		if t.mouse(ev.Mouse) {
			if ev.Mouse.Press { // the release of this click is still to come: do not leave it to the shell
				t.relPend = true
				return false
			}
			return true
		}
		return false
	}
	t.msg = ""
	if t.help {
		t.helpKey(ev)
		return false
	}
	if t.searching && t.screen == scrRec {
		if t.recSearchKey(ev) {
			return false
		}
	} else if t.searching {
		if t.box.Key(ev, t.a.HotKey, &t.korean) {
			t.filterBox()
			return false
		}
		switch ev.Kind {
		case evEnter:
			t.commitBox()
			t.searching = false
			return false
		case evEsc:
			t.searching = false
			t.box.Clear()
			t.applyFilter("")
			return false
		}
		// other keys (arrows, Tab, ...) work as usual; the query stays and the syllable becomes final
		t.commitBox()
	}
	if ev.Kind == evRune && ev.R >= '0' && ev.R <= '9' {
		if len(t.num) < maxDigit {
			t.num += string(ev.R)
		}
		return false
	}
	if t.num != "" {
		switch ev.Kind {
		case evBackspace:
			t.num = t.num[:len(t.num)-1]
			return false
		case evEsc:
			t.num = ""
			return false
		case evEnter:
			n := t.num
			t.num = ""
			return t.numberAction(n)
		}
		t.num = "" // any other key drops the typed number
	}
	switch ev.Kind {
	case evUp:
		if t.upOpensSearch() {
			t.openQuery() // nothing above the first task: the search box, like "/"
		} else {
			t.move(-1)
		}
	case evDown:
		t.move(1)
	case evPgUp:
		t.move(-t.page())
	case evPgDn:
		t.move(t.page())
	case evHome:
		t.moveTo(0)
	case evEnd:
		t.moveTo(1 << 30)
	case evLeft:
		t.switchTool(-1)
	case evRight:
		t.switchTool(1)
	case evTab:
		t.toggleMain()
	case evEnter:
		return t.rowAction()
	case evEsc:
		return t.back()
	case evRune:
		switch ev.R {
		case 'k':
			t.move(-1)
		case 'j':
			t.move(1)
		case 'g':
			t.moveTo(0)
		case 'G':
			t.moveTo(1 << 30)
		case 'q':
			return t.back()
		case '?':
			t.help, t.helpTop = true, 0
		case 'r':
			t.openRecOfSelected()
		case '/':
			if t.screen == scrList {
				t.searching = true
				t.box.Clear()
				t.applyFilter("")
			} else {
				t.openQuery() // the question stays, so it can be changed
			}
		}
	}
	return false
}

func (t *tui) page() int {
	n := t.listH
	if t.screen == scrRec {
		n = t.taskH
	}
	if n < 1 {
		n = 1
	}
	return n
}

func (t *tui) move(d int) {
	if t.qActive() {
		t.setHit(t.qsel + d)
		return
	}
	if t.screen == scrRec {
		t.setTask(t.task + d)
		return
	}
	if t.selPos < 0 {
		return
	}
	t.setSel(t.selPos + d)
}

func (t *tui) moveTo(p int) {
	if t.qActive() {
		t.setHit(p)
		return
	}
	if t.screen == scrRec {
		t.setTask(p)
		return
	}
	if t.selPos >= 0 {
		t.setSel(p)
	}
}

func (t *tui) setSel(p int) {
	if p >= len(t.itemRows) {
		p = len(t.itemRows) - 1
	}
	if p < 0 {
		p = 0
	}
	if len(t.itemRows) == 0 {
		p = -1
	}
	t.selPos = p
}

func (t *tui) setTask(k int) {
	tools := t.tools()
	if t.tool < 0 || t.tool >= len(tools) {
		return
	}
	n := len(tools[t.tool].Tasks)
	if k >= n {
		k = n - 1
	}
	if k < 0 {
		k = 0
	}
	t.task = k
}

func (t *tui) switchTool(d int) {
	if t.screen != scrRec || t.qActive() { // with results the tab follows the selected result
		return
	}
	n := len(t.tools())
	if n == 0 {
		return
	}
	k := t.tool + d
	if k < 0 {
		k = 0
	}
	if k >= n {
		k = n - 1
	}
	t.selectTool(k)
}

func (t *tui) selectTool(k int) {
	if k != t.tool {
		t.task, t.taskTop = 0, 0
	}
	t.tool = k
}

func (t *tui) toggleMain() {
	if t.screen == scrRec {
		t.searching = false
		t.screen = scrList
		return
	}
	t.openRec(-1)
}

// openRec shows the recommendation screen; k < 0 keeps the current tool unless the selected item has one.
func (t *tui) openRec(k int) {
	t.searching = false
	if k < 0 {
		if v := t.selView(); v != nil && v.tool >= 0 {
			k = v.tool
		} else {
			k = t.tool
		}
	}
	if n := len(t.tools()); k >= n {
		k = 0
	}
	if !t.qbox.Empty() && k != t.tool {
		// another tool was chosen: old results would hide it, and Enter would print
		// the command of an old result
		t.clearQuery()
	}
	t.selectTool(k)
	t.screen = scrRec
}

func (t *tui) openRecOfSelected() {
	if t.screen == scrRec {
		return
	}
	v := t.selView()
	switch {
	case t.a.Rec == nil || !t.a.Rec.Found:
		t.msg = "recommend.conf 가 없습니다: " + t.a.recPath()
	case v == nil:
	case v.tool < 0:
		t.msg = "추천 작업이 없습니다: " + v.name
	default:
		t.openRec(v.tool)
	}
}

// back is q / Esc: one level back. On the first page it quits.
func (t *tui) back() bool {
	switch {
	case t.qActive():
		t.clearQuery()
	case t.screen == scrRec:
		t.screen = scrList
	case t.filter != "":
		t.box.Clear()
		t.applyFilter("")
	default:
		t.out = outcome{kind: outQuit}
		return true
	}
	return false
}

func (t *tui) rowAction() bool {
	if t.qActive() {
		return t.hitAction(t.qsel)
	}
	if t.screen == scrRec {
		return t.taskAction(t.task)
	}
	v := t.selView()
	if v == nil {
		return false
	}
	if v.isPath {
		t.out = outcome{kind: outMove, path: t.a.Conf.Items[v.idx].Name, key: t.a.Conf.Items[v.idx].Key}
		return true
	}
	if v.tool >= 0 && len(t.tools()) > v.tool && len(t.tools()[v.tool].Tasks) > 0 {
		t.openRec(v.tool)
		return false
	}
	t.msg = "경로 항목이 아니고 추천 작업도 없습니다 (설명만 표시)"
	return false
}

func (t *tui) taskAction(k int) bool {
	tools := t.tools()
	if t.tool < 0 || t.tool >= len(tools) || k < 0 || k >= len(tools[t.tool].Tasks) {
		return false
	}
	t.out = outcome{kind: outTask, tool: t.tool, task: k}
	return true
}

func (t *tui) numberAction(s string) bool {
	n, err := strconv.Atoi(s)
	if t.qActive() {
		if err != nil || n < 1 || n > len(t.qhits) {
			t.msg = "번호 " + s + " 은(는) 범위를 벗어났습니다 (1~" + strconv.Itoa(len(t.qhits)) + ")"
			return false
		}
		return t.hitAction(n - 1)
	}
	if t.screen == scrRec {
		tools := t.tools()
		if t.tool < 0 || t.tool >= len(tools) {
			return false
		}
		cnt := len(tools[t.tool].Tasks)
		if err != nil || n < 1 || n > cnt {
			t.msg = "번호 " + s + " 은(는) 범위를 벗어났습니다 (1~" + strconv.Itoa(cnt) + ")"
			return false
		}
		t.task = n - 1
		return t.taskAction(n - 1)
	}
	idx := -1
	if err == nil {
		idx = t.a.Conf.PathItem(n)
	}
	if idx < 0 {
		t.msg = "번호 " + s + " 은(는) 범위를 벗어났습니다 (1~" + strconv.Itoa(t.a.Conf.PathCount()) + ")"
		return false
	}
	t.out = outcome{kind: outMove, path: t.a.Conf.Items[idx].Name, key: t.a.Conf.Items[idx].Key}
	return true
}

func (t *tui) helpKey(ev Event) {
	switch ev.Kind {
	case evUp:
		t.helpTop--
	case evDown:
		t.helpTop++
	case evPgUp:
		t.helpTop -= t.h - 3
	case evPgDn:
		t.helpTop += t.h - 3
	default:
		if ev.Kind == evRune && (ev.R == 'k' || ev.R == 'j') {
			if ev.R == 'k' {
				t.helpTop--
			} else {
				t.helpTop++
			}
			return
		}
		t.help = false
	}
	if t.helpTop < 0 {
		t.helpTop = 0
	}
}

// mouse handles one SGR report: left press and the wheel. Releases and other buttons do nothing.
func (t *tui) mouse(m MouseEvt) bool {
	if !m.Press || m.Btn&mouseMotion != 0 {
		return false
	}
	if m.Btn == btnWheelUp || m.Btn == btnWheelDown {
		d := wheelN
		if m.Btn == btnWheelUp {
			d = -wheelN
		}
		t.wheel(d)
		return false
	}
	if m.Btn != btnLeft {
		return false
	}
	t.msg = ""
	t.num = ""
	if t.searching {
		t.box.Commit() // a click makes the syllable being composed final
		t.qbox.Commit()
	}
	r := hitTest(t.regs, m.X, m.Y)
	if t.help {
		if r == nil || r.Kind != regQuit {
			t.help = false
			return false
		}
	}
	if r == nil {
		return false
	}
	now := t.now()
	dbl := t.lastClick.kind == r.Kind && t.lastClick.idx == r.Idx && now.Sub(t.lastClick.at) <= dblClick
	t.lastClick = clickRec{kind: r.Kind, idx: r.Idx, at: now}
	switch r.Kind {
	case regTabList:
		if t.screen == scrRec {
			t.searching = false
		}
		t.screen = scrList
	case regTabRec:
		if t.screen != scrRec {
			t.openRec(-1)
		}
	case regQuit:
		t.out = outcome{kind: outQuit}
		return true
	case regHelp:
		t.help, t.helpTop = true, 0
	case regRow:
		if r.Idx < 0 || r.Idx >= len(t.rows) || t.rows[r.Idx].sec {
			return false
		}
		p := t.rows[r.Idx].pos
		if p == t.selPos || dbl {
			t.selPos = p
			t.lastClick = clickRec{}
			return t.rowAction()
		}
		t.selPos = p
	case regTop:
		t.selectItem(r.Idx)
	case regBtnMove:
		v := t.selView()
		if v != nil && v.isPath {
			return t.rowAction()
		}
		t.msg = "경로 항목을 선택하세요"
	case regBtnRec:
		t.openRecOfSelected()
	case regRecSearch:
		t.openQuery()
	case regToolTab:
		if t.qActive() {
			t.clearQuery()
		}
		t.selectTool(r.Idx)
	case regTask:
		if t.qActive() {
			if r.Idx == t.qsel || dbl {
				t.lastClick = clickRec{}
				return t.hitAction(r.Idx)
			}
			t.setHit(r.Idx)
			return false
		}
		if r.Idx == t.task || dbl {
			t.task = r.Idx
			t.lastClick = clickRec{}
			return t.taskAction(r.Idx)
		}
		t.setTask(r.Idx)
	}
	return false
}

// wheel scrolls the view by d rows and keeps the selection inside the view.
func (t *tui) wheel(d int) {
	if t.help {
		t.helpTop += d
		if t.helpTop < 0 {
			t.helpTop = 0
		}
		return
	}
	if t.qActive() {
		t.qTop = clamp(t.qTop+d, 0, maxInt(0, len(t.qhits)-t.taskH))
		t.setHit(clamp(t.qsel, t.qTop, t.qTop+t.taskH-1))
		return
	}
	if t.screen == scrRec {
		tools := t.tools()
		if t.tool < 0 || t.tool >= len(tools) {
			return
		}
		n := len(tools[t.tool].Tasks)
		t.taskTop = clamp(t.taskTop+d, 0, maxInt(0, n-t.taskH))
		if t.task < t.taskTop {
			t.task = t.taskTop
		}
		if t.task >= t.taskTop+t.taskH {
			t.task = t.taskTop + t.taskH - 1
		}
		t.setTask(t.task)
		return
	}
	if t.selPos < 0 {
		return
	}
	t.top = clamp(t.top+d, 0, maxInt(0, len(t.rows)-t.listH))
	sr := t.itemRows[t.selPos]
	if sr >= t.top && sr < t.top+t.listH {
		return
	}
	for p, ri := range t.itemRows {
		if ri >= t.top && ri < t.top+t.listH {
			t.selPos = p
			if d < 0 {
				// wheel up: the lowest visible item
				for q := p; q < len(t.itemRows) && t.itemRows[q] < t.top+t.listH; q++ {
					t.selPos = q
				}
			}
			return
		}
	}
}

func clamp(x, lo, hi int) int {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---- layout ----

// frame builds exactly t.h lines for the size t.w x t.h and records the click regions.
// The usable width is w-1: no line reaches the last column (no pending-wrap, ESC[K stays safe).
func (t *tui) frame() []string {
	lines := make([]string, t.h)
	t.regs = t.regs[:0]
	uw := t.w - 1
	if t.w < minW || t.h < minH {
		l := newLine(uw, false)
		l.add("", "창이 너무 작습니다 (q: 종료)", -1)
		lines[0] = l.String()
		return lines
	}
	if t.sepW != uw {
		t.sep = t.pal.Dim + strings.Repeat("─", uw) + sgrReset
		t.sepW = uw
	}
	lines[0] = t.headerLine(uw)
	lines[1] = t.sep
	switch {
	case t.help:
		t.helpLines(lines, uw)
	case t.screen == scrRec:
		t.recLines(lines, uw)
	default:
		t.listLines(lines, uw)
	}
	return lines
}

func (t *tui) headerLine(uw int) string {
	l := newLine(uw, false)
	l.spaces(1)
	tab := func(label string, on bool, k regKind) {
		x0 := l.used
		st := ""
		if on {
			st = sgrTabOn
		}
		l.add(st, label, -1)
		t.regs = append(t.regs, region{Y: 0, X0: x0, X1: l.used, Kind: k})
	}
	tab("[ 툴 목록 ]", t.screen == scrList && !t.help, regTabList)
	l.spaces(2)
	tab("[ 추천작업 ]", t.screen == scrRec && !t.help, regTabRec)
	right := "q 종료  ? 도움말"
	rw := strWidth(right)
	if l.used+2+rw <= uw {
		l.padTo(uw - rw)
		x0 := l.used
		l.add("", "q 종료", -1)
		t.regs = append(t.regs, region{Y: 0, X0: x0, X1: l.used, Kind: regQuit})
		l.spaces(2)
		x0 = l.used
		l.add("", "? 도움말", -1)
		t.regs = append(t.regs, region{Y: 0, X0: x0, X1: l.used, Kind: regHelp})
	}
	return l.String()
}

// listBottom returns the detail height for the tool list.
func detailRows(h int) int {
	switch {
	case h >= 24:
		return 4
	case h >= 16:
		return 3
	}
	return 2
}

func (t *tui) listLines(lines []string, uw int) {
	h := t.h
	dh := detailRows(h)
	t.listH = h - 2 - (1 + dh + 2)
	if t.listH < 1 {
		t.listH = 1
	}
	if t.nameColW != uw {
		end := 0
		for i := range t.views {
			if t.views[i].endW > end {
				end = t.views[i].endW
			}
		}
		t.nameCol = minInt(end, uw*55/100)
		t.nameColW = uw
	}
	t.scrollList()
	y0 := 2
	for y := 0; y < t.listH; y++ {
		ri := t.top + y
		if ri >= len(t.rows) {
			break
		}
		lines[y0+y] = t.rowLine(ri, uw)
		t.regs = append(t.regs, region{Y: y0 + y, X0: 0, X1: uw, Kind: regRow, Idx: ri})
	}
	y := y0 + t.listH
	lines[y] = t.sep
	y++
	// The last dh+2 rows (detail, status, buttons) have the "자주 검색됨" panel on the right
	// when the default status hint still fits in the left part.
	pan := t.buildTop(dh)
	lw := uw - pan.pw - 2
	if lw < 1+strWidth(t.listHint()) {
		pan, lw = nil, uw
	}
	det := make([]lineB, dh)
	for k := range det {
		det[k] = newLine(lw, false)
	}
	t.detailLines(det, lw)
	for k := range det {
		lines[y] = t.panelRow(det[k], pan, k, y, uw, lw)
		y++
	}
	st := t.statusLineB(lw)
	lines[y] = t.panelRow(st, pan, dh, y, uw, lw)
	y++
	l := newLine(lw, false)
	l.spaces(1)
	x0 := l.used
	l.add("", "[ 이동 ]", -1)
	t.regs = append(t.regs, region{Y: y, X0: x0, X1: l.used, Kind: regBtnMove})
	l.spaces(1)
	x0 = l.used
	l.add("", "[ 추천 ]", -1)
	t.regs = append(t.regs, region{Y: y, X0: x0, X1: l.used, Kind: regBtnRec})
	if t.filter != "" && !t.searching {
		l.spaces(3)
		l.add(t.pal.Dim, "검색 중: "+cleanText(t.box.String())+" ("+strconv.Itoa(len(t.itemRows))+"건, Esc: 해제)", -1)
	}
	lines[y] = t.panelRow(l, pan, dh+1, y, uw, lw)
}

// scrollList keeps the selected row inside the list window (and shows its section headers when they fit).
func (t *tui) scrollList() {
	n := len(t.rows)
	if t.selPos >= 0 {
		sr := t.itemRows[t.selPos]
		if sr < t.top {
			t.top = sr
			for t.top > 0 && t.rows[t.top-1].sec && sr-(t.top-1) < t.listH {
				t.top--
			}
		}
		if sr >= t.top+t.listH {
			t.top = sr - t.listH + 1
		}
	}
	t.top = clamp(t.top, 0, maxInt(0, n-t.listH))
}

func (t *tui) rowLine(ri int, uw int) string {
	r := &t.rows[ri]
	if r.sec {
		l := newLine(uw, false)
		if r.sub {
			l.spaces(2)
		} else {
			l.spaces(1)
		}
		l.add(t.pal.Sec, r.text, r.textW)
		return l.String()
	}
	v := &t.views[r.view]
	selected := r.pos == t.selPos
	l := newLine(uw, selected)
	l.spaces(v.indent)
	l.add("", "- ", 2)
	if v.isPath {
		l.add(t.pal.Num, v.num, v.numW)
		l.spaces(1)
		l.addLim(t.pal.Path, v.name, v.nameW, t.nameCol-l.used)
	} else {
		l.addLim(t.pal.Plain, v.name, v.nameW, t.nameCol-l.used)
	}
	l.padTo(t.nameCol + 2)
	if v.desc != "" {
		l.addLim(t.pal.Desc, v.desc, v.descW, uw-l.used)
	}
	if selected {
		l.padTo(uw)
	}
	return l.String()
}

func (t *tui) detailLines(out []lineB, w int) {
	v := t.selView()
	if v == nil {
		l := newLine(w, false)
		l.spaces(1)
		if t.filter != "" {
			l.add(t.pal.Sec, "일치하는 항목이 없습니다: "+cleanText(t.box.String()), -1)
		} else if ml := t.a.Conf.MissingLines(); ml != nil {
			for i, m := range ml {
				if i >= len(out) {
					break
				}
				if i > 0 {
					l = newLine(w, false)
					l.spaces(1)
				}
				l.add(t.pal.Sec, cleanText(m), -1)
				out[i] = l
			}
			return
		} else {
			l.add(t.pal.Sec, "항목이 없습니다: "+cleanText(t.a.confPath()), -1)
		}
		out[0] = l
		return
	}
	l := newLine(w, false)
	l.spaces(1)
	if v.isPath {
		l.add(t.pal.Num, v.num, v.numW)
		l.spaces(1)
		l.add(t.pal.Path, v.name, v.nameW)
	} else {
		l.add(t.pal.Plain, v.name, v.nameW)
	}
	out[0] = l
	for k := 1; k < len(out); k++ {
		if k-1 >= len(v.descs) {
			break
		}
		d := v.descs[k-1]
		if k == len(out)-1 && len(v.descs) > len(out)-1 {
			d += " …"
		}
		l := newLine(w, false)
		l.spaces(1)
		l.add(t.pal.Desc, d, -1)
		out[k] = l
	}
}

// listHint is the status line text of the tool list when nothing else is going on.
func (t *tui) listHint() string {
	return "번호+Enter: 이동   Enter/더블클릭: 실행   r: 추천작업   /: 검색(" + t.a.HotKey.Label() + " 한/영)   Tab: 탭"
}

func (t *tui) statusLine(uw int) string {
	l := t.statusLineB(uw)
	return l.String()
}

func (t *tui) statusLineB(max int) lineB {
	l := newLine(max, false)
	l.spaces(1)
	switch {
	case t.searching && t.screen == scrRec:
		l.add(t.pal.Dim, "질문이나 낱말을 입력   ↑/↓: 결과 선택  Enter: 결과 유지  Esc: 해제", -1)
	case t.searching:
		l.add(t.pal.Sec, hanLabel(t.korean), -1)
		l.add("", cleanText(t.box.String())+"▏", -1)
		if t.box.Empty() {
			l.add(t.pal.Dim, emptyHint("낱말을 입력", t.korean, t.a.HotKey), -1)
		} else {
			l.add(t.pal.Dim, "  ("+t.a.HotKey.Label()+": 한/영)", -1)
		}
		l.add(t.pal.Dim, "  "+strconv.Itoa(len(t.itemRows))+"건   Enter: 유지  Esc: 해제", -1)
	case t.num != "":
		l.add(t.pal.Sec, "번호: ", -1)
		l.add(t.pal.Num, t.num+"▏", -1)
		hint := "  Enter: 이동  Backspace: 지우기  Esc: 취소"
		if t.screen == scrRec {
			hint = "  Enter: 명령 출력 후 종료  Backspace: 지우기  Esc: 취소"
		}
		l.add(t.pal.Dim, hint, -1)
	case t.msg != "":
		l.add(t.pal.Sec, cleanText(t.msg), -1)
	case t.qActive():
		l.add(t.pal.Dim, "번호+Enter/Enter/더블클릭: 명령 출력 후 종료   /: 검색 고치기   Esc: 검색 해제", -1)
	case t.screen == scrRec:
		l.add(t.pal.Dim, "번호+Enter/더블클릭: 명령 출력 후 종료  ←/→: 탭  /: 검색  Shift+드래그: 복사", -1)
	default:
		l.add(t.pal.Dim, t.listHint(), -1)
	}
	return l
}

func toolLabel(tl Tool) string {
	if tl.Item < 0 {
		return "(목록에 없음) " + cleanText(tl.Name)
	}
	return cleanText(tl.Name)
}

func (t *tui) recLines(lines []string, uw int) {
	h := t.h
	tools := t.tools()
	if len(tools) == 0 {
		l := newLine(uw, false)
		l.spaces(1)
		if t.a.Rec == nil || !t.a.Rec.Found {
			l.add(t.pal.Sec, "recommend.conf 가 없습니다: "+cleanText(t.a.recPath()), -1)
		} else {
			l.add(t.pal.Sec, "추천 작업이 없습니다: "+cleanText(t.a.recPath()), -1)
		}
		lines[2] = l.String()
		lines[h-1] = t.statusLine(uw)
		return
	}
	lines[2] = t.searchRow(uw)
	if t.tool < 0 || t.tool >= len(tools) {
		t.tool = 0
	}
	// tool tab strip, scrolled so the active tab is visible
	labels := make([]string, len(tools))
	widths := make([]int, len(tools))
	for i := range tools {
		labels[i] = toolLabel(tools[i])
		widths[i] = strWidth(labels[i]) + 4 // "< x >" or "  x  "
	}
	if t.tabStart > t.tool {
		t.tabStart = t.tool
	}
	span := func(a, b int) int {
		s := 1
		for i := a; i <= b; i++ {
			s += widths[i] + 1
		}
		return s
	}
	for t.tabStart < t.tool && span(t.tabStart, t.tool) > uw {
		t.tabStart++
	}
	l := newLine(uw, false)
	if t.tabStart > 0 {
		l.add(t.pal.Dim, "‹", 1)
	} else {
		l.spaces(1)
	}
	for i := t.tabStart; i < len(tools); i++ {
		if l.used >= uw {
			break
		}
		x0 := l.used
		if i == t.tool {
			l.add(sgrTabOn, "< "+labels[i]+" >", widths[i])
		} else {
			l.add("", "  "+labels[i]+"  ", widths[i])
		}
		t.regs = append(t.regs, region{Y: 3, X0: x0, X1: l.used, Kind: regToolTab, Idx: i})
		l.spaces(1)
	}
	lines[3] = l.String()
	lines[4] = t.sep

	dh := 5
	if h < 24 {
		dh = 3
	}
	if h < 16 {
		dh = 2
	}
	t.taskH = h - 5 - (1 + dh + 1)
	for t.taskH < 1 && dh > 0 {
		dh--
		t.taskH++
	}
	if t.taskH < 1 {
		t.taskH = 1
	}
	tasks := tools[t.tool].Tasks
	if t.task >= len(tasks) {
		t.task = maxInt(0, len(tasks)-1)
	}
	if t.task < t.taskTop {
		t.taskTop = t.task
	}
	if t.task >= t.taskTop+t.taskH {
		t.taskTop = t.task - t.taskH + 1
	}
	t.taskTop = clamp(t.taskTop, 0, maxInt(0, len(tasks)-t.taskH))
	y0 := 5
	if t.qActive() {
		t.hitLines(lines, uw, y0)
	} else if len(tasks) == 0 {
		l := newLine(uw, false)
		l.spaces(1)
		l.add(t.pal.Sec, "추천 작업이 없습니다", -1)
		lines[y0] = l.String()
	}
	for y := 0; y < t.taskH && !t.qActive(); y++ {
		k := t.taskTop + y
		if k >= len(tasks) {
			break
		}
		sel := k == t.task
		l := newLine(uw, sel)
		l.spaces(1)
		l.add(t.pal.Num, strconv.Itoa(k+1)+".", -1)
		l.add("", " Q ", 3)
		l.add("", cleanText(tasks[k].Q), -1)
		if sel {
			l.padTo(uw)
		}
		lines[y0+y] = l.String()
		t.regs = append(t.regs, region{Y: y0 + y, X0: 0, X1: uw, Kind: regTask, Idx: k})
	}
	y := y0 + t.taskH
	lines[y] = t.sep
	y++
	if len(tasks) > 0 && (!t.qActive() || len(t.qhits) > 0) {
		tk := tasks[t.task]
		var dl []string
		var st []string
		for _, a := range tk.A {
			dl = append(dl, a)
			st = append(st, "A")
		}
		for _, o := range taskOpts(tools, &tools[t.tool], &tk) {
			dl = append(dl, "옵션 "+o.Flag+": "+o.Desc)
			st = append(st, "O")
		}
		for _, d := range tk.D {
			dl = append(dl, d)
			st = append(st, "D")
		}
		for k := 0; k < dh && k < len(dl); k++ {
			l := newLine(uw, false)
			l.spaces(1)
			txt := cleanText(dl[k])
			if k == dh-1 && len(dl) > dh {
				txt += " …"
			}
			if st[k] == "A" {
				l.add(t.pal.Sec, "A  ", 3)
				l.add(t.pal.Path, txt, -1)
			} else if st[k] == "O" {
				l.add(t.pal.Num, "O  ", 3)
				l.add(t.pal.Desc, txt, -1)
			} else {
				l.add(t.pal.Dim, "D  ", 3)
				l.add(t.pal.Desc, txt, -1)
			}
			lines[y+k] = l.String()
		}
	}
	lines[h-1] = t.statusLine(uw)
}

func (t *tui) helpText() []string {
	return []string{
		"mn 도움말   (아무 키나 누르면 돌아갑니다, ↑/↓: 스크롤)",
		"복사: 마우스 모드에서도 Shift+드래그로 글자를 선택해 복사할 수 있습니다.",
		"      마우스 모드를 끄려면 mn --no-mouse 로 시작합니다 (그냥 드래그로 선택).",
		"",
		"키보드 (모든 동작은 키보드로 할 수 있습니다)",
		"  ↑/↓, j/k          한 줄 위/아래",
		"  PgUp/PgDn         한 쪽 위/아래",
		"  Home/End, g/G     처음/끝",
		"  숫자 + Enter      툴 목록: 그 번호의 경로로 이동 / 추천작업: 그 번호 명령 출력",
		"                    (Backspace: 한 자리 지우기, Esc: 취소)",
		"  Enter             선택한 줄 실행 (경로: 이동, 도구: 추천작업, 추천 작업: 명령 출력 후 종료)",
		"  Tab               툴 목록 ↔ 추천작업",
		"  ←/→               추천작업의 툴 탭 바꾸기",
		"  r                 선택한 툴의 추천작업 열기",
		"  /                 검색 (입력하는 대로 목록이 줄어듦, Enter: 유지, Esc: 해제)",
		"  " + padKey(t.a.HotKey.Label()) + "검색 중 한/영 전환 (두벌식: tjfwjd → 설정, 붙여넣은 한글도 됨)",
		"  / (추천작업)      질문 검색: 예) 1000대 서버 ldap 설정파일 그룹별 비교 (Enter: 결과 유지, Esc: 해제)",
		"  ?                 이 도움말",
		"  q, Esc            한 단계 뒤로 (첫 화면에서는 종료)",
		"  Ctrl+C            바로 종료",
		"",
		"마우스",
		"  탭 클릭: 탭 열기   줄 클릭: 선택   선택된 줄 다시 클릭/더블클릭: 실행",
		"  휠: 3줄 스크롤     [ 이동 ] [ 추천 ] 버튼 클릭",
		"",
		"설정 파일: " + t.a.confPath(),
		"추천 작업: " + t.a.recPath(),
	}
}

func (t *tui) helpLines(lines []string, uw int) {
	txt := t.helpText()
	body := t.h - 2
	t.helpTop = clamp(t.helpTop, 0, maxInt(0, len(txt)-body))
	for y := 0; y < body; y++ {
		k := t.helpTop + y
		if k >= len(txt) {
			break
		}
		l := newLine(uw, false)
		l.spaces(1)
		st := ""
		if k == 0 {
			st = t.pal.Sec
		}
		l.add(st, cleanText(txt[k]), -1)
		lines[2+y] = l.String()
	}
	t.regs = append(t.regs, region{Y: 1, X0: 0, X1: uw + 1, Kind: regHelpBody})
	for y := 2; y < t.h; y++ {
		t.regs = append(t.regs, region{Y: y, X0: 0, X1: uw + 1, Kind: regHelpBody})
	}
}

// ---- loop ----

// termEnv is the terminal seen by the loop. Tests use pipes, a buffer and a fixed size.
type termEnv struct {
	In      io.Reader
	Out     io.Writer
	Size    func() (int, int)
	Resize  <-chan os.Signal
	Signals <-chan os.Signal
	Mark    bool
	Protect func() // deferred in the reader goroutine (restore the terminal on panic)
}

// runLoop draws the first frame, then reads input until an action, a quit, EOF or a signal.
// Each wake-up applies every ready event and draws one frame (plan 9 rule 2).
func runLoop(t *tui, env termEnv) (outcome, os.Signal) {
	chunks := make(chan []byte, 64)
	done := make(chan struct{})
	defer close(done)
	go func() {
		if env.Protect != nil {
			defer env.Protect()
		}
		buf := make([]byte, 4096)
		for {
			n, err := env.In.Read(buf)
			if n > 0 {
				c := make([]byte, n)
				copy(c, buf[:n])
				select {
				case chunks <- c:
				case <-done:
					return
				}
			}
			if err != nil {
				close(chunks)
				return
			}
		}
	}()

	scr := &Screen{Out: env.Out, Mark: env.Mark}
	w, h := env.Size()
	t.resize(w, h)
	draw := func() { _, _ = scr.Draw(t.frame(), t.w, t.h) }
	draw()

	var p inputParser
	var escT *time.Timer
	var escC <-chan time.Time
	stopEsc := func() {
		if escT != nil {
			escT.Stop()
			escT, escC = nil, nil // a stale fire on the old channel is never read
		}
	}
	defer stopEsc()
	var relC <-chan time.Time // release wait (t.relPend)
	for {
		var evs []Event
		eof := false
		select {
		case c, ok := <-chunks:
			if !ok {
				eof = true
				break
			}
			evs = p.Feed(c)
		drain:
			for {
				select {
				case c2, ok2 := <-chunks:
					if !ok2 {
						eof = true
						break drain
					}
					evs = append(evs, p.Feed(c2)...)
				default:
					break drain
				}
			}
			stopEsc()
			if p.PendingLoneEsc() && !eof {
				escT = time.NewTimer(escWait)
				escC = escT.C
			}
			if len(evs) == 0 && p.Pending() && !eof {
				continue // only an incomplete sequence: no frame, no marker
			}
		case <-escC:
			escT, escC = nil, nil
			evs = p.FlushEsc()
		case <-env.Resize:
			w, h := env.Size()
			t.resize(w, h)
			scr.Invalidate()
		case s := <-env.Signals:
			return outcome{}, s
		case <-relC:
			return t.out, nil // no release came: act anyway
		}
		for _, ev := range evs {
			if t.apply(ev) {
				return t.out, nil
			}
		}
		if eof {
			if t.relPend {
				return t.out, nil
			}
			return outcome{kind: outQuit}, nil
		}
		if t.relPend && relC == nil {
			relT := time.NewTimer(relWait)
			defer relT.Stop()
			relC = relT.C
		}
		draw()
	}
}

// ---- real terminal ----

func runTUI(a *App) int {
	in, out := os.Stdin, os.Stdout
	rawRestore, err := makeRaw(in)
	if err != nil {
		fmt.Fprintln(os.Stderr, "오류: 터미널을 raw 모드로 바꾸지 못했습니다:", err)
		return 1
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	winch := make(chan os.Signal, 1)
	notifyResize(winch)
	unsuspend := ignoreSuspend()
	var once sync.Once
	restore := func() { // every exit path, exactly once
		once.Do(func() {
			_, _ = io.WriteString(out, leaveSeq)
			if !a.NoMouse {
				// mouse reports already on the way (a release, a late click) must not reach the shell
				// as typed text (^[[<0;30;4m): let them arrive, then drop unread input before cooked mode.
				time.Sleep(flushWait)
				flushInput(in)
			}
			rawRestore()
			signal.Stop(winch)
			unsuspend()
		})
	}
	defer func() { // normal return and panic of the main goroutine
		r := recover()
		restore()
		signal.Stop(sig)
		if r != nil {
			panic(r)
		}
	}()
	enter := enterAlt
	if !a.NoMouse {
		enter += mouseOn
	}
	_, _ = io.WriteString(out, enter+hideCur)

	t := newTUI(a, 80, 24)
	env := termEnv{
		In:      in,
		Out:     out,
		Size:    func() (int, int) { return ttySize(out) },
		Resize:  winch,
		Signals: sig,
		Mark:    os.Getenv(markerEnv) == "1",
		Protect: func() { // panic in the reader goroutine: restore first, then panic again
			if r := recover(); r != nil {
				restore()
				panic(r)
			}
		},
	}
	res, s := runLoop(t, env)
	restore() // restore the terminal FIRST, then act
	if s != nil {
		if n, ok := s.(syscall.Signal); ok {
			return 128 + int(n)
		}
		return 1
	}
	return finishAction(a, res, os.Stderr)
}

// finishAction runs the row action after the terminal is restored.
func finishAction(a *App, res outcome, errw io.Writer) int {
	pal := paletteFor(a.Out)
	switch res.kind {
	case outMove:
		p := res.path
		if err := WriteCd(a.CdFile, p); err != nil {
			if errors.Is(err, ErrUnsafePath) {
				fmt.Fprintf(errw, "오류: 경로에 사용할 수 없는 문자(\" ` $ \\ 줄바꿈)가 있어 이동하지 않습니다. 직접 cd 하세요:\n%s\n", p)
			} else {
				fmt.Fprintf(errw, "오류: %s 파일에 기록할 수 없습니다. 직접 cd 하세요:\n%s\n", a.CdFile, p)
			}
			return 1
		}
		RecordMove(a.StatsPath, res.key)
		msg := MoveMessage(p)
		fmt.Fprintf(a.Out, "%s%s%s%s\n", strings.TrimSuffix(msg, p), pal.Path, p, pal.R)
		directShell(a, errw, p)
		return 0
	case outTask:
		tl := a.Rec.Tools[res.tool]
		tk := tl.Tasks[res.task]
		fmt.Fprintf(a.Out, "%s# [%s] %s%s\n", pal.Sec, tl.Name, tk.Q, pal.R)
		for _, d := range tk.D {
			fmt.Fprintf(a.Out, "%s# %s%s\n", pal.Desc, d, pal.R)
		}
		if len(tk.A) == 0 {
			fmt.Fprintln(a.Out, "# (명령 없음)")
		}
		for _, l := range tk.A { // raw, for copy
			fmt.Fprintln(a.Out, l)
		}
		return 0
	}
	return 0
}
