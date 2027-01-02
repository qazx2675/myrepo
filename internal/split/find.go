package split

import (
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"gosh/internal/recent"
	"gosh/internal/vt"
	"gosh/internal/width"
)

// finder 는 작업 찾기다: 친 명령이 먼저, 출력에서 찾은 것이 그 아래.
type finder struct {
	jobs   []recent.Job
	ready  bool
	all    bool // 다른 사람 것도
	tab    int  // 0 전체 · 1 명령 · 2 출력
	hits   []outHit
	busy   bool
	at     time.Time // 출력에서 찾기 시작할 때 (치는 동안은 기다린다)
	items  []item
	view   []string
	viewOf item
}

type item struct {
	job  *recent.Job
	hit  *outHit
	host string
	dir  string
	cmd  string
	id   string
	t    time.Time
}

const maxJobs = 3000

func (a *App) findOpen() {
	atomic.AddInt64(&a.fseq, 1)
	a.find = finder{tab: a.find.tab}
	a.f1.set("", 60)
	a.findLoad()
}

func (a *App) findLoad() {
	a.find.ready = false
	seq, dir, user, all := a.fseq, a.dir, orNone(a.user), a.find.all
	go func() {
		j := recent.Load(dir, user, all, maxJobs)
		a.do(func() {
			if a.fseq == seq && a.ui == "find" {
				a.find.jobs, a.find.ready, a.dirty = j, true, true
				a.findUpdate()
			}
		})
	}()
}

// findClose 는 읽어 온 기록을 놓고 메모리를 돌려준다.
func (a *App) findClose() {
	atomic.AddInt64(&a.fseq, 1)
	a.find = finder{tab: a.find.tab}
	go debug.FreeOSMemory()
}

func (a *App) findUpdate() {
	q := strings.ToLower(strings.TrimSpace(a.f1.text()))
	f := &a.find
	f.items = f.items[:0]
	if f.tab != 2 {
		n := 0
		for i := range f.jobs {
			j := &f.jobs[i]
			if q != "" && !match(j, q) {
				continue
			}
			f.items = append(f.items, item{job: j, host: j.Host, dir: j.Dir, cmd: j.Cmd, id: j.ID, t: time.UnixMilli(j.T)})
			if n++; n >= 200 || f.tab == 0 && len(f.hits) > 0 && n >= 50 {
				break
			}
		}
	}
	if f.tab != 1 {
		for i := range f.hits {
			h := &f.hits[i]
			f.items = append(f.items, item{hit: h, host: h.Host, dir: h.Dir, cmd: h.Cmd, id: h.ID, t: time.UnixMilli(h.T)})
		}
	}
	a.sel = clamp(a.sel, 0, max(len(f.items)-1, 0))
	a.dirty = true
}

// match 는 빈칸으로 나눈 낱말이 서버·폴더·명령·이름 어디든 모두 있는지이다.
func match(j *recent.Job, q string) bool {
	t := strings.ToLower(j.Host + ":" + j.Dir + " " + j.Cmd + " " + j.To + " " + j.Name + " " + j.User)
	for _, w := range strings.Fields(q) {
		if !strings.Contains(t, w) {
			return false
		}
	}
	return true
}

func (a *App) findTick(now time.Time) {
	f := &a.find
	if f.at.IsZero() || now.Before(f.at) {
		return
	}
	f.at = time.Time{}
	q := strings.TrimSpace(a.f1.text())
	if len([]rune(q)) < 2 || a.ui != "find" {
		return
	}
	f.busy = true
	seq := a.fseq
	dir := a.userDir()
	go func() {
		stop := func() bool { return atomic.LoadInt64(&a.fseq) != seq }
		var hs []outHit
		if dir != "" {
			hs = searchOut(dir, q, nil, 50, stop)
		}
		if stop() {
			return
		}
		a.do(func() {
			if a.fseq == seq {
				a.find.hits, a.find.busy = hs, false
				a.findUpdate()
			}
		})
	}()
}

func (a *App) findKey(k string) {
	f := &a.find
	switch k {
	case "up":
		a.sel = max(a.sel-1, 0)
	case "down":
		a.sel = min(a.sel+1, max(len(f.items)-1, 0))
	case "pgup":
		a.sel = max(a.sel-8, 0)
	case "pgdn":
		a.sel = min(a.sel+8, max(len(f.items)-1, 0))
	case "tab":
		f.tab = (f.tab + 1) % 3
		a.sel = 0
		a.findUpdate()
	case "btab":
		f.all = !f.all
		atomic.AddInt64(&a.fseq, 1)
		a.findLoad()
	case "right":
		if a.sel < len(f.items) {
			a.findView(f.items[a.sel])
		}
	case "enter":
		if a.sel < len(f.items) {
			a.pick(f.items[a.sel])
		}
	default:
		if a.f1.key(k) {
			a.sel, a.top = 0, 0
			atomic.AddInt64(&a.fseq, 1)
			f.hits, f.busy = nil, false
			f.at = time.Now().Add(200 * time.Millisecond)
			a.findUpdate()
		}
	}
}

// findView 는 그때 나온 출력을 보여 준다.
func (a *App) findView(it item) {
	a.ui, a.top = "view", 0
	a.find.viewOf, a.find.view = it, []string{"읽는 중…"}
	dir, q := a.userDir(), strings.ToLower(strings.TrimSpace(a.f1.text()))
	hit := it.hit
	go func() {
		var l []string
		if hit == nil {
			h := searchOut(dir, "", map[string]bool{it.id: true}, 1, func() bool { return false })
			if len(h) > 0 {
				hit = &h[0]
			}
		}
		if hit != nil {
			l = readOut(*hit)
		}
		if len(l) == 0 {
			l = []string{"남은 출력이 없습니다 (출력은 7일 동안, 나눈 화면에서 친 명령만 남깁니다)"}
		}
		at := 0
		if q != "" {
			for i, s := range l {
				if strings.Contains(strings.ToLower(s), q) {
					at = max(i-3, 0)
					break
				}
			}
		}
		a.do(func() {
			if a.ui == "view" && a.find.viewOf.id == it.id {
				a.find.view, a.top, a.dirty = l, at, true
			}
		})
	}()
}

func (a *App) viewKey(k string) {
	switch k {
	case "up":
		a.top--
	case "down":
		a.top++
	case "pgup":
		a.top -= 15
	case "pgdn", " ":
		a.top += 15
	case "left", "back":
		a.ui, a.top = "find", 0
	case "enter":
		a.pick(a.find.viewOf)
	}
}

// pick 은 찾은 작업이 있던 곳으로 데려간다: 이 창의 칸이면 그 칸으로, 아니면 입력줄에 cd·ssh 를 넣는다 (실행은 사용자가).
func (a *App) pick(it item) {
	a.closeUI()
	a.ui = ""
	for _, n := range a.nums() {
		if p := a.panes[n]; p.id == it.id || p.rid == it.id {
			a.focus(n)
			a.say(itoa(n)+"번 칸에서 한 작업이라 그 칸으로 옮겼습니다", 4*time.Second)
			return
		}
	}
	p := a.cur()
	if p.running {
		p = nil
		for _, n := range a.order {
			if q := a.panes[n]; !q.running && q.ready {
				p = q
				break
			}
		}
	}
	if p == nil {
		a.say("쉬는 터미널이 없어 넣지 못했습니다. "+a.keyName+" Enter 로 새로 연 뒤 다시 고르세요", 5*time.Second)
		return
	}
	line := "cd " + quote(it.dir)
	if it.host != a.host {
		line = "ssh " + quote(it.host)
	}
	a.focus(p.n)
	p.write([]byte("\x15")) // 쓰던 줄을 비우고 붙여넣기로 넣어야 한글 상태에서도 그대로 들어간다
	p.write([]byte("\x1b[200~" + line + "\x1b[201~"))
	m := "입력줄에 넣었습니다. 실행은 Enter 를 누르세요"
	if it.host != a.host {
		m += " (그때 폴더: " + it.dir + ")"
	}
	a.say(m, 6*time.Second)
}

func quote(s string) string {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+:@%=,", r) || r >= 0x80) {
			return "'" + strings.NewReplacer("'", `'\''`, "!", `\!`).Replace(s) + "'"
		}
	}
	return s
}

func stamp(t, now time.Time) string {
	d := now.YearDay() - t.YearDay() + 366*(now.Year()-t.Year())
	switch {
	case d == 0:
		return t.Format("15:04")
	case d == 1 || now.Year() != t.Year() && now.Sub(t) < 24*time.Hour:
		return "어제 " + t.Format("15:04")
	}
	return t.Format("1/2 15:04")
}

// mark 는 찾은 글자를 밝게 칠한다.
func (a *App) mark(x, y, w int, t, q string, st vt.Style) {
	t = cutMid(t, w)
	a.fr.Text(x, y, w, t, st)
	if q == "" {
		return
	}
	low := strings.ToLower(t)
	if len(low) != len(t) {
		return
	}
	hi := vt.Style{FG: c256(16), BG: c256(222)}
	for i := 0; ; {
		j := strings.Index(low[i:], q)
		if j < 0 {
			return
		}
		j += i
		p := width.String(t[:j])
		if p < w {
			a.fr.Text(x+p, y, w-p, t[j:j+len(q)], hi)
		}
		i = j + len(q)
	}
}

func (a *App) drawFind(now time.Time) (int, int, bool) {
	f := &a.find
	w, h := min(a.cols-8, 130), max(a.rows-6, 12)
	r := a.box("작업 찾기: 명령, 서버, 폴더, 출력값", w, h)
	cx, cy := a.input1(r.X, r.Y-1, r.W, &a.f1, true)
	x := r.X
	for i, t := range []string{"전체", "명령", "출력값"} {
		st := sBoxDim
		if i == f.tab {
			st = vt.Style{FG: cYellow, BG: sBox.BG, At: vt.Bold | vt.Under}
		}
		i := i
		at := x
		x = a.fr.Text(x, r.Y, 10, t, st) + 2
		a.hit(Rect{at, r.Y, x - at, 1}, func() { f.tab, a.sel = i, 0; a.findUpdate() })
	}
	who := "내 것만"
	if f.all {
		who = "모든 사람"
	}
	x = a.fr.Text(x+2, r.Y, 20, who, sBoxDim)
	if f.busy || !f.ready {
		a.fr.Text(x+3, r.Y, 20, "찾는 중…", sBoxDim)
	}
	q := strings.ToLower(strings.TrimSpace(a.f1.text()))
	top, end := r.Y+2, r.Y+r.H-2
	if len(f.items) == 0 && f.ready && !f.busy {
		t := "찾은 작업이 없습니다"
		if a.dir == "" {
			t = "작업 기록을 꺼 두었거나 기록할 폴더가 없습니다"
		} else if q == "" {
			t = "아직 남은 작업이 없습니다"
		} else if f.tab == 2 && len([]rune(q)) < 2 {
			t = "출력값은 두 글자부터 찾습니다"
		}
		a.fr.Text(r.X, top, r.W, t, sBoxDim)
	}
	// 고른 줄이 보이게 올리고 내린다
	rows := func(it item) int {
		if it.hit != nil {
			return 2 + len(it.hit.Lines)
		}
		return 2
	}
	a.top = clamp(a.top, 0, max(len(f.items)-1, 0))
	if a.sel < a.top {
		a.top = a.sel
	}
	for a.top < a.sel {
		n := 0
		for i := a.top; i <= a.sel; i++ {
			n += rows(f.items[i])
		}
		if n <= end-top {
			break
		}
		a.top++
	}
	y := top
	for i := a.top; i < len(f.items) && y+rows(f.items[i]) <= end; i++ {
		it := f.items[i]
		st, dim := sBox, sBoxDim
		if i == a.sel {
			st, dim = sSel, vt.Style{FG: c256(250), BG: sSel.BG}
		}
		n := rows(it)
		for k := 0; k < n; k++ {
			a.fr.Fill(r.X, y+k, r.W, st)
		}
		a.mark(r.X+1, y, r.W-2, it.cmd, q, bold(st))
		t := stamp(it.t, now) + "  " + it.host + ":" + it.dir
		if it.job != nil {
			if it.job.To != "" {
				t += "  → " + it.job.To
			}
			if it.job.Code != nil && *it.job.Code != 0 {
				t += "  끝 코드 " + itoa(*it.job.Code)
			}
			if it.job.Name != "" {
				t += "  [" + it.job.Name + "]"
			}
			if f.all && it.job.User != "_" {
				t += "  " + it.job.User
			}
		} else {
			t += "  출력 " + itoa(it.hit.N) + "줄에서 찾음"
		}
		a.mark(r.X+3, y+1, r.W-4, t, q, dim)
		if it.hit != nil {
			for k, l := range it.hit.Lines {
				a.mark(r.X+5, y+2+k, r.W-6, strings.TrimSpace(l), q, bg(vt.Style{FG: cGreen}, dim.BG))
			}
		}
		i := i
		a.hit(Rect{r.X, y, r.W, n}, func() {
			if a.sel == i {
				a.pick(a.find.items[i])
			} else {
				a.sel = i
			}
		})
		y += n
	}
	a.hint(r.X, r.Y+r.H-1, r.W, "↑↓", "고르기", "Enter", "그곳으로", "→", "그때 출력 보기", "Tab", "명령, 출력값", "Shift+Tab", "다른 사람 것도", "Esc", "닫기")
	return cx, cy, false
}

func bold(s vt.Style) vt.Style { s.At |= vt.Bold; return s }

func (a *App) drawView() {
	f := &a.find
	w, h := min(a.cols-8, 150), max(a.rows-4, 12)
	r := a.box("그때 나온 출력: "+f.viewOf.cmd, w, h)
	a.fr.Text(r.X, r.Y-1, r.W, cutMid(stamp(f.viewOf.t, time.Now())+"  "+f.viewOf.host+":"+f.viewOf.dir, r.W), sBoxDim)
	n := r.H - 2
	a.top = clamp(a.top, 0, max(len(f.view)-n, 0))
	q := strings.ToLower(strings.TrimSpace(a.f1.text()))
	for i := 0; i < n && a.top+i < len(f.view); i++ {
		a.mark(r.X, r.Y+1+i, r.W, strings.ReplaceAll(f.view[a.top+i], "\t", "        "), q, sBox)
	}
	a.hint(r.X, r.Y+r.H-1, r.W, "↑↓ PgUp PgDn", "넘기기", "Enter", "그곳으로", "←", "목록으로", "Esc", "목록으로")
}
