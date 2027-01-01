// safety.go: 화면에 보인 것·지정한 것과 다른 것이 실행되지 않게 막는 공통 검사.
package shell

import (
	"gosh/internal/rundir"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/autostart"
	"gosh/internal/bridge"
	"gosh/internal/guard"
)

// hasCtl 은 탭을 뺀 제어문자가 있는지 본다. 터미널 줄 처리(^U·CR 등)가 해석하면
// 화면에 보인 줄과 다른 명령이 실행된다.
func hasCtl(s string) bool {
	for _, r := range s {
		if (r < 0x20 && r != '\t') || r == 0x7f {
			return true
		}
	}
	return false
}

// showCtl 은 제어문자를 ^U 처럼 보이게 바꾼다.
func showCtl(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0x7f:
			b.WriteString("^?")
		case r < 0x20 && r != '\t':
			b.WriteByte('^')
			b.WriteRune(r + '@')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// refuseCtl 은 제어문자가 든 줄을 실행하지 않고 알린다. 막았으면 true.
func (s *Session) refuseCtl(line string) bool {
	if !hasCtl(line) {
		return false
	}
	s.out.WriteString("\x1b[33m[gosh] 제어문자가 든 줄은 실행하지 않습니다: " + showCtl(line) + "\x1b[0m\r\n")
	s.dropQueue("막은 줄 뒤에 이어진 내용이라")
	return true
}

// dropQueue 는 붙여넣기 대기열에 남은 줄(끝 줄바꿈이 없는 마지막 조각 포함)을 버리고 보여 준다.
func (s *Session) dropQueue(why string) {
	rest := s.queue
	if s.pastedTail && s.pending != "" {
		rest = append(append([]string(nil), rest...), s.pending)
		s.pending, s.pendFront = "", false
	}
	s.queue, s.pastedTail = nil, false
	n := len(rest)
	if n == 0 {
		return
	}
	s.out.WriteString(fmt.Sprintf("\r\n\x1b[33m[붙여넣기] %s 남은 %d줄은 실행하지 않았습니다\x1b[0m\r\n", why, n))
	for i, l := range rest {
		if i == 5 {
			s.out.WriteString(fmt.Sprintf("\x1b[2m    … 외 %d줄\x1b[0m\r\n", n-i))
			break
		}
		s.out.WriteString("\x1b[2m    " + showCtl(l) + "\x1b[0m\r\n")
	}
}

// pasteLeft 는 붙여넣은 내용 중 아직 실행하지 않은 것이 있는지 본다.
func (s *Session) pasteLeft() bool {
	return len(s.queue) > 0 || s.pastedTail && s.pending != ""
}

// dropQueueOnKey 는 대기열을 실행하는 동안 사용자가 키를 치면 남은 줄을 버린다.
// Ctrl+C 는 일반 터미널에서도 대기 입력을 버리고, 그 밖의 키는 지금 프로그램(ssh·su·cat 등)에
// 사람이 들어가 있다는 뜻이라 남은 줄을 로컬에서 이어 실행하면 대상이 달라진다.
func (s *Session) dropQueueOnKey(k key) {
	switch k.kind {
	case kRune, kEnter, kBackspace, kTab, kCtrl, kPaste:
		s.dropQueue("실행 중에 키를 입력해서")
	}
}

// segment 는 ; & | ( ) ` 로 나눈 명령 하나다. words 는 따옴표를 벗긴 낱말.
type segment struct {
	words []string
	piped bool // 앞에 | 가 있어 표준입력이 파이프다
}

// segments 는 따옴표 안의 기호는 나누지 않는다. 빈 조각은 버린다.
func segments(line string) []segment {
	var out []segment
	var cur segment
	var w strings.Builder
	var quote rune
	esc, has := false, false
	word := func() {
		if has {
			cur.words = append(cur.words, w.String())
		}
		w.Reset()
		has = false
	}
	var prev rune
	for _, r := range line {
		switch {
		case esc:
			w.WriteRune(r)
			esc = false
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				w.WriteRune(r)
			}
		case r == '\\':
			esc, has = true, true
		case r == '\'' || r == '"':
			quote, has = r, true
		case r == ' ' || r == '\t':
			word()
		case strings.ContainsRune(";&|()`", r):
			word()
			if len(cur.words) > 0 {
				out = append(out, cur)
				cur = segment{}
			}
			cur.piped = r == '|' && prev != '|'
		default:
			w.WriteRune(r)
			has = true
		}
		prev = r
	}
	word()
	if len(cur.words) > 0 {
		out = append(out, cur)
	}
	return out
}

// commandName 은 앞의 sudo·exec 같은 말과 그 옵션을 건너뛴 명령 이름과 인자를 돌려준다.
// sudo -i·-s 처럼 명령 없이 셸을 여는 것은 su 로 친다.
func commandName(words []string) (string, []string) {
	shell := false
	for len(words) > 0 {
		w := words[0]
		switch path.Base(w) {
		case "sudo", "doas", "exec", "time", "nohup", "nice", "env", "command":
			pre := path.Base(w)
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				o := words[0]
				words = words[1:]
				if pre == "sudo" && (o == "-i" || o == "-s" || o == "--login" || o == "--shell") {
					shell = true
				}
				if guard.TakesValue(pre, o) && len(words) > 0 {
					words = words[1:]
				}
			}
			continue
		}
		if strings.Contains(w, "=") {
			words = words[1:]
			continue
		}
		return path.Base(w), words[1:]
	}
	if shell {
		return "su", nil
	}
	return "", nil
}

// opensShell 은 원격 명령이 다시 셸을 여는 것(bash, sudo su - 등)인지 본다.
func opensShell(words []string) bool {
	name, args := commandName(strings.Fields(strings.Join(words, " ")))
	switch name {
	case "su":
		return !strings.Contains(strings.Join(args, " "), "-c")
	case "bash", "sh", "csh", "tcsh", "zsh", "ksh":
		for _, a := range args {
			if !strings.HasPrefix(a, "-") || a == "-c" {
				return false
			}
		}
		return true
	}
	return false
}

// sshLogin 은 원격 명령 없이 셸로 들어가는 ssh 인지 본다.
// 원격 명령이 확실히 보이지 않으면 들어가는 것으로 친다 (autostart.SSHTarget 과 반대 방향).
func sshLogin(args []string) bool {
	dest, tty := false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for j := 1; j < len(a) && a != "--"; j++ {
				if a[j] == 't' {
					tty = true
				}
				if strings.IndexByte("NfWOGVQ", a[j]) >= 0 {
					return false
				}
				if strings.IndexByte(autostart.SSHArgOpts, a[j]) >= 0 {
					if j == len(a)-1 {
						i++
					}
					break
				}
			}
			continue
		}
		if r := strings.TrimLeft(a, "0123456789"); strings.HasPrefix(r, ">") {
			if strings.Trim(r, ">!") == "" {
				i++ // 다음 칸은 저장할 파일
			}
			continue
		}
		if strings.HasPrefix(a, "<") {
			return false // 입력을 파일에서 받는다
		}
		if dest {
			return tty && opensShell(args[i:]) // 원격 명령이 있다
		}
		dest = true
	}
	return dest
}

// interactiveSSH 는 줄 안에 원격 셸로 들어가는 ssh 가 있는지 본다.
func interactiveSSH(line string) bool {
	for _, g := range segments(line) {
		if name, args := commandName(g.words); name == "ssh" && !g.piped && sshLogin(args) {
			return true
		}
	}
	return false
}

// lkMixed 는 lk 가 다른 명령과 한 줄에 섞였는지 본다. csh 는 lk 를 몰라서
// lk 는 실패하고 나머지 명령만 지금 폴더에서 실행된다.
func lkMixed(line string) bool {
	segs := segments(line)
	for i, g := range segs {
		if g.words[0] == "lk" && (len(segs) > 1 || i == 0 && strings.ContainsAny(line, ";&|`")) {
			return true
		}
	}
	return false
}

var (
	heredocRe = regexp.MustCompile(`(^|[^<(])<<-?[ \t]*['"\\]?[A-Za-z_]`)
	ifThenRe  = regexp.MustCompile(`^if[ \t]*\(.*\)[ \t]*then$`)
)

// noComment 는 따옴표 밖의 # 주석을 뗀다.
func noComment(l string) string {
	var quote rune
	prev, esc := ' ', false
	for i, r := range l {
		switch {
		case esc:
			esc = false
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\\':
			esc = true
		case r == '\'' || r == '"':
			quote = r
		case r == '#' && (prev == ' ' || prev == '\t'):
			return l[:i]
		}
		prev = r
	}
	return l
}

func continued(l string) bool { return (len(l)-len(strings.TrimRight(l, `\`)))%2 == 1 }

func heredoc(l string) bool { return !strings.Contains(l, "$((") && heredocRe.MatchString(l) }

// isBlock 은 한 줄씩 나눠 실행할 수 없는 csh 구문(if/foreach/while/switch, \ 이어쓰기, <<)이 있는지 본다.
// bash 식 한 줄(while …; do …)은 예전처럼 줄마다 브리지로 처리한다.
func isBlock(lines []string) bool {
	for _, l := range lines {
		t := strings.TrimSpace(noComment(l))
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if continued(t) || heredoc(t) {
			return true
		}
		f := strings.FieldsFunc(t, func(r rune) bool { return r == ' ' || r == '\t' || r == '(' })
		if len(f) == 0 {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(t, f[0]))
		switch f[0] {
		case "foreach":
			return true
		case "switch":
			if strings.HasPrefix(rest, "(") {
				return true
			}
		case "while":
			// ((i<3)) 은 bash 산술, while (($i < 5) && ($j > 0)) 은 csh 다
			arith := strings.HasPrefix(rest, "((") && !strings.Contains(rest, ") && (") && !strings.Contains(rest, ") || (")
			if strings.HasPrefix(rest, "(") && !arith && !strings.Contains(rest, ";") {
				return true
			}
		case "if":
			if ifThenRe.MatchString(t) {
				return true
			}
		}
	}
	return false
}

// logicalLines 는 \ 로 이어 쓴 줄을 합친다.
func logicalLines(lines []string) []string {
	var out []string
	join := false
	for _, l := range lines {
		c := continued(l)
		if c {
			l = l[:len(l)-1]
		}
		if join {
			out[len(out)-1] += " " + l
		} else {
			out = append(out, l)
		}
		join = c
	}
	return out
}

// blockRefusal 은 블록에 담아 실행하면 안 되는 이유를 돌려준다. 없으면 빈 문자열.
// source 로 넘긴 줄에는 gosh 의 ssh 뒤 버리기·lk·확인 절차가 적용되지 않기 때문이다.
func (s *Session) blockRefusal(lines []string) string {
	for _, l := range lines {
		if hasCtl(l) {
			return "제어문자가 있습니다"
		}
	}
	vars := map[string]bool{}
	for n := range s.setVars {
		vars[n] = true
	}
	for _, l := range logicalLines(lines) {
		t := strings.TrimSpace(noComment(l))
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		for _, g := range segments(t) {
			name, args := commandName(g.words)
			switch {
			case name == "lk" && !s.aliases["lk"], name == "hl", name == "ghist", s.ownCmd(name):
				return name + " 은 gosh 기능이라 블록 안에서는 실행되지 않습니다: " + t
			case name == "su" && !g.piped && !strings.Contains(t, " -c"):
				return "su 뒤의 줄이 어느 계정에서 실행될지 알 수 없습니다: " + t
			case name == "ssh" && !g.piped && sshLogin(args):
				return "ssh 접속 뒤의 줄이 접속이 끝난 뒤 로컬에서 실행됩니다: " + t
			}
		}
		if bridge.Convert(t).Kind == bridge.Bash {
			if n := shadowedVar(t, vars); n != "" {
				return "$" + n + " 은 set 으로 만든 csh 변수라 bash 로 넘길 수 없습니다: " + t
			}
		}
		s.addSet(vars, t)
		if s.cfg.Guard == "off" {
			continue
		}
		why, _ := guard.CheckVim(t)
		if why == "" && (s.guardOn() || strings.HasPrefix(t, "sudo ")) {
			why = guard.Check(t)
		}
		if why != "" {
			return why + " (한 줄씩 입력해서 확인하십시오): " + t
		}
	}
	return ""
}

var (
	varRefRe  = regexp.MustCompile(`\$\{?[#!]?([A-Za-z_]\w*)`)
	setNameRe = regexp.MustCompile(`^[A-Za-z_]\w*`)
)

// trackSet 은 set·@ 로 만든 csh 셸 변수 이름을 기억한다. 같은 이름의 환경변수가 있으면
// bash 는 그 다른 값을 읽는다 (예: set HOST=web01 뒤의 ssh $HOST … 2>&1).
func (s *Session) trackSet(line string) {
	for _, g := range segments(line) {
		f := g.words
		if len(f) < 2 || f[0] != "set" && f[0] != "@" && f[0] != "unset" && f[0] != "foreach" {
			continue
		}
		if f[0] == "foreach" {
			f = f[:2] // 반복 변수 이름만
		}
		for i := 1; i < len(f); i++ {
			if f[i] == "=" {
				i++
				continue
			}
			n := setNameRe.FindString(f[i])
			switch {
			case n == "":
			case f[0] == "unset":
				delete(s.setVars, n)
			default:
				if s.setVars == nil {
					s.setVars = map[string]bool{}
				}
				s.setVars[n] = true
			}
		}
	}
}

// addSet 은 블록 안의 set 도 같은 방식으로 모은다.
func (s *Session) addSet(vars map[string]bool, line string) {
	tmp := &Session{setVars: vars}
	tmp.trackSet(line)
}

// shadowedVar 는 bash 로 넘길 줄이 읽는 이름 중 csh 셸 변수인 것을 돌려준다.
// 그 줄 안에서 직접 정한 이름(for x, read x, x=)은 뺀다.
func shadowedVar(line string, set map[string]bool) string {
	for _, m := range varRefRe.FindAllStringSubmatch(line, -1) {
		n := m[1]
		if set[n] && !regexp.MustCompile(`(\bfor\s+|\bread\s+(-\w+\s+)*|(^|[;&|(]\s*))`+n+`(\s+in\b|=|\s*(;|$))`).MatchString(line) {
			return n
		}
	}
	return ""
}

// convertBlock 은 한 줄씩 실행할 때와 같이 브리지·점프 서버 처리를 줄마다 적용한다.
// 이어 쓴 줄과 here 문서가 있는 블록은 내용을 바꾸지 않는다.
func (s *Session) convertBlock(lines []string) []string {
	for _, l := range lines {
		if heredoc(l) {
			return lines
		}
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l
		if continued(l) || i > 0 && continued(lines[i-1]) {
			continue
		}
		if r := bridge.Convert(l); r.Kind != bridge.Unchanged || (r.Note != "" && r.Line != l) {
			s.out.WriteString("\x1b[2;36m[bridge] " + r.Note + ": " + r.Line + "\x1b[0m\r\n")
			out[i] = r.Line
		}
		out[i] = s.jumpWrap(out[i])
	}
	return out
}

// runBlock 은 붙여넣은 블록을 파일로 써서 source 한 번으로 실행한다 (csh 가 블록을 그대로 해석).
// 확인이 필요한 명령이 하나라도 있으면 전체를 실행하지 않는다.
func (s *Session) runBlock(lines []string) {
	refuse := func(why string) {
		s.out.WriteString("\x1b[33m[GUARD] 블록을 실행하지 않았습니다: " + why + "\x1b[0m\r\n")
		s.redrawPrompt()
		s.render()
	}
	if why := s.blockRefusal(lines); why != "" {
		refuse(why)
		return
	}
	f, err := os.CreateTemp(rundir.Dir(), "gosh_paste_"+strconv.Itoa(os.Getuid())+"_"+strconv.Itoa(os.Getpid())+"_*")
	if err == nil {
		_, err = f.WriteString(strings.Join(s.convertBlock(lines), "\n") + "\n")
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		refuse("임시 파일을 만들 수 없습니다: " + err.Error())
		return
	}
	for _, l := range lines {
		if err := s.hist.Add(l); err != nil {
			s.dbg("history: %v", err)
		}
	}
	s.pasteFiles = append(s.pasteFiles, f.Name())
	line := "source " + cshQuote(f.Name())
	s.out.WriteString("\x1b[2m[붙여넣기] if·foreach 같은 블록이 있어 source 한 번으로 실행합니다\x1b[0m\r\n")
	s.buf.set(line)
	s.ghost = ""
	s.render()
	s.finishLine()
	s.mode = mRunning
	s.out.WriteString("\x1b[?2004l")
	s.setStatusMsg("", time.Second)
	s.dispatch(line)
}

func (s *Session) removePasteFiles() {
	for _, f := range s.pasteFiles {
		os.Remove(f)
	}
	s.pasteFiles = nil
}

// readSideFile 은 도구가 남긴 /tmp 요청 파일을 읽고 지운다.
// 내가 만든 일반 파일만 읽는다 (다른 계정이 미리 만들어 둔 파일·링크는 무시).
func readSideFile(p string) ([]byte, bool) {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || !fi.Mode().IsRegular() || int(st.Uid) != os.Getuid() || fi.Size() > 64*1024 {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(f, 64*1024))
	os.Remove(p)
	return b, err == nil
}

// ownedByMe 는 파일이 지금 계정 소유인지 본다.
func ownedByMe(p string) bool {
	var st syscall.Stat_t
	return syscall.Stat(p, &st) == nil && int(st.Uid) == os.Geteuid()
}
