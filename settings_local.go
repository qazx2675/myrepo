package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	maxLocal  = 500
	maxFrozen = 3000 // 예외로 유지하는 글
)

// LocalWeights 는 상세 내용 하나에만 쓰는 설정이다. 인시던트 본문은 저장하지 않으므로 글 대신 지문(Key)만 둔다.
type LocalWeights struct {
	Key     string   `json:"key"`
	Weights []Weight `json:"weights"`
	At      string   `json:"at"` // 정한 날짜. 화면의 목록에만 쓴다
	// Base 가 있으면 이 글은 예외다. 전체 설정을 따르지 않고, 예외로 둘 때의 설정(Base)으로 점수를 매긴다.
	Base *Frozen `json:"base,omitempty"`
}

// Frozen 은 예외로 둔 글이 쓰는 전체 설정이다. 그 글에 실제로 영향이 있는 것만 담는다.
type Frozen struct {
	Weights []Weight `json:"weights"`
	Rules   []Rule   `json:"rules"`
	Ignore  []string `json:"ignore"`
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
	frozen := 0
	for _, l := range in {
		if b, err := hex.DecodeString(l.Key); err != nil || len(b) != sha256.Size || l.Key != strings.ToLower(l.Key) || seen[l.Key] {
			return nil, fmt.Errorf("한 상세 내용에만 쓰는 가중치의 값이 맞지 않습니다. 화면을 다시 불러오세요")
		}
		ws, err := cleanWeights(l.Weights)
		if err != nil {
			return nil, err
		}
		if l.Base != nil {
			var f Frozen
			if f.Weights, err = cleanWeights(l.Base.Weights); err != nil {
				return nil, err
			}
			if f.Rules, err = cleanRules(l.Base.Rules); err != nil {
				return nil, err
			}
			if f.Ignore, err = cleanList("무시할 문자열", l.Base.Ignore, maxIgnore, maxIgnoreRunes); err != nil {
				return nil, err
			}
			l.Base = &f
			frozen++
		} else if len(ws) == 0 {
			continue
		}
		if _, err := time.Parse(time.DateOnly, l.At); err != nil {
			l.At = ""
		}
		seen[l.Key] = true
		out = append(out, LocalWeights{l.Key, ws, l.At, l.Base})
	}
	if frozen > maxFrozen {
		return nil, fmt.Errorf("예외로 유지하는 글은 %d건까지 저장할 수 있습니다 (현재 %d건). '모두 새 항목 적용'을 쓰거나 예외 목록을 지우세요", maxFrozen, frozen)
	}
	if len(out)-frozen > maxLocal {
		return nil, fmt.Errorf("한 상세 내용에만 쓰는 가중치는 %d건까지 저장할 수 있습니다. 쓰지 않는 것을 지우세요", maxLocal)
	}
	return out, nil
}

// view 는 글 하나를 채점할 때 쓰는 설정이다.
type view struct {
	weights []userWord
	ignore  []string
	rules   []boundRule
}

// localView 는 글 하나에만 쓰는 값이다. base 가 nil 이면 전체 설정을 따른다.
type localView struct {
	words []userWord
	base  *view
}

// viewOf 는 이 상세 내용에 쓸 설정이다. 이 글에만 정한 가중치가 뒤에 와서 전체 가중치를 이긴다.
func (m *Matcher) viewOf(detail string) view {
	v := view{m.weights, m.ignore, m.rules}
	if len(m.local) == 0 {
		return v
	}
	l := m.local[detailKey(detail)]
	if l.base != nil {
		v = *l.base
	}
	if len(l.words) > 0 {
		v.weights = append(slices.Clone(v.weights), l.words...)
	}
	return v
}

// unfrozen 은 예외를 모두 풀어, 모든 글이 전체 설정을 따르는 제안기다.
func (m *Matcher) unfrozen() *Matcher {
	n := *m
	n.local = make(map[string]localView, len(m.local))
	for k, l := range m.local {
		n.local[k] = localView{words: l.words}
	}
	return &n
}

// freeze 는 cfg 의 전체 설정에서 이 글에 영향이 있는 것만 고른다. 이것으로 채점하면 cfg 로 채점한 것과 같다.
func freeze(cfg Settings, detail string) *Frozen {
	f := &Frozen{[]Weight{}, []Rule{}, []string{}}
	text := prepDetail(detail, nil)
	for _, w := range foldedByLength(cfg.Ignore) {
		if strings.Contains(foldText(text), w) {
			f.Ignore = append(f.Ignore, w)
			text = removeWords(text, []string{w})
		}
	}
	for i, on := range matchedRules(cfg.Rules, cfg.Ignore, detail) {
		if on {
			f.Rules = append(f.Rules, cfg.Rules[i])
		}
	}
	segs := evidence(text, nil)
	for _, w := range cfg.Weights {
		if inSegments(segs, w.Word) {
			f.Weights = append(f.Weights, w)
		}
	}
	return f
}

// inSegments 는 가중치 낱말이 글의 근거 줄에 있는지다.
func inSegments(segs []segment, word string) bool {
	for _, u := range userWords([]Weight{{word, 1}}) {
		for _, s := range segs {
			if findItems(s.items, u.items, 0) >= 0 {
				return true
			}
		}
	}
	return false
}
