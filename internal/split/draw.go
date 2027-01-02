package split

import (
	"sort"
	"strings"
	"time"

	"gosh/internal/vt"
	"gosh/internal/width"
)

func c256(n int32) int32 { return n + 1 }

var (
	cYellow, cGreen, cRed, cBlue, cGray = c256(220), c256(77), c256(203), c256(75), c256(245)

	sTitle  = vt.Style{FG: c256(250), BG: c256(236)}
	sCur    = vt.Style{FG: c256(231), BG: c256(25), At: vt.Bold}
	sEdit   = vt.Style{FG: c256(16), BG: cYellow}
	sBar    = vt.Style{FG: c256(252), BG: c256(236)}
	sWhere  = vt.Style{FG: c256(252), BG: c256(234)}
	sLine   = vt.Style{FG: c256(240)}
	sDim    = vt.Style{FG: cGray}
	sText   = vt.Style{}
	sHead   = vt.Style{FG: c256(250), At: vt.Bold}
	sSel    = vt.Style{FG: c256(231), BG: c256(24)}
	sBox    = vt.Style{FG: c256(252), BG: c256(235)}
	sBoxDim = vt.Style{FG: cGray, BG: c256(235)}
	sKey    = vt.Style{FG: cYellow, BG: c256(235), At: vt.Bold}
	sMsg    = vt.Style{FG: cYellow, BG: c256(236), At: vt.Bold}
)

func bg(s vt.Style, n int32) vt.Style { s.BG = n; return s }

func (a *App) hit(r Rect, f func()) { a.hits = append(a.hits, hit{r, f}) }

// dot 은 상태 점이다. 실행 중이면 1초마다 깜빡인다.
func (a *App) dot(p *pane) (string, int32) {
	st := p.st
	if p.full && st == stRun {
		st = stUse
	}
	switch st {
	case stRun:
		if !a.blink {
			return "○", cYellow
		}
		return "●", cYellow
	case stOK:
		return "●", cGreen
	case stFail:
		return "●", cRed
	case stUse:
		return "●", cBlue
	}
	return "●", cGray
}

// draw 는 화면 한 장을 만들어 바뀐 칸만 내보낸다.
func (a *App) draw(now time.Time) {
	a.dirty, a.drawAt = false, now
	f := a.fr
	f.Clear()
	a.hits = a.hits[:0]
	a.pickCheck()
	cx, cy, hide := 0, 0, true
	p := a.cur()
	if p == nil {
		return
	}
	h := a.rows - a.bars()
	if a.big() {
		cx, cy, hide = a.body(p, Rect{0, 0, a.cols, h}, now)
	} else {
		if a.listOn() {
			a.drawList(now)
		}
		for n, r := range a.rects {
			q := a.panes[n]
			if q == nil {
				continue
			}
			x, y, hd := a.body(q, Rect{r.X, r.Y + 1, r.W, r.H - 1}, now)
			if n == a.cn {
				cx, cy, hide = x, y, hd
			}
			a.title(q, r)
		}
		line := sLine
		if a.editing() {
			line.FG = cYellow
		}
		for _, e := range a.edges {
			if e.N.D == "h" {
				for y := e.Line.Y; y < e.Line.Y+e.Line.H; y++ {
					f.Text(e.Line.X, y, 1, "│", line)
				}
			}
		}
	}
	if !a.big() {
		a.crosses()
	}
	a.drawBars(now)
	if a.ui != "" && a.ui != "menu" && a.ui != "size" {
		cx, cy, hide = a.drawBox(now)
	}
	b := f.Draw(make([]byte, 0, 4096))
	if len(b) > 0 && !a.modes.hide {
		b = append([]byte("\x1b[?25l"), b...)
		a.modes.hide = true
	}
	n := len(b)
	was := a.modes
	b = a.mirror(b, cx, cy, hide)
	if was.hide != hide {
		if hide {
			b = append(b, "\x1b[?25l"...)
		} else {
			b = append(b, "\x1b[?25h"...)
		}
	}
	if n == 0 && a.modes == was {
		return // 바뀐 것이 없다
	}
	a.writing = true
	a.outc <- b
}

// crosses 는 나누기 중에 두 방향을 함께 끌 수 있는 곳을 표시한다.
func (a *App) crosses() {
	if !a.editing() {
		return
	}
	st := sEdit
	st.At |= vt.Bold
	for i := range a.edges {
		for j := range a.edges {
			if x, y, ok := meet(&a.edges[i], &a.edges[j]); ok {
				a.fr.Text(x, y, 1, "┼", st)
			}
		}
	}
}

func (a *App) editing() bool { return a.ui == "menu" || a.ui == "size" }

// body 는 칸 하나의 화면을 놓고 커서 자리를 돌려준다.
func (a *App) body(p *pane, r Rect, now time.Time) (cx, cy int, hide bool) {
	s := a.mk
	if s != nil && s.p != p {
		s = nil
	}
	if s != nil && s.hold { // 끄는 동안은 누른 순간의 모습을 보여 준다
		for i := 0; i < r.H && s.top+i < len(s.lines); i++ {
			f, t := s.row(s.top + i)
			a.fr.Cells(r.X, r.Y+i, r.W, vt.Mark(s.lines[s.top+i], f, t), p.scr)
		}
		return 0, 0, true
	}
	mark := func(y int, c []vt.Cell) []vt.Cell {
		if h := a.ch; h != nil && h.p == p && h.on && h.alt == p.scr.Alt() {
			if f, t := h.row(y, len(c)); f < t {
				return vt.Mark(c, f, t)
			}
		}
		return c
	}
	rows, cols := p.scr.Size()
	x, y := p.scr.Cursor()
	var back [][]vt.Cell
	if p.scroll > 0 {
		back = p.scr.Back(p.scroll)
	}
	// 크기를 바꾸는 사이에는 커서 줄이 보이게 맞춘다
	skip := 0
	if rows > r.H && p.scroll == 0 {
		skip = clamp(y-r.H+1, 0, rows-r.H)
	}
	for i := 0; i < r.H; i++ {
		j := i + skip
		if j < len(back) {
			a.fr.Cells(r.X, r.Y+i, r.W, mark(p.scr.Gone-len(back)+j, back[j]), p.scr)
			continue
		}
		if j -= len(back); j >= rows {
			break
		}
		c, wrap := p.scr.Row(j)
		a.fr.Cells(r.X, r.Y+i, r.W, mark(p.scr.Gone+j, c), p.scr)
		if wrap && r.X == 0 && r.W == a.cols && cols == a.cols && i+1 < r.H {
			a.fr.Wrap(r.Y + i)
		}
	}
	if p.scroll > 0 {
		t := " ↑ " + itoa(p.scroll) + "줄 위 · 아무 키나 누르면 맨 아래로 "
		if w := width.String(t); w < r.W {
			a.fr.Text(r.X+r.W-w, r.Y+r.H-1, w, t, sEdit)
		}
		return 0, 0, true
	}
	y -= skip
	if x >= r.W || y >= r.H {
		return 0, 0, true
	}
	return r.X + min(x, r.W-1), r.Y + y, p.scr.HideCursor
}

// title 은 칸 맨 위 제목 줄이다. 나누기 중에는 단추가 보인다.
func (a *App) title(p *pane, r Rect) {
	st := sTitle
	if p.n == a.cn {
		st = sCur
	}
	a.fr.Fill(r.X, r.Y, r.W, st)
	d, c := a.dot(p)
	ds := st
	ds.FG = c
	x := a.fr.Text(r.X+1, r.Y, 2, d, ds) + 2
	end := r.X + r.W
	if a.editing() && r.W >= 34 {
		n := p.n
		for _, b := range []struct {
			t string
			f func()
		}{{" x ", func() { a.focus(n); a.askClose(n) }}, {" □ ", func() { a.focus(n); a.ui = ""; a.toggleBig() }},
			{" - ", func() { a.focus(n); a.split1("v") }}, {" | ", func() { a.focus(n); a.split1("h") }}} {
			end -= 4
			a.fr.Text(end, r.Y, 3, b.t, sEdit)
			a.hit(Rect{end, r.Y, 3, 1}, b.f)
		}
	}
	t := itoa(p.n) + " "
	if p.name != "" {
		t += p.name + " · "
	}
	t += p.where()
	if s := p.app(); s != "" {
		t += " · " + s
	}
	a.fr.Text(x, r.Y, end-x, cutMid(t, end-x), st)
}

// cutMid 은 글이 길면 뒤를 … 로 줄인다.
func cutMid(t string, w int) string {
	if width.String(t) <= w || w < 2 {
		return t
	}
	return width.Truncate(t, w-1) + "…"
}

// cutPath 는 폴더가 길면 앞을 … 로 줄인다 (끝쪽 폴더가 더 쓸모 있다).
func cutPath(t string, w int) string {
	if width.String(t) <= w || w < 2 {
		return t
	}
	rs := []rune(t)
	for len(rs) > 0 && width.Runes(rs) > w-1 {
		rs = rs[1:]
	}
	return "…" + string(rs)
}

// span 은 걸린 시간이다.
func span(d time.Duration) string {
	m := int(d / time.Minute)
	switch {
	case d < time.Minute:
		return itoa(int(d/time.Second)) + "초"
	case m < 60:
		return itoa(m) + "분"
	case m < 48*60:
		return itoa(m/60) + "시간"
	}
	return itoa(m/60/24) + "일"
}

// ago 는 마지막으로 쓴 시각이다. 10분이 지나야 보인다.
func ago(t, now time.Time) string {
	if t.IsZero() || now.Sub(t) < 10*time.Minute {
		return ""
	}
	return span(now.Sub(t)) + " 전 " + t.Format("15:04")
}

func (a *App) word(p *pane, now time.Time) string {
	app := p.app()
	switch {
	case p.running && p.full && app != "":
		return app + " 쓰는 중"
	case p.remoteRun || p.running && p.to == "":
		if d := now.Sub(p.since); d >= 5*time.Second {
			return "실행 중 " + span(d)
		}
		return "실행 중"
	case p.running:
		if p.st == stFail {
			return "ssh · 실패 " + itoa(p.code)
		}
		return "ssh 접속 중"
	case p.st == stOK:
		return "성공"
	case p.st == stFail:
		return "실패 " + itoa(p.code)
	}
	return "대기"
}

// ---------------- 왼쪽 목록 ----------------

func (a *App) drawList(now time.Time) {
	f, w, h := a.fr, listW-1, a.rows-a.bars()
	for y := 0; y < h; y++ {
		f.Text(w, y, 1, "│", sLine)
	}
	y := 0
	f.Text(1, y, w-1, "이 창의 터미널", sHead)
	y++
	if a.editing() {
		f.Text(1, y, w-2, " + 새 터미널 (Enter) ", sEdit)
		a.hit(Rect{0, y, w, 1}, func() { a.ui = ""; a.newPane() })
		y++
	}
	// 자리가 모자라면 폴더 줄, 다음은 상태 줄을 줄인다
	lines := func(full int) int {
		n := 0
		for _, k := range a.order {
			n += full
			if full == 3 && a.panes[k].name == "" {
				n--
			}
			if full == 3 && a.panes[k].memo != "" {
				n++
			}
		}
		return n
	}
	full := 3
	for full > 1 && y+lines(full) > h-3 {
		full--
	}
	for _, n := range a.order {
		p := a.panes[n]
		if y >= h {
			break
		}
		top := y
		st, dim := sText, sDim
		if n == a.cn {
			st, dim = vt.Style{FG: c256(231), BG: c256(238), At: vt.Bold}, vt.Style{FG: c256(250), BG: c256(238)}
		}
		row := func(t string, s vt.Style) {
			if y < h {
				f.Fill(0, y, w, s)
				f.Text(3, y, w-3, t, s)
				y++
			}
		}
		name := cutMid(itoa(n)+" "+p.name, w-3)
		if p.name == "" {
			name = itoa(n) + " " + cutPath(p.where(), w-5) // 이름이 없으면 서버와 폴더가 이름을 대신한다
		}
		row(name, st)
		d, c := a.dot(p)
		ds := st
		ds.FG = c
		f.Text(1, top, 2, d, ds)
		if full >= 2 {
			t := a.word(p, now)
			if s := ago(p.last, now); s != "" && !p.remoteRun && !(p.running && p.to == "") {
				t += " · " + s
			}
			if !a.tree.has(n) {
				t = "숨김 · " + t
			}
			row(cutMid(t, w-3), dim)
		}
		if full >= 3 {
			if p.name != "" {
				row(cutPath(p.where(), w-3), dim)
			}
			if p.memo != "" {
				row(cutMid("✎ "+p.memo, w-3), vt.Style{FG: cYellow, BG: dim.BG})
			}
		}
		k := n
		if a.editing() {
			f.Text(w-3, top, 3, " x ", sEdit)
		}
		a.hit(Rect{0, top, w, y - top}, func() { a.ui = ""; a.focus(k) })
		if a.editing() {
			a.hit(Rect{0, top, w, y - top}, func() { a.ui = ""; a.focus(k); a.open("name") }) // 이름과 메모 바꾸기
			a.hit(Rect{w - 3, top, 3, 1}, func() { a.askClose(k) })
		}
	}
	var ws []*win
	for _, v := range a.wins {
		ws = append(ws, v)
	}
	if len(ws) == 0 || y+2 >= h {
		return
	}
	sort.Slice(ws, func(i, j int) bool { return ws[i].last.After(ws[j].last) })
	y++
	f.Text(1, y, w-1, "다른 창 (누르면 표시)", sHead)
	y++
	for _, v := range ws {
		if y+1 >= h {
			break
		}
		c, t := cGray, "대기"
		switch {
		case v.run && v.ev.To != "":
			c, t = cBlue, "ssh 접속 중"
		case v.run:
			c, t = cYellow, "실행 중 "+span(now.Sub(v.last))
		case v.code != 0:
			c, t = cRed, "실패 "+itoa(v.code)
		}
		if s := ago(v.last, now); s != "" && !v.run {
			t += " · " + s
		}
		n := v.ev.Host + ":" + v.ev.Dir
		if v.run && v.ev.To != "" {
			n = v.ev.To
		}
		f.Text(1, y, 2, "●", vt.Style{FG: c})
		f.Text(3, y, w-3, cutPath(n, w-3), sText)
		f.Text(3, y+1, w-3, cutMid(t, w-3), sDim)
		q := v
		a.hit(Rect{0, y, w, 2}, func() { a.point(q) })
		y += 2
	}
}

// ---------------- 맨 아래 줄 ----------------

var keys = [][2]string{{"", "크게, 원래대로"}, {"Enter", "새 터미널"}, {"1~9", "칸 옮기기"}, {"방향키", "옆 칸으로"}, {"|", "좌우로 나누기"}, {"-", "위아래로 나누기"},
	{"r", "칸 크기"}, {"x", "터미널 닫기"}, {"h", "칸만 빼기"}, {"l", "레이아웃"}, {"n", "이름, 메모"}, {"/", "작업 찾기"}, {"b", "목록"}, {"u", "사용자"}, {"m", "마우스"}, {"q", "모두 끝내기"}, {"Esc", "닫기"}}

func (a *App) drawBars(now time.Time) {
	f, y := a.fr, a.rows-a.bars()
	two := a.bars() == 2
	if a.editing() {
		for i := y; i < a.rows; i++ {
			f.Fill(0, i, a.cols, sEdit)
		}
		if a.ui == "size" {
			f.Text(1, y, a.cols-2, "칸 크기: 방향키로 경계를 옮기고 Enter 로 끝냅니다 (마우스로 경계나 ┼ 를 끌어도 됩니다)", sEdit)
			return
		}
		x := 1
		b := sEdit
		b.At = vt.Bold
		for i, k := range keys {
			name := k[0]
			if i == 0 {
				name = a.keyName
			}
			w := width.String(name) + 1 + width.String(k[1])
			if x+w > a.cols-1 {
				if y+1 >= a.rows {
					break
				}
				x = 1
				y++
			}
			at := x
			x = f.Text(x, y, 20, name, b) + 1
			x = f.Text(x, y, 40, k[1], sEdit)
			key := strings.ToLower(k[0])
			if i == 0 {
				key = "z"
			}
			if key != "1~9" && key != "방향키" {
				a.hit(Rect{at, y, x - at, 1}, func() { a.menuKey(key) })
			}
			x += 2
		}
		return
	}
	p := a.cur()
	status, lk := p.bar()
	st := y
	if two && a.big() {
		f.Fill(0, y, a.cols, sWhere)
		x := 1
		for _, n := range a.nums() { // 다른 칸의 상태도 점으로 보인다
			q := a.panes[n]
			d, c := a.dot(q)
			x = f.Text(x, y, 2, d, vt.Style{FG: c, BG: sWhere.BG})
			ns := sWhere
			if n == a.cn {
				ns = vt.Style{FG: c256(231), BG: c256(25), At: vt.Bold}
			}
			x = f.Text(x, y, 2, itoa(n), ns) + 1
		}
		t := " "
		if p.name != "" {
			t += p.name + " · "
		}
		if s := p.app(); s != "" {
			t += s + " · "
		}
		t += p.where()
		if p.running && now.Sub(p.since) >= time.Minute {
			t += " · " + span(now.Sub(p.since)) + "째"
		}
		if p.memo != "" {
			t += " · 메모: " + p.memo
		}
		back := a.keyName + " 두 번: 나눈 화면으로 "
		w := width.String(back)
		f.Text(x, y, a.cols-x-w-1, cutMid(t, a.cols-x-w-1), sWhere)
		f.Text(a.cols-w, y, w, back, vt.Style{FG: cYellow, BG: sWhere.BG})
		st = y + 1
	}
	f.Fill(0, st, a.cols, sBar)
	right := " " + a.who + "@" + a.host + " " + now.Format("15:04") + " "
	if h := p.at(); h != a.host {
		right = " " + h + " " + now.Format("15:04") + " " // ssh 로 들어가 있으면 그 서버
	}
	if a.user != "" && a.user != "-" {
		right = " " + a.user + right
	}
	if a.split2() && a.inner() && a.cols >= copyHint {
		right = " 복사 Shift+끌기 ·" + right // 마우스를 받는 동안은 그냥 끌면 복사되지 않는다
	}
	rw := width.String(right)
	if rw > a.cols/2 {
		right, rw = "", 0
	}
	if a.msg != "" && !asking(status) {
		f.Text(1, st, a.cols-rw-2, cutMid(a.msg, a.cols-rw-2), sMsg)
	} else {
		f.Styled(0, st, a.cols-rw, status)
	}
	f.Text(a.cols-rw, st, rw, right, vt.Style{FG: cGray, BG: sBar.BG})
	if two && !a.big() && lk != "" {
		f.Styled(0, st+1, a.cols, lk)
	} else if two && !a.big() && !a.listOn() {
		// 목록을 숨겼을 때는 점으로 다른 칸을 본다
		x := 1
		for _, n := range a.order {
			q := a.panes[n]
			d, c := a.dot(q)
			x = f.Text(x, st+1, 2, d, vt.Style{FG: c})
			x = f.Text(x, st+1, a.cols-x, itoa(n)+" "+cutMid(q.label(), 16), sDim) + 2
			if x > a.cols-8 {
				break
			}
		}
	}
}

// asking 은 안쪽 gosh 가 상태줄로 알리거나 묻는 중인지이다 (붙여넣기 확인, 위험 명령 확인 등).
// 가리면 아무 키나 쳤다가 붙여넣은 글이 버려지므로, 바깥의 안내보다 먼저 보인다.
func asking(status string) bool {
	return strings.Contains(status, "\x1b[1;33;48;5;236m") || strings.Contains(status, "확인: ")
}
