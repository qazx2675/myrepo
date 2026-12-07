// Package tui 는 새 인프라를 입력하는 7단계 화면입니다.
//
// 상태(Model)와 그리기(Model.View)는 터미널 없이 시험할 수 있게 순수 함수로 두고,
// 터미널 처리는 Run 에만 있습니다.
package tui

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"ldap-automation/internal/config"
)

// Kind 는 수동 입력 화면의 종류입니다.
type Kind string

const (
	KindFull    Kind = "full"    // 설정 추가 (7단계, 저장 또는 이번만 사용)
	KindOnce    Kind = "once"    // 일회성 적용 (저장하지 않음, 사이트 구분 없음)
	KindCCC     Kind = "ccc"     // CCC 설정 추가 (설정 파일에 저장, {N} 양식)
	KindPreview Kind = "preview" // 저장된 인프라의 설정 파일 미리보기만 보기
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
	stepAppl     // 일회성 적용: storage, mountpoint, wappl_mount
	stepCCCName  // CCC 설정 추가: 인프라 이름
	stepCCCOrder // CCC 설정 추가: 비어 있는 공통 URI 순서
)

var stepNames = map[int]string{
	stepStart:    "시작 방법",
	stepLDAP:     "LDAP",
	stepNet:      "기본 DNS/NTP",
	stepVIP:      "VIP",
	stepSite:     "사이트",
	stepDefault:  "기본 사이트",
	stepReview:   "최종 확인",
	stepAppl:     "appl",
	stepCCCName:  "인프라 이름",
	stepCCCOrder: "공통 URI 순서",
}

// field 는 입력칸 하나입니다.
type field struct {
	label            string
	help             string
	example          string
	placeholder      string // 빈 칸 안에 강조해서 보일 안내
	shortPlaceholder string // 좁은 칸에서 대신 쓸 짧은 안내
	required         bool
	check            func(string) string

	val []rune
	cur int

	origin string // 미리 채운 값의 출처(기준값, 공통값)
	orig   string // 미리 채운 값
	note   string // 기준 인프라의 값을 이 양식에 옮길 수 없을 때의 안내
	ack    bool   // note 를 확인하지 않은 선택 칸: 비워 두려면 Enter 를 한 번 더 눌러야 함
	err    string
	follow string // 비워 두면 자동으로 쓸 값의 안내(refresh 가 채움). 비어 있으면 따라갈 값이 없음
	auto   string // 값이 있을 때도 보이는 [자동] 안내(refresh 가 채움), 예: wappl_mount 의 delete
	warn   string // 저장은 막지 않는 주의(refresh 가 채움)
}

func (f *field) boxHint(w int) string {
	if f.placeholder == "" {
		return ""
	}
	if width(f.placeholder) <= w {
		return f.placeholder
	}
	if f.shortPlaceholder != "" && width(f.shortPlaceholder) <= w {
		return f.shortPlaceholder
	}
	return cut(f.placeholder, w)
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

func equalRunesString(rs []rune, s string) bool {
	i := 0
	for _, r := range s {
		if r == utf8.RuneError {
			return string(rs) == s
		}
		if i >= len(rs) || rs[i] != r {
			return false
		}
		i++
	}
	return i == len(rs)
}

func (f *field) mark() string {
	switch {
	case f.origin == "":
		return ""
	case equalRunesString(f.val, f.orig):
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

type cccOrderForm struct {
	name  string
	order field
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
	ActEdit // 터미널을 넘기고 편집기를 띄운 뒤 RunEditor 를 부릅니다(저장·취소처럼 Run 을 끝내지 않습니다)
)

// Model 은 화면 상태 전체입니다.
type Model struct {
	kind    Kind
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

	ldap      [5]field
	net       [6]field
	appl      [3]field // 일회성 적용 전용(storage, mountpoint, wappl_mount)
	vips      []*vipForm
	sites     []*siteForm
	cccOrders []*cccOrderForm // CCC 전용: 비어 있는 공통 URI 순서

	dnsHint, ntpHint string // 기존 설정의 DNS/NTP 참고 안내(일회성 적용)

	focus       map[int]int // 단계별 현재 칸
	defaultName string      // 6단계에서 고른 사이트
	fromBase    string      // 기준 인프라의 기본 사이트
	scroll      int         // 최종 확인 스크롤
	name        field
	once        bool // 실패한 작업이 '이번만 사용' 이었는지
	draft       config.Draft
	pv          previewState // 최종 확인의 설정 파일 미리보기
	rv          rvCache      // 최종 확인 줄의 캐시
	ed          editState    // 미리보기에서 e 키로 고치는 공통 양식
	imp         importState  // 미리보기에서 i/I 로 불러오는 표준본
	startList   []string     // 1단계 목록(startItems)
}

// New 는 첫 화면(설정 추가)을 만듭니다. saveProblem 이 있으면(저장할 수 없는 이유) 입력하기 전에 알립니다.
func New(cfg *config.Config, saveProblem string) *Model {
	return NewKind(cfg, saveProblem, KindFull)
}

// NewKind 는 지정한 종류(full, once, ccc)의 첫 화면을 만듭니다.
func NewKind(cfg *config.Config, saveProblem string, kind Kind) *Model {
	if kind == "" {
		kind = KindFull
	}
	m := &Model{
		kind:  kind,
		cfg:   cfg,
		names: cfg.InfraNames(),
		w:     minWidth,
		h:     minHeight,
		base:  -1,
		focus: map[int]int{},
	}
	m.dnsHint, m.ntpHint = m.buildNetHints()
	switch kind {
	case KindOnce:
		m.step = stepLDAP
		m.name = field{label: "인프라 이름", required: true, check: config.CheckName, example: "manual"}
		m.initLDAP(false)
		m.initNet("모든 대상 노드가 쓸")
		m.initAppl()
	case KindCCC:
		m.step = stepCCCName
		m.name = field{
			label:    "인프라 이름",
			required: true,
			check:    config.CheckName,
			help:     "설정 파일에 저장할 CCC 인프라 이름입니다. 나중에 목록에서 이 이름을 고릅니다. 영문, 숫자, _, - 만 쓰십시오.",
			example:  "ccc1",
		}
		m.initLDAP(true)
		m.initNet("VIP 대역에 속하지 않는 노드가 쓸")
		m.initCCCOrders()
		if saveProblem != "" {
			m.dlg, m.text = dlgNotice, saveProblem
		}
	default:
		m.kind = KindFull
		m.step = stepStart
		m.name = field{label: "인프라 이름", required: true, check: config.CheckName, example: "new1"}
		if len(m.names) > 0 {
			m.choice = 1
		}
		if saveProblem != "" {
			m.dlg, m.text = dlgNotice, saveProblem
		}
	}
	return m
}

func (m *Model) steps() []int {
	switch m.kind {
	case KindOnce:
		return []int{stepLDAP, stepNet, stepAppl, stepReview}
	case KindCCC:
		if len(m.cccOrders) > 0 {
			return []int{stepCCCName, stepLDAP, stepNet, stepVIP, stepCCCOrder, stepReview}
		}
		return []int{stepCCCName, stepLDAP, stepNet, stepVIP, stepReview}
	default:
		return []int{stepStart, stepLDAP, stepNet, stepVIP, stepSite, stepDefault, stepReview}
	}
}

func (m *Model) stepPos() (pos, total int) {
	steps := m.steps()
	for i, s := range steps {
		if s == m.step {
			return i + 1, len(steps)
		}
	}
	return 1, len(steps)
}

func (m *Model) stepTitle(step int) string {
	if m.kind == KindOnce && step == stepNet {
		return "DNS/NTP"
	}
	return stepNames[step]
}

func (m *Model) buildNetHints() (dnsHint, ntpHint string) {
	var ds, ns []string
	for _, name := range m.cfg.InfraNames() {
		in := m.cfg.Infras[name]
		if len(in.DNS) > 0 {
			ds = append(ds, name+"="+strings.Join(in.DNS, ", "))
		}
		if len(in.NTP) > 0 {
			ns = append(ns, name+"="+strings.Join(in.NTP, ", "))
		}
	}
	if len(ds) > 0 {
		dnsHint = "[참고] 등록된 DNS: " + strings.Join(ds, " | ")
	}
	if len(ns) > 0 {
		ntpHint = "[참고] 등록된 NTP: " + strings.Join(ns, " | ")
	}
	return dnsHint, ntpHint
}

func checkCCCUID(s string) string {
	if msg := config.CheckUID(s); msg != "" {
		return msg
	}
	if !strings.Contains(s, config.CCCPlaceholder) {
		return fmt.Sprintf("CCC binddn 양식에는 숫자 자리 %s 가 반드시 있어야 합니다", config.CCCPlaceholder)
	}
	return ""
}

func (m *Model) initLDAP(ccc bool) {
	m.ldap = [5]field{
		{
			label: "uri1", required: true, check: config.CheckURIHost,
			help: "첫 번째 LDAP 서버입니다. " + helpURI, example: "10.0.0.11 또는 ldap1.example.com:389",
			placeholder: "MR URI 입력", shortPlaceholder: "MR URI 입력",
		},
		{
			label: "uri2", required: true, check: config.CheckURIHost,
			help: "두 번째 LDAP 서버입니다. " + helpURI, example: "10.0.0.12",
			placeholder: "DSR URI 입력", shortPlaceholder: "DSR URI 입력",
		},
		{
			label: "uri3", check: config.CheckURIHost,
			help: "세 번째 LDAP 서버입니다. 없으면 비워 두십시오(NONE 으로 저장). " + helpURI, example: "10.0.0.13 또는 빈칸",
			placeholder: "HPC URI 입력 (없으면 비움)", shortPlaceholder: "HPC URI 입력",
		},
		{
			label: "binddn", required: true, check: config.CheckUID,
			help: "LDAP 에 접속할 계정 이름입니다. 앞의 uid= 와 뒷부분은 자동으로 붙습니다.", example: "svc",
		},
		{
			label: "bindpw", required: true, check: config.CheckBindPW,
			help: "위 계정의 비밀번호입니다. 화면에 그대로 보이니 주위를 확인하십시오. 앞뒤에는 공백을 쓸 수 없습니다.", example: "CHANGE_ME (실제 비밀번호를 입력)",
		},
	}
	if ccc {
		m.ldap[3].check = checkCCCUID
		m.ldap[3].help = "CCC LDAP 계정 양식입니다. 숫자 자리 {N} 이 반드시 들어가야 하며 앞의 uid= 와 뒷부분은 자동으로 붙습니다."
		m.ldap[3].example = "ccc{N}_search"
		m.ldap[4].help = "CCC 계정의 비밀번호 양식입니다. 필요하면 {N} 을 넣으십시오. 화면에 그대로 보이니 주위를 확인하십시오. 앞뒤에는 공백을 쓸 수 없습니다."
		m.ldap[4].example = "21_Ccc{N}"
	}
}

func (m *Model) initNet(what string) {
	dns, ntp := dnsFields(what), ntpFields(what)
	copy(m.net[:3], dns[:])
	copy(m.net[3:], ntp[:])
}

func (m *Model) initAppl() {
	m.appl = [3]field{
		{label: "storage", required: true, check: config.CheckStorage, help: "/appl 을 제공하는 스토리지 이름입니다. 사이트 구분 없이 모든 대상 노드에 적용합니다.", example: "stor-once"},
		{label: "mountpoint", required: true, check: config.CheckMount, help: "/appl 에 연결할 스토리지의 경로입니다. 사이트 구분 없이 모든 대상 노드에 적용합니다.", example: "/appl"},
		{label: "wappl_mount", check: config.CheckMount, help: "/wappl 에 연결할 스토리지의 경로입니다. 비워 두면 /wappl 줄을 만들지 않습니다.", example: "/wappl 또는 빈칸"},
	}
}

func (m *Model) initCCCOrders() {
	m.cccOrders = nil
	sites := m.cfg.CommonSites()
	if len(sites) == 0 {
		sites = config.StandardSites
	}
	for _, name := range sites {
		if m.commonOrder(name) == "" {
			m.cccOrders = append(m.cccOrders, &cccOrderForm{
				name: name,
				order: field{
					label:    name + " URI 순서",
					required: true,
					help:     fmt.Sprintf("사이트 %s 의 공통 URI 순서가 비어 있습니다. 모든 인프라가 함께 쓰는 공통 순서로 저장합니다. uri3 이 없어도 uri3 까지 적어 두면 다른 인프라에도 쓸 수 있습니다.", name),
					example:  exOrder,
				},
			})
		}
	}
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

	m.initLDAP(false)
	m.initNet("VIP 대역에 속하지 않는 노드가 쓸")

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
	if in.IsCCC() {
		names := m.cfg.CommonSites()
		if len(names) == 0 {
			names = config.StandardSites
		}
		for _, n := range names {
			m.addSite(n)
		}
	} else {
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
		wappl:      field{label: "wappl_mount", check: config.CheckMount, help: "/wappl 에 연결할 스토리지의 경로입니다. /wappl 을 쓰지 않으면 비워 두십시오. 두 번째 사이트부터 비우면 첫 사이트 값을 쓰고, /wappl 이 필요 없으면 delete 를 입력하십시오.", example: "/wappl_mr 또는 빈칸"},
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

func (m *Model) hasCommonOrder(site string) bool { return len(m.cfg.SiteOrders[site]) > 0 }

// syncOrder 는 사이트 이름에 맞는 공통 순서를 채웁니다. 사용자가 고친 순서와 기준 인프라의 전용 순서는 그대로 둡니다.
func (m *Model) syncOrder(f *siteForm) {
	if f.own || !equalRunesString(f.order.val, f.auto) {
		return
	}
	f.auto = m.commonOrder(f.name.value())
	f.order.origin, f.order.orig = "", ""
	f.order.prefill(f.auto, "공통값")
}

// needsCommon 은 전용 순서와 별도로 비어 있는 공통 순서도 입력받아야 하는지 봅니다.
func (m *Model) needsCommon(f *siteForm) bool {
	return f.own && !m.hasCommonOrder(f.name.value())
}

func orderHelpFor(own, hasCommon bool) string {
	const all = " uri3 이 없어도 uri3 까지 적어 두면 다른 인프라에도 쓸 수 있습니다."
	switch {
	case own:
		return "LDAP 서버에 접속할 순서입니다. 기준 인프라의 전용 순서라 이 인프라에만 저장합니다. 값이 있는 URI 를 모두 쓰십시오."
	case !hasCommon:
		return "LDAP 서버에 접속할 순서입니다. 비어 있던 공통 순서로 저장해 모든 인프라가 함께 씁니다." + all
	}
	return "LDAP 서버에 접속할 순서입니다. 공통 순서를 고치면 이 인프라에만 저장합니다. 값이 있는 URI 를 모두 쓰십시오."
}

func (m *Model) orderHelp(f *siteForm) string {
	return orderHelpFor(f.own, m.hasCommonOrder(f.name.value()))
}

// slot 은 화면에 나오는 입력칸과 그 칸이 속한 묶음(VIP 대역, 사이트)입니다.
type slot struct {
	f     *field
	group int
}

// slots 는 지금 단계의 입력칸을 순서대로 돌려줍니다.
func (m *Model) slots(step int) []slot {
	m.refreshAutoFor(step)
	return m.stepSlots(step)
}

// stepSlots 는 자동 안내를 다시 계산하지 않고 지금 단계의 입력칸 목록만 돌려줍니다.
func (m *Model) stepSlots(step int) []slot {
	var out []slot
	switch step {
	case stepLDAP:
		out = make([]slot, 0, len(m.ldap))
		for i := range m.ldap {
			out = append(out, slot{&m.ldap[i], 0})
		}
	case stepNet:
		out = make([]slot, 0, len(m.net))
		for i := range m.net {
			out = append(out, slot{&m.net[i], 0})
		}
	case stepVIP:
		out = make([]slot, 0, len(m.vips)*8)
		for g, v := range m.vips {
			out = append(out,
				slot{&v.name, g}, slot{&v.net, g},
				slot{&v.dns[0], g}, slot{&v.dns[1], g}, slot{&v.dns[2], g},
				slot{&v.ntp[0], g}, slot{&v.ntp[1], g}, slot{&v.ntp[2], g},
			)
		}
	case stepSite:
		out = make([]slot, 0, len(m.sites)*6)
		for g, s := range m.sites {
			hasCommon := m.hasCommonOrder(s.name.value())
			s.order.help = orderHelpFor(s.own, hasCommon)
			out = append(out, slot{&s.name, g}, slot{&s.order, g})
			if s.own && !hasCommon {
				out = append(out, slot{&s.common, g})
			}
			out = append(out, slot{&s.storage, g}, slot{&s.mountpoint, g}, slot{&s.wappl, g})
		}
	case stepAppl:
		out = make([]slot, 0, len(m.appl))
		for i := range m.appl {
			out = append(out, slot{&m.appl[i], 0})
		}
	case stepCCCName:
		out = []slot{{&m.name, 0}}
	case stepCCCOrder:
		out = make([]slot, 0, len(m.cccOrders))
		for g, o := range m.cccOrders {
			out = append(out, slot{&o.order, g})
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
	case step == stepSite && m.wapplDeleted(s.group) && s.f == &m.sites[s.group].wappl:
		// 두 번째 사이트부터 wappl_mount 에 delete 를 넣으면 /wappl 을 만들지 않습니다.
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
			if s.f == &list[i] && len(list[i-1].val) == 0 {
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
		switch s.f {
		case &me.name:
			for g, o := range m.vips {
				if g != s.group && equalRunesString(o.name.val, v) {
					return "다른 대역과 이름이 같습니다. 대역마다 다른 이름을 쓰십시오"
				}
			}
			return ""
		case &me.net:
			a, _ := config.ParseVIPNet(v)
			for g, o := range m.vips {
				if g == s.group {
					continue
				}
				if b, msg := config.ParseVIPNet(o.net.value()); msg == "" && a.Overlaps(b) {
					return fmt.Sprintf("%s 의 대역 %s 과 겹칩니다", o.name.value(), b)
				}
			}
			return ""
		}
		return gap(me.dns[:]) + gap(me.ntp[:])
	case stepSite:
		me := m.sites[s.group]
		if s.f == &me.name {
			for g, o := range m.sites {
				if g != s.group && equalRunesString(o.name.val, v) {
					return "다른 사이트와 이름이 같습니다"
				}
			}
		}
		if s.f == &me.order || s.f == &me.common {
			return config.CheckOrder(config.ParseOrder(v), config.Infra{URI: m.uris()})
		}
	case stepCCCName:
		if _, dup := m.cfg.Infras[v]; dup {
			return "이미 있는 이름입니다. 덮어쓰지 않으니 다른 이름을 입력하십시오"
		}
	case stepCCCOrder:
		return config.CheckOrder(config.ParseOrder(v), config.Infra{URI: m.uris()})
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

func isDeleteRunes(rs []rune) bool {
	start, end := 0, len(rs)
	for start < end && unicode.IsSpace(rs[start]) {
		start++
	}
	for end > start && unicode.IsSpace(rs[end-1]) {
		end--
	}
	if end-start != 6 {
		return false
	}
	const target = "delete"
	for i := 0; i < 6; i++ {
		r := rs[start+i]
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if r != rune(target[i]) {
			return false
		}
	}
	return true
}

// wapplDeleted 는 두 번째 사이트부터 wappl_mount 칸에 delete 를 넣어 /wappl 을 만들지 않기로 했는지 봅니다.
func (m *Model) wapplDeleted(g int) bool {
	return g > 0 && g < len(m.sites) && isDeleteRunes(m.sites[g].wappl.val)
}

// siteValue 는 사이트 g 의 mountpoint 또는 wappl_mount 입니다. 두 번째 사이트부터는 비어 있으면 첫 사이트 값을 씁니다.
// wappl_mount 에 delete 를 입력하면 첫 사이트 값을 따르지 않고 빈 값을 돌려줍니다.
func (m *Model) siteValue(g, which int) string {
	if which == siteWappl && m.wapplDeleted(g) {
		return ""
	}
	if f := m.sites[g].pick(which); len(f.val) > 0 || g == 0 {
		return f.value()
	}
	return m.sites[0].pick(which).value()
}

func refreshNTP(dns, ntp []field) {
	ntp[0].follow = ""
	if d := values(dns); len(d) > 0 {
		ntp[0].follow = "NTP 를 모두 비우면 DNS 값을 그대로 씁니다: " + strings.Join(d, ", ")
	}
}

func (m *Model) refreshSitesAuto() {
	var mountFollow, wapplFollow string
	if len(m.sites) > 0 {
		firstName := m.sites[0].name.value()
		if v := m.sites[0].mountpoint.value(); v != "" {
			mountFollow = fmt.Sprintf("비우면 첫 사이트 %s 의 값을 씁니다: %s", firstName, v)
		}
		if v := m.sites[0].wappl.value(); v != "" {
			wapplFollow = fmt.Sprintf("비우면 첫 사이트 %s 의 값을 씁니다: %s (쓰지 않으려면 delete)", firstName, v)
		}
	}
	type dupIdx struct{ first, second int }
	byStorage := make(map[string]dupIdx, len(m.sites))
	storages := make([]string, len(m.sites))
	for g, s := range m.sites {
		st := s.storage.value()
		storages[g] = st
		if st == "" {
			continue
		}
		if p, ok := byStorage[st]; !ok {
			byStorage[st] = dupIdx{first: g, second: -1}
		} else if p.second < 0 {
			p.second = g
			byStorage[st] = p
		}
	}
	for g, s := range m.sites {
		if g > 0 {
			s.mountpoint.follow = mountFollow
			s.wappl.follow = wapplFollow
		} else {
			s.mountpoint.follow = ""
			s.wappl.follow = ""
		}
		if m.wapplDeleted(g) {
			s.wappl.auto = "delete: 이 사이트는 /wappl 을 만들지 않습니다"
		} else {
			s.wappl.auto = ""
		}
		s.mountpoint.required = s.mountpoint.follow == ""
		s.storage.warn = ""
		if st := storages[g]; st != "" {
			if p := byStorage[st]; p.second >= 0 {
				h := p.first
				if h == g {
					h = p.second
				}
				s.storage.warn = fmt.Sprintf("사이트 %s 와 storage 가 같습니다. 저장은 되지만, 체크는 storage 가 같은 사이트를 mountpoint 와 URI 순서로 구분합니다", m.sites[h].name.value())
			}
		}
	}
}

// refreshAutoFor 는 해당 단계 화면에 쓰이는 자동 안내만 다시 계산합니다.
func (m *Model) refreshAutoFor(step int) {
	switch step {
	case stepNet:
		refreshNTP(m.net[:3], m.net[3:])
	case stepVIP:
		for _, v := range m.vips {
			refreshNTP(v.dns[:], v.ntp[:])
		}
	case stepSite:
		m.refreshSitesAuto()
	}
}

// refreshAuto 는 비워 두면 따라갈 값(follow), 저장을 막지 않는 주의(warn), 따라갈 값이 있어 필수가 아닌 칸을 다시 계산합니다.
func (m *Model) refreshAuto() {
	refreshNTP(m.net[:3], m.net[3:])
	for _, v := range m.vips {
		refreshNTP(v.dns[:], v.ntp[:])
	}
	m.refreshSitesAuto()
}

func values(list []field) []string {
	var out []string
	for i := range list {
		if len(list[i].val) > 0 {
			out = append(out, list[i].value())
		}
	}
	return out
}

// onceSites 는 일회성 적용(once)에서 같은 값을 넣을 사이트 목록입니다.
// 표준 사이트, 공통 순서 사이트, 기존 인프라의 사이트, 공통 default_site 를 모두 포함합니다.
func (m *Model) onceSites() []string {
	seen := map[string]bool{}
	var out, rest []string
	add := func(s string) {
		if s == "" || seen[s] || config.CheckName(s) != "" {
			return
		}
		seen[s] = true
		if contains(config.StandardSites, s) {
			out = append(out, s)
		} else {
			rest = append(rest, s)
		}
	}
	for _, s := range config.StandardSites {
		add(s)
	}
	for _, s := range m.cfg.CommonSites() {
		add(s)
	}
	for _, name := range m.cfg.InfraNames() {
		for _, s := range m.cfg.Infras[name].SiteNames() {
			add(s)
		}
	}
	add(m.cfg.DefaultSite)
	sort.Strings(rest)
	return append(out, rest...)
}

// onceURIOrder 는 일회성 적용에서 모든 노드에 똑같이 쓸 URI 순서입니다(NONE 제외).
func (m *Model) onceURIOrder() []string {
	if m.ldap[2].value() != "" {
		return []string{"uri1", "uri2", "uri3"}
	}
	return []string{"uri1", "uri2"}
}

// Draft 는 지금까지 입력한 값으로 새 인프라를 만듭니다. 미리보기와 저장이 같이 씁니다.
func (m *Model) Draft(name string) config.Draft {
	if m.kind == KindOnce {
		sites := m.onceSites()
		order := m.onceURIOrder()
		d := config.Draft{
			Infra: config.Infra{
				Name:        name,
				DNS:         values(m.net[:3]),
				NTP:         ntpOr(m.net[:3], m.net[3:]),
				URI:         m.uris(),
				BindDN:      "uid=" + m.ldap[3].value() + "," + m.cfg.BindDNSuffix,
				BindPW:      m.ldap[4].value(),
				Sites:       map[string]config.Site{},
				DefaultSite: sites[0],
				Templates:   m.cfg.TemplatesFor("", name),
			},
			SiteList: sites,
			Own:      map[string]bool{},
			Common:   map[string][]string{},
		}
		for _, s := range sites {
			d.Infra.Sites[s] = config.Site{
				Name:       s,
				URIOrder:   order,
				Storage:    m.appl[0].value(),
				Mountpoint: m.appl[1].value(),
				WapplMount: m.appl[2].value(),
			}
			d.Own[s] = true
		}
		return d
	}
	if m.kind == KindCCC {
		d := config.Draft{
			Infra: config.Infra{
				Name:      name,
				Kind:      config.KindCCC,
				DNS:       values(m.net[:3]),
				NTP:       ntpOr(m.net[:3], m.net[3:]),
				URI:       m.uris(),
				BindDN:    "uid=" + m.ldap[3].value() + "," + m.cfg.BindDNSuffix,
				BindPW:    m.ldap[4].value(),
				Templates: m.cfg.TemplatesFor("", name),
			},
			Common: map[string][]string{},
		}
		for _, v := range m.vips {
			net, _ := config.ParseVIPNet(v.net.value())
			d.Infra.VIPs = append(d.Infra.VIPs, config.VIP{
				Name: v.name.value(), Net: net,
				DNS: values(v.dns[:]), NTP: ntpOr(v.dns[:], v.ntp[:]),
			})
		}
		for _, o := range m.cccOrders {
			if m.commonOrder(o.name) == "" {
				if ord := config.ParseOrder(o.order.value()); len(ord) > 0 {
					d.Common[o.name] = ord
				}
			}
		}
		return d
	}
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
	steps := m.steps()
	checkSteps := steps[:len(steps)-1]
	for _, step := range checkSteps {
		if step == stepStart {
			continue
		}
		if !m.validStep(step) {
			m.step = step
			return
		}
	}
	draftName := m.onceName()
	if m.kind == KindCCC {
		draftName = m.name.value()
	}
	if err := m.Draft(draftName).Check(m.cfg); err != nil {
		m.step, m.stepErr = checkSteps[len(checkSteps)-1], "설정 검사: "+err.Error()
		return
	}
	m.step, m.scroll = stepReview, 0
	m.pv.reset()
	m.ed.copies = nil
}

func (m *Model) nextStep() {
	if m.step == stepStart {
		if m.base != m.choice {
			if m.base >= 0 && m.edited {
				m.dlg = dlgBase
				return
			}
			m.begin()
		}
		m.step = stepLDAP
		return
	}
	steps := m.steps()
	pos, total := m.stepPos()
	if pos >= total-1 {
		m.review()
		return
	}
	if !m.validStep(m.step) {
		return
	}
	m.step = steps[pos]
	if m.step == stepDefault && !contains(m.siteNames(), m.defaultName) {
		m.defaultName = m.sites[0].name.value()
	}
}

// Update 는 키 하나를 처리합니다. 편집기를 띄워야 하면 ActEdit 를 돌려줍니다.
func (m *Model) Update(ev Event) Action {
	a := m.update(ev)
	if a == ActNone && m.ed.run {
		return ActEdit
	}
	return a
}

func (m *Model) update(ev Event) Action {
	if ev.Key == KeyRedraw {
		return ActNone
	}
	m.msg, m.stepErr = "", ""
	if !((m.step == stepReview || m.kind == KindPreview) && m.dlg == dlgNone && !m.cancel && m.ed.mode == edNone) {
		m.pv.gen++ // 입력한 값이 바뀔 수 있는 키입니다. 최종 확인 줄을 다시 만듭니다
	}
	if ev.Key == KeyReject {
		m.msg = ev.Text
		return ActNone
	}
	key := ""
	if ev.Key == KeyText && len([]rune(ev.Text)) == 1 { // 한꺼번에 들어온 글자로는 확인하지 않습니다.
		key = strings.ToLower(ev.Text)
	}
	if m.ed.mode != edNone {
		return m.updateEdit(ev, key)
	}
	if m.imp.mode != impNone {
		return m.updateImport(ev, key)
	}
	if m.kind == KindPreview {
		return m.updatePreviewOnly(ev, key)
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
		pos, _ := m.stepPos()
		if pos <= 1 {
			m.cancel = true
		} else {
			m.step = m.steps()[pos-2]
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
		return m.updateReview(ev, key)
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

func (m *Model) updateReview(ev Event, key string) Action {
	switch {
	case key == "y" && m.kind == KindOnce:
		m.once = true
		m.draft = m.Draft(m.onceName())
		return ActOnce
	case key == "y" && m.kind == KindCCC:
		d := m.Draft(m.name.value())
		if same := m.cfg.SameLDAP(d.Infra); same != "" {
			m.dlg, m.text = dlgSame, same
			return ActNone
		}
		return m.startSave()
	case key == "y":
		m.draft = m.Draft(m.onceName())
		if same := m.cfg.SameLDAP(m.draft.Infra); same != "" {
			m.dlg, m.text = dlgSame, same
			return ActNone
		}
		m.dlg = dlgName
	case key == "n" && m.kind == KindFull:
		m.dlg = dlgOnce
	case m.previewKey(ev, key):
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
		switch m.kind {
		case KindOnce:
			m.msg = "y(이번만 사용) 또는 Esc(이전 단계)를 누르십시오 (한글이 입력되면 한/영 키를 누르십시오)"
		case KindCCC:
			m.msg = "y(저장) 또는 Esc(이전 단계)를 누르십시오 (한글이 입력되면 한/영 키를 누르십시오)"
		default:
			m.msg = "y(저장) 또는 n(이번만 사용)을 누르십시오 (한글이 입력되면 한/영 키를 누르십시오)"
		}
	}
	return ActNone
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
	slots := m.stepSlots(m.step)
	var cur *slot
	if len(slots) > 0 {
		if m.focus[m.step] >= len(slots) {
			m.focus[m.step] = len(slots) - 1
		}
		cur = &slots[m.focus[m.step]]
	}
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
	last := len(slots) - 1
	switch ev.Key {
	case KeyEnter, KeyTab:
		m.refreshAutoFor(m.step)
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
		m.focusGroupSlots(slots, g)
	default:
		m.msg = "이 단계에서는 쓰지 않는 키입니다"
	}
}

func (m *Model) focusGroup(g int) {
	m.focusGroupSlots(m.stepSlots(m.step), g)
}

func (m *Model) focusGroupSlots(slots []slot, g int) {
	for i, s := range slots {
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
	case dlg == dlgOnce && key == "y", (dlg == dlgSame || dlg == dlgFail) && key == "o" && m.kind == KindFull:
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
	m.cfg, m.names, m.startList = c, c.InfraNames(), nil
	m.pv.gen++
	m.dnsHint, m.ntpHint = m.buildNetHints()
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
	if m.kind == KindCCC {
		var keep []*cccOrderForm
		for _, o := range m.cccOrders {
			if m.commonOrder(o.name) == "" {
				keep = append(keep, o)
			}
		}
		m.cccOrders = keep
	}
}
