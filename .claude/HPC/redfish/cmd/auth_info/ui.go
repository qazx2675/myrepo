package main

// 화면 상태·키 처리·그리기 (배치: docs/auth_info_mockup.html).

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"biostool/internal/uitext"
)

// viewCache 는 표나 검색어가 바뀔 때만 다시 계산하는 값입니다 (6400행에서 키마다 계산하면 화면이 밀린다).
type viewCache struct {
	t         *table
	q         string
	its       []item
	hosts, ok int
	widths    map[string][]int // 왼쪽 항목별 오른쪽 표의 열 폭 (줄이기 전)
}

type state struct {
	view           viewCache
	t              *table
	dir            string // 저장 위치 (현재 폴더)
	q, sel, msg    string // 검색어, 왼쪽에서 고른 항목, 한 번 보이고 지우는 안내
	ri             int    // 오른쪽 행 번호
	right          bool   // 오른쪽 목록에 초점
	typing, detail bool
	top, rtop      int            // 왼쪽·오른쪽 스크롤
	page           int            // PgUp/PgDn 이동 행 수 (그릴 때 정함)
	action         func(*console) // 화면을 잠시 닫고 할 일 (r·c·m)
	help           bool           // ? 도움말 화면
	helpTop        int            // 도움말의 첫 줄
	pick           *picker        // o 결과 선택 화면
	stats          map[string]*resultInfo
	dirs           []string // 결과 파일을 찾는 폴더
}

func newState(t *table, dir string) *state {
	return &state{t: t, dir: dir, sel: keyProblem, page: 10, dirs: []string{dir}, stats: map[string]*resultInfo{}}
}

// cached 는 지금 표·검색어의 캐시를 돌려줍니다.
func (s *state) cached() *viewCache {
	c := &s.view
	if c.t == s.t && c.q == s.q && c.its != nil {
		return c
	}
	if c.t != s.t {
		ss, _, _ := servers(s.t.rows)
		c.hosts, c.ok = len(ss), 0
		for _, r := range ss {
			if !hasProblem(r) {
				c.ok++
			}
		}
	}
	c.t, c.q, c.its, c.widths = s.t, s.q, items(s.t.rows, s.q), map[string][]int{}
	return c
}

// current 는 왼쪽 목록과 고른 줄 번호입니다. 고른 상태가 검색으로 사라지면 "문제 전체" 로 갑니다.
func (s *state) current() ([]item, int) {
	its := s.cached().its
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

// jump 는 숫자 키 분류 이동입니다 (1 문제 전체, 2~6 분류 모음, 7 서버 분류, 0 전체).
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
			if it.key == catKey(ci) {
				s.sel, s.ri = it.key, 0
				return
			}
		}
		s.msg = "해당 분류에 서버가 없습니다"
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
	case s.pick != nil:
		s.pickKey(k)
	case s.help:
		step := map[tuiKeyKind]int{tkUp: -1, tkDown: 1, tkPgUp: -10, tkPgDn: 10}[k.k]
		switch {
		case step != 0:
			s.helpTop = clamp(s.helpTop+step, len(helpAll()))
		case k.k == tkEsc || k.k == tkEnter || k.isRune('q') || k.isRune('?'):
			s.help = false
		}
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
				s.msg = fmt.Sprintf("저장: %s (%d대)", p, n)
			}
		case k.isRune('S'):
			if p, c, err := saveStates(s.dir, s.t.path, its); err != nil {
				s.msg = "저장 실패: " + err.Error()
			} else if _, err := saveSummary(s.dir, s.t.rows); err != nil {
				s.msg = "summary.tsv 저장 실패: " + err.Error()
			} else {
				s.msg = fmt.Sprintf("저장: %s%c 아래에 상태별 파일 %d개, summary.tsv", p, filepath.Separator, c)
			}
		case k.isRune('r'), k.isRune('R'):
			list := its[si].rows
			if k.r == 'R' { // R 은 커서·검색과 상관없이 결과 표 전체
				list = s.t.rows
			}
			if confUser2 == "" {
				s.msg = needUser2
			} else if t := rerunTargets(s.t.rows, list); len(t) > 0 {
				s.action = func(c *console) { s.rerun(c, t) }
			} else {
				s.msg = "재실행할 대상이 없습니다 (목록의 서버가 모두 완료)"
			}
		case k.isRune('c'):
			var t []string
			if !s.right {
				t = rerunTargets(s.t.rows, its[si].rows)
			} else if n > 0 { // 고른 서버 1대는 완료여도 빼지 않는다
				if r := its[si].rows[clamp(s.ri, n)]; r.host != "-" || r.ip != "-" {
					t = []string{r.srv}
				}
			}
			if len(t) > 0 {
				s.action = func(c *console) { s.createOnce(c, t) }
			} else {
				s.msg = "계정을 생성할 대상이 없습니다"
			}
		case k.isRune('m'):
			var sel row
			if n > 0 {
				sel = its[si].rows[clamp(s.ri, n)]
			}
			hosts, _ := byHost(its[si].rows)
			s.action = func(c *console) { s.menu(c, sel, hosts) }
		case k.isRune('o'):
			s.openPicker()
		case k.isRune('?'):
			s.help, s.helpTop = true, 0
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

// needUser2 는 r·R 을 user2 설정 없이 눌렀을 때의 안내입니다. r·R 은 user1·user2 를 함께 만듭니다.
const needUser2 = "r·R 은 user1·user2 를 함께 만듭니다. bios.conf 에 user2 를 정하고 auth_info encrypt 2 로 비밀번호를 저장한 뒤 다시 실행하십시오"

// footGroups 는 목적별 키 안내입니다. 묶음마다 한 줄이고, 키와 설명을 따로 두어 키에 색을 입힙니다.
var footGroups = []struct {
	name  string
	items [][2]string
}{
	{"이동", [][2]string{{"↑↓ PgUp/PgDn", "위아래"}, {"←→ Tab", "좌우"}, {"Enter", "상세"}, {"?", "도움말"}, {"q", "종료"}}},
	{"보기", [][2]string{{"1~6", "분류"}, {"7", "서버분류"}, {"0", "전체"}, {"/", "검색"}, {"o", "결과 선택"}}},
	{"실행", [][2]string{{"r", "이 분류 재실행"}, {"R", "전체 재실행"}, {"c", "1회 생성"}, {"m", "설정"}}},
	{"저장", [][2]string{{"s", "지금 목록"}, {"S", "상태별+summary.tsv"}}},
}

const footGap = "   "

// footLines 는 묶음을 폭 w 의 줄들로 만듭니다. 넘치면 항목 사이에서 끊고 묶음 이름만큼 들여 씁니다.
func footLines(w int) []string {
	var out []string
	for _, g := range footGroups {
		line, n := g.name, 0
		for _, it := range g.items {
			item := it[0] + " " + it[1]
			if n > 0 && tuiStrWidth(line+footGap+item) > w {
				out = append(out, line)
				line, n = strings.Repeat(" ", tuiStrWidth(g.name)), 0
			}
			if n == 0 {
				line += "  " + item
			} else {
				line += footGap + item
			}
			n++
		}
		out = append(out, line)
	}
	return out
}

func (s *state) footer(w int) []string {
	switch {
	case s.msg != "":
		return wrap(clean(s.msg), w)
	case s.pick != nil:
		return wrap("↑↓ PgUp/PgDn 이동   Enter 불러오기   Esc 돌아가기", w)
	case s.help:
		return []string{"↑↓ PgUp/PgDn 이동   Esc 돌아가기"}
	case s.detail:
		return []string{"Esc 목록으로"}
	case s.typing:
		return wrap("Enter 확정   Esc 검색 지움", w)
	}
	return footLines(w)
}

// paintGroups 는 안내 줄의 묶음 이름과 키에 색을 입힙니다 (폭을 맞춘 뒤에).
func paintGroups(l string) string {
	for _, g := range footGroups {
		indent := strings.Repeat(" ", tuiStrWidth(g.name))
		for _, head := range []string{g.name, indent} {
			for i, first := range g.items {
				if !strings.HasPrefix(l, head+"  "+first[0]+" "+first[1]) {
					continue
				}
				out := tuiPaint(true, "1;36", head)
				rest := l[len(head):]
				for _, it := range g.items[i:] {
					item := it[0] + " " + it[1]
					j := strings.Index(rest, item)
					if j < 0 {
						break
					}
					out += rest[:j] + tuiPaint(true, "1;33", it[0]) + " " + it[1]
					rest = rest[j+len(item):]
				}
				return out + rest
			}
		}
	}
	return l
}

var helpLines = []string{
	"이동",
	"  ↑ ↓            줄 이동",
	"  PgUp PgDn      오른쪽 목록 한 화면 이동",
	"  ← → Tab        왼쪽(분류)·오른쪽(서버) 사이 이동",
	"  Enter          오른쪽으로 가기, 한 번 더 누르면 상세",
	"보기",
	"  1~6  7  0      분류 바로가기 / 서버 분류 / 전체",
	"  /  Esc         검색 / 검색 지움",
	"  o              다른 결과 파일 불러오기",
	"실행 (화면을 잠시 닫고 묻습니다)",
	"  r              지금 분류의 완료 안 된 서버만 계정 생성을 반복 (user1·user2)",
	"  R              분류와 상관없이 전체에서 완료 안 된 서버를 반복 (user1·user2)",
	"  c              계정 생성 1회 (오른쪽에서는 고른 1대)",
	"  m              설정: 계정·비밀번호, 로그인 확인, 조치, hosts 파일",
	"저장",
	"  s / S          지금 목록 / 상태별 파일과 summary.tsv",
	"  q  Ctrl+C      종료",
}

// helpAt 은 도움말의 top 번째 줄부터 h 줄입니다. 뒤에는 HTTP 코드 표가 이어집니다.
func helpAt(top, h int) []string {
	all := helpAll()
	if top > len(all)-h {
		top = len(all) - h
	}
	if top < 0 {
		top = 0
	}
	return all[top:min2(top+h, len(all))]
}

func helpAll() []string {
	all := append([]string(nil), helpLines...)
	if !asciiScreen {
		all = append(all, "HTTP 코드의 뜻 (화면 오른쪽 아래에는 지금 목록에 나온 것만 보입니다)")
		for _, l := range uitext.HTTPTable() {
			all = append(all, "  "+strings.TrimSpace(l))
		}
	}
	return all
}

func min2(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// render 는 width x height 화면의 줄들을 만듭니다. 마지막 칸은 쓰지 않습니다(자동 줄바꿈·스크롤 방지).
func (s *state) render(width, height int) []string {
	w := width - 1
	if width < 40 || height < 10 {
		return []string{tuiTrunc("창이 너무 작습니다 (q 종료)", w)}
	}
	if s.pick != nil {
		return s.pickScreen(width, height)
	}
	its, si := s.current()
	cur := its[si]
	s.ri = clamp(s.ri, len(cur.rows))

	hosts, ok := s.view.hosts, s.view.ok
	search := ""
	if s.q != "" || s.typing {
		search = "   검색: " + s.q
		if s.typing {
			search += "_"
		}
	}
	out := []string{
		tuiSegLine(true, w, tuiSeg{"auth_info  " + titleOf(s.t, w-11), "1"}),
		tuiSegLine(true, w,
			tuiSeg{fmt.Sprintf("전체 %d대   ", hosts), ""},
			tuiSeg{fmt.Sprintf("문제 %d대", hosts-ok), "31"},
			tuiSeg{"   ", ""},
			tuiSeg{fmt.Sprintf("정상 %d대", ok), "32"},
			tuiSeg{search, "1;33"}),
		strings.Repeat("─", w),
	}
	foot := s.footer(w)
	if len(foot) > height/3 {
		foot = foot[:height/3]
	}
	// HTTP 코드 설명: 지금 목록(상세 화면이면 고른 서버)에 나온 코드만, 안내 줄 바로 위 오른쪽에
	var notes []string
	switch {
	case s.help || len(cur.rows) == 0:
	case s.detail:
		notes = httpNotes(cur.rows[s.ri:s.ri+1], w)
	default:
		notes = httpNotes(cur.rows, w)
	}
	if len(notes) > height/4 {
		notes = notes[:height/4]
	}
	h := height - len(out) - len(foot) - len(notes) - 1 // 본문 줄 수 (-1: 아래 구분선)

	var body []string
	if s.help {
		for _, l := range helpAt(s.helpTop, h) {
			if !strings.HasPrefix(l, " ") {
				l = tuiPaint(true, "1;36", tuiTrunc(l, w))
			} else {
				l = tuiTrunc(l, w)
			}
			body = append(body, l)
		}
	} else if s.detail && len(cur.rows) > 0 {
		body = s.detailLines(cur.rows[s.ri], w, h)
	} else {
		body = s.listLines(its, si, w, h)
	}
	for len(body) < h {
		body = append(body, "")
	}
	out = append(out, body...)
	out = append(out, strings.Repeat("─", w))
	out = append(out, notes...)
	for _, f := range foot {
		out = append(out, paintGroups(tuiTrunc(f, w)))
	}
	return out
}

func (s *state) detailLines(r row, w, h int) []string {
	out := []string{"호스트 이름 : " + hostShown(r), "서비스 IP   : " + r.svc, "관리 IP     : " + r.ip}
	for i := range out {
		out[i] = tuiPaint(true, "1", tuiTrunc(out[i], w))
	}
	for _, x := range r.sub { // 그 서버의 원래 행을 차례로
		out = append(out, "")
		for i, name := range s.t.header {
			name, val := koCell(name, x.cells[i])
			label := tuiPadR(name, 11) + " : "
			n := tuiStrWidth(label)
			for j, part := range wrap(val, w-n) {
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
		text := tuiPadR(indent+koName(it.label), lw-len(count)-1) + " " + count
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

	right := s.tableLines(its[si].key, its[si].rows, strings.HasPrefix(its[si].key, serverPrefix), w-lw-1, h)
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

func (s *state) tableLines(key string, rows []row, server bool, w, h int) []string {
	heads := []string{"호스트 이름", "서비스 IP", "관리 IP", "계정", "상태", "벤더", "모델", "상세"}
	if server {
		heads[3], heads[4] = "user1", "user2"
	}
	// 서버 분류가 아니면 계정 상태는 "상태" 칸에 합쳐 있으므로 계정 칸을 쓰지 않는다.
	cells := func(r row) []string {
		if server {
			return []string{hostShown(r), r.svc, r.ip, koResult("user1=" + r.account)[6:], koResult("user2=" + r.result)[6:], r.vendor, r.model, koDetail(r.detail)}
		}
		return []string{hostShown(r), r.svc, r.ip, r.account, koResult(r.result), r.vendor, r.model, koDetail(r.detail)}
	}
	const n = 7 // 상세를 뺀 열 수 (상세는 남는 폭)
	full := s.view.widths[key]
	if full == nil {
		full = make([]int, n)
		for i := range full {
			full[i] = tuiStrWidth(heads[i])
		}
		for _, r := range rows {
			for i, c := range cells(r)[:n] {
				if x := tuiStrWidth(c); x > full[i] {
					full[i] = x
				}
			}
		}
		s.view.widths[key] = full
	}
	cw := append([]int(nil), full...) // 아래에서 창 폭에 맞춰 줄인다
	low := 12                         // 상태 칸을 먼저 줄이는 한도
	if !server {
		cw[3], low = 0, 30 // "user1 정상 · user2 생성 필요" 가 보이게
	}
	// 좁으면 모델·벤더·상세 열을 차례로 숨기고(상세 화면에는 모두 나옴), 그래도 넘치면 상태·hostname·IP 순으로 줄인다.
	// 상태나 hostname 이 잘리면 고른 서버의 것을 맨 아래 줄에 다시 보이므로 IP 를 가장 늦게 줄인다. 상세 칸은 최소 8칸.
	detail, gap := 8, 2
	total := func() int {
		t := 1 + detail
		for _, x := range cw {
			if x > 0 {
				t += x + gap
			}
		}
		return t
	}
	for _, i := range []int{6, 5} {
		if total() > w {
			cw[i] = 0
		}
	}
	if total() > w {
		detail, gap = 0, 1
	}
	for _, c := range [][2]int{{4, low}, {0, 14}, {4, 8}, {3, 8}, {0, 10}, {4, 4}, {3, 4}, {0, 8}, {1, 9}, {2, 9}, {1, 4}, {2, 4}, {0, 4}} { // {열, 최소 폭}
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
				sb.WriteString(tuiPadR(c[i], cw[i]) + strings.Repeat(" ", gap))
			}
		}
		if detail > 0 {
			sb.WriteString(c[n])
		}
		return tuiPadR(sb.String(), w)
	}
	out := []string{tuiPaint(true, "90", line(heads))}
	if len(rows) == 0 {
		return append(out, tuiTrunc(" (행이 없습니다)", w))
	}
	cut := cw[0] < full[0] || cw[4] < full[4] || server && cw[3] < full[3]
	vis := h - 1
	if cut && vis > 3 {
		vis--
	}
	s.page = vis
	s.rtop = scroll(s.rtop, s.ri, len(rows), vis)
	for i := s.rtop; i < len(rows) && i < s.rtop+vis; i++ {
		l := line(cells(rows[i]))
		if i == s.ri {
			l = tuiPaint(true, selStyle(s.right), l)
		}
		out = append(out, l)
	}
	if cut && h > 4 {
		for len(out) < h-1 {
			out = append(out, "")
		}
		r := rows[s.ri]
		st := r.result
		if server {
			st = "user1=" + r.account + " user2=" + r.result
		}
		out = append(out, tuiPaint(true, "1;33", tuiTrunc(" → "+hostShown(r)+"  "+koResult(st), w)))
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
	const enter, leave = "\x1b[?1049h\x1b[?25l\x1b[?7l", "\x1b[?7h\x1b[?25h\x1b[?1049l"
	os.Stdout.WriteString(enter)
	closed := false // 화면을 이미 되돌렸는지
	closeScreen := func() {
		if !closed {
			os.Stdout.WriteString(leave)
			restore()
			closed = true
		}
	}
	defer closeScreen()

	keys := make(chan []tuiKey)
	next := make(chan struct{}, 1) // 키를 다 처리한 뒤에만 다시 읽어, 재실행 중 입력을 가로채지 않는다
	go readKeys(keys, next)

	s := newState(t, dir)
	s.dirs = append(searchDirs(), dir)
	loadNames()
	ready := make(chan struct{})
	close(ready)
	for {
		w, h := tuiTermSize(outFd)
		os.Stdout.WriteString("\x1b[H" + strings.Join(s.render(w, h), "\x1b[K\r\n") + "\x1b[K\x1b[J")
		var idle <-chan struct{} // 결과 선택 화면의 건수는 키가 없는 틈에 하나씩 센다
		if s.pending() {
			idle = ready
		}
		select {
		case <-idle:
			s.countOne()
		case <-quit:
			return nil
		case <-resize:
			os.Stdout.WriteString("\x1b[2J")
		case ks := <-keys:
			for _, k := range ks {
				if s.key(k) {
					return nil
				}
				if s.action == nil {
					continue
				}
				act := s.action
				s.action = nil
				closeScreen()
				c := newConsole(restore)
				act(c)
				c.close()
				if c.quit {
					return nil
				}
				select {
				case <-quit: // 실행 중의 Ctrl+C 는 console 이 처리했다
				default:
				}
				r, err := tuiMakeRaw(in)
				if err != nil {
					return err
				}
				restore, closed = r, false
				os.Stdout.WriteString(enter)
				break // 'r'·'c'·'m' 뒤에 함께 들어온 키는 버린다
			}
			next <- struct{}{}
		}
	}
}
