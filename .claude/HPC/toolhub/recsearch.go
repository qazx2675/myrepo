// recsearch.go - question search box of the recommendation screen (TUI side).
// The engine is in search.go. The tool list search (t.box) is in tui.go.
package main

import "strconv"

// maxHits is the most results that the recommendation screen shows.
const maxHits = 30

// qActive reports whether the recommendation screen shows search results.
func (t *tui) qActive() bool { return t.screen == scrRec && !t.qbox.Empty() }

// openQuery gives focus to qbox. It builds the index now (about 10 ms for 1000
// tasks), so that the typed keys do not wait for it.
func (t *tui) openQuery() {
	t.searching = true
	if t.qix == nil {
		t.qix = buildQIndex(t.a.Rec)
	}
}

// runQuery searches for the text of qbox and selects the first result.
func (t *tui) runQuery() {
	if t.qbox.Empty() {
		t.qhits = nil
		return
	}
	if t.qix == nil {
		t.qix = buildQIndex(t.a.Rec)
	}
	t.qhits = t.qix.Search(t.qbox.String(), maxHits)
	t.qsel, t.qTop = 0, 0
	t.followHit()
}

// followHit makes the tool tab and the task of the selected result active.
func (t *tui) followHit() {
	if t.qsel >= 0 && t.qsel < len(t.qhits) {
		h := t.qhits[t.qsel]
		t.tool, t.task = h.Tool, h.Task
	}
}

func (t *tui) setHit(k int) {
	if len(t.qhits) == 0 {
		return
	}
	t.qsel = clamp(k, 0, len(t.qhits)-1)
	t.followHit()
}

// clearQuery empties the search box of the recommendation screen and leaves it.
func (t *tui) clearQuery() {
	t.qbox.Clear()
	t.qhits = nil
	t.qsel, t.qTop = 0, 0
	if t.screen == scrRec {
		t.searching = false
	}
}

// recSearchKey handles a key while the search box of the recommendation screen has
// focus. It returns true when the key was used.
func (t *tui) recSearchKey(ev Event) bool {
	if t.qbox.Key(ev, t.a.HotKey, &t.korean) {
		t.runQuery()
		return true
	}
	switch ev.Kind {
	case evEnter: // keep the results, arrows and Enter then work on them
		t.qbox.Commit()
		t.searching = false
		return true
	case evEsc:
		t.clearQuery()
		return true
	}
	t.qbox.Commit()
	return false
}

// hitAction prints the command of result k (Enter, number+Enter, double click).
func (t *tui) hitAction(k int) bool {
	if k < 0 || k >= len(t.qhits) {
		t.msg = "일치하는 작업이 없습니다"
		return false
	}
	t.setHit(k)
	return t.taskAction(t.task)
}

// searchRow is line 2 of the recommendation screen.
func (t *tui) searchRow(uw int) string {
	l := newLine(uw, false)
	l.spaces(1)
	n := "  " + strconv.Itoa(len(t.qhits)) + "건"
	switch {
	case t.searching:
		l.add(t.pal.Sec, hanLabel(t.korean), -1)
		l.add("", cleanText(t.qbox.String())+"▏", -1)
		if t.qbox.Empty() {
			l.add(t.pal.Dim, emptyHint("질문이나 낱말을 입력", t.korean, t.a.HotKey), -1)
		} else {
			l.add(t.pal.Dim, "  ("+t.a.HotKey.Label()+": 한/영)", -1)
		}
		l.add(t.pal.Dim, n, -1)
	case !t.qbox.Empty():
		l.add(t.pal.Sec, "검색: ", -1)
		l.add("", cleanText(t.qbox.String()), -1)
		l.add(t.pal.Dim, n+"   /: 고치기  Esc: 해제", -1)
	default:
		l.add(t.pal.Dim, "검색할 작업 입력", -1)
		l.add(t.pal.Dim, "   (/ 또는 클릭, "+t.a.HotKey.Label()+": 한/영)", -1)
	}
	t.regs = append(t.regs, region{Y: 2, X0: 0, X1: uw, Kind: regRecSearch})
	return l.String()
}

// hitLines draws the search results in the task list area (rows y0 .. y0+taskH-1).
func (t *tui) hitLines(lines []string, uw, y0 int) {
	tools := t.tools()
	if len(t.qhits) == 0 {
		l := newLine(uw, false)
		l.spaces(1)
		l.add(t.pal.Sec, "일치하는 작업이 없습니다: "+cleanText(t.qbox.String()), -1)
		lines[y0] = l.String()
		return
	}
	if t.qsel < t.qTop {
		t.qTop = t.qsel
	}
	if t.qsel >= t.qTop+t.taskH {
		t.qTop = t.qsel - t.taskH + 1
	}
	t.qTop = clamp(t.qTop, 0, maxInt(0, len(t.qhits)-t.taskH))
	for y := 0; y < t.taskH; y++ {
		k := t.qTop + y
		if k >= len(t.qhits) {
			break
		}
		h := t.qhits[k]
		sel := k == t.qsel
		l := newLine(uw, sel)
		l.spaces(1)
		l.add(t.pal.Num, strconv.Itoa(k+1)+".", -1)
		l.add(t.pal.Path, " ["+cleanText(tools[h.Tool].Name)+"]", -1)
		l.add("", " "+cleanText(tools[h.Tool].Tasks[h.Task].Q), -1)
		if sel {
			l.padTo(uw)
		}
		lines[y0+y] = l.String()
		t.regs = append(t.regs, region{Y: y0 + y, X0: 0, X1: uw, Kind: regTask, Idx: k})
	}
}

// upOpensSearch reports whether Up on the recommendation screen has nothing above it:
// the first task or the first result, with the search box not open. Up then opens the box.
func (t *tui) upOpensSearch() bool {
	if t.screen != scrRec || t.searching || len(t.tools()) == 0 {
		return false
	}
	if t.qActive() {
		return t.qsel <= 0
	}
	return t.task <= 0
}
