package main

import (
	"cmp"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

// 전체 설정(가중치, 규칙, 제외 단어)을 저장하기 전에 다른 상세 내용의 변화를 보고, 글마다 어떻게 할지 정한다.
//
//	새 항목 적용(app): 전체 설정을 따른다. 예외였으면 푼다
//	바뀌면 안 됨(lock): 가중치를 맞추어 지금 항목을 지킨다. 맞는 값을 찾아 추천한다. 그래도 바뀌면 예외로 둔다
//	체크 안 함: 항목이 바뀌는 글만 예외로 두어 지금 항목과 점수를 지킨다
const (
	markApp  = "app"
	markLock = "lock"
	markOff  = "off" // '모두 새 항목 적용' 에서 이 글만 뺀 것

	maxImpactPast = 1000 // 다시 채점하는 과거 줄의 한도. 넘으면 최근 것부터 보고, 못 본 수를 알린다
	maxImpactShow = 50   // 작성할 글과 저장된 기록에서 각각 보여 주는 수. 체크한 글은 언제나 보여 준다
	maxSupport    = 40   // 함께 올릴 단어를 찾을 때 글 하나에서 살펴보는 단어 수
)

// adviceTime 은 추천값을 찾는 시간의 한도다. 넘으면 찾지 못했다고 알린다.
var adviceTime = 6 * time.Second

type impactText struct{ from, name, text string } // from: row(지금 표), learned(확인한 작업), past(과거 기록)

func (t impactText) section() string {
	if t.from == "row" {
		return "row"
	}
	return "past"
}

type impactQuery struct {
	old, new Settings
	word     string            // 지금 바꾸는 가중치 단어. 없으면 빈 글
	marks    map[string]string // detailKey → 체크
	all      map[string]bool   // '모두 새 항목 적용' 을 누른 구역(row, past)
	texts    []impactText
}

// impactStep 은 항목의 점수를 바꾼 설정 하나다. Word 가 비면 규칙이나 제외 단어다.
type impactStep struct {
	Word string  `json:"word"`
	Was  float64 `json:"was"`
	Now  float64 `json:"now"`
	From int     `json:"from"`
	To   int     `json:"to"`
}

type impactItem struct {
	Name  string       `json:"name"`
	From  int          `json:"from"`
	To    int          `json:"to"`
	Steps []impactStep `json:"steps"`
}

// impactPick 은 항목이 바뀌거나 사용자가 체크한 글 하나다. Before, After 는 항목 이름이고 제안이 없으면 빈 글이다.
type impactPick struct {
	Key          string       `json:"key"`
	From         string       `json:"from"`
	Name         string       `json:"name"`
	Text         string       `json:"text"`
	Mark         string       `json:"mark"`
	Frozen       bool         `json:"frozen"` // 전에 예외로 둔 글
	Changed      bool         `json:"changed"`
	Before       string       `json:"before"`
	After        string       `json:"after"`
	BeforePoints int          `json:"beforePoints"`
	AfterPoints  int          `json:"afterPoints"`
	BeforeUnsure bool         `json:"beforeUnsure"`
	AfterUnsure  bool         `json:"afterUnsure"`
	Items        []impactItem `json:"items"`
}

type weightChange struct {
	Word string  `json:"word"`
	Was  float64 `json:"was"`
	Now  float64 `json:"now"`
}

// impactCount 는 체크한 글이 뜻대로 되는지 센 것이다.
type impactCount struct {
	Locks    int `json:"locks"`
	LockKept int `json:"lockKept"`
	Apps     int `json:"apps"`
	AppMoved int `json:"appMoved"`
	Except   int `json:"except"` // 체크하지 않아 예외로 유지하는 글
}

// impactAdvice 는 추천이다. Set 의 가중치를 넣으면 Count 처럼 된다.
type impactAdvice struct {
	Set   []Weight    `json:"set"`
	Lo    float64     `json:"lo"`
	Hi    float64     `json:"hi"`
	Count impactCount `json:"count"`
}

type impactReply struct {
	Total      int            `json:"total"`     // 살펴본 글
	Skipped    int            `json:"skipped"`   // 영향을 받지만 한도 때문에 채점하지 못한 과거 줄. 새 설정을 따른다
	PickCount  int            `json:"pickCount"` // 항목이 바뀌는 글
	Fresh      int            `json:"fresh"`     // 그중 전에 예외로 두지 않은 글
	RowCount   int            `json:"rowCount"`  // PickCount 중 지금 표의 글
	ScoreOnly  int            `json:"scoreOnly"` // 항목은 같고 점수나 추정 표시만 바뀌는 글
	UnsureOnly int            `json:"unsureOnly"`
	Applied    int            `json:"applied"` // 새 항목으로 바뀌는 글
	Kept       int            `json:"kept"`    // 바뀔 글이지만 예외로 지키는 글
	Count      impactCount    `json:"count"`
	Changes    []weightChange `json:"changes"`
	Picks      []impactPick   `json:"picks"`
	ByValue    *impactAdvice  `json:"byValue"`
	ByWord     *impactAdvice  `json:"byWord"`
	Late       bool           `json:"late"`  // 시간이 모자라 추천을 다 찾지 못함
	Local      []LocalWeights `json:"local"` // 이대로 저장할 때의 글별 설정
}

// sameView 는 두 설정이 이 글을 똑같이 보는지다. true 면 점수도 같으므로 다시 채점하지 않는다.
func sameView(a, b *Matcher, detail string) bool {
	va, vb := a.viewOf(detail), b.viewOf(detail)
	da := prepDetail(detail, va.ignore)
	if da != prepDetail(detail, vb.ignore) || !reflect.DeepEqual(ruleHits(va.rules, da), ruleHits(vb.rules, da)) {
		return false
	}
	at := func(mul []float32, i int) float32 {
		if mul == nil {
			return 1
		}
		return mul[i]
	}
	sa, sb := evidence(da, va.weights), evidence(da, vb.weights)
	for i := range sa { // 같은 글이라 줄과 조각은 같고 가중치만 다를 수 있다
		for j := range sa[i].items {
			if at(sa[i].mul, j) != at(sb[i].mul, j) {
				return false
			}
		}
	}
	return true
}

// weightOf 는 목록에서 단어의 가중치다. 없으면 1.
func weightOf(ws []Weight, word string) float64 {
	for _, w := range ws {
		if strings.EqualFold(w.Word, word) {
			return w.Value
		}
	}
	return 1
}

// withWeights 는 set 의 단어를 바꾸거나 더한 새 목록이다.
func withWeights(ws []Weight, set ...Weight) []Weight {
	out := slices.Clone(ws)
	for _, s := range set {
		if i := slices.IndexFunc(out, func(w Weight) bool { return strings.EqualFold(w.Word, s.Word) }); i >= 0 {
			out[i].Value = s.Value
		} else {
			out = append(out, s)
		}
	}
	return out
}

// changedWeights 는 두 목록에서 값이 다른 단어다.
func changedWeights(a, b []Weight) []weightChange {
	out := []weightChange{}
	for _, w := range b {
		if v := weightOf(a, w.Word); v != w.Value {
			out = append(out, weightChange{w.Word, v, w.Value})
		}
	}
	for _, w := range a {
		if !slices.ContainsFunc(b, func(x Weight) bool { return strings.EqualFold(x.Word, w.Word) }) && w.Value != 1 {
			out = append(out, weightChange{w.Word, w.Value, 1})
		}
	}
	return out
}

// reviewer 는 확인 창 하나의 계산이다. 지금 결과(before)는 한 번만 구한다.
type reviewer struct {
	impactQuery
	keys   []string
	now    *Matcher       // 저장된 설정(예외 포함)
	open   *Matcher       // 저장된 설정에서 예외를 푼 것
	own    []LocalWeights // 새 설정의 글별 가중치. 예외는 뺀 것
	frozen map[string]*Frozen
	before []*Analysis
	until  time.Time
}

func newReviewer(m *Matcher, q impactQuery) *reviewer {
	v := &reviewer{impactQuery: q, now: m.With(q.old), frozen: map[string]*Frozen{}, before: make([]*Analysis, len(q.texts)), until: time.Now().Add(adviceTime)}
	v.open = v.now.unfrozen()
	for _, l := range q.old.Local {
		if l.Base != nil {
			v.frozen[l.Key] = l.Base
		}
	}
	for _, l := range q.new.Local {
		if len(l.Weights) > 0 {
			v.own = append(v.own, LocalWeights{Key: l.Key, Weights: l.Weights})
		}
	}
	for _, t := range q.texts {
		v.keys = append(v.keys, detailKey(t.text))
	}
	return v
}

// next 는 전체 가중치가 ws 인 새 설정이다. 모든 글이 예외 없이 따른다.
func (v *reviewer) next(ws []Weight) *Matcher {
	cfg := v.new
	cfg.Weights, cfg.Local = ws, v.own
	return v.now.With(cfg)
}

func (v *reviewer) marked(i int) bool {
	m := v.marks[v.keys[i]]
	return m == markApp || m == markLock
}

// outcome 은 새 설정에서 다시 채점한 글 하나다.
type outcome struct {
	i     int
	after Analysis
}

func (v *reviewer) moved(o outcome) bool {
	return v.before[o.i].Suggestion.Row != o.after.Suggestion.Row
}

// judge 는 새 설정이 영향을 주는 글과 체크한 글을 모두 다시 채점한다.
func (v *reviewer) judge(b *Matcher) (out []outcome, skipped int, ok bool) {
	hit := make([]bool, len(v.texts))
	const chunk = 200
	if !eachParallel((len(v.texts)+chunk-1)/chunk, func(c int) {
		for i := c * chunk; i < min((c+1)*chunk, len(v.texts)); i++ {
			hit[i] = v.marked(i) || !sameView(v.open, b, v.texts[i].text)
		}
	}) {
		return nil, 0, false
	}
	past := 0
	for i, t := range v.texts {
		if !hit[i] {
			continue
		}
		if t.from == "past" && !v.marked(i) {
			if past++; past > maxImpactPast {
				skipped++
				continue
			}
		}
		out = append(out, outcome{i: i})
	}
	ok = eachParallel(len(out), func(k int) {
		i := out[k].i
		if v.before[i] == nil {
			a := v.now.Analyze(v.texts[i].text)
			v.before[i] = &a
		}
		out[k].after = b.Analyze(v.texts[i].text)
	})
	return out, skipped, ok
}

// count 는 체크한 글이 뜻대로 되는지 센다.
func (v *reviewer) count(res []outcome) (c impactCount) {
	for _, o := range res {
		moved := v.moved(o)
		switch v.marks[v.keys[o.i]] {
		case markLock:
			c.Locks++
			if !moved {
				c.LockKept++
			}
		case markApp:
			c.Apps++
			if moved {
				c.AppMoved++
			}
		default:
			if moved && !v.bulk(o.i) {
				c.Except++
			}
		}
	}
	return c
}

// bulk 는 '모두 새 항목 적용' 으로 적용하는 글인지다.
func (v *reviewer) bulk(i int) bool {
	return v.marks[v.keys[i]] == "" && v.all[v.texts[i].section()]
}

// review 는 새 설정의 결과를 센다. ok 가 false 면 계산하지 못했다.
func (v *reviewer) review() (out impactReply, ok bool) {
	out = impactReply{Total: len(v.texts), Changes: changedWeights(v.old.Weights, v.new.Weights), Picks: []impactPick{}}
	b := v.next(v.new.Weights)
	res, skipped, ok := v.judge(b)
	if !ok {
		return out, false
	}
	out.Skipped, out.Count = skipped, v.count(res)
	keep := map[string]*Frozen{} // nil 이면 예외를 푼다
	shown := map[string]int{}
	for _, o := range res {
		key, t, was, moved := v.keys[o.i], v.texts[o.i], v.before[o.i], v.moved(o)
		mark := v.marks[key]
		apply := mark == markApp || moved && v.bulk(o.i)
		switch {
		case apply, mark == markLock && !moved:
			keep[key] = nil
			if moved {
				out.Applied++
			}
		case moved:
			if keep[key] = v.frozen[key]; keep[key] == nil {
				keep[key] = freeze(v.old, t.text)
			}
			out.Kept++
		}
		if moved {
			out.PickCount++
			if v.frozen[key] == nil {
				out.Fresh++
			}
			if t.from == "row" {
				out.RowCount++
			}
		} else if v.frozen[key] == nil && !reflect.DeepEqual(was.Candidates, o.after.Candidates) {
			out.ScoreOnly++
			if was.Suggestion.Unsure != o.after.Suggestion.Unsure {
				out.UnsureOnly++
			}
		}
		if !v.marked(o.i) {
			if !moved || shown[t.section()] >= maxImpactShow {
				continue
			}
			shown[t.section()]++
		}
		p := v.pick(b, o)
		if p.Mark = mark; apply {
			p.Mark = markApp
		} else if mark == markOff {
			p.Mark = ""
		}
		out.Picks = append(out.Picks, p)
	}
	out.Local = v.local(keep)
	if out.Count.LockKept < out.Count.Locks {
		out.ByValue, ok = v.byValue(res)
		if ok {
			out.ByWord, ok = v.byWord(res)
		}
		out.Late = time.Now().After(v.until)
	}
	return out, ok
}

// local 은 새 설정의 글별 값에 예외를 넣거나 뺀 것이다.
func (v *reviewer) local(keep map[string]*Frozen) []LocalWeights {
	out := []LocalWeights{}
	today := time.Now().Format(time.DateOnly)
	for _, l := range v.new.Local {
		if f, ok := keep[l.Key]; ok {
			delete(keep, l.Key)
			if f != nil && l.Base == nil {
				l.At = today
			}
			l.Base = f
		}
		if l.Base != nil || len(l.Weights) > 0 {
			out = append(out, l)
		}
	}
	for _, k := range v.keys { // 화면에 보인 순서
		if f := keep[k]; f != nil {
			out = append(out, LocalWeights{k, []Weight{}, today, f})
		}
	}
	return out
}

// ---------- 글 하나의 설명 ----------

func (v *reviewer) itemName(row int, full bool) string {
	if row < 0 {
		return ""
	}
	r := v.now.refs[row]
	if full && r.Template != "" { // 구분과 세부내용이 같고 양식만 다른 행
		return r.Gubun + " · " + r.Detail + " · " + r.Template
	}
	return r.Gubun + " · " + r.Detail
}

func pointsAt(a *Analysis, row int) int {
	if row < 0 || row >= len(a.scores) {
		return 0
	}
	return round(a.scores[row].x)
}

// pick 은 글 하나의 전과 후, 그리고 어느 단어가 점수를 얼마나 바꿨는지다.
// 바뀐 단어를 하나씩 차례로 넣으며 실제로 채점하므로 단계의 합이 전체 변화와 같다.
func (v *reviewer) pick(b *Matcher, o outcome) impactPick {
	t, was := v.texts[o.i], v.before[o.i]
	x, y := was.Suggestion, o.after.Suggestion
	full := x.Row >= 0 && y.Row >= 0 && x.Row != y.Row && v.itemName(x.Row, false) == v.itemName(y.Row, false)
	p := impactPick{Key: v.keys[o.i], From: t.from, Name: t.name, Frozen: v.frozen[v.keys[o.i]] != nil, Changed: v.moved(o),
		Before: v.itemName(x.Row, full), After: v.itemName(y.Row, full), BeforePoints: pointsAt(was, x.Row), AfterPoints: pointsAt(&o.after, y.Row),
		BeforeUnsure: x.Unsure, AfterUnsure: y.Unsure, Items: []impactItem{}}
	var rows []int
	for _, r := range []int{x.Row, y.Row} {
		if r >= 0 && !slices.Contains(rows, r) {
			rows = append(rows, r)
			p.Items = append(p.Items, impactItem{v.itemName(r, full), pointsAt(was, r), pointsAt(&o.after, r), []impactStep{}})
		}
	}

	from := v.old.Weights
	if f := v.frozen[p.Key]; f != nil {
		from = f.Weights
	}
	segs := evidence(prepDetail(t.text, nil), nil)
	changes := slices.DeleteFunc(changedWeights(from, v.new.Weights), func(c weightChange) bool { return !inSegments(segs, c.Word) })
	at := slices.Clone(p.Items) // 지금까지의 점수(To)
	for i := range at {
		at[i].To = at[i].From
	}
	step := *v.now // 이 글이 지금 쓰는 설정에서 시작한다
	base := v.now.viewOf(t.text)
	step.ignore, step.rules = base.ignore, base.rules
	step.local = map[string]localView{p.Key: {words: v.now.local[p.Key].words}}
	ws := from
	add := func(c weightChange, a *Analysis) {
		for i, r := range rows {
			if to := pointsAt(a, r); to != at[i].To {
				p.Items[i].Steps = append(p.Items[i].Steps, impactStep{c.Word, c.Was, c.Now, at[i].To, to})
				at[i].To = to
			}
		}
	}
	for _, c := range changes {
		ws = withWeights(ws, Weight{c.Word, c.Now})
		step.weights = userWords(ws)
		a := step.Analyze(t.text)
		add(c, &a)
	}
	add(weightChange{}, &o.after) // 남은 차이는 규칙과 제외 단어의 몫이다

	word := ""
	if len(changes) > 0 {
		word = changes[0].Word
	}
	p.Text = snippet(t.text, word)
	return p
}

// snippet 은 화면에 보일 글이다. word 가 뒤쪽에 있으면 그 앞부터 자른다.
func snippet(text, word string) string {
	const size = 160
	rs := []rune(oneLine(text))
	if len(rs) <= size {
		return string(rs)
	}
	from := 0
	if i := strings.Index(foldText(string(rs)), foldText(word)); word != "" && i >= 0 {
		if at := utf8.RuneCountInString(foldText(string(rs))[:i]); at > size-40 {
			from = min(at-40, len(rs)-size)
		}
	}
	out := string(rs[from:min(from+size, len(rs))])
	if from > 0 {
		out = "… " + out
	}
	if from+size < len(rs) {
		out += " …"
	}
	return out
}

// ---------- 추천 ----------

// fits 는 이 가중치에서 바뀌면 안 되는 글이 모두 그대로이고 적용할 글이 모두 바뀌는지다. 하나라도 어긋나면 바로 멈춘다.
func (v *reviewer) fits(probes []outcome, ws []Weight) bool {
	b := v.next(ws)
	var bad atomic.Bool
	ok := eachParallel(len(probes), func(k int) {
		if bad.Load() {
			return
		}
		i := probes[k].i
		moved := b.Analyze(v.texts[i].text).Suggestion.Row != v.before[i].Suggestion.Row
		if moved != (v.marks[v.keys[i]] == markApp) {
			bad.Store(true)
		}
	})
	return ok && !bad.Load()
}

// probes 는 사용자가 체크한 글이다. 지금 어긋난 글을 앞에 두어 맞지 않는 값을 빨리 거른다.
func (v *reviewer) probes(res []outcome) []outcome {
	var out []outcome
	for _, o := range res {
		if v.marked(o.i) {
			out = append(out, o)
		}
	}
	slices.SortStableFunc(out, func(a, b outcome) int {
		bad := func(o outcome) int {
			if v.moved(o) != (v.marks[v.keys[o.i]] == markApp) {
				return 0
			}
			return 1
		}
		return cmp.Compare(bad(a), bad(b))
	})
	return out
}

func (v *reviewer) advise(ws, set []Weight, lo, hi float64) (*impactAdvice, bool) {
	res, _, ok := v.judge(v.next(ws))
	if !ok {
		return nil, false
	}
	return &impactAdvice{set, lo, hi, v.count(res)}, true
}

// byValue 는 지금 단어의 값만 바꿔 체크를 모두 지키는 가장 가까운 값(0.1 단위)이다. 없으면 nil.
func (v *reviewer) byValue(res []outcome) (*impactAdvice, bool) {
	if v.word == "" {
		return nil, true
	}
	want, was, probes := weightOf(v.new.Weights, v.word), weightOf(v.old.Weights, v.word), v.probes(res)
	var ks []int
	for k := 1; k <= maxWeight*10; k++ {
		if x := float64(k) / 10; x != want && x != was {
			ks = append(ks, k)
		}
	}
	slices.SortStableFunc(ks, func(a, b int) int {
		return cmp.Compare(math.Abs(float64(a)/10-want), math.Abs(float64(b)/10-want))
	})
	fits := func(k int) bool {
		return k >= 1 && k <= maxWeight*10 && time.Now().Before(v.until) &&
			v.fits(probes, withWeights(v.new.Weights, Weight{v.word, float64(k) / 10}))
	}
	for _, k := range ks {
		if !fits(k) {
			continue
		}
		lo, hi := k, k
		for fits(lo - 1) {
			lo--
		}
		for fits(hi + 1) {
			hi++
		}
		set := []Weight{{v.word, float64(k) / 10}}
		return v.advise(withWeights(v.new.Weights, set...), set, float64(lo)/10, float64(hi)/10)
	}
	return nil, true
}

var josa = []string{"에서", "으로", "까지", "부터", "을", "를", "이", "가", "은", "는", "의", "에", "도", "와", "과", "로"}

// supportWords 는 글에서 가중치를 줄 만한 단어다. 조사는 뗀다. avoid 와 겹치는 단어는 뺀다.
func supportWords(segs []segment, avoid string) []string {
	var out []string
	no := userWords([]Weight{{avoid, 1}})
	for _, s := range segs {
		text, _ := cleanText(s.text)
		for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			for _, j := range josa {
				if t, ok := strings.CutSuffix(w, j); ok && utf8.RuneCountInString(t) >= 2 {
					w = t
					break
				}
			}
			us := userWords([]Weight{{w, 1}})
			if utf8.RuneCountInString(w) < 2 || utf8.RuneCountInString(w) > maxWeightRunes || len(us) == 0 ||
				slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, w) }) ||
				len(no) > 0 && (findItems(us[0].items, no[0].items, 0) >= 0 || findItems(no[0].items, us[0].items, 0) >= 0) {
				continue
			}
			if out = append(out, w); len(out) == maxSupport {
				return out
			}
		}
	}
	return out
}

// byWord 는 지금 값은 두고, 바뀌면 안 되는 글의 원래 항목을 받쳐 주는 단어를 함께 올리는 추천이다. 없으면 nil.
func (v *reviewer) byWord(res []outcome) (*impactAdvice, bool) {
	probes := v.probes(res)
	for rank := range 3 { // 가장 잘 받쳐 주는 단어로 안 되면 다음 단어로 해 본다
		var set []Weight
		ok := true
		for range 3 { // 한 글을 맞추면 다른 글이 어긋날 수 있어 몇 번 되풀이한다
			for _, o := range probes {
				if v.marks[v.keys[o.i]] != markLock {
					continue
				}
				if ok = v.support(o.i, rank, &set); !ok {
					break
				}
			}
			if !ok || v.fits(probes, withWeights(v.new.Weights, set...)) {
				break
			}
		}
		if time.Now().After(v.until) {
			return nil, true
		}
		if ws := withWeights(v.new.Weights, set...); ok && len(set) > 0 && v.fits(probes, ws) {
			return v.advise(ws, set, 0, 0)
		}
	}
	return nil, true
}

// support 는 글 하나가 원래 항목을 지킬 때까지 단어 하나를 올려 set 에 넣는다.
func (v *reviewer) support(i, rank int, set *[]Weight) bool {
	text, row := v.texts[i].text, v.before[i].Suggestion.Row
	run := func(s ...Weight) Analysis {
		return v.next(withWeights(withWeights(v.new.Weights, *set...), s...)).Analyze(text)
	}
	first := run()
	if first.Suggestion.Row == row {
		return true
	}
	if row < 0 { // 원래 맞는 항목이 없던 글은 단어를 올려서 지킬 수 없다
		return false
	}
	lead := func(a *Analysis) float64 { // 원래 항목이 다른 항목보다 앞선 정도
		other := 0.0
		for r, s := range a.scores {
			if r != row {
				other = max(other, s.x)
			}
		}
		return a.scores[row].x - other
	}
	now := func(w string) float64 { return weightOf(withWeights(v.new.Weights, *set...), w) }
	words := supportWords(first.segs, v.word)
	gain := make([]float64, len(words))
	if !eachParallel(len(words), func(k int) {
		a := run(Weight{words[k], min(now(words[k])+1, maxWeight)})
		gain[k] = lead(&a) - lead(&first)
	}) {
		return false
	}
	order := make([]int, 0, len(words))
	for k := range words {
		if gain[k] > 1e-6 {
			order = append(order, k)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(gain[b], gain[a]) })
	if rank >= len(order) {
		return false
	}
	w := words[order[rank]]
	for k := int(math.Floor(now(w)*10+1e-9)) + 1; k <= maxWeight*10 && time.Now().Before(v.until); k++ {
		s := Weight{w, float64(k) / 10}
		if run(s).Suggestion.Row == row {
			*set = withWeights(*set, s)
			return true
		}
	}
	return false
}

// ---------- 요청 ----------

// handleSettingsImpact 는 저장하지 않은 설정이 다른 상세 내용의 결과를 바꾸는지 보고, 체크에 맞는 가중치를 추천한다.
// 아무것도 저장하지 않는다. 답의 local 을 새 설정과 함께 저장하면 본 것과 같은 결과가 된다.
// 지금 표의 행, 사용자가 확인한 작업, 과거 기록(최근 것부터)의 순서로 본다.
// 시험 중인 글(text)은 바꾸려는 글이라 뺀다. 예외로 둔 글이면 예외를 풀지 물어야 하므로 넣는다.
func (s *Server) handleSettingsImpact(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Settings Settings          `json:"settings"`
		Text     string            `json:"text"`
		Numbers  []string          `json:"numbers"`
		Word     string            `json:"word"`
		Marks    map[string]string `json:"marks"`
		All      map[string]bool   `json:"all"`
	}
	if !readBody(w, r, &req) {
		return
	}
	cfg, err := NormalizeSettings(req.Settings)
	if err != nil {
		failSettings(w, err)
		return
	}
	ix, ok := s.index(r.Context())
	if !ok {
		return // 화면이 요청을 거두었다
	}
	d := s.st.Snapshot()
	q := impactQuery{old: d.Cfg(), new: cfg, word: oneLine(req.Word), marks: req.Marks, all: req.All}
	seen := map[string]bool{"": true}
	add := func(from, name, text string) {
		if k := detailKey(text); !seen[k] {
			seen[k] = true
			q.texts = append(q.texts, impactText{from, name, text})
		}
	}
	key := detailKey(req.Text)
	except := slices.ContainsFunc(q.old.Local, func(l LocalWeights) bool { return l.Key == key && l.Base != nil })
	seen[key] = !except || key == ""
	for _, no := range req.Numbers[:min(len(req.Numbers), maxRows)] {
		if it, ok := s.pool.Get(no); ok {
			add("row", no, it.Detail)
		}
	}
	if except {
		add("row", "테스트 중인 글", req.Text)
	}
	for _, l := range slices.Backward(d.Learned) {
		add("learned", "", l.Work)
	}
	for _, t := range slices.Backward(ix.past.texts) {
		add("past", "", t)
	}
	out := impactReply{Picks: []impactPick{}, Changes: []weightChange{}, Local: cfg.Local}
	if len(ix.m.refs) > 0 {
		if out, ok = newReviewer(ix.m, q).review(); !ok {
			fail(w, http.StatusInternalServerError, internalError)
			return
		}
	}
	reply(w, http.StatusOK, out)
}
