package main

import (
	"cmp"
	"hash/fnv"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ---------- 식별자 ----------

var (
	ticketRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9])([A-Z]{2,}-\d{3,})`)                      // CHG-1001
	underRe  = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)*_[A-Za-z]*\d[\w.-]*`) // web_01
	phoneRe  = regexp.MustCompile(`(?:\+82[-\s]?)?\d{2,4}[-.)\s]\s?\d{3,4}[-.\s]\d{4}`)
	// 버전 없이 적어도 OS 로 보는 이름
	osNames = map[string]bool{"rocky": true, "rhel": true, "centos": true, "ubuntu": true, "almalinux": true, "alma": true,
		"debian": true, "sles": true, "suse": true, "redhat": true}
)

// idSpans 는 인시던트번호, 호스트, IP, 전자우편, 주소, 전화번호의 [시작,끝) 위치를 앞에서부터 준다. 서로 겹치지 않는다.
// hasOS 는 "Rocky 8.10" 같은 OS 표기가 있는지다. OS 표기는 식별자가 아니다.
func idSpans(s string) (spans [][2]int, hasOS bool) {
	if !strings.ContainsAny(s, "0123456789@") && !strings.Contains(s, "://") {
		return nil, false
	}
	_, hasOS, masked := scanOS(s)
	add := func(a, b int) { spans = append(spans, [2]int{a, b}) }
	find := func(re *regexp.Regexp) {
		for _, m := range re.FindAllStringIndex(masked, -1) {
			add(m[0], m[1])
		}
	}
	if strings.Contains(s, "@") {
		find(emailRe)
	}
	if strings.Contains(s, "://") {
		find(urlRe)
	}
	for _, m := range incAnyRe.FindAllStringSubmatchIndex(masked, -1) {
		add(m[3], m[1])
	}
	for _, m := range ticketRe.FindAllStringSubmatchIndex(masked, -1) {
		add(m[2], m[3])
	}
	if strings.Contains(s, "_") {
		find(underRe)
	}
	find(phoneRe)
	hits, _ := scanHosts(masked)
	for _, h := range hits {
		// web01.example.com, web01-web12 처럼 이어진 뒤쪽까지 하나로 본다
		b := h.pos + len(h.val)
		for b < len(s) && (isASCIIAlnum(rune(s[b])) || s[b] == '_' || (s[b] == '.' || s[b] == '-') && b+1 < len(s) && isASCIIAlnum(rune(s[b+1]))) {
			b++
		}
		add(h.pos, b)
	}
	return mergeSpans(spans), hasOS
}

func mergeSpans(in [][2]int) [][2]int {
	slices.SortFunc(in, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	var out [][2]int
	for _, sp := range in {
		if n := len(out); n > 0 && sp[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], sp[1])
			continue
		}
		out = append(out, sp)
	}
	return out
}

// cleanText 는 식별자와 OO 표시를 공백으로 바꾼다. 비교에는 이 글만 쓴다.
func cleanText(s string) (string, bool) {
	spans, hasOS := idSpans(s)
	for _, sp := range spans {
		s = blank(s, sp[0], sp[1])
	}
	if !strings.ContainsAny(s, "O○ㅇ") {
		return s, hasOS
	}
	rs := []rune(s)
	for _, sp := range markerSpans(rs) {
		for i := sp[0]; i < sp[1]; i++ {
			rs[i] = ' '
		}
	}
	return string(rs), hasOS
}

// ---------- 정규화 ----------

// normalize 는 비교용 글로 바꾼다. 식별자, 숫자, OO 표시, 공백, 기호를 지우고 소문자로 만든다.
// 이어진 영문 낱말 사이에는 공백 하나를 남긴다("rocky linux"). 결과에 다시 적용해도 같다(멱등).
// 학습 이력에는 정규화한 글이 들어간다.
func normalize(s string) string {
	out := normalizeOnce(s)
	for {
		n := normalizeOnce(out)
		if n == out {
			return out
		}
		out = n
	}
}

func isLatin(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

func normalizeOnce(s string) string {
	s, _ = cleanText(s)
	var b strings.Builder
	b.Grow(len(s))
	last, gap := ' ', false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r):
			if gap && isLatin(r) && isLatin(last) {
				b.WriteByte(' ')
			}
			b.WriteRune(unicode.ToLower(r))
			last, gap = r, false
		case !isASCIIAlnum(r): // 숫자는 낱말을 나누지 않는다
			gap = true
		}
	}
	return b.String()
}

// ---------- 비교 단위 ----------

// 조각(item)은 한글 한 글자 또는 영문 낱말 하나다. 영문 낱말은 통째로 비교하므로 AD 는 ADD 와 맞지 않고,
// LDAP를 처럼 한글이 붙어도 LDAP 로 찾는다. 단위(unit)는 이웃한 한글 두 글자 또는 영문 낱말 하나다.
const latinItem = 1 << 63

func isLatinItem(it uint64) bool { return it&latinItem != 0 }

// latinKey 는 영문·숫자 낱말의 번호다. 숫자는 빼고 본다. L4 처럼 글자가 하나면 숫자까지 본다. 쓸모없는 낱말이면 0 이다.
func latinKey(tok string) uint64 {
	tok = strings.ToLower(tok)
	letters := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, tok)
	if len(letters) < 2 {
		if letters == "" || len(tok) < 2 || len(tok) > 4 || tok[0] == 'v' || tok[0] <= '9' {
			return 0
		}
		letters = tok
	}
	h := fnv.New64a()
	h.Write([]byte(letters))
	return h.Sum64() | latinItem
}

var osItem = latinKey("os")

// itemsOf 는 이미 정리한 글을 조각으로 나눈다. 띄어쓰기는 보지 않는다.
func itemsOf(s string, hasOS bool) []uint64 {
	out := make([]uint64, 0, len(s)/3+1)
	seenOS := false
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if isASCIIAlnum(r) {
			j := i + 1
			for j < len(s) && isASCIIAlnum(rune(s[j])) {
				j++
			}
			if k := latinKey(s[i:j]); k != 0 {
				out = append(out, k)
				seenOS = seenOS || k == osItem
				hasOS = hasOS || osNames[strings.ToLower(strings.TrimRight(s[i:j], "0123456789"))]
			}
			i = j
			continue
		}
		if unicode.IsLetter(r) {
			out = append(out, uint64(unicode.ToLower(r)))
		}
		i += n
	}
	if hasOS && !seenOS {
		out = append(out, 0, osItem) // "Rocky 8.10 재설치" 처럼 OS 이름만 적은 경우
	}
	return out
}

func textItems(s string) []uint64 { return itemsOf(cleanText(s)) }

// unit 은 비교 단위와 사용자 가중치다.
type unit struct {
	key uint64
	mul float32
}

// unitBase 는 단위의 기본 무게다. 영문 낱말 하나는 한글 세 글자(두 단위)만큼으로 본다.
func unitBase(key uint64) float32 {
	if isLatinItem(key) {
		return 2
	}
	return 1
}

// unitsOf 는 조각의 단위를 겹치지 않게 정렬해 준다. mul 은 조각마다의 가중치이고 nil 이면 모두 1 이다.
func unitsOf(items []uint64, mul []float32) []unit {
	at := func(i int) float32 {
		if mul == nil {
			return 1
		}
		return mul[i]
	}
	out := make([]unit, 0, len(items))
	for i, it := range items {
		switch {
		case isLatinItem(it):
			out = append(out, unit{it, at(i)})
		case it != 0 && i+1 < len(items) && items[i+1] != 0 && !isLatinItem(items[i+1]):
			out = append(out, unit{it<<32 | items[i+1], (at(i) + at(i+1)) / 2})
		}
	}
	slices.SortFunc(out, func(a, b unit) int {
		return cmp.Or(cmp.Compare(a.key, b.key), cmp.Compare(b.mul, a.mul))
	})
	return slices.CompactFunc(out, func(a, b unit) bool { return a.key == b.key })
}

// unitKeys 는 가중치가 없는 단위 목록이다.
func unitKeys(items []uint64) []uint64 {
	us := unitsOf(items, nil)
	out := make([]uint64, len(us))
	for i, u := range us {
		out[i] = u.key
	}
	return out
}

// findItems 는 word 가 items 의 from 부터 처음 나오는 위치다. 없으면 -1.
func findItems(items, word []uint64, from int) int {
	if len(word) == 0 {
		return -1
	}
	for i := from; i+len(word) <= len(items); i++ {
		if items[i] == word[0] && slices.Equal(items[i:i+len(word)], word) {
			return i
		}
	}
	return -1
}

func meanMul(mul []float32, at, n int) float32 {
	if mul == nil {
		return 1
	}
	sum := float32(0)
	for _, v := range mul[at : at+n] {
		sum += v
	}
	return sum / float32(n)
}

// ---------- 상세 내용의 줄 ----------

const (
	maxSegments    = 200
	maxDetailRunes = 20000
	minSegment     = 2 // 단위 무게의 합이 이보다 작은 줄("교체" 한 낱말)은 근거가 되지 못한다
)

// segment 는 상세 내용의 한 줄 또는 한 문장이다.
type segment struct {
	text  string
	items []uint64
	mul   []float32
	units []unit
}

// splitSegments 는 줄바꿈과 문장 끝에서 글을 나눈다. 8.10 이나 IP 안의 점에서는 나누지 않는다.
// 마침표 없이 이어 쓴 글은 "~니다 ", "~세요 " 뒤에서도 나눈다.
func splitSegments(s string) []string {
	var segs []string
	var cur []rune
	flush := func() {
		if t := strings.TrimSpace(string(cur)); t != "" && len(segs) < maxSegments {
			segs = append(segs, t)
		}
		cur = cur[:0]
	}
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case r == '\n' || r == '\r' || r == '!' || r == '?' || r == '。' || r == '！' || r == '？':
			flush()
		case r == '.' && (i+1 == len(rs) || !isASCIIAlnum(rs[i+1])):
			flush()
		case r == ' ' && i >= 2 && slices.Contains([]string{"니다", "세요", "시오"}, string(rs[i-2:i])):
			flush()
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return segs
}

const surnames = "김이박최정강조윤임한오서신권황안송류유전홍고문양손배백허남심노하곽성차주우구민진지엄채원천방공현함변염추도소석선설마길연위표명기반왕금옥육인맹제모탁국여어은편용"

var (
	greetRe = regexp.MustCompile(`안녕하(?:세요|십니까)|(?:감사합|감사드립|고맙습)니다|감사(?:드려요|해요|하겠습니다)|수고(?:하세요|하십시오|하십니다|하셨습니다|가? ?많으십니다)|좋은 하루 (?:되세요|보내세요|되십시오)|(?i:(?:best|kind) regards|thank you|thanks)`)
	thankRe = regexp.MustCompile(`^(?:감사|고맙|수고|(?i:best|kind|thank))`)
	askRe   = regexp.MustCompile(`요청|부탁|바랍|바라|주세요|주십시오|니다|필요|예정|문의|해 ?주`)
	bowRe   = regexp.MustCompile(`(?:드림|올림|배상)[\s.,]*$`)
	orgRe   = regexp.MustCompile(`팀|파트|그룹|부서|센터|본부|담당|책임|선임|수석|대리|과장|차장|부장|사원|매니저`)
	// "개발1팀 홍길동입니다", "운영팀 홍길동 책임"
	nameRe = regexp.MustCompile(`(?:팀|파트|그룹|부서|센터|본부|담당)(?:의|장|자)?[\s/,]*[` + surnames + `][가-힣]{2}\s*(?:사원|대리|과장|차장|부장|책임|선임|수석|매니저|프로|팀장|파트장|님)?\s*(?:입니다)?[\s/,]*$`)
)

// isSignature 는 서명 줄인지 본다. closed 는 앞에 "감사합니다" 로 끝난 줄이 있었는지다.
func isSignature(s string, closed bool) bool {
	if utf8.RuneCountInString(s) > 80 {
		return false
	}
	if bowRe.MatchString(s) || nameRe.MatchString(s) {
		return true
	}
	contact := strings.Contains(s, "@") || phoneRe.MatchString(s)
	return (closed || contact && orgRe.MatchString(s)) && !askRe.MatchString(s)
}

// evidence 는 상세 내용에서 근거가 되는 줄만 고른다. 인사말, 서명, 너무 짧은 줄, 같은 줄의 반복은 뺀다.
func evidence(detail string, words []userWord) []segment {
	var out []segment
	seen := map[string]bool{}
	closed := false
	for _, line := range splitSegments(detail) {
		text := strings.TrimSpace(greetRe.ReplaceAllString(line, " "))
		if strings.Trim(text, " ,.~^-") == "" {
			closed = closed || len(out) > 0 && thankRe.MatchString(line)
			continue
		}
		if isSignature(text, closed) {
			continue
		}
		closed = false
		sg := segment{text: text, items: textItems(text)}
		sg.mul = multipliers(sg.items, words)
		sg.units = unitsOf(sg.items, sg.mul)
		weight := float32(0)
		for _, u := range sg.units {
			weight += unitBase(u.key)
		}
		key := normalize(text)
		if weight < minSegment || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, sg)
	}
	return out
}

// joinSegments 는 모든 줄을 하나로 이어 붙인다. 줄이 바뀌는 자리의 글자끼리는 이어지지 않는다.
func joinSegments(segs []segment) segment {
	var w segment
	for _, s := range segs {
		w.items = append(append(w.items, 0), s.items...)
		if s.mul != nil {
			w.mul = append(append(w.mul, 1), s.mul...)
		}
	}
	w.units = unitsOf(w.items, w.mul)
	return w
}
