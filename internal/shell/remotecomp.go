package shell

import (
	"path/filepath"
	"strings"
)

// 원격 명령 자리의 Tab 완성: gossh -w 목록 "syst… 처럼 gossh·pdsh·ssh 에 넘기는 명령줄 안에서도
// 첫 단어는 명령 이름, 그 뒤는 하위 명령·옵션·경로로 완성한다 (따옴표가 있어도 없어도).
// 후보는 다른 완성과 같이 이 서버의 명령·파일이다. 원격에 접속하거나 명령을 실행하지 않는다.

// 값을 받는 옵션 (gossh 는 pdsh 이름으로도 쓰므로 pdsh 옵션도 함께)
var remoteValueOpts = map[string]string{
	"gossh": " w u p i P c cf t J Jc ",
	"pdsh":  " w u p i P c cf t J Jc x l f g R ",
}

const sshValueOpts = "BbcDEeFIiJLlmOoPpQRSWw"

// splitCmd 는 명령줄 r 을 csh 따옴표 규칙으로 나눠 마지막 명령(따옴표 밖 ; | & ` ( 뒤)의 끝난 단어들과
// 마지막 단어의 시작 위치, 열려 있는 따옴표(없으면 0)와 그 위치를 돌려준다. 단어는 따옴표와 \ 를 푼 것.
func splitCmd(r []rune) (words []string, start int, open rune, openAt int) {
	var w strings.Builder
	inWord := false
	begin := func(i int) {
		if !inWord {
			inWord, start = true, i
		}
	}
	for i := 0; i < len(r); i++ {
		c := r[i]
		switch {
		case open != 0:
			if c == open {
				open = 0
			} else {
				w.WriteRune(c)
			}
		case c == '\\' && i+1 < len(r):
			begin(i)
			i++
			w.WriteRune(r[i])
		case c == '\'' || c == '"':
			begin(i)
			open, openAt = c, i
		case isSpaceRune(c):
			if inWord {
				words = append(words, w.String())
				w.Reset()
				inWord = false
			}
		case isCmdSepAt(r, i):
			words, inWord = nil, false
			w.Reset()
		default:
			begin(i)
			w.WriteRune(c)
		}
	}
	if !inWord {
		start = len(r)
	}
	return
}

// remoteWords 는 끝난 단어들 다음이 원격 명령줄 자리면 그 안에서 이미 끝난 단어들을 돌려준다.
//
//	gossh -w 목록 systemctl → [systemctl], true · gossh -w → nil, false (목록 파일 자리)
func remoteWords(words []string) (rest []string, ok bool) {
	for len(words) > 0 && cmdPrefixes[words[0]] {
		words = words[1:]
	}
	if len(words) == 0 {
		return nil, false
	}
	cmd := filepath.Base(words[0])
	if strings.HasPrefix(cmd, "gossh") { // gossh_os8 등
		cmd = "gossh"
	}
	vals, isGossh := remoteValueOpts[cmd]
	if !isGossh && cmd != "ssh" {
		return nil, false
	}
	target := false
	i := 1
	for ; i < len(words); i++ {
		w := words[i]
		if len(w) < 2 || w[0] != '-' {
			if isGossh || target {
				break
			}
			target = true // ssh 의 접속할 서버
			continue
		}
		if isGossh {
			name := strings.TrimLeft(w, "-")
			target = target || name[:min1(len(name))] == "w"
			if strings.Contains(vals, " "+name+" ") {
				i++
			}
		} else if j := strings.IndexAny(w[1:], sshValueOpts); j >= 0 && j == len(w)-2 {
			i++
		}
	}
	if !target || i > len(words) { // 서버를 아직 안 적었거나, 옵션 값 자리
		return nil, false
	}
	return words[i:], true
}

// remoteCands 는 커서가 원격 명령줄 안이면 후보와 바꿀 단어(시작 위치, 푼 글자)를 돌려준다.
// quote 는 원격 명령줄을 감싼 따옴표 (없으면 0).
func (s *Session) remoteCands() (cs []cand, start int, raw string, quote rune, ok bool) {
	line := s.buf.r[:s.buf.cur]
	words, start, open, openAt := splitCmd(line)
	rest, isRemote := remoteWords(words)
	if !isRemote || open != 0 && openAt != start {
		return nil, 0, "", 0, false
	}
	if open == 0 {
		raw = unescapeWord(string(line[start:]))
		if len(rest) == 0 && strings.HasPrefix(raw, "-") {
			return nil, 0, "", 0, false // gossh·ssh 자신의 옵션
		}
	} else {
		if len(rest) > 0 {
			return nil, 0, "", 0, false // 원격 명령의 따옴표 친 인자: 예전대로
		}
		in := line[openAt+1:]
		var st int
		rest, st, _, _ = splitCmd(in)
		start = openAt + 1 + st
		raw = unescapeWord(string(in[st:]))
		quote = open
	}
	switch {
	case raw == "" && len(rest) == 0, strings.HasPrefix(raw, "$"):
	case len(rest) == 0 && !strings.ContainsRune(raw, '/'):
		for _, c := range s.cmdCands(raw) {
			if !isGoshBuiltin(c.text) {
				cs = append(cs, c)
			}
		}
	default:
		cs = s.argOrFileCands(rest, raw, firstWord(strings.Join(rest, " ")))
	}
	return cs, start, raw, quote, true
}

func isGoshBuiltin(n string) bool {
	for _, b := range goshBuiltins {
		if b == n {
			return true
		}
	}
	return false
}

// escapeCand 는 넣을 글자. 원격 명령줄을 감싼 따옴표(quote) 안이면 바깥 따옴표를 깨거나 이 셸이 먼저
// 풀어 버리는 글자(같은 따옴표, 큰따옴표 안의 $ `)는 넣지 않고 그 앞까지만 돌려준다 (cut=true).
// 변수 이름(isVar)은 언제나 친 그대로 $이름.
func escapeCand(text string, isVar bool, quote rune) (out string, cut bool) {
	if isVar {
		return text, false
	}
	if quote == 0 {
		return escapeWord(text), false
	}
	bad := string(quote)
	if quote == '"' {
		bad += "$`"
	}
	if i := strings.IndexAny(text, bad); i >= 0 {
		return escapeWord(text[:i]), true
	}
	return escapeWord(text), false
}
