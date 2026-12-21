// mouse.go - xterm SGR mouse reports (ESC [ < b ; x ; y M/m), with drag. Based on toolhub mouse.go.
package main

type mouseKind int

const (
	mousePress mouseKind = iota
	mouseDrag            // movement while a button is down
	mouseRelease
	mouseWheel // Btn is btnWheelUp or btnWheelDown
)

const (
	btnLeft      = 0
	btnMiddle    = 1
	btnRight     = 2
	btnWheelUp   = 64
	btnWheelDown = 65
)

// MouseEvt is one mouse report. X and Y are 0-based screen cells.
type MouseEvt struct {
	Kind mouseKind
	Btn  int // button code without the modifier and motion bits
	X, Y int
	Ctrl bool // Ctrl was down (the terminal sends it in the button code)
}

// parseSGRMouse parses the part after "ESC [ <" up to (not including) the final byte.
func parseSGRMouse(p []byte, fin byte) (MouseEvt, bool) {
	if fin != 'M' && fin != 'm' {
		return MouseEvt{}, false
	}
	var v [3]int
	k := 0
	digits := 0
	for _, c := range p {
		switch {
		case c >= '0' && c <= '9':
			if digits > 6 {
				return MouseEvt{}, false
			}
			v[k] = v[k]*10 + int(c-'0')
			digits++
		case c == ';':
			if digits == 0 || k == 2 {
				return MouseEvt{}, false
			}
			k++
			digits = 0
		default:
			return MouseEvt{}, false
		}
	}
	if k != 2 || digits == 0 || v[1] < 1 || v[2] < 1 {
		return MouseEvt{}, false
	}
	const modifiers, motion = 4 | 8 | 16, 32
	m := MouseEvt{Btn: v[0] &^ (modifiers | motion), X: v[1] - 1, Y: v[2] - 1, Ctrl: v[0]&16 != 0}
	switch {
	case m.Btn == btnWheelUp || m.Btn == btnWheelDown:
		if fin == 'm' {
			return MouseEvt{}, false
		}
		m.Kind = mouseWheel
	case m.Btn > btnRight: // movement without a button, horizontal wheel, extra buttons
		return MouseEvt{}, false
	case fin == 'm':
		m.Kind = mouseRelease
	case v[0]&motion != 0:
		m.Kind = mouseDrag
	}
	return m, true
}
