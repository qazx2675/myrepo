// screen.go - terminal open and restore, event channel, frame buffer with line diff, styled line builder.
// Screen and lineB are based on toolhub screen.go.
package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
)

const (
	enterSeq = "\x1b[?1049h\x1b[?2004h\x1b[?25l"
	mouseOn  = "\x1b[?1002h\x1b[?1006h" // 1002: press, release, and movement while a button is down
	leaveSeq = "\x1b[?1006l\x1b[?1002l\x1b[?2004l\x1b[0m\x1b[?25h\x1b[?1049l"
)

type waitResult int

const (
	waitReady waitResult = iota
	waitTimeout
	waitStop
)

// Term is the open terminal. Only one goroutine may call Suspend, Resume and Close.
// Use "defer t.Close()" in the main goroutine (it also restores the terminal on a panic there), and
// "defer t.Guard()" in each other goroutine.
type Term struct {
	in, out *os.File
	mouse   bool
	events  chan Event
	winch   chan os.Signal
	sig     chan os.Signal
	unstop  func()

	mu      sync.Mutex
	restore func() // not nil while the terminal is in raw mode

	wake *os.File // closing it stops the reader
	stop chan struct{}
	wg   sync.WaitGroup
}

// openTerm starts the full-screen mode. mouse = false keeps the mouse for the terminal program.
func openTerm(in, out *os.File, mouse bool) (*Term, error) {
	t := &Term{in: in, out: out, mouse: mouse,
		events: make(chan Event, 256), winch: make(chan os.Signal, 1), sig: make(chan os.Signal, 4)}
	signal.Notify(t.sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	notifyResize(t.winch)
	t.unstop = ignoreSuspend()
	if err := t.Resume(); err != nil {
		t.Close()
		return nil, err
	}
	return t, nil
}

// Events returns the channel of input events. It stays open after Suspend and Close.
func (t *Term) Events() <-chan Event { return t.events }

// Size returns the columns and rows.
func (t *Term) Size() (int, int) { return ttySize(t.out) }

// Write sends bytes to the terminal, so a Term can be Screen.Out.
func (t *Term) Write(b []byte) (int, error) { return t.out.Write(b) }

// Resume starts the full-screen mode again after Suspend. The caller must draw a full frame.
func (t *Term) Resume() error {
	r, w, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("터미널을 준비하지 못했습니다: %v", err)
	}
	restore, err := makeRaw(t.in)
	if err != nil {
		r.Close()
		w.Close()
		return fmt.Errorf("터미널이 아니거나 터미널 설정을 바꾸지 못했습니다: %v", err)
	}
	t.mu.Lock()
	t.restore = restore
	seq := enterSeq
	if t.mouse {
		seq += mouseOn
	}
	_, _ = io.WriteString(t.out, seq)
	t.mu.Unlock()
	t.dropInterrupts()
	t.wake, t.stop = w, make(chan struct{})
	t.wg.Add(2)
	go t.readLoop(r, t.stop)
	go t.signalLoop(t.stop)
	return nil
}

// Suspend gives the terminal back in its normal mode, for example to run gossh with a y/N question.
// cmdpick reads no input until Resume. Events that nobody read are discarded.
func (t *Term) Suspend() {
	if t.wake == nil {
		return
	}
	close(t.stop)
	t.wake.Close()
	t.wake = nil
	t.wg.Wait()
	t.leave()
	for {
		select {
		case <-t.events:
		default:
			return
		}
	}
}

// dropInterrupts discards Ctrl+C signals that arrived during Suspend. They were for the other program.
func (t *Term) dropInterrupts() {
	var keep []os.Signal
	for {
		select {
		case s := <-t.sig:
			if s != os.Interrupt {
				keep = append(keep, s)
			}
			continue
		default:
		}
		break
	}
	for _, s := range keep {
		select {
		case t.sig <- s:
		default:
		}
	}
}

// Close restores the terminal. A second call does nothing.
func (t *Term) Close() {
	t.Suspend()
	signal.Stop(t.winch)
	signal.Stop(t.sig)
	if t.unstop != nil {
		t.unstop()
		t.unstop = nil
	}
}

// Guard restores the terminal when the goroutine panics, then panics again. Use it only with defer.
func (t *Term) Guard() {
	if r := recover(); r != nil {
		t.leave()
		panic(r)
	}
}

func (t *Term) leave() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.restore != nil {
		_, _ = io.WriteString(t.out, leaveSeq)
		t.restore()
		t.restore = nil
	}
}

func (t *Term) send(ev Event, stop <-chan struct{}) bool {
	select {
	case t.events <- ev:
		return true
	case <-stop:
		return false
	}
}

func (t *Term) readLoop(wake *os.File, stop <-chan struct{}) {
	defer t.wg.Done()
	defer t.Guard()
	defer wake.Close()
	var p inputParser
	buf := make([]byte, 4096)
	inFd, wakeFd := t.in.Fd(), wake.Fd()
	for {
		var evs []Event
		switch waitInput(inFd, wakeFd, p.Wait()) {
		case waitStop:
			return
		case waitTimeout:
			evs = p.Flush()
		case waitReady:
			n, err := t.in.Read(buf)
			evs = p.Feed(buf[:n])
			if err != nil {
				evs = append(evs, Event{Kind: evEOF})
			}
		}
		for _, ev := range evs {
			if !t.send(ev, stop) || ev.Kind == evEOF {
				return
			}
		}
	}
}

func (t *Term) signalLoop(stop <-chan struct{}) {
	defer t.wg.Done()
	defer t.Guard()
	for {
		ev := Event{Kind: evResize}
		select {
		case <-stop:
			return
		case <-t.winch:
		case s := <-t.sig:
			ev.Kind = evSignal
			if n, ok := s.(syscall.Signal); ok {
				ev.N = int(n)
			}
		}
		if !t.send(ev, stop) {
			return
		}
	}
}

// Screen keeps the lines on screen and writes only the changed lines to Out.
type Screen struct {
	Out io.Writer

	last  []string
	w, h  int
	valid bool
	buf   []byte
}

// Invalidate makes the next Draw a full redraw (after evResize or Resume).
func (s *Screen) Invalidate() { s.valid = false }

// Draw shows a frame in one Write. lines must have exactly h lines of at most w cells, each with its
// own SGR reset at the end (lineB does this). The line is cleared before the text, not after it: after a
// character in the last column, a clear to the end of the line would remove that character.
func (s *Screen) Draw(lines []string, w, h int) error {
	full := !s.valid || w != s.w || h != s.h || len(lines) != len(s.last)
	buf := s.buf[:0]
	if full {
		buf = append(buf, "\x1b[0m\x1b[H\x1b[2J"...)
	}
	for y, l := range lines {
		if full && l == "" || !full && s.last[y] == l {
			continue
		}
		buf = append(buf, "\x1b["...)
		buf = strconv.AppendInt(buf, int64(y+1), 10)
		buf = append(buf, ";1H\x1b[0m\x1b[K"...)
		buf = append(buf, l...)
	}
	s.buf = buf
	s.last = append(s.last[:0], lines...)
	s.w, s.h, s.valid = w, h, true
	if len(buf) == 0 {
		return nil
	}
	_, err := s.Out.Write(buf)
	return err
}

// lineB builds one screen line from styled segments within max display columns.
type lineB struct {
	b     []byte
	used  int
	max   int
	reset string // sgrReset, or sgrRevBase inside a selected (reverse) line
}

const (
	sgrReset   = "\x1b[0m"
	sgrReverse = "\x1b[7m"
	sgrRevBase = "\x1b[0;7m"
)

func newLine(max int, selected bool) lineB {
	l := lineB{max: max, reset: sgrReset}
	if max < 0 {
		l.max = 0
	}
	if selected {
		l.reset = sgrRevBase
		l.b = append(l.b, sgrReverse...)
	}
	return l
}

// add writes text in style ("" = none). Control characters are replaced. Text that does not fit is cut with "…".
func (l *lineB) add(style, text string) {
	text = truncW(cleanText(text), l.max-l.used)
	l.addStyled(style, text, strWidth(text))
}

// addPad is add in a field of exactly w columns: the text is cut or filled with spaces in style.
func (l *lineB) addPad(style, text string, w int) {
	if rem := l.max - l.used; w > rem {
		w = rem
	}
	l.addStyled(style, padR(text, w), w)
}

// addStyled writes text that can contain SGR codes and is exactly w columns wide, such as Doc.Render.
// Text that does not fit is left out.
func (l *lineB) addStyled(style, text string, w int) {
	if text == "" || l.used+w > l.max {
		return
	}
	l.b = append(l.b, style...)
	l.b = append(l.b, text...)
	if style != "" {
		l.b = append(l.b, l.reset...)
	}
	l.used += w
}

// padTo adds spaces up to column c (at most max).
func (l *lineB) padTo(c int) {
	if c > l.max {
		c = l.max
	}
	for l.used < c {
		l.b = append(l.b, ' ')
		l.used++
	}
}

func (l *lineB) String() string { return string(l.b) + sgrReset }
