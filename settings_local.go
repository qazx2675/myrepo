package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
)

const (
	maxLocal      = 500
	maxImpactPast = 1000 // 다시 채점하는 과거 줄의 한도. 넘으면 최근 것부터 보고, 못 본 수를 알린다
	maxImpactShow = 50
)

// LocalWeights 는 상세 내용 하나에만 쓰는 가중치다. 인시던트 본문은 저장하지 않으므로 글 대신 지문(Key)만 둔다.
type LocalWeights struct {
	Key     string   `json:"key"`
	Weights []Weight `json:"weights"`
	At      string   `json:"at"` // 정한 날짜. 화면의 목록에만 쓴다
}

// detailKey 는 상세 내용의 지문이다. 띄어쓰기와 줄바꿈만 다른 글은 같고, 글자가 하나라도 다르면 다르다. 빈 글은 "" 다.
func detailKey(detail string) string {
	s := oneLine(detail)
	if s == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func cleanLocal(in []LocalWeights) ([]LocalWeights, error) {
	out := []LocalWeights{}
	seen := map[string]bool{}
	for _, l := range in {
		if b, err := hex.DecodeString(l.Key); err != nil || len(b) != sha256.Size || l.Key != strings.ToLower(l.Key) || seen[l.Key] {
			return nil, fmt.Errorf("한 상세 내용에만 쓰는 가중치의 값이 맞지 않습니다. 화면을 다시 불러오세요")
		}
		ws, err := cleanWeights(l.Weights)
		if err != nil {
			return nil, err
		}
		if len(ws) == 0 {
			continue
		}
		if _, err := time.Parse(time.DateOnly, l.At); err != nil {
			l.At = ""
		}
		seen[l.Key] = true
		out = append(out, LocalWeights{l.Key, ws, l.At})
	}
	if len(out) > maxLocal {
		return nil, fmt.Errorf("한 상세 내용에만 쓰는 가중치는 %d건까지 저장할 수 있습니다. 쓰지 않는 것을 지우세요", maxLocal)
	}
	return out, nil
}

// weightsFor 는 이 상세 내용에 쓸 가중치다. 이 글에만 정한 값이 뒤에 와서 전체 가중치를 이긴다.
func (m *Matcher) weightsFor(detail string) []userWord {
	if len(m.local) == 0 {
		return m.weights
	}
	return append(slices.Clone(m.weights), m.local[detailKey(detail)]...)
}

// ---------- 저장하기 전에 다른 상세 내용의 변화 보기 ----------

// sameView 는 두 설정이 이 글을 똑같이 보는지다. true 면 점수도 같으므로 다시 채점하지 않는다.
func sameView(a, b *Matcher, detail string) bool {
	da := prepDetail(detail, a.ignore)
	if da != prepDetail(detail, b.ignore) || !reflect.DeepEqual(ruleHits(a.rules, da), ruleHits(b.rules, da)) {
		return false
	}
	at := func(mul []float32, i int) float32 {
		if mul == nil {
			return 1
		}
		return mul[i]
	}
	sa, sb := evidence(da, a.weightsFor(detail)), evidence(da, b.weightsFor(detail))
	for i := range sa { // 같은 글이라 줄과 조각은 같고 가중치만 다를 수 있다
		for j := range sa[i].items {
			if at(sa[i].mul, j) != at(sb[i].mul, j) {
				return false
			}
		}
	}
	return true
}

type impactText struct{ from, name, text string }

// impactPick 은 선택이 바뀌는 글 하나다. Before, After 는 항목 이름이고 제안이 없으면 빈 글이다.
type impactPick struct {
	From         string `json:"from"` // row(지금 표), learned(확인한 작업), past(과거 기록)
	Name         string `json:"name"`
	Text         string `json:"text"`
	Before       string `json:"before"`
	After        string `json:"after"`
	BeforeUnsure bool   `json:"beforeUnsure"`
	AfterUnsure  bool   `json:"afterUnsure"`
}

type impactReply struct {
	Total     int          `json:"total"`     // 살펴본 글
	Skipped   int          `json:"skipped"`   // 영향을 받지만 한도 때문에 채점하지 못한 과거 줄
	PickCount int          `json:"pickCount"` // 선택 항목이나 추정 표시가 바뀌는 글
	ScoreOnly int          `json:"scoreOnly"` // 점수만 바뀌는 글
	Picks     []impactPick `json:"picks"`
}

// impactOf 는 설정을 a 에서 b 로 바꿀 때 texts 의 결과가 어떻게 달라지는지 센다. ok 가 false 면 계산하지 못했다.
func impactOf(a, b *Matcher, texts []impactText) (out impactReply, ok bool) {
	out = impactReply{Total: len(texts), Picks: []impactPick{}}
	hit := make([]bool, len(texts))
	const chunk = 200
	if !eachParallel((len(texts)+chunk-1)/chunk, func(c int) {
		for i := c * chunk; i < min((c+1)*chunk, len(texts)); i++ {
			hit[i] = !sameView(a, b, texts[i].text)
		}
	}) {
		return out, false
	}
	var todo []impactText
	past := 0
	for i, t := range texts {
		if !hit[i] {
			continue
		}
		if t.from == "past" {
			if past++; past > maxImpactPast {
				out.Skipped++
				continue
			}
		}
		todo = append(todo, t)
	}
	before, after := make([]Analysis, len(todo)), make([]Analysis, len(todo))
	if !eachParallel(len(todo), func(i int) { before[i], after[i] = a.Analyze(todo[i].text), b.Analyze(todo[i].text) }) {
		return out, false
	}
	name := func(row int) string {
		if row < 0 {
			return ""
		}
		return a.refs[row].Gubun + " · " + a.refs[row].Detail
	}
	for i, t := range todo {
		x, y := before[i].Suggestion, after[i].Suggestion
		if x.Row == y.Row && x.Unsure == y.Unsure {
			if !reflect.DeepEqual(before[i].Candidates, after[i].Candidates) {
				out.ScoreOnly++
			}
			continue
		}
		if out.PickCount++; len(out.Picks) < maxImpactShow {
			text := []rune(oneLine(t.text))
			out.Picks = append(out.Picks, impactPick{t.from, t.name, string(text[:min(len(text), 80)]), name(x.Row), name(y.Row), x.Unsure, y.Unsure})
		}
	}
	return out, true
}

// handleSettingsImpact 는 저장하지 않은 설정이 다른 상세 내용의 결과를 바꾸는지 본다. 아무것도 저장하지 않는다.
// 지금 표의 행, 사용자가 확인한 작업, 과거 기록(최근 것부터)의 순서로 본다. 시험 중인 글(text)은 바꾸려는 글이라 뺀다.
func (s *Server) handleSettingsImpact(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Settings Settings `json:"settings"`
		Text     string   `json:"text"`
		Numbers  []string `json:"numbers"`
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
	var texts []impactText
	seen := map[string]bool{"": true, detailKey(req.Text): true}
	add := func(from, name, text string) {
		if k := detailKey(text); !seen[k] {
			seen[k] = true
			texts = append(texts, impactText{from, name, text})
		}
	}
	for _, no := range req.Numbers[:min(len(req.Numbers), maxRows)] {
		if it, ok := s.pool.Get(no); ok {
			add("row", no, it.Detail)
		}
	}
	for _, l := range slices.Backward(s.st.Snapshot().Learned) {
		add("learned", "", l.Work)
	}
	for _, t := range slices.Backward(ix.past.texts) {
		add("past", "", t)
	}
	out := impactReply{Picks: []impactPick{}}
	if len(ix.m.refs) > 0 {
		if out, ok = impactOf(ix.m, ix.m.With(cfg), texts); !ok {
			fail(w, http.StatusInternalServerError, internalError)
			return
		}
	}
	reply(w, http.StatusOK, out)
}
