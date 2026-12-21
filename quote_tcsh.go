// quote_tcsh.go - quoting that bash and tcsh read in the same way, and the place of "{}" in shell quotes.
package main

import (
	"errors"
	"regexp"
	"strings"
)

// quoteBoth quotes one line for bash and tcsh. tcsh expands "!" inside single quotes, so "!" goes outside as \!.
func quoteBoth(s string) string {
	return strings.ReplaceAll(shQuote(s), "!", `'\!'`)
}

var safeWord = regexp.MustCompile(`^[A-Za-z0-9_./:@%+,=-]+$`)

// quoteWord quotes s only if it has a character with a meaning in the shell.
func quoteWord(s string) string {
	if safeWord.MatchString(s) {
		return s
	}
	return shQuote(s)
}

// quotePath quotes a file path. A leading "~/" keeps its meaning. A path cannot look like an option.
func quotePath(p string) string {
	if strings.HasPrefix(p, "~/") && len(p) > 2 {
		return "~/" + quoteWord(p[2:])
	}
	if strings.HasPrefix(p, "-") || strings.HasPrefix(p, "^") { // gossh drops a leading "^"
		p = "./" + p
	}
	return quoteWord(p)
}

// quoteState tells how the shell reads one byte.
type quoteState byte

const (
	qPlain   quoteState = iota // no quotes
	qDouble                    // inside double quotes, or arithmetic
	qSingle                    // inside single quotes
	qAnsi                      // inside $'...'
	qEscaped                   // after a backslash
)

var errOpenQuote = errors.New("따옴표나 괄호가 닫히지 않았습니다. 짝이 맞는지 확인하십시오")
var errComment = errors.New("명령에 # 주석을 넣을 수 없습니다. # 부터 뒤를 지우거나, 글자 # 이면 '#' 로 쓰십시오")

// quoteStates gives the state of each byte of a bash command.
func quoteStates(s string) ([]quoteState, error) {
	type frame struct {
		end string // text that closes the frame
		dq  bool   // the content is read as inside double quotes
	}
	st := make([]quoteState, len(s))
	stack := []frame{{}}
	push := func(end string, dq bool) { stack = append(stack, frame{end, dq}) }
	for i := 0; i < len(s); {
		top := stack[len(stack)-1]
		rest := s[i:]
		cur := qPlain
		if top.dq {
			cur = qDouble
		}
		n := 1
		next := cur
		switch {
		case strings.HasPrefix(rest, "{}"):
			n = 2
		case rest[0] == '\\' && len(rest) > 1:
			n, next = 2, qEscaped
		case top.end != "" && strings.HasPrefix(rest, top.end):
			n = len(top.end)
			stack = stack[:len(stack)-1]
		case strings.HasPrefix(rest, "$(("):
			n = 3
			push("))", true)
		case strings.HasPrefix(rest, "$("):
			n = 2
			push(")", false)
		case strings.HasPrefix(rest, "${"):
			n = 2
			push("}", top.dq)
		case rest[0] == '`':
			push("`", false)
		case rest[0] == '"':
			push(`"`, true)
		case rest[0] == '(' && (!top.dq || top.end == ")" || top.end == "))"):
			push(")", top.dq)
		case !top.dq && (rest[0] == '\'' || strings.HasPrefix(rest, "$'")):
			next = qSingle
			j := i + 1
			if rest[0] == '$' {
				next = qAnsi
				j++
			}
			for j < len(s) && s[j] != '\'' {
				if next == qAnsi && s[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(s) {
				return nil, errOpenQuote
			}
			n = j + 1 - i
		case !top.dq && rest[0] == '#' && top.end != "}" && (i == 0 || strings.IndexByte(" \t\n;|&(", s[i-1]) >= 0):
			return nil, errComment
		}
		for k := i; k < i+n; k++ {
			st[k] = next
		}
		i += n
	}
	if len(stack) > 1 {
		return nil, errOpenQuote
	}
	return st, nil
}

// splitWords splits operator input at spaces. Quotes keep a value with spaces together.
func splitWords(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	in, quote := false, rune(0)
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, errOpenQuote
	}
	if in {
		out = append(out, cur.String())
	}
	return out, nil
}
