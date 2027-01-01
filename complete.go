package main

import (
	"cmp"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ---------- 과거 문장 나누기 ----------

var longNoRe = regexp.MustCompile(`\d{5,}`)

const (
	brackets       = "()[]{}<>（）［］【】「」『』〈〉"
	maxCompleteRow = 300 // 이보다 긴 문장은 앞부분만 제안에 쓴다
)

// privateSpans 는 다른 건의 문장에서 가져오면 안 되는 자리다. 식별자에 대수, 긴 번호, 그 줄의 번호를 더한다.
func privateSpans(s, no string) [][2]int {
	spans, _ := idSpans(s)
	if strings.ContainsAny(s, "0123456789") {
		for _, m := range countRe.FindAllStringSubmatchIndex(s, -1) {
			if afterCountOK([]rune(s[m[1]:])) {
				spans = append(spans, [2]int{m[2], m[1]})
			}
		}
		for _, m := range longNoRe.FindAllStringIndex(s, -1) {
			spans = append(spans, [2]int{m[0], m[1]})
		}
		for _, m := range tokenRe.FindAllStringIndex(s, -1) {
			if incNoRe.MatchString(s[m[0]:m[1]]) { // INC-12
				spans = append(spans, [2]int{m[0], m[1]})
			}
		}
	}
	for _, n := range strings.FieldsFunc(no, func(r rune) bool { return strings.ContainsRune(" ,;/", r) }) {
		if i := strings.Index(s, n); i >= 0 && len(n) >= 4 {
			spans = append(spans, [2]int{i, i + len(n)})
		}
	}
	return mergeSpans(spans)
}

// afterBoundary 는 문장 끝이나 괄호 바로 뒤의 위치들이다.
func afterBoundary(s string) []int {
	var out []int
	for i, r := range s {
		end := i + utf8.RuneLen(r)
		switch {
		case strings.ContainsRune(brackets, r) || strings.ContainsRune("!?。;", r),
			r == '.' && (end == len(s) || s[end] == ' '):
			out = append(out, end)
		}
	}
	return out
}

func tidyEnd(s string) string { return strings.TrimRight(s, " ([{<（［【「『〈,·/-:~&") }

// fragments 는 과거 문장에서 제안에 쓸 조각이다. 식별자에서 자르고, 문장 끝과 괄호 뒤에서 시작하는 조각을 더한다.
// 조각은 원래 문장의 일부를 가리키므로 글을 다시 저장하지 않는다.
func fragments(work, no string) []string {
	work = strings.ToValidUTF8(work, "")
	if strings.ContainsAny(work, "\r\n\t") || strings.Contains(work, "  ") || strings.TrimSpace(work) != work {
		work = oneLine(work)
	}
	if len(work) > maxCompleteRow {
		if rs := []rune(work); len(rs) > maxCompleteRow {
			work = string(rs[:maxCompleteRow])
		}
	}
	var out []string
	add := func(s string) {
		if s = tidyEnd(strings.TrimLeft(s, " ,·/-:~&")); utf8.RuneCountInString(s) >= 2 && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	from := 0
	for _, sp := range append(privateSpans(work, no), [2]int{len(work), len(work)}) {
		piece := work[from:sp[0]]
		add(piece)
		for _, i := range afterBoundary(piece) {
			add(piece[i:])
		}
		from = sp[1]
	}
	return out
}

func isWordBreak(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(brackets, r) || strings.ContainsRune(",./·:;!?~&\"'", r)
}

// ---------- 제안 목록 ----------

// entry 는 제안할 글 하나다. key 는 소문자 글, n 은 쓴 횟수, last 는 마지막 위치다.
type entry struct {
	key, text string
	n, last   int32
}

// entrySet 은 같은 글(대소문자 무시)을 하나로 모은다. 글은 마지막에 쓴 모양이다.
type entrySet struct {
	at  map[string]int32
	all []entry
}

func (e *entrySet) add(text string, last int32) {
	if e.at == nil {
		e.at = map[string]int32{}
	}
	key := foldText(text)
	i, ok := e.at[key]
	if !ok {
		i = int32(len(e.all))
		e.at[key] = i
		e.all = append(e.all, entry{key: key})
	}
	x := &e.all[i]
	x.text, x.n, x.last = text, x.n+1, last
}

func (e *entrySet) sorted() []entry {
	slices.SortFunc(e.all, func(a, b entry) int { return cmp.Compare(a.key, b.key) })
	return e.all
}

// rest 는 typed 로 시작하는 글 중 가장 많이, 같으면 가장 최근에 쓴 것의 나머지다. exact 는 똑같은 글이 있는지다.
func rest(list []entry, typed string) (out string, exact bool) {
	key := foldText(typed)
	var best *entry
	for i := sort.Search(len(list), func(i int) bool { return list[i].key >= key }); i < len(list) && strings.HasPrefix(list[i].key, key); i++ {
		e := &list[i]
		if len(e.key) == len(key) {
			exact = true
		} else if best == nil || e.n > best.n || e.n == best.n && e.last > best.last {
			best = e
		}
	}
	if best == nil {
		return "", exact
	}
	return best.text[len(typed):], exact // foldText 는 길이를 바꾸지 않는다
}

// pastWords 는 과거 기록에서 온 제안 목록이다.
type pastWords struct {
	work, words, infra, user, dept []entry
}

func newPastWords(hist []HistRow, frags [][]string) pastWords {
	var work, words, infra, user, dept entrySet
	value := func(e *entrySet, v string, i int) {
		if v = oneLine(strings.ToValidUTF8(v, "")); v != "" {
			e.add(v, int32(i))
		}
	}
	for i, h := range hist {
		value(&infra, canonInfra(h.Infra, ""), i)
		value(&user, h.User, i)
		value(&dept, h.Dept, i)
		longest := 0
		for _, f := range frags[i] {
			work.add(f, int32(i))
			// 괄호 뒤 조각은 앞 조각에 들어 있으므로 낱말을 두 번 세지 않는다
			if longest = max(longest, len(f)); len(frags[i]) > 1 && len(f) < longest && strings.HasSuffix(frags[i][0], f) {
				continue
			}
			addWords(&words, f, int32(i))
		}
	}
	return pastWords{work.sorted(), words.sorted(), infra.sorted(), user.sorted(), dept.sorted()}
}

func addWords(e *entrySet, text string, at int32) {
	for _, w := range strings.FieldsFunc(text, isWordBreak) {
		if utf8.RuneCountInString(w) >= 2 && strings.ContainsFunc(w, unicode.IsLetter) {
			e.add(w, at)
		}
	}
}

// Completer 는 입력하던 글의 나머지를 제안한다. 만든 뒤에는 읽기만 한다.
type Completer struct {
	phrases []entry // 직접 등록한 문구
	infra   []entry // 설정의 인프라구분
	past    pastWords
	learned []entry // 확인한 기준표 행의 낱말. 학습한 글 자체는 정규화되어 있어 문장으로는 쓰지 못한다
}

// NewCompleter 는 처음부터 모두 계산한다.
func NewCompleter(cfg Settings, hist []HistRow, learned []Learned) *Completer {
	return newCompleter(cfg, NewPast(hist).comp, learned)
}

func newCompleter(cfg Settings, past pastWords, learned []Learned) *Completer {
	list := func(in []string) []entry { // 먼저 적은 것이 앞선다
		var e entrySet
		for i, s := range in {
			e.add(s, int32(-i))
		}
		return e.sorted()
	}
	c := &Completer{infra: list(infraValues(cfg))}
	if cfg.UsePhrases {
		c.phrases = list(cfg.Phrases)
	}
	if cfg.UseHistory {
		c.past = past
		c.past.infra = showEntries(past.infra, cfg.InfraOnpremName) // 색인과 나눠 쓰는 목록이라 새로 만든다
		var words entrySet
		seen := map[refKey]bool{}
		for i, l := range learned {
			if r := (refKey{"", l.Detail, l.Template}); !seen[r] {
				seen[r] = true
				parts, _ := SplitTemplate(l.Template)
				addWords(&words, l.Detail+" "+strings.Join(parts, " "), int32(i))
			}
		}
		c.learned = words.sorted()
	}
	return c
}

// showEntries 는 인프라구분 목록을 설정의 표기로 바꾼 새 목록을 준다. 바꾼 뒤 같아진 값은 하나로 합친다.
// rest 가 이분 탐색하므로 entrySet 과 같은 키 순서로 다시 정렬한다.
func showEntries(in []entry, name string) []entry {
	out, at := []entry{}, map[string]int{}
	for _, e := range in {
		e.text = showInfra(e.text, name)
		e.key = foldText(e.text)
		if i, ok := at[e.key]; ok {
			out[i].n, out[i].last = out[i].n+e.n, max(out[i].last, e.last)
			continue
		}
		at[e.key] = len(out)
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b entry) int { return cmp.Compare(a.key, b.key) })
	return out
}

// first 는 앞의 목록부터 찾는다. 이미 완성된 글이면 더 찾지 않는다.
func first(typed string, lists ...[]entry) (out string, stop bool) {
	for _, l := range lists {
		r, exact := rest(l, typed)
		stop = stop || exact
		if r != "" {
			return r, true
		}
	}
	return "", stop
}

// Complete 는 text 뒤에 붙일 글만 준다. 없으면 빈 글이다. field 는 work, infra, user, dept 다.
func (c *Completer) Complete(field, text string) string {
	text = strings.TrimLeftFunc(text, unicode.IsSpace)
	if last, _ := utf8.DecodeLastRuneInString(text); text == "" || unicode.IsSpace(last) || !utf8.ValidString(text) || utf8.RuneCountInString(text) > maxCellRunes {
		return ""
	}
	var out string
	switch field {
	case "work":
		return c.work(text)
	case "infra":
		out, _ = first(text, c.infra, c.past.infra)
	case "user":
		out, _ = first(text, c.past.user)
	case "dept":
		out, _ = first(text, c.past.dept)
	}
	return out
}

// work 는 전체 글, 마지막 문장·괄호·식별자 뒤의 글, 마지막 낱말 순서로 찾는다. 각 단계에서 문구가 기록보다 먼저다.
func (c *Completer) work(text string) string {
	starts := append([]int{0}, afterBoundary(text)...)
	if sp := privateSpans(text, ""); len(sp) > 0 {
		starts = append(starts, sp[len(sp)-1][1])
	}
	tail := strings.TrimLeft(text[slices.Max(starts):], " ,·/-:~&")
	for _, t := range []string{text, tail} {
		if t == "" {
			continue
		}
		if out, stop := first(t, c.phrases, c.past.work); stop {
			return out
		}
	}
	word := text
	if i := strings.LastIndexFunc(text, isWordBreak); i >= 0 {
		_, n := utf8.DecodeRuneInString(text[i:])
		word = text[i+n:]
	}
	if word == "" {
		return ""
	}
	lists := [][]entry{c.phrases}
	if utf8.RuneCountInString(word) >= 2 {
		lists = append(lists, c.past.words, c.learned)
	}
	out, _ := first(word, lists...)
	return out
}

func (s *Server) handleComplete(w http.ResponseWriter, r *http.Request) {
	var req struct{ Field, Text string }
	if !readBody(w, r, &req) {
		return
	}
	if !slices.Contains([]string{"work", "infra", "user", "dept"}, req.Field) {
		fail(w, http.StatusBadRequest, "자동완성을 할 수 없는 칸입니다")
		return
	}
	ix, ok := s.index(r.Context())
	if !ok {
		return // 기다리는 동안 화면이 요청을 거두었다
	}
	reply(w, http.StatusOK, map[string]string{"rest": ix.c.Complete(req.Field, req.Text)})
}
