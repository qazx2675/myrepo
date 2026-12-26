// Package dhcp 는 /user/caedhcp/{3옥텟} 형식의 ISC DHCP 설정 파일에서
// "host <이름> { hardware ethernet ..; fixed-address ..; }" 블록을 읽는다.
// 파일명은 IPv4 앞 3옥텟까지만 쓴다 (10.10.10.15 → "10.10.10", ".0" 을 붙이지 않음).
// vm_verifier 의 dhcp 패키지와 같은 규격이다.
package dhcp

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// DefaultRoot 는 DHCP 대역 파일이 있는 기본 폴더이다.
const DefaultRoot = "/user/caedhcp"

// Record 는 호스트 하나의 MAC/IP 이다.
type Record struct {
	Host, MAC, IP string
}

var (
	blockRe = regexp.MustCompile(`(?s)host\s+([^\s{]+)\s*\{(.*?)\}`)
	macRe   = regexp.MustCompile(`hardware\s+ethernet\s+([0-9a-fA-F:.-]+)\s*;`)
	ipRe    = regexp.MustCompile(`fixed-address\s+([0-9.]+)\s*;`)
	nameRe  = regexp.MustCompile(`option\s+host-name\s+"?([^";\s]+)"?\s*;`)
)

// Table 은 파일 하나를 파싱한 결과이다.
type Table struct {
	ByHost map[string]Record
	ByIP   map[string]Record
}

func stripComments(s string) string {
	var b strings.Builder
	for _, ln := range strings.Split(s, "\n") {
		if i := strings.Index(ln, "#"); i >= 0 {
			ln = ln[:i]
		}
		b.WriteString(ln)
		b.WriteByte('\n')
	}
	return b.String()
}

// Parse 는 설정 파일 내용을 해석한다.
func Parse(data string) Table {
	t := Table{ByHost: map[string]Record{}, ByIP: map[string]Record{}}
	for _, m := range blockRe.FindAllStringSubmatch(stripComments(data), -1) {
		r := Record{Host: strings.TrimSpace(m[1])}
		if mm := macRe.FindStringSubmatch(m[2]); mm != nil {
			r.MAC = strings.ToLower(mm[1])
		}
		if im := ipRe.FindStringSubmatch(m[2]); im != nil {
			r.IP = im[1]
		}
		t.ByHost[r.Host] = r
		if nm := nameRe.FindStringSubmatch(m[2]); nm != nil {
			if _, ok := t.ByHost[nm[1]]; !ok {
				t.ByHost[nm[1]] = r
			}
		}
		if r.IP != "" {
			t.ByIP[r.IP] = r
		}
	}
	return t
}

// Prefix3 는 IPv4 앞 3옥텟을 돌려준다 ("1.1.1.1" → "1.1.1").
func Prefix3(ip string) (string, error) {
	p := strings.Split(ip, ".")
	if len(p) != 4 {
		return "", fmt.Errorf("IPv4 형식이 아님: %s", ip)
	}
	return strings.Join(p[:3], "."), nil
}

// Cache 는 실행 한 번 동안 대역 파일을 한 번만 읽도록 보관한다.
type Cache struct {
	Root string
	mu   sync.Mutex
	m    map[string]cacheEnt
}

type cacheEnt struct {
	t   Table
	err error
}

// NewCache 는 root 아래 대역 파일을 읽는 캐시를 만든다.
func NewCache(root string) *Cache {
	if root == "" {
		root = DefaultRoot
	}
	return &Cache{Root: root, m: map[string]cacheEnt{}}
}

// Table 은 ip 가 속한 대역 파일의 파싱 결과를 돌려준다.
func (c *Cache) Table(ip string) (Table, string, error) {
	p, err := Prefix3(ip)
	if err != nil {
		return Table{}, "", err
	}
	path := filepath.Join(c.Root, p)
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.m[path]; ok {
		return e.t, path, e.err
	}
	data, err := os.ReadFile(path)
	var t Table
	if err == nil {
		t = Parse(string(data))
	}
	c.m[path] = cacheEnt{t, err}
	return t, path, err
}

// Lookup 은 호스트 이름과 IP 로 MAC 을 찾는다. IP 가 먼저, 없으면 이름으로 찾는다.
func (c *Cache) Lookup(host, ip string) (Record, bool, error) {
	t, _, err := c.Table(ip)
	if err != nil {
		return Record{}, false, err
	}
	short := host
	if i := strings.Index(host, "."); i > 0 {
		short = host[:i]
	}
	// 1) 이름과 IP 가 모두 맞는 항목  2) IP 만 맞는 항목  3) fixed-address 가 없는 이름 항목
	// (다른 IP 가 적힌 이름 항목은 다른 NIC 나 옛 설정이다)
	for _, k := range []string{host, short} {
		if r, ok := t.ByHost[k]; ok && r.MAC != "" && r.IP == ip {
			return r, true, nil
		}
	}
	if r, ok := t.ByIP[ip]; ok && r.MAC != "" {
		return r, true, nil
	}
	for _, k := range []string{host, short} {
		if r, ok := t.ByHost[k]; ok && r.MAC != "" && r.IP == "" {
			return r, true, nil
		}
	}
	return Record{}, false, nil
}
