// screen.go - frame buffer with line diff (plan 9 rules 3, 4, 6 and the MN_FRAME_MARK marker).
// A frame is exactly h lines. Draw compares each line with the line on screen and sends only the
// changed lines (cursor move + line + SGR reset + clear to end of line) in one Write.
package main

import (
	"io"
	"strconv"
)

// Screen keeps the lines on screen and writes the difference to Out.
type Screen struct {
	Out    io.Writer
	Mark   bool // MN_FRAME_MARK=1: append ESC]9999;<n>BEL to every Draw
	Frames int  // marker counter (number of Draw calls with Mark)

	last  []string
	w, h  int
	valid bool
	buf   []byte
}

// Invalidate makes the next Draw a full redraw (SIGWINCH).
func (s *Screen) Invalidate() { s.valid = false }

// Draw sends the lines that differ from the screen in one Write and returns the byte count.
// A size change or Invalidate gives a full redraw. With nothing changed and Mark off it writes nothing.
func (s *Screen) Draw(lines []string, w, h int) (int, error) {
	full := !s.valid || w != s.w || h != s.h
	buf := s.buf[:0]
	if full {
		buf = append(buf, "\x1b[H\x1b[2J"...)
	}
	for y, l := range lines {
		if full {
			if l == "" {
				continue // the screen is clear already
			}
		} else if y < len(s.last) && s.last[y] == l {
			continue
		}
		buf = append(buf, "\x1b["...)
		buf = strconv.AppendInt(buf, int64(y+1), 10)
		buf = append(buf, ";1H"...)
		buf = append(buf, l...)
		buf = append(buf, "\x1b[0m\x1b[K"...)
	}
	if s.Mark {
		s.Frames++
		buf = append(buf, "\x1b]9999;"...)
		buf = strconv.AppendInt(buf, int64(s.Frames), 10)
		buf = append(buf, '\a')
	}
	s.buf = buf
	s.last = lines
	s.w, s.h, s.valid = w, h, true
	if len(buf) == 0 {
		return 0, nil
	}
	return s.Out.Write(buf)
}

// lineB builds one screen line from styled segments within max display columns.
// Every line ends with an SGR reset, so a line never depends on the line before it.
type lineB struct {
	b     []byte
	used  int
	max   int
	reset string // "\x1b[0m", or "\x1b[0;7m" inside a selected (reverse) line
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
	l.b = make([]byte, 0, 64)
	if selected {
		l.reset = sgrRevBase
		l.b = append(l.b, sgrReverse...)
	}
	return l
}

// add writes text (already clean) in style; w is the display width of text, or -1 to compute it.
// Text that does not fit is cut with "…".
func (l *lineB) add(style, text string, w int) {
	rem := l.max - l.used
	if rem <= 0 || text == "" {
		return
	}
	if w < 0 {
		w = strWidth(text)
	}
	if w > rem {
		text = truncW(text, rem)
		w = strWidth(text)
	}
	if style != "" {
		l.b = append(l.b, style...)
	}
	l.b = append(l.b, text...)
	if style != "" {
		l.b = append(l.b, l.reset...)
	}
	l.used += w
}

// addLim is add with the text cut to at most lim columns.
func (l *lineB) addLim(style, text string, w, lim int) {
	if lim <= 0 {
		return
	}
	if w < 0 {
		w = strWidth(text)
	}
	if w > lim {
		text = truncW(text, lim)
		w = strWidth(text)
	}
	l.add(style, text, w)
}

// spaces adds n spaces (cut at max).
func (l *lineB) spaces(n int) {
	if rem := l.max - l.used; n > rem {
		n = rem
	}
	for i := 0; i < n; i++ {
		l.b = append(l.b, ' ')
	}
	if n > 0 {
		l.used += n
	}
}

// padTo adds spaces up to column c.
func (l *lineB) padTo(c int) { l.spaces(c - l.used) }

func (l *lineB) String() string {
	if l.reset != sgrReset {
		l.b = append(l.b, sgrReset...)
	}
	return string(l.b)
}
