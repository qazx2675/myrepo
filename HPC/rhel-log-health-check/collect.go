package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Section은 순서가 보존된 출력 섹션이다.
type Section struct {
	Name  string
	Lines []string
}

// runCmd는 per_host 모드에서 Runner 템플릿({host},{cmd} 치환)으로 원격 명령을 실행한다.
func runCmd(cfg *Config, host, cmd string) (string, error) {
	args := make([]string, 0, len(cfg.Runner))
	for _, a := range cfg.Runner {
		a = strings.ReplaceAll(a, "{host}", host)
		a = strings.ReplaceAll(a, "{cmd}", bashWrap(cmd))
		args = append(args, a)
	}
	if len(args) == 0 {
		return "", fmt.Errorf("runner가 비어 있습니다")
	}
	return execWithTimeout(cfg.TimeoutSec, args[0], args[1:]...)
}

func execWithTimeout(timeoutSec int, name string, args ...string) (string, error) {
	to := timeoutSec
	if to <= 0 {
		to = 120
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(to)*time.Second)
	defer cancel()

	c := exec.CommandContext(ctx, name, args...)
	var out, errb bytes.Buffer
	c.Stdout = &out
	c.Stderr = &errb
	err := c.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return out.String(), fmt.Errorf("타임아웃(%ds)", to)
	}
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("%s", msg)
	}
	return out.String(), nil
}

// runGosshBatch는 호스트가 많을 때 BatchSize 단위로 분할해 runGosshChunk를 실행한다.
func runGosshBatch(cfg *Config, opt Options, hosts []string, cmd string) (map[string]string, map[string]error, error) {
	gosshBin, err := resolveGosshBin(cfg, opt)
	if err != nil {
		return nil, nil, err
	}
	batchSize := opt.BatchSize
	if batchSize <= 0 || len(hosts) <= batchSize {
		return runGosshChunk(cfg, gosshBin, hosts, cmd)
	}

	allOut := make(map[string]string, len(hosts))
	allErr := make(map[string]error, len(hosts))
	totalChunks := (len(hosts) + batchSize - 1) / batchSize
	for i := 0; i < len(hosts); i += batchSize {
		end := i + batchSize
		if end > len(hosts) {
			end = len(hosts)
		}
		chunkIdx := i/batchSize + 1
		fmt.Fprintln(os.Stderr, progressLine("  배치 실행 [%d/%d] (%d~%d/%d대)...", chunkIdx, totalChunks, i+1, end, len(hosts)))
		hOut, hErr, cErr := runGosshChunk(cfg, gosshBin, hosts[i:end], cmd)
		if cErr != nil {
			for _, h := range hosts[i:end] {
				allErr[h] = cErr
			}
			continue
		}
		for _, h := range hosts[i:end] {
			allOut[h] = hOut[h]
			if hErr[h] != nil {
				allErr[h] = hErr[h]
			}
		}
	}
	return allOut, allErr, nil
}

// buildGosshArgs는 gossh 실행 인자 순서를 올바르게 조립한다 (GosshArgs는 항상 -script 앞에 배치).
func buildGosshArgs(hostsFile string, extraArgs []string, cmd string) []string {
	args := []string{"-w", hostsFile}
	args = append(args, extraArgs...)
	args = append(args, "-script", cmd)
	return args
}

func runGosshChunk(cfg *Config, gosshBin string, hosts []string, cmd string) (map[string]string, map[string]error, error) {
	tmpDir, err := os.MkdirTemp("", "rhel-hc-*")
	if err != nil {
		return nil, nil, fmt.Errorf("임시 디렉터리 생성 실패: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	hostsFile := filepath.Join(tmpDir, "hosts.txt")
	if err := os.WriteFile(hostsFile, []byte(strings.Join(hosts, "\n")+"\n"), 0600); err != nil {
		return nil, nil, fmt.Errorf("임시 호스트 파일 작성 실패: %w", err)
	}

	args := buildGosshArgs(hostsFile, cfg.GosshArgs, bashWrap(cmd))
	out, runErr := execWithTimeout(cfg.TimeoutSec, gosshBin, args...)
	hostOut, hostErr := parseGosshOutput(out, hosts)

	if runErr != nil {
		for _, h := range hosts {
			if hostErr[h] == nil && strings.TrimSpace(hostOut[h]) == "" {
				hostErr[h] = runErr
			}
		}
	}
	return hostOut, hostErr, nil
}

// parseGosshOutput은 "host: line" 형식(및 일부 구버전 gossh의 첫 줄만 prefix 붙는 블록)을 호스트별 문자열로 모은다.
func parseGosshOutput(out string, hosts []string) (map[string]string, map[string]error) {
	hostSet := make(map[string]bool, len(hosts))
	bufs := make(map[string]*strings.Builder, len(hosts))
	for _, h := range hosts {
		hostSet[h] = true
		bufs[h] = &strings.Builder{}
	}
	hostErr := map[string]error{}
	curHost := ""

	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "진행:") {
			curHost = ""
			continue
		}
		if idx := strings.Index(line, ": "); idx > 0 {
			h := strings.TrimSpace(line[:idx])
			if hostSet[h] {
				curHost = h
				bufs[h].WriteString(line[idx+2:])
				bufs[h].WriteByte('\n')
				continue
			}
		}
		if curHost != "" {
			bufs[curHost].WriteString(line)
			bufs[curHost].WriteByte('\n')
		}
	}

	res := make(map[string]string, len(hosts))
	for _, h := range hosts {
		res[h] = bufs[h].String()
	}
	return res, hostErr
}

// splitSectionsOrdered는 "===NAME===" 구분선으로 출력을 순서가 유지된 섹션 슬라이스로 나눈다.
func splitSectionsOrdered(out string) []Section {
	var secs []Section
	curIdx := -1
	for _, raw := range strings.Split(out, "\n") {
		t := strings.TrimRight(raw, "\r")
		s := strings.TrimSpace(t)
		if strings.HasPrefix(s, "===") && strings.HasSuffix(s, "===") && len(s) >= 6 {
			name := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "==="), "==="))
			secs = append(secs, Section{Name: name})
			curIdx = len(secs) - 1
			continue
		}
		if curIdx >= 0 {
			secs[curIdx].Lines = append(secs[curIdx].Lines, t)
		}
	}
	return secs
}

// splitSections는 "===NAME===" 구분선으로 출력을 섹션별 라인 맵으로 나눈다.
func splitSections(out string) map[string][]string {
	res := map[string][]string{}
	for _, s := range splitSectionsOrdered(out) {
		res[s.Name] = append(res[s.Name], s.Lines...)
	}
	return res
}

// parseNum은 "123:text" 형태에서 줄번호와 본문을 뽑는다.
func parseNum(s string) (int, string, bool) {
	i := strings.IndexByte(s, ':')
	if i <= 0 {
		return 0, "", false
	}
	n, err := strconv.Atoi(strings.TrimSpace(s[:i]))
	if err != nil {
		return 0, "", false
	}
	return n, s[i+1:], true
}

// subshell은 원격 스크립트를 ( ... )로 감싼다. 터미널에 실수로 붙여넣어도 exit가 현재 셸을 닫지 않고
// 변수 설정이 남지 않으며, 셸이 괄호가 닫힐 때까지 다 읽은 뒤 한 번에 실행한다.
// bashWrap은 bash 점검 스크립트를 원격 계정의 로그인 셸과 상관없이 bash로 실행하는 한 줄 명령으로 바꾼다.
// ssh·gossh는 원격 명령을 "로그인셸 -c 명령"으로 실행한다. 로그인 셸이 csh/tcsh면 bash 문법($( ), for, if [ ])이
// 전부 오류로 빠지고 echo 줄만 실행돼 설치일 '확인 불가'·재부팅 '-'가 된다.
// 스크립트를 printf %b용 이스케이프(\\, \n, 작은따옴표 \0047)로 한 줄에 담아 bash 표준입력으로 넘긴다.
// 이 형태(작은따옴표 한 덩어리와 파이프)는 sh·bash·ksh·csh·tcsh에서 똑같이 해석된다.
// 위험어 회피(reb[o]ot 등)는 스크립트 안에서 이미 끝났고, 글자 자체는 그대로 보이므로 gossh 위험어 검사도 그대로 적용된다.
func bashWrap(script string) string {
	var b strings.Builder
	b.WriteString("printf '%b' '")
	for _, r := range script {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\'':
			b.WriteString(`\0047`)
		case '!':
			// csh는 작은따옴표 안의 !도 히스토리로 볼 수 있다
			b.WriteString(`\0041`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString("' | bash")
	return b.String()
}

// 끝의 </dev/null: bashWrap으로 스크립트를 bash 표준입력으로 넘길 때, 안의 명령이 표준입력을 읽어
// 남은 스크립트를 먹지 않게 한다(bash는 ( ... ) 전체를 다 읽은 뒤 실행하므로 스크립트는 온전히 읽힌다).
func subshell(script string) string {
	return "(\n" + script + ") </dev/null\n"
}

// rotListCmd는 로테이션 로그 목록(최신 순)을 내는 명령이다. dateext(messages-YYYYMMDD[.gz])와
// 숫자형(messages.1, messages.2.gz) 둘 다 본다.
const rotListCmd = `ls -1t "${MSG}-"* "${MSG}".[0-9]* 2>/dev/null`

// remoteFuncs는 원격 스크립트가 함께 쓰는 셸 함수다(파일을 만들지 않고 읽기만 한다).
//
//	_cat  : 압축 여부에 맞춰 로그를 푼다.
//	_pick : 패턴에 맞는 줄을 고른다. grep -a 와 tr 은 전원 차단 때 로그에 끼는 NUL 바이트 때문이다
//	        (-a 가 없으면 grep 이 이진 파일로 보고 그 뒤를 모두 건너뛴다).
//	_slim : 같은 종류의 로그가 쏟아질 때 뒤의 다른 장애가 밀려나지 않게 줄인다.
//	        크리티컬 후보는 5000줄까지 그대로 보내고, 넘치면(경고는 처음부터) 종류별 일부와 줄인 개수만 보낸다.
//	        종류는 시각·16진수·4자리 이상 숫자를 뺀 문구로 나눈다(Xid 번호·DIMM·PCI 주소는 남음).
const remoteFuncs = `_cat() { case "$1" in *.gz) gzip -dc "$1" ;; *.xz) xz -dc "$1" ;; *.bz2) bzip2 -dc "$1" ;; *) cat "$1" ;; esac 2>/dev/null; }
_pick() { LC_ALL=C grep -a "$@" 2>/dev/null | LC_ALL=C tr -d '\000'; }
_slim() { _CRE="$_CRE" LC_ALL=C awk '
BEGIN { cre = tolower(ENVIRON["_CRE"]) }
{
  k = $0
  sub(/^[0-9]+:/, "", k)
  sub(/^[A-Z][a-z][a-z] +[0-9]+ +[0-9:]+ /, "", k)
  sub(/^[0-9-]+T[^ ]+ /, "", k)
  gsub(/\[ *[0-9]+\.[0-9]+\]/, "", k)
  gsub(/0x[0-9a-fA-F]+/, "", k)
  gsub(/[0-9][0-9][0-9][0-9]+/, "", k)
  if (!(k in isc)) {
    if (nk >= 4000) k = (tolower($0) ~ cre) ? "~c" : "~w"
    else nk++
    if (!(k in isc)) isc[k] = (tolower($0) ~ cre) ? 1 : 0
  }
  if (isc[k] && nc < 5000) { nc++; print; next }
  n[k]++
  if (n[k] == 1 || (n[k] <= (isc[k] ? 50 : 30) && extra < 3000)) { extra++; print; next }
  more[k]++
  last[k] = $0
}
END { for (k in more) print "@@MORE|" more[k] "|" last[k] }'; }
`

// parseLogLine은 _slim 출력 한 줄("줄번호:본문" 또는 "@@MORE|줄인 수|줄번호:본문")을 해석한다.
func parseLogLine(file, l string) (RawLogLine, bool) {
	extra := 0
	if strings.HasPrefix(l, "@@MORE|") {
		f := strings.SplitN(l, "|", 3)
		if len(f) != 3 {
			return RawLogLine{}, false
		}
		n, err := strconv.Atoi(f[1])
		if err != nil || n < 1 {
			return RawLogLine{}, false
		}
		extra, l = n-1, f[2]
	}
	n, txt, ok := parseNum(l)
	return RawLogLine{File: file, Line: n, Text: txt, Extra: extra}, ok
}

// buildLogCmd는 OS 버전·설치일·로그 이상(로테이션 포함)·dmesg·재부팅·날짜 검사를 한 번에 수집한다.
// RHEL 6~10 호환을 위해 POSIX sh 및 (dmesg -T || dmesg) 폴백을 사용한다.
func buildLogCmd(cfg *Config, opt Options) string {
	msg := cfg.MessagesPath
	var b strings.Builder
	b.WriteString(remoteFuncs)
	fmt.Fprintf(&b, "MSG=%s\n", shellQuote(msg))
	// 명령이 길면 csh·gossh 한도에 가까워지므로 긴 패턴은 한 번만 싣는다.
	fmt.Fprintf(&b, "_CRE=%s\n_ARE=\"$_CRE\"\n_BRE=%s\n", shellQuote(cfg.prefilterRE), shellQuote(cfg.bootRE))
	if !opt.NoWarn {
		fmt.Fprintf(&b, "_ARE=\"$_CRE|\"%s\n", shellQuote(cfg.warnPrefiltRE))
	}
	// 접속 계정과 messages 읽기 권한: root가 아니면 로그·재부팅이 비어 보이므로 리포트에 이유를 적는다.
	b.WriteString("echo '===ACCESS==='\n")
	b.WriteString("echo \"user=$(id -un 2>/dev/null)\"\n")
	b.WriteString("if [ ! -e \"$MSG\" ]; then echo 'msg=missing'; elif [ ! -r \"$MSG\" ]; then echo 'msg=noread'; fi\n")

	b.WriteString("echo '===OSRELEASE==='\n")
	b.WriteString("cat /etc/redhat-release 2>/dev/null | head -n 1\n")

	b.WriteString("echo '===OSINSTALL==='\n")
	b.WriteString("for _p in")
	for _, p := range cfg.InstallDatePaths {
		fmt.Fprintf(&b, " %s", shellQuote(p))
	}
	b.WriteString("; do\n")
	b.WriteString("  if [ -e \"$_p\" ]; then\n")
	b.WriteString("    _mt=$(stat -c '%Y' \"$_p\" 2>/dev/null || echo 0)\n")
	b.WriteString("    _ct=$(stat -c '%Z' \"$_p\" 2>/dev/null || echo 0)\n")
	b.WriteString("    _bt=$(stat -c '%W' \"$_p\" 2>/dev/null || echo 0)\n")
	b.WriteString("    case \"$_mt\" in \"\"|*[!0-9]*) _mt=0 ;; esac\n")
	b.WriteString("    case \"$_ct\" in \"\"|*[!0-9]*) _ct=0 ;; esac\n")
	b.WriteString("    case \"$_bt\" in \"\"|*[!0-9]*) _bt=0 ;; esac\n")
	b.WriteString("    echo \"FILE|$_p|$_mt|$_ct|$_bt\"\n")
	b.WriteString("  fi\n")
	b.WriteString("done\n")
	b.WriteString("_rpm_ts=$(rpm -q --qf '%{INSTALLTIME}\\n' basesystem 2>/dev/null | head -n 1)\n")
	b.WriteString("case \"$_rpm_ts\" in \"\"|*[!0-9]*) ;; *) echo \"RPM|basesystem|$_rpm_ts\" ;; esac\n")

	// 로테이션 포함 대상 로그 파일 목록 구성 (오래된 것 -> 최신 순)
	b.WriteString("_FILES=\"\"\n")
	if opt.AllLogs || opt.Rotated < 0 {
		b.WriteString("_ROT=$(" + rotListCmd + " | awk '{a[NR]=$0} END{for(i=NR;i>=1;i--) print a[i]}')\n")
	} else if opt.Rotated > 0 {
		fmt.Fprintf(&b, "_ROT=$(%s | head -n %d | awk '{a[NR]=$0} END{for(i=NR;i>=1;i--) print a[i]}')\n", rotListCmd, opt.Rotated)
	} else {
		b.WriteString("_ROT=\"\"\n")
	}
	b.WriteString("for _f in $_ROT; do [ -f \"$_f\" ] && _FILES=\"$_FILES $_f\"; done\n")
	b.WriteString("[ -f \"$MSG\" ] && _FILES=\"$_FILES $MSG\"\n")
	// 읽을 로그가 하나도 없는지 본다. 로테이션 직후에는 현재 파일만 비어 있을 수 있어 보관 파일까지 함께 본다.
	b.WriteString("echo '===LOGANY==='\n")
	b.WriteString("for _f in $_FILES; do [ -s \"$_f\" ] && { echo 1; break; }; done\n")

	// 보관된 로테이션 전체 개수와 검사 대상 각 파일의 첫 줄(로그가 언제부터 남아 있는지, last 대조용)
	b.WriteString("echo '===ROTCOUNT==='\n")
	b.WriteString(rotListCmd + " | wc -l\n")
	b.WriteString("echo '===LOGHEAD==='\n")
	b.WriteString("for _f in $_FILES; do\n")
	b.WriteString("  _h=$(_cat \"$_f\" | head -n 1 | tr -d '\\000')\n")
	b.WriteString("  echo \"$_f|$_h\"\n")
	b.WriteString("done\n")

	b.WriteString("echo '===PROBLEMS==='\n")
	b.WriteString("for _f in $_FILES; do\n")
	b.WriteString("  echo \"===LOGFILE $_f===\"\n")
	b.WriteString("  _cat \"$_f\" | _pick -nEi -- \"$_ARE\" | _slim\n")
	b.WriteString("done\n")

	b.WriteString("echo '===DMESG==='\n")
	b.WriteString("(LC_ALL=C dmesg -T 2>/dev/null || LC_ALL=C dmesg 2>/dev/null) | _pick -nEi -- \"$_ARE\" | _slim\n")

	b.WriteString(crashScript(cfg))

	b.WriteString("echo '===BOOTS==='\n")
	b.WriteString("for _f in $_FILES; do\n")
	b.WriteString("  echo \"===BOOTFILE $_f===\"\n")
	b.WriteString("  _cat \"$_f\" | _pick -nEi -- \"$_BRE\"\n")
	b.WriteString("done\n")

	if opt.hasDate {
		pfx := "^" + syslogDatePrefix(opt.DateT)
		// 줄 앞에 NUL이 붙은 줄은 시각이 줄 처음에 오지 않으므로 그 경우도 받는다.
		fmt.Fprintf(&b, "_DATEFILES=\"\"\n_DRE=%s\n", shellQuote(pfx))
		b.WriteString("echo '===DATEPRESENT==='\n")
		b.WriteString("for _f in \"$MSG\" \"${MSG}-\"* \"${MSG}\".[0-9]*; do\n")
		b.WriteString("  [ -f \"$_f\" ] || continue\n")
		b.WriteString("  if [ -n \"$(_cat \"$_f\" | tr -d '\\000' | _pick -m 1 -E -- \"$_DRE\")\" ]; then _DATEFILES=\"$_DATEFILES $_f\"; echo \"$_f\"; fi\n")
		b.WriteString("done\n")

		b.WriteString("echo '===DATEPROBLEMS==='\n")
		b.WriteString("for _f in $_DATEFILES; do\n")
		b.WriteString("  [ -f \"$_f\" ] || continue\n")
		fmt.Fprintf(&b, "  echo \"===DATEFILE $_f===\"\n")
		b.WriteString("  _cat \"$_f\" | tr -d '\\000' | _pick -nE -- \"$_DRE\" | _pick -Ei -- \"$_ARE\" | _slim\n")
		b.WriteString("done\n")
	}

	if !opt.NoLast {
		// last(wtmp) 재부팅 기록: 로그 마커와 대조해 미탐·로그 유실을 찾는다. grep 패턴은 gossh 위험어 회피형.
		lastCmd := strings.TrimSuffix(strings.TrimSpace(cfg.LastCmd), " reboot")
		b.WriteString("echo '===NOW==='\n")
		b.WriteString(cfg.nowCmd + " 2>/dev/null\n")
		b.WriteString("echo '===LAST==='\n")
		fmt.Fprintf(&b, "( LC_ALL=C; export LC_ALL; %s ) 2>/dev/null | LC_ALL=C grep -E -- %s | head -n 500\n",
			lastCmd, shellQuote(escapeGosshDangerWords("^reboot")))
	}

	b.WriteString("exit 0\n")
	return subshell(b.String())
}

// buildCtxCmd는 클러스터링된 재부팅 구간 전후 depth줄을 파일 줄번호와 함께 뽑는다.
func buildCtxCmd(windows []RebootWindow, depth int) string {
	var b strings.Builder
	b.WriteString(remoteFuncs)
	for i, w := range windows {
		lo := w.StartLine - depth
		if lo < 1 {
			lo = 1
		}
		hi := w.EndLine + depth
		fmt.Fprintf(&b, "echo '===CTX %d==='\n", i)
		fmt.Fprintf(&b, "_cat %s | LC_ALL=C sed -n '%d,%dp' 2>/dev/null | _pick -n ''\n", shellQuote(w.File), lo, hi)
	}
	b.WriteString("exit 0\n")
	return subshell(b.String())
}

type bootMarker struct {
	FileOrder int
	File      string
	Line      int
	Text      string
	Time      time.Time
}

// maxBootGap: 같은 파일에서 이 줄 수 안에 연달아 나온 마커는 한 번의 부팅으로 본다.
// 코어·장치가 많은 서버는 Linux version 줄과 Startup finished 줄 사이에 커널 메시지가 수백~수천 줄 찍힌다.
const maxBootGap = 5000

// clusterReboots는 같은 파일 내 maxBootGap줄 이내의 연속 부팅 마커를 1회의 재부팅 이벤트로 묶는다.
// 이미 Linux version 줄이 있는 묶음에 새 Linux version 줄이 나오면 다음 부팅으로 나눈다(연속 재부팅).
// rsyslogd/syslogd 시작 줄만 있는 묶음은 Weak로 표시한다(서비스 재시작일 수 있음).
// allReboots=false면 Weak가 아닌 마지막 묶음(없으면 마지막 묶음) 하나만 돌려준다.
func clusterReboots(markers []bootMarker, allReboots bool) []RebootWindow {
	if len(markers) == 0 {
		return nil
	}
	sort.Slice(markers, func(i, j int) bool {
		if markers[i].FileOrder != markers[j].FileOrder {
			return markers[i].FileOrder < markers[j].FileOrder
		}
		return markers[i].Line < markers[j].Line
	})

	var windows []RebootWindow
	curHasKernel := false
	for _, m := range markers {
		isKernel := kernelStartRE.MatchString(m.Text)
		if len(windows) > 0 {
			last := &windows[len(windows)-1]
			if last.File == m.File && m.Line-last.EndLine <= maxBootGap && !(isKernel && curHasKernel) && !farApart(last, m) {
				last.EndLine = m.Line
				addMarker(last, m)
				curHasKernel = curHasKernel || isKernel
				continue
			}
		}
		windows = append(windows, RebootWindow{
			File:       m.File,
			StartLine:  m.Line,
			EndLine:    m.Line,
			MarkerText: m.Text,
			Weak:       true,
		})
		addMarker(&windows[len(windows)-1], m)
		curHasKernel = isKernel
	}
	windows = joinWeak(windows)
	if !allReboots {
		windows = latestReboot(windows)
	}
	return windows
}

// latestReboot는 가장 최근 재부팅 묶음 하나를 고른다. rsyslog 시작 줄만 있는 묶음(서비스 재시작일 수 있음)보다
// 커널 부팅 마커가 있는 묶음을 우선한다.
func latestReboot(windows []RebootWindow) []RebootWindow {
	if len(windows) <= 1 {
		return windows
	}
	pick := len(windows) - 1
	for i := len(windows) - 1; i >= 0; i-- {
		if !windows[i].Weak {
			pick = i
			break
		}
	}
	return windows[pick : pick+1]
}

// farApart는 last 묶음이 rsyslog 시작 줄뿐이고 m과 줄도 시각도 떨어져 있는지 본다(예전 서비스 재시작).
// 부팅 때 함께 찍힌 줄은 바로 붙어 있으므로 시계 차이로 시각만 몇 시간 어긋난 경우는 나누지 않는다.
func farApart(last *RebootWindow, m bootMarker) bool {
	return last.Weak && !last.EndTime.IsZero() && !m.Time.IsZero() &&
		m.Line-last.EndLine > 50 && m.Time.Sub(last.EndTime) > time.Hour
}

// joinWeak은 잇따른 rsyslog 재시작 묶음을 하나로 합쳐 목록이 길어지지 않게 한다.
func joinWeak(windows []RebootWindow) []RebootWindow {
	var out []RebootWindow
	for _, w := range windows {
		if n := len(out); n > 0 && w.Weak && out[n-1].Weak && out[n-1].File == w.File && w.StartLine-out[n-1].EndLine <= maxBootGap {
			out[n-1].EndLine, out[n-1].EndTime = w.EndLine, w.EndTime
			out[n-1].Markers += w.Markers
			continue
		}
		out = append(out, w)
	}
	return out
}

func addMarker(w *RebootWindow, m bootMarker) {
	w.Markers++
	if !weakMarkerRE.MatchString(m.Text) {
		w.Weak = false
	}
	if !m.Time.IsZero() {
		if w.Time.IsZero() || m.Time.Before(w.Time) {
			w.Time = m.Time
		}
		if m.Time.After(w.EndTime) {
			w.EndTime = m.Time
		}
	}
}

// checkAllHosts는 runner_mode에 따라 gossh 일괄 실행 또는 per_host 워커 풀로 전체 호스트를 점검한다.
func checkAllHosts(cfg *Config, opt Options, hosts []string) []*HostReport {
	if cfg.RunnerMode == "gossh" {
		return checkAllHostsGossh(cfg, opt, hosts)
	}

	conc := opt.Concurrency
	if conc <= 0 {
		conc = 10
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	reports := make([]*HostReport, len(hosts))
	for i, h := range hosts {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, h string) {
			defer wg.Done()
			defer func() { <-sem }()
			reports[i] = checkHostPerHost(cfg, opt, h)
			fmt.Fprintln(os.Stderr, progressLine("  [%s] 완료", h))
		}(i, h)
	}
	wg.Wait()
	return reports
}

func checkAllHostsGossh(cfg *Config, opt Options, hosts []string) []*HostReport {
	reports := make([]*HostReport, len(hosts))
	byHost := make(map[string]*HostReport, len(hosts))
	for i, h := range hosts {
		r := &HostReport{Host: h}
		reports[i] = r
		byHost[h] = r
	}

	// 1단계: 전체 호스트 1회 일괄 로그/설치일/dmesg/부팅마커 수집
	hostOut, hostErr, batchErr := runGosshBatch(cfg, opt, hosts, buildLogCmd(cfg, opt))
	if batchErr != nil {
		for _, r := range reports {
			r.Err = batchErr
		}
		return reports
	}

	var okHosts []string
	var rebootHosts []string
	for _, h := range hosts {
		r := byHost[h]
		out := hostOut[h]
		if !strings.Contains(out, "===OSINSTALL===") && !strings.Contains(out, "===PROBLEMS===") {
			if hostErr[h] != nil {
				r.Err = hostErr[h]
			} else if msg := strings.TrimSpace(out); msg != "" {
				r.Err = fmt.Errorf("%s", msg)
			} else {
				r.Err = fmt.Errorf("gossh 접속 실패 또는 응답 없음")
			}
			continue
		}
		parseHostLogPhase(cfg, opt, r, out)
		okHosts = append(okHosts, h)
		if len(r.Reboots) > 0 {
			rebootHosts = append(rebootHosts, h)
		}
	}

	// 2단계: 재부팅이 있는 호스트만 병렬로 재부팅 전후 컨텍스트 수집
	if len(rebootHosts) > 0 {
		conc := opt.Concurrency
		if conc <= 0 {
			conc = 10
		}
		sem := make(chan struct{}, conc)
		var wg sync.WaitGroup
		for _, h := range rebootHosts {
			wg.Add(1)
			sem <- struct{}{}
			go func(h string) {
				defer wg.Done()
				defer func() { <-sem }()
				r := byHost[h]
				hout, herr, err := runGosshBatch(cfg, opt, []string{h}, buildCtxCmd(r.Reboots, opt.RebootDepth))
				if err == nil && herr[h] == nil && strings.Contains(hout[h], "===CTX") {
					applyRebootContext(cfg, opt, r, hout[h])
				}
			}(h)
		}
		wg.Wait()
	}

	// 3단계: 접속 성공 호스트 대상 sar 일괄 수집
	if !opt.NoSar && len(okHosts) > 0 {
		sarOut, sarErr, sBatchErr := runGosshBatch(cfg, opt, okHosts, buildSarCmd(cfg, opt))
		for _, h := range okHosts {
			r := byHost[h]
			if sBatchErr != nil {
				r.SarErr = sBatchErr
				continue
			}
			if sarErr[h] != nil && !strings.Contains(sarOut[h], "===SAR") {
				r.SarErr = sarErr[h]
				continue
			}
			r.Sar = parseSar(sarOut[h], opt.Threshold)
		}
	}

	return reports
}

// checkHostPerHost는 per_host 러너(ssh 또는 로컬 bash -c 테스트)로 단일 호스트를 점검한다.
func checkHostPerHost(cfg *Config, opt Options, host string) *HostReport {
	r := &HostReport{Host: host}

	out, err := runCmd(cfg, host, buildLogCmd(cfg, opt))
	if err != nil && !strings.Contains(out, "===PROBLEMS===") && !strings.Contains(out, "===OSINSTALL===") {
		r.Err = err
		return r
	}
	parseHostLogPhase(cfg, opt, r, out)

	if len(r.Reboots) > 0 {
		cout, cerr := runCmd(cfg, host, buildCtxCmd(r.Reboots, opt.RebootDepth))
		if cerr == nil || strings.Contains(cout, "===CTX") {
			applyRebootContext(cfg, opt, r, cout)
		}
	}

	if !opt.NoSar {
		sout, serr := runCmd(cfg, host, buildSarCmd(cfg, opt))
		if serr != nil && !strings.Contains(sout, "===SAR") {
			r.SarErr = serr
		} else {
			r.Sar = parseSar(sout, opt.Threshold)
		}
	}

	return r
}

// parseHostLogPhase는 buildLogCmd 출력을 파싱해 OS 정보, 설치일, 가중치 평가, 재부팅, 특정일 검사를 채운다.
func parseHostLogPhase(cfg *Config, opt Options, r *HostReport, out string) {
	secs := splitSectionsOrdered(out)

	var rawLines []RawLogLine
	var dmesgLines []string
	var bootMarkers []bootMarker
	bootOrder := 0
	var dateRawLines []RawLogLine
	datePresent := false
	var installLines []string
	var lastLines, logHeads, crashLines []string
	rotCount := -1

	// 연도 없는 syslog 시각 해석 기준: 대상 호스트 현재 시각
	now := parseNow(nil)
	for _, s := range secs {
		if s.Name == "NOW" {
			now = parseNow(s.Lines)
		}
	}

	for _, s := range secs {
		switch {
		case s.Name == "OSRELEASE":
			for _, l := range s.Lines {
				if t := strings.TrimSpace(l); t != "" {
					r.OSRelease = t
					break
				}
			}
		case s.Name == "OSINSTALL":
			installLines = append(installLines, s.Lines...)
		case strings.HasPrefix(s.Name, "LOGFILE "):
			file := strings.TrimSpace(strings.TrimPrefix(s.Name, "LOGFILE "))
			for _, l := range s.Lines {
				if rl, ok := parseLogLine(file, l); ok {
					rawLines = append(rawLines, rl)
				}
			}
		case s.Name == "DMESG":
			for _, l := range s.Lines {
				if rl, ok := parseLogLine("dmesg", l); ok && strings.TrimSpace(rl.Text) != "" {
					dmesgLines = append(dmesgLines, rl.Text)
				}
			}
		case strings.HasPrefix(s.Name, "BOOTFILE "):
			file := strings.TrimSpace(strings.TrimPrefix(s.Name, "BOOTFILE "))
			bootOrder++
			for _, l := range s.Lines {
				if n, txt, ok := parseNum(l); ok {
					tm, _ := parseLogTime(txt, now)
					bootMarkers = append(bootMarkers, bootMarker{
						FileOrder: bootOrder,
						File:      file,
						Line:      n,
						Text:      txt,
						Time:      tm,
					})
				}
			}
		case s.Name == "CRASH":
			crashLines = append(crashLines, s.Lines...)
		case s.Name == "ROTCOUNT":
			for _, l := range s.Lines {
				if n, err := strconv.Atoi(strings.TrimSpace(l)); err == nil {
					rotCount = n
				}
			}
		case s.Name == "LOGHEAD":
			logHeads = append(logHeads, s.Lines...)
		case s.Name == "ACCESS":
			for _, l := range s.Lines {
				l = strings.TrimSpace(l)
				switch {
				case strings.HasPrefix(l, "user="):
					r.LoginUser = strings.TrimPrefix(l, "user=")
				case l == "msg=noread":
					r.MsgNoRead = true
				case l == "msg=missing":
					r.MsgMissing = true
				}
			}
		case s.Name == "LOGANY":
			r.MsgEmpty = strings.TrimSpace(strings.Join(s.Lines, "")) == ""
		case s.Name == "LAST":
			r.LastChecked = true
			lastLines = append(lastLines, s.Lines...)
		case s.Name == "DATEPRESENT":
			for _, l := range s.Lines {
				if strings.TrimSpace(l) != "" {
					datePresent = true
				}
			}
		case strings.HasPrefix(s.Name, "DATEFILE "):
			file := strings.TrimSpace(strings.TrimPrefix(s.Name, "DATEFILE "))
			for _, l := range s.Lines {
				if rl, ok := parseLogLine(file, l); ok {
					dateRawLines = append(dateRawLines, rl)
				}
			}
		}
	}

	sortByLine(rawLines)
	sortByLine(dateRawLines)
	r.OSInstall = analyzeOSInstall(installLines)

	// 모든 부팅 클러스터를 먼저 계산해 "재부팅 직전" 판정에 사용
	allBootWindows := clusterReboots(bootMarkers, true)
	rebootStarts := map[string][]int{}
	for _, bw := range allBootWindows {
		rebootStarts[bw.File] = append(rebootStarts[bw.File], bw.StartLine)
	}

	// 검사 범위: 로테이션 몇 개 중 몇 개를 봤는지, 가장 오래된 로그 시각
	for _, h := range logHeads {
		i := strings.IndexByte(h, '|')
		if i < 0 {
			continue
		}
		f := h[:i]
		if f != cfg.MessagesPath {
			r.RotScanned++
		}
		if t, ok := parseLogTime(h[i+1:], now); ok && (r.LogSince.IsZero() || t.Before(r.LogSince)) {
			r.LogSince = t
		}
	}
	r.RotTotal = rotCount
	if r.RotTotal < r.RotScanned {
		r.RotTotal = r.RotScanned
	}

	// last(wtmp) 재부팅 기록과 로그 부팅 마커 대조 (모든 묶음 기준)
	if r.LastChecked {
		r.LastBoots = parseLast(lastLines, now)
		compareLast(r, allBootWindows)
	}

	// 표시용 재부팅 목록은 opt.AllReboots 기준 (최근 1회는 rsyslog 단독 묶음보다 커널 부팅 우선)
	r.Reboots = allBootWindows
	if !opt.AllReboots {
		r.Reboots = latestReboot(allBootWindows)
	}

	eval := evaluateLogs(rawLines, dmesgLines, rebootStarts, opt, cfg)
	r.Criticals = eval.Criticals
	r.UnlinkedDmesg = eval.UnlinkedDmesg
	r.HWCrossConfirmed = eval.HWCrossConfirmed
	r.FilteredCount = eval.FilteredCount
	r.BelowThresholdCount = eval.BelowThresholdCount
	addCrashDumps(r, crashLines, opt)
	if !opt.NoWarn {
		r.Warnings = append(r.Warnings, evaluateWarnings(cfg, rawLines, dmesgLines, eval.Below, critTagSet(r))...)
		sortWarnings(r.Warnings)
	}

	if opt.hasDate {
		d := &DateResult{Present: datePresent}
		if len(dateRawLines) > 0 {
			deval := evaluateLogs(dateRawLines, filterDmesgByDate(dmesgLines, opt.DateT), rebootStarts, opt, cfg)
			d.Criticals = deval.Criticals
		}
		r.Date = d
	}
}

// sortByLine은 같은 파일 안에서만 줄번호 순으로 놓는다(파일 순서는 오래된 것 -> 최신 그대로).
func sortByLine(ls []RawLogLine) {
	order := map[string]int{}
	for _, l := range ls {
		if _, ok := order[l.File]; !ok {
			order[l.File] = len(order)
		}
	}
	sort.SliceStable(ls, func(i, j int) bool {
		if ls[i].File != ls[j].File {
			return order[ls[i].File] < order[ls[j].File]
		}
		return ls[i].Line < ls[j].Line
	})
}

func filterDmesgByDate(dmesgLines []string, t time.Time) []string {
	if len(dmesgLines) == 0 {
		return nil
	}
	monDay := fmt.Sprintf("%s %2d ", t.Format("Jan"), t.Day())
	monDaySingle := fmt.Sprintf("%s %d ", t.Format("Jan"), t.Day())
	isoDay := t.Format("2006-01-02")
	var out []string
	for _, dl := range dmesgLines {
		if strings.Contains(dl, monDay) || strings.Contains(dl, monDaySingle) || strings.Contains(dl, isoDay) {
			out = append(out, dl)
		}
	}
	return out
}

// analyzeOSInstall은 OS 설치 참조 파일들의 mtime·ctime·birth 및 rpm basesystem 설치시각을 3중 교차 검증해
// 신뢰 설치일과 파일 수정 의심 경고 목록을 반환한다.
func analyzeOSInstall(lines []string) OSInstallInfo {
	type fileMeta struct {
		path  string
		mtime int64
		ctime int64
		birth int64
	}
	var files []fileMeta
	var rpmTS int64

	for _, raw := range lines {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		parts := strings.Split(t, "|")
		switch parts[0] {
		case "FILE":
			if len(parts) >= 5 {
				mt, _ := strconv.ParseInt(parts[2], 10, 64)
				ct, _ := strconv.ParseInt(parts[3], 10, 64)
				bt, _ := strconv.ParseInt(parts[4], 10, 64)
				if mt > 0 {
					files = append(files, fileMeta{
						path: parts[1], mtime: mt, ctime: ct, birth: bt,
					})
				}
			}
		case "RPM":
			if len(parts) >= 3 {
				ts, _ := strconv.ParseInt(parts[2], 10, 64)
				if ts > 0 {
					rpmTS = ts
				}
			}
		}
	}

	info := OSInstallInfo{}
	if rpmTS == 0 && len(files) == 0 {
		return info
	}

	fmtDate := func(ts int64) string {
		return time.Unix(ts, 0).In(time.Local).Format("2006-01-02")
	}
	abs64 := func(v int64) int64 {
		if v < 0 {
			return -v
		}
		return v
	}

	// 기준 타임스탬프 결정: rpm basesystem 우선, 없으면 메타 불일치 없는 파일 중 가장 이른 mtime
	baseTS := rpmTS
	if baseTS == 0 {
		for _, f := range files {
			metaBad := (f.birth > 0 && abs64(f.mtime-f.birth) > 300) || (f.ctime > f.mtime+300)
			if !metaBad && (baseTS == 0 || f.mtime < baseTS) {
				baseTS = f.mtime
			}
		}
		if baseTS == 0 && len(files) > 0 {
			baseTS = files[0].mtime
			for _, f := range files[1:] {
				if f.mtime < baseTS {
					baseTS = f.mtime
				}
			}
		}
	}

	if baseTS > 0 {
		info.Date = fmtDate(baseTS)
	}

	const daySec int64 = 86400
	const metaGraceSec int64 = 300

	for _, f := range files {
		var reasons []string
		if rpmTS > 0 && abs64(f.mtime-rpmTS) > daySec {
			reasons = append(reasons, fmt.Sprintf("시스템 기준 설치일(%s)과 파일 수정일(%s) 불일치", fmtDate(rpmTS), fmtDate(f.mtime)))
		} else if rpmTS == 0 && baseTS > 0 && abs64(f.mtime-baseTS) > daySec {
			reasons = append(reasons, fmt.Sprintf("타 설치 참조 파일(%s)과 날짜 차이(%s)", fmtDate(baseTS), fmtDate(f.mtime)))
		}
		if f.birth > 0 && abs64(f.mtime-f.birth) > metaGraceSec {
			reasons = append(reasons, fmt.Sprintf("파일 생성일(%s)과 수정일(%s) 불일치", fmtDate(f.birth), fmtDate(f.mtime)))
		}
		if f.ctime > f.mtime+metaGraceSec {
			reasons = append(reasons, fmt.Sprintf("수정일(%s) 이후 메타데이터 변경 흔적(ctime %s)", fmtDate(f.mtime), fmtDate(f.ctime)))
		}
		if len(reasons) > 0 {
			info.Warnings = append(info.Warnings, InstallFileTamper{
				Path:   f.path,
				Reason: strings.Join(reasons, "; "),
			})
		}
	}
	return info
}

func applyRebootContext(cfg *Config, opt Options, r *HostReport, cout string) {
	csec := splitSections(cout)
	for i := range r.Reboots {
		w := &r.Reboots[i]
		key := fmt.Sprintf("CTX %d", i)
		lo := w.StartLine - opt.RebootDepth
		if lo < 1 {
			lo = 1
		}
		var ctxRaw []RawLogLine
		for _, cl := range csec[key] {
			if rn, txt, ok := parseNum(cl); ok {
				abs := lo - 1 + rn
				ctxRaw = append(ctxRaw, RawLogLine{File: w.File, Line: abs, Text: txt})
			}
		}
		// 재부팅 전후 문맥도 가중치 엔진으로 평가해 크리티컬 줄만 문제로 표시
		rbStarts := map[string][]int{w.File: {w.StartLine}}
		ev := evaluateLogs(ctxRaw, nil, rbStarts, opt, cfg)
		critLineMap := map[int]string{}
		for _, c := range ev.Criticals {
			for _, ln := range c.Lines {
				critLineMap[ln.Line] = c.Tag
			}
		}
		for _, raw := range ctxRaw {
			tag := critLineMap[raw.Line]
			w.Context = append(w.Context, CtxLine{
				Line:    raw.Line,
				Text:    raw.Text,
				Problem: tag != "",
				Tag:     tag,
			})
		}
		markUnclean(r, i, opt)
	}
	sortWarnings(r.Warnings)
}
