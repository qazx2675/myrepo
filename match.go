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

// normalize 는 비교용 글로 바꾼다. 호스트명, 숫자, OO 표시, 공백, 기호를 지우고 소문자로 만든다.
func normalize(s string) string {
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

// wordShare 는 세부내용의 낱말 중 작업내용(정규화한 글)에 들어 있는 비율이다.
func wordShare(detail, work string) float64 {
	hit, all := 0, 0
	for _, w := range strings.Fields(detail) {
		w = normalize(w)
		if utf8.RuneCountInString(w) < 2 {
			continue
		}
		all++
		if strings.Contains(work, w) {
			hit++
		}
	}
	if all == 0 {
		return 0
	}
	return float64(hit) / float64(all)
}

// share 는 a 의 글자쌍 중 b 에도 있는 비율이다.
func share(a, b map[string]bool) float64 {
	if len(a) == 0 {
		return 0
	}
	return float64(overlap(a, b)) / float64(len(a))
}

// Suggest 는 작업내용에 맞는 기준표 행을 고른다.
func Suggest(work string, refs []RefRow, hist []HistRow, learned []Learned) Suggestion {
	none := Suggestion{Row: -1}
	norm := normalize(work)
	tb := bigrams(norm)
	refText := norm
	if _, found, _ := scanOS(work); found {
		refText += " os" // "Rocky 8.10 재설치" 처럼 OS 이름만 적은 경우
	}
	refTb := bigrams(refText)
	if len(tb) == 0 || len(refs) == 0 {
		return none
	}
	score := make([]float64, len(refs))
	freq := make([]int, len(refs))
	byDetail := map[[2]string]int{}
	byFull := map[[3]string]int{}
	for i, r := range refs {
		if _, ok := byDetail[[2]string{r.Gubun, r.Detail}]; !ok {
			byDetail[[2]string{r.Gubun, r.Detail}] = i
		}
		if _, ok := byFull[[3]string{r.Gubun, r.Detail, r.Template}]; !ok {
			byFull[[3]string{r.Gubun, r.Detail, r.Template}] = i
		}
		// 기준표 점수: 세부내용 낱말, 세부내용 글자쌍, 양식 글자쌍 중 가장 많이 겹치는 비율
		score[i] = weightRef * max(
			wordShare(r.Detail, refText),
			share(bigrams(normalize(r.Detail)), refTb),
			share(bigrams(normalize(r.Template)), refTb),
		)
	}
	for _, h := range hist {
		i, ok := byDetail[[2]string{h.Gubun, h.Detail}]
		if !ok {
			continue
		}
		freq[i]++
		if s := weightHist * dice(tb, bigrams(normalize(h.Work))); s > score[i] {
			score[i] = s
		}
	}
	for _, l := range learned {
		i, ok := byFull[[3]string{l.Gubun, l.Detail, l.Template}]
		if !ok {
			continue
		}
		if s := weightLearned * dice(tb, bigrams(normalize(l.Work))); s > score[i] {
			score[i] = s
		}
	}
	order := make([]int, len(refs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := order[a], order[b]
		if score[x] != score[y] {
			return score[x] > score[y]
		}
		return freq[x] > freq[y] // 점수가 같으면 이력이 많은 행
	})
	best := order[0]
	if score[best] < minScore {
		return none
	}
	lead := score[best]
	if len(order) > 1 {
		lead -= score[order[1]]
	}
	return Suggestion{Row: best, Score: score[best], Unsure: lead < minLead || score[best] < sureScore}
}
