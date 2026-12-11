package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ---- 공유 타입 ----

type LogMatch struct {
	Line   int
	Text   string
	Groups []string
	Score  int
}

type CtxLine struct {
	Line    int
	Text    string
	Problem bool
	Groups  []string
}

type RebootWindow struct {
	File       string
	StartLine  int
	EndLine    int
	MarkerText string
	Context    []CtxLine
}

type DateResult struct {
	Present   bool
	Criticals []IncidentCluster
}

type SarRange struct {
	Date  string
	Start string
	End   string
	Peak  float64
}

type SarMetric struct {
	Avg     float64
	Peak    float64
	Samples int
	Sum     float64
	Ranges  []SarRange
}

type SarResult struct {
	CPU  SarMetric
	Mem  SarMetric
	Days int
}

type HostReport struct {
	Host                string
	Err                 error
	OSRelease           string
	OSInstallDate       string
	OSInstallSource     string
	Criticals           []IncidentCluster
	ProblemsDmesg       []LogMatch
	HWCrossConfirmed    bool
	FilteredCount       int
	BelowThresholdCount int
	Reboots             []RebootWindow
	Date                *DateResult
	Sar                 *SarResult
	SarErr              error
}

// ---- ANSI 색상 및 폭 정렬 ----

const (
	ansiReset       = "\033[0m"
	ansiBold        = "\033[1m"
	ansiDim         = "\033[2m"
	ansiRedBold     = "\033[1;31m"
	ansiGreenBold   = "\033[1;32m"
	ansiYellowBold  = "\033[1;33m"
	ansiCyanBold    = "\033[1;36m"
	ansiMagentaBold = "\033[1;35m"
)

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// stripANSI는 저장용 텍스트에서 ANSI 제어 시퀀스를 제거한다.
func stripANSI(s string) string {
	return ansiRE.ReplaceAllString(s, "")
}

func colorize(enabled bool, code, text string) string {
	if !enabled || code == "" {
		return text
	}
	return code + text + ansiReset
}

func runeWidth(r rune) int {
	if (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2E80 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE6F) ||
		(r >= 0xFF01 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) {
		return 2
	}
	return 1
}

func displayWidth(s string) int {
	plain := stripANSI(s)
	w := 0
	for _, r := range plain {
		w += runeWidth(r)
	}
	return w
}

func padRight(s string, width int) string {
	w := displayWidth(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func maxClusterScore(r *HostReport) int {
	best := 0
	for _, c := range r.Criticals {
		if c.Score > best {
			best = c.Score
		}
	}
	for _, d := range r.ProblemsDmesg {
		if d.Score > best {
			best = d.Score
		}
	}
	return best
}

func isHostCritical(r *HostReport) bool {
	return r != nil && r.Err == nil && (len(r.Criticals) > 0 || len(r.ProblemsDmesg) > 0)
}

func countCriticalByGroup(cs []IncidentCluster) map[string]int {
	m := map[string]int{}
	for _, c := range cs {
		if c.PrimaryGroup != "" {
			m[c.PrimaryGroup]++
		} else {
			m["uncategorized"]++
		}
	}
	return m
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// RenderReport은 상단 요약 표와 하단 호스트별 상세 리포트를 생성한다.
func RenderReport(reports []*HostReport, opt Options) string {
	clr := opt.useColor
	var b strings.Builder

	title := "================ RHEL/Rocky 크리티컬 장애·사용량 점검 리포트 ================"
	b.WriteString(colorize(clr, ansiCyanBold, title) + "\n")

	minScore := opt.MinScore
	if minScore <= 0 {
		minScore = 100
	}
	logRange := "현재 messages"
	if opt.AllLogs {
		logRange = "현재 + 보관 로테이션 전체"
	} else if opt.Rotated > 0 {
		logRange = fmt.Sprintf("현재 + 최근 로테이션 %d개", opt.Rotated)
	}
	rbDesc := fmt.Sprintf("최근 1회 (전후 %d줄)", opt.RebootDepth)
	if opt.AllReboots {
		rbDesc = fmt.Sprintf("전체 (전후 %d줄)", opt.RebootDepth)
	}

	fmt.Fprintf(&b, "대상 호스트: %d대  |  판정 기준: 가중치 %d점 이상(크리티컬 전용)  |  로그 범위: %s\n",
		len(reports), minScore, logRange)
	if !opt.NoSar {
		fmt.Fprintf(&b, "재부팅: %s  |  sar 범위: %s ~ %s (임계값 %.0f%%)\n",
			rbDesc, opt.FromT.Format("2006-01-02"), opt.ToT.Format("2006-01-02"), opt.Threshold)
	} else {
		fmt.Fprintf(&b, "재부팅: %s  |  sar: 생략\n", rbDesc)
	}
	if opt.hasDate {
		fmt.Fprintf(&b, "특정일 지정 검사: %s\n", opt.DateT.Format("2006-01-02"))
	}

	var critCnt, okCnt, errCnt int
	for _, r := range reports {
		if r == nil {
			continue
		}
		if r.Err != nil {
			errCnt++
		} else if isHostCritical(r) {
			critCnt++
		} else {
			okCnt++
		}
	}

	fmt.Fprintf(&b, "\n[전체 요약] %s  |  %s  |  %s\n\n",
		colorize(clr, ansiRedBold, fmt.Sprintf("CRITICAL %d대", critCnt)),
		colorize(clr, ansiGreenBold, fmt.Sprintf("OK %d대", okCnt)),
		colorize(clr, ansiYellowBold, fmt.Sprintf("접속실패 %d대", errCnt)),
	)

	b.WriteString(renderSummaryTable(reports, opt, clr))
	b.WriteString("\n" + colorize(clr, ansiDim, strings.Repeat("=", 76)) + "\n")

	for _, r := range reports {
		if r == nil {
			continue
		}
		b.WriteString(renderHost(r, opt, clr))
	}
	return b.String()
}

func renderSummaryTable(reports []*HostReport, opt Options, clr bool) string {
	headers := []string{"호스트", "상태", "OS설치일", "크리티컬", "최고점수", "HW교차", "재부팅", "CPU(평균/피크)", "MEM(평균/피크)"}
	rows := make([][]string, 0, len(reports))

	for _, r := range reports {
		if r == nil {
			continue
		}
		status := colorize(clr, ansiGreenBold, "OK")
		if r.Err != nil {
			status = colorize(clr, ansiYellowBold, "CONN_ERR")
		} else if isHostCritical(r) {
			status = colorize(clr, ansiRedBold, "CRITICAL")
		}

		installDt := "-"
		if r.OSInstallDate != "" {
			installDt = r.OSInstallDate
		}

		critStr := "-"
		scoreStr := "-"
		hwStr := "-"
		rbStr := "-"
		cpuStr := "-"
		memStr := "-"

		if r.Err == nil {
			nCrit := len(r.Criticals)
			if nCrit == 0 && len(r.ProblemsDmesg) > 0 {
				nCrit = len(r.ProblemsDmesg)
			}
			if nCrit > 0 {
				critStr = colorize(clr, ansiRedBold, fmt.Sprintf("%d건", nCrit))
			} else {
				critStr = "0건"
			}
			if ms := maxClusterScore(r); ms > 0 {
				scoreStr = fmt.Sprintf("%d점", ms)
			}
			if r.HWCrossConfirmed {
				hwStr = colorize(clr, ansiMagentaBold, "O")
			}
			rbStr = fmt.Sprintf("%d회", len(r.Reboots))

			if !opt.NoSar && r.Sar != nil && r.Sar.Days > 0 {
				if r.Sar.CPU.Samples > 0 {
					s := fmt.Sprintf("%.1f%%/%.1f%%", r.Sar.CPU.Avg, r.Sar.CPU.Peak)
					if r.Sar.CPU.Peak >= opt.Threshold {
						s = colorize(clr, ansiRedBold, s)
					}
					cpuStr = s
				}
				if r.Sar.Mem.Samples > 0 {
					s := fmt.Sprintf("%.1f%%/%.1f%%", r.Sar.Mem.Avg, r.Sar.Mem.Peak)
					if r.Sar.Mem.Peak >= opt.Threshold {
						s = colorize(clr, ansiRedBold, s)
					}
					memStr = s
				}
			}
		}

		rows = append(rows, []string{
			colorize(clr, ansiCyanBold, r.Host),
			status,
			installDt,
			critStr,
			scoreStr,
			hwStr,
			rbStr,
			cpuStr,
			memStr,
		})
	}

	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = displayWidth(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if w := displayWidth(cell); w > widths[i] {
				widths[i] = w
			}
		}
	}

	var b strings.Builder
	writeRow := func(cols []string) {
		for i, c := range cols {
			if i > 0 {
				b.WriteString("  ")
			}
			b.WriteString(padRight(c, widths[i]))
		}
		b.WriteByte('\n')
	}

	// 헤더
	hdrCols := make([]string, len(headers))
	for i, h := range headers {
		hdrCols[i] = colorize(clr, ansiBold, h)
	}
	writeRow(hdrCols)

	// 구분선
	totalW := 0
	for i, w := range widths {
		totalW += w
		if i > 0 {
			totalW += 2
		}
	}
	b.WriteString(colorize(clr, ansiDim, strings.Repeat("-", totalW)) + "\n")

	for _, row := range rows {
		writeRow(row)
	}
	return b.String()
}

func renderHost(r *HostReport, opt Options, clr bool) string {
	var b strings.Builder

	badge := colorize(clr, ansiGreenBold, "[OK]")
	if r.Err != nil {
		badge = colorize(clr, ansiYellowBold, "[CONN_ERR]")
	} else if isHostCritical(r) {
		badge = colorize(clr, ansiRedBold, "[CRITICAL]")
	}
	fmt.Fprintf(&b, "\n%s %s\n", colorize(clr, ansiCyanBold, "### 호스트: "+r.Host), badge)

	if r.Err != nil {
		fmt.Fprintf(&b, "  %s %v\n", colorize(clr, ansiYellowBold, "[접속/실행 실패]"), r.Err)
		return b.String()
	}

	// OS 정보 및 설치일
	installDisp := "확인 불가"
	if r.OSInstallDate != "" {
		if r.OSInstallSource != "" {
			installDisp = fmt.Sprintf("%s (%s)", r.OSInstallDate, r.OSInstallSource)
		} else {
			installDisp = r.OSInstallDate
		}
	}
	osDisp := r.OSRelease
	if osDisp == "" {
		osDisp = "RHEL/Rocky"
	}
	fmt.Fprintf(&b, "  OS 정보   : %s  |  OS 설치일: %s\n", osDisp, colorize(clr, ansiBold, installDisp))

	// 크리티컬 장애
	filterNote := fmt.Sprintf("경고/오탐 제외 %d건, 임계미달 %d건", r.FilteredCount, r.BelowThresholdCount)
	if len(r.Criticals) == 0 && len(r.ProblemsDmesg) == 0 {
		fmt.Fprintf(&b, "  크리티컬  : %s %s\n",
			colorize(clr, ansiGreenBold, "없음"),
			colorize(clr, ansiDim, "("+filterNote+")"))
	} else {
		cnt := countCriticalByGroup(r.Criticals)
		var grpParts []string
		for _, g := range sortedKeys(cnt) {
			grpParts = append(grpParts, fmt.Sprintf("%s %d건", groupLabel(g), cnt[g]))
		}
		summary := strings.Join(grpParts, ", ")
		if summary == "" {
			summary = "dmesg 단독 검출"
		}
		fmt.Fprintf(&b, "  크리티컬  : %s (%s)  %s\n",
			colorize(clr, ansiRedBold, fmt.Sprintf("%d건 확정", len(r.Criticals))),
			summary,
			colorize(clr, ansiDim, "| "+filterNote))

		if r.HWCrossConfirmed {
			b.WriteString("    * " + colorize(clr, ansiMagentaBold, "하드웨어 장애 교차확인 O") + " (messages·dmesg 양쪽 확인)\n")
		} else if len(r.ProblemsDmesg) > 0 && len(r.Criticals) == 0 {
			b.WriteString("    * " + colorize(clr, ansiMagentaBold, "dmesg 치명 하드웨어 장애") + " (messages 미기록)\n")
		}

		maxClusters := 15
		for i, c := range r.Criticals {
			if i >= maxClusters {
				fmt.Fprintf(&b, "    ... 외 %d개 클러스터 생략\n", len(r.Criticals)-maxClusters)
				break
			}
			var factorLabels []string
			for _, f := range c.Factors {
				factorLabels = append(factorLabels, f.Label)
			}
			fmt.Fprintf(&b, "    %s %s %s — %s\n",
				colorize(clr, ansiRedBold, fmt.Sprintf("[#%d]", i+1)),
				colorize(clr, ansiYellowBold, "["+groupLabel(c.PrimaryGroup)+"]"),
				colorize(clr, ansiBold, fmt.Sprintf("점수 %d", c.Score)),
				strings.Join(factorLabels, " + "),
			)
			baseFile := filepath.Base(c.File)
			if baseFile == "" || baseFile == "." {
				baseFile = "messages"
			}
			maxLines := 4
			for li, ln := range c.Lines {
				if li >= maxLines {
					fmt.Fprintf(&b, "      %s\n", colorize(clr, ansiDim, fmt.Sprintf("... 클러스터 내 외 %d줄", len(c.Lines)-maxLines)))
					break
				}
				fmt.Fprintf(&b, "      %s %s\n",
					colorize(clr, ansiDim, fmt.Sprintf("[%s:%d]", baseFile, ln.Line)),
					strings.TrimSpace(ln.Text))
			}
		}

		if len(r.ProblemsDmesg) > 0 {
			b.WriteString(renderDmesgMatches("    dmesg 치명 이상", r.ProblemsDmesg, 10, clr))
		}
	}

	// 재부팅
	if len(r.Reboots) == 0 {
		b.WriteString("  재부팅    : 보관 로그 내 흔적 없음\n")
	} else {
		fmt.Fprintf(&b, "  재부팅    : %s\n", colorize(clr, ansiMagentaBold, fmt.Sprintf("%d회 확인", len(r.Reboots))))
		for _, w := range r.Reboots {
			baseFile := filepath.Base(w.File)
			if baseFile == "" || baseFile == "." {
				baseFile = "messages"
			}
			lineDisp := fmt.Sprintf("%s:%d", baseFile, w.StartLine)
			if w.EndLine > w.StartLine {
				lineDisp = fmt.Sprintf("%s:%d~%d", baseFile, w.StartLine, w.EndLine)
			}
			fmt.Fprintf(&b, "    - [%s] %s\n", lineDisp, strings.TrimSpace(w.MarkerText))
			var probs []CtxLine
			for _, c := range w.Context {
				if c.Problem {
					probs = append(probs, c)
				}
			}
			if len(probs) == 0 {
				b.WriteString("      전후 로그에 크리티컬 이상 없음\n")
			} else {
				fmt.Fprintf(&b, "      전후 %d줄 내 크리티컬 %d건:\n", opt.RebootDepth, len(probs))
				for i, c := range probs {
					if i >= 10 {
						fmt.Fprintf(&b, "        ... 외 %d건\n", len(probs)-10)
						break
					}
					fmt.Fprintf(&b, "        [%d] %s\n", c.Line, strings.TrimSpace(c.Text))
				}
			}
		}
	}

	// 날짜 지정
	if r.Date != nil {
		dtStr := opt.DateT.Format("2006-01-02")
		if !r.Date.Present {
			fmt.Fprintf(&b, "  %s 로그 : 없음\n", dtStr)
		} else if len(r.Date.Criticals) == 0 {
			fmt.Fprintf(&b, "  %s 로그 : 있음, 크리티컬 이상 없음\n", dtStr)
		} else {
			fmt.Fprintf(&b, "  %s 로그 : %s\n", dtStr, colorize(clr, ansiRedBold, fmt.Sprintf("크리티컬 %d건", len(r.Date.Criticals))))
			for i, c := range r.Date.Criticals {
				if i >= 10 {
					fmt.Fprintf(&b, "      ... 외 %d건\n", len(r.Date.Criticals)-10)
					break
				}
				if len(c.Lines) > 0 {
					fmt.Fprintf(&b, "      [점수 %d] %s\n", c.Score, strings.TrimSpace(c.Lines[0].Text))
				}
			}
		}
	}

	// sar
	if !opt.NoSar {
		if r.SarErr != nil {
			fmt.Fprintf(&b, "  사용량(sar): %s — %v\n", colorize(clr, ansiYellowBold, "수집 실패"), r.SarErr)
		} else if r.Sar == nil || r.Sar.Days == 0 {
			b.WriteString("  사용량(sar): 데이터 없음 (sysstat 미수집 또는 파일 없음)\n")
		} else {
			fmt.Fprintf(&b, "  사용량(sar): %d일치\n", r.Sar.Days)
			fmt.Fprintf(&b, "    CPU 평균 %.1f%% (피크 %.1f%%, 표본 %d)  /  MEM 평균 %.1f%% (피크 %.1f%%, 표본 %d)\n",
				r.Sar.CPU.Avg, r.Sar.CPU.Peak, r.Sar.CPU.Samples,
				r.Sar.Mem.Avg, r.Sar.Mem.Peak, r.Sar.Mem.Samples)
			b.WriteString(renderRanges(fmt.Sprintf("    CPU %.0f%%+ 구간", opt.Threshold), r.Sar.CPU.Ranges, clr))
			b.WriteString(renderRanges(fmt.Sprintf("    MEM %.0f%%+ 구간", opt.Threshold), r.Sar.Mem.Ranges, clr))
		}
	}

	return b.String()
}

func renderDmesgMatches(title string, ms []LogMatch, limit int, clr bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s:\n", colorize(clr, ansiMagentaBold, title))
	start := 0
	if len(ms) > limit {
		start = len(ms) - limit
	}
	for _, m := range ms[start:] {
		fmt.Fprintf(&b, "      %s\n", strings.TrimSpace(m.Text))
	}
	if start > 0 {
		fmt.Fprintf(&b, "      (총 %d건 중 최근 %d건 표시)\n", len(ms), limit)
	}
	return b.String()
}

func renderRanges(title string, ranges []SarRange, clr bool) string {
	var b strings.Builder
	if len(ranges) == 0 {
		fmt.Fprintf(&b, "%s: 없음\n", title)
		return b.String()
	}
	fmt.Fprintf(&b, "%s: %s\n", title, colorize(clr, ansiRedBold, fmt.Sprintf("%d건", len(ranges))))
	for i, rg := range ranges {
		if i >= 20 {
			fmt.Fprintf(&b, "      ... 외 %d건\n", len(ranges)-20)
			break
		}
		if rg.Start == rg.End {
			fmt.Fprintf(&b, "      %s %s (%.1f%%)\n", rg.Date, rg.Start, rg.Peak)
		} else {
			fmt.Fprintf(&b, "      %s %s~%s (피크 %.1f%%)\n", rg.Date, rg.Start, rg.End, rg.Peak)
		}
	}
	return b.String()
}
