package config

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// TemplatePaths 는 양식을 쓸 수 있는 파일입니다(툴이 관리하는 9개). sudo-ldap.conf 는 쓸 수 없습니다.
var TemplatePaths = []string{
	"/etc/openldap/ldap.conf",
	"/etc/autofs.conf",
	"/etc/autofs_ldap_auth.conf",
	"/etc/sssd/sssd.conf",
	"/etc/nslcd.conf",
	"/etc/resolv.conf",
	"/etc/chrony.conf",
	"/etc/ntp.conf",
	"/etc/auto.appl",
}

// templateVars 는 양식에 쓸 수 있는 변수 이름입니다.
var templateVars = []string{
	"uri1", "uri2", "uri3", "binddn", "bindpw",
	"dns1", "dns2", "dns3", "ntp1", "ntp2", "ntp3",
	"storage", "mountpoint", "wappl_mount",
}

// TemplateVarRe 는 양식 안의 변수를 찾습니다. { dns1 }, {dns-1}, {DNS1} 같은 오타도 걸려서
// 모르는 변수로 처리됩니다. {3}, {1,3}, ${a:-b} 처럼 이름이 아닌 중괄호는 변수가 아닙니다.
var TemplateVarRe = regexp.MustCompile(`\{([ \t]*[A-Za-z_][A-Za-z0-9_ .\t-]*)\}`)

// Template 은 설정 파일의 '@template <경로> [infra=<이름>]' ~ '@end' 블록 하나입니다.
type Template struct {
	Path  string
	Infra string // 비어 있으면 공통 양식
	Body  string // 블록 안의 원문. 주석과 빈 줄도 그대로이며 줄마다 \n 으로 끝납니다
	File  string // 설정 파일 이름 (오류 표시용)
	Line  int    // @template 줄 번호
}

// problem 은 설정 파일에서 찾은 오류 하나입니다.
type problem struct {
	line int
	msg  string
}

// problemsError 는 찾은 오류를 줄 번호 순서로 모두 담은 오류를 만듭니다.
func problemsError(path string, ps []problem) error {
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].line < ps[j].line })
	lines := make([]string, 0, len(ps))
	for _, p := range ps {
		lines = append(lines, fmt.Sprintf("%s:%d: %s", path, p.line, p.msg))
	}
	return fmt.Errorf("%s", strings.Join(lines, "\n"))
}

// parseConf 는 설정 파일을 key=value 설정과 양식 블록으로 나눕니다(같은 키는 마지막 값).
// 양식 블록 안의 줄은 절대 설정으로 읽지 않습니다.
func parseConf(path, data string) (map[string]string, []Template, []problem) {
	lines, templates, probs := parseLines(path, data)
	raw := map[string]string{}
	for _, l := range lines {
		raw[l.key] = l.value
	}
	return raw, templates, probs
}

// keyLine 은 양식 블록 밖의 key=value 한 줄입니다. 중복된 키도 모두 들어 있습니다.
type keyLine struct {
	line       int
	key, value string
}

func parseLines(path, data string) ([]keyLine, []Template, []problem) {
	var (
		keys      []keyLine
		templates []Template
		probs     []problem
		cur       *Template // 열려 있는 블록
		body      []string
	)
	add := func(line int, format string, args ...interface{}) {
		probs = append(probs, problem{line, fmt.Sprintf(format, args...)})
	}

	for i, text := range strings.Split(data, "\n") {
		n := i + 1
		text = strings.TrimSuffix(text, "\r")
		// 셸 쪽(ldap_check.sh 등)과 같은 기준으로 블록을 구분하도록 공백과 탭만 뗍니다.
		mark := strings.Trim(text, " \t\r")
		word, rest, _ := strings.Cut(strings.ReplaceAll(mark, "\t", " "), " ")

		if cur != nil && word != "@template" {
			if mark == "@end" {
				cur.Body = strings.Join(body, "")
				templates = append(templates, *cur)
				cur = nil
				continue
			}
			if msg := checkTemplateLine(cur.Path, text); msg != "" {
				add(n, "%s", msg)
			}
			body = append(body, text+"\n")
			continue
		}

		if word == "@template" {
			if cur != nil {
				add(cur.Line, "양식 블록이 닫히지 않았습니다 (%d번째 줄의 다음 @template 앞에 @end 가 없습니다)", n)
			}
			t, msg := parseTemplateHead(rest)
			if msg != "" {
				add(n, "%s", msg)
			}
			t.File, t.Line = path, n
			cur, body = &t, nil
			continue
		}

		s := strings.TrimSpace(text)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if mark == "@end" {
			add(n, "@end 앞에 열린 @template 이 없습니다")
			continue
		}
		if strings.HasPrefix(s, "@") {
			add(n, "알 수 없는 지시어입니다 (@template <경로> [infra=<이름>] 또는 @end 만 쓸 수 있습니다)")
			continue
		}
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			// 블록 밖으로 나온 양식 내용(비밀번호 포함)일 수 있으므로 줄 내용은 표시하지 않습니다.
			add(n, "'=' 가 없는 줄입니다")
			continue
		}
		keys = append(keys, keyLine{n, strings.TrimSpace(k), strings.TrimSpace(v)})
	}
	if cur != nil {
		add(cur.Line, "양식 블록이 닫히지 않았습니다 (@end 가 없습니다)")
	}

	// 같은 범위(공통 또는 같은 인프라)에 같은 파일의 양식이 둘 이상이면 오류입니다.
	first := map[[2]string]int{}
	for _, t := range templates {
		key := [2]string{t.Path, t.Infra}
		if t.Path == "" {
			continue // 경로가 잘못된 블록은 이미 오류로 남겼습니다.
		}
		if prev, dup := first[key]; dup {
			add(t.Line, "%s 의 %s 양식이 중복됩니다 (처음: %d번째 줄)", t.Path, t.Scope(), prev)
			continue
		}
		first[key] = t.Line
	}
	return keys, templates, probs
}

// parseTemplateHead 는 '@template' 뒤의 '<경로> [infra=<이름>]' 을 읽습니다.
// 문제가 있으면 안내를 돌려줍니다.
func parseTemplateHead(rest string) (Template, string) {
	f := strings.Fields(rest)
	if len(f) == 0 {
		return Template{}, "@template 뒤에 파일 경로가 없습니다"
	}
	ok := false
	for _, p := range TemplatePaths {
		ok = ok || p == f[0]
	}
	if !ok {
		return Template{}, fmt.Sprintf("양식을 쓸 수 없는 파일입니다: %s (쓸 수 있는 파일: %s)",
			f[0], strings.Join(TemplatePaths, ", "))
	}
	t := Template{Path: f[0]}
	if len(f) == 1 {
		return t, ""
	}
	name, isInfra := strings.CutPrefix(f[1], "infra=")
	if len(f) > 2 || !isInfra || name == "" {
		return Template{}, "형식이 잘못됐습니다. '@template <경로>' 또는 '@template <경로> infra=<이름>' 으로 쓰십시오"
	}
	t.Infra = name
	return t, ""
}

// checkTemplateLine 은 양식 한 줄에서 모르는 변수와 ldap.conf 의 대문자 키를 찾습니다.
func checkTemplateLine(path, line string) string {
	if IsTemplateComment(path, line) {
		return ""
	}
	var unknown []string
	for _, m := range TemplateVarRe.FindAllStringSubmatch(line, -1) {
		known := false
		for _, v := range templateVars {
			known = known || v == m[1]
		}
		if !known {
			unknown = append(unknown, m[0])
		}
	}
	if len(unknown) > 0 {
		return fmt.Sprintf("모르는 변수입니다: %s (쓸 수 있는 변수: {%s})",
			strings.Join(unknown, ", "), strings.Join(templateVars, "} {"))
	}
	if path == "/etc/openldap/ldap.conf" {
		if f := strings.Fields(line); len(f) > 0 {
			if l := strings.ToLower(f[0]); (l == "binddn" || l == "bindpw") && f[0] != l {
				return fmt.Sprintf("ldap.conf 양식의 %s 는 소문자 %s 로 써야 합니다", f[0], l)
			}
		}
	}
	if msg := checkBindpwPlacement(path, line); msg != "" {
		return msg
	}
	return ""
}

// secretKeyRe 는 비밀번호 키 이름의 끝 모양입니다. lib_common.sh 의 mask_secrets(key_end)와 같은 규칙입니다.
var (
	secretKeyRe = regexp.MustCompile(`(pw|pwd|pass|password|passphrase|secret|authtok|token|auth_header_value)[0-9]*$`)
	passwdRe    = regexp.MustCompile(`^[ \t]*[=:]`)
)

func isIdentByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_'
}

// SecretKeyEnd 는 줄에서 비밀번호 키 이름이 끝나는 위치(바이트 수)를 돌려줍니다. 없으면 0 입니다.
// lib_common.sh 의 mask_secrets 가 쓰는 awk 함수 key_end 와 같은 규칙이므로 한쪽을 고치면 다른 쪽도
// 고쳐야 합니다(render 패키지의 TestSecretKeyEndMatchesAwk 가 같은 줄로 두 쪽을 비교합니다).
// awk 는 LC_ALL=C 로 실행되므로 영문 대소문자만 소문자로 바꿉니다.
func SecretKeyEnd(s string) int {
	low := []byte(s)
	for i, c := range low {
		if c >= 'A' && c <= 'Z' {
			low[i] = c + 'a' - 'A'
		}
	}
	rest, off := string(low), 0
	for {
		i := 0
		for i < len(rest) && !isIdentByte(rest[i]) {
			i++
		}
		if i == len(rest) {
			return 0
		}
		j := i
		for j < len(rest) && isIdentByte(rest[j]) {
			j++
		}
		id := rest[i:j]
		off += j
		rest = rest[j:]
		if secretKeyRe.MatchString(id) || (id == "passwd" && passwdRe.MatchString(rest)) {
			return off
		}
	}
}

// bindpwMark 는 {bindpw} 자리에 넣어 위치를 찾는 표시입니다(영문·숫자라 키 이름 판정에 섞여 들어갑니다).
const bindpwMark = "Zq9Zq9"

// checkBindpwPlacement 는 {bindpw} 가 mask_secrets 가 항상 가리는 자리에만 있는지 봅니다.
// 가려지지 않는 자리에 쓰면, 다음 적용의 diff 에 이 줄에 든 예전 비밀번호가 그대로 나옵니다.
//   - 일반 파일: 같은 줄의 비밀번호 키 뒤(그 줄의 나머지는 모두 가려집니다)
//   - autofs_ldap_auth.conf: 비밀번호 키 뒤에 오는 따옴표 안의 값
//
// 줄을 완성했을 때의 모양으로 판정하려고 다른 변수는 x 로 바꾸고 {bindpw} 는 bindpwMark 로 바꿉니다.
func checkBindpwPlacement(path, line string) string {
	var b strings.Builder
	var at []int // bindpwMark 가 놓인 위치
	pos := 0
	for _, m := range TemplateVarRe.FindAllStringSubmatchIndex(line, -1) {
		b.WriteString(line[pos:m[0]])
		if line[m[2]:m[3]] == "bindpw" {
			at = append(at, b.Len())
			b.WriteString(bindpwMark)
		} else {
			b.WriteString("x")
		}
		pos = m[1]
	}
	if len(at) == 0 {
		return ""
	}
	b.WriteString(line[pos:])
	sample := b.String()

	if path == "/etc/autofs_ldap_auth.conf" {
		spans := secretValueSpans(sample)
		for _, a := range at {
			inside := false
			for _, sp := range spans {
				inside = inside || (a >= sp[0] && a+len(bindpwMark) <= sp[1])
			}
			if !inside {
				return "{bindpw} 는 비밀번호 키(secret, password 등) 뒤의 따옴표 안에만 쓸 수 있습니다. 그 밖의 자리는 diff 에서 가려지지 않아 예전 비밀번호가 보일 수 있습니다"
			}
		}
		return ""
	}
	end := SecretKeyEnd(sample)
	for _, a := range at {
		if end == 0 || a < end {
			return "{bindpw} 는 같은 줄의 비밀번호 키(bindpw, password, secret, authtok 등) 뒤에만 쓸 수 있습니다. 그 밖의 자리는 diff 에서 가려지지 않아 예전 비밀번호가 보일 수 있습니다"
		}
	}
	return ""
}

// secretValueSpans 는 줄에서 비밀번호 키 뒤에 오는 따옴표 안의 값 구간([시작, 끝))을 돌려줍니다.
// mask_secrets 의 xml_scan 과 같은 순서로 따라가며, 닫는 따옴표가 줄 안에 없으면 줄 끝까지입니다.
func secretValueSpans(s string) [][2]int {
	var spans [][2]int
	base := 0
	for {
		p := SecretKeyEnd(s[base:])
		if p == 0 {
			return spans
		}
		base += p
		i := strings.IndexAny(s[base:], "\"'")
		if i < 0 {
			return spans
		}
		q := s[base+i]
		base += i + 1
		j := strings.IndexByte(s[base:], q)
		if j < 0 {
			return append(spans, [2]int{base, len(s)})
		}
		spans = append(spans, [2]int{base, base + j})
		base += j + 1
	}
}

// IsTemplateComment 는 그 파일에서 주석인 줄인지 봅니다. 주석은 변수를 바꾸지 않고 그대로 씁니다.
func IsTemplateComment(path, line string) bool {
	s := strings.Trim(line, " \t")
	if s == "" {
		return false
	}
	switch path {
	case "/etc/autofs_ldap_auth.conf":
		return strings.HasPrefix(s, "<!--") && strings.HasSuffix(s, "-->") && strings.Count(s, "-->") == 1
	case "/etc/sssd/sssd.conf", "/etc/resolv.conf":
		return strings.ContainsAny(s[:1], "#;")
	case "/etc/chrony.conf":
		return strings.ContainsAny(s[:1], "#;!%")
	}
	return s[0] == '#'
}

// Scope 는 양식의 범위를 화면에 보일 이름으로 돌려줍니다.
func (t Template) Scope() string {
	if t.Infra == "" {
		return "공통"
	}
	return t.Infra + " 전용"
}

// resolveTemplates 는 인프라마다 쓸 양식을 정합니다(인프라 전용 → 공통).
// 설정에 없는 인프라를 적은 양식은 오류로 돌려줍니다.
func (c *Config) resolveTemplates(templates []Template) []problem {
	var probs []problem
	for _, t := range templates {
		if _, ok := c.Infras[t.Infra]; t.Infra != "" && !ok {
			probs = append(probs, problem{t.Line, fmt.Sprintf("양식의 인프라 %q 가 설정에 없습니다 (정의된 인프라: %s)",
				t.Infra, strings.Join(c.InfraNames(), ", "))})
		}
	}
	for name, in := range c.Infras {
		in.Templates = map[string]Template{}
		for _, scope := range []string{"", name} { // 전용 양식이 공통 양식을 덮어씁니다.
			for _, t := range templates {
				if t.Infra == scope {
					in.Templates[t.Path] = t
				}
			}
		}
		c.Infras[name] = in
	}
	return probs
}
