package split

import (
	"encoding/base64"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gosh/internal/vt"
)

// 칸 안에서 골라 복사하기.
//
// 터미널은 칸을 모르므로, 끌면 옆 칸과 목록까지 한 줄로 고른다. 그래서 나눈 화면에서는 바깥 프로그램이
// 마우스를 받아 누른 칸 안에서만 고르고, 고른 글을 X 의 복사 자리에 직접 넣는다 (internal/xclip).
type picked struct {
	p      *pane
	lines  [][]vt.Cell // 누른 순간의 모습: 지난 출력의 아래쪽과 화면. 끄는 동안 새 출력이 와도 흔들리지 않는다
	wrap   []bool
	up     int // lines 에서 지난 출력의 줄 수
	top    int // 칸 맨 위에 보이는 줄
	pushed int
	ax, ay int // 누른 자리
	bx, by int // 지금 자리
	unit   int // 1 글자 · 2 단어 · 3 줄
	hold   bool
	on     bool // 고른 것이 있다
	rows   int
	cols   int
	out    int // 칸 위(-)·아래(+)로 나가 있다
	at     time.Time
}

const pickStep = 200 // 위로 끌고 나갈 때 지난 출력을 더 읽는 줄 수

// split2 는 나눈 모습이 보이는지이다. 칸 하나만 창 전체로 보이면 마우스를 받지 않고 터미널에 맡긴다.
func (a *App) split2() bool { return !a.big() && (len(a.rects) > 1 || a.listOn()) }

// live 는 F8 을 누르지 않아도 마우스를 받는지이다.
func (a *App) live() bool { return a.mouseMode != "none" && a.split2() }

// inner 는 지금 칸의 프로그램에 마우스를 넘기는지이다. 나눈 동안에는 F8 m 으로 켰을 때만 넘긴다.
// 크게 본 동안에는 평소처럼 넘기되, vim 은 누르면 비주얼 모드가 되므로 빼고, 무엇이 도는지 모르는 ssh 너머도 뺀다.
func (a *App) inner() bool {
	p := a.cur()
	if p == nil || p.scr.Mouse == 0 {
		return false
	}
	if a.mouseMode == "pass" {
		return true
	}
	if !a.big() {
		return false
	}
	c := p.cmd
	if p.to != "" || p.rhost != "" {
		if c = p.rcmd; c == "" {
			return false
		}
	}
	return !vimCmd(c)
}

// vimCmd 는 명령줄 어딘가에서 vim 을 띄우는지이다 (cd 폴더; vim 파일, sudo vim 파일).
func vimCmd(c string) bool {
	for _, w := range strings.FieldsFunc(c, func(r rune) bool { return strings.ContainsRune(" \t;|&()`'\"", r) }) {
		switch w[strings.LastIndexByte(w, '/')+1:] {
		case "vim", "vi", "view", "vimdiff", "gvim", "ex", "nvim", "visudo", "vipw", "vigr", "crontab", "git":
			return true // 뒤의 것들은 vim 을 편집기로 띄운다
		}
	}
	return false
}

// paneAt 은 그 자리의 칸이다. 없으면 0.
func (a *App) paneAt(x, y int) int {
	for n, r := range a.rects {
		if r.has(x, y) && a.panes[n] != nil {
			return n
		}
	}
	return 0
}

// pickStart 는 지금 칸에서 누른 자리를 기억한다. 제목 줄이면 아무 일도 없다.
func (a *App) pickStart(x, y int) {
	p, r := a.cur(), a.rects[a.cn]
	a.pickClear()
	if p == nil || y <= r.Y {
		return
	}
	now := time.Now()
	if now.Sub(a.clickAt) < 400*time.Millisecond && a.clickX == x && a.clickY == y {
		a.clicks = a.clicks%3 + 1
	} else {
		a.clicks = 1
	}
	a.clickAt, a.clickX, a.clickY = now, x, y
	s := &picked{p: p, pushed: p.scr.Pushed(), unit: a.clicks, hold: true, rows: p.rows, cols: p.col}
	up := p.scroll
	if p.running {
		up += pickStep // 출력이 이어지면 끄는 동안 더 읽을 수 없어 미리 읽어 둔다
	}
	s.lines, s.wrap = p.scr.View(up)
	s.up = len(s.lines) - p.rows
	s.top = max(s.up-p.scroll, 0)
	s.ax, s.ay = clamp(x-r.X, 0, r.W-1), clamp(s.top+y-r.Y-1, 0, len(s.lines)-1)
	s.bx, s.by = s.ax, s.ay
	s.on = s.unit > 1
	a.mk, a.dirty = s, true
}

// pickMove 는 끄는 중이다. 칸 밖으로 나가도 그 칸 안에서만 고른다.
func (a *App) pickMove(x, y int) {
	s, r := a.mk, a.rects[a.cn]
	h := r.H - 1
	row := y - r.Y - 1
	s.out = 0
	if row < 0 {
		s.out = -1
	} else if row >= h {
		s.out = 1
	}
	s.bx, s.by = clamp(x-r.X, 0, r.W-1), clamp(s.top+clamp(row, 0, h-1), 0, len(s.lines)-1)
	s.on = s.on || s.bx != s.ax || s.by != s.ay
	s.at = time.Now()
	if s.out == 0 {
		s.at = time.Time{}
	}
	a.dirty = true
}

// pickTick 은 누른 채 칸 위나 아래로 나가 있는 동안 한 줄씩 굴린다.
func (a *App) pickTick(now time.Time) {
	s := a.mk
	if s == nil || !s.hold || s.out == 0 || now.Before(s.at) {
		return
	}
	s.at = now.Add(40 * time.Millisecond)
	h := a.rects[a.cn].H - 1
	if s.out < 0 {
		if s.top == 0 && s.pushed == s.p.scr.Pushed() && !s.p.scr.Alt() { // 그사이 줄이 밀려나지 않았을 때만 더 읽는다
			l, w := s.p.scr.View(s.up + pickStep)
			if d := len(l) - s.p.rows - s.up; d > 0 {
				s.lines, s.wrap = append(l[:s.up+d:s.up+d], s.lines[s.up:]...), append(w[:s.up+d:s.up+d], s.wrap[s.up:]...)
				s.up, s.top, s.ay = s.up+d, d, s.ay+d
			}
		}
		if s.top > 0 {
			s.top--
		}
		s.by = s.top
	} else {
		if s.top+h < len(s.lines) {
			s.top++
		}
		s.by = min(s.top+h, len(s.lines)) - 1
	}
	s.on, a.dirty = true, true
}

// pickEnd 는 단추를 놓은 것이다: 고른 것이 있으면 복사한다.
func (a *App) pickEnd() {
	s := a.mk
	s.hold, s.out, a.dirty = false, 0, true
	t := ""
	if s.on {
		t = s.text()
	}
	if strings.TrimSpace(t) == "" {
		a.mk = nil
		return
	}
	// 끄는 동안 굴렸으면 보던 자리에 그대로 둔다
	if s.p.scroll = s.up - s.top; s.p.scroll > 0 {
		s.p.scroll += s.p.scr.Pushed() - s.pushed
	}
	s.p.pushed = s.p.scr.Pushed()
	a.copy(t)
}

func (a *App) pickClear() {
	if a.mk != nil {
		a.mk, a.dirty = nil, true
	}
}

// pickCheck 는 고른 자리의 글이 바뀌었으면 표시를 지운다.
func (a *App) pickCheck() {
	s := a.mk
	if s == nil {
		return
	}
	if a.panes[s.p.n] != s.p || s.p.rows != s.rows || s.p.col != s.cols || a.big() || !s.hold && s.p.scr.Pushed() != s.pushed {
		a.mk = nil
		return
	}
	if s.hold {
		return
	}
	_, ay, _, by := s.span()
	for y := max(ay, s.up); y <= by && y < len(s.lines); y++ {
		if !s.p.scr.Same(y-s.up, s.lines[y]) {
			a.mk = nil
			return
		}
	}
}

func wordRune(t string) bool {
	r, _ := utf8.DecodeRuneInString(t)
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-#%&+,./=?@\\_~·", r) // GNOME Terminal 과 같게
}

// span 은 고른 처음과 끝이다 (끝 칸까지 든다).
func (s *picked) span() (ax, ay, bx, by int) {
	ax, ay, bx, by = s.ax, s.ay, s.bx, s.by
	if by < ay || by == ay && bx < ax {
		ax, ay, bx, by = bx, by, ax, ay
	}
	word := func(x, y int) bool {
		if x >= len(s.lines[y]) {
			return false
		}
		if vt.Wide(s.lines[y], x) {
			x--
		}
		return wordRune(s.p.scr.Text(s.lines[y][x : x+1]))
	}
	switch s.unit {
	case 2:
		if word(ax, ay) {
			for {
				if ax > 0 && word(ax-1, ay) {
					ax--
				} else if n := ay - 1; ax == 0 && n >= 0 && s.wrap[n] && len(s.lines[n]) > 0 && word(len(s.lines[n])-1, n) {
					ax, ay = len(s.lines[n])-1, n
				} else {
					break
				}
			}
		}
		if word(bx, by) {
			for {
				if bx+1 < len(s.lines[by]) && word(bx+1, by) {
					bx++
				} else if bx+1 == len(s.lines[by]) && s.wrap[by] && by+1 < len(s.lines) && word(0, by+1) {
					bx, by = 0, by+1
				} else {
					break
				}
			}
		}
	case 3:
		for ay > 0 && s.wrap[ay-1] {
			ay--
		}
		for by+1 < len(s.lines) && s.wrap[by] {
			by++
		}
		ax, bx = 0, max(len(s.lines[by])-1, 0)
	}
	if vt.Wide(s.lines[ay], ax) {
		ax--
	}
	if vt.Wide(s.lines[by], bx+1) {
		bx++
	}
	return
}

// lenUp 은 lines 에서 화면 첫 줄의 번호다.
func (s *picked) lenUp() int {
	if s == nil {
		return 0
	}
	return s.up
}

// row 는 y 번째 줄에서 고른 부분 [a, b) 다.
func (s *picked) row(y int) (from, to int) {
	if !s.on {
		return 0, 0
	}
	ax, ay, bx, by := s.span()
	if y < ay || y > by {
		return 0, 0
	}
	from, to = 0, len(s.lines[y])
	if y == ay {
		from = ax
	}
	if y == by {
		to = min(bx+1, to)
	}
	return min(from, to), to
}

// text 는 고른 글이다. 칸이 좁아 접힌 줄은 한 줄로 잇는다.
func (s *picked) text() string {
	var b strings.Builder
	_, ay, _, by := s.span()
	for y := ay; y <= by; y++ {
		f, t := s.row(y)
		l := s.p.scr.Text(s.lines[y][f:t])
		if s.wrap[y] && t == len(s.lines[y]) {
			b.WriteString(l)
			continue
		}
		if t == len(s.lines[y]) || strings.TrimRight(s.p.scr.Text(s.lines[y][t:]), " ") == "" {
			l = strings.TrimRight(l, " ") // 줄 끝의 빈칸은 쓴 글이 아니다
		}
		b.WriteString(l)
		if y < by {
			b.WriteByte('\n')
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// ---------------- 복사와 붙여넣기 ----------------

func (a *App) copy(t string) {
	a.kept = t
	say := "복사했습니다"
	if n := strings.Count(t, "\n") + 1; n > 1 {
		say += " (" + itoa(n) + "줄)"
	}
	if a.clip == nil {
		a.say(say+". DISPLAY 가 없어 이 창 안에서만 붙습니다. 밖으로는 Shift 를 누른 채 끕니다", 4*time.Second)
		if len(t) < 70<<10 { // 이 방법을 아는 터미널이면 밖에도 들어간다 (GNOME Terminal 은 모른다)
			a.osc = []byte("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(t)) + "\x07")
		}
		return
	}
	a.say(say, 1500*time.Millisecond)
	go func() {
		if err := a.clip.Set(t); err != nil {
			a.do(func() {
				a.say("밖으로는 복사하지 못했습니다: "+err.Error()+". 이 창 안에서만 붙습니다. 밖으로는 Shift 를 누른 채 끕니다", 5*time.Second)
			})
		}
	}()
}

// pasteFrom 은 복사해 둔 글을 지금 칸에 붙인다. primary 면 마지막으로 끌어서 고른 글이다.
func (a *App) pasteFrom(primary bool) {
	p := a.cur()
	if p == nil {
		return
	}
	if a.clip == nil {
		a.paste(p, a.kept)
		return
	}
	go func() {
		t, err := a.clip.Get(primary)
		a.do(func() {
			if err != nil {
				if t = a.kept; t == "" {
					a.say("붙여넣지 못했습니다: "+err.Error(), 4*time.Second)
				}
			}
			a.paste(p, t)
		})
	}()
}

func (a *App) paste(p *pane, t string) {
	if t == "" || a.panes[p.n] != p {
		return
	}
	t = strings.NewReplacer("\r\n", "\r", "\n", "\r").Replace(t)
	t = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\r' && r != '\t' || r == 0x7f || r >= 0x80 && r < 0xa0 {
			return -1 // 붙여넣은 글이 키처럼 움직이지 않게 한다
		}
		return r
	}, t)
	if p.scr.Bracket {
		t = "\x1b[200~" + t + "\x1b[201~"
	}
	a.pickClear()
	p.scroll, p.last, a.dirty = 0, time.Now(), true
	p.write([]byte(t))
}

// ---------------- 오른쪽 단추 메뉴 ----------------

func (a *App) popKey(k string) {
	a.ui, a.dirty = "", true
	switch k {
	case "c", "ㅊ":
		if a.mk != nil && a.mk.on {
			a.copy(a.mk.text())
		}
	case "p", "ㅔ", "v", "ㅍ":
		a.pasteFrom(false)
	case "z", "ㅋ":
		a.toggleBig()
	}
}

// drawPop 은 누른 자리에 작은 메뉴를 그린다.
func (a *App) drawPop() {
	a.popHit = len(a.hits)
	items := [][2]string{{"c", "복사"}, {"p", "붙여넣기"}, {"z", "이 칸을 크게"}}
	const w = 24
	x, y := clamp(a.popX, 0, max(a.cols-w, 0)), clamp(a.popY, 0, max(a.rows-len(items)-1, 0))
	for i, it := range items {
		st := sBox
		if it[0] == "c" && (a.mk == nil || !a.mk.on) {
			st.FG = cGray
		}
		a.fr.Fill(x, y+i, w, st)
		a.fr.Text(x+1, y+i, w-4, it[1], st)
		a.fr.Text(x+w-2, y+i, 1, it[0], vt.Style{FG: cYellow, BG: sBox.BG})
		k := it[0]
		a.hit(Rect{x, y + i, w, 1}, func() { a.popKey(k) })
	}
	a.fr.Fill(x, y+len(items), w, sBox)
	a.fr.Text(x+1, y+len(items), w-1, "터미널 메뉴: Shift+오른쪽", vt.Style{FG: cGray, BG: sBox.BG})
}
