package config

import (
	"fmt"
	"regexp"
	"strings"
)

// 표준본으로 바꿀 때 도구가 관리하는 값 자리에 넣는 모양입니다. @template 샘플(ldap_config.conf.sample)과 같은 관례로,
// 값이 빈 변수는 renderLine 이 앞의 공백·쉼표와 함께 지우므로 URI·DNS·NTP 는 늘 세 칸을 씁니다.
const (
	baseURIs     = "{uri1} {uri2} {uri3}"
	baseSSSDURIs = baseURIs // apply_body.sh 가 sssd.conf 에도 공백으로 씁니다(미리보기가 실제와 같도록)
)

var (
	baseDNS = []string{"{dns1}", "{dns2}", "{dns3}"}
	baseNTP = []string{"{ntp1}", "{ntp2}", "{ntp3}"}
)

// BaseImport 는 노드에서 읽은 파일 하나를 표준본으로 바꾼 결과입니다.
type BaseImport struct {
	Body    string   // 표준본 본문(줄마다 \n 으로 끝남)
	Vars    int      // 넣은 변수 개수
	Secrets []string // 원래 파일에 있던 bindpw 값. 저장 전 검사(VerifyBase)에만 쓰고 출력하지 않습니다
}

// ConvertBase 는 노드에서 읽은 설정 파일에서 도구가 관리하는 값을 변수로 바꿉니다.
// 바꾸는 줄은 apply_body.sh 가 양식 없이 고치는 줄과 같습니다(없는 줄은 apply_body.sh 처럼 덧붙입니다).
//   - ldap.conf, nslcd.conf: URI(uri)/binddn/bindpw 줄 (set_directive: 첫 줄만 남기고 중복은 지움)
//   - autofs.conf: ldap_uri (set_kv)
//   - sssd.conf: [domain/ 섹션의 ldap_uri / ldap_default_bind_dn / ldap_default_authtok (set_ini_in_section)
//   - resolv.conf 의 nameserver, chrony.conf·ntp.conf 의 server·pool 줄 (set_line_list: 첫 자리에 세 줄)
//   - autofs_ldap_auth.conf 의 user/secret 값, auto.appl 의 /appl·/wappl 위치 (도구가 파일 전체를 씀)
func ConvertBase(logical, content string) (BaseImport, error) {
	c := &baseConv{path: logical, lines: splitBaseLines(content)}
	switch logical {
	case "/etc/openldap/ldap.conf":
		c.directive("URI", baseURIs, 3, false)
		c.directive("binddn", "{binddn}", 1, false)
		c.directive("bindpw", "{bindpw}", 1, true)
	case "/etc/nslcd.conf":
		c.directive("uri", baseURIs, 3, false)
		c.directive("binddn", "{binddn}", 1, false)
		c.directive("bindpw", "{bindpw}", 1, true)
	case "/etc/autofs.conf":
		c.kv("ldap_uri", "\""+baseURIs+"\"", 3)
	case "/etc/sssd/sssd.conf":
		for _, k := range []struct {
			key, val string
			n        int
		}{
			{"ldap_uri", baseSSSDURIs, 3},
			{"ldap_default_bind_dn", "{binddn}", 1},
			{"ldap_default_authtok", "{bindpw}", 1},
		} {
			if err := c.ini(k.key, k.val, k.n, k.key == "ldap_default_authtok"); err != nil {
				return BaseImport{}, err
			}
		}
	case "/etc/resolv.conf":
		c.lineList("nameserver", nil, baseDNS, "")
	case "/etc/chrony.conf", "/etc/ntp.conf":
		c.lineList("server", []string{"pool"}, baseNTP, "iburst")
	case "/etc/autofs_ldap_auth.conf":
		c.autofsAuth()
		if n := c.autofsSecretLeft(); n > 0 {
			return BaseImport{}, fmt.Errorf("autofs_ldap_auth.conf 의 %d번째 줄 secret 값을 변수로 바꾸지 못했습니다. 노드에서 그 줄을 따옴표로 감싼 속성(secret=\"...\")으로 정리한 뒤 다시 불러오십시오", n)
		}
	case "/etc/auto.appl":
		c.autoAppl()
	default:
		return BaseImport{}, fmt.Errorf("표준본으로 불러올 수 없는 파일입니다: %s", logical)
	}
	body := strings.Join(c.lines, "\n")
	if len(c.lines) > 0 {
		body += "\n"
	}
	return BaseImport{Body: body, Vars: c.vars, Secrets: c.secrets}, nil
}

// shortSecret 보다 짧은 bindpw 는 본문 전체에서 찾으면 오탐이 많아 비밀번호 키 줄에서만 찾습니다.
const shortSecret = 4

// baseSecretKeyRe 는 bindpw 가 적히는 키 줄(ldap.conf·nslcd.conf 의 bindpw, sssd.conf 의 ldap_default_authtok, autofs_ldap_auth.conf 의 secret)입니다.
// 주석 처리된 줄도 값이 남아 있으면 안 되므로 앞의 # 도 허용합니다.
var baseSecretKeyRe = regexp.MustCompile(`(?i)^[\s#;]*(bindpw|ldap_default_authtok)\b|\bsecret\s*=`)

// secretKeyLine 은 키 줄 가운데 secret 이 들어 있는 첫 줄의 번호(1부터)를 돌려줍니다. 없으면 0 입니다.
func secretKeyLine(plain, secret string) int {
	for i, l := range strings.Split(plain, "\n") {
		if baseSecretKeyRe.MatchString(l) && strings.Contains(l, secret) {
			return i + 1
		}
	}
	return 0
}

// VerifyBase 는 저장하기 전에 표준본을 확인합니다.
//   - 원래 bindpw(secrets) 가 어디에도 남지 않아야 합니다(주석에 남은 옛 값 등). 값은 오류에 넣지 않습니다
//   - LoadBase 와 같은 줄 검사(모르는 변수처럼 보이는 {이름} 등)를 통과해야 합니다
func VerifyBase(logical, body string, secrets []string) error {
	// 우리가 넣은 변수 글자({bindpw} 등)와 우연히 겹치지 않도록 변수 자리는 빼고 찾습니다.
	plain := TemplateVarRe.ReplaceAllStringFunc(body, func(m string) string {
		for _, v := range templateVars {
			if m == "{"+v+"}" {
				return "\x00"
			}
		}
		return m
	})
	for _, s := range secrets {
		if s == "" {
			continue
		}
		if len(s) < shortSecret { // 짧은 값은 어디에나 우연히 들어 있으므로 키 줄만 봅니다
			if n := secretKeyLine(plain, s); n > 0 {
				return fmt.Errorf("원래 bindpw 가 %d번째 줄에 남아 있습니다(주석 등). 노드에서 그 줄을 정리한 뒤 다시 불러오십시오", n)
			}
			continue
		}
		if i := strings.Index(plain, s); i >= 0 {
			return fmt.Errorf("원래 bindpw 가 %d번째 줄에 남아 있습니다(주석 등). 노드에서 그 줄을 정리한 뒤 다시 불러오십시오",
				strings.Count(plain[:i], "\n")+1)
		}
	}
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("내용이 비어 있습니다")
	}
	if msg := checkBaseBody(logical, body); msg != "" {
		line, why, _ := strings.Cut(msg, ": ")
		return fmt.Errorf("%s번째 줄이 양식 규칙에 맞지 않습니다(변수처럼 보이는 중괄호 등): %s", line, why)
	}
	return nil
}

// baseConv 는 파일 하나를 줄 단위로 바꾸는 중간 상태입니다.
type baseConv struct {
	path    string
	lines   []string
	vars    int
	secrets []string
}

func splitBaseLines(content string) []string {
	s := strings.ReplaceAll(content, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func (c *baseConv) addSecret(v string) {
	if v != "" {
		c.secrets = append(c.secrets, v)
	}
}

// directive 는 apply_body.sh 의 set_directive 와 같습니다. 주석이 아니고 첫 필드가 key(대소문자 무시)인
// 줄 가운데 첫 줄만 'key 값' 으로 바꾸고 나머지는 지웁니다. 없으면 끝에 덧붙입니다.
func (c *baseConv) directive(key, val string, n int, secret bool) {
	var out []string
	done := false
	for _, l := range c.lines {
		s := strings.TrimLeft(l, " \t")
		first := s
		if i := strings.IndexAny(s, " \t"); i >= 0 {
			first = s[:i]
		}
		if !strings.HasPrefix(s, "#") && strings.EqualFold(first, key) {
			if secret {
				c.addSecret(strings.Trim(s[len(first):], " \t"))
			}
			if !done {
				out, done = append(out, key+" "+val), true
			}
			continue
		}
		out = append(out, l)
	}
	if !done {
		out = append(out, key+" "+val)
	}
	c.lines, c.vars = out, c.vars+n
}

// iniKey 는 'key = 값' 줄의 key 입니다(set_kv, set_ini_in_section 의 awk 와 같은 규칙).
func iniKey(s string) (key, val string) {
	key, val, _ = strings.Cut(s, "=")
	return strings.TrimRight(key, " \t"), strings.Trim(val, " \t")
}

// kv 는 set_kv 와 같습니다(autofs.conf). 주석이 아닌 'key = ...' 줄 중 첫 줄만 바꾸고, 없으면 끝에 덧붙입니다.
func (c *baseConv) kv(key, val string, n int) {
	var out []string
	done := false
	for _, l := range c.lines {
		s := strings.TrimLeft(l, " \t")
		if k, _ := iniKey(s); !strings.HasPrefix(s, "#") && k == key {
			if !done {
				out, done = append(out, key+" = "+val), true
			}
			continue
		}
		out = append(out, l)
	}
	if !done {
		out = append(out, key+" = "+val)
	}
	c.lines, c.vars = out, c.vars+n
}

// ini 는 set_ini_in_section 과 같습니다(sssd.conf 의 [domain/ 섹션). 첫 줄만 바꾸고, 없으면 그 섹션 끝에 넣습니다.
// [domain/ 섹션이 없으면 도구도 적용하지 못하므로 오류입니다.
func (c *baseConv) ini(key, val string, n int, secret bool) error {
	var out []string
	inSec, done, found := false, false, false
	for _, l := range c.lines {
		head := strings.TrimLeft(l, " \t")
		if strings.HasPrefix(head, "[") {
			if inSec && !done {
				out, done = append(out, key+" = "+val), true
			}
			inSec = strings.HasPrefix(head, "[domain/")
			found = found || inSec
			out = append(out, l)
			continue
		}
		if inSec && !strings.HasPrefix(head, "#") && !strings.HasPrefix(head, ";") {
			if k, v := iniKey(head); k == key {
				if secret {
					c.addSecret(v)
				}
				if !done {
					out, done = append(out, key+" = "+val), true
				}
				continue
			}
		}
		out = append(out, l)
	}
	if !found {
		return fmt.Errorf("[domain/...] 섹션이 없습니다 (sssd 를 쓰지 않는 노드로 보입니다)")
	}
	if inSec && !done {
		out = append(out, key+" = "+val)
	}
	c.lines, c.vars = out, c.vars+n
	return nil
}

// lineList 는 set_line_list 와 같습니다. key(와 also) 로 시작하는 줄을 모두 지우고 첫 자리에 vals 를
// 한 줄씩 넣습니다. 그런 줄이 없으면 끝에 덧붙입니다.
func (c *baseConv) lineList(key string, also, vals []string, opts string) {
	emit := func(out []string) []string {
		for _, v := range vals {
			l := key + " " + v
			if opts != "" {
				l += " " + opts
			}
			out = append(out, l)
		}
		return out
	}
	var out []string
	seen := false
	for _, l := range c.lines {
		s := strings.TrimLeft(l, " \t\v\f\r")
		hit := false
		for _, k := range append([]string{key}, also...) {
			hit = hit || strings.HasPrefix(s, k+" ") || strings.HasPrefix(s, k+"\t")
		}
		if !hit {
			out = append(out, l)
			continue
		}
		if !seen {
			out, seen = emit(out), true
		}
	}
	if !seen {
		out = emit(out)
	}
	c.lines, c.vars = out, c.vars+len(vals)
}

// autofsAttrRe 는 autofs_ldap_auth.conf 의 user="..." / secret="..." 속성입니다(작은따옴표와 따옴표 없는 값도 허용).
var autofsAttrRe = regexp.MustCompile(`\b(user|secret)(\s*=\s*)("[^"]*"|'[^']*'|[^\s"'<>]+)`)

// autofsSecretRe 는 변환한 뒤에도 값이 남았는지 보는 느슨한 secret 속성입니다.
var autofsSecretRe = regexp.MustCompile(`\bsecret\s*=\s*("[^"]*"|'[^']*'|[^\s"'<>]*)`)

var xmlUnescaper = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", "\"", "&apos;", "'", "&amp;", "&")

// autofsAuth 는 주석이 아닌 줄의 user/secret 값을 {binddn}/{bindpw} 로 바꿉니다.
func (c *baseConv) autofsAuth() {
	for i, l := range c.lines {
		if IsTemplateComment(c.path, l) {
			continue
		}
		c.lines[i] = autofsAttrRe.ReplaceAllStringFunc(l, func(m string) string {
			p := autofsAttrRe.FindStringSubmatch(m)
			q, v := "", p[3]
			if p[3][0] == '"' || p[3][0] == '\'' {
				q, v = p[3][:1], p[3][1:len(p[3])-1]
			}
			name := "{binddn}"
			if p[1] == "secret" {
				name = "{bindpw}"
				c.addSecret(v)
				if u := xmlUnescaper.Replace(v); u != v {
					c.addSecret(u)
				}
			}
			c.vars++
			return p[1] + p[2] + q + name + q
		})
	}
}

// autofsSecretLeft 는 변환 뒤에도 secret 값이 변수가 아닌 채 남은 첫 비주석 줄 번호(1부터)를 돌려줍니다. 없으면 0 입니다.
func (c *baseConv) autofsSecretLeft() int {
	for i, l := range c.lines {
		if IsTemplateComment(c.path, l) {
			continue
		}
		for _, m := range autofsSecretRe.FindAllStringSubmatch(l, -1) {
			if strings.Trim(m[1], "\"'") != "{bindpw}" {
				return i + 1
			}
		}
	}
	return 0
}

// autoAppl 은 /appl, /wappl 줄의 마지막 필드(저장소:경로)를 변수로 바꿉니다.
func (c *baseConv) autoAppl() {
	for i, l := range c.lines {
		f := strings.Fields(l)
		if len(f) < 2 || strings.HasPrefix(f[0], "#") {
			continue
		}
		val := ""
		switch f[0] {
		case "/appl":
			val = "{storage}:{mountpoint}"
		case "/wappl":
			val = "{storage}:{wappl_mount}"
		}
		last := f[len(f)-1]
		if val == "" || !strings.Contains(last, ":") {
			continue
		}
		at := strings.LastIndex(l, last)
		c.lines[i] = l[:at] + val + l[at+len(last):]
		c.vars += 2
	}
}
