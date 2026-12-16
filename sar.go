package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// buildSarCmd는 from~to 각 날짜의 sa 파일에서 CPU(sar -u)/MEM(sar -r)을 한 번의 원격 호출로 뽑는다.
// sa 파일명은 신형(saYYYYMMDD) 우선, 없으면 구형(saDD)로 떨어진다.
func buildSarCmd(cfg *Config, opt Options) string {
	var b strings.Builder
	for d := opt.FromT; !d.After(opt.ToT); d = d.AddDate(0, 0, 1) {
		label := d.Format("2006-01-02")
		f1 := fmt.Sprintf("%s/sa%s", cfg.SaDir, d.Format("20060102"))
		f2 := fmt.Sprintf("%s/sa%02d", cfg.SaDir, d.Day())
		fmt.Fprintf(&b, "f=%s; [ -f \"$f\" ] || f=%s;\n", shellQuote(f1), shellQuote(f2))
		fmt.Fprintf(&b, "if [ -f \"$f\" ]; then echo '===SAR %s==='; echo '--CPU--'; LC_ALL=C S_TIME_FORMAT=ISO sar -u -f \"$f\" 2>/dev/null; echo '--MEM--'; LC_ALL=C S_TIME_FORMAT=ISO sar -r -f \"$f\" 2>/dev/null; fi\n", label)
	}
	b.WriteString("exit 0\n")
	return subshell(b.String())
}

// parseSar는 buildSarCmd 출력을 날짜순으로 정렬 파싱해 CPU/MEM 평균·피크와 임계값 이상 구간을 계산한다.
func parseSar(out string, threshold float64) *SarResult {
	res := &SarResult{}
	sec := splitSections(out)

	var sarKeys []string
	for name := range sec {
		if strings.HasPrefix(name, "SAR ") {
			sarKeys = append(sarKeys, name)
		}
	}
	sort.Strings(sarKeys)

	for _, name := range sarKeys {
		lines := sec[name]
		date := strings.TrimSpace(strings.TrimPrefix(name, "SAR "))

		var cpuLines, memLines []string
		mode := ""
		for _, l := range lines {
			s := strings.TrimSpace(l)
			switch s {
			case "--CPU--":
				mode = "cpu"
				continue
			case "--MEM--":
				mode = "mem"
				continue
			}
			switch mode {
			case "cpu":
				cpuLines = append(cpuLines, l)
			case "mem":
				memLines = append(memLines, l)
			}
		}
		prevSamples := res.CPU.Samples + res.Mem.Samples
		parseMetric(&res.CPU, date, cpuLines, "%idle", true, threshold)
		parseMetric(&res.Mem, date, memLines, "%memused", false, threshold)
		if res.CPU.Samples+res.Mem.Samples > prevSamples {
			res.Days++
		}
	}
	finalize(&res.CPU)
	finalize(&res.Mem)
	return res
}

func isAMPM(s string) bool {
	return s == "AM" || s == "PM"
}

// parseMetric은 한 날짜의 sar 블록에서 사용률을 누적하고, 전체 피크와 임계값 이상 연속 구간을 계산한다.
// isIdle=true면 col(%idle)을 100에서 뺀 값을 사용률로 본다.
func parseMetric(m *SarMetric, date string, lines []string, col string, isIdle bool, threshold float64) {
	idx := -1
	headerHasAMPM := false
	for _, l := range lines {
		fields := strings.Fields(l)
		for i, f := range fields {
			if f == col {
				idx = i
				if len(fields) > 1 && isAMPM(fields[1]) {
					headerHasAMPM = true
				}
				break
			}
		}
		if idx >= 0 {
			break
		}
	}
	if idx < 0 {
		return
	}

	var run *SarRange
	flush := func() {
		if run != nil {
			m.Ranges = append(m.Ranges, *run)
			run = nil
		}
	}

	for _, l := range lines {
		if strings.Contains(l, "LINUX RESTART") {
			flush()
			continue
		}
		fields := strings.Fields(l)
		if len(fields) < 2 {
			continue
		}
		t := fields[0]
		if !strings.Contains(t, ":") {
			continue // 데이터 행이 아님(헤더/빈 줄 등)
		}
		if strings.HasPrefix(t, "Average") {
			continue
		}

		rowAMPM := isAMPM(fields[1])
		rowIdx := idx
		if !headerHasAMPM && rowAMPM {
			rowIdx++
		} else if headerHasAMPM && !rowAMPM {
			rowIdx--
		}
		if rowIdx < 0 || len(fields) <= rowIdx {
			continue
		}

		cpuCol := 1
		if rowAMPM {
			cpuCol = 2
			t = t + " " + fields[1]
		}
		if isIdle && !(len(fields) > cpuCol && fields[cpuCol] == "all") {
			continue // CPU는 all 집계 행만
		}

		v, err := strconv.ParseFloat(fields[rowIdx], 64)
		if err != nil {
			continue
		}
		usage := v
		if isIdle {
			usage = 100.0 - v
		}
		m.Sum += usage
		m.Samples++
		if m.Samples == 1 || usage > m.Peak {
			m.Peak = usage
		}

		if usage >= threshold {
			if run == nil {
				run = &SarRange{Date: date, Start: t, End: t, Peak: usage}
			} else {
				run.End = t
				if usage > run.Peak {
					run.Peak = usage
				}
			}
		} else {
			flush()
		}
	}
	flush()
}

func finalize(m *SarMetric) {
	if m.Samples > 0 {
		m.Avg = m.Sum / float64(m.Samples)
	}
}
