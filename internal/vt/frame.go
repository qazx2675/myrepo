package vt

import (
	"strconv"
	"unicode/utf8"

	"gosh/internal/width"
)

// Frame 은 바깥 터미널에 그릴 화면 한 장이다. Draw 는 지난번에 그린 것과 다른 칸만 내보낸다.
type Frame struct {
	Rows, Cols int
	c, old     []Cell
	wrap, oldW []bool // 이 줄이 다음 줄로 이어진다 (한 칸이 창 너비를 다 쓸 때: 끌어서 복사하면 한 줄로 나오게)
	ext        []string
	extIdx     map[string]rune
	full       bool // 모두 다시 그린다
}

// NewFrame 은 빈 화면을 만든다.
func NewFrame(rows, cols int) *Frame {
	n := rows * cols
	return &Frame{Rows: rows, Cols: cols, c: make([]Cell, n), old: make([]Cell, n), wrap: make([]bool, rows), oldW: make([]bool, rows), full: true}
}

// Invalidate 는 다음 Draw 에서 모두 다시 그리게 한다.
func (f *Frame) Invalidate() { f.full = true }

// Clear 는 그릴 화면을 비운다.
func (f *Frame) Clear() {
	for i := range f.c {
		f.c[i] = Cell{}
	}
	for i := range f.wrap {
		f.wrap[i] = false
	}
}

func (f *Frame) set(x, y int, c Cell) { f.c[y*f.Cols+x] = c }

// intern 은 결합 문자가 붙은 글자를 이 화면의 표에 넣는다.
func (f *Frame) intern(t string) rune {
	if r, ok := f.extIdx[t]; ok {
		return r
	}
	if f.extIdx == nil || len(f.ext) >= maxExt {
		f.extIdx, f.ext, f.full = map[string]rune{}, nil, true
	}
	r := extBase + rune(len(f.ext))
	f.ext = append(f.ext, t)
	f.extIdx[t] = r
	return r
}

// Cells 는 칸 w 개를 (x,y) 부터 놓는다. 두 칸 글자가 끝에 걸리면 빈칸으로 둔다.
func (f *Frame) Cells(x, y, w int, c []Cell, src *Screen) {
	if y < 0 || y >= f.Rows {
		return
	}
	for i := 0; i < w && x+i < f.Cols; i++ {
		var v Cell
		if i < len(c) {
			v = c[i]
		}
		if v.r >= extBase {
			v.r = f.intern(src.ext[v.r-extBase])
		}
		if i+1 == w && i+1 < len(c) && c[i+1].r == wideR {
			v.r = 0
		}
		f.set(x+i, y, v)
	}
}

// Wrap 은 y 줄이 다음 줄로 이어진다고 적는다.
func (f *Frame) Wrap(y int) { f.wrap[y] = true }

// Text 는 글자를 놓고 다음 칸을 돌려준다. max 칸을 넘으면 자른다.
func (f *Frame) Text(x, y, max int, t string, st Style) int {
	if y < 0 || y >= f.Rows {
		return x
	}
	end := x + max
	if end > f.Cols {
		end = f.Cols
	}
	for _, r := range t {
		if r < 0x20 || r >= 0x7f && r < 0xa0 {
			continue
		}
		w := width.Rune(r)
		if w == 0 {
			continue
		}
		if x+w > end {
			break
		}
		f.set(x, y, Cell{r, st})
		if w == 2 {
			f.set(x+1, y, Cell{wideR, st})
		}
		x += w
	}
	return x
}

// Styled 는 색(SGR)이 든 줄을 놓는다.
func (f *Frame) Styled(x, y, max int, t string) {
	if max < 2 {
		return
	}
	s := New(1, max)
	s.noWrap = true
	s.Write([]byte(Sanitize(t)))
	f.Cells(x, y, max, s.g[0].c, s)
}

// Fill 은 (x,y) 부터 w 칸을 배경으로 채운다.
func (f *Frame) Fill(x, y, w int, st Style) {
	if y < 0 || y >= f.Rows {
		return
	}
	for i := 0; i < w && x+i < f.Cols; i++ {
		f.set(x+i, y, Cell{' ', st})
	}
}

func same(a, b Cell) bool {
	if a == b {
		return true
	}
	// 쓴 적 없는 칸과 빈칸은 같아 보인다
	blank := func(c Cell) bool { return c.r == 0 || c.r == ' ' }
	return blank(a) && blank(b) && a.st.BG == b.st.BG && (a.st.At|b.st.At)&(Under|Reverse|Strike) == 0
}

// plain 은 모든 터미널이 폭을 같게 보는 글자인지 본다. 아니면 그 뒤에 커서를 다시 놓는다.
func plain(r rune) bool {
	return r < 0x7f || r >= 0xac00 && r <= 0xd7a3 || r >= 0x4e00 && r <= 0x9fff || r >= 0x3130 && r <= 0x318f
}

// Draw 는 바뀐 칸을 그리는 제어열을 b 에 붙인다. 커서와 색은 부른 쪽이 다시 정한다.
func (f *Frame) Draw(b []byte) []byte {
	if f.full {
		b = append(b, "\x1b[0m\x1b[2J"...)
		for i := range f.old {
			f.old[i] = Cell{}
		}
		for i := range f.oldW {
			f.oldW[i] = false
		}
	}
	cur, known := Style{}, false
	cx, cy := -1, -1
	for y := 0; y < f.Rows; y++ {
		r, o := f.c[y*f.Cols:(y+1)*f.Cols], f.old[y*f.Cols:(y+1)*f.Cols]
		// 앞줄에서 이어지는 줄: 마지막 칸을 쓴 다음 커서를 옮기지 않고 이어 써야 터미널이 한 줄로 안다
		if y > 0 && f.wrap[y-1] {
			p := f.c[(y-1)*f.Cols : y*f.Cols]
			last := f.Cols - 1
			if p[last].r == wideR {
				last--
			}
			if !f.oldW[y-1] || !same(r[0], o[0]) || f.full {
				b = moveTo(b, last, y-1)
				b, cur, known = f.cell(b, p[last], cur, known)
				cx, cy = 0, y
				o[0] = Cell{r: -2} // 반드시 다시 쓴다
			}
		}
		for x := 0; x < f.Cols; x++ {
			if same(r[x], o[x]) && !(x+1 < f.Cols && r[x+1].r == wideR && !same(r[x+1], o[x+1])) {
				continue
			}
			if r[x].r == wideR && x > 0 {
				if o[x-1] == r[x-1] && o[x] == r[x] {
					continue
				}
				x--
			}
			if cx != x || cy != y {
				b = moveTo(b, x, y)
			}
			c := r[x]
			b, cur, known = f.cell(b, c, cur, known)
			o[x] = c
			cx, cy = x+1, y
			if x+1 < f.Cols && r[x+1].r == wideR {
				o[x+1] = r[x+1]
				x++
				cx++
			} else if x+1 < f.Cols && o[x+1].r == wideR {
				o[x+1] = Cell{r: -2}
			}
			if !plain(c.r) || cx >= f.Cols {
				cx = -1
			}
		}
	}
	copy(f.old, f.c)
	copy(f.oldW, f.wrap)
	f.full = false
	return b
}

func moveTo(b []byte, x, y int) []byte {
	b = append(b, "\x1b["...)
	b = strconv.AppendInt(b, int64(y+1), 10)
	b = append(b, ';')
	b = strconv.AppendInt(b, int64(x+1), 10)
	return append(b, 'H')
}

// MoveTo 는 커서를 (x,y) 로 옮기는 제어열을 붙인다.
func MoveTo(b []byte, x, y int) []byte { return moveTo(b, x, y) }

func (f *Frame) cell(b []byte, c Cell, cur Style, known bool) ([]byte, Style, bool) {
	if !known || c.st != cur {
		b = c.st.seq(b)
		cur = c.st
	}
	switch {
	case c.r == 0 || c.r < 0:
		b = append(b, ' ')
	case c.r < 0x80:
		b = append(b, byte(c.r))
	case c.r >= extBase:
		b = append(b, f.ext[c.r-extBase]...)
	default:
		b = utf8.AppendRune(b, c.r)
	}
	return b, cur, true
}
