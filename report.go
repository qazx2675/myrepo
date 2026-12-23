package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

type Item struct {
	Entry
	Analysis
}

// Load 는 run.txt 의 각 스크립트를 읽어 분석한다. 스크립트는 실행하지 않는다.
func Load(runSh, runTxt, dir string) ([]Item, error) {
	env := map[string]string{}
	if b, err := os.ReadFile(runSh); err == nil {
		env = RunEnv(DecodeText(b))
	}
	es, err := LoadList(runTxt, dir)
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, e := range es {
		it := Item{Entry: e}
		if e.Err == "" {
			it.Analysis = Analyze(e.Src, env)
		}
		out = append(out, it)
	}
	return out, nil
}

func shortName(name string) string {
	return strings.TrimSuffix(strings.TrimPrefix(name, "check_"), ".sh")
}

func joinRefs(rs []Ref) string {
	var p []string
	for _, r := range rs {
		p = append(p, r.Text)
	}
	return strings.Join(p, ", ")
}

func checkItem(it Item, c Check) string {
	if c.Item == "" {
		return shortName(it.Name)
	}
	return c.Item
}

// SummaryLines 는 체크 1개당 한 줄이다.
func SummaryLines(it Item) []string {
	no := strconv.Itoa(it.No)
	if it.Entry.Err != "" {
		return []string{no + " " + it.Name + " | - | ?" + it.Entry.Err}
	}
	if len(it.Checks) == 0 {
		t := joinRefs(it.Files)
		if t == "" {
			t = joinRefs(it.Cmds)
		}
		if t == "" {
			t = "-"
		}
		std := "?FAIL 출력 없음"
		if it.Analysis.Err != "" {
			std = "?" + it.Analysis.Err
		}
		return []string{no + " " + shortName(it.Name) + " | " + t + " | " + std}
	}
	var out []string
	for i, c := range it.Checks {
		p := no
		if len(it.Checks) > 1 {
			p += "-" + strconv.Itoa(i+1)
		}
		t := c.Target
		if t == "" {
			t = "-"
		}
		out = append(out, p+" "+checkItem(it, c)+" | "+t+" | "+c.Std)
	}
	return out
}

// Prompt 는 고른 스크립트(없으면 cur)만 모아 외부 AI 요청문을 만든다.
func Prompt(items []Item, sel map[int]bool, memo map[int]string, cur int) string {
	pick := map[int]bool{}
	for no, v := range sel {
		if v {
			pick[no] = true
		}
	}
	if len(pick) == 0 {
		pick[cur] = true
	}
	var b strings.Builder
	b.WriteString("아래 체크를 bash로 작성. 스크립트마다 뼈대 통일.\n정상=OK, 비정상=FAIL 항목 값\n")
	var memos []string
	for _, it := range items {
		if !pick[it.No] {
			continue
		}
		for _, l := range SummaryLines(it) {
			b.WriteString(l + "\n")
		}
		if m := strings.Join(strings.Fields(memo[it.No]), " "); m != "" {
			memos = append(memos, "메모 "+strconv.Itoa(it.No)+": "+m+"\n")
		}
	}
	for _, m := range memos {
		b.WriteString(m)
	}
	return b.String()
}

type ResultRow struct {
	Status, Item, Value, Where string
	No                         int // 연결 안 되면 0
}

var reHost = regexp.MustCompile(`^[^\s:]+\s?:\s*`)

// matchMsg 는 문구(<값> 포함)가 줄과 맞는지 보고 (글자 수 점수, 값)를 낸다.
func matchMsg(msg, line string) (int, string, bool) {
	lits := strings.Split(msg, hole)
	if len(lits) == 1 {
		if msg == line {
			return len(msg), "", true
		}
		return 0, "", false
	}
	for _, l := range []string{line, line + " "} {
		pos, last, ok := len(lits[0]), lits[len(lits)-1], strings.HasPrefix(l, lits[0])
		for _, m := range lits[1 : len(lits)-1] {
			if !ok {
				break
			}
			i := strings.Index(l[pos:], m)
			ok = i >= 0
			if ok {
				pos += i + len(m)
			}
		}
		end := len(l) - len(last)
		if !ok || end < pos || !strings.HasSuffix(l, last) {
			continue
		}
		score := 0
		for _, s := range lits {
			score += len(s)
		}
		return score, strings.TrimSpace(l[pos:end]), true
	}
	return 0, "", false
}

var reSpaces = regexp.MustCompile(`\s+`)

// weak 는 문구에서 상태 단어와 <값> 을 빼면 남는 글자가 없는지 본다. 어느 스크립트의 출력인지 가릴 수 없다.
func weak(msg string) bool {
	return strings.Contains(msg, hole) &&
		!strings.ContainsFunc(strings.ReplaceAll(reStatusWord.ReplaceAllString(msg, ""), hole, ""),
			func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

var reStatusWord = regexp.MustCompile(`^(OK|FAIL|INFO)`)

// MatchResult 는 서버 한 대의 출력 줄을 체크에 연결한다. 확실하지 않으면 OK 대신 ? 로 둔다.
func MatchResult(out string, items []Item) []ResultRow {
	type at struct{ item, check int }
	rows := map[at]*ResultRow{}
	var order []at
	for i, it := range items {
		for k := 0; k < max(1, len(it.Checks)); k++ {
			r := &ResultRow{"OK", shortName(it.Name), "-", "-", it.No}
			why := ""
			switch {
			case len(it.Checks) > 0:
				r.Item = checkItem(it, it.Checks[k])
				if it.Checks[k].Msg == "" {
					why = it.Checks[k].Std
				}
			case it.Entry.Err != "":
				why = "?" + it.Entry.Err
			case it.Analysis.Err != "":
				why = "?" + it.Analysis.Err
			case len(it.Msgs) == 0:
				why = "?FAIL 출력 없음"
			}
			if why != "" {
				r.Status, r.Where = "?", why
			}
			rows[at{i, k}] = r
			order = append(order, at{i, k})
		}
	}
	where := func(p at) string {
		if cs := items[p.item].Checks; len(cs) > 0 {
			return cs[p.check].Target + " | " + cs[p.check].Std
		}
		return "?FAIL 출력 없음"
	}

	// 같은 문구를 쓰는 체크는 한 무리다. 줄 수가 무리보다 적으면 어느 것이 실패했는지 모른다.
	type group struct {
		at     []at
		values []string
	}
	var groups []*group
	byKey := map[string]*group{}
	var loose []ResultRow
	for _, raw := range strings.Split(DecodeText([]byte(out)), "\n") {
		raw = strings.TrimSpace(reSpaces.ReplaceAllString(reAnsi.ReplaceAllString(raw, ""), " "))
		cands := []string{raw}
		if s := reHost.ReplaceAllString(raw, ""); s != raw {
			cands = append(cands, s)
		}
		best, value, bline := 0, "", ""
		var hits, vague []at
		try := func(p at, msg, line string) {
			sc, v, ok := matchMsg(reSpaces.ReplaceAllString(msg, " "), line)
			switch {
			case !ok:
			case weak(msg):
				vague = append(vague, p)
			case sc > best:
				best, value, bline, hits = sc, v, line, []at{p}
			case sc == best && line == bline && hits[len(hits)-1] != p:
				hits = append(hits, p)
			}
		}
		for _, line := range cands {
			if !reStatus.MatchString(line) {
				continue
			}
			fail := strings.HasPrefix(line, "FAIL")
			for _, p := range order {
				it := items[p.item]
				owned := map[string]bool{}
				for _, c := range it.Checks {
					for _, m := range strings.Split(c.Msg, "\n") {
						owned[m] = true
					}
				}
				if fail && len(it.Checks) > 0 {
					for _, m := range strings.Split(it.Checks[p.check].Msg, "\n") {
						if m != "" {
							try(p, m, line)
						}
					}
				}
				for _, m := range it.Msgs {
					// 체크에 없는 FAIL 문구는 그 스크립트의 어느 체크인지 모른다
					if (fail && !owned[m.Text]) || (!fail && p.check == 0) {
						try(p, m.Text, line)
					}
				}
			}
			if bline == "" {
				bline = line
			}
		}
		switch fail := strings.HasPrefix(bline, "FAIL"); {
		case bline == "":
		case !fail:
			for _, p := range hits { // 값이 없는 줄은 자리를 차지하지 않는다
				if r := rows[p]; value != "" && r.Value == "-" {
					r.Value = value
					break
				}
			}
		case len(hits) == 0:
			loose = append(loose, ResultRow{"FAIL", "연결 안 됨", bline, "해당 문구를 가진 스크립트 없음", 0})
			for _, p := range vague {
				if r := rows[p]; r.Status == "OK" {
					r.Status, r.Where = "?", "?연결 안 된 FAIL 이 이 스크립트의 것일 수 있음: "+where(p)
				}
			}
		default:
			key := fmt.Sprint(hits)
			if byKey[key] == nil {
				byKey[key] = &group{at: hits}
				groups = append(groups, byKey[key])
			}
			if value == "" {
				value = "-"
			}
			byKey[key].values = append(byKey[key].values, value)
		}
	}
	for _, sure := range []bool{true, false} {
		for _, g := range groups {
			if sure != (len(g.values) >= len(g.at)) {
				continue
			}
			for i, p := range g.at {
				r := rows[p]
				if r.Status == "FAIL" {
					continue
				}
				if sure {
					r.Status, r.Value, r.Where = "FAIL", g.values[i], where(p)
				} else {
					r.Status, r.Value = "?", strings.Join(appendNew(nil, g.values...), ", ")
					r.Where = "?같은 문구 " + strconv.Itoa(len(g.at)) + "개 중 하나 이상 실패: " + where(p)
				}
			}
		}
	}
	var res []ResultRow
	for _, p := range order {
		res = append(res, *rows[p])
	}
	return append(res, loose...)
}

func ResultTSV(rows []ResultRow) string {
	var b strings.Builder
	b.WriteString("결과\t항목\t현재 값\t확인할 곳과 기준\n")
	for _, r := range rows {
		cells := []string{r.Status, r.Item, r.Value, r.Where}
		for i, c := range cells { // 칸 안의 탭과 줄바꿈은 열을 밀어낸다
			cells[i] = reSpaces.ReplaceAllString(c, " ")
		}
		b.WriteString(strings.Join(cells, "\t") + "\n")
	}
	return b.String()
}

// ResultText 는 결과 파일 내용을 탭 구분 표로 바꾼다.
func ResultText(out string, items []Item) (string, error) {
	if strings.TrimSpace(out) == "" {
		return "", errors.New("결과 파일이 비어 있습니다")
	}
	return ResultTSV(MatchResult(out, items)), nil
}
