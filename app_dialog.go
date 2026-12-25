// app_dialog.go - one dialog type for the preview, questions, menus and the save form.
package main

import (
	"fmt"
	"strings"
)

type dlgField struct {
	label string
	tf    *TextField
	hint  string // shows while the field is empty
}

// dialog covers the body of the screen.
type dialog struct {
	title   string
	body    []string
	top     int
	fields  []dlgField
	focus   int
	items   []string // menu
	sel     int
	note    string        // problem with the input
	okLabel string        // "" = the dialog only shows text
	ok      func() string // returns "" to close the dialog, else a problem
}

func (d *dialog) hints() []keyHint {
	if d.okLabel == "" {
		return []keyHint{kk("Esc:닫기", evEsc)}
	}
	h := []keyHint{kk("Enter:"+d.okLabel, evEnter), kk("Esc:취소", evEsc)}
	if len(d.items) > 0 {
		h = append(h, kk("위/아래:고르기", evDown))
	}
	if len(d.fields) > 0 {
		h = append(h, fk("F2:한/영", 2))
	}
	if len(d.fields) > 1 {
		h = append(h, kk("Tab:다음 칸", evTab))
	}
	return append(h, kk("PgUp/PgDn:스크롤", evPgDn))
}

func (a *app) dlgOK() {
	d := a.dlg
	a.dlg = nil
	if d.ok == nil {
		return
	}
	if d.note = d.ok(); d.note != "" {
		a.dlg = d
	}
}

func (a *app) dlgKey(ev Event) {
	d := a.dlg
	n := len(d.fields)
	if n > 0 && a.typeKey(d.fields[d.focus].tf, ev) {
		d.note = ""
		return
	}
	move := 0
	switch ev.Kind {
	case evEsc:
		a.dlg = nil
		if d.okLabel != "" {
			a.say("취소했습니다")
		}
	case evEnter:
		if d.focus+1 < n {
			d.focus++
		} else {
			a.dlgOK()
		}
	case evPgUp:
		d.top -= 8
	case evPgDn:
		d.top += 8
	case evUp, evBackTab:
		move = -1
	case evDown, evTab:
		move = 1
	}
	switch {
	case move == 0:
	case len(d.items) > 0:
		d.sel = clamp(d.sel+move, 0, len(d.items)-1)
	case n > 1:
		d.focus = (d.focus + move + n) % n
	default:
		d.top += move
	}
}

func (a *app) drawDialog(y, h int) []string {
	d, w := a.dlg, a.w-2
	var body []string
	for _, l := range d.body {
		for _, s := range wrapW(l, w-2) {
			body = append(body, fit("", " "+s, w))
		}
	}
	bh := h - 3 - len(d.items) - len(d.fields)
	if len(d.items) > 0 && len(body) < bh { // a menu comes directly after its text
		bh = len(body)
	}
	lowY := y + 1 + bh
	var low []string
	for i, it := range d.items {
		i, style, mark := i, "", "   "
		if i == d.sel {
			style, mark = sgrReverse, " > "
		}
		low = append(low, fit(style, mark+it, w))
		a.onClick(1, lowY+i, w, 1, func(MouseEvt) { d.sel = i; a.dlgOK() })
	}
	for i, f := range d.fields {
		i := i
		const lw = 12
		low = append(low, fit("", " "+f.label, lw)+fieldView(f.tf, w-lw-1, i == d.focus, f.hint)+" ")
		a.onClick(1, lowY+len(d.items)+i, w, 1, func(MouseEvt) { d.focus = i })
	}
	low = append(low, fit(sgrWarn, " "+d.note, w))
	view := window(body, &d.top, w, bh)
	title := d.title
	if len(body) > bh {
		title = fmt.Sprintf("(%d-%d/%d줄) ", d.top+1, d.top+bh, len(body)) + title
	}
	a.onWheel(0, y, a.w, h, func(n int) { d.top += n })
	out := []string{"+" + rule(title, w) + "+"}
	for _, r := range append(view, low...) {
		out = append(out, "|"+r+"|")
	}
	for len(out) < h-1 {
		out = append(out, "|"+strings.Repeat(" ", w)+"|")
	}
	return append(out, "+"+rule("", w)+"+")
}
