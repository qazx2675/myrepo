package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---- 공유 타입 ----

type CtxLine struct {
	Line    int
	Text    string
	Problem bool
	Tag     string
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
	Criticals []TagIncident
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

type InstallFileTamper struct {
	Path   string
	Reason string
}

type OSInstallInfo struct {
	Date     string
	Warnings []InstallFileTamper
}

type HostReport struct {
	Host                string
	Err                 error
	OSRelease           string
	OSInstall           OSInstallInfo
	Criticals           []TagIncident
	UnlinkedDmesg       []DmesgIncident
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

func maxConfidence(r *HostReport) int {
	best := 0
	for _, c := range r.Criticals {
		if c.Confidence > best {
			best = c.Confidence
		}
	}
	for _, d := range r.UnlinkedDmesg {
		if d.Confidence > best {
			best = d.Confidence
		}
	}
	return best
}

func isHostCritical(r *HostReport) bool {
	return r != nil && r.Err == nil && (len(r.Criticals) > 0 || len(r.UnlinkedDmesg) > 0)
}

func hasConfirmedHW(r *HostReport) bool {
	if r == nil || r.Err != nil {
		return false
	}
	for _, c := range r.Criticals {
		if isHWTag(c.Tag) {
			return true
		}
	}
	for _, d := range r.UnlinkedDmesg {
		if isHWTag(d.Tag) {
			return true
		}
	}
	return false
}

func hasAnyLinkedDmesg(r *HostReport) bool {
	if r == nil {
		return false
	}
	for _, c := range r.Criticals {
		if len(c.LinkedDmesg) > 0 {
			return true
		}
	}
	return false
}

func uniqueTags(r *HostReport) []string {
	seen := map[string]bool{}
	var tags []string
	for _, c := range r.Criticals {
		if c.Tag != "" && !seen[c.Tag] {
			seen[c.Tag] = true
			tags = append(tags, c.Tag)
		}
	}
	for _, d := range r.UnlinkedDmesg {
		if d.Tag != "" && !seen[d.Tag] {
			seen[d.Tag] = true
			tags = append(tags, d.Tag)
		}
	}
	return tags
}

func formatSummaryTags(r *HostReport) string {
	tags := uniqueTags(r)
	if len(tags) == 0 {
		return "-"
	}
	if len(tags) == 1 {
		return "[" + tags[0] + "]"
	}
	if len(tags) == 2 {
		return "[" + tags[0] + "] [" + tags[1] + "]"
	}
	return fmt.Sprintf("[%s] [%s] 외 %d", tags[0], tags[1], len(tags)-2)
}

func shortTime(t string) string {
	// "09:00:01" -> "09:00" (AM/PM 포함 시 유지)
	if strings.Contains(t, " ") {
		return t
	}
	parts := strings.Split(t, ":")
	if len(parts) >= 2 {
		return parts[0] + ":" + parts[1]
	}
	return t
}

func shortDate(d string) string {
	if len(d) >= 10 && d[4] == '-' && d[7] == '-' {
		return d[5:10]
	}
	return d
}

func formatRangeCompact(kind string, rg SarRange) string {
	sd := shortDate(rg.Date)
	st := shortTime(rg.Start)
	en := shortTime(rg.End)
	if st == en {
		return fmt.Sprintf("%s %s %s", kind, sd, st)
	}
	return fmt.Sprintf("%s %s %s~%s", kind, sd, st, en)
}

func sarTimeToSec(t string) int {
	fields := strings.Fields(strings.TrimSpace(t))
	if len(fields) == 0 {
		return 0
	}
	parts := strings.Split(fields[0], ":")
	if len(parts) < 2 {
		return 0
	}
	hh, _ := strconv.Atoi(parts[0])
	mm, _ := strconv.Atoi(parts[1])
	ss := 0
	if len(parts) >= 3 {
		ss, _ = strconv.Atoi(parts[2])
	}
	if len(fields) >= 2 {
		ap := strings.ToUpper(fields[1])
		if ap == "AM" && hh == 12 {
			hh = 0
		} else if ap == "PM" && hh < 12 {
			hh += 12
		}
	}
	return hh*3600 + mm*60 + ss
}

func formatLatestHighUsage(sar *SarResult) string {
	if sar == nil || sar.Days == 0 {
		return "-"
	}
	total := len(sar.CPU.Ranges) + len(sar.Mem.Ranges)
	if total == 0 {
		return "-"
	}
	var bestKind string
	var bestRange SarRange
	hasBest := false

	if len(sar.CPU.Ranges) > 0 {
		bestKind = "CPU"
		bestRange = sar.CPU.Ranges[len(sar.CPU.Ranges)-1]
		hasBest = true
	}
	if len(sar.Mem.Ranges) > 0 {
		lastMem := sar.Mem.Ranges[len(sar.Mem.Ranges)-1]
		if !hasBest || lastMem.Date > bestRange.Date || (lastMem.Date == bestRange.Date && sarTimeToSec(lastMem.End) > sarTimeToSec(bestRange.End)) {
			bestKind = "MEM"
			bestRange = lastMem
		}
	}
	s := formatRangeCompact(bestKind, bestRange)
	if total > 1 {
		s += fmt.Sprintf(" 외 %d", total-1)
	}
	return s
}

func countCriticalByGroup(cs []TagIncident, ds []DmesgIncident) map[string]int {
	m := map[string]int{}
	for _, c := range cs {
		if c.Group != "" {
			m[c.Group]++
		} else {
			m["uncategorized"]++
		}
	}
	for _, d := range ds {
		if d.Group != "" {
			m[d.Group]++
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

// RenderReport은 상단 호스트별 상세 리포트와 하단 요약 표·90%+ 고부하 시점 요약을 생성한다.
func RenderReport(reports []*HostReport, opt Options) string {
	clr := opt.useColor
	var b strings.Builder

	title := "================ RHEL/Rocky 크리티컬 장애·사용량 점검 리포트 ================"
	b.WriteString(colorize(clr, ansiCyanBold, title) + "\n")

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

	fmt.Fprintf(&b, "대상 호스트: %d대  |  판정 기준: 크리티컬 전용(경고성 제외·내부 가중치 검증)  |  로그 범위: %s\n",
		len(reports), logRange)
	if !opt.NoSar {
		fmt.Fprintf(&b, "재부팅: %s  |  sar 범위: %s ~ %s (임계값 %.0f%%)\n",
			rbDesc, opt.FromT.Format("2006-01-02"), opt.ToT.Format("2006-01-02"), opt.Threshold)
	} else {
		fmt.Fprintf(&b, "재부팅: %s  |  sar: 생략\n", rbDesc)
	}
	if opt.hasDate {
		fmt.Fprintf(&b, "특정일 지정 검사: %s\n", opt.DateT.Format("2006-01-02"))
	}

	b.WriteString("\n" + colorize(clr, ansiDim, strings.Repeat("=", 86)) + "\n")

	for _, r := range reports {
		if r == nil {
			continue
		}
		b.WriteString(renderHost(r, opt, clr))
	}

	b.WriteString("\n" + colorize(clr, ansiDim, strings.Repeat("=", 86)) + "\n")

	var critCnt, okCnt, errCnt, tamperCnt int
	for _, r := range reports {
		if r == nil {
			continue
		}
		if r.Err != nil {
			errCnt++
		} else {
			if len(r.OSInstall.Warnings) > 0 {
				tamperCnt++
			}
			if isHostCritical(r) {
				critCnt++
			} else {
				okCnt++
			}
		}
	}

	summaryLine := fmt.Sprintf("\n[전체 요약] %s  |  %s  |  %s",
		colorize(clr, ansiRedBold, fmt.Sprintf("CRITICAL %d대", critCnt)),
		colorize(clr, ansiGreenBold, fmt.Sprintf("OK %d대", okCnt)),
		colorize(clr, ansiYellowBold, fmt.Sprintf("접속실패 %d대", errCnt)),
	)
	if tamperCnt > 0 {
		summaryLine += "  |  " + colorize(clr, ansiYellowBold, fmt.Sprintf("설치파일 수정의심 %d대(경고)", tamperCnt))
	}
	b.WriteString(summaryLine + "\n\n")

	b.WriteString(renderSummaryTable(reports, opt, clr))

	if !opt.NoSar {
		b.WriteString(renderHighUsageSummary(reports, opt, clr))
	}

	if critCnt > 0 {
		b.WriteString("\n" + colorize(clr, ansiYellowBold,
			"※ 안내: 표시된 조치 힌트는 로그 패턴 기반 추정으로 오진/환경 차이가 있을 수 있으므로, 반드시 추가 확인 과정을 거쳐 조치하세요.") + "\n")
	}

	return b.String()
}

func renderSummaryTable(reports []*HostReport, opt Options, clr bool) string {
	thLabel := fmt.Sprintf("%.0f%%+ 최신시점", opt.Threshold)
	headers := []string{"호스트", "상태", "OS설치일", "크리티컬", "최고의심률", "주요태그", "HW연관", "재부팅", "CPU(평균/피크)", "MEM(평균/피크)", thLabel}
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
		if r.Err == nil && r.OSInstall.Date != "" {
			if len(r.OSInstall.Warnings) > 0 {
				installDt = colorize(clr, ansiYellowBold, r.OSInstall.Date+"(!)")
			} else {
				installDt = r.OSInstall.Date
			}
		}

		critStr := "-"
		confStr := "-"
		tagStr := "-"
		hwStr := "-"
		rbStr := "-"
		cpuStr := "-"
		memStr := "-"
		highStr := "-"

		if r.Err == nil {
			nCrit := len(r.Criticals) + len(r.UnlinkedDmesg)
			if nCrit > 0 {
				critStr = colorize(clr, ansiRedBold, fmt.Sprintf("%d건", nCrit))
			} else {
				critStr = "0건"
			}
			if mc := maxConfidence(r); mc > 0 {
				confStr = colorize(clr, ansiRedBold, fmt.Sprintf("%d%%", mc))
			}
			tagStr = formatSummaryTags(r)
			if hasConfirmedHW(r) {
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
				if hs := formatLatestHighUsage(r.Sar); hs != "-" {
					highStr = colorize(clr, ansiYellowBold, hs)
				}
			}
		}

		rows = append(rows, []string{
			colorize(clr, ansiCyanBold, r.Host),
			status,
			installDt,
			critStr,
			confStr,
			tagStr,
			hwStr,
			rbStr,
			cpuStr,
			memStr,
			highStr,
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

	hdrCols := make([]string, len(headers))
	for i, h := range headers {
		hdrCols[i] = colorize(clr, ansiBold, h)
	}
	writeRow(hdrCols)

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

func formatRangesInline(ranges []SarRange) string {
	var parts []string
	for i, rg := range ranges {
		if i >= 10 {
			parts = append(parts, fmt.Sprintf("... 외 %d건", len(ranges)-10))
			break
		}
		if rg.Start == rg.End {
			parts = append(parts, fmt.Sprintf("%s %s (%.1f%%)", rg.Date, rg.Start, rg.Peak))
		} else {
			parts = append(parts, fmt.Sprintf("%s %s~%s (피크 %.1f%%)", rg.Date, rg.Start, rg.End, rg.Peak))
		}
	}
	return strings.Join(parts, ", ")
}

func renderHighUsageSummary(reports []*HostReport, opt Options, clr bool) string {
	var items []string
	for _, r := range reports {
		if r == nil || r.Err != nil || r.Sar == nil || r.Sar.Days == 0 {
			continue
		}
		if len(r.Sar.CPU.Ranges) == 0 && len(r.Sar.Mem.Ranges) == 0 {
			continue
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "  - %s:\n", colorize(clr, ansiCyanBold, r.Host))
		if len(r.Sar.CPU.Ranges) > 0 {
			fmt.Fprintf(&sb, "      %s %s\n",
				colorize(clr, ansiRedBold, fmt.Sprintf("CPU %.0f%%+:", opt.Threshold)),
				formatRangesInline(r.Sar.CPU.Ranges))
		}
		if len(r.Sar.Mem.Ranges) > 0 {
			fmt.Fprintf(&sb, "      %s %s\n",
				colorize(clr, ansiRedBold, fmt.Sprintf("MEM %.0f%%+:", opt.Threshold)),
				formatRangesInline(r.Sar.Mem.Ranges))
		}
		items = append(items, sb.String())
	}
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n" + colorize(clr, ansiYellowBold, fmt.Sprintf("[%.0f%%+ 고부하 발생 시점 요약]", opt.Threshold)) + "\n")
	for _, it := range items {
		b.WriteString(it)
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

	// OS 정보 및 설치일 (출처 경로는 출력하지 않음)
	installDisp := "확인 불가"
	if r.OSInstall.Date != "" {
		installDisp = r.OSInstall.Date
	}
	osDisp := r.OSRelease
	if osDisp == "" {
		osDisp = "RHEL/Rocky"
	}
	if len(r.OSInstall.Warnings) > 0 {
		installDisp = colorize(clr, ansiYellowBold, installDisp+" (수정 의심)")
	} else {
		installDisp = colorize(clr, ansiBold, installDisp)
	}
	fmt.Fprintf(&b, "  OS 정보   : %s  |  OS 설치일: %s\n", osDisp, installDisp)

	if len(r.OSInstall.Warnings) > 0 {
		b.WriteString("  " + colorize(clr, ansiYellowBold, "[경고] OS 설치일 참조 파일 수정 의심 (크리티컬 아님)") + "\n")
		for _, w := range r.OSInstall.Warnings {
			fmt.Fprintf(&b, "    - %s : %s\n",
				colorize(clr, ansiYellowBold, w.Path),
				colorize(clr, ansiYellowBold, w.Reason))
		}
	}

	// 크리티컬 장애
	filterNote := fmt.Sprintf("경고/오탐 제외 %d건, 임계미달 %d건", r.FilteredCount, r.BelowThresholdCount)
	totalCritCount := len(r.Criticals) + len(r.UnlinkedDmesg)
	if totalCritCount == 0 {
		fmt.Fprintf(&b, "  크리티컬  : %s %s\n",
			colorize(clr, ansiGreenBold, "없음"),
			colorize(clr, ansiDim, "("+filterNote+")"))
	} else {
		cnt := countCriticalByGroup(r.Criticals, r.UnlinkedDmesg)
		var grpParts []string
		for _, g := range sortedKeys(cnt) {
			grpParts = append(grpParts, fmt.Sprintf("%s %d건", groupLabel(g), cnt[g]))
		}
		fmt.Fprintf(&b, "  크리티컬  : %s (%s)  %s\n",
			colorize(clr, ansiRedBold, fmt.Sprintf("%d건 확정", totalCritCount)),
			strings.Join(grpParts, ", "),
			colorize(clr, ansiDim, "| "+filterNote))

		if hasAnyLinkedDmesg(r) {
			b.WriteString("    * " + colorize(clr, ansiMagentaBold, "dmesg 연관 장애 매칭됨") + " (각 항목 아래 ↳ 표시 참조)\n")
		}

		maxItems := 20
		for i, c := range r.Criticals {
			if i >= maxItems {
				fmt.Fprintf(&b, "    ... 외 %d건 생략\n", len(r.Criticals)-maxItems)
				break
			}
			evText := strings.Join(c.Evidence, ", ")
			countNote := ""
			if c.TotalCount >= 3 {
				if c.FirstTime != "" && c.LastTime != "" && c.FirstTime != c.LastTime {
					countNote = fmt.Sprintf(" (총 %d건, %s ~ %s)", c.TotalCount, c.FirstTime, c.LastTime)
				} else {
					countNote = fmt.Sprintf(" (총 %d건)", c.TotalCount)
				}
			}
			fmt.Fprintf(&b, "    %s %s %s — %s%s\n",
				colorize(clr, ansiRedBold, fmt.Sprintf("[#%d]", i+1)),
				colorize(clr, ansiYellowBold, "["+c.Tag+"]"),
				colorize(clr, ansiBold, fmt.Sprintf("의심 %d%%", c.Confidence)),
				evText,
				countNote,
			)

			baseFile := filepath.Base(c.File)
			if baseFile == "" || baseFile == "." {
				baseFile = "messages"
			}
			// 동일 태그 폭주(>=4건) 시 최초·최근 대표 로그만 압축 출력
			if len(c.Lines) <= 3 {
				for _, ln := range c.Lines {
					fmt.Fprintf(&b, "      %s %s\n",
						colorize(clr, ansiDim, fmt.Sprintf("[%s:%d]", baseFile, ln.Line)),
						strings.TrimSpace(ln.Text))
				}
			} else {
				first := c.Lines[0]
				last := c.Lines[len(c.Lines)-1]
				fmt.Fprintf(&b, "      %s %s\n",
					colorize(clr, ansiDim, fmt.Sprintf("[%s:%d]", baseFile, first.Line)),
					strings.TrimSpace(first.Text))
				fmt.Fprintf(&b, "      %s %s\n",
					colorize(clr, ansiDim, fmt.Sprintf("[%s:%d]", baseFile, last.Line)),
					strings.TrimSpace(last.Text))
				fmt.Fprintf(&b, "      %s\n",
					colorize(clr, ansiDim, fmt.Sprintf("... (동일 태그 총 %d건 중 최초·최근 로그만 요약 표시)", c.TotalCount)))
			}

			// 인라인 dmesg 연관 로그 출력 (최대 3건 요약)
			if len(c.LinkedDmesg) <= 3 {
				for _, dl := range c.LinkedDmesg {
					fmt.Fprintf(&b, "      %s %s\n",
						colorize(clr, ansiMagentaBold, fmt.Sprintf("↳ [dmesg 연관: %s]", dl.Reason)),
						strings.TrimSpace(dl.Text))
				}
			} else {
				for _, idx := range []int{0, 1, len(c.LinkedDmesg) - 1} {
					dl := c.LinkedDmesg[idx]
					fmt.Fprintf(&b, "      %s %s\n",
						colorize(clr, ansiMagentaBold, fmt.Sprintf("↳ [dmesg 연관: %s]", dl.Reason)),
						strings.TrimSpace(dl.Text))
				}
				fmt.Fprintf(&b, "      %s\n",
					colorize(clr, ansiDim, fmt.Sprintf("... (연관 dmesg 총 %d건 중 대표 3건만 요약 표시)", len(c.LinkedDmesg))))
			}

			// 1줄 조치 힌트 (+ 확인 안내)
			if c.Hint != "" {
				fmt.Fprintf(&b, "      %s %s\n",
					colorize(clr, ansiCyanBold, "힌트(참고용·추가확인 필수):"),
					c.Hint)
			}
		}

		// messages와 연결되지 않은 dmesg 단독 치명 로그
		if len(r.UnlinkedDmesg) > 0 {
			b.WriteString("    " + colorize(clr, ansiMagentaBold, "[dmesg 단독 검출 (messages 미기록)]") + "\n")
			for i, d := range r.UnlinkedDmesg {
				cntNote := ""
				if d.TotalCount > 1 {
					cntNote = fmt.Sprintf(" (총 %d건)", d.TotalCount)
				}
				fmt.Fprintf(&b, "    %s %s %s%s\n",
					colorize(clr, ansiRedBold, fmt.Sprintf("[#D%d]", i+1)),
					colorize(clr, ansiYellowBold, "["+d.Tag+"]"),
					colorize(clr, ansiBold, fmt.Sprintf("의심 %d%%", d.Confidence)),
					cntNote,
				)
				if len(d.Lines) <= 3 {
					for _, ln := range d.Lines {
						fmt.Fprintf(&b, "      %s\n", strings.TrimSpace(ln))
					}
				} else {
					fmt.Fprintf(&b, "      %s\n", strings.TrimSpace(d.Lines[0]))
					fmt.Fprintf(&b, "      %s\n", strings.TrimSpace(d.Lines[len(d.Lines)-1]))
					fmt.Fprintf(&b, "      %s\n", colorize(clr, ansiDim, fmt.Sprintf("... (총 %d건 중 최초·최근 로그만 요약 표시)", d.TotalCount)))
				}
				if d.Hint != "" {
					fmt.Fprintf(&b, "      %s %s\n",
						colorize(clr, ansiCyanBold, "힌트(참고용·추가확인 필수):"),
						d.Hint)
				}
			}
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
					fmt.Fprintf(&b, "        [%d][%s] %s\n", c.Line, c.Tag, strings.TrimSpace(c.Text))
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
					fmt.Fprintf(&b, "      [%s] 의심 %d%% — %s\n", c.Tag, c.Confidence, strings.TrimSpace(c.Lines[0].Text))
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
			cpuLine := "CPU 데이터 없음"
			if r.Sar.CPU.Samples > 0 {
				cpuLine = fmt.Sprintf("CPU 평균 %.1f%% (피크 %.1f%%, 표본 %d)", r.Sar.CPU.Avg, r.Sar.CPU.Peak, r.Sar.CPU.Samples)
			}
			memLine := "MEM 데이터 없음"
			if r.Sar.Mem.Samples > 0 {
				memLine = fmt.Sprintf("MEM 평균 %.1f%% (피크 %.1f%%, 표본 %d)", r.Sar.Mem.Avg, r.Sar.Mem.Peak, r.Sar.Mem.Samples)
			}
			fmt.Fprintf(&b, "    %s  /  %s\n", cpuLine, memLine)
			b.WriteString(renderRanges(fmt.Sprintf("    CPU %.0f%%+ 구간", opt.Threshold), r.Sar.CPU.Ranges, clr))
			b.WriteString(renderRanges(fmt.Sprintf("    MEM %.0f%%+ 구간", opt.Threshold), r.Sar.Mem.Ranges, clr))
		}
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
