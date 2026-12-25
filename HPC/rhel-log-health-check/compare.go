package main

// compare.go — 지난 점검과 비교. 서버마다 장애 태그별 횟수와 마지막 시각을 파일에 남겨 두고, 다음 점검 때
// 새로 생긴 것, 다시 난 것, 없어진 것만 리포트 맨 아래에 모아 보여 준다. 위쪽 상세 내용은 그대로다.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const lastFileName = "health-last.json"

// Seen은 태그 하나의 기록이다.
type Seen struct {
	Critical bool   `json:"critical"`
	Count    int    `json:"count"`
	Last     string `json:"last,omitempty"`   // 화면에 나오는 마지막 시각
	LastT    string `json:"last_t,omitempty"` // 연도를 채운 시각(비교용, 읽지 못하면 빈 값)
}

// HostSnap은 서버 한 대의 지난 점검 결과다.
type HostSnap struct {
	Checked string          `json:"checked"`
	Tags    map[string]Seen `json:"tags"`
}

// LastRun은 저장 파일의 내용이다. 키는 "점검 범위|호스트"라 범위가 다른 점검끼리는 비교하지 않는다.
type LastRun struct {
	Version int                 `json:"version"`
	Hosts   map[string]HostSnap `json:"hosts"`
}

// scopeKey는 결과가 달라지는 옵션이다. 로그를 덜 읽은 점검과 비교하면 없어진 것처럼 보이므로 따로 둔다.
func scopeKey(opt Options) string {
	rot := fmt.Sprint(opt.Rotated)
	if opt.AllLogs || opt.Rotated < 0 {
		rot = "all"
	}
	return fmt.Sprintf("rotated=%s,score=%d,warn=%t,reboots=%t", rot, opt.MinScore, !opt.NoWarn, opt.AllReboots)
}

const snapTime = "2006-01-02 15:04:05"

func seenTime(s string, now time.Time) string {
	if s == "" {
		return ""
	}
	if t, err := time.Parse(snapTime, s); err == nil {
		return t.Format(snapTime)
	}
	if t, ok := parseLogTime(s+" ", now); ok {
		return t.Format(snapTime)
	}
	return ""
}

func snapshot(r *HostReport, now time.Time) HostSnap {
	s := HostSnap{Checked: now.Format(snapTime), Tags: map[string]Seen{}}
	put := func(tag string, crit bool, count int, last string) {
		o := s.Tags[tag]
		o.Critical = o.Critical || crit
		o.Count += count
		t := seenTime(last, now)
		if o.Last == "" || t > o.LastT {
			o.Last, o.LastT = last, t
		}
		s.Tags[tag] = o
	}
	for _, c := range r.Criticals {
		put(c.Tag, true, c.TotalCount, c.LastTime)
	}
	for _, d := range r.UnlinkedDmesg {
		put(d.Tag, true, d.TotalCount, "")
	}
	for _, w := range r.Warnings {
		put(w.Tag, false, w.Count, w.LastTime)
	}
	return s
}

func loadLastRun(path string) (*LastRun, error) {
	l := &LastRun{Version: 1, Hosts: map[string]HostSnap{}}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	var got LastRun
	if err := json.Unmarshal(b, &got); err != nil || got.Version != 1 || got.Hosts == nil {
		return l, fmt.Errorf("%s 을(를) 읽을 수 없어 이번 결과로 새로 시작합니다", path)
	}
	return &got, nil
}

func (l *LastRun) save(path string) error {
	b, err := json.MarshalIndent(l, "", " ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), lastFileName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Close()
	} else {
		f.Close()
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// change는 태그 하나의 달라진 점이다.
type change struct {
	kind string // 새로 생김 / 경고→크리티컬 / 다시 발생 / 없어짐
	tag  string
	seen Seen
	old  Seen
}

func diffSnap(old, cur HostSnap) (ch []change, same int) {
	for _, tag := range sortedSeen(cur.Tags) {
		c := cur.Tags[tag]
		o, had := old.Tags[tag]
		switch {
		case !had:
			ch = append(ch, change{"새로 생김", tag, c, o})
		case c.Critical && !o.Critical:
			ch = append(ch, change{"경고→크리티컬", tag, c, o})
		case c.LastT != "" && o.LastT != "" && c.LastT > o.LastT, (c.LastT == "" || o.LastT == "") && c.Count > o.Count:
			ch = append(ch, change{"다시 발생", tag, c, o})
		default:
			same++
		}
	}
	for _, tag := range sortedSeen(old.Tags) {
		if _, ok := cur.Tags[tag]; !ok {
			ch = append(ch, change{"없어짐", tag, Seen{}, old.Tags[tag]})
		}
	}
	return ch, same
}

func sortedSeen(m map[string]Seen) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { // 크리티컬 먼저
		if a, b := m[out[i]].Critical, m[out[j]].Critical; a != b {
			return a
		}
		return out[i] < out[j]
	})
	return out
}

// CompareLast는 지난 점검과 비교한 글을 만들고 l을 이번 결과로 바꾼다.
// 접속하지 못했거나 로그를 읽지 못한 서버는 지난 기록을 그대로 두고 비교하지 않는다(장애가 없어진 것으로 보이지 않게).
func CompareLast(l *LastRun, reports []*HostReport, opt Options, now time.Time) string {
	clr := opt.useColor
	count := map[string]int{}
	same := 0
	var body strings.Builder
	var first, skipped []string
	for _, r := range reports {
		if r == nil {
			continue
		}
		if r.Err != nil || noLogReason(r) != "" {
			skipped = append(skipped, r.Host)
			continue
		}
		key := scopeKey(opt) + "|" + r.Host
		cur := snapshot(r, now)
		old, had := l.Hosts[key]
		l.Hosts[key] = cur
		if !had {
			first = append(first, r.Host)
			continue
		}
		ch, n := diffSnap(old, cur)
		same += n
		if len(ch) == 0 {
			continue
		}
		fmt.Fprintf(&body, "  %s  (지난 점검 %s)\n", colorize(clr, ansiBold, sanitizeLine(r.Host)), old.Checked)
		for _, c := range ch {
			count[c.kind]++
			s, code := c.seen, ansiRedBold
			if c.kind == "없어짐" {
				s, code = c.old, ansiGreenBold
			}
			level := "경고"
			if s.Critical {
				level = "크리티컬"
			} else if c.kind != "없어짐" {
				code = ansiYellowBold
			}
			fmt.Fprintf(&body, "    %s [%s] %s %d건", colorize(clr, code, padRight(c.kind, 14)), c.tag, level, s.Count)
			if s.Last != "" {
				fmt.Fprintf(&body, ", 마지막 %s", s.Last)
			}
			body.WriteString("\n")
		}
	}

	var b strings.Builder
	b.WriteString("\n" + colorize(clr, ansiCyanBold, "[지난 점검과 비교]"))
	fmt.Fprintf(&b, " 새로 생김 %d건 / 다시 발생 %d건 / 없어짐 %d건 / 그대로 %d건\n",
		count["새로 생김"]+count["경고→크리티컬"], count["다시 발생"], count["없어짐"], same)
	b.WriteString(body.String())
	if len(first) > 0 {
		fmt.Fprintf(&b, "  처음 점검한 서버 %d대 (이번 결과를 저장했고 다음 점검부터 비교): %s\n", len(first), hostList(first))
	}
	if len(skipped) > 0 {
		fmt.Fprintf(&b, "  비교하지 못한 서버 %d대 (접속 실패 또는 로그 못 읽음, 지난 기록은 그대로): %s\n", len(skipped), hostList(skipped))
	}
	return pasteSafe(b.String())
}

func hostList(hs []string) string {
	const max = 10
	if len(hs) <= max {
		return strings.Join(hs, " ")
	}
	return fmt.Sprintf("%s 외 %d대", strings.Join(hs[:max], " "), len(hs)-max)
}
