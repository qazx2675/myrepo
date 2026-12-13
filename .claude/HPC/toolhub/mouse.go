// mouse.go - xterm SGR mouse reports (ESC [ < b ; x ; y M/m) and hit-test regions by display column.
package main

// MouseEvt is one SGR mouse report. X and Y are 0-based screen cells.
type MouseEvt struct {
	Btn   int  // button code with the modifier bits (4 shift, 8 meta, 16 ctrl) removed
	X, Y  int  // 0-based column and row
	Press bool // M = press, m = release
}

const (
	btnLeft      = 0
	btnWheelUp   = 64
	btnWheelDown = 65
	mouseMotion  = 32
)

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
	return MouseEvt{Btn: v[0] &^ (4 | 8 | 16), X: v[1] - 1, Y: v[2] - 1, Press: fin == 'M'}, true
}

// regKind is what a screen region does when clicked.
type regKind int

const (
	regTabList   regKind = iota + 1 // main tab: tool list
	regTabRec                       // main tab: recommended tasks
	regQuit                         // "q 종료"
	regHelp                         // "? 도움말"
	regRow                          // tool list row (Idx = row index)
	regBtnMove                      // [ 이동 ]
	regBtnRec                       // [ 추천 ]
	regToolTab                      // tool tab in 추천작업 (Idx = tool index)
	regTask                         // task row (Idx = task index)
	regHelpBody                     // help screen: any click closes
	regRecSearch                    // 추천작업 search row: focus the search box
	regTop                          // "자주 검색됨" rank row (Idx = Conf item index)
)

// region is a clickable cell range on one screen row: columns X0 <= x < X1 (display columns).
type region struct {
	Y, X0, X1 int
	Kind      regKind
	Idx       int
}

// hitTest returns the region under the cell (x, y), or nil.
func hitTest(regs []region, x, y int) *region {
	for i := range regs {
		r := &regs[i]
		if r.Y == y && x >= r.X0 && x < r.X1 {
			return r
		}
	}
	return nil
}
