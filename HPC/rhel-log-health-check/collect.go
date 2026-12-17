package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// runCmd는 Runner 템플릿({host},{cmd} 치환)으로 원격 명령을 실행하고 stdout을 돌려준다.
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
	to := cfg.TimeoutSec
	if to <= 0 {
		to = 120
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(to)*time.Second)
	defer cancel()

	c := exec.CommandContext(ctx, args[0], args[1:]...)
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

// splitSections는 "===NAME===" 구분선으로 출력을 섹션별 라인 목록으로 나눈다.
func splitSections(out string) map[string][]string {
	res := map[string][]string{}
	cur := ""
	for _, raw := range strings.Split(out, "\n") {
		t := strings.TrimRight(raw, "\r")
		s := strings.TrimSpace(t)
		if strings.HasPrefix(s, "===") && strings.HasSuffix(s, "===") && len(s) >= 6 {
			name := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "==="), "==="))
			cur = name
			if _, ok := res[cur]; !ok {
				res[cur] = []string{}
			}
			continue
		}
		if cur != "" {
			res[cur] = append(res[cur], t)
		}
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

// subshell은 원격 스크립트를 ( ... ) 로 감싼다. 누가 스크립트를 터미널에 붙여넣어도
// 끝의 exit 가 그 터미널을 닫거나 IFS·함수 정의가 현재 셸에 남지 않게 한다.
// 표준입력은 /dev/null로 막아, 아래 bashWrap의 파이프 입력을 스크립트 속 명령이 읽어 가지 않게 한다.
func subshell(script string) string {
	return "(\n" + script + ") </dev/null\n"
}

// bashWrap은 bash 점검 스크립트를 원격 계정의 로그인 셸과 상관없이 bash로 실행하는 한 줄 명령으로 바꾼다.
// ssh·gossh는 원격 명령을 "로그인셸 -c 명령"으로 실행한다. 로그인 셸이 csh/tcsh면 bash 문법($( ), for, if [ ])이
// 전부 오류로 빠지고 echo 줄만 실행돼 설치일 '확인 불가'·재부팅 '-'가 된다.
// 스크립트를 printf %b용 이스케이프(\\, \n, 작은따옴표 \0047, ! \0041)로 한 줄에 담아 bash 표준입력으로 넘긴다.
// 이 형태(작은따옴표 한 덩어리와 파이프)는 sh·bash·ksh·csh·tcsh에서 똑같이 해석된다.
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

// shellPrelude는 원격 스크립트 공통 머리말이다.
//   - IFS를 줄바꿈으로 두어 파일 목록을 줄 단위로 나눈다.
//   - catf: .gz 로테이션은 zcat, 나머지는 cat 으로 읽는다.
//   - ROTALL: 로테이션 파일 전체(최신 순). dateext 형식(messages-YYYYMMDD[.gz])과
//     점 형식(messages.1, messages.2.gz)을 모두 찾는다.
func shellPrelude(cfg *Config) string {
	var b strings.Builder
	b.WriteString("IFS='\n'\n")
	fmt.Fprintf(&b, "MSG=%s\n", shellQuote(cfg.MessagesPath))
	b.WriteString("catf() { case \"$1\" in *.gz) zcat -- \"$1\" 2>/dev/null ;; *) cat -- \"$1\" 2>/dev/null ;; esac; }\n")
	b.WriteString("ROTALL=$(ls -1t -- \"$MSG\"-* \"$MSG\".[0-9]* 2>/dev/null)\n")
	return b.String()
}

// buildLogCmd는 로그 이상/ dmesg / 재부팅 / 날짜 / last 검사를 한 번의 원격 호출로 수집하는 셸 스크립트를 만든다.
func buildLogCmd(cfg *Config, opt Options) string {
	var b strings.Builder
	b.WriteString(shellPrelude(cfg))
	// 재부팅 검사 대상 로테이션: -rotated N (음수면 전체)
	if opt.Rotated < 0 {
		b.WriteString("ROTSEL=\"$ROTALL\"\n")
	} else {
		fmt.Fprintf(&b, "ROTSEL=$(printf '%%s\\n' \"$ROTALL\" | head -n %d)\n", opt.Rotated)
	}

	b.WriteString("echo '===PROBLEMS==='\n")
	fmt.Fprintf(&b, "LC_ALL=C grep -nEi -- %s \"$MSG\" 2>/dev/null\n", shellQuote(cfg.probRE))
	if cfg.hwRE != "" {
		b.WriteString("echo '===DMESG==='\n")
		fmt.Fprintf(&b, "LC_ALL=C dmesg -T 2>/dev/null | LC_ALL=C grep -Ei -- %s 2>/dev/null\n", shellQuote(cfg.hwRE))
	}

	// 검사한 파일과 각 파일 첫 줄(가장 오래된 기록 시각 판단용)
	b.WriteString("echo '===FILES==='\n")
	b.WriteString("for f in $MSG $ROTSEL; do [ -r \"$f\" ] || continue; printf '%s\\t%s\\n' \"$f\" \"$(catf \"$f\" | head -n 1)\"; done\n")
	b.WriteString("echo '===ROTCOUNT==='\n")
	b.WriteString("printf '%s\\n' \"$ROTALL\" | grep -c .\n")

	// 재부팅 마커: "파일:줄번호:본문". 대소문자 무시(-i).
	b.WriteString("echo '===BOOTS==='\n")
	fmt.Fprintf(&b, "for f in $MSG $ROTSEL; do catf \"$f\" | LC_ALL=C grep -nEi -- %s 2>/dev/null | while IFS= read -r l; do printf '%%s:%%s\\n' \"$f\" \"$l\"; done; done\n",
		shellQuote(cfg.bootRE))

	if opt.hasDate {
		pfx := "^" + syslogDatePrefix(opt.DateT)
		// 날짜 지정 검사는 -rotated와 무관하게 남아 있는 로테이션 전체를 본다.
		b.WriteString("echo '===DATEPRESENT==='\n")
		fmt.Fprintf(&b, "for f in $MSG $ROTALL; do if catf \"$f\" | LC_ALL=C grep -qE -- %s 2>/dev/null; then echo \"$f\"; fi; done\n", shellQuote(pfx))
		b.WriteString("echo '===DATEPROBLEMS==='\n")
		fmt.Fprintf(&b, "for f in $MSG $ROTALL; do catf \"$f\" | LC_ALL=C grep -hE -- %s 2>/dev/null | LC_ALL=C grep -Ei -- %s 2>/dev/null; done\n",
			shellQuote(pfx), shellQuote(cfg.probRE))
	}

	if !opt.NoLast {
		b.WriteString("echo '===NOW==='\n")
		b.WriteString(cfg.nowCommand() + "\n")
		b.WriteString("echo '===LAST==='\n")
		fmt.Fprintf(&b, "( LC_ALL=C; export LC_ALL; %s ) 2>/dev/null\n", cfg.LastCmd)
	}
	b.WriteString("exit 0\n")
	return subshell(b.String())
}

// bootRef는 재부팅 마커 위치(파일+줄번호)다.
type bootRef struct {
	File string
	Line int
}

// buildCtxCmd는 지정한 재부팅 위치 전후 depth줄을 파일 줄번호와 함께 뽑는다(gz도 처리).
func buildCtxCmd(cfg *Config, refs []bootRef, depth int) string {
	var b strings.Builder
	b.WriteString("catf() { case \"$1\" in *.gz) zcat -- \"$1\" 2>/dev/null ;; *) cat -- \"$1\" 2>/dev/null ;; esac; }\n")
	for i, ref := range refs {
		lo := ref.Line - depth
		if lo < 1 {
			lo = 1
		}
		hi := ref.Line + depth
		fmt.Fprintf(&b, "echo '===CTX %d==='\n", i)
		fmt.Fprintf(&b, "catf %s | LC_ALL=C sed -n '%d,%dp;%dq' 2>/dev/null | LC_ALL=C grep -n '' 2>/dev/null\n", shellQuote(ref.File), lo, hi, hi)
	}
	b.WriteString("exit 0\n")
	return subshell(b.String())
}

// checkHost는 한 호스트를 점검해 리포트를 만든다(읽기 전용).
func checkHost(cfg *Config, opt Options, host string) *HostReport {
	r := &HostReport{Host: host}

	out, err := runCmd(cfg, host, buildLogCmd(cfg, opt))
	if err != nil && !strings.Contains(out, "===PROBLEMS===") {
		r.Err = err
		return r
	}
	sec := splitSections(out)

	for _, l := range sec["PROBLEMS"] {
		if n, txt, ok := parseNum(l); ok {
			r.ProblemsMessages = append(r.ProblemsMessages, LogMatch{Line: n, Text: txt, Groups: cfg.classify(txt)})
		}
	}
	for _, l := range sec["DMESG"] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		r.ProblemsDmesg = append(r.ProblemsDmesg, LogMatch{Text: l, Groups: []string{cfg.HardwareKey}})
	}
	r.HWCrossConfirmed = hasGroup(r.ProblemsMessages, cfg.HardwareKey) && len(r.ProblemsDmesg) > 0

	now := parseNow(sec["NOW"])

	// 검사한 파일 목록(0=현재 messages, 뒤로 갈수록 오래된 로테이션)
	fileIdx := map[string]int{}
	var firstLines []string
	for _, l := range sec["FILES"] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		path, first, _ := strings.Cut(l, "\t")
		fileIdx[path] = len(r.LogFiles)
		r.LogFiles = append(r.LogFiles, path)
		firstLines = append(firstLines, first)
	}
	if len(r.LogFiles) > 0 {
		r.RotScanned = len(r.LogFiles) - 1
		if _, ok := fileIdx[cfg.MessagesPath]; !ok {
			r.RotScanned = len(r.LogFiles) // 현재 messages가 없는 경우
		}
	}
	for _, l := range sec["ROTCOUNT"] {
		if n, err := strconv.Atoi(strings.TrimSpace(l)); err == nil {
			r.RotTotal = n
		}
	}
	// 가장 오래된 기록 = 가장 오래된 파일의 첫 줄
	for i := len(firstLines) - 1; i >= 0; i-- {
		if t, ok := parseLogTime(firstLines[i], now); ok {
			r.LogSince = t
			break
		}
	}

	// 재부팅 마커 → 부팅 단위로 묶기
	paths := append([]string(nil), r.LogFiles...)
	sort.Slice(paths, func(i, j int) bool { return len(paths[i]) > len(paths[j]) }) // 긴 경로 먼저(접두어 충돌 방지)
	var markers []bootMarker
	for _, l := range sec["BOOTS"] {
		for _, p := range paths {
			if !strings.HasPrefix(l, p+":") {
				continue
			}
			if n, txt, ok := parseNum(l[len(p)+1:]); ok {
				t, _ := parseLogTime(txt, now)
				markers = append(markers, bootMarker{File: p, FileIdx: fileIdx[p], Line: n, Text: txt, Time: t})
			}
			break
		}
	}
	clusters := clusterBoots(markers)

	// last(wtmp) 재부팅과 대조
	if !opt.NoLast {
		r.LastChecked = true
		lastLines := sec["LAST"]
		r.LastBoots = parseLast(lastLines, now)
		if len(r.LastBoots) == 0 && !hasNonEmpty(lastLines) {
			r.LastErr = "last 출력 없음 (명령/권한 확인)"
		}
		compareLast(r, clusters)
	}

	// 표시할 재부팅 선택: 전체 또는 최근 1회(서비스 재시작일 수 있는 rsyslog 단독 마커보다 커널/systemd 마커 우선)
	var chosen []RebootWindow
	if opt.AllReboots {
		chosen = clusters
	} else if len(clusters) > 0 {
		pick := len(clusters) - 1
		for i := len(clusters) - 1; i >= 0; i-- {
			if !clusters[i].Weak {
				pick = i
				break
			}
		}
		chosen = clusters[pick : pick+1]
	}
	if len(chosen) > 0 {
		refs := make([]bootRef, len(chosen))
		for i, w := range chosen {
			refs[i] = bootRef{File: w.File, Line: w.MarkerLine}
		}
		cout, cerr := runCmd(cfg, host, buildCtxCmd(cfg, refs, opt.RebootDepth))
		csec := map[string][]string{}
		if cerr == nil || strings.Contains(cout, "===CTX") {
			csec = splitSections(cout)
		}
		for i, w := range chosen {
			lo := w.MarkerLine - opt.RebootDepth
			if lo < 1 {
				lo = 1
			}
			for _, cl := range csec[fmt.Sprintf("CTX %d", i)] {
				if rn, txt, ok := parseNum(cl); ok {
					abs := lo - 1 + rn
					g := cfg.classify(txt)
					w.Context = append(w.Context, CtxLine{Line: abs, Text: txt, Problem: len(g) > 0, Groups: g})
				}
			}
			r.Reboots = append(r.Reboots, w)
		}
	}

	// 날짜 지정
	if opt.hasDate {
		d := &DateResult{}
		for _, l := range sec["DATEPRESENT"] {
			if strings.TrimSpace(l) != "" {
				d.Present = true
			}
		}
		for _, l := range sec["DATEPROBLEMS"] {
			if strings.TrimSpace(l) == "" {
				continue
			}
			d.Problems = append(d.Problems, LogMatch{Text: l, Groups: cfg.classify(l)})
		}
		r.Date = d
	}

	// sar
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

func hasNonEmpty(ls []string) bool {
	for _, l := range ls {
		if strings.TrimSpace(l) != "" {
			return true
		}
	}
	return false
}
