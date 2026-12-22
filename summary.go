package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Incident 는 요약 텍스트 v1 한 건이다. 값이 없거나 "확인 필요"이면 빈 문자열이다.
type Incident struct {
	Date  string `json:"date"`
	No    string `json:"no"`
	Title string `json:"title"`
	User  string `json:"user"`
	Dept  string `json:"dept"`
	Work  string `json:"work"`
	Src   string `json:"src"`
}

const summaryHeader = "[업무량요약 v1]"
const needCheck = "확인 필요"

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ParseSummary 는 확장프로그램이 만든 요약 텍스트 v1을 읽는다.
func ParseSummary(text string) (items []Incident, warnings []string, err error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == summaryHeader {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return nil, nil, errors.New("업무량요약 v1 형식이 아닙니다")
	}
	var block []string
	n := 0
	flush := func() {
		if len(block) == 0 {
			return
		}
		n++
		it, ok := parseBlock(block)
		if ok {
			items = append(items, it)
		} else {
			warnings = append(warnings, fmt.Sprintf("%d번째 항목에 인시던트 번호가 없어 건너뜁니다", n))
		}
		block = nil
	}
	for _, l := range lines[start:] {
		if strings.TrimSpace(l) == "---" {
			flush()
			continue
		}
		if strings.TrimSpace(l) != "" {
			block = append(block, l)
		}
	}
	flush()
	return items, warnings, nil
}

// parseBlock 은 한 블록을 읽는다. 번호가 없으면 false.
func parseBlock(lines []string) (Incident, bool) {
	var it Incident
	for _, l := range lines {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if v == needCheck {
			v = ""
		}
		switch k {
		case "날짜":
			it.Date = v
		case "인시던트":
			it.No = v
		case "제목":
			it.Title = v
		case "요청자":
			it.User = v
		case "부서":
			it.Dept = v
		case "작업내용":
			it.Work = v
		case "출처":
			it.Src = v
		}
	}
	if it.Date != "" {
		if _, err := time.Parse("2006-01-02", it.Date); err != nil || !dateRe.MatchString(it.Date) {
			it.Date = ""
		}
	}
	return it, it.No != ""
}
