// Package hosts 는 gossh/goscp 와 같은 규격으로 호스트 목록을 읽는다.
// 빈 줄과 # 주석을 건너뛰고, 쉼표·공백으로 나누며, node[01-05] / qwer[2660,2671] 범위를 확장한다.
package hosts

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var rangeRe = regexp.MustCompile(`(.*?)\[([^\]]+)\](.*)`)

// Expand 는 범위식 하나를 펼친다. (esxi[0001-0020], h[1,3-5]x[01-02])
func Expand(tok string) []string {
	m := rangeRe.FindStringSubmatch(tok)
	if m == nil {
		return []string{tok}
	}
	prefix, content, suffix := m[1], m[2], m[3]
	var out []string
	for _, item := range strings.Split(content, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if i := strings.Index(item, "-"); i > 0 {
			a, b := item[:i], item[i+1:]
			s, e1 := strconv.Atoi(a)
			e, e2 := strconv.Atoi(b)
			if e1 != nil || e2 != nil {
				out = append(out, Expand(prefix+item+suffix)...)
				continue
			}
			if s > e {
				s, e = e, s
			}
			if e-s > 100000 { // 실수로 큰 범위를 넣어 메모리를 다 쓰는 것을 막는다
				e = s + 100000
			}
			pad := 0
			if len(a) > 1 && a[0] == '0' {
				pad = len(a)
			}
			for n := s; n <= e; n++ {
				out = append(out, Expand(prefix+num(n, pad)+suffix)...)
			}
			continue
		}
		out = append(out, Expand(prefix+item+suffix)...)
	}
	return out
}

func num(n, pad int) string {
	if pad > 0 {
		return fmt.Sprintf("%0*d", pad, n)
	}
	return strconv.Itoa(n)
}

// Tokens 는 한 줄을 쉼표·공백으로 나눈다. 빈 줄·# 주석이면 nil.
func Tokens(line string) []string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return nil
	}
	for i := 1; i < len(line); i++ {
		if line[i] == '#' && (line[i-1] == ' ' || line[i-1] == '\t') {
			line = line[:i]
			break
		}
	}
	// 대괄호 안의 쉼표(qwer[2660,2671])는 나누지 않는다
	depth := 0
	return strings.FieldsFunc(line, func(r rune) bool {
		switch r {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		}
		return unicode.IsSpace(r) || (r == ',' && depth == 0)
	})
}

// Parse 는 읽은 순서를 지키며 범위 확장·중복 제거한 목록을 돌려준다.
func Parse(r io.Reader) ([]string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var all []string
	for sc.Scan() {
		for _, t := range Tokens(sc.Text()) {
			all = append(all, Expand(t)...)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return Dedupe(all), nil
}

// ParseFile 은 파일을 읽어 Parse 한다. "-" 는 표준입력.
func ParseFile(path string) ([]string, error) {
	if path == "-" {
		return Parse(os.Stdin)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

// Dedupe 는 처음 나온 순서를 유지하며 중복을 지운다.
func Dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, h := range in {
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}
