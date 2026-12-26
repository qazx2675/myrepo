// 마우스. 왼쪽 누름과 휠만 쓴다. 누를 수 있는 자리는 그릴 때 함께 적는다.
// 일반 글자(복사) 화면에서는 tcell 의 Suspend/Resume 이 마우스를 끄고 다시 켠다.
package main

import (
	"time"

	"github.com/gdamore/tcell/v2"
)

const doubleClick = 500 * time.Millisecond

// hit 은 지금 화면에서 누를 수 있는 한 줄의 자리다.
type hit struct {
	x, y, w int
	run     func()
}

// area 는 휠이 목록을 굴리는 자리다.
type area struct{ x, y, w, h int }

func (a area) has(x, y int) bool { return x >= a.x && x < a.x+a.w && y >= a.y && y < a.y+a.h }

type mouseState struct {
	hits    []hit
	wheel   area
	dy      int  // 윗줄이 높아졌을 때 누르는 자리를 함께 미는 값
	held    bool // 왼쪽 버튼을 누르고 있다
	clicked bool // 선택을 마우스로 했다. 눌린 줄이 움직이지 않게 위 여백을 줄인다
	last    string
	lastAt  time.Time
}

func (u *ui) addHit(x, y, w int, run func()) {
	u.mouse.hits = append(u.mouse.hits, hit{x, y + u.mouse.dy, w, run})
}

func (u *ui) handleMouse(ev *tcell.EventMouse) {
	b := ev.Buttons()
	press := false
	switch {
	case b&(tcell.WheelUp|tcell.WheelDown) != 0:
	case b == tcell.Button1:
		press, u.mouse.held = !u.mouse.held, true
	default:
		u.mouse.held = false // 대화 화면에서 뗀 것도 알아야 다음 누름을 놓치지 않는다
	}
	if u.dlg != nil || u.pasting {
		return
	}
	if w, h := u.scr.Size(); w < minW || h < minH {
		return
	}
	x, y := ev.Position()
	if n := wheelStep(b); n != 0 && u.mouse.wheel.has(x, y) {
		u.msg = ""
		if u.tab == 3 {
			u.histTop = max(0, u.histTop+n)
		} else {
			u.move(n)
		}
		return
	}
	if !press {
		return
	}
	for _, h := range u.mouse.hits {
		if y == h.y && x >= h.x && x < h.x+h.w {
			u.msg = ""
			h.run()
			return
		}
	}
}

func wheelStep(b tcell.ButtonMask) int {
	switch {
	case b&tcell.WheelUp != 0:
		return -3
	case b&tcell.WheelDown != 0:
		return 3
	}
	return 0
}

// clickRow 는 서버 줄 누름이다. 같은 줄을 빠르게 두 번 누르면 Enter 다.
func (u *ui) clickRow(name string) {
	now := u.e.now()
	double := u.mouse.last == name && now.Sub(u.mouse.lastAt) <= doubleClick
	for i, v := range u.vis {
		if v.Host != name {
			continue
		}
		u.sel, u.selHost, u.mouse.clicked = i, name, true
		u.mouse.last, u.mouse.lastAt = name, now
		if double {
			u.mouse.last = ""
			u.next()
		}
		return
	}
}
