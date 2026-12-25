package guard

// vim.go — vim 의 표준 출력이 파이프·파일·명령 치환으로 가면 화면이 보이지 않은 채 터미널이 멈춘다.
// splitCommands 는 구분자를 버리므로 여기서는 따로 읽는다.

import "strings"

const vimWhy = "vim 의 출력이 파이프·파일로 가면 터미널이 멈춥니다(Ctrl+C 도 안 먹음)"

var vimNames = map[string]bool{"vi": true, "vim": true, "view": true, "vimdiff": true}

// CheckVim 은 막아야 하면 사유를 돌려준다. "vim FILE | grep ARGS" 꼴이면 대신 쓸 줄도 돌려준다.
func CheckVim(line string) (why, suggest string) {
	p := &vimScan{rs: []rune(line)}
	p.list(false)
	if !p.blocked {
		return "", ""
	}
	return vimWhy, p.suggest()
}

type vimWord struct {
	raw, val   string
	start, end int // rs 안의 위치
}

// vimElem 은 최상위의 단순 명령 하나(제안을 만들 때만 쓴다).
type vimElem struct {
	words []vimWord
	sep   string // 뒤따르는 연산자
	plain bool   // 리다이렉션·괄호·치환이 없음
}

type vimScan struct {
	rs      []rune
	i       int
	depth   int
	blocked bool
	top     []vimElem
}

func (p *vimScan) peek(n int) rune {
	if p.i+n < len(p.rs) {
		return p.rs[p.i+n]
	}
	return 0
}

// list 는 줄 끝(또는 closer)까지 읽고, 그 안에 화면을 쓰는 vim 이 있는지 돌려준다.
func (p *vimScan) list(inParen bool) (hasVim bool) {
	var words []vimWord
	redirected, group, plain := false, false, true
	end := func(sep string) {
		vim := group || isVimCommand(words)
		if vim && (redirected || sep == "|" || sep == "|&") {
			p.blocked = true
		}
		hasVim = hasVim || vim
		if p.depth == 0 && (len(words) > 0 || !plain || sep != "") {
			p.top = append(p.top, vimElem{words: words, sep: sep, plain: plain})
		}
		words, redirected, group, plain = nil, false, false, true
	}
	for p.i < len(p.rs) {
		switch r := p.rs[p.i]; r {
		case ' ', '\t':
			p.i++
		case ';', '\n':
			p.i++
			end(";")
		case '|':
			switch p.peek(1) {
			case '|':
				p.i += 2
				end("||")
			case '&':
				p.i += 2
				end("|&")
			default:
				p.i++
				end("|")
			}
		case '&':
			switch p.peek(1) {
			case '&':
				p.i += 2
				end("&&")
			case '>': // bash 식 &> 파일
				p.i++
				p.redirect()
				redirected, plain = true, false
			default:
				p.i++
				end("&")
			}
		case '>':
			p.redirect()
			redirected, plain = true, false
		case '<':
			for p.peek(0) == '<' {
				p.i++
			}
			p.target()
			plain = false
		case '(':
			p.i++
			plain = false
			atStart := len(stripPrefix(words)) == 0
			cond := len(words) > 0 && (words[0].val == "if" || words[0].val == "while")
			p.depth++
			vim := p.list(true)
			p.depth--
			if cond {
				words = nil // if (...) 뒤는 새 명령
			} else if atStart {
				group = group || vim // 하위 셸: 바깥의 파이프·리다이렉션을 물려받는다
			}
		case ')':
			p.i++
			if inParen {
				end("")
				return hasVim
			}
		default:
			w, sub := p.word()
			if sub {
				plain = false
			}
			// 2> 처럼 붙어 있는 숫자는 파일 번호. 1 이 아니면 표준 출력이 아니다.
			if p.peek(0) == '>' && len(w.raw) == 1 && w.raw >= "0" && w.raw <= "9" && w.raw != "1" {
				p.redirect()
				plain = false
				continue
			}
			if p.peek(0) == '>' && w.raw == "1" {
				continue
			}
			words = append(words, w)
		}
	}
	end("")
	return hasVim
}

// redirect 는 > >> >! >& >>&! 따위와 그 대상을 건너뛴다.
func (p *vimScan) redirect() {
	p.i++
	for c := p.peek(0); c == '>' || c == '!' || c == '&' || c == '|'; c = p.peek(0) {
		p.i++
	}
	p.target()
}

func (p *vimScan) target() {
	for c := p.peek(0); c == ' ' || c == '\t'; c = p.peek(0) {
		p.i++
	}
	p.word()
}

// word 는 단어 하나를 읽는다. sub 는 명령 치환이 들어 있었는지.
func (p *vimScan) word() (w vimWord, sub bool) {
	var val strings.Builder
	w.start = p.i
	quote := rune(0)
loop:
	for p.i < len(p.rs) {
		r := p.rs[p.i]
		switch {
		case quote == '\'':
			if r == quote {
				quote = 0
			} else {
				val.WriteRune(r)
			}
			p.i++
		case r == '`':
			p.backtick()
			sub = true
		case r == '$' && p.peek(1) == '(':
			p.i += 2
			p.substitution(func() bool { return p.list(true) })
			sub = true
		case quote == '"':
			if r == quote {
				quote = 0
			} else {
				val.WriteRune(r)
			}
			p.i++
		case r == '\'' || r == '"':
			quote = r
			p.i++
		case r == '\\':
			p.i++
			if p.i < len(p.rs) {
				val.WriteRune(p.rs[p.i])
				p.i++
			}
		case strings.ContainsRune(" \t\n;|&()<>", r):
			break loop
		default:
			val.WriteRune(r)
			p.i++
		}
	}
	w.end = p.i
	w.raw, w.val = string(p.rs[w.start:w.end]), val.String()
	return w, sub
}

// backtick 은 `...` 안을 따로 읽는다. 치환의 출력은 화면으로 가지 않는다.
func (p *vimScan) backtick() {
	p.i++
	from := p.i
	for p.i < len(p.rs) && p.rs[p.i] != '`' {
		p.i++
	}
	outer, after := p.rs, p.i+1
	p.rs, p.i = outer[:p.i], from
	p.substitution(func() bool { return p.list(false) })
	p.rs, p.i = outer, after
	if p.i > len(p.rs) {
		p.i = len(p.rs)
	}
}

func (p *vimScan) substitution(read func() bool) {
	p.depth++
	if read() {
		p.blocked = true
	}
	p.depth--
}

// stripPrefix 는 checkSimple 과 같은 규칙으로 sudo/env 등과 VAR=val 을 걷는다.
func stripPrefix(a []vimWord) []vimWord {
	for len(a) > 0 {
		if prefixes[base(a[0].val)] {
			a = a[1:]
			for len(a) > 0 && strings.HasPrefix(a[0].val, "-") {
				if a[0].val == "-u" || a[0].val == "-g" {
					a = a[1:]
				}
				if len(a) > 0 {
					a = a[1:]
				}
			}
			continue
		}
		if v := a[0].val; strings.Contains(v, "=") && !strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "/") {
			a = a[1:]
			continue
		}
		break
	}
	return a
}

// isVimCommand 는 화면을 쓰는 vim 실행인지 본다. \vim 은 사용자가 일부러 쓴 우회.
func isVimCommand(words []vimWord) bool {
	a := stripPrefix(words)
	if len(a) == 0 || strings.HasPrefix(a[0].raw, `\`) || !vimNames[base(a[0].val)] {
		return false
	}
	ex, silent := false, false
	for _, w := range a[1:] {
		switch w.val {
		case "--":
			return !(ex && silent)
		case "-h", "--help", "--version":
			return false
		case "-es", "-Es":
			return false
		case "-e", "-E":
			ex = true
		case "-s":
			silent = true
		}
	}
	return !(ex && silent)
}

// suggest 는 "vim FILE | grep ARGS" 두 명령 꼴만 "grep ARGS FILE" 로 바꾼다. 따옴표는 친 그대로 둔다.
func (p *vimScan) suggest() string {
	if len(p.top) != 2 {
		return ""
	}
	v, g := p.top[0], p.top[1]
	if !v.plain || !g.plain || v.sep != "|" || g.sep != "" ||
		len(v.words) != 2 || len(g.words) < 2 || g.words[0].raw != "grep" {
		return ""
	}
	name, file := v.words[0], v.words[1]
	if n := base(name.val); !vimNames[n] || n == "vimdiff" || strings.HasPrefix(name.raw, `\`) ||
		strings.HasPrefix(file.val, "-") || strings.HasPrefix(file.val, "+") {
		return ""
	}
	for _, w := range g.words[1:] {
		if !strings.HasPrefix(w.val, "-") { // 찾을 말이 없으면 FILE 이 패턴이 돼 버린다
			return string(p.rs[g.words[0].start:g.words[len(g.words)-1].end]) + " " + file.raw
		}
	}
	return ""
}
