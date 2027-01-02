package split

import (
	"bytes"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gosh/internal/hangul"
	"gosh/internal/vt"
)

// arrowOnly 는 같은 방향키만 이어진 조각인지이다.
func arrowOnly(b []byte) bool {
	if len(b) < 3 || len(b)%3 != 0 || b[2] != 'A' && b[2] != 'B' {
		return false
	}
	for i := 0; i < len(b); i += 3 {
		if b[i] != 0x1b || b[i+1] != '[' && b[i+1] != 'O' || b[i+2] != b[2] {
			return false
		}
	}
	return true
}

// input 은 바깥 터미널에서 온 키다. 나누기 키와 마우스만 골라내고 나머지는 지금 칸에 그대로 넘긴다.
func (a *App) input(b []byte) {
	if len(a.hold) > 0 {
		b = append(a.hold, b...)
		a.hold = nil
	}
	// 나누기 키나 마우스가 두 조각으로 왔으면 잠깐 기다린다
	if i := bytes.LastIndexByte(b, 0x1b); i >= 0 && len(b)-i < 32 {
		t := b[i:]
		if len(t) > 2 && (len(t) < len(a.split) && strings.HasPrefix(a.split, string(t)) || strings.HasPrefix(altArrow, string(t))) ||
			a.grab() && len(t) > 2 && t[1] == '[' && t[2] == '<' && bytes.IndexAny(t, "Mm") < 0 {
			a.hold, a.holdAt = append([]byte(nil), t...), time.Now().Add(30*time.Millisecond)
			b = b[:i]
		}
	}
	if len(b) > 0 {
		a.feed(b)
	}
}

// grab 은 지금 마우스를 받고 있는지이다.
func (a *App) grab() bool { return a.modes.mouse != 0 }

func (a *App) feed(b []byte) {
	for len(b) > 0 && !a.quit {
		if a.ui != "" {
			n := a.uiKey(b)
			b = b[n:]
			continue
		}
		i := strings.Index(string(b), a.split)
		if j, n, dir := a.moveKey(b); j >= 0 && (i < 0 || j < i) {
			a.toPane(b[:j])
			b = b[j+n:]
			a.focus(near(a.rects, a.cn, dir))
			continue
		}
		if a.grab() {
			if j := bytes.Index(b, []byte("\x1b[<")); j >= 0 && (i < 0 || j < i) {
				a.toPane(b[:j])
				m, n := parseMouse(b[j:])
				if n == 0 {
					return
				}
				b = b[j+n:]
				a.mouse(m)
				continue
			}
		}
		if i < 0 {
			a.toPane(b)
			return
		}
		a.toPane(b[:i])
		b = b[i+len(a.split):]
		a.open("menu")
	}
}

const altArrow = "\x1b[1;3" // 뒤에 A·B·C·D. Alt 를 ESC 로 보내는 터미널은 ESC ESC [ A

// moveKey 는 F8 없이 옆 칸으로 가는 Alt+방향키를 찾는다 (자리, 길이, 방향).
// 전체 화면 프로그램이 쓸 수 있는 키라, 크게 보고 있거나 옮길 칸이 없으면 그대로 넘긴다.
func (a *App) moveKey(b []byte) (i, n int, dir byte) {
	p := a.cur()
	if p == nil || p.full && a.big() || len(a.rects) < 2 {
		return -1, 0, 0
	}
	for i = range b {
		t := b[i:]
		switch {
		case t[0] != 0x1b:
			continue
		case len(t) > len(altArrow) && string(t[:len(altArrow)]) == altArrow:
			n = len(altArrow) + 1
		case len(t) > 3 && t[1] == 0x1b && (t[2] == '[' || t[2] == 'O') && !p.scr.Alt(): // vim 에서 Esc 다음 방향키를 빨리 친 것과 같은 모양
			n = 4
		default:
			continue
		}
		if c := t[n-1]; c >= 'A' && c <= 'D' {
			return i, n, "udrl"[c-'A']
		}
	}
	return -1, 0, 0
}

const pgUp, pgDn = "\x1b[5~", "\x1b[6~"

// toPane 은 키를 지금 칸에 넘긴다.
func (a *App) toPane(b []byte) {
	p := a.cur()
	if len(b) == 0 || p == nil {
		return
	}
	a.shiftAt = time.Time{}
	if b[0] >= ' ' {
		a.typedAt = time.Now()
	}
	if len(b) >= 6 && arrowOnly(b) && !p.full && !p.scr.Alt() && !p.scr.AppCursor {
		// 휠: 방향키가 여러 개 한꺼번에 왔다 → 명령 기록이 아니라 지난 출력을 올려 본다
		d := len(b) / 3
		if b[2] == 'B' {
			d = -d
		}
		a.scrollBy(p, d)
		return
	}
	if p.scroll > 0 {
		switch string(b) {
		case pgUp:
			a.scrollPage(p, 1)
			return
		case pgDn:
			a.scrollPage(p, -1)
			return
		case "\x1b":
			a.scrollBy(p, -p.scroll)
			return
		}
		p.scroll = 0
		a.dirty = true
	}
	p.last = time.Now()
	p.write(b)
}

func (a *App) scrollPage(p *pane, dir int) { a.scrollBy(p, dir*max(p.rows-2, 1)) }

func (a *App) scrollBy(p *pane, d int) {
	if p.scr.Alt() {
		return
	}
	n := max(p.scroll+d, 0)
	if n > 0 {
		n = len(p.scr.Back(n))
	}
	p.scroll, p.pushed, a.dirty = n, p.scr.Pushed(), true
}

// ---------------- 마우스 ----------------

type mouseEv struct {
	b, x, y int
	up      bool
}

func parseMouse(b []byte) (m mouseEv, n int) {
	i := bytes.IndexAny(b, "Mm")
	if i < 0 {
		return m, 0
	}
	f := strings.Split(string(b[3:i]), ";")
	if len(f) != 3 {
		return m, i + 1
	}
	m.b, _ = strconv.Atoi(f[0])
	m.x, _ = strconv.Atoi(f[1])
	m.y, _ = strconv.Atoi(f[2])
	m.x--
	m.y--
	m.up = b[i] == 'm'
	return m, i + 1
}

func (a *App) mouse(m mouseEv) {
	wheel := m.b&64 != 0
	move := m.b&32 != 0
	btn := m.b & 3
	if m.b >= 128 {
		return // 앞으로·뒤로 단추
	}
	if a.drag != nil {
		if m.up || !move {
			a.drag = nil
			a.applySizes()
			return
		}
		a.dragTo(m.x, m.y)
		return
	}
	if s := a.mk; s != nil && s.hold && !wheel {
		switch {
		case move:
			a.pickMove(m.x, m.y)
			return
		case m.up:
			a.pickEnd()
			return
		}
		a.pickClear() // 놓은 것을 놓쳤다
	}
	p := a.cur()
	if wheel {
		a.wheel(m, btn)
		return
	}
	if move && btn == 3 && a.hover(m) {
		return
	}
	if move || m.up {
		if a.ui == "" && (a.passed || move && btn == 3 && a.inner()) {
			a.forward(p, m)
		}
		a.passed = a.passed && !m.up
		return
	}
	a.passed = false
	hits := a.hits
	if a.ui == "pop" {
		for _, h := range hits[a.popHit:] {
			if h.r.has(m.x, m.y) {
				h.do()
				a.dirty = true
				return
			}
		}
		a.ui, hits = "", hits[:a.popHit]
	}
	a.dirty = true
	if btn == 0 {
		for i := len(hits) - 1; i >= 0; i-- {
			if hits[i].r.has(m.x, m.y) {
				hits[i].do()
				return
			}
		}
	}
	if a.ui != "" && a.ui != "menu" && a.ui != "size" {
		return // 상자 밖을 눌러도 쓰던 글을 잃지 않게 그대로 둔다
	}
	if a.big() {
		if a.ui == "" && a.inner() {
			a.passed = true
			a.forward(p, m)
		}
		return
	}
	if btn == 0 && (a.ui != "" || a.mouseMode == "pass") {
		near := 0
		if a.ui != "" {
			near = 1
		}
		if a.drag = grab(a.edges, m.x, m.y, near); a.drag != nil {
			return
		}
	}
	n := a.paneAt(m.x, m.y)
	if n == 0 {
		return
	}
	if n == a.cn && a.ui == "" && a.inner() {
		a.passed = true
		a.forward(p, m)
		return
	}
	a.ui = ""
	if n != a.cn {
		a.focus(n) // 칸을 옮기는 누르기는 안의 프로그램에 넘기지 않는다
	}
	if !a.live() {
		return
	}
	switch btn {
	case 0:
		if m.b&(4|16) != 0 && a.extend(m.x, m.y) { // Shift 는 터미널이 먼저 쓰기도 한다 (hover)
			return
		}
		a.pickStart(m.x, m.y)
	case 1:
		a.pasteFrom(true)
	case 2:
		a.ui, a.popX, a.popY = "pop", m.x, m.y
	}
}

// wheel 은 마우스가 있는 칸을 굴린다. 칸을 옮기지는 않는다.
func (a *App) wheel(m mouseEv, btn int) {
	d := map[int]int{0: 3, 1: -3}[btn]
	if a.ui != "" && a.ui != "menu" && a.ui != "size" {
		a.uiScroll(-d)
		return
	}
	p := a.cur()
	if !a.big() {
		if p = a.panes[a.paneAt(m.x, m.y)]; p == nil {
			return
		}
	}
	switch {
	case d == 0:
	case p == a.cur() && a.ui == "" && a.inner():
		a.forward(p, m)
	case p.scr.Alt(): // less·vim: 터미널이 그러듯 방향키로 바꿔 준다
		k := map[bool]string{true: "A", false: "B"}[d > 0]
		if p.scr.AppCursor {
			k = "\x1bO" + k
		} else {
			k = "\x1b[" + k
		}
		p.write([]byte(strings.Repeat(k, 3)))
	default:
		a.scrollBy(p, d)
	}
}

func (a *App) dragTo(x, y int) {
	// 두 방향을 함께 끌다가 한쪽이 막히면 다른 쪽만이라도 따라간다
	if !a.pull(x, y, "hv") && !a.pull(x, y, "h") && !a.pull(x, y, "v") {
		return
	}
	a.relayout()
	a.sizesSoon(80 * time.Millisecond)
}

// pull 은 끄는 경계 가운데 방향이 dirs 인 것을 (x, y) 로 옮긴다. 칸이 너무 작아지면 그대로 둔다.
func (a *App) pull(x, y int, dirs string) bool {
	old := make([]float64, len(a.drag))
	n := 0
	for i, k := range a.drag {
		old[i] = k.R
		if !strings.Contains(dirs, k.D) {
			continue
		}
		in, ok := a.tree.frame(k, a.area) // 바깥 경계가 먼저 움직였으면 안쪽 네모도 달라졌다
		if !ok {
			continue
		}
		n++
		if k.D == "h" {
			k.R = float64(clamp(x-in.X, minSide(in.W, tinyW), in.W-1-minSide(in.W, tinyW))) / float64(max(in.W-1, 1))
		} else {
			k.R = float64(clamp(y-in.Y, minSide(in.H, tinyH+1), in.H-minSide(in.H, tinyH+1))) / float64(max(in.H, 1))
		}
	}
	m := map[int]Rect{}
	a.tree.place(a.area, m, nil)
	if n > 0 && fits(m) {
		return true
	}
	for i, k := range a.drag {
		k.R = old[i]
	}
	return false
}

func minSide(total, want int) int { return min(want, max(total/2-1, 1)) }

// forward 는 마우스를 쓰는 프로그램(srv_handover 등)에 칸 안의 자리로 바꿔 넘긴다.
func (a *App) forward(p *pane, m mouseEv) {
	if p == nil || p.scr.Mouse == 0 {
		return
	}
	r, y0 := a.rects[a.cn], 1
	if a.big() {
		r, y0 = Rect{0, 0, a.cols, a.rows - a.bars()}, 0
	}
	x, y := m.x-r.X, m.y-r.Y-y0
	if x < 0 || y < 0 || x >= p.col || y >= p.rows {
		return
	}
	if m.b&32 != 0 && (p.scr.Mouse < 1002 || p.scr.Mouse == 1002 && m.b&3 == 3) || m.up && p.scr.Mouse == 9 {
		return
	}
	p.last = time.Now()
	if p.scr.MouseSGR {
		f := "M"
		if m.up {
			f = "m"
		}
		p.write([]byte("\x1b[<" + itoa(m.b) + ";" + itoa(x+1) + ";" + itoa(y+1) + f))
		return
	}
	b := m.b
	if m.up {
		b = b&^3 | 3
	}
	if x < 222 && y < 222 {
		p.write([]byte{0x1b, '[', 'M', byte(32 + b), byte(33 + x), byte(33 + y)})
	}
}

// ---------------- 키 풀기와 글상자 ----------------

// readKey 는 상자·메뉴에서 쓸 키 하나를 읽는다.
func readKey(b []byte) (k string, n int) {
	if b[0] == 0x1b {
		if len(b) == 1 {
			return "esc", 1
		}
		if b[1] == '[' || b[1] == 'O' {
			i := 2
			for i < len(b) && (b[i] < 0x40 || b[i] > 0x7e) {
				i++
			}
			if i >= len(b) {
				return "", len(b)
			}
			s := string(b[2 : i+1])
			switch s {
			case "A":
				return "up", i + 1
			case "B":
				return "down", i + 1
			case "C":
				return "right", i + 1
			case "D":
				return "left", i + 1
			case "5~":
				return "pgup", i + 1
			case "6~":
				return "pgdn", i + 1
			case "Z":
				return "btab", i + 1
			case "20~":
				return "han", i + 1
			case "200~":
				e := bytes.Index(b, []byte("\x1b[201~"))
				if e < 0 {
					return "paste:" + string(b[i+1:]), len(b)
				}
				return "paste:" + string(b[i+1:e]), e + 6
			}
			return "", i + 1
		}
		return "esc", 1
	}
	switch b[0] {
	case '\r', '\n':
		return "enter", 1
	case '\t':
		return "tab", 1
	case 0x7f, 8:
		return "back", 1
	case 0:
		return "han", 1
	case 0x15:
		return "clear", 1
	case 3:
		return "esc", 1
	}
	if b[0] < 0x20 {
		return "", 1
	}
	_, n = utf8.DecodeRune(b)
	return string(b[:n]), n
}

// field 는 이름·메모·찾을 글자를 적는 한 줄이다. 한글 입력은 평소 gosh 와 같은 Ctrl+Space 를 쓴다.
type field struct {
	v   []rune
	ham hangul.Automaton
	kr  bool
	max int
}

func (f *field) set(s string, max int) {
	f.v, f.max = []rune(s), max
	f.ham.Flush()
}

func (f *field) done() string {
	f.put(f.ham.Flush())
	return strings.TrimSpace(string(f.v))
}

func (f *field) text() string { return string(f.v) + f.ham.Preedit() }

func (f *field) put(s string) {
	for _, r := range s {
		if r >= 0x20 && r != 0x7f && len(f.v) < f.max {
			f.v = append(f.v, r)
		}
	}
}

// key 는 글자 키를 처리하고, 글이 바뀌었으면 true.
func (f *field) key(k string) bool {
	switch {
	case k == "han":
		f.put(f.ham.Flush())
		f.kr = !f.kr
	case k == "back":
		if !f.ham.Backspace() && len(f.v) > 0 {
			f.v = f.v[:len(f.v)-1]
		}
	case k == "clear":
		f.ham.Flush()
		f.v = f.v[:0]
	case strings.HasPrefix(k, "paste:"):
		f.put(f.ham.Flush())
		f.put(strings.TrimSpace(strings.Join(strings.Fields(k[6:]), " ")))
	case utf8.RuneCountInString(k) == 1:
		r, _ := utf8.DecodeRuneInString(k)
		if f.kr {
			if c, ok := f.ham.Feed(r); ok {
				f.put(c)
				return true
			}
			f.put(f.ham.Flush())
		}
		f.put(k)
	default:
		return false
	}
	return true
}

// jamo 는 시스템 한글 입력기가 켜져 있어도 메뉴 글쇠가 듣게 한다.
var jamo = map[string]string{"ㅋ": "z", "ㅠ": "b", "ㅜ": "n", "ㅣ": "l", "ㅊ": "c", "ㅕ": "u", "ㄱ": "r", "ㅗ": "h", "ㅌ": "x", "ㅡ": "m", "ㄹ": "f", "ㅂ": "q", "ㄴ": "s", "ㅛ": "y", "ㅁ": "a"}

// mirror 는 바깥 터미널의 모드를 지금 칸에 맞추는 제어열이다. 바뀐 것만 보낸다.
func (a *App) mirror(b []byte, x, y int, hide bool) []byte {
	p := a.cur()
	w := modes{hide: hide, x: x, y: y}
	if p != nil && a.ui == "" {
		w.app, w.pad, w.paste, w.shape = p.scr.AppCursor, p.scr.AppKeypad, p.scr.Bracket, p.scr.Shape
		if a.inner() {
			w.mouse = p.scr.Mouse
		}
	}
	if a.ui != "" {
		w.paste = true
	}
	if a.ui != "" || a.live() {
		w.mouse = max(w.mouse, 1002)
		if a.ch != nil && a.ui == "" {
			w.mouse = 1003 // 고른 것이 있는 동안만: Shift 를 누른 채 멈춘 자리를 안다
		}
	}
	set := func(was, is bool, n string) {
		if was != is {
			b = append(b, "\x1b[?"+n+map[bool]string{true: "h", false: "l"}[is]...)
		}
	}
	o := a.modes
	set(o.app, w.app, "1")
	set(o.paste, w.paste, "2004")
	if o.pad != w.pad {
		b = append(b, map[bool]string{true: "\x1b=", false: "\x1b>"}[w.pad]...)
	}
	if o.mouse != w.mouse {
		if o.mouse != 0 {
			b = append(b, "\x1b[?"+itoa(o.mouse)+"l"...)
		}
		if w.mouse != 0 {
			b = append(b, "\x1b[?"+itoa(w.mouse)+"h\x1b[?1006h"...)
		} else {
			b = append(b, "\x1b[?1006l"...)
		}
	}
	if o.shape != w.shape {
		b = append(b, "\x1b["+itoa(w.shape)+" q"...)
	}
	a.modes = w
	if !hide {
		b = vt.MoveTo(b, x, y)
	}
	return b
}
