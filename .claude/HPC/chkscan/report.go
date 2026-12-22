package main

import (
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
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

// MatchResult 는 서버 한 대의 출력 줄을 체크에 연결한다.
func MatchResult(out string, items []Item) []ResultRow {
	type slot struct {
		fail  bool
		set   bool
		value string
	}
	slots := make([][]slot, len(items))
	for i, it := range items {
		n := len(it.Checks)
		if n == 0 {
			n = 1
		}
		slots[i] = make([]slot, n)
	}
	var loose []ResultRow
	for _, raw := range strings.Split(DecodeText([]byte(out)), "\n") {
		raw = strings.TrimSpace(reAnsi.ReplaceAllString(raw, ""))
		cands := []string{raw}
		if s := reHost.ReplaceAllString(raw, ""); s != raw {
			cands = append(cands, s)
		}
		bi, bm, bs, bv, bline := -1, -1, 0, "", ""
		for _, line := range cands {
			if !reStatus.MatchString(line) {
				continue
			}
			for i, it := range items {
				for k, m := range it.Msgs {
					if sc, v, ok := matchMsg(m.Text, line); ok && sc > bs {
						bi, bm, bs, bv, bline = i, k, sc, v, line
					}
				}
			}
			if bline == "" {
				bline = line
			}
		}
		if bline == "" {
			continue
		}
		fail := strings.HasPrefix(bline, "FAIL")
		if bi < 0 {
			if fail {
				loose = append(loose, ResultRow{"FAIL", "연결 안 됨", bline, "해당 문구를 가진 스크립트 없음", 0})
			}
			continue
		}
		it, k := items[bi], 0
		if fail {
			want := itemOf(items[bi].Msgs[bm].Text)
			for j, c := range it.Checks {
				if c.Item == want {
					k = j
					break
				}
			}
		}
		if bv == "" {
			bv = "-"
		}
		s := &slots[bi][k]
		if fail && !s.fail {
			*s = slot{true, true, bv}
		} else if !s.set {
			*s = slot{false, true, bv}
		}
	}
	var rows []ResultRow
	for i, it := range items {
		for k, s := range slots[i] {
			r := ResultRow{"OK", shortName(it.Name), "-", "-", it.No}
			if len(it.Checks) > 0 {
				r.Item = checkItem(it, it.Checks[k])
			}
			if s.set {
				r.Value = s.value
			}
			if s.fail {
				r.Status = "FAIL"
				r.Where = "?FAIL 출력 없음"
				if len(it.Checks) > 0 {
					r.Where = it.Checks[k].Target + " | " + it.Checks[k].Std
				}
			}
			rows = append(rows, r)
		}
	}
	return append(rows, loose...)
}

func ResultTSV(rows []ResultRow) string {
	var b strings.Builder
	b.WriteString("결과\t항목\t현재 값\t확인할 곳과 기준\n")
	for _, r := range rows {
		b.WriteString(r.Status + "\t" + r.Item + "\t" + r.Value + "\t" + r.Where + "\n")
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
