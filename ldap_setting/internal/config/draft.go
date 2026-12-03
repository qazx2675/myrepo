package config

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// StandardSites 는 이 툴이 쓰는 사이트 이름입니다.
var StandardSites = []string{"MR", "DSR-B", "DSR-C", "HPC"}

// Draft 는 수동 입력으로 만든 새 인프라 하나입니다.
type Draft struct {
	// Infra 는 설정 파일에 넣은 뒤 다시 읽었을 때 나와야 하는 값 전체입니다.
	// 사이트의 URIOrder 는 최종 순서, Templates 는 이 인프라에 쓰일 양식입니다.
	Infra Infra

	SiteList []string            // 사이트를 쓰는 순서
	Own      map[string]bool     // 순서를 인프라 전용 값으로 저장할 사이트
	Common   map[string][]string // 비어 있어서 새로 저장할 공통 순서
	Base     string              // 기준 인프라(직접 입력이면 빈 문자열). 전용 양식을 복사합니다
}

// DupNameError 는 이미 있는 인프라 이름입니다.
type DupNameError struct{ Name string }

func (e *DupNameError) Error() string {
	return fmt.Sprintf("인프라 %q 가 이미 있습니다", e.Name)
}

// SameLDAPError 는 URI 집합, binddn, bindpw 가 모두 같은 인프라가 이미 있다는 뜻입니다.
type SameLDAPError struct{ Name string }

func (e *SameLDAPError) Error() string {
	return fmt.Sprintf("인프라 %q 와 URI, binddn, bindpw 가 모두 같습니다", e.Name)
}

// StaleError 는 입력하는 동안 다른 사람이 설정을 바꿔, 확인한 내용과 달라졌다는 뜻입니다.
type StaleError struct{ What []string }

func (e *StaleError) Error() string { return strings.Join(e.What, "\n") }

// keyValue 는 설정 파일에 쓸 한 줄입니다.
type keyValue struct{ key, value string }

func commonOrderKey(site string) string { return "site." + site + ".uri_order" }

// OwnOrder 는 인프라에 직접 적힌 URI 순서입니다. 없으면 비어 있습니다.
func (c *Config) OwnOrder(infra, site string) []string {
	return splitList(c.raw["infra."+infra+".site."+site+".uri_order"])
}

// CommonSites 는 공통 순서 키(값이 비어 있는 것 포함)가 있는 사이트 이름입니다.
// StandardSites 에 있는 이름이 먼저이고, 나머지는 이름순입니다.
func (c *Config) CommonSites() []string {
	found := map[string]bool{}
	for k := range c.raw {
		name := strings.TrimSuffix(strings.TrimPrefix(k, "site."), ".uri_order")
		if k == commonOrderKey(name) && CheckName(name) == "" {
			found[name] = true
		}
	}
	var out, rest []string
	for _, n := range StandardSites {
		if found[n] {
			out = append(out, n)
			delete(found, n)
		}
	}
	for n := range found {
		rest = append(rest, n)
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// dedicated 는 기준 인프라의 전용 양식을 name 용으로 바꾼 사본입니다(설정 파일에 적힌 순서).
func (c *Config) dedicated(base, name string) []Template {
	var out []Template
	for _, t := range c.templates {
		if base != "" && t.Infra == base {
			t.Infra = name
			out = append(out, t)
		}
	}
	return out
}

// TemplatesFor 는 base 의 전용 양식을 복사한 새 인프라 name 이 쓸 양식입니다(전용 → 공통).
func (c *Config) TemplatesFor(base, name string) map[string]Template {
	out := map[string]Template{}
	for _, t := range c.templates {
		if t.Infra == "" {
			out[t.Path] = t
		}
	}
	for _, t := range c.dedicated(base, name) {
		out[t.Path] = t
	}
	return out
}

// SameLDAP 는 URI 집합, binddn, bindpw 가 모두 같은 기존 인프라의 이름입니다. 없으면 빈 문자열입니다.
// 이런 인프라가 둘이면 단독으로 실행한 ldap_check.sh 가 LDAP 값으로 구분할 수 없습니다.
func (c *Config) SameLDAP(in Infra) string {
	for _, name := range c.InfraNames() {
		o := c.Infras[name]
		if o.BindDN == in.BindDN && o.BindPW == in.BindPW && reflect.DeepEqual(uriSet(o), uriSet(in)) {
			return name
		}
	}
	return ""
}

func uriSet(in Infra) map[string]bool {
	set := map[string]bool{}
	for _, v := range in.URI {
		if v != "" && v != "NONE" {
			set[v] = true
		}
	}
	return set
}

// pairs 는 새 인프라의 키와 값입니다. 공통 순서는 들어 있지 않습니다.
func (d Draft) pairs() []keyValue {
	in := d.Infra
	var out []keyValue
	add := func(k, v string) { out = append(out, keyValue{"infra." + in.Name + "." + k, v}) }
	if in.Kind != "" {
		add("kind", in.Kind)
	}
	for _, k := range uriKeys {
		if v := in.URI[k]; v != "" || !in.IsCCC() {
			add(k, v)
		}
	}
	add("binddn", in.BindDN)
	add("bindpw", in.BindPW)
	add("dns", strings.Join(in.DNS, ", "))
	add("ntp", strings.Join(in.NTP, ", "))
	if in.DefaultSite != "" || !in.IsCCC() {
		add("default_site", in.DefaultSite)
	}
	for _, v := range in.VIPs {
		net := ""
		if v.Net.IsValid() {
			net = v.Net.String()
		}
		add("vip."+v.Name+".net", net)
		add("vip."+v.Name+".dns", strings.Join(v.DNS, ", "))
		add("vip."+v.Name+".ntp", strings.Join(v.NTP, ", "))
	}
	if !in.IsCCC() {
		for _, name := range d.SiteList {
			s := in.Sites[name]
			sp := "site." + name + "."
			if d.Own[name] {
				add(sp+"uri_order", strings.Join(s.URIOrder, ","))
			}
			add(sp+"storage", s.Storage)
			add(sp+"mountpoint", s.Mountpoint)
			if s.WapplMount != "" {
				add(sp+"wappl_mount", s.WapplMount)
			}
		}
	}
	return out
}

// commonNames 는 새로 저장할 공통 순서의 사이트 이름입니다(SiteList 순서가 먼저, 나머지는 이름순).
func (d Draft) commonNames() []string {
	seen := map[string]bool{}
	var out, rest []string
	for _, name := range d.SiteList {
		if len(d.Common[name]) > 0 && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for name, order := range d.Common {
		if len(order) > 0 && !seen[name] {
			seen[name] = true
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// Lines 는 화면에 보일 설정 줄입니다(새로 저장할 공통 순서 포함).
func (d Draft) Lines() []string {
	var out []string
	for _, name := range d.commonNames() {
		out = append(out, commonOrderKey(name)+" = "+strings.Join(d.Common[name], ","))
	}
	for _, kv := range d.pairs() {
		out = append(out, kv.key+" = "+kv.value)
	}
	return out
}

// checkStale 은 최종 확인에서 본 공통 순서와 양식이 지금 설정 c 와도 같은지 봅니다.
func (d Draft) checkStale(c *Config) error {
	var what []string
	names := append([]string{}, d.SiteList...)
	seen := map[string]bool{}
	for _, n := range names {
		seen[n] = true
	}
	var extra []string
	for n := range d.Common {
		if !seen[n] {
			extra = append(extra, n)
		}
	}
	sort.Strings(extra)
	names = append(names, extra...)
	for _, name := range names {
		cur := c.SiteOrders[name]
		want, isNew := d.Common[name]
		if isNew && len(cur) == 0 || !isNew && d.Own[name] {
			continue
		}
		if !isNew {
			want = d.Infra.Sites[name].URIOrder
		}
		if !reflect.DeepEqual(cur, want) {
			now := strings.Join(cur, ",")
			if now == "" {
				now = "(없음)"
			}
			what = append(what, fmt.Sprintf("사이트 %s 의 공통 URI 순서: 지금은 %s", name, now))
		}
	}
	if !reflect.DeepEqual(plainMap(c.TemplatesFor(d.Base, d.Infra.Name)), plainMap(d.Infra.Templates)) {
		what = append(what, "이 인프라에 쓸 양식")
	}
	if len(what) > 0 {
		return &StaleError{what}
	}
	return nil
}

// added 는 설정 c 에서 새로 생기거나 값이 채워지는 키입니다.
func (d Draft) added(c *Config) map[string]string {
	out := map[string]string{}
	for name, order := range d.Common {
		if len(c.SiteOrders[name]) == 0 {
			out[commonOrderKey(name)] = strings.Join(order, ",")
		}
	}
	for _, kv := range d.pairs() {
		out[kv.key] = kv.value
	}
	return out
}

// Check 는 설정 c 에 더했을 때 설정 파일을 읽을 때와 같은 검사를 통과하고 입력값과 같아지는지 봅니다.
// 파일은 쓰지 않습니다.
func (d Draft) Check(c *Config) error {
	if _, dup := c.Infras[d.Infra.Name]; dup {
		return &DupNameError{d.Infra.Name}
	}
	if d.Infra.IsCCC() {
		if len(d.Own) > 0 {
			return fmt.Errorf("infra %q: CCC 인프라에는 인프라 전용 uri_order 를 쓸 수 없습니다", d.Infra.Name)
		}
		for _, s := range d.Infra.Sites {
			if s.Storage != "" || s.Mountpoint != "" || s.WapplMount != "" {
				return fmt.Errorf("infra %q: CCC 인프라에는 사이트별 storage/mountpoint/wappl_mount 를 쓸 수 없습니다", d.Infra.Name)
			}
		}
	}
	raw := map[string]string{}
	for k, v := range c.raw {
		raw[k] = v
	}
	for k, v := range d.added(c) {
		raw[k] = v
	}
	nc, err := build(raw)
	if err != nil {
		return err
	}
	nc.resolveTemplates(d.wantTemplates(c))
	return d.compare(nc)
}

func (d Draft) wantTemplates(c *Config) []Template {
	return append(append([]Template{}, c.templates...), c.dedicated(d.Base, d.Infra.Name)...)
}

// compare 는 읽은 설정 c 의 새 인프라와 공통 순서가 입력값과 모두 같은지 봅니다.
func (d Draft) compare(c *Config) error {
	got, ok := c.Infras[d.Infra.Name]
	if !ok {
		return fmt.Errorf("다시 읽은 설정에 새 인프라가 없습니다")
	}
	if err := got.Ready(); err != nil {
		return err
	}
	want := d.Infra
	if want.IsCCC() && len(want.Sites) == 0 {
		want.Sites = got.Sites
	}
	got.Templates, want.Templates = plainMap(got.Templates), plainMap(want.Templates)
	got.VIPs, want.VIPs = sortedVIPs(got.VIPs), sortedVIPs(want.VIPs)
	g, w := reflect.ValueOf(got), reflect.ValueOf(want)
	for i := 0; i < g.NumField(); i++ {
		if !reflect.DeepEqual(g.Field(i).Interface(), w.Field(i).Interface()) {
			return fmt.Errorf("다시 읽은 값이 입력한 값과 다릅니다: %s", g.Type().Field(i).Name)
		}
	}
	for name, order := range d.Common {
		if !reflect.DeepEqual(c.SiteOrders[name], order) {
			return fmt.Errorf("다시 읽은 공통 순서가 입력한 값과 다릅니다: 사이트 %s", name)
		}
	}
	return nil
}

func sortedVIPs(vips []VIP) []VIP {
	out := append([]VIP{}, vips...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// plainMap, plainList 는 비교할 수 있게 양식의 파일 이름과 줄 번호를 뺀 사본입니다.
func plainMap(m map[string]Template) map[string]Template {
	out := map[string]Template{}
	for k, t := range m {
		t.File, t.Line = "", 0
		out[k] = t
	}
	return out
}

func plainList(list []Template) []Template {
	out := make([]Template, 0, len(list))
	for _, t := range list {
		t.File, t.Line = "", 0
		out = append(out, t)
	}
	return out
}

// checkOrderDups 는 값이 서로 다른 중복 공통 순서 키를 찾습니다. Go 엔진은 마지막 값을, ldap_check.sh 는
// 첫 번째 값을 읽으므로 어느 쪽이 맞는지 알 수 없습니다. 값이 모두 같으면 문제없습니다.
func checkOrderDups(path, data string) error {
	lines, _, _ := parseLines(path, data)
	first := map[string]keyLine{}
	var probs []problem
	for _, l := range lines {
		if !strings.HasPrefix(l.key, "site.") || !strings.HasSuffix(l.key, ".uri_order") {
			continue
		}
		f, dup := first[l.key]
		if !dup {
			first[l.key] = l
		} else if strings.Join(splitList(f.value), ",") != strings.Join(splitList(l.value), ",") {
			probs = append(probs, problem{l.line, fmt.Sprintf("%s 가 %d번째 줄에도 다른 값으로 있습니다. 한 줄만 남기십시오", l.key, f.line)})
		}
	}
	if len(probs) > 0 {
		return problemsError(path, probs)
	}
	return nil
}

// compose 는 설정 내용 data(c 로 읽은 것)에 새 인프라를 더한 전체 내용을 만듭니다.
// 비어 있는 공통 순서는 원래 줄을 채우고(중복된 빈 줄도 모두), 나머지는 파일 끝에 붙입니다.
func (d Draft) compose(data string, c *Config) string {
	added := d.added(c)
	keys, _, _ := parseLines("", data)
	text := strings.Split(data, "\n")
	filled := map[string]bool{}
	for _, l := range keys {
		v, ok := added[l.key]
		if !ok {
			continue
		}
		filled[l.key] = true
		body := strings.TrimSuffix(text[l.line-1], "\r")
		cr := text[l.line-1][len(body):]
		head, gap, _ := strings.Cut(body, "=")
		if strings.Trim(gap, " \t") != "" || gap == "" && strings.TrimRight(head, " \t") != head {
			gap = " " // 쉼표만 적힌 값이거나, 'key =' 처럼 = 앞에만 공백이 있는 줄
		}
		text[l.line-1] = head + "=" + gap + v + cr
	}
	data = strings.Join(text, "\n")

	eol := "\n"
	if strings.Count(data, "\r\n")*2 > strings.Count(data, "\n") {
		eol = "\r\n"
	}
	var b strings.Builder
	put := func(s string) { b.WriteString(s + eol) }
	b.WriteString(data)
	if strings.HasSuffix(data, "\r") {
		b.WriteString("\n")
	} else if data != "" && !strings.HasSuffix(data, "\n") {
		put("")
	}
	put("")
	put("# 수동 입력으로 추가한 인프라: " + d.Infra.Name)
	for _, name := range d.commonNames() {
		k := commonOrderKey(name)
		if v, ok := added[k]; ok && !filled[k] {
			put(k + " = " + v)
		}
	}
	for _, kv := range d.pairs() {
		put(kv.key + " = " + kv.value)
	}
	for _, t := range c.dedicated(d.Base, d.Infra.Name) {
		put("")
		put("@template " + t.Path + " infra=" + t.Infra)
		for _, l := range strings.Split(strings.TrimSuffix(t.Body, "\n"), "\n") {
			if t.Body == "" {
				break
			}
			if strings.HasSuffix(l, "\r") { // 읽을 때 줄 끝의 \r 하나를 떼므로 하나를 더 붙입니다.
				b.WriteString(l + "\r\n")
			} else {
				put(l)
			}
		}
		put("@end")
	}
	return b.String()
}

// firstValues 는 셸 쪽(ldap_check.sh 의 conf_get)처럼 양식 밖의 키마다 첫 번째 값을 읽습니다.
func firstValues(data string) map[string]string {
	const space = " \t\r\v\f"
	out := map[string]string{}
	inside := false
	for _, line := range strings.Split(data, "\n") {
		t := strings.TrimRight(strings.TrimLeft(line, " \t"), " \t\r")
		if t == "@template" || strings.HasPrefix(t, "@template ") || strings.HasPrefix(t, "@template\t") {
			inside = true
			continue
		}
		if inside {
			inside = t != "@end"
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.Trim(k, space)
		if _, seen := out[k]; ok && !seen {
			out[k] = strings.Trim(v, space)
		}
	}
	return out
}

// verifyFile 은 방금 쓴 파일 path 를 Load 로 다시 읽어 확인합니다.
//   - 새 인프라의 모든 값, 공통 순서, 양식이 입력값과 같은가
//   - 다른 설정, 양식, 인프라는 모두 그대로인가
//   - 첫 번째 값을 읽는 셸 쪽에서도 같은가
func (d Draft) verifyFile(path, newData, oldData string, old *Config) error {
	nc, err := Load(path)
	if err != nil {
		return fmt.Errorf("저장할 내용을 다시 읽지 못했습니다: %w", err)
	}
	if err := d.compare(nc); err != nil {
		return err
	}

	want := map[string]string{}
	before, after := firstValues(oldData), firstValues(newData)
	for k, v := range old.raw {
		want[k] = v
	}
	for k, v := range d.added(old) {
		want[k] = v
		before[k] = v
	}
	for k := range want {
		if v, ok := nc.raw[k]; !ok || v != want[k] {
			return fmt.Errorf("다시 읽은 값이 다릅니다: %s", k)
		}
		if after[k] != before[k] {
			return fmt.Errorf("체크 스크립트(ldap_check.sh)가 읽는 첫 번째 값이 다릅니다: %s", k)
		}
	}
	if len(nc.raw) != len(want) {
		return fmt.Errorf("입력하지 않은 설정이 생깁니다")
	}
	if !reflect.DeepEqual(plainList(nc.templates), plainList(d.wantTemplates(old))) {
		return fmt.Errorf("다시 읽은 양식이 다릅니다")
	}
	for name, o := range old.Infras {
		n := nc.Infras[name]
		n.Templates, o.Templates = plainMap(n.Templates), plainMap(o.Templates)
		if len(o.OrderProblems) > 0 || (o.IsCCC() && len(d.Common) > 0) {
			// 공통 순서가 비어 쓸 수 없던 인프라는 순서가 채워지면서 달라질 수 있습니다(원래 값은 위에서 비교).
			// CCC 인프라도 새 공통 순서가 채워지면 사이트 목록이 함께 늘어납니다(원래 키는 위에서 비교).
			n.OrderProblems, o.OrderProblems = nil, nil
			n.Sites, o.Sites = nil, nil
		}
		if !reflect.DeepEqual(n, o) {
			return fmt.Errorf("기존 인프라 %s 가 달라집니다", name)
		}
	}
	return nil
}
