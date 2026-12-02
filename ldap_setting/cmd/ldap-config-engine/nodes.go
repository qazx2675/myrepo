package main

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"ldap-automation/internal/asset"
	"ldap-automation/internal/config"
	"ldap-automation/internal/remote"
)

// NODE 줄의 ip_src 값. IP 를 어디서 알았는지입니다.
const (
	ipFromFile  = "file"  // -host-file 의 두 번째 열(새 IP)
	ipFromProbe = "probe" // gossh 접속에 쓰인 노드 쪽 IP (SSH_CONNECTION 의 세 번째 값)
	ipUnknown   = "none"  // 알지 못함(VIP 대역이 없는 인프라는 확인하지 않음)
)

// node 는 적용할 노드 한 대와, 어떤 DNS/NTP 묶음을 쓸지 정하는 데 쓴 정보입니다.
type node struct {
	asset.Entry // Host, Site, Source(사이트를 어디서 찾았는지), IP(-host-file 의 새 IP)

	ip      netip.Addr // 유효하지 않으면 모름
	ipSrc   string     // ipFromFile, ipFromProbe, ipUnknown
	vip     string     // 속한 VIP 대역 이름. 기본값을 쓰면 빈 문자열
	failMsg string     // 비어 있지 않으면 IP 를 확인하지 못해 이 노드는 바꾸지 않음
}

// newNodes 는 대상을 노드로 만듭니다. -host-file 의 새 IP 는 이미 형식을 확인했습니다.
func newNodes(targets []asset.Entry) []*node {
	nodes := make([]*node, 0, len(targets))
	for _, e := range targets {
		n := &node{Entry: e, ipSrc: ipUnknown}
		if a, err := netip.ParseAddr(e.IP); err == nil {
			n.ip, n.ipSrc = a, ipFromFile
		}
		nodes = append(nodes, n)
	}
	sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].Host < nodes[j].Host })
	return nodes
}

// resolveVIPs 는 VIP 대역이 있는 인프라의 노드마다 쓸 대역을 정합니다.
// IP 는 -host-file 의 새 IP 를 먼저 쓰고, 없는 노드만 gossh 로 접속해 확인합니다.
// 확인하지 못한 노드는 failMsg 를 남깁니다. 기본 DNS/NTP 로 대신 적용하지 않습니다.
func resolveVIPs(nodes []*node, in config.Infra, ro remote.Options) {
	var need []*node
	for _, n := range nodes {
		if !n.ip.IsValid() {
			need = append(need, n)
		}
	}
	if len(need) > 0 {
		probeIPs(need, ro)
	}
	for _, n := range nodes {
		if !n.ip.IsValid() {
			if n.failMsg == "" {
				n.failMsg = "노드 IP 를 알 수 없어 VIP 대역을 정하지 못했습니다"
			}
			continue
		}
		if v, ok := in.VIPFor(n.ip); ok {
			n.vip = v.Name
		}
	}
}

// probeIPs 는 gossh 로 접속해 노드마다 접속에 쓰인 노드 쪽 IP 를 읽습니다(읽기만 하고 바꾸지 않습니다).
// 접속 옵션(계정, 인증, 포트, 동시 접속 수, 타임아웃)은 적용 때와 같습니다.
func probeIPs(nodes []*node, ro remote.Options) {
	ro.Monitor = nil
	hosts := make([]string, 0, len(nodes))
	for _, n := range nodes {
		hosts = append(hosts, n.Host)
	}
	hostFile, cleanup, err := remote.WriteHostFile(hosts)
	if err != nil {
		for _, n := range nodes {
			n.failMsg = fmt.Sprintf("IP 확인용 호스트 목록 임시파일을 만들지 못했습니다: %v", err)
		}
		return
	}
	results, _, runErr := remote.Run(hostFile, remote.BuildProbeCommand(), ro)
	cleanup()

	byHost := map[string]remote.Result{}
	for _, r := range results {
		byHost[r.Host] = r
	}
	for _, n := range nodes {
		r, ok := byHost[n.Host]
		if !ok {
			n.failMsg = "IP 확인 실패: gossh 응답 없음 (접속하지 못했습니다)"
			if runErr != nil && len(results) == 0 {
				n.failMsg += fmt.Sprintf(": %v", runErr)
			}
			continue
		}
		a, err := remote.ParseProbe(r.Lines)
		if err != nil {
			n.failMsg = "IP 확인 실패: " + err.Error()
			continue
		}
		n.ip, n.ipSrc = a, ipFromProbe
	}
}

// vipByName 은 인프라의 VIP 대역을 이름으로 찾습니다.
func vipByName(in config.Infra, name string) config.VIP {
	for _, v := range in.VIPs {
		if v.Name == name {
			return v
		}
	}
	return config.VIP{}
}

// line 은 노드의 적용 조건을 한 줄로 나타냅니다. 다른 프로그램이 읽으므로 형식을 바꾸지 마십시오.
//
//	NODE|<호스트>|site=<사이트>|site_src=<asset|bm|default>|ip=<IP 또는 ->|ip_src=<file|probe|none>|vip=<default|VIP 이름|none>
//
// vip 는 쓸 DNS/NTP 묶음입니다. default 는 인프라 기본값(VIP 대역이 없거나 어느 대역에도 속하지 않음),
// 이름이면 그 대역의 값, none 은 IP 를 확인하지 못해 바꾸지 않는 노드입니다.
func (n *node) line() string {
	ip := "-"
	if n.ip.IsValid() {
		ip = n.ip.String()
	}
	return fmt.Sprintf("NODE|%s|site=%s|site_src=%s|ip=%s|ip_src=%s|vip=%s", n.Host, n.Site, n.Source, ip, n.ipSrc, n.vipName())
}

// vipName 은 NODE, CHECK 줄에 쓰는 DNS/NTP 묶음 이름입니다.
func (n *node) vipName() string {
	switch {
	case n.failMsg != "":
		return "none"
	case n.vip != "":
		return n.vip
	}
	return "default"
}

// group 은 같은 (사이트, VIP 대역)에 속해 같은 스크립트를 받는 노드들입니다.
type group struct {
	site  string
	vip   string // 기본값이면 빈 문자열
	hosts []string
}

// label 은 묶음의 화면 표시입니다. VIP 대역이 없으면 사이트 이름 그대로입니다.
func (g group) label() string {
	if g.vip == "" {
		return g.site
	}
	return g.site + "/" + g.vip
}

// groupNodes 는 바꿀 노드를 (사이트, VIP 대역)별로 묶어 사이트, 대역 순으로 돌려줍니다(기본값이 대역보다 먼저).
// IP 를 확인하지 못한 노드는 넣지 않습니다.
func groupNodes(nodes []*node) []group {
	idx := map[[2]string]int{}
	var gs []group
	for _, n := range nodes {
		if n.failMsg != "" {
			continue
		}
		k := [2]string{n.Site, n.vip}
		i, ok := idx[k]
		if !ok {
			i = len(gs)
			idx[k] = i
			gs = append(gs, group{site: n.Site, vip: n.vip})
		}
		gs[i].hosts = append(gs[i].hosts, n.Host)
	}
	sort.Slice(gs, func(i, j int) bool {
		if gs[i].site != gs[j].site {
			return gs[i].site < gs[j].site
		}
		return gs[i].vip < gs[j].vip
	})
	for i := range gs {
		sort.Strings(gs[i].hosts)
	}
	return gs
}

// siteLines 는 -show-sites 용으로, 노드가 쓰는 사이트마다 사이트 값 한 줄을 만듭니다(사이트 이름순).
//
//	SITE|<사이트>|order=<uri1,uri2,..>|uris=<최종 URI, 공백으로 구분>|storage=<값>|mountpoint=<값>|wappl_mount=<값 또는 ->
//
// bindpw 는 넣지 않습니다. 다른 프로그램이 읽는 형식이므로 바꾸지 마십시오.
func siteLines(in config.Infra, nodes []*node) []string {
	seen := map[string]bool{}
	var names []string
	for _, n := range nodes {
		if !seen[n.Site] {
			seen[n.Site] = true
			names = append(names, n.Site)
		}
	}
	sort.Strings(names)
	var out []string
	for _, name := range names {
		s, ok := in.Sites[name]
		if !ok {
			continue
		}
		wappl := s.WapplMount
		if wappl == "" {
			wappl = "-"
		}
		out = append(out, fmt.Sprintf("SITE|%s|order=%s|uris=%s|storage=%s|mountpoint=%s|wappl_mount=%s",
			name, strings.Join(s.URIOrder, ","), strings.Join(in.URIList(name), " "), s.Storage, s.Mountpoint, wappl))
	}
	return out
}
