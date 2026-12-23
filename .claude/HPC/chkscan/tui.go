package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/transform"
)

const (
	minW, minH = 80, 20

	paneList, paneCode, paneAn = 0, 1, 2

	viewSum, viewPrompt, viewResult, viewMemo, viewFind, viewPath = 0, 1, 2, 3, 4, 5
)

var (
	colBg  = tcell.NewHexColor(0x10151a)
	colBar = tcell.NewHexColor(0x1b242b)
	colCur = tcell.NewHexColor(0x24503f)
	colMk  = tcell.NewHexColor(0x1a2b26)
	colOn  = tcell.NewHexColor(0x5a4a14)

	stBase = tcell.StyleDefault.Background(colBg).Foreground(tcell.NewHexColor(0xcfd8dc))
	stDim  = stBase.Foreground(tcell.NewHexColor(0x7d909b))
	stOK   = stBase.Foreground(tcell.NewHexColor(0x7fd0ae))
	stFail = stBase.Foreground(tcell.NewHexColor(0xff9385))
	stWarn = stBase.Foreground(tcell.NewHexColor(0xf0c86a))
)

// 한국어 자판 상태에서 같은 자리의 글쇠.
var koKeys = map[rune]rune{'ㅁ': 'a', 'ㅡ': 'm', 'ㅔ': 'p', 'ㄱ': 'r', 'ㅂ': 'q'}

func init() {
	// tcell 은 EUC-KR 로케일(ko_KR.eucKR 등)을 몰라 화면을 열지 못한다.
	tcell.RegisterEncoding("euckr", eucKR{korean.EUCKR})
	tcell.RegisterEncoding("euc-kr", eucKR{korean.EUCKR})
}

// eucKR 은 한글의 첫 바이트만 왔을 때 오류로 버리지 않고 다음 바이트를 기다린다.
// tcell 은 한 바이트씩 atEOF=true 로 풀어서, 그대로 쓰면 한글 입력이 모두 사라진다.
type eucKR struct{ encoding.Encoding }

func (e eucKR) NewDecoder() *encoding.Decoder {
	return &encoding.Decoder{Transformer: waitMore{e.Encoding.NewDecoder().Transformer}}
}

type waitMore struct{ transform.Transformer }

func (w waitMore) Transform(dst, src []byte, _ bool) (int, int, error) {
	return w.Transformer.Transform(dst, src, false)
}

// span 은 한 가지 색으로 쓰는 글이다.
type span struct {
	text string
	st   tcell.Style
}

type ui struct {
	s         tcell.Screen
	items     []Item
	title     string
	statePath string
	st        State
	noSave    bool   // 상태 파일을 읽지 못했으면 덮어쓰지 않는다
	msg       string // 제목 줄의 오류

	cur, listTop    int
	codeTop         int
	on              int // 강조하는 코드 줄, 없으면 0
	anCur, anTop    int
	botTop, botRows int
	focus, view     int
	query           string
	rows            []ResultRow
	resPath         string

	in     []rune
	pos    int
	inErr  string
	paste  bool
	paneH  int // 칸 제목을 뺀 높이
	botH   int
	reveal bool // 다음 그리기에서 강조 줄이 보이게 코드를 옮긴다
}

func newUI(s tcell.Screen, items []Item, title, statePath string) *ui {
	u := &ui{s: s, items: items, title: title, statePath: statePath}
	st, err := LoadState(statePath)
	if err != nil {
		u.noSave = true
		u.msg = "상태 파일 읽기 실패, 저장 안 함: " + err.Error()
	}
	u.st = st
	return u
}

// RunTUI 는 화면을 열고 q 를 누를 때까지 돈다. 어떻게 끝나도 터미널을 되돌린다.
func RunTUI(s tcell.Screen, items []Item, title, statePath string) error {
	if err := s.Init(); err != nil {
		return err
	}
	defer s.Fini()
	s.EnablePaste()
	u := newUI(s, items, title, statePath)
	u.draw()
	for {
		ev := s.PollEvent()
		if ev == nil {
			return nil
		}
		if e, ok := ev.(*tcell.EventError); ok {
			return e
		}
		if u.handle(ev) {
			return nil
		}
		if !s.HasPendingEvent() {
			u.draw()
		}
	}
}

// ---------------------------------------------------------------- 상태

func (u *ui) selected(i int) bool { return u.st.Sel[u.items[i].Raw] }
func (u *ui) memo(i int) string   { return u.st.Memo[u.items[i].Raw] }

func (u *ui) selCount() int {
	n := 0
	for i := range u.items {
		if u.selected(i) {
			n++
		}
	}
	return n
}

func (u *ui) setSel(i int, v bool) {
	if v {
		u.st.Sel[u.items[i].Raw] = true
	} else {
		delete(u.st.Sel, u.items[i].Raw)
	}
}

func (u *ui) save() {
	if u.noSave {
		return
	}
	u.msg = ""
	if err := u.st.Save(u.statePath); err != nil {
		u.msg = "저장 실패: " + err.Error()
	}
}

func (u *ui) prompt() string {
	sel, memo := map[int]bool{}, map[int]string{}
	for i, it := range u.items {
		sel[it.No], memo[it.No] = u.selected(i), u.memo(i)
	}
	return strings.TrimRight(Prompt(u.items, sel, memo, u.items[u.cur].No), "\n")
}

func (u *ui) hit(i int, q string) bool {
	it := u.items[i]
	return strings.Contains(strings.ToLower(it.Name+"\n"+it.Src), strings.ToLower(q))
}

// status 는 결과를 붙인 뒤의 OK/FAIL 이다. 하나라도 가릴 수 없으면 ? 다.
func (u *ui) status(no int) string {
	s := ""
	for _, r := range u.rows {
		if r.No == no && s != "FAIL" && (s != "?" || r.Status == "FAIL") {
			s = r.Status
		}
	}
	return s
}

// hasUnknown 은 코드만으로 기준이나 대상을 알 수 없는 스크립트인지 본다.
func hasUnknown(it Item) bool {
	for _, c := range it.Checks {
		if c.Unknown || strings.HasPrefix(c.Target, "?") {
			return true
		}
	}
	return len(it.Checks) == 0
}

func (u *ui) refs() []Ref {
	a := u.items[u.cur].Analysis
	var out []Ref
	for _, g := range [][]Ref{a.Files, a.Cmds, a.Stds, a.Msgs} {
		out = append(out, g...)
	}
	return out
}

// ---------------------------------------------------------------- 키

// handle 은 이벤트 하나를 처리하고, 끝낼 때 true 를 돌려준다.
func (u *ui) handle(ev tcell.Event) bool {
	switch e := ev.(type) {
	case *tcell.EventResize:
		u.s.Sync()
	case *tcell.EventPaste:
		u.paste = e.Start()
	case *tcell.EventKey:
		if e.Key() == tcell.KeyCtrlC {
			return true
		}
		if u.view >= viewMemo {
			u.inputKey(e)
			return false
		}
		if u.paste {
			return false
		}
		r := rune(0)
		if e.Key() == tcell.KeyRune {
			r = unicode.ToLower(e.Rune())
			if k, ok := koKeys[r]; ok {
				r = k
			}
		}
		if r == 'q' {
			return true
		}
		if w, h := u.s.Size(); len(u.items) > 0 && w >= minW && h >= minH {
			u.command(e.Key(), r)
		}
	}
	return false
}

func (u *ui) command(k tcell.Key, r rune) {
	switch k {
	case tcell.KeyUp:
		u.move(-1)
	case tcell.KeyDown:
		u.move(1)
	case tcell.KeyPgUp:
		u.page(-1)
	case tcell.KeyPgDn:
		u.page(1)
	case tcell.KeyTab:
		u.setFocus((u.focus + 1) % 3)
	case tcell.KeyBacktab:
		u.setFocus((u.focus + 2) % 3)
	case tcell.KeyEscape:
		u.view, u.query, u.on, u.focus, u.botTop = viewSum, "", 0, paneList, 0
	}
	switch r {
	case ' ':
		u.setSel(u.cur, !u.selected(u.cur))
		u.save()
	case 'a':
		all := u.selCount() < len(u.items)
		for i := range u.items {
			u.setSel(i, all)
		}
		u.save()
	case 'm':
		u.input(viewMemo, u.memo(u.cur))
	case 'p':
		u.view, u.focus, u.botTop = viewPrompt, paneList, 0
	case 'r':
		u.input(viewPath, u.resPath)
	case '/':
		u.input(viewFind, u.query)
	}
}

func (u *ui) setFocus(p int) {
	u.focus = p
	if p == paneAn {
		u.moveRef(0)
	}
}

func (u *ui) move(d int) {
	switch u.focus {
	case paneList:
		for i := u.cur + d; i >= 0 && i < len(u.items); i += d {
			if u.hit(i, u.query) {
				u.goTo(i)
				return
			}
		}
	case paneCode:
		u.codeTop += d // 범위는 그릴 때 맞춘다
	case paneAn:
		u.moveRef(d)
	}
}

func (u *ui) goTo(i int) {
	u.cur, u.on, u.codeTop, u.anCur, u.anTop = i, 0, 0, 0, 0
	if u.view != viewResult {
		u.view, u.botTop = viewSum, 0
	}
}

func (u *ui) moveRef(d int) {
	refs := u.refs()
	if len(refs) == 0 {
		return
	}
	u.anCur = min(max(u.anCur+d, 0), len(refs)-1)
	u.on, u.reveal = refs[u.anCur].Line, true
}

// page 는 활성 칸을 한 화면 옮긴다. 목록에서는 아래 칸이 넘칠 때 아래 칸을 옮긴다.
func (u *ui) page(d int) {
	if u.focus == paneCode {
		u.codeTop += d * u.paneH
		return
	}
	if u.focus == paneList && u.botRows > u.botH {
		u.botTop += d * max(1, u.botH-1)
		return
	}
	for i := 0; i < u.paneH; i++ {
		u.move(d)
	}
}

func (u *ui) input(view int, text string) {
	u.view, u.in, u.inErr, u.botTop = view, []rune(text), "", 0
	u.pos = len(u.in)
}

func (u *ui) inputKey(e *tcell.EventKey) {
	k, r := e.Key(), e.Rune()
	if u.paste && (k == tcell.KeyEnter || k == tcell.KeyLF || k == tcell.KeyTab) {
		k, r = tcell.KeyRune, ' '
	}
	if u.paste && k != tcell.KeyRune {
		return
	}
	switch k {
	case tcell.KeyEnter:
		u.submit()
		return
	case tcell.KeyEscape:
		u.view, u.botTop = viewSum, 0
		return
	case tcell.KeyRune:
		u.in = append(u.in[:u.pos], append([]rune{r}, u.in[u.pos:]...)...)
		u.pos++
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if u.pos > 0 {
			u.in = append(u.in[:u.pos-1], u.in[u.pos:]...)
			u.pos--
		}
	case tcell.KeyDelete:
		if u.pos < len(u.in) {
			u.in = append(u.in[:u.pos], u.in[u.pos+1:]...)
		}
	case tcell.KeyLeft:
		u.pos = max(u.pos-1, 0)
	case tcell.KeyRight:
		u.pos = min(u.pos+1, len(u.in))
	case tcell.KeyHome:
		u.pos = 0
	case tcell.KeyEnd:
		u.pos = len(u.in)
	}
	u.inErr = ""
}

func (u *ui) submit() {
	text := strings.TrimSpace(string(u.in))
	next := viewSum
	switch u.view {
	case viewMemo:
		text = strings.Join(strings.Fields(text), " ")
		if text == "" {
			delete(u.st.Memo, u.items[u.cur].Raw)
		} else {
			u.st.Memo[u.items[u.cur].Raw] = text
		}
		u.save()
	case viewFind:
		first := -1
		for i := range u.items {
			if u.hit(i, text) {
				first = i
				break
			}
		}
		if first < 0 {
			u.inErr = "검색 결과 없음"
			return
		}
		u.query = text
		if !u.hit(u.cur, text) {
			u.goTo(first)
		}
	case viewPath:
		if text == "" {
			return
		}
		out, err := readResult(text)
		if err == nil {
			_, err = ResultText(out, u.items)
		}
		if err != nil {
			u.inErr = "오류: " + err.Error()
			return
		}
		u.rows, u.resPath = MatchResult(out, u.items), text
		next, u.focus = viewResult, paneList
	}
	u.view, u.botTop = next, 0
}

func readResult(path string) (string, error) {
	fi, err := os.Stat(path)
	if os.IsNotExist(err) {
		return "", fmt.Errorf("파일 없음: %s", path)
	}
	if err != nil {
		return "", fmt.Errorf("파일을 읽지 못함: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("일반 파일이 아닙니다: %s", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("파일을 읽지 못함: %w", err)
	}
	return DecodeText(b), nil
}

// ---------------------------------------------------------------- 글자

// clean 은 탭을 펴고 제어 문자를 공백으로 바꾼다.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ReplaceAll(s, "\t", "    "))
}

// cut 은 칸 수 w 를 넘는 글을 자르고 끝에 … 를 붙인다.
func cut(s string, w int) string { return runewidth.Truncate(s, w, "…") }

// wrap 은 칸 수 w 마다 줄을 나눈다. 빈 글도 한 줄이다.
func wrap(s string, w int) []string {
	var out []string
	start, n := 0, 0
	for i, r := range s {
		rw := runewidth.RuneWidth(r)
		if n+rw > w {
			out = append(out, s[start:i])
			start, n = i, 0
		}
		n += rw
	}
	return append(out, s[start:])
}

func pad(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-runewidth.StringWidth(s)))
}

// put 은 x 부터 최대 w 칸에 쓰고 다음 x 를 돌려준다.
func (u *ui) put(x, y, w int, s string, st tcell.Style) int {
	rs := []rune(cut(clean(s), w))
	for i := 0; i < len(rs); {
		j := i + 1
		for j < len(rs) && runewidth.RuneWidth(rs[j]) == 0 {
			j++
		}
		u.s.SetContent(x, y, rs[i], rs[i+1:j], st)
		x += runewidth.RuneWidth(rs[i])
		i = j
	}
	return x
}

func (u *ui) fill(x, y, w int, r rune, st tcell.Style) {
	for i := 0; i < w; i++ {
		u.s.SetContent(x+i, y, r, nil, st)
	}
}

// ---------------------------------------------------------------- 그리기

func (u *ui) mark(st tcell.Style, bg tcell.Color) tcell.Style {
	if u.s.Colors() < 256 { // 색이 적은 터미널에서는 어두운 배경색이 구별되지 않는다
		return st.Reverse(bg != colMk && bg != colBar)
	}
	return st.Background(bg)
}

func (u *ui) draw() {
	defer u.s.Show()
	u.s.HideCursor()
	u.s.Fill(' ', stBase)
	w, h := u.s.Size()
	if w < minW || h < minH {
		for y, l := range wrap("창을 80x20 이상으로 키워 주세요", max(w, 2)) {
			u.put(0, y, w, l, stWarn)
		}
		return
	}
	u.drawTitle(w)
	keys := u.keyLines(w)
	for i, l := range keys {
		x := 1
		for _, sp := range l {
			x = u.put(x, h-len(keys)+i, w-x, sp.text, sp.st)
		}
	}
	bottom := h - len(keys) - 1 // 키 줄 위 가로줄
	u.fill(0, bottom, w, '─', stDim)
	if len(u.items) == 0 {
		u.put(1, 2, w-2, "run.txt에 스크립트가 없습니다", stWarn)
		return
	}

	lines, cx, cy := u.bottomLines(w - 2)
	u.botRows = len(lines)
	u.botH = min(max(len(lines), h*28/100), h*39/100)
	if cy >= 0 { // 입력 중에는 커서가 보이게 한다
		u.botTop = min(max(u.botTop, cy-u.botH+1), cy)
	}
	u.botTop = max(0, min(u.botTop, len(lines)-u.botH))
	top := bottom - u.botH
	u.fill(0, top-1, w, '─', stDim)
	if len(lines) > u.botH {
		t := fmt.Sprintf(" %d-%d/%d행 · PgUp/PgDn ", u.botTop+1, u.botTop+u.botH, len(lines))
		u.put(w-2-runewidth.StringWidth(t), top-1, w, t, stWarn)
	}
	for i := 0; i < u.botH && u.botTop+i < len(lines); i++ {
		l := lines[u.botTop+i]
		u.put(1, top+i, w-1, l.text, l.st)
	}
	if cy >= 0 {
		u.s.ShowCursor(1+cx, top+cy-u.botTop)
	}

	u.paneH = top - 1 - 2
	lw, aw := min(max(w/4, 20), 28), min(max(w/3, 26), 40)
	cw := w - lw - aw - 2
	for y := 1; y < top-1; y++ {
		u.put(lw, y, 1, "│", stDim)
		u.put(lw+1+cw, y, 1, "│", stDim)
	}
	u.drawList(0, lw)
	u.drawCode(lw+1, cw)
	u.drawAnalysis(lw+cw+2, aw)
}

func (u *ui) drawTitle(w int) {
	st := u.mark(stBase, colBar)
	u.fill(0, 0, w, ' ', st)
	right := fmt.Sprintf("%d개 · 선택 %d", len(u.items), u.selCount())
	if u.query != "" {
		right += " · 검색 " + cut(clean(u.query), 20)
	}
	rst := st
	if u.msg != "" {
		right, rst = cut(clean(u.msg), w*2/3), u.mark(stWarn, colBar)
	}
	rx := w - 1 - runewidth.StringWidth(right)
	u.put(1, 0, rx-3, "chkscan  "+u.title, st)
	u.put(rx, 0, w-rx, right, rst)
}

func (u *ui) keyLines(w int) [][]span {
	var out [][]span
	var l []span
	x := 1
	for _, k := range [][2]string{{"↑", "위"}, {"↓", "아래"}, {"Tab", "칸 이동"}, {"Space", "고르기"}, {"a", "전체"}, {"m", "메모"},
		{"p", "프롬프트"}, {"r", "결과 붙이기"}, {"/", "검색"}, {"Esc", "처음 화면"}, {"q", "종료"}} {
		n := runewidth.StringWidth(k[0] + k[1] + "   ")
		if x+n > w {
			out, l, x = append(out, l), nil, 1
		}
		l = append(l, span{k[0], stWarn}, span{" " + k[1] + "  ", stBase})
		x += n
	}
	return append(out, l)
}

func (u *ui) paneTitle(p, x, w int, text string) {
	st := u.mark(stDim, colBar)
	if u.focus == p {
		st = u.mark(stBase, colCur).Bold(true)
	}
	u.fill(x, 1, w, ' ', st)
	u.put(x+1, 1, w-1, text, st)
}

func (u *ui) drawList(x, w int) {
	u.paneTitle(paneList, x, w, "run.txt")
	var vis []int
	at := 0
	for i := range u.items {
		if u.hit(i, u.query) {
			if i == u.cur {
				at = len(vis)
			}
			vis = append(vis, i)
		}
	}
	u.listTop = min(max(u.listTop, at-u.paneH+1), at)
	u.listTop = max(0, min(u.listTop, len(vis)-u.paneH))
	for y := 0; y < u.paneH && u.listTop+y < len(vis); y++ {
		i := vis[u.listTop+y]
		it := u.items[i]
		box := "[ ] "
		if u.selected(i) {
			box = "[x] "
		}
		name := span{shortName(it.Name), stBase}
		if it.Entry.Err != "" || it.Analysis.Err != "" {
			name.st = stFail
		}
		var tail []span
		if u.memo(i) != "" {
			tail = append(tail, span{" ✎", stBase})
		}
		if hasUnknown(it) {
			tail = append(tail, span{" ?", stWarn})
		}
		if s := u.status(it.No); s == "FAIL" {
			tail = append(tail, span{" FAIL", stFail})
		} else if s == "?" {
			tail = append(tail, span{" 미확인", stWarn})
		} else if s != "" {
			tail = append(tail, span{" " + s, stOK})
		}
		head := box + strconv.Itoa(it.No) + " "
		room := w - 1 - len(head)
		for _, t := range tail {
			room -= runewidth.StringWidth(t.text)
		}
		name.text = cut(clean(name.text), room)
		px := x + 1
		if i == u.cur {
			u.fill(x, 2+y, w, ' ', u.mark(stBase, colCur))
		}
		for _, sp := range append([]span{{head, stBase}, name}, tail...) {
			if i == u.cur {
				sp.st = u.mark(sp.st, colCur)
			}
			px = u.put(px, 2+y, x+w-px, sp.text, sp.st)
		}
	}
}

func (u *ui) drawCode(x, w int) {
	it := u.items[u.cur]
	u.paneTitle(paneCode, x, w, it.Name+" (읽기 전용)")
	if it.Entry.Err != "" {
		for y, l := range wrap(clean(it.Entry.Err), w-2) {
			if y < u.paneH {
				u.put(x+1, 2+y, w-1, l, stFail)
			}
		}
		return
	}
	marked := map[int]bool{}
	for _, r := range u.refs() {
		marked[r.Line] = true
	}
	src := strings.Split(strings.TrimSuffix(it.Src, "\n"), "\n")
	if u.reveal && (u.on <= u.codeTop || u.on > u.codeTop+u.paneH) {
		u.codeTop = u.on - 1 - u.paneH/2
	}
	u.reveal = false
	u.codeTop = max(0, min(u.codeTop, len(src)-u.paneH))
	nw := max(3, len(strconv.Itoa(len(src))))
	for y := 0; y < u.paneH && u.codeTop+y < len(src); y++ {
		n := u.codeTop + y + 1
		num, st := stDim, stBase
		if n == u.on {
			num, st = u.mark(num, colOn), u.mark(st, colOn)
		} else if marked[n] {
			num, st = u.mark(num, colMk), u.mark(st, colMk)
		}
		u.fill(x, 2+y, w, ' ', st)
		px := u.put(x, 2+y, w, fmt.Sprintf("%*d ", nw, n), num)
		u.put(px, 2+y, x+w-px, src[n-1], st)
	}
}

func (u *ui) drawAnalysis(x, w int) {
	u.paneTitle(paneAn, x, w, "분석")
	a := u.items[u.cur].Analysis
	type row struct {
		span
		ref int // 항목 번호, 없으면 -1
	}
	var rows []row
	if a.Err != "" {
		for _, l := range wrap(clean(a.Err), w-2) {
			rows = append(rows, row{span{l, stFail}, -1})
		}
	}
	ref, first, last := 0, 0, 0
	for _, g := range []struct {
		name string
		refs []Ref
	}{{"설정 파일", a.Files}, {"명령어", a.Cmds}, {"기준값", a.Stds}, {"출력 문구", a.Msgs}} {
		rows = append(rows, row{span{g.name, stOK}, -1})
		if len(g.refs) == 0 {
			rows = append(rows, row{span{"없음", stDim}, -1})
		}
		for _, r := range g.refs {
			st := stBase
			if r.Unknown || strings.HasPrefix(r.Text, "?") {
				st = stWarn
			}
			if ref == u.anCur {
				first = len(rows)
			}
			for _, l := range wrap(clean(fmt.Sprintf("%d행 %s", r.Line, r.Text)), w-2) {
				rows = append(rows, row{span{l, st}, ref})
			}
			if ref == u.anCur {
				last = len(rows) - 1
			}
			ref++
		}
	}
	if u.anCur == 0 {
		first = 0 // 첫 항목에서는 제목까지 보인다
	}
	u.anTop = min(max(u.anTop, last-u.paneH+1), first)
	u.anTop = max(0, min(u.anTop, len(rows)-u.paneH))
	for y := 0; y < u.paneH && u.anTop+y < len(rows); y++ {
		r := rows[u.anTop+y]
		if u.focus == paneAn && r.ref == u.anCur {
			r.st = u.mark(r.st, colCur)
			u.fill(x, 2+y, w, ' ', r.st)
		}
		u.put(x+1, 2+y, w-1, r.text, r.st)
	}
}

// bottomLines 는 아래 칸의 줄과, 입력 중이면 커서 자리를 만든다 (아니면 cy = -1).
func (u *ui) bottomLines(w int) (out []span, cx, cy int) {
	cy = -1
	add := func(text string, st tcell.Style) {
		for _, l := range wrap(clean(text), w) {
			out = append(out, span{l, st})
		}
	}
	it := u.items[u.cur]
	switch u.view {
	case viewSum:
		add("요약", stOK)
		for i, l := range SummaryLines(it) {
			st := stBase
			if len(it.Checks) == 0 || it.Checks[i].Unknown || strings.HasPrefix(it.Checks[i].Target, "?") {
				st = stWarn
			}
			add(l, st)
		}
		if m := u.memo(u.cur); m != "" {
			add("메모: "+m, stBase)
		}
	case viewPrompt:
		p := u.prompt()
		ls := strings.Split(p, "\n")
		add(fmt.Sprintf("옮겨 적을 프롬프트  %d줄 · %d자", len(ls), utf8.RuneCountInString(p)), stOK)
		add("", stBase)
		for _, l := range ls {
			add(l, stBase)
		}
		if strings.Contains(p, "?") {
			add("", stBase)
			add("? 표시는 코드만으로 알 수 없는 기준입니다. m 키로 메모를 적어 주세요.", stWarn)
		}
	case viewResult:
		add("실행 결과", stOK)
		rows := append([]ResultRow{{Status: "결과", Item: "항목", Value: "현재 값", Where: "확인할 곳과 기준"}}, u.rows...)
		iw, vw := 0, 0
		for _, r := range rows {
			iw = max(iw, min(24, runewidth.StringWidth(clean(r.Item))))
			vw = max(vw, min(24, runewidth.StringWidth(clean(r.Value))))
		}
		for i, r := range rows {
			st := stBase
			if i == 0 {
				st = stDim
			} else if r.Status == "FAIL" {
				st = stFail
			} else if r.Status == "?" {
				st = stWarn
			}
			add(pad(r.Status, 4)+"  "+pad(clean(r.Item), iw)+"  "+pad(clean(r.Value), vw)+"  "+r.Where, st)
		}
	default:
		head, hint := "이름과 코드에서 검색", "Enter 검색 · Esc 취소"
		switch u.view {
		case viewMemo:
			head, hint = shortName(it.Name)+" 수정 요청 메모", "Enter 저장 · Esc 취소"
		case viewPath:
			head, hint = "결과 파일 경로 (서버 한 대의 출력)", "Enter 불러오기 · Esc 취소"
		}
		add(head, stOK)
		before := wrap("> "+clean(string(u.in[:u.pos])), w)
		cy = len(out) + len(before) - 1
		cx = runewidth.StringWidth(before[len(before)-1])
		add("> "+string(u.in), stBase.Bold(true))
		if u.inErr != "" {
			add(u.inErr, stFail)
		}
		add(hint, stDim)
	}
	return out, cx, cy
}
