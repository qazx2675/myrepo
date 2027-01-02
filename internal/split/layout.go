// Package split 은 창 하나에 터미널을 여러 개 나눠 띄운다 (gosh -split).
//
// 칸마다 평소 gosh 를 PTY 에 그대로 띄우고, 이 바깥 프로그램이 칸들의 화면을 모아 그린다.
// 평소 gosh 의 코드는 이 패키지를 쓰지 않는다: -split 을 쓰지 않으면 아무것도 달라지지 않는다.
package split

// Node 는 배치 나무다. 칸 하나(P)이거나, 둘로 나눈 것이다.
type Node struct {
	D string  `json:"d,omitempty"` // h 좌우 · v 위아래 · 빈 문자열 = 칸
	R float64 `json:"r,omitempty"` // 앞쪽(A) 비율
	A *Node   `json:"a,omitempty"`
	B *Node   `json:"b,omitempty"`
	P int     `json:"p,omitempty"`
}

// Rect 는 화면의 네모다. 칸이면 첫 줄이 제목이다.
type Rect struct{ X, Y, W, H int }

func (r Rect) has(x, y int) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

// Edge 는 끌 수 있는 경계다.
type Edge struct {
	N    *Node
	In   Rect // 나눈 네모 전체
	Line Rect // 경계가 그려지는 자리 (위아래로 나누면 아래 칸의 제목 줄)
}

const (
	maxPanes = 9
	minW     = 30 // 나눌 때 칸이 이보다 작아지면 나누지 않는다
	minH     = 6
	tinyW    = 20 // 창을 줄여 이보다 작아지면 지금 칸만 보인다
	tinyH    = 3
)

func leaf(p int) *Node { return &Node{P: p} }

func pair(d string, r float64, a, b *Node) *Node { return &Node{D: d, R: r, A: a, B: b} }

func (n *Node) leaves() []int {
	if n == nil {
		return nil
	}
	if n.D == "" {
		return []int{n.P}
	}
	return append(n.A.leaves(), n.B.leaves()...)
}

func (n *Node) has(p int) bool {
	for _, q := range n.leaves() {
		if p == q {
			return true
		}
	}
	return false
}

// mapped 는 칸 번호를 f 로 바꾼 새 나무다.
func (n *Node) mapped(f func(int) int) *Node {
	if n.D == "" {
		return leaf(f(n.P))
	}
	return pair(n.D, n.R, n.A.mapped(f), n.B.mapped(f))
}

// valid 는 파일에서 읽은 나무가 쓸 만한지 본다.
func (n *Node) valid(depth int) bool {
	if n == nil || depth > 9 {
		return false
	}
	if n.D == "" {
		return true
	}
	return (n.D == "h" || n.D == "v") && n.R > 0.02 && n.R < 0.98 && n.A.valid(depth+1) && n.B.valid(depth+1)
}

// cut 은 r 을 비율대로 둘로 나눈다. 좌우로 나누면 사이에 경계 한 칸을 둔다.
func (n *Node) cut(r Rect) (a, b Rect) {
	if n.D == "h" {
		w := clamp(int(float64(r.W-1)*n.R+0.5), 1, r.W-2)
		return Rect{r.X, r.Y, w, r.H}, Rect{r.X + w + 1, r.Y, r.W - w - 1, r.H}
	}
	h := clamp(int(float64(r.H)*n.R+0.5), 1, r.H-1)
	return Rect{r.X, r.Y, r.W, h}, Rect{r.X, r.Y + h, r.W, r.H - h}
}

// place 는 칸마다 네모를 정한다.
func (n *Node) place(r Rect, out map[int]Rect, edges *[]Edge) {
	if n.D == "" {
		out[n.P] = r
		return
	}
	a, b := n.cut(r)
	if edges != nil {
		l := Rect{b.X - 1, r.Y, 1, r.H}
		if n.D == "v" {
			l = Rect{b.X, b.Y, b.W, 1}
		}
		*edges = append(*edges, Edge{n, r, l})
	}
	n.A.place(a, out, edges)
	n.B.place(b, out, edges)
}

// frame 은 나누기 k 가 차지하는 네모다.
func (n *Node) frame(k *Node, r Rect) (Rect, bool) {
	if n == k {
		return r, true
	}
	if n.D == "" {
		return r, false
	}
	a, b := n.cut(r)
	if f, ok := n.A.frame(k, a); ok {
		return f, true
	}
	return n.B.frame(k, b)
}

// meet 은 세로 경계 v 와 가로 경계 h 가 만나는 자리다 (십자와 T 자).
func meet(v, h *Edge) (x, y int, ok bool) {
	if v.N.D != "h" || h.N.D != "v" {
		return 0, 0, false
	}
	x, y = v.Line.X, h.Line.Y
	return x, y, x >= h.Line.X-1 && x <= h.Line.X+h.Line.W && y >= v.Line.Y && y <= v.Line.Y+v.Line.H
}

// grab 은 (x, y) 를 눌렀을 때 잡히는 경계들이다. 만나는 곳에서 near 칸 안이면 거기서 만나는 것을 모두 잡는다.
// 차례는 바깥 경계가 먼저다.
func grab(es []Edge, x, y, near int) []*Node {
	in := map[*Node]bool{}
	for i := range es {
		for j := range es {
			if cx, cy, ok := meet(&es[i], &es[j]); ok && abs(x-cx) <= near && abs(y-cy) <= near {
				in[es[i].N], in[es[j].N] = true, true
			}
		}
	}
	var out []*Node
	for i := range es {
		if in[es[i].N] {
			out = append(out, es[i].N)
		}
	}
	if out != nil {
		return out
	}
	for i := range es {
		if es[i].Line.has(x, y) {
			return []*Node{es[i].N}
		}
	}
	return nil
}

// fits 는 모든 칸이 쓸 만한 크기인지이다.
func fits(m map[int]Rect) bool {
	for _, r := range m {
		if r.W < tinyW || r.H-1 < tinyH {
			return false
		}
	}
	return true
}

// roomFor 는 칸 r 을 d 쪽으로 나눌 수 있는지이다.
func roomFor(r Rect, d string) bool {
	if d == "h" {
		return (r.W-1)/2 >= minW && r.H-1 >= minH
	}
	return r.H/2-1 >= minH && r.W >= minW
}

// splitAt 은 칸 p 를 나눠 q 를 뒤에 놓는다.
func (n *Node) splitAt(p, q int, d string) *Node {
	if n.D == "" {
		if n.P != p {
			return n
		}
		return pair(d, 0.5, leaf(p), leaf(q))
	}
	n.A, n.B = n.A.splitAt(p, q, d), n.B.splitAt(p, q, d)
	return n
}

// drop 은 칸 p 를 빼고 옆 칸이 그 자리를 채운다. 남는 것이 없으면 nil.
func (n *Node) drop(p int) *Node {
	if n.D == "" {
		if n.P == p {
			return nil
		}
		return n
	}
	a, b := n.A.drop(p), n.B.drop(p)
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	n.A, n.B = a, b
	return n
}

// around 는 칸 p 를 감싼 나누기 가운데 방향이 d 인 가장 가까운 것이다.
func (n *Node) around(p int, d string) *Node {
	if n.D == "" || !n.has(p) {
		return nil
	}
	if k := n.A.around(p, d); k != nil {
		return k
	}
	if k := n.B.around(p, d); k != nil {
		return k
	}
	if n.D == d {
		return n
	}
	return nil
}

// near 는 칸 p 에서 dir(u·d·l·r) 쪽으로 가장 가까운 칸이다. 없으면 p.
func near(m map[int]Rect, p int, dir byte) int {
	c, ok := m[p]
	if !ok {
		return p
	}
	best, bv := p, 1<<30
	for q, r := range m {
		if q == p {
			continue
		}
		var gap, off int
		over := func(a, al, b, bl int) int { // 겹치지 않는 만큼
			if a < b+bl && b < a+al {
				return 0
			}
			return abs((a + al/2) - (b + bl/2))
		}
		switch dir {
		case 'l':
			gap, off = c.X-(r.X+r.W), over(c.Y, c.H, r.Y, r.H)
		case 'r':
			gap, off = r.X-(c.X+c.W), over(c.Y, c.H, r.Y, r.H)
		case 'u':
			gap, off = c.Y-(r.Y+r.H), over(c.X, c.W, r.X, r.W)
		default:
			gap, off = r.Y-(c.Y+c.H), over(c.X, c.W, r.X, r.W)
		}
		if gap < 0 {
			continue
		}
		// 겹치는 칸이 여럿이면 위·왼쪽 것
		v := gap*4 + off*100 + (r.X+r.Y)/8
		if v < bv || v == bv && q < best {
			best, bv = q, v
		}
	}
	return best
}

// Layout 은 이름 붙인 배치다. 나무의 P 는 칸 순서(0부터)다.
type Layout struct {
	Name  string     `json:"name"`
	Tree  *Node      `json:"tree"`
	Panes []PaneInfo `json:"panes,omitempty"`
}

// PaneInfo 는 저장한 칸 하나다.
type PaneInfo struct {
	Name string   `json:"name,omitempty"`
	Memo string   `json:"memo,omitempty"`
	Dir  string   `json:"dir,omitempty"`
	N    int      `json:"n,omitempty"`
	Text []string `json:"text,omitempty"` // 마지막 화면 (gosh -split -r)
}

func builtins() []Layout {
	l := leaf
	return []Layout{
		{Name: "나란히 2칸", Tree: pair("h", .5, l(0), l(1))},
		{Name: "4칸", Tree: pair("v", .5, pair("h", .5, l(0), l(1)), pair("h", .5, l(2), l(3)))},
		{Name: "왼쪽 크게, 오른쪽 2칸", Tree: pair("h", .6, l(0), pair("v", .5, l(1), l(2)))},
		{Name: "6칸", Tree: pair("v", .5, pair("h", 1./3, l(0), pair("h", .5, l(1), l(2))), pair("h", 1./3, l(3), pair("h", .5, l(4), l(5))))},
	}
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

func clamp(v, lo, hi int) int {
	if v > hi {
		v = hi
	}
	if v < lo {
		v = lo
	}
	return v
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
