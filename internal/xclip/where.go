package xclip

import (
	"errors"
	"strings"
	"time"
)

// Spot 은 다른 창이 X 화면의 어디에 있는지이다.
type Spot struct {
	Desk, Now int  // 그 창의 작업 공간과 지금 보이는 작업 공간 (0부터). 모르면 -1
	Same      bool // 지금 창과 같은 창이다 (같은 창의 다른 탭)
	Hidden    bool // 창 제목에 보이지 않는다 (다른 탭에 가려져 있다)
	Min       bool // 최소화되어 있다
}

// Where 는 다른 창이 있는 작업 공간을 읽고, 창 목록에서 눈에 띄게 해 달라고 창 관리자에 알린다.
// 창은 제목에 든 글(titles 가운데 하나)로 찾는다. 없으면 다른 탭에 가려진 것이므로, 그 터미널 프로그램(its 가운데 하나)의 창이
// 하나뿐일 때 그 창으로 본다. 터미널이 WINDOWID(win)를 알려 주었으면 그것을 쓴다 (새 GNOME Terminal 은 주지 않는다).
// my 는 지금 창을 띄운 프로세스들이다. 창을 앞으로 꺼내거나 작업 공간을 바꾸지는 않는다.
func Where(display string, auth []string, titles []string, win uint32, its, my map[int]bool) (s Spot, err error) {
	s = Spot{Desk: -1, Now: -1}
	x := &Clip{Display: display, Auth: auth}
	if err = x.open(); err != nil {
		return s, err
	}
	defer x.Close()
	at := map[string]uint32{}
	for _, n := range []string{"_NET_WM_DESKTOP", "_NET_CURRENT_DESKTOP", "_NET_WM_STATE", "_NET_WM_STATE_DEMANDS_ATTENTION", "_NET_WM_STATE_HIDDEN", "_NET_CLIENT_LIST", "_NET_WM_NAME", "_NET_WM_PID"} {
		if at[n], err = x.intern(n); err != nil {
			return s, err
		}
	}
	_, root := x.top(x.win, at["_NET_WM_DESKTOP"])
	list := func() (l []uint32) {
		for b := x.read(root, at["_NET_CLIENT_LIST"], 1024); len(b) >= 4; b = b[4:] {
			l = append(l, le.Uint32(b))
		}
		return l
	}
	top := uint32(0)
	for i := 0; i < 8 && len(titles) > 0 && top == 0; i++ { // 제목이 바뀌기를 잠깐 기다린다
		if i > 0 {
			time.Sleep(50 * time.Millisecond)
		}
		for _, w := range list() {
			name := string(x.read(w, at["_NET_WM_NAME"], 256))
			for _, t := range titles {
				if strings.Contains(name, t) {
					top = w
				}
			}
			if top != 0 {
				break
			}
		}
	}
	if top == 0 {
		if win != 0 {
			top, _ = x.top(win, at["_NET_WM_DESKTOP"])
			s.Hidden = len(titles) > 0 && top != 0
		}
		n := 0
		var one, pid uint32
		for _, w := range list() {
			if p, ok := x.num(w, at["_NET_WM_PID"]); ok && its[int(p)] {
				one, pid = w, p
				n++
			}
		}
		if n > 0 && top == 0 {
			s.Hidden = len(titles) > 0
			if n > 1 {
				return s, nil // 어느 창의 탭인지는 모른다
			}
			top, s.Same = one, my[int(pid)]
		}
	}
	if top == 0 {
		return s, errors.New("창이 없음")
	}
	if v, ok := x.num(root, at["_NET_CURRENT_DESKTOP"]); ok {
		s.Now = int(v)
	}
	if v, ok := x.num(top, at["_NET_WM_DESKTOP"]); ok {
		if s.Desk = int(v); v == 0xffffffff { // 모든 작업 공간에 보인다
			s.Desk = s.Now
		}
	}
	for b := x.read(top, at["_NET_WM_STATE"], 32); len(b) >= 4; b = b[4:] {
		s.Min = s.Min || le.Uint32(b) == at["_NET_WM_STATE_HIDDEN"]
	}
	if !s.Same {
		q := make([]byte, 44)
		q[0] = 25
		copy(q[4:], words(root, 1<<19|1<<20))
		q[12], q[13] = 33, 32
		copy(q[16:], words(top, at["_NET_WM_STATE"], 1, at["_NET_WM_STATE_DEMANDS_ATTENTION"], 0, 1, 0))
		if _, err = x.out(q); err == nil {
			_, err = x.intern("_NET_WM_STATE") // 보낸 것이 닿은 다음에 끊는다
		}
	}
	return s, err
}

// read 는 창의 속성을 max 낱말까지 읽는다. 없으면 nil.
func (x *Clip) read(win, prop uint32, max int) []byte {
	b, err := x.ask(append([]byte{20, 0, 0, 0}, words(win, prop, 0, 0, uint32(max))...))
	if err != nil {
		return nil
	}
	n := int(le.Uint32(b[16:])) * int(b[1]) / 8
	if 32+n > len(b) {
		n = len(b) - 32
	}
	return b[32 : 32+n]
}

func (x *Clip) intern(n string) (uint32, error) {
	q := make([]byte, 8+pad(len(n)))
	q[0] = 16
	le.PutUint16(q[4:], uint16(len(n)))
	copy(q[8:], n)
	b, err := x.ask(q)
	if err != nil {
		return 0, err
	}
	return le.Uint32(b[8:]), nil
}

// num 은 창의 숫자 속성 하나를 읽는다.
func (x *Clip) num(win, prop uint32) (uint32, bool) {
	b := x.read(win, prop, 1)
	if len(b) != 4 {
		return 0, false
	}
	return le.Uint32(b), true
}

// top 은 win 을 감싼 창 가운데 창 관리자가 작업 공간을 적어 둔 것이다 (xterm 의 WINDOWID 는 안쪽 창이다).
// 적어 둔 것이 없으면 맨 바깥 창이다.
func (x *Clip) top(win, desk uint32) (top, root uint32) {
	for i := 0; i < 12; i++ {
		b, err := x.ask(append([]byte{15, 0, 0, 0}, words(win)...))
		if err != nil {
			return 0, 0
		}
		root = le.Uint32(b[8:])
		if _, ok := x.num(win, desk); ok {
			return win, root
		}
		p := le.Uint32(b[12:])
		if p == 0 || p == root {
			return win, root
		}
		win = p
	}
	return win, root
}
