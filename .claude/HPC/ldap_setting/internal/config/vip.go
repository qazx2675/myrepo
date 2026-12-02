package config

import (
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
)

// VIP 는 인프라 안의 IP 대역 하나입니다(infra.<이름>.vip.<VIP 이름>.net/dns/ntp).
// 노드 IP 가 Net 에 속하면 인프라 기본 DNS/NTP 대신 이 DNS/NTP 를 씁니다. URI 와 appl 은 그대로입니다.
type VIP struct {
	Name string
	Net  netip.Prefix // IPv4 CIDR 하나
	DNS  []string
	NTP  []string
}

var (
	nameRe   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	vipAttrs = []string{"net", "dns", "ntp"}
)

// HasVIP 는 이 인프라에 VIP 대역이 있는지 봅니다. 없으면 노드 IP 를 확인할 필요가 없습니다.
func (in Infra) HasVIP() bool {
	return len(in.VIPs) > 0
}

// VIPFor 는 노드 IP 가 속한 VIP 대역을 찾습니다. 속한 대역이 없으면 false 입니다
// (그때는 인프라의 기본 DNS/NTP 를 씁니다). IPv4 로 바꿔 쓸 수 있는 IPv6(::ffff:a.b.c.d)도 봅니다.
func (in Infra) VIPFor(ip netip.Addr) (VIP, bool) {
	ip = ip.Unmap()
	for _, v := range in.VIPs {
		if v.Net.Contains(ip) {
			return v, true
		}
	}
	return VIP{}, false
}

// WithVIP 는 DNS/NTP 를 VIP 대역의 값으로 바꾼 인프라 사본을 돌려줍니다(렌더링과 ApplyScript 에 넘기는 용도).
func (in Infra) WithVIP(v VIP) Infra {
	in.DNS, in.NTP = v.DNS, v.NTP
	return in
}

// buildVIPs 는 infra.<이름>.vip.* 키를 읽습니다. 잘못된 키(오타 포함)와 값은 모두 모아서 돌려주며,
// 노드를 건드리기 전에 한꺼번에 알리려는 것입니다.
func buildVIPs(raw map[string]string, infra string) ([]VIP, []string) {
	p := "infra." + infra + ".vip"
	var probs []string
	names := map[string]bool{}
	var keys []string
	for k := range raw {
		if k == p || strings.HasPrefix(k, p+".") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	const usage = "infra.<이름>.vip.<VIP 이름>.net / .dns / .ntp 형식으로 쓰십시오"
	for _, k := range keys {
		parts := strings.Split(strings.TrimPrefix(strings.TrimPrefix(k, p), "."), ".")
		if k == p || len(parts) != 2 {
			probs = append(probs, fmt.Sprintf("%s: 알 수 없는 키입니다 (%s)", k, usage))
			continue
		}
		if msg := CheckVIPName(parts[0]); msg != "" {
			probs = append(probs, k+": "+msg)
			continue
		}
		known := false
		for _, a := range vipAttrs {
			known = known || a == parts[1]
		}
		if !known {
			probs = append(probs, fmt.Sprintf("%s: 알 수 없는 항목 %q 입니다 (net, dns, ntp 만 쓸 수 있습니다)", k, parts[1]))
		}
		names[parts[0]] = true
	}

	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)

	var vips []VIP
	for _, n := range sorted {
		kp := p + "." + n + "."
		v := VIP{Name: n}
		bad := false
		add := func(key, msg string) {
			bad = true
			probs = append(probs, fmt.Sprintf("%s%s: %s", kp, key, msg))
		}
		if s := raw[kp+"net"]; s == "" {
			add("net", "비어 있거나 없습니다 (IPv4 CIDR 하나, 예: 10.1.10.0/24)")
		} else if pf, msg := ParseVIPNet(s); msg != "" {
			add("net", msg)
		} else {
			v.Net = pf
		}
		for _, a := range []struct {
			key string
			dst *[]string
		}{{"dns", &v.DNS}, {"ntp", &v.NTP}} {
			list := splitList(raw[kp+a.key])
			switch {
			case len(list) == 0:
				add(a.key, "비어 있거나 없습니다 (1~3개 필요)")
			case len(list) > 3:
				add(a.key, fmt.Sprintf("1~3개까지 쓸 수 있습니다 (%d개)", len(list)))
			default:
				*a.dst = list
			}
		}
		if !bad {
			vips = append(vips, v)
		}
	}

	// 같은 인프라 안의 대역은 서로 겹치면 안 됩니다(겹치면 노드 하나에 대역이 둘이 됩니다).
	for i := range vips {
		for j := i + 1; j < len(vips); j++ {
			if vips[i].Net.Overlaps(vips[j].Net) {
				probs = append(probs, fmt.Sprintf("%s.%s.net 과 %s.%s.net 이 겹칩니다 (%s, %s)",
					p, vips[i].Name, p, vips[j].Name, vips[i].Net, vips[j].Net))
			}
		}
	}
	return vips, probs
}

// CheckVIPName 은 VIP 이름을 검사합니다. 문제가 있으면 안내를 돌려줍니다.
func CheckVIPName(s string) string {
	if !nameRe.MatchString(s) {
		return fmt.Sprintf("VIP 이름 %q 에는 영문, 숫자, _, - 만 쓸 수 있습니다", s)
	}
	// NODE, CHECK 줄에서 기본값(default)과 모름(none)을 뜻하는 이름입니다.
	if strings.EqualFold(s, "default") || strings.EqualFold(s, "none") {
		return fmt.Sprintf("VIP 이름으로 %q 는 쓸 수 없습니다 (기본값과 모름을 뜻하는 말입니다)", s)
	}
	return ""
}

// ParseVIPNet 은 net 값(IPv4 CIDR 하나)을 읽습니다. 문제가 있으면 안내를 돌려줍니다.
func ParseVIPNet(s string) (netip.Prefix, string) {
	if strings.Contains(s, ",") {
		return netip.Prefix{}, fmt.Sprintf("CIDR 를 하나만 쓸 수 있습니다: %q (대역이 더 필요하면 VIP 이름을 따로 만드십시오)", s)
	}
	pf, err := netip.ParsePrefix(s)
	if err != nil || !pf.Addr().Is4() {
		return netip.Prefix{}, fmt.Sprintf("IPv4 CIDR 형식이 아닙니다: %q (예: 10.1.10.0/24)", s)
	}
	if m := pf.Masked(); m != pf {
		return netip.Prefix{}, fmt.Sprintf("호스트 비트가 들어 있습니다: %q (대역 주소는 %s 로 쓰십시오)", s, m)
	}
	return pf, ""
}
