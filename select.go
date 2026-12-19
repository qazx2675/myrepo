// select.go - makes selections from a drag (or from the keyboard) and returns the selected text.
package main

import (
	"sort"
	"strings"
)

// Pos is a cell in the text of a Doc, not on the screen. Both ends of a drag are part of the selection.
type Pos struct{ Line, Col int }

// dragShape returns the shape of a plain drag: part of a line, or a column block over lines.
func dragShape(a, b Pos) Shape {
	if a.Line == b.Line {
		return ShapePart
	}
	return ShapeColumn
}

// buildSelection makes a selection from the start and the end of a drag, in any direction.
// ShapePart uses the line of a. ShapeLines ignores the columns and keeps blank lines as empty areas,
// so the line range stays complete. In other shapes, lines without text in the block are left out.
func buildSelection(d Doc, shape Shape, a, b Pos) Selection {
	if shape == ShapePart {
		b.Line = a.Line
	}
	top, bottom, left, right := a.Line, b.Line, a.Col, b.Col
	if top > bottom {
		top, bottom = bottom, top
	}
	if left > right {
		left, right = right, left
	}
	if top < 0 {
		top = 0
	}
	if bottom >= len(d.Lines) {
		bottom = len(d.Lines) - 1
	}
	sel := Selection{Shape: shape}
	for n := top; n <= bottom; n++ {
		if shape == ShapeLines {
			sel.Areas = append(sel.Areas, Area{n, 0, len(d.Lines[n])})
			continue
		}
		if start, end := d.ByteRange(n, left, right+1); end > start {
			sel.Areas = append(sel.Areas, Area{n, start, end})
		}
	}
	return sel
}

// addSelection adds a second drag to a selection (the A key). Areas that touch become one area.
func addSelection(old, add Selection) Selection {
	if len(old.Areas) == 0 {
		return add
	}
	if len(add.Areas) == 0 {
		return old
	}
	all := append(append([]Area(nil), old.Areas...), add.Areas...)
	sort.Slice(all, func(i, j int) bool {
		if all[i].Line != all[j].Line {
			return all[i].Line < all[j].Line
		}
		return all[i].Start < all[j].Start
	})
	out := all[:1]
	for _, a := range all[1:] {
		last := &out[len(out)-1]
		if a.Line == last.Line && a.Start <= last.End {
			if a.End > last.End {
				last.End = a.End
			}
			continue
		}
		out = append(out, a)
	}
	return Selection{Shape: ShapeAreas, Areas: out}
}

// selectionText returns the selected text without a final newline. One space joins areas in the same
// line. Areas in different lines are on different output lines.
func selectionText(c Capture, s Selection) string {
	var sb strings.Builder
	for i, a := range s.Areas {
		if i > 0 {
			if a.Line == s.Areas[i-1].Line {
				sb.WriteByte(' ')
			} else {
				sb.WriteByte('\n')
			}
		}
		if a.Line >= 0 && a.Line < len(c.Lines) && a.Start >= 0 && a.Start <= a.End && a.End <= len(c.Lines[a.Line]) {
			sb.WriteString(c.Lines[a.Line][a.Start:a.End])
		}
	}
	return sb.String()
}

// selectionBlank reports a selection without visible text: the screen shows a message and no command.
func selectionBlank(c Capture, s Selection) bool {
	return strings.TrimSpace(selectionText(c, s)) == ""
}
