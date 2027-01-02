package split

import (
	"strings"
	"time"

	"gosh/internal/recent"
	"gosh/internal/vt"
	"gosh/internal/width"
)

// ---------------- 칸 다루기 ----------------

// focus 는 지금 칸을 n 으로 바꾼다. 칸에 없던 터미널이면 지금 칸 자리에 보인다.
func (a *App) focus(n int) {
	if a.panes[n] == nil {
		return
	}
	if !a.tree.has(n) {
		o := a.cn
		if !a.tree.has(o) {
			o = a.tree.leaves()[0]
		}
		a.tree = a.tree.mapped(func(p int) int {
			if p == o {
				return n
			}
			return p
		})
	}
	if n != a.cn {
		a.zoom = false
	}
	a.cn = n
	// 목록은 칸을 옮길 때만 다시 늘어놓는다 (저절로 움직이면 누르려던 줄이 바뀐다)
	a.panes[n].last = time.Now()
	sortOrder(a)
	a.applySizes()
	a.hov.again = true // 마우스가 새 칸 위에 있는지 다시 본다
}

func sortOrder(a *App) {
	l := append([]int(nil), a.order...)
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && a.panes[l[j]].last.After(a.panes[l[j-1]].last); j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
	a.order = l
}

func (a *App) toggleBig() {
	p := a.cur()
	if p == nil {
		return
	}
	switch {
	case p.full && !p.small:
		p.small, a.zoom = true, false
	case p.full:
		p.small = false
	default:
		a.zoom = !a.zoom
	}
	p.scroll = 0
	a.applySizes()
}

func (a *App) free() int {
	for i := 1; i <= maxPanes; i++ {
		if a.panes[i] == nil {
			return i
		}
	}
	return 0
}

// widest 는 나눌 수 있는 칸 가운데 가장 넓은 것과 방향이다.
func (a *App) widest() (int, string) {
	best, bv, bd := 0, 0, ""
	for _, n := range a.tree.leaves() {
		r, ok := a.rects[n]
		if !ok || a.single {
			continue
		}
		d, e := "h", "v"
		if r.W < r.H*3 {
			d, e = e, d
		}
		if !roomFor(r, d) {
			d = e
		}
		if roomFor(r, d) && r.W*r.H > bv {
			best, bv, bd = n, r.W*r.H, d
		}
	}
	return best, bd
}

func (a *App) curDir() string {
	if p := a.cur(); p != nil {
		return p.dir
	}
	return ""
}

func (a *App) spawnIn(n int, dir string) bool {
	if err := a.add(n, dir); err != nil {
		a.say("터미널을 열지 못했습니다: "+err.Error(), 5*time.Second)
		return false
	}
	return true
}

// newPane 은 가장 넓은 칸을 나눠 새 터미널을 연다.
func (a *App) newPane() {
	n := a.free()
	if n == 0 {
		a.say("한 창에 9개까지 열 수 있습니다", 3*time.Second)
		return
	}
	a.zoom = false
	a.relayout()
	dir := a.curDir()
	p, d := a.widest()
	if p == 0 {
		if a.spawnIn(n, dir) {
			a.focus(n)
			a.say("칸이 좁아 더 나누지 않고 지금 칸에 "+itoa(n)+"번을 열었습니다. 있던 터미널은 목록에 남아 있습니다", 5*time.Second)
		}
		return
	}
	a.splitTo(p, n, d, dir)
}

func (a *App) splitTo(p, n int, d, dir string) {
	a.tree = a.tree.splitAt(p, n, d)
	a.relayout()
	if !a.spawnIn(n, dir) {
		a.tree = a.tree.drop(n)
		a.applySizes()
		return
	}
	a.focus(n)
}

// split1 은 지금 칸을 d 쪽으로 나눈다.
func (a *App) split1(d string) {
	a.ui = ""
	n := a.free()
	if n == 0 {
		a.say("한 창에 9개까지 열 수 있습니다", 3*time.Second)
		return
	}
	a.zoom = false
	a.relayout()
	if r, ok := a.rects[a.cn]; !ok || a.single || !roomFor(r, d) {
		a.say("칸이 너무 작아져서 더 나눌 수 없습니다 (칸 하나는 가로 30, 세로 6 이상)", 4*time.Second)
		return
	}
	a.splitTo(a.cn, n, d, a.curDir())
}

// hide 는 칸만 뺀다. 터미널은 목록에 남아 계속 돈다.
func (a *App) hide() {
	if len(a.tree.leaves()) < 2 {
		a.say("마지막 칸은 뺄 수 없습니다", 3*time.Second)
		return
	}
	n := a.cn
	a.tree = a.tree.drop(n)
	a.zoom = false
	a.cn = a.tree.leaves()[0]
	for _, m := range a.order {
		if a.tree.has(m) {
			a.cn = m
			break
		}
	}
	a.applySizes()
	a.say(itoa(n)+"번 칸을 뺐습니다. 터미널은 계속 돌고, 목록이나 "+a.keyName+" "+itoa(n)+" 로 다시 봅니다", 5*time.Second)
}

// askClose 는 터미널을 닫는다. 명령이 돌고 있으면 한 번 묻는다.
func (a *App) askClose(n int) {
	p := a.panes[n]
	if p == nil {
		return
	}
	if len(a.panes) == 1 {
		a.open("quit")
		return
	}
	if p.busy() {
		a.askN = n
		a.open("ask")
		return
	}
	a.ui = ""
	a.kill(n)
}

func (a *App) setLayout(l Layout) {
	lv := l.Tree.leaves()
	used := map[int]bool{}
	ids := make([]int, len(lv))
	a.zoom = false
	// 저장한 배치는 이름이 같은 터미널을 그 자리에, 나머지는 지금 칸에 보이는 순서대로 넣는다
	for i := range ids {
		if i < len(l.Panes) && l.Panes[i].Name != "" {
			for _, n := range a.nums() {
				if !used[n] && a.panes[n].name == l.Panes[i].Name {
					ids[i], used[n] = n, true
					break
				}
			}
		}
	}
	var rest []int
	seen := map[int]bool{}
	for _, n := range append(append(a.tree.leaves(), a.cn), a.order...) {
		if !used[n] && !seen[n] && a.panes[n] != nil {
			rest = append(rest, n)
			seen[n] = true
		}
	}
	var fresh []int
	for i := range ids {
		if ids[i] != 0 {
			continue
		}
		if len(rest) > 0 {
			ids[i], rest = rest[0], rest[1:]
			continue
		}
		for n := 1; n <= maxPanes; n++ {
			if a.panes[n] == nil && !used[n] {
				ids[i], used[n] = n, true
				fresh = append(fresh, i)
				break
			}
		}
		if ids[i] == 0 {
			a.say("한 창에 9개까지 열 수 있어 이 레이아웃을 쓸 수 없습니다", 4*time.Second)
			return
		}
	}
	i := -1
	t := l.Tree.mapped(func(int) int { i++; return ids[i] })
	m := map[int]Rect{}
	t.place(a.area, m, nil)
	if !fits(m) {
		a.say("창이 작아 이 레이아웃이 들어가지 않습니다. 창을 키운 뒤 고르세요", 4*time.Second)
		return
	}
	a.tree = t
	dir := a.curDir()
	a.relayout()
	for _, k := range fresh {
		d := dir
		if k < len(l.Panes) && l.Panes[k].Dir != "" {
			d = l.Panes[k].Dir
		}
		if !a.spawnIn(ids[k], d) {
			a.tree = a.tree.drop(ids[k])
			continue
		}
		if k < len(l.Panes) {
			a.panes[ids[k]].name, a.panes[ids[k]].memo = l.Panes[k].Name, l.Panes[k].Memo
		}
	}
	if !a.tree.has(a.cn) {
		a.cn = a.tree.leaves()[0]
	}
	a.focus(a.cn)
	a.say(l.Name+" 레이아웃을 적용했습니다. 칸에 보이지 않는 터미널도 목록에 남아 계속 돕니다", 5*time.Second)
}

func (a *App) saveLayout(name string) {
	if name == "" {
		name = "내 배치"
	}
	i := -1
	l := Layout{Name: name, Tree: a.tree.mapped(func(int) int { i++; return i })}
	for _, n := range a.tree.leaves() {
		p := a.panes[n]
		l.Panes = append(l.Panes, PaneInfo{Name: p.name, Memo: p.memo, Dir: p.dir})
	}
	a.loadLayouts() // 다른 창에서 저장한 것을 잃지 않게 다시 읽는다
	var ls []Layout
	for _, v := range a.lays {
		if v.Name != name {
			ls = append(ls, v)
		}
	}
	if len(ls) >= 5 {
		a.say("내 레이아웃은 5개까지입니다. 레이아웃 목록에서 하나를 지우세요 (번호 고르고 d)", 5*time.Second)
		return
	}
	a.lays = append(ls, l)
	if err := a.saveLayouts(); err != nil {
		a.say("레이아웃을 저장하지 못했습니다: "+err.Error(), 5*time.Second)
		return
	}
	a.say(name+" 레이아웃을 저장했습니다. "+a.keyName+" l "+itoa(4+len(a.lays))+" 로 고릅니다", 5*time.Second)
}

func (a *App) setUser(name string) {
	name = recent.Clean(name)
	a.ui = ""
	if name == "" {
		name = "-"
	}
	if err := recent.SetUser(a.dir, recent.DisplayKey(a.host), name); err != nil {
		a.say("이름을 저장하지 못했습니다: "+err.Error(), 5*time.Second)
	}
	a.user = name
	rec, out := a.rec, a.out
	go func() { rec.Close(); out.close() }()
	a.openLogs()
	if name != "-" {
		a.say(name+" 이름으로 작업 기록, 레이아웃을 따로 보관합니다", 4*time.Second)
	}
}

// ---------------- 메뉴와 상자 ----------------

func (a *App) open(ui string) {
	a.ui, a.sel, a.top, a.dirty = ui, 0, 0, true
	p := a.cur()
	switch ui {
	case "name":
		a.fsel = 0
		a.f1.set(p.name, 20)
		a.f2.set(p.memo, 60)
	case "savelay":
		a.f1.set("", 20)
	case "user":
		a.f1.set("", 20)
	case "find":
		a.findOpen()
	case "lay":
		a.loadLayouts()
	}
}

// uiKey 는 메뉴·상자가 떠 있을 때의 키다. 쓴 바이트 수를 돌려준다.
func (a *App) uiKey(b []byte) int {
	a.dirty = true
	if strings.HasPrefix(string(b), "\x1b[<") {
		m, n := parseMouse(b)
		if n == 0 {
			return len(b)
		}
		a.mouse(m)
		return n
	}
	if strings.HasPrefix(string(b), a.split) {
		if a.ui == "menu" {
			a.ui = ""
			a.toggleBig()
		} else {
			a.ui = ""
		}
		return len(a.split)
	}
	k, n := readKey(b)
	if k == "" {
		return n
	}
	if k == "esc" {
		if a.ui == "view" {
			a.ui = "find"
		} else {
			a.closeUI()
		}
		return n
	}
	switch a.ui {
	case "menu":
		if j, ok := jamo[k]; ok {
			k = j
		}
		a.menuKey(k)
	case "size":
		a.sizeKey(k)
	case "ask":
		a.yes(k, func() { a.kill(a.askN) })
	case "quit":
		a.yes(k, func() { a.quit = true })
	case "name":
		f := &a.f1
		if a.fsel == 1 {
			f = &a.f2
		}
		switch k {
		case "tab", "btab", "up", "down":
			f.done()
			a.fsel = 1 - a.fsel
			a.f1.kr, a.f2.kr = f.kr, f.kr
		case "enter":
			p := a.cur()
			p.name, p.memo = a.f1.done(), a.f2.done()
			a.ui = ""
		default:
			f.key(k)
		}
	case "savelay":
		if k == "enter" {
			a.ui = ""
			a.saveLayout(a.f1.done())
		} else {
			a.f1.key(k)
		}
	case "lay":
		a.layKey(k)
	case "user":
		a.userKey(k)
	case "find":
		a.findKey(k)
	case "view":
		a.viewKey(k)
	}
	return n
}

func (a *App) closeUI() {
	if a.ui == "find" {
		a.findClose()
	}
	a.ui = ""
}

func (a *App) yes(k string, f func()) {
	switch k {
	case "y", "Y", "ㅛ":
		a.ui = ""
		f()
	case "n", "N", "ㅜ", "enter":
		a.ui = ""
	}
}

const mouseOn = "마우스를 늘 켰습니다. 경계를 끌면 크기가 바뀝니다. 복사는 Shift 를 누른 채 끕니다. 끄기: "

func (a *App) menuKey(k string) {
	a.ui = ""
	switch k {
	case "z":
		a.toggleBig()
	case "enter", "c":
		a.newPane()
	case "|", "\\":
		a.split1("h")
	case "-", "_":
		a.split1("v")
	case "up", "down", "left", "right":
		a.focus(near(a.rects, a.cn, k[0]))
		a.ui = "menu" // 이어서 옮길 수 있게 둔다
	case "r":
		a.zoom = false
		a.applySizes()
		a.ui = "size"
	case "x":
		a.askClose(a.cn)
	case "h":
		a.hide()
	case "l":
		a.open("lay")
	case "n":
		a.open("name")
	case "/":
		a.open("find")
	case "u":
		if a.dir == "" {
			a.say("작업 기록을 꺼 두어 (GOSH_RECENT off) 이름을 쓸 수 없습니다", 4*time.Second)
			return
		}
		a.open("user")
	case "b":
		a.list = !a.list
		if a.list && a.cols < listMin {
			a.say("창이 좁아 목록을 띄울 수 없습니다 (가로 110칸부터)", 4*time.Second)
		}
		a.applySizes()
	case "m":
		switch {
		case a.mouseMode == "":
			a.mouseMode = "on"
			a.say(mouseOn+a.keyName+" m", 6*time.Second)
		case a.mouseMode == "on" || !a.hov.ok:
			a.mouseMode = map[bool]string{true: "off", false: ""}[a.hov.ok]
			a.say("마우스를 껐습니다. 칸은 Alt+방향키로 옮깁니다. 바꾸기: "+a.keyName+" m", 5*time.Second)
		default:
			a.mouseMode = ""
			a.say("다른 칸을 누르면 옮겨 갑니다. 칸 안에서는 평소처럼 끌어서 복사합니다", 5*time.Second)
		}
		a.saveMouse()
	case "f":
		a.cur().write([]byte(a.split))
	case "pgup":
		a.scrollPage(a.cur(), 1)
	case "pgdn":
		a.scrollPage(a.cur(), -1)
	case "q":
		a.open("quit")
	case "esc":
	default:
		if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
			if n := int(k[0] - '0'); a.panes[n] != nil {
				a.focus(n)
			} else {
				a.say(k+"번 터미널이 없습니다", 3*time.Second)
			}
			return
		}
		a.ui = "menu"
	}
}

func (a *App) sizeKey(k string) {
	d, s := "h", 0.0
	switch k {
	case "left":
		s = -.04
	case "right":
		s = .04
	case "up":
		d, s = "v", -.06
	case "down":
		d, s = "v", .06
	case "enter":
		a.ui = ""
		return
	default:
		return
	}
	n := a.tree.around(a.cn, d)
	if n == nil {
		return
	}
	old := n.R
	n.R += s
	m := map[int]Rect{}
	a.tree.place(a.area, m, nil)
	if n.R < .05 || n.R > .95 || !fits(m) {
		n.R = old
		return
	}
	a.applySizes()
}

func (a *App) allLays() []Layout { return append(builtins(), a.lays...) }

func (a *App) layKey(k string) {
	l := a.allLays()
	switch k {
	case "up":
		a.sel = max(a.sel-1, 0)
	case "down":
		a.sel = min(a.sel+1, len(l)-1)
	case "s", "ㄴ":
		a.open("savelay")
	case "d", "ㅇ":
		if i := a.sel - 4; i >= 0 && i < len(a.lays) {
			n := a.lays[i].Name
			a.lays = append(append([]Layout(nil), a.lays[:i]...), a.lays[i+1:]...)
			a.saveLayouts()
			a.sel = 0
			a.say(n+" 레이아웃을 지웠습니다", 3*time.Second)
		} else {
			a.say("내가 저장한 레이아웃만 지울 수 있습니다. 방향키로 고른 뒤 d 를 누르세요", 4*time.Second)
		}
	case "enter":
		a.ui = ""
		a.setLayout(l[a.sel])
	default:
		if len(k) == 1 && k[0] >= '1' && int(k[0]-'1') < len(l) {
			a.ui = ""
			a.setLayout(l[k[0]-'1'])
		}
	}
}

func (a *App) userKey(k string) {
	ns := a.names()
	switch k {
	case "up":
		a.sel = max(a.sel-1, 0)
	case "down":
		a.sel = min(a.sel+1, len(ns))
	case "enter":
		if t := a.f1.done(); strings.ContainsAny(t, " \t") {
			a.say("이름에는 빈칸을 쓸 수 없습니다 (명령을 치려면 Esc 로 닫으세요)", 4*time.Second)
			a.f1.set("", 20)
		} else if t != "" {
			a.setUser(t)
		} else if a.sel < len(ns) {
			a.setUser(ns[a.sel])
		} else {
			a.setUser("")
		}
	default:
		if a.f1.text() == "" && len(k) == 1 && k[0] >= '1' && int(k[0]-'1') < len(ns) {
			a.setUser(ns[k[0]-'1'])
			return
		}
		a.f1.key(k)
	}
}

func (a *App) names() []string {
	var l []string
	for _, n := range recent.Names(a.dir) {
		if n != "-" && len(l) < 9 {
			l = append(l, n)
		}
	}
	return l
}

func (a *App) uiScroll(d int) {
	switch a.ui {
	case "find":
		for i := 0; i < abs(d); i++ {
			a.findKey(map[bool]string{true: "down", false: "up"}[d > 0])
		}
	case "view":
		a.top += d
	}
}

// box 는 가운데에 상자를 그리고 안쪽 네모를 돌려준다.
func (a *App) box(title string, w, h int) Rect {
	w, h = clamp(w, 20, a.cols-2), clamp(h, 3, a.rows-1)
	r := Rect{(a.cols - w) / 2, max((a.rows-h)/3, 0), w, h}
	for y := r.Y; y < r.Y+r.H; y++ {
		a.fr.Fill(r.X, y, r.W, sBox)
	}
	head := vt.Style{FG: c256(16), BG: cYellow, At: vt.Bold}
	a.fr.Fill(r.X, r.Y, r.W, head)
	a.fr.Text(r.X+2, r.Y, r.W-4, title, head)
	return Rect{r.X + 2, r.Y + 2, r.W - 4, r.H - 3}
}

// input1 은 글 쓰는 줄을 그리고 커서 자리를 돌려준다.
func (a *App) input1(x, y, w int, f *field, on bool) (int, int) {
	st := vt.Style{FG: c256(231), BG: c256(238)}
	a.fr.Fill(x, y, w, st)
	t := f.text()
	for width.String(t) > w-6 {
		t = string([]rune(t)[1:])
	}
	e := a.fr.Text(x+1, y, w-6, t, st)
	if on {
		k := "EN"
		if f.kr {
			k = "한"
		}
		a.fr.Text(x+w-3, y, 3, k, vt.Style{FG: cYellow, BG: st.BG})
	}
	return e, y
}

// hint 는 상자 아래쪽 안내다: "글쇠|뜻" 을 이어 쓴다.
func (a *App) hint(x, y, w int, ks ...string) {
	end := x + w
	for i := 0; i+1 < len(ks); i += 2 {
		if x+width.String(ks[i])+width.String(ks[i+1])+1 > end {
			return
		}
		x = a.fr.Text(x, y, end-x, ks[i], sKey) + 1
		x = a.fr.Text(x, y, end-x, ks[i+1], sBoxDim) + 3
	}
}

func (a *App) drawBox(now time.Time) (cx, cy int, hide bool) {
	hide = true
	f := a.fr
	switch a.ui {
	case "ask":
		p := a.panes[a.askN]
		r := a.box(itoa(a.askN)+"번 터미널을 닫을까요?", 64, 8)
		what := p.app()
		if what == "" {
			what = "명령"
		}
		if p.to != "" {
			what = p.to + " 에 ssh 접속"
		}
		f.Text(r.X, r.Y, r.W, cutMid(what+" 중입니다. 닫으면 함께 멈춥니다.", r.W), sBox)
		a.hint(r.X, r.Y+3, r.W, "y", "닫기", "n", "그대로 두기")
	case "quit":
		r := a.box("나눈 화면을 끝낼까요?", 64, 8)
		t := "터미널 " + itoa(len(a.panes)) + "개가 모두 닫힙니다."
		if n := a.running(); n > 0 {
			t += " 실행 중인 명령 " + itoa(n) + "개도 멈춥니다."
		}
		f.Text(r.X, r.Y, r.W, t, sBox)
		f.Text(r.X, r.Y+1, r.W, "배치와 화면은 남아서 gosh -split -r 로 다시 봅니다.", sBoxDim)
		a.hint(r.X, r.Y+3, r.W, "y", "끝내기", "n", "돌아가기")
	case "name":
		r := a.box(itoa(a.cn)+"번 칸의 이름과 메모", 64, 11)
		f.Text(r.X, r.Y, r.W, "이름", sBoxDim)
		x, y := a.input1(r.X, r.Y+1, r.W, &a.f1, a.fsel == 0)
		f.Text(r.X, r.Y+3, r.W, "메모: 왼쪽 목록에 함께 보입니다", sBoxDim)
		x2, y2 := a.input1(r.X, r.Y+4, r.W, &a.f2, a.fsel == 1)
		if a.fsel == 1 {
			x, y = x2, y2
		}
		a.hint(r.X, r.Y+6, r.W, "Tab", "이름, 메모 옮기기", "Ctrl+Space", "한영", "Enter", "저장")
		return x, y, false
	case "savelay":
		r := a.box("지금 배치 저장", 64, 9)
		f.Text(r.X, r.Y, r.W, "칸 나눈 모양, 칸 이름, 시작 폴더를 저장합니다. 이름:", sBoxDim)
		x, y := a.input1(r.X, r.Y+1, r.W, &a.f1, true)
		a.hint(r.X, r.Y+4, r.W, "Enter", "저장", "Ctrl+Space", "한영", "Esc", "그만두기")
		return x, y, false
	case "lay":
		a.drawLays()
	case "user":
		ns := a.names()
		r := a.box("누가 쓰고 있나요?", 86, 11+len(ns))
		f.Text(r.X, r.Y, r.W, "같은 "+a.who+" 계정이라도 작업 기록, 레이아웃을 이름마다 따로 보관합니다.", sBox)
		f.Text(r.X, r.Y+1, r.W, "보기 편하게 나누는 것이고 비밀번호가 아닙니다: 서로의 파일은 볼 수 있습니다.", sBoxDim)
		y := r.Y + 3
		for i := 0; i <= len(ns); i++ {
			st, t := sBox, "   이름 없이 쓰기"
			if i < len(ns) {
				t = " " + itoa(i+1) + " " + ns[i]
			}
			if i == a.sel {
				st = sSel
			}
			f.Fill(r.X, y, r.W, st)
			f.Text(r.X, y, r.W, t, st)
			n := ""
			if i < len(ns) {
				n = ns[i]
			}
			a.hit(Rect{r.X, y, r.W, 1}, func() { a.setUser(n) })
			y++
		}
		f.Text(r.X, y+1, 20, "새 이름:", sBoxDim)
		x, y1 := a.input1(r.X+10, y+1, r.W-10, &a.f1, true)
		a.hint(r.X, y+3, r.W, "↑↓", "고르기", "Enter", "정하기", "Ctrl+Space", "한영", "Esc", "나중에")
		return x, y1, false
	case "find":
		return a.drawFind(now)
	case "view":
		a.drawView()
	}
	return 0, 0, true
}

// drawLays 는 배치 모양을 작은 그림으로 보여 준다.
func (a *App) drawLays() {
	l := a.allLays()
	const tw, th = 26, 8
	w := min(a.cols-2, 4*tw+4)
	per := max((w-4)/tw, 1)
	rows := (len(l) + per - 1) / per
	r := a.box("레이아웃: 번호를 누르면 바로 적용됩니다", w, rows*(th+2)+6)
	for i, v := range l {
		x, y := r.X+i%per*tw, r.Y+i/per*(th+2)
		st := sBox
		if i == a.sel {
			st = sSel
		}
		a.mini(v, Rect{x, y, tw - 3, th}, st)
		a.fr.Text(x, y+th, tw-2, cutMid(itoa(i+1)+" "+v.Name, tw-3), st)
		v := v
		a.hit(Rect{x, y, tw - 2, th + 1}, func() { a.ui = ""; a.setLayout(v) })
	}
	a.hint(r.X, r.Y+rows*(th+2), r.W, "1~"+itoa(len(l)), "적용", "s", "지금 배치 저장", "d", "고른 내 배치 지우기", "Esc", "닫기")
	f := "직접 만들기: " + a.keyName + " | 좌우, " + a.keyName + " - 위아래로 나누고 경계를 마우스로 끕니다"
	a.fr.Text(r.X, r.Y+rows*(th+2)+1, r.W, f, sBoxDim)
}

func (a *App) mini(l Layout, r Rect, st vt.Style) {
	n := 0
	var rec func(t *Node, r Rect)
	rec = func(t *Node, r Rect) {
		if t.D != "" {
			x, y := r, r
			if t.D == "h" {
				x.W = int(float64(r.W)*t.R + 0.5)
				y.X, y.W = r.X+x.W, r.W-x.W
			} else {
				x.H = int(float64(r.H)*t.R + 0.5)
				y.Y, y.H = r.Y+x.H, r.H-x.H
			}
			rec(t.A, x)
			rec(t.B, y)
			return
		}
		for x := r.X; x < r.X+r.W; x++ {
			a.fr.Text(x, r.Y, 1, "─", st)
			a.fr.Text(x, r.Y+r.H-1, 1, "─", st)
		}
		for y := r.Y; y < r.Y+r.H; y++ {
			a.fr.Text(r.X, y, 1, "│", st)
			a.fr.Text(r.X+r.W-1, y, 1, "│", st)
		}
		for _, c := range [][3]interface{}{{r.X, r.Y, "┌"}, {r.X + r.W - 1, r.Y, "┐"}, {r.X, r.Y + r.H - 1, "└"}, {r.X + r.W - 1, r.Y + r.H - 1, "┘"}} {
			a.fr.Text(c[0].(int), c[1].(int), 1, c[2].(string), st)
		}
		t2 := itoa(n + 1)
		if n < len(l.Panes) && l.Panes[n].Name != "" {
			t2 = l.Panes[n].Name
		}
		n++
		if r.W > 3 && r.H > 2 {
			a.fr.Text(r.X+1, r.Y+1, r.W-2, cutMid(t2, r.W-2), st)
		}
	}
	rec(l.Tree, r)
}
