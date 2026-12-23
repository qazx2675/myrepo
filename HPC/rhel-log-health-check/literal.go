package main

import (
	"regexp/syntax"
	"strings"
)

// 규칙이 100개를 넘어 줄마다 정규식을 다 돌리면 로그가 많은 서버에서 느리다. 정규식이 맞으려면 꼭 들어 있어야 하는
// 글자(소문자)를 미리 뽑아 두고, 그 글자가 없는 줄은 정규식을 건너뛴다. 판정 결과는 바뀌지 않는다.

const (
	minLiteral  = 3  // 이보다 짧은 글자는 거르는 효과가 없다
	maxLiterals = 80 // 이보다 많으면 정규식을 바로 돌리는 편이 낫다
)

// requiredLiterals는 "이 중 하나는 반드시 들어 있어야 맞는" 글자 목록을 낸다. 모르면 nil(항상 정규식 실행).
func requiredLiterals(pattern string) []string {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil
	}
	lits := literalsOf(re)
	if len(lits) > maxLiterals || shortest(lits) < minLiteral {
		return nil
	}
	return lits
}

func literalsOf(re *syntax.Regexp) []string {
	switch re.Op {
	case syntax.OpLiteral:
		return []string{strings.ToLower(string(re.Rune))}
	case syntax.OpCapture, syntax.OpPlus:
		return literalsOf(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min > 0 {
			return literalsOf(re.Sub[0])
		}
	case syntax.OpConcat:
		var best []string
		for _, s := range re.Sub {
			if l := literalsOf(s); shortest(l) > shortest(best) {
				best = l
			}
		}
		return best
	case syntax.OpAlternate:
		var all []string
		for _, s := range re.Sub {
			l := literalsOf(s)
			if len(l) == 0 {
				return nil
			}
			all = append(all, l...)
		}
		return all
	}
	return nil
}

// shortest는 목록에서 가장 짧은 글자 길이다. 비어 있으면 0.
func shortest(lits []string) int {
	n := 0
	for i, l := range lits {
		if i == 0 || len(l) < n {
			n = len(l)
		}
	}
	return n
}

// mayMatch는 소문자로 바꾼 줄에 필요한 글자가 있는지 본다.
func mayMatch(lits []string, low string) bool {
	if lits == nil {
		return true
	}
	for _, l := range lits {
		if strings.Contains(low, l) {
			return true
		}
	}
	return false
}
