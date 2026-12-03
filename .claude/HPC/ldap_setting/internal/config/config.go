// Package config 는 ldap_config.conf (flat key=value 형식) 를 읽어들입니다.
//
// 대상 노드에 jq 가 없기 때문에 JSON 대신 평문 key=value 를 씁니다.
// 같은 파일을 bash 체크 스크립트도 grep 만으로 읽습니다.
package config

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Site 는 한 인프라 안의 사이트(a1~a4) 하나입니다.
type Site struct {
	Name       string
	URIOrder   []string // "uri1","uri2","uri3" 같은 키 이름의 나열
	Storage    string   // auto.appl 의 storage 이름 (사이트 판별 키)
	Mountpoint string   // auto.appl 의 /appl 원격 경로
	WapplMount string   // auto.appl 의 /wappl 원격 경로. 비어 있으면 /wappl 줄을 만들지 않음(선택 항목)
}

// Infra 는 DNS/NTP 로 구분되는 인프라 하나입니다.
type Infra struct {
	Name   string
	Kind   string // 비어 있으면 일반 인프라, KindCCC("ccc") 면 CCC 전용 인프라
	DNS    []string
	NTP    []string
	URI    map[string]string // "uri1" -> "ldap://.../" , 값이 NONE 이면 제외 대상
	BindDN string
	BindPW string
	Sites  map[string]Site

	// DefaultSite 는 이 인프라 노드 중 자산현황에서 사이트를 못 찾은 노드에 쓸 사이트입니다
	// (infra.<이름>.default_site). 비어 있으면 공통 default_site 를 씁니다.
	DefaultSite string

	// OrderProblems 는 URI 순서를 정할 수 없는 사이트의 입력 안내입니다. 비어 있지 않은
	// 인프라도 설정 파일 읽기는 통과하지만, 선택해서 쓰려 하면 Ready 가 오류를 돌려줍니다
	// (한 인프라의 순서 누락이 다른 인프라를 막지 않게 하려는 것입니다).
	OrderProblems []string

	// Templates 는 이 인프라에 쓸 양식입니다(경로 -> 양식, 전용 양식이 공통 양식보다 먼저).
	// 여기 없는 파일은 기본 방식으로 처리합니다.
	Templates map[string]Template

	// VIPs 는 이 인프라의 VIP 대역입니다(이름순). 없으면 모든 노드가 기본 DNS/NTP 를 씁니다.
	VIPs []VIP
}

// S4Rule 은 hostname 이 특정 접두사로 시작할 때의 강제 오버라이드 규칙입니다.
type S4Rule struct {
	Enabled  bool
	Prefix   string
	Services []string // "nslcd", "ntp"
}

// Config 는 ldap_config.conf 전체입니다.
type Config struct {
	Infras map[string]Infra
	S4     S4Rule

	// DefaultSite 는 자산현황에서 site 를 못 찾은 호스트에 적용할 공통 site 입니다.
	// 인프라별 default_site 와 -default-site 가 이 값보다 먼저입니다(DefaultSiteFor).
	DefaultSite string

	// BindDNSuffix 는 binddn 의 uid=<계정> 뒤에 붙는 부분입니다(binddn_suffix).
	BindDNSuffix string

	// SiteOrders 는 사이트별 공통 URI 순서입니다(site.<사이트>.uri_order).
	// 인프라에 직접 적힌 순서가 없을 때 씁니다. 값이 비어 있는 사이트는 들어 있지 않습니다.
	SiteOrders map[string][]string

	raw       map[string]string
	templates []Template
}

// defaultBindDNSuffix 는 binddn_suffix 를 적지 않았을 때의 값입니다.
const defaultBindDNSuffix = "ou=user,ou=system,dc=example,dc=com"

// uriKeys 는 URI 이름표입니다. 순서에는 이 세 개만 쓸 수 있습니다.
var uriKeys = []string{"uri1", "uri2", "uri3"}

// Load 는 지정한 경로의 설정 파일을 읽어 Config 로 만듭니다.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	c, err := load(path, string(data))
	if err != nil {
		return nil, err
	}
	return c, nil
}

// errNoInfra 는 인프라가 하나도 없는 설정입니다. 수동 입력은 이런 설정에도 첫 인프라를 추가할 수 있습니다.
var errNoInfra = errors.New("infra.<이름>.* 항목이 하나도 없습니다")

// load 는 이미 읽은 내용 data 를 해석합니다(path 는 오류 표시용).
// 인프라가 없는 것만 문제이면 Config 와 errNoInfra 를 함께 돌려줍니다.
func load(path, data string) (*Config, error) {
	raw, templates, probs := parseConf(path, data)
	c, err := build(raw)
	if err == nil || err == errNoInfra {
		c.templates = templates
		probs = append(probs, c.resolveTemplates(templates)...)
	}
	// 줄 단위 오류가 있으면 그 오류들을 먼저 모두 알립니다(닫지 않은 블록이 설정을 삼켜
	// build 가 실패한 경우도 원인은 줄 단위 오류 쪽입니다).
	if len(probs) > 0 {
		return nil, problemsError(path, probs)
	}
	return c, err
}

func build(raw map[string]string) (*Config, error) {
	c := &Config{Infras: map[string]Infra{}, raw: raw}

	c.DefaultSite = raw["default_site"]
	c.BindDNSuffix = defaultBindDNSuffix
	if v := raw["binddn_suffix"]; v != "" {
		c.BindDNSuffix = v
	}

	orders, err := commonOrders(raw)
	if err != nil {
		return nil, err
	}
	c.SiteOrders = orders

	c.S4 = S4Rule{
		Enabled:  raw["s4.enabled"] == "true",
		Prefix:   raw["s4.prefix"],
		Services: splitList(raw["s4.services"]),
	}
	if c.S4.Enabled && c.S4.Prefix == "" {
		return nil, fmt.Errorf("s4.enabled=true 인데 s4.prefix 가 비어 있습니다")
	}

	// infra.<이름>.* 키에서 인프라 이름을 모읍니다. 인프라와 VIP 대역의 오류는 모두 모아서 알립니다.
	names := map[string]bool{}
	for k := range raw {
		parts := strings.Split(k, ".")
		if len(parts) >= 3 && parts[0] == "infra" {
			names[parts[1]] = true
		}
	}
	sortedNames := make([]string, 0, len(names))
	for name := range names {
		sortedNames = append(sortedNames, name)
	}
	sort.Strings(sortedNames)
	var probs []string
	for _, name := range sortedNames {
		in, err := buildInfra(raw, name)
		if err != nil {
			probs = append(probs, err.Error())
		}
		vips, vp := buildVIPs(raw, name)
		probs = append(probs, vp...)
		in.VIPs = vips
		c.Infras[name] = in
	}
	if len(probs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(probs, "\n"))
	}
	for name, in := range c.Infras {
		c.Infras[name] = c.resolveOrders(in)
	}
	if len(c.Infras) == 0 {
		return c, errNoInfra
	}
	return c, nil
}

func buildInfra(raw map[string]string, name string) (Infra, error) {
	p := "infra." + name + "."
	in := Infra{
		Name:   name,
		Kind:   raw[p+"kind"],
		DNS:    splitList(raw[p+"dns"]),
		NTP:    splitList(raw[p+"ntp"]),
		URI:    map[string]string{},
		BindDN: raw[p+"binddn"],
		BindPW: raw[p+"bindpw"],
		Sites:  map[string]Site{},

		DefaultSite: raw[p+"default_site"],
	}
	for _, key := range uriKeys {
		if v, ok := raw[p+key]; ok && v != "" {
			in.URI[key] = v
		}
	}

	if in.IsCCC() {
		var siteKeys []string
		for k := range raw {
			if k == p+"site" || strings.HasPrefix(k, p+"site.") {
				siteKeys = append(siteKeys, k)
			}
		}
		if len(siteKeys) > 0 {
			sort.Strings(siteKeys)
			return Infra{}, fmt.Errorf("infra %q: CCC 인프라에는 사이트별 키를 쓸 수 없습니다: %s (공통 site.<사이트>.uri_order 를 사용합니다)",
				name, strings.Join(siteKeys, ", "))
		}
	} else {
		for k := range raw {
			// infra.<이름>.site.<사이트>.<속성>
			rest, ok := strings.CutPrefix(k, p+"site.")
			if !ok {
				continue
			}
			site, _, ok := strings.Cut(rest, ".")
			if !ok || site == "" {
				continue
			}
			if _, done := in.Sites[site]; done {
				continue
			}
			sp := p + "site." + site + "."
			in.Sites[site] = Site{
				Name:       site,
				URIOrder:   splitList(raw[sp+"uri_order"]),
				Storage:    raw[sp+"storage"],
				Mountpoint: raw[sp+"mountpoint"],
				WapplMount: raw[sp+"wappl_mount"],
			}
		}
	}

	if err := in.validate(); err != nil {
		return Infra{}, fmt.Errorf("infra %q: %w", name, err)
	}
	return in, nil
}

func (in Infra) validate() error {
	switch in.Kind {
	case "", KindCCC:
	default:
		return fmt.Errorf("kind %q 는 쓸 수 없습니다 (ccc 만 지정하거나 생략하십시오)", in.Kind)
	}
	if len(in.DNS) == 0 {
		return fmt.Errorf("dns 가 비어 있습니다")
	}
	if len(in.DNS) > 3 {
		return fmt.Errorf("dns 는 1~3개까지 쓸 수 있습니다 (%d개)", len(in.DNS))
	}
	if len(in.NTP) == 0 {
		return fmt.Errorf("ntp 가 비어 있습니다")
	}
	if len(in.NTP) > 3 {
		return fmt.Errorf("ntp 는 1~3개까지 쓸 수 있습니다 (%d개)", len(in.NTP))
	}
	if in.BindDN == "" || in.BindPW == "" {
		return fmt.Errorf("binddn/bindpw 가 비어 있습니다")
	}
	if _, ok := in.URI["uri1"]; !ok {
		return fmt.Errorf("uri1 이 없습니다")
	}
	if in.IsCCC() {
		if !strings.Contains(in.BindDN, CCCPlaceholder) {
			return fmt.Errorf("CCC 인프라의 binddn 에는 숫자 자리 %s 가 반드시 있어야 합니다", CCCPlaceholder)
		}
		return nil
	}
	if len(in.Sites) == 0 {
		return fmt.Errorf("site 정의가 하나도 없습니다")
	}
	for _, s := range in.SiteNames() {
		site := in.Sites[s]
		if site.Storage == "" {
			return fmt.Errorf("site %q: storage 가 비어 있습니다", s)
		}
		if site.Mountpoint == "" {
			return fmt.Errorf("site %q: mountpoint 가 비어 있습니다", s)
		}
		// storage 가 같은 사이트가 있어도 됩니다. 체크는 storage 가 같은 사이트를 mountpoint 와 URI 순서로 구분합니다.
		// 인프라에 직접 적은 순서는 일부만 써도 됩니다. 단 같은 URI 를 두 번 쓸 수는 없습니다.
		// (순서를 적지 않은 사이트는 공통 순서를 쓰므로 여기서 따지지 않고 resolveOrders 가 봅니다)
		used := map[string]bool{}
		for _, key := range site.URIOrder {
			if _, ok := in.URI[key]; !ok {
				return fmt.Errorf("site %q: uri_order 의 %q 가 정의되어 있지 않습니다", s, key)
			}
			if used[key] {
				return fmt.Errorf("site %q: uri_order 에 %q 가 두 번 들어 있습니다", s, key)
			}
			used[key] = true
		}
	}
	return nil
}

// commonOrders 는 site.<사이트>.uri_order (공통 순서)를 읽습니다. 값이 빈 사이트는 뺍니다.
// 순서에는 uri1~uri3 만 중복 없이 쓸 수 있습니다. 인프라와 상관없는 입력 오류라 읽기를 멈춥니다.
func commonOrders(raw map[string]string) (map[string][]string, error) {
	keys := make([]string, 0)
	for k := range raw {
		if strings.HasPrefix(k, "site.") && strings.HasSuffix(k, ".uri_order") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	out := map[string][]string{}
	for _, k := range keys {
		name := strings.TrimSuffix(strings.TrimPrefix(k, "site."), ".uri_order")
		if name == "" || strings.Contains(name, ".") {
			continue
		}
		order := splitList(raw[k])
		if len(order) == 0 {
			continue
		}
		if msg := checkOrderKeys(order); msg != "" {
			return nil, fmt.Errorf("%s: %s", k, msg)
		}
		out[name] = order
	}
	return out, nil
}

func isURIKey(s string) bool {
	for _, k := range uriKeys {
		if s == k {
			return true
		}
	}
	return false
}

// resolveOrders 는 인프라 전용 순서가 없는 사이트에 공통 순서를 채웁니다.
//
// 공통 순서는 값이 있는 URI(NONE 제외)를 하나도 빼면 안 됩니다. 순서를 정할 수 없는 사이트는
// OrderProblems 에 입력 안내를 남기고, 그 인프라만 Ready 에서 막힙니다.
func (c *Config) resolveOrders(in Infra) Infra {
	if in.IsCCC() {
		sites := make(map[string]Site, len(c.SiteOrders))
		if len(c.SiteOrders) == 0 {
			if cs := c.CommonSites(); len(cs) > 0 {
				for _, name := range cs {
					in.OrderProblems = append(in.OrderProblems, commonOrderKey(name))
				}
			} else {
				in.OrderProblems = append(in.OrderProblems, "site.<사이트>.uri_order")
			}
			in.Sites = sites
			return in
		}
		names := make([]string, 0, len(c.SiteOrders))
		for name := range c.SiteOrders {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			common := c.SiteOrders[name]
			s := Site{Name: name}
			if missing := missingURIs(in, common); len(missing) > 0 {
				in.OrderProblems = append(in.OrderProblems,
					fmt.Sprintf("site.%s.uri_order 에 %s 가 빠져 있습니다", name, strings.Join(missing, ", ")))
			} else {
				s.URIOrder = common
			}
			sites[name] = s
		}
		in.Sites = sites
		return in
	}
	sites := make(map[string]Site, len(in.Sites))
	for _, name := range in.SiteNames() {
		s := in.Sites[name]
		if len(s.URIOrder) == 0 {
			common := c.SiteOrders[name]
			if len(common) == 0 {
				in.OrderProblems = append(in.OrderProblems,
					fmt.Sprintf("infra.%s.site.%s.uri_order 또는 site.%s.uri_order", in.Name, name, name))
			} else if missing := missingURIs(in, common); len(missing) > 0 {
				in.OrderProblems = append(in.OrderProblems,
					fmt.Sprintf("site.%s.uri_order 에 %s 가 빠져 있습니다 (infra.%s.site.%s.uri_order 로 따로 지정할 수도 있습니다)",
						name, strings.Join(missing, ", "), in.Name, name))
			} else {
				s.URIOrder = common
			}
		}
		sites[name] = s
	}
	in.Sites = sites
	return in
}

// missingURIs 는 값이 있는 URI 중 순서에 없는 이름표를 돌려줍니다.
func missingURIs(in Infra, order []string) []string {
	have := map[string]bool{}
	for _, k := range order {
		have[k] = true
	}
	var out []string
	for _, k := range uriKeys {
		if v := in.URI[k]; v != "" && v != "NONE" && !have[k] {
			out = append(out, k)
		}
	}
	return out
}

// Ready 는 이 인프라를 지금 쓸 수 있는지 봅니다. 순서를 정할 수 없는 사이트가 있으면
// 입력해야 할 설정 항목을 알려주는 오류를 돌려줍니다(노드를 건드리기 전에 부릅니다).
func (in Infra) Ready() error {
	if len(in.OrderProblems) == 0 {
		return nil
	}
	return fmt.Errorf("인프라 %q 는 URI 순서가 없어 쓸 수 없습니다. 설정 파일에 다음 항목을 입력하십시오:\n  %s",
		in.Name, strings.Join(in.OrderProblems, "\n  "))
}

// DefaultSiteFor 는 자산현황에서 사이트를 못 찾은 노드에 쓸 사이트를 정합니다.
// 우선순위는 override(-default-site) → 인프라별 default_site → 공통 default_site 입니다.
// 쓸 값이 없으면 빈 문자열입니다.
func (c *Config) DefaultSiteFor(in Infra, override string) string {
	for _, v := range []string{override, in.DefaultSite, c.DefaultSite} {
		if v != "" {
			return v
		}
	}
	return ""
}

// SiteNames 는 사이트 이름을 정렬해서 돌려줍니다(출력 순서 고정용).
func (in Infra) SiteNames() []string {
	out := make([]string, 0, len(in.Sites))
	for k := range in.Sites {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// URIList 는 해당 사이트의 URI 를 순서대로, NONE 인 것은 빼고 돌려줍니다.
func (in Infra) URIList(site string) []string {
	s, ok := in.Sites[site]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(s.URIOrder))
	for _, key := range s.URIOrder {
		v := in.URI[key]
		if v == "" || v == "NONE" {
			continue
		}
		out = append(out, v)
	}
	return out
}

// InfraNames 는 인프라 이름을 정렬해서 돌려줍니다.
func (c *Config) InfraNames() []string {
	out := make([]string, 0, len(c.Infras))
	for k := range c.Infras {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
