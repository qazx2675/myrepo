package shell

import (
	"gosh/internal/rundir"
	"fmt"
	"gosh/internal/guide"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func isRoot() bool { return os.Geteuid() == 0 }

// help 는 F2 / help 의 "도구 도움말" 화면이다 (<GOSH_HOME>/etc/help.txt 의 도구 구역 + 안내).
func (s *Session) help() string {
	return strings.ReplaceAll(guide.Text(s.cfg.Home, s.cfg.HistPath, true), "\n", "\r\n")
}

// showHelp 는 F2: 입력 중인 내용은 그대로 두고 치트시트를 보여 준다.
func (s *Session) showHelp() {
	saved := append([]rune(nil), s.buf.r...)
	cur := s.buf.cur
	s.finishLine()
	s.out.WriteString(s.help())
	s.redrawPrompt()
	s.buf.r = saved
	s.buf.cur = cur
	s.render()
}

// builtin 은 gosh 가 직접 처리하는 명령이면 처리하고 true.
func (s *Session) builtin(line string) bool {
	if line == "" || strings.ContainsAny(line, "|><;&`") {
		return false
	}
	f := strings.Fields(line)
	switch f[0] {
	case "help", "gosh-help", "?":
		if len(f) == 1 {
			s.out.WriteString(s.help())
			return true
		}
	case "hl":
		s.hlCommand(quotedFields(line)[1:]) // a\ b 는 한 이름이다
		return true
	case "ghist":
		s.ghist(f[1:])
		return true
	case "save", "resume":
		if !s.ownCmd(f[0]) {
			return false
		}
		if f[0] == "save" {
			s.asked = s.saveCommand(f[1:], len(s.queue) == 0 && s.pending == "" && s.promptOK)
		} else {
			s.asked = s.resumeCommand(f[1:])
		}
		return true
	}
	return false
}

// ghist 는 지난 명령 검색 화면을 연다(낱말을 주면 미리 넣음). -l 은 화면 없이 목록만 낸다.
// 화면은 새 프롬프트를 그린 뒤에 열어야 하므로 여기서는 요청만 남긴다 (openRequestedSearch).
func (s *Session) ghist(args []string) {
	if len(args) > 0 && args[0] == "-l" {
		s.ghistList(strings.Join(args[1:], " "))
		return
	}
	pat := strings.Join(args, " ")
	// 붙여넣은 다음 줄이 남아 있거나(화면에 흘러듦), 프롬프트를 못 잡아 화면을 열 수 없으면 목록만 낸다
	if len(s.queue) > 0 || s.pending != "" || !s.promptOK {
		s.ghistList(pat)
		return
	}
	s.searchReq = &pat
}

func (s *Session) ghistList(pat string) {
	var list []string
	for _, e := range s.hist.Entries {
		if pat == "" || strings.Contains(e, pat) {
			list = append(list, e)
		}
	}
	if len(list) > 40 {
		list = list[len(list)-40:]
	}
	for i, e := range list {
		fmt.Fprintf(&s.out, "\x1b[2m%4d\x1b[0m  %s\r\n", i+1, e)
	}
	if len(list) == 0 {
		s.out.WriteString("\x1b[2m(기록 없음)\x1b[0m\r\n")
	}
	fmt.Fprintf(&s.out, "\x1b[2m기록 파일: %s\x1b[0m\r\n", s.cfg.HistPath)
}

// RuntimeFile 은 이 gosh 세션의 파일 경로이다 (<GOSH_HOME>/run/<서버이름>, 못 쓰면 /tmp).
func RuntimeFile(kind string) string { return runtimeIn(rundir.Dir(), kind, strconv.Itoa(os.Getpid())) }

// ClientRuntimeFile 은 gosh 안에서 실행된 도구(hl 등)가 부모 gosh 의 파일을 가리킬 때 쓴다.
func ClientRuntimeFile(kind string) string {
	pid := os.Getenv("GOSH_PID")
	if pid == "" {
		pid = strconv.Itoa(os.Getppid())
	}
	return runtimeIn(rundir.ClientDir(), kind, pid)
}

// runtimeIn 은 <dir>/gosh_<종류>_<uid>_<gosh pid> 경로를 만든다.
func runtimeIn(dir, kind, pid string) string {
	return filepath.Join(dir, "gosh_"+kind+"_"+strconv.Itoa(os.Getuid())+"_"+pid)
}

// readRuntime 은 이 세션 앞으로 온 파일을 읽고 지운다. 예전 판 도구(cmdpick·mn)는 /tmp 에 적으므로 거기도 본다.
func readRuntime(kind string) ([]byte, bool) {
	b, ok := readSideFile(RuntimeFile(kind))
	if !ok && rundir.Current() != "" {
		b, ok = readSideFile(runtimeIn(os.TempDir(), kind, strconv.Itoa(os.Getpid())))
	}
	return b, ok
}

// checkSideFiles 는 mn(cd 파일)·hl(제어 파일)이 남긴 요청을 처리한다. 숨은 명령을 보냈으면 true.
func (s *Session) checkSideFiles() bool {
	s.hlSideFile()
	if s.saveSideFile() {
		return true
	}
	b, ok := readRuntime("cd")
	if !ok {
		return false
	}
	dest := strings.TrimSpace(string(b))
	if i := strings.Index(dest, "\n"); i >= 0 {
		dest = dest[:i]
	}
	if strings.HasPrefix(dest, "cd ") {
		dest = strings.TrimSpace(dest[3:])
		dest = strings.Trim(dest, `"'`)
	}
	if dest == "" {
		return false
	}
	if hasCtl(dest) {
		s.out.WriteString("\x1b[33m[mn] 제어문자가 든 경로라 이동하지 않습니다: " + showCtl(dest) + "\x1b[0m\r\n")
		return false
	}
	if fi, err := os.Stat(dest); err != nil || !fi.IsDir() {
		s.out.WriteString("\x1b[33m[mn] 폴더가 없습니다: " + dest + "\x1b[0m\r\n")
		return false
	}
	s.out.WriteString("\r\x1b[K\x1b[2m[mn] → " + dest + "\x1b[0m\r\n")
	esc := strings.ReplaceAll(dest, "'", `'\''`)
	esc = strings.ReplaceAll(esc, "!", `\!`)
	s.sendHidden("cd '" + esc + "'")
	return true
}

// pickSideFile 은 cmdpick 이 고른 명령(gosh_pick_<uid>_<gosh pid>)을 다음 프롬프트의 입력줄에 넣는다.
// 실행하지 않는다 (사용자가 Enter). 첫 줄은 커서 위치(front|end), 둘째 줄이 명령이다.
// 다른 사용자가 만든 파일·링크는 읽지 않는다.
func (s *Session) pickSideFile() {
	b, ok := readRuntime("pick")
	if !ok {
		return
	}
	lines := strings.SplitN(strings.ReplaceAll(string(b), "\r", ""), "\n", 3)
	if len(lines) < 2 {
		return
	}
	cmd := strings.TrimRight(lines[1], " \t")
	if strings.TrimSpace(cmd) == "" || hasCtl(cmd) {
		return
	}
	if s.pending != "" { // 실행 중에 친 글자가 있으면 그 뒤가 아니라 cmdpick 명령만
		s.pending = ""
	}
	s.pending, s.pendFront = cmd, lines[0] == "front"
}
