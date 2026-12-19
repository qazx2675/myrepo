// app_out.go - the output pane with the selection and the candidates. Both run tabs use it.
package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

type outPane struct {
	cap    *Capture // nil = nothing was run
	label  string
	doc    Doc
	errDoc Doc
	errTop int
	errBig bool

	top, left int
	cur       Pos // keyboard cursor
	anchor    Pos
	active    bool // a selection is in progress
	lines     bool // the selection in progress takes full lines
	adding    bool // the next selection is added (A)
	live      Selection
	sel       Selection

	cands   []Candidate
	candSel int
	candTop int
	prevTop int
	cancel  context.CancelFunc // of the search for candidates
	busy    bool

	x, y, w, h int // text area on the screen
}

func (o *outPane) set(c Capture, label string) {
	o.clearSel()
	o.cap, o.label, o.doc = &c, label, newDoc(c)
	o.errDoc = Doc{Lines: splitLines([]byte(c.Stderr))}
	o.errTop, o.errBig, o.top, o.left, o.cur = 0, false, 0, 0, Pos{}
}

// dropCands stops the search and forgets the candidates.
func (o *outPane) dropCands() {
	if o.cancel != nil {
		o.cancel()
		o.cancel = nil
	}
	o.busy, o.cands, o.candSel, o.candTop, o.prevTop = false, nil, 0, 0, 0
}

func (o *outPane) clearSel() {
	o.dropCands()
	o.active, o.lines, o.adding = false, false, false
	o.live, o.sel = Selection{}, Selection{}
}

func (o *outPane) cand() *Candidate {
	if o.candSel < len(o.cands) {
		return &o.cands[o.candSel]
	}
	return nil
}

// candsShown reports if the Loop tab shows the candidates in place of the fields.
func (a *app) candsShown() bool { return a.out.busy || len(a.out.cands) > 0 }

// update makes the live selection from the anchor to the cursor.
func (o *outPane) update() {
	shape := dragShape(o.anchor, o.cur)
	if o.lines {
		shape = ShapeLines
	}
	o.live = buildSelection(o.doc, shape, o.anchor, o.cur)
}

// begin starts a selection. Without A, the old selection goes away.
func (o *outPane) begin(p Pos, lines bool) {
	if o.adding {
		o.dropCands()
	} else {
		o.clearSel()
	}
	o.anchor, o.cur, o.active, o.lines = p, p, true, lines
	o.update()
}

// show scrolls so that the cursor is visible.
func (o *outPane) show() {
	o.cur.Line = clamp(o.cur.Line, 0, len(o.doc.Lines)-1)
	o.top = clamp(o.top, o.cur.Line-o.h+1, o.cur.Line)
	o.left = clamp(o.left, o.cur.Col-(o.w-o.gutter())+2, o.cur.Col)
	o.left = clamp(o.left, 0, o.left)
}

// gutter is the width of the line number and the bar.
func (o *outPane) gutter() int {
	return clamp(len(strconv.Itoa(len(o.doc.Lines))), 3, 9) + 3
}

func (a *app) finishSel() {
	o := &a.out
	o.update()
	if o.adding {
		o.sel = addSelection(o.sel, o.live)
	} else {
		o.sel = o.live
	}
	o.active, o.lines, o.adding, o.live = false, false, false, Selection{}
	a.suggest()
}

// suggest looks for candidates in the background.
func (a *app) suggest() {
	o := &a.out
	o.dropCands()
	if selectionBlank(*o.cap, o.sel) {
		o.clearSel()
		a.fail("선택한 곳에 글자가 없습니다. 글자가 있는 곳을 드래그하십시오")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	o.cancel, o.busy = cancel, true
	a.say("후보를 찾는 중입니다...")
	c, s := *o.cap, o.sel
	go func() {
		defer a.t.Guard()
		found := Suggest(ctx, c, s)
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			o.busy, o.cands = false, found
			if len(found) == 0 {
				a.fail("맞는 명령을 찾지 못했습니다. 다른 범위를 드래그하십시오")
				return
			}
			if a.focus.kind == fOut {
				a.focus = focus{fCands, 0}
			}
			a.say("위아래로 고르고 Enter 로 선택하십시오. 선택한 명령은 종료할 때 출력됩니다")
		})
	}()
}

// posAt changes a screen cell into a text position. gutter = the cell is on a line number.
func (o *outPane) posAt(x, y int) (p Pos, gutter bool) {
	col := x - o.x - o.gutter()
	return Pos{clamp(o.top+y-o.y, 0, len(o.doc.Lines)-1), clamp(col+o.left, 0, 1<<30)}, col < 0
}

func (a *app) pressOut(m MouseEvt) {
	o := &a.out
	a.focus = focus{fOut, 0}
	if a.run != nil || o.top+m.Y-o.y >= len(o.doc.Lines) {
		return
	}
	p, gutter := o.posAt(m.X, m.Y)
	o.begin(p, gutter)
	moved := gutter
	a.drag = func(m MouseEvt) {
		if m.Kind == mouseDrag { // a drag over the edge scrolls
			right := o.left + o.w - o.gutter()
			switch {
			case m.Y < o.y && o.top > 0:
				o.top--
			case m.Y >= o.y+o.h && o.top+o.h < len(o.doc.Lines):
				o.top++
			case o.lines:
			case m.X >= o.x+o.w && o.doc.Width(o.cur.Line) > right:
				o.left += 4
			case m.X < o.x+o.gutter() && o.left > 0:
				o.left = clamp(o.left-4, 0, o.left)
			}
		}
		q, _ := o.posAt(clamp(m.X, o.x, o.x+o.w-1), clamp(m.Y, o.y, o.y+o.h-1))
		moved = moved || q != o.cur
		o.cur = q
		o.update()
		if m.Kind != mouseRelease {
			return
		}
		if moved {
			a.finishSel()
			return
		}
		o.active, o.live = false, Selection{} // a click only moves the cursor
	}
}

func (a *app) outKey(ev Event) {
	o := &a.out
	if a.commonKey(ev) || len(o.doc.Lines) == 0 {
		return
	}
	switch ev.Kind {
	case evUp:
		o.cur.Line--
	case evDown:
		o.cur.Line++
	case evPgUp, evPgDn:
		d := 1
		if ev.Kind == evPgUp {
			d = -1
		}
		if o.errBig {
			o.errTop += d * 5
			return
		}
		o.cur.Line += d * o.h
	case evHome:
		o.cur.Col = 0
	case evEnd:
		o.cur.Col = clamp(o.doc.Width(o.cur.Line)-1, 0, 1<<30)
	case evLeft:
		if start, _, ok := o.doc.CellAt(o.cur.Line, o.cur.Col); ok {
			o.cur.Col = start
		}
		o.cur.Col = clamp(o.cur.Col-1, 0, o.cur.Col)
		if start, _, ok := o.doc.CellAt(o.cur.Line, o.cur.Col); ok {
			o.cur.Col = start
		}
	case evRight:
		if start, w, ok := o.doc.CellAt(o.cur.Line, o.cur.Col); ok {
			o.cur.Col = start + w
		}
	case evEnter:
		if o.active {
			a.finishSel()
		}
		return
	case evEsc:
		a.dropSel()
		return
	case evRune:
		if ev.R != ' ' {
			return
		}
		if o.active {
			a.finishSel()
			return
		}
		o.begin(o.cur, false)
		a.say("방향키로 넓히고 Space 나 Enter 로 끝냅니다. 여러 줄로 넓히면 열 블록이 됩니다")
	default:
		return
	}
	o.show()
	if o.active {
		o.update()
	}
}

func (a *app) dropSel() {
	a.out.clearSel()
	a.focus, a.picked = focus{fOut, 0}, ""
	a.say("선택을 지웠습니다")
}

// commonKey handles the letter keys of the output and the candidates.
func (a *app) commonKey(ev Event) bool {
	o := &a.out
	switch letter(ev) {
	case 'q':
		a.tryQuit()
	case 's':
		a.saveCurrent()
	case 'p':
		a.printCurrent()
	case 'o':
		o.errBig = !o.errBig
	case 'v':
		a.fullLines()
	case 'a':
		if len(o.doc.Lines) > 0 {
			o.adding, a.focus = true, focus{fOut, 0}
			a.say("다음 영역을 드래그하십시오. 키보드는 방향키로 옮기고 Space 로 시작합니다")
		}
	default:
		return false
	}
	return true
}

// fullLines is the V key: the selection takes full lines, or a new selection of full lines starts.
func (a *app) fullLines() {
	o := &a.out
	if len(o.doc.Lines) == 0 || a.run != nil {
		return
	}
	a.focus = focus{fOut, 0}
	switch {
	case o.active:
		o.lines = true
		o.update()
	case len(o.sel.Areas) > 0 && !o.adding:
		var full Selection
		for _, ar := range o.sel.Areas { // line by line: the areas can have gaps
			full = addSelection(full, buildSelection(o.doc, ShapeLines, Pos{ar.Line, 0}, Pos{ar.Line, 0}))
		}
		if first, last := o.sel.Areas[0].Line, o.sel.Areas[len(o.sel.Areas)-1].Line; last-first+1 == len(o.sel.Areas) {
			full = buildSelection(o.doc, ShapeLines, Pos{first, 0}, Pos{last, 0})
		}
		o.sel = full
		a.suggest()
	default:
		o.begin(o.cur, true)
		a.say("위아래로 줄을 넓히고 Space 또는 Enter 로 끝냅니다")
	}
}

func (a *app) candKey(ev Event) {
	o := &a.out
	c := o.cand()
	if c == nil {
		a.focus = focus{fOut, 0}
		return
	}
	if a.commonKey(ev) {
		return
	}
	switch ev.Kind {
	case evUp:
		o.candSel, o.prevTop = clamp(o.candSel-1, 0, o.candSel), 0
	case evDown:
		o.candSel, o.prevTop = clamp(o.candSel+1, 0, len(o.cands)-1), 0
	case evPgUp:
		o.prevTop -= 4
	case evPgDn:
		o.prevTop += 4
	case evEnter:
		a.picked = withFilter(*o.cap, c.Filter)
		KeepHostFile()
		a.say("선택했습니다. Q 로 종료하면 출력합니다: " + a.picked)
	case evEsc:
		a.dropSel()
	}
	switch letter(ev) {
	case 'l':
		a.loopMenu(*c)
	case 'g':
		a.manyServers(*c)
	}
}

// current returns the command that P prints and the entry that S saves, "" if there is none.
func (a *app) current() (string, Entry) {
	o := &a.out
	if c := o.cand(); c != nil {
		local := *o.cap
		local.Target = ""
		return withFilter(*o.cap, c.Filter), Entry{Target: o.cap.Target, Command: withFilter(local, c.Filter)}
	}
	if a.tab == tabLoop {
		return a.loop.current()
	}
	c := Capture{Target: strings.TrimSpace(a.target.String()), Command: strings.TrimSpace(a.command.String())}
	if c.Command == "" {
		return "", Entry{}
	}
	return withFilter(c, ""), Entry{Target: c.Target, Command: c.Command}
}

func (a *app) printCurrent() {
	text, _ := a.current()
	if text == "" {
		a.fail("출력할 명령이 없습니다")
		return
	}
	a.printAndQuit(text)
}

// ---- drawing ----

func (a *app) outTitle() string {
	o := &a.out
	if a.run != nil {
		return "결과: 실행 중 " + a.elapsed()
	}
	if o.cap == nil {
		return "결과"
	}
	s := fmt.Sprintf("결과 %d줄", len(o.doc.Lines))
	if o.cap.ExitCode != 0 {
		s += fmt.Sprintf(", 종료 코드 %d", o.cap.ExitCode)
	}
	return s + ": " + strings.SplitN(o.label, "\n", 2)[0]
}

func (a *app) candTitle() string {
	if n := len(a.out.cands); n > 0 {
		return fmt.Sprintf("후보 %d개", n)
	}
	return "후보"
}

// drawOut draws the output in exactly h rows of w cells. Standard error has its own part below.
func (a *app) drawOut(x, y, w, h int) []string {
	o := &a.out
	errH := len(o.errDoc.Lines)
	if errH > 0 {
		max := 2
		if o.errBig {
			max = h - 3
		} else if h > 12 {
			max = 4
		}
		errH = clamp(errH, 1, max)
		h -= errH + 1
	}
	o.x, o.y, o.w, o.h = x, y, w, h
	o.top = clamp(o.top, 0, len(o.doc.Lines)-h)
	a.onClick(x, y, w, h, a.pressOut)
	a.onWheel(x, y, w, h, func(n int) { o.top += n })

	var rows []string
	g := o.gutter()
	for n := o.top; len(rows) < h; n++ {
		if n >= len(o.doc.Lines) {
			text := ""
			if n == 0 && o.cap == nil {
				text = " 명령의 결과가 여기에 나옵니다"
			} else if n == 0 {
				text = " (출력 없음)"
			}
			rows = append(rows, fit(sgrDim, text, w))
			continue
		}
		var marks []Area
		for _, areas := range [][]Area{o.sel.Areas, o.live.Areas} {
			for _, m := range areas {
				if m.Line == n {
					marks = append(marks, m)
				}
			}
		}
		num := sgrDim
		if a.focus.kind == fOut && n == o.cur.Line {
			num = sgrReverse
			if from, to := o.doc.ByteRange(n, o.cur.Col, o.cur.Col+1); to > from {
				marks = append(marks, Area{Line: n, Start: from, End: to})
			}
		}
		rows = append(rows, num+fmt.Sprintf("%*d", g-3, n+1)+sgrReset+" | "+o.doc.Render(n, o.left, w-g, marks, "", sgrReverse))
	}
	if errH > 0 {
		o.errTop = clamp(o.errTop, 0, len(o.errDoc.Lines)-errH)
		a.onWheel(x, y+h, w, errH+1, func(n int) { o.errTop += n })
		rows = append(rows, rule(fmt.Sprintf("오류 출력 %d-%d/%d줄", o.errTop+1, o.errTop+errH, len(o.errDoc.Lines)), w))
		for i := 0; i < errH; i++ {
			rows = append(rows, " "+o.errDoc.Render(o.errTop+i, 0, w-1, nil, sgrBad, ""))
		}
	}
	return rows
}

var candHelp = []string{
	" 드래그: 한 줄 안이면 줄의 일부, 여러 줄에 걸치면 열 블록을 선택합니다",
	" 줄 번호를 드래그하거나 V 를 누르면 줄 전체를 선택합니다",
	" A 를 누르고 다시 드래그하면 떨어진 영역을 추가합니다",
	" 키보드: Esc 로 입력칸을 나와 방향키로 옮기고 Space 로 시작과 끝을 정합니다",
}

// drawCands draws the list of candidates, the output of the selected one, and its full command.
func (a *app) drawCands(x, y, w, h int) []string {
	o := &a.out
	if len(o.cands) == 0 {
		help := candHelp
		if o.busy {
			help = []string{" 후보를 찾는 중입니다..."}
		}
		var rows []string
		for _, s := range help {
			rows = append(rows, fit(sgrDim, s, w))
		}
		top := 0
		return window(rows, &top, w, h)
	}
	const cmdH = 2
	list := h - cmdH
	o.candTop = clamp(o.candTop, o.candSel-list+1, o.candSel)
	lw := w * 3 / 5
	rw := w - lw - 3
	c := o.cand()
	var prev []string
	for _, l := range splitLines([]byte(c.Output)) {
		prev = append(prev, Doc{Lines: []string{l}}.Render(0, 0, rw, nil, "", ""))
	}
	if n := len(prev); n > list { // the last row tells how much is hidden
		o.prevTop = clamp(o.prevTop, 0, n-list+1)
		end := o.prevTop + list - 1
		prev = append(prev[o.prevTop:end:end], fit(sgrDim, fmt.Sprintf("... %d-%d/%d줄", o.prevTop+1, end, n), rw))
	}
	a.onWheel(x, y, w, h, func(n int) { o.prevTop += n })
	var rows []string
	for i := 0; i < list; i++ {
		left := fit("", "", lw)
		if k := o.candTop + i; k < len(o.cands) {
			cd := o.cands[k]
			style, mark := "", "  "
			if k == o.candSel {
				style, mark = sgrBold, " >"
				if a.focus.kind == fCands {
					style = sgrReverse
				}
			}
			left = fit(style, fmt.Sprintf("%s%d %s %s", mark, k+1, padR(cd.Label, 18), cd.Filter), lw)
			a.onClick(x, y+i, lw, 1, func(MouseEvt) { o.candSel, o.prevTop, a.focus = k, 0, focus{fCands, 0} })
		}
		right := fit("", "", rw)
		if i < len(prev) {
			right = prev[i]
		}
		rows = append(rows, left+" | "+right)
	}
	full := wrapW("명령: "+strings.ReplaceAll(withFilter(*o.cap, c.Filter), "\n", " "), w-2)
	for i := 0; i < cmdH; i++ {
		s := ""
		if i < len(full) {
			s = full[i]
		}
		if i == cmdH-1 && len(full) > cmdH {
			s = truncW(s+"……", w-2)
		}
		rows = append(rows, fit(sgrBold, " "+s, w))
	}
	return rows
}
