package tui

import (
	"fmt"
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
)

// Line 은 화면의 한 줄입니다.
type Line struct {
	Text  string
	Style Style
}

// Frame 은 화면 전체입니다. 커서 위치는 1부터이며, 0 이면 커서를 숨깁니다.
type Frame struct {
	Lines      []Line
	Row, Col   int
	pinned     int // 스크롤하지 않고 항상 보이는 앞쪽 줄 수
	focusStart int // 스크롤할 때 꼭 보여야 하는 줄의 범위
	focusEnd   int
}

func (f *Frame) add(style Style, text string) { f.Lines = append(f.Lines, Line{text, style}) }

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
		f.Lines[i].Text = cut(f.Lines[i].Text, m.w)
	}
	return f
}

// header 는 단계 번호가 있는 제목 줄입니다.
func (m *Model) header(f *Frame) {
	f.add(Title, fmt.Sprintf("LDAP 인프라 수동 입력   [%d/7] %s", m.step, stepNames[m.step]))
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

func (m *Model) startItems() []string {
	items := []string{"직접 입력 (빈칸에서 시작)"}
	for _, n := range m.names {
		in := m.cfg.Infras[n]
		items = append(items, fmt.Sprintf("%s   (DNS %s, 사이트 %s)", n, strings.Join(in.DNS, ", "), strings.Join(sortSites(in.SiteNames()), ", ")))
	}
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
	if fd.note != "" && fd.value() == "" {
		add(Notice, "    [확인] "+fd.note)
	}
	if fd.follow != "" && fd.value() == "" {
		add(Notice, "    [자동] "+fd.follow)
	}
	if fd.warn != "" {
		add(Notice, "    [주의] "+fd.warn)
	}
}

// fieldRows 는 입력칸 전체를 그립니다(스크롤하기 전).
func (m *Model) fieldRows() Frame {
	var f Frame
	slots := m.slots(m.step)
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
			v, _ := window(s.f.val, 0, m.w-32)
			f.add(style, strings.TrimRight(sign+pad(s.f.label, 8)+need(s.f)+" "+pad(s.f.mark(), 9)+v, " "))
		} else {
			const at = 2 + 15 + 7
			w := m.w - at - 2 - 10
			cur := 0
			if i == focus {
				cur = s.f.cur
			}
			v, col := window(s.f.val, cur, w)
			if len(s.f.val) == 0 && i != focus && s.f.follow != "" {
				v = cut(pad("(자동) 비우면 따라감", w), w)
			}
			f.add(style, sign+pad(s.f.label, 15)+need(s.f)+" ["+v+"] "+s.f.mark())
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

// ldapForm 은 2단계의 양식입니다. 칸 앞뒤의 고정된 부분(ldap://, /, uid=, 뒷부분)은 바꿀 수 없습니다.
//
//	URI ldap://[uri1]/ ldap://[uri2]/ ldap://[uri3]/
//	binddn uid=[binddn],<뒷부분>
//	bindpw [bindpw]
func (m *Model) ldapForm(f *Frame, focus int) {
	box := func(line string, i, w int) string {
		fd := &m.ldap[i]
		cur := 0
		if i == focus {
			cur = fd.cur
		}
		v, col := window(fd.val, cur, w)
		if i == 2 && len(fd.val) == 0 && i != focus {
			v = cut(pad("없으면 빈칸", w), w)
		}
		line += "["
		if i == focus {
			f.Row, f.Col = len(f.Lines)+1, width(line)+col+1
		}
		return line + v + "]"
	}
	w := (m.w - width("URI") - 3*width(" ldap://[]/")) / 3
	line := "URI"
	for i := 0; i < 3; i++ {
		line = box(line+" ldap://", i, w) + "/"
	}
	f.add(Plain, line)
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
	cur := m.current()
	switch {
	case cur != nil:
		fd := cur.f
		f.addWrap(Plain, "뜻: "+fd.label+" "+need(fd)+" - "+fd.help, "    ", m.w)
		f.addWrap(Plain, "예: "+fd.example, "    ", m.w)
	case m.step == stepVIP:
		f.addWrap(Plain, "뜻: 노드 중 일부가 다른 DNS/NTP 를 쓸 때만 IP 대역별로 지정합니다.", "    ", m.w)
		f.add(Plain, "예: 10.1.10.0/24 대역의 노드만 DNS 10.1.1.1 을 쓰는 경우")
	default:
		f.addWrap(Plain, "뜻: 노드가 있는 사이트마다 URI 순서와 appl 값을 지정합니다.", "    ", m.w)
		f.add(Plain, "예: MR, DSR-B, DSR-C, HPC")
	}

	keys := []string{"Enter/Tab 다음 칸(마지막 칸은 다음 단계)", "Shift-Tab 이전 칸", "방향키 이동", "Backspace 지우기", "Esc 이전 단계", "Ctrl+C 취소"}
	switch {
	case m.step == stepVIP && cur == nil:
		keys = []string{"Enter/Tab 다음 단계", "Ctrl+N 대역 추가", "Esc 이전 단계", "Ctrl+C 취소"}
	case m.step == stepVIP:
		keys = append(keys, "Ctrl+N 대역 추가", "Ctrl+D 대역 삭제", "PgUp/PgDn 대역 이동")
	case m.step == stepSite:
		keys = append(keys, "Ctrl+N 사이트 추가", "Ctrl+D 사이트 삭제", "Ctrl+F 빠진 사이트 모두 추가", "PgUp/PgDn 사이트 이동")
	}
	msg := m.msg
	if m.msg == "" && m.stepErr == "" {
		m.msg = m.hint()
	}
	foot := m.foot(keys...)
	m.msg = msg

	rows, preview := m.fieldRows(), m.preview()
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
	if n := len(m.slots(m.step)); n > 0 {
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
		ptitle += "  (일부만 표시, 전체는 7단계에서 확인)"
	}
	f.add(Plain, rule(ptitle, m.w))
	for _, l := range preview[:pn] {
		f.add(Dim, l)
	}
	m.finish(&f, foot)
	return f
}

// hint 는 다른 안내가 없을 때 보일 확인 사항입니다.
func (m *Model) hint() string {
	var out []string
	for _, s := range m.slots(m.step) {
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

// preview 는 지금 단계에서 완성될 설정입니다. 현재 칸과 관련된 줄을 먼저 보여줍니다.
func (m *Model) preview() []string {
	const p = "infra.<이름>."
	var want []string
	cur := m.current()
	var head []string
	switch m.step {
	case stepLDAP:
		want = []string{p + "uri", p + "bind"}
		if m.focus[stepLDAP] >= 3 {
			want = []string{p + "bind"}
		}
	case stepNet:
		want = []string{p + "dns", p + "ntp"}
	case stepVIP:
		if cur == nil {
			return []string{"VIP 설정 없음"}
		}
		want = []string{p + "vip." + m.vips[cur.group].name.value() + "."}
	case stepSite:
		if cur == nil {
			return []string{"사이트 없음"}
		}
		name := m.sites[cur.group].name.value()
		want = []string{"site." + name + ".", p + "site." + name + "."}
		d := m.Draft("<이름>")
		head = append(head, "최종 URI: "+finalURIs(d.Infra, name))
	}
	var out []string
	for _, l := range append(head, m.Draft("<이름>").Lines()...) {
		ok := strings.HasPrefix(l, "최종 URI: ")
		for _, w := range want {
			ok = ok || strings.HasPrefix(l, w)
		}
		if ok {
			out = append(out, wrap(l, m.w, "    ")...)
		}
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

func finalURIs(in config.Infra, site string) string {
	if list := in.URIList(site); len(list) > 0 {
		return strings.Join(list, " ")
	}
	return "(URI 순서를 입력하면 표시됩니다)"
}

// reviewLines 는 최종 확인에 보일 내용 전체입니다.
func (m *Model) reviewLines() []Line {
	var f Frame
	d := m.Draft("<이름>")
	in := d.Infra
	w := m.w
	f.add(Title, "[입력한 값]")
	var uris []string
	for _, k := range []string{"uri1", "uri2", "uri3"} {
		uris = append(uris, k+"="+in.URI[k])
	}
	f.addWrap(Plain, "URI     "+strings.Join(uris, " "), "        ", w)
	f.addWrap(Plain, "binddn  "+in.BindDN, "        ", w)
	f.addWrap(Plain, "bindpw  "+in.BindPW, "        ", w)
	f.addWrap(Plain, "DNS     "+strings.Join(in.DNS, ", "), "        ", w)
	f.addWrap(Plain, "NTP     "+strings.Join(in.NTP, ", ")+followMark(len(values(m.net[3:])) == 0, "DNS 값을 따름"), "        ", w)
	if len(in.VIPs) == 0 {
		f.add(Plain, "VIP     사용 안 함")
	}
	for i, v := range in.VIPs {
		f.addWrap(Plain, fmt.Sprintf("VIP     %s %s  DNS %s  NTP %s", v.Name, v.Net, strings.Join(v.DNS, ", "), strings.Join(v.NTP, ", "))+
			followMark(i < len(m.vips) && len(values(m.vips[i].ntp[:])) == 0, "DNS 값을 따름"), "        ", w)
	}
	f.addWrap(Plain, "기본 사이트  "+in.DefaultSite, "        ", w)
	if m.baseName() != "" {
		f.addWrap(Notice, "기준 인프라 "+m.baseName()+" 에서 가져온 값이 이 작업에 맞는지 꼭 확인하십시오.", "", w)
	}

	f.add(Title, "[사이트별 최종 URI 와 appl]")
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
		g := m.siteIndex(name)
		appl := "    /appl = " + s.Storage + ":" + s.Mountpoint + followMark(m.followed(g, siteMount), "첫 사이트 값")
		if s.WapplMount != "" {
			appl += "   /wappl = " + s.Storage + ":" + s.WapplMount + followMark(m.followed(g, siteWappl), "첫 사이트 값")
		}
		f.addWrap(Plain, appl, "         ", w)
		for h, o := range d.SiteList {
			if o != name && in.Sites[o].Storage == s.Storage {
				f.addWrap(Notice, fmt.Sprintf("    주의: 사이트 %s 와 storage 가 같습니다 (저장은 됨)", d.SiteList[h]), "         ", w)
				break
			}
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

	f.add(Title, "[설정 파일에 들어갈 줄]")
	for _, l := range d.Lines() {
		f.addWrap(Dim, l, "    ", w)
	}
	return f.Lines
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
	return g > 0 && m.sites[g].pick(which).value() == "" && m.sites[0].pick(which).value() != ""
}

const reviewAsk = "저장할까요?  y = 저장(이름 입력)   n = 저장하지 않고 이번만 사용"

// reviewFoot 은 최종 확인의 질문과 키입니다.
func (m *Model) reviewFoot() []Line {
	return append([]Line{{reviewAsk, Focus}}, m.foot("y 저장", "n 이번만 사용", "위/아래, PgUp/PgDn 내용 보기", "Esc 이전 단계", "Ctrl+C 취소")...)
}

func (m *Model) clampScroll() {
	max := len(m.reviewLines()) - (m.h - 4 - len(m.reviewFoot()))
	if m.scroll > max {
		m.scroll = max
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
}

func (m *Model) viewReview() Frame {
	var f Frame
	m.header(&f)
	f.add(Plain, "뜻: 아래 값을 모두 확인한 뒤 저장할지 고르십시오. [필수]")
	f.add(Plain, "예: 다음에도 쓸 인프라이면 y, 이번 작업에만 쓸 값이면 n")
	foot := m.reviewFoot()
	m.clampScroll()
	lines := m.reviewLines()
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
		body(Plain, "계속할 수도 있습니다. 마지막에 '이번만 사용'을 고르면 저장하지 않고 이번 작업에 쓸 수 있습니다. 그사이 원인을 해결하면 저장도 할 수 있습니다.")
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
		body(Plain, "LDAP 값을 잘못 넣었다면 Esc 를 누르고 2단계에서 고치십시오.")
		body(Plain, "이번 작업에만 쓸 값이라면 o 를 누르십시오. 저장하지 않으므로 다른 체크에는 영향이 없습니다.")
		keys = []string{"o 이번만 사용", "Esc 최종 확인으로", "Ctrl+C 취소"}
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
		body(Plain, "r = 다시 시도   o = 이번만 사용   c = 취소")
		keys = []string{"r 다시 시도", "o 이번만 사용", "c 취소", "Esc 최종 확인으로"}
	}
	m.finish(&f, m.foot(keys...))
	return f
}
