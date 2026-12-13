// toppanel.go - the "자주 검색됨" panel at the bottom right of the tool list: the most
// moved-to path items with their share of all moves (Stats.Top).
package main

import (
	"path/filepath"
	"strconv"
)

// topNameMax is the widest name column of the panel.
const topNameMax = 14

type panelSeg struct{ style, text string }

// topPanel is the panel text: row 0 is the title, rows 1.. are ranks.
// idx[k] is the Conf item index of row k, -1 for rows that are not ranks.
type topPanel struct {
	rows [][]panelSeg
	idx  []int
	pw   int // widest row, in columns
}

func segsWidth(segs []panelSeg) int {
	w := 0
	for _, s := range segs {
		w += strWidth(s.text)
	}
	return w
}

func spacesStr(n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = ' '
	}
	return string(b)
}

// roundDiv returns round(a/b) for a, b >= 0, b > 0.
func roundDiv(a, b int) int { return (2*a + b) / (2 * b) }

// buildTop makes the panel for dh+1 ranks. A nil Stats counts as no records.
func (t *tui) buildTop(dh int) *topPanel {
	top, total := t.a.Stats.Top(t.a.Conf, dh+1)
	p := &topPanel{}
	title := []panelSeg{{t.pal.Sec, "자주 검색됨"}, {t.pal.Dim, "  (총 " + strconv.Itoa(total) + "건)"}}
	p.rows = append(p.rows, title)
	p.idx = append(p.idx, -1)
	if len(top) == 0 {
		p.rows = append(p.rows, []panelSeg{{t.pal.Dim, "아직 기록 없음"}})
		p.idx = append(p.idx, -1)
	} else {
		names := make([]string, len(top))
		counts := make([]string, len(top))
		pcts := make([]string, len(top))
		nameW, countW, pctW := 0, 0, 0
		for i, r := range top {
			names[i] = cleanText(filepath.Base(t.a.Conf.Items[r.Idx].Name))
			nameW = maxInt(nameW, strWidth(names[i]))
			counts[i] = strconv.Itoa(r.Count) + "건"
			countW = maxInt(countW, strWidth(counts[i]))
			pcts[i] = strconv.Itoa(roundDiv(100*r.Count, total)) + "%"
			pctW = maxInt(pctW, strWidth(pcts[i]))
		}
		nameW = minInt(nameW, topNameMax)
		for i, r := range top {
			nm := truncW(names[i], nameW)
			full := roundDiv(10*r.Count, total)
			bar := ""
			for k := 0; k < 10; k++ {
				if k < full {
					bar += "█"
				} else {
					bar += "░"
				}
			}
			p.rows = append(p.rows, []panelSeg{
				{t.pal.Num, strconv.Itoa(i+1) + "."},
				{"", " "},
				{t.pal.Path, nm + spacesStr(nameW-strWidth(nm))},
				{"", " " + spacesStr(countW-strWidth(counts[i])) + counts[i] + " "},
				{t.pal.Sec, bar},
				{"", " " + spacesStr(pctW-strWidth(pcts[i]))},
				{t.pal.Dim, pcts[i]},
			})
			p.idx = append(p.idx, r.Idx)
		}
	}
	for _, r := range p.rows {
		p.pw = maxInt(p.pw, segsWidth(r))
	}
	return p
}

// panelRow finishes one bottom row: the left part l (built for width lw) is padded to the
// panel column and the row k of the panel follows. A rank row is clickable.
func (t *tui) panelRow(l lineB, p *topPanel, k, y, uw, lw int) string {
	if p == nil || k >= len(p.rows) {
		return l.String()
	}
	l.max = uw
	l.padTo(lw + 2)
	x0 := l.used
	for _, s := range p.rows[k] {
		l.add(s.style, s.text, -1)
	}
	if p.idx[k] >= 0 {
		t.regs = append(t.regs, region{Y: y, X0: x0, X1: x0 + segsWidth(p.rows[k]), Kind: regTop, Idx: p.idx[k]})
	}
	return l.String()
}

// selectItem selects Conf item idx in the tool list. A filter that hides it is cleared first.
func (t *tui) selectItem(idx int) {
	for pass := 0; pass < 2; pass++ {
		for p, ri := range t.itemRows {
			if t.views[t.rows[ri].view].idx == idx {
				t.selPos = p
				return
			}
		}
		if t.filter == "" {
			return
		}
		t.searching = false
		t.box.Clear()
		t.applyFilter("")
	}
}
