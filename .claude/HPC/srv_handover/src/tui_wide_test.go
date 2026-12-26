// 창 크기 시험: 120×42 보다 큰 창에서는 화면이 끝까지 넓어진다.
package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestWideScreen(t *testing.T) {
	for _, size := range [][2]int{{120, 42}, {121, 43}, {160, 50}, {237, 63}, {320, 90}} {
		w, h := size[0], size[1]
		t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
			x := newTester(t, mockEnv(t).e, w, h)
			for tab := 1; tab <= 3; tab++ {
				x.event(tcell.NewEventKey(tcell.KeyRune, rune('0'+tab), 0))
				lines := strings.Split(x.dump(), "\n")
				// 윗줄 상자의 오른쪽 모서리가 창 끝에 있다
				top := []rune(strings.TrimRight(lines[1], " "))
				if width(string(top)) != w {
					t.Errorf("%d번 화면: 오른쪽 끝이 %d칸, 창은 %d칸\n%s", tab, width(string(top)), w, lines[1])
				}
				for i, l := range lines {
					if width(strings.TrimRight(l, " ")) > w {
						t.Errorf("%d번 화면 %d번째 줄이 창을 넘음", tab, i)
					}
				}
				if t.Failed() {
					t.Log(x.dump())
					return
				}
			}
		})
	}
}

// 넓은 창에서도 누르는 자리가 그려진 자리를 따라간다.
func TestWideMouse(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 180, 56)
	x.click("2026-12-12", 0, 14)
	if x.u.filter != "2026-12-12" {
		t.Fatal("일자 줄:", x.u.filter)
	}
	_, py := x.find("2026-12-19", 0, 14)
	x.clickAt(60, py) // 120칸에서는 벤더 패널이던 자리
	if x.u.filter != "2026-12-19" {
		t.Fatal("일자 줄 오른쪽이 눌리지 않음:", x.u.filter)
	}
	x.u.filter = ""
	x.event(tcell.NewEventResize(180, 56))
	x.click("] ▶", 60, 13)
	if x.u.filter == "" {
		t.Fatal("▶ 가 눌리지 않음\n" + x.dump())
	}
	x.click("q 종료", 0, 55)
	if !x.u.quit {
		t.Fatal("아래 키 안내가 눌리지 않음")
	}
}

// 떠 있는 화면의 창 크기를 바꿔도 따라가고, 세로도 크면 반원이 커진다.
func TestResizeLive(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 120, 42)
	arc := func() (cols int) { // 반원이 차지하는 가로 칸 수
		lo, hi := 1<<20, 0
		for _, l := range strings.Split(x.dump(), "\n") {
			col := 0
			for _, r := range l {
				if r >= 0x2800 && r <= 0x28ff {
					lo, hi = min(lo, col), max(hi, col)
				}
				col += runeWidth(r)
			}
		}
		return hi - lo + 1
	}
	right := func() int { return width(strings.TrimRight(strings.Split(x.dump(), "\n")[1], " ")) }
	small := arc()
	for _, size := range [][2]int{{180, 56}, {240, 80}, {120, 42}} {
		x.scr.SetSize(size[0], size[1])
		x.event(tcell.NewEventResize(size[0], size[1]))
		if right() != size[0] {
			t.Fatalf("%v: 오른쪽 끝 %d\n%s", size, right(), x.dump())
		}
		if big := size[0] > 120; big != (arc() > small+10) {
			t.Fatalf("%v: 반원 %d칸, 처음 %d칸\n%s", size, arc(), small, x.dump())
		}
	}
}
