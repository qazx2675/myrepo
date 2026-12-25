// app_draw.go - drawing helpers, the frame, the header line and the key line.
package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	minW, minH = 80, 24

	sgrBold   = "\x1b[1m"
	sgrDim    = "\x1b[2m"
	sgrGrey   = "\x1b[90m" // guidance inside an empty field or area
	sgrWarn   = "\x1b[33m"
	sgrBad    = "\x1b[31m"
	sgrTarget = "\x1b[36m"
	// sgrRemote marks the R key: black on bright yellow (not bold: bold black turns grey), readable on light and dark terminals
	sgrRemote = "\x1b[30;103m"
)

// clamp limits v. If hi < lo, the result is lo.
func clamp(v, lo, hi int) int {
	if v > hi {
		v = hi
	}
	if v < lo {
		v = lo
	}
	return v
}

// fit returns text in exactly w cells.
func fit(style, text string, w int) string {
	s := padR(text, w)
	if style == "" {
		return s
	}
	return style + s + sgrReset
}

// rule returns a border line with a title in exactly w cells.
func rule(title string, w int) string {
	if title == "" {
		return strings.Repeat("-", w)
	}
	t := truncW(cleanText("-- "+title+" "), w)
	return t + strings.Repeat("-", w-strWidth(t))
}

// oneRune returns the text and the width of one character on the screen. Control characters become "?".
func oneRune(r rune) (string, int) {
	s := cleanText(string(r))
	return s, strWidth(s)
}

// wrapW cuts text into lines of at most w cells. Tabs become spaces.
func wrapW(s string, w int) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		var sb strings.Builder
		used := 0
		for _, r := range l {
			text, rw := oneRune(r)
			if r == '\t' {
				rw = clamp(tabWidth-used%tabWidth, 1, w-used)
				text = strings.Repeat(" ", rw)
			}
			if used+rw > w {
				out = append(out, sb.String())
				sb.Reset()
				used = 0
			}
			sb.WriteString(text)
			used += rw
		}
		out = append(out, sb.String())
	}
	return out
}

// window returns rows[top:top+h] in exactly h rows of w cells, and corrects top.
func window(rows []string, top *int, w, h int) []string {
	*top = clamp(*top, 0, len(rows)-h)
	out := make([]string, 0, h)
	for i := *top; len(out) < h; i++ {
		if i < len(rows) {
			out = append(out, rows[i])
		} else {
			out = append(out, strings.Repeat(" ", w))
		}
	}
	return out
}

// cursorText draws text in w cells with a reversed cell at cx.
func cursorText(text string, cx, w int) string {
	var sb strings.Builder
	used, shown := 0, false
	for _, r := range text {
		s, rw := oneRune(r)
		if used+rw > w {
			break
		}
		if !shown && rw > 0 && used+rw > cx {
			shown = true
			s = sgrReverse + s + sgrReset
		}
		sb.WriteString(s)
		used += rw
	}
	if !shown && used < w {
		sb.WriteString(sgrReverse + " " + sgrReset)
		used++
	}
	return sb.String() + strings.Repeat(" ", w-used)
}

// fieldView draws [text] in exactly w cells. hint shows in grey while the field is empty; with the
// cursor it starts after the cursor cell. It is never part of the value.
func fieldView(t *TextField, w int, on bool, hint string) string {
	text, cx := t.View(w - 2)
	switch {
	case on && text == "":
		return sgrBold + "[" + sgrReset + cursorText("", 0, 1) + fit(sgrGrey, hint, w-3) + sgrBold + "]" + sgrReset
	case on:
		return sgrBold + "[" + sgrReset + cursorText(text, cx, w-2) + sgrBold + "]" + sgrReset
	case text == "":
		return "[" + fit(sgrGrey, hint, w-2) + "]"
	}
	return "[" + fit("", text, w-2) + "]"
}

// frame draws the complete screen: exactly h rows of w cells. It also collects the mouse areas.
func (a *app) frame() []string {
	a.hits = a.hits[:0]
	if a.small() {
		return []string{truncW(fmt.Sprintf("화면이 작습니다 (%dx%d). %dx%d 이상으로 넓히십시오. Ctrl+C:종료",
			a.w, a.h, minW, minH), a.w)}
	}
	out := []string{a.header()}
	h := a.h - 3
	if a.dlg != nil {
		out = append(out, a.drawDialog(1, h)...)
	} else {
		out = append(out, a.drawCmd(1, h)...)
	}
	style, msg := "", a.msg
	if a.bad {
		style = sgrWarn
	}
	if a.run != nil {
		msg = "실행 중 " + a.elapsed() + "  " + msg
	}
	return append(out, fit(style, " "+strings.ReplaceAll(msg, "\n", " "), a.w), a.keyLine(a.h-1))
}

func (a *app) elapsed() string {
	return strconv.Itoa(int(time.Since(a.run.start)/time.Second)) + "초"
}

func (a *app) header() string {
	l := newLine(a.w, false)
	l.add(sgrBold, " cmdpick  ")
	l.add(sgrDim, truncW("끌어서 선택 · Ctrl 누른 채 끌면(또는 A) 영역 추가 · Enter 는 셸 입력줄에 넣기", a.w-l.used-12))
	mode := "[영]"
	if f := a.field(); f != nil && f.Hangul() {
		mode = "[한]"
	}
	l.padTo(a.w - 9)
	a.onClick(l.used, 0, 8, 1, func(MouseEvt) { a.toggleHangul() })
	l.add(sgrBold, mode+" "+defaultHotKey.Label())
	l.padTo(a.w)
	return l.String()
}

// keyHint is one item of the key line. A click on it sends the key.
type keyHint struct {
	text  string
	ev    Event
	style string // "" = bold
}

func rk(text string, r rune) keyHint   { return keyHint{text: text, ev: Event{Kind: evRune, R: r}} }
func kk(text string, k evKind) keyHint { return keyHint{text: text, ev: Event{Kind: k}} }
func fk(text string, n int) keyHint    { return keyHint{text: text, ev: Event{Kind: evFn, N: n}} }

func (a *app) keyHints() []keyHint {
	quit := rk("Q:끝", 'q')
	switch {
	case a.dlg != nil:
		return a.dlg.hints()
	case a.run != nil:
		return []keyHint{kk("Esc/Ctrl+C:중지", evEsc)}
	}
	switch a.focus.kind {
	case fCommand:
		return []keyHint{kk("Enter:실행", evEnter), kk("Tab:결과로", evTab), kk("Esc:입력칸 나가기", evEsc),
			fk("F2:한/영", 2), kk("Ctrl+C:끝", evCtrlC)}
	case fCands:
		h := []keyHint{kk("Enter:입력줄에 넣기", evEnter)}
		if o := a.out.cap; o != nil && !o.Pasted {
			r := rk("R:gossh·pdsh용", 'r')
			r.style = sgrRemote
			h = append(h, r)
		}
		return append(h, kk("↑↓:후보", evUp), rk("A:영역추가", 'a'), kk("Esc:선택 취소", evEsc), quit)
	}
	return []keyHint{rk("드래그·Space:선택", ' '), rk("A:영역추가", 'a'), kk("Tab:이동", evTab),
		kk("Esc:선택 취소", evEsc), quit}
}

func (a *app) keyLine(y int) string {
	l := newLine(a.w, false)
	for _, k := range a.keyHints() {
		k := k
		w := strWidth(k.text)
		if l.used+w+2 > a.w {
			break
		}
		l.add("", " ")
		a.onClick(l.used, y, w, 1, func(MouseEvt) { a.handle(k.ev) })
		st := sgrBold
		if k.style != "" {
			st = k.style
		}
		l.add(st, k.text)
		l.add("", " ")
	}
	l.padTo(a.w)
	return l.String()
}
