// app_hist.go - the History tab and the save dialog.
package main

import (
	"fmt"
	"strings"
)

type histTab struct {
	path string
	q    TextField
	all  []Entry // newest first
	view []Entry
	err  error
	sel  int
	top  int
	pTop int
}

func (a *app) loadHist() {
	h := &a.hist
	es, err := LoadHistory(h.path)
	h.all, h.err = nil, err
	for i := len(es) - 1; i >= 0; i-- {
		h.all = append(h.all, es[i])
	}
	h.filter()
	if err != nil {
		a.fail(err.Error())
		return
	}
	a.say("글자로 검색하고 위아래로 고르십시오. Enter 는 열기만 하고 실행하지 않습니다")
}

func (h *histTab) filter() {
	h.view, h.sel, h.top, h.pTop = SearchHistory(h.all, h.q.String()), 0, 0, 0
}

func (h *histTab) move(d int) {
	h.sel, h.pTop = clamp(h.sel+d, 0, len(h.view)-1), 0
}

func (a *app) histKey(ev Event) {
	h := &a.hist
	switch ev.Kind {
	case evUp:
		h.move(-1)
	case evDown:
		h.move(1)
	case evPgUp:
		h.pTop -= 4
	case evPgDn:
		h.pTop += 4
	case evEsc:
		a.focus = focus{fHist, 0}
	case evEnter:
		if h.sel < len(h.view) {
			a.openEntry(h.view[h.sel])
		}
	}
	if letter(ev) == 'q' {
		a.tryQuit()
	}
}

// openEntry puts an entry into the fields or the editor. It runs nothing.
func (a *app) openEntry(e Entry) {
	const msg = "기록을 열었습니다. 내용을 확인하고 F5 를 누르면 미리보기가 나옵니다"
	if e.Loop == nil && !strings.ContainsAny(e.Command, "\n\t") {
		a.goTab(tabCmd)
		a.focus = focus{fOut, 0}
		a.target.SetText(e.Target)
		a.command.SetText(e.Command)
		a.out.clearSel()
		a.untrusted = strings.TrimSpace(a.command.String())
		a.say(msg)
		return
	}
	a.toFields(func() {
		known := false
		if e.Loop != nil {
			_, known = findTemplate(e.Loop.Template)
		}
		if known {
			a.openSpec(*e.Loop, "")
		} else {
			a.goTab(tabLoop)
			a.loop.openText(e.Command)
		}
		a.say(msg)
	})
}

// saveCurrent is the S key.
func (a *app) saveCurrent() {
	text, e := a.current()
	if text == "" {
		a.fail("저장할 명령이 없습니다. 먼저 명령이나 칸을 채우십시오")
		return
	}
	d := &dialog{title: "기록에 저장 (모든 사용자가 봅니다)", okLabel: "저장",
		fields: []dlgField{{"이름", &TextField{}}, {"설명", &TextField{}}}}
	if looksSecret(e.Command) {
		d.body = append(d.body, "경고: 비밀번호나 토큰으로 보이는 글자가 있습니다. 저장하면 다른 사용자가 볼 수 있습니다", "")
	}
	d.body = append(d.body, "대상: "+a.serverName(e.Target))
	d.body = append(d.body, strings.Split(e.Command, "\n")...)
	d.ok = func() string {
		e.Name = strings.TrimSpace(d.fields[0].tf.String())
		e.Desc = strings.TrimSpace(d.fields[1].tf.String())
		if e.Name == "" {
			d.focus = 0
			return "이름을 입력하십시오"
		}
		if err := AppendHistory(a.hist.path, e); err != nil {
			return err.Error()
		}
		KeepHostFile()
		a.say("저장했습니다: " + e.Name)
		return ""
	}
	a.dlg = d
}

func (a *app) drawHist(y, h int) []string {
	t, w := &a.hist, a.w-2
	out := []string{" 검색 " + fieldView(&t.q, a.w-8, a.focus.kind == fSearch, "이름, 설명, 명령에서 찾습니다") + "  "}
	a.onClick(0, y, a.w, 1, func(MouseEvt) { a.focus = focus{fSearch, 0} })
	inner := h - 4
	lh := inner / 2
	ph := inner - lh
	out = append(out, "+"+rule(fmt.Sprintf("기록 %d개", len(t.view)), w)+"+")
	t.top = clamp(t.top, t.sel-lh+1, t.sel)
	nw := w / 3
	a.onWheel(1, y+2, w, lh, func(n int) { t.move(n / 3) })
	for i := 0; i < lh; i++ {
		k := t.top + i
		if k >= len(t.view) {
			text := ""
			if i == 0 {
				text = " 기록이 없습니다"
			}
			out = append(out, "|"+fit(sgrDim, text, w)+"|")
			continue
		}
		e, style, mark := t.view[k], "", "   "
		if k == t.sel {
			style, mark = sgrReverse, " > "
		}
		out = append(out, "|"+fit(style, mark+padR(e.Name, nw)+"  "+e.Desc, w)+"|")
		a.onClick(1, y+2+i, w, 1, func(MouseEvt) {
			if t.sel == k && a.focus.kind == fHist {
				a.openEntry(e)
				return
			}
			t.sel, t.pTop, a.focus = k, 0, focus{fHist, 0}
		})
	}
	title := "내용"
	var rows []string
	add := func(s string) {
		for _, r := range wrapW(s, w-2) {
			rows = append(rows, fit("", " "+r, w))
		}
	}
	if t.err != nil {
		add(t.err.Error())
	} else if t.sel < len(t.view) {
		e := t.view[t.sel]
		title = "내용  대상: " + a.serverName(e.Target) + "  저장: " + e.Time
		add(e.Command)
	}
	out = append(out, "+"+rule(title, w)+"+")
	a.onWheel(1, y+3+lh, w, ph, func(n int) { t.pTop += n })
	for _, r := range window(rows, &t.pTop, w, ph) {
		out = append(out, "|"+r+"|")
	}
	return append(out, "+"+rule("", w)+"+")
}
