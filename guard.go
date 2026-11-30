package main

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	defaultConcurrency = 200
	autofsSafeCap      = 200

	sizeTierSmallMax  = 1 << 20         // 1MB
	sizeTierMediumMax = 50 << 20        // 50MB
	sizeTierLargeMax  = 500 << 20       // 500MB
	capTierSmall      = 200             // < 1MB
	capTierMedium     = 50              // 1MB ~ <50MB
	capTierLarge      = 10              // 50MB ~ <500MB
	capTierHuge       = 3               // >= 500MB
)

var autofsUserPathRegex = regexp.MustCompile(`(^|[\s"']|/)/user(/|$)`)

// calcEffectiveConcurrency는 총 전송 용량과 로컬 /user/ 경로 여부를 바탕으로
// 안전한 동시 접속 수를 결정한다. -cf > 0 이면 모든 자동 제한을 무시한다.
func calcEffectiveConcurrency(requested, force int, totalBytes int64, localSources []string) (effective int, notice string) {
	if force > 0 {
		return force, ""
	}
	if requested <= 0 {
		requested = defaultConcurrency
	}

	var capLimit int
	var tierLabel string
	switch {
	case totalBytes < sizeTierSmallMax:
		capLimit = capTierSmall
		tierLabel = "1MB 미만"
	case totalBytes < sizeTierMediumMax:
		capLimit = capTierMedium
		tierLabel = "1MB~50MB 미만"
	case totalBytes < sizeTierLargeMax:
		capLimit = capTierLarge
		tierLabel = "50MB~500MB 미만"
	default:
		capLimit = capTierHuge
		tierLabel = "500MB 이상 대용량"
	}

	hasLocalAutofs := false
	for _, src := range localSources {
		slashed := filepath.ToSlash(src)
		if strings.HasPrefix(slashed, "/user/") || slashed == "/user" {
			hasLocalAutofs = true
			break
		}
	}
	if hasLocalAutofs && capLimit > autofsSafeCap {
		capLimit = autofsSafeCap
	}

	if requested > capLimit {
		effective = capLimit
		if hasLocalAutofs && totalBytes < sizeTierSmallMax {
			notice = fmt.Sprintf("[안전장치] 로컬 원본에 \"/user/\" 경로가 감지되어 동시 전송 수를 %d대로 제한합니다. (원래 지정값: -c %d, 강제 지정: -cf <숫자>)", effective, requested)
		} else {
			notice = fmt.Sprintf("[안전장치] 전송 용량(%s, %s)에 따라 동시 전송 수를 %d대로 자동 제한합니다. (원래 지정값: -c %d, 강제 지정: -cf <숫자>)", formatBytes(totalBytes), tierLabel, effective, requested)
		}
		return effective, notice
	}
	return requested, ""
}

func formatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2fGB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.2fMB", float64(b)/float64(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(b)/float64(1<<10))
	default:
		return fmt.Sprintf("%dB", b)
	}
}

// isDangerousRemotePath는 덮어쓸 경우 시스템 장애를 유발하는 치명 경로인지 판정한다.
func isDangerousRemotePath(remotePath string) bool {
	if remotePath == "" || remotePath == "." || strings.HasPrefix(remotePath, "~") {
		return false
	}
	p := path.Clean(strings.ReplaceAll(remotePath, "\\", "/"))
	if p == "/" {
		return true
	}

	exactCritical := map[string]bool{
		"/etc":                 true,
		"/etc/passwd":          true,
		"/etc/shadow":          true,
		"/etc/group":           true,
		"/etc/gshadow":         true,
		"/etc/sudoers":         true,
		"/etc/fstab":           true,
		"/etc/ssh/sshd_config": true,
		"/etc/hosts":           false,
		"/boot":                true,
		"/dev":                 true,
		"/proc":                true,
		"/sys":                 true,
		"/bin":                 true,
		"/sbin":                true,
		"/usr/bin":             true,
		"/usr/sbin":            true,
		"/lib":                 true,
		"/lib64":               true,
	}
	if critical, ok := exactCritical[p]; ok && critical {
		return true
	}

	prefixCritical := []string{"/boot/", "/dev/", "/proc/", "/sys/", "/etc/sudoers.d/"}
	for _, pref := range prefixCritical {
		if strings.HasPrefix(p, pref) {
			return true
		}
	}
	return false
}

// printDangerBlocked는 치명 경로 덮어쓰기 시 -dnlgjawkrdjqghkrdls 없이 실행했을 때의 차단 안내를 출력한다.
func printDangerBlocked(remoteDest string) {
	fmt.Fprintln(os.Stderr, colorize(colorRed, "================================================================"))
	fmt.Fprintln(os.Stderr, colorize(colorRed, " [경고] 시스템 치명 경로 덮어쓰기가 감지되었습니다!"))
	fmt.Fprintln(os.Stderr, colorize(colorRed, "================================================================"))
	fmt.Fprintf(os.Stderr, " 대상 원격 경로 : %s\n", remoteDest)
	fmt.Fprintln(os.Stderr, " 실행을 원하신다면 '-dnlgjawkrdjqghkrdls' 옵션을 추가하세요.")
}

// confirmDangerHosts는 치명 경로 복사 시 -dnlgjawkrdjqghkrdls 승인 확인(호스트 재입력 대조 + y/N)을 수행한다.
// 반환값: -1 = 승인(진행), 0/1 = 종료 코드.
func confirmDangerHosts(hosts []string, remotePath string) int {
	fmt.Fprintln(os.Stderr, "\n================================================================")
	fmt.Fprintf(os.Stderr, " [주의] 위험 경로 덮어쓰기 승인 옵션이 활성화되었습니다.\n")
	fmt.Fprintf(os.Stderr, " 대상 경로 : %s\n", remotePath)
	fmt.Fprintf(os.Stderr, " 대상 호스트 (총 %d대):\n", len(hosts))
	fmt.Fprintln(os.Stderr, "================================================================")
	for _, h := range hosts {
		fmt.Fprintf(os.Stderr, " - %s\n", h)
	}
	fmt.Fprintln(os.Stderr, "================================================================")
	fmt.Fprintln(os.Stderr, " 대상 호스트를 직접 다시 입력한 뒤, 빈 줄(Enter)로 끝내세요.")
	fmt.Fprintln(os.Stderr, " (공백·쉼표·줄바꿈·| 구분, 범위식 node[01-05] 지원, Ctrl+C 로 취소)")

	var lines []string
	if ttyLines, ok := readConfirmTTY(); ok {
		lines = ttyLines
	} else {
		lines = readConfirmLines(stdinReader)
	}
	inputHosts := parseConfirmHosts(lines)
	if len(inputHosts) == 0 {
		fmt.Fprintln(os.Stderr, "대상 호스트가 입력되지 않아 작업을 취소합니다.")
		return 1
	}
	onlyInput, onlyTarget := diffHostSets(hosts, inputHosts)
	if len(onlyInput) > 0 || len(onlyTarget) > 0 {
		fmt.Fprintln(os.Stderr, colorize(colorRed, "입력한 호스트 목록이 대상과 일치하지 않습니다."))
		if len(onlyInput) > 0 {
			fmt.Fprintf(os.Stderr, "  입력에만 있음 (%d대): %s\n", len(onlyInput), strings.Join(compressHosts(onlyInput), ","))
		}
		if len(onlyTarget) > 0 {
			fmt.Fprintf(os.Stderr, "  대상에만 있음 (%d대): %s\n", len(onlyTarget), strings.Join(compressHosts(onlyTarget), ","))
		}
		fmt.Fprintln(os.Stderr, "작업이 취소되었습니다.")
		return 1
	}
	fmt.Fprintf(os.Stderr, "입력한 %d대가 대상과 일치합니다.\n", len(inputHosts))
	fmt.Fprint(os.Stderr, "정말로 위 서버들에 위험 경로 덮어쓰기를 진행하시겠습니까? (y/N): ")

	response, _ := stdinReader.ReadString('\n')
	response = strings.ToLower(strings.TrimSpace(response))
	if response != "y" && response != "yes" {
		fmt.Fprintln(os.Stderr, "작업이 취소되었습니다.")
		return 0
	}
	fmt.Fprintln(os.Stderr, "\n승인되었습니다. 작업을 시작합니다...")
	return -1
}

// confirmDangerSingle는 단일 scp 모드에서 치명 경로 승인 여부를 확인한다.
func confirmDangerSingle(host, remotePath string) int {
	fmt.Fprintln(os.Stderr, "\n================================================================")
	fmt.Fprintf(os.Stderr, " [주의] 위험 경로 덮어쓰기 경고: %s:%s\n", host, remotePath)
	fmt.Fprintln(os.Stderr, "================================================================")
	fmt.Fprint(os.Stderr, "정말로 해당 경로에 덮어쓰기를 진행하시겠습니까? (y/N): ")

	response, _ := stdinReader.ReadString('\n')
	response = strings.ToLower(strings.TrimSpace(response))
	if response != "y" && response != "yes" {
		fmt.Fprintln(os.Stderr, "작업이 취소되었습니다.")
		return 0
	}
	return -1
}

func parseConfirmHosts(lines []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		for _, tok := range strings.FieldsFunc(line, func(r rune) bool {
			return r == ',' || r == '|' || unicode.IsSpace(r)
		}) {
			for _, h := range expandHostLine(tok) {
				if !seen[h] {
					seen[h] = true
					out = append(out, h)
				}
			}
		}
	}
	return out
}

func diffHostSets(target, input []string) (onlyInput, onlyTarget []string) {
	t := map[string]bool{}
	for _, h := range target {
		t[h] = true
	}
	in := map[string]bool{}
	for _, h := range input {
		in[h] = true
		if !t[h] {
			onlyInput = append(onlyInput, h)
		}
	}
	for _, h := range target {
		if !in[h] {
			onlyTarget = append(onlyTarget, h)
		}
	}
	return
}

func readConfirmLines(r *bufio.Reader) []string {
	var lines []string
	for {
		s, err := r.ReadString('\n')
		if strings.TrimSpace(s) == "" {
			break
		}
		lines = append(lines, s)
		if err != nil {
			break
		}
	}
	return lines
}

type confirmLineEditor struct {
	lines   []string
	cur     []byte
	lastCR  bool
	esc     int
	escArg  []byte
	inPaste bool
}

const (
	confirmNone  = iota
	confirmBlank
	confirmEOF
	confirmIntr
)

func (e *confirmLineEditor) feed(b byte) (echo string, ev int) {
	cr := e.lastCR
	e.lastCR = false
	switch e.esc {
	case 1:
		if b == '[' || b == 'O' {
			e.esc = 2
			e.escArg = e.escArg[:0]
			return "", confirmNone
		}
		e.esc = 0
	case 2:
		if b >= 0x40 && b <= 0x7e {
			e.esc = 0
			if b == '~' {
				switch string(e.escArg) {
				case "200":
					e.inPaste = true
				case "201":
					e.inPaste = false
				}
			}
		} else if len(e.escArg) < 16 {
			e.escArg = append(e.escArg, b)
		}
		return "", confirmNone
	}
	switch {
	case b == '\r' || b == '\n':
		if b == '\n' && cr {
			return "", confirmNone
		}
		e.lastCR = b == '\r'
		line := string(e.cur)
		e.cur = e.cur[:0]
		if strings.TrimSpace(line) != "" {
			e.lines = append(e.lines, line)
			return "\n", confirmNone
		}
		if e.inPaste {
			return "\n", confirmNone
		}
		return "\n", confirmBlank
	case b == 0x03 || b == 0x1c:
		return "", confirmIntr
	case b == 0x7f || b == 0x08:
		if len(e.cur) == 0 {
			return "", confirmNone
		}
		_, n := utf8.DecodeLastRune(e.cur)
		e.cur = e.cur[:len(e.cur)-n]
		return "\b \b", confirmNone
	case b == 0x15:
		echo = strings.Repeat("\b \b", utf8.RuneCount(e.cur))
		e.cur = e.cur[:0]
		return echo, confirmNone
	case b == 0x04:
		if len(e.cur) == 0 {
			return "", confirmEOF
		}
		return "", confirmNone
	case b == 0x1b:
		e.esc = 1
		return "", confirmNone
	case b == '\t' || b >= 0x20:
		e.cur = append(e.cur, b)
		return string([]byte{b}), confirmNone
	}
	return "", confirmNone
}

func (e *confirmLineEditor) finish() []string {
	if strings.TrimSpace(string(e.cur)) != "" {
		e.lines = append(e.lines, string(e.cur))
		e.cur = e.cur[:0]
	}
	return e.lines
}
