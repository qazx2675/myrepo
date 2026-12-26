package main

import (
	"fmt"
	"sort"
	"time"
)

// 날짜·시각은 서버 시간대와 관계없이 한국 시간으로 쓴다.
var kst = time.FixedZone("KST", 9*60*60)

const NeedRecord = "확인후 기록필요"

type Status string

const (
	Down     Status = "down"
	Ready    Status = "ready"
	Incident Status = "incident"
	Plan     Status = "plan"
	PlanOK   Status = "planok"
	Need     Status = "need"
	Done     Status = "done"
)

// Statuses 는 '상태별 대수' 표의 순서다.
var Statuses = []Status{Down, Ready, Incident, Plan, PlanOK, Need, Done}

var statusShort = map[Status]string{Down: "X 접속불가", Ready: "! 확인필요", Incident: "> 인시대기", Plan: "- 전 접속불가", PlanOK: "+ 전 접속가능", Need: "v 완료(기록필요)", Done: "v 완료"}
var statusFull = map[Status]string{Down: "접속 불가", Ready: "확인 필요", Incident: "인시던트 대기", Plan: "전 접속불가", PlanOK: "전 접속가능", Need: "완료(기록필요)", Done: "완료"}
var statusRank = map[Status]float64{Down: 0, Ready: 1, Incident: 2, Plan: 3, PlanOK: 3.5, Need: 4, Done: 5}

func (s Status) Short() string { return statusShort[s] }
func (s Status) Full() string  { return statusFull[s] }

// HostData 는 도구가 state.json 에 쌓는 값이다.
type HostData struct {
	Confirmed bool     `json:"confirmed,omitempty"` // 엔지니어 확인 완료 (인시던트 대기)
	Inc       string   `json:"inc,omitempty"`
	IDate     string   `json:"idate,omitempty"` // 이관 일자
	Memo      string   `json:"memo,omitempty"`
	SeenAt    string   `json:"seenAt,omitempty"` // MM-DD HH:MM
	Reach     bool     `json:"reach,omitempty"`
	HTReal    string   `json:"htReal,omitempty"` // "" 미조사, ON, OFF, ? 확인 불가
	Hist      []string `json:"hist,omitempty"`
}

// Host 는 화면에 보이는 서버 한 대다 (목록 + 기록).
type Host struct {
	Row
	HostData
	Status Status
}

// days 는 today 에서 date 를 뺀 일수다.
func days(today, date string) int {
	a, _ := time.Parse("2006-01-02", today)
	b, _ := time.Parse("2006-01-02", date)
	return int(a.Sub(b) / (24 * time.Hour))
}

// DPlus 는 D+3, D-2, D-Day 표기다.
func DPlus(today, date string) string {
	switch n := days(today, date); {
	case n > 0:
		return fmt.Sprintf("D+%d", n)
	case n < 0:
		return fmt.Sprintf("D%d", n)
	}
	return "D-Day"
}

// 완료 = 목록이 Y 이거나 이관 기록이 있음.
func (h Host) IsDone() bool { return h.YN == "Y" || h.IDate != "" }

// HW장애 = 완료가 아니고 서비스일자가 D+1 이상.
func (h Host) Fault() bool {
	return h.Status == Down || h.Status == Ready || h.Status == Incident
}

func statusOf(r Row, d HostData, today string) Status {
	switch {
	case r.YN == "Y" || d.IDate != "":
		if d.IDate != "" && d.Inc == "" {
			return Need
		}
		return Done
	case days(today, r.Date) < 1:
		if d.Reach {
			return PlanOK
		}
		return Plan
	case d.Confirmed:
		return Incident
	case d.Reach:
		return Ready
	}
	return Down
}

func (h Host) HTBad() bool { return (h.HTReal == "ON" || h.HTReal == "OFF") && h.HTReal != h.HT }

func (h Host) HTText() string {
	switch {
	case h.HTReal == "":
		return h.HT + " (미조사)"
	case h.HTReal == "?":
		return h.HT + " · 확인 불가"
	case h.HTBad():
		return "목록 " + h.HT + " ≠ 실제 " + h.HTReal
	}
	return h.HT + " · 일치"
}

// target 은 점검 대상인지다. 서비스일자 전·당일은 모두, 지난 일자는 HW장애만.
func (h Host) target(today string) bool { return days(today, h.Date) < 1 || h.Fault() }

// Snapshot 은 한 시점의 화면 자료다. 만든 뒤에는 바뀌지 않는다.
type Snapshot struct {
	Today     string
	Hosts     []Host // 목록 순서 (일자, 벤더, 모델, hostname)
	History   []Host // 이관 기록이 있는 서버. 목록에서 지워진 서버 포함, 최근 이관 순
	Log       []string
	LastCheck *LastCheck
	Daily     map[string]map[string]int // 날짜 -> 서비스일자 -> HW장애 대수
	ListErrs  []string                  // 있으면 이전 목록을 쓰는 중이다
	StateErr  string                    // state.json 오류
	Missed    []string                  // 점검 기록이 없는 예정 시각 (MM-DD HH:MM)
	Checking  *Holder                   // 점검 중인 사용자
	Editing   map[string]Holder         // hostname -> 수정 중인 사용자
}

func (s *Snapshot) Count(st Status) int {
	n := 0
	for _, h := range s.Hosts {
		if h.Status == st {
			n++
		}
	}
	return n
}

func (s *Snapshot) Faults() int     { return s.count(Host.Fault) }
func (s *Snapshot) HTMismatch() int { return s.count(Host.HTBad) }
func (s *Snapshot) Targets() []Host { return s.filter(func(h Host) bool { return h.target(s.Today) }) }

func (s *Snapshot) count(f func(Host) bool) int { return len(s.filter(f)) }

func (s *Snapshot) filter(f func(Host) bool) []Host {
	var out []Host
	for _, h := range s.Hosts {
		if f(h) {
			out = append(out, h)
		}
	}
	return out
}

func (s *Snapshot) Host(name string) (Host, bool) {
	for _, h := range s.Hosts {
		if h.Host == name {
			return h, true
		}
	}
	return Host{}, false
}

// Visible 은 서버 목록의 표시 순서다. 일자→벤더→모델 묶음 안에서 HW장애를 위로, 완료를 아래로.
func (s *Snapshot) Visible(date string, hideDone bool) []Host {
	v := s.filter(func(h Host) bool { return (date == "" || h.Date == date) && (!hideDone || !h.IsDone()) })
	sort.SliceStable(v, func(i, j int) bool {
		a, b := v[i], v[j]
		if c := cmpKeys(a.Date, b.Date, a.Vendor, b.Vendor, a.Model, b.Model); c != 0 {
			return c < 0
		}
		if statusRank[a.Status] != statusRank[b.Status] {
			return statusRank[a.Status] < statusRank[b.Status]
		}
		return cmpText(a.Host, b.Host) < 0
	})
	return v
}

// Dates 는 서비스일자를 오름차순으로 돌려준다 (이전/다음 일자, 일자 색 순서).
func (s *Snapshot) Dates() []string {
	seen := map[string]bool{}
	var out []string
	for _, h := range s.Hosts {
		if !seen[h.Date] {
			seen[h.Date] = true
			out = append(out, h.Date)
		}
	}
	sort.Strings(out)
	return out
}

// DateStat 은 '서비스 일자별 진행' 한 줄이다. Rank 0 장애 있음, 1 예정 있음, 2 모두 완료.
type DateStat struct {
	Date                     string
	Total, Done, Fault, Rank int
}

// DateStats 는 HW장애 일자 → 서비스 전 → 모두 완료 순서다.
func (s *Snapshot) DateStats() []DateStat {
	var out []DateStat
	for _, d := range s.Dates() {
		st := DateStat{Date: d, Rank: 2}
		for _, h := range s.Hosts {
			if h.Date != d {
				continue
			}
			st.Total++
			if h.IsDone() {
				st.Done++
			}
			if h.Fault() {
				st.Fault++
			}
		}
		if st.Fault > 0 {
			st.Rank = 0
		} else if st.Done < st.Total {
			st.Rank = 1
		}
		out = append(out, st)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Rank < out[j].Rank })
	return out
}

// DayCount 는 추이 그래프의 하루다. Recorded 가 false 면 빈 막대다.
type DayCount struct {
	Day      string
	Recorded bool
	ByDate   map[string]int
}

// Trend 는 오늘까지 14일이다.
func (s *Snapshot) Trend() []DayCount {
	t, _ := time.Parse("2006-01-02", s.Today)
	out := make([]DayCount, 14)
	for i := range out {
		day := t.AddDate(0, 0, i-13).Format("2006-01-02")
		m, ok := s.Daily[day]
		out[i] = DayCount{day, ok, m}
	}
	return out
}
