// app.go - state, event loop, focus and keys. The drawing helpers are in app_draw.go.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	tabCmd = iota
	tabLoop
	tabHist
)

type fkind int

const (
	fTarget fkind = iota
	fCommand
	fOut
	fCands
	fList // loop templates
	fItem // loop field idx
	fText // generated loop
	fSearch
	fHist
)

type focus struct {
	kind fkind
	idx  int
}

// hit is a part of the screen that reacts to the mouse. The last match wins.
type hit struct {
	x, y, w, h int
	click      func(MouseEvt)
	wheel      func(d int)
}

type app struct {
	t     *Term
	scr   Screen
	async chan func() // results of goroutines, for the main goroutine
	done  chan struct{}
	w, h  int
	host  string

	tab   int
	focus focus
	msg   string
	bad   bool
	dlg   *dialog
	hits  []hit
	drag  func(MouseEvt) // gets drag and release after a press in the output

	target, command TextField
	untrusted       string // command from the shared history: always show the preview
	out             outPane
	loop            loopTab
	hist            histTab
	run             *runState

	picked string // printed at exit
	quit   bool
	code   int
}

func newApp() *app {
	a := &app{async: make(chan func(), 16), done: make(chan struct{})}
	a.host, _ = os.Hostname()
	a.loop.init()
	a.hist.path = historyPath()
	a.focus = focus{fCommand, 0}
	a.say("명령을 입력하고 Enter 를 누르십시오")
	return a
}

// runTUI shows the screen until the operator quits. start runs before the first key.
func runTUI(tty *os.File, start func(*app)) (picked string, code int, err error) {
	a := newApp()
	if a.t, err = openTerm(tty, tty, true); err != nil {
		return "", 1, err
	}
	defer a.stop()
	defer a.t.Close()
	a.scr.Out = a.t
	a.resize()
	start(a)
	for !a.quit {
		if err := a.scr.Draw(a.frame(), a.w, a.h); err != nil {
			return "", 1, err
		}
		var tick <-chan time.Time
		if a.run != nil {
			tick = time.After(500 * time.Millisecond)
		}
		select {
		case ev := <-a.t.Events():
			a.handle(ev)
		case f := <-a.async:
			f()
		case <-tick:
		}
	}
	return a.picked, a.code, nil
}

// stop ends the running command and removes a host file that no command uses.
func (a *app) stop() {
	close(a.done)
	if a.out.cancel != nil {
		a.out.cancel()
	}
	if a.run != nil {
		a.run.cancel()
		<-a.run.done
	}
	if typedFile != "" {
		os.Remove(typedFile)
	}
}

// post gives a result to the main goroutine.
func (a *app) post(f func()) {
	select {
	case a.async <- f:
	case <-a.done:
	}
}

func historyPath() string {
	if p := os.Getenv("HISTORY_FILE"); p != "" {
		return p
	}
	exe, err := os.Executable()
	if err != nil {
		return "cmdpick_history.tsv"
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Join(filepath.Dir(exe), "cmdpick_history.tsv")
}

func (a *app) say(s string)  { a.msg, a.bad = s, false }
func (a *app) fail(s string) { a.msg, a.bad = s, true }

func (a *app) resize() {
	a.w, a.h = a.t.Size()
	a.scr.Invalidate()
}

func (a *app) small() bool { return a.w < minW || a.h < minH }

func (a *app) handle(ev Event) {
	switch ev.Kind {
	case evResize:
		a.resize()
		return
	case evSignal:
		a.quit, a.code, a.picked = true, 128+ev.N, ""
		return
	case evEOF:
		a.quit, a.code, a.picked = true, 1, ""
		return
	case evCtrlC:
		if a.run != nil {
			a.cancelRun()
		} else {
			a.quit = true
		}
		return
	}
	if a.small() {
		return
	}
	switch {
	case ev.Kind == evMouse:
		a.mouse(ev.Mouse)
	case ev.Kind == evFn && defaultHotKey.MatchFn(ev.N), ev.Kind == evCtrl && defaultHotKey.MatchCtrl(ev.R):
		a.toggleHangul()
	case a.dlg != nil:
		a.dlgKey(ev)
	case ev.Kind == evEsc && a.run != nil:
		a.cancelRun()
	case ev.Kind == evFn:
		switch ev.N {
		case 5:
			if a.tab == tabLoop {
				a.runLoop(false)
			} else if a.tab == tabCmd {
				a.runCommand()
			}
		case 6, 7, 8:
			a.goTab(ev.N - 6)
		}
	default:
		a.key(ev)
	}
}

func (a *app) cancelRun() {
	a.run.cancel()
	a.say("멈추는 중입니다...")
}

func (a *app) goTab(n int) {
	a.tab, a.drag = n, nil
	a.focus = [...]focus{{fCommand, 0}, {fList, 0}, {fSearch, 0}}[n]
	switch n {
	case tabCmd:
		a.say("명령을 입력하고 Enter 를 누르십시오")
	case tabLoop:
		a.out.clearSel() // the candidates cover the fields
		a.loop.build()
		a.say("위아래로 템플릿을 고르고 Tab 으로 칸을 채우십시오")
	case tabHist:
		a.loadHist()
	}
}

// order gives the parts of the tab that can have the focus.
func (a *app) order() []focus {
	var out []focus
	switch a.tab {
	case tabCmd:
		out = []focus{{fTarget, 0}, {fCommand, 0}, {fOut, 0}}
	case tabLoop:
		if a.candsShown() {
			out = []focus{{fOut, 0}}
			break
		}
		out = []focus{{fList, 0}}
		if !a.loop.edited {
			for i := range a.loop.items() {
				out = append(out, focus{fItem, i})
			}
		}
		out = append(out, focus{fText, 0}, focus{fOut, 0})
	case tabHist:
		return []focus{{fSearch, 0}, {fHist, 0}}
	}
	if a.out.cand() != nil {
		out = append(out, focus{fCands, 0})
	}
	return out
}

func (a *app) moveFocus(d int) {
	o := a.order()
	at := 0
	for i, f := range o {
		if f == a.focus {
			at = i
		}
	}
	a.focus = o[(at+d+len(o))%len(o)]
}

// field returns the one-line field with the cursor, or nil.
func (a *app) field() *TextField {
	if a.dlg != nil {
		if len(a.dlg.fields) == 0 {
			return nil
		}
		return a.dlg.fields[a.dlg.focus].tf
	}
	switch a.focus.kind {
	case fTarget:
		return &a.target
	case fCommand:
		return &a.command
	case fSearch:
		return &a.hist.q
	case fItem:
		if it := a.loop.items(); a.focus.idx < len(it) {
			return it[a.focus.idx].tf
		}
	}
	return nil
}

func (a *app) editing() bool {
	return a.dlg == nil && a.tab == tabLoop && a.focus.kind == fText && a.loop.edited
}

func (a *app) toggleHangul() {
	if f := a.field(); f != nil {
		f.ToggleHangul()
	} else if a.editing() {
		a.loop.ed.ToggleHangul()
	} else {
		a.fail("한/영 전환은 입력칸에서만 됩니다")
	}
}

// fieldKey sends an editing key to a field.
func fieldKey(t *TextField, ev Event) bool {
	switch ev.Kind {
	case evRune:
		t.Insert(ev.R)
	case evBackspace:
		t.Backspace()
	case evDelete:
		t.Delete()
	case evLeft:
		t.Left()
	case evRight:
		t.Right()
	case evHome:
		t.Home()
	case evEnd:
		t.End()
	default:
		return false
	}
	return true
}

// typeKey is fieldKey with paste. Lines of a paste are never joined: that makes a different command.
func (a *app) typeKey(t *TextField, ev Event) bool {
	if ev.Kind != evPaste {
		return fieldKey(t, ev)
	}
	s := strings.Trim(ev.Text, "\n")
	if strings.Contains(s, "\n") {
		a.fail("입력칸에는 한 줄만 붙여 넣을 수 있습니다. 여러 줄은 반복문 탭의 직접 편집(E)에 붙여 넣으십시오")
		return true
	}
	t.Commit()
	t.insertRunes([]rune(strings.ReplaceAll(s, "\t", " ")))
	return true
}

func (a *app) key(ev Event) {
	if a.editing() {
		if ev.Kind == evEsc {
			a.loop.leaveEdit()
			a.focus = focus{fList, 0}
			a.say("편집칸에서 나왔습니다")
		} else {
			a.loop.ed.Key(ev)
		}
		return
	}
	if f := a.field(); f != nil && a.typeKey(f, ev) {
		switch a.focus.kind {
		case fItem:
			a.loop.build()
		case fSearch:
			a.hist.filter()
		}
		return
	}
	switch ev.Kind {
	case evTab:
		a.moveFocus(1)
		return
	case evBackTab:
		a.moveFocus(-1)
		return
	}
	switch a.focus.kind {
	case fTarget, fCommand:
		switch ev.Kind {
		case evEnter:
			a.runCommand()
		case evEsc, evDown:
			a.focus = focus{fOut, 0}
		}
	case fOut:
		a.outKey(ev)
	case fCands:
		a.candKey(ev)
	case fList, fItem, fText:
		a.loopKey(ev)
	case fSearch, fHist:
		a.histKey(ev)
	}
}

// letter gives the key of a letter command in lower case, 0 for other keys.
func letter(ev Event) rune {
	if ev.Kind != evRune {
		return 0
	}
	if ev.R >= 'A' && ev.R <= 'Z' {
		return ev.R + 'a' - 'A'
	}
	return ev.R
}

func (a *app) tryQuit() {
	if a.run != nil {
		a.fail("실행 중입니다. Esc 로 멈춘 뒤 종료하십시오")
		return
	}
	a.quit = true
}

// printAndQuit ends the program. main prints the text after the terminal is normal again.
func (a *app) printAndQuit(text string) {
	if a.run != nil {
		a.tryQuit()
		return
	}
	KeepHostFile()
	a.picked, a.quit = text, true
}

func (a *app) mouse(m MouseEvt) {
	if f := a.drag; f != nil && (m.Kind == mouseRelease || m.Kind == mouseDrag) {
		if m.Kind == mouseRelease {
			a.drag = nil
		}
		f(m)
		return
	}
	for i := len(a.hits) - 1; i >= 0; i-- {
		h := a.hits[i]
		if m.X < h.x || m.X >= h.x+h.w || m.Y < h.y || m.Y >= h.y+h.h {
			continue
		}
		if m.Kind == mousePress && m.Btn == btnLeft && h.click != nil {
			h.click(m)
			return
		}
		if m.Kind == mouseWheel && h.wheel != nil {
			d := 3
			if m.Btn == btnWheelUp {
				d = -3
			}
			h.wheel(d)
			return
		}
	}
}

func (a *app) onClick(x, y, w, h int, f func(MouseEvt)) {
	a.hits = append(a.hits, hit{x: x, y: y, w: w, h: h, click: f})
}

func (a *app) onWheel(x, y, w, h int, f func(int)) {
	a.hits = append(a.hits, hit{x: x, y: y, w: w, h: h, wheel: f})
}
