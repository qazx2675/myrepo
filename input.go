// input.go - terminal bytes -> key, mouse and paste events. Based on toolhub input.go.
// An incomplete escape sequence or UTF-8 rune at the end of a read is joined with the next read.
// A lone ESC becomes the Esc key only after escWait without more bytes.
package main

import (
	"bytes"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	escWait    = 25 * time.Millisecond
	pasteWait  = time.Second // a paste without its end marker ends after this silence
	maxPending = 64          // cap of an incomplete sequence, so that garbage cannot block the parser
	maxPaste   = 1 << 20
)

type evKind int

const (
	evNone evKind = iota
	evRune
	evEnter
	evEsc
	evBackspace
	evDelete
	evTab
	evBackTab // Shift+Tab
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
	evFn     // function key F2..F9 (Event.N)
	evCtrl   // Ctrl+letter (Event.R = 'a'..'z') or Ctrl+Space (Event.R = ' ')
	evPaste  // pasted text (Event.Text); can contain '\n' and '\t'
	evResize // the window size changed: call Term.Size, Screen.Invalidate and draw again
	evSignal // SIGINT, SIGTERM or SIGHUP from outside (Event.N = signal number): close and exit
	evEOF    // the terminal is gone: close and exit

	evPasteBegin // internal: the parser never returns it
)

// Event is one key, mouse or terminal event.
type Event struct {
	Kind  evKind
	R     rune     // evRune, evCtrl
	N     int      // evFn, evSignal
	Text  string   // evPaste
	Mouse MouseEvt // evMouse
}

var pasteEnd = []byte("\x1b[201~")

// inputParser turns terminal bytes into events. It keeps an incomplete tail between reads.
type inputParser struct {
	pend    []byte
	inPaste bool
	paste   []byte
}

// Feed adds one read and returns every complete event.
func (p *inputParser) Feed(b []byte) []Event {
	data := append(p.pend, b...)
	p.pend = nil
	var out []Event
	for len(data) > 0 {
		if p.inPaste {
			ev, rest, done := p.feedPaste(data)
			if !done {
				break
			}
			out = append(out, ev)
			data = rest
			continue
		}
		ev, n := parseOne(data)
		if n == 0 {
			if len(data) > maxPending {
				data = data[1:]
				continue
			}
			p.pend = append([]byte(nil), data...)
			break
		}
		data = data[n:]
		switch ev.Kind {
		case evNone:
		case evPasteBegin:
			p.inPaste = true
		default:
			out = append(out, ev)
		}
	}
	return out
}

// feedPaste collects pasted bytes until the end marker, which can be split over reads.
func (p *inputParser) feedPaste(data []byte) (ev Event, rest []byte, done bool) {
	from := len(p.paste) - len(pasteEnd)
	if from < 0 {
		from = 0
	}
	p.paste = append(p.paste, data...)
	i := bytes.Index(p.paste[from:], pasteEnd)
	if i < 0 {
		if over := len(p.paste) - maxPaste; over > 0 { // drop text over the cap, keep a possible split marker
			tail := append([]byte(nil), p.paste[len(p.paste)-len(pasteEnd):]...)
			p.paste = append(p.paste[:maxPaste-len(pasteEnd)], tail...)
		}
		return Event{}, nil, false
	}
	i += from
	rest = append([]byte(nil), p.paste[i+len(pasteEnd):]...)
	p.paste = p.paste[:i]
	return p.endPaste(), rest, true
}

func (p *inputParser) endPaste() Event {
	s := strings.ToValidUTF8(string(p.paste), "")
	p.inPaste, p.paste = false, nil
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if isControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	return Event{Kind: evPaste, Text: s}
}

// Wait returns how long the reader waits for more bytes before it calls Flush (< 0: no limit).
func (p *inputParser) Wait() time.Duration {
	switch {
	case p.inPaste:
		return pasteWait
	case len(p.pend) == 1 && p.pend[0] == 0x1b:
		return escWait
	}
	return -1
}

// Flush ends the wait: a lone ESC becomes the Esc key, and a paste without an end marker ends.
func (p *inputParser) Flush() []Event {
	switch {
	case p.inPaste:
		return []Event{p.endPaste()}
	case len(p.pend) == 1 && p.pend[0] == 0x1b:
		p.pend = nil
		return []Event{{Kind: evEsc}}
	}
	return nil
}

// parseOne parses one event at the start of b. n == 0 means b is an incomplete event.
// n > 0 with Kind evNone means n bytes were skipped.
func parseOne(b []byte) (Event, int) {
	c := b[0]
	switch {
	case c == 0x1b:
		if len(b) == 1 {
			return Event{}, 0
		}
		switch b[1] {
		case '[':
			return parseCSI(b)
		case 'O':
			if len(b) < 3 {
				return Event{}, 0
			}
			if b[2] >= 'Q' && b[2] <= 'S' { // F2..F4
				return Event{Kind: evFn, N: int(b[2]-'Q') + 2}, 3
			}
			return Event{Kind: cursorKey(b[2])}, 3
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
		return Event{Kind: evCtrl, R: ' '}, 1
	case c <= 0x1a:
		return Event{Kind: evCtrl, R: rune('a' + c - 1)}, 1
	case c >= 0x20 && c < 0x7f:
		return Event{Kind: evRune, R: rune(c)}, 1
	case c >= 0x80:
		if !utf8.FullRune(b) {
			return Event{}, 0
		}
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError || isControl(r) {
			return Event{}, n
		}
		return Event{Kind: evRune, R: r}, n
	}
	return Event{}, 1 // other control byte: ignore
}

// csiKey maps the number in ESC [ n ~ to a key.
var csiKey = map[string]Event{
	"1": {Kind: evHome}, "7": {Kind: evHome},
	"4": {Kind: evEnd}, "8": {Kind: evEnd},
	"3": {Kind: evDelete}, "5": {Kind: evPgUp}, "6": {Kind: evPgDn},
	"12": {Kind: evFn, N: 2}, "13": {Kind: evFn, N: 3}, "14": {Kind: evFn, N: 4}, "15": {Kind: evFn, N: 5},
	"17": {Kind: evFn, N: 6}, "18": {Kind: evFn, N: 7}, "19": {Kind: evFn, N: 8}, "20": {Kind: evFn, N: 9},
	"200": {Kind: evPasteBegin},
}

func cursorKey(c byte) evKind {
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
		if b[3] >= 'B' && b[3] <= 'E' {
			return Event{Kind: evFn, N: int(b[3]-'A') + 1}, 4
		}
		return Event{}, 4
	}
	if len(b) >= 3 && b[2] == 'M' { // old mouse format: skip its 3 data bytes, they are not keys
		if len(b) < 6 {
			return Event{}, 0
		}
		return Event{}, 6
	}
	j := 2
	for j < len(b) && b[j] >= 0x20 && b[j] < 0x40 {
		j++
	}
	if j >= len(b) {
		return Event{}, 0
	}
	if b[j] < 0x20 || b[j] > 0x7e { // broken sequence: skip it, keep the byte that broke it
		return Event{}, j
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
	case 'Z':
		return Event{Kind: evBackTab}, n
	case 'Q', 'S': // F2, F4 with a modifier (ESC [ 1 ; 2 Q)
		return Event{Kind: evFn, N: int(fin-'Q') + 2}, n
	case '~':
		key := string(params)
		if k := strings.IndexByte(key, ';'); k >= 0 { // a modifier does not change the key
			key = key[:k]
		}
		return csiKey[key], n
	}
	return Event{Kind: cursorKey(fin)}, n
}
