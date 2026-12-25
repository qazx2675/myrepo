package kspart

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// RefuseError 는 파일 내용을 확실히 알 수 없어 그 파일(호스트)을 바꾸지 않는다는 뜻이다.
// 이 형이 아닌 오류는 사용자의 입력을 고치면 되는 오류다.
type RefuseError struct {
	Line   int // 1부터. 0 이면 파일 전체
	Reason string
}

func (e *RefuseError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%d번째 줄: %s", e.Line, e.Reason)
	}
	return e.Reason
}

func refuse(line int, format string, a ...interface{}) error {
	return &RefuseError{Line: line, Reason: fmt.Sprintf(format, a...)}
}

// Rewrite 는 바꾼 파일 내용이다. Warnings 는 미리보기에서 보여 준다.
type Rewrite struct {
	Data     []byte
	Warnings []string
}

// physLine 은 줄 하나와 그 줄의 원래 줄 끝("\n", "\r\n", 마지막 줄은 "" 가능)이다.
type physLine struct{ text, eol string }

func splitLines(s string) []physLine {
	var out []physLine
	for s != "" {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			return append(out, physLine{text: s})
		}
		l := physLine{s[:i], "\n"}
		if strings.HasSuffix(l.text, "\r") {
			l = physLine{s[:i-1], "\r\n"}
		}
		out = append(out, l)
		s = s[i+1:]
	}
	return out
}

func joinLines(lines []physLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.text)
		b.WriteString(l.eol)
	}
	return b.String()
}

func isBlankOrComment(s string) bool {
	s = strings.TrimSpace(s)
	return s == "" || s[0] == '#'
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return (r < ' ' && r != '\t') || r == 0x7f }) >= 0
}

// token 은 줄 안의 한 단어다. start, end 는 따옴표를 포함한 바이트 위치, val 은 따옴표를 벗긴 값이다.
type token struct {
	start, end int
	val        string
}

// tokenize 는 셸처럼 단어를 나눈다. 단어 앞의 # 부터는 주석이고 comment 가 true 가 된다.
// 뜻이 갈릴 수 있는 글자(역슬래시, 단어 중간의 #, 제어 문자, 닫히지 않은 따옴표)는 오류다.
func tokenize(s string) (toks []token, comment bool, err error) {
	if hasControl(s) {
		return nil, false, errors.New("제어 문자가 있습니다")
	}
	if strings.Contains(s, `\`) {
		return nil, false, errors.New("역슬래시(\\)가 있는 줄은 다루지 않습니다")
	}
	for i := 0; i < len(s); {
		if s[i] == ' ' || s[i] == '\t' {
			i++
			continue
		}
		if s[i] == '#' {
			return toks, true, nil
		}
		t := token{start: i}
		var val strings.Builder
		var quote byte
		for ; i < len(s); i++ {
			c := s[i]
			if quote != 0 {
				if c == quote {
					quote = 0
				} else {
					val.WriteByte(c)
				}
				continue
			}
			if c == ' ' || c == '\t' {
				break
			}
			if c == '#' {
				return nil, false, errors.New("단어 중간에 # 이 있습니다")
			}
			if c == '"' || c == '\'' {
				quote = c
				continue
			}
			val.WriteByte(c)
		}
		if quote != 0 {
			return nil, false, errors.New("따옴표가 닫히지 않았습니다")
		}
		t.end, t.val = i, val.String()
		toks = append(toks, t)
	}
	return toks, false, nil
}

// edit 는 줄 안의 [start,end) 를 text 로 바꾸는 일이다.
type edit struct {
	start, end int
	text       string
}

func applyEdits(s string, edits []edit) string {
	edits = append([]edit(nil), edits...)
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	for _, e := range edits {
		s = s[:e.start] + e.text + s[e.end:]
	}
	return s
}

// DiffLine 은 바뀐 줄 하나다. Op 는 '-'(No 는 옛 줄 번호) 또는 '+'(No 는 새 줄 번호)다.
type DiffLine struct {
	Op   byte
	No   int
	Text string // 줄 끝 제외
}

// DiffLines 는 미리보기용으로 바뀐 줄만 돌려준다. 같으면 nil 이다.
func DiffLines(before, after []byte) []DiffLine {
	a, b := splitLines(string(before)), splitLines(string(after))
	base := 0
	for base < len(a) && base < len(b) && a[base] == b[base] {
		base++
	}
	ea, eb := len(a), len(b)
	for ea > base && eb > base && a[ea-1] == b[eb-1] {
		ea--
		eb--
	}
	x, y := a[base:ea], b[base:eb]
	// lcs[i][j] = x[i:], y[j:] 의 가장 긴 공통 줄 수
	lcs := make([][]int32, len(x)+1)
	for i := range lcs {
		lcs[i] = make([]int32, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			switch {
			case x[i] == y[j]:
				lcs[i][j] = lcs[i+1][j+1] + 1
			case lcs[i+1][j] >= lcs[i][j+1]:
				lcs[i][j] = lcs[i+1][j]
			default:
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	var out []DiffLine
	for i, j := 0, 0; i < len(x) || j < len(y); {
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			i++
			j++
		case j == len(y) || (i < len(x) && lcs[i+1][j] >= lcs[i][j+1]):
			out = append(out, DiffLine{'-', base + i + 1, x[i].text})
			i++
		default:
			out = append(out, DiffLine{'+', base + j + 1, y[j].text})
			j++
		}
	}
	return out
}
