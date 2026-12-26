package main

// 화면 그리기와 공통 입력 위젯(목록, 스크롤, 한 줄 입력, 여러 줄 입력, 확인).

import (
	"context"
	"io"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode"

	"gosh/internal/width"
)

const (
	bold   = "1"
	dim    = "2"
	invert = "7"
	red    = "31"
	green  = "32"
	yellow = "33"
	cyan   = "36"

	keyStyle = "30;47" // 키 이름: 흰 바탕 검은 글자
	goStyle  = "30;42" // 진행 키(F12·Enter): 초록 바탕
)

// line 은 화면의 논리 줄 하나다. text 는 서버에서 온 글이어도 된다(그릴 때 거른다).
type line struct{ text, style string }

func plain(s ...string) []line {
	out := make([]line, len(s))
	for i := range s {
		out[i].text = s[i]
	}
	return out
}

// clean 은 화면에 낼 글에서 제어 문자와 방향 제어 문자를 뺀다. 탭은 빈칸으로 편다.
// 화면에 나가는 모든 글은 이 함수를 거친다.
func clean(s string) string {
	s = strings.ReplaceAll(s, "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r < ' ' || (r >= 0x7f && r < 0xa0) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return -1
		}
		return r
	}, s)
}

// wrap 은 표시 폭 w 로 접는다. 글자를 버리지 않는다.
func wrap(s string, w int) []string {
	if w < 2 {
		w = 2
	}
	var out []string
	start, n := 0, 0
	for i, r := range s {
		rw := width.Rune(r)
		if n+rw > w {
			out = append(out, s[start:i])
			start, n = i, 0
		}
		n += rw
	}
	return append(out, s[start:])
}

// quit 은 어느 화면에서든 프로그램을 끝내는 panic 값이다. run 이 받는다.
type quit struct{ code int }

type ui struct {
	in   <-chan []byte
	sig  <-chan os.Signal
	out  io.Writer
	size func() (rows, cols int)

	buf     []byte
	pending *quit // 작업 중에 받은 종료 신호. 작업이 끝난 뒤 끝낸다
	view    func()
	report  []string // 끝낼 때 일반 화면에 남길 글(결과, 되돌리는 명령)
}

// 기능 키. 같은 동작은 어느 화면에서나 같은 키다. F7 은 ESC, F12 는 진행(다음·미리보기·적용·확인)이다.
// F1·F2·F10·F11 은 쓰지 않는다(터미널이 가져가거나 사용자가 뺐다).
// F9 도 쓰지 않는다: gosh 안에서는 gosh 가 한영 전환으로 가져가서 여기까지 오지 않는다.
const (
	keyAll  = 3 // 전체 선택
	keyNone = 4 // 전체 해제
	keyMenu = 8
	keyBack = 7
	keyNext = 12
)

func (k key) f(n rune) bool { return k.kind == kF && k.r == n }

// ok 는 Enter 나 F12 다.
func (k key) ok() bool { return k.kind == kEnter || k.f(keyNext) }

// next 는 다음 사건을 돌려준다. done 이 닫히면 kDone 이다. F7 은 ESC 로 바꿔 준다.
func (u *ui) next(done <-chan struct{}) key {
	k := u.read(done)
	if k.f(keyBack) {
		k.kind = kEsc
	}
	return k
}

func (u *ui) read(done <-chan struct{}) key {
	for {
		var timeout <-chan time.Time
		if len(u.buf) > 0 {
			if k, n := decode(u.buf, false); n > 0 {
				u.buf = u.buf[n:]
				if k.kind == kNone {
					continue
				}
				k.more = len(u.buf) > 0 || len(u.in) > 0
				return k
			}
			wait := 50 * time.Millisecond
			if strings.HasPrefix(string(u.buf), pasteStart) {
				wait = 2 * time.Second
			}
			timeout = time.After(wait)
		}
		select {
		case b, ok := <-u.in:
			if !ok {
				u.in = nil
				return key{kind: kSignal, r: rune(syscall.SIGHUP)}
			}
			u.buf = append(u.buf, b...)
		case s := <-u.sig:
			if s == syscall.SIGWINCH {
				return key{kind: kResize}
			}
			n, _ := s.(syscall.Signal)
			return key{kind: kSignal, r: rune(n)}
		case <-done:
			return key{kind: kDone}
		case <-timeout:
			k, n := decode(u.buf, true)
			u.buf = u.buf[n:]
			if k.kind != kNone {
				return k
			}
		}
	}
}

// key 는 다음 키를 돌려준다. Ctrl+C 와 종료 신호는 여기서 끝낸다.
func (u *ui) key() key {
	if u.pending != nil {
		panic(*u.pending)
	}
	for {
		switch k := u.next(nil); k.kind {
		case kCtrlC:
			panic(quit{130})
		case kSignal:
			panic(quit{128 + int(k.r)})
		case kResize:
			u.view()
		default:
			return k
		}
	}
}

// flush 는 미리 눌러 둔 입력을 버린다.
func (u *ui) flush() {
	u.buf = nil
	for {
		select {
		case _, ok := <-u.in:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

// keyTip 은 화면 맨 위 키 안내의 한 칸이다. forward 는 진행 키(F12·Enter)라 다른 색으로 칠한다.
type keyTip struct {
	key, desc string
	forward   bool
}

func tip(key, desc string) keyTip   { return keyTip{key, desc, false} }
func goTip(key, desc string) keyTip { return keyTip{key, desc, true} }

// keyRows 는 키 안내를 폭 w 안에서 칸 단위로 접는다. 색이 든 완성된 줄이라 clean 을 다시 거치면 안 된다.
func keyRows(tips []keyTip, w int) []line {
	var out []line
	row, n := "", 0
	for _, t := range tips {
		k := cut(" "+clean(t.key)+" ", w)
		d := cut(" "+clean(t.desc), w-width.String(k))
		size := width.String(k) + width.String(d)
		if n > 0 && n+2+size > w {
			out, row, n = append(out, line{text: row}), "", 0
		}
		if n > 0 {
			row, n = row+"  ", n+2
		}
		style := keyStyle
		if t.forward {
			style = goStyle
		}
		row, n = row+"\x1b["+style+"m"+k+"\x1b[0m"+d, n+size
	}
	if n > 0 {
		out = append(out, line{text: row})
	}
	return out
}

// screen 은 화면 하나다. keys(맨 위), head, foot 은 고정이고 body 만 스크롤한다.
type screen struct {
	keys             []keyTip
	head, body, foot []line
	sel              int // 보여야 하는 body 줄. -1 이면 없음
	// bodyHint, footHint 는 그 번호의 줄 뒤에 붙는 회색 안내다. 그리기만 하며 입력값이 아니다.
	bodyHint, footHint map[int]string
	painted            bool // body 가 이미 색칠한 줄(paint)이다. 접지 않고 clean 도 다시 거치지 않는다
}

// seg 는 색이 다른 조각을 한 줄에 이어 그릴 때의 한 조각이다. w 가 0 이 아니면 그 폭으로 자르고 빈칸을 채운다.
type seg struct {
	text, style string
	w           int
}

// paint 는 조각을 이어 폭 w 를 넘지 않는 완성된 줄을 만든다. 돌려주는 n 은 표시 폭이다.
func paint(w int, segs ...seg) (s string, n int) {
	for _, g := range segs {
		t, max := clean(g.text), w-n
		if g.w > 0 && g.w < max {
			max = g.w
		}
		t = cut(t, max)
		pad := 0
		if g.w > 0 {
			pad = max - width.String(t)
		}
		n += width.String(t) + pad
		if t += strings.Repeat(" ", pad); g.style != "" && t != "" {
			t = "\x1b[" + g.style + "m" + t + "\x1b[0m"
		}
		s += t
	}
	return s, n
}

// hint 는 빈 입력 칸의 회색 안내다. what 은 칸 안(커서 뒤), more 는 그 아래 줄(예시·다음 키)이다.
type hint struct {
	what string
	more []string
}

// cut 은 s 를 표시 폭 w 로 자른다. 한글이 반으로 잘리지 않고, 잘렸으면 … 로 끝난다.
func cut(s string, w int) string {
	if width.String(s) <= w {
		return s
	}
	n := 0
	for i, r := range s {
		if n += width.Rune(r); n > w-1 {
			if w < 1 {
				return ""
			}
			return s[:i] + "…"
		}
	}
	return s
}

// draw 는 s 를 그리고 body 의 보이는 높이를 돌려준다. top 은 접은 줄 기준 스크롤 위치다.
func (u *ui) draw(s screen, top *int) (page int) {
	rows, cols := u.size()
	w := cols - 1 // 마지막 칸을 쓰지 않아 자동 줄바꿈이 없다
	fold := func(ls []line) (out []line, first []int) {
		for _, l := range ls {
			first = append(first, len(out))
			for _, p := range wrap(clean(l.text), w) {
				out = append(out, line{p, l.style})
			}
		}
		return out, append(first, len(out))
	}
	head, _ := fold(s.head)
	foot, ffirst := fold(s.foot)
	var body []line
	var first []int
	if s.painted {
		body = s.body
		for i := 0; i <= len(body); i++ {
			first = append(first, i)
		}
	} else {
		body, first = fold(s.body)
	}
	// 회색 안내는 접은 줄 중 마지막 줄 뒤에 붙인다
	place := func(hints map[int]string, first []int) map[int]string {
		at := map[int]string{}
		for i, h := range hints {
			at[first[i+1]-1] = h
		}
		return at
	}
	footAt, bodyAt := place(s.footHint, ffirst), place(s.bodyHint, first)
	if len(foot) > rows-1 {
		foot = foot[:rows-1]
	}
	// 창이 낮으면 본문 몇 줄을 먼저 남기고 head, 키 안내 순으로 뒤를 자른다
	keep := len(body)
	if keep > 3 {
		keep = 3
	} else if keep < 1 {
		keep = 1
	}
	room := rows - len(foot) - keep
	if room < 0 {
		room = 0
	}
	keys := keyRows(s.keys, w)
	if len(keys) > room {
		keys = keys[:room]
	}
	if len(head) > room-len(keys) {
		head = head[:room-len(keys)]
	}
	head = append(keys, head...)
	page = rows - len(head) - len(foot)
	if s.sel >= 0 && s.sel < len(s.body) {
		if end := first[s.sel+1]; end > *top+page {
			*top = end - page
		}
		if first[s.sel] < *top {
			*top = first[s.sel]
		}
	}
	if *top > len(body)-page {
		*top = len(body) - page
	}
	if *top < 0 {
		*top = 0
	}
	out := head
	grey := map[int]string{} // out 의 줄 번호 → 회색 안내
	for i := 0; i < page; i++ {
		if h, ok := bodyAt[*top+i]; ok {
			grey[len(out)] = h
		}
		if *top+i < len(body) {
			out = append(out, body[*top+i])
		} else {
			out = append(out, line{})
		}
	}
	for i := range foot {
		if h, ok := footAt[i]; ok {
			grey[len(out)+i] = h
		}
	}
	out = append(out, foot...)
	var b strings.Builder
	b.WriteString("\x1b[?25l\x1b[H")
	for i, l := range out {
		if i > 0 {
			b.WriteString("\r\n")
		}
		if l.style != "" {
			b.WriteString("\x1b[" + l.style + "m")
		}
		b.WriteString(l.text + "\x1b[0m")
		if h := cut(clean(grey[i]), w-width.String(l.text)); h != "" {
			b.WriteString("\x1b[90m" + h + "\x1b[0m")
		}
		b.WriteString("\x1b[K")
	}
	b.WriteString("\x1b[J")
	io.WriteString(u.out, b.String())
	return page
}

// scrollKey 는 스크롤 키를 처리한다.
func scrollKey(k keyKind, top *int, page int) bool {
	switch k {
	case kUp:
		*top--
	case kDown:
		*top++
	case kPgUp:
		*top -= page
	case kPgDn:
		*top += page
	case kHome:
		*top = 0
	case kEnd:
		*top = 1 << 30
	default:
		return false
	}
	return true
}

// isPaste 는 명령 키를 받는 화면에서 무시해야 할 붙여넣기인지 본다. 그렇다면 남은 입력도 버린다.
func (u *ui) isPaste(k key) bool {
	if k.kind == kPaste || (k.more && (k.kind == kRune || k.kind == kEnter)) {
		u.flush()
		return true
	}
	return false
}

const pasteIgnored = "붙여넣기는 이 화면에서 무시합니다"

// page 는 스크롤 화면이다. 스크롤이 아닌 키를 돌려준다.
func (u *ui) page(keys []keyTip, head, body []line, foot ...line) key {
	top, size, msg := 0, 0, ""
	u.view = func() {
		size = u.draw(screen{keys: keys, head: head, body: body, foot: append(append([]line(nil), foot...), line{msg, yellow}), sel: -1}, &top)
	}
	for {
		u.view()
		k := u.key()
		msg = ""
		switch {
		case u.isPaste(k):
			msg = pasteIgnored
		case !scrollKey(k.kind, &top, size):
			return k
		}
	}
}

// list 는 항목(한 개가 여러 줄일 수 있다) 중 하나를 고르는 화면이다. 이동이 아닌 키를 돌려준다.
type list struct {
	keys  []keyTip
	head  []line
	items func() [][]line
	foot  func() []line
	cur   int
	msg   string
	top   int
}

func (u *ui) choose(l *list) key {
	size := 0
	u.view = func() {
		items := l.items()
		if l.cur >= len(items) {
			l.cur = len(items) - 1
		}
		if l.cur < 0 {
			l.cur = 0
		}
		var body []line
		sel := -1
		for i, it := range items {
			for j, ln := range it {
				mark := "  "
				if i == l.cur && j == 0 {
					mark = "> "
					ln.style = invert
				}
				body = append(body, line{mark + ln.text, ln.style})
				if i == l.cur {
					sel = len(body) - 1
				}
			}
		}
		var foot []line
		if l.foot != nil {
			foot = l.foot()
		}
		size = u.draw(screen{keys: l.keys, head: l.head, body: body, foot: append(foot, line{l.msg, yellow}), sel: sel}, &l.top)
	}
	for {
		u.view()
		k := u.key()
		l.msg = ""
		if u.isPaste(k) {
			l.msg = pasteIgnored
			continue
		}
		switch k.kind {
		case kUp:
			l.cur--
		case kDown:
			l.cur++
		case kPgUp:
			l.cur -= size
		case kPgDn:
			l.cur += size
		case kHome:
			l.cur = 0
		case kEnd:
			l.cur = 1 << 30
		default:
			return k
		}
	}
}

// editor 는 한 줄 입력의 편집 상태다.
type editor struct {
	s   []rune
	pos int
}

func (e *editor) insert(s string) {
	r := []rune(clean(s))
	if len(e.s)+len(r) > 4096 {
		return
	}
	e.s = append(e.s[:e.pos], append(r, e.s[e.pos:]...)...)
	e.pos += len(r)
}

func (e *editor) edit(k key) {
	switch k.kind {
	case kRune:
		e.insert(string(k.r))
	case kBack:
		if e.pos > 0 {
			e.s = append(e.s[:e.pos-1], e.s[e.pos:]...)
			e.pos--
		}
	case kDel:
		if e.pos < len(e.s) {
			e.s = append(e.s[:e.pos], e.s[e.pos+1:]...)
		}
	case kCtrlU:
		e.s, e.pos = nil, 0
	case kLeft:
		if e.pos > 0 {
			e.pos--
		}
	case kRight:
		if e.pos < len(e.s) {
			e.pos++
		}
	case kHome:
		e.pos = 0
	case kEnd:
		e.pos = len(e.s)
	}
}

// show 는 커서를 _ 로 보인다.
func (e *editor) show() string {
	return "> " + string(e.s[:e.pos]) + "_" + string(e.s[e.pos:])
}

// input 은 한 줄을 입력받는다. ESC 면 ok 가 false 다. msg 는 입력줄 아래의 안내, h 는 빈 칸의 회색 안내다.
func (u *ui) input(head []line, initial, msg string, h hint) (string, bool) {
	e := &editor{}
	e.insert(initial)
	top := 0
	u.view = func() {
		foot := []line{{e.show(), bold}}
		grey := map[int]string{}
		if len(e.s) == 0 {
			grey[0] = " " + h.what
		}
		for _, m := range h.more { // 글자를 치면 안내는 지우고 자리는 남겨 화면이 흔들리지 않게 한다
			if len(e.s) == 0 {
				grey[len(foot)] = m
				foot = append(foot, line{"  ", ""})
			} else {
				foot = append(foot, line{})
			}
		}
		foot = append(foot, line{msg, yellow})
		keys := []keyTip{goTip("Enter · F12", "확인"), tip("ESC · F7", "취소"), tip("Ctrl+U", "지우기")}
		u.draw(screen{keys: keys, head: head, foot: foot, sel: -1, footHint: grey}, &top)
	}
	for {
		u.view()
		k := u.key()
		if k.f(keyNext) {
			k.kind = kEnter
		}
		switch k.kind {
		case kEnter:
			if k.more { // 여러 줄 붙여넣기: 첫 줄만 쓰고 나머지는 버린다
				u.flush()
			}
			return strings.TrimSpace(string(e.s)), true
		case kEsc:
			return "", false
		case kPaste:
			for _, l := range strings.Split(k.text, "\n") {
				if l = strings.TrimSpace(l); l != "" {
					e.insert(l)
					break
				}
			}
		default:
			e.edit(k)
		}
	}
}

// block 은 여러 줄을 입력받는다. 빈 줄에서 Enter 로 끝낸다.
func (u *ui) block(head []line, msg string, h hint) (string, bool) {
	var lines []string
	cur, total, top := "", 0, 0
	u.view = func() {
		body := []line{}
		for _, l := range lines {
			body = append(body, line{"  " + l, dim})
		}
		body = append(body, line{"> " + cur + "_", bold})
		sel, grey := len(body)-1, map[int]string{}
		if len(lines) == 0 && cur == "" {
			grey[sel] = " " + h.what
			for _, m := range h.more {
				grey[len(body)] = m
				body = append(body, line{"  ", ""})
			}
		}
		keys := []keyTip{goTip("빈 줄 Enter · F12", "끝내기"), tip("ESC · F7", "취소"), tip("Ctrl+U", "지우기")}
		u.draw(screen{keys: keys, head: head, body: body, bodyHint: grey, foot: []line{
			{msg, yellow},
			{"받은 줄 " + itoa(len(lines)), ""},
		}, sel: sel}, &top)
	}
	add := func(s string) {
		if total += len(s) + 1; total <= maxPaste {
			lines = append(lines, s)
		}
	}
	for {
		if len(u.buf) == 0 && len(u.in) == 0 {
			u.view()
		}
		switch k := u.key(); k.kind {
		case kF:
			if k.r == keyNext {
				if cur != "" {
					add(cur)
				}
				return strings.Join(lines, "\n"), true
			}
		case kRune:
			cur += clean(string(k.r))
		case kTab:
			cur += " "
		case kBack:
			if r := []rune(cur); len(r) > 0 {
				cur = string(r[:len(r)-1])
			}
		case kCtrlU:
			cur, lines, total = "", nil, 0
		case kEsc:
			return "", false
		case kPaste:
			parts := strings.Split(k.text, "\n")
			for i, p := range parts {
				cur += clean(p)
				if i < len(parts)-1 {
					add(cur)
					cur = ""
				}
			}
		case kEnter:
			if !k.more && cur == "" {
				return strings.Join(lines, "\n"), true
			}
			add(cur)
			cur = ""
		}
	}
}

const confirmWord = "yes"

// confirm 은 body 를 보이며 yes 를 직접 치게 한다. 기본은 아니오다. 붙여넣기는 받지 않는다.
func (u *ui) confirm(head, body []line, ask string) bool {
	u.flush()
	e := &editor{}
	top, size, msg := 0, 0, ""
	u.view = func() {
		grey := map[int]string{}
		if len(e.s) == 0 {
			grey[1] = " " + confirmWord + " 를 직접 입력 (붙여넣기 안 됨)"
		}
		keys := []keyTip{goTip("Enter · F12", "확인"), tip("↑↓ PgUp PgDn", "스크롤"), tip("ESC · F7", "뒤로")}
		size = u.draw(screen{keys: keys, head: head, body: body, footHint: grey, foot: []line{
			{ask + " 하려면 " + confirmWord + " 를 치고 Enter/F12 (그냥 Enter 는 아니오)", bold},
			{e.show(), bold},
			{msg, yellow},
		}, sel: -1}, &top)
	}
	for {
		u.view()
		k := u.key()
		msg = ""
		switch {
		case k.kind == kPaste || (k.more && (k.kind == kRune || k.kind == kEnter)):
			u.flush()
			e, msg = &editor{}, "확인 입력은 붙여넣을 수 없습니다"
		case k.kind == kEsc:
			return false
		case k.ok():
			return strings.TrimSpace(string(e.s)) == confirmWord
		case k.kind == kRune || k.kind == kBack || k.kind == kCtrlU:
			e.edit(k)
		default:
			scrollKey(k.kind, &top, size)
		}
	}
}

// run 은 f 를 돌리며 Ctrl+C·ESC 로 취소하게 한다. 취소해도 f 가 돌아올 때까지 기다린다.
func (u *ui) run(head []line, f func(context.Context)) (canceled bool) {
	if u.pending != nil {
		panic(*u.pending)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	var crashed interface{}
	go func() {
		defer close(done)
		defer func() { crashed = recover() }()
		f(ctx)
	}()
	top := 0
	u.view = func() {
		msg := line{"작업 중입니다…", bold}
		if canceled {
			msg = line{"취소하는 중입니다. 끝날 때까지 기다리세요…", yellow}
		}
		u.draw(screen{keys: []keyTip{tip("ESC · F7 · Ctrl+C", "취소")}, head: head, body: []line{msg}, sel: -1}, &top)
	}
	for {
		u.view()
		switch k := u.next(done); k.kind {
		case kDone:
			if crashed != nil {
				panic(crashed)
			}
			u.flush()
			return canceled
		case kCtrlC, kEsc:
			canceled = true
			cancel()
		case kSignal:
			u.pending = &quit{128 + int(k.r)}
			canceled = true
			cancel()
		}
	}
}
