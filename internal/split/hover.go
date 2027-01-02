package split

import (
	"bytes"
	"os"
	"strconv"
	"time"

	"gosh/internal/shell"
	"gosh/internal/xptr"
)

// 눌러서 칸 옮기기.
//
// 마우스를 받겠다고 하면 터미널은 끌어서 복사를 하지 않는다. 그래서 마우스가 지금 칸 밖에 있을 때만 받는다:
//   - 지금 칸 밖(다른 칸, 목록): 받는다(1003). 누르면 그 칸으로 옮긴다.
//   - 지금 칸 안: 받지 않는다. 누르기, 끌어서 복사, 오른쪽 메뉴가 모두 터미널의 것이다.
//
// 받지 않는 동안에는 터미널이 자리를 알려 주지 않으므로, 칸을 벗어났는지는 X 서버에 마우스 자리를 물어 안다.
// X 에 물을 수 없거나 맞지 않으면(Wayland 창, DISPLAY 없음) 마우스를 아예 받지 않는다.
type hover struct {
	ptr    *xptr.Conn
	ok     bool // 물을 수 있다
	on     bool // 지금 이 방식으로 돌고 있다
	inside bool // 마우스가 지금 칸 안에 있다

	cw, ch float64 // 글자 하나의 픽셀
	asked  bool    // 글자 크기를 터미널에 물었다 (CSI 14 t)
	need   bool    // 물어야 한다

	have   bool    // ox, oy 를 안다
	ox, oy float64 // 왼쪽 위 글자가 화면에서 놓인 자리
	busy   bool    // 묻고 온 답을 기다린다
	pend   *spot   // 기다리는 동안 온 마지막 자리
	watch  bool    // 움직이면 알려 달라고 했다
	raw    int     // 그 알림이 1 이면 온 적이 있다. 알리지 않고 움직인 적이 있으면 -1
	again  bool    // 칸이 바뀌어 다시 물어야 한다
	at     time.Time
	moved  time.Time
	last   xptr.Pos

	// 처음 얼마 동안 터미널이 말한 자리와 X 가 말한 자리가 같이 움직이는지 본다
	proved bool
	bad    int
	first  *spot
}

type spot struct {
	x, y int
	p    xptr.Pos
}

func (a *App) hoverStart() {
	d := os.Getenv("DISPLAY")
	if d == "" {
		return
	}
	a.cellPx()
	go func() {
		c, err := xptr.Dial(d, func() {
			a.do(func() {
				h := &a.hov
				h.watch, h.moved, h.again = false, time.Now(), true
				if h.raw == 0 {
					h.raw = 1
				}
			})
		})
		if err == nil {
			a.do(func() { a.hov.ptr, a.hov.ok, a.dirty = c, true, true })
		}
	}()
}

// cellPx 는 글자 하나의 픽셀 크기를 알아낸다. 창 크기가 바뀔 때마다 다시 본다.
func (a *App) cellPx() {
	h := &a.hov
	h.have, h.first, h.pend, h.inside, h.watch, h.cw, h.ch = false, nil, nil, false, false, 0, 0
	if w, v := shell.WinPixels(a.ttyFd); w >= 2*a.cols && v >= 2*a.rows {
		h.cw, h.ch = float64(w)/float64(a.cols), float64(v)/float64(a.rows)
		return
	}
	h.need = true
}

// pxReply 는 CSI 14 t 의 답(CSI 4 ; 세로 ; 가로 t)을 골라내 키에 섞이지 않게 한다.
func (a *App) pxReply(b []byte) []byte {
	h := &a.hov
	i := bytes.Index(b, []byte("\x1b[4;"))
	if !h.asked || i < 0 {
		return b
	}
	j := bytes.IndexByte(b[i:], 't')
	if j < 0 {
		return b
	}
	f := bytes.Split(b[i+4:i+j], []byte(";"))
	if len(f) != 2 {
		return b
	}
	v, _ := strconv.Atoi(string(f[0]))
	w, _ := strconv.Atoi(string(f[1]))
	h.asked = false
	if w >= 2*a.cols && v >= 2*a.rows {
		h.cw, h.ch = float64(w)/float64(a.cols), float64(v)/float64(a.rows)
	}
	a.dirty = true
	return append(append([]byte(nil), b[:i]...), b[i+j+1:]...)
}

// split2 는 눌러서 갈 다른 칸이 보이는지이다.
func (a *App) split2() bool {
	return a.ui == "" && !a.big() && (len(a.rects) > 1 || a.listOn() && len(a.panes) > 1)
}

func (a *App) hoverOn() bool {
	return a.mouseMode == "" && a.hov.ok && a.hov.cw > 0 && a.split2()
}

// hoverAt 은 터미널이 알려 준 마우스 자리다.
func (a *App) hoverAt(x, y int) {
	in := a.rects[a.cn].has(x, y)
	if in != a.hov.inside {
		a.hov.inside, a.dirty = in, true
	}
	a.hoverAsk(&spot{x: x, y: y})
}

// hoverAsk 는 X 에 자리를 묻는다. s 가 있으면 그 글자 자리와 맞춰 본다.
func (a *App) hoverAsk(s *spot) {
	h := &a.hov
	if h.ptr == nil {
		return
	}
	if h.busy {
		if s != nil {
			h.pend = s
		}
		return
	}
	h.busy = true
	go func() {
		p, err := h.ptr.Query()
		a.do(func() {
			h.busy = false
			if err != nil {
				h.ok, a.dirty = false, true
				h.ptr.Close()
				h.ptr = nil
				return
			}
			a.hoverGot(p, s, time.Now())
			if s = h.pend; s != nil {
				h.pend = nil
				a.hoverAsk(s)
			}
		})
	}()
}

func (a *App) hoverGot(p xptr.Pos, s *spot, now time.Time) {
	h := &a.hov
	if p.X != h.last.X || p.Y != h.last.Y {
		if h.watch {
			h.raw = -1 // 움직였는데 알림이 먼저 오지 않았다: 믿지 않는다
		}
		h.moved, h.watch = now, false
	}
	h.last = p
	if h.cw == 0 {
		return
	}
	if s != nil {
		s.p = p
		a.hoverFit(s)
	} else if h.have && !(h.inside && p.Down) { // 누른 채 밖으로 끄는 동안은 터미널이 복사할 글자를 고르는 중이다
		x, y := (float64(p.X)-h.ox)/h.cw, (float64(p.Y)-h.oy)/h.ch
		r := a.rects[a.cn]
		const e = 0.3 // 경계에 걸친 만큼은 안으로 본다
		in := x >= float64(r.X)-e && x < float64(r.X+r.W)+e && y >= float64(r.Y)-e && y < float64(r.Y+r.H)+e
		if in != h.inside {
			h.inside, a.dirty = in, true
		}
	}
	gap := 40 * time.Millisecond
	if rest := now.Sub(h.moved); h.inside && rest >= time.Second {
		if gap = 100 * time.Millisecond; rest > 30*time.Second {
			gap = 250 * time.Millisecond
		}
		if h.raw >= 0 && h.ptr.Watch() {
			if h.watch && h.raw > 0 {
				gap = time.Second // 알림이 온 적이 있는 서버다. 알림을 놓쳤는지만 가끔 본다
			}
			h.watch = true
		}
	}
	h.at = now.Add(gap)
}

// hoverFit 은 글자 자리와 픽셀 자리의 차이를 맞춘다. 함께 움직이지 않으면 이 방식을 그만둔다.
func (a *App) hoverFit(s *spot) {
	h := &a.hov
	if h.first == nil {
		h.first = s
	}
	dx, dy := s.x-h.first.x, s.y-h.first.y
	if !h.proved && (abs(dx) >= 12 || abs(dy) >= 8) {
		k := float64(s.p.X-h.first.p.X) / (float64(dx) * h.cw)
		if abs(dx) < 12 {
			k = float64(s.p.Y-h.first.p.Y) / (float64(dy) * h.ch)
		}
		switch {
		case k > 0.75 && k < 1.3:
			h.proved = true
		case k > 1.7 && k < 2.3: // 글자를 두 배로 키워 그리는 화면
			h.cw, h.ch, h.have, h.proved = h.cw*2, h.ch*2, false, true
		default:
			if h.bad++; h.bad >= 3 {
				h.ok, a.dirty = false, true
			}
			h.first = s
		}
	}
	ox, oy := float64(s.p.X)-(float64(s.x)+.5)*h.cw, float64(s.p.Y)-(float64(s.y)+.5)*h.ch
	if !h.have {
		h.ox, h.oy, h.have = ox, oy, true
		return
	}
	near := func(v, to, half float64) float64 { // 글자 하나 안의 어디인지는 모르므로 그 안에서는 그대로 둔다
		if v < to-half {
			return to - half
		}
		if v > to+half {
			return to + half
		}
		return v
	}
	h.ox, h.oy = near(h.ox, ox, h.cw/2), near(h.oy, oy, h.ch/2)
}

// hoverTick 은 마우스가 지금 칸을 벗어났는지 때맞춰 묻는다.
func (a *App) hoverTick(now time.Time) {
	h := &a.hov
	on := a.hoverOn()
	if on != h.on {
		h.on, h.again, a.dirty = on, true, true
	}
	if on && h.have && !h.busy && (h.again || h.inside && !now.Before(h.at)) {
		h.again = false
		a.hoverAsk(nil)
	}
}

// hoverNext 는 다음에 물을 때다.
func (a *App) hoverNext() time.Time {
	if h := &a.hov; h.on && h.inside && h.have && !h.busy {
		return h.at
	}
	return time.Time{}
}
