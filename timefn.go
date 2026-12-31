package main

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	maxFormulaLen = 1000
	maxMinutes    = 1440
	maxSheetRow   = 1048576
	maxSheetCol   = 16384 // XFD
)

// denyFuncs 는 파일 밖으로 나가거나 코드를 실행할 수 있어 쓰지 못하게 막는 함수다.
var denyFuncs = map[string]bool{
	"WEBSERVICE": true, "HYPERLINK": true, "RTD": true, "CALL": true, "REGISTER": true,
	"IMAGE": true, "FILTERXML": true, "EXEC": true, "EVALUATE": true,
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' || r == '$'
}

// readWord 는 i 부터 이어지는 이름·참조 글자를 읽고 끝 위치를 준다.
func readWord(rs []rune, i int) int {
	for i < len(rs) && isWordRune(rs[i]) {
		i++
	}
	return i
}

// skipQuoted 는 rs[i] 가 q 일 때 닫는 q 의 다음 위치를 준다. 같은 따옴표 두 개는 안의 글자다.
// 닫히지 않으면 ok 가 false 다.
func skipQuoted(rs []rune, i int, q rune) (end int, ok bool) {
	for i++; i < len(rs); i++ {
		if rs[i] != q {
			continue
		}
		if i+1 < len(rs) && rs[i+1] == q {
			i++
			continue
		}
		return i + 1, true
	}
	return len(rs), false
}

// splitCell 은 "$D3", "d$3" 같은 단어를 열 부분, 행 앞의 $, 행 숫자로 나눈다.
// 열은 A~XFD, 행은 1~1048576 일 때만 셀 주소로 본다.
func splitCell(w string) (col string, rowAbs bool, row string, ok bool) {
	i := 0
	if i < len(w) && w[i] == '$' {
		i++
	}
	c0 := i
	for i < len(w) && (w[i] >= 'A' && w[i] <= 'Z' || w[i] >= 'a' && w[i] <= 'z') {
		i++
	}
	if i == c0 || i-c0 > 3 {
		return
	}
	n := 0
	for _, c := range strings.ToUpper(w[c0:i]) {
		n = n*26 + int(c-'A'+1)
	}
	if n > maxSheetCol {
		return
	}
	col = w[:i]
	if i < len(w) && w[i] == '$' {
		rowAbs = true
		i++
	}
	r0 := i
	for i < len(w) && w[i] >= '0' && w[i] <= '9' {
		i++
	}
	if i != len(w) || i == r0 || i-r0 > 7 {
		return
	}
	v, err := strconv.Atoi(w[r0:])
	if err != nil || v < 1 || v > maxSheetRow {
		return
	}
	return col, rowAbs, w[r0:], true
}

// ShiftFormula 는 시트 이름이 없는 셀 참조의 행을 row 로 바꾼다.
// 행 앞에 $ 가 있는 참조, 시트 이름이 있는 참조(범위의 뒤쪽 포함), 문자열, 함수 이름,
// 정의된 이름, 열 전체(B:B), 구조적 참조는 그대로 둔다.
func ShiftFormula(formula string, row int) string {
	rs := []rune(formula)
	var b strings.Builder
	rowText := strconv.Itoa(row)
	// keepRef 는 시트 이름 뒤의 참조(범위면 뒤쪽 절반까지)를 그대로 옮긴다.
	keepRef := func(i int) int {
		j := readWord(rs, i)
		if j < len(rs) && rs[j] == ':' {
			j = readWord(rs, j+1)
		}
		b.WriteString(string(rs[i:j]))
		return j
	}
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case r == '"': // 문자열
			end, _ := skipQuoted(rs, i, '"')
			b.WriteString(string(rs[i:end]))
			i = end
		case r == '\'': // 따옴표 시트 이름
			end, _ := skipQuoted(rs, i, '\'')
			b.WriteString(string(rs[i:end]))
			i = end
			if i < len(rs) && rs[i] == '!' {
				b.WriteRune('!')
				i = keepRef(i + 1)
			}
		case r == '[': // 구조적 참조, 통합 문서 이름
			j := i
			for j < len(rs) && rs[j] != ']' {
				j++
			}
			if j < len(rs) {
				j++
			}
			b.WriteString(string(rs[i:j]))
			i = j
		case isWordRune(r):
			j := readWord(rs, i)
			w := string(rs[i:j])
			next := rune(0)
			if j < len(rs) {
				next = rs[j]
			}
			switch {
			case next == '!': // 시트 이름
				b.WriteString(w)
				b.WriteRune('!')
				i = keepRef(j + 1)
			case next == '(' || next == '[': // 함수 이름, 표 이름
				b.WriteString(w)
				i = j
			default:
				if col, abs, _, ok := splitCell(w); ok && !abs {
					b.WriteString(col + rowText)
				} else {
					b.WriteString(w)
				}
				i = j
			}
		default:
			b.WriteRune(r)
			i++
		}
	}
	return b.String()
}

// CheckFormula 는 사용자가 넣은 시간 함수를 검사한다. 빈 값은 맞다.
// 오류 메시지는 화면에 그대로 보인다.
func CheckFormula(formula string) error {
	f := strings.TrimSpace(formula)
	if f == "" {
		return nil
	}
	rs := []rune(f)
	if rs[0] != '=' {
		return errors.New("함수는 = 로 시작해야 합니다")
	}
	if len(rs) > maxFormulaLen {
		return errors.New("함수가 너무 깁니다. 1000자 이하로 줄이세요")
	}
	depth := 0
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case r == '"':
			end, ok := skipQuoted(rs, i, '"')
			if !ok {
				return errors.New("큰따옴표(\")가 짝이 맞지 않습니다")
			}
			i = end
		case r == '\'':
			end, ok := skipQuoted(rs, i, '\'')
			if !ok {
				return errors.New("작은따옴표(')가 짝이 맞지 않습니다")
			}
			if strings.ContainsAny(string(rs[i:end]), "[]") { // '[파일.xlsx]시트'!A1 은 다른 파일이다
				return errors.New("대괄호([ ])는 쓸 수 없습니다. 다른 파일이나 표 이름은 참조할 수 없습니다")
			}
			i = end
		case r == '[' || r == ']':
			return errors.New("대괄호([ ])는 쓸 수 없습니다. 다른 파일이나 표 이름은 참조할 수 없습니다")
		case r == '|':
			return errors.New("| 는 쓸 수 없습니다")
		case r == '(':
			depth++
			i++
		case r == ')':
			depth--
			if depth < 0 {
				return errors.New("괄호가 짝이 맞지 않습니다")
			}
			i++
		case isWordRune(r):
			j := readWord(rs, i)
			k := j
			for k < len(rs) && rs[k] == ' ' {
				k++
			}
			if k < len(rs) && rs[k] == '(' {
				name := strings.ToUpper(string(rs[i:j]))
				name = strings.TrimPrefix(name, "_XLFN.")
				name = strings.TrimPrefix(name, "_XLWS.")
				if denyFuncs[name] {
					return errors.New(name + " 함수는 보안상 쓸 수 없습니다")
				}
			}
			i = j
		default:
			i++
		}
	}
	if depth != 0 {
		return errors.New("괄호가 짝이 맞지 않습니다")
	}
	return nil
}

// ParseMinutes 는 "30", " 30 ", "30분", "30.0", 전각 숫자를 분으로 읽는다. 0~1440 만 맞다.
func ParseMinutes(s string) (int, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimSpace(strings.TrimSuffix(s, "분"))
	rs := []rune(s)
	for i, r := range rs {
		if r >= '０' && r <= '９' {
			rs[i] = r - '０' + '0'
		}
	}
	s = string(rs)
	// 소수점 뒤가 모두 0 이면 정수로 본다
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		if strings.Trim(s[dot+1:], "0") != "" || dot+1 == len(s) {
			return 0, false
		}
		s = s[:dot]
	}
	if s == "" || len(s) > 6 {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n > maxMinutes {
		return 0, false
	}
	return n, true
}

// FormulaSheets 는 함수가 시트 이름을 붙여 참조하는 시트 이름을 처음 나온 순서로 준다. 문자열 안의 글은 보지 않는다.
func FormulaSheets(formula string) []string {
	rs := []rune(formula)
	var out []string
	add := func(name string) {
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for i := 0; i < len(rs); {
		switch r := rs[i]; {
		case r == '"':
			i, _ = skipQuoted(rs, i, '"')
		case r == '\'':
			end, ok := skipQuoted(rs, i, '\'')
			if ok && end < len(rs) && rs[end] == '!' {
				add(strings.ReplaceAll(string(rs[i+1:end-1]), "''", "'"))
			}
			i = end
		case isWordRune(r):
			j := readWord(rs, i)
			if j < len(rs) && rs[j] == '!' {
				add(string(rs[i:j]))
			}
			i = j
		default:
			i++
		}
	}
	return out
}

// RefTimeCell 은 기준표 4번째 칸이 처리시간으로 무엇을 뜻하는지 정한다. formula 는 칸의 수식 글(상수면 값 그대로),
// value 는 계산된 값이다. 결과는 분(숫자 글), 함수(= 로 시작), 또는 빈 글이다.
//   - 수식이 아니면 값이 분일 때만 쓴다.
//   - 시트 이름을 붙여 참조하는 함수는 업무량 행에 쓰는 함수로 보고 그대로 둔다. (기준표 시트가 결과에 들어간다)
//   - 시트 이름 없이 기준표 칸만 계산하는 수식(=B2*2, =30+15)은 업무량 행에서는 다른 칸을 가리키게 되므로 계산된 값을 쓴다.
//   - 값이 분이 아닌 숫자면 쓰지 않고, 값이 오류나 글이면(기준표 시트에서는 계산할 수 없는 함수) 함수로 본다.
func RefTimeCell(formula, value string) string {
	minutes := func(s string) string {
		if n, ok := ParseMinutes(s); ok {
			return strconv.Itoa(n)
		}
		return ""
	}
	f := strings.TrimSpace(formula)
	if !strings.HasPrefix(f, "=") || CheckFormula(f) != nil {
		return minutes(value)
	}
	if len(FormulaSheets(f)) > 0 {
		return f
	}
	if v := minutes(value); v != "" {
		return v
	}
	if _, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
		return "" // 분이 아닌 숫자
	}
	return f
}

// NormalizeTime 은 화면이 보낸 처리시간을 검사해 빈 글, 분(숫자 글), 함수 중 하나로 만든다.
func NormalizeTime(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if strings.HasPrefix(s, "=") {
		if err := CheckFormula(s); err != nil {
			return "", err
		}
		return s, nil
	}
	n, ok := ParseMinutes(s)
	if !ok {
		return "", errors.New("처리시간은 0~1440 사이의 분(정수)이나 =로 시작하는 함수만 쓸 수 있습니다")
	}
	return strconv.Itoa(n), nil
}

// chooseTime 은 사용자가 직접 넣은 시간이 없을 때의 순서로 처리시간을 정한다. 기준표, 설정의 공통 함수, 가장 많이 쓴 과거 시간이다.
// 두 번째 값은 출처로 ref, common, past 중 하나이고, 시간이 없으면 빈 글이다. past 는 행이 있을 때만 부른다.
func chooseTime(ref *RefRow, common string, past func() (int, bool)) (text, from string) {
	if ref != nil && ref.Time != "" {
		if ref.Timed {
			return ref.Time, "times"
		}
		return ref.Time, "ref"
	}
	if common != "" {
		return common, "common"
	}
	if ref != nil && past != nil {
		if n, ok := past(); ok && n > 0 {
			return strconv.Itoa(n), "past"
		}
	}
	return "", ""
}
