package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
)

// group 은 목록 제목 줄에 쓰는 대수다. key 는 일자, 일자|벤더|모델.
type group struct{ total, done, fault int }

func modelKey(h Host) string { return h.Date + "|" + h.Vendor + "|" + h.Model }

// recalc 는 snap·일자 선택·완료 숨김이 바뀐 뒤 부른다. 선택은 hostname 으로 따라간다.
func (u *ui) recalc() {
	s := u.snap
	dates := s.Dates()
	u.dcolor = map[string]tcell.Color{}
	add := func(d string) {
		if _, ok := u.dcolor[d]; !ok {
			u.dcolor[d] = palette[len(u.dcolor)%len(palette)]
		}
	}
	for _, d := range dates {
		add(d)
	}
	var old []string // 목록에서 지워진 서버의 일자
	for _, h := range s.History {
		old = append(old, h.Date)
	}
	for _, m := range s.Daily {
		for d := range m {
			old = append(old, d)
		}
	}
	sort.Strings(old)
	for _, d := range old {
		add(d)
	}

	found := false
	for _, d := range dates {
		found = found || d == u.filter
	}
	if !found {
		u.filter = ""
	}
	u.groups, u.inList = map[string]*group{}, map[string]bool{}
	for _, h := range s.Hosts {
		u.inList[h.Host] = true
		for _, k := range []string{h.Date, modelKey(h)} {
			g := u.groups[k]
			if g == nil {
				g = &group{}
				u.groups[k] = g
			}
			g.total++
			if h.IsDone() {
				g.done++
			}
			if h.Fault() {
				g.fault++
			}
		}
	}
	u.vis = s.Visible(u.filter, u.hideDone)
	for i, h := range u.vis {
		if h.Host == u.selHost {
			u.sel = i
		}
	}
	u.move(0)
}

// move 는 선택을 n 줄 옮긴다.
func (u *ui) move(n int) {
	u.sel = max(0, min(u.sel+n, len(u.vis)-1))
	if n != 0 {
		u.mouse.clicked = false
	}
	u.selHost = ""
	if len(u.vis) > 0 {
		u.selHost = u.vis[u.sel].Host
	}
}

func (u *ui) cur() (Host, bool) {
	if len(u.vis) == 0 {
		return Host{}, false
	}
	return u.vis[u.sel], true
}

func nextSlot(now time.Time) string {
	now = now.In(kst)
	for _, s := range slots {
		if now.Hour()*60+now.Minute() < s[0]*60+s[1] {
			return fmt.Sprintf("%02d:%02d", s[0], s[1])
		}
	}
	return fmt.Sprintf("%02d:%02d", slots[0][0], slots[0][1])
}

func (u *ui) draw() {
	w, h := u.scr.Size()
	if u.cv == nil || u.cv.w != w || u.cv.h != h {
		u.cv = newCanvas(w, h)
	}
	c := u.cv
	c.clear()
	u.scr.HideCursor()
	u.mouse.hits, u.mouse.wheel = u.mouse.hits[:0], area{}
	switch {
	case w < minW || h < minH:
		for i, s := range []string{"터미널이 작습니다", fmt.Sprintf("필요 %dx%d · 현재 %dx%d", minW, minH, w, h), "창을 키우면 이어서 보입니다 (Ctrl+C 종료)"} {
			c.put(max(0, (w-width(s))/2), max(0, h/2-1)+i, s, []tcell.Color{cYellow, cWhite, cDim}[i], opt{bold: i == 0})
		}
	case u.dlg != nil:
		u.dlg.draw(u, c)
	default:
		u.drawMain(c, h)
	}
	c.flush(u.scr)
	u.scr.Show()
}

func (u *ui) drawMain(c *canvas, h int) {
	u.drawTop(c)
	switch u.tab {
	case 1:
		l := layoutFor(c.w, c.h)
		u.drawStates(c)
		u.drawGauge(c)
		u.drawCalendar(c)
		c.dy, u.mouse.dy = l.top, l.top
		u.drawDates(c)
		u.drawVendors(c)
		u.drawTrend(c)
		y := 26 + l.mid
		u.drawList(c, 0, y, l.list, h-y-l.top-1)
		u.drawDetail(c, l.list, y, c.w-l.list, h-y-l.top-1)
		c.dy, u.mouse.dy = 0, 0
	case 2:
		w := layoutFor(c.w, c.h).list
		u.drawList(c, 0, 1, w, h-2)
		u.drawDetail(c, w, 1, c.w-w, h-2)
	default:
		u.drawHistory(c, h-2)
	}
	u.drawKeys(c, h)
}

// layout 은 창 크기에 따른 패널 크기다. 120×42 에서는 시안 그대로다.
type layout struct {
	states, gauge, calendar int // 윗줄 폭
	dates, vendors, trend   int // 가운데 줄 폭
	top, mid                int // 윗줄, 가운데 줄에 더하는 높이. 낮은 창에서 mid 는 음수다
	list                    int // 서버 목록 폭. 나머지는 상세
}

func layoutFor(w, h int) layout {
	dw := max(0, w-minW)
	l := layout{states: 36 + dw*3/10, calendar: 36 + dw*2/10, dates: 48 + dw*4/10, trend: 32 + dw*3/10, list: 82 + dw*6/10}
	l.gauge = minW + dw - l.states - l.calendar
	l.vendors = minW + dw - l.dates - l.trend
	// 반원은 한 줄 높아질 때 4.5칸 넓어지므로 상자 폭이 허락하는 만큼만 높인다
	l.top = max(0, min(6, (h-fullH)/3, (l.gauge-48)*2/9))
	l.mid = min(8, max(0, (h-fullH-l.top)/3))
	if h < fullH { // 모자란 줄은 가운데 패널과 목록이 나눠 낸다
		l.mid = -min(5, (fullH-h)/2)
	}
	return l
}

func (u *ui) drawTop(c *canvas) {
	s := u.snap
	c.fill(0, 0, c.w, cBar)
	x := c.put(1, 0, "srv_handover v"+Version, cGreen, opt{cBar, true}) + 2
	for i, t := range []string{" 1 현황 ", " 2 서버 목록 ", " 3 이력 "} {
		fg, o := cDim, opt{bg: cBar}
		if u.tab == i+1 {
			fg, o = cWhite, opt{cSel, true}
		}
		end := c.put(x, 0, t, fg, o)
		u.addHit(x, 0, end-x, func() { u.tab = i + 1 })
		x = end + 1
	}
	x = c.put(x+2, 0, fmt.Sprintf("전체 %d · HW장애 %d · 서비스 전 %d", len(s.Hosts), s.Faults(), s.Count(Plan)+s.Count(PlanOK)), cFg, opt{bg: cBar})
	if n := s.Count(Ready); n > 0 {
		x = c.put(x+2, 0, fmt.Sprintf("! 확인 필요 %d", n), cYellow, opt{cBar, true})
	}
	if n := s.HTMismatch(); n > 0 {
		c.put(x+2, 0, fmt.Sprintf("HT 불일치 %d", n), cRed, opt{cBar, true})
	}
}

func (u *ui) drawStates(c *canvas) {
	s := u.snap
	l := layoutFor(c.w, c.h)
	e := l.states - 36
	c.box(0, 1, l.states, 11+l.top, "상태별 대수")
	top := 1
	for _, st := range Statuses {
		top = max(top, s.Count(st))
	}
	for i, st := range Statuses {
		y, n := 2+l.top/2+i, s.Count(st)
		c.put(2, y, pad(st.Full(), 15), statusColor[st])
		c.hbar(17, y, min(12, 14-len(fmt.Sprint(top)))+e, float64(n)/float64(top), statusColor[st])
		num := fmt.Sprint(n)
		c.put(32+e-len(num), y, num, cWhite, opt{bold: true})
		c.put(33+e, y, "대", cDim)
	}
	c.put(2, 10+l.top, fmt.Sprintf("HW장애 %d / 전체 %d", s.Faults(), len(s.Hosts)), cDim)
}

var (
	brailleBit = [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}
	// 왼쪽 위 1, 오른쪽 위 2, 왼쪽 아래 4, 오른쪽 아래 8
	quadrant = []rune(" ▘▝▀▖▌▞▛▗▚▐▜▄▙▟█")
)

// drawGauge 의 반원은 모든 서비스일자의 합계다. 칸 하나를 점 2×4(점자) 또는 조각 2×2(블록)로 나눠 곡선을 그린다.
func (u *ui) drawGauge(c *canvas) {
	s := u.snap
	l := layoutFor(c.w, c.h)
	bx, bw := l.states, l.gauge
	ox := bx + bw/2 - 60
	c.box(bx, 1, bw, 11+l.top, "서비스 현황 · 전체 서비스일자 합계")
	total, bad, done := len(s.Hosts), s.Faults(), 0
	for _, h := range s.Hosts {
		if h.IsDone() {
			done++
		}
	}
	rest := total - done - bad
	const cw, ch = 8.4, 19.0 // 시안의 글자 칸 크기. 반원의 가로세로 비율을 정한다
	rows := 7 + l.top        // 반원이 쓰는 줄 수
	cx, cy, R := 60*cw, float64(2+rows)*ch, float64(rows)*ch
	half := int(R/cw) + 1
	at := func(px, py float64) tcell.Color {
		dx, dy := px-cx, cy-py
		d := math.Hypot(dx, dy)
		if dy < 0 || d > R || d < R*.6 || total == 0 {
			return cNone
		}
		t := (math.Pi - math.Atan2(dy, dx)) / math.Pi * float64(total)
		for _, p := range []struct {
			n int
			c tcell.Color
		}{{done, cDone}, {bad, cRed}} {
			if t < float64(p.n) {
				return p.c
			}
			t -= float64(p.n)
		}
		return cDim
	}
	ny := 4
	if u.block {
		ny = 2
	}
	for y := 2; y < 2+rows; y++ {
		for x := 60 - half + ox; x <= 60+half+ox; x++ {
			var sub [4][2]tcell.Color
			var seen []tcell.Color
			n := map[tcell.Color]int{}
			for j := range ny {
				for i := range 2 {
					v := at((float64(x-ox)+(float64(i)+.5)/2)*cw, (float64(y)+(float64(j)+.5)/float64(ny))*ch)
					sub[j][i] = v
					if n[v]++; n[v] == 1 {
						seen = append(seen, v)
					}
				}
			}
			sort.SliceStable(seen, func(i, j int) bool { return n[seen[i]] > n[seen[j]] })
			if len(seen) == 1 && seen[0] == cNone {
				continue
			}
			v := cell{}
			if u.block { // 한 칸에 2색 (바탕 포함)
				v.fg = seen[0]
				if len(seen) > 1 {
					v.bg = seen[1]
				}
				if v.fg == cNone {
					v.fg, v.bg = v.bg, v.fg
				}
				bits := 0
				for j := range 2 {
					for i := range 2 {
						if sub[j][i] != v.bg { // 세 번째 색은 글자색으로
							bits |= 1 << (j*2 + i)
						}
					}
				}
				v.r = quadrant[bits]
			} else { // 한 칸에 1색
				v.fg = seen[0]
				if v.fg == cNone {
					v.fg = seen[1]
				}
				v.r = 0x2800
				for j := range 4 {
					for i := range 2 {
						if sub[j][i] != cNone {
							v.r |= brailleBit[j][i]
						}
					}
				}
			}
			c.set(x, y, v)
		}
	}
	bold := opt{bold: true}
	c.put(57+ox, 7+l.top, "HW장애", cRed)
	c.put(58+ox, 8+l.top, fmt.Sprintf("%d대", bad), cWhite, bold)
	c.put(bx+2, 2, "전체", cDim)
	c.put(bx+2, 3, fmt.Sprintf("%d대", total), cWhite, bold)
	reach, last := "-/-", "점검 기록 없음"
	if l := s.LastCheck; l != nil {
		reach, last = fmt.Sprintf("%d/%d", l.OK, l.Target), "점검 "+l.At
		if len(s.Today) == 10 && strings.HasPrefix(l.At, s.Today[5:]+" ") {
			last = "점검 " + l.At[6:]
		}
	}
	c.put(bx+bw-7, 2, "접속", cDim)
	c.put(min(bx+bw-7, bx+bw-2-width(reach)), 3, reach, cWhite, bold)
	names, gap := []string{"서비스완료", "HW장애", "서비스 전"}, 2
	nums := []string{fmt.Sprint(done), fmt.Sprint(bad), fmt.Sprint(rest)}
	digits := len(nums[0]) + len(nums[1]) + len(nums[2])
	if digits > 6 { // 대수가 길면 줄인다. 안쪽은 45칸이다
		gap = 1
	}
	if digits > 9 {
		names = []string{"완료", "HW장애", "전"}
	}
	x := bx + 1 + gap + (bw-48)/2
	for i, fg := range []tcell.Color{cDone, cRed, cDim} {
		x = c.put(x, 9+l.top, "■", fg)
		x = c.put(x+1, 9+l.top, names[i]+" "+nums[i], cFg) + gap
	}
	x = max(bx+26, c.put(bx+2, 10+l.top, last+" · 다음 "+u.slot, cCyan)+1)
	if n := len(s.Missed); n > 0 {
		t := "! " + s.Missed[n-1] + " 누락"
		if n > 1 {
			t += fmt.Sprintf(" +%d", n-1)
		}
		if x+width(t) > bx+bw-1 {
			t = fmt.Sprintf("! 누락 %d회", n)
		}
		c.put(x, 10+l.top, t, cYellow)
	}
}

func (u *ui) drawCalendar(c *canvas) {
	s := u.snap
	today, err := time.Parse("2006-01-02", s.Today)
	if err != nil {
		return
	}
	l := layoutFor(c.w, c.h)
	bx := c.w - l.calendar
	ox := bx + (l.calendar-36)/2 - 84
	c.box(bx, 1, l.calendar, 11+l.top, fmt.Sprintf("%d년 %d월", today.Year(), today.Month()))
	for i, d := range []string{"일", "월", "화", "수", "목", "금", "토"} {
		fg := cDim
		if i == 0 {
			fg = cRed
		}
		c.put(88+ox+i*4, 2+l.top/2, d, fg)
	}
	from := map[string][]string{} // 이관 일자 -> 서비스일자
	for _, h := range s.Hosts {   // 일자 순서라서 중복은 바로 앞과만 비교한다
		if l := from[h.IDate]; h.IDate != "" && (len(l) == 0 || l[len(l)-1] != h.Date) {
			from[h.IDate] = append(l, h.Date)
		}
	}
	for d := today.AddDate(0, 0, 1-today.Day()); d.Month() == today.Month(); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		pos := d.Day() - 1 + int(d.AddDate(0, 0, 1-d.Day()).Weekday())
		x, y := 88+ox+pos%7*4, 3+l.top/2+pos/7
		fg, o := cFg, opt{}
		if u.groups[key] != nil {
			fg, o = cBg, opt{u.dcolor[key], true}
		}
		if key == s.Today {
			fg, o = cBg, opt{cWhite, true}
		}
		c.put(x, y, fmt.Sprintf("%2d", d.Day()), fg, o)
		for i, sd := range from[key] {
			if i == 2 {
				break
			}
			t := "•"
			if i == 1 && len(from[key]) > 2 {
				t = "+"
			}
			c.put(x+2+i, y, t, u.dcolor[sd], opt{bold: true})
		}
	}
	c.put(86+ox, 9+l.top, "색칸", cDim)
	c.put(91+ox, 9+l.top, "서비스일", cDim)
	c.put(101+ox, 9+l.top, "•", cWhite, opt{bold: true})
	c.put(103+ox, 9+l.top, "이관(일자색)", cDim)
}

func (u *ui) drawDates(c *canvas) {
	s := u.snap
	l := layoutFor(c.w, c.h)
	e, rows := l.dates-48, 11+l.mid
	c.box(0, 12, l.dates, 14+l.mid, "서비스 일자별 진행")
	c.put(4, 13, "일자       경과  진행", cDim)
	c.put(34+e, 13, "완료/전체", cDim)
	ds := s.DateStats()
	more := len(ds) - rows
	if more > 0 {
		ds = ds[:rows]
	}
	nw := 4
	for _, d := range ds {
		nw = max(nw, len(fmt.Sprintf("%d/%d", d.Done, d.Total)))
	}
	barW := 16 - nw + e // 대수가 길면 막대를 줄인다
	for i, d := range ds {
		y, on := 14+i, u.filter == d.Date
		u.addHit(1, y, 46+e, func() { u.setFilter(d.Date) })
		var o opt
		if on {
			o.bg = cSel
			c.fill(1, y, 46+e, cSel)
		}
		c.put(2, y, "■", u.dcolor[d.Date], o)
		fg := cWhite
		if d.Rank == 2 {
			fg = cDim
		}
		c.put(4, y, d.Date, fg, opt{o.bg, on})
		c.put(15, y, pad(DPlus(s.Today, d.Date), 6), cFg, o)
		c.hbar(21, y, barW, float64(d.Done)/float64(d.Total), cDone)
		c.put(22+barW, y, fmt.Sprintf("%d/%d", d.Done, d.Total), cFg, o)
		switch d.Rank {
		case 0:
			c.put(39+e, y, fmt.Sprintf("장애 %d", d.Fault), cRed, o)
		case 1:
			c.put(39+e, y, fmt.Sprintf("예정 %d", d.Total-d.Done), cDim, o)
		default:
			c.put(39+e, y, "완료", cDone, o)
		}
	}
	if more > 0 {
		c.put(32+e, 25+l.mid, fmt.Sprintf(" 외 %d개 일자 ", more), cDim)
	}
}

func (u *ui) drawVendors(c *canvas) {
	s := u.snap
	l := layoutFor(c.w, c.h)
	ox, e := l.dates-48, l.vendors-40
	mw, lines := e/3, 9+l.mid // mw 는 모델 칸에 더하는 폭
	c.box(l.dates, 12, l.vendors, 14+l.mid, "벤더·모델별")
	bold := opt{bold: true}
	end := c.put(50+ox, 13, "◀ [", cCyan, bold)
	u.addHit(50+ox, 13, end-50-ox, func() { u.stepDate(-1) })
	if u.filter == "" {
		c.put(57+ox+e/2, 13, "전체 서비스일자", cWhite, bold)
	} else {
		c.put(55+ox+e/2, 13, "■", u.dcolor[u.filter])
		c.put(57+ox+e/2, 13, u.filter+" ("+DPlus(s.Today, u.filter)+")", cWhite, bold)
	}
	end = c.put(77+ox+e, 13, "] ▶", cCyan, bold)
	u.addHit(77+ox+e, 13, end-77-ox-e, func() { u.stepDate(1) })
	c.put(50+ox, 14, "벤더    모델", cDim)
	c.put(79+ox+e, 14, "완/장/전", cDim)

	type row struct {
		vendor, model string
		n             [4]int // 완료, HW장애, 전 불가, 전 가능
	}
	by := map[string]*row{}
	var rows []*row
	for _, h := range s.Hosts {
		if u.filter != "" && h.Date != u.filter {
			continue
		}
		k := h.Vendor + "|" + h.Model
		if by[k] == nil {
			by[k] = &row{vendor: h.Vendor, model: h.Model}
			rows = append(rows, by[k])
		}
		i := 2
		switch {
		case h.IsDone():
			i = 0
		case h.Fault():
			i = 1
		case h.Reach:
			i = 3
		}
		by[k].n[i]++
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return cmpKeys(rows[i].vendor, rows[j].vendor, rows[i].model, rows[j].model) < 0
	})
	top := 1
	for _, r := range rows {
		top = max(top, r.n[0]+r.n[1]+r.n[2]+r.n[3])
	}
	more := len(rows) - lines
	if more > 0 {
		rows = rows[:lines]
	}
	nums, nw := make([]string, len(rows)), 6
	for i, r := range rows {
		nums[i] = fmt.Sprintf("%d/%d/%d", r.n[0], r.n[1], r.n[2]+r.n[3])
		nw = max(nw, len(nums[i]))
	}
	barW := max(4, 20-nw) + e - mw
	prev := ""
	for i, r := range rows {
		y := 15 + i
		if r.vendor != prev {
			c.put(50+ox, y, cut(r.vendor, 7), cWhite, bold)
		}
		prev = r.vendor
		c.put(58+ox, y, cut(r.model, 7+mw), cFg)
		cum, at := 0, 0
		for j, fg := range []tcell.Color{cDone, cRed, cDim, cGreen} {
			cum += r.n[j]
			for end := int(float64(cum)/float64(top)*float64(barW) + .5); at < end; at++ {
				c.set(66+ox+mw+at, y, cell{r: '▆', fg: fg})
			}
		}
		c.put(67+ox+mw+barW, y, nums[i], cFg)
	}
	if more > 0 {
		c.put(70+ox+e, 25+l.mid, fmt.Sprintf(" 외 %d개 모델 ", more), cDim)
	}
	for _, m := range []struct {
		x  int
		c  tcell.Color
		at string
	}{{50, cDone, "완료"}, {58, cRed, "HW장애"}, {68, cDim, "전 불가"}, {78, cGreen, "전 가능"}} {
		c.put(m.x+ox, 24+l.mid, "■", m.c)
		c.put(m.x+ox+2, 24+l.mid, m.at, cDim)
	}
}

func (u *ui) drawTrend(c *canvas) {
	s := u.snap
	l := layoutFor(c.w, c.h)
	bx := c.w - l.trend
	step := max(2, (l.trend-4)/14)
	high, base := 9+l.mid, 22+l.mid
	c.box(bx, 12, l.trend, 14+l.mid, "HW장애 추이 (14일)")
	tr := s.Trend()
	sum := func(m map[string]int) (n int) {
		for _, v := range m {
			n += v
		}
		return n
	}
	top := 1
	for _, d := range tr {
		top = max(top, sum(d.ByDate))
	}
	for i, d := range tr {
		n := sum(d.ByDate)
		if n == 0 {
			continue
		}
		var dates []string
		for k := range d.ByDate {
			dates = append(dates, k)
		}
		sort.Strings(dates)
		rows := max(1, int(float64(n)/float64(top)*float64(high)+.5))
		for r := range rows { // 아래부터 오래된 서비스일자 순으로 쌓는다
			at, k := (float64(r)+.5)/float64(rows)*float64(n), dates[len(dates)-1]
			for _, dt := range dates {
				if at -= float64(d.ByDate[dt]); at <= 0 {
					k = dt
					break
				}
			}
			for j := range step - 1 {
				c.set(bx+2+i*step+j, base-r, cell{r: '█', fg: u.dcolor[k]})
			}
		}
	}
	c.put(bx+2, 13, fmt.Sprintf("오늘 %d대", s.Faults()), cWhite, opt{bold: true})
	c.put(bx+2, base+1, tr[0].Day[5:], cDim)
	c.put(bx+2+13*step-3, base+1, tr[13].Day[5:], cDim)
	i := 0
	for _, d := range s.Dates() {
		if u.groups[d].fault > 0 && i < 4 {
			c.put(bx+2+i*7, base+2, "■", u.dcolor[d])
			c.put(bx+3+i*7, base+2, d[5:], cDim)
			i++
		}
	}
}

var pidRe = regexp.MustCompile(`, pid \d+\)$`)

// shortID 는 좁은 칸에서 pid 를 뺀 사용자 표시다.
func shortID(h Holder) string { return pidRe.ReplaceAllString(h.ID, ")") }

// editedBy 는 다른 사용자가 수정 중이면 "<사용자> 수정 중" 이다. w 칸을 넘으면 사용자 쪽을 자른다.
func (u *ui) editedBy(host string, w int) string {
	h, ok := u.snap.Editing[host]
	if !ok || h.Mine() {
		return ""
	}
	return cut(shortID(h), w-8) + " 수정 중"
}

func (u *ui) drawList(c *canvas, x, y, w, h int) {
	s := u.snap
	title := "서버 목록"
	if u.filter != "" {
		title += " · " + u.filter + " 만 (Esc 해제)"
	}
	if u.hideDone {
		title += " · 완료 숨김"
	}
	c.box(x, y, w, h, title)
	e := max(0, w-82)
	hw, jw, bw := 16+e/2, 9+e/4, 10+e-e/2-e/4
	c.put(x+4, y+1, pad("hostname", hw)+pad("투입", 5)+pad("상태", 18)+pad("경과", 7)+pad("job", jw)+pad("사업부", bw)+"HT", cDim)

	type line struct {
		head string
		fg   tcell.Color
		i    int
	}
	var rows []line
	pd, pm, at := "", "", 0
	for i, v := range u.vis {
		if v.Date != pd {
			g := u.groups[v.Date]
			t := fmt.Sprintf("■ %s  (%s)  완료 %d/%d", v.Date, DPlus(s.Today, v.Date), g.done, g.total)
			if days(s.Today, v.Date) < 1 {
				t += "  서비스 전"
			}
			rows = append(rows, line{head: t, fg: u.dcolor[v.Date]})
			pd, pm = v.Date, ""
		}
		if k := modelKey(v); k != pm {
			rows = append(rows, line{head: fmt.Sprintf("  %s / %s  (HW장애 %d)", v.Vendor, v.Model, u.groups[k].fault), fg: cFg})
			pm = k
		}
		if i == u.sel {
			at = len(rows)
		}
		rows = append(rows, line{i: i})
	}
	room := h - 3
	u.mouse.wheel = area{x, y + u.mouse.dy, w, h}
	margin := 2
	if u.mouse.clicked {
		margin = 1 // 맨 윗줄은 '위에서 이어짐' 이 덮는다
	}
	if at < u.listTop+margin {
		u.listTop = at - margin
	}
	if at >= u.listTop+room {
		u.listTop = at - room + 1
	}
	u.listTop = max(0, min(u.listTop, len(rows)-room))

	for j, r := range rows[u.listTop:min(len(rows), u.listTop+room)] {
		yy := y + 2 + j
		if r.head != "" {
			c.put(x+2, yy, cut(r.head, w-4), r.fg, opt{bold: true})
			continue
		}
		v := u.vis[r.i]
		if j == 0 && u.listTop > 0 {
			c.put(x+2, yy, cut(fmt.Sprintf("■ %s  %s / %s  (위에서 이어짐)", v.Date, v.Vendor, v.Model), w-4), u.dcolor[v.Date], opt{bold: true})
			continue
		}
		u.addHit(x+1, yy, w-2, func() { u.clickRow(v.Host) })
		on := r.i == u.sel
		var o opt
		if on {
			o.bg = cSel
			c.fill(x+1, yy, w-2, cSel)
		}
		name, nameFg, dayFg, day := v.Host, cWhite, cFg, DPlus(s.Today, v.Date)
		if v.Memo != "" {
			name = cut(name, hw-3) + " *"
		}
		if v.IsDone() || v.Status == Plan {
			nameFg, dayFg = cDim, cDim
		}
		if v.IsDone() {
			day = "-"
		}
		c.put(x+2, yy, "■", u.dcolor[v.Date], o)
		xx := c.put(x+4, yy, pad(name, hw), nameFg, opt{o.bg, on})
		xx = c.put(xx, yy, pad(v.YN, 5), cFg, o)
		xx = c.put(xx, yy, pad(v.Status.Short(), 18), statusColor[v.Status], o)
		xx = c.put(xx, yy, pad(day, 7), dayFg, o)
		if by := u.editedBy(v.Host, x+w-2-xx); by != "" {
			c.put(xx, yy, by, cYellow, opt{o.bg, true})
			continue
		}
		xx = c.put(xx, yy, pad(v.Job, jw), cDim, o)
		xx = c.put(xx, yy, pad(v.BU, bw), cDim, o)
		switch {
		case v.HTBad():
			c.put(xx, yy, v.HT+"≠"+v.HTReal, cRed, opt{o.bg, true})
		case v.HTReal == "?":
			c.put(xx, yy, v.HT+" ?", cDim, o)
		default:
			c.put(xx, yy, v.HT, cDim, o)
		}
	}
	if more := len(rows) - u.listTop - room; more > 0 {
		c.put(x+w-14, y+h-1, fmt.Sprintf(" 아래 %d줄 ", more), cDim)
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func (u *ui) drawDetail(c *canvas, x, y, w, h int) {
	c.box(x, y, w, h, "선택 서버 상세")
	v, ok := u.cur()
	if !ok {
		c.put(x+2, y+2, "서버가 없습니다", cDim)
		return
	}
	type item struct {
		k, v string
		fg   tcell.Color
	}
	inc, idate, recFg := orDash(v.Inc), orDash(v.IDate), cFg
	if v.Status == Need {
		inc, idate, recFg = NeedRecord, NeedRecord, cYellow
	}
	htFg := cFg
	if v.HTBad() {
		htFg = cRed
	}
	reach := "불가"
	if v.Reach {
		reach = strings.TrimSpace("가능 " + v.SeenAt)
	}
	items := []item{
		{"hostname", v.Host, cWhite}, {"서비스일자", v.Date + " " + DPlus(u.snap.Today, v.Date), u.dcolor[v.Date]},
		{"VENDOR/모델", v.Vendor + " / " + v.Model, cFg}, {"job / 사업부", v.Job + " / " + v.BU, cFg},
		{"HT", v.HTText(), htFg}, {"투입(목록)", v.YN, cFg}, {"상태", v.Status.Full(), statusColor[v.Status]},
		{"접속 확인", reach, cFg}, {"인시던트명", inc, recFg}, {"이관 일자", idate, recFg}, {"비고(목록)", orDash(v.Note), cFg},
	}
	// 메모는 두 줄까지. 다른 사용자가 수정 중이면 둘째 줄에 그 표시가 온다
	memo, by := wrap(v.Memo, w-17), u.editedBy(v.Host, w-4)
	tailRows := 1
	if by != "" || v.Memo != "" && len(memo) > 1 {
		tailRows = 2
	}
	for _, k := range []string{"투입(목록)", "job / 사업부", "HT", "VENDOR/모델", "서비스일자", "비고(목록)", "접속 확인", "이관 일자"} {
		if len(items)+tailRows <= h-2 {
			break
		}
		items = slices.DeleteFunc(items, func(r item) bool { return r.k == k })
	}
	for i, r := range items {
		c.put(x+2, y+1+i, pad(r.k, 13), cDim)
		c.put(x+15, y+1+i, cut(r.v, w-17), r.fg, opt{bold: i == 0})
	}
	my := y + 1 + len(items)
	c.put(x+2, my, "메모", cDim)
	if v.Memo == "" {
		c.put(x+15, my, "(m 키로 입력)", cDim)
	} else {
		c.put(x+15, my, memo[0], cWhite)
	}
	if tailRows == 2 && my+1 < y+h-1 {
		if by != "" {
			c.put(x+2, my+1, by, cYellow, opt{bold: true})
		} else {
			t := memo[1]
			if len(memo) > 2 {
				t = cut(t, w-20) + "..."
			}
			c.put(x+15, my+1, t, cWhite)
		}
	}
	if h > 18 {
		c.put(x+2, y+15, "이력", cCyan)
		for i, t := range tail(v.Hist, h-17) {
			c.put(x+2, y+16+i, cut(t, w-4), cDim)
		}
	}
}

// drawHistory 의 h 는 상자 높이다 (시안 40). 늘어난 줄은 위아래로 나눈다.
func (u *ui) drawHistory(c *canvas, h int) {
	s := u.snap
	c.box(0, 1, c.w, h, "이력")
	e := max(0, c.w-minW)
	hw, iw := 18+e*2/5, 30+e*2/5
	nRec := 18 + (h-40)/2
	nLog := h - 25 - (h-40)/2
	u.histTop = max(0, min(u.histTop, len(s.History)-nRec))
	u.mouse.wheel = area{0, 1, c.w, 3 + nRec} // 제목 두 줄과 이관 기록 줄
	c.put(3, 2, "이관 기록 (목록에서 지워진 서버 포함)", cCyan, opt{bold: true})
	if len(s.History) > nRec {
		c.put(70+e, 2, fmt.Sprintf("%d-%d / %d건 (↑↓ PgUp PgDn)", u.histTop+1, u.histTop+nRec, len(s.History)), cDim)
	}
	c.put(3, 3, pad("이관 일자", 18)+pad("hostname", hw)+pad("인시던트명", iw)+pad("서비스일자", 14)+"HT", cDim)
	for i, v := range s.History[u.histTop:min(len(s.History), u.histTop+nRec)] {
		y, inc, idate, fg, htFg := 4+i, v.Inc, v.IDate, cFg, cDim
		if v.Inc == "" {
			inc, idate, fg = NeedRecord, NeedRecord, cYellow
		}
		if v.HTBad() {
			htFg = cRed
		}
		x := c.put(3, y, pad(idate, 18), fg)
		x = c.put(x, y, pad(v.Host, hw), cWhite)
		x = c.put(x, y, pad(inc, iw), fg)
		x = c.put(x, y, pad(v.Date, 14), u.dcolor[v.Date])
		c.put(x, y, v.HTText(), htFg)
	}
	y := 5 + nRec
	c.put(3, y, "작업 이력 (최근 것부터)", cCyan, opt{bold: true})
	for i := 0; i < nLog && i < len(s.Log); i++ {
		c.put(3, y+1+i, cut(s.Log[len(s.Log)-1-i], c.w-6), cFg)
	}
}

// banner 는 계속 보여야 하는 알림이다: 파일 오류, 점검 중.
func (u *ui) banner() (string, tcell.Color) {
	s := u.snap
	if s.StateErr != "" {
		return s.StateErr, cRed
	}
	var out []string
	fg := cYellow
	if n := len(s.ListErrs); n > 0 {
		t := "목록 오류: 이전 목록 유지·점검 중단 · " + s.ListErrs[0]
		if n > 1 {
			t += fmt.Sprintf(" 외 %d건", n-1)
		}
		out, fg = append(out, t), cRed
	}
	if u.job != nil {
		out = append(out, u.job.name+" 중"+u.job.note)
	} else if s.Checking != nil {
		out = append(out, s.Checking.ID+" 점검 중")
	}
	return strings.Join(out, " · "), fg
}

func (u *ui) drawKeys(c *canvas, h int) {
	c.fill(0, h-1, c.w, cBar)
	x := 1
	press := func(k tcell.Key, r rune) func() {
		return func() { u.key(tcell.NewEventKey(k, r, 0)) }
	}
	// 120칸에 모두 들어가야 한다
	for _, k := range [][2]string{{"↑↓", "선택"}, {"Enter", "다음"}, {"i", "이관 기록"}, {"c", "요청 문구"}, {"e", "엑셀 복사"}, {"s", "요약"}, {"[", "이전일"}, {"]", "다음일"}, {"r", "점검"}, {"m", "메모"}, {"h", "완료숨김"}, {"b", "반원"}, {"q", "종료"}} {
		start := x
		x = c.put(x, h-1, k[0], cGreen, opt{cBar, true})
		x = c.put(x+1, h-1, k[1], cDim, opt{bg: cBar})
		switch k[0] {
		case "↑↓": // 화살표 글자를 하나씩 누른다
			u.addHit(start, h-1, runeWidth('↑'), press(tcell.KeyUp, 0))
			u.addHit(start+runeWidth('↑'), h-1, runeWidth('↓'), press(tcell.KeyDown, 0))
		case "Enter":
			u.addHit(start, h-1, x-start, press(tcell.KeyEnter, 0))
		default:
			u.addHit(start, h-1, x-start, press(tcell.KeyRune, rune(k[0][0])))
		}
		x++
	}
	if t, fg := u.banner(); t != "" {
		c.put(2, h-2, " "+cut(t, c.w-6)+" ", cBg, opt{fg, true})
	}
	if u.msg != "" {
		m := cut(u.msg, c.w-6)
		c.put(max(1, c.w-width(m)-3), h-2, " "+m+" ", cBg, opt{bg: cYellow})
	}
}
