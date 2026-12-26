package main

// 파티션 화면. 표(마운트·크기)와 설정(디스크·스왑·블랙리스트)을 그 자리에서 고친다.

import (
	"fmt"
	"path"
	"strings"
	"time"

	"gosh/internal/kspart"
	"gosh/internal/width"
)

// row 는 표의 한 줄이다. 크기 칸은 넷 중 하나다: 값(part.SizeMiB), 나머지 전부(part.Rest),
// 크기 필요(need), 고치는 중이거나 읽지 못한 글(typed). 건드리지 않은 줄의 part 는 원본 그대로다.
type row struct {
	part  kspart.Part
	need  bool
	typed bool
	text  string // typed 일 때만
}

func newRows(parts []kspart.Part) []row {
	out := make([]row, len(parts))
	for i, p := range parts {
		out[i].part = p
	}
	return out
}

// sizeCell 은 크기 칸의 글과 색이다.
func (r row) sizeCell() (string, string) {
	switch {
	case r.typed:
		return r.text, red // 칸을 떠났는데 남아 있으면 읽지 못한 글이다
	case r.need:
		return "크기 필요", red
	case r.part.Rest:
		return "나머지 전부", yellow
	}
	return sizeText(r.part.SizeMiB), ""
}

// 설정 칸
const (
	optDisk = iota
	optSwap
	optBlack
	optCount
)

var optNames = [optCount]string{"디스크", "스왑", "블랙리스트"}

// cell 은 커서가 있는 칸이다. set 이면 설정의 row 번째, 아니면 표의 row 줄 col 칸(0 마운트, 1 크기)이다.
type cell struct {
	set      bool
	row, col int
}

// unit 은 태그 그룹 하나의 편집 상태다. 다른 그룹이나 미리보기에 다녀와도 남는다.
type unit struct {
	group  kspart.Group
	ks     *kspart.Kickstart // 첫 원본
	rows   []row
	opts   [optCount]string // 설정 칸의 글. 비면 원본 그대로
	copies []string         // "원본 → 사본" 안내
	at     cell
	last   [2]int // 표와 설정에서 마지막에 있던 줄
	top    int
	fresh  bool             // 칸에 막 들어왔다. 처음 치는 글자가 칸을 덮어쓴다
	ready  kspart.GroupEdit // check 를 지난 값. 미리보기는 이것만 쓴다
}

// text 는 지금 칸의 고칠 글이다. 나머지 전부와 크기 필요는 빈 글이다.
func (un *unit) text() string {
	if un.at.set {
		return un.opts[un.at.row]
	}
	r := un.rows[un.at.row]
	switch {
	case un.at.col == 0:
		return r.part.Mount
	case r.typed:
		return r.text
	case r.need || r.part.Rest:
		return ""
	}
	return sizeText(r.part.SizeMiB)
}

func (un *unit) setText(s string) {
	un.fresh = false
	switch {
	case un.at.set:
		un.opts[un.at.row] = s
	case un.at.col == 0:
		un.rows[un.at.row].part.Mount = s
	default:
		un.rows[un.at.row].typed, un.rows[un.at.row].text = true, s
	}
}

func (un *unit) hasCell() bool { return un.at.set || un.at.row < len(un.rows) }

const maxCell = 1024

// insert 는 친 글자를 지금 칸에 넣고 안내를 돌려준다.
func (un *unit) insert(s string) string {
	if !un.hasCell() {
		return "행이 없습니다. F3 으로 추가하세요"
	}
	s, msg := clean(s), ""
	mount := !un.at.set && un.at.col == 0
	if mount {
		in := s
		s = strings.Map(func(r rune) rune {
			if kspart.ValidMount("/" + string(r)) {
				return r
			}
			return -1
		}, s)
		if s != in {
			msg = "마운트에는 영문·숫자·._+-/ 만 쓸 수 있습니다"
		}
	}
	if s == "" {
		return msg
	}
	old := ""
	if !un.fresh {
		old = un.text()
	}
	if mount && old == "/" { // 새 행의 / 뒤에 /data 를 통째로 쳐도 된다
		s = strings.TrimPrefix(s, "/")
	}
	if len(old)+len(s) > maxCell {
		return "글이 너무 깁니다"
	}
	un.setText(old + s)
	return msg
}

// paste 는 한 번에 몰려 온 글(붙여넣기, 또는 느린 접속에서 밀린 타자)을 처리한다. 칸은 옮기지 않는다.
// bracket 은 터미널이 붙여넣기라고 알려 준 글이다.
func (un *unit) paste(s string, bracket bool) string {
	s = strings.TrimSpace(s)
	many := strings.ContainsAny(s, "\n\t")
	switch {
	case s == "":
		return ""
	case !un.at.set && (bracket || many):
		return "붙여넣기는 표에서 무시합니다"
	case un.at.set && un.at.row == optSwap && (many || strings.HasPrefix(strings.ToLower(s), "swap:")):
		sw, err := kspart.ParseSwap(s)
		if err != nil {
			return "붙여넣은 글에서 free -gh 의 Swap: 줄을 읽지 못했습니다. 스왑은 그대로입니다"
		}
		un.setText(swapInput(sw))
		un.fresh = true
		return "스왑을 " + swapText(sw) + " 로 읽었습니다"
	case many:
		return "여러 줄은 이 칸에 넣을 수 없습니다. 바꾸지 않았습니다"
	}
	return un.insert(s)
}

// settle 은 고치던 칸을 확정한다. 읽은 값은 단위를 붙여 보이고, 읽지 못한 글은 그대로 둔다.
func (un *unit) settle() {
	for i := range un.rows {
		r := &un.rows[i]
		if !r.typed {
			continue
		}
		r.text = strings.TrimSpace(r.text)
		r.need = false
		if r.text == "" { // 이 줄이 나머지를 받고, 받던 줄은 크기를 정해야 한다
			for j := range un.rows {
				if j != i && un.rows[j].part.Rest {
					un.rows[j].part.Rest, un.rows[j].need = false, true
				}
			}
			r.typed, r.part.Rest = false, true
			continue
		}
		r.part.Rest = false
		if n, err := parseSize(r.text); err == nil {
			r.part.SizeMiB, r.typed, r.text = n, false, ""
		}
	}
	for i := range un.opts {
		un.opts[i] = strings.TrimSpace(un.opts[i])
	}
	if sw, err := kspart.ParseSwap(un.opts[optSwap]); err == nil {
		un.opts[optSwap] = swapInput(sw)
	}
	if mods, err := kspart.ParseBlacklist(un.opts[optBlack]); err == nil {
		un.opts[optBlack] = strings.Join(mods, ",")
	}
}

// settled 는 지금 칸까지 확정했을 때의 모습이다. un 은 바꾸지 않는다.
func (un *unit) settled() *unit {
	c := *un
	c.rows = append([]row(nil), un.rows...)
	c.settle()
	return &c
}

// check 는 다음으로 넘어가도 되는지 보는 유일한 관문이다. settle 한 뒤에 부른다.
// why 가 "" 이면 되고, 아니면 막는 이유와 고칠 칸이다.
func (un *unit) check() (ge kspart.GroupEdit, at cell, why string) {
	seen := map[string]bool{}
	need, first, rest, lastRest := 0, 0, 0, 0
	for i, r := range un.rows {
		m := r.part.Mount
		switch {
		case m == "":
			return ge, cell{row: i}, fmt.Sprintf("%d번째 줄의 마운트가 비었습니다. 예: /data", i+1)
		case !kspart.ValidMount(m) || path.Clean(m) != m:
			return ge, cell{row: i}, "쓸 수 없는 마운트입니다: " + m + " (/ 로 시작, 예: /data)"
		case seen[m]:
			return ge, cell{row: i}, "같은 마운트가 두 번 있습니다: " + m
		}
		seen[m] = true
	}
	for i, r := range un.rows {
		switch {
		case r.typed:
			return ge, cell{row: i, col: 1}, r.part.Mount + " 의 크기를 읽을 수 없습니다: " + r.text + " (예: 20G, 500M)"
		case r.need:
			if need++; need == 1 {
				first = i
			}
		case r.part.Rest:
			rest++
			lastRest = i
		}
	}
	if !seen["/"] {
		return ge, un.at, "/ 행이 필요합니다 (F3 으로 추가)"
	}
	if need > 0 {
		return ge, cell{row: first, col: 1}, fmt.Sprintf("크기가 필요한 줄이 %d개 있습니다: %s", need, un.rows[first].part.Mount)
	}
	if rest == 0 {
		return ge, cell{row: un.last[0], col: 1}, "나머지 전부를 받을 줄이 없습니다. 한 줄의 크기를 비우세요"
	}
	if rest > 1 {
		return ge, cell{row: lastRest, col: 1}, fmt.Sprintf("나머지 전부는 한 줄만 됩니다(지금 %d줄). 다른 줄에는 크기를 넣으세요", rest)
	}
	lay := kspart.Layout{Disk: un.opts[optDisk]}
	if lay.Disk != "" && !diskNameRe.MatchString(lay.Disk) {
		return ge, cell{set: true, row: optDisk}, "쓸 수 없는 디스크 이름입니다: " + lay.Disk + " (예: sda, nvme0n1)"
	}
	var err error
	if lay.Swap, err = kspart.ParseSwap(un.opts[optSwap]); err != nil {
		return ge, cell{set: true, row: optSwap}, "스왑을 읽을 수 없습니다: " + un.opts[optSwap] + " (예: 16, 0 은 제거)"
	}
	mods, err := kspart.ParseBlacklist(un.opts[optBlack])
	if err != nil {
		return ge, cell{set: true, row: optBlack}, err.Error()
	}
	for _, r := range un.rows {
		p := r.part
		p.Disk = "" // 디스크는 Layout.Disk 하나로 정한다
		lay.Parts = append(lay.Parts, p)
	}
	if err := un.ks.Check(lay); err != nil { // 미리보기가 거부할 나머지(너무 작은 크기, /etc 등)
		return ge, un.at, err.Error()
	}
	return kspart.GroupEdit{Layout: lay, Modules: mods}, un.at, ""
}

// move 는 칸을 떠나 at 으로 간다. 범위를 벗어나면 끝에 멈춘다.
func (un *unit) move(at cell) {
	un.settle()
	max := len(un.rows) - 1
	if at.set {
		max, at.col = optCount-1, 0
	}
	if at.row > max {
		at.row = max
	}
	if at.row < 0 {
		at.row = 0
	}
	un.at, un.fresh = at, true
	if at.set {
		un.last[1] = at.row
	} else {
		un.last[0] = at.row
	}
}

func (un *unit) tab() {
	if un.at.set {
		un.move(cell{row: un.last[0], col: 1})
	} else {
		un.move(cell{set: true, row: un.last[1]})
	}
}

func (un *unit) addRow() string {
	un.settle()
	un.rows = append(un.rows, row{part: kspart.Part{Mount: "/"}, need: true})
	un.move(cell{row: len(un.rows) - 1})
	un.fresh = false // / 뒤에 이어서 친다
	return "마운트를 이어서 치고 → 로 크기 칸에 갑니다"
}

func (un *unit) deleteRow() string {
	i := un.at.row
	switch {
	case un.at.set:
		return "행 삭제는 표에서 합니다 (Tab 으로 표로)"
	case i >= len(un.rows):
		return "지울 행이 없습니다"
	}
	m := un.rows[i].part.Mount
	un.rows = append(un.rows[:i:i], un.rows[i+1:]...)
	un.move(cell{row: i - 1, col: un.at.col})
	return m + " 행을 지웠습니다"
}

// rootOnly 는 F5 다. 크기를 모르는 /boot 는 원본 크기로, 원본에도 없으면 크기 필요로 둔다.
func (un *unit) rootOnly() string {
	un.settle()
	var cur []kspart.Part
	for _, r := range un.rows {
		if r.part.Mount == "/" || !(r.typed || r.need || r.part.Rest) {
			cur = append(cur, r.part)
		}
	}
	un.rows = newRows(rootOnly(cur, un.ks.Parts))
	for i := range un.rows {
		m := un.rows[i].part.Mount
		if _, ok := findMount(cur, m); !ok && m != "/" {
			o, _ := findMount(un.ks.Parts, m)
			un.rows[i].need = o.Rest
		}
	}
	un.move(cell{})
	return "루트 통짜: /boot, /boot/efi 를 남기고 / 가 나머지 전부를 받습니다"
}

// handle 은 화면을 떠나지 않는 키를 처리하고 안내를 돌려준다. page 는 표의 보이는 높이다.
func (un *unit) handle(k key, page int) string {
	at := un.at
	switch k.kind {
	case kRune:
		return un.insert(string(k.r))
	case kBack:
		if un.hasCell() {
			if r := []rune(un.text()); len(r) > 0 {
				un.setText(string(r[:len(r)-1]))
			} else {
				un.setText("")
			}
		}
		return ""
	case kDel, kCtrlU:
		if un.hasCell() {
			un.setText("")
		}
		return ""
	case kTab:
		un.tab()
		return ""
	case kUp:
		at.row--
	case kDown, kEnter:
		at.row++
	case kPgUp:
		at.row -= page
	case kPgDn:
		at.row += page
	case kHome:
		at.row = 0
	case kEnd:
		at.row = 1 << 30
	case kLeft, kRight:
		if at.set {
			return ""
		}
		at.col = 0
		if k.kind == kRight {
			at.col = 1
		}
	case kF:
		switch k.r {
		case 3:
			return un.addRow()
		case 4:
			return un.deleteRow()
		case 5:
			return un.rootOnly()
		}
		return ""
	default:
		return ""
	}
	un.move(at)
	return ""
}

const burstQuiet = 100 * time.Millisecond

// burst 는 한 번에 몰려 온 글자를 조용해질 때까지 모은다. 글자·Enter·Tab 이 아닌 키가 오면
// 멈추고 그 키를 next 로 돌려준다.
func (u *ui) burst(k key) (text string, next *key) {
	var b strings.Builder
	for {
		switch k.kind {
		case kRune:
			if b.Len() < maxPaste {
				b.WriteRune(k.r)
			}
		case kEnter:
			b.WriteByte('\n')
		case kTab:
			b.WriteByte('\t')
		case kResize:
		case kDone:
			return b.String(), nil
		case kCtrlC:
			panic(quit{130})
		case kSignal:
			panic(quit{128 + int(k.r)})
		default:
			return b.String(), &k
		}
		done := make(chan struct{})
		t := time.AfterFunc(burstQuiet, func() { close(done) })
		k = u.next(done)
		t.Stop()
	}
}

// editUnit 은 그룹 하나를 고친다. +1 은 다음 그룹(또는 미리보기), -1 은 뒤로다.
func (u *ui) editUnit(un *unit, n, total int) int {
	un.move(un.at)
	msg, page := "", 1
	var next *key
	for {
		u.view = func() { // 붙여넣기 화면에 다녀오면 바뀌어 있다
			rows, cols := u.size()
			page = u.draw(un.screen(n, total, rows, cols-1, msg), &un.top)
		}
		u.view()
		var k key
		if next != nil {
			k, next = *next, nil
		} else {
			k = u.key()
		}
		msg = ""
		switch {
		case k.kind == kPaste:
			msg = un.paste(k.text, true)
		case k.more && (k.kind == kRune || k.kind == kEnter || k.kind == kTab):
			var text string
			text, next = u.burst(k)
			msg = un.paste(text, false)
		case k.kind == kEsc:
			un.settle()
			return -1
		case k.f(6):
			un.settle()
			msg = u.pasteDF(un)
			un.move(cell{col: 1})
		case k.f(keyNext):
			un.settle()
			ge, at, why := un.check()
			if why == "" {
				un.ready = ge
				return 1
			}
			un.move(at)
			msg = "아직 넘어갈 수 없습니다. 위의 빨간 안내를 먼저 해결하세요"
		default:
			msg = un.handle(k, page)
		}
	}
}

const (
	grey     = "90"
	cellMark = "1;7" // 고치는 칸

	sizeW  = 12
	noteW  = 14
	labelW = 11
	gapW   = 2
)

// tail 은 s 의 끝을 폭 w 안에 남긴다. 고치는 칸에서 커서가 늘 보이게 한다.
func tail(s string, w int) string {
	r := []rune(clean(s))
	for len(r) > 0 && width.Runes(r) > w {
		r = r[1:]
	}
	return string(r)
}

// active 는 커서가 있는 칸이다. 막 들어온 칸은 보이던 글을 그대로, 고치는 칸은 끝에 _ 를 보인다.
func (un *unit) active(shown string, w int) seg {
	if !un.fresh {
		shown = un.text() + "_"
	}
	return seg{tail(shown, w), cellMark, w}
}

// tableLines 는 폭 w 의 표다. sel 은 고른 줄 번호이며 표에 커서가 없으면 -1 이다.
func (un *unit) tableLines(w int) (out []string, sel int) {
	sel = -1
	mw := w - 2 - 1 - sizeW - 1 - noteW
	if mw < 8 {
		mw = 8
	} else if mw > 38 {
		mw = 38
	}
	add := func(segs ...seg) {
		s, n := paint(w, segs...)
		out = append(out, s+strings.Repeat(" ", w-n))
	}
	add(seg{"파티션", "1;" + cyan, 0})
	add(seg{"  ", "", 0}, seg{"마운트", grey, mw}, seg{" ", "", 0}, seg{"크기", grey, sizeW})
	now := un.settled() // 비우는 중인 칸이 나머지 전부를 가져가면 다른 줄이 어떻게 되는지 바로 보인다
	for i, r := range now.rows {
		size, style := r.sizeCell()
		m, s := seg{r.part.Mount, "", mw}, seg{size, style, sizeW}
		mark, note, noteStyle := seg{"  ", "", 0}, "", grey
		if _, ok := findMount(un.ks.Parts, r.part.Mount); !ok {
			note = "(새 행)"
		}
		if !un.at.set && i == un.at.row {
			sel = len(out)
			mark = seg{"> ", bold, 0}
			if un.at.col == 0 {
				m = un.active(r.part.Mount, mw)
			} else {
				s = un.active(size, sizeW)
				if v := un.sizeNow(); v != "" {
					note, noteStyle = v, green
				}
			}
		}
		add(mark, m, seg{" ", "", 0}, s, seg{" ", "", 0}, seg{note, noteStyle, noteW})
	}
	if len(un.rows) == 0 {
		add(seg{"  (행 없음 · F3 으로 추가)", grey, 0})
	}
	return out, sel
}

// sizeNow 는 단위 없이 치고 있는 크기의 해석값(= 500G)이다. 비웠으면 나머지 전부다.
func (un *unit) sizeNow() string {
	if un.at.set || un.at.col != 1 || !un.hasCell() || un.fresh {
		return ""
	}
	t := un.text()
	if strings.TrimSpace(t) == "" {
		return "= 나머지 전부"
	}
	if sizeNote(t) == "" {
		return ""
	}
	n, _ := parseSize(t) // sizeNote 가 읽었다
	return "= " + sizeText(n)
}

// optLines 는 폭 w 의 설정이다.
func (un *unit) optLines(w int) (out []string, sel int) {
	sel = -1
	add := func(segs ...seg) {
		s, _ := paint(w, segs...)
		out = append(out, s)
	}
	add(seg{"설정", "1;" + cyan, 0})
	add(seg{"  비우면 원본 그대로", grey, 0})
	for i, name := range optNames {
		mark, text, style := seg{"  ", "", 0}, un.opts[i], ""
		note := ""
		switch {
		case text == "" && i == optDisk && un.ks.Disk != "":
			text, style = "원본 ("+un.ks.Disk+")", grey
		case text == "" && i == optDisk:
			text, style = "원본에 없음", grey
		case text == "" && i == optSwap:
			text, style = "원본 유지", grey
		case text == "":
			text, style = "없음", grey
		case i == optSwap:
			if sw, err := kspart.ParseSwap(text); err != nil {
				style = red
			} else if sw.Mode == kspart.SwapRemove {
				note = " 제거"
			} else {
				note = fmt.Sprintf(" 줄 %d개", len(kspart.SplitSwap(sw.SizeMiB)))
			}
		case i == optDisk && !diskNameRe.MatchString(text):
			style = red
		case i == optBlack:
			if _, err := kspart.ParseBlacklist(text); err != nil {
				style = red
			}
		}
		v := seg{text, style, 0}
		if un.at.set && i == un.at.row {
			sel = len(out)
			mark = seg{"> ", bold, 0}
			v = un.active(text, w-2-labelW)
			v.w = 0
		}
		add(mark, seg{name, "", labelW}, v, seg{note, grey, 0})
	}
	return out, sel
}

// hint 는 지금 칸에 무엇을 넣는지다.
func (un *unit) hint() string {
	switch {
	case un.at.set && un.at.row == optDisk:
		return "디스크: 설치할 디스크 이름 (예: sda, nvme0n1). 비우면 원본 그대로"
	case un.at.set && un.at.row == optSwap:
		var total int64
		for _, s := range un.ks.SwapMiB {
			total += s
		}
		orig := "원본 합계 " + sizeText(total)
		if len(un.ks.SwapMiB) == 0 {
			orig = "원본에 없음"
		}
		if un.ks.SwapAuto {
			orig = "원본은 자동 크기"
		}
		s := "스왑: 숫자는 G, 0 은 제거, 비우면 원본 유지(" + orig + "). free -gh 붙여넣기 가능"
		if sw, err := kspart.ParseSwap(un.text()); !un.fresh && err == nil && sw.Mode != kspart.SwapKeep {
			s = "= " + swapText(sw) + " · " + s
		}
		return s
	case un.at.set:
		return "블랙리스트: 설치 때 끌 모듈을 쉼표로 (예: nouveau,ast). 없으면 비움"
	case !un.hasCell():
		return ""
	case un.at.col == 0:
		return "마운트: 폴더 경로 (예: /data)"
	}
	if s := sizeNote(un.text()); s != "" && !un.fresh {
		return s
	}
	return "크기: 100G · 500M (단위가 없으면 G). 비우면 나머지 전부(한 줄만)"
}

// screen 은 폭 w 의 화면이다.
func (un *unit) screen(n, total, rows, w int, msg string) screen {
	next := "미리보기"
	if n+1 < total {
		next = "다음 그룹"
	}
	s := screen{painted: true, keys: []keyTip{goTip("F12", next), tip("↑↓←→", "이동"), tip("Tab", "표 ↔ 설정"), tip("F3", "행 추가"),
		tip("F4", "행 삭제"), tip("F5", "루트 통짜"), tip("F6", "df -h 붙여넣기"), tip("F7", "뒤로")}}

	title := fmt.Sprintf("그룹 %d/%d · 태그 %s · 호스트 %d대", n+1, total, tagName(un.group.Tag), len(un.group.Hosts))
	if rows < 20 { // 낮은 창에서는 표에 자리를 준다
		s.head = []line{{title, bold}}
	} else {
		orig := "원본 " + un.group.Originals[0]
		if len(un.group.Originals) > 1 {
			orig += fmt.Sprintf(" 외 %d개 (표는 첫 원본 기준 · 구성이 다른 장비는 미리보기에서 건너뜀)", len(un.group.Originals)-1)
		}
		if len(un.ks.Kept) > 0 {
			orig += fmt.Sprintf(" · 표에 없고 남는 줄 %d개", len(un.ks.Kept))
		}
		s.head = []line{{title + ": " + brief(un.group.Hosts, 5), bold}, {orig, ""}}
		for i, c := range un.copies {
			if i == 2 {
				s.head = append(s.head, line{fmt.Sprintf("  … 사본 %d개 더", len(un.copies)-i), dim})
				break
			}
			s.head = append(s.head, line{"  " + c, dim})
		}
		s.head = append(s.head, line{})
	}

	// 나란히 놓으려면 표 48칸, 설정 29칸이 필요하다. 남는 폭은 반씩 나눈다
	const minTable, minOpt = 48, 29
	if spare := w - minTable - gapW - minOpt; spare >= 0 {
		tw := minTable + spare/2
		if tw > 68 {
			tw = 68
		}
		left, sel := un.tableLines(tw)
		right, osel := un.optLines(w - tw - gapW)
		if s.sel = sel; un.at.set {
			s.sel = osel
		}
		for i := 0; i < len(left) || i < len(right); i++ {
			l, r := strings.Repeat(" ", tw), ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = strings.Repeat(" ", gapW) + right[i]
			}
			s.body = append(s.body, line{text: l + r})
		}
	} else {
		left, sel := un.tableLines(w)
		right, osel := un.optLines(w)
		if s.sel = sel; un.at.set {
			s.sel = len(left) + osel
		}
		s.body = plain(append(left, right...)...)
	}

	status := line{"✓ F12 를 누르면 다음으로 갑니다", green}
	if _, _, why := un.settled().check(); why != "" {
		status = line{"✗ " + why, "1;" + red}
	}
	s.foot = []line{{un.hint(), grey}, status, {msg, yellow}}
	return s
}
