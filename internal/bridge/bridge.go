// Package bridge 는 bash 습관으로 입력한 명령을 csh/tcsh 에서 돌아가게 바꾼다.
//
//	1단계(세션 상태 유지): export K=V → setenv K "V", unset K → unsetenv K, K=V → set K="V"
//	2단계(bash 위임): $(..), 2>&1, for/if/while, ${V:-d} 같은 bash 전용 문법은 /bin/bash -c '...' 로 실행
//	수동: ":b 명령" 은 무조건 bash, ":c 명령" 은 변환 없이 csh
package bridge

import (
	"regexp"
	"strings"
)

// Kind 는 변환 결과 종류이다.
type Kind int

const (
	Unchanged Kind = iota // 그대로 csh 로
	Converted             // csh 문법으로 바꿈
	Bash                  // bash -c 로 위임
)

// Result 는 변환 결과이다.
type Result struct {
	Line string // 하위 csh 에 보낼 줄
	Kind Kind
	Note string // 사용자에게 보여줄 짧은 설명
}

// BashPath 는 위임에 쓰는 bash 경로이다.
var BashPath = "/bin/bash"

var nameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Convert 는 한 줄을 변환한다.
func Convert(line string) Result {
	t := strings.TrimSpace(line)
	switch {
	case t == ":b" || strings.HasPrefix(t, ":b "):
		body := strings.TrimSpace(strings.TrimPrefix(t, ":b"))
		if body == "" {
			return Result{Line: "", Kind: Unchanged}
		}
		return Result{Line: Wrap(body), Kind: Bash, Note: "bash 강제 실행"}
	case t == ":c" || strings.HasPrefix(t, ":c "):
		return Result{Line: strings.TrimSpace(strings.TrimPrefix(t, ":c")), Kind: Unchanged, Note: "csh 그대로 실행"}
	}
	if r, ok := convertExport(t); ok {
		return r
	}
	if r, ok := convertUnset(t); ok {
		return r
	}
	if r, ok := convertAssign(t); ok {
		return r
	}
	if why := BashOnly(t); why != "" {
		return Result{Line: Wrap(t), Kind: Bash, Note: why}
	}
	return Result{Line: line, Kind: Unchanged}
}

// Wrap 은 bash 명령을 csh 한 줄로 감싼다. 작은따옴표와 ! (csh 히스토리) 를 처리한다.
func Wrap(cmd string) string {
	esc := strings.ReplaceAll(cmd, `'`, `'\''`)
	esc = strings.ReplaceAll(esc, `!`, `\!`)
	return BashPath + " -c '" + esc + "'"
}

// words 는 bash 식으로 단어를 나눈다. 따옴표 종류를 기록한다.
type word struct {
	text   string
	quote  byte // 값 부분을 감싼 따옴표 (' 또는 " 또는 0)
	simple bool // 따옴표·이스케이프 외 특수문자 없음
}

func splitWords(s string) ([]word, bool) {
	var ws []word
	var cur strings.Builder
	in := false
	var q byte
	var lastQuote byte
	simple := true
	flush := func() {
		if in {
			ws = append(ws, word{cur.String(), lastQuote, simple})
			cur.Reset()
			in = false
			lastQuote = 0
			simple = true
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if q != 0 {
			if c == q {
				q = 0
				continue
			}
			if q == '"' && c == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0 {
				i++
				cur.WriteByte(s[i])
				continue
			}
			if q == '"' && c == '`' {
				simple = false
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case '\'', '"':
			q = c
			lastQuote = c
			in = true
		case '\\':
			if i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
				in = true
			}
		case ' ', '\t':
			flush()
		case ';', '&', '|', '<', '>', '(', ')', '`', '\n':
			return nil, false
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if q != 0 {
		return nil, false
	}
	flush()
	return ws, true
}

var cmdSubRe = regexp.MustCompile(`\$\(([^()]*)\)`)

// cshValue 는 값을 csh setenv/set 에 넣을 형태로 만든다.
func cshValue(v string, quote byte) string {
	if quote == '\'' || strings.ContainsAny(v, `"`) {
		esc := strings.ReplaceAll(v, `'`, `'\''`)
		esc = strings.ReplaceAll(esc, `!`, `\!`)
		return "'" + esc + "'"
	}
	// $(cmd) → `cmd` (csh 명령 치환)
	v = cmdSubRe.ReplaceAllString(v, "`$1`")
	v = strings.ReplaceAll(v, `!`, `\!`)
	return `"` + v + `"`
}

func convertExport(t string) (Result, bool) {
	if !(t == "export" || strings.HasPrefix(t, "export ")) {
		return Result{}, false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(t, "export"))
	// $(..) 안의 공백·괄호 때문에 단어 분리가 안 되면 2단계로 넘어간다
	ws, ok := splitWords(protectCmdSub(rest))
	if !ok {
		return Result{}, false
	}
	if len(ws) == 0 || (len(ws) == 1 && ws[0].text == "-p") {
		return Result{Line: "printenv", Kind: Converted, Note: "export → printenv"}, true
	}
	var parts []string
	for _, w := range ws {
		txt := restoreCmdSub(w.text)
		if strings.HasPrefix(txt, "-") {
			return Result{}, false
		}
		if i := strings.Index(txt, "="); i > 0 {
			k, v := txt[:i], txt[i+1:]
			if !nameRe.MatchString(k) {
				return Result{}, false
			}
			parts = append(parts, "setenv "+k+" "+cshValue(v, w.quote))
		} else {
			if !nameRe.MatchString(txt) {
				return Result{}, false
			}
			parts = append(parts, "if ( $?"+txt+" ) setenv "+txt+` "$`+txt+`"`)
		}
	}
	return Result{Line: strings.Join(parts, "; "), Kind: Converted, Note: "export → setenv"}, true
}

// protectCmdSub 는 $( ... ) 안의 공백을 임시 문자로 바꿔 단어 분리를 막는다.
func protectCmdSub(s string) string {
	return cmdSubRe.ReplaceAllStringFunc(s, func(m string) string {
		m = strings.ReplaceAll(m, " ", "\x01")
		m = strings.ReplaceAll(m, "(", "\x02")
		return strings.ReplaceAll(m, ")", "\x03")
	})
}

func restoreCmdSub(s string) string {
	s = strings.ReplaceAll(s, "\x01", " ")
	s = strings.ReplaceAll(s, "\x02", "(")
	return strings.ReplaceAll(s, "\x03", ")")
}

func convertUnset(t string) (Result, bool) {
	if !strings.HasPrefix(t, "unset ") {
		return Result{}, false
	}
	ws, ok := splitWords(strings.TrimSpace(t[6:]))
	if !ok || len(ws) == 0 {
		return Result{}, false
	}
	var parts []string
	for _, w := range ws {
		if w.text == "-v" {
			continue
		}
		if w.text == "-f" || !nameRe.MatchString(w.text) {
			return Result{}, false
		}
		parts = append(parts, "unsetenv "+w.text, "unset "+w.text)
	}
	if len(parts) == 0 {
		return Result{}, false
	}
	return Result{Line: strings.Join(parts, "; "), Kind: Converted, Note: "unset → unsetenv"}, true
}

func convertAssign(t string) (Result, bool) {
	ws, ok := splitWords(protectCmdSub(t))
	if !ok || len(ws) == 0 {
		return Result{}, false
	}
	var parts []string
	for _, w := range ws {
		txt := restoreCmdSub(w.text)
		i := strings.Index(txt, "=")
		if i <= 0 || !nameRe.MatchString(txt[:i]) {
			return Result{}, false // 첫 단어가 할당이 아니거나, VAR=x cmd 형태
		}
		parts = append(parts, "set "+txt[:i]+"="+cshValue(txt[i+1:], w.quote))
	}
	return Result{Line: strings.Join(parts, "; "), Kind: Converted, Note: "VAR=값 → set"}, true
}

type pat struct {
	re  *regexp.Regexp
	why string
}

var bashPats = []pat{
	{regexp.MustCompile(`\$\(`), "$(명령) 치환"},
	{regexp.MustCompile(`\d>&\d`), "2>&1 리다이렉션"},
	{regexp.MustCompile(`(^|\s)\d>`), "2> 리다이렉션"},
	{regexp.MustCompile(`&>`), "&> 리다이렉션"},
	{regexp.MustCompile(`\$\{[^}]*(:-|:=|:\+|:\?|#|%|/|\^|,)`), "${변수:-기본값} 확장"},
	{regexp.MustCompile(`\[\[`), "[[ 조건식"},
	{regexp.MustCompile(`<<<`), "<<< here-string"},
	{regexp.MustCompile(`[<>]\(`), "<( ) 프로세스 치환"},
	{regexp.MustCompile(`(^|;|&&|\|\|)\s*(for|while|until|select)\s.*;\s*do(\s|$)`), "for/while 반복문"},
	{regexp.MustCompile(`(^|;|&&|\|\|)\s*if\s.*;\s*then(\s|$)`), "if 조건문"},
	{regexp.MustCompile(`(^|;)\s*case\s.*\sin(\s|$)`), "case 문"},
	{regexp.MustCompile(`(^|;)\s*function\s+\w+`), "함수 정의"},
	{regexp.MustCompile(`(^|;)\s*\w+\s*\(\)\s*\{`), "함수 정의"},
	{regexp.MustCompile(`(^|;|&&|\|\|)\s*(local|declare|typeset|let|readarray|mapfile|shopt)\s`), "bash 내장 명령"},
	{regexp.MustCompile(`(^|;|&&|\|\|)\s*\(\(`), "(( )) 산술"},
	{regexp.MustCompile(`\$'`), "$'..' 문자열"},
	{regexp.MustCompile(`(^|;|&&|\|\|)\s*[A-Za-z_][A-Za-z0-9_]*=\S*\s+[^\s=]`), "VAR=값 명령 (임시 환경변수)"},
}

// BashOnly 는 따옴표 밖에서 bash 전용 문법을 찾으면 사유를, 없으면 "" 를 돌려준다.
func BashOnly(line string) string {
	s := outsideSingleQuotes(line)
	for _, p := range bashPats {
		if p.re.MatchString(s) {
			return p.why
		}
	}
	return ""
}

// outsideSingleQuotes 는 따옴표 안 내용을 _ 로 가린다 (패턴 오탐 방지).
// 큰따옴표 안의 $( ${ 는 bash 문법이므로 남긴다.
func outsideSingleQuotes(s string) string {
	b := []byte(s)
	q := byte(0)
	for i := 0; i < len(b); i++ {
		c := b[i]
		if q == 0 {
			if c == '\\' && i+1 < len(b) {
				b[i+1] = '_'
				i++
				continue
			}
			if c == '\'' || c == '"' {
				q = c
			}
			continue
		}
		if c == q {
			q = 0
			continue
		}
		if q == '"' && strings.IndexByte("${}()", c) >= 0 {
			continue
		}
		b[i] = '_'
	}
	return string(b)
}
