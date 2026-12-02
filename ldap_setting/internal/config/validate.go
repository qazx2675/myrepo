package config

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 수동 입력 값의 검사입니다. 문제가 없으면 빈 문자열, 있으면 화면에 보일 이유를 돌려줍니다.
// bindpw 의 이유에는 입력한 값을 넣지 않습니다.

// CheckText 는 모든 값에 쓰는 검사입니다. 설정 파일에서 읽을 때 달라지거나 화면에 보이지 않는 글자를 막습니다.
func CheckText(s string) string {
	if !utf8.ValidString(s) {
		return "깨진 글자가 있습니다"
	}
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r':
			return "줄바꿈은 쓸 수 없습니다"
		case unicode.IsControl(r):
			return "제어문자(탭 포함)는 쓸 수 없습니다"
		case !unicode.IsPrint(r):
			return "눈에 보이지 않는 글자(특수 공백 등)는 쓸 수 없습니다"
		}
	}
	return ""
}

func checkNoSpace(s string) string {
	if msg := CheckText(s); msg != "" {
		return msg
	}
	if strings.Contains(s, " ") {
		return "공백은 쓸 수 없습니다"
	}
	return ""
}

// CheckName 은 사이트와 인프라 이름을 검사합니다.
func CheckName(s string) string {
	if !nameRe.MatchString(s) {
		return "영문, 숫자, _, - 만 쓸 수 있습니다"
	}
	return ""
}

// CheckIP 는 DNS 서버 주소를 검사합니다.
func CheckIP(s string) string {
	if a, err := netip.ParseAddr(s); err != nil || a.Zone() != "" {
		return "IP 주소가 아닙니다"
	}
	return ""
}

var (
	hostRe   = regexp.MustCompile("^[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?([.][A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?)*$")
	digitsRe = regexp.MustCompile("^[0-9.]+$")
)

// CheckHost 는 NTP 서버처럼 IP 또는 호스트명인 값을 검사합니다.
func CheckHost(s string) string {
	if CheckIP(s) == "" {
		return ""
	}
	if digitsRe.MatchString(s) {
		return "IP 주소가 아닙니다"
	}
	if len(s) > 253 || !hostRe.MatchString(s) {
		return "IP 또는 호스트명이 아닙니다"
	}
	return ""
}

// CheckURIHost 는 ldap:// 와 / 사이에 넣는 값(호스트명/IP, 필요하면 :포트)을 검사합니다. IPv6 은 [주소] 로 씁니다.
func CheckURIHost(s string) string {
	if strings.Contains(s, "://") || strings.HasSuffix(s, "/") {
		return "ldap:// 와 / 는 자동으로 붙습니다. 서버 이름이나 IP 만 입력하십시오"
	}
	port, hasPort := "", false
	if strings.HasPrefix(s, "[") {
		addr, rest, ok := strings.Cut(s[1:], "]")
		a, err := netip.ParseAddr(addr)
		if !ok || err != nil || !a.Is6() || a.Zone() != "" {
			return "[ ] 안에는 IPv6 주소만 쓸 수 있습니다"
		}
		if port, hasPort = strings.CutPrefix(rest, ":"); rest != "" && !hasPort {
			return "] 뒤에는 :포트만 쓸 수 있습니다"
		}
	} else {
		host := ""
		host, port, hasPort = strings.Cut(s, ":")
		if strings.Contains(port, ":") {
			return "IPv6 주소는 [주소] 또는 [주소]:포트로 쓰십시오"
		}
		if msg := CheckHost(host); msg != "" {
			return msg
		}
	}
	if hasPort {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
			return "포트는 1~65535 숫자로 쓰십시오"
		}
	}
	return ""
}

// CheckUID 는 binddn 의 uid 값만 검사합니다.
func CheckUID(s string) string {
	if strings.ContainsAny(s, ",=") {
		return "uid= 와 뒷부분은 자동으로 붙습니다. 계정 이름만 입력하십시오"
	}
	if msg := checkNoSpace(s); msg != "" {
		return msg
	}
	if strings.ContainsAny(s, "+\"\\<>;#") {
		return "계정 이름에 + \" \\ < > ; # 는 쓸 수 없습니다"
	}
	return ""
}

// CheckBindPW 는 bindpw 를 검사합니다. =, #, 따옴표 등은 그대로 저장됩니다.
func CheckBindPW(s string) string {
	if msg := CheckText(s); msg != "" {
		return msg
	}
	if strings.TrimSpace(s) != s {
		return "앞뒤 공백은 쓸 수 없습니다"
	}
	return ""
}

// CheckStorage 는 auto.appl 의 storage(서버 이름 또는 IPv4)를 검사합니다. 체크는 : 나 / 앞까지를 storage 로 읽습니다.
func CheckStorage(s string) string {
	if strings.ContainsAny(s, ":/") {
		return "storage 이름만 입력하십시오 (경로는 mountpoint 칸에 입력)"
	}
	return CheckHost(s)
}

// CheckMount 는 auto.appl 의 원격 경로를 검사합니다.
func CheckMount(s string) string {
	if !strings.HasPrefix(s, "/") {
		return "/ 로 시작하는 경로를 입력하십시오"
	}
	if msg := checkNoSpace(s); msg != "" {
		return msg
	}
	if strings.ContainsAny(s, ":#&\"\\") {
		return "경로에 : # & \" \\ 는 쓸 수 없습니다"
	}
	return ""
}

// ParseOrder 는 쉼표로 구분한 URI 순서를 나눕니다(설정 파일을 읽을 때와 같은 규칙).
func ParseOrder(s string) []string { return splitList(s) }

// CheckOrder 는 URI 순서를 검사합니다. 값이 있는 URI 는 모두 넣어야 하고, 값이 없는(NONE) uri3 은 넣어도 됩니다.
func CheckOrder(order []string, in Infra) string {
	if len(order) == 0 {
		return "값이 필요합니다"
	}
	if msg := checkOrderKeys(order); msg != "" {
		return msg
	}
	if missing := missingURIs(in, order); len(missing) > 0 {
		return fmt.Sprintf("%s 가 빠져 있습니다 (값이 있는 URI 는 모두 넣어야 합니다)", strings.Join(missing, ", "))
	}
	return ""
}

// checkOrderKeys 는 순서에 uri1~uri3 만 중복 없이 있는지 봅니다.
func checkOrderKeys(order []string) string {
	used := map[string]bool{}
	for _, key := range order {
		if !isURIKey(key) {
			return fmt.Sprintf("%q 는 uri1, uri2, uri3 중 하나여야 합니다", key)
		}
		if used[key] {
			return fmt.Sprintf("%q 가 두 번 들어 있습니다", key)
		}
		used[key] = true
	}
	return ""
}
