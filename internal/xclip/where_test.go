package xclip

import "testing"

// 창 관리자가 적는 속성을 직접 적어 두고, 제목과 프로세스로 찾는지 본다.
func TestWhere(t *testing.T) {
	d := startX(t)
	x := &Clip{Display: d}
	if err := x.open(); err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	_, root := x.top(x.win, 1)
	set := func(win uint32, n string, typ uint32, f byte, b []byte) {
		a, err := x.intern(n)
		if err != nil {
			t.Fatal(err)
		}
		x.mu.Lock()
		x.setProp(win, a, typ, f, b, 0)
		x.mu.Unlock()
	}
	set(root, "_NET_CLIENT_LIST", 33, 32, words(x.win))
	set(root, "_NET_CURRENT_DESKTOP", 6, 32, words(0))
	set(x.win, "_NET_WM_DESKTOP", 6, 32, words(2))
	set(x.win, "_NET_WM_PID", 6, 32, words(777))
	set(x.win, "_NET_WM_NAME", aString, 8, []byte("○ 이 창"))
	both := []string{"● 이 창", "○ 이 창"}
	its, no := map[int]bool{777: true}, map[int]bool{5: true}
	for _, c := range []struct {
		title   []string
		win     uint32
		its, my map[int]bool
		want    Spot
		bad     bool
	}{
		{both, 0, no, no, Spot{Desk: 2}, false},
		{both[:1], 0, its, no, Spot{Desk: 2, Hidden: true}, false},
		{both[:1], 0, its, its, Spot{Desk: 2, Hidden: true, Same: true}, false},
		{nil, x.win, no, no, Spot{Desk: 2}, false},
		{both[:1], 0, no, no, Spot{}, true},
		{both[:1], 0x3ffffff, no, no, Spot{}, true},
	} {
		s, err := Where(d, nil, c.title, c.win, c.its, c.my)
		if (err != nil) != c.bad || err == nil && s != c.want {
			t.Errorf("%+v: %+v %v", c, s, err)
		}
	}
	hid, _ := x.intern("_NET_WM_STATE_HIDDEN")
	set(x.win, "_NET_WM_STATE", 4, 32, words(hid))
	set(x.win, "_NET_WM_DESKTOP", 6, 32, words(0xffffffff)) // 모든 작업 공간에 보이는 창
	if s, err := Where(d, nil, both, 0, no, no); err != nil || s != (Spot{Min: true}) {
		t.Errorf("최소화: %+v %v", s, err)
	}
	set(x.win, "_NET_WM_NAME", aString, 8, []byte("이 창 메모")) // 말만 같은 다른 창은 고르지 않는다
	if s, err := Where(d, nil, both, 0, no, no); err == nil {
		t.Errorf("다른 창을 골랐다: %+v", s)
	}
}
