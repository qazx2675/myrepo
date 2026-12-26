// Package guard 는 프롬프트에서 직접 입력한 명령 줄에서 시스템을 망가뜨릴 수 있는 위험 패턴을 찾는다.
// 스크립트 내부 명령은 검사하지 않는다(호출부가 프롬프트 입력에만 적용).
package guard

import (
	"regexp"
	"strings"
)

// 최상위 시스템 폴더. rm -rf / chmod -R 대상이 되면 위험으로 본다.
var topDirs = map[string]bool{
	"/": true, "/*": true, "/.": true, "/..": true, "/bin": true, "/boot": true, "/dev": true, "/etc": true,
	"/home": true, "/lib": true, "/lib64": true, "/opt": true, "/proc": true, "/root": true, "/sbin": true,
	"/srv": true, "/sys": true, "/usr": true, "/var": true, "/user": true, "~": true, "$HOME": true, "~/": true,
}

var diskRe = regexp.MustCompile(`^/dev/(sd[a-z]+|hd[a-z]+|vd[a-z]+|xvd[a-z]+|nvme\d+n\d+|mmcblk\d+|md\d+|dm-\d+|mapper/\S+|disk/\S+)`)
var forkBomb = regexp.MustCompile(`:\s*\(\s*\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`)

// Check 는 위험 사유를 돌려준다. 안전하면 빈 문자열.
func Check(line string) string {
	if forkBomb.MatchString(line) {
		return "포크 폭탄(:(){ :|:& };:) — 서버가 멈출 수 있습니다"
	}
	for _, cmd := range splitCommands(line) {
		if r := checkSimple(cmd); r != "" {
			return r
		}
	}
	return ""
}

// splitCommands 는 ; && || | 로 나눈다. 따옴표 안은 나누지 않는다.
func splitCommands(line string) [][]string {
	var cmds [][]string
	var cur []string
	var tok strings.Builder
	inTok := false
	q := rune(0)
	flushTok := func() {
		if inTok {
			cur = append(cur, tok.String())
			tok.Reset()
			inTok = false
		}
	}
	flushCmd := func() {
		flushTok()
		// for …; do rm …; done 이나 :b·:c 뒤의 명령도 검사한다
		for len(cur) > 0 && keywords[cur[0]] {
			cur = cur[1:]
		}
		if len(cur) > 0 {
			cmds = append(cmds, cur)
		}
		cur = nil
	}
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if q != 0 {
			if r == q {
				q = 0
			} else {
				tok.WriteRune(r)
			}
			continue
		}
		switch r {
		case '\'', '"':
			q = r
			inTok = true
		case '\\':
			if i+1 < len(rs) {
				i++
				tok.WriteRune(rs[i])
				inTok = true
			}
		case ' ', '\t':
			flushTok()
		case ';', '|', '&', '\n', '(', ')', '`':
			flushCmd()
		case '>':
			// 리다이렉션 대상은 별도 토큰으로 기록 (">" 포함)
			flushTok()
			tok.WriteRune('>')
			inTok = true
			for i+1 < len(rs) && (rs[i+1] == '>' || rs[i+1] == '!' || rs[i+1] == '&') {
				i++
			}
			for i+1 < len(rs) && rs[i+1] == ' ' {
				i++
			}
		default:
			tok.WriteRune(r)
			inTok = true
		}
	}
	flushCmd()
	return cmds
}

var keywords = map[string]bool{"do": true, "then": true, "else": true, "{": true, ":b": true, ":c": true}

var prefixes = map[string]bool{"sudo": true, "env": true, "command": true, "nice": true, "nohup": true, "time": true, "exec": true, "doas": true, "builtin": true}

// prefixValOpts 는 접두 명령에서 값을 따로 받는 옵션이다. 값을 명령 이름으로 보면 검사를 놓친다.
var prefixValOpts = map[string]struct {
	short string
	long  []string
}{
	"sudo": {"ugpChrtUDRT", []string{"--user", "--group", "--prompt", "--close-from", "--host", "--role", "--type", "--other-user", "--chdir", "--chroot", "--command-timeout"}},
	"doas": {"uCa", nil},
	"env":  {"uC", []string{"--unset", "--chdir"}},
	"nice": {"n", []string{"--adjustment"}},
	"exec": {"a", nil},
	"time": {"of", []string{"--output", "--format"}},
}

// takesValue 는 opt 다음 단어가 그 옵션의 값인지 본다 (-Eu root 처럼 붙여 쓴 것 포함).
func takesValue(prefix, opt string) bool {
	o := prefixValOpts[prefix]
	if strings.HasPrefix(opt, "--") {
		for _, l := range o.long {
			if opt == l {
				return true
			}
		}
		return false
	}
	for i := 1; i < len(opt); i++ {
		if strings.IndexByte(o.short, opt[i]) >= 0 {
			return i == len(opt)-1 // -uroot 처럼 붙어 있으면 값이 이미 들어 있다
		}
	}
	return false
}

// TakesValue 는 접두 명령의 옵션이 다음 단어를 값으로 받는지 본다.
func TakesValue(prefix, opt string) bool { return takesValue(prefix, opt) }

func base(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 {
		return s[i+1:]
	}
	return s
}

func checkSimple(a []string) string {
	// 리다이렉션: > /dev/sdX
	for _, t := range a {
		if strings.HasPrefix(t, ">") {
			tgt := strings.TrimLeft(t, ">")
			if diskRe.MatchString(tgt) {
				return "디스크 장치(" + tgt + ")에 직접 쓰기 — 파티션·파일시스템이 파괴됩니다"
			}
		}
	}
	// 앞쪽 sudo/env 등과 VAR=val 제거
	for len(a) > 0 {
		b := base(a[0])
		if prefixes[b] {
			a = a[1:]
			// sudo -u user 같은 옵션 건너뛰기
			for len(a) > 0 && strings.HasPrefix(a[0], "-") {
				if takesValue(b, a[0]) {
					a = a[1:]
				}
				if len(a) > 0 {
					a = a[1:]
				}
			}
			continue
		}
		if strings.Contains(a[0], "=") && !strings.HasPrefix(a[0], "-") && !strings.HasPrefix(a[0], "/") {
			a = a[1:]
			continue
		}
		break
	}
	if len(a) == 0 {
		return ""
	}
	cmd := base(a[0])
	args := a[1:]
	opts, targets := "", []string{}
	long := map[string]bool{}
	for _, x := range args {
		if strings.HasPrefix(x, ">") {
			continue
		}
		if strings.HasPrefix(x, "--") {
			long[x] = true
		} else if strings.HasPrefix(x, "-") && len(x) > 1 {
			opts += x[1:]
		} else {
			targets = append(targets, x)
		}
	}
	has := func(c string) bool { return strings.ContainsAny(opts, c) }
	topTarget := func() string {
		for _, t := range targets {
			tt := t
			if len(tt) > 1 {
				tt = strings.TrimRight(tt, "/")
				if tt == "" {
					tt = "/"
				}
			}
			if topDirs[tt] || topDirs[t] {
				return t
			}
			if strings.HasSuffix(tt, "/*") && topDirs[strings.TrimSuffix(tt, "/*")] {
				return t
			}
		}
		return ""
	}
	switch {
	case cmd == "rm":
		rec := has("rR") || long["--recursive"]
		if long["--no-preserve-root"] {
			return "rm --no-preserve-root — 루트 전체 삭제 보호를 끕니다"
		}
		if rec {
			if t := topTarget(); t != "" {
				return "rm -r " + t + " — 시스템 핵심 폴더를 통째로 지웁니다"
			}
		}
	case cmd == "dd":
		for _, x := range args {
			if strings.HasPrefix(x, "of=") && diskRe.MatchString(x[3:]) {
				return "dd of=" + x[3:] + " — 디스크 장치를 덮어씁니다"
			}
		}
	case strings.HasPrefix(cmd, "mkfs") || cmd == "mke2fs" || cmd == "mkswap" || cmd == "mkdosfs":
		return cmd + " — 파일시스템을 새로 만들어 기존 데이터를 지웁니다"
	case cmd == "wipefs":
		if has("a") || long["--all"] {
			return "wipefs -a — 디스크 서명을 지웁니다"
		}
	case cmd == "fdisk" || cmd == "sfdisk" || cmd == "gdisk" || cmd == "sgdisk" || cmd == "parted":
		if has("l") || long["--list"] || containsAny(targets, "print", "-l") || has("d") && cmd == "sfdisk" {
			return ""
		}
		for _, t := range targets {
			if diskRe.MatchString(t) {
				return cmd + " " + t + " — 파티션 테이블을 바꿀 수 있습니다"
			}
		}
	case cmd == "shutdown" || cmd == "reboot" || cmd == "halt" || cmd == "poweroff":
		return cmd + " — 서버가 꺼지거나 재부팅됩니다"
	case cmd == "init" || cmd == "telinit":
		if containsAny(targets, "0", "6") {
			return cmd + " " + strings.Join(targets, " ") + " — 서버가 꺼지거나 재부팅됩니다"
		}
	case cmd == "systemctl":
		if containsAny(targets, "reboot", "poweroff", "halt", "kexec", "emergency", "rescue") {
			return "systemctl " + strings.Join(targets, " ") + " — 서버 상태가 바뀝니다"
		}
	case cmd == "chmod" || cmd == "chown" || cmd == "chgrp" || cmd == "setfacl":
		if has("R") || long["--recursive"] {
			if t := topTarget(); t != "" {
				return cmd + " -R " + t + " — 시스템 전체 권한이 바뀝니다"
			}
		}
	case cmd == "crontab":
		if has("r") {
			return "crontab -r — 예약 작업 전체가 확인 없이 지워집니다"
		}
	case cmd == "kill":
		if len(args) >= 2 && args[len(args)-1] == "-1" {
			return "kill -1 — 모든 프로세스에 신호를 보냅니다"
		}
	case cmd == "mv":
		if len(targets) >= 1 && (targets[0] == "/" || topDirs[strings.TrimRight(targets[0], "/")]) {
			return "mv " + targets[0] + " — 시스템 핵심 폴더를 옮깁니다"
		}
	}
	return ""
}

func containsAny(list []string, vals ...string) bool {
	for _, a := range list {
		for _, v := range vals {
			if a == v {
				return true
			}
		}
	}
	return false
}

// ---------------------------------------------------------------- 확인 입력 비교

// Dangerous 는 줄에서 위험하다고 본 단순 명령들을 돌려준다 (확인 입력 비교용).
func Dangerous(line string) [][]string {
	var out [][]string
	if forkBomb.MatchString(line) {
		return nil
	}
	for _, cmd := range splitCommands(line) {
		if checkSimple(append([]string(nil), cmd...)) != "" {
			out = append(out, cmd)
		}
	}
	return out
}

// canon 은 단순 명령 하나를 비교용 문자열로 바꾼다.
// 공백 수·따옴표·옵션 순서·묶은 짧은 옵션(-rf = -r -f = -fr)·key=value 순서는 무시하고,
// 명령 이름과 옵션이 아닌 인자의 순서는 그대로 비교한다.
func canon(a []string) string {
	if len(a) == 0 {
		return ""
	}
	opts := map[string]int{}
	var pos []string
	head := []string{}
	i := 0
	// 앞쪽 sudo/env 같은 접두어와 그 옵션, VAR=val 은 접두어로 묶는다
	for i < len(a) && (prefixes[base(a[i])] || (strings.Contains(a[i], "=") && !strings.HasPrefix(a[i], "-") && !strings.HasPrefix(a[i], "/"))) {
		head = append(head, a[i])
		i++
		pre := base(head[len(head)-1])
		for i < len(a) && strings.HasPrefix(a[i], "-") && len(head) > 0 && prefixes[base(head[len(head)-1])] {
			head = append(head, a[i])
			if takesValue(pre, a[i]) && i+1 < len(a) {
				i++
				head = append(head, a[i])
			}
			i++
		}
	}
	if i >= len(a) {
		return strings.Join(head, " ")
	}
	cmd := a[i]
	endOpts := false
	for _, x := range a[i+1:] {
		switch {
		case endOpts:
			pos = append(pos, x)
		case x == "--":
			endOpts = true
		case strings.HasPrefix(x, "--"):
			opts[x]++
		case strings.HasPrefix(x, "-") && len(x) > 1 && !isDigits(x[1:]):
			for _, c := range x[1:] {
				opts["-"+string(c)]++
			}
		case strings.Contains(x, "=") && !strings.HasPrefix(x, ">"):
			opts[x]++
		default:
			pos = append(pos, x)
		}
	}
	keys := make([]string, 0, len(opts))
	for k, n := range opts {
		for j := 0; j < n; j++ {
			keys = append(keys, k)
		}
	}
	sortStrings(keys)
	return strings.Join(head, " ") + "\x00" + cmd + "\x00" + strings.Join(keys, " ") + "\x00" + strings.Join(pos, "\x01")
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func sortStrings(a []string) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

func canonLine(line string) []string {
	var out []string
	for _, c := range splitCommands(line) {
		out = append(out, canon(c))
	}
	return out
}

// Match 는 확인 입력(yes 뒤의 명령)이 실행하려는 줄과 같은지 본다.
// 줄 전체와 같거나, 줄 안의 위험한 명령 하나와 같으면 true. 어떤 입력에도 패닉하지 않는다.
func Match(line, typed string) bool {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return false
	}
	if strings.Join(strings.Fields(line), " ") == strings.Join(strings.Fields(typed), " ") {
		return true
	}
	if forkBomb.MatchString(line) {
		return forkBomb.MatchString(typed) && strings.Join(strings.Fields(line), "") == strings.Join(strings.Fields(typed), "")
	}
	tl, ll := canonLine(typed), canonLine(line)
	if len(tl) == 0 {
		return false
	}
	if equalStrings(tl, ll) {
		return true
	}
	if len(tl) == 1 {
		for _, d := range Dangerous(line) {
			if canon(d) == tl[0] {
				return true
			}
		}
	}
	return false
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ConfirmAnswer 는 확인 입력을 해석한다.
//
//	ok      : "yes <명령>" 이 줄과 일치
//	cancel  : 빈 입력·no·n
//	그 밖에는 msg 에 다시 입력하라는 안내를 돌려준다.
func ConfirmAnswer(line, ans string) (ok, cancel bool, msg string) {
	a := strings.TrimSpace(ans)
	low := strings.ToLower(a)
	if a == "" || low == "no" || low == "n" {
		return false, true, ""
	}
	f := strings.Fields(a)
	if strings.ToLower(f[0]) != "yes" {
		return false, false, "yes 로 시작해 명령을 그대로 입력하세요"
	}
	rest := strings.TrimSpace(a[len(f[0]):])
	if rest == "" {
		return false, false, "yes 뒤에 실행할 명령을 그대로 입력하세요"
	}
	if Match(line, rest) {
		return true, false, ""
	}
	return false, false, "입력한 명령이 실행하려는 명령과 다릅니다"
}
