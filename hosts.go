package main

// 호스트 이름 규칙. 규칙에 맞는 이름이 글에 있으면 그것만 호스트로 보고, 없으면 예전처럼 추측한다.
// 설정에서 더하는 모양: # 숫자 한 자, @ 영문 한 자, * 영문·숫자 아무 만큼, 나머지는 글자 그대로. 대소문자는 가리지 않는다.

import (
	"regexp"
	"slices"
	"strings"
)

type hostRule struct {
	re    *regexp.Regexp
	strip int // 이름 앞부분을 만들 때 뒤에서 떼는 숫자 자릿수. 0 이면 뒤의 숫자를 모두 뗀다
}

var builtinHostRules = []hostRule{
	{regexp.MustCompile(`(?i)^PM[A-Za-z-]*\d{5}$`), 5},          // PM 노드 + 숫자 5자리
	{regexp.MustCompile(`(?i)^[SPLDHCM][A-Za-z0-9]*\d{4}$`), 4}, // S2SBR0001, S3ABC0001 등
}

// hostCfg 는 설정에서 온 호스트 규칙과, 호스트 이름을 넣을 작업내용이다.
type hostCfg struct {
	rules []hostRule
	works map[string]bool
	loose bool // 1-3 을 끄면 PORT8080 같은 말도 호스트로 본다

	infra   []infraRule // 더한 인프라구분 규칙
	noInfra bool        // 인프라구분 자동 채우기를 껐다
	onprem  string      // 설정의 온프레미스 표기
	def     string      // 판단이 어려울 때 넣을 값(저장값)
}

func compileHostRule(p string) hostRule {
	var b strings.Builder
	b.WriteString("(?i)^")
	for _, r := range p {
		switch r {
		case '#':
			b.WriteString(`\d`)
		case '@':
			b.WriteString(`[A-Za-z]`)
		case '*':
			b.WriteString(`[A-Za-z0-9]*`)
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	return hostRule{regexp.MustCompile(b.String()), len(p) - len(strings.TrimRight(p, "#"))}
}

func newHostCfg(c Settings) *hostCfg {
	h := &hostCfg{works: map[string]bool{}}
	for _, p := range c.HostRules {
		h.rules = append(h.rules, compileHostRule(p))
	}
	for _, w := range c.HostWorks {
		h.works[squash(w)] = true
	}
	h.infra = compileInfraRules(c.InfraRules)
	h.onprem, h.def = c.InfraOnpremName, c.InfraDefault
	return h
}

// featureOn 은 3번 화면에서 끄지 않은 자동 기능인지 본다.
func featureOn(d Data, key string) bool { return !slices.Contains(d.UI.Off, key) }

func (s *Server) hostCfg() *hostCfg {
	d := s.st.Snapshot()
	h := newHostCfg(d.Cfg())
	h.loose = !featureOn(d, "k13")
	h.noInfra = !featureOn(d, "infra")
	return h
}

// prefix 는 name 이 규칙에 맞으면 번호를 뗀 앞부분을 준다.
func (h *hostCfg) prefix(name string) (string, bool) {
	if m := vmRe.FindStringSubmatch(name); m != nil { // VM 이름은 물리 서버 이름의 앞부분을 쓴다
		if p, ok := h.prefix(m[1]); ok {
			return p, true
		}
	}
	var all []hostRule
	if h != nil {
		all = append(all, h.rules...)
	}
	for i, r := range append(all[:len(all):len(all)], builtinHostRules...) {
		// 사용자가 더한 규칙은 그대로 믿고, 기본 규칙은 PORT8080·DISK0001 같은 장치명을 거른다
		builtin := i >= len(all)
		if r.re.MatchString(name) && !incNoRe.MatchString(name) && !(builtin && (h == nil || !h.loose) && notHostRe.MatchString(name)) {
			p := name
			if r.strip > 0 && len(p) >= r.strip {
				p = p[:len(p)-r.strip]
			} else {
				p = strings.TrimRight(p, "0123456789")
			}
			return strings.TrimRight(p, "-_"), true
		}
	}
	return "", false
}

// find 는 글에서 규칙에 맞는 이름을 나온 차례로 준다. a-b 처럼 이어 적은 것이 있으면 rng 가 참이다.
func (h *hostCfg) find(s string) (names []string, rng bool) {
	for _, tok := range tokenRe.FindAllString(s, -1) {
		if _, ok := h.prefix(tok); ok {
			names = append(names, tok)
			continue
		}
		n := 0
		for _, part := range strings.Split(tok, "-") {
			if _, ok := h.prefix(part); ok {
				names = append(names, part)
				n++
			}
		}
		rng = rng || n >= 2
	}
	return distinct(names), rng
}

// joinPrefixes 는 여러 대를 "SBR,SPR" 처럼 이름 앞부분만 빈칸 없이 콤마로 잇는다. IP 가 섞였으면 빈 글이다.
func (h *hostCfg) joinPrefixes(names []string) string {
	var out []string
	for _, n := range names {
		if ipRe.MatchString(n) {
			return ""
		}
		p, ok := h.prefix(n)
		if !ok {
			p = strings.TrimRight(strings.TrimRight(n, "0123456789"), "-_")
		}
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}
