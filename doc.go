// doc.go - maps screen cells to byte offsets in Capture.Lines, and draws a window of a line.
// Columns are 0-based cells from the start of the line: the caller removes the line-number area and
// adds the scroll position. Mapping and drawing use the same cells, so they always agree.
package main

import (
	"strings"
	"unicode/utf8"
)

const tabWidth = 8

// cell is one character with the zero-width characters after it.
type cell struct {
	off, size int // bytes in the line
	col, w    int // screen cells
}

// cellAt reads the cell at byte off, which starts at column col. An invalid byte is one cell.
func cellAt(s string, off, col int) cell {
	r, n := utf8.DecodeRuneInString(s[off:])
	c := cell{off: off, size: n, col: col, w: runeWidth(r)}
	if r == '\t' {
		c.w = tabWidth - col%tabWidth
	}
	for off+c.size < len(s) {
		r, n := utf8.DecodeRuneInString(s[off+c.size:])
		if r == '\t' || runeWidth(r) != 0 {
			break
		}
		c.size += n
	}
	return c
}

// eachCell calls f for the cells of s from the left until f returns false.
func eachCell(s string, f func(cell) bool) {
	for off, col := 0, 0; off < len(s); {
		c := cellAt(s, off, col)
		if !f(c) {
			return
		}
		off += c.size
		col += c.w
	}
}

// Doc is the captured text as the screen shows it.
type Doc struct{ Lines []string }

func newDoc(c Capture) Doc { return Doc{Lines: c.Lines} }

func (d Doc) line(n int) string {
	if n < 0 || n >= len(d.Lines) {
		return ""
	}
	return d.Lines[n]
}

// Width returns the number of cells of a line.
func (d Doc) Width(line int) int {
	w := 0
	eachCell(d.line(line), func(c cell) bool { w = c.col + c.w; return true })
	return w
}

// CellAt returns the first column and the width of the character at col. ok is false after the line end.
// For the keyboard cursor: right = start + w, left = CellAt(start - 1).
func (d Doc) CellAt(line, col int) (start, w int, ok bool) {
	eachCell(d.line(line), func(c cell) bool {
		if col >= c.col && col < c.col+c.w {
			start, w, ok = c.col, c.w, true
		}
		return !ok && c.col <= col
	})
	return start, w, ok
}

// ByteRange returns the bytes of all characters that have a cell in columns from <= col < to.
// start == end means that the line has no text there.
func (d Doc) ByteRange(line, from, to int) (start, end int) {
	found := false
	eachCell(d.line(line), func(c cell) bool {
		if c.col >= to {
			return false
		}
		if c.col+c.w > from {
			if !found {
				start, found = c.off, true
			}
			end = c.off + c.size
		}
		return true
	})
	return start, end
}

// CellRange returns the columns from <= col < to of the bytes start <= off < end.
func (d Doc) CellRange(line, start, end int) (from, to int) {
	found := false
	eachCell(d.line(line), func(c cell) bool {
		if c.off >= end {
			return false
		}
		if c.off+c.size > start {
			if !found {
				from, found = c.col, true
			}
			to = c.col + c.w
		}
		return true
	})
	return from, to
}

// Render draws columns from <= col < from+width of a line in exactly width cells. Characters inside
// marks have the SGR style mark, others have the style normal ("" = none). A tab, or a wide character
// that the window cuts, becomes spaces.
func (d Doc) Render(line, from, width int, marks []Area, normal, mark string) string {
	s := d.line(line)
	var sb strings.Builder
	style, used := "", 0
	set := func(want string) {
		if want != style {
			sb.WriteString(sgrReset)
			sb.WriteString(want)
			style = want
		}
	}
	eachCell(s, func(c cell) bool {
		lo, hi := c.col, c.col+c.w
		if lo >= from+width {
			return false
		}
		if hi <= from {
			return true
		}
		want := normal
		for _, a := range marks {
			if a.Line == line && c.off >= a.Start && c.off < a.End {
				want = mark
			}
		}
		set(want)
		if lo < from {
			lo = from
		}
		if hi > from+width {
			hi = from + width
		}
		text := s[c.off : c.off+c.size]
		r, _ := utf8.DecodeRuneInString(text)
		switch {
		case r == '\t' || hi-lo < c.w:
			sb.WriteString(strings.Repeat(" ", hi-lo))
		case r == utf8.RuneError:
			sb.WriteByte('?')
		default:
			sb.WriteString(cleanText(text))
		}
		used += hi - lo
		return true
	})
	if used < width {
		set(normal)
		sb.WriteString(strings.Repeat(" ", width-used))
	}
	set("")
	return sb.String()
}
