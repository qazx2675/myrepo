package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"
)

// askImpact 는 확인 창이 보내는 요청과 답이다.
func askImpact(t *testing.T, s *Server, req map[string]any) (out impactReply) {
	t.Helper()
	b, _ := json.Marshal(post(t, s, "/api/settings/impact", req, 200))
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func pickOf(out impactReply, key string) *impactPick {
	for i := range out.Picks {
		if out.Picks[i].Key == key {
			return &out.Picks[i]
		}
	}
	return nil
}

// 확인 창에서 본 결과와 저장한 뒤 표의 결과가 같다. 체크하지 않은 글은 항목도 점수도 그대로이고, 적용한 글은 새 설정의 결과가 된다.
func TestImpactMatchesRealChange(t *testing.T) {
	s, st, nos := keywordServer(t)
	all := strings.Join(nos, "\n")
	base := rowsOf(t, s, all).Rows
	moves, scores := 0, 0
	for name, cfg := range map[string]map[string]any{
		"가중치":   {"target": 450, "weights": []Weight{{"LDAP", 10}}},
		"낮춤":    {"target": 450, "weights": []Weight{{"패치", 0.1}, {"메모리", 0.1}}},
		"규칙":    {"target": 450, "rules": []Rule{rule(-100, ruleAny, "서비스 요청관리", "", "LDAP", "디스크")}},
		"제외 단어": {"target": 450, "ignore": []string{"방화벽"}},
		"관계없음":  {"target": 450, "weights": []Weight{{"쿠버네티스", 5}}},
	} {
		reset := func() { st.Update(func(d *Data) { d.Settings, d.SettingsRev = nil, 0 }) }
		saveSettings(t, s, cfg)
		plain := rowsOf(t, s, all).Rows // 예외 없이 저장했을 때
		reset()
		req := map[string]any{"settings": cfg, "text": "", "numbers": nos}
		for _, apply := range []bool{false, true} {
			req["all"] = map[string]bool{"row": apply}
			out := askImpact(t, s, req)
			if st.Snapshot().Settings != nil {
				t.Fatal("저장됨")
			}
			next := map[string]any{"local": out.Local}
			for k, v := range cfg {
				next[k] = v
			}
			saveSettings(t, s, next)
			rowMoves := 0
			for i, row := range rowsOf(t, s, all).Rows {
				p, moved := pickOf(out, detailKey(base[i].Detail)), plain[i].Suggestion.Row != base[i].Suggestion.Row
				if moved != (p != nil) {
					t.Fatalf("%s: %s 실제 변화 %v, 알림 %v", name, keywordCases[i].name, moved, p != nil)
				}
				want := plain[i]
				if moved {
					rowMoves++
					if !apply {
						want = base[i]
					}
					if p.BeforePoints != int(base[i].Suggestion.Score*100+.5) || p.AfterPoints != int(plain[i].Suggestion.Score*100+.5) {
						t.Errorf("%s: %s 점수 %+v", name, keywordCases[i].name, p)
					}
				} else if !reflect.DeepEqual(plain[i].Candidates, base[i].Candidates) {
					scores++
				}
				if !reflect.DeepEqual(row.Candidates, want.Candidates) || row.Suggestion != want.Suggestion {
					t.Errorf("%s(적용 %v): %s 가 본 것과 다름\n%+v\n%+v", name, apply, keywordCases[i].name, row, want)
				}
			}
			if rowMoves != out.RowCount || name == "관계없음" && (out.PickCount != 0 || out.ScoreOnly != 0) {
				t.Errorf("%s: 표 %d, 알림 %+v", name, rowMoves, out)
			}
			moves += rowMoves
			reset()
		}
	}
	if moves < 4 || scores < 1 {
		t.Errorf("시험이 변화를 만들지 못함: 항목 %d, 점수 %d", moves, scores)
	}
	post(t, s, "/api/settings/impact", map[string]any{"settings": map[string]any{"target": 0}}, 400)
}

// 예외로 둔 글은 뒤에 전체 설정이 또 바뀌어도 그대로다. 체크하면 예외가 풀린다.
func TestFrozenTextStays(t *testing.T) {
	s, _, nos := keywordServer(t)
	all := strings.Join(nos, "\n")
	base := rowsOf(t, s, all).Rows
	save := func(cfg map[string]any, out impactReply) {
		cfg["local"] = out.Local
		saveSettings(t, s, cfg)
	}
	cfg := map[string]any{"target": 450, "weights": []Weight{{"LDAP", 10}}}
	out := askImpact(t, s, map[string]any{"settings": cfg, "numbers": nos})
	if out.RowCount == 0 || out.Fresh != out.PickCount || out.Kept != out.PickCount {
		t.Fatalf("%+v", out)
	}
	var i int
	for i = range base {
		if pickOf(out, detailKey(base[i].Detail)) != nil {
			break
		}
	}
	key := detailKey(base[i].Detail)
	save(cfg, out)

	cfg = map[string]any{"target": 450, "weights": []Weight{{"LDAP", 9}}, "rules": []Rule{rule(5, ruleAny, "서비스 요청관리", "", "LDAP")}, "local": out.Local}
	out = askImpact(t, s, map[string]any{"settings": cfg, "numbers": nos, "text": base[i].Detail})
	p := pickOf(out, key) // 시험 중이어도 예외인 글은 보인다
	if p == nil || !p.Frozen || p.Mark != "" {
		t.Fatalf("%+v", p)
	}
	save(cfg, out)
	if row := rowsOf(t, s, nos[i]).Rows[0]; !reflect.DeepEqual(row.Candidates, base[i].Candidates) {
		t.Errorf("예외가 바뀜 %+v", row)
	}

	cfg["weights"] = []Weight{{"LDAP", 10}}
	out = askImpact(t, s, map[string]any{"settings": cfg, "numbers": nos, "marks": map[string]string{key: markApp}})
	p = pickOf(out, key)
	save(cfg, out)
	row := rowsOf(t, s, nos[i]).Rows[0]
	if p == nil || p.After != row.Ref.Gubun+" · "+row.Ref.Detail || row.Suggestion.Row == base[i].Suggestion.Row {
		t.Errorf("예외가 풀리지 않음 %+v %+v", p, row.Suggestion)
	}
	for _, l := range out.Local {
		if l.Key == key {
			t.Errorf("기록이 남음 %+v", l)
		}
	}
}

// 단어마다의 점수 변화를 더하면 전체 변화가 된다.
func TestImpactStepsAddUp(t *testing.T) {
	m := NewMatcher(keywordRefs(), keywordPast(keywordRefs()), nil)
	var texts []impactText
	for i, c := range keywordCases {
		texts = append(texts, impactText{"row", fmt.Sprint(i), c.text})
	}
	n := 0
	for _, cfg := range []Settings{
		{Weights: []Weight{{"LDAP", 10}}}, {Weights: []Weight{{"패치", 0.1}, {"메모리", 5}, {"디스크", 4}}},
		{Weights: []Weight{{"디스크", 5}}, Rules: []Rule{rule(30, ruleAny, "서비스 요청관리", "", "디스크")}},
		{Weights: []Weight{{"패치", 9}, {"디스크", 10}, {"LDAP", 0.1}}}, {Weights: []Weight{{"메모리", 10}, {"디스크", 0.1}}},
	} {
		out, ok := newReviewer(m, impactQuery{old: Settings{Weights: []Weight{{"패치", 2}}}, new: cfg, texts: texts}).review()
		if !ok {
			t.Fatal()
		}
		for _, p := range out.Picks {
			for _, it := range p.Items {
				at := it.From
				for _, s := range it.Steps {
					if s.From != at || s.From == s.To {
						t.Errorf("%+v", it)
					}
					at = s.To
					n++
				}
				if at != it.To {
					t.Errorf("합이 다름 %+v", it)
				}
			}
		}
	}
	if n < 5 {
		t.Errorf("단계 %d", n)
	}
}

// 추천값은 가장 가까운 값이고, 넣으면 정말로 체크가 지켜진다. 값이 없으면 없다고 한다.
func TestImpactAdvice(t *testing.T) {
	refs := keywordRefs()
	m := NewMatcher(refs, keywordPast(refs), nil)
	var texts []impactText
	for i, c := range keywordCases {
		texts = append(texts, impactText{"row", fmt.Sprint(i), c.text})
	}
	run := func(cfg Settings, word string, marks map[string]string) impactReply {
		t.Helper()
		out, ok := newReviewer(m, impactQuery{old: Settings{}, new: cfg, word: word, marks: marks, texts: texts}).review()
		if !ok {
			t.Fatal()
		}
		return out
	}
	good := func(c impactCount) bool { return c.LockKept == c.Locks && c.AppMoved == c.Apps }
	byValue, byWord, none := 0, 0, 0
	for _, word := range []string{"LDAP", "디스크", "패치", "메모리", "방화벽", "점검", "확인"} {
		for _, v := range []float64{0.1, 5, 10} {
			cfg := Settings{Weights: []Weight{{word, v}}}
			picks := run(cfg, word, nil).Picks
			for i, p := range picks {
				marks := map[string]string{p.Key: markLock}
				if len(picks) > 1 {
					marks[picks[(i+1)%len(picks)].Key] = markApp
				}
				out := run(cfg, word, marks)
				if out.Late {
					t.Fatal("시간 초과")
				}
				// 하나씩 모두 넣어 본 답
				near := 0.0
				for k := 1; k <= 100; k++ {
					x := float64(k) / 10
					if x != 1 && x != v && good(run(Settings{Weights: []Weight{{word, x}}}, "", marks).Count) && (near == 0 || absf(x-v) < absf(near-v)) {
						near = x
					}
				}
				if a := out.ByValue; (a != nil) != (near > 0) || a != nil && absf(a.Set[0].Value-v) != absf(near-v) {
					t.Errorf("%s ×%v: 추천 %+v, 실제 %v", word, v, a, near)
				}
				for _, a := range []*impactAdvice{out.ByValue, out.ByWord} {
					if a == nil {
						continue
					}
					if got := run(Settings{Weights: withWeights(cfg.Weights, a.Set...)}, word, marks); !good(a.Count) || got.Count != a.Count {
						t.Errorf("%s ×%v: 추천 %+v, 넣으면 %+v", word, v, a, got.Count)
					}
				}
				if a := out.ByValue; a != nil {
					byValue++
				}
				if a := out.ByWord; a != nil {
					byWord++
					if weightOf(a.Set, word) != 1 {
						t.Errorf("지금 단어를 바꿈 %+v", a.Set)
					}
				}
				if out.ByValue == nil && out.ByWord == nil {
					none++
				}
			}
		}
	}
	t.Logf("값 %d, 함께 %d, 없음 %d", byValue, byWord, none)
	if byValue < 3 || byWord < 1 {
		t.Error("추천이 거의 없음")
	}
}

func absf(x float64) float64 { return max(x, -x) }

// 예외로 둔 글을 그때의 전체 설정과 똑같이 채점한다. 겹치는 단어와 제외 단어를 마구 섞어 본다.
func TestFreezeIsExact(t *testing.T) {
	refs := keywordRefs()
	m := NewMatcher(refs, keywordPast(refs), nil)
	words := []string{"LDAP", "디스크", "디스크 증설", "스크", "패치", "점검", "ldap 계정", "서버", "메모리", "방화벽", "요청", "장애"}
	rnd := rand.New(rand.NewPCG(1, 2))
	some := func(n int) (out []string) {
		for _, i := range rnd.Perm(len(words))[:rnd.IntN(n+1)] {
			out = append(out, words[i])
		}
		return out
	}
	for range 300 {
		var cfg, other Settings
		for _, w := range some(5) {
			cfg.Weights = append(cfg.Weights, Weight{w, float64(rnd.IntN(60)+1) / 10})
		}
		cfg.Ignore = some(2)
		for _, w := range some(2) {
			cfg.Rules = append(cfg.Rules, rule(rnd.IntN(80)-90, ruleAny, "서비스 요청관리", "", w))
		}
		c := keywordCases[rnd.IntN(len(keywordCases))]
		own := []Weight{{"디스크", 2}}
		cfg.Local = []LocalWeights{{Key: detailKey(c.text), Weights: own}}
		other.Weights, other.Ignore = []Weight{{"점검", 9}}, []string{"서버"}
		local, err := cleanLocal([]LocalWeights{{detailKey(c.text), own, "", freeze(cfg, c.text)}})
		if err != nil {
			t.Fatal(err)
		}
		other.Local = local
		if a, b := RankWith(m, cfg, c.text), RankWith(m, other, c.text); !reflect.DeepEqual(a.scores, b.scores) || !reflect.DeepEqual(a.Candidates, b.Candidates) {
			t.Fatalf("%s: %+v\n%+v\n%+v", c.name, cfg, a.Candidates, b.Candidates)
		}
	}
}

// 과거 기록이 수만 줄이어도 확인과 추천이 오래 걸리지 않는다.
func TestImpactManyPast(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	refs := keywordRefs()
	var hist []HistRow
	for i := range 40000 {
		r := refs[i%len(refs)]
		hist = append(hist, HistRow{Gubun: r.Gubun, Detail: r.Detail, Work: fmt.Sprintf("web%c%c%c 등 개발인프라 %s %c%c 진행", 'a'+i%26, 'a'+i/26%26, 'a'+i/676%26, r.Detail, '가'+rune(i%700), '나'+rune(i/700))})
	}
	past := NewPast(hist)
	m := newMatcher(refs, past, nil, Settings{})
	var texts []impactText
	for i, c := range keywordCases {
		texts = append(texts, impactText{"row", fmt.Sprint(i), c.text})
	}
	for _, x := range past.texts {
		texts = append(texts, impactText{"past", "", x})
	}
	q := impactQuery{new: Settings{Weights: []Weight{{"LDAP", 10}}}, word: "LDAP", texts: texts}
	at := time.Now()
	out, ok := newReviewer(m, q).review()
	d := time.Since(at)
	t.Logf("서로 다른 과거 %d줄, %v, 바뀜 %d, 점수만 %d, 못 봄 %d", len(past.texts), d, out.PickCount, out.ScoreOnly, out.Skipped)
	if !ok || len(texts) < 30000 || out.Skipped == 0 || d > 20*time.Second {
		t.Errorf("ok %v, %v", ok, d)
	}
	q.marks = map[string]string{}
	for i, p := range out.Picks {
		q.marks[p.Key] = []string{markLock, markApp}[min(i%4, 1)]
	}
	at = time.Now()
	out, ok = newReviewer(m, q).review()
	d = time.Since(at)
	t.Logf("체크 %d건, 추천 %v, %+v, 값 %+v, 함께 %+v, 시간 부족 %v", len(q.marks), d, out.Count, out.ByValue, out.ByWord, out.Late)
	if !ok || len(q.marks) == 0 || d > 20*time.Second {
		t.Errorf("ok %v, 체크 %d, %v", ok, len(q.marks), d)
	}
}
