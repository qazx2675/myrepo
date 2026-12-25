//go:build hwonly

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"biostool/internal/mockbmc"
	"biostool/internal/mockucsm"
)

var hwNow = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

// hwFake 는 경로 → 응답 JSON 입니다. "!503" 이면 그 오류, 없으면 404. 부른 경로를 남깁니다.
type hwFake struct {
	m    map[string]string
	hits []string
}

func (f *hwFake) at(p string) ([]byte, error) {
	f.hits = append(f.hits, p)
	b, ok := f.m[p]
	switch {
	case !ok:
		return nil, &RFError{Status: StatusHTTPError, HTTP: 404}
	case b == "!503":
		return nil, &RFError{Status: StatusBMCError, HTTP: 503}
	}
	return []byte(b), nil
}

func (f *hwFake) read(t *testing.T, full bool) *hwHost {
	t.Helper()
	h := &hwHost{Target: Target{Hostname: "svr1", IP: "192.0.2.1"}}
	r := &hwReader{get: newMemoGet(f.at).fetch, full: full, since: hwNow.AddDate(0, 0, -30), h: h,
		log: func(p, q string) ([]byte, error) {
			if q != "" {
				p += "?" + q
			}
			return f.at(p)
		}}
	if err := r.run(); err != nil {
		t.Fatal(err)
	}
	return h
}

func (f *hwFake) hit(sub string) (n int) {
	for _, h := range f.hits {
		if strings.Contains(h, sub) {
			n++
		}
	}
	return n
}

func odLink(p string) string { return `{"@odata.id":"` + p + `"}` }
func odColl(ps ...string) string {
	for i := range ps {
		ps[i] = odLink(ps[i])
	}
	return `{"Members":[` + strings.Join(ps, ",") + `]}`
}

const okStat = `"Status":{"Health":"OK","HealthRollup":"OK","State":"Enabled"}`

// hwBase 는 모두 정상인 서버입니다. sys 는 System 에 더할 필드입니다.
func hwBase(vendor, sys string) *hwFake {
	return &hwFake{m: map[string]string{
		"/redfish/v1":         `{"Vendor":"` + vendor + `","Systems":` + odLink("/redfish/v1/Systems") + `,"Chassis":` + odLink("/redfish/v1/Chassis") + `,"Managers":` + odLink("/redfish/v1/Managers") + `}`,
		"/redfish/v1/Systems": odColl("/redfish/v1/Systems/1"),
		"/redfish/v1/Systems/1": `{"Manufacturer":"` + vendor + `","Model":"M1","PowerState":"On",` + okStat + `,"ProcessorSummary":{` + okStat + `},"MemorySummary":{` + okStat + `},` +
			`"Memory":` + odLink("/redfish/v1/Systems/1/Memory") + `,"Processors":` + odLink("/redfish/v1/Systems/1/Processors") + `,"Storage":` + odLink("/redfish/v1/Systems/1/Storage") +
			`,"LogServices":` + odLink("/redfish/v1/Systems/1/LogServices") + sys + `}`,
		"/redfish/v1/Systems/1/Memory":                   odColl("/redfish/v1/Systems/1/Memory/D1", "/redfish/v1/Systems/1/Memory/D2"),
		"/redfish/v1/Systems/1/Memory/D1":                `{"DeviceLocator":"DIMM A1","CapacityMiB":65536,` + okStat + `}`,
		"/redfish/v1/Systems/1/Memory/D2":                `{"DeviceLocator":"DIMM A2","CapacityMiB":65536,` + okStat + `}`,
		"/redfish/v1/Systems/1/Storage":                  odColl("/redfish/v1/Systems/1/Storage/R0"),
		"/redfish/v1/Systems/1/Storage/R0":               `{"Id":"R0","Name":"RAID",` + okStat + `,"Drives":[` + odLink("/redfish/v1/Systems/1/Storage/R0/Drives/0") + `,` + odLink("/redfish/v1/Systems/1/Storage/R0/Drives/1") + `]}`,
		"/redfish/v1/Systems/1/Storage/R0/Drives/0":      `{"Name":"Disk 0","CapacityBytes":960000000000,` + okStat + `}`,
		"/redfish/v1/Systems/1/Storage/R0/Drives/1":      `{"Name":"Disk 1","CapacityBytes":960000000000,"FailurePredicted":true,` + okStat + `}`,
		"/redfish/v1/Chassis":                            odColl("/redfish/v1/Chassis/1"),
		"/redfish/v1/Chassis/1":                          `{"Name":"Chassis",` + okStat + `,"Thermal":` + odLink("/redfish/v1/Chassis/1/Thermal") + `,"Power":` + odLink("/redfish/v1/Chassis/1/Power") + `}`,
		"/redfish/v1/Chassis/1/Thermal":                  `{"Fans":[{"Name":"Fan 1",` + okStat + `},{"Name":"Fan 9","Status":{"State":"Absent","Health":null}}],"Temperatures":[{"Name":"Inlet","ReadingCelsius":22,` + okStat + `}]}`,
		"/redfish/v1/Chassis/1/Power":                    `{"PowerSupplies":[{"Name":"PSU 1",` + okStat + `},{"Name":"PSU 2",` + okStat + `}]}`,
		"/redfish/v1/Managers":                           odColl("/redfish/v1/Managers/1"),
		"/redfish/v1/Managers/1":                         `{"Name":"BMC",` + okStat + `}`,
		"/redfish/v1/Systems/1/LogServices":              odColl("/redfish/v1/Systems/1/LogServices/Log1"),
		"/redfish/v1/Systems/1/LogServices/Log1/Entries": `{"Members":[{"Created":"2026-12-20T01:02:03Z","Severity":"OK","Message":"power on"}]}`,
	}}
}

func bad(h *hwHost) (out []string) {
	for _, p := range h.Parts {
		if hwRank(p.Health) > 1 {
			out = append(out, p.Kind+":"+p.Name+":"+p.Health)
		}
	}
	return out
}

func TestHWAllOKReadsOnlyGroups(t *testing.T) {
	f := hwBase("Supermicro", "")
	h := f.read(t, false)
	if h.health() != hwOK || len(bad(h)) != 0 || h.Model != "M1" || h.Vendor != "Supermicro" {
		t.Errorf("%s %v %+v", h.health(), bad(h), h)
	}
	if f.hit("/Memory/") != 0 || f.hit("/Drives/") != 0 {
		t.Errorf("묶음이 정상인데 부품을 하나씩 읽음: %v", f.hits)
	}
	for _, p := range h.Parts {
		if p.Name == "Fan 9" {
			t.Error("꽂히지 않은 팬이 목록에 있음")
		}
	}
	// -full 이면 부품까지 읽어, 묶음이 정상이라고 한 고장 예측 디스크도 찾는다
	h = hwBase("Supermicro", "").read(t, true)
	if h.health() != hwWarn || strings.Join(bad(h), " ") != "DISK:Disk 1:WARNING" {
		t.Errorf("%s %v", h.health(), bad(h))
	}
}

func TestHWMemoryDrill(t *testing.T) {
	f := hwBase("Lenovo", "")
	f.m["/redfish/v1/Systems/1"] = strings.Replace(f.m["/redfish/v1/Systems/1"], `"MemorySummary":{"Status":{"Health":"OK","HealthRollup":"OK"`, `"MemorySummary":{"Status":{"Health":"Critical","HealthRollup":"Critical"`, 1)
	f.m["/redfish/v1/Systems/1/Memory/D2"] = `{"DeviceLocator":"DIMM A2","CapacityMiB":65536,"Status":{"Health":"Critical","State":"Enabled"}}`
	h := f.read(t, false)
	if h.health() != hwCrit || !strings.Contains(strings.Join(bad(h), " "), "MEMORY:DIMM A2:CRITICAL") {
		t.Errorf("%s %v", h.health(), bad(h))
	}
}

func TestHWOemHPE(t *testing.T) {
	f := hwBase("HPE", `,"Oem":{"Hpe":{"AggregateHealthStatus":{"AgentlessManagementService":"Unavailable","FanRedundancy":"Redundant","Fans":{"Status":{"Health":"OK"}},"PowerSupplyRedundancy":"NonRedundant","PowerSupplies":{"PowerSuppliesMismatch":false,"Status":{"Health":"OK"}},"Storage":{"Status":{"Health":"Warning"}}}}}`)
	f.m["/redfish/v1/Systems/1/LogServices"] = odColl("/redfish/v1/Systems/1/LogServices/SL/", "/redfish/v1/Systems/1/LogServices/IML/")
	e := "/redfish/v1/Systems/1/LogServices/IML/Entries"
	f.m[e] = odColl(e+"/1", e+"/2")
	f.m[e+"?$expand=."] = `{"Members":[
{"@odata.id":"` + e + `/1","Created":"2026-12-24T01:00:00Z","Severity":"Critical","Message":"Drive failed","Oem":{"Hpe":{"Repaired":false,"Severity":"Critical"}}},
{"@odata.id":"` + e + `/2","Created":"2026-12-23T01:00:00Z","Severity":"Warning","Message":"fixed one","Oem":{"Hpe":{"Repaired":true,"Severity":"Repaired"}}},
{"@odata.id":"` + e + `/3","Created":"2026-01-01T01:00:00Z","Severity":"Critical","Message":"old one","Oem":{"Hpe":{"Repaired":false}}}]}`
	h := f.read(t, false)
	got := strings.Join(bad(h), " ")
	if !strings.Contains(got, "POWER:PowerSupplyRedundancy:WARNING") || !strings.Contains(got, "STORAGE:Storage:WARNING") || !strings.Contains(got, "DISK:Disk 1:WARNING") {
		t.Errorf("%v", got)
	}
	if len(h.Events) != 1 || h.Events[0].Message != "Drive failed" {
		t.Errorf("조치 완료·기간 밖 기록이 섞임: %+v", h.Events)
	}
	if f.hit("/SL") != 0 {
		t.Error("장애 기록이 아닌 로그를 읽음")
	}
}

func dellPages(desc bool, pages, per int) map[string]string {
	m := map[string]string{}
	total := pages * per
	for p := 0; p < pages; p++ {
		var ms []string
		for i := 0; i < per; i++ {
			n := p*per + i
			days := n // 최신부터
			if !desc {
				days = total - 1 - n
			}
			ms = append(ms, fmt.Sprintf(`{"@odata.id":"/e/%d","Created":"%s","Severity":"Critical","Message":"d%d"}`, n, hwNow.AddDate(0, 0, -days).Format("2006-01-02T15:04:05-07:00"), days))
		}
		next := ""
		if p < pages-1 {
			next = `,"Members@odata.nextLink":"x"`
		}
		q := ""
		if p > 0 {
			q = fmt.Sprintf("?$skip=%d", p*per)
		}
		m[q] = fmt.Sprintf(`{"Members@odata.count":%d,"Members":[%s]%s}`, total, strings.Join(ms, ","), next)
	}
	return m
}

func TestHWOemDellAndPaging(t *testing.T) {
	for _, desc := range []bool{true, false} {
		f := hwBase("Dell Inc.", `,"Oem":{"Dell":{"DellSystem":{"PSRollupStatus":"Degraded","FanRollupStatus":"OK","LicensingRollupStatus":"Error","StorageRollupStatus":"Unknown"}}}`)
		delete(f.m, "/redfish/v1/Systems/1/LogServices")
		f.m["/redfish/v1/Managers/1"] = `{"Name":"iDRAC",` + okStat + `,"LogServices":` + odLink("/redfish/v1/Managers/1/LogServices") + `}`
		f.m["/redfish/v1/Managers/1/LogServices"] = odColl("/redfish/v1/Managers/1/LogServices/Lclog", "/redfish/v1/Managers/1/LogServices/Sel")
		for q, b := range dellPages(desc, 20, 10) {
			f.m["/redfish/v1/Managers/1/LogServices/Sel/Entries"+q] = b
		}
		h := f.read(t, false)
		if strings.Join(bad(h), " ") != "POWER:PSRollupStatus:WARNING" {
			t.Errorf("desc=%t %v", desc, bad(h))
		}
		if len(h.Events) < 29 || h.Events[0].Message != "d0" {
			t.Errorf("desc=%t 최근 30일 기록을 다 찾지 못함: %d건", desc, len(h.Events))
		}
		if n := f.hit("Sel/Entries"); n > hwMaxPages {
			t.Errorf("desc=%t 쪽을 너무 많이 읽음: %d", desc, n)
		}
		if f.hit("Lclog/") != 0 {
			t.Error("Lclog 를 읽음")
		}
	}
}

func TestHWLenovoActiveLog(t *testing.T) {
	f := hwBase("Lenovo", "")
	f.m["/redfish/v1/Systems/1/LogServices"] = odColl("/redfish/v1/Systems/1/LogServices/PlatformLog", "/redfish/v1/Systems/1/LogServices/ActiveLog", "/redfish/v1/Systems/1/LogServices/AuditLog")
	f.m["/redfish/v1/Systems/1/LogServices/PlatformLog/Entries"] = `{"Members":[]}`
	// 오래전에 시작됐어도 지금 이어지는 장애는 보인다
	f.m["/redfish/v1/Systems/1/LogServices/ActiveLog/Entries"] = `{"Members":[{"Created":"2020-06-02T02:20:07.639+00:00","Severity":"Critical","Message":"processor 1 has a Configuration Mismatch."}]}`
	h := f.read(t, false)
	if h.health() != hwCrit || len(h.Events) != 1 || !h.Events[0].Active {
		t.Errorf("%s %+v", h.health(), h.Events)
	}
	if f.hit("AuditLog/") != 0 {
		t.Error("감사 기록을 읽음")
	}
}

func TestHWNeverSaysOKWhenUnread(t *testing.T) {
	f := hwBase("HPE", "")
	f.m["/redfish/v1/Chassis/1/Thermal"] = "!503"
	if h := f.read(t, false); h.health() != hwPartial {
		t.Errorf("팬·온도를 못 읽었는데 %s", h.health())
	}
	f = hwBase("HPE", "")
	f.m["/redfish/v1/Systems/1/LogServices/Log1/Entries"] = "!503"
	if h := f.read(t, false); h.health() != hwPartial {
		t.Errorf("장애 기록을 못 읽었는데 %s", h.health())
	}
	f = &hwFake{m: map[string]string{"/redfish/v1": `{}`, "/redfish/v1/Systems": odColl("/redfish/v1/Systems/1"), "/redfish/v1/Systems/1": `{"Model":"X","Status":{"Health":null}}`}}
	if h := f.read(t, false); h.health() != hwUnknown {
		t.Errorf("상태를 주지 않는 BMC 인데 %s", h.health())
	}
	f = hwBase("X", "")
	f.m["/redfish/v1/Systems/1"] = strings.Replace(f.m["/redfish/v1/Systems/1"], `"Status":{"Health":"OK","HealthRollup":"OK"`, `"Status":{"Health":"이상한값","HealthRollup":7`, 1)
	if h := f.read(t, false); h.health() != hwOK { // 다른 부품은 정상으로 읽혀야 한다
		t.Errorf("모양이 다른 필드 하나 때문에 %s", h.health())
	}
}

// 실제 Client 로 모의 BMC 를 읽는다: 읽기만 하고, 세션을 지우고, 접속 실패를 정상으로 보이지 않는다.
func TestHWEndToEnd(t *testing.T) {
	dir := t.TempDir()
	put := func(name string, f *hwFake) *mockbmc.Tree {
		for p, b := range f.m {
			file := filepath.Join(dir, name, filepath.FromSlash(strings.TrimPrefix(p, "/"))+".json")
			os.MkdirAll(filepath.Dir(file), 0o755)
			if err := os.WriteFile(file, []byte(b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		tr, err := mockbmc.LoadTree(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	sess := func(f *hwFake) *hwFake {
		f.m["/redfish/v1/SessionService/Sessions"] = `{"Members":[]}`
		return f
	}
	ok, fan := sess(hwBase("HPE", "")), sess(hwBase("Dell Inc.", ""))
	fan.m["/redfish/v1/Chassis/1/Thermal"] = `{"Fans":[{"Name":"Fan 3","Status":{"Health":"Critical","State":"Enabled"}}]}`
	farm, port := newFarmOrSkip(t, mockbmc.FarmOptions{})
	trees := []*mockbmc.Tree{put("ok", ok), put("fan", fan)}
	var ips []string
	for i := 0; i < 40; i++ {
		ips = append(ips, farmIP(i))
		if err := farm.AddHost(ips[i], trees[i%2], mockbmc.HostOptions{User: testUser, Pass: testPass}); err != nil {
			t.Fatal(err)
		}
	}
	rc := farmRC(t, append(ips, "127.0.200.1"), port, 20, 3)
	old := checkClientGap
	checkClientGap = -1
	defer func() { checkClientGap = old }()
	o := hwOpts{Days: 30, Now: hwNow, Out: filepath.Join(dir, "results")}
	hosts := hwSweep(rc, o, nil)
	n := map[string]int{}
	for _, h := range hosts {
		n[h.health()]++
	}
	if n[hwOK] != 20 || n[hwCrit] != 20 || n[StatusUnreachable] != 1 {
		t.Fatalf("판정 %v / %+v", n, hosts[0])
	}
	tot := farm.Totals()
	if tot.Writes != 0 || tot.Sessions.Created != 40 || tot.Sessions.Deleted != 40 {
		t.Errorf("BMC 에 남긴 것: %+v", tot)
	}
	var out bytes.Buffer
	hwReport(&out, hosts, o, painter{})
	for _, w := range []string{"Fan 3", "읽지 못한 서버 1대", "합계 41대"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("화면에 %q 가 없음:\n%s", w, out.String())
		}
	}
	d, err := hwSave(hosts, o)
	if err != nil {
		t.Fatal(err)
	}
	if l := readLines(t, filepath.Join(d, "hw_summary.tsv")); len(l) != 42 || !strings.HasPrefix(l[0], "hostname\tip\tvendor\tmodel\tstatus") {
		t.Errorf("hw_summary.tsv %d줄 %q", len(l), l[0])
	}
	if l := readLines(t, filepath.Join(d, "retry.txt")); len(l) != 1 {
		t.Errorf("retry.txt %v", l)
	}
	if strings.Contains(out.String(), testPass) {
		t.Error("비밀번호가 화면에 나옴")
	}
}

func TestHWFaultMap(t *testing.T) {
	for in, want := range map[string]string{"critical": hwCrit, "major": hwCrit, "minor": hwWarn, "warning": hwWarn, "cleared": "", "info": "", "condition": ""} {
		if hwFault(in) != want {
			t.Errorf("%s → %q", in, hwFault(in))
		}
	}
}

func TestHWCiscoXML(t *testing.T) {
	srv, err := mockucsm.Parse([]byte(`{"user":"u","password":"p","servers":[
{"dn":"sys/chassis-1/blade-1","class":"computeBlade","model":"UCSB-B200-M5","sp_name":"cvm01","faults":[
 {"dn":"memory-array-1/mem-3/fault-F0185","severity":"major","code":"F0185","type":"equipment","created":"2026-12-20T03:04:05","descr":"DIMM DIMM_A3 operability: inoperable"},
 {"dn":"fault-F0174","severity":"cleared","code":"F0174","type":"equipment","descr":"old"},
 {"dn":"fault-F9999","severity":"major","code":"F9999","type":"fsm","descr":"fsm retry"}]},
{"dn":"sys/chassis-1/blade-10","class":"computeBlade","model":"UCSB-B200-M5","sp_name":"cvm10"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	srv.User, srv.Password = testUser, testPass
	addr, err := srv.ListenTLS("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	port := addr[strings.LastIndex(addr, ":")+1:]
	rc := &runContext{Conf: &Config{User: testUser, Timeout: 5 * time.Second, Insecure: true}, Password: testPass}
	at := func(name string) *hwHost {
		return hwCheck(rc, Target{Hostname: name, IP: "127.0.0.1", Port: port, XML: true}, hwOpts{Days: 30, Now: hwNow})
	}
	h := at("cvm01")
	if h.health() != hwCrit || len(h.Events) != 1 || !strings.Contains(h.Events[0].Message, "memory-array-1/mem-3: DIMM") {
		t.Errorf("%s %+v %s", h.health(), h.Events, h.Detail)
	}
	if h = at("cvm10"); h.health() != hwOK || len(h.Events) != 0 { // blade-1 의 장애가 blade-10 에 섞이지 않아야 함
		t.Errorf("%s %+v %s", h.health(), h.Events, h.Detail)
	}
}
