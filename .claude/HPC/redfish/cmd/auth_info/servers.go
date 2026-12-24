package main

// servers.go — 서버 단위 분류: user1·user2 계정이 둘 다 있는지 (왼쪽 "서버 분류" 4줄).

import (
	"net"
	"path/filepath"
	"strings"
)

// serverPrefix 로 시작하는 item 은 상태가 아니라 서버 분류입니다 (rows 는 서버 1대가 1줄).
const serverPrefix = "*S:"

var serverGroups = []struct{ key, label, color string }{
	{serverPrefix + "BOTH", "둘 다 있음", "32"},
	{serverPrefix + "U1", "user1만 있음", "33"},
	{serverPrefix + "U2", "user2만 있음", "33"},
	{serverPrefix + "NONE", "둘 다 확인 안됨", "31"},
}

// present 는 계정이 있다고 확인된 상태입니다. SKIP_EXISTS 는 같은 이름이 있을 뿐 로그인이 확인되지 않아 넣지 않습니다.
var present = map[string]bool{"PRIMARY_OK": true, "PRESENT": true, "CREATED": true, "CHANGED": true, "PASS_RESET": true,
	"ROLE_UPDATED": true, "NEED_ROLE_UPDATE": true, "WOULD_ROLE_UPDATE": true, "ROLE_UPDATE_FAIL": true}

// confUser1, confUser2 는 bios.conf 의 user·user2 입니다 (tui 시작과 m 메뉴 뒤에 loadNames 로 읽음, 없으면 "").
var confUser1, confUser2 string

// loadNames 는 툴 폴더(account_create.sh 가 있는 곳)의 bios.conf 에서 계정 이름을 읽습니다.
func loadNames() {
	confUser1, confUser2 = "", ""
	if script, err := findScript(rerunScript); err == nil {
		conf, _ := confValues(filepath.Join(filepath.Dir(script), "bios.conf"))
		confUser1, confUser2 = conf["user"], conf["user2"]
	}
}

// accountNames 는 user1·user2 계정 이름입니다. bios.conf 의 이름이 우선입니다 (이름을 바꾸면 옛 이름의 결과는 완료가 아님).
// bios.conf 에 user 가 없으면 파일에서 계정이 2개인 첫 서버의 순서(user1 행이 먼저)를 씁니다.
func accountNames(order []string, by map[string][]row) (u1, u2 string) {
	if confUser1 != "" {
		return confUser1, confUser2
	}
	for _, h := range order {
		first := ""
		for _, r := range by[h] {
			switch {
			case r.account == "-":
			case first == "":
				first = r.account
			case r.account != first:
				return first, r.account
			}
		}
		if u1 == "" {
			u1 = first
		}
	}
	return u1, ""
}

// setServers 는 행마다 서버의 대표 hostname(srv)을 정합니다. 같은 IP 는 이름이 달라도 한 서버이고 (먼저 나온 이름이 대표),
// IP 가 없는 행은 같은 이름의 다른 행에서 IP 를 찾고, 그래도 없으면 정규화한 이름(normName)으로 구분합니다.
// ip 열은 biostool 이 실제로 접속한 BMC IP 입니다. hostname 에 ":포트" 가 있으면 포트까지 같아야 같은 서버입니다.
// srv 는 서버를 구분하는 이름이라, 이름이 같고 IP 가 다른 서버는 뒤에 key 를 붙입니다 (화면에는 row.host 를 씀).
func setServers(rows []row) {
	ip := map[string]string{} // 이름의 IP. 두 개 이상이면 "-" (IP 없는 행을 어느 쪽에도 붙이지 않음)
	for _, r := range rows {
		if n := normName(r.host); r.host != "-" && r.ip != "-" {
			if a := normIP(r.ip); ip[n] == "" {
				ip[n] = a
			} else if ip[n] != a {
				ip[n] = "-"
			}
		}
	}
	name := map[string]string{}
	keys := make([]string, len(rows))
	for i, r := range rows {
		n := normName(r.host)
		a := normIP(r.ip)
		// hosts 에 없는 서버는 detail 에 찾던 이름이 있음: hostname 열(user.txt 둘째 칸)이 같아도 그 이름으로 구분
		if f := strings.Fields(strings.TrimPrefix(r.detail, "hosts 에 없음: ")); a == "-" && strings.HasPrefix(r.detail, "hosts 에 없음: ") && len(f) > 0 {
			n = normName(strings.TrimRight(f[0], ",;"))
		}
		if a == "-" && ip[n] != "" {
			a = ip[n]
		}
		if keys[i] = "name:" + n; a != "-" {
			keys[i] = a + "|" + hostPort(r.host)
		} else {
			keys[i] = "name:" + n
		}
		if name[keys[i]] == "" && r.host != "-" {
			name[keys[i]] = r.host
		}
	}
	owner := map[string]string{}
	for i := range rows {
		s := name[keys[i]]
		if s == "" { // 이름이 없는 서버는 IP
			s = rows[i].ip
		}
		if o, ok := owner[s]; ok && o != keys[i] {
			s += "|" + keys[i]
		}
		owner[s] = keys[i]
		rows[i].srv, rows[i].key = s, keys[i]
	}
}

// align 은 새 행 nt 의 srv 를 이미 있는 행 t 에서 같은 서버가 쓰던 srv 로 맞춥니다: 같은 key, 없으면 t 에 한 대뿐인 같은 이름.
// 재실행하면 이름(IP → hostname)이나 IP 를 알게 되어 key·이름이 달라질 수 있습니다.
func align(t, nt []row) {
	byKey, byName := map[string]string{}, map[string]string{}
	for _, r := range t {
		byKey[r.key] = r.srv
		if r.host == "-" {
			continue
		}
		if n := normName(r.host); byName[n] == "" || byName[n] == r.srv {
			byName[n] = r.srv
		} else {
			byName[n] = "|" // 여러 대
		}
	}
	taken := map[string]bool{}
	for _, r := range nt {
		if s := byKey[r.key]; s != "" {
			taken[s] = true
		}
	}
	used := map[string]bool{}
	for _, s := range byKey {
		used[s] = true
	}
	for i := range nt {
		r := &nt[i]
		s := byKey[r.key]
		if s == "" && r.host != "-" {
			if s = byName[normName(r.host)]; s == "|" || taken[s] {
				s = ""
			}
		}
		switch {
		case s != "":
			r.srv = s
		case used[r.srv]: // 이름만 같은 다른 서버
			r.srv += "|" + r.key
		}
	}
}

func normIP(s string) string {
	if a := net.ParseIP(s); a != nil {
		return a.String()
	}
	return s
}

// normName 은 이름을 비교할 모양으로 바꿉니다: 소문자, 끝의 점과 BMC 접미사 -m 을 뗌 (이름-m, 이름-m.도메인).
func normName(h string) string {
	port := hostPort(h)
	h = strings.ToLower(h)
	if i := strings.LastIndexByte(h, ':'); port != "" || strings.HasSuffix(h, ":443") {
		h = h[:i]
	}
	h = strings.TrimSuffix(strings.TrimSuffix(h, "."), "-m")
	if short, domain, ok := strings.Cut(h, "."); ok {
		h = strings.TrimSuffix(short, "-m") + "." + domain
	}
	return h + "|" + port
}

// hostPort 는 "이름:포트" 의 포트입니다 (없거나 443 이면 "").
func hostPort(h string) string {
	i := strings.LastIndexByte(h, ':')
	if i < 0 || i == len(h)-1 || strings.Trim(h[i+1:], "0123456789") != "" {
		return ""
	}
	if strings.Contains(h[:i], ":") && !strings.HasSuffix(h[:i], "]") { // 괄호 없는 IPv6 주소
		return ""
	}
	if h[i+1:] == "443" {
		return ""
	}
	return h[i+1:]
}

// servers 는 행을 서버 1대가 1줄이 되게 합칩니다 (파일 순서). result 는 "user1=OK user2=NEED_CREATE" 처럼 계정 상태를 이은 것이고,
// 원래 행은 sub 에 남깁니다. u1·u2 는 user1·user2 의 계정 이름입니다.
func servers(rows []row) (out []row, u1, u2 string) {
	order, by := byHost(rows)
	u1, u2 = accountNames(order, by)
	at := map[string]int{}
	for _, r := range rows {
		i, ok := at[r.srv]
		if !ok {
			i = len(out)
			at[r.srv] = i
			out = append(out, row{srv: r.srv, key: r.key, ip: "-", vendor: "-", model: "-", account: "-", result: "-", detail: "-"})
		}
		s := &out[i]
		s.sub = append(s.sub, r)
		for _, f := range []struct {
			to   *string
			from string
		}{{&s.ip, r.ip}, {&s.vendor, r.vendor}, {&s.model, r.model}} {
			if *f.to == "-" {
				*f.to = f.from
			}
		}
	}
	for i := range out {
		out[i].host = serverName(out[i].sub)
		out[i].svc = serviceIP(out[i].host)
		out[i].ip = mgmtIP(out[i].sub, out[i].host)
		out[i].result, out[i].detail = combine(out[i].sub, u1, u2), details(out[i].sub, u1, u2)
	}
	return out, u1, u2
}

// roleName 은 계정을 user1·user2 로 부릅니다 (그 밖의 계정은 이름 그대로).
func roleName(account, u1, u2 string) string {
	switch account {
	case "-":
		return "-"
	case u1:
		return "user1"
	case u2:
		return "user2"
	}
	return account
}

// combine 은 한 서버의 계정 상태를 "user1=OK user2=NEED_CREATE" 로 잇습니다. 계정이 있다고 확인된 상태는 OK 입니다.
// 같은 계정의 다른 상태는 쉼표로, 계정이 안 적힌 행은 상태만 씁니다.
func combine(sub []row, u1, u2 string) string {
	var names []string
	by := map[string][]string{}
	for _, r := range sub {
		n, v := roleName(r.account, u1, u2), r.result
		if present[v] && classify(v) == catOK {
			v = "OK"
		}
		if _, ok := by[n]; !ok {
			names = append(names, n)
		}
		if !contains(by[n], v) {
			by[n] = append(by[n], v)
		}
	}
	parts := make([]string, len(names))
	for i, n := range names {
		if parts[i] = strings.Join(by[n], ","); n != "-" {
			parts[i] = n + "=" + parts[i]
		}
	}
	return strings.Join(parts, " ")
}

// details 는 확인되지 않은 계정의 사유를 잇습니다 (모두 확인됐으면 전체 행의 사유). 사유가 모두 같으면 한 번만 씁니다.
func details(sub []row, u1, u2 string) string {
	for _, onlyBad := range []bool{true, false} {
		var texts, why []string
		for _, r := range sub {
			if r.detail == "-" || onlyBad && present[r.result] {
				continue
			}
			if !contains(texts, r.detail) {
				texts = append(texts, r.detail)
			}
			w := r.detail
			if r.account != "-" {
				w = roleName(r.account, u1, u2) + ": " + w
			}
			if !contains(why, w) {
				why = append(why, w)
			}
		}
		if len(texts) == 1 {
			return texts[0]
		}
		if len(why) > 0 {
			return strings.Join(why, " | ")
		}
	}
	return "-"
}

// hit 은 서버의 hostname·서비스 IP·관리 IP 나 원래 행 중 하나라도 검색어에 맞는지 봅니다.
func hit(s row, q string) bool {
	if strings.Contains(strings.ToLower(s.host+"\t"+s.svc+"\t"+s.ip), strings.ToLower(q)) {
		return true
	}
	for _, r := range s.sub {
		if matches(r, q) {
			return true
		}
	}
	return false
}

func hasProblem(s row) bool {
	for _, r := range s.sub {
		if classify(r.result) != catOK {
			return true
		}
	}
	return false
}

func hasResult(rows []row, result string) bool {
	for _, r := range rows {
		if r.result == result {
			return true
		}
	}
	return false
}

// serverRows 는 합친 서버 목록(servers)을 serverGroups 순서로 나눕니다. 결과 행: account=user1 상태, result=user2 상태.
func serverRows(ss []row, u1, u2 string) [4][]row {
	var out [4][]row
	for _, s := range ss {
		s.account, s.result = "-", "-"
		var has1, has2 bool
		for _, r := range s.sub {
			switch r.account {
			case u1:
				has1 = has1 || present[r.result]
				s.account = r.result
			case u2:
				has2 = has2 || present[r.result]
				s.result = r.result
			}
		}
		g := 3
		switch {
		case has1 && has2:
			g = 0
		case has1:
			g = 1
		case has2:
			g = 2
		}
		out[g] = append(out[g], s)
	}
	return out
}
