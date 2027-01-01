package main

// 호스트 이름은 학습하지 않는다. 낱말 고르기, 조건 저장, 학습 기록, 점수 매기기에서 모두 이 파일을 거친다.
// 인프라구분을 호스트 이름으로 채우는 규칙, 범위 표기(0001~3)를 여러 대로 푸는 일도 여기서 한다.

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ---------- 인프라구분 ----------

// 기본 인프라구분 값. 사용자가 더한 규칙이 이보다 먼저다.
const (
	infraPrivate = "Private Cloud" // 물리 서버 이름 뒤에 ev01 이 붙은 VM
	infraCloud   = "Cloud"         // S 로 시작하는 호스트
	infraOnprem  = "On-Prem"       // 그 밖의 호스트. 저장값은 늘 이 글이고, 보이거나 쓸 때만 설정의 표기로 바꾼다
	infraMixed   = "OO"            // 한 행에 종류가 섞이면 사람이 정한다
)

// builtinInfra 는 인프라구분 목록에 늘 있는 값이다.
var builtinInfra = []string{infraCloud, infraOnprem, infraPrivate}

// 예전 판과 손으로 적은 한글 값은 영어 값 하나로 본다. 키는 infraKey 모양이다.
var infraAlias = map[string]string{"클라우드": infraCloud, "프라이빗클라우드": infraPrivate, "프리바이트클라우드": infraPrivate,
	"온프레미스": infraOnprem, "온프레미즈": infraOnprem, "on-premises": infraOnprem, "on-premise": infraOnprem, "on-prem": infraOnprem}

// infraKey 는 띄어쓰기와 대소문자를 무시하고 비교하는 키다.
func infraKey(v string) string { return strings.ToLower(strings.Join(strings.Fields(v), "")) }

// canonInfra 는 v 를 저장값으로 맞춘다. name 은 설정의 온프레미스 표기다. 비었으면 별칭만 본다.
func canonInfra(v, name string) string {
	k := infraKey(v)
	if c, ok := infraAlias[k]; ok {
		return c
	}
	if k != "" && k == infraKey(name) {
		return infraOnprem
	}
	return v
}

// showInfra 는 화면과 파일에 보일 글이다. 온프레미스 값만 설정의 표기로 바꾼다.
func showInfra(v, name string) string {
	if canonInfra(v, name) != infraOnprem {
		return v
	}
	if name == "" {
		return infraOnprem
	}
	return name
}

func (h *hostCfg) show(v string) string {
	if h == nil {
		return showInfra(v, "")
	}
	return showInfra(v, h.onprem)
}

// canonInfraRules 는 "모양 탭 값" 줄의 값을 저장값으로 맞춘다. lines 를 그 자리에서 바꾼다.
func canonInfraRules(lines []string, name string) []string {
	for i, line := range lines {
		if c := strings.Split(line, "\t"); len(c) >= 2 {
			c[1] = canonInfra(strings.TrimSpace(c[1]), name)
			lines[i] = strings.Join(c, "\t")
		}
	}
	return lines
}

// infraValues 는 설정과 기본 규칙에서 고를 수 있는 값이다. 설정의 목록이 먼저다.
func infraValues(cfg Settings) []string {
	var out []string
	for _, v := range cfg.Infra {
		out = append(out, showInfra(v, cfg.InfraOnpremName))
	}
	for _, r := range compileInfraRules(cfg.InfraRules) {
		out = append(out, showInfra(r.value, cfg.InfraOnpremName))
	}
	for _, v := range builtinInfra {
		out = append(out, showInfra(v, cfg.InfraOnpremName))
	}
	return distinct(out)
}

// vmRe 는 "물리 서버 이름 + 소문자 ev + 번호" 모양의 VM 이름이다.
var vmRe = regexp.MustCompile(`^(.*\d)ev\d{1,3}$`)

type infraRule struct {
	re    *regexp.Regexp
	value string
}

func compileInfraRules(lines []string) []infraRule {
	var out []infraRule
	for _, line := range lines {
		c := strings.Split(line, "\t")
		if len(c) >= 2 && strings.TrimSpace(c[0]) != "" && strings.TrimSpace(c[1]) != "" {
			out = append(out, infraRule{compileHostRule(strings.TrimSpace(c[0])).re, canonInfra(strings.TrimSpace(c[1]), "")})
		}
	}
	return out
}

func (h *hostCfg) infraOf(name string) string {
	if h != nil {
		for _, r := range h.infra {
			if r.re.MatchString(name) {
				return h.show(r.value)
			}
		}
	}
	switch {
	case vmRe.MatchString(name):
		return infraPrivate
	case strings.HasPrefix(strings.ToUpper(name), "S"):
		return infraCloud
	}
	return h.show(infraOnprem)
}

// infraFor 는 호스트 이름들의 인프라구분이다. 규칙에 맞는 이름이 없거나 기능을 껐으면 빈 글, 섞였으면 OO 다.
func (h *hostCfg) infraFor(names []string) string {
	if h != nil && h.noInfra {
		return ""
	}
	out := ""
	for _, n := range names {
		if _, ok := h.prefix(n); !ok {
			continue
		}
		switch v := h.infraOf(n); {
		case out == "":
			out = v
		case out != v:
			return infraMixed
		}
	}
	return out
}

// infraGuess 는 표의 칸에 넣을 값이다. 확실하지 않으면 설정의 기본값을 주고 why 에 이유를 준다.
// why 는 빈 글(확실), none(규칙에 맞는 이름이 없음), mixed(종류가 섞임)다. 기능을 껐으면 둘 다 빈 글이다.
func (h *hostCfg) infraGuess(names []string) (value, why string) {
	if h != nil && h.noInfra {
		return "", ""
	}
	switch v := h.infraFor(names); v {
	case "":
		return h.guess(), "none"
	case infraMixed:
		return h.guess(), "mixed"
	default:
		return v, ""
	}
}

// guess 는 판단이 어려울 때 넣을 값이다.
func (h *hostCfg) guess() string {
	if h == nil || h.def == "" {
		return h.show(infraOnprem)
	}
	return h.show(h.def)
}

// knownHosts 는 글에서 호스트 이름 규칙에 맞는 이름만 준다. 범위 표기는 풀어서 준다.
func (h *hostCfg) knownHosts(s string) []string {
	s = blankAll(blankAll(s, urlRe), emailRe)
	names, _ := h.find(h.expandRanges(s))
	return names
}

// ---------- 범위 표기 ----------

const maxRange = 1000

var rangeRe = regexp.MustCompile(`([A-Za-z][A-Za-z0-9-]*\d)\s*[~∼〜]\s*([A-Za-z0-9-]*\d)`)

// expandRanges 는 "S2SBR0001~0003", "S2SBR0001~3" 처럼 적은 범위를 이름 하나하나로 바꾼다.
// 앞이 호스트 이름이 아니거나 뒤가 날짜·시각 같으면 그대로 둔다.
func (h *hostCfg) expandRanges(s string) string {
	var b strings.Builder
	last := 0
	for _, m := range rangeRe.FindAllStringSubmatchIndex(s, -1) {
		first, second := s[m[2]:m[3]], s[m[4]:m[5]]
		if _, ok := h.prefix(first); !ok {
			continue
		}
		if rest := []rune(s[m[1]:]); len(rest) > 0 && strings.ContainsRune("시일월:./", rest[0]) {
			continue
		}
		head := strings.TrimRight(first, "0123456789")
		from := first[len(head):]
		to := second[len(strings.TrimRight(second, "0123456789")):]
		if other := second[:len(second)-len(to)]; other != "" && !strings.EqualFold(other, head) {
			continue
		}
		if len(to) > len(from) {
			continue
		}
		width := len(from)
		to = from[:width-len(to)] + to
		a, err1 := strconv.Atoi(from)
		z, err2 := strconv.Atoi(to)
		if err1 != nil || err2 != nil || z <= a || z-a >= maxRange {
			continue
		}
		var names []string
		for i := a; i <= z; i++ {
			n := strconv.Itoa(i)
			names = append(names, head+strings.Repeat("0", max(0, width-len(n)))+n)
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(strings.Join(names, ", "))
		last = m[1]
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// ---------- 호스트 이름 지우기 ----------

var wordishRe = regexp.MustCompile(`[A-Za-z0-9]+(?:[._-][A-Za-z0-9]+)*`)

func (h *hostCfg) isHostToken(t string) bool {
	parts := strings.FieldsFunc(t, func(r rune) bool { return r == '.' || r == '_' || r == '-' })
	for _, p := range append(parts, t) {
		if _, ok := h.prefix(p); ok {
			return true
		}
	}
	return false
}

// blankHosts 는 규칙에 맞는 호스트 이름을(뒤에 붙은 도메인까지) 빈칸으로 바꾼다. 점수와 학습 기록에 쓴다.
func (h *hostCfg) blankHosts(s string) string {
	return wordishRe.ReplaceAllStringFunc(s, func(t string) string {
		if h.isHostToken(t) {
			return " "
		}
		return t
	})
}

// blankNames 는 낱말을 고르기 전에 쓴다. 규칙에 없어도 숫자가 섞였거나 . _ - 로 이어진 영문은 이름으로 본다.
func (h *hostCfg) blankNames(s string) string {
	return wordishRe.ReplaceAllStringFunc(s, func(t string) string {
		if strings.IndexFunc(t, unicode.IsLetter) >= 0 && (strings.ContainsAny(t, "0123456789._-") || h.isHostToken(t)) {
			return " "
		}
		return t
	})
}

var sitePrefixRe = regexp.MustCompile(`^[A-Za-z]\d+`)

// hostPrefixes 는 글들에 나온 호스트의 앞부분("S2SBR" 과 "SBR")이다. 번호 없이 적어도 학습하지 않는다.
func (h *hostCfg) hostPrefixes(texts []string) map[string]bool {
	out := map[string]bool{}
	for _, text := range texts {
		names, _ := h.find(text)
		for _, n := range names {
			p, _ := h.prefix(n)
			for _, v := range []string{p, sitePrefixRe.ReplaceAllString(p, "")} {
				if len(v) >= 2 {
					out[strings.ToLower(v)] = true
				}
			}
		}
	}
	return out
}

// learnable 은 조건에 넣어도 되는 낱말만 남긴다.
func (h *hostCfg) learnable(words []string, known map[string]bool) []string {
	return slices.DeleteFunc(slices.Clone(words), func(w string) bool {
		low := strings.ToLower(strings.TrimSpace(w))
		return strings.TrimSpace(h.blankNames(w)) != strings.TrimSpace(w) || known[low]
	})
}

// hostContext 는 지금 아는 호스트 앞부분이다. 첨부한 인시던트와 과거 작업내용에서 모은다.
func (s *Server) hostContext(hr *hostCfg, more ...string) map[string]bool {
	texts := append(s.pool.Details(), more...)
	s.past.mu.Lock()
	past := s.past.past
	s.past.mu.Unlock()
	if past != nil {
		for _, h := range past.raw {
			texts = append(texts, h.Work)
		}
	}
	return hr.hostPrefixes(texts)
}

// blankBuiltin 은 설정 없이 기본 모양의 호스트 이름만 지운다. 과거 기록 색인에 쓴다.
func blankBuiltin(s string) string { return builtin.blankHosts(s) }

var builtin = &hostCfg{}

// ---------- 저장된 것 한 번 정리 ----------

const hostCleanVersion = 1

var twoDigits = regexp.MustCompile(`\d{2,}`)

// cleanHostLearning 은 이전 버전이 저장한 조건과 학습 기록에서 호스트 이름을 한 번 지운다. 지우기 전 자료를 옆에 복사해 둔다.
// 직접 만든 조건도 있을 수 있어, 확실한 이름(규칙에 맞거나, 아는 앞부분이거나, 숫자가 두 자리 넘게 섞인 것)만 지운다.
func (s *Server) cleanHostLearning(hist []HistRow) {
	d := s.st.Snapshot()
	if d.HostClean >= hostCleanVersion {
		return
	}
	hr := s.hostCfg()
	texts := make([]string, 0, len(hist))
	for _, h := range hist {
		texts = append(texts, h.Work)
	}
	for _, l := range d.Learned {
		texts = append(texts, l.Work)
	}
	known := hr.hostPrefixes(texts)
	isHost := func(w string) bool {
		return known[strings.ToLower(w)] || hr.isHostToken(w) || twoDigits.MatchString(w) && strings.IndexFunc(w, unicode.IsLetter) >= 0
	}
	dirty := func(d *Data) bool {
		if d.Settings != nil {
			for _, r := range d.Settings.Rules {
				if slices.ContainsFunc(r.Words, isHost) {
					return true
				}
			}
		}
		return slices.ContainsFunc(d.Learned, func(l Learned) bool { return hr.blankHosts(l.Work) != l.Work })
	}
	if dirty(&d) {
		b, err := os.ReadFile(s.st.path)
		if err != nil || os.WriteFile(strings.TrimSuffix(s.st.path, ".json")+".before-host-clean.json", b, 0o600) != nil {
			return // 복사해 두지 못하면 고치지 않는다
		}
	}
	s.st.Update(func(d *Data) {
		d.HostClean = hostCleanVersion
		if d.Settings != nil {
			cfg := d.Cfg()
			var rules []Rule
			changed := false
			for _, r := range cfg.Rules {
				kept := slices.DeleteFunc(slices.Clone(r.Words), isHost)
				changed = changed || len(kept) != len(r.Words)
				// "모두 있으면" 조건은 남은 낱말로 두고, 남은 낱말이 없으면 조건을 지운다
				if len(kept) > 0 {
					r.Words = kept
					rules = append(rules, r)
				}
			}
			if changed {
				cfg.Rules = append([]Rule{}, rules...)
				d.Settings, d.SettingsRev = &cfg, newSettingsRev(d.SettingsRev)
			}
		}
		for i := range d.Learned {
			d.Learned[i].Work = strings.Join(strings.Fields(hr.blankHosts(d.Learned[i].Work)), " ")
		}
	})
}
