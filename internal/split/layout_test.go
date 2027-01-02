package split

import (
	"fmt"
	"testing"
)

func edgeApp(t *Node) *App {
	a := &App{tree: t, area: Rect{28, 0, 160, 40}}
	a.rects = map[int]Rect{}
	a.edges = nil
	a.tree.place(a.area, a.rects, &a.edges)
	return a
}

func (a *App) replace() {
	a.rects, a.edges = map[int]Rect{}, nil
	a.tree.place(a.area, a.rects, &a.edges)
}

func dirs(l []*Node) string {
	s := ""
	for _, n := range l {
		s += n.D
	}
	return s
}

// 경계가 만나는 곳을 끌면 거기서 만나는 경계가 함께 움직이고, 한 줄만 잡으면 그 줄만 움직인다.
func TestGrabCorner(t *testing.T) {
	four := func() *Node { // 왼쪽과 오른쪽의 가로 경계가 따로다
		return pair("h", .5, pair("v", .5, leaf(1), leaf(3)), pair("v", .5, leaf(2), leaf(4)))
	}
	a := edgeApp(four())
	x, y := a.edges[0].Line.X, a.edges[1].Line.Y
	for _, c := range []struct {
		x, y, near int
		want       string
	}{{x, y, 1, "hvv"}, {x + 1, y - 1, 1, "hvv"}, {x - 1, y + 1, 1, "hvv"}, {x, y - 2, 1, "h"}, {x + 5, y, 1, "v"}, {x + 5, y + 3, 1, ""}, {x, y, 0, "hvv"}, {x + 1, y - 1, 0, ""}} {
		if g := dirs(grab(a.edges, c.x, c.y, c.near)); g != c.want {
			t.Errorf("(%d,%d) near %d: %q, 바라는 것 %q", c.x-x, c.y-y, c.near, g, c.want)
		}
	}
	// 대각선으로 끌면 네 칸의 만나는 점이 그대로 따라온다
	a.drag = grab(a.edges, x, y, 1)
	if !a.pull(x+20, y-6, "hv") {
		t.Fatal("안 끌림")
	}
	a.replace()
	if a.edges[0].Line.X != x+20 || a.edges[1].Line.Y != y-6 || a.edges[2].Line.Y != y-6 {
		t.Errorf("자리: %v", a.edges)
	}
	// 왼쪽과 오른쪽 경계의 높이가 다르면 잡은 곳의 것만 움직인다
	b := edgeApp(pair("h", .5, pair("v", .3, leaf(1), leaf(3)), pair("v", .7, leaf(2), leaf(4))))
	g := grab(b.edges, b.edges[0].Line.X, b.edges[1].Line.Y, 1)
	if dirs(g) != "hv" || g[1] != b.edges[1].N {
		t.Errorf("높이가 다른 배치: %q", dirs(g))
	}
	// T 자: 위는 한 칸, 아래는 둘
	c := edgeApp(pair("v", .5, leaf(1), pair("h", .5, leaf(2), leaf(3))))
	cx, cy := c.edges[1].Line.X, c.edges[0].Line.Y
	c.drag = grab(c.edges, cx, cy, 1)
	if dirs(c.drag) != "vh" || !c.pull(cx-30, cy+8, "hv") {
		t.Fatalf("T 자: %q", dirs(c.drag))
	}
	c.replace()
	if c.edges[0].Line.Y != cy+8 || c.edges[1].Line.X != cx-30 {
		t.Errorf("T 자 자리: %v", c.edges)
	}
}

// 어디로 끌어도 칸이 쓸 수 없게 작아지지 않고, 화면을 빈틈없이 채운다.
func TestPullKeepsPanes(t *testing.T) {
	for i, tr := range []func() *Node{
		func() *Node {
			return pair("h", .5, pair("v", .5, leaf(1), leaf(3)), pair("v", .5, leaf(2), leaf(4)))
		},
		func() *Node {
			return pair("v", .5, pair("h", .5, leaf(1), leaf(2)), pair("h", .5, leaf(3), leaf(4)))
		},
		func() *Node {
			return pair("h", .34, leaf(1), pair("h", .5, pair("v", .5, leaf(2), leaf(3)), pair("v", .5, leaf(4), leaf(5))))
		},
	} {
		a := edgeApp(tr())
		for e := range a.edges {
			for f := range a.edges {
				x0, y0, ok := meet(&a.edges[e], &a.edges[f])
				if !ok {
					continue
				}
				b := edgeApp(tr())
				b.drag = grab(b.edges, x0, y0, 1)
				for x := 0; x < 200; x += 7 {
					for y := 0; y < 44; y += 5 {
						if !b.pull(x, y, "hv") && !b.pull(x, y, "h") {
							b.pull(x, y, "v")
						}
						m := map[int]Rect{}
						b.tree.place(b.area, m, nil)
						n := 0
						for _, r := range m {
							n += r.W * r.H
						}
						n += seams(b.tree, b.area)
						if !fits(m) || n != b.area.W*b.area.H {
							t.Fatal(i, x, y, fmt.Sprint(m), n)
						}
					}
				}
			}
		}
	}
}

// seams 는 세로 경계가 쓰는 칸 수다.
func seams(n *Node, r Rect) int {
	if n.D == "" {
		return 0
	}
	a, b := n.cut(r)
	s := seams(n.A, a) + seams(n.B, b)
	if n.D == "h" {
		s += r.H
	}
	return s
}
