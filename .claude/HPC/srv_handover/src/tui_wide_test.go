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

// 낮은 창에서는 줄을 줄여 다 보인다. 상자 밖으로 넘치지 않아야 한다.
func TestLowScreen(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 120, 29)
	x.has("터미널이 작습니다", "필요 120x30")
	for _, size := range [][2]int{{120, 30}, {120, 41}, {189, 41}, {189, 30}, {189, 36}, {120, 42}, {120, 30}} {
		w, h := size[0], size[1]
		x.scr.SetSize(w, h)
		x.event(tcell.NewEventResize(w, h))
		for _, tab := range []string{"1", "2", "3"} {
			x.press(tab)
			l := strings.Split(x.dump(), "\n")
			if !strings.Contains(l[h-1], "종료") {
				t.Fatalf("%v 탭 %s: 맨 아랫줄이 키 안내가 아니다\n%s", size, tab, x.dump())
			}
			for _, r := range []string{"┌", "│"} {
				if strings.HasPrefix(l[h-2], r) {
					t.Fatalf("%v 탭 %s: 아래 테두리가 없다\n%s", size, tab, x.dump())
				}
			}
			if b := strings.TrimRight(l[h-2], " "); !strings.HasSuffix(b, "┘") && !strings.HasSuffix(b, "╯") {
				t.Fatalf("%v 탭 %s: 아래 테두리가 덮였다: %q", size, tab, b)
			}
		}
		x.press("1")
		x.has("서비스 일자별 진행", "벤더·모델별", "HW장애 추이", "서버 목록", "선택 서버 상세", "메모")
	}
}

func TestLowMouse(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 189, 41)
	row := func(s string, from int) (int, int) {
		for y, l := range strings.Split(x.dump(), "\n") {
			if i := strings.Index(l, s); i >= 0 && y >= from {
				return width(l[:i]), y
			}
		}
		t.Fatalf("%q 없음\n%s", s, x.dump())
		return 0, 0
	}
	px, py := row("2026-12-19", 13)
	x.clickAt(px, py)
	if x.u.filter != "2026-12-19" {
		t.Fatalf("일자 줄 누르기: %q", x.u.filter)
	}
	before := x.u.selHost
	for _, h := range x.u.vis {
		if h.Host != before {
			px, py = row(h.Host, 26)
			x.clickAt(px, py)
			if x.u.selHost != h.Host {
				t.Fatalf("목록 줄 누르기: %s, 선택 %s", h.Host, x.u.selHost)
			}
			return
		}
	}
}
