package shell

import (
	"fmt"
	"gosh/internal/guide"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func isRoot() bool { return os.Geteuid() == 0 }

// help 는 F2 / help 의 "경로 및 도움말" 화면이다 (<GOSH_HOME>/etc/help.txt + toolhub 경로 목록).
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
		s.hlCommand(f[1:])
		return true
	case "ghist":
		s.ghist(f[1:])
		return true
	}
	return false
}

func (s *Session) ghist(args []string) {
	pat := strings.Join(args, " ")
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

// RuntimeFile 은 이 gosh 세션의 호스트 로컬 /tmp 파일 경로이다 (NFS 를 쓰지 않음).
func RuntimeFile(kind string) string { return RuntimeFileFor(kind, strconv.Itoa(os.Getpid())) }

// ClientRuntimeFile 은 gosh 안에서 실행된 도구(hl 등)가 부모 gosh 의 파일을 가리킬 때 쓴다.
func ClientRuntimeFile(kind string) string {
	pid := os.Getenv("GOSH_PID")
	if pid == "" {
		pid = strconv.Itoa(os.Getppid())
	}
	return RuntimeFileFor(kind, pid)
}

// RuntimeFileFor 는 /tmp/gosh_<종류>_<uid>_<gosh pid> 경로를 만든다.
func RuntimeFileFor(kind, pid string) string {
	return filepath.Join(os.TempDir(), "gosh_"+kind+"_"+strconv.Itoa(os.Getuid())+"_"+pid)
}

// checkSideFiles 는 mn(cd 파일)·hl(제어 파일)이 남긴 요청을 처리한다. 숨은 명령을 보냈으면 true.
func (s *Session) checkSideFiles() bool {
	s.hlSideFile()
	cdf := RuntimeFile("cd")
	b, err := os.ReadFile(cdf)
	if err != nil {
		return false
	}
	os.Remove(cdf)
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

// pickSideFile 은 cmdpick 이 고른 명령(/tmp/gosh_pick_<uid>_<gosh pid>)을 다음 프롬프트의 입력줄에 넣는다.
// 실행하지 않는다 (사용자가 Enter). 첫 줄은 커서 위치(front|end), 둘째 줄이 명령이다.
// 다른 사용자가 만든 파일·링크는 읽지 않는다.
func (s *Session) pickSideFile() {
	p := RuntimeFile("pick")
	fi, err := os.Lstat(p)
	if err != nil {
		return
	}
	defer os.Remove(p)
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.Mode().IsRegular() || !ok || int(st.Uid) != os.Getuid() || fi.Size() > 64*1024 {
		return
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	lines := strings.SplitN(strings.ReplaceAll(string(b), "\r", ""), "\n", 3)
	if len(lines) < 2 {
		return
	}
	cmd := strings.TrimRight(lines[1], " \t")
	if strings.TrimSpace(cmd) == "" || strings.ContainsAny(cmd, "\x00\x1b") {
		return
	}
	if s.pending != "" { // 실행 중에 친 글자가 있으면 그 뒤가 아니라 cmdpick 명령만
		s.pending = ""
	}
	s.pending, s.pendFront = cmd, lines[0] == "front"
}
