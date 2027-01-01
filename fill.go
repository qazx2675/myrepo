package main

// "지난번처럼 채우기"(회색 제안)와 상세 내용에서 드래그한 글의 판단.

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var (
	beforeServerRe = regexp.MustCompile(`([A-Z][A-Za-z0-9]*(?:,[A-Z][A-Za-z0-9]*)*)(\s*(?:서버|호스트|노드|장비))`)
	daeRe          = regexp.MustCompile(`\d+(\s*대)`)
	rangeTailRe    = regexp.MustCompile(`^\s*[~∼〜]\s*[A-Za-z0-9-]*\d`)
	hostGapRe      = regexp.MustCompile(`^[\s,~\-∼〜]*$`)
)

// hostsIn 은 글의 호스트 이름이다. 규칙에 맞는 것이 있으면 그것만, 없으면 추측한 것이다(IP 제외).
func (h *hostCfg) hostsIn(s string) (names []string, known bool) {
	s = h.expandRanges(s)
	if names, _ = h.find(s); len(names) > 0 {
		return names, true
	}
	hits, _ := scanHosts(s)
	for _, x := range hits {
		if !ipRe.MatchString(x.val) {
			names = append(names, x.val)
		}
	}
	return distinct(names), false
}

// hostValue 는 작업내용에 적을 이름이다. 한 대면 전체 이름, 여러 대면 앞부분만 콤마로 잇는다.
func (h *hostCfg) hostValue(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return h.joinPrefixes(names)
}

// replaceHosts 는 작업내용의 호스트 자리를 names 로 바꾼다. names 가 비면 옛 이름을 OO 로 비운다.
func (h *hostCfg) replaceHosts(work string, names []string) string {
	v, n := h.hostValue(names), len(names)
	parts, slots := SplitTemplate(work)
	if h != nil && h.works[squash(work)] {
		markHostSlot(slots)
	}
	values := make([]string, len(slots))
	filled := false
	for i, s := range slots {
		switch s.Kind {
		case KindTarget:
			values[i], filled = v, filled || v != ""
		case KindCount:
			if n > 0 {
				values[i] = strconv.Itoa(n)
			}
		}
	}
	work = Render(parts, slots, values)
	if !filled {
		old, _ := h.find(work) // 지울 자리를 찾을 때는 범위를 풀지 않는다
		if len(old) == 0 {
			old, _ = h.hostsIn(work)
		}
		to := v
		if to == "" {
			to = "OO"
		}
		if a, b := hostRegion(work, old); b > a {
			b += len(rangeTailRe.FindString(work[b:]))
			work = work[:a] + to + work[b:]
		} else if v != "" {
			if m := beforeServerRe.FindStringSubmatchIndex(work); m != nil {
				work = work[:m[2]] + v + work[m[3]:]
			}
		}
	}
	if n > 0 {
		work = daeRe.ReplaceAllString(work, strconv.Itoa(n)+"${1}")
	}
	return work
}

// hostRegion 은 이어 적은 호스트 이름들의 [시작,끝)이다. 첫 덩어리만 본다.
func hostRegion(s string, names []string) (a, b int) {
	for _, name := range names {
		i := strings.Index(s[b:], name)
		switch {
		case i < 0:
		case b == 0:
			a = strings.Index(s, name)
			b = a + len(name)
		case hostGapRe.MatchString(s[b : b+i]):
			b += i + len(name)
		}
	}
	return a, b
}

// bigrams 는 글자(한글·영문)만 남긴 두 글자 묶음이다. 숫자와 이름의 번호는 비슷함을 보는 데 쓰지 않는다.
func bigrams(s string) map[[2]rune]bool {
	out := map[[2]rune]bool{}
	var prev rune
	for _, r := range strings.ToLower(s) {
		if !unicode.IsLetter(r) || r == 'ㅇ' {
			prev = 0
			continue
		}
		if prev != 0 {
			out[[2]rune{prev, r}] = true
		}
		prev = r
	}
	return out
}

type likeRow struct {
	Gubun   string `json:"gubun"`
	Detail  string `json:"detail"`
	Work    string `json:"work"`
	Infra   string `json:"infra"`
	Minutes int    `json:"minutes"`
}

const (
	minLike      = 0.3 // 치지 않고 상세 내용만으로 고를 때 작업내용의 글자 묶음 가운데 이만큼은 상세 내용에 있어야 한다
	maxLikeTable = 500
)

// bestLike 는 지난 것 가운데 가장 비슷한 하나다. typed 가 있으면 그 낱말이 모두 든 것 중에서 고른다.
func bestLike(rows []likeRow, detail, typed, gubun, sub string) (best likeRow, ok bool) {
	toks := slices.DeleteFunc(strings.Fields(strings.ToLower(typed)), func(t string) bool { return t == "oo" })
	in := bigrams(detail)
	same := pairKey(gubun, sub)
	bestScore, count, seen := 0.0, map[string]int{}, map[string]float64{}
	for _, r := range rows {
		work := strings.TrimSpace(r.Work)
		if work == "" || work == strings.TrimSpace(typed) {
			continue
		}
		low := strings.ToLower(work)
		if slices.ContainsFunc(toks, func(t string) bool { return !strings.Contains(low, t) }) {
			continue
		}
		key := pairKey(r.Gubun, r.Detail) + "\x00" + squash(work)
		count[key]++
		score, done := seen[key]
		if !done {
			grams, hit := bigrams(work), 0
			for g := range grams {
				if in[g] {
					hit++
				}
			}
			if len(grams) > 0 {
				score = float64(hit) / float64(len(grams))
			}
			seen[key] = score
		}
		isSame := sub != "" && pairKey(r.Gubun, r.Detail) == same
		if len(toks) == 0 && !isSame && score < minLike {
			continue
		}
		total := score + min(float64(count[key]), 20)/200 // 자주 적은 것이 조금 앞선다
		if isSame {
			total += 1
		}
		if len(toks) > 0 && strings.HasPrefix(low, strings.ToLower(strings.TrimSpace(typed))) {
			total += 2
		}
		if total >= bestScore { // 같으면 나중(최근) 것
			best, bestScore, ok = r, total, true
		}
	}
	return best, ok
}

func (s *Server) handleLike(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Detail, Typed, Gubun, Sub string
		Table                     []likeRow
	}
	if !readBody(w, r, &req) {
		return
	}
	past, ok := s.waitPast(r.Context())
	if !ok {
		return
	}
	// 1-3: 과거 기록 자동완성을 껐으면 회색 제안에도 과거 기록을 쓰지 않는다(지금 표는 쓴다)
	history := past.raw
	if d := s.st.Snapshot(); !d.Cfg().UseHistory && featureOn(d, "k13") {
		history = nil
	}
	rows := make([]likeRow, 0, len(history)+len(req.Table))
	for _, h := range history {
		rows = append(rows, likeRow{h.Gubun, h.Detail, h.Work, canonInfra(h.Infra, ""), h.Minutes})
	}
	rows = append(rows, req.Table[:min(len(req.Table), maxLikeTable)]...) // 지금 표가 뒤에 와서 같은 값이면 먼저다
	best, found := bestLike(rows, req.Detail, req.Typed, req.Gubun, req.Sub)
	if !found {
		reply(w, http.StatusOK, map[string]any{"like": nil})
		return
	}
	// 옛 호스트 이름과 대수는 이번 인시던트의 것으로 바꾼다
	hr := s.hostCfg()
	names, _ := hr.hostsIn(req.Detail)
	best.Work = hr.replaceHosts(best.Work, names)
	// 섞였으면(OO) 추측으로 덮지 않고 닮은 행의 값을 둔다
	if v := hr.infraFor(names); v != "" && v != infraMixed {
		best.Infra = v
	}
	best.Infra = hr.show(best.Infra)
	reply(w, http.StatusOK, map[string]any{"like": best})
}

// handleJudge 는 드래그한 글만 보고 판단한다.
// mode: all(항목·호스트·대수), host(호스트와 대수), count(대수), item(항목·작업).
// Host, Count 는 이 행에 남아 있는 호스트 드래그의 글과 대수 드래그가 센 수다. 항목이 바뀌어도 그대로 다시 넣는다.
func (s *Server) handleJudge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode, Selection, Detail, Work, Host string
		Count                               int
	}
	if !readBody(w, r, &req) {
		return
	}
	if !slices.Contains([]string{"all", "host", "count", "item"}, req.Mode) || strings.TrimSpace(req.Selection) == "" || req.Count < 0 || req.Count > 100000 {
		fail(w, http.StatusBadRequest, "판단할 글이 없습니다")
		return
	}
	hr := s.hostCfg()
	out := struct {
		Ref   *RefRow  `json:"ref"`
		Work  string   `json:"work"`
		Hosts []string `json:"hosts"`
		Count int      `json:"count"`
		Infra string   `json:"infra"` // 호스트 이름으로 정한 인프라구분. 없으면 빈 글
		// InfraWhy 는 Infra 가 추측일 때 이유(mixed)다. 확실하면 빈 글이다
		InfraWhy string `json:"infraWhy,omitempty"`
	}{Work: req.Work, Hosts: []string{}}
	if req.Mode == "count" {
		if req.Count > 0 {
			out.Count = req.Count
			out.Work = withCount(out.Work, req.Count)
		}
		reply(w, http.StatusOK, out)
		return
	}
	hostText := req.Selection
	if req.Mode == "item" {
		hostText = req.Host
	}
	names := selectionHosts(hr, hostText)
	if req.Mode != "host" {
		ix, ok := s.index(r.Context())
		if !ok {
			return
		}
		if a := ix.m.Analyze(req.Selection); a.Suggestion.Row >= 0 {
			ref := ix.m.refs[a.Suggestion.Row]
			out.Ref = &ref
			out.Work = fillSlots(req.Selection, ref.Template, hr).Text
			if len(names) == 0 { // 드래그한 곳에 이름이 없으면 상세 내용 전체에서 찾는다
				names, _ = hr.hostsIn(req.Detail)
			}
		}
	}
	if len(names) > 0 {
		out.Hosts = names
		out.Work = hr.replaceHosts(out.Work, names)
		// 섞인 때만 기본값을 넣는다. 규칙에 맞는 이름이 없으면 빈 글로 두어 화면의 값을 지킨다
		if out.Infra = hr.infraFor(names); out.Infra == infraMixed {
			out.Infra, out.InfraWhy = hr.guess(), "mixed"
		}
	}
	// 대수 드래그가 있으면 그 수가 먼저고, 없으면 호스트가 여러 대일 때 그 수다
	switch {
	case req.Count > 0:
		out.Count = req.Count
	case len(names) > 1:
		out.Count = len(names)
	}
	if out.Count > 0 {
		out.Work = withCount(out.Work, out.Count)
	}
	reply(w, http.StatusOK, out)
}

// selectionHosts 는 드래그한 글의 호스트 이름이다. 모양에 맞는 것이 없으면 줄마다 하나씩 적은 이름을 쓴다.
func selectionHosts(hr *hostCfg, text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	names, known := hr.hostsIn(text)
	if !known && len(names) == 0 {
		for _, line := range strings.Split(text, "\n") {
			if f := strings.Fields(line); len(f) == 1 && tokenRe.FindString(f[0]) == f[0] {
				names = append(names, f[0])
			}
		}
		names = distinct(names)
	}
	return names
}

var (
	ooDaeRe      = regexp.MustCompile(`(?:OO|ㅇㅇ|○○)(\s*대)`)
	serverWordRe = regexp.MustCompile(`서버|호스트|노드|장비|VM`)
)

// withCount 는 작업내용에 대수를 적는다. 이미 "N대"나 "OO대"가 있으면 그 수를 바꾸고,
// 없으면 첫 "서버" 같은 낱말 뒤에("SBR,SPR 서버 3대"), 그런 낱말도 없으면 끝에 붙인다.
func withCount(work string, n int) string {
	num := strconv.Itoa(n)
	if daeRe.MatchString(work) {
		return daeRe.ReplaceAllString(work, num+"${1}")
	}
	if ooDaeRe.MatchString(work) {
		return ooDaeRe.ReplaceAllString(work, num+"${1}")
	}
	if loc := serverWordRe.FindStringIndex(work); loc != nil {
		return work[:loc[1]] + " " + num + "대" + work[loc[1]:]
	}
	return strings.TrimRight(work, " ") + " " + num + "대"
}
