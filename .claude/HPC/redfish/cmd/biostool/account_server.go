package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"strings"
)

// 화면의 대수는 계정 칸(user1·user2)이 아니라 서버 단위로 셉니다. 여기는 서버를 구분하는 함수들입니다.

// serverKey 는 같은 서버인지 보는 키입니다: 실제로 접속하는 IP(입력에 포트가 있으면 포트 포함),
// IP 를 모르면 정규화한 이름(소문자, 끝의 점·-m 을 뗌). 이름이 달라도 IP 가 같으면 한 서버, 이름이 비슷해도 IP 가 다르면 다른 서버입니다.
func serverKey(t Target) string {
	port := t.Port
	if port == "443" {
		port = ""
	}
	if t.IP == "" {
		// hostname(2번째 칸)은 아무 이름이나 적을 수 있어 접속할 이름(Input)으로 구분한다.
		name := t.Input
		if h, _, ok := splitPort(name); ok {
			name = h
		}
		name = strings.TrimSuffix(strings.ToLower(name), ".")
		short, domain, dot := strings.Cut(name, ".")
		if name = trimMgmt(short); dot {
			name = trimMgmt(name + "." + domain)
		}
		return "name:" + name + "|" + port
	}
	ip := t.IP
	if a := net.ParseIP(ip); a != nil {
		ip = a.String()
	}
	return ip + "|" + port
}

// noHostsDetail 은 hosts 파일에서 이름을 찾지 못한 서버의 detail 앞부분입니다 (뒤에 찾은 이름).
const noHostsDetail = "hosts 에 없음: "

// nameTargets 는 계정 명령의 hostname 을 정합니다. 접속 대상(IP)은 바꾸지 않습니다.
//
//   - 목록의 2번째 칸이 있으면 그것 (BIOS 명령에서는 같은 칸이 그룹 태그). -from·fix 처럼 다른 파일에서 읽은
//     대상은 userFile(user.txt)의 같은 줄에서 찾는다.
//   - 없으면 이름 입력은 -m 을 뗀 이름, IP 입력은 hosts 파일에서 거꾸로 찾은 이름(-m 뗌). 못 찾으면 IP 그대로.
func nameTargets(ts []Target, hostsPath, userFile string) {
	tags := map[string]string{}
	if lines, err := loadList(userFile); err == nil {
		for _, l := range lines {
			if f := strings.Fields(l); len(f) == 2 {
				tags[normalizeAcctKey(f[0])] = f[1]
			}
		}
	}
	byIP := map[string][]string{}
	if data, err := os.ReadFile(hostsPath); err == nil {
		byIP = parseHostNames(string(data))
	}
	for i := range ts {
		t := &ts[i]
		base, ip := targetBaseName(*t), net.ParseIP(t.IP)
		var names []string
		if ip != nil {
			names = byIP[ip.String()]
		}
		t.names = strings.Join(append([]string{base}, names...), " ")
		if t.Tag == "" {
			t.Tag = tags[normalizeAcctKey(t.Input)]
		}
		host := t.Tag
		if host == "" && net.ParseIP(base) != nil {
			host = mgmtBase(names)
		}
		if host == "" {
			continue
		}
		if t.Hostname = host; t.Port != "" {
			t.Hostname += ":" + t.Port
		}
	}
}

// parseHostNames 는 hosts 파일 텍스트에서 IP → 이름들(적힌 순서) 표를 만듭니다.
func parseHostNames(text string) map[string][]string {
	m := map[string][]string{}
	for _, raw := range strings.Split(text, "\n") {
		raw, _, _ = strings.Cut(raw, "#")
		f := strings.Fields(raw)
		if len(f) < 2 {
			continue
		}
		if ip := net.ParseIP(f[0]); ip != nil {
			m[ip.String()] = append(m[ip.String()], f[1:]...)
		}
	}
	return m
}

// mgmtBase 는 한 IP 의 이름들에서 서버 hostname 을 고릅니다: 이름-m (이름-m.도메인)이 있으면 -m 을 뗀 것, 없으면 첫 이름.
func mgmtBase(names []string) string {
	for _, n := range names {
		short, domain, dot := strings.Cut(n, ".")
		if b := trimMgmt(short); b != short && b != "" {
			if dot {
				b += "." + domain
			}
			return b
		}
		if b := trimMgmt(n); b != n && b != "" {
			return b
		}
	}
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// keys 는 rf.conf 의 host:<호스트> 나 상태 파일에서 이 서버를 찾을 때 쓰는 이름들입니다 (소문자).
func (t Target) keys() []string {
	var out []string
	add := func(k string) {
		if k = normalizeAcctKey(k); k != "" {
			out = append(out, k)
		}
	}
	add(t.Input)
	add(t.IP)
	// hostname 은 user.txt 둘째 칸일 수 있어, hosts 의 그 IP 이름이거나 적은 이름과 같을 때만 씁니다 (엉뚱한 서버의 host: 계정 적용 방지).
	name, _, ok := splitPort(t.Hostname)
	if !ok {
		name = t.Hostname
	}
	real := t.Tag == "" || name != t.Tag || strings.EqualFold(t.Hostname, trimMgmt(t.Input))
	for _, n := range strings.Fields(t.names) {
		real = real || strings.EqualFold(t.Hostname, n) || strings.EqualFold(t.Hostname, trimMgmt(n))
	}
	if t.Hostname != "" && real {
		add(t.Hostname)
		add(t.Hostname + "-m")
	}
	for _, n := range strings.Fields(t.names) {
		add(n)
		add(trimMgmt(n))
		add(trimMgmt(n) + "-m")
	}
	return out
}

// splitDup 은 대상을 서버마다 처음 것(keep)과 같은 서버를 다시 적은 것(dup)으로 나눕니다. first[i] 는 dup[i] 와 같은 서버인 keep 의 대상입니다.
func splitDup(ts []Target) (keep, dup, first []Target) {
	at := map[string]int{}
	for _, t := range ts {
		k := serverKey(t)
		if i, ok := at[k]; ok {
			if keep[i].Tag == "" && t.Tag != "" { // 뒤에 적은 줄에만 hostname 이 있으면 이어받는다
				keep[i].Tag, keep[i].Hostname = t.Tag, t.Hostname
			}
			dup, first = append(dup, t), append(first, keep[i])
			continue
		}
		at[k] = len(keep)
		keep = append(keep, t)
	}
	return keep, dup, first
}

// dedupeTargets 는 두 번 이상 적힌 서버를 처음 것만 남기고, 뺀 것을 w 에 알립니다.
// 같은 서버를 동시에 두 번 처리하면 로그인·생성·덮어쓰기가 한 BMC 에 두 번 나갑니다.
func dedupeTargets(w io.Writer, ts []Target) (keep, dup []Target) {
	keep, dup, first := splitDup(ts)
	if len(dup) == 0 {
		return keep, nil
	}
	var names []string
	for i, t := range dup {
		if i == 5 {
			names = append(names, "...")
			break
		}
		names = append(names, sanitizeDetail(t.Input)+"(="+sanitizeDetail(first[i].Input)+")")
	}
	fmt.Fprintf(w, "알림: 같은 서버(IP)가 두 번 이상 있어 %d줄을 뺐습니다: %s\n", len(dup), strings.Join(names, ", "))
	return keep, dup
}

// dropDupStates 는 상태 파일에서 같은 서버를 다시 적은 이름(dup)의 행을 뺍니다. 남는 이름(first)의 행이 없으면 그 행을 이어받습니다.
func dropDupStates(m map[string]*acctState, dup, first []Target) {
	for i := range dup {
		d, k := normalizeAcctKey(dup[i].Input), normalizeAcctKey(first[i].Input)
		st := m[d]
		if st == nil || d == k {
			continue
		}
		if m[k] == nil {
			st.Host = k
			m[k] = st
		}
		delete(m, d)
	}
}

// acctByServer 는 계정 칸을 서버별로 묶습니다 (처음 나온 순서).
func acctByServer(hs []*acctHost) [][]*acctHost {
	at := map[string]int{}
	var out [][]*acctHost
	for _, h := range hs {
		k := serverKey(h.Target)
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], h)
	}
	return out
}

// serverLabel 은 요약에 보일 서버 하나의 이름입니다. 계정 칸이 여럿이면 "호스트(user1, user2/권한)" 으로 합칩니다.
func serverLabel(g []*acctHost) string {
	if len(g) == 1 {
		return g[0].label()
	}
	names := make([]string, len(g))
	for i, h := range g {
		names[i] = sanitizeDetail(h.User)
		if h.spec != nil && h.spec.Second {
			names[i] += "/" + h.acctRole()
		}
	}
	return sanitizeDetail(g[0].Target.Hostname) + "(" + strings.Join(names, ", ") + ")"
}
