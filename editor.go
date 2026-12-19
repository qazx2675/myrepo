// editor.go - small multi-line editor for the direct edit of one loop. Each line is a TextField.
package main

import "strings"

type Editor struct {
	lines  []*TextField
	row    int
	top    int
	korean bool
}

// rawField makes a field that keeps tabs, unlike TextField.SetText.
func rawField(s string, korean bool) *TextField {
	return &TextField{text: []rune(s), korean: korean}
}

func (e *Editor) SetText(s string) {
	e.lines, e.row, e.top = nil, 0, 0
	for _, l := range strings.Split(s, "\n") {
		e.lines = append(e.lines, rawField(l, e.korean))
	}
}

func (e *Editor) String() string {
	out := make([]string, len(e.lines))
	for i, l := range e.lines {
		out[i] = l.String()
	}
	return strings.Join(out, "\n")
}

func (e *Editor) cur() *TextField { return e.lines[e.row] }

func (e *Editor) ToggleHangul() {
	e.korean = !e.korean
	for _, l := range e.lines {
		l.SetHangul(e.korean)
	}
}

// moveTo goes to a line and keeps the column.
func (e *Editor) moveTo(row int) {
	e.cur().Commit()
	col := e.cur().cur
	e.row = clamp(row, 0, len(e.lines)-1)
	e.cur().cur = clamp(col, 0, len(e.cur().text))
}

func (e *Editor) newline() {
	l := e.cur()
	l.Commit()
	next := rawField(string(l.text[l.cur:]), e.korean)
	l.text = l.text[:l.cur:l.cur]
	rest := append([]*TextField{next}, e.lines[e.row+1:]...)
	e.lines = append(e.lines[:e.row+1:e.row+1], rest...)
	e.row++
}

// join puts line row+1 at the end of line row.
func (e *Editor) join(row int) {
	if row < 0 || row+1 >= len(e.lines) {
		return
	}
	a, b := e.lines[row], e.lines[row+1]
	a.Commit()
	b.Commit()
	a.cur = len(a.text)
	a.text = append(a.text[:a.cur:a.cur], b.text...)
	e.lines = append(e.lines[:row+1], e.lines[row+2:]...)
	e.row = row
}

// Key handles one key. It returns false if the key is not for the editor.
func (e *Editor) Key(ev Event) bool {
	l := e.cur()
	switch ev.Kind {
	case evEnter:
		e.newline()
	case evUp:
		e.moveTo(e.row - 1)
	case evDown:
		e.moveTo(e.row + 1)
	case evPgUp:
		e.moveTo(e.row - 8)
	case evPgDn:
		e.moveTo(e.row + 8)
	case evTab:
		l.Commit()
		l.insertRunes([]rune("  "))
	case evBackspace:
		if l.cur == 0 && !l.Composing() {
			e.join(e.row - 1)
		} else {
			l.Backspace()
		}
	case evDelete:
		l.Commit()
		if l.cur == len(l.text) {
			e.join(e.row)
		} else {
			l.Delete()
		}
	case evPaste:
		for i, part := range strings.Split(ev.Text, "\n") {
			if i > 0 {
				e.newline()
			}
			e.cur().Commit()
			e.cur().insertRunes([]rune(part))
		}
	default:
		return fieldKey(l, ev)
	}
	return true
}
