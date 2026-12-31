package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Target 은 목록 한 줄이다. Date 는 YYYY-MM-DD 이고 읽지 못하면 비어 있다.
type Target struct {
	Date, No string
	Line     int // 목록의 몇 번째 줄인지(1부터). Ctrl − 로 행을 지울 때 그 줄을 뺀다
}

var (
	reDateYMD  = regexp.MustCompile(`^(\d{4})[-./](\d{1,2})[-./](\d{1,2})\.?$`)
	reDate8    = regexp.MustCompile(`^(\d{4})(\d{2})(\d{2})$`)
	reDateMD   = regexp.MustCompile(`^(\d{1,2})[-./](\d{1,2})\.?$`)
	reIncNo    = regexp.MustCompile(`(?i)^REQ-?\d{3,}$`) // 실제 번호 양식: REQ1112222
	reTimeOnly = regexp.MustCompile(`^\d{1,2}:\d{2}(:\d{2})?$`)
)

// validDate 는 실제 달력에 있는 날짜인지 보고 YYYY-MM-DD 로 돌려준다.
func validDate(y, m, d int) (string, bool) {
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || int(t.Month()) != m || t.Day() != d {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

// classifyToken 은 토큰이 날짜인지 시간인지 본다. date 는 읽은 날짜, valid 는 달력에 맞는지다.
func classifyToken(tok string, year int) (isDate, isTime bool, date string, valid bool) {
	atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
	if reTimeOnly.MatchString(tok) {
		return false, true, "", false
	}
	if m := reDateYMD.FindStringSubmatch(tok); m != nil {
		date, valid = validDate(atoi(m[1]), atoi(m[2]), atoi(m[3]))
		return true, false, date, valid
	}
	if m := reDate8.FindStringSubmatch(tok); m != nil {
		// 8자리 숫자는 1905~2100년의 실제 날짜일 때만 날짜로 본다.
		if y := atoi(m[1]); y >= 1905 && y <= 2100 {
			if date, valid = validDate(y, atoi(m[2]), atoi(m[3])); valid {
				return true, false, date, true
			}
		}
		return false, false, "", false
	}
	if m := reDateMD.FindStringSubmatch(tok); m != nil {
		date, valid = validDate(year, atoi(m[1]), atoi(m[2]))
		return true, false, date, valid
	}
	return false, false, "", false
}

// ParseTargets 는 "날짜 번호" 목록을 읽는다. 순서와 중복은 그대로 둔다.
// 번호는 REQ1112222 모양을 먼저 찾고, 없으면 날짜나 시간이 아닌 첫 토큰이다. 숫자를 하나 이상 가져야 한다.
func ParseTargets(text string, now time.Time) (items []Target, warnings []string) {
	text = strings.TrimPrefix(text, "\uFEFF")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for i, line := range strings.Split(text, "\n") {
		toks := strings.Fields(line)
		if len(toks) == 0 {
			continue
		}
		n := i + 1
		var no, date string
		badDate := false
		for _, tok := range toks {
			isDate, isTime, d, ok := classifyToken(tok, now.Year())
			switch {
			case isTime:
			case isDate:
				if ok && date == "" {
					date = d
				} else if !ok {
					badDate = true
				}
			case no == "" || reIncNo.MatchString(tok) && !reIncNo.MatchString(no):
				no = tok
			}
		}
		if no == "" || !strings.ContainsAny(no, "0123456789") {
			warnings = append(warnings, fmt.Sprintf("%d번째 줄: 인시던트번호를 찾을 수 없어 건너뜁니다", n))
			continue
		}
		if date == "" {
			if badDate {
				warnings = append(warnings, fmt.Sprintf("%d번째 줄: 날짜를 읽을 수 없어 비워 둡니다", n))
			} else {
				warnings = append(warnings, fmt.Sprintf("%d번째 줄: 날짜가 없어 비워 둡니다", n))
			}
		}
		items = append(items, Target{Date: date, No: no, Line: n})
	}
	return items, warnings
}
