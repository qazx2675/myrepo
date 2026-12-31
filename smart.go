package main

// 추천을 고치고 확인하는 기능: 기본 조건(GPU), "다음부터 이렇게", 추천 정확도 확인.

import (
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// builtinRules 는 사용자가 알려 준 업무 규칙이다. GPU 드라이버·취약점 작업은 GPU 장애나 보안 취약점이 아니라
// "패키지 설치" 항목이다. 기준표에 그런 이름의 항목이 있을 때만 쓴다.
func builtinRules(refs []RefRow) []boundRule {
	var rows []int
	for i, r := range refs {
		if name := squash(r.Detail); strings.Contains(name, "패키지") && strings.Contains(name, "설치") {
			rows = append(rows, i)
		}
	}
	if len(rows) == 0 {
		for i, r := range refs {
			if strings.Contains(squash(r.Detail), "패키지") {
				rows = append(rows, i)
			}
		}
	}
	if len(rows) == 0 {
		return nil
	}
	var out []boundRule
	for _, words := range [][]string{{"gpu", "취약점"}, {"gpu", "드라이버"}} {
		out = append(out, boundRule{Rule: Rule{On: true, Words: words, Mode: "all", Points: 90}, low: []string{foldText(words[0]), foldText(words[1])}, rows: rows})
	}
	return out
}

var (
	teachTokenRe = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*|[가-힣]{2,}`)
	teachStop    = map[string]bool{"안녕하세요": true, "요청": true, "부탁": true, "서버": true, "확인": true, "조치": true, "작업": true, "진행": true, "관련": true,
		"감사": true, "대상": true, "아래": true, "내용": true, "해당": true, "예정": true, "필요": true, "문의": true, "건입니다": true}
)

// teachWords 는 "이 낱말이 있으면 이 항목" 규칙에 넣을 만한 낱말을 앞에서부터 셋까지 준다.
func teachWords(line string, hr *hostCfg) []string {
	line = hr.blankNames(line)
	var latin, other []string
	for _, loc := range teachTokenRe.FindAllStringIndex(line, -1) {
		w := line[loc[0]:loc[1]]
		if loc[1] < len(line) && line[loc[1]] >= '0' && line[loc[1]] <= '9' {
			continue // 번호가 붙은 이름(호스트 등)
		}
		if _, ok := hr.prefix(w); ok {
			continue
		}
		if isHangul([]rune(w)[0]) {
			if rs := []rune(w); len(rs) > 2 && strings.ContainsRune("을를은는이가의에로", rs[len(rs)-1]) {
				w = string(rs[:len(rs)-1])
			}
			if teachStop[w] || strings.HasSuffix(w, "니다") || strings.HasSuffix(w, "세요") {
				continue
			}
			other = append(other, w)
			continue
		}
		if len(w) >= 2 {
			latin = append(latin, w)
		}
	}
	out := distinct(append(latin, other...))
	return out[:min(len(out), 3)]
}

func (s *Server) handleTeachWords(w http.ResponseWriter, r *http.Request) {
	var req struct{ Detail, Gubun, Item string }
	if !readBody(w, r, &req) {
		return
	}
	ix, ok := s.index(r.Context())
	if !ok {
		return
	}
	a := ix.m.Analyze(req.Detail)
	line := req.Detail
	if len(a.segs) > 0 {
		line = a.segs[0].text
		want := pairKey(req.Gubun, req.Item)
		for i, sc := range a.scores {
			if ix.m.keys[i] == want && sc.raw >= minScore {
				line = a.segs[sc.seg].text
				break
			}
		}
	}
	hr := s.hostCfg()
	known := s.hostContext(hr, req.Detail)
	words := hr.learnable(teachWords(line, hr), known)
	if len(words) == 0 { // 첫 문장에 쓸 낱말이 없으면 글 전체에서 찾는다
		words = hr.learnable(teachWords(req.Detail, hr), known)
	}
	reply(w, http.StatusOK, map[string]any{"words": append([]string{}, words...)})
}

// handleTeachCheck 는 끌어 고른 낱말에서 호스트 이름을 뺀다.
func (s *Server) handleTeachCheck(w http.ResponseWriter, r *http.Request) {
	var req struct{ Words []string }
	if !readBody(w, r, &req) {
		return
	}
	hr := s.hostCfg()
	words := hr.learnable(req.Words[:min(len(req.Words), 50)], s.hostContext(hr, strings.Join(req.Words, " ")))
	reply(w, http.StatusOK, map[string]any{"words": append([]string{}, words...)})
}

// handleTeach 는 낱말이 모두 있으면 그 항목을 앞세우는 조건을 설정에 더한다.
func (s *Server) handleTeach(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Words       []string
		Gubun, Item string
	}
	if !readBody(w, r, &req) {
		return
	}
	var words []string
	for _, v := range req.Words {
		if v = strings.TrimSpace(v); v != "" {
			words = append(words, v)
		}
	}
	hr := s.hostCfg()
	kept := hr.learnable(words, s.hostContext(hr, strings.Join(words, " ")))
	skipped := len(words) - len(kept)
	if words = kept; len(words) == 0 && skipped > 0 {
		fail(w, http.StatusBadRequest, "호스트 이름은 학습하지 않습니다. 다른 낱말을 고르세요")
		return
	}
	if len(words) == 0 || req.Item == "" {
		fail(w, http.StatusBadRequest, "낱말을 하나 이상 적어야 합니다")
		return
	}
	var bad error
	added := false
	err := s.st.UpdateIf(func(d *Data) error {
		cfg := d.Cfg()
		rule := Rule{On: true, Words: words, Mode: "all", Gubun: req.Gubun, Detail: req.Item, Points: maxRulePoints}
		if !slices.ContainsFunc(cfg.Rules, func(x Rule) bool { return ruleKey(x) == ruleKey(rule) }) {
			cfg.Rules = append(cfg.Rules, rule)
			added = true
		}
		next, err := NormalizeSettings(cfg)
		if err != nil {
			bad = err
			return err
		}
		d.Settings, d.SettingsRev = &next, newSettingsRev(d.SettingsRev)
		return nil
	})
	switch {
	case bad != nil:
		fail(w, http.StatusBadRequest, bad.Error())
	case err != nil:
		fail(w, http.StatusInternalServerError, saveFailed)
	default:
		reply(w, http.StatusOK, map[string]any{"added": added, "words": words, "skipped": skipped})
	}
}

// handleUnteach 는 방금 배운 조건을 지운다. 바로 학습한 것을 [취소]할 때 쓴다.
func (s *Server) handleUnteach(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Words       []string
		Gubun, Item string
	}
	if !readBody(w, r, &req) {
		return
	}
	want := ruleKey(Rule{On: true, Words: req.Words, Mode: "all", Gubun: req.Gubun, Detail: req.Item, Points: maxRulePoints})
	err := s.st.UpdateIf(func(d *Data) error {
		cfg := d.Cfg()
		cfg.Rules = slices.DeleteFunc(slices.Clone(cfg.Rules), func(x Rule) bool { return ruleKey(x) == want })
		d.Settings, d.SettingsRev = &cfg, newSettingsRev(d.SettingsRev)
		return nil
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, saveFailed)
		return
	}
	reply(w, http.StatusOK, struct{}{})
}

// ---------- 추천 정확도 ----------

const maxAccuracyTests = 3000

type confusion struct {
	Want    string `json:"want"`
	Got     string `json:"got"`
	Count   int    `json:"count"`
	Example string `json:"example"`
}

type accuracy struct {
	Total      int         `json:"total"`   // 과거 기록의 줄
	Tested     int         `json:"tested"`  // 떼어 놓고 맞혀 본 줄
	Top1       int         `json:"top1"`    // 첫 추천이 맞은 줄
	Top5       int         `json:"top5"`    // 후보 안에 있던 줄
	None       int         `json:"none"`    // 추천이 없던 줄
	Unknown    int         `json:"unknown"` // 항목이 지금 기준표에 없어 뺀 줄
	Confusions []confusion `json:"confusions"`
}

// measure 는 과거 기록에서 열에 한 줄쯤을 떼어 놓고, 나머지로 색인을 만들어 그 줄의 작업내용을 맞혀 본다.
func measure(refs []RefRow, hist []HistRow, cfg Settings) accuracy {
	out := accuracy{Total: len(hist), Confusions: []confusion{}}
	names := map[string]string{}
	for _, r := range refs {
		names[pairKey(r.Gubun, r.Detail)] = r.Gubun + " · " + r.Detail
	}
	step := max(10, len(hist)/maxAccuracyTests+1)
	if len(hist) < 200 {
		step = max(2, len(hist)/20)
	}
	var train, test []HistRow
	for i, h := range hist {
		switch {
		case i%step != 0:
			train = append(train, h)
		case names[pairKey(h.Gubun, h.Detail)] == "":
			out.Unknown++
		case strings.TrimSpace(h.Work) != "":
			test = append(test, h)
		}
	}
	if len(test) == 0 {
		return out
	}
	m := newMatcher(refs, NewPast(train), nil, cfg)
	got := make([]Analysis, len(test))
	eachLimited(pastWorkers(8), len(test), func(i int) { got[i] = m.Analyze(test[i].Work) })
	type pair struct{ want, got string }
	wrong := map[pair]*confusion{}
	for i, h := range test {
		out.Tested++
		want := pairKey(h.Gubun, h.Detail)
		a := got[i]
		if slices.ContainsFunc(a.Candidates, func(c Candidate) bool { return m.keys[c.Row] == want }) {
			out.Top5++
		}
		switch {
		case a.Suggestion.Row < 0:
			out.None++
		case m.keys[a.Suggestion.Row] == want:
			out.Top1++
		default:
			p := pair{want, m.keys[a.Suggestion.Row]}
			if wrong[p] == nil {
				wrong[p] = &confusion{Want: names[p.want], Got: names[p.got], Example: h.Work}
			}
			wrong[p].Count++
		}
	}
	for _, c := range wrong {
		out.Confusions = append(out.Confusions, *c)
	}
	sort.Slice(out.Confusions, func(i, j int) bool {
		a, b := out.Confusions[i], out.Confusions[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Want+a.Got < b.Want+b.Got
	})
	out.Confusions = out.Confusions[:min(len(out.Confusions), 15)]
	return out
}

func (s *Server) handleAccuracy(w http.ResponseWriter, r *http.Request) {
	past, ok := s.waitPast(r.Context())
	if !ok {
		return
	}
	d := s.st.Snapshot()
	reply(w, http.StatusOK, measure(d.Refs, past.raw, d.Cfg()))
}
