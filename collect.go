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
		a = strings.ReplaceAll(a, "{cmd}", cmd)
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

// buildLogCmd는 로그 이상/ dmesg / 재부팅 / 날짜 검사를 한 번의 원격 호출로 수집하는 셸 스크립트를 만든다.
func buildLogCmd(cfg *Config, opt Options) string {
	msg := cfg.MessagesPath
	var b strings.Builder
	b.WriteString("echo '===PROBLEMS==='\n")
	fmt.Fprintf(&b, "LC_ALL=C grep -nEi -- %s %s 2>/dev/null\n", shellQuote(cfg.probRE), shellQuote(msg))
	if cfg.hwRE != "" {
		b.WriteString("echo '===DMESG==='\n")
		fmt.Fprintf(&b, "LC_ALL=C dmesg -T 2>/dev/null | LC_ALL=C grep -Ei -- %s 2>/dev/null\n", shellQuote(cfg.hwRE))
	}
	b.WriteString("echo '===BOOTS==='\n")
	fmt.Fprintf(&b, "LC_ALL=C grep -nE -- %s %s 2>/dev/null\n", shellQuote(cfg.bootRE), shellQuote(msg))
	if opt.hasDate {
		pfx := "^" + syslogDatePrefix(opt.DateT)
		b.WriteString("echo '===DATEPRESENT==='\n")
		fmt.Fprintf(&b, "LC_ALL=C grep -lE -- %s %s %s-* 2>/dev/null\n", shellQuote(pfx), shellQuote(msg), shellQuote(msg))
		b.WriteString("echo '===DATEPROBLEMS==='\n")
		fmt.Fprintf(&b, "LC_ALL=C grep -hE -- %s %s %s-* 2>/dev/null | LC_ALL=C grep -Ei -- %s 2>/dev/null\n",
			shellQuote(pfx), shellQuote(msg), shellQuote(msg), shellQuote(cfg.probRE))
	}
	b.WriteString("exit 0\n")
	return b.String()
}

// buildCtxCmd는 지정한 재부팅 줄번호 전후 depth줄을 파일 줄번호와 함께 뽑는다.
func buildCtxCmd(cfg *Config, lines []int, depth int) string {
	msg := cfg.MessagesPath
	var b strings.Builder
	for _, ln := range lines {
		lo := ln - depth
		if lo < 1 {
			lo = 1
		}
		hi := ln + depth
		fmt.Fprintf(&b, "echo '===CTX %d==='\n", ln)
		fmt.Fprintf(&b, "LC_ALL=C sed -n '%d,%dp' %s 2>/dev/null | LC_ALL=C grep -n '' 2>/dev/null\n", lo, hi, shellQuote(msg))
	}
	b.WriteString("exit 0\n")
	return b.String()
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

	// 재부팅 줄번호
	var bootLines []int
	bootText := map[int]string{}
	for _, l := range sec["BOOTS"] {
		if n, txt, ok := parseNum(l); ok {
			bootLines = append(bootLines, n)
			bootText[n] = txt
		}
	}
	sort.Ints(bootLines)
	chosen := bootLines
	if !opt.AllReboots && len(bootLines) > 0 {
		chosen = bootLines[len(bootLines)-1:]
	}
	if len(chosen) > 0 {
		cout, cerr := runCmd(cfg, host, buildCtxCmd(cfg, chosen, opt.RebootDepth))
		if cerr == nil || strings.Contains(cout, "===CTX") {
			csec := splitSections(cout)
			for _, ln := range chosen {
				key := fmt.Sprintf("CTX %d", ln)
				lo := ln - opt.RebootDepth
				if lo < 1 {
					lo = 1
				}
				win := RebootWindow{MarkerLine: ln, MarkerText: bootText[ln]}
				for _, cl := range csec[key] {
					if rn, txt, ok := parseNum(cl); ok {
						abs := lo - 1 + rn
						g := cfg.classify(txt)
						win.Context = append(win.Context, CtxLine{Line: abs, Text: txt, Problem: len(g) > 0, Groups: g})
					}
				}
				r.Reboots = append(r.Reboots, win)
			}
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
