package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---- 공유 타입 ----

type LogMatch struct {
	Line   int
	Text   string
	Groups []string
}

type CtxLine struct {
	Line    int
	Text    string
	Problem bool
	Groups  []string
}

type RebootWindow struct {
	File       string    // 마커가 있는 파일(현재 messages 또는 로테이션본)
	MarkerLine int       // 그 부팅의 첫 마커 줄번호
	MarkerText string    // 첫 마커 줄
	Time       time.Time // 첫 마커 시각(해석 실패 시 0)
	EndTime    time.Time // 마지막 마커 시각
	Markers    int       // 이 부팅에 속한 마커 줄 수
	Weak       bool      // rsyslog 시작 줄만 있음 → 서비스 재시작일 수 있음
	InLast     string    // last에 같은 시각 재부팅이 있는지: "yes"/"no"/""(미대조)
	Context    []CtxLine
}

// LastBoot는 last(wtmp)의 재부팅 1건과 로그 대조 결과다.
type LastBoot struct {
	Time   time.Time
	Status string // LastMatched / LastMissing / LastNotScanned / LastExpired / LastUnknown
}

type DateResult struct {
	Present  bool
	Problems []LogMatch
}

type SarRange struct {
	Date  string
	Start string
	End   string
	Peak  float64
}

type SarMetric struct {
	Avg     float64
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
	Host             string
	Err              error
	ProblemsMessages []LogMatch
	ProblemsDmesg    []LogMatch
	HWCrossConfirmed bool
	Reboots          []RebootWindow
	LogFiles         []string  // 재부팅 검사에 쓴 파일(최신 순)
	RotScanned       int       // 그중 로테이션 파일 수
	RotTotal         int       // 남아 있는 로테이션 파일 수
	LogSince         time.Time // 검사한 로그의 가장 오래된 기록
	LastChecked      bool
	LastBoots        []LastBoot
	LastErr          string
	Date             *DateResult
	Sar              *SarResult
	SarErr           error
}

// hasGroup은 로그 매치 목록에 특정 그룹이 있는지 본다.
func hasGroup(ms []LogMatch, group string) bool {
	for _, m := range ms {
		for _, g := range m.Groups {
			if g == group {
				return true
			}
		}
	}
	return false
}

// countByGroup은 그룹별 매치 수를 센다(한 줄이 여러 그룹이면 각각 카운트).
func countByGroup(ms []LogMatch) map[string]int {
	c := map[string]int{}
	for _, m := range ms {
		if len(m.Groups) == 0 {
			c["uncategorized"]++
			continue
		}
		for _, g := range m.Groups {
			c[g]++
		}
	}
	return c
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// RenderReport은 전체 리포트를 텍스트로 만든다.
func RenderReport(reports []*HostReport, opt Options) string {
	var b strings.Builder
	b.WriteString("================ RHEL/Rocky 로그·사용량 점검 리포트 ================\n")
	fmt.Fprintf(&b, "대상 호스트: %d대\n", len(reports))
	if !opt.NoSar {
		fmt.Fprintf(&b, "sar 범위: %s ~ %s (임계값 %.0f%%)\n", opt.FromT.Format("2006-01-02"), opt.ToT.Format("2006-01-02"), opt.Threshold)
	}
	if opt.hasDate {
		fmt.Fprintf(&b, "날짜 지정 검사: %s\n", opt.DateT.Format("2006-01-02"))
	}
	scope := "현재 messages + 남아 있는 로테이션 전체"
	if opt.Rotated == 0 {
		scope = "현재 messages만"
	} else if opt.Rotated > 0 {
		scope = fmt.Sprintf("현재 messages + 최근 로테이션 %d개", opt.Rotated)
	}
	if opt.AllReboots {
		fmt.Fprintf(&b, "재부팅: 검사 로그 내 전체 (전후 %d줄, 범위: %s)\n", opt.RebootDepth, scope)
	} else {
		fmt.Fprintf(&b, "재부팅: 최근 1회 (전후 %d줄, 범위: %s)\n", opt.RebootDepth, scope)
	}
	if !opt.NoLast {
		b.WriteString("last 대조: last(wtmp) 재부팅 기록마다 로그 부팅 마커 유무 확인\n")
	}

	// 요약
	var withProblem, withErr, withLastMissing int
	for _, r := range reports {
		if r == nil {
			continue
		}
		if r.Err != nil {
			withErr++
		}
		if len(r.ProblemsMessages) > 0 || len(r.ProblemsDmesg) > 0 {
			withProblem++
		}
		if lastCount(r.LastBoots, LastMissing) > 0 {
			withLastMissing++
		}
	}
	fmt.Fprintf(&b, "\n[요약] 로그 이상 발견 %d대 / 접속 실패 %d대", withProblem, withErr)
	if !opt.NoLast {
		fmt.Fprintf(&b, " / last엔 있는데 로그에 부팅 흔적 없는 호스트 %d대", withLastMissing)
	}
	b.WriteString("\n")
	b.WriteString(strings.Repeat("=", 66) + "\n")

	for _, r := range reports {
		if r == nil {
			continue
		}
		b.WriteString(renderHost(r, opt))
	}
	return pasteSafe(b.String())
}

// pasteSafe는 리포트를 터미널에 실수로 붙여넣어도 아무것도 실행되지 않게 만든다.
//  1. 모든 줄 앞에 "# "를 붙여 셸 주석으로 만든다. 로그 원문에는 sshd 사용자명처럼 남이 넣은
//     문자열이 섞이므로 ; | && $( ) ` > 가 들어 있으면 그대로 명령·리다이렉트로 실행될 수 있다.
//  2. 터미널 제어문자(ESC, BEL, CR 등)와 방향 바꿈 문자를 \xNN 표기로 바꾼다.
//     ESC 시퀀스는 화면 내용을 숨기거나 클립보드(OSC 52)를 바꿔 붙여넣기 내용을 조작할 수 있다.
//  3. csh/tcsh는 대화형 입력에서 '#'를 주석으로 보지 않는다(줄 전체가 '#' 명령이 됨). 그래서 명령을 이어 붙이거나
//     다시 불러올 수 있는 문자(; | & < > ` !)는 전각 문자로 바꿔 '#' 한 명령 밖으로 아무것도 실행되지 않게 한다.
func pasteSafe(s string) string {
	s = strings.ToValidUTF8(s, "?")
	var b strings.Builder
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for _, l := range lines {
		l = sanitizeLine(l)
		if l == "" {
			b.WriteString("#\n")
			continue
		}
		b.WriteString("# ")
		b.WriteString(l)
		b.WriteString("\n")
	}
	return b.String()
}

// sanitizeLine은 한 줄에서 화면·셸을 조작할 수 있는 문자를 보이는 표기로 바꾼다.
func sanitizeLine(l string) string {
	var b strings.Builder
	for _, r := range l {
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

func renderHost(r *HostReport, opt Options) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n### 호스트: %s\n", r.Host)
	if r.Err != nil {
		fmt.Fprintf(&b, "  [접속/실행 실패] %v\n", r.Err)
		return b.String()
	}

	// 로그 이상
	if len(r.ProblemsMessages) == 0 && len(r.ProblemsDmesg) == 0 {
		b.WriteString("  로그 이상: 없음\n")
	} else {
		fmt.Fprintf(&b, "  로그 이상: messages %d건, dmesg %d건\n", len(r.ProblemsMessages), len(r.ProblemsDmesg))
		cnt := countByGroup(r.ProblemsMessages)
		for _, g := range sortedKeys(cnt) {
			fmt.Fprintf(&b, "    - %s: %d건\n", g, cnt[g])
		}
		if hasGroup(r.ProblemsMessages, "hardware") || len(r.ProblemsDmesg) > 0 {
			if r.HWCrossConfirmed {
				b.WriteString("    * 하드웨어 장애: messages·dmesg 양쪽에서 확인됨 (교차확인 O)\n")
			} else if hasGroup(r.ProblemsMessages, "hardware") {
				b.WriteString("    * 하드웨어 장애: messages에만 있음 (dmesg 미검출 — 재부팅으로 dmesg가 비었을 수 있음)\n")
			} else {
				b.WriteString("    * 하드웨어 장애: dmesg에만 있음 (messages 미기록)\n")
			}
		}
		b.WriteString(renderMatches("    최근 로그 이상(messages)", r.ProblemsMessages, 15))
		if len(r.ProblemsDmesg) > 0 {
			b.WriteString(renderMatches("    dmesg 하드웨어 이상", r.ProblemsDmesg, 15))
		}
	}

	// 재부팅
	b.WriteString(renderReboots(r, opt))

	// 날짜 지정
	if r.Date != nil {
		if !r.Date.Present {
			fmt.Fprintf(&b, "  %s 로그: 없음\n", opt.DateT.Format("2006-01-02"))
		} else if len(r.Date.Problems) == 0 {
			fmt.Fprintf(&b, "  %s 로그: 있음, 이상 패턴 없음\n", opt.DateT.Format("2006-01-02"))
		} else {
			fmt.Fprintf(&b, "  %s 로그 이상: %d건\n", opt.DateT.Format("2006-01-02"), len(r.Date.Problems))
			for i, m := range r.Date.Problems {
				if i >= 15 {
					fmt.Fprintf(&b, "      ... 외 %d건\n", len(r.Date.Problems)-15)
					break
				}
				fmt.Fprintf(&b, "      %s\n", strings.TrimSpace(m.Text))
			}
		}
	}

	// sar
	if !opt.NoSar {
		if r.SarErr != nil {
			fmt.Fprintf(&b, "  사용량(sar): 수집 실패 — %v\n", r.SarErr)
		} else if r.Sar == nil || r.Sar.Days == 0 {
			b.WriteString("  사용량(sar): 데이터 없음 (sysstat 미수집 또는 파일 없음)\n")
		} else {
			fmt.Fprintf(&b, "  사용량(sar): %d일치\n", r.Sar.Days)
			fmt.Fprintf(&b, "    CPU 평균 %.1f%% (표본 %d) / MEM 평균 %.1f%% (표본 %d)\n",
				r.Sar.CPU.Avg, r.Sar.CPU.Samples, r.Sar.Mem.Avg, r.Sar.Mem.Samples)
			b.WriteString(renderRanges(fmt.Sprintf("    CPU %.0f%%+ 구간", opt.Threshold), r.Sar.CPU.Ranges))
			b.WriteString(renderRanges(fmt.Sprintf("    MEM %.0f%%+ 구간", opt.Threshold), r.Sar.Mem.Ranges))
		}
	}

	return b.String()
}

func renderMatches(title string, ms []LogMatch, limit int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s:\n", title)
	// 최근(뒤쪽) 우선: line 번호 큰 순으로, 없으면 입력 순 끝에서부터
	start := 0
	if len(ms) > limit {
		start = len(ms) - limit
	}
	shown := ms[start:]
	for _, m := range shown {
		if m.Line > 0 {
			fmt.Fprintf(&b, "      [%d] %s\n", m.Line, strings.TrimSpace(m.Text))
		} else {
			fmt.Fprintf(&b, "      %s\n", strings.TrimSpace(m.Text))
		}
	}
	if start > 0 {
		fmt.Fprintf(&b, "      (총 %d건 중 최근 %d건 표시)\n", len(ms), limit)
	}
	return b.String()
}

func renderRanges(title string, ranges []SarRange) string {
	var b strings.Builder
	if len(ranges) == 0 {
		fmt.Fprintf(&b, "%s: 없음\n", title)
		return b.String()
	}
	fmt.Fprintf(&b, "%s: %d건\n", title, len(ranges))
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

func fmtT(t time.Time) string {
	if t.IsZero() {
		return "시각 미상"
	}
	return t.Format("2006-01-02 15:04:05")
}

var lastStatusText = map[string]string{
	LastMatched:    "로그에서 부팅 확인",
	LastMissing:    "[주의] 검사한 로그 기간 안인데 부팅 마커 없음 (패턴 미탐 또는 로그 유실 의심)",
	LastNotScanned: "검사 범위 밖 (남은 로테이션을 다 보지 않음 — -rotated -1 로 전체 검사)",
	LastExpired:    "로그 보관 기간 밖 (logrotate로 이미 삭제된 기간)",
	LastUnknown:    "판단 불가 (로그 시각 형식 해석 실패)",
}

// renderReboots는 로그 재부팅 마커와 last 대조 결과를 그린다.
func renderReboots(r *HostReport, opt Options) string {
	var b strings.Builder
	scope := fmt.Sprintf("검사 파일 %d개(로테이션 %d/%d)", len(r.LogFiles), r.RotScanned, r.RotTotal)
	if !r.LogSince.IsZero() {
		scope += ", 가장 오래된 기록 " + fmtT(r.LogSince)
	}
	if len(r.Reboots) == 0 {
		fmt.Fprintf(&b, "  재부팅: 검사 로그 내 흔적 없음 [%s]\n", scope)
	} else {
		fmt.Fprintf(&b, "  재부팅: %d회 표시 [%s]\n", len(r.Reboots), scope)
		for _, w := range r.Reboots {
			fmt.Fprintf(&b, "    - %s [%s:%d] %s\n", fmtT(w.Time), filepath.Base(w.File), w.MarkerLine, strings.TrimSpace(w.MarkerText))
			if w.Weak {
				if w.InLast == "no" {
					b.WriteString("      * rsyslog 시작 줄만 있고 last에 재부팅 기록 없음 → rsyslog 서비스 재시작으로 보임\n")
				} else {
					b.WriteString("      * rsyslog 시작 줄만 있음 (서비스 재시작일 수도 있음)\n")
				}
			} else if w.InLast == "no" {
				b.WriteString("      * last에 같은 시각 재부팅 기록 없음 (wtmp 로테이션/초기화 확인)\n")
			}
			var probs []CtxLine
			for _, c := range w.Context {
				if c.Problem {
					probs = append(probs, c)
				}
			}
			if len(probs) == 0 {
				b.WriteString("      전후 로그에 이상 패턴 없음\n")
			} else {
				fmt.Fprintf(&b, "      전후 %d줄 내 이상 %d건:\n", opt.RebootDepth, len(probs))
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

	if !r.LastChecked {
		return b.String()
	}
	if r.LastErr != "" {
		fmt.Fprintf(&b, "  last 대조: %s\n", r.LastErr)
		return b.String()
	}
	if len(r.LastBoots) == 0 {
		b.WriteString("  last 대조: wtmp에 재부팅 기록 없음\n")
		return b.String()
	}
	fmt.Fprintf(&b, "  last 대조: 재부팅 %d건 — 로그 확인 %d / 미탐·유실 의심 %d / 검사 범위 밖 %d / 보관 기간 밖 %d\n",
		len(r.LastBoots), lastCount(r.LastBoots, LastMatched), lastCount(r.LastBoots, LastMissing),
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
