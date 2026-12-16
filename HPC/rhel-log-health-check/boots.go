package main

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 재부팅 탐지 보조: 로그 시각 해석, 마커를 부팅 단위로 묶기, last(wtmp) 대조.
// 시각은 모두 "대상 호스트의 현지 시각"을 그대로 UTC 슬롯에 담아(naive) 비교한다.
// syslog·last·date 모두 같은 호스트의 현지 시각을 찍으므로 타임존 변환이 필요 없다.

const (
	// bootClusterGap: 같은 파일에서 이 줄 수 안에 연달아 나온 마커는 한 번의 부팅으로 본다.
	bootClusterGap = 5000
	// lastMatchTolerance: last 재부팅 시각과 로그 마커 시각 허용 오차.
	lastMatchTolerance = 15 * time.Minute
)

// last 대조 결과
const (
	LastMatched    = "matched"     // 로그에서 부팅 마커 확인
	LastMissing    = "missing"     // 검사한 로그 기간 안인데 마커 없음 → 미탐 또는 로그 유실 의심
	LastNotScanned = "not_scanned" // 남아 있는 로테이션 중 검사 안 한 기간(-rotated로 제한됨)
	LastExpired    = "expired"     // 남아 있는 로그보다 이전(logrotate로 삭제됨)
	LastUnknown    = "unknown"     // 로그 시각을 해석하지 못해 판단 불가
)

var (
	// rsyslog 시작 줄은 서비스 재시작에도 찍히므로 '약한' 마커로 둔다.
	weakMarkerRE  = regexp.MustCompile(`(?i)syslogd`)
	kernelStartRE = regexp.MustCompile(`(?i)Linux version`)

	monthNames = map[string]time.Month{
		"Jan": 1, "Feb": 2, "Mar": 3, "Apr": 4, "May": 5, "Jun": 6,
		"Jul": 7, "Aug": 8, "Sep": 9, "Oct": 10, "Nov": 11, "Dec": 12,
	}
	// rsyslog 기본(Traditional) 형식: "Dec  8 09:00:05 host ..."
	tradTimeRE = regexp.MustCompile(`^([A-Z][a-z]{2}) +(\d{1,2}) (\d{2}):(\d{2}):(\d{2})`)
	// RFC3339/ISO 형식: "2026-12-08T09:00:05.123+09:00 host ..."
	isoTimeRE = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2}):(\d{2})`)
	// last -F: "Tue Dec  8 09:00:20 2026"
	lastFullRE = regexp.MustCompile(`(?:Mon|Tue|Wed|Thu|Fri|Sat|Sun) +([A-Z][a-z]{2}) +(\d{1,2}) (\d{2}):(\d{2}):(\d{2}) (\d{4})`)
	// last (-F 없이): "Tue Dec  8 09:00"
	lastShortRE = regexp.MustCompile(`(?:Mon|Tue|Wed|Thu|Fri|Sat|Sun) +([A-Z][a-z]{2}) +(\d{1,2}) (\d{2}):(\d{2})`)
)

type bootMarker struct {
	File    string
	FileIdx int // 0=현재 messages, 클수록 오래된 로테이션
	Line    int
	Text    string
	Time    time.Time
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// inferYear는 연도 없는 syslog 시각에 연도를 붙인다(대상 호스트 현재 시각 기준, 미래면 작년).
func inferYear(mon time.Month, day, h, mi, s int, now time.Time) time.Time {
	t := time.Date(now.Year(), mon, day, h, mi, s, 0, time.UTC)
	if t.After(now.Add(48 * time.Hour)) {
		t = time.Date(now.Year()-1, mon, day, h, mi, s, 0, time.UTC)
	}
	return t
}

// parseLogTime은 로그 한 줄 머리의 시각을 해석한다.
func parseLogTime(line string, now time.Time) (time.Time, bool) {
	if m := tradTimeRE.FindStringSubmatch(line); m != nil {
		mon, ok := monthNames[m[1]]
		if !ok {
			return time.Time{}, false
		}
		return inferYear(mon, atoi(m[2]), atoi(m[3]), atoi(m[4]), atoi(m[5]), now), true
	}
	if m := isoTimeRE.FindStringSubmatch(line); m != nil {
		return time.Date(atoi(m[1]), time.Month(atoi(m[2])), atoi(m[3]), atoi(m[4]), atoi(m[5]), atoi(m[6]), 0, time.UTC), true
	}
	return time.Time{}, false
}

// parseNow는 원격 `date '+%Y-%m-%d %H:%M:%S'` 출력을 읽는다. 없으면 로컬 현재 시각.
func parseNow(lines []string) time.Time {
	for _, l := range lines {
		if t, err := time.Parse("2006-01-02 15:04:05", strings.TrimSpace(l)); err == nil {
			return t
		}
	}
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), n.Hour(), n.Minute(), n.Second(), 0, time.UTC)
}

// parseLast는 `last -F reboot` 출력에서 재부팅 시각을 뽑는다(최신 순 그대로).
func parseLast(lines []string, now time.Time) []LastBoot {
	var res []LastBoot
	for _, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l), "reboot") {
			continue
		}
		if m := lastFullRE.FindStringSubmatch(l); m != nil {
			if mon, ok := monthNames[m[1]]; ok {
				res = append(res, LastBoot{Time: time.Date(atoi(m[6]), mon, atoi(m[2]), atoi(m[3]), atoi(m[4]), atoi(m[5]), 0, time.UTC)})
			}
			continue
		}
		if m := lastShortRE.FindStringSubmatch(l); m != nil {
			if mon, ok := monthNames[m[1]]; ok {
				res = append(res, LastBoot{Time: inferYear(mon, atoi(m[2]), atoi(m[3]), atoi(m[4]), 0, now)})
			}
		}
	}
	return res
}

// clusterBoots는 마커 줄들을 부팅 단위로 묶어 시간순(오래된 것 먼저)으로 돌려준다.
// 한 번의 부팅에는 Linux version / Command line / rsyslogd start / Startup finished 등
// 여러 줄이 찍히므로 줄마다 '재부팅 1회'로 세면 안 된다.
func clusterBoots(ms []bootMarker) []RebootWindow {
	sort.SliceStable(ms, func(i, j int) bool {
		if ms[i].FileIdx != ms[j].FileIdx {
			return ms[i].FileIdx > ms[j].FileIdx
		}
		return ms[i].Line < ms[j].Line
	})
	var out []RebootWindow
	var cur *RebootWindow
	var curHasKernel bool
	lastLine := 0
	for _, m := range ms {
		isKernel := kernelStartRE.MatchString(m.Text)
		weak := weakMarkerRE.MatchString(m.Text)
		if cur == nil || m.File != cur.File || m.Line-lastLine > bootClusterGap || (isKernel && curHasKernel) {
			out = append(out, RebootWindow{File: m.File, MarkerLine: m.Line, MarkerText: m.Text, Weak: true})
			cur = &out[len(out)-1]
			curHasKernel = false
		}
		cur.Markers++
		if !weak {
			cur.Weak = false
		}
		if isKernel {
			curHasKernel = true
		}
		if !m.Time.IsZero() {
			if cur.Time.IsZero() || m.Time.Before(cur.Time) {
				cur.Time = m.Time
			}
			if m.Time.After(cur.EndTime) {
				cur.EndTime = m.Time
			}
		}
		lastLine = m.Line
	}
	return out
}

func near(t time.Time, w *RebootWindow) bool {
	if w.Time.IsZero() {
		return false
	}
	return !t.Before(w.Time.Add(-lastMatchTolerance)) && !t.After(w.EndTime.Add(lastMatchTolerance))
}

// compareLast는 last 재부팅마다 로그 마커가 있는지 판정하고, 마커 묶음마다 last 기록 유무를 표시한다.
func compareLast(r *HostReport, clusters []RebootWindow) {
	for i := range r.LastBoots {
		lb := &r.LastBoots[i]
		for j := range clusters {
			if near(lb.Time, &clusters[j]) {
				lb.Status = LastMatched
				break
			}
		}
		if lb.Status != "" {
			continue
		}
		switch {
		case r.LogSince.IsZero():
			lb.Status = LastUnknown
		case lb.Time.Before(r.LogSince):
			if r.RotScanned < r.RotTotal {
				lb.Status = LastNotScanned
			} else {
				lb.Status = LastExpired
			}
		default:
			lb.Status = LastMissing
		}
	}
	if len(r.LastBoots) == 0 {
		return
	}
	for j := range clusters {
		clusters[j].InLast = "no"
		for _, lb := range r.LastBoots {
			if near(lb.Time, &clusters[j]) {
				clusters[j].InLast = "yes"
				break
			}
		}
	}
}

// lastCount는 상태별 개수.
func lastCount(lbs []LastBoot, status string) int {
	n := 0
	for _, lb := range lbs {
		if lb.Status == status {
			n++
		}
	}
	return n
}
