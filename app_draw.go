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
	sgrWarn   = "\x1b[33m"
	sgrBad    = "\x1b[31m"
	sgrTarget = "\x1b[36m"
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

// fieldView draws [text] in exactly w cells. hint shows while the field is empty and has no cursor.
func fieldView(t *TextField, w int, on bool, hint string) string {
	text, cx := t.View(w - 2)
	switch {
	case on:
		return sgrBold + "[" + sgrReset + cursorText(text, cx, w-2) + sgrBold + "]" + sgrReset
	case text == "":
		return "[" + fit(sgrDim, hint, w-2) + "]"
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
	switch {
	case a.dlg != nil:
		out = append(out, a.drawDialog(1, h)...)
	case a.tab == tabCmd:
		out = append(out, a.drawCmd(1, h)...)
	case a.tab == tabLoop:
		out = append(out, a.drawLoop(1, h)...)
	default:
		out = append(out, a.drawHist(1, h)...)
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
	for i, name := range []string{"F6 명령", "F7 반복문", "F8 기록"} {
		i, style := i, ""
		if i == a.tab {
			style = sgrReverse
		}
		if a.dlg == nil {
			a.onClick(l.used, 0, strWidth(name)+2, 1, func(MouseEvt) { a.goTab(i) })
		}
		l.add(style, " "+name+" ")
	}
	host := a.target.String()
	if a.tab == tabLoop {
		host = a.loop.server()
	}
	if a.tab != tabHist {
		l.add(sgrTarget, truncW("  대상: "+a.serverName(strings.TrimSpace(host)), a.w-l.used-12))
	}
	mode := "[영]"
	if f := a.field(); f != nil && f.Hangul() || a.editing() && a.loop.ed.korean {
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
	text string
	ev   Event
}

func rk(text string, r rune) keyHint   { return keyHint{text, Event{Kind: evRune, R: r}} }
func kk(text string, k evKind) keyHint { return keyHint{text, Event{Kind: k}} }
func fk(text string, n int) keyHint    { return keyHint{text, Event{Kind: evFn, N: n}} }

func (a *app) keyHints() []keyHint {
	quit := rk("Q:종료", 'q')
	switch {
	case a.dlg != nil:
		return a.dlg.hints()
	case a.run != nil:
		return []keyHint{kk("Esc/Ctrl+C:중지", evEsc)}
	case a.editing():
		return []keyHint{fk("F5:실행", 5), kk("Esc:편집칸 나가기", evEsc), fk("F2:한/영", 2), kk("Ctrl+C:종료", evCtrlC)}
	}
	switch a.focus.kind {
	case fCommand, fTarget:
		return []keyHint{kk("Enter:실행", evEnter), kk("Tab:다음 칸", evTab), kk("Esc:입력칸 나가기", evEsc),
			fk("F2:한/영", 2), kk("Ctrl+C:종료", evCtrlC)}
	case fCands:
		return []keyHint{kk("Enter:선택", evEnter), rk("L:반복문", 'l'), rk("G:여러서버", 'g'), rk("S:저장", 's'),
			rk("P:출력", 'p'), rk("A:추가", 'a'), rk("V:줄전체", 'v'), quit}
	case fOut:
		h := []keyHint{rk("Space:선택", ' '), rk("V:줄전체", 'v'), rk("A:영역추가", 'a')}
		if len(a.out.errDoc.Lines) > 0 {
			h = append(h, rk("O:오류크게", 'o'))
		}
		return append(h, rk("S:저장", 's'), rk("P:출력", 'p'), kk("Tab:이동", evTab), quit)
	case fSearch:
		return []keyHint{kk("Enter:열기(실행 안 함)", evEnter), kk("Tab:목록", evTab), fk("F2:한/영", 2), kk("Ctrl+C:종료", evCtrlC)}
	case fHist:
		return []keyHint{kk("Enter:열기(실행 안 함)", evEnter), kk("Tab:검색", evTab), quit}
	}
	return a.loopHints(quit)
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
		l.add(sgrBold, k.text)
		l.add("", " ")
	}
	l.padTo(a.w)
	return l.String()
}
