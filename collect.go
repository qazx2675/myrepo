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
		a = strings.ReplaceAll(a, "{cmd}", cmd)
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

// runGosshBatch는 gossh -w <hosts_file> -script "<cmd>" 로 다수 호스트를 일괄 실행하고 호스트별 출력을 분리한다.
func runGosshBatch(cfg *Config, opt Options, hosts []string, cmd string) (map[string]string, map[string]error, error) {
	gosshBin, err := resolveGosshBin(cfg, opt)
	if err != nil {
		return nil, nil, err
	}

	tmpDir, err := os.MkdirTemp("", "rhel-hc-*")
	if err != nil {
		return nil, nil, fmt.Errorf("임시 디렉터리 생성 실패: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	hostsFile := filepath.Join(tmpDir, "hosts.txt")
	if err := os.WriteFile(hostsFile, []byte(strings.Join(hosts, "\n")+"\n"), 0600); err != nil {
		return nil, nil, fmt.Errorf("임시 호스트 파일 작성 실패: %w", err)
	}

	args := []string{"-w", hostsFile, "-script"}
	args = append(args, cfg.GosshArgs...)
	args = append(args, cmd)

	out, runErr := execWithTimeout(cfg.TimeoutSec, gosshBin, args...)
	hostOut, hostErr := parseGosshOutput(out, hosts)

	// gossh가 만든 <hostsFile>_res_off 등 부수 파일이 있으면 미응답 호스트 오류 메시지에 참고
	if runErr != nil && len(out) == 0 {
		for _, h := range hosts {
			if hostErr[h] == nil {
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

// buildLogCmd는 OS 버전·설치일·로그 이상(로테이션 포함)·dmesg·재부팅·날짜 검사를 한 번에 수집한다.
// RHEL 6~10 호환을 위해 POSIX sh 및 (dmesg -T || dmesg) 폴백을 사용한다.
func buildLogCmd(cfg *Config, opt Options) string {
	msg := cfg.MessagesPath
	var b strings.Builder
	fmt.Fprintf(&b, "MSG=%s\n", shellQuote(msg))

	b.WriteString("echo '===OSRELEASE==='\n")
	b.WriteString("cat /etc/redhat-release 2>/dev/null | head -n 1\n")

	b.WriteString("echo '===OSINSTALL==='\n")
	b.WriteString("_found=0\n")
	b.WriteString("for _p in")
	for _, p := range cfg.InstallDatePaths {
		fmt.Fprintf(&b, " %s", shellQuote(p))
	}
	b.WriteString("; do\n")
	b.WriteString("  if [ -e \"$_p\" ]; then\n")
	b.WriteString("    _ts=$(stat -c '%Y' \"$_p\" 2>/dev/null)\n")
	b.WriteString("    if [ -n \"$_ts\" ]; then\n")
	b.WriteString("      _dt=$(date -d \"@$_ts\" '+%Y-%m-%d' 2>/dev/null)\n")
	b.WriteString("      if [ -n \"$_dt\" ]; then\n")
	b.WriteString("        echo \"$_dt|$_p\"; _found=1; break\n")
	b.WriteString("      fi\n")
	b.WriteString("    fi\n")
	b.WriteString("  fi\n")
	b.WriteString("done\n")
	b.WriteString("if [ \"$_found\" -eq 0 ]; then\n")
	b.WriteString("  _ts=$(rpm -q --qf '%{INSTALLTIME}\\n' basesystem 2>/dev/null | head -n 1)\n")
	b.WriteString("  if [ -n \"$_ts\" ]; then\n")
	b.WriteString("    _dt=$(date -d \"@$_ts\" '+%Y-%m-%d' 2>/dev/null)\n")
	b.WriteString("    [ -n \"$_dt\" ] && echo \"$_dt|rpm:basesystem\"\n")
	b.WriteString("  fi\n")
	b.WriteString("fi\n")

	// 로테이션 포함 대상 로그 파일 목록 구성 (오래된 것 -> 최신 순)
	b.WriteString("_FILES=\"\"\n")
	if opt.AllLogs {
		b.WriteString("_ROT=$(ls -1t \"${MSG}-\"* 2>/dev/null | awk '{a[NR]=$0} END{for(i=NR;i>=1;i--) print a[i]}')\n")
	} else if opt.Rotated > 0 {
		fmt.Fprintf(&b, "_ROT=$(ls -1t \"${MSG}-\"* 2>/dev/null | head -n %d | awk '{a[NR]=$0} END{for(i=NR;i>=1;i--) print a[i]}')\n", opt.Rotated)
	} else {
		b.WriteString("_ROT=\"\"\n")
	}
	b.WriteString("for _f in $_ROT; do [ -f \"$_f\" ] && _FILES=\"$_FILES $_f\"; done\n")
	b.WriteString("[ -f \"$MSG\" ] && _FILES=\"$_FILES $MSG\"\n")

	b.WriteString("echo '===PROBLEMS==='\n")
	b.WriteString("for _f in $_FILES; do\n")
	b.WriteString("  echo \"===LOGFILE $_f===\"\n")
	fmt.Fprintf(&b, "  case \"$_f\" in\n    *.gz) gzip -dc \"$_f\" 2>/dev/null | LC_ALL=C grep -nEi -- %s 2>/dev/null ;;\n    *) LC_ALL=C grep -nEi -- %s \"$_f\" 2>/dev/null ;;\n  esac\n",
		shellQuote(cfg.prefilterRE), shellQuote(cfg.prefilterRE))
	b.WriteString("done\n")

	if cfg.hwPrefiltRE != "" {
		b.WriteString("echo '===DMESG==='\n")
		fmt.Fprintf(&b, "(LC_ALL=C dmesg -T 2>/dev/null || LC_ALL=C dmesg 2>/dev/null) | LC_ALL=C grep -Ei -- %s 2>/dev/null\n",
			shellQuote(cfg.hwPrefiltRE))
	}

	b.WriteString("echo '===BOOTS==='\n")
	b.WriteString("for _f in $_FILES; do\n")
	b.WriteString("  echo \"===BOOTFILE $_f===\"\n")
	fmt.Fprintf(&b, "  case \"$_f\" in\n    *.gz) gzip -dc \"$_f\" 2>/dev/null | LC_ALL=C grep -nE -- %s 2>/dev/null ;;\n    *) LC_ALL=C grep -nE -- %s \"$_f\" 2>/dev/null ;;\n  esac\n",
		shellQuote(cfg.bootRE), shellQuote(cfg.bootRE))
	b.WriteString("done\n")

	if opt.hasDate {
		pfx := "^" + syslogDatePrefix(opt.DateT)
		b.WriteString("echo '===DATEPRESENT==='\n")
		b.WriteString("for _f in \"$MSG\" \"${MSG}-\"*; do\n")
		b.WriteString("  [ -f \"$_f\" ] || continue\n")
		fmt.Fprintf(&b, "  case \"$_f\" in\n    *.gz) gzip -dc \"$_f\" 2>/dev/null | LC_ALL=C grep -qE -- %s && echo \"$_f\" ;;\n    *) LC_ALL=C grep -lE -- %s \"$_f\" 2>/dev/null ;;\n  esac\n",
			shellQuote(pfx), shellQuote(pfx))
		b.WriteString("done\n")

		b.WriteString("echo '===DATEPROBLEMS==='\n")
		b.WriteString("for _f in \"$MSG\" \"${MSG}-\"*; do\n")
		b.WriteString("  [ -f \"$_f\" ] || continue\n")
		fmt.Fprintf(&b, "  echo \"===DATEFILE $_f===\"\n")
		fmt.Fprintf(&b, "  case \"$_f\" in\n    *.gz) gzip -dc \"$_f\" 2>/dev/null | LC_ALL=C grep -nE -- %s 2>/dev/null | LC_ALL=C grep -Ei -- %s 2>/dev/null ;;\n    *) LC_ALL=C grep -nE -- %s \"$_f\" 2>/dev/null | LC_ALL=C grep -Ei -- %s 2>/dev/null ;;\n  esac\n",
			shellQuote(pfx), shellQuote(cfg.prefilterRE), shellQuote(pfx), shellQuote(cfg.prefilterRE))
		b.WriteString("done\n")
	}

	b.WriteString("exit 0\n")
	return b.String()
}

// buildCtxCmd는 클러스터링된 재부팅 구간 전후 depth줄을 파일 줄번호와 함께 뽑는다.
func buildCtxCmd(windows []RebootWindow, depth int) string {
	var b strings.Builder
	for i, w := range windows {
		lo := w.StartLine - depth
		if lo < 1 {
			lo = 1
		}
		hi := w.EndLine + depth
		fmt.Fprintf(&b, "echo '===CTX %d==='\n", i)
		if strings.HasSuffix(w.File, ".gz") {
			fmt.Fprintf(&b, "gzip -dc %s 2>/dev/null | LC_ALL=C sed -n '%d,%dp' 2>/dev/null | LC_ALL=C grep -n '' 2>/dev/null\n",
				shellQuote(w.File), lo, hi)
		} else {
			fmt.Fprintf(&b, "LC_ALL=C sed -n '%d,%dp' %s 2>/dev/null | LC_ALL=C grep -n '' 2>/dev/null\n",
				lo, hi, shellQuote(w.File))
		}
	}
	b.WriteString("exit 0\n")
	return b.String()
}

type bootMarker struct {
	FileOrder int
	File      string
	Line      int
	Text      string
}

// clusterReboots는 같은 파일 내 250줄 이내의 연속 부팅 마커를 1회의 재부팅 이벤트로 묶는다.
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

	const maxBootGap = 250
	var windows []RebootWindow
	for _, m := range markers {
		if len(windows) > 0 {
			last := &windows[len(windows)-1]
			if last.File == m.File && m.Line-last.EndLine <= maxBootGap {
				last.EndLine = m.Line
				continue
			}
		}
		windows = append(windows, RebootWindow{
			File:       m.File,
			StartLine:  m.Line,
			EndLine:    m.Line,
			MarkerText: m.Text,
		})
	}
	if !allReboots && len(windows) > 1 {
		windows = windows[len(windows)-1:]
	}
	return windows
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
			fmt.Fprintf(os.Stderr, "  [%s] 완료\n", h)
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
			for _, l := range s.Lines {
				t := strings.TrimSpace(l)
				if t == "" {
					continue
				}
				if parts := strings.SplitN(t, "|", 2); len(parts) == 2 {
					r.OSInstallDate = strings.TrimSpace(parts[0])
					r.OSInstallSource = strings.TrimSpace(parts[1])
				} else {
					r.OSInstallDate = t
				}
				break
			}
		case strings.HasPrefix(s.Name, "LOGFILE "):
			file := strings.TrimSpace(strings.TrimPrefix(s.Name, "LOGFILE "))
			for _, l := range s.Lines {
				if n, txt, ok := parseNum(l); ok {
					rawLines = append(rawLines, RawLogLine{File: file, Line: n, Text: txt})
				}
			}
		case s.Name == "DMESG":
			for _, l := range s.Lines {
				if strings.TrimSpace(l) != "" {
					dmesgLines = append(dmesgLines, l)
				}
			}
		case strings.HasPrefix(s.Name, "BOOTFILE "):
			file := strings.TrimSpace(strings.TrimPrefix(s.Name, "BOOTFILE "))
			bootOrder++
			for _, l := range s.Lines {
				if n, txt, ok := parseNum(l); ok {
					bootMarkers = append(bootMarkers, bootMarker{
						FileOrder: bootOrder,
						File:      file,
						Line:      n,
						Text:      txt,
					})
				}
			}
		case s.Name == "DATEPRESENT":
			for _, l := range s.Lines {
				if strings.TrimSpace(l) != "" {
					datePresent = true
				}
			}
		case strings.HasPrefix(s.Name, "DATEFILE "):
			file := strings.TrimSpace(strings.TrimPrefix(s.Name, "DATEFILE "))
			for _, l := range s.Lines {
				if n, txt, ok := parseNum(l); ok {
					dateRawLines = append(dateRawLines, RawLogLine{File: file, Line: n, Text: txt})
				}
			}
		}
	}

	// 모든 부팅 클러스터를 먼저 계산해 "재부팅 직전(+40)" 판정에 사용
	allBootWindows := clusterReboots(bootMarkers, true)
	rebootStarts := map[string][]int{}
	for _, bw := range allBootWindows {
		rebootStarts[bw.File] = append(rebootStarts[bw.File], bw.StartLine)
	}

	// 표시용 재부팅 목록은 opt.AllReboots 기준
	r.Reboots = clusterReboots(bootMarkers, opt.AllReboots)

	eval := evaluateLogs(rawLines, dmesgLines, rebootStarts, opt, cfg)
	r.Criticals = eval.Criticals
	r.ProblemsDmesg = eval.DmesgCriticals
	r.HWCrossConfirmed = eval.HWCrossConfirmed
	r.FilteredCount = eval.FilteredCount
	r.BelowThresholdCount = eval.BelowThresholdCount

	if opt.hasDate {
		d := &DateResult{Present: datePresent}
		if len(dateRawLines) > 0 {
			deval := evaluateLogs(dateRawLines, dmesgLines, rebootStarts, opt, cfg)
			d.Criticals = deval.Criticals
		}
		r.Date = d
	}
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
		critLineMap := map[int][]string{}
		for _, c := range ev.Criticals {
			for _, ln := range c.Lines {
				critLineMap[ln.Line] = c.Groups
			}
		}
		for _, raw := range ctxRaw {
			g := critLineMap[raw.Line]
			w.Context = append(w.Context, CtxLine{
				Line:    raw.Line,
				Text:    raw.Text,
				Problem: len(g) > 0,
				Groups:  g,
			})
		}
	}
}
