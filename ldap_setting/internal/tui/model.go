// Package tui 는 새 인프라를 입력하는 7단계 화면입니다.
//
// 상태(Model)와 그리기(Model.View)는 터미널 없이 시험할 수 있게 순수 함수로 두고,
// 터미널 처리는 Run 에만 있습니다.
package tui

import (
	"errors"
	"fmt"
	"strings"

	"ldap-automation/internal/config"
)

// 화면의 최소 크기입니다.
const (
	minWidth  = 80
	minHeight = 24
)

// maxValue 는 값 하나의 최대 글자 수입니다.
const maxValue = 512

const (
	stepStart = 1 + iota
	stepLDAP
	stepNet
	stepVIP
	stepSite
	stepDefault
	stepReview
)

var stepNames = []string{"", "시작 방법", "LDAP", "기본 DNS/NTP", "VIP", "사이트", "기본 사이트", "최종 확인"}

// field 는 입력칸 하나입니다.
type field struct {
	label    string
	help     string
	example  string
	required bool
	check    func(string) string

	val []rune
	cur int

	origin string // 미리 채운 값의 출처(기준값, 공통값)
	orig   string // 미리 채운 값
	note   string // 기준 인프라의 값을 이 양식에 옮길 수 없을 때의 안내
	ack    bool   // note 를 확인하지 않은 선택 칸: 비워 두려면 Enter 를 한 번 더 눌러야 함
	err    string
	follow string // 비워 두면 자동으로 쓸 값의 안내(refresh 가 채움). 비어 있으면 따라갈 값이 없음
	warn   string // 저장은 막지 않는 주의(refresh 가 채움)
}

func (f *field) value() string { return string(f.val) }

func (f *field) set(s string) {
	f.val = []rune(s)
	f.cur = len(f.val)
	f.err = ""
}

// prefill 은 값을 미리 채우고 출처를 표시합니다.
func (f *field) prefill(s, origin string) {
	f.set(s)
	if s != "" {
		f.origin, f.orig = origin, s
	}
}

func (f *field) mark() string {
	switch {
	case f.origin == "":
		return ""
	case f.value() == f.orig:
		return "<" + f.origin + ">"
	}
	return "<수정함>"
}

func (f *field) insert(s string) string {
	rs := []rune(s)
	if len(f.val)+len(rs) > maxValue {
		return fmt.Sprintf("값이 너무 길어 입력하지 않았습니다 (최대 %d자)", maxValue)
	}
	f.val = append(f.val[:f.cur:f.cur], append(rs, f.val[f.cur:]...)...)
	f.cur += len(rs)
	f.err = ""
	return ""
}

func (f *field) remove(at int) bool {
	if at < 0 || at >= len(f.val) {
		return false
	}
	f.val = append(f.val[:at:at], f.val[at+1:]...)
	f.cur = at
	f.err = ""
	return true
}

type vipForm struct {
	name, net field
	dns, ntp  [3]field
}

type siteForm struct {
	name, order, common        field
	storage, mountpoint, wappl field

	own  bool   // 기준 인프라에 전용 순서가 있던 사이트
	auto string // 마지막으로 자동으로 채운 공통 순서
}

// 화면을 대신하는 확인 창입니다.
type dialog int

const (
	dlgNone   dialog = iota
	dlgNotice        // 시작 전: 저장할 수 없다는 안내
	dlgBase          // 기준 인프라를 바꾸면 입력한 값이 바뀜
	dlgRemove        // VIP 대역이나 사이트 삭제
	dlgName          // 저장할 이름
	dlgOnce          // 이번만 사용
	dlgSame          // LDAP 값이 같은 인프라가 있음
	dlgStale         // 다른 사람이 설정을 바꿈
	dlgFail          // 저장하지 못함
)

// Action 은 Update 뒤에 Run 이 할 일입니다.
type Action int

const (
	ActNone Action = iota
	ActSave
	ActOnce
	ActCancel
)

// Model 은 화면 상태 전체입니다.
type Model struct {
	cfg     *config.Config
	names   []string // 기준으로 고를 수 있는 인프라
	w, h    int
	step    int
	dlg     dialog
	cancel  bool   // 취소 확인 중
	text    string // 확인 창에 보일 내용
	msg     string // 화면 아래에 보일 안내
	stepErr string // 칸과 상관없는 오류

	choice int // 1단계에서 고른 줄(0 은 직접 입력)
	base   int // 값을 채운 줄. 아직 없으면 -1
	edited bool

	ldap  [5]field
	net   [6]field
	vips  []*vipForm
	sites []*siteForm

	focus       map[int]int // 단계별 현재 칸
	defaultName string      // 6단계에서 고른 사이트
	fromBase    string      // 기준 인프라의 기본 사이트
	scroll      int         // 7단계 스크롤
	name        field
	once        bool // 실패한 작업이 '이번만 사용' 이었는지
	draft       config.Draft
}

// New 는 첫 화면을 만듭니다. saveProblem 이 있으면(저장할 수 없는 이유) 입력하기 전에 알립니다.
func New(cfg *config.Config, saveProblem string) *Model {
	m := &Model{cfg: cfg, names: cfg.InfraNames(), w: minWidth, h: minHeight, step: stepStart, base: -1, focus: map[int]int{}}
	m.name = field{label: "인프라 이름", required: true, check: config.CheckName, example: "new1"}
	if len(m.names) > 0 {
		m.choice = 1
	}
	if saveProblem != "" {
		m.dlg, m.text = dlgNotice, saveProblem
	}
	return m
}

// SetSize 는 터미널 크기를 알립니다.
func (m *Model) SetSize(w, h int) {
	if w <= 0 || h <= 0 {
		w, h = minWidth, minHeight
	}
	m.w, m.h = w, h
}

func (m *Model) tooSmall() bool { return m.w < minWidth || m.h < minHeight }

const (
	helpURI  = "앞의 ldap:// 와 뒤의 / 는 자동으로 붙습니다. 호스트명이나 IP 를 넣고, 필요하면 :포트를 붙이십시오."
	exOrder  = "uri1,uri2,uri3"
	helpList = "1번부터 차례로 넣으십시오. 중간 칸은 비울 수 없습니다."
)

func dnsFields(what string) [3]field {
	var out [3]field
	for i := range out {
		out[i] = field{label: fmt.Sprintf("DNS %d", i+1), required: i == 0, check: config.CheckIP,
			help: what + " DNS 서버의 IP 입니다. " + helpList, example: fmt.Sprintf("10.0.1.%d", i+1)}
	}
	return out
}

func ntpFields(what string) [3]field {
	var out [3]field
	for i := range out {
		out[i] = field{label: fmt.Sprintf("NTP %d", i+1), check: config.CheckHost,
			help: what + " NTP(시각 동기화) 서버의 IP 또는 호스트명입니다. 모두 비우면 DNS 값을 그대로 씁니다. " + helpList, example: fmt.Sprintf("10.0.2.%d 또는 ntp%d.example.com", i+1, i+1)}
	}
	return out
}

func fill3(dst []field, vals []string, origin string) {
	for i, v := range vals {
		if i < len(dst) {
			dst[i].prefill(v, origin)
		}
	}
}

// begin 은 1단계에서 고른 방법으로 모든 칸을 새로 채웁니다.
func (m *Model) begin() {
	m.base, m.edited = m.choice, false
	m.focus = map[int]int{}
	m.vips, m.sites, m.defaultName, m.fromBase = nil, nil, "", ""

	m.ldap = [5]field{
		{label: "uri1", required: true, help: "첫 번째 LDAP 서버입니다. " + helpURI, example: "10.0.0.11 또는 ldap1.example.com:389"},
		{label: "uri2", required: true, help: "두 번째 LDAP 서버입니다. " + helpURI, example: "10.0.0.12"},
		{label: "uri3", help: "세 번째 LDAP 서버입니다. 없으면 비워 두십시오(NONE 으로 저장). " + helpURI, example: "10.0.0.13 또는 빈칸"},
		{label: "binddn", required: true, check: config.CheckUID, help: "LDAP 에 접속할 계정 이름입니다. 앞의 uid= 와 뒷부분은 자동으로 붙습니다.", example: "svc"},
		{label: "bindpw", required: true, check: config.CheckBindPW, help: "위 계정의 비밀번호입니다. 화면에 그대로 보이니 주위를 확인하십시오. 앞뒤에는 공백을 쓸 수 없습니다.", example: "CHANGE_ME (실제 비밀번호를 입력)"},
	}
	for i := 0; i < 3; i++ {
		m.ldap[i].check = config.CheckURIHost
	}
	dns, ntp := dnsFields("VIP 대역에 속하지 않는 노드가 쓸"), ntpFields("VIP 대역에 속하지 않는 노드가 쓸")
	copy(m.net[:3], dns[:])
	copy(m.net[3:], ntp[:])

	if m.base == 0 {
		names := m.cfg.CommonSites()
		if len(names) == 0 {
			names = config.StandardSites
		}
		for _, n := range names {
			m.addSite(n)
		}
		return
	}
	in := m.cfg.Infras[m.baseName()]
	for i, key := range []string{"uri1", "uri2", "uri3"} {
		v := in.URI[key]
		host, ok1 := strings.CutPrefix(v, "ldap://")
		host, ok2 := strings.CutSuffix(host, "/")
		switch {
		case v == "" || v == "NONE":
		case ok1 && ok2 && config.CheckURIHost(host) == "":
			m.ldap[i].prefill(host, "기준값")
		default:
			m.notMoved(&m.ldap[i], v, "ldap://서버/")
		}
	}
	uid, ok1 := strings.CutPrefix(in.BindDN, "uid=")
	uid, ok2 := strings.CutSuffix(uid, ","+m.cfg.BindDNSuffix)
	if ok1 && ok2 && uid != "" && config.CheckUID(uid) == "" {
		m.ldap[3].prefill(uid, "기준값")
	} else {
		m.notMoved(&m.ldap[3], in.BindDN, "uid=계정,"+m.cfg.BindDNSuffix)
	}
	m.ldap[4].prefill(in.BindPW, "기준값")
	fill3(m.net[:3], in.DNS, "기준값")
	fill3(m.net[3:], in.NTP, "기준값")
	for _, v := range in.VIPs {
		f := newVIP()
		f.name.prefill(v.Name, "기준값")
		f.net.prefill(v.Net.String(), "기준값")
		fill3(f.dns[:], v.DNS, "기준값")
		fill3(f.ntp[:], v.NTP, "기준값")
		m.vips = append(m.vips, f)
	}
	for _, name := range sortSites(in.SiteNames()) {
		s := in.Sites[name]
		f := m.addSite(name)
		f.name.prefill(name, "기준값")
		f.storage.prefill(s.Storage, "기준값")
		f.mountpoint.prefill(s.Mountpoint, "기준값")
		f.wappl.prefill(s.WapplMount, "기준값")
		if own := m.cfg.OwnOrder(in.Name, name); len(own) > 0 {
			f.own, f.auto = true, ""
			f.order.prefill(strings.Join(own, ","), "기준값")
		}
	}
	m.fromBase = m.cfg.DefaultSiteFor(in, "")
	m.defaultName = m.fromBase
}

// notMoved 는 이 양식에 맞지 않는 기준값을 칸에 넣지 않고 원래 값과 이유를 알립니다.
// 형식을 바꿔 넣으면 값이 조용히 달라지기 때문입니다.
func (m *Model) notMoved(f *field, value, form string) {
	f.note = fmt.Sprintf("가져오지 않음: %s (%s 형식이 아닌 기준값입니다. 값을 직접 입력하십시오)", value, form)
	f.ack = !f.required
}

func (m *Model) baseName() string {
	if m.base <= 0 {
		return ""
	}
	return m.names[m.base-1]
}

// sortSites 는 실제 사이트 이름(MR, DSR-B, DSR-C, HPC)을 앞에 둡니다.
func sortSites(names []string) []string {
	var out []string
	for _, std := range config.StandardSites {
		for _, n := range names {
			if n == std {
				out = append(out, n)
			}
		}
	}
	for _, n := range names {
		if !contains(config.StandardSites, n) {
			out = append(out, n)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func newVIP() *vipForm {
	return &vipForm{
		name: field{label: "VIP 이름", required: true, check: config.CheckVIPName, help: "이 IP 대역을 구분할 이름입니다. 영문, 숫자, _, - 만 쓰십시오.", example: "vip1"},
		net: field{label: "대역(CIDR)", required: true, help: "IP 가 이 대역에 속한 노드는 기본값 대신 아래 DNS/NTP 를 씁니다.", example: "10.1.10.0/24",
			check: func(s string) string { _, msg := config.ParseVIPNet(s); return msg }},
		dns: dnsFields("이 대역의 노드가 쓸"),
		ntp: ntpFields("이 대역의 노드가 쓸"),
	}
}

func (m *Model) addVIP() {
	f := newVIP()
	for i := 1; ; i++ {
		name, used := fmt.Sprintf("vip%d", i), false
		for _, v := range m.vips {
			used = used || v.name.value() == name
		}
		if !used {
			f.name.set(name)
			break
		}
	}
	m.vips = append(m.vips, f)
}

func (m *Model) addSite(name string) *siteForm {
	f := &siteForm{
		name:       field{label: "사이트 이름", required: true, check: config.CheckName, help: "자산현황(assets.txt)의 사이트 이름과 대소문자까지 같아야 합니다.", example: "MR, DSR-B, DSR-C, HPC 중 하나"},
		common:     field{label: "공통 URI 순서", required: true, help: "이 사이트의 공통 순서가 비어 있습니다. 다른 인프라도 쓸 값으로 저장합니다. 위의 URI 순서와 따로 저장합니다.", example: exOrder},
		storage:    field{label: "storage", required: true, check: config.CheckStorage, help: "/appl 을 제공하는 스토리지 이름입니다. 사이트마다 다르게 쓰는 것을 권합니다(같아도 저장은 됩니다).", example: "stor-" + strings.ToLower(exampleSite(name))},
		mountpoint: field{label: "mountpoint", required: true, check: config.CheckMount, help: "/appl 에 연결할 스토리지의 경로입니다. 두 번째 사이트부터는 비우면 첫 사이트 값을 씁니다.", example: "/appl_mr"},
		wappl:      field{label: "wappl_mount", check: config.CheckMount, help: "/wappl 에 연결할 스토리지의 경로입니다. /wappl 을 쓰지 않으면 비워 두십시오. 두 번째 사이트부터는 비우면 첫 사이트 값을 씁니다.", example: "/wappl_mr 또는 빈칸"},
	}
	f.order = field{label: "URI 순서", required: true, example: exOrder}
	f.name.set(name)
	m.sites = append(m.sites, f)
	m.syncOrder(f)
	return f
}

func exampleSite(name string) string {
	if name == "" {
		return "mr"
	}
	return name
}

func (m *Model) commonOrder(site string) string { return strings.Join(m.cfg.SiteOrders[site], ",") }

// syncOrder 는 사이트 이름에 맞는 공통 순서를 채웁니다. 사용자가 고친 순서와 기준 인프라의 전용 순서는 그대로 둡니다.
func (m *Model) syncOrder(f *siteForm) {
	if f.own || f.order.value() != f.auto {
		return
	}
	f.auto = m.commonOrder(f.name.value())
	f.order.origin, f.order.orig = "", ""
	f.order.prefill(f.auto, "공통값")
}

// needsCommon 은 전용 순서와 별도로 비어 있는 공통 순서도 입력받아야 하는지 봅니다.
func (m *Model) needsCommon(f *siteForm) bool {
	return f.own && m.commonOrder(f.name.value()) == ""
}

func (m *Model) orderHelp(f *siteForm) string {
	const all = " uri3 이 없어도 uri3 까지 적어 두면 다른 인프라에도 쓸 수 있습니다."
	switch {
	case f.own:
		return "LDAP 서버에 접속할 순서입니다. 기준 인프라의 전용 순서라 이 인프라에만 저장합니다. 값이 있는 URI 를 모두 쓰십시오."
	case m.commonOrder(f.name.value()) == "":
		return "LDAP 서버에 접속할 순서입니다. 비어 있던 공통 순서로 저장해 모든 인프라가 함께 씁니다." + all
	}
	return "LDAP 서버에 접속할 순서입니다. 공통 순서를 고치면 이 인프라에만 저장합니다. 값이 있는 URI 를 모두 쓰십시오."
}

// slot 은 화면에 나오는 입력칸과 그 칸이 속한 묶음(VIP 대역, 사이트)입니다.
type slot struct {
	f     *field
	group int
}

// slots 는 지금 단계의 입력칸을 순서대로 돌려줍니다.
func (m *Model) slots(step int) []slot {
	m.refreshAuto()
	var out []slot
	add := func(g int, fs ...*field) {
		for _, f := range fs {
			out = append(out, slot{f, g})
		}
	}
	switch step {
	case stepLDAP:
		for i := range m.ldap {
			add(0, &m.ldap[i])
		}
	case stepNet:
		for i := range m.net {
			add(0, &m.net[i])
		}
	case stepVIP:
		for g, v := range m.vips {
			add(g, &v.name, &v.net, &v.dns[0], &v.dns[1], &v.dns[2], &v.ntp[0], &v.ntp[1], &v.ntp[2])
		}
	case stepSite:
		for g, s := range m.sites {
			s.order.help = m.orderHelp(s)
			add(g, &s.name, &s.order)
			if m.needsCommon(s) {
				add(g, &s.common)
			}
			add(g, &s.storage, &s.mountpoint, &s.wappl)
		}
	}
	return out
}

// current 는 지금 입력하는 칸입니다. 칸이 없으면 nil 입니다.
func (m *Model) current() *slot {
	s := m.slots(m.step)
	if len(s) == 0 {
		return nil
	}
	if m.focus[m.step] >= len(s) {
		m.focus[m.step] = len(s) - 1
	}
	return &s[m.focus[m.step]]
}

// validate 는 한 칸을 검사하고 이유를 칸에 남깁니다.
func (m *Model) validate(step int, s slot) bool {
	f, v := s.f, s.f.value()
	f.err = ""
	switch {
	case v == "" && f.required:
		f.err = "값이 필요합니다"
	case v == "" && f.ack:
		f.ack = false
		f.err = "기준 인프라에는 값이 있었습니다. 비워 두려면 Enter 를 한 번 더 누르십시오"
	case v != "" && f.check != nil:
		f.err = f.check(v)
	}
	if f.err == "" && v != "" {
		f.err = m.validateWith(step, s)
	}
	return f.err == ""
}

// validateWith 는 다른 칸과 함께 봐야 하는 검사입니다.
func (m *Model) validateWith(step int, s slot) string {
	gap := func(list []field) string {
		for i := 1; i < len(list); i++ {
			if s.f == &list[i] && list[i-1].value() == "" {
				return list[i-1].label + " 칸이 비어 있습니다. 앞 칸부터 채우십시오"
			}
		}
		return ""
	}
	v := s.f.value()
	switch step {
	case stepNet:
		return gap(m.net[:3]) + gap(m.net[3:])
	case stepVIP:
		me := m.vips[s.group]
		for g, o := range m.vips {
			if g == s.group {
				continue
			}
			if s.f == &me.name && o.name.value() == v {
				return "다른 대역과 이름이 같습니다. 대역마다 다른 이름을 쓰십시오"
			}
			if s.f == &me.net {
				a, _ := config.ParseVIPNet(v)
				if b, msg := config.ParseVIPNet(o.net.value()); msg == "" && a.Overlaps(b) {
					return fmt.Sprintf("%s 의 대역 %s 과 겹칩니다", o.name.value(), b)
				}
			}
		}
		return gap(me.dns[:]) + gap(me.ntp[:])
	case stepSite:
		me := m.sites[s.group]
		for g, o := range m.sites {
			if g != s.group && s.f == &me.name && o.name.value() == v {
				return "다른 사이트와 이름이 같습니다"
			}
		}
		if s.f == &me.order || s.f == &me.common {
			return config.CheckOrder(config.ParseOrder(v), config.Infra{URI: m.uris()})
		}
	}
	return ""
}

func (m *Model) uris() map[string]string {
	out := map[string]string{}
	for i, key := range []string{"uri1", "uri2", "uri3"} {
		if v := m.ldap[i].value(); v != "" {
			out[key] = "ldap://" + v + "/"
		} else if key == "uri3" {
			out[key] = "NONE"
		}
	}
	return out
}

// validStep 은 한 단계의 모든 칸을 검사하고, 틀린 칸이 있으면 첫 번째 틀린 칸으로 옮깁니다.
func (m *Model) validStep(step int) bool {
	bad := -1
	for i, s := range m.slots(step) {
		if !m.validate(step, s) && bad < 0 {
			bad = i
		}
	}
	if bad >= 0 {
		m.focus[step] = bad
		return false
	}
	if step == stepSite && len(m.sites) == 0 {
		m.stepErr = "사이트가 1개 이상 필요합니다. Ctrl+N 으로 추가하십시오"
		return false
	}
	if step == stepDefault && !contains(m.siteNames(), m.defaultName) {
		m.stepErr = "기본 사이트를 고르십시오"
		return false
	}
	return true
}

func (m *Model) siteNames() []string {
	var out []string
	for _, s := range m.sites {
		out = append(out, s.name.value())
	}
	return out
}

// ntpOr 는 NTP 칸이 모두 비어 있으면 DNS 값을 그대로 돌려줍니다(대부분 DNS 와 NTP 서버가 같음).
func ntpOr(dns, ntp []field) []string {
	if v := values(ntp); len(v) > 0 {
		return v
	}
	return values(dns)
}

// 첫 사이트 값을 따라갈 수 있는 칸입니다.
const (
	siteMount = iota
	siteWappl
)

func (s *siteForm) pick(which int) *field {
	if which == siteMount {
		return &s.mountpoint
	}
	return &s.wappl
}

// siteValue 는 사이트 g 의 mountpoint 또는 wappl_mount 입니다. 두 번째 사이트부터는 비어 있으면 첫 사이트 값을 씁니다.
func (m *Model) siteValue(g, which int) string {
	if v := m.sites[g].pick(which).value(); v != "" || g == 0 {
		return v
	}
	return m.sites[0].pick(which).value()
}

// refreshAuto 는 비워 두면 따라갈 값(follow), 저장을 막지 않는 주의(warn), 따라갈 값이 있어 필수가 아닌 칸을 다시 계산합니다.
func (m *Model) refreshAuto() {
	ntp := func(dns, ntp []field) {
		ntp[0].follow = ""
		if d := values(dns); len(d) > 0 {
			ntp[0].follow = "NTP 를 모두 비우면 DNS 값을 그대로 씁니다: " + strings.Join(d, ", ")
		}
	}
	ntp(m.net[:3], m.net[3:])
	for _, v := range m.vips {
		ntp(v.dns[:], v.ntp[:])
	}
	for g, s := range m.sites {
		for _, which := range []int{siteMount, siteWappl} {
			f := s.pick(which)
			f.follow = ""
			if g > 0 {
				if v := m.sites[0].pick(which).value(); v != "" {
					f.follow = fmt.Sprintf("비우면 첫 사이트 %s 의 값을 씁니다: %s", m.sites[0].name.value(), v)
				}
			}
		}
		s.mountpoint.required = s.mountpoint.follow == ""
		s.storage.warn = ""
		for h, o := range m.sites {
			if h != g && s.storage.value() != "" && o.storage.value() == s.storage.value() {
				s.storage.warn = fmt.Sprintf("사이트 %s 와 storage 가 같습니다. 저장은 되지만, 체크는 storage 가 같은 사이트를 mountpoint 와 URI 순서로 구분합니다", o.name.value())
				break
			}
		}
	}
}

func values(list []field) []string {
	var out []string
	for _, f := range list {
		if v := f.value(); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Draft 는 지금까지 입력한 값으로 새 인프라를 만듭니다. 미리보기와 저장이 같이 씁니다.
func (m *Model) Draft(name string) config.Draft {
	d := config.Draft{
		Infra: config.Infra{
			Name: name, DNS: values(m.net[:3]), NTP: ntpOr(m.net[:3], m.net[3:]), URI: m.uris(),
			BindDN: "uid=" + m.ldap[3].value() + "," + m.cfg.BindDNSuffix, BindPW: m.ldap[4].value(),
			Sites: map[string]config.Site{}, DefaultSite: m.defaultName,
			Templates: m.cfg.TemplatesFor(m.baseName(), name),
		},
		SiteList: m.siteNames(),
		Own:      map[string]bool{}, Common: map[string][]string{}, Base: m.baseName(),
	}
	for _, v := range m.vips {
		net, _ := config.ParseVIPNet(v.net.value())
		d.Infra.VIPs = append(d.Infra.VIPs, config.VIP{Name: v.name.value(), Net: net, DNS: values(v.dns[:]), NTP: ntpOr(v.dns[:], v.ntp[:])})
	}
	for g, s := range m.sites {
		n, order := s.name.value(), config.ParseOrder(s.order.value())
		d.Infra.Sites[n] = config.Site{Name: n, URIOrder: order, Storage: s.storage.value(),
			Mountpoint: m.siteValue(g, siteMount), WapplMount: m.siteValue(g, siteWappl)}
		common := m.commonOrder(n)
		switch {
		case s.own:
			d.Own[n] = true
			if common == "" {
				d.Common[n] = config.ParseOrder(s.common.value())
			}
		case common == "":
			d.Common[n] = order
		case strings.Join(order, ",") != common:
			d.Own[n] = true
		}
	}
	return d
}

// onceName 은 이번만 사용할 때 쓰는, 설정에 없는 이름입니다.
func (m *Model) onceName() string {
	name := "manual"
	for i := 2; ; i++ {
		if _, dup := m.cfg.Infras[name]; !dup {
			return name
		}
		name = fmt.Sprintf("manual%d", i)
	}
}

// review 는 모든 단계를 다시 검사하고 최종 확인으로 갑니다. 틀린 곳이 있으면 그 단계로 갑니다.
func (m *Model) review() {
	for step := stepLDAP; step <= stepDefault; step++ {
		if !m.validStep(step) {
			m.step = step
			return
		}
	}
	if err := m.Draft(m.onceName()).Check(m.cfg); err != nil {
		m.step, m.stepErr = stepDefault, "설정 검사: "+err.Error()
		return
	}
	m.step, m.scroll = stepReview, 0
}

func (m *Model) nextStep() {
	switch m.step {
	case stepStart:
		if m.base != m.choice {
			if m.base >= 0 && m.edited {
				m.dlg = dlgBase
				return
			}
			m.begin()
		}
		m.step = stepLDAP
	case stepDefault:
		m.review()
	default:
		if !m.validStep(m.step) {
			return
		}
		m.step++
		if m.step == stepDefault && !contains(m.siteNames(), m.defaultName) {
			m.defaultName = m.sites[0].name.value()
		}
	}
}

// Update 는 키 하나를 처리합니다.
func (m *Model) Update(ev Event) Action {
	if ev.Key == KeyRedraw {
		return ActNone
	}
	m.msg, m.stepErr = "", ""
	if ev.Key == KeyReject {
		m.msg = ev.Text
		return ActNone
	}
	key := ""
	if ev.Key == KeyText && len([]rune(ev.Text)) == 1 { // 한꺼번에 들어온 글자로는 확인하지 않습니다.
		key = strings.ToLower(ev.Text)
	}
	if m.cancel {
		switch {
		case key == "y" || ev.Key == KeyCtrlC:
			return ActCancel
		case key == "n" || ev.Key == KeyEsc:
			m.cancel = false
		default:
			m.msg = "y 또는 n 을 누르십시오 (한글이 입력되면 한/영 키를 누르십시오)"
		}
		return ActNone
	}
	if ev.Key == KeyCtrlC {
		m.cancel = true
		return ActNone
	}
	if m.tooSmall() {
		return ActNone
	}
	if ev.Key == KeyControl {
		m.msg = "쓰지 않는 키입니다. 그만두려면 Ctrl+C 를 누르십시오"
		return ActNone
	}
	if m.dlg != dlgNone {
		return m.updateDialog(ev, key)
	}
	if ev.Key == KeyEsc {
		if m.step == stepStart {
			m.cancel = true
		} else {
			m.step--
		}
		return ActNone
	}
	switch m.step {
	case stepStart:
		m.choice = m.move(ev, m.choice, len(m.names)+1)
	case stepDefault:
		names, at := m.siteNames(), 0
		for i, n := range names {
			if n == m.defaultName {
				at = i
			}
		}
		m.defaultName = names[at]
		if at = m.move(ev, at, len(names)); m.step == stepDefault {
			m.defaultName = names[at]
		}
	case stepReview:
		m.updateReview(ev, key)
	default:
		m.updateForm(ev)
	}
	return ActNone
}

// move 는 목록에서 고르는 화면의 키를 처리하고 새 위치를 돌려줍니다.
func (m *Model) move(ev Event, at, n int) int {
	switch ev.Key {
	case KeyUp, KeyShiftTab:
		at--
	case KeyDown:
		at++
	case KeyPgUp:
		at -= 5
	case KeyPgDn:
		at += 5
	case KeyHome:
		at = 0
	case KeyEnd:
		at = n - 1
	case KeyEnter, KeyTab:
		m.nextStep()
	default:
		m.msg = "위/아래 방향키로 고르고 Enter 를 누르십시오"
	}
	if at < 0 {
		return 0
	}
	if at >= n {
		return n - 1
	}
	return at
}

func (m *Model) updateReview(ev Event, key string) {
	switch {
	case key == "y":
		m.draft = m.Draft(m.onceName())
		if same := m.cfg.SameLDAP(m.draft.Infra); same != "" {
			m.dlg, m.text = dlgSame, same
			return
		}
		m.dlg = dlgName
	case key == "n":
		m.dlg = dlgOnce
	case ev.Key == KeyUp:
		m.scroll--
	case ev.Key == KeyDown:
		m.scroll++
	case ev.Key == KeyPgUp:
		m.scroll -= 10
	case ev.Key == KeyPgDn:
		m.scroll += 10
	case ev.Key == KeyHome:
		m.scroll = 0
	case ev.Key == KeyEnd:
		m.scroll = 1 << 20
	default:
		m.msg = "y(저장) 또는 n(이번만 사용)을 누르십시오 (한글이 입력되면 한/영 키를 누르십시오)"
	}
	m.clampScroll()
}

// editText 는 칸 안의 편집 키를 처리합니다. 처리하지 않는 키이면 false 입니다.
func (m *Model) editText(f *field, ev Event) bool {
	switch ev.Key {
	case KeyText, KeyPaste:
		if msg := config.CheckText(ev.Text); msg != "" {
			m.msg = msg + ". 이번에 들어온 내용은 입력하지 않았습니다"
			if ev.Key == KeyPaste {
				m.msg = "붙여넣기를 입력하지 않았습니다: " + msg + ". 값 한 개만 한 줄로 복사하십시오"
			}
			return true
		}
		m.msg = f.insert(ev.Text)
		m.edited = true
	case KeyBackspace:
		m.edited = f.remove(f.cur-1) || m.edited
	case KeyDelete:
		m.edited = f.remove(f.cur) || m.edited
	case KeyLeft:
		if f.cur > 0 {
			f.cur--
		}
	case KeyRight:
		if f.cur < len(f.val) {
			f.cur++
		}
	case KeyHome:
		f.cur = 0
	case KeyEnd:
		f.cur = len(f.val)
	default:
		return false
	}
	return true
}

func (m *Model) updateForm(ev Event) {
	cur := m.current()
	switch {
	case ev.Key == KeyAdd && m.step == stepVIP:
		m.addVIP()
		m.focusGroup(len(m.vips) - 1)
		m.edited = true
		return
	case ev.Key == KeyAdd && m.step == stepSite:
		m.addSite("")
		m.focusGroup(len(m.sites) - 1)
		m.edited = true
		return
	case ev.Key == KeyFill && m.step == stepSite:
		m.fillSites()
		return
	case ev.Key == KeyRemove && cur != nil && (m.step == stepVIP || m.step == stepSite):
		m.dlg = dlgRemove
		return
	}
	if cur == nil {
		if ev.Key == KeyEnter || ev.Key == KeyTab {
			m.nextStep()
		}
		return
	}
	if m.editText(cur.f, ev) {
		if m.step == stepSite && cur.f == &m.sites[cur.group].name {
			m.syncOrder(m.sites[cur.group])
		}
		return
	}
	last := len(m.slots(m.step)) - 1
	switch ev.Key {
	case KeyEnter, KeyTab:
		if !m.validate(m.step, *cur) {
			return
		}
		if m.focus[m.step] == last {
			m.nextStep()
		} else {
			m.focus[m.step]++
		}
	case KeyUp, KeyShiftTab:
		if m.focus[m.step] > 0 {
			m.focus[m.step]--
		}
	case KeyDown:
		if m.focus[m.step] < last {
			m.focus[m.step]++
		}
	case KeyPgUp, KeyPgDn:
		g := cur.group - 1
		if ev.Key == KeyPgDn {
			g = cur.group + 1
		}
		m.focusGroup(g)
	default:
		m.msg = "이 단계에서는 쓰지 않는 키입니다"
	}
}

func (m *Model) focusGroup(g int) {
	for i, s := range m.slots(m.step) {
		if s.group == g {
			m.focus[m.step] = i
			return
		}
	}
}

// fillSites 는 빠진 사이트(MR, DSR-B, DSR-C, HPC 와 공통 순서에 있는 이름)를 한꺼번에 추가합니다.
func (m *Model) fillSites() {
	var added []string
	for _, n := range append(append([]string{}, config.StandardSites...), m.cfg.CommonSites()...) {
		if !contains(m.siteNames(), n) {
			m.addSite(n)
			added = append(added, n)
		}
	}
	if len(added) == 0 {
		m.msg = "빠진 사이트가 없습니다"
		return
	}
	m.edited = true
	m.focusGroup(len(m.sites) - len(added))
	m.msg = "추가한 사이트: " + strings.Join(added, ", ") + ". 쓰지 않는 사이트는 Ctrl+D 로 삭제하십시오"
}

func (m *Model) updateDialog(ev Event, key string) Action {
	const ask = "화면에 나온 키를 누르십시오 (한글이 입력되면 한/영 키를 누르십시오)"
	dlg := m.dlg
	if dlg == dlgName {
		switch {
		case ev.Key == KeyEsc:
			m.dlg = dlgNone
		case ev.Key == KeyEnter:
			if !m.validate(0, slot{f: &m.name}) {
				return ActNone
			}
			return m.startSave()
		case !m.editText(&m.name, ev):
			m.msg = "이름을 입력하고 Enter 를 누르십시오"
		}
		return ActNone
	}
	if ev.Key == KeyEsc {
		m.dlg = dlgNone
		if dlg == dlgNotice {
			m.dlg, m.cancel = dlgNotice, true
		}
		return ActNone
	}
	switch {
	case (dlg == dlgNotice || dlg == dlgStale) && ev.Key == KeyEnter:
		m.dlg = dlgNone
	case dlg == dlgBase && key == "y":
		m.dlg = dlgNone
		m.begin()
		m.step = stepLDAP
	case dlg == dlgRemove && key == "y":
		m.dlg = dlgNone
		m.removeGroup()
	case (dlg == dlgBase || dlg == dlgRemove) && key == "n":
		m.dlg = dlgNone
	case dlg == dlgOnce && key == "y", (dlg == dlgSame || dlg == dlgFail) && key == "o":
		m.once = true
		m.draft = m.Draft(m.onceName())
		return ActOnce
	case dlg == dlgOnce && key == "n":
		m.dlg = dlgNone
	case dlg == dlgFail && key == "r":
		if m.once {
			m.draft = m.Draft(m.onceName())
			return ActOnce
		}
		return m.startSave()
	case dlg == dlgFail && key == "c":
		m.cancel = true
	default:
		m.msg = ask
	}
	return ActNone
}

// startSave 는 저장할 값을 정하고, 이미 있는 이름이면 다시 묻습니다.
func (m *Model) startSave() Action {
	m.once = false
	m.draft = m.Draft(m.name.value())
	if _, dup := m.cfg.Infras[m.name.value()]; dup {
		m.Failed(&config.DupNameError{Name: m.name.value()}, nil, "")
		return ActNone
	}
	return ActSave
}

func (m *Model) removeGroup() {
	cur := m.current()
	g := cur.group
	if m.step == stepVIP {
		m.vips = append(m.vips[:g:g], m.vips[g+1:]...)
	} else {
		m.sites = append(m.sites[:g:g], m.sites[g+1:]...)
	}
	m.edited = true
	// 삭제한 자리로 온 다음 묶음에 둡니다(이어서 삭제할 때 앞의 묶음을 지우지 않게). 마지막이었으면 바로 앞입니다.
	left := len(m.sites)
	if m.step == stepVIP {
		left = len(m.vips)
	}
	if g == left {
		g--
	}
	m.focus[m.step] = 0
	m.focusGroup(g)
}

// Failed 는 저장이나 '이번만 사용' 이 실패했을 때 부릅니다. 입력한 값은 그대로 둡니다.
// latest 는 다시 읽은 설정(읽지 못했으면 nil), reason 은 화면에 보일 이유입니다.
func (m *Model) Failed(err error, latest *config.Config, reason string) {
	var dup *config.DupNameError
	var same *config.SameLDAPError
	var stale *config.StaleError
	if latest != nil {
		m.refresh(latest)
	}
	switch {
	case errors.As(err, &dup) && !m.once:
		m.dlg = dlgName
		m.name.err = "이미 있는 이름입니다. 덮어쓰지 않으니 다른 이름을 입력하십시오"
	case errors.As(err, &same):
		m.dlg, m.text = dlgSame, same.Name
	case errors.As(err, &stale):
		m.dlg = dlgNone
		m.review()
		m.dlg, m.text = dlgStale, stale.Error()
	default:
		m.dlg, m.text = dlgFail, reason
	}
}

// refresh 는 다른 사람이 바꾼 최신 설정으로 바꿉니다. 입력한 값은 그대로 두고, 새 공통 순서와 다르게
// 입력한 순서는 이 인프라의 전용 순서가 됩니다.
func (m *Model) refresh(c *config.Config) {
	base := m.baseName()
	m.cfg, m.names = c, c.InfraNames()
	m.choice, m.base = 0, 0
	for i, n := range m.names {
		if n == base {
			m.choice, m.base = i+1, i+1
		}
	}
	for _, s := range m.sites {
		s.auto = ""
		s.order.origin, s.order.orig = "", ""
		if o := s.order.value(); !s.own && o == m.commonOrder(s.name.value()) {
			s.auto = o
			s.order.prefill(o, "공통값")
		}
	}
}
