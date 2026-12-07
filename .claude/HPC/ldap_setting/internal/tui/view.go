package tui

import (
	"fmt"
	"sort"
	"strings"

	"ldap-automation/internal/config"
)

// Style 은 한 줄의 모양입니다. 색이 없어도 구분되도록 현재 칸에는 >, 오류에는 [오류] 를 함께 씁니다.
type Style int

const (
	Plain Style = iota
	Title
	Focus
	Error
	Notice
	Dim
	Hint // 빈 칸 안에 강조해서 보일 안내
	Add  // diff 에서 추가된 줄
	Del  // diff 에서 지워진 줄
)

// Span 은 한 줄 안의 바이트 범위 [Start, End) 에 적용할 스타일입니다.
type Span struct {
	Start, End int
	Style      Style
}

// Line 은 화면의 한 줄입니다.
type Line struct {
	Text  string
	Style Style
	Spans []Span
}

// Frame 은 화면 전체입니다. 커서 위치는 1부터이며, 0 이면 커서를 숨깁니다.
type Frame struct {
	Lines      []Line
	Row, Col   int
	pinned     int // 스크롤하지 않고 항상 보이는 앞쪽 줄 수
	focusStart int // 스크롤할 때 꼭 보여야 하는 줄의 범위
	focusEnd   int
}

func (f *Frame) add(style Style, text string) {
	f.Lines = append(f.Lines, Line{Text: text, Style: style})
}

func (f *Frame) addWrap(style Style, text, indent string, w int) {
	for _, l := range wrap(text, w, indent) {
		f.add(style, l)
	}
}

func rule(title string, w int) string {
	s := "--"
	if title != "" {
		s += " " + title + " "
	}
	if n := w - width(s); n > 0 {
		s += strings.Repeat("-", n)
	}
	return s
}

// packKeys 는 쓸 수 있는 키를 폭에 맞춰 여러 줄로 나눕니다.
func packKeys(keys []string, w int) []string {
	var out []string
	line := ""
	for _, k := range keys {
		switch {
		case line == "":
			line = k
		case width(line+" | "+k) > w:
			out = append(out, line)
			line = k
		default:
			line += " | " + k
		}
	}
	return append(out, line)
}

// View 는 지금 상태의 화면을 만듭니다. 줄 수는 화면 높이, 줄의 폭은 화면 폭을 넘지 않습니다.
func (m *Model) View() Frame {
	var f Frame
	switch {
	case m.ed.mode != edNone:
		f = m.viewEdit()
	case m.imp.mode != impNone:
		f = m.viewImport()
	case m.cancel:
		f = m.viewCancel()
	case m.tooSmall():
		f.addWrap(Error, fmt.Sprintf("창이 너무 작습니다 (지금 %dx%d).", m.w, m.h), "", m.w)
		f.addWrap(Plain, fmt.Sprintf("%dx%d 이상으로 키우십시오.", minWidth, minHeight), "", m.w)
		f.addWrap(Plain, "입력한 값은 그대로 있습니다. 취소: Ctrl+C", "", m.w)
	case m.dlg != dlgNone:
		f = m.viewDialog()
	case m.step == stepStart:
		f = m.viewList("기준이 될 인프라를 고르면 그 값이 미리 채워집니다. 처음부터 모두 넣으려면 직접 입력을 고르십시오.",
			"비슷한 인프라가 있으면 그 인프라를 고르고 다른 값만 고치십시오.", m.startItems(), m.choice, "기준 인프라 자체는 바뀌지 않습니다.")
	case m.step == stepDefault:
		f = m.viewDefault()
	case m.step == stepReview:
		f = m.viewReview()
	default:
		f = m.viewForm()
	}
	if len(f.Lines) > m.h {
		f.Lines = f.Lines[:m.h]
	}
	if f.Row > m.h {
		f.Row = 0
	}
	for i := range f.Lines {
		cutText := cut(f.Lines[i].Text, m.w)
		if cutText != f.Lines[i].Text {
			f.Lines[i].Text = cutText
			if len(f.Lines[i].Spans) > 0 {
				lim := len(cutText)
				if lim > 0 && cutText[lim-1] == '>' {
					lim--
				}
				f.Lines[i].Spans = clampSpans(f.Lines[i].Spans, lim)
			}
		}
	}
	return f
}

func clampSpans(spans []Span, limit int) []Span {
	var out []Span
	for _, sp := range spans {
		if sp.Start >= limit {
			continue
		}
		if sp.End > limit {
			sp.End = limit
		}
		if sp.Start < sp.End {
			out = append(out, sp)
		}
	}
	return out
}

// header 는 단계 번호가 있는 제목 줄입니다.
func (m *Model) header(f *Frame) {
	pos, total := m.stepPos()
	title := "LDAP 인프라 수동 입력"
	switch m.kind {
	case KindOnce:
		title = "LDAP 일회성 적용 (저장 안 함)"
	case KindCCC:
		title = "LDAP CCC 인프라 추가"
	}
	f.add(Title, fmt.Sprintf("%s   [%d/%d] %s", title, pos, total, m.stepTitle(m.step)))
}

// foot 은 화면 아래의 안내와 키입니다.
func (m *Model) foot(keys ...string) []Line {
	var f Frame
	switch {
	case m.stepErr != "":
		f.addWrap(Error, "[오류] "+m.stepErr, "       ", m.w)
	case m.msg != "":
		f.addWrap(Notice, "[안내] "+m.msg, "       ", m.w)
	}
	f.add(Plain, rule("쓸 수 있는 키", m.w))
	for _, k := range packKeys(keys, m.w) {
		f.add(Plain, k)
	}
	return f.Lines
}

// finish 는 본문 아래를 빈 줄로 채우고 foot 을 맨 아래에 붙입니다.
func (m *Model) finish(f *Frame, foot []Line) {
	if n := m.h - len(foot); len(f.Lines) > n {
		f.Lines = f.Lines[:n]
	}
	for len(f.Lines)+len(foot) < m.h {
		f.add(Plain, "")
	}
	f.Lines = append(f.Lines, foot...)
}

// startItems 는 1단계의 목록입니다. 인프라 목록(m.names)이 정해질 때 한 번만 만듭니다(refresh 가 비움).
func (m *Model) startItems() []string {
	if m.startList != nil {
		return m.startList
	}
	items := []string{"직접 입력 (빈칸에서 시작)"}
	for _, n := range m.names {
		in := m.cfg.Infras[n]
		if in.IsCCC() {
			items = append(items, fmt.Sprintf("%s (CCC)   (DNS %s)", n, strings.Join(in.DNS, ", ")))
		} else {
			items = append(items, fmt.Sprintf("%s   (DNS %s, 사이트 %s)", n, strings.Join(in.DNS, ", "), strings.Join(sortSites(in.SiteNames()), ", ")))
		}
	}
	m.startList = items
	return items
}

// viewList 는 목록에서 하나를 고르는 화면입니다.
func (m *Model) viewList(help, example string, items []string, at int, preview ...string) Frame {
	var f Frame
	m.header(&f)
	f.addWrap(Plain, "뜻: "+help, "    ", m.w)
	f.addWrap(Plain, "예: "+example, "    ", m.w)
	f.add(Plain, rule(fmt.Sprintf("[필수] 하나를 고르십시오 (%d/%d)", at+1, len(items)), m.w))
	keys := []string{"위/아래 고르기", "Enter/Tab 다음 단계", "Esc 이전 단계", "Ctrl+C 취소"}
	if m.step == stepStart {
		keys[2] = "Esc 취소"
	}
	foot := m.foot(keys...)
	var prev Frame
	prev.add(Plain, rule("미리보기", m.w))
	for _, p := range preview {
		prev.addWrap(Dim, p, "    ", m.w)
	}

	n := m.h - len(f.Lines) - len(foot) - len(prev.Lines) - 1
	start := 0
	if at >= n {
		start = at - n + 1
	}
	for i := start; i < len(items) && i < start+n; i++ {
		if i == at {
			f.add(Focus, "> (*) "+items[i])
		} else {
			f.add(Plain, "  ( ) "+items[i])
		}
	}
	more := ""
	if start > 0 || start+n < len(items) {
		more = "(위/아래에 더 있습니다)"
	}
	f.add(Dim, more)
	f.Lines = append(f.Lines, prev.Lines...)
	m.finish(&f, foot)
	return f
}

func (m *Model) viewDefault() Frame {
	names, at := m.siteNames(), 0
	items := append([]string{}, names...)
	for i, n := range names {
		if n == m.defaultName {
			at = i
		}
		if n == m.fromBase {
			items[i] += "   <기준값> 꼭 확인하십시오"
		}
	}
	preview := []string{"infra.<이름>.default_site = " + m.defaultName}
	if m.fromBase != "" && !contains(names, m.fromBase) {
		preview = append(preview, fmt.Sprintf("기준 인프라의 기본 사이트 %s 은(는) 지금 사이트 목록에 없습니다. 새로 고르십시오.", m.fromBase))
	}
	return m.viewList("자산현황(assets.txt)에서 사이트를 찾지 못한 노드에 쓸 사이트입니다. 이런 노드는 결과에 노란색으로 표시됩니다.",
		"대부분의 노드가 있는 사이트", items, at, preview...)
}

// groupTitle 은 VIP 대역이나 사이트 묶음의 제목입니다.
func (m *Model) groupTitle(g int) string {
	if m.step == stepVIP {
		return fmt.Sprintf("VIP 대역 %d/%d: %s", g+1, len(m.vips), m.vips[g].name.value())
	}
	return fmt.Sprintf("사이트 %d/%d: %s", g+1, len(m.sites), m.sites[g].name.value())
}

func need(f *field) string {
	if f.required {
		return "[필수]"
	}
	return "[선택]"
}

// notes 는 입력칸 아래에 보일 오류와 안내입니다. 현재 칸은 모두 보여주고, 다른 칸은 한 줄로 줄입니다
// (다른 칸의 긴 안내에 밀려 현재 칸이 화면에서 사라지지 않게).
func notes(f *Frame, fd *field, full bool, w int) {
	add := func(style Style, text string) {
		if full {
			f.addWrap(style, text, "           ", w)
		} else {
			f.add(style, cut(text, w))
		}
	}
	if fd.err != "" {
		add(Error, "    [오류] "+fd.err+"  예: "+fd.example)
	}
	if fd.note != "" && len(fd.val) == 0 {
		add(Notice, "    [확인] "+fd.note)
	}
	if fd.follow != "" && len(fd.val) == 0 {
		add(Notice, "    [자동] "+fd.follow)
	}
	if fd.auto != "" {
		add(Notice, "    [자동] "+fd.auto)
	}
	if fd.warn != "" {
		add(Notice, "    [주의] "+fd.warn)
	}
}

// fieldRows 는 입력칸 전체를 그립니다(스크롤하기 전).
func (m *Model) fieldRows(slots []slot) Frame {
	var f Frame
	focus := m.focus[m.step]
	if len(slots) == 0 {
		if m.step == stepVIP {
			f.add(Focus, "> VIP 대역을 사용하지 않습니다. 모든 노드가 기본 DNS/NTP 를 씁니다. [선택]")
			f.add(Plain, "  이대로 진행하려면 Enter, VIP 대역을 쓰려면 Ctrl+N 을 누르십시오.")
		} else {
			f.add(Focus, "> 사이트가 없습니다. [필수]")
			f.add(Plain, "  Ctrl+N 으로 하나씩, Ctrl+F 로 MR, DSR-B, DSR-C, HPC 를 한꺼번에 추가하십시오.")
		}
		f.focusEnd = 1
		return f
	}
	if m.step == stepLDAP {
		m.ldapForm(&f, focus)
	}
	if m.kind == KindOnce && m.step == stepNet {
		if m.dnsHint != "" {
			f.add(Notice, cut(m.dnsHint, m.w))
		}
		if m.ntpHint != "" {
			f.add(Notice, cut(m.ntpHint, m.w))
		}
		if len(f.Lines) > 0 {
			f.pinned = len(f.Lines)
		}
	}
	if m.step == stepCCCName && len(m.names) > 0 {
		f.add(Dim, cut("[참고] 이미 있는 인프라: "+strings.Join(m.names, ", "), m.w))
		f.pinned = len(f.Lines)
	}
	group := -1
	for i, s := range slots {
		if (m.step == stepVIP || m.step == stepSite) && s.group != group {
			group = s.group
			f.add(Title, "["+m.groupTitle(group)+"]")
		}
		start, style, sign := len(f.Lines), Plain, "  "
		if i == focus {
			style, sign = Focus, "> "
		}
		if m.step == stepLDAP {
			prefix := sign + pad(s.f.label, 8) + need(s.f) + " " + pad(s.f.mark(), 9)
			if len(s.f.val) == 0 && s.f.placeholder != "" {
				ph := cut(s.f.placeholder, m.w-width(prefix))
				text := prefix + ph
				f.Lines = append(f.Lines, Line{
					Text:  text,
					Style: style,
					Spans: []Span{{Start: len(prefix), End: len(text), Style: Hint}},
				})
			} else {
				v, _ := window(m.shown(s.f), 0, m.w-32)
				f.add(style, strings.TrimRight(prefix+v, " "))
			}
		} else {
			prefix := sign + pad(s.f.label, 15) + need(s.f) + " "
			at := width(prefix)
			w := m.w - at - 2 - 10
			if w < 10 {
				w = 10
			}
			var v string
			var col int
			if len(s.f.val) == 0 && i != focus && s.f.follow != "" {
				v = cut(pad("(자동) 비우면 따라감", w), w)
			} else {
				cur := 0
				if i == focus {
					cur = s.f.cur
				}
				v, col = window(s.f.val, cur, w)
			}
			f.add(style, prefix+"["+v+"] "+s.f.mark())
			if i == focus {
				f.Row, f.Col = len(f.Lines), at+1+col+1
			}
		}
		notes(&f, s.f, i == focus, m.w)
		if i == focus {
			f.focusStart, f.focusEnd = start, len(f.Lines)
			if start > f.pinned && (i == 0 || slots[i-1].group != s.group) {
				f.focusStart-- // 묶음 제목도 보이게
			}
		}
	}
	return f
}

// ldapForm 은 LDAP 단계의 양식입니다. 칸 앞뒤의 고정된 부분(ldap://, /, uid=, 뒷부분)은 바꿀 수 없습니다.
//
//	URI ldap://[uri1]/ ldap://[uri2]/ ldap://[uri3]/
//	binddn uid=[binddn],<뒷부분>
//	bindpw [bindpw]
func (m *Model) ldapForm(f *Frame, focus int) {
	var spans []Span
	box := func(line string, i, w int) string {
		fd := &m.ldap[i]
		cur := 0
		if i == focus {
			cur = fd.cur
		}
		v, col := window(m.shown(fd), cur, w)
		ph := ""
		if len(fd.val) == 0 {
			ph = fd.boxHint(w)
		}
		line += "["
		if i == focus {
			f.Row, f.Col = len(f.Lines)+1, width(line)+col+1
		}
		if ph != "" {
			start := len(line)
			spans = append(spans, Span{Start: start, End: start + len(ph), Style: Hint})
			v = pad(ph, w)
		}
		return line + v + "]"
	}
	w := (m.w - width("URI") - 3*width(" ldap://[]/")) / 3
	line := "URI"
	for i := 0; i < 3; i++ {
		line = box(line+" ldap://", i, w) + "/"
	}
	f.Lines = append(f.Lines, Line{Text: line, Style: Plain, Spans: spans})
	spans = nil
	suffix := "," + m.cfg.BindDNSuffix
	w = m.w - width("binddn uid=[]") - width(suffix)
	if w > 40 {
		w = 40
	}
	if w < 16 {
		w = 16 // 뒷부분이 길면 화면 끝에서 잘립니다(미리보기에는 모두 나옵니다).
	}
	f.add(Plain, box("binddn uid=", 3, w)+suffix)
	f.add(Plain, box("bindpw ", 4, m.w-width("bindpw []")))
	f.add(Plain, "")
	f.pinned = len(f.Lines)
}

func (m *Model) viewForm() Frame {
	var f Frame
	m.header(&f)
	slots := m.slots(m.step)
	var cur *slot
	if len(slots) > 0 {
		if m.focus[m.step] >= len(slots) {
			m.focus[m.step] = len(slots) - 1
		}
		cur = &slots[m.focus[m.step]]
	}
	switch {
	case cur != nil:
		fd := cur.f
		f.addWrap(Plain, "뜻: "+fd.label+" "+need(fd)+" - "+m.helpOf(fd), "    ", m.w)
		f.addWrap(Plain, "예: "+fd.example, "    ", m.w)
	case m.step == stepVIP:
		f.addWrap(Plain, "뜻: 노드 중 일부가 다른 DNS/NTP 를 쓸 때만 IP 대역별로 지정합니다.", "    ", m.w)
		f.add(Plain, "예: 10.1.10.0/24 대역의 노드만 DNS 10.1.1.1 을 쓰는 경우")
	default:
		f.addWrap(Plain, "뜻: 노드가 있는 사이트마다 URI 순서와 appl 값을 지정합니다.", "    ", m.w)
		f.add(Plain, "예: MR, DSR-B, DSR-C, HPC")
	}

	pos, total := m.stepPos()
	escKey := "Esc 이전 단계"
	if pos == 1 {
		escKey = "Esc 취소"
	}
	keys := []string{"Enter/Tab 다음 칸(마지막 칸은 다음 단계)", "Shift-Tab 이전 칸", "방향키 이동", "Backspace 지우기", escKey, "Ctrl+C 취소"}
	switch {
	case m.step == stepVIP && cur == nil:
		keys = []string{"Enter/Tab 다음 단계", "Ctrl+N 대역 추가", escKey, "Ctrl+C 취소"}
	case m.step == stepVIP:
		keys = append(keys, "Ctrl+N 대역 추가", "Ctrl+D 대역 삭제", "PgUp/PgDn 대역 이동")
	case m.step == stepSite:
		keys = append(keys, "Ctrl+N 사이트 추가", "Ctrl+D 사이트 삭제", "Ctrl+F 빠진 사이트 모두 추가", "PgUp/PgDn 사이트 이동")
	}
	msg := m.msg
	if m.msg == "" && m.stepErr == "" {
		m.msg = m.hint(slots)
	}
	foot := m.foot(keys...)
	m.msg = msg

	rows, preview := m.fieldRows(slots), m.preview(cur)
	room := m.h - len(f.Lines) - len(foot) - 2 // 구분선 2줄
	pn := room - len(rows.Lines)
	if pn < 3 {
		pn = 3
	}
	if pn > len(preview) {
		pn = len(preview)
	}
	rn := room - pn
	if rn > len(rows.Lines) {
		rn = len(rows.Lines)
	}
	// start 는 항상 보이는 줄(pinned) 다음부터 건너뛸 줄 수입니다.
	start := 0
	if rows.focusEnd > rn {
		start = rows.focusEnd - rn
	}
	if start > rows.focusStart-rows.pinned {
		start = rows.focusStart - rows.pinned
	}

	title := "입력"
	if n := len(slots); n > 0 {
		title = fmt.Sprintf("입력 칸 %d/%d", m.focus[m.step]+1, n)
		if m.step == stepVIP || m.step == stepSite {
			title += " - " + cut(m.groupTitle(cur.group), 34)
		}
	}
	switch above, below := start > 0, start+rn < len(rows.Lines); {
	case above && below:
		title += "  (위와 아래에 더 있음: 방향키)"
	case above:
		title += "  (위에 더 있음: 방향키)"
	case below:
		title += "  (아래에 더 있음: 방향키)"
	}
	f.add(Plain, rule(title, m.w))
	if rows.Row > 0 {
		f.Row, f.Col = len(f.Lines)+rows.Row, rows.Col
		if rows.Row > rows.pinned {
			f.Row -= start
		}
	}
	f.Lines = append(f.Lines, rows.Lines[:rows.pinned]...)
	f.Lines = append(f.Lines, rows.Lines[rows.pinned+start:start+rn]...)

	ptitle := "완성될 설정 미리보기"
	if pn < len(preview) {
		ptitle += fmt.Sprintf("  (일부만 표시, 전체는 %d단계에서 확인)", total)
	}
	f.add(Plain, rule(ptitle, m.w))
	for _, l := range preview[:pn] {
		f.add(Dim, l)
	}
	m.finish(&f, foot)
	return f
}

// hint 는 다른 안내가 없을 때 보일 확인 사항입니다.
func (m *Model) hint(slots []slot) string {
	var out []string
	for _, s := range slots {
		if s.f.mark() == "<기준값>" {
			out = append(out, "<기준값>은 기준 인프라 "+m.baseName()+" 에서 가져왔습니다. 꼭 확인하십시오.")
			break
		}
	}
	if m.step == stepSite && m.baseName() != "" {
		for _, n := range m.siteNames() {
			if n != "" && !contains(config.StandardSites, n) {
				out = append(out, "사이트 이름을 "+strings.Join(config.StandardSites, ", ")+" 로 바꾸려면 이름 칸을 고치거나, Ctrl+F 로 추가하고 남는 사이트는 Ctrl+D 로 삭제하십시오.")
				break
			}
		}
	}
	return strings.Join(out, " ")
}

func (m *Model) previewName() string {
	switch m.kind {
	case KindOnce:
		return m.onceName()
	case KindCCC:
		if v := m.name.value(); v != "" {
			return v
		}
	}
	return "<이름>"
}

func wrapPreview(lines []string, w int) []string {
	var out []string
	for _, l := range lines {
		out = append(out, wrap(l, w, "    ")...)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func hasPrefixDotRunes(rs []rune, prefix string) bool {
	i := 0
	for _, r := range prefix {
		if i >= len(rs) || rs[i] != r {
			return false
		}
		i++
	}
	return i < len(rs) && rs[i] == '.'
}

// preview 는 지금 단계에서 완성될 설정입니다. 현재 칸과 관련된 줄을 먼저 보여줍니다.
func (m *Model) preview(cur *slot) []string {
	pname := m.previewName()
	p := "infra." + pname + "."
	switch m.step {
	case stepCCCName:
		return []string{cut(p+"kind = "+config.KindCCC, m.w)}
	case stepLDAP:
		var lines []string
		if m.kind == KindCCC && strings.Contains(m.ldap[3].value(), config.CCCPlaceholder) {
			ex := strings.ReplaceAll(m.ldap[3].value(), config.CCCPlaceholder, "12")
			lines = append(lines, "예시 ({N}=12): uid="+ex+","+m.cfg.BindDNSuffix)
		}
		if m.focus[stepLDAP] < 3 {
			u := m.uris()
			for _, k := range []string{"uri1", "uri2", "uri3"} {
				if v := u[k]; v != "" || m.kind != KindCCC {
					lines = append(lines, p+k+" = "+v)
				}
			}
		}
		lines = append(lines,
			p+"binddn = uid="+m.ldap[3].value()+","+m.cfg.BindDNSuffix,
			p+"bindpw = "+m.secret(m.ldap[4].value()),
		)
		return wrapPreview(lines, m.w)
	case stepNet:
		lines := []string{
			p + "dns = " + strings.Join(values(m.net[:3]), ", "),
			p + "ntp = " + strings.Join(ntpOr(m.net[:3], m.net[3:]), ", "),
		}
		return wrapPreview(lines, m.w)
	case stepVIP:
		if cur == nil {
			return []string{"VIP 설정 없음"}
		}
		vname := m.vips[cur.group].name.value()
		var lines []string
		for _, v := range m.vips {
			if !equalRunesString(v.name.val, vname) && !hasPrefixDotRunes(v.name.val, vname) {
				continue
			}
			vn := v.name.value()
			net, _ := config.ParseVIPNet(v.net.value())
			netStr := ""
			if net.IsValid() {
				netStr = net.String()
			}
			vp := p + "vip." + vn + "."
			lines = append(lines,
				vp+"net = "+netStr,
				vp+"dns = "+strings.Join(values(v.dns[:]), ", "),
				vp+"ntp = "+strings.Join(ntpOr(v.dns[:], v.ntp[:]), ", "),
			)
		}
		return wrapPreview(lines, m.w)
	case stepSite:
		if cur == nil {
			return []string{"사이트 없음"}
		}
		name := m.sites[cur.group].name.value()
		dotted := false
		for _, s := range m.sites {
			if !equalRunesString(s.name.val, name) && hasPrefixDotRunes(s.name.val, name) {
				dotted = true
				break
			}
		}
		if dotted {
			d := m.Draft(pname)
			want := []string{"site." + name + ".", p + "site." + name + "."}
			lines := []string{"최종 URI: " + finalURIs(d.Infra, name)}
			for _, l := range d.Lines() {
				for _, w := range want {
					if strings.HasPrefix(l, w) {
						lines = append(lines, l)
						break
					}
				}
			}
			return wrapPreview(lines, m.w)
		}
		var site config.Site
		var own bool
		var common []string
		count := 0
		commonOrder := m.commonOrder(name)
		for g, s := range m.sites {
			if !equalRunesString(s.name.val, name) {
				continue
			}
			count++
			order := config.ParseOrder(s.order.value())
			site = config.Site{
				Name:       name,
				URIOrder:   order,
				Storage:    s.storage.value(),
				Mountpoint: m.siteValue(g, siteMount),
				WapplMount: m.siteValue(g, siteWappl),
			}
			switch {
			case s.own:
				own = true
				if commonOrder == "" {
					common = config.ParseOrder(s.common.value())
				}
			case commonOrder == "":
				common = order
			case strings.Join(order, ",") != commonOrder:
				own = true
			}
		}
		lines := []string{"최종 URI: " + finalURIsFor(m.uris(), site.URIOrder)}
		if len(common) > 0 {
			lines = append(lines, "site."+name+".uri_order = "+strings.Join(common, ","))
		}
		sp := p + "site." + name + "."
		for i := 0; i < count; i++ {
			if own {
				lines = append(lines, sp+"uri_order = "+strings.Join(site.URIOrder, ","))
			}
			lines = append(lines,
				sp+"storage = "+site.Storage,
				sp+"mountpoint = "+site.Mountpoint,
			)
			if site.WapplMount != "" {
				lines = append(lines, sp+"wappl_mount = "+site.WapplMount)
			}
		}
		return wrapPreview(lines, m.w)
	case stepAppl:
		ord := m.onceURIOrder()
		appl := "/appl = " + m.appl[0].value() + ":" + m.appl[1].value()
		if len(m.appl[2].val) > 0 {
			appl += "   /wappl = " + m.appl[0].value() + ":" + m.appl[2].value()
		} else {
			appl += "   /wappl = 없음"
		}
		return []string{
			cut("URI 순서: "+strings.Join(ord, ",")+"  ->  "+finalURIsFor(m.uris(), ord), m.w),
			cut(appl+" (모든 대상 노드에 동일 적용)", m.w),
		}
	case stepCCCOrder:
		if cur == nil || cur.group >= len(m.cccOrders) {
			return []string{""}
		}
		sname := m.cccOrders[cur.group].name
		ord := config.ParseOrder(m.cccOrders[cur.group].order.value())
		return []string{
			cut("최종 URI ("+sname+"): "+finalURIsFor(m.uris(), ord), m.w),
			cut("site."+sname+".uri_order = "+strings.Join(ord, ","), m.w),
		}
	}
	return []string{""}
}

func finalURIsFor(uris map[string]string, order []string) string {
	var list []string
	for _, key := range order {
		if v := uris[key]; v != "" && v != "NONE" {
			list = append(list, v)
		}
	}
	if len(list) > 0 {
		return strings.Join(list, " ")
	}
	return "(URI 순서를 입력하면 표시됩니다)"
}

func finalURIs(in config.Infra, site string) string {
	if list := in.URIList(site); len(list) > 0 {
		return strings.Join(list, " ")
	}
	return "(URI 순서를 입력하면 표시됩니다)"
}

// rvCache 는 최종 확인에 보일 줄의 캐시입니다. 키 하나를 처리하고 그리는 동안 여러 번 부르므로
// 초안 세대(pv.gen), 폭, 사이트, 고른 파일, 펼친 파일이 같으면 다시 만들지 않습니다.
type rvCache struct {
	ok             bool
	gen, w         int
	site, cursor   int
	open           string
	lines          []Line
	selRow, selEnd int
	headOK         bool
	headGen, headW int
	head           []Line  // 미리보기 앞의 입력한 값(초안이나 폭이 바뀔 때만 다시 만듦)
	in             pvInput // 미리보기 입력(초안이 바뀔 때만 다시 만듦)
}

// reviewLines 는 최종 확인에 보일 내용 전체입니다.
func (m *Model) reviewLines() []Line {
	p, c := &m.pv, &m.rv
	if c.ok && c.gen == p.gen && c.w == m.w && c.site == p.site && c.cursor == p.cursor && c.open == p.open {
		p.selRow, p.selEnd = c.selRow, c.selEnd
		return c.lines
	}
	if !c.headOK || c.headGen != p.gen || c.headW != m.w {
		c.head, c.in = m.reviewHead()
		c.headOK, c.headGen, c.headW = true, p.gen, m.w
	}
	at := len(c.head)
	lines := append(c.head[:at:at], m.previewLines(c.in)...)
	p.selRow += at
	p.selEnd += at
	c.ok, c.gen, c.w, c.site, c.cursor, c.open = true, p.gen, m.w, p.site, p.cursor, p.open
	c.lines, c.selRow, c.selEnd = lines, p.selRow, p.selEnd
	return lines
}

// reviewHead 는 최종 확인에서 미리보기 앞에 보일 입력한 값과 미리보기의 입력입니다.
func (m *Model) reviewHead() ([]Line, pvInput) {
	if m.kind == KindPreview {
		return nil, m.pvInputFor(nil)
	}
	var f Frame
	d := m.Draft(m.previewName())
	in := d.Infra
	w := m.w
	f.add(Title, "[입력한 값]")
	switch m.kind {
	case KindOnce:
		f.addWrap(Notice, "종류: 일회성 적용 (저장하지 않음, 사이트 구분 없이 모든 노드에 같은 값 적용)", "        ", w)
	case KindCCC:
		ex := strings.ReplaceAll(m.ldap[3].value(), config.CCCPlaceholder, "12")
		f.addWrap(Plain, "이름    "+in.Name, "        ", w)
		f.addWrap(Notice, fmt.Sprintf("종류: CCC (실행할 때 숫자를 입력, 예: {N}=12 -> %s)", ex), "        ", w)
	}
	var uris []string
	for _, k := range []string{"uri1", "uri2", "uri3"} {
		uris = append(uris, k+"="+in.URI[k])
	}
	f.addWrap(Plain, "URI     "+strings.Join(uris, " "), "        ", w)
	if m.kind == KindOnce {
		ord := m.onceURIOrder()
		f.addWrap(Plain, "URI 순서 "+strings.Join(ord, ",")+"  ->  "+finalURIs(in, d.SiteList[0]), "        ", w)
	}
	f.addWrap(Plain, "binddn  "+in.BindDN, "        ", w)
	f.addWrap(Plain, "bindpw  "+m.secret(in.BindPW), "        ", w)
	f.addWrap(Plain, "DNS     "+strings.Join(in.DNS, ", "), "        ", w)
	f.addWrap(Plain, "NTP     "+strings.Join(in.NTP, ", ")+followMark(len(values(m.net[3:])) == 0, "DNS 값을 따름"), "        ", w)
	if m.kind == KindOnce {
		appl := "/appl = " + m.appl[0].value() + ":" + m.appl[1].value()
		if m.appl[2].value() != "" {
			appl += "   /wappl = " + m.appl[0].value() + ":" + m.appl[2].value()
		} else {
			appl += "   /wappl = 없음"
		}
		f.addWrap(Plain, "appl    "+appl, "        ", w)
	} else {
		if len(in.VIPs) == 0 {
			f.add(Plain, "VIP     사용 안 함")
		}
		for i, v := range in.VIPs {
			f.addWrap(Plain, fmt.Sprintf("VIP     %s %s  DNS %s  NTP %s", v.Name, v.Net, strings.Join(v.DNS, ", "), strings.Join(v.NTP, ", "))+
				followMark(i < len(m.vips) && len(values(m.vips[i].ntp[:])) == 0, "DNS 값을 따름"), "        ", w)
		}
	}
	if m.kind == KindFull {
		f.addWrap(Plain, "기본 사이트  "+in.DefaultSite, "        ", w)
		if m.baseName() != "" {
			f.addWrap(Notice, "기준 인프라 "+m.baseName()+" 에서 가져온 값이 이 작업에 맞는지 꼭 확인하십시오.", "", w)
		}
		f.add(Title, "[사이트별 최종 URI 와 appl]")
		siteIdx := make(map[string]int, len(m.sites))
		for g, s := range m.sites {
			sn := s.name.value()
			if _, ok := siteIdx[sn]; !ok {
				siteIdx[sn] = g
			}
		}
		type namePair struct{ first, second string }
		byStorage := make(map[string]namePair, len(d.SiteList))
		for _, o := range d.SiteList {
			st := in.Sites[o].Storage
			if p, ok := byStorage[st]; !ok {
				byStorage[st] = namePair{first: o}
			} else if p.second == "" && o != p.first {
				p.second = o
				byStorage[st] = p
			}
		}
		for _, name := range d.SiteList {
			s := in.Sites[name]
			how := "공통 순서 사용"
			switch {
			case d.Own[name] && len(d.Common[name]) > 0:
				how = "이 인프라 전용으로 저장, 공통 순서는 " + strings.Join(d.Common[name], ",") + " 로 새로 저장"
			case d.Own[name]:
				how = "이 인프라 전용으로 저장"
			case len(d.Common[name]) > 0:
				how = "공통 순서로 새로 저장"
			}
			f.addWrap(Plain, name+"  "+finalURIs(in, name), "    ", w)
			f.addWrap(Plain, "    순서 "+strings.Join(s.URIOrder, ",")+" ("+how+")", "         ", w)
			g, ok := siteIdx[name]
			if !ok {
				g = -1
			}
			appl := "    /appl = " + s.Storage + ":" + s.Mountpoint + followMark(m.followed(g, siteMount), "첫 사이트 값")
			if s.WapplMount != "" {
				appl += "   /wappl = " + s.Storage + ":" + s.WapplMount + followMark(m.followed(g, siteWappl), "첫 사이트 값")
			} else if m.wapplDeleted(g) {
				appl += "   /wappl = <없음: delete>"
			}
			f.addWrap(Plain, appl, "         ", w)
			if p := byStorage[s.Storage]; p.second != "" {
				other := p.first
				if other == name {
					other = p.second
				}
				f.addWrap(Notice, fmt.Sprintf("    주의: 사이트 %s 와 storage 가 같습니다 (저장은 됨)", other), "         ", w)
			}
		}
	} else if m.kind == KindCCC {
		f.add(Title, "[사이트별 공통 URI 순서]")
		orders := map[string][]string{}
		for name, ord := range m.cfg.SiteOrders {
			orders[name] = ord
		}
		for name, ord := range d.Common {
			orders[name] = ord
		}
		names := make([]string, 0, len(orders))
		for name := range orders {
			names = append(names, name)
		}
		sort.Strings(names)
		names = sortSites(names)
		for _, name := range names {
			ord := orders[name]
			how := "기존 공통 순서 사용"
			if len(d.Common[name]) > 0 {
				how = "공통 순서로 새로 저장"
			}
			tmp := config.Infra{URI: in.URI, Sites: map[string]config.Site{name: {Name: name, URIOrder: ord}}}
			f.addWrap(Plain, name+"  "+finalURIs(tmp, name), "    ", w)
			f.addWrap(Plain, "    순서 "+strings.Join(ord, ",")+" ("+how+")", "         ", w)
		}
	}

	f.add(Title, "[사용할 양식]")
	if len(in.Templates) == 0 {
		f.add(Plain, "없음 (모든 파일을 기본 방식으로 처리)")
	}
	for _, p := range config.TemplatePaths {
		if t, ok := in.Templates[p]; ok {
			from := "공통 양식"
			if t.Infra != "" {
				from = "전용 양식, " + m.baseName() + " 에서 복사해 함께 저장"
			}
			f.addWrap(Plain, p+" ("+from+")", "    ", w)
		}
	}

	if m.kind == KindOnce {
		f.add(Title, "[임시 설정에 들어갈 줄]")
	} else {
		f.add(Title, "[설정 파일에 들어갈 줄]")
	}
	for _, l := range d.Lines() {
		f.addWrap(Dim, m.maskLine(l), "    ", w)
	}
	return f.Lines, m.pvInputFor(&d)
}

// pvInputFor 는 previewInput 의 결과를 pvInput 으로 묶습니다.
func (m *Model) pvInputFor(d *config.Draft) pvInput {
	cfg, name, sites, key := m.previewInput(d)
	return pvInput{cfg: cfg, name: name, sites: sites, key: key}
}

// followMark 는 최종 확인에서 비워 두어 자동으로 따라간 값을 표시합니다.
func followMark(on bool, what string) string {
	if on {
		return "  <자동: " + what + ">"
	}
	return ""
}

func (m *Model) siteIndex(name string) int {
	for g, s := range m.sites {
		if s.name.value() == name {
			return g
		}
	}
	return -1
}

// followed 는 사이트 g 의 칸이 비어 있어 첫 사이트 값을 쓰는지 봅니다.
func (m *Model) followed(g, which int) bool {
	return g > 0 && len(m.sites[g].pick(which).val) == 0 && len(m.sites[0].pick(which).val) > 0
}

const reviewAsk = "저장할까요?  y = 저장(이름 입력)   n = 저장하지 않고 이번만 사용"

// reviewFoot 은 최종 확인의 질문과 키입니다.
func (m *Model) reviewFoot() []Line {
	keys := func(first ...string) []string {
		first = append(first, m.pvKeys()...)
		return append(first, "PgUp/PgDn, Home/End 내용 보기", "Esc 이전 단계", "Ctrl+C 취소")
	}
	switch m.kind {
	case KindPreview:
		return m.foot(append(m.pvKeys(), "PgUp/PgDn, Home/End 내용 보기", "Esc 나가기")...)
	case KindOnce:
		return append([]Line{{Text: "이 값으로 이번만 적용할까요?  y = 이번만 사용 (저장하지 않음)   Esc = 이전 단계", Style: Focus}},
			m.foot(keys("y 이번만 사용")...)...)
	case KindCCC:
		return append([]Line{{Text: "설정에 CCC 인프라를 저장할까요?  y = 저장   Esc = 이전 단계", Style: Focus}},
			m.foot(keys("y 저장")...)...)
	}
	return append([]Line{{Text: reviewAsk, Style: Focus}}, m.foot(keys("y 저장", "n 이번만 사용")...)...)
}

func (m *Model) clampScrollTo(lineCount, footCount int) {
	max := lineCount - (m.h - 4 - footCount)
	if m.scroll > max {
		m.scroll = max
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
}

func (m *Model) viewReview() Frame {
	var f Frame
	if m.kind == KindPreview {
		f.add(Title, "LDAP 설정 파일 미리보기: "+m.pv.infra)
	} else {
		m.header(&f)
	}
	switch m.kind {
	case KindPreview:
		f.add(Plain, "뜻: 이 인프라를 적용하면 노드에 써질 설정 파일입니다. 파일을 고르고 Enter 로 내용을 펼칩니다.")
		f.add(Plain, "예: 표준본은 참고용이며, 실제 적용은 정해진 줄만 바뀝니다")
	case KindOnce:
		f.add(Plain, "뜻: 아래 값을 확인한 뒤 이번만 적용할지 고르십시오(저장 안 함). [필수]")
		f.add(Plain, "예: 값이 맞으면 y, 고칠 곳이 있으면 Esc 로 이전 단계")
	case KindCCC:
		f.add(Plain, "뜻: 아래 CCC 인프라 값을 모두 확인한 뒤 설정 파일에 저장할지 고르십시오. [필수]")
		f.add(Plain, "예: 값이 맞으면 y, 고칠 곳이 있으면 Esc 로 이전 단계")
	default:
		f.add(Plain, "뜻: 아래 값을 모두 확인한 뒤 저장할지 고르십시오. [필수]")
		f.add(Plain, "예: 다음에도 쓸 인프라이면 y, 이번 작업에만 쓸 값이면 n")
	}
	lines := m.reviewLines()
	foot := m.reviewFoot()
	m.clampScrollTo(len(lines), len(foot))
	room := m.h - len(f.Lines) - 1 - len(foot)
	end := m.scroll + room
	if end > len(lines) {
		end = len(lines)
	}
	title := fmt.Sprintf("미리보기 %d-%d/%d줄", m.scroll+1, end, len(lines))
	if end < len(lines) {
		title += "  (아래에 더 있음: PgDn)"
	} else if m.scroll > 0 {
		title += "  (위에 더 있음: PgUp)"
	}
	f.add(Plain, rule(title, m.w))
	f.Lines = append(f.Lines, lines[m.scroll:end]...)
	m.finish(&f, foot)
	return f
}

func (m *Model) viewCancel() Frame {
	var f Frame
	f.addWrap(Title, "수동 입력을 취소할까요?", "", m.w)
	f.addWrap(Plain, "y = 취소 (입력한 값은 사라지고, 설정 파일은 바뀌지 않습니다)", "    ", m.w)
	f.addWrap(Plain, "n = 계속 입력 (입력한 값은 그대로 있습니다)", "    ", m.w)
	if m.msg != "" {
		f.addWrap(Notice, "[안내] "+m.msg, "", m.w)
	}
	f.add(Plain, rule("", m.w))
	for _, k := range packKeys([]string{"y 또는 Ctrl+C 취소", "n 또는 Esc 계속 입력"}, m.w) {
		f.add(Plain, k)
	}
	return f
}

func (m *Model) viewDialog() Frame {
	var f Frame
	m.header(&f)
	f.add(Plain, rule("", m.w))
	body := func(style Style, text string) { f.addWrap(style, text, "    ", m.w) }
	keys := []string{"y 예", "n 또는 Esc 아니오", "Ctrl+C 취소"}
	switch m.dlg {
	case dlgNotice:
		body(Error, "[오류] 지금은 설정 파일에 저장할 수 없습니다.")
		body(Plain, "이유: "+m.text)
		f.add(Plain, "")
		body(Plain, "권장: Esc 로 나가서 원인을 해결한 뒤 다시 실행하십시오.")
		if m.kind == KindFull {
			body(Plain, "계속할 수도 있습니다. 마지막에 '이번만 사용'을 고르면 저장하지 않고 이번 작업에 쓸 수 있습니다. 그사이 원인을 해결하면 저장도 할 수 있습니다.")
		} else {
			body(Plain, "계속할 수도 있습니다. 그사이 원인을 해결하면 저장할 수 있습니다.")
		}
		keys = []string{"Enter 계속 입력", "Esc 취소"}
	case dlgBase:
		body(Notice, "시작 방법을 바꾸면 2~6단계에 입력한 값이 모두 사라지고 새로 채워집니다.")
		body(Plain, "바꿀까요?  y = 바꾸기   n = 그대로 두기")
	case dlgRemove:
		if cur := m.current(); cur != nil {
			body(Notice, m.groupTitle(cur.group)+" 을(를) 삭제할까요?")
		}
		body(Plain, "y = 삭제 (이 묶음에 입력한 값이 사라집니다)   n = 그대로 두기")
	case dlgName:
		body(Plain, "뜻: 저장할 인프라 이름입니다. 나중에 목록에서 이 이름을 고릅니다. 영문, 숫자, _, - 만 쓰십시오. [필수]")
		body(Plain, "예: "+m.name.example)
		f.add(Plain, rule("이름", m.w))
		v, col := window(m.name.val, m.name.cur, 40)
		f.add(Focus, "> "+m.name.label+" "+need(&m.name)+" ["+v+"]")
		f.Row, f.Col = len(f.Lines), width("> "+m.name.label+" "+need(&m.name)+" [")+col+1
		notes(&f, &m.name, true, m.w)
		f.add(Plain, rule("미리보기", m.w))
		name := m.name.value()
		if name == "" {
			name = "<이름>"
		}
		lines := m.Draft(name).Lines()
		for _, l := range lines {
			if strings.HasPrefix(l, "infra.") && len(f.Lines) < m.h-6 {
				body(Dim, l)
			}
		}
		body(Dim, "이미 있는 인프라: "+strings.Join(m.names, ", "))
		keys = []string{"Enter 저장", "Backspace 지우기", "Esc 최종 확인으로", "Ctrl+C 취소"}
	case dlgOnce:
		body(Plain, "저장하지 않고 이번 작업에만 쓸까요?")
		body(Plain, "임시 설정은 작업이 끝나면 지워지고, 설정 파일은 바뀌지 않습니다.")
		body(Notice, "나중에 체크(-check)하려면 같은 값을 다시 입력해야 합니다.")
		keys[0] = "y 이번만 사용"
		keys[1] = "n 또는 Esc 최종 확인으로"
	case dlgSame:
		body(Error, "[오류] 저장하지 않았습니다. 인프라 "+m.text+" 와 URI, binddn, bindpw 가 모두 같습니다.")
		body(Plain, "이미 있는 인프라 "+m.text+" 를 쓰십시오 (Ctrl+C 로 나간 뒤 목록에서 선택). 같은 LDAP 값을 두 번 저장하면 체크 스크립트가 두 인프라를 구분할 수 없습니다.")
		body(Plain, "LDAP 값을 잘못 넣었다면 Esc 를 누르고 LDAP 단계에서 고치십시오.")
		if m.kind == KindFull {
			body(Plain, "이번 작업에만 쓸 값이라면 o 를 누르십시오. 저장하지 않으므로 다른 체크에는 영향이 없습니다.")
			keys = []string{"o 이번만 사용", "Esc 최종 확인으로", "Ctrl+C 취소"}
		} else {
			keys = []string{"Esc 최종 확인으로", "Ctrl+C 취소"}
		}
	case dlgStale:
		body(Error, "[오류] 아직 저장하지 않았습니다. 입력하는 동안 다른 사람이 설정 파일을 바꿨습니다.")
		for _, l := range strings.Split(m.text, "\n") {
			body(Plain, "- "+l)
		}
		f.add(Plain, "")
		body(Plain, "입력한 값은 그대로 있습니다. 바뀐 공통 순서와 다르게 입력한 순서는 이 인프라에만 저장됩니다. 최종 확인에서 다시 보고 저장하십시오.")
		keys = []string{"Enter 다시 확인", "Ctrl+C 취소"}
	case dlgFail:
		what := "저장"
		if m.once {
			what = "임시 설정 만들기"
		}
		body(Error, "[오류] "+what+"에 실패했습니다.")
		body(Plain, "이유: "+m.text)
		f.add(Plain, "")
		body(Plain, "설정 파일과 입력한 값은 그대로 있습니다. 원인을 해결한 뒤 r 을 누르면 다시 시도합니다.")
		if m.kind == KindFull {
			body(Plain, "r = 다시 시도   o = 이번만 사용   c = 취소")
			keys = []string{"r 다시 시도", "o 이번만 사용", "c 취소", "Esc 최종 확인으로"}
		} else {
			body(Plain, "r = 다시 시도   c = 취소")
			keys = []string{"r 다시 시도", "c 취소", "Esc 최종 확인으로"}
		}
	}
	m.finish(&f, m.foot(keys...))
	return f
}
