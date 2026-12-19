// danger.go - decides if a command can stop a server, destroy data or cut the network.
// The rules of isDangerousCommand are a copy of gossh danger.go. Keep them the same.
package main

import (
	"regexp"
	"strings"
)

// ★ 기존 위험어 7개는 예전 동작 그대로 "소문자 부분일치"로 유지한다(호스트명·인자에 섞여도 거부하는 보수적 규칙).
var legacyDangerWords = []string{"reboot", "poweroff", "shutdown", "halt", "init 0", "init 6", "ddc"}

// ★ 새 위험어는 "독립된 명령"일 때만 감지한다. 단어 경계만 보면 `cat parted.log` 의 parted 같은 인자도 걸리므로
// "명령 위치"에 올 때만 명령으로 본다.
//
//	명령 위치 = 문자열/줄 시작, 또는 ; | & ( { ` ' " $( 바로 뒤(공백 허용).
//	           그 앞에 sudo/xargs/exec/nohup/time/env/nice/command 래퍼(와 그 옵션), VAR=값 접두가 있어도 된다.
//	           경로가 붙은 형태(/usr/sbin/mkfs.xfs)도 명령으로 본다.
//	끝 경계   = 문자열 끝, 또는 공백 ; | & ( ) ` ' "
//
// 따라서 `departed01`, base64 데이터 속 글자, `cat parted.log`, `echo mkfs` 는 위험으로 보지 않는다.
// (알려진 한계: `sudo -u root wipefs` 처럼 래퍼 옵션이 값을 받는 형태, `ssh host mkfs` 처럼 다른 명령의 인자로
//
//	넘기는 형태는 놓칠 수 있다. 오탐을 줄이려는 의도적 선택.)
const (
	dgCmdStart = "(?:^|[;|&(`'\"{\\n]|\\$\\()\\s*" +
		"(?:(?:\\w+=\\S*\\s+)|(?:(?:sudo|xargs|exec|nohup|time|env|nice|command)\\s+(?:-\\S+\\s+)*))*" +
		"(?:[^\\s;|&()`'\"]*/)?"
	dgEnd = "(?:$|[\\s;|&()`'\"])"
	// 같은 명령 안(구분자 ; | & 줄바꿈 전)에서 인자를 건너뛰는 조각
	dgArgs = "(?:[^;|&\\n]*\\s)?"
)

var dangerPatterns = []*regexp.Regexp{
	// A 즉시 재시작·정지
	regexp.MustCompile(dgCmdStart + `kexec` + dgEnd),
	regexp.MustCompile(dgCmdStart + `systemctl\s+(?:-\S+\s+)*(?:kexec|rescue|emergency)` + dgEnd),
	regexp.MustCompile(dgCmdStart + `systemctl\s+(?:-\S+\s+)*isolate\s+(?:rescue|emergency)(?:\.target)?` + dgEnd),
	regexp.MustCompile(dgCmdStart + `(?:tel)?init\s+1` + dgEnd),
	regexp.MustCompile(dgCmdStart + `ipmitool\s+` + dgArgs + `power\s+(?:off|reset|cycle)` + dgEnd),
	regexp.MustCompile(`(?:^|[\s;|&()` + "`" + `'"])(?:\S*/)?sysrq-trigger` + dgEnd),
	// B 디스크·데이터 파괴
	regexp.MustCompile(dgCmdStart + `mkfs(?:\.[a-z0-9]+)?` + dgEnd),
	regexp.MustCompile(dgCmdStart + `dd\s+` + dgArgs + `of=/dev/`),
	regexp.MustCompile(dgCmdStart + `(?:wipefs|fdisk|parted|sgdisk|shred|lvremove|vgremove|pvremove)` + dgEnd),
	// rm -rf / : 루트 자체(/ 또는 /*)일 때만. /tmp/x 같은 하위 경로는 제외. 재귀 옵션(-r/-R/--recursive)이 있어야 한다.
	regexp.MustCompile(dgCmdStart + `rm\s+(?:-\S+\s+)*?(?:-[a-z]*r[a-z]*|--recursive)\s+(?:-\S+\s+)*/\*?` + dgEnd),
	// C 접속 끊김
	regexp.MustCompile(dgCmdStart + `ifdown` + dgEnd),
	regexp.MustCompile(dgCmdStart + `nmcli\s+` + dgArgs + `down` + dgEnd),
	regexp.MustCompile(dgCmdStart + `ip\s+(?:-\S+\s+)*link\s+set\s+` + dgArgs + `down` + dgEnd),
	regexp.MustCompile(dgCmdStart + `systemctl\s+(?:-\S+\s+)*stop\s+(?:\S+\s+)*?(?:sshd|network|networkmanager)(?:\.service)?` + dgEnd),
}

// isDangerousCommand 는 명령어가 위험 작업(종료·재부팅·디스크 파괴·접속 끊김 등)인지 판정한다.
func isDangerousCommand(cmd string) bool {
	lower := strings.ToLower(cmd)
	for _, w := range legacyDangerWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	for _, re := range dangerPatterns {
		if re.MatchString(lower) {
			return true
		}
	}
	return false
}

// shellWord is a keyword before a command. The gossh rules do not know it, so "then mkfs" needs this.
var shellWord = regexp.MustCompile(`(^|[\s;'"(])(then|do|else|if|elif|while|until|!)\s`)

// dangerous checks all parts of a run: the full text and the commands inside it.
func dangerous(texts ...string) bool {
	for _, s := range texts {
		if isDangerousCommand(s) || isDangerousCommand(shellWord.ReplaceAllString(s, "$1; ")) {
			return true
		}
	}
	return false
}
