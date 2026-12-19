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

var prefixes = map[string]bool{"sudo": true, "env": true, "command": true, "nice": true, "nohup": true, "time": true, "exec": true, "doas": true, "builtin": true}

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
				if a[0] == "-u" || a[0] == "-g" {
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
