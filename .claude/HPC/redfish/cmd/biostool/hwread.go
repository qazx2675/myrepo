//go:build hwonly

package main

// hwread.go — BMC 한 대에서 하드웨어 상태와 장애 기록을 읽습니다 (GET 만).
//
// BMC 가 매긴 상태(Status.Health)를 그대로 씁니다. 온도·회전수 같은 값으로 이 툴이 따로 판단하지 않습니다.
// 빠르게 끝나도록 먼저 묶음 상태를 읽고, 묶음이 정상이 아니거나 상태를 주지 않을 때만 부품을 하나씩 읽습니다 (-full 이면 늘 읽음).

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 상태 (결과 파일의 코드)
const (
	hwOK      = "OK"
	hwWarn    = "WARNING"
	hwCrit    = "CRITICAL"
	hwUnknown = "UNKNOWN" // BMC 가 상태를 주지 않음
	hwPartial = "PARTIAL" // 읽은 것은 정상이지만 일부를 읽지 못함
)

func hwRank(h string) int {
	switch h {
	case hwCrit:
		return 3
	case hwWarn:
		return 2
	case hwOK:
		return 1
	}
	return 0
}

func hwWorst(a, b string) string {
	if hwRank(b) > hwRank(a) {
		return b
	}
	return a
}

// hwHealth 는 벤더가 쓰는 상태 글자를 네 가지로 줄입니다. 모르는 글자는 정상으로 보지 않고 UNKNOWN 입니다.
func hwHealth(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ok", "good", "normal", "informational":
		return hwOK
	case "warning", "degraded", "caution", "noncritical", "non-critical":
		return hwWarn
	case "critical", "error", "failed", "fatal", "nonrecoverable", "non-recoverable":
		return hwCrit
	}
	return hwUnknown
}

// hwPart 는 부품(또는 묶음) 하나의 상태입니다.
type hwPart struct {
	Kind   string // SYSTEM CPU MEMORY STORAGE DISK FAN TEMPERATURE POWER CHASSIS BMC BATTERY NETWORK VOLTAGE OTHER
	Name   string
	Health string
	State  string // Enabled, Absent ... (BMC 원문)
	Detail string
}

// hwEvent 는 장애 기록 한 건입니다.
type hwEvent struct {
	Time     time.Time // 읽지 못하면 0
	Created  string    // BMC 원문
	Severity string
	Log      string
	Message  string
	Active   bool // 지금 이어지는 장애 목록(Lenovo ActiveLog, Dell FaultList)에 있음
}

// hwHost 는 서버 한 대의 결과입니다. Status 가 비어 있으면 접속해서 읽은 것입니다.
type hwHost struct {
	Target         Target
	Status, Detail string // 접속·로그인 실패
	HTTP           int
	Vendor, Model  string
	Power          string
	Parts          []hwPart
	Events         []hwEvent
	Notes          []string // 읽지 못한 것
	Missed         bool     // 상태를 읽다가 실패한 곳이 있음
	Fallback       bool     // 2순위(rf.conf) 계정으로 읽음
	XML            bool
	stats          CallStats
	loggedIn       bool
}

// health 는 서버의 판정입니다: 부품 상태가 먼저이고, 부품이 정상이어도 해결 표시가 없는 장애 기록이 있으면 WARNING 입니다.
func (h *hwHost) health() string {
	if h.Status != "" {
		return h.Status
	}
	w := hwUnknown
	for _, p := range h.Parts {
		w = hwWorst(w, p.Health)
	}
	for _, e := range h.Events {
		if e.Active {
			w = hwWorst(w, e.Severity)
		} else if hwRank(e.Severity) > 1 {
			w = hwWorst(w, hwWarn)
		}
	}
	if w == hwOK && h.Missed {
		return hwPartial
	}
	return w
}

// ---- Redfish 읽기 ----

type hwStat struct{ Health, HealthRollup, State string }

func (s hwStat) worst() string {
	return hwWorst(hwHealth(s.Health), hwHealth(s.HealthRollup))
}

func (s hwStat) absent() bool {
	switch strings.ToLower(s.State) {
	case "absent", "disabled", "unavailableoffline":
		return true
	}
	return false
}

// hwDecode 는 v 에 채웁니다. 한 필드의 모양이 규격과 달라도 나머지는 읽습니다 (BMC 마다 null·숫자·글자가 섞임).
func hwDecode(b []byte, v interface{}) error {
	err := json.Unmarshal(b, v)
	var te *json.UnmarshalTypeError
	if errors.As(err, &te) {
		return nil
	}
	return err
}

type hwReader struct {
	get   getFunc
	log   func(p, query string) ([]byte, error)
	full  bool
	since time.Time
	h     *hwHost
}

const (
	hwMaxMembers = 64 // 부품 종류마다 하나씩 읽는 최대 개수
	hwMaxGroups  = 8  // Systems·Chassis·Storage 최대 개수
	hwMaxPages   = 4  // 기록 하나에서 읽는 최대 쪽 수
	hwMaxSingles = 20 // 기록 목록이 주소만 줄 때 하나씩 읽는 최대 개수
)

func (r *hwReader) add(kind, name string, s hwStat, detail string) {
	if s.absent() && hwRank(s.worst()) < 2 {
		return
	}
	r.h.Parts = append(r.h.Parts, hwPart{Kind: kind, Name: name, Health: s.worst(), State: s.State, Detail: detail})
}

// read 는 p 를 읽어 v 에 채웁니다. 없는 경로(404)는 그 BMC 에 없는 것이라 조용히 넘어가고, 그 밖의 실패는 남깁니다.
func (r *hwReader) read(p, what string, v interface{}) bool {
	if p == "" {
		return false
	}
	b, err := r.get(p)
	if err == nil {
		if err = hwDecode(b, v); err == nil {
			return true
		}
		err = badJSON(what)
	}
	var rf *RFError
	if errors.As(err, &rf) && rf.HTTP == 404 {
		return false
	}
	r.miss(what, err)
	return false
}

func (r *hwReader) miss(what string, err error) {
	r.h.Missed = true
	r.h.Notes = append(r.h.Notes, what+" 읽기 실패: "+errBrief(err))
}

// missLog 는 장애 기록을 읽지 못한 것입니다. 부품이 모두 정상이어도 서버를 정상이라고 하지 않게 합니다.
func (r *hwReader) missLog(format string, a ...interface{}) {
	r.h.Missed = true
	r.h.Notes = append(r.h.Notes, fmt.Sprintf(format, a...))
}

func (r *hwReader) members(p, what string, max int) []string {
	var col struct{ Members []odataLink }
	if !r.read(p, what, &col) {
		return nil
	}
	var out []string
	for _, m := range col.Members {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	if len(out) > max {
		r.h.Notes = append(r.h.Notes, fmt.Sprintf("%s %d개 중 %d개만 읽음", what, len(out), max))
		r.h.Missed = true
		out = out[:max]
	}
	return out
}

type hwPartDoc struct {
	ID              string `json:"Id"`
	Name            string
	DeviceLocator   string
	Socket          string
	Model           string
	Manufacturer    string
	PartNumber      string
	CapacityMiB     float64
	CapacityBytes   float64
	Status          hwStat
	Failure         bool `json:"FailurePredicted"`
	PhysicalContext string
}

// each 는 컬렉션 p 의 부품을 하나씩 읽습니다.
func (r *hwReader) each(kind, p, what string) {
	for _, m := range r.members(p, what, hwMaxMembers) {
		r.one(kind, m, what)
	}
}

func (r *hwReader) one(kind, p, what string) {
	var d hwPartDoc
	if !r.read(p, what, &d) {
		return
	}
	name := orDefault(d.DeviceLocator, orDefault(d.Socket, orDefault(d.Name, orDefault(d.ID, path.Base(p)))))
	det := strings.TrimSpace(strings.Join([]string{d.Manufacturer, d.Model, d.PartNumber}, " "))
	switch {
	case d.CapacityMiB >= 1024:
		det = strings.TrimSpace(fmt.Sprintf("%s %.0fGB", det, d.CapacityMiB/1024))
	case d.CapacityBytes >= 1e9:
		det = strings.TrimSpace(fmt.Sprintf("%s %.0fGB", det, d.CapacityBytes/1e9))
	}
	if d.Failure { // BMC 가 상태는 OK 로 두고 예측 고장만 표시하는 디스크
		if hwRank(d.Status.worst()) < 2 {
			d.Status.Health = hwWarn
		}
		det = strings.TrimSpace(det + " 고장 예측")
	}
	r.add(kind, name, d.Status, det)
}

type hwSystemDoc struct {
	Manufacturer, Model, PowerState string
	Status                          hwStat
	ProcessorSummary, MemorySummary struct{ Status hwStat }
	Processors, Memory, Storage     odataLink
	LogServices                     odataLink
	Bios                            odataLink
	Oem                             map[string]json.RawMessage
}

// run 은 서버 한 대를 읽습니다. 시스템을 읽지 못하면 그 오류를 돌려줍니다 (접속 실패로 처리).
func (r *hwReader) run() error {
	b, err := r.get(rootPath)
	if err != nil {
		return err
	}
	var root struct {
		Vendor                     string
		Systems, Chassis, Managers odataLink
	}
	if hwDecode(b, &root) != nil {
		return badJSON("ServiceRoot")
	}
	r.h.Vendor = normalizeVendor(root.Vendor)
	systems, err := collectionMembers(r.get, orDefault(root.Systems.ID, defaultSystemsPath))
	if err != nil {
		return err
	}
	if len(systems) == 0 {
		return &RFError{Status: StatusUnsupported, Detail: "Systems 컬렉션에 멤버가 없습니다"}
	}
	if len(systems) > hwMaxGroups {
		systems = systems[:hwMaxGroups]
	}
	main := pickSystem(r.get, systems) // GPU 보드가 앞에 오는 서버에서도 본체의 모델 이름을 쓴다
	var logs []string
	for _, p := range systems {
		b, err := r.get(p)
		if err != nil {
			if p == main {
				return err
			}
			r.miss("시스템", err)
			continue
		}
		var s hwSystemDoc
		if hwDecode(b, &s) != nil {
			return badJSON("System")
		}
		if p == main {
			r.h.Model, r.h.Power = strings.TrimSpace(s.Model), s.PowerState
			if m := strings.TrimSpace(s.Manufacturer); m != "" {
				r.h.Vendor = normalizeVendor(m)
			}
		}
		r.system(p, len(systems) > 1, s)
		if s.LogServices.ID != "" {
			logs = append(logs, s.LogServices.ID)
		}
	}
	for _, c := range r.members(orDefault(root.Chassis.ID, "/redfish/v1/Chassis"), "섀시 목록", hwMaxGroups) {
		r.chassis(c)
	}
	var mgrLogs []string
	for i, m := range r.members(orDefault(root.Managers.ID, defaultManagersPath), "BMC 목록", hwMaxGroups) {
		var d struct {
			Name        string
			Status      hwStat
			LogServices odataLink
		}
		if i == 0 && r.read(m, "BMC", &d) {
			r.add("BMC", orDefault(d.Name, "BMC"), d.Status, "")
			if d.LogServices.ID != "" {
				mgrLogs = append(mgrLogs, d.LogServices.ID)
			}
		}
	}
	r.events(logs, mgrLogs)
	return nil
}

func (r *hwReader) system(p string, many bool, s hwSystemDoc) {
	name := "서버 전체"
	if many {
		name = path.Base(p)
	}
	r.add("SYSTEM", name, s.Status, "")
	agg := r.oem(s.Oem)
	group := func(kind, label string, st hwStat, coll odataLink, what string) {
		w := hwWorst(st.worst(), agg[kind])
		if r.full || w != hwOK {
			n := len(r.h.Parts)
			r.each(kind, coll.ID, what)
			for _, x := range r.h.Parts[n:] {
				if hwRank(x.Health) >= hwRank(w) {
					return // 어느 부품인지 알아냈으므로 같은 뜻의 묶음 줄은 남기지 않는다
				}
			}
		}
		if hwRank(st.worst()) > 0 {
			r.add(kind, label, st, "")
		}
	}
	group("CPU", "CPU 전체", s.ProcessorSummary.Status, s.Processors, "CPU")
	group("MEMORY", "메모리 전체", s.MemorySummary.Status, s.Memory, "메모리")
	r.storage(s.Storage.ID, agg["STORAGE"])
}

func (r *hwReader) storage(coll, agg string) {
	for _, m := range r.members(coll, "저장장치 목록", hwMaxGroups) {
		var d struct {
			ID                 string `json:"Id"`
			Name               string
			Status             hwStat
			StorageControllers []struct {
				Name, Model string
				Status      hwStat
			}
			Drives  []odataLink
			Volumes odataLink
		}
		if !r.read(m, "저장장치", &d) {
			continue
		}
		w := hwHealth(d.Status.HealthRollup) // 묶음 상태가 있어야 디스크까지 정상이라고 볼 수 있다
		for _, c := range d.StorageControllers {
			r.add("STORAGE", orDefault(c.Name, orDefault(c.Model, orDefault(d.Name, d.ID))), c.Status, c.Model)
		}
		if d.Status.worst() != hwUnknown {
			r.add("STORAGE", orDefault(d.Name, orDefault(d.ID, path.Base(m))), d.Status, "")
		}
		if !r.full && w == hwOK && hwRank(agg) < 2 {
			continue
		}
		for i, dr := range d.Drives {
			if i == hwMaxMembers {
				r.h.Notes, r.h.Missed = append(r.h.Notes, fmt.Sprintf("디스크 %d개 중 %d개만 읽음", len(d.Drives), i)), true
				break
			}
			r.one("DISK", dr.ID, "디스크")
		}
		if r.full || hwRank(w) > 1 {
			r.each("STORAGE", d.Volumes.ID, "볼륨")
		}
	}
}

var hwOemKinds = map[string]string{ // HPE AggregateHealthStatus 의 이름 / Dell DellSystem 의 이름 → 종류
	"biosorhardwarehealth": "SYSTEM", "fans": "FAN", "fanredundancy": "FAN", "memory": "MEMORY", "network": "NETWORK",
	"powersupplies": "POWER", "powersupplyredundancy": "POWER", "processors": "CPU", "smartstoragebattery": "BATTERY",
	"storage": "STORAGE", "temperatures": "TEMPERATURE",
	"batteryrollupstatus": "BATTERY", "cpurollupstatus": "CPU", "fanrollupstatus": "FAN", "psrollupstatus": "POWER",
	"storagerollupstatus": "STORAGE", "sysmemprimarystatus": "MEMORY", "temprollupstatus": "TEMPERATURE",
	"voltrollupstatus": "VOLTAGE", "currentrollupstatus": "POWER", "intrusionrollupstatus": "CHASSIS", "sdcardrollupstatus": "STORAGE",
	"idsdmrollupstatus": "STORAGE",
}

// oem 은 벤더가 따로 주는 묶음 상태(HPE AggregateHealthStatus, Dell DellSystem)를 읽어 부품 줄로 더하고, 종류별 상태를 돌려줍니다.
// 이름을 모르는 항목은 건너뜁니다.
func (r *hwReader) oem(oem map[string]json.RawMessage) map[string]string {
	worst := map[string]string{}
	put := func(key, val string) {
		kind := hwOemKinds[strings.ToLower(key)]
		if kind == "" || val == "" {
			return
		}
		h := hwHealth(val)
		switch strings.ToLower(val) { // 이중화 상태
		case "redundant":
			h = hwOK
		case "nonredundant", "failedredundant", "degraded":
			h = hwWarn
		}
		if h == hwUnknown {
			return
		}
		worst[kind] = hwWorst(worst[kind], h)
		det := ""
		if h != hwOK {
			det = val
		}
		r.h.Parts = append(r.h.Parts, hwPart{Kind: kind, Name: key, Health: h, Detail: det})
	}
	for vendor, raw := range oem {
		var d struct {
			AggregateHealthStatus map[string]json.RawMessage
			DellSystem            map[string]json.RawMessage
		}
		if hwDecode(raw, &d) != nil {
			continue
		}
		vals := d.DellSystem
		if v := strings.ToLower(vendor); v == "hpe" || v == "hp" {
			vals = d.AggregateHealthStatus
		}
		for _, k := range sortedRawKeys(vals) {
			var s string
			if json.Unmarshal(vals[k], &s) == nil {
				put(k, s)
				continue
			}
			var o struct{ Status hwStat }
			if hwDecode(vals[k], &o) == nil && !o.Status.absent() {
				put(k, orDefault(o.Status.HealthRollup, o.Status.Health))
			}
		}
	}
	return worst
}

func sortedRawKeys(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (r *hwReader) chassis(p string) {
	var d struct {
		ID                               string `json:"Id"`
		Name                             string
		Status                           hwStat
		Thermal, Power                   odataLink
		ThermalSubsystem, PowerSubsystem odataLink
	}
	if !r.read(p, "섀시", &d) {
		return
	}
	r.add("CHASSIS", orDefault(d.Name, orDefault(d.ID, path.Base(p))), d.Status, "")
	type sensor struct {
		Name, FanName, MemberID string
		Status                  hwStat
		ReadingCelsius          *float64
	}
	if d.Thermal.ID != "" {
		var t struct{ Fans, Temperatures []sensor }
		if r.read(d.Thermal.ID, "팬·온도", &t) {
			for _, f := range t.Fans {
				r.add("FAN", orDefault(f.Name, orDefault(f.FanName, f.MemberID)), f.Status, "")
			}
			for _, x := range t.Temperatures {
				det := ""
				if x.ReadingCelsius != nil {
					det = strconv.FormatFloat(*x.ReadingCelsius, 'f', -1, 64) + "°C"
				}
				r.add("TEMPERATURE", orDefault(x.Name, x.MemberID), x.Status, det)
			}
		}
	} else if d.ThermalSubsystem.ID != "" {
		r.subsystem("FAN", "팬", d.ThermalSubsystem.ID, "Fans")
	}
	if d.Power.ID != "" {
		var pw struct {
			PowerSupplies []struct {
				Name, MemberID, Model string
				Status                hwStat
			}
			Redundancy []struct {
				Name   string
				Status hwStat
			}
		}
		if r.read(d.Power.ID, "전원", &pw) {
			for _, s := range pw.PowerSupplies {
				r.add("POWER", orDefault(s.Name, s.MemberID), s.Status, s.Model)
			}
			for _, s := range pw.Redundancy {
				if hwRank(s.Status.worst()) > 1 {
					r.add("POWER", orDefault(s.Name, "전원 이중화"), s.Status, "이중화")
				}
			}
		}
	} else if d.PowerSubsystem.ID != "" {
		r.subsystem("POWER", "전원", d.PowerSubsystem.ID, "PowerSupplies")
	}
}

// subsystem 은 새 규격(ThermalSubsystem·PowerSubsystem)의 묶음과 부품입니다.
func (r *hwReader) subsystem(kind, label, p, field string) {
	b, err := r.get(p)
	if err != nil {
		var rf *RFError
		if !errors.As(err, &rf) || rf.HTTP != 404 {
			r.miss(label, err)
		}
		return
	}
	var d map[string]json.RawMessage
	var st hwStat
	var coll odataLink
	if json.Unmarshal(b, &d) != nil {
		r.miss(label, badJSON(label))
		return
	}
	_ = hwDecode(d["Status"], &st)
	_ = hwDecode(d[field], &coll)
	if hwHealth(st.HealthRollup) != hwUnknown {
		r.add(kind, label+" 전체", st, "")
	}
	if r.full || hwHealth(st.HealthRollup) != hwOK {
		r.each(kind, coll.ID, label)
	}
}

// ---- 장애 기록 ----

var reHWActive = regexp.MustCompile(`(?i)/(activelog|faultlist)$`)

func (r *hwReader) events(sysLogs, mgrLogs []string) {
	seen := false
	for _, group := range [][]string{sysLogs, mgrLogs} {
		for _, coll := range group {
			for _, p := range r.logMembers(coll) {
				seen = true
				r.logEntries(p)
			}
		}
		if seen {
			break // 시스템 쪽에 있으면 BMC 쪽(같은 기록의 사본이거나 접속 기록)은 읽지 않는다
		}
	}
	if !seen {
		r.h.Notes = append(r.h.Notes, "읽을 수 있는 장애 기록이 없습니다")
	}
	sort.SliceStable(r.h.Events, func(i, j int) bool { return r.h.Events[i].Time.After(r.h.Events[j].Time) })
}

func (r *hwReader) logMembers(coll string) []string {
	var out []string
	b, err := r.log(coll, "")
	if err != nil {
		if !errors.Is(err, ErrNotAllowed) {
			r.missLog("장애 기록 목록 읽기 실패: %s", errBrief(err))
		}
		return nil
	}
	ms, _ := membersOf(b)
	for _, m := range ms {
		if clean, _, err := normalizePath(m); err == nil && reHWLog.MatchString(strings.ToLower(clean)) {
			out = append(out, clean)
		}
	}
	return out
}

type hwEntryDoc struct {
	ID       string `json:"@odata.id"`
	Created  string
	Severity string
	Message  string
	Name     string
	Resolved bool
	Oem      map[string]json.RawMessage
}

func (r *hwReader) logEntries(svc string) {
	name := path.Base(svc)
	active := reHWActive.MatchString(svc)
	p := svc + "/Entries"
	fetch := func(q string) (docs []hwEntryDoc, count int, next bool, err error) {
		b, err := r.log(p, q)
		if err != nil {
			return nil, 0, false, err
		}
		var col struct {
			Members []hwEntryDoc
			Count   int    `json:"Members@odata.count"`
			Next    string `json:"Members@odata.nextLink"`
		}
		if hwDecode(b, &col) != nil {
			return nil, 0, false, badJSON("장애 기록")
		}
		return col.Members, col.Count, col.Next != "", nil
	}
	docs, count, next, err := fetch("")
	var rf *RFError
	if errors.As(err, &rf) && rf.HTTP == 404 {
		return
	}
	if err != nil {
		r.missLog("장애 기록(%s) 읽기 실패: %s", name, errBrief(err))
		return
	}
	if len(docs) > 0 && docs[0].Severity == "" && docs[0].Message == "" { // 주소만 있는 목록 (HPE iLO)
		if x, _, n, err := fetch("$expand=."); err == nil && len(x) > 0 && (x[0].Severity != "" || x[0].Message != "") {
			docs, next = x, n
		} else {
			docs, next = r.singles(name, docs), false
		}
	}
	all := docs
	if next && len(docs) > 1 {
		step := len(docs)
		first, last := hwTime(docs[0].Created), hwTime(docs[len(docs)-1].Created)
		skip := step
		if first.Before(last) && count > 2*step { // 오래된 것부터 주는 BMC: 맨 뒤 쪽들로 건너뛴다
			if skip = count - (hwMaxPages-1)*step; skip < step {
				skip = step
			}
		}
		for page := 1; next; page++ {
			if first.After(last) && !last.IsZero() && last.Before(r.since) {
				break // 최신부터 주는 BMC: 기간 앞까지 다 읽음
			}
			if page == hwMaxPages {
				r.h.Notes = append(r.h.Notes, fmt.Sprintf("장애 기록(%s)이 많아 %d건만 읽음", name, len(all)))
				break
			}
			d, _, n, err := fetch("$skip=" + strconv.Itoa(skip))
			if err != nil {
				r.missLog("장애 기록(%s) 일부 읽기 실패: %s", name, errBrief(err))
				break
			}
			if len(d) == 0 || d[0].ID != "" && d[0].ID == docs[0].ID { // $skip 을 모르는 BMC 는 첫 쪽을 다시 준다
				break
			}
			if page == 1 && skip > step && hwTime(d[0].Created).After(r.since) { // 건너뛴 부분에도 기간 안의 기록이 있다
				r.h.Notes = append(r.h.Notes, fmt.Sprintf("장애 기록(%s)이 많아 최근 것만 읽음", name))
			}
			all, next, last = append(all, d...), n, hwTime(d[len(d)-1].Created)
			skip += len(d)
		}
	}
	for _, d := range all {
		if e, ok := r.event(d, name, active); ok {
			r.h.Events = append(r.h.Events, e)
		}
	}
}

// singles 는 주소만 있는 목록의 마지막 항목들을 하나씩 읽습니다.
func (r *hwReader) singles(name string, links []hwEntryDoc) []hwEntryDoc {
	if len(links) > hwMaxSingles {
		r.h.Notes = append(r.h.Notes, fmt.Sprintf("장애 기록(%s) %d건 중 처음·마지막 %d건만 읽음", name, len(links), hwMaxSingles))
		half := hwMaxSingles / 2
		links = append(append([]hwEntryDoc(nil), links[:half]...), links[len(links)-half:]...)
	}
	var out []hwEntryDoc
	for _, l := range links {
		b, err := r.log(l.ID, "")
		if err != nil {
			r.missLog("장애 기록(%s) 항목 읽기 실패: %s", name, errBrief(err))
			break
		}
		var d hwEntryDoc
		if hwDecode(b, &d) == nil {
			out = append(out, d)
		}
	}
	return out
}

// event 는 알릴 기록만 고릅니다: 경고·위험이고, 해결 표시가 없고, 기간 안이거나 시각을 알 수 없는 것.
func (r *hwReader) event(d hwEntryDoc, log string, active bool) (hwEvent, bool) {
	sev := hwHealth(d.Severity)
	if hwRank(sev) < 2 || d.Resolved {
		return hwEvent{}, false
	}
	for _, raw := range d.Oem { // HPE: 조치를 마친 기록
		var o struct {
			Repaired bool
			Severity string
		}
		if hwDecode(raw, &o) == nil && (o.Repaired || strings.EqualFold(o.Severity, "Repaired")) {
			return hwEvent{}, false
		}
	}
	t := hwTime(d.Created)
	if !active && !t.IsZero() && t.Before(r.since) {
		return hwEvent{}, false
	}
	return hwEvent{Time: t, Created: d.Created, Severity: sev, Log: log, Message: hwClean(orDefault(d.Message, d.Name)), Active: active}, true
}

func hwTime(s string) time.Time {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05-0700", "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(f, strings.TrimSpace(s)); err == nil {
			if t.Year() < 2000 { // BMC 시계가 맞지 않은 기록
				return time.Time{}
			}
			return t
		}
	}
	return time.Time{}
}

// hwClean 은 BMC 가 준 글에서 제어문자를 없애고 길이를 줄입니다.
func hwClean(s string) string {
	r := []rune(sanitizeDetail(s))
	if len(r) > 300 {
		r = append(r[:297], []rune("...")...)
	}
	return string(r)
}
