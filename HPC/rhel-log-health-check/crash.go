package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 재부팅 원인 단서: 커널 덤프(/var/crash)와 정상 종료 기록 없이 다시 켜진 재부팅.
// 패닉은 로그를 쓰기 전에 서버가 멈춰 messages에 안 남는 일이 많다. 덤프의 vmcore-dmesg.txt 에는 남는다.

// crashScript는 덤프 목록(최근 10개)과 그 안의 패닉 원인 줄을 읽는 셸 조각이다.
func crashScript(cfg *Config) string {
	var b strings.Builder
	b.WriteString("echo '===CRASH==='\n")
	if cfg.CrashDir != "" {
		fmt.Fprintf(&b, "_kd=%s\n", shellQuote(cfg.CrashDir))
	} else {
		b.WriteString("_kd=$(awk '$1==\"path\"{p=$2} END{print p}' /etc/kdump.conf 2>/dev/null)\n[ -n \"$_kd\" ] || _kd=/var/crash\n")
	}
	b.WriteString("ls -1dt \"$_kd\"/*/ 2>/dev/null | head -n 10 | while read -r _d; do\n")
	b.WriteString("  _v=''; for _x in vmcore vmcore.flat vmcore-incomplete vmcore-dmesg.txt; do [ -e \"$_d$_x\" ] && { _v=$_x; break; }; done\n")
	b.WriteString("  [ -n \"$_v\" ] || continue\n")
	b.WriteString("  echo \"DUMP|$(stat -c %Y \"$_d$_v\" 2>/dev/null)|$_v|$_d\"\n")
	b.WriteString("  _pick -Ei -- 'Trigger a crash|kernel panic|BUG:|Oops|general protection|hard LOCKUP|Hardware Error|hung_task' \"${_d}vmcore-dmesg.txt\" | tail -n 5\n")
	b.WriteString("done\n")
	return b.String()
}

type crashDump struct {
	time  time.Time
	file  string // 덤프 파일 이름
	dir   string
	lines []string
}

func parseCrash(lines []string) []crashDump {
	var out []crashDump
	for _, l := range lines {
		if strings.HasPrefix(l, "DUMP|") {
			f := strings.SplitN(l, "|", 4)
			if len(f) != 4 {
				continue
			}
			d := crashDump{file: f[2], dir: f[3]}
			if ts, err := strconv.ParseInt(f[1], 10, 64); err == nil {
				d.time = time.Unix(ts, 0)
			}
			out = append(out, d)
		} else if len(out) > 0 && strings.TrimSpace(l) != "" {
			out[len(out)-1].lines = append(out[len(out)-1].lines, l)
		}
	}
	return out
}

var sysrqCrashRE = regexp.MustCompile(`(?i)Trigger a crash|sysrq triggered crash`)

const (
	tagDump     = "OS:커널덤프"
	hintDump    = "커널이 멈춰 덤프가 남음 — vmcore-dmesg.txt 의 패닉 원인과 crash 도구로 분석, 필요하면 Red Hat 지원에 전달"
	tagUnclean  = "OS:비정상종료"
	hintUnclean = "정상 종료 기록 없이 다시 켜짐 — 전원 차단·강제 리셋·패닉 가능성, BMC/SEL 의 전원 기록과 /var/crash 확인 필요"
)

// addCrashDumps는 덤프를 리포트에 넣는다. 검사한 로그 기간 안의 덤프는 크리티컬,
// 그보다 오래된 덤프와 sysrq로 일부러 낸 덤프는 경고로 둔다.
func addCrashDumps(r *HostReport, lines []string, opt Options) {
	for _, d := range parseCrash(lines) {
		ts := "시각 미상"
		if !d.time.IsZero() {
			ts = d.time.Format("2006-01-02 15:04:05")
		}
		path := filepath.Join(d.dir, d.file)
		manual := false
		raw := []RawLogLine{}
		for _, l := range d.lines {
			manual = manual || sysrqCrashRE.MatchString(l)
			raw = append(raw, RawLogLine{File: path, Text: l})
		}
		if len(raw) == 0 {
			raw = append(raw, RawLogLine{File: path, Text: "(vmcore-dmesg.txt 없음 또는 원인 줄 없음)"})
		}
		// LogSince는 대상 호스트 현지 시각을 UTC 칸에 담은 값이라 하루 여유를 둔다.
		old := !r.LogSince.IsZero() && !d.time.IsZero() && d.time.Before(r.LogSince.Add(-24*time.Hour))
		if manual || old {
			tag, hint := tagDump+"(지난 것)", "로그 보관 기간보다 오래된 덤프 — 확인이 끝났으면 정리해 디스크 공간 확보"
			if manual {
				tag, hint = tagDump+"(수동 시험)", "sysrq 로 일부러 낸 덤프 — kdump 시험이었으면 정리"
			}
			if !opt.NoWarn {
				addWarning(r, tag, "critical_os", hint, d.dir, ts, RawLogLine{File: path, Text: path})
			}
			continue
		}
		r.Criticals = append(r.Criticals, TagIncident{
			File: path, Tag: tagDump, Group: "critical_os", Hint: hintDump, Confidence: 99,
			Evidence: []string{"덤프 생성 " + ts}, TotalCount: 1, FirstTime: ts, LastTime: ts, Lines: raw,
		})
	}
}

func addWarning(r *HostReport, tag, group, hint, key, ts string, l RawLogLine) {
	for i := range r.Warnings {
		if w := &r.Warnings[i]; w.Tag == tag {
			w.Count++
			w.Keys[key]++
			w.LastTime, w.Last = ts, l
			return
		}
	}
	r.Warnings = append(r.Warnings, WarnIncident{
		Tag: tag, Group: group, Hint: hint, Count: 1, Keys: map[string]int{key: 1}, FirstTime: ts, LastTime: ts, Last: l,
	})
}

func critTagSet(r *HostReport) map[string]bool {
	m := map[string]bool{}
	for _, t := range uniqueTags(r) {
		m[t] = true
	}
	return m
}

var (
	// 정상 종료 때 남는 줄. 태그 이름에 재부팅 계열 단어가 있어도 이 정규식은 관리 서버에서만 쓴다(원격으로 보내지 않음).
	cleanStopRE = regexp.MustCompile(`(?i)(syslogd.*exiting on signal 15|systemd-logind.*System is (?:rebooting|powering down|halting)|systemd(?:\[1\])?: (?:Reached target|Starting|Started).*(?:Shutdown|Reboot|Power-?Off|Halt)|systemd(?:\[1\])?: Stopped target Multi-User|systemd(?:\[1\])?: Shutting down\.|systemd(?:\[1\])?: Stopping System Logging Service|systemd-shutdown|shutdown\[[0-9]+\]: shutting down|init: Switching to runlevel: [06])`)
	// 앞선 종료가 깨끗하지 않았다는 부팅 직후 흔적
	recoveryRE = regexp.MustCompile(`(?i)(XFS \([^)]+\): Starting recovery|EXT[34]-fs \([^)]+\): (?:recovery complete|INFO: recovery required)|corrupted or uncleanly shut down|: recovering journal)`)
)

// markUnclean은 i번째 재부팅 앞에 정상 종료 기록이 있는지 본다. 없고 파일시스템 복구 흔적까지 있으면 크리티컬,
// 종료 기록만 없으면 경고로 둔다. 재부팅 앞 로그가 거의 없으면(로테이션 직후) 판단하지 않는다.
func markUnclean(r *HostReport, i int, opt Options) {
	w := &r.Reboots[i]
	if w.Weak || len(w.Context) == 0 {
		return
	}
	from := 0
	if i > 0 && r.Reboots[i-1].File == w.File {
		from = r.Reboots[i-1].EndLine // 앞선 재부팅의 종료 기록과 섞이지 않게
	}
	before, clean, recovered := 0, false, CtxLine{}
	for _, c := range w.Context {
		switch {
		case c.Line > from && c.Line < w.StartLine:
			before++
			clean = clean || cleanStopRE.MatchString(c.Text)
		case c.Line >= w.StartLine && recovered.Line == 0 && recoveryRE.MatchString(c.Text):
			recovered = c
		}
	}
	if clean || before < 5 {
		return
	}
	w.Unclean = true
	ts := extractSyslogTime(w.MarkerText)
	mark := RawLogLine{File: w.File, Line: w.StartLine, Text: w.MarkerText}
	if recovered.Line == 0 {
		if !opt.NoWarn {
			addWarning(r, tagUnclean+"(의심)", "critical_os", hintUnclean, "", ts, mark)
		}
		return
	}
	for j := range r.Criticals {
		if c := &r.Criticals[j]; c.Tag == tagUnclean && c.File == w.File {
			c.TotalCount++
			c.LastTime = ts
			c.Lines = append(c.Lines, mark)
			return
		}
	}
	r.Criticals = append(r.Criticals, TagIncident{
		File: w.File, Tag: tagUnclean, Group: "critical_os", Hint: hintUnclean, Confidence: 95,
		Evidence: []string{"정상 종료 기록 없음", "부팅 때 파일시스템 복구 흔적"}, TotalCount: 1, FirstTime: ts, LastTime: ts,
		Lines: []RawLogLine{mark, {File: w.File, Line: recovered.Line, Text: recovered.Text}},
	})
}
