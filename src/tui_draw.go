package main

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

const (
	minW  = 120
	minH  = 30 // 이보다 낮으면 그리지 않는다
	fullH = 42 // 시안 높이. 이보다 낮으면 가운데 패널과 목록의 줄을 줄인다
)

// 시안의 색. 완료 파랑, HW장애 빨강, 서비스 전 회색. 서비스일자 색(palette)은 이 셋을 쓰지 않는다.
var (
	cNone   = tcell.ColorDefault
	cFg     = tcell.NewHexColor(0xd7dce3)
	cDim    = tcell.NewHexColor(0x7d8794)
	cBg     = tcell.NewHexColor(0x0d1117)
	cRed    = tcell.NewHexColor(0xff5f56)
	cYellow = tcell.NewHexColor(0xfab219)
	cOrange = tcell.NewHexColor(0xec835a)
	cGreen  = tcell.NewHexColor(0x3fb950)
	cCyan   = tcell.NewHexColor(0x39c5cf)
	cSel    = tcell.NewHexColor(0x264f78)
	cTrack  = tcell.NewHexColor(0x21262d)
	cWhite  = tcell.NewHexColor(0xf0f3f6)
	cBar    = tcell.NewHexColor(0x161b22)
	cBorder = tcell.NewHexColor(0x3d4756)
	cDone   = tcell.NewHexColor(0x3987e5)
	cNeed   = tcell.NewHexColor(0x8ec2ff)
	palette = []tcell.Color{tcell.NewHexColor(0xd95926), tcell.NewHexColor(0x199e70), tcell.NewHexColor(0x9085e9), tcell.NewHexColor(0xc98500), tcell.NewHexColor(0xd55181), tcell.NewHexColor(0x39c5cf)}
)

var statusColor = map[Status]tcell.Color{Down: cRed, Ready: cYellow, Incident: cOrange, Plan: cDim, PlanOK: cGreen, Need: cNeed, Done: cDone}

// lowColor 는 8색 터미널용이다. 어두운 색이 바탕에 묻히지 않게 직접 정한다.
var lowColor = map[tcell.Color]tcell.Color{
	cFg: tcell.ColorSilver, cDim: tcell.ColorSilver, cWhite: tcell.ColorSilver, cBorder: tcell.ColorSilver,
	cBg: tcell.ColorBlack, cBar: tcell.ColorBlack, cTrack: tcell.ColorBlack,
	cRed: tcell.ColorMaroon, cYellow: tcell.ColorOlive, cOrange: tcell.ColorOlive, cGreen: tcell.ColorGreen,
	cCyan: tcell.ColorTeal, cDone: tcell.ColorTeal, cNeed: tcell.ColorTeal,
	palette[0]: tcell.ColorMaroon, palette[1]: tcell.ColorGreen, palette[2]: tcell.ColorPurple, palette[3]: tcell.ColorOlive, palette[4]: tcell.ColorPurple,
}

// styleFor 는 칸 색을 터미널 색 수에 맞춘다. 8색 이하에서 선택 줄은 반전으로 보인다.
func styleFor(c cell, colors int) tcell.Style {
	fg, bg := c.fg, c.bg
	if fg == cNone {
		fg = cFg
	}
	if bg == cNone {
		bg = cBg
	}
	if colors >= 16 {
		return tcell.StyleDefault.Foreground(fg).Background(bg).Bold(c.bold)
	}
	if bg == cSel {
		return tcell.StyleDefault.Foreground(tcell.ColorSilver).Background(tcell.ColorBlack).Reverse(true)
	}
	return tcell.StyleDefault.Foreground(lowColor[fg]).Background(lowColor[bg]).Bold(c.bold)
}

type cell struct {
	r      rune
	fg, bg tcell.Color
	bold   bool
	skip   bool // 앞 칸 2칸 글자의 뒷부분
}

// canvas 는 화면 한 장이다. 겹쳐 그린 뒤 한 번에 터미널로 보낸다.
type canvas struct {
	w, h  int
	dy    int // 그리는 줄을 아래로 미는 값
	cells []cell
}

func newCanvas(w, h int) *canvas {
	c := &canvas{w: w, h: h, cells: make([]cell, w*h)}
	c.clear()
	return c
}

func (c *canvas) clear() {
	for i := range c.cells {
		c.cells[i] = cell{r: ' '}
	}
}

// set 은 한 칸을 쓴다. 2칸 글자를 반만 덮으면 남은 반쪽을 빈칸으로 만든다.
func (c *canvas) set(x, y int, v cell) {
	y += c.dy
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	i := y*c.w + x
	if c.cells[i].skip && x > 0 {
		c.cells[i-1].r = ' '
	}
	if x+1 < c.w && c.cells[i+1].skip {
		c.cells[i+1].skip, c.cells[i+1].r = false, ' '
	}
	c.cells[i] = v
}

type opt struct {
	bg   tcell.Color
	bold bool
}

func (c *canvas) put(x, y int, s string, fg tcell.Color, o ...opt) int {
	var p opt
	if len(o) > 0 {
		p = o[0]
	}
	for _, r := range s {
		w := runeWidth(r)
		if x+w > c.w {
			break
		}
		c.set(x, y, cell{r: r, fg: fg, bg: p.bg, bold: p.bold})
		if w == 2 {
			c.set(x+1, y, cell{r: ' ', fg: fg, bg: p.bg})
			if at := y + c.dy; at >= 0 && at < c.h {
				i := at*c.w + x
				c.cells[i].r, c.cells[i+1].skip = r, true
			}
		}
		x += w
	}
	return x
}

func (c *canvas) fill(x, y, w int, bg tcell.Color) {
	for i := range w {
		c.set(x+i, y, cell{r: ' ', bg: bg})
	}
}

func (c *canvas) box(x, y, w, h int, title string) {
	put := func(x, y int, r rune) { c.set(x, y, cell{r: r, fg: cBorder}) }
	for i := 1; i < w-1; i++ {
		put(x+i, y, '─')
		put(x+i, y+h-1, '─')
	}
	for i := 1; i < h-1; i++ {
		put(x, y+i, '│')
		put(x+w-1, y+i, '│')
	}
	put(x, y, '┌')
	put(x+w-1, y, '┐')
	put(x, y+h-1, '└')
	put(x+w-1, y+h-1, '┘')
	c.put(x+2, y, " "+cut(title, w-6)+" ", cCyan, opt{bold: true})
}

var eighths = []rune(" ▏▎▍▌▋▊▉█")

// hbar 는 1/8 칸 단위 가로 막대다.
func (c *canvas) hbar(x, y, w int, ratio float64, fg tcell.Color) {
	e := int(max(0, min(1, ratio))*float64(w*8) + .5)
	if ratio > 0 && e == 0 {
		e = 1
	}
	for i := range w {
		c.set(x+i, y, cell{r: eighths[max(0, min(8, e-i*8))], fg: fg, bg: cTrack})
	}
}

func (c *canvas) flush(scr tcell.Screen) {
	colors := scr.Colors()
	for y := range c.h {
		for x := range c.w {
			v := c.cells[y*c.w+x]
			scr.SetContent(x, y, v.r, nil, styleFor(v, colors))
		}
	}
}

var (
	widthCache = map[rune]int{} // 화면 goroutine 만 쓴다
	widthCell  tcell.CellBuffer
)

// runeWidth 는 tcell 이 계산하는 칸 수와 항상 같다.
func runeWidth(r rune) int {
	if r < 0x7f {
		return 1
	}
	w, ok := widthCache[r]
	if !ok {
		widthCell.Resize(1, 1)
		widthCell.SetContent(0, 0, r, nil, tcell.StyleDefault)
		_, _, _, w = widthCell.GetContent(0, 0)
		widthCache[r] = w
	}
	return w
}

func width(s string) int {
	n := 0
	for _, r := range s {
		n += runeWidth(r)
	}
	return n
}

func cut(s string, n int) string {
	u := 0
	for i, r := range s {
		if u += runeWidth(r); u > n {
			return s[:i]
		}
	}
	return s
}

// pad 는 n 칸 열이다. 다음 열과 붙지 않게 한 칸을 비운다.
func pad(s string, n int) string {
	s = cut(s, n-1)
	return s + strings.Repeat(" ", n-width(s))
}

func padLeft(s string, n int) string { return strings.Repeat(" ", max(0, n-width(s))) + s }

// wrap 은 긴 줄을 w 칸에서 나눈다.
func wrap(s string, w int) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.ReplaceAll(line, "\t", "    ")
		for width(line) > w {
			head := cut(line, w)
			out = append(out, head)
			line = line[len(head):]
		}
		out = append(out, line)
	}
	return out
}
