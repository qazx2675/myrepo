// app.go - state, event loop, focus and keys. The drawing helpers are in app_draw.go.
// v0.2.0: one screen (command, output, candidates). Enter on a candidate puts the command on the
// shell command line (see inject.go); it does not run it.
package main

import (
	"os"
	"strings"
	"time"
)

type fkind int

const (
	fCommand fkind = iota
	fOut
	fCands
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

	focus focus
	msg   string
	bad   bool
	dlg   *dialog
	hits  []hit
	drag  func(MouseEvt) // gets drag and release after a press in the output

	command TextField
	out     outPane
	run     *runState

	picked string // goes to the shell command line at exit (inject.go)
	pasted bool   // picked is a filter for pasted text: the cursor goes to the front
	quit   bool
	code   int
}

func newApp() *app {
	a := &app{async: make(chan func(), 16), done: make(chan struct{})}
	a.host, _ = os.Hostname()
	a.focus = focus{fCommand, 0}
	a.say("명령을 입력하고 Enter 를 누르십시오")
	return a
}

// runTUI shows the screen until the operator quits. start runs before the first key.
// pasted reports that picked is a filter for pasted text (no command before it).
func runTUI(tty *os.File, start func(*app)) (picked string, pasted bool, code int, err error) {
	a := newApp()
	if a.t, err = openTerm(tty, tty, true); err != nil {
		return "", false, 1, err
	}
	defer a.stop()
	defer a.t.Close()
	a.scr.Out = a.t
	a.resize()
	start(a)
	for !a.quit {
		if err := a.scr.Draw(a.frame(), a.w, a.h); err != nil {
			return "", false, 1, err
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
	return a.picked, a.pasted, a.code, nil
}

// stop ends the running command.
func (a *app) stop() {
	close(a.done)
	if a.out.cancel != nil {
		a.out.cancel()
	}
	if a.run != nil {
		a.run.cancel()
		<-a.run.done
	}
}

// post gives a result to the main goroutine.
func (a *app) post(f func()) {
	select {
	case a.async <- f:
	case <-a.done:
	}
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
		if ev.N == 5 {
			a.runCommand()
		}
	default:
		a.key(ev)
	}
}

func (a *app) cancelRun() {
	a.run.cancel()
	a.say("멈추는 중입니다...")
}

// order gives the parts of the screen that can have the focus.
func (a *app) order() []focus {
	out := []focus{{fCommand, 0}, {fOut, 0}}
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
	if a.focus.kind == fCommand {
		return &a.command
	}
	return nil
}

func (a *app) toggleHangul() {
	if f := a.field(); f != nil {
		f.ToggleHangul()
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
		if t == &a.command && strings.TrimSpace(a.command.String()) == "" {
			a.pasteText(ev.Text) // 명령이 비어 있으면 여러 줄은 결과 칸으로
			return true
		}
		a.fail("입력칸에는 한 줄만 붙여 넣을 수 있습니다. 명령을 비우면 결과 칸에 여러 줄을 붙여 넣을 수 있습니다")
		return true
	}
	t.Commit()
	t.insertRunes([]rune(strings.ReplaceAll(s, "\t", " ")))
	return true
}

func (a *app) key(ev Event) {
	if f := a.field(); f != nil && a.typeKey(f, ev) {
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
	case fCommand:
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
	if k, ok := jamoKey[ev.R]; ok {
		return k // 한글 입력 상태에서 누른 R·A·Q (ㄱ·ㅁ·ㅂ) 도 같은 키로
	}
	return ev.R
}

// jamoKey maps a jamo that a Hangul input method sends back to the English key (ㄱ, ㄲ → r).
var jamoKey = func() map[rune]rune {
	m := map[rune]rune{}
	for k, j := range hanKeys {
		if k >= 'A' && k <= 'Z' {
			k += 'a' - 'A'
		}
		m[j] = k
	}
	return m
}()

func (a *app) tryQuit() {
	if a.run != nil {
		a.fail("실행 중입니다. Esc 로 멈춘 뒤 종료하십시오")
		return
	}
	a.quit = true
}

// pickAndQuit ends the program. main puts the text on the shell command line after the terminal is normal again.
func (a *app) pickAndQuit(text string, pasted bool) {
	if a.run != nil {
		a.tryQuit()
		return
	}
	a.picked, a.pasted, a.quit = text, pasted, true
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
