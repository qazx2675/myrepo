package main

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// RefRow 는 기준표 한 행이다.
type RefRow struct {
	Gubun    string `json:"gubun"`
	Detail   string `json:"detail"`
	Template string `json:"template"`
}

// HistRow 는 과거 업무량 한 행이다.
type HistRow struct {
	Gubun  string `json:"gubun"`
	Detail string `json:"detail"`
	Work   string `json:"work"`
	No     string `json:"no"`
}

// Learned 는 사용자가 확인한 작업내용과 선택한 기준표 행이다.
type Learned struct {
	Work     string `json:"work"`
	Gubun    string `json:"gubun"`
	Detail   string `json:"detail"`
	Template string `json:"template"`
}

// Suggestion 은 제안 결과다. Row -1 은 제안 없음.
type Suggestion struct {
	Row    int     `json:"row"`
	Score  float64 `json:"score"`
	Unsure bool    `json:"unsure"`
}

const (
	weightRef     = 0.9
	weightHist    = 1.0
	weightLearned = 1.1
	minScore      = 0.25
	minLead       = 0.05
	sureScore     = 0.6 // 이보다 낮으면 추정으로 표시
)

// normalize 는 비교용 글로 바꾼다. 인시던트번호, 호스트명, 숫자, OO 표시, 공백, 기호를 지우고 소문자로 만든다.
// 결과에 다시 적용해도 같다(멱등). 학습 이력에는 정규화한 글이 들어간다.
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

func normalizeOnce(s string) string {
	s = incAnyRe.ReplaceAllString(s, "$1 ")
	hits, _ := scanHosts(s)
	for _, h := range hits {
		if end := h.pos + len(h.val); end <= len(s) && s[h.pos:end] == h.val {
			s = blank(s, h.pos, end)
		}
	}
	parts, _ := SplitTemplate(s)
	var b strings.Builder
	for _, r := range strings.Join(parts, "") {
		if unicode.IsLetter(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func bigrams(s string) map[string]bool {
	rs := []rune(s)
	m := map[string]bool{}
	for i := 0; i+1 < len(rs); i++ {
		m[string(rs[i:i+2])] = true
	}
	return m
}

func overlap(a, b map[string]bool) int {
	n := 0
	for k := range a {
		if b[k] {
			n++
		}
	}
	return n
}

func dice(a, b map[string]bool) float64 {
	if len(a)+len(b) == 0 {
		return 0
	}
	return 2 * float64(overlap(a, b)) / float64(len(a)+len(b))
}

// share 는 a 의 글자쌍 중 b 에도 있는 비율이다.
func share(a, b map[string]bool) float64 {
	if len(a) == 0 {
		return 0
	}
	return float64(overlap(a, b)) / float64(len(a))
}

// refInfo 는 기준표 행의 비교용 값이다. 한 번만 계산한다.
type refInfo struct {
	words    []string
	detailBg map[string]bool
	tplBg    map[string]bool
}

type histInfo struct {
	ref int
	bg  map[string]bool
}

// Matcher 는 기준표·이력·학습 값을 미리 계산해 둔 제안기다. 만든 뒤에는 읽기만 하므로
// 여러 고루틴이 함께 써도 안전하다.
type Matcher struct {
	refs    []RefRow
	info    []refInfo
	freq    []int
	hist    []histInfo
	learned []histInfo
}

// NewMatcher 는 글자쌍을 한 번만 계산해 Matcher 를 만든다.
func NewMatcher(refs []RefRow, hist []HistRow, learned []Learned) *Matcher {
	m := &Matcher{refs: refs, info: make([]refInfo, len(refs)), freq: make([]int, len(refs))}
	byDetail := map[[2]string]int{}
	byFull := map[[3]string]int{}
	for i, r := range refs {
		if _, ok := byDetail[[2]string{r.Gubun, r.Detail}]; !ok {
			byDetail[[2]string{r.Gubun, r.Detail}] = i
		}
		if _, ok := byFull[[3]string{r.Gubun, r.Detail, r.Template}]; !ok {
			byFull[[3]string{r.Gubun, r.Detail, r.Template}] = i
		}
		in := refInfo{detailBg: bigrams(normalize(r.Detail)), tplBg: bigrams(normalize(r.Template))}
		for _, w := range strings.Fields(r.Detail) {
			if w = normalize(w); utf8.RuneCountInString(w) >= 2 {
				in.words = append(in.words, w)
			}
		}
		m.info[i] = in
	}
	for _, h := range hist {
		if i, ok := byDetail[[2]string{h.Gubun, h.Detail}]; ok {
			m.freq[i]++
			m.hist = append(m.hist, histInfo{i, bigrams(normalize(h.Work))})
		}
	}
	for _, l := range learned {
		if i, ok := byFull[[3]string{l.Gubun, l.Detail, l.Template}]; ok {
			m.learned = append(m.learned, histInfo{i, bigrams(normalize(l.Work))})
		}
	}
	return m
}

// wordShare 는 세부내용의 낱말 중 작업내용(정규화한 글)에 들어 있는 비율이다.
func wordShare(words []string, work string) float64 {
	if len(words) == 0 {
		return 0
	}
	hit := 0
	for _, w := range words {
		if strings.Contains(work, w) {
			hit++
		}
	}
	return float64(hit) / float64(len(words))
}

// one 은 글 한 줄에 맞는 기준표 행을 고른다. 두 번째 값은 정규화한 글의 글자쌍 수다.
func (m *Matcher) one(work string) (Suggestion, int) {
	none := Suggestion{Row: -1}
	norm := normalize(work)
	tb := bigrams(norm)
	refText := norm
	if _, found, _ := scanOS(work); found {
		refText += " os" // "Rocky 8.10 재설치" 처럼 OS 이름만 적은 경우
	}
	refTb := bigrams(refText)
	if len(tb) == 0 || len(m.refs) == 0 {
		return none, len(tb)
	}
	score := make([]float64, len(m.refs))
	for i, in := range m.info {
		// 기준표 점수: 세부내용 낱말, 세부내용 글자쌍, 양식 글자쌍 중 가장 많이 겹치는 비율
		score[i] = weightRef * max(wordShare(in.words, refText), share(in.detailBg, refTb), share(in.tplBg, refTb))
	}
	for _, h := range m.hist {
		if s := weightHist * dice(tb, h.bg); s > score[h.ref] {
			score[h.ref] = s
		}
	}
	for _, l := range m.learned {
		if s := weightLearned * dice(tb, l.bg); s > score[l.ref] {
			score[l.ref] = s
		}
	}
	order := make([]int, len(m.refs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := order[a], order[b]
		if score[x] != score[y] {
			return score[x] > score[y]
		}
		return m.freq[x] > m.freq[y] // 점수가 같으면 이력이 많은 행
	})
	best := order[0]
	if score[best] < minScore {
		return none, len(tb)
	}
	lead := score[best]
	if len(order) > 1 {
		lead -= score[order[1]]
	}
	return Suggestion{Row: best, Score: score[best], Unsure: lead < minLead || score[best] < sureScore}, len(tb)
}

const (
	maxSegments = 40
	minBigrams  = 2 // 이보다 짧은 줄(인사말 등)은 제안하지 못한다
)

// splitSegments 는 줄바꿈과 문장 끝에서 글을 나눈다. 8.10 이나 IP 안의 점에서는 나누지 않는다.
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
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return segs
}

// Suggest 는 상세 내용을 줄·문장으로 나눠 가장 잘 맞는 줄로 행을 고른다.
// 점수가 같으면 앞 줄이 이긴다. 돌려주는 글은 이긴 줄의 정규화한 글이다.
// 다른 줄이 다른 행을 비슷한 점수로 가리키면 추정으로 표시한다.
func (m *Matcher) Suggest(detail string) (Suggestion, string) {
	type hit struct {
		s    Suggestion
		text string
	}
	var hits []hit
	for _, seg := range splitSegments(detail) {
		s, n := m.one(seg)
		if n < minBigrams || s.Row < 0 {
			continue
		}
		hits = append(hits, hit{s, normalize(seg)})
	}
	if len(hits) == 0 {
		return Suggestion{Row: -1}, ""
	}
	win := 0
	for i, h := range hits {
		if h.s.Score > hits[win].s.Score {
			win = i
		}
	}
	res := hits[win].s
	for i, h := range hits {
		if i != win && h.s.Row != res.Row && h.s.Score >= res.Score-minLead {
			res.Unsure = true
		}
	}
	return res, hits[win].text
}

// Suggest 는 작업내용 한 줄에 맞는 기준표 행을 고른다.
func Suggest(work string, refs []RefRow, hist []HistRow, learned []Learned) Suggestion {
	s, _ := NewMatcher(refs, hist, learned).one(work)
	return s
}
