// app_loop.go - the Loop tab: template list, fields, condition, generated text and direct edit.
package main

import (
	"fmt"
	"strings"
)

// item is one row of the fields area.
type item struct {
	key, label, help string
	tf               *TextField // nil for the condition selector
}

type loopTab struct {
	tpls   []TemplateDef
	conds  []CondDef
	tpl    int
	cond   string                  // CondDef.ID, "" = none
	fields map[string][]*TextField // template or condition -> one field for each FieldDef
	remote TextField

	res LoopResult
	err error

	edited  bool // the operator changed the text, so the fields have no effect
	ed      Editor
	textTop int
	itemTop int
}

func (l *loopTab) init() {
	l.tpls, l.conds = Templates(), Conds()
	l.fields = map[string][]*TextField{}
	for _, t := range l.tpls {
		l.fields["t."+t.ID] = newFields(t.Fields, nil)
	}
	for _, c := range l.conds {
		l.fields["c."+c.ID] = newFields(c.Fields, nil)
	}
	l.build()
}

func newFields(defs []FieldDef, vals map[string]string) []*TextField {
	var out []*TextField
	for _, d := range defs {
		v, ok := vals[d.Key]
		if !ok {
			v = d.Default
		}
		t := &TextField{}
		t.SetText(v)
		out = append(out, t)
	}
	return out
}

func (l *loopTab) def() TemplateDef { return l.tpls[l.tpl] }

func (l *loopTab) condDef() (CondDef, bool) {
	for _, c := range l.conds {
		if c.ID == l.cond {
			return c, true
		}
	}
	return CondDef{}, false
}

func (l *loopTab) items() []item {
	var out []item
	add := func(key string, defs []FieldDef) {
		for i, d := range defs {
			out = append(out, item{d.Key, d.Label, d.Help, l.fields[key][i]})
		}
	}
	d := l.def()
	add("t."+d.ID, d.Fields)
	if d.ID != tplGossh {
		out = append(out, item{"remote", "실행 위치", "반복문을 실행할 서버. 비우면 지금 서버에서 실행합니다", &l.remote})
	}
	if len(d.Conds) > 0 {
		help := "조건이 맞을 때만 실행합니다. 왼쪽/오른쪽 키나 클릭으로 바꿉니다"
		c, ok := l.condDef()
		if ok {
			help = c.Help
		}
		out = append(out, item{"", "조건", help, nil})
		if ok {
			add("c."+c.ID, c.Fields)
		}
	}
	return out
}

func (l *loopTab) spec() LoopSpec {
	vals := func(key string, defs []FieldDef) map[string]string {
		m := map[string]string{}
		for i, d := range defs {
			m[d.Key] = l.fields[key][i].String()
		}
		return m
	}
	d := l.def()
	s := LoopSpec{Template: d.ID, Fields: vals("t."+d.ID, d.Fields), Cond: l.cond}
	if d.ID != tplGossh {
		s.Remote = strings.TrimSpace(l.remote.String())
	}
	if c, ok := l.condDef(); ok {
		s.CondArgs = vals("c."+c.ID, c.Fields)
	}
	return s
}

// build makes the text again after a change of a field.
func (l *loopTab) build() { l.res, l.err = BuildLoop(l.spec()) }

// setSpec puts saved values into the fields.
func (l *loopTab) setSpec(s LoopSpec) {
	for i, t := range l.tpls {
		if t.ID != s.Template {
			continue
		}
		l.tpl, l.cond, l.edited = i, s.Cond, false
		l.fields["t."+t.ID] = newFields(t.Fields, s.Fields)
		if c, ok := l.condDef(); ok {
			l.fields["c."+c.ID] = newFields(c.Fields, s.CondArgs)
		} else {
			l.cond = ""
		}
		l.remote.SetText(s.Remote)
		l.textTop, l.itemTop = 0, 0
		l.build()
	}
}

func (l *loopTab) choose(i int) {
	l.tpl = clamp(i, 0, len(l.tpls)-1)
	l.textTop, l.itemTop = 0, 0
	ok := false
	for _, id := range l.def().Conds {
		ok = ok || id == l.cond
	}
	if !ok {
		l.cond = ""
	}
	l.build()
}

// nextCond goes to the next condition of the template. "none" is also in the row.
func (l *loopTab) nextCond(d int) {
	ids := append([]string{""}, l.def().Conds...)
	for i, id := range ids {
		if id == l.cond {
			l.cond = ids[(i+d+len(ids))%len(ids)]
			break
		}
	}
	l.build()
}

func (l *loopTab) openText(s string) {
	l.ed.SetText(strings.TrimRight(s, "\n"))
	l.edited = true
}

// leaveEdit ends the direct edit if the operator changed nothing.
func (l *loopTab) leaveEdit() {
	if l.err == nil && l.ed.String() == l.res.Text {
		l.edited = false
	}
}

func (l *loopTab) server() string {
	if l.edited {
		return loopServer(l.ed.String())
	}
	return l.spec().Remote
}

// current returns the loop text for P, and the entry for S. An edited text has no field values.
func (l *loopTab) current() (string, Entry) {
	if l.edited {
		s := l.ed.String()
		return s, Entry{Target: loopServer(s), Command: s}
	}
	l.build()
	if l.err != nil {
		return "", Entry{}
	}
	s := l.spec()
	return l.res.Text, Entry{Target: s.Remote, Command: l.res.Text, Loop: &s}
}

// ---- keys ----

// openSpec shows a loop in the fields, with the cursor in the field key. Use it inside toFields.
func (a *app) openSpec(s LoopSpec, key string) {
	a.tab, a.focus = tabLoop, focus{fList, 0}
	a.out.clearSel() // the candidates cover the fields
	a.loop.setSpec(s)
	for i, it := range a.loop.items() {
		if key != "" && it.key == key {
			a.focus = focus{fItem, i}
			return
		}
	}
}

// toFields runs f, which changes the fields. A direct edit is discarded only after a confirmation.
func (a *app) toFields(f func()) {
	if !a.loop.edited {
		f()
		return
	}
	a.dlg = &dialog{title: "칸으로 돌아가기", okLabel: "돌아가기",
		body: []string{"직접 편집한 글을 버리고 칸의 값으로 다시 만듭니다.",
			"버린 글은 되돌릴 수 없습니다. 남기려면 Esc 를 누르고 S 로 저장하십시오."},
		ok: func() string {
			a.loop.edited = false
			a.loop.build()
			a.focus = focus{fList, 0}
			a.say("칸으로 돌아왔습니다")
			f()
			return ""
		}}
}

func (a *app) edit() {
	l := &a.loop
	if !l.edited {
		if l.build(); l.err != nil {
			a.fail("먼저 칸을 채우십시오: " + l.err.Error())
			return
		}
		l.openText(l.res.Text)
	}
	a.focus = focus{fText, 0}
	a.say("직접 편집 중입니다. 칸의 값은 이 글에 적용되지 않습니다")
}

func (a *app) loopHints(quit keyHint) []keyHint {
	if a.field() != nil {
		return []keyHint{fk("F5:실행", 5), kk("Tab:다음 칸", evTab), kk("Esc:칸 나가기", evEsc), fk("F2:한/영", 2), kk("Ctrl+C:종료", evCtrlC)}
	}
	h := []keyHint{fk("F5:실행", 5), rk("T:첫값만", 't'), rk("E:직접편집", 'e')}
	if a.loop.edited {
		h = []keyHint{fk("F5:실행", 5), rk("E:직접편집", 'e'), rk("R:칸으로", 'r')}
	} else if a.loop.def().ID == tplGossh {
		h = append(h, rk("B:같은결과 묶기", 'b'))
	}
	return append(h, rk("S:저장", 's'), rk("P:출력", 'p'), quit)
}

func (a *app) loopKey(ev Event) {
	l := &a.loop
	d := 0
	switch ev.Kind {
	case evUp:
		d = -1
	case evDown:
		d = 1
	case evLeft, evRight: // a text field takes these keys before, so this is the condition
		if a.focus.kind == fItem {
			step := 1
			if ev.Kind == evLeft {
				step = -1
			}
			l.nextCond(step)
		}
	case evEnter:
		if a.focus.kind != fText {
			a.moveFocus(1)
		}
	case evEsc:
		a.focus = focus{fList, 0}
	case evPgUp:
		l.textTop -= 5
	case evPgDn:
		l.textTop += 5
	}
	if d != 0 {
		switch a.focus.kind {
		case fList:
			a.toFields(func() { l.choose(l.tpl + d) })
		case fText:
			l.textTop += d
		case fItem:
			a.moveFocus(d)
		}
	}
	switch letter(ev) {
	case 'q':
		a.tryQuit()
	case 't':
		a.runLoop(true)
	case 'e':
		a.edit()
	case 'r':
		a.toFields(func() {})
	case 'b':
		a.toggleGroup()
	case 's':
		a.saveCurrent()
	case 'p':
		a.printCurrent()
	}
}

// toggleGroup is the B key: gossh -b on or off.
func (a *app) toggleGroup() {
	if a.loop.edited {
		return
	}
	for _, it := range a.loop.items() {
		if it.key == "group" {
			v := "y"
			if strings.TrimSpace(it.tf.String()) != "" {
				v = ""
			}
			it.tf.SetText(v)
		}
	}
	a.loop.build()
}

// runLoop checks the syntax and shows the preview. first = only the first value.
func (a *app) runLoop(first bool) {
	l := &a.loop
	p := plan{label: l.def().Name, limit: noLimit, servers: -1}
	var check, parts []string // texts for bash -n, and texts for the danger check
	if l.edited {
		if first {
			a.fail("직접 편집한 글은 첫 값만 시험할 수 없습니다. F5 로 실행하십시오")
			return
		}
		p.label, p.text = "직접 편집", strings.TrimSpace(l.ed.String())
		if p.text == "" {
			a.fail("실행할 글이 없습니다")
			return
		}
		check = checksOf(p.text)
		p.where, p.gossh = loopServer(p.text), isGossh(p.text)
	} else {
		l.build() // the host file can be different now
		if l.err != nil {
			a.fail(l.err.Error())
			return
		}
		s := l.spec()
		p.text, p.where, p.gossh, p.notes, p.hosts = l.res.Text, s.Remote, l.res.Gossh, l.res.Warnings, l.res.HostFile
		if p.gossh {
			if list, err := readHosts(p.hosts); err == nil && list.hosts != nil {
				p.servers = len(list.hosts)
			}
		}
		if first {
			if l.res.FirstText == "" {
				a.fail("첫 값을 알 수 없어 시험할 수 없습니다. 호스트 파일과 값을 확인하십시오")
				return
			}
			p.text, p.label, p.servers = l.res.FirstText, p.label+" (첫 값만)", 1
		}
		check = append([]string{p.text}, l.res.Check...)
		for _, m := range []map[string]string{s.Fields, s.CondArgs} {
			for _, v := range m {
				parts = append(parts, v)
			}
		}
	}
	for _, c := range check {
		if e := syntaxError(c); e != "" {
			a.fail("문법 오류가 있어서 실행하지 않았습니다")
			a.dlg = &dialog{title: "문법 오류: 실행하지 않았습니다", body: strings.Split(e, "\n")}
			return
		}
	}
	p.danger = dangerous(append(parts, check...)...)
	if a.ready(p.gossh) {
		a.confirmRun(p)
	}
}

// ---- drawing ----

// rowB is one row of a pane. A line row connects to the borders with "+".
type rowB struct {
	s    string
	line bool
}

func plainRows(rows []string) []rowB {
	out := make([]rowB, len(rows))
	for i, r := range rows {
		out[i].s = r
	}
	return out
}

func (a *app) drawLoop(y, h int) []string {
	l := &a.loop
	lw := 21
	if a.w >= 110 {
		lw = 30
	}
	rw := a.w - lw - 3
	rx := lw + 2
	inner := h - 2
	left := a.drawTemplates(y+1, lw, inner)

	var right []rowB
	title := "편집"
	if a.candsShown() {
		title = a.candTitle() + " (Esc: 편집으로 돌아가기)"
		right = plainRows(a.drawCands(rx, y+1, rw, 8))
	} else {
		var body []string
		if l.edited {
			right = []rowB{{s: fit(sgrWarn, " 직접 편집 중: 칸은 적용되지 않습니다. R: 칸으로", rw)}}
			th := (inner - 3) * 3 / 5
			body = a.drawEditor(rx, y+3, rw, th)
		} else {
			n := len(l.items())
			fh := clamp(n, 1, (inner-2)*2/5)
			right = plainRows(a.drawItems(rx, y+1, rw, fh))
			if n > fh {
				title = fmt.Sprintf("편집 (칸 %d-%d/%d)", l.itemTop+1, l.itemTop+fh, n)
			}
			text := a.loopText(rw)
			th := clamp(len(text), 4, (inner-2-fh)/2)
			ty := y + 2 + fh
			a.onWheel(rx, ty, rw, th, func(n int) { l.textTop += n })
			a.onClick(rx, ty, rw, th, func(MouseEvt) { a.focus = focus{fText, 0} })
			body = window(text, &l.textTop, rw, th)
		}
		right = append(right, rowB{rule("만들어진 명령", rw), true})
		right = append(right, plainRows(body)...)
	}
	right = append(right, rowB{rule(a.outTitle(), rw), true})
	right = append(right, plainRows(a.drawOut(rx, y+1+len(right), rw, inner-len(right)))...)

	out := []string{"+" + rule("반복문", lw) + "+" + rule(title, rw) + "+"}
	for i := 0; i < inner; i++ {
		b := [3]string{"|", "|", "|"}
		if left[i].line {
			b[0], b[1] = "+", "+"
		}
		if right[i].line {
			b[1], b[2] = "+", "+"
		}
		out = append(out, b[0]+left[i].s+b[1]+right[i].s+b[2])
	}
	return append(out, "+"+rule("", lw)+"+"+rule("", rw)+"+")
}

func (a *app) drawTemplates(y, w, h int) []rowB {
	l := &a.loop
	var out []rowB
	for i, t := range l.tpls {
		i, style, mark := i, "", "   "
		if i == l.tpl {
			style, mark = sgrBold, " > "
			if a.focus.kind == fList {
				style = sgrReverse
			}
		}
		out = append(out, rowB{s: fit(style, mark+t.Name, w)})
		a.onClick(1, y+i, w, 1, func(MouseEvt) {
			a.out.clearSel()
			a.focus = focus{fList, 0}
			a.toFields(func() { l.choose(i) })
		})
	}
	out = append(out, rowB{rule("설명", w), true})
	help := l.def().Help + "\n예: " + l.def().Example
	if it := l.items(); a.focus.kind == fItem && a.focus.idx < len(it) {
		help = it[a.focus.idx].label + ": " + it[a.focus.idx].help
	}
	var rows []string
	for _, s := range wrapW(help, w-2) {
		rows = append(rows, fit("", " "+s, w))
	}
	top := 0
	return append(out, plainRows(window(rows, &top, w, h-len(out)))...)
}

func (a *app) drawItems(x, y, w, h int) []string {
	l := &a.loop
	items := l.items()
	if a.focus.kind == fItem {
		l.itemTop = clamp(l.itemTop, a.focus.idx-h+1, a.focus.idx)
	}
	l.itemTop = clamp(l.itemTop, 0, len(items)-h)
	const lw = 16
	var rows []string
	for i := l.itemTop; i < l.itemTop+h; i++ {
		i, it := i, items[i]
		on := a.focus == focus{fItem, i}
		label := fit("", " "+it.label, lw)
		if it.tf != nil {
			hint := ""
			if it.key == "remote" {
				hint = "지금 서버"
			}
			rows = append(rows, label+fieldView(it.tf, w-lw-1, on, hint)+" ")
		} else {
			name, style := "없음", ""
			if c, ok := l.condDef(); ok {
				name = c.Name
			}
			if on {
				style = sgrReverse
			}
			rows = append(rows, label+fit(style, "< "+name+" >", w-lw-1)+" ")
		}
		a.onClick(x, y+i-l.itemTop, w, 1, func(MouseEvt) {
			if it.tf == nil {
				l.nextCond(1)
			}
			a.focus = focus{fItem, i}
		})
	}
	return rows
}

// loopText gives the rows of the generated text, or the reason why there is none.
func (a *app) loopText(w int) []string {
	l := &a.loop
	var rows []string
	add := func(style, s string) {
		for _, r := range wrapW(s, w-2) {
			rows = append(rows, fit(style, " "+r, w))
		}
	}
	if l.err != nil {
		add(sgrWarn, "아직 만들 수 없습니다: "+l.err.Error())
		return rows
	}
	for _, s := range l.res.Warnings {
		add(sgrWarn, "주의: "+s)
	}
	add("", l.res.Text)
	return rows
}

func (a *app) drawEditor(x, y, w, h int) []string {
	e := &a.loop.ed
	e.top = clamp(e.top, e.row-h+1, e.row)
	e.top = clamp(e.top, 0, len(e.lines)-h)
	a.onClick(x, y, w, h, func(m MouseEvt) {
		a.focus = focus{fText, 0}
		e.moveTo(e.top + m.Y - y)
	})
	var rows []string
	for n := e.top; len(rows) < h; n++ {
		if n >= len(e.lines) {
			rows = append(rows, strings.Repeat(" ", w))
			continue
		}
		num := fit(sgrDim, fmt.Sprintf("%3d ", n+1), 4)
		if n == e.row && a.editing() {
			text, cx := e.lines[n].View(w - 4)
			rows = append(rows, num+cursorText(strings.ReplaceAll(text, "\t", " "), cx, w-4))
		} else {
			rows = append(rows, num+fit("", strings.ReplaceAll(e.lines[n].String(), "\t", " "), w-4))
		}
	}
	return rows
}
