package main

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Weight 는 사용자가 정한 낱말의 가중치다. 1 은 보통, 0 은 무시.
type Weight struct {
	Word  string  `json:"word"`
	Value float64 `json:"value"`
}

const (
	ruleAny = "any" // 문자열이 하나라도 있으면
	ruleAll = "all" // 문자열이 모두 있으면
)

// Rule 은 "상세 내용에 이 문자열이 있으면 이 항목의 점수를 올리거나 내린다"는 조건이다.
// Detail 이 비어 있으면 그 구분의 모든 항목이다. 지금 기준표에 없는 항목의 조건은 그대로 두고 쓰지 않는다.
type Rule struct {
	On     bool     `json:"on"`
	Words  []string `json:"words"`
	Mode   string   `json:"mode"`
	Gubun  string   `json:"gubun"`
	Detail string   `json:"detail"`
	Points int      `json:"points"`
}

// RuleHit 는 후보에 적용된 조건이다. Words 는 상세 내용에서 실제로 찾은 문자열이다.
type RuleHit struct {
	Words  []string `json:"words"`
	Points int      `json:"points"`
}

// ---------- 가중치 ----------

// userWord 는 비교용으로 바꾼 가중치 낱말이다.
type userWord struct {
	items []uint64
	v     float32
}

// userWords 는 가중치 낱말을 짧은 것부터 준다. 겹치면 긴 낱말의 값이 남는다.
func userWords(ws []Weight) []userWord {
	var out []userWord
	for _, w := range ws {
		it := itemsOf(w.Word, false)
		if n := len(it); n > 2 && it[n-2] == 0 {
			it = it[:n-2] // Rocky 를 적었을 때 따라온 OS
		}
		if len(it) > 0 {
			out = append(out, userWord{it, float32(w.Value)})
		}
	}
	slices.SortStableFunc(out, func(a, b userWord) int { return cmp.Compare(len(a.items), len(b.items)) })
	return out
}

// multipliers 는 조각마다의 가중치다. 가중치 낱말이 없으면 nil 이다.
func multipliers(items []uint64, words []userWord) []float32 {
	if len(words) == 0 {
		return nil
	}
	mul := make([]float32, len(items))
	for i := range mul {
		mul[i] = 1
	}
	for _, w := range words {
		for at := findItems(items, w.items, 0); at >= 0; at = findItems(items, w.items, at+len(w.items)) {
			for i := range w.items {
				mul[at+i] = w.v
			}
		}
	}
	return mul
}

// ---------- 무시할 문자열과 조건 ----------

// foldText 는 글자 위치가 바뀌지 않는 소문자 글이다.
func foldText(s string) string {
	return strings.Map(func(r rune) rune {
		if l := unicode.ToLower(r); utf8.RuneLen(l) == utf8.RuneLen(r) {
			return l
		}
		return r
	}, s)
}

// foldedByLength 는 긴 문자열부터 소문자로 준다.
func foldedByLength(words []string) []string {
	var out []string
	for _, w := range words {
		if w != "" {
			out = append(out, foldText(w))
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	return out
}

// removeWords 는 words(소문자)를 대소문자 구분 없이 공백으로 바꾼다.
func removeWords(s string, words []string) string {
	s = strings.ToValidUTF8(s, " ")
	for _, w := range words {
		low := foldText(s)
		if !strings.Contains(low, w) {
			continue
		}
		var b strings.Builder
		from := 0
		for {
			i := strings.Index(low[from:], w)
			if i < 0 {
				break
			}
			b.WriteString(s[from:from+i] + " ")
			from += i + len(w)
		}
		s = b.String() + s[from:]
	}
	return s
}

// boundRule 은 기준표 행을 찾아 둔 조건이다.
type boundRule struct {
	Rule
	low  []string
	rows []int
}

// bindRules 는 켜져 있고 지금 기준표에 항목이 있는 조건만 준다. keys 는 기준표 행의 pairKey 다.
func bindRules(rules []Rule, keys []string) []boundRule {
	var out []boundRule
	for _, r := range rules {
		b := boundRule{Rule: r}
		want := pairKey(r.Gubun, r.Detail)
		for i, k := range keys {
			if k == want || r.Detail == "" && strings.HasPrefix(k, want) {
				b.rows = append(b.rows, i)
			}
		}
		if !r.On || len(b.rows) == 0 || len(r.Words) == 0 {
			continue
		}
		for _, w := range r.Words {
			b.low = append(b.low, foldText(w))
		}
		out = append(out, b)
	}
	return out
}

// found 는 글(소문자)에서 찾은 문자열이다. 조건이 맞지 않으면 nil 이다.
func (b *boundRule) found(low string) []string {
	var hit []string
	for i, w := range b.low {
		if strings.Contains(low, w) {
			hit = append(hit, b.Words[i])
		}
	}
	if b.Mode == ruleAll && len(hit) < len(b.low) {
		return nil
	}
	return hit
}

// ruleHits 는 기준표 행마다 적용할 조건이다.
func ruleHits(rules []boundRule, text string) map[int][]RuleHit {
	out := map[int][]RuleHit{}
	low := foldText(text)
	for i := range rules {
		if words := rules[i].found(low); len(words) > 0 {
			for _, r := range rules[i].rows {
				out[r] = append(out[r], RuleHit{words, rules[i].Points})
			}
		}
	}
	return out
}
