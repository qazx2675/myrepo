package main

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// SlotKind 는 문장 안 OO 자리의 종류다.
type SlotKind string

const (
	KindTarget SlotKind = "target"
	KindCount  SlotKind = "count"
	KindInfra  SlotKind = "infra"
	KindParen  SlotKind = "paren"
	KindOther  SlotKind = "other"
)

// Slot 은 양식 문장 안의 OO 자리 하나다. Marker 는 원래 표시(OO, ㅇㅇ, ○○)다.
type Slot struct {
	Kind   SlotKind `json:"kind"`
	Marker string   `json:"marker"`
}

func isMarkerRune(r rune) bool { return r == 'O' || r == '○' || r == 'ㅇ' }

func isASCIIAlnum(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func isHangul(r rune) bool { return r >= '가' && r <= '힣' }

// afterCountOK 는 "대" 뒤 글자가 단위로 끝나는지 본다. "대상", "대비" 같은 단어는 거른다.
func afterCountOK(rest []rune) bool {
	if len(rest) == 0 || !isHangul(rest[0]) {
		return true
	}
	return strings.ContainsRune("를을는은이가의도에와과만", rest[0])
}

// markerSpans 는 문장 안 마커의 [시작,끝) 룬 위치를 돌려준다.
// 마커는 O, ○, ㅇ 두 개 이상이며 앞뒤가 영문·숫자가 아니어야 한다.
func markerSpans(rs []rune) [][2]int {
	var spans [][2]int
	for i := 0; i < len(rs); {
		if !isMarkerRune(rs[i]) {
			i++
			continue
		}
		j := i
		for j < len(rs) && isMarkerRune(rs[j]) {
			j++
		}
		beforeOK := i == 0 || !isASCIIAlnum(rs[i-1])
		afterOK := j == len(rs) || !isASCIIAlnum(rs[j])
		if j-i >= 2 && beforeOK && afterOK {
			spans = append(spans, [2]int{i, j})
		}
		i = j
	}
	return spans
}

// SplitTemplate 은 양식 문장을 OO 자리 기준으로 나눈다. len(parts)==len(slots)+1.
func SplitTemplate(tpl string) (parts []string, slots []Slot) {
	rs := []rune(tpl)
	prev := 0
	for _, sp := range markerSpans(rs) {
		parts = append(parts, string(rs[prev:sp[0]]))
		slots = append(slots, Slot{Kind: slotKind(rs, sp), Marker: string(rs[sp[0]:sp[1]])})
		prev = sp[1]
	}
	parts = append(parts, string(rs[prev:]))
	return parts, slots
}

func slotKind(rs []rune, sp [2]int) SlotKind {
	rest := rs[sp[1]:]
	if strings.HasPrefix(string(rest), "인프라") {
		return KindInfra
	}
	if len(rest) > 0 && rest[0] == '대' {
		if afterCountOK(rest[1:]) {
			return KindCount
		}
		return KindOther
	}
	open := 0
	for _, r := range rs[:sp[0]] {
		switch r {
		case '(', '（':
			open++
		case ')', '）':
			open--
		}
	}
	if open > 0 {
		return KindParen
	}
	t := []rune(strings.TrimLeft(string(rest), " "))
	if len(t) > 0 && (t[0] == '등' || t[0] == '외') && afterEtcOK(t[1:]) {
		return KindTarget
	}
	if strings.TrimSpace(string(rs[:sp[0]])) == "" {
		return KindTarget // 문장 맨 앞의 자리
	}
	return KindOther
}

func afterEtcOK(rest []rune) bool {
	if len(rest) == 0 || !isHangul(rest[0]) {
		return true
	}
	return strings.ContainsRune("을를의", rest[0])
}

// Render 는 자리마다 값을 넣어 문장을 만든다. 값이 없거나 인프라 자리는 마커를 그대로 둔다.
func Render(parts []string, slots []Slot, values []string) string {
	var b strings.Builder
	for i, p := range parts {
		b.WriteString(p)
		if i < len(slots) {
			v := ""
			if i < len(values) {
				v = values[i]
			}
			if v == "" || slots[i].Kind == KindInfra {
				v = slots[i].Marker
			}
			b.WriteString(v)
		}
	}
	return b.String()
}

var (
	osRe     = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])((?:rocky|rhel|centos|ubuntu|almalinux|alma|debian|sles|suse|redhat|oracle|esxi|windows(?:\s*server)?)(?:\s*linux)?\s*v?\d+(?:\.\d+)*)`)
	ipRe     = regexp.MustCompile(`\d{1,3}(?:\.\d{1,3}){3}`)
	tokenRe  = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*(?:-[A-Za-z0-9]+)*`)
	countRe  = regexp.MustCompile(`(?:^|[^0-9A-Za-z.])(\d+)\s*대`)
	etcRe    = regexp.MustCompile(`(?:^|[^가-힣])(등|외)(?:[^가-힣]|$|[을를의])`)
	parenRe  = regexp.MustCompile(`\(([^()]*)\)`)
	digitRun = regexp.MustCompile(`\d{2,}|^[A-Za-z]{2,}\d$|-[A-Za-z]*\d$`)
	incNoRe  = regexp.MustCompile(`^[A-Z]+-\d+$`)
	// 호스트가 아닌 장치명·버전 접두어
	notHostRe = regexp.MustCompile(`(?i)^(raid|nvme|sata|sas|ddr|vlan|eth|ens|eno|enp|bond|lun|vmnic|vmk|vmhba|ssd|hdd|mlx|ext|xfs|kb|cve|ipv|x|v|ver|el|port|disk|slot|bay|cpu|gpu|dimm|psu|fan|nic|hba|bios|usb|pci|pcie|sd|md|rev|step|http|tls|ipmi|idrac|ilo|python|java|php|mysql|cuda|gen)-?\d`)
	hostPart  = regexp.MustCompile(`^[A-Za-z]*\d{2,}$`)
)

type hostHit struct {
	val string
	pos int
}

func blank(s string, a, b int) string { return s[:a] + strings.Repeat(" ", b-a) + s[b:] }

// scanOS 는 OS 이름+버전을 찾고, 본문에서 그 자리를 지운 글을 함께 돌려준다.
func scanOS(work string) (paren string, found bool, masked string) {
	masked = work
	var vals []string
	ambiguous := false
	for _, m := range osRe.FindAllStringSubmatchIndex(work, -1) {
		a, b := m[2], m[3]
		v := work[a:b]
		dup := false
		for _, o := range vals {
			if strings.EqualFold(strings.ReplaceAll(o, " ", ""), strings.ReplaceAll(v, " ", "")) {
				dup = true
			}
		}
		if !dup {
			vals = append(vals, v)
		}
		tail := strings.TrimSpace(work[b:])
		for _, arrow := range []string{"→", "->", "=>", "에서"} {
			if strings.HasPrefix(tail, arrow) {
				ambiguous = true // 버전 변경이면 어느 쪽인지 알 수 없다
			}
		}
		masked = blank(masked, a, b)
	}
	if len(vals) == 0 {
		return "", false, work
	}
	if len(vals) > 1 || ambiguous {
		return "", true, masked
	}
	return vals[0], true, masked
}

// scanHosts 는 IP와 호스트명을 위치와 함께 찾는다. 범위 표기(~)가 있으면 rng 가 참이다.
func scanHosts(s string) (hits []hostHit, rng bool) {
	// IP
	for _, m := range ipRe.FindAllStringIndex(s, -1) {
		a, b := m[0], m[1]
		rs := []rune(s[:a])
		if len(rs) > 0 && (isASCIIAlnum(rs[len(rs)-1]) || rs[len(rs)-1] == '.') {
			continue
		}
		if b < len(s) && (s[b] >= '0' && s[b] <= '9' || s[b] == '.' && b+1 < len(s) && s[b+1] >= '0' && s[b+1] <= '9') {
			continue
		}
		ok := true
		for _, p := range strings.Split(s[a:b], ".") {
			if n, _ := strconv.Atoi(p); n > 255 {
				ok = false
			}
		}
		if ok {
			hits = append(hits, hostHit{s[a:b], a})
		}
		s = blank(s, a, b)
	}
	// 호스트명
	for _, m := range tokenRe.FindAllStringIndex(s, -1) {
		a, b := m[0], m[1]
		rs := []rune(s[:a])
		if len(rs) > 0 && isASCIIAlnum(rs[len(rs)-1]) {
			continue
		}
		if b+1 < len(s) && s[b] == '.' && s[b+1] >= '0' && s[b+1] <= '9' {
			continue
		}
		tok := s[a:b]
		if !digitRun.MatchString(tok) || incNoRe.MatchString(tok) || notHostRe.MatchString(tok) {
			continue
		}
		if parts := strings.Split(tok, "-"); len(parts) > 1 {
			first, cnt := -1, 0
			for i, p := range parts {
				if hostPart.MatchString(p) {
					if first < 0 {
						first = i
					}
					cnt++
				}
			}
			if cnt >= 2 {
				rng = true // web01-web12 같은 범위
				tok = strings.Join(parts[:first+1], "-")
			}
		}
		hits = append(hits, hostHit{tok, a})
	}
	// 위치순으로 정렬
	for i := 1; i < len(hits); i++ {
		for j := i; j > 0 && hits[j].pos < hits[j-1].pos; j-- {
			hits[j], hits[j-1] = hits[j-1], hits[j]
		}
	}
	return hits, rng
}

func distinct(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// ExtractValues 는 작업내용 한 줄에서 슬롯별 값을 뽑는다. 애매하면 빈 문자열이다.
func ExtractValues(work string, slots []Slot) []string {
	vals := make([]string, len(slots))
	osParen, osFound, masked := scanOS(work)
	hits, rng := scanHosts(masked)
	var names []string
	for _, h := range hits {
		names = append(names, h.val)
	}
	names = distinct(names)
	if len(names) >= 2 && strings.Contains(masked, "부터") {
		rng = true
	}
	if strings.ContainsAny(masked, "~∼〜") {
		rng = true
	}
	target := ""
	if len(hits) > 0 {
		target = hits[0].val
	}

	etc, oe := false, false
	for _, m := range etcRe.FindAllStringSubmatch(masked, -1) {
		if m[1] == "등" {
			etc = true
		} else {
			oe = true
		}
	}

	var counts []string
	for _, m := range countRe.FindAllStringSubmatchIndex(masked, -1) {
		if !afterCountOK([]rune(masked[m[1]:])) {
			continue
		}
		if n, err := strconv.Atoi(masked[m[2]:m[3]]); err == nil && n > 0 {
			counts = append(counts, strconv.Itoa(n))
		}
	}
	counts = distinct(counts)
	count := ""
	n := len(names)
	switch {
	case oe || len(counts) > 1:
	case len(counts) == 1:
		if etc || rng || n == 0 || strconv.Itoa(n) == counts[0] {
			count = counts[0]
		}
	case n > 0 && !etc && !rng:
		count = strconv.Itoa(n)
	}

	paren := osParen
	if !osFound {
		if ms := parenRe.FindAllStringSubmatch(work, -1); len(ms) == 1 {
			c := strings.TrimSpace(ms[0][1])
			if h, _ := scanHosts(c); c != "" && len(h) == 0 && len([]rune(c)) <= 40 && !allDigits(c) {
				paren = c
			}
		}
	}

	for i, s := range slots {
		switch s.Kind {
		case KindTarget:
			vals[i] = target
		case KindCount:
			vals[i] = count
		case KindParen:
			vals[i] = paren
		}
	}
	return vals
}

func allDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
