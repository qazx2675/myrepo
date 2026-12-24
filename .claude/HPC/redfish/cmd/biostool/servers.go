package main

// servers.go — 대상이 같은 서버인지, 이름이 무엇인지 정하는 함수들 (점검과 계정 명령이 같이 씀).

import (
	"fmt"
	"io"
	"net"
	"strings"
	"unicode/utf8"
)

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
			if keep[i].Tag == "" && t.Tag != "" { // 뒤에 적은 줄에만 둘째 칸이 있으면 이어받는다
				keep[i].Tag, keep[i].Hostname, keep[i].group = t.Tag, t.Hostname, t.group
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
	names = nil
	for i, t := range dup {
		if t.Tag != "" && first[i].Tag != "" && t.Tag != first[i].Tag && len(names) < 5 {
			names = append(names, fmt.Sprintf("%s 는 %s (뒤에 적은 %s 는 쓰지 않음)", sanitizeDetail(first[i].Input), sanitizeDetail(first[i].Tag), sanitizeDetail(t.Tag)))
		}
	}
	if len(names) > 0 {
		fmt.Fprintf(w, "알림: 같은 서버에 태그가 두 개면 먼저 적은 것을 씁니다: %s\n", strings.Join(names, ", "))
	}
	return keep, dup
}

// normalizeAcctKey 는 상태 키(호스트 입력 정규화)를 돌려줍니다.
func normalizeAcctKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func acctClean(s string) string {
	return strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(s)
}

// acctDash 는 빈 값을 "-" 로 씁니다 (탭 칸이 비어 줄이 어긋나 보이지 않게). acctUnDash 는 그 반대.
func acctDash(s string) string {
	s = strings.TrimSpace(acctClean(s))
	if s == "" {
		return "-"
	}
	return s
}

func acctUnDash(s string) string {
	s = strings.TrimSpace(s)
	if s == "-" {
		return ""
	}
	return s
}

// fixInputOK 는 첫 열이 호스트 입력으로 쓸 만한지 봅니다 (손으로 고친 파일의 깨진 줄을 건너뛰기 위함).
func fixInputOK(s string) bool {
	if s == "" || len(s) > 253 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		ok := r == '.' || r == '-' || r == '_' || r == ':' || r == '[' || r == ']' || r == '%' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}
