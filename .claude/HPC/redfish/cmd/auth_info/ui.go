package main

// 화면 상태·키 처리·그리기 (배치: docs/auth_info_mockup.html).

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type state struct {
	t              *table
	dir            string // 저장 위치 (현재 폴더)
	q, sel, msg    string // 검색어, 왼쪽에서 고른 항목, 한 번 보이고 지우는 안내
	ri             int    // 오른쪽 행 번호
	right          bool   // 오른쪽 목록에 초점
	typing, detail bool
	top, rtop      int // 왼쪽·오른쪽 스크롤
	page           int // PgUp/PgDn 이동 행 수 (그릴 때 정함)
}

func newState(t *table, dir string) *state { return &state{t: t, dir: dir, sel: keyProblem, page: 10} }

// current 는 왼쪽 목록과 고른 줄 번호입니다. 고른 상태가 검색으로 사라지면 "문제 전체" 로 갑니다.
func (s *state) current() ([]item, int) {
	its := items(s.t.rows, s.q)
	for i, it := range its {
		if it.key == s.sel {
			return its, i
		}
	}
	s.sel, s.ri = keyProblem, 0
	return its, 0
}

func clamp(v, n int) int {
	if v >= n {
		v = n - 1
	}
	if v < 0 {
		v = 0
	}
	return v
}

// jump 는 숫자 키 분류 이동입니다 (1 문제 전체, 2~6 분류의 첫 상태, 0 전체).
func (s *state) jump(k rune, its []item) {
	switch k {
	case '1':
		s.sel = keyProblem
	case '7':
		s.sel = serverGroups[0].key
	case '0':
		s.sel = keyAll
	default:
		ci := int(k - '2')
		for _, it := range its[1 : len(its)-1] {
			if !strings.HasPrefix(it.key, serverPrefix) && classify(it.key) == ci {
				s.sel, s.ri = it.key, 0
				return
			}
		}
		s.msg = "해당 분류에 행이 없습니다"
		return
	}
	s.ri = 0
}

// key 는 키 하나를 처리하고, 끝내야 하면 true 를 돌려줍니다.
func (s *state) key(k tuiKey) bool {
	s.msg = ""
	if k.isRune(tuiCtrlC) || k.k == tkEOF {
		return true
	}
	switch {
	case s.typing:
		switch {
		case k.k == tkEnter:
			s.typing = false
		case k.k == tkEsc:
			s.q, s.typing = "", false
		case k.isRune(tuiBackspace):
			if _, n := utf8.DecodeLastRuneInString(s.q); n > 0 {
				s.q = s.q[:len(s.q)-n]
			}
		case k.k == tkRune && k.r >= 0x20:
			s.q += clean(string(k.r))
		default:
			return false
		}
		s.ri = 0
	case s.detail:
		if k.k == tkEsc || k.k == tkEnter || k.isRune('q') {
			s.detail = false
		}
	default:
		its, si := s.current()
		n := len(its[si].rows)
		switch {
		case k.k == tkUp || k.k == tkDown:
			d := 1
			if k.k == tkUp {
				d = -1
			}
			if s.right {
				s.ri = clamp(s.ri+d, n)
			} else {
				s.sel, s.ri = its[clamp(si+d, len(its))].key, 0
			}
		case k.k == tkPgUp && s.right:
			s.ri = clamp(s.ri-s.page, n)
		case k.k == tkPgDn && s.right:
			s.ri = clamp(s.ri+s.page, n)
		case k.isRune(tuiTab) || k.k == tkBackTab:
			s.right = !s.right
		case k.k == tkRight:
			s.right = true
		case k.k == tkLeft:
			s.right = false
		case k.k == tkEsc:
			s.q = ""
		case k.k == tkEnter:
			if !s.right {
				s.right = true
			} else if n > 0 {
				s.detail = true
			}
		case k.isRune('/'):
			s.typing = true
		case k.k == tkRune && k.r >= '0' && k.r <= '7':
			s.jump(k.r, its)
		case k.isRune('s'):
			if p, err := saveOne(s.dir, s.t.path, its[si]); err != nil {
				s.msg = "저장 실패: " + err.Error()
			} else {
				s.msg = fmt.Sprintf("저장: %s (%d행)", p, n)
			}
		case k.isRune('S'):
			if p, c, err := saveStates(s.dir, s.t.path, its); err != nil {
				s.msg = "저장 실패: " + err.Error()
			} else {
				s.msg = fmt.Sprintf("저장: %s%c 아래에 상태별 파일 %d개", p, filepath.Separator, c)
			}
		case k.isRune('q'):
			return true
		}
	}
	return false
}

// wrap 은 s 를 표시 폭 w 의 줄들로 나눕니다.
func wrap(s string, w int) []string {
	var out []string
	var sb strings.Builder
	used := 0
	for _, r := range s {
		if rw := tuiRuneWidth(r); used+rw > w && used > 0 {
			out = append(out, sb.String())
			sb.Reset()
			used = 0
		}
		sb.WriteRune(r)
		used += tuiRuneWidth(r)
	}
	return append(out, sb.String())
}

// scroll 은 sel 줄이 h 줄 창 안에 보이도록 시작 줄을 정합니다.
func scroll(top, sel, total, h int) int {
	if sel < top {
		top = sel
	}
	if sel >= top+h {
		top = sel - h + 1
	}
	return clamp(top, total-h+1)
}

// selStyle 은 고른 줄의 색입니다 (초점 있는 쪽은 반전, 없는 쪽은 회색 바탕).
func selStyle(focus bool) string {
	if focus {
		return "7"
	}
	return "100"
}

func (s *state) footer(w int) []string {
	text := "↑↓ 이동  ←→/Tab 목록전환  1~6 분류  7 서버분류  0 전체  / 검색  Enter 상세  s 저장  S 상태별 저장  q 종료"
	switch {
	case s.msg != "":
		return wrap(clean(s.msg), w)
	case s.detail:
		text = "Esc 목록으로"
	case s.typing:
		text = "Enter 확정   Esc 검색 지움"
	}
	var out []string
	line := ""
	for _, part := range strings.Split(text, "  ") {
		switch {
		case line == "":
			line = part
		case tuiStrWidth(line+"  "+part) <= w:
			line += "  " + part
		default:
			out = append(out, line)
			line = part
		}
	}
	return append(out, line)
}

// render 는 width x height 화면의 줄들을 만듭니다. 마지막 칸은 쓰지 않습니다(자동 줄바꿈·스크롤 방지).
func (s *state) render(width, height int) []string {
	w := width - 1
	if width < 40 || height < 10 {
		return []string{tuiTrunc("창이 너무 작습니다 (q 종료)", w)}
	}
	its, si := s.current()
	cur := its[si]
	s.ri = clamp(s.ri, len(cur.rows))

	hosts, ok := map[string]bool{}, 0
	for _, r := range s.t.rows {
		hosts[r.host] = true
		if classify(r.result) == catOK {
			ok++
		}
	}
	search := ""
	if s.q != "" || s.typing {
		search = "   검색: " + s.q
		if s.typing {
			search += "_"
		}
	}
	out := []string{
		tuiSegLine(true, w, tuiSeg{"auth_info  " + s.t.path, "1"}),
		tuiSegLine(true, w,
			tuiSeg{fmt.Sprintf("전체 %d행 (%d대)   ", len(s.t.rows), len(hosts)), ""},
			tuiSeg{fmt.Sprintf("문제 %d행", len(s.t.rows)-ok), "31"},
			tuiSeg{"   ", ""},
			tuiSeg{fmt.Sprintf("정상 %d행", ok), "32"},
			tuiSeg{search, "1;33"}),
		strings.Repeat("─", w),
	}
	foot := s.footer(w)
	if len(foot) > height/3 {
		foot = foot[:height/3]
	}
	h := height - len(out) - len(foot) - 1 // 본문 줄 수 (-1: 아래 구분선)

	var body []string
	if s.detail && len(cur.rows) > 0 {
		body = s.detailLines(cur.rows[s.ri], w, h)
	} else {
		body = s.listLines(its, si, w, h)
	}
	for len(body) < h {
		body = append(body, "")
	}
	out = append(out, body...)
	out = append(out, strings.Repeat("─", w))
	for _, f := range foot {
		out = append(out, tuiTrunc(f, w))
	}
	return out
}

func (s *state) detailLines(r row, w, h int) []string {
	var out []string
	subs := r.sub // 서버 분류 줄이면 그 서버의 행을 차례로
	if subs == nil {
		subs = []row{r}
	}
	for k, x := range subs {
		if k > 0 {
			out = append(out, "")
		}
		for i, name := range s.t.header {
			label := tuiPadR(name, 8) + " : "
			n := tuiStrWidth(label)
			for j, part := range wrap(x.cells[i], w-n) {
				if j > 0 {
					label = strings.Repeat(" ", n)
				}
				out = append(out, tuiTrunc(label+part, w))
			}
		}
	}
	if len(out) > h {
		out = append(out[:h-1], "… (창을 키우면 더 보입니다)")
	}
	return out
}

func (s *state) listLines(its []item, si, w, h int) []string {
	// 왼쪽: 분류 제목 줄과 상태 줄
	lw := w / 3 // 24~30칸 (좁은 창은 화면의 2/5 까지)
	if lw > 30 {
		lw = 30
	}
	if lw < 24 {
		lw = 24
	}
	if lw > w*2/5 {
		lw = w * 2 / 5
	}
	var left []string
	selLine := 0
	for i, it := range its {
		if it.cat != "" {
			left = append(left, tuiPaint(true, "1;36", tuiPadR(" "+it.cat, lw)))
		}
		if it.key == keyAll {
			left = append(left, strings.Repeat(" ", lw))
		}
		count := fmt.Sprintf("%d ", len(it.rows))
		indent := "   "
		if it.key == keyProblem || it.key == keyAll {
			indent = " "
		}
		text := tuiPadR(indent+it.label, lw-len(count)-1) + " " + count
		st := it.color
		if i == si {
			selLine, st = len(left), selStyle(!s.right)
		}
		left = append(left, tuiPaint(true, st, text))
	}
	s.top = scroll(s.top, selLine, len(left), h)
	if s.top > 0 && s.top == selLine && h > 1 { // 분류 제목도 함께 보이게
		s.top--
	}

	right := s.tableLines(its[si].rows, strings.HasPrefix(its[si].key, serverPrefix), w-lw-1, h)
	var out []string
	for i := 0; i < h; i++ {
		l := strings.Repeat(" ", lw)
		if s.top+i < len(left) {
			l = left[s.top+i]
		}
		r := ""
		if i < len(right) {
			r = right[i]
		}
		out = append(out, l+"│"+r)
	}
	return out
}

func (s *state) tableLines(rows []row, server bool, w, h int) []string {
	heads := []string{"호스트", "IP", "벤더", "모델", "계정", "상태", "상세"}
	if server {
		heads[4], heads[5] = "user1", "user2"
	}
	cells := func(r row) []string { return []string{r.host, r.ip, r.vendor, r.model, r.account, r.result, r.detail} }
	const n = 6 // 상세를 뺀 열 수 (상세는 남는 폭)
	cw := make([]int, n)
	for i := range cw {
		cw[i] = tuiStrWidth(heads[i])
	}
	for _, r := range rows {
		for i, c := range cells(r)[:n] {
			if x := tuiStrWidth(c); x > cw[i] {
				cw[i] = x
			}
		}
	}
	// 좁으면 모델·벤더 열을 차례로 숨기고(상세 화면에는 모두 나옴), 그래도 넘치면 상태를 줄이고 계정을 숨긴 뒤
	// IP·호스트 순으로 줄인다. 상세 칸은 최소 8칸을 남긴다.
	total := func() int {
		t := 1 + 8
		for _, x := range cw {
			if x > 0 {
				t += x + 2
			}
		}
		return t
	}
	for _, i := range []int{3, 2} {
		if total() > w {
			cw[i] = 0
		}
	}
	// 계정(user1·user2 행 구분)은 상태를 12칸까지 줄여도 넘칠 때만 숨긴다.
	if over := total() - w; over > 0 && cw[5] > 12 {
		if cw[5] -= over; cw[5] < 12 {
			cw[5] = 12
		}
	}
	if total() > w && !server { // 서버 분류에서 4번 열은 user1 상태라 숨기지 않는다
		cw[4] = 0
	}
	for _, c := range [][2]int{{5, 12}, {4, 12}, {1, 9}, {0, 8}, {5, 4}, {4, 4}, {1, 4}, {0, 4}} { // {열, 최소 폭}
		if over := total() - w; over > 0 && cw[c[0]] > c[1] {
			if cw[c[0]] -= over; cw[c[0]] < c[1] {
				cw[c[0]] = c[1]
			}
		}
	}
	line := func(c []string) string {
		var sb strings.Builder
		sb.WriteString(" ")
		for i := 0; i < n; i++ {
			if cw[i] > 0 {
				sb.WriteString(tuiPadR(c[i], cw[i]) + "  ")
			}
		}
		sb.WriteString(c[n])
		return tuiPadR(sb.String(), w)
	}
	out := []string{tuiPaint(true, "90", line(heads))}
	if len(rows) == 0 {
		return append(out, tuiTrunc(" (행이 없습니다)", w))
	}
	vis := h - 1
	s.page = vis
	s.rtop = scroll(s.rtop, s.ri, len(rows), vis)
	for i := s.rtop; i < len(rows) && i < s.rtop+vis; i++ {
		l := line(cells(rows[i]))
		if i == s.ri {
			l = tuiPaint(true, selStyle(s.right), l)
		}
		out = append(out, l)
	}
	return out
}

// tui 는 raw 터미널에서 화면을 돌립니다. 어떤 종료 경로에서도 터미널을 되돌립니다.
func tui(t *table) error {
	in, outFd := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if !isTTY(outFd) || !isTTY(in) {
		return fmt.Errorf("터미널(TTY)에서 실행하십시오 (파이프·리다이렉트·cron 에서는 화면을 열 수 없습니다)")
	}
	dir, err := os.Getwd()
	if err != nil {
		dir = "."
	}
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, tuiQuitSignals()...)
	defer signal.Stop(quit)
	resize := make(chan os.Signal, 1)
	tuiNotifyResize(resize)

	restore, err := tuiMakeRaw(in)
	if err != nil {
		return err
	}
	// 대체 화면, 커서 숨김, 자동 줄바꿈 끔
	os.Stdout.WriteString("\x1b[?1049h\x1b[?25l\x1b[?7l")
	defer func() {
		os.Stdout.WriteString("\x1b[?7h\x1b[?25h\x1b[?1049l")
		restore()
	}()

	keys := make(chan []tuiKey)
	go readKeys(keys)

	s := newState(t, dir)
	for {
		w, h := tuiTermSize(outFd)
		os.Stdout.WriteString("\x1b[H" + strings.Join(s.render(w, h), "\x1b[K\r\n") + "\x1b[K\x1b[J")
		select {
		case <-quit:
			return nil
		case <-resize:
			os.Stdout.WriteString("\x1b[2J")
		case ks := <-keys:
			for _, k := range ks {
				if s.key(k) {
					return nil
				}
			}
		}
	}
}
