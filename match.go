package main

import (
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
)

// RefRow 는 기준표 한 행이다. Time 은 기준표 4번째 칸의 처리시간으로, 분(숫자 글)이나 = 로 시작하는 함수이고 없으면 빈 글이다.
// 기준표 행을 가리킬 때(비교, 색인 열쇠)는 Time 을 빼고 Key 를 쓴다.
type RefRow struct {
	Gubun    string `json:"gubun"`
	Detail   string `json:"detail"`
	Template string `json:"template"`
	Time     string `json:"time,omitempty"`
	Timed    bool   `json:"timed,omitempty"` // Time 이 시간 데이터 엑셀의 값
}

// refKey 는 처리시간을 뺀 기준표 행이다.
type refKey struct{ Gubun, Detail, Template string }

func (r RefRow) Key() refKey { return refKey{r.Gubun, r.Detail, r.Template} }

// HistRow 는 과거 업무량 한 행이다.
type HistRow struct {
	Gubun   string `json:"gubun"`
	Detail  string `json:"detail"`
	Work    string `json:"work"`
	No      string `json:"no"`
	Infra   string `json:"infra,omitempty"`
	Minutes int    `json:"minutes,omitempty"` // 처리시간(분). 숫자가 아니었으면 0
	User    string `json:"user,omitempty"`
	Dept    string `json:"dept,omitempty"`
}

// Learned 는 사용자가 확인한 작업내용과 선택한 기준표 행이다.
type Learned struct {
	Work     string `json:"work"`
	Gubun    string `json:"gubun"`
	Detail   string `json:"detail"`
	Template string `json:"template"`
	Minutes  int    `json:"minutes,omitempty"` // 확인한 처리시간(분). 숫자가 아니었으면 0
}

// Suggestion 은 제안 결과다. Row -1 은 제안 없음. Score 는 점수를 100으로 나눈 값이다.
type Suggestion struct {
	Row    int     `json:"row"`
	Score  float64 `json:"score"`
	Unsure bool    `json:"unsure"`
}

// Candidate 는 기준표 행 하나와 그 점수(0~100)다. Base 는 조건을 적용하기 전의 점수, Why 는 적용한 조건이다.
type Candidate struct {
	Row    int       `json:"row"`
	Points int       `json:"points"`
	Base   int       `json:"base"`
	Why    []RuleHit `json:"why"`
}

// 점수 계산: 상세 내용을 줄로 나누고, 줄마다 기준표 행의 세기를 구한다. 세기는 다음 셋 중 가장 큰 값이다.
//
//	기준표: 세부내용·양식의 낱말 중 줄에 있는 비율 x weightRef (드문 낱말일수록 크게 센다)
//	과거:   같은 구분·세부내용의 가장 비슷한 과거 줄과의 유사도 x weightHist
//	학습:   사용자가 확인한 줄과의 유사도 x weightLearned
//
// 사용자 가중치는 그 낱말의 몫에 곱한다. 행의 세기는 가장 잘 맞는 줄의 세기이고, 서로 다른 줄이 더 받쳐 주면
// 조금(최대 20%) 커진다. 점수 = 100 x (1 - e^(-pointRate x 세기)) 이므로 세기 0.6 이 60점, 1.0 이 78점이다.
// 사용자가 정한 조건의 점수는 그 뒤에 더하고, 합을 다시 세기로 바꿔 순위와 추정 여부를 정한다.
const (
	weightRef     = 0.85
	weightHist    = 1.0
	weightLearned = 1.15
	weightGubun   = 0.08 // 구분의 낱말까지 있으면 더하는 값
	spreadRef     = 0.8  // 낱말이 여러 줄에 흩어져 있을 때의 비율
	repeatStep    = 0.1  // 받쳐 주는 줄이 두 배가 될 때마다 커지는 비율
	maxRepeat     = 0.2
	pointRate     = 1.53
	maxStrength   = 5.0 // 100점으로 보는 세기

	minVote   = 0.4  // 이보다 덜 비슷한 과거 줄은 세지 않는다
	minScore  = 0.25 // 이보다 약하면 제안하지 않는다
	sureScore = 0.6  // 이보다 약하면 추정으로 표시
	closeLead = 0.1  // 2위가 이 비율 안에 있으면 추정
	mixLead   = 0.3  // 2위가 다른 줄에서 나왔을 때(여러 작업이 섞인 인시던트)의 비율

	maxCandidates = 5
)

// ---------- 색인 ----------

// textIndex 는 단위(글자쌍·영문 낱말)에서 그 단위가 든 줄을 찾는 색인이다. 만든 뒤에는 읽기만 한다.
type textIndex struct {
	id    map[uint64]int32
	start []int32 // 단위 i 의 줄은 rows[start[i]:start[i+1]]
	rows  []int32
	w     []float32 // 단위의 무게
	sum   []float32 // 줄에 든 단위 무게의 합
}

// rarity 는 n 줄 중 df 줄에 나오는 단위의 무게다. 모든 줄에 나오면 거의 0 이다.
func rarity(n, df int) float32 {
	return float32(min(0.2+math.Log(float64(n)/float64(df)), 3.2))
}

func newTextIndex(rows [][]uint64) *textIndex {
	x := &textIndex{id: map[uint64]int32{}, sum: make([]float32, len(rows))}
	var df []int32
	total := 0
	for _, us := range rows {
		total += len(us)
		for _, u := range us {
			i, ok := x.id[u]
			if !ok {
				i = int32(len(df))
				x.id[u] = i
				df = append(df, 0)
			}
			df[i]++
		}
	}
	x.start, x.w = make([]int32, len(df)+1), make([]float32, len(df))
	for i, n := range df {
		x.start[i+1] = x.start[i] + n
	}
	for u, i := range x.id {
		x.w[i] = unitBase(u) * rarity(len(rows), int(df[i]))
	}
	x.rows = make([]int32, total)
	next := slices.Clone(x.start)
	for r, us := range rows {
		for _, u := range us {
			i := x.id[u]
			x.rows[next[i]] = int32(r)
			next[i]++
			x.sum[r] += x.w[i]
		}
	}
	return x
}

// shared 는 줄마다 q 와 함께 가진 단위의 무게를 acc 에 더하고, q 전체의 무게를 돌려준다.
func (x *textIndex) shared(q []unit, acc []float32) (total float32) {
	for _, u := range q {
		i, ok := x.id[u.key]
		if !ok {
			total += unitBase(u.key) * rarity(max(len(x.sum), 1), 1) * min(u.mul, 1)
			continue
		}
		total += x.w[i] * min(u.mul, 1)
		add := x.w[i] * u.mul
		for _, r := range x.rows[x.start[i]:x.start[i+1]] {
			acc[r] += add
		}
	}
	return total
}

// similar 는 acc 를 줄마다의 유사도로 채운다. 모든 줄을 하나씩 비교한 값과 같다(버리는 줄이 없다).
func (x *textIndex) similar(q []unit, acc []float32) {
	clear(acc)
	total := x.shared(q, acc)
	for r, s := range acc {
		if s > 0 {
			acc[r] = 2 * s / (total + x.sum[r])
		}
	}
}

// ---------- 제안기 ----------

// refWord 는 기준표에 나오는 낱말 하나다. rows 는 그 낱말이 든 행이다.
type refWord struct {
	items []uint64
	w     float32
	rows  []int32
}

// wordTable 은 행마다의 낱말 목록을 낱말별로 모은다. sum 은 행의 낱말 무게 합이다.
func wordTable(texts []string) (words []refWord, sum []float32) {
	at := map[string]int{}
	for r, t := range texts {
		seen := map[string]bool{}
		for _, f := range strings.Fields(t) {
			it := textItems(f)
			k := normalize(f)
			if seen[k] || len(it) == 0 || len(it) == 1 && !isLatinItem(it[0]) {
				continue
			}
			seen[k] = true
			i, ok := at[k]
			if !ok {
				i = len(words)
				at[k] = i
				words = append(words, refWord{items: it})
			}
			words[i].rows = append(words[i].rows, int32(r))
		}
	}
	sum = make([]float32, len(texts))
	for i := range words {
		words[i].w = rarity(len(texts), len(words[i].rows))
		for _, r := range words[i].rows {
			sum[r] += words[i].w
		}
	}
	return words, sum
}

// labelled 는 기준표 행이 붙은 줄들의 색인이다. (과거 기록 또는 학습 내용)
type labelled struct {
	idx   *textIndex
	label []int32 // 줄의 이름표 번호
	count []int32 // 같은 줄이 나온 횟수
}

// Matcher 는 기준표·이력·학습 값을 미리 계산해 둔 제안기다. 만든 뒤에는 읽기만 하므로
// 여러 고루틴이 함께 써도 안전하다.
type Matcher struct {
	refs    []RefRow
	past    *Past
	pairRef []int32  // 과거의 구분·세부내용 번호 → 기준표 행. 없으면 -1
	learned labelled // 이름표가 기준표 행이다
	learnt  map[string][]timeCount
	keys    []string // 기준표 행의 pairKey

	detail, tpl       *textIndex
	words, gubun      []refWord
	wordSum, gubunSum []float32
	bufs              *sync.Pool

	// 설정에서 온 값. With 는 이것만 바꾼다
	weights []userWord
	local   map[string]localView // detailKey → 그 글에만 쓰는 값
	ignore  []string
	rules   []boundRule
	hosts   *hostCfg // 점수에서 지울 호스트 이름의 모양
}

// NewMatcher 는 처음부터 모두 계산한다.
func NewMatcher(refs []RefRow, hist []HistRow, learned []Learned, weights ...Weight) *Matcher {
	return newMatcher(refs, NewPast(hist), learned, Settings{Weights: weights})
}

// newMatcher 는 이미 만든 과거 색인을 그대로 쓴다. 기준표나 학습이 바뀔 때는 이것만 다시 부른다.
func newMatcher(refs []RefRow, past *Past, learned []Learned, cfg Settings) *Matcher {
	m := &Matcher{refs: refs, past: past, pairRef: make([]int32, len(past.freq)), learnt: map[string][]timeCount{},
		keys: make([]string, len(refs)), bufs: &sync.Pool{}}
	for i := range m.pairRef {
		m.pairRef[i] = -1
	}
	byFull := map[refKey]int{}
	details, tpls := make([][]uint64, len(refs)), make([][]uint64, len(refs))
	detailText, gubunText := make([]string, len(refs)), make([]string, len(refs))
	for i, r := range refs {
		m.keys[i] = pairKey(r.Gubun, r.Detail)
		if p, ok := past.pairs[m.keys[i]]; ok && m.pairRef[p] < 0 {
			m.pairRef[p] = int32(i)
		}
		if _, ok := byFull[r.Key()]; !ok {
			byFull[r.Key()] = i
		}
		details[i], tpls[i] = unitKeys(textItems(r.Detail)), unitKeys(textItems(r.Template))
		detailText[i], gubunText[i] = r.Detail, r.Gubun
	}
	m.detail, m.tpl = newTextIndex(details), newTextIndex(tpls)
	m.words, m.wordSum = wordTable(detailText)
	m.gubun, m.gubunSum = wordTable(gubunText)

	var rows [][]uint64
	for i, l := range learned {
		if l.Minutes > 0 {
			k := pairKey(l.Gubun, l.Detail)
			m.learnt[k] = addTime(m.learnt[k], l.Minutes, int32(i))
		}
		if r, ok := byFull[refKey{l.Gubun, l.Detail, l.Template}]; ok {
			rows = append(rows, unitKeys(textItems(blankBuiltin(l.Work))))
			m.learned.label = append(m.learned.label, int32(r))
			m.learned.count = append(m.learned.count, 1)
		}
	}
	m.learned.idx = newTextIndex(rows)
	return m.With(cfg)
}

// With 는 가중치, 조건, 무시할 문자열만 바꾼 제안기다. 색인은 함께 쓴다.
func (m *Matcher) With(cfg Settings) *Matcher {
	n := *m
	n.hosts = newHostCfg(cfg)
	n.weights, n.ignore, n.rules = userWords(cfg.Weights), foldedByLength(cfg.Ignore), append(bindRules(cfg.Rules, m.keys), builtinRules(m.refs)...)
	n.local = make(map[string]localView, len(cfg.Local))
	for _, l := range cfg.Local {
		v := localView{words: userWords(l.Weights)}
		if b := l.Base; b != nil {
			v.base = &view{userWords(b.Weights), foldedByLength(b.Ignore), append(bindRules(b.Rules, m.keys), builtinRules(m.refs)...)}
		}
		n.local[l.Key] = v
	}
	return &n
}

// RankWith 는 저장하지 않은 설정으로 점수를 매긴다. m 은 바뀌지 않는다. (설정 화면의 시험용)
func RankWith(m *Matcher, cfg Settings, detail string) Analysis { return m.With(cfg).Analyze(detail) }

// buf 는 크기 n 의 0 으로 채운 임시 공간이다. 다 쓰면 bufs 에 돌려준다.
func (m *Matcher) buf(n int) *[]float32 {
	p, _ := m.bufs.Get().(*[]float32)
	if p == nil || cap(*p) < n {
		s := make([]float32, n)
		return &s
	}
	*p = (*p)[:n]
	clear(*p)
	return p
}

// refStrength 는 줄 하나가 기준표 글과 맞는 세기를 out 에 넣는다.
func (m *Matcher) refStrength(items []uint64, mul []float32, units []unit, out []float32) {
	n := len(m.refs)
	p := m.buf(4 * n)
	defer m.bufs.Put(p)
	det, tpl, word, gub := (*p)[:n], (*p)[n:2*n], (*p)[2*n:3*n], (*p)[3*n:]
	m.detail.shared(units, det)
	m.tpl.shared(units, tpl)
	addWords := func(words []refWord, acc []float32) {
		for _, w := range words {
			if at := findItems(items, w.items, 0); at >= 0 {
				add := w.w * meanMul(mul, at, len(w.items))
				for _, r := range w.rows {
					acc[r] += add
				}
			}
		}
	}
	addWords(m.words, word)
	addWords(m.gubun, gub)
	top := slices.Max(det)
	for r := range out {
		s := max(part(word[r], m.wordSum[r]), part(det[r], m.detail.sum[r]), part(tpl[r], m.tpl.sum[r]))
		if s == 0 {
			out[r] = 0
			continue
		}
		if top > 0 { // 더 많은 낱말이 맞는 행이 앞선다: "점검"보다 "LDAP 점검"
			s *= 0.8 + 0.2*det[r]/top
		}
		out[r] = weightRef*s + weightGubun*part(gub[r], m.gubunSum[r])
	}
}

func part(have, all float32) float32 {
	if all <= 0 {
		return 0
	}
	return have / all
}

// vote 는 비슷한 줄이 자기 행에 주는 세기를 out 에 반영한다. 행마다 가장 비슷한 줄 하나만 보므로
// 과거에 많이 나온 행이라고 앞서지 않는다. 가장 비슷한 줄들의 이름표가 서로 다르면 많은 쪽이 조금(10%) 앞선다.
func (m *Matcher) vote(l labelled, labels int, rowOf func(int32) int32, units []unit, weight float32, out []float32) {
	if len(l.label) == 0 {
		return
	}
	p := m.buf(len(l.label) + 2*labels)
	defer m.bufs.Put(p)
	sim, best, near := (*p)[:len(l.label)], (*p)[len(l.label):len(l.label)+labels], (*p)[len(l.label)+labels:]
	l.idx.similar(units, sim)
	top := float32(0)
	for i, s := range sim {
		if s < minVote || rowOf(l.label[i]) < 0 {
			continue
		}
		best[l.label[i]] = max(best[l.label[i]], s)
		top = max(top, s)
	}
	if top == 0 {
		return
	}
	all := float32(0)
	for i, s := range sim {
		if s >= top-0.05 && rowOf(l.label[i]) >= 0 {
			v := float32(math.Log2(1 + float64(l.count[i])))
			near[l.label[i]] += v
			all += v
		}
	}
	for k, s := range best {
		if s > 0 {
			r := rowOf(int32(k))
			out[r] = max(out[r], weight*s*(0.9+0.1*near[k]/all))
		}
	}
}

// rowScore 는 기준표 행 하나의 결과다. seg 는 그 행을 가장 잘 받쳐 주는 줄이다.
// x 는 조건까지 더한 세기, raw 는 더하기 전의 세기다.
type rowScore struct {
	row, seg int
	x, raw   float64
}

// score 는 모든 기준표 행의 세기를 구한다. 결과는 기준표 순서다.
func (m *Matcher) score(segs []segment) []rowScore {
	n := len(m.refs)
	res := make([]rowScore, n)
	all := make([]float32, n*len(segs))
	for i, sg := range segs {
		out := all[i*n : (i+1)*n]
		m.refStrength(sg.items, sg.mul, sg.units, out)
		m.vote(m.past.rows, len(m.pairRef), func(p int32) int32 { return m.pairRef[p] }, sg.units, weightHist, out)
		m.vote(m.learned, n, func(r int32) int32 { return r }, sg.units, weightLearned, out)
	}
	lineTop := make([]float32, len(segs)) // 줄마다 가장 잘 맞는 행의 세기
	for i := range segs {
		lineTop[i] = slices.Max(all[i*n : (i+1)*n])
	}
	spread := make([]float32, n) // 낱말이 여러 줄에 나뉜 경우
	if len(segs) > 1 {
		w := joinSegments(segs)
		m.refStrength(w.items, w.mul, w.units, spread)
	}
	for r := range res {
		best, seg := float32(0), 0
		for i := range segs {
			if s := all[i*n+r]; s > best {
				best, seg = s, i
			}
		}
		lines := 0
		for i := range segs {
			// 줄은 자기와 가장 잘 맞는 행만 받쳐 준다. 패치 줄이 LDAP 행을 키우지 않게 한다
			if s := all[i*n+r]; s >= minScore && s >= best/2 && s >= lineTop[i]*(1-closeLead) {
				lines++
			}
		}
		x := float64(best)
		if lines > 1 {
			x *= 1 + min(repeatStep*math.Log2(float64(lines)), maxRepeat)
		}
		x = min(max(x, spreadRef*float64(spread[r])), maxStrength)
		res[r] = rowScore{r, seg, x, x}
	}
	return res
}

func points(x float64) float64 { return 100 * (1 - math.Exp(-pointRate*x)) }

// strength 는 points 의 반대다. 0~100 을 벗어난 점수는 잘라 낸다.
func strength(p float64) float64 {
	if p >= points(maxStrength) {
		return maxStrength
	}
	return -math.Log(1-max(p, 0)/100) / pointRate
}

func round(x float64) int { return int(math.Round(points(x))) }

// Analysis 는 상세 내용 하나의 결과다. Work 는 1위를 가장 잘 받쳐 주는 줄의 정규화한 글이다.
type Analysis struct {
	Suggestion Suggestion
	Candidates []Candidate // 점수가 높은 순서. 조건으로 모두 내려가면 제안 없이 후보만 있다
	Work       string
	segs       []segment
	scores     []rowScore // 기준표 순서
}

// prepDetail 은 점수를 매기기 전에 상세 내용을 다듬는다. 너무 길면 자르고, 무시할 문자열(소문자)을 공백으로 바꾼다.
// 조건이 맞는지 보는 글도 같은 글이다.
func prepDetail(detail string, ignore []string) string {
	if rs := []rune(detail); len(rs) > maxDetailRunes {
		detail = string(rs[:maxDetailRunes])
	}
	return removeWords(detail, ignore)
}

// specific 은 학습한 조건(점수 100)이 낱말 몇 개로 맞았는지다. 조건이 겹치면 낱말이 많이 맞은 것이 앞선다.
func specific(hits []RuleHit) (n int) {
	for _, h := range hits {
		if h.Points >= maxRulePoints {
			n = max(n, len(h.Words))
		}
	}
	return n
}

// Analyze 는 상세 내용 전체로 기준표 행의 점수를 매긴다. 화면의 상세 내용과 채운 값은 바꾸지 않는다.
func (m *Matcher) Analyze(detail string) Analysis {
	a := Analysis{Suggestion: Suggestion{Row: -1}, Candidates: []Candidate{}}
	if len(m.refs) == 0 {
		return a
	}
	v := m.viewOf(detail)
	detail = prepDetail(detail, v.ignore)
	a.segs = evidence(m.hosts.blankHosts(detail), v.weights) // 호스트 이름은 점수와 학습에 쓰지 않는다. 조건은 원문을 본다
	a.scores = m.score(a.segs)
	hits := ruleHits(v.rules, detail)
	var top []rowScore
	for i := range a.scores {
		s := &a.scores[i]
		if len(hits[i]) > 0 {
			p := points(s.raw)
			for _, h := range hits[i] {
				p += float64(h.Points)
			}
			s.x = strength(p)
		}
		if s.x >= minScore || s.raw >= minScore { // 조건으로 내려간 행도 이유를 보여 주려고 남긴다
			top = append(top, *s)
		}
	}
	if len(top) == 0 {
		return a
	}
	sort.SliceStable(top, func(i, j int) bool {
		a, b := top[i], top[j]
		if x, y := specific(hits[a.row]), specific(hits[b.row]); x != y {
			return x > y
		}
		if a.x != b.x {
			return a.x > b.x
		}
		if a.raw != b.raw {
			return a.raw > b.raw
		}
		return m.freq(a.row) > m.freq(b.row) // 점수가 같으면 이력이 많은 행. 추정으로 표시된다
	})
	top = top[:min(len(top), maxCandidates)]
	win := top[0]
	unsure := win.x < sureScore
	for i, s := range top {
		a.Candidates = append(a.Candidates, Candidate{s.row, round(s.x), round(s.raw), append([]RuleHit{}, hits[s.row]...)})
		lead := closeLead
		if s.seg != win.seg && s.x >= sureScore {
			lead = mixLead
		}
		if i > 0 && specific(hits[s.row]) == specific(hits[win.row]) && s.x > win.x*(1-lead) {
			unsure = true
		}
	}
	if win.x < minScore { // 조건으로 모두 내려가면 고르지 않는다
		return a
	}
	a.Suggestion = Suggestion{Row: win.row, Score: float64(round(win.x)) / 100, Unsure: unsure}
	if win.raw > 0 { // 조건만으로 뽑힌 행은 받쳐 주는 줄이 없다
		a.Work = normalize(a.segs[win.seg].text)
	}
	return a
}

// workFor 는 사용자가 고른 행을 가장 잘 받쳐 주는 줄이다. 근거가 전혀 없는 행이면 1위의 줄을 준다.
// 패치와 LDAP 변경이 섞인 인시던트에서 LDAP 를 골랐는데 패치 줄을 학습하지 않게 한다.
func (m *Matcher) workFor(a Analysis, ref RefRow) string {
	if i := slices.Index(m.refs, ref); i >= 0 && i < len(a.scores) && a.scores[i].raw >= minScore {
		return normalize(a.segs[a.scores[i].seg].text)
	}
	return a.Work
}

func (m *Matcher) freq(row int) int32 {
	if p, ok := m.past.pairs[m.keys[row]]; ok {
		return m.past.freq[p]
	}
	return 0
}

// Rank 는 상세 내용에 맞는 기준표 행을 점수 순으로 최대 5개 준다.
func (m *Matcher) Rank(detail string) []Candidate { return m.Analyze(detail).Candidates }

// Suggest 는 1위 행과, 그 행을 가장 잘 받쳐 주는 줄의 정규화한 글을 준다.
func (m *Matcher) Suggest(detail string) (Suggestion, string) {
	a := m.Analyze(detail)
	return a.Suggestion, a.Work
}

// Suggest 는 작업내용 한 줄에 맞는 기준표 행을 고른다.
func Suggest(work string, refs []RefRow, hist []HistRow, learned []Learned) Suggestion {
	s, _ := NewMatcher(refs, hist, learned).Suggest(work)
	return s
}

// ---------- 처리시간 ----------

// timeCount 는 처리시간 하나가 나온 횟수와 마지막 위치다.
type timeCount struct {
	minutes int
	n, last int32
}

func addTime(ts []timeCount, minutes int, at int32) []timeCount {
	for i := range ts {
		if ts[i].minutes == minutes {
			ts[i].n++
			ts[i].last = at
			return ts
		}
	}
	return append(ts, timeCount{minutes, 1, at})
}

// Minutes 는 이 구분·세부내용에 가장 많이 쓴 과거 처리시간이다. 횟수가 같으면 최근 값이다. 학습한 시간은 과거 기록보다 새것이다.
func (m *Matcher) Minutes(gubun, detail string) (int, bool) {
	k := pairKey(gubun, detail)
	var ts []timeCount
	if p, ok := m.past.pairs[k]; ok {
		ts = slices.Clone(m.past.times[p])
	}
	for _, l := range m.learnt[k] {
		i := slices.IndexFunc(ts, func(t timeCount) bool { return t.minutes == l.minutes })
		if i < 0 {
			i, ts = len(ts), append(ts, timeCount{minutes: l.minutes})
		}
		ts[i].n += l.n
		ts[i].last = int32(m.past.total) + l.last
	}
	best := timeCount{}
	for _, t := range ts {
		if t.n > best.n || t.n == best.n && t.last > best.last {
			best = t
		}
	}
	return best.minutes, best.n > 0
}

// timeFor 는 고른 기준표 행의 처리시간을 정한다. 기준표, 공통 함수, 가장 많이 쓴 과거 시간의 순서다. 행이 없으면 공통 함수만 본다.
func (m *Matcher) timeFor(ref *RefRow, common string) (text, from string) {
	return chooseTime(ref, common, func() (int, bool) { return m.Minutes(ref.Gubun, ref.Detail) })
}
