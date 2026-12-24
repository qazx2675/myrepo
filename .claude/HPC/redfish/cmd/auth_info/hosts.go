package main

// hosts.go — hosts 파일(기본 /etc/hosts, -hosts 나 m 메뉴로 바꿈)로 서버 이름과 IP 를 맞춥니다. DNS 서버에는 묻지 않습니다.
//   hostname  결과 파일의 이름. IP 만 있으면 hosts 에서 거꾸로 찾아 -m 을 뗀 이름, 없으면 "-"
//   서비스 IP  hosts 에서 hostname 의 주소
//   관리 IP    결과 파일의 ip 열 (biostool 이 실제로 접속한 BMC 주소)

import (
	"net"
	"os"
	"path/filepath"
	"strings"
)

const defaultHosts = "/etc/hosts"

// noHostsDetail 은 biostool 이 hosts 에서 이름을 찾지 못했을 때 detail 에 쓰는 앞부분입니다 (뒤에 찾은 이름).
const noHostsDetail = "hosts 에 없음: "

type hostsTable struct {
	path  string // 절대 경로. "" 는 defaultHosts
	ip    map[string]string
	names map[string][]string
}

// hosts 는 지금 쓰는 hosts 파일입니다.
var hosts hostsTable

func parseHostsTable(text string) (t hostsTable) {
	t.ip, t.names = map[string]string{}, map[string][]string{}
	for _, l := range strings.Split(text, "\n") {
		l, _, _ = strings.Cut(l, "#")
		f := strings.Fields(clean(strings.ReplaceAll(strings.TrimSpace(l), "\t", " ")))
		if len(f) < 2 {
			continue
		}
		a := net.ParseIP(f[0])
		if a == nil {
			continue
		}
		for _, n := range f[1:] {
			if k := strings.ToLower(n); t.ip[k] == "" { // 같은 이름이 또 나오면 먼저 나온 줄 (biostool 과 같음)
				t.ip[k] = a.String()
			}
			t.names[a.String()] = append(t.names[a.String()], n)
		}
	}
	return t
}

// useHosts 는 hosts 파일을 읽어 지금 쓰는 표로 정합니다. "" 는 기본 파일이고, 기본 파일을 못 읽는 것은 오류가 아닙니다.
func useHosts(path string) error {
	if path == "" || path == defaultHosts {
		b, _ := os.ReadFile(defaultHosts)
		hosts = parseHostsTable(string(b))
		return nil
	}
	p, err := filepath.Abs(path) // 스크립트는 툴 폴더에서 실행된다
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	hosts = parseHostsTable(string(b))
	hosts.path = p
	return nil
}

func hostsPath() string {
	if hosts.path == "" {
		return defaultHosts
	}
	return hosts.path
}

// hostsArgs 는 스크립트에 넘길 옵션입니다 (기본 파일이면 없음).
func hostsArgs() []string {
	if hosts.path == "" {
		return nil
	}
	return []string{"-hosts", hosts.path}
}

// splitHost 는 "이름:포트" 를 나눕니다. 포트가 없거나 443 이면 port 는 "".
func splitHost(h string) (name, port string) {
	port = hostPort(h)
	if port != "" || strings.HasSuffix(h, ":443") && strings.Count(h, ":") == 1 {
		h = h[:strings.LastIndexByte(h, ':')]
	}
	return strings.Trim(h, "[]"), port
}

// serverName 은 한 서버의 행들에서 화면에 보일 hostname 을 정합니다.
func serverName(rows []row) string {
	port := serverPort(rows)
	for _, r := range rows {
		if n, p := splitHost(r.host); r.host != "-" && net.ParseIP(n) == nil {
			if len(n) > 2 && strings.EqualFold(n[len(n)-2:], "-m") {
				n = n[:len(n)-2]
			}
			if p != "" {
				n += ":" + p
			}
			return n
		}
	}
	for _, r := range rows {
		if n := reverseName(normIP(r.ip)); n != "" {
			if port != "" {
				n += ":" + port
			}
			return n
		}
	}
	return "-"
}

// serverPort 는 결과의 hostname 열에 붙은 포트입니다 (없으면 "").
func serverPort(rows []row) string {
	for _, r := range rows {
		if _, p := splitHost(r.host); p != "" {
			return p
		}
	}
	return ""
}

// mgmtIP 는 접속한 BMC 주소입니다. 포트는 hostname 에 붙여 보이므로, hostname 이 "-" 일 때만 여기에 붙입니다.
func mgmtIP(rows []row, host string) string {
	for _, r := range rows {
		if r.ip == "-" {
			continue
		}
		if p := serverPort(rows); p != "" && host == "-" {
			return net.JoinHostPort(r.ip, p)
		}
		return r.ip
	}
	return "-"
}

// reverseName 은 hosts 에서 관리 IP 의 이름을 찾아 -m 을 뗍니다. -m 이 붙은 이름이 우선입니다.
func reverseName(ip string) string {
	names := hosts.names[ip]
	for _, n := range names {
		short, domain, dot := strings.Cut(n, ".")
		if b := trimM(short); b != short && b != "" {
			if dot {
				b += "." + domain
			}
			return b
		}
		if b := trimM(n); b != n && b != "" {
			return b
		}
	}
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

func trimM(s string) string {
	if n := len(s) - 2; n >= 0 && strings.EqualFold(s[n:], "-m") {
		return s[:n]
	}
	return s
}

// serviceIP 는 hosts 에서 hostname 의 주소입니다 (없으면 "-").
func serviceIP(host string) string {
	n, _ := splitHost(host)
	if a := hosts.ip[strings.ToLower(strings.TrimSuffix(n, "."))]; a != "" {
		return a
	}
	return "-"
}

// targetLine 은 재실행 목록의 한 줄입니다: "접속대상 hostname". 접속대상은 결과의 관리 IP 이고,
// IP 를 몰랐던 서버는 그때 찾던 이름(detail) 또는 hostname 입니다.
func targetLine(rows []row) string {
	name, _ := splitHost(serverName(rows))
	port := serverPort(rows)
	mgmt := ""
	for _, r := range rows {
		if r.ip != "-" {
			mgmt = r.ip
			break
		}
		if in, ok := strings.CutPrefix(r.detail, noHostsDetail); ok && in != "" && !strings.ContainsAny(in, " #") {
			mgmt = in
		}
	}
	switch {
	case mgmt == "":
		mgmt = name
		if port != "" {
			mgmt += ":" + port
		}
		return mgmt
	case net.ParseIP(mgmt) == nil: // 찾던 이름 (포트가 이미 붙어 있음)
	case port != "":
		mgmt = net.JoinHostPort(mgmt, port)
	}
	if name == "-" || strings.ContainsAny(name, " #") {
		return mgmt
	}
	return mgmt + " " + name
}
