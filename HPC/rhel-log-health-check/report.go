package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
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
	Time       time.Time // 묶음 안 첫 마커 시각(대상 호스트 현지 시각)
	EndTime    time.Time
	Markers    int
	Weak       bool   // rsyslogd/syslogd 시작 줄만 있음(서비스 재시작일 수 있음)
	Unclean    bool   // 앞에 정상 종료 기록이 없음
	InLast     string // last 기록 유무: "yes"/"no"/""(대조 안 함)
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
	Warnings            []WarnIncident
	HWCrossConfirmed    bool
	FilteredCount       int
	BelowThresholdCount int
	Reboots             []RebootWindow
	LastChecked         bool
	LastBoots           []LastBoot
	LogSince            time.Time // 검사한 로그 중 가장 오래된 기록 시각
	LoginUser           string    // 원격 접속 계정(id -un)
	MsgNoRead           bool      // messages 파일이 있지만 읽을 권한이 없음
	MsgMissing          bool      // messages 파일이 없거나 그 폴더에 들어갈 수 없음
	MsgEmpty            bool      // 검사할 로그 파일이 모두 비어 있음
	RotScanned          int       // 검사한 로테이션 파일 수
	RotTotal            int       // 보관된 로테이션 파일 수
	Date                *DateResult
	Sar                 *SarResult
	SarErr              error
}

// ---- ANSI 색상 및 폭 정렬 ----

const (
	ansiReset = "\033[0m"
	ansiBold  = "\033[1m"
	ansiDim   = "\033[2m"
	// 굵게+색을 ';' 없이 두 시퀀스로 쓴다: csh 터미널에 붙여넣을 때 ';'가 명령 구분자가 되지 않게.
	ansiRedBold     = "\033[1m\033[31m"
	ansiGreenBold   = "\033[1m\033[32m"
	ansiYellowBold  = "\033[1m\033[33m"
	ansiCyanBold    = "\033[1m\033[36m"
	ansiMagentaBold = "\033[1m\033[35m"
)

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// stripANSI는 저장용 텍스트에서 ANSI 제어 시퀀스를 제거한다.
func stripANSI(s string) string {
	return ansiRE.ReplaceAllString(s, "")
}

// toolANSI는 이 도구가 직접 쓰는 색상 코드다. pasteSafe는 이것만 남기고 로그 원문에서 온 제어문자는 보이는 표기로 바꾼다.
var toolANSI = []string{ansiReset, ansiBold, ansiDim, "\033[31m", "\033[32m", "\033[33m", "\033[35m", "\033[36m"}

// pasteSafe는 출력 각 줄을 셸 주석("# ...")으로 만든다. 리포트를 실수로 터미널에 붙여넣어도
// 로그 원문에 섞인 ; | $( ) ` > 등이 명령으로 실행되지 않는다. 로그에서 온 ESC·CR 등 제어문자는
// \xNN 표기로 바꿔 화면 조작(클립보드 설정, 줄 덮어쓰기 등)도 막는다.
// csh/tcsh는 대화형 입력에서 '#'를 주석으로 보지 않으므로(줄 전체가 '#' 명령이 됨), 명령을 이어 붙이거나
// 다시 불러올 수 있는 문자(; | & < > ` !)는 전각 문자로 바꿔 '#' 한 명령 밖으로 아무것도 실행되지 않게 한다.
func pasteSafe(s string) string {
	s = strings.ToValidUTF8(s, "?")
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
		l = sanitizeLine(l)
		if stripANSI(l) == "" {
			b.WriteString("#" + l + "\n")
			continue
		}
		b.WriteString("# " + l + "\n")
	}
	return b.String()
}

// sanitizeLine은 한 줄에서 화면·셸을 조작할 수 있는 문자를 보이는 표기로 바꾼다(도구 자체 색상 코드는 유지).
func sanitizeLine(l string) string {
	var b strings.Builder
	for i := 0; i < len(l); {
		if l[i] == 0x1b {
			kept := false
			for _, c := range toolANSI {
				if strings.HasPrefix(l[i:], c) {
					b.WriteString(c)
					i += len(c)
					kept = true
					break
				}
			}
			if kept {
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(l[i:])
		i += size
		switch {
		case r == '\t':
			// 탭은 공백으로: 붙여넣을 때 bash 자동완성(가능한 항목 표시 y/n 질문)이 다음 줄 첫 글자 '#'를 먹는 것을 막는다.
			b.WriteString("    ")
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			fmt.Fprintf(&b, "\\x%02x", r)
		case (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x2028 || r == 0x2029:
			fmt.Fprintf(&b, "\\u%04x", r)
		case r == ';' || r == '|' || r == '&' || r == '<' || r == '>' || r == '`' || r == '!':
			// csh 대화형 붙여넣기 대비: 명령 구분·파이프·백그라운드·리다이렉트·명령 치환·히스토리 재실행 차단.
			b.WriteRune(r - 0x21 + 0xFF01)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// progressLine은 진행·안내 메시지(stderr)를 셸 주석 한 줄로 만든다.
func progressLine(format string, a ...any) string {
	return strings.TrimSuffix(pasteSafe(fmt.Sprintf(format, a...)), "\n")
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

// isHostNoLog는 messages를 읽지 못해 이상 유무를 말할 수 없는 호스트다. 다른 곳에서 찾은 크리티컬이 있으면 그쪽이 먼저다.
func isHostNoLog(r *HostReport) bool {
	return r != nil && r.Err == nil && !isHostCritical(r) && noLogReason(r) != ""
}

// noLogReason은 messages를 읽지 못한 이유와 할 일을 한 줄로 낸다. 읽었으면 빈 문자열.
func noLogReason(r *HostReport) string {
	switch {
	case r.MsgNoRead:
		who := r.LoginUser
		if who == "" {
			who = "?"
		}
		return fmt.Sprintf("접속 계정(%s)이 messages 로그를 읽을 권한이 없어 로그·재부팅 확인이 비어 있습니다. root로 접속하도록 gossh 설정을 확인하세요.", who)
	case r.MsgMissing:
		return "messages 로그 파일을 찾을 수 없어 로그·재부팅을 확인하지 못했습니다. rsyslog가 설치·실행 중인지, 설정의 messages_path가 맞는지 확인하세요."
	case r.MsgEmpty:
		return "messages 로그가 비어 있어 로그·재부팅을 확인하지 못했습니다. rsyslog가 실행 중인지, 디스크가 가득 차지 않았는지 확인하세요."
	}
	return ""
}

func isHostWarn(r *HostReport) bool {
	return r != nil && r.Err == nil && !isHostCritical(r) && !isHostNoLog(r) && len(r.Warnings) > 0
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
	if opt.AllLogs || opt.Rotated < 0 {
		logRange = "현재 + 보관 로테이션 전체"
	} else if opt.Rotated > 0 {
		logRange = fmt.Sprintf("현재 + 최근 로테이션 %d개", opt.Rotated)
	}
	rbDesc := fmt.Sprintf("최근 1회 (전후 %d줄)", opt.RebootDepth)
	if opt.AllReboots {
		rbDesc = fmt.Sprintf("전체 (전후 %d줄)", opt.RebootDepth)
	}

	criteria := "크리티컬(내부 가중치 검증) + 경고(횟수만 참고)"
	if opt.NoWarn {
		criteria = "크리티컬 전용(경고성 제외·내부 가중치 검증)"
	}
	fmt.Fprintf(&b, "대상 호스트: %d대  /  판정 기준: %s  /  로그 범위: %s\n",
		len(reports), criteria, logRange)
	if !opt.NoSar {
		fmt.Fprintf(&b, "재부팅: %s  /  sar 범위: %s ~ %s (임계값 %.0f%%)\n",
			rbDesc, opt.FromT.Format("2006-01-02"), opt.ToT.Format("2006-01-02"), opt.Threshold)
	} else {
		fmt.Fprintf(&b, "재부팅: %s  /  sar: 생략\n", rbDesc)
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

	var critCnt, warnCnt, noLogCnt, okCnt, errCnt, tamperCnt, lastMissCnt int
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
			if lastCount(r.LastBoots, LastMissing) > 0 {
				lastMissCnt++
			}
			if isHostCritical(r) {
				critCnt++
			} else if isHostNoLog(r) {
				noLogCnt++
			} else if isHostWarn(r) {
				warnCnt++
			} else {
				okCnt++
			}
		}
	}

	warnPart := ""
	if !opt.NoWarn {
		warnPart = colorize(clr, ansiYellowBold, fmt.Sprintf("WARN %d대", warnCnt)) + "  /  "
	}
	summaryLine := fmt.Sprintf("\n[전체 요약] %s  /  %s%s  /  %s",
		colorize(clr, ansiRedBold, fmt.Sprintf("CRITICAL %d대", critCnt)),
		warnPart,
		colorize(clr, ansiGreenBold, fmt.Sprintf("OK %d대", okCnt)),
		colorize(clr, ansiYellowBold, fmt.Sprintf("접속실패 %d대", errCnt)),
	)
	if noLogCnt > 0 {
		summaryLine += "  /  " + colorize(clr, ansiYellowBold, fmt.Sprintf("로그 못 읽음 %d대", noLogCnt))
	}
	if tamperCnt > 0 {
		summaryLine += "  /  " + colorize(clr, ansiYellowBold, fmt.Sprintf("설치파일 수정의심 %d대(경고)", tamperCnt))
	}
	if lastMissCnt > 0 {
		summaryLine += "  /  " + colorize(clr, ansiRedBold, fmt.Sprintf("last엔 있는데 로그에 부팅 흔적 없는 호스트 %d대", lastMissCnt))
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

	return pasteSafe(b.String())
}

func renderSummaryTable(reports []*HostReport, opt Options, clr bool) string {
	thLabel := fmt.Sprintf("%.0f%%+ 최신시점", opt.Threshold)
	headers := []string{"호스트", "상태", "OS설치일", "크리티컬", "경고", "최고의심률", "주요태그", "HW연관", "재부팅", "CPU(평균/피크)", "MEM(평균/피크)", thLabel}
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
		} else if isHostNoLog(r) {
			status = colorize(clr, ansiYellowBold, "NO_LOG")
		} else if isHostWarn(r) {
			status = colorize(clr, ansiYellowBold, "WARN")
		}

		installDt := "-"
		if r.Err == nil && r.OSInstall.Date != "" {
			if len(r.OSInstall.Warnings) > 0 {
				installDt = colorize(clr, ansiYellowBold, r.OSInstall.Date+"(?)")
			} else {
				installDt = r.OSInstall.Date
			}
		}

		critStr := "-"
		warnStr := "-"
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
			} else if !isHostNoLog(r) {
				critStr = "0건"
			}
			if !opt.NoWarn && (len(r.Warnings) > 0 || !isHostNoLog(r)) {
				warnStr = fmt.Sprintf("%d종", len(r.Warnings))
				if len(r.Warnings) > 0 {
					warnStr = colorize(clr, ansiYellowBold, warnStr)
				}
			}
			if mc := maxConfidence(r); mc > 0 {
				confStr = colorize(clr, ansiRedBold, fmt.Sprintf("%d%%", mc))
			}
			tagStr = formatSummaryTags(r)
			if hasConfirmedHW(r) {
				hwStr = colorize(clr, ansiMagentaBold, "O")
			}
			if len(r.Reboots) > 0 || !isHostNoLog(r) {
				rbStr = fmt.Sprintf("%d회", len(r.Reboots))
			}
			if n := lastCount(r.LastBoots, LastMissing); n > 0 {
				rbStr += colorize(clr, ansiRedBold, fmt.Sprintf("(미탐%d)", n))
			}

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
			warnStr,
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
	} else if isHostNoLog(r) {
		badge = colorize(clr, ansiYellowBold, "[NO_LOG]")
	} else if isHostWarn(r) {
		badge = colorize(clr, ansiYellowBold, "[WARN]")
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
	fmt.Fprintf(&b, "  OS 정보   : %s  /  OS 설치일: %s\n", osDisp, installDisp)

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
	if isHostNoLog(r) {
		fmt.Fprintf(&b, "  크리티컬  : %s\n", colorize(clr, ansiYellowBold, "확인 못 함 (로그를 읽지 못함)"))
	} else if totalCritCount == 0 {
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

	if !opt.NoWarn {
		b.WriteString(renderWarnings(r, clr))
	}

	// 재부팅
	b.WriteString(renderReboots(r, opt, clr))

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

var lastStatusText = map[string]string{
	LastMatched:    "로그에서 부팅 확인",
	LastMissing:    "[주의] 검사한 로그 기간 안인데 부팅 마커 없음 (패턴 미탐 또는 로그 유실 의심)",
	LastNotScanned: "검사 범위 밖 (남은 로테이션을 다 보지 않음 — -all-logs 또는 -rotated -1 로 전체 검사)",
	LastExpired:    "로그 보관 기간 밖 (logrotate로 이미 삭제된 기간)",
	LastUnknown:    "판단 불가 (로그를 읽지 못했거나 시각을 해석하지 못함)",
}

// renderWarnings는 경고를 종류별 두 줄(횟수·기간·장치, 가장 최근 로그)로 그린다.
func renderWarnings(r *HostReport, clr bool) string {
	if len(r.Warnings) == 0 && noLogReason(r) != "" {
		return "  경고      : 확인 못 함\n"
	}
	if len(r.Warnings) == 0 {
		return "  경고      : 없음\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  경고      : %s (크리티컬 아님·참고용)\n", colorize(clr, ansiYellowBold, fmt.Sprintf("%d종", len(r.Warnings))))
	for i, w := range r.Warnings {
		if i >= 25 {
			fmt.Fprintf(&b, "    ... 외 %d종 생략\n", len(r.Warnings)-25)
			break
		}
		span := w.LastTime
		if w.FirstTime != "" && w.FirstTime != w.LastTime {
			span = w.FirstTime + " ~ " + w.LastTime
		}
		if w.FromDmesg {
			span = strings.TrimSpace(span + " dmesg에만 있음")
		}
		if span != "" {
			span = " (" + span + ")"
		}
		fmt.Fprintf(&b, "    (경고) %s %s%s — %s\n",
			colorize(clr, ansiYellowBold, "["+w.Tag+"]"),
			colorize(clr, ansiBold, fmt.Sprintf("%d건", w.Count)), span, w.Hint)
		if ks := topKeys(w.Keys, 5); ks != "" {
			fmt.Fprintf(&b, "      대상: %s\n", ks)
		}
		loc := filepath.Base(w.Last.File)
		if w.Last.Line > 0 {
			loc = fmt.Sprintf("%s:%d", loc, w.Last.Line)
		}
		fmt.Fprintf(&b, "      최근: %s %s\n", colorize(clr, ansiDim, "["+loc+"]"), clip(strings.TrimSpace(w.Last.Text), 200))
	}
	return b.String()
}

func topKeys(m map[string]int, max int) string {
	ks := sortedKeys(m)
	if len(ks) == 0 || (len(ks) == 1 && ks[0] == "") {
		return ""
	}
	sort.SliceStable(ks, func(i, j int) bool { return m[ks[i]] > m[ks[j]] })
	var parts []string
	for i, k := range ks {
		if i >= max {
			parts = append(parts, fmt.Sprintf("외 %d곳", len(ks)-max))
			break
		}
		parts = append(parts, fmt.Sprintf("%s %d건", clip(k, 60), m[k]))
	}
	return strings.Join(parts, ", ")
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

func fmtT(t time.Time) string {
	if t.IsZero() {
		return "시각 미상"
	}
	return t.Format("2006-01-02 15:04:05")
}

// renderReboots는 로그 재부팅 마커와 last(wtmp) 대조 결과를 그린다.
func renderReboots(r *HostReport, opt Options, clr bool) string {
	var b strings.Builder
	why := noLogReason(r)
	if why != "" {
		fmt.Fprintf(&b, "  %s\n", colorize(clr, ansiYellowBold, "[주의] "+why))
	}
	scope := fmt.Sprintf("로테이션 %d/%d 검사", r.RotScanned, r.RotTotal)
	if !r.LogSince.IsZero() {
		scope += ", 가장 오래된 기록 " + fmtT(r.LogSince)
	}
	if len(r.Reboots) == 0 && why != "" {
		fmt.Fprintf(&b, "  재부팅    : 확인 못 함 [%s]\n", scope)
	} else if len(r.Reboots) == 0 {
		fmt.Fprintf(&b, "  재부팅    : 보관 로그 내 흔적 없음 [%s]\n", scope)
	} else {
		fmt.Fprintf(&b, "  재부팅    : %s [%s]\n", colorize(clr, ansiMagentaBold, fmt.Sprintf("%d회 확인", len(r.Reboots))), scope)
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
			if w.Weak {
				if w.InLast == "no" {
					b.WriteString("      * rsyslog 시작 줄만 있고 last에 재부팅 기록 없음 → rsyslog 서비스 재시작으로 보임\n")
				} else {
					b.WriteString("      * rsyslog 시작 줄만 있음 (서비스 재시작일 수도 있음)\n")
				}
			} else if w.InLast == "no" {
				b.WriteString("      * last에 같은 시각 재부팅 기록 없음 (wtmp 로테이션/초기화 확인)\n")
			}
			if w.Unclean {
				fmt.Fprintf(&b, "      * %s\n", colorize(clr, ansiYellowBold, "앞에 정상 종료 기록 없음 (전원 차단·강제 리셋·패닉 의심)"))
			}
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

	if !r.LastChecked {
		return b.String()
	}
	if len(r.LastBoots) == 0 {
		b.WriteString("  last 대조 : wtmp 재부팅 기록 없음 (또는 last 실행 불가)\n")
		return b.String()
	}
	missing := lastCount(r.LastBoots, LastMissing)
	missStr := fmt.Sprintf("미탐·유실 의심 %d", missing)
	if missing > 0 {
		missStr = colorize(clr, ansiRedBold, missStr)
	}
	fmt.Fprintf(&b, "  last 대조 : 재부팅 %d건 — 로그 확인 %d / %s / 검사 범위 밖 %d / 보관 기간 밖 %d\n",
		len(r.LastBoots), lastCount(r.LastBoots, LastMatched), missStr,
		lastCount(r.LastBoots, LastNotScanned), lastCount(r.LastBoots, LastExpired))
	shown := 0
	for _, lb := range r.LastBoots {
		// 미탐 의심은 모두, 나머지는 최근 10건까지
		if lb.Status != LastMissing && shown >= 10 {
			continue
		}
		fmt.Fprintf(&b, "    - %s  %s\n", fmtT(lb.Time), lastStatusText[lb.Status])
		shown++
	}
	if hidden := len(r.LastBoots) - shown; hidden > 0 {
		fmt.Fprintf(&b, "    ... 외 %d건\n", hidden)
	}
	return b.String()
}
