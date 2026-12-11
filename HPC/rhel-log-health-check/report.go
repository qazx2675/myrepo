package main

import (
	"fmt"
	"sort"
	"strings"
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
	MarkerLine int
	MarkerText string
	Context    []CtxLine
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
	if opt.AllReboots {
		fmt.Fprintf(&b, "재부팅: 보관 로그 내 전체 (전후 %d줄)\n", opt.RebootDepth)
	} else {
		fmt.Fprintf(&b, "재부팅: 최근 1회 (전후 %d줄)\n", opt.RebootDepth)
	}

	// 요약
	var withProblem, withErr int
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
	}
	fmt.Fprintf(&b, "\n[요약] 로그 이상 발견 %d대 / 접속 실패 %d대\n", withProblem, withErr)
	b.WriteString(strings.Repeat("=", 66) + "\n")

	for _, r := range reports {
		if r == nil {
			continue
		}
		b.WriteString(renderHost(r, opt))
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
	if len(r.Reboots) == 0 {
		b.WriteString("  재부팅: 보관 로그 내 흔적 없음\n")
	} else {
		fmt.Fprintf(&b, "  재부팅: %d회 확인\n", len(r.Reboots))
		for _, w := range r.Reboots {
			fmt.Fprintf(&b, "    - [line %d] %s\n", w.MarkerLine, strings.TrimSpace(w.MarkerText))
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
