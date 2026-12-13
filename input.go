// input.go - terminal bytes -> key and mouse events.
// Based on pm_monitor parseKeys, with one change (plan 9 rule 8): an incomplete escape sequence or
// UTF-8 rune at the end of a read is kept and joined with the next read, not dropped. A lone ESC at
// the end of a read waits for the 25 ms timer of the loop (FlushEsc) before it becomes the Esc key.
package main

import (
	"time"
	"unicode/utf8"
)

// escWait is the only timer of the TUI: the wait after a lone ESC (plan 9 rule 8).
const escWait = 25 * time.Millisecond

// maxPending caps the kept bytes so garbage cannot wedge the parser.
const maxPending = 64

type evKind int

const (
	evNone evKind = iota
	evRune
	evEnter
	evEsc
	evBackspace
	evTab
	evUp
	evDown
	evLeft
	evRight
	evPgUp
	evPgDn
	evHome
	evEnd
	evCtrlC
	evMouse
	evEOF
	evFn   // function key F2..F9 (Event.N); F1 and other function keys are dropped
	evCtrl // Ctrl+letter (Event.R = 'a'..'z') or Ctrl+Space (Event.R = ' ')
)

// Event is one key or mouse event.
type Event struct {
	Kind  evKind
	R     rune     // evRune, evCtrl
	N     int      // evFn: 2..9
	Mouse MouseEvt // evMouse
}

// inputParser turns terminal bytes into events. It keeps an incomplete tail between reads.
type inputParser struct {
	pend []byte
}

// Feed adds one read and returns every complete event. An incomplete tail stays pending.
func (p *inputParser) Feed(b []byte) []Event {
	var data []byte
	if len(p.pend) > 0 {
		data = append(p.pend, b...)
		p.pend = nil
	} else {
		data = b
	}
	var out []Event
	i := 0
	for i < len(data) {
		ev, n := parseOne(data[i:])
		if n == 0 { // incomplete: keep the tail for the next read
			if len(data)-i > maxPending {
				i++ // garbage: drop one byte and go on
				continue
			}
			p.pend = append([]byte(nil), data[i:]...)
			break
		}
		if ev.Kind != evNone {
			out = append(out, ev)
		}
		i += n
	}
	return out
}

// PendingLoneEsc reports whether the kept tail is exactly one ESC (the 25 ms timer case).
func (p *inputParser) PendingLoneEsc() bool { return len(p.pend) == 1 && p.pend[0] == 0x1b }

// Pending reports whether any bytes are kept.
func (p *inputParser) Pending() bool { return len(p.pend) > 0 }

// FlushEsc is called when the 25 ms timer fires: a kept lone ESC becomes the Esc key.
func (p *inputParser) FlushEsc() []Event {
	if !p.PendingLoneEsc() {
		return nil
	}
	p.pend = nil
	return []Event{{Kind: evEsc}}
}

// parseOne parses one event at the start of b. n == 0 means b is an incomplete event.
// n > 0 with Kind evNone means n bytes were skipped.
func parseOne(b []byte) (Event, int) {
	c := b[0]
	switch {
	case c == 0x1b:
		if len(b) == 1 {
			return Event{}, 0 // lone ESC: wait for more bytes or the timer
		}
		switch b[1] {
		case '[':
			return parseCSI(b)
		case 'O':
			if len(b) < 3 {
				return Event{}, 0
			}
			if f := ss3Fn(b[2]); f > 0 {
				return Event{Kind: evFn, N: f}, 3
			}
			return Event{Kind: ss3Key(b[2])}, 3
		}
		return Event{Kind: evEsc}, 1 // ESC + other byte: Esc, then the byte on its own
	case c == '\r' || c == '\n':
		return Event{Kind: evEnter}, 1
	case c == '\t':
		return Event{Kind: evTab}, 1
	case c == 3:
		return Event{Kind: evCtrlC}, 1
	case c == 0x7f || c == 0x08:
		return Event{Kind: evBackspace}, 1
	case c == 0:
		return Event{Kind: evCtrl, R: ' '}, 1 // Ctrl+Space sends NUL
	case c <= 0x1a:
		return Event{Kind: evCtrl, R: rune('a' + c - 1)}, 1 // 3, 8, 9, 10, 13 are handled above
	case c >= 0x20 && c < 0x7f:
		return Event{Kind: evRune, R: rune(c)}, 1
	case c >= 0x80:
		if !utf8.FullRune(b) {
			return Event{}, 0
		}
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError {
			return Event{}, n
		}
		return Event{Kind: evRune, R: r}, n
	}
	return Event{}, 1 // other control byte: ignore
}

// ss3Fn maps ESC O Q/R/S (F2..F4) to 2..4. F1 (ESC O P) and other bytes give 0.
func ss3Fn(c byte) int {
	switch c {
	case 'Q':
		return 2
	case 'R':
		return 3
	case 'S':
		return 4
	}
	return 0
}

// csiFn maps the ESC [ n ~ codes of F2..F9 to 2..9.
var csiFn = map[string]int{"12": 2, "13": 3, "14": 4, "15": 5, "17": 6, "18": 7, "19": 8, "20": 9}

func ss3Key(c byte) evKind {
	switch c {
	case 'A':
		return evUp
	case 'B':
		return evDown
	case 'C':
		return evRight
	case 'D':
		return evLeft
	case 'H':
		return evHome
	case 'F':
		return evEnd
	}
	return evNone
}

// parseCSI parses ESC [ params final. b starts with ESC [.
func parseCSI(b []byte) (Event, int) {
	if len(b) >= 3 && b[2] == '[' { // Linux console and PuTTY "Linux" mode: F1..F5 = ESC [ [ A..E
		if len(b) < 4 {
			return Event{}, 0
		}
		if b[3] >= 'B' && b[3] <= 'E' { // F1 (A) is dropped like the other F1 forms
			return Event{Kind: evFn, N: int(b[3]-'A') + 1}, 4
		}
		return Event{}, 4
	}
	j := 2
	for j < len(b) && (b[j] < 0x40 || b[j] > 0x7e) {
		j++
	}
	if j >= len(b) {
		return Event{}, 0
	}
	n := j + 1
	params := b[2:j]
	fin := b[j]
	if len(params) > 0 && params[0] == '<' {
		if m, ok := parseSGRMouse(params[1:], fin); ok {
			return Event{Kind: evMouse, Mouse: m}, n
		}
		return Event{}, n
	}
	switch fin {
	case 'A':
		return Event{Kind: evUp}, n
	case 'B':
		return Event{Kind: evDown}, n
	case 'C':
		return Event{Kind: evRight}, n
	case 'D':
		return Event{Kind: evLeft}, n
	case 'H':
		return Event{Kind: evHome}, n
	case 'F':
		return Event{Kind: evEnd}, n
	case 'Z':
		return Event{Kind: evTab}, n // Shift+Tab: same as Tab (two main tabs)
	case '~':
		switch string(params) {
		case "1", "7":
			return Event{Kind: evHome}, n
		case "4", "8":
			return Event{Kind: evEnd}, n
		case "5":
			return Event{Kind: evPgUp}, n
		case "6":
			return Event{Kind: evPgDn}, n
		}
		if f := csiFn[string(params)]; f > 0 {
			return Event{Kind: evFn, N: f}, n
		}
	}
	return Event{}, n
}
