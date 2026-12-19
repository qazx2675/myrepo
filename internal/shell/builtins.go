package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gosh/internal/hl"
)

// HelpText 는 F2 / help 치트시트이다.
const HelpText = `\x1b[1;36mgosh 단축키 · 명령\x1b[0m  (F2 또는 help)
\x1b[1m입력 편집\x1b[0m
  → / Tab / End      회색 고스트 제안 받기 (Alt+F 또는 Ctrl+→ 는 한 단어만)
  Tab                명령·파일·폴더·호스트 이름 완성 (여러 개면 목록)
  Ctrl+R             기록 퍼지 검색 (↑↓ 선택 · Enter 넣기 · ESC 취소)
  ↑ / ↓              지금 입력한 앞부분으로 시작하는 기록만 탐색
  Ctrl+A / Ctrl+E    줄 처음 / 끝          Ctrl+← / Ctrl+→  단어 이동
  Ctrl+W / U / K     단어 / 앞쪽 / 뒤쪽 지우기   Ctrl+Y  지운 내용 붙이기
  Alt+.              이전 명령의 마지막 인자    Ctrl+L  화면 지우기
  Ctrl+C             입력 취소               Ctrl+D  (빈 줄) gosh 종료
  공백으로 시작한 명령은 기록에 남지 않습니다
\x1b[1m한영\x1b[0m
  Ctrl+Space / F9    한영 전환 (두벌식)      ESC  영문으로 (Vim 에서도)
  시스템 입력기(ibus/fcitx) 한글이 들어오면 자동으로 [IME:SYS]
\x1b[1m강조 hl\x1b[0m
  hl 이름 ...        강조 추가     hl  목록     hl -d 이름  해제     hl -c  전체 해제
  명령 | hl 단어     파이프 출력에서만 강조 (파일로 > 저장하면 색 없음)
\x1b[1mbash 습관\x1b[0m
  export K=V → setenv, unset K → unsetenv, K=V → set
  $(..) · 2>&1 · for/if/while · ${V:-기본} 등은 자동으로 bash 로 실행
  :b 명령  bash 로 강제        :c 명령  변환 없이 csh 로
\x1b[1m도구\x1b[0m
  ipinfo 호스트...  |  ipinfo -w hosts.txt  |  ipinfo -mac -w hosts.txt
  unzi 파일... [-C 폴더] [-l 목록] [-o 덮어쓰기]
  gossh · goscp · mn · mnc (번들, 시스템 설치본 우선)   ghist [단어]  gosh 기록 보기
\x1b[1mVim\x1b[0m (gosh 안에서 실행한 vim)
  F1 치트시트   \v 세로 펴기   \h 가로 합치기   \t 표 맞춤   (vimdiff 에서는 정렬 차단)
root 의 위험 명령(rm -rf /, dd of=/dev/sd*, mkfs …)은 yes 를 입력해야 실행됩니다
exit 로 원래 csh 에 돌아갑니다
`

func isRoot() bool { return os.Geteuid() == 0 }

func help() string {
	return strings.ReplaceAll(strings.ReplaceAll(HelpText, `\x1b`, "\x1b"), "\n", "\r\n")
}

// showHelp 는 F2: 입력 중인 내용은 그대로 두고 치트시트를 보여 준다.
func (s *Session) showHelp() {
	saved := append([]rune(nil), s.buf.r...)
	cur := s.buf.cur
	s.finishLine()
	s.out.WriteString(help())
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
			s.out.WriteString(help())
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

func (s *Session) hlCommand(args []string) {
	words := s.hlf.Words()
	switch {
	case len(args) == 0:
	case args[0] == "-c":
		words = nil
	case args[0] == "-d":
		for _, d := range args[1:] {
			for i, w := range words {
				if w == d {
					words = append(words[:i], words[i+1:]...)
					break
				}
			}
		}
	case args[0] == "-h" || args[0] == "--help":
		s.out.WriteString("사용법: hl 이름...  추가 | hl  목록 | hl -d 이름  해제 | hl -c  전체 해제\r\n")
		return
	default:
		for _, a := range args {
			dup := false
			for _, w := range words {
				dup = dup || w == a
			}
			if !dup {
				words = append(words, a)
			}
		}
	}
	s.setHL(words)
	if len(words) == 0 {
		s.out.WriteString("\x1b[2mhl: 강조 없음\x1b[0m\r\n")
		return
	}
	var b strings.Builder
	b.WriteString("hl: ")
	for i, w := range words {
		b.WriteString(hl.Color(i) + w + "\x1b[0m ")
	}
	s.out.WriteString(b.String() + "\r\n")
}

func (s *Session) setHL(words []string) {
	s.hlf.SetWords(words)
	s.needStatus = true
	// 다른 프로세스(hl 심링크)가 현재 목록을 볼 수 있게 남긴다
	p := RuntimeFile("hlstate")
	if len(words) == 0 {
		os.Remove(p)
		return
	}
	os.WriteFile(p, []byte(strings.Join(words, "\n")+"\n"), 0600)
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
	if b, err := os.ReadFile(RuntimeFile("hl")); err == nil {
		os.Remove(RuntimeFile("hl"))
		words := s.hlf.Words()
		for _, ln := range strings.Split(string(b), "\n") {
			f := strings.Fields(ln)
			if len(f) == 0 {
				continue
			}
			switch f[0] {
			case "clear":
				words = nil
			case "del":
				for _, d := range f[1:] {
					for i, w := range words {
						if w == d {
							words = append(words[:i], words[i+1:]...)
							break
						}
					}
				}
			case "add":
				for _, a := range f[1:] {
					dup := false
					for _, w := range words {
						dup = dup || w == a
					}
					if !dup {
						words = append(words, a)
					}
				}
			}
		}
		s.setHL(words)
	}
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
