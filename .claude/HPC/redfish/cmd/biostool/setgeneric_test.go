package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"biostool/internal/mockbmc"
)

// Dell·HPE·Lenovo 외 서버(Supermicro·조립 서버) 설정 시험. mock 은 공개 문서에 있는 동작의 합성이며 실장비 확인이 아닙니다.

const (
	smcSD  = "/redfish/v1/systems/1/bios/sd"
	amiSD  = "/redfish/v1/systems/self/bios/sd"
	obmcSD = "/redfish/v1/systems/system/bios/settings"
)

func fastPoll(t *testing.T) {
	old := settingsPoll
	settingsPoll = time.Millisecond
	t.Cleanup(func() { settingsPoll = old })
}

func genSrv(t *testing.T, tree string, so mockbmc.SettingsOptions, mod func(s *mockbmc.Server)) (*mockbmc.Server, string) {
	t.Helper()
	s := startMockTree(t, tree, func(o *mockbmc.Options) { o.Settings = &so })
	if mod != nil {
		mod(s)
	}
	return s, strings.TrimPrefix(s.URL(), "https://")
}

func smcOpts() mockbmc.SettingsOptions {
	return mockbmc.SettingsOptions{ETag: true, NoWildcard: true, PatchStatus: http.StatusAccepted}
}

func amiOpts() mockbmc.SettingsOptions {
	return mockbmc.SettingsOptions{HideEmpty: true, NeedIfMatch: true, WildcardOnly: true, PatchStatus: http.StatusNoContent}
}

func directApply(t *testing.T, rc *runContext, u *unifiedRun, lines ...string) (*setPlan, *setOutcome) {
	t.Helper()
	reqs, errs := parseDirectLines(lines)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	p := buildDirectPlan(rc.Conf, u, reqs)
	out, _ := applyT(t, rc, u, p, false, nil, nil)
	return p, out
}

func pendOf(s *mockbmc.Server, key string) string {
	m := s.Pending()[key]
	var ks []string
	for k, v := range m {
		ks = append(ks, fmt.Sprintf("%s=%v", k, v))
	}
	sort.Strings(ks)
	return strings.Join(ks, " ")
}

// assertNoReboot 는 재부팅을 일으킬 수 있는 요청이 없었는지 봅니다: Actions·Reset, OnReset 이 아닌 ApplyTime, 허용 외 메서드.
func assertNoReboot(t *testing.T, s *mockbmc.Server) {
	t.Helper()
	assertSetSafe(t, s)
	for _, b := range patchBodies(s) {
		if strings.Contains(b, "ApplyTime") && !strings.Contains(b, `"ApplyTime":"OnReset"`) {
			t.Errorf("OnReset 이 아닌 ApplyTime: %s", b)
		}
		patchAttrs(t, b)
	}
	if n := s.Count("POST", "/redfish/v1/Systems"); n != 0 {
		t.Errorf("Systems 아래 POST %d건", n)
	}
}

// 정상: 세 방식(Supermicro=ETag·202·/registries, AMI=404·If-Match *, OpenBMC=Bios/Settings)에서 고른 항목만 쓰이고 결과가 실제와 같다.
func TestGenericApplyNormal(t *testing.T) {
	fastPoll(t)
	so := smcOpts()
	so.VisibleAfter = 2 // 202 뒤 잠시 안 보임
	smc, us := genSrv(t, "supermicro-x13", so, nil)
	ami, ua := genSrv(t, "whitebox-ami", amiOpts(), nil)
	ob, uo := genSrv(t, "whitebox-openbmc", mockbmc.SettingsOptions{ETag: true}, nil)
	other, un := genSrv(t, "supermicro-x13", smcOpts(), func(s *mockbmc.Server) { // 같은 값이라 보낼 것이 없는 서버
		setAttrs(t, s, map[string]interface{}{"HyperThreading_00A1": "Disable", "PatrolScrubInterval_00A6": 12, "QuietPost_00A7": false})
	})
	rc := checkRCFor(t, 4, "", us, ua, uo, un)
	u := runUnifiedSet(t, rc)
	w0 := other.CallCount()
	p, out := directApply(t, rc, u, "hyperthreading_00a1 disable", "PatrolScrubInterval_00A6 12", "QuietPost_00A7 FALSE", "ABCD001 ABCD001Disabled",
		"ABCD004 200", "ABCD011 abcd011disabled", "SmtMode Disabled")
	if out.OK != 3 || out.Fail != 0 {
		t.Errorf("결과 OK=%d Fail=%d\n%s", out.OK, out.Fail, strings.Join(out.Lines, "\n"))
	}
	for _, c := range []struct {
		s         *mockbmc.Server
		key, want string
	}{
		{smc, smcSD, "HyperThreading_00A1=Disable PatrolScrubInterval_00A6=12 QuietPost_00A7=false"},
		{ami, amiSD, "ABCD001=ABCD001Disabled ABCD004=200 ABCD011=ABCD011Disabled"},
		{ob, obmcSD, "SmtMode=Disabled"},
		{other, smcSD, ""},
	} {
		if got := pendOf(c.s, c.key); got != c.want {
			t.Errorf("Pending = %q, 기대 %q", got, c.want)
		}
		assertNoReboot(t, c.s)
	}
	if other.CallCount() != w0 {
		t.Error("보낼 것이 없는 서버에 접속함")
	}
	if im := smc.IfMatches(); len(im) != 1 || !strings.HasPrefix(im[0], `"`) {
		t.Errorf("Supermicro If-Match = %q", im)
	}
	if im := ami.IfMatches(); fmt.Sprint(im) != "[*]" {
		t.Errorf("AMI If-Match = %q", im)
	}
	if !strings.Contains(strings.Join(p.DirectLines(), "\n"), "ABCD001 (SMT Control): ABCD001Auto -> ABCD001Disabled (수정대상)") {
		t.Errorf("미리보기에 화면 이름 없음:\n%s", strings.Join(p.DirectLines(), "\n"))
	}
	if b := patchBodies(ob); len(b) != 1 || !strings.Contains(b[0], `"OnReset"`) {
		t.Errorf("OpenBMC 본문 = %v", b)
	}
	if b := patchBodies(smc); len(b) != 1 || strings.Contains(b[0], "ApplyTime") {
		t.Errorf("Supermicro 본문 = %v", b)
	}
}

// 보호 대상: 이름으로는 알 수 없어도 화면 이름·메뉴로 막고, GrayOut·Hidden·ReadOnly·이름 없는 속성도 보내지 않는다.
func TestGenericProtectedByDisplay(t *testing.T) {
	fastPoll(t)
	smc, us := genSrv(t, "supermicro-x13", smcOpts(), nil)
	ami, ua := genSrv(t, "whitebox-ami", amiOpts(), nil)
	rc := checkRCFor(t, 2, "", us, ua)
	u := runUnifiedSet(t, rc)
	p, _ := directApply(t, rc, u,
		"BootModeSelect_00A8 Legacy", "SecurityFunction01 Security Erase - PSID", "KMSSecurityPolicy Reset", "PowerPerformanceTuning_00A5 BIOS Controls EPB",
		"CPUStepping_00AA 0x3", "SNC_00A3 Enable SNC2", "TurboMode_00A9 Maybe",
		"ABCD005 ABCD005LEGACY", "ABCD006 ABCD006Disabled", "ABCD007 ABCD007Disabled", "ABCD008 ABCD008Disabled", "ABCD009 ABCD009Enabled",
		"ABCD010 ABCD010Disabled", "ABCD002 ABCD002NPS4")
	for _, c := range []struct{ h, a string }{{us, "BootModeSelect_00A8"}, {us, "SecurityFunction01"}, {us, "KMSSecurityPolicy"},
		{ua, "ABCD005"}, {ua, "ABCD006"}, {ua, "ABCD007"}, {ua, "ABCD009"}} {
		if !hasItem(p.Protected, c.h, c.a) {
			t.Errorf("%s 가 보호 대상으로 빠지지 않음", c.a)
		}
	}
	for _, c := range []struct{ h, a, st string }{{us, "PowerPerformanceTuning_00A5", StatusSkippedReadOnly}, {us, "CPUStepping_00AA", StatusSkippedReadOnly},
		{us, "TurboMode_00A9", StatusInvalidValue}, {us, "SNC_00A3", StatusApplied},
		{ua, "ABCD008", StatusInvalidValue}, {ua, "ABCD010", StatusSkippedReadOnly}, {ua, "ABCD002", StatusApplied}} {
		if st, d := itemStatus(t, u, c.h, c.a); st != c.st {
			t.Errorf("%s = %s (%s), 기대 %s", c.a, st, d, c.st)
		}
	}
	if g := pendOf(smc, smcSD); g != "SNC_00A3=Enable SNC2" {
		t.Errorf("smc Pending = %q", g)
	}
	if g := pendOf(ami, amiSD); g != "ABCD002=ABCD002NPS4" {
		t.Errorf("ami Pending = %q", g)
	}
	assertNoReboot(t, smc)
	assertNoReboot(t, ami)

	// 방어 중첩: 계획에 억지로 넣어도 적용 단계가 그 서버를 통째로 막는다 (대기 중인 변경이 없는 새 서버로)
	am2, ua2 := genSrv(t, "whitebox-ami", amiOpts(), nil)
	rc = checkRCFor(t, 1, "", ua2)
	u = runUnifiedSet(t, rc)
	bad := &setPlan{Items: []setItem{
		{Host: ua2, Attr: "ABCD003", From: "ABCD003Enabled", To: "ABCD003Disabled", Source: SetSrcDirect, std: SetSrcDirect},
		{Host: ua2, Attr: "ABCD005", From: "ABCD005UEFI", To: "ABCD005LEGACY", Source: SetSrcDirect, std: SetSrcDirect}}}
	applyT(t, rc, u, bad, true, nil, nil)
	for _, a := range []string{"ABCD003", "ABCD005"} {
		if st, d := itemStatus(t, u, ua2, a); st != StatusProtectedAttr {
			t.Errorf("억지로 넣은 보호 속성이 있는 서버의 %s = %s (%s)", a, st, d)
		}
	}
	if am2.Writes() != 0 {
		t.Errorf("억지로 넣은 보호 속성: 쓰기 %d건", am2.Writes())
	}
}

// 쓸 수 없는 서버: 점검은 되고, 쓰기 요청은 한 건도 나가지 않으며 사유가 나온다.
func TestGenericRefusals(t *testing.T) {
	fastPoll(t)
	bios := "/redfish/v1/Systems/1/Bios"
	setSettings := func(kv map[string]interface{}) func(s *mockbmc.Server) {
		return func(s *mockbmc.Server) {
			must(t, s.Modify(bios, func(m map[string]interface{}) {
				st := m["@Redfish.Settings"].(map[string]interface{})
				for k, v := range kv {
					if v == nil {
						delete(st, k)
					} else {
						st[k] = v
					}
				}
			}))
		}
	}
	link := func(p string) map[string]interface{} { return map[string]interface{}{"@odata.id": p} }
	sys := func(kv map[string]interface{}) func(s *mockbmc.Server) {
		return func(s *mockbmc.Server) { setSys(t, s, kv) }
	}
	allow := smcOpts()
	allow.Allow = "GET, HEAD"
	cases := []struct {
		name, why string
		so        mockbmc.SettingsOptions
		mod       func(s *mockbmc.Server)
	}{
		{"수정 경로 없음", "수정 경로(SettingsObject)를 알려 주지 않음", smcOpts(), setSettings(map[string]interface{}{"SettingsObject": nil})},
		{"수정 경로가 Bios 자신", "허용목록", smcOpts(), setSettings(map[string]interface{}{"SettingsObject": link(bios)})},
		{"다른 System 의 경로", "허용목록", smcOpts(), setSettings(map[string]interface{}{"SettingsObject": link("/redfish/v1/Systems/2/Bios/SD")})},
		{"Actions 로 가는 경로", "허용목록", smcOpts(), setSettings(map[string]interface{}{"SettingsObject": link("/redfish/v1/Systems/1/Actions/ComputerSystem.Reset")})},
		{"절대 URL 경로", "허용목록", smcOpts(), setSettings(map[string]interface{}{"SettingsObject": link("https://192.0.2.9/redfish/v1/Systems/1/Bios/SD")})},
		{"즉시 적용만", "OnReset", smcOpts(), setSettings(map[string]interface{}{"SupportedApplyTimes": []string{"Immediate"}})},
		{"제조사 자리표시", "제조사 이름을 확인할 수 없어", smcOpts(), sys(map[string]interface{}{"Manufacturer": "To Be Filled By O.E.M."})},
		{"모델 자리표시", "모델명을 확인할 수 없어", smcOpts(), sys(map[string]interface{}{"Model": "Default string"})},
		{"모델 없음", "모델명을 확인할 수 없어", smcOpts(), sys(map[string]interface{}{"Model": ""})},
		{"레지스트리 이름 없음", "레지스트리 위치", smcOpts(), func(s *mockbmc.Server) {
			must(t, s.Modify(bios, func(m map[string]interface{}) { delete(m, "AttributeRegistry") }))
		}},
		{"레지스트리 404", "레지스트리를 읽지 못해", smcOpts(), func(s *mockbmc.Server) { s.Remove("/registries/BiosAttributeRegistry.1.0.0.json") }},
		{"레지스트리가 빈 목록", "레지스트리를 읽지 못해", smcOpts(), func(s *mockbmc.Server) {
			must(t, s.Modify("/registries/BiosAttributeRegistry.1.0.0.json", func(m map[string]interface{}) { m["RegistryEntries"] = map[string]interface{}{} }))
		}},
		{"Allow 에 PATCH 없음", "PATCH 를 허용하지 않음", allow, nil},
		{"Settings 가 즉시 적용으로 설정됨", "OnReset", smcOpts(), func(s *mockbmc.Server) {
			must(t, s.Modify(bios+"/SD", func(m map[string]interface{}) {
				m["@Redfish.SettingsApplyTime"] = map[string]interface{}{"ApplyTime": "Immediate"}
			}))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, us := genSrv(t, "supermicro-x13", c.so, c.mod)
			rc := checkRCFor(t, 1, "", us)
			u := runUnifiedSet(t, rc)
			if st := u.Check.Hosts[0].Status; st != "" {
				t.Fatalf("점검이 안 됨: %s", st)
			}
			p, out := directApply(t, rc, u, "HyperThreading_00A1 Disable")
			text := strings.Join(append(p.DirectLines(), out.Lines...), "\n")
			if !strings.Contains(text, c.why) {
				t.Errorf("사유 %q 없음:\n%s", c.why, text)
			}
			if s.Writes() != 0 || out.OK != 0 {
				t.Errorf("Writes=%d OK=%d", s.Writes(), out.OK)
			}
			// 계획을 거치지 않고 바로 적용 단계로 들어와도 보내지 않는다
			applyT(t, rc, u, &setPlan{Items: []setItem{{Host: us, Attr: "HyperThreading_00A1", From: "Enable", To: "Disable", Source: SetSrcDirect, std: SetSrcDirect}}}, true, nil, nil)
			if s.Writes() != 0 {
				t.Errorf("적용 단계에서 쓰기 %d건", s.Writes())
			}
			assertNoReboot(t, s)
		})
	}
}

// 점검 뒤 바뀐 서버: 다른 사람이 Pending 을 걸었거나(계획 전·직전), 현재값이 이미 같으면 쓰지 않는다.
func TestGenericChangedMeanwhile(t *testing.T) {
	fastPoll(t)
	a, ua := genSrv(t, "supermicro-x13", smcOpts(), nil)
	b, ub := genSrv(t, "supermicro-x13", smcOpts(), nil)
	c, uc := genSrv(t, "supermicro-x13", smcOpts(), nil)
	rc := checkRCFor(t, 3, "", ua, ub, uc)
	u := runUnifiedSet(t, rc)
	a.OtherUserSets(smcSD, 0, "TurboMode_00A9", "Disable") // 점검 뒤, 적용 전 → PENDING_EXISTS
	b.OtherUserSets(smcSD, 1, "TurboMode_00A9", "Disable") // 재조회와 전송 직전 확인 사이 → CHANGED
	c.OtherUserSets(smcSD, 2, "TurboMode_00A9", "Disable") // 마지막 확인과 PATCH 사이 → If-Match 412 → CHANGED
	directApply(t, rc, u, "HyperThreading_00A1 Disable")
	for _, x := range []struct {
		h, st string
		s     *mockbmc.Server
	}{{ua, StatusPendingExists, a}, {ub, StatusChanged, b}, {uc, StatusChanged, c}} {
		if st, d := itemStatus(t, u, x.h, "HyperThreading_00A1"); st != x.st {
			t.Errorf("%s (%s), 기대 %s", st, d, x.st)
		}
		if g := pendOf(x.s, smcSD); g != "TurboMode_00A9=Disable" {
			t.Errorf("남의 Pending 이 바뀜: %q", g)
		}
	}
	if len(patchBodies(a))+len(patchBodies(b)) != 0 || len(patchBodies(c)) != 1 {
		t.Errorf("PATCH a=%d b=%d c=%d", len(patchBodies(a)), len(patchBodies(b)), len(patchBodies(c)))
	}
}

// BMC 가 거부하거나 일부만 받은 경우 결과 표시가 실제와 같고, 다시 보내지 않으며, 403 이 계정 차단기를 돌리지 않는다.
func TestGenericRejectAndPartial(t *testing.T) {
	fastPoll(t)
	part := smcOpts()
	part.Drop = []string{"QuietPost_00A7"}
	partial, up := genSrv(t, "supermicro-x13", part, nil)
	fault := func(code int) (*mockbmc.Server, string) {
		return genSrv(t, "supermicro-x13", smcOpts(), func(s *mockbmc.Server) {
			s.SetFault("PATCH "+smcSD, mockbmc.Fault{Status: code})
		})
	}
	type exp struct {
		s        *mockbmc.Server
		h        string
		st, text string
	}
	var exps []exp
	in := []string{up}
	for _, c := range []struct {
		code     int
		st, text string
	}{{403, StatusRejected, "SFT-DCMS-SINGLE"}, {403, StatusRejected, "권한"}, {403, StatusRejected, "권한"}, {403, StatusRejected, "권한"},
		{400, StatusRejected, "400"}, {405, StatusSetUnsupported, "405"}, {412, StatusChanged, "쓰이지 않았음"}, {428, StatusChanged, "쓰이지 않았음"},
		{503, StatusSetError, "부팅 중"}, {401, StatusAuthFail, "401"}} {
		s, h := fault(c.code)
		exps = append(exps, exp{s, h, c.st, c.text})
		in = append(in, h)
	}
	ok, uok := genSrv(t, "supermicro-x13", smcOpts(), nil) // 403 이 이어져도 마지막 서버까지 처리
	in = append(in, uok)
	rc := checkRCFor(t, 1, "", in...)
	rc.Conf.AuthFailStop = 3
	u := runUnifiedSet(t, rc)
	directApply(t, rc, u, "HyperThreading_00A1 Disable", "QuietPost_00A7 false")
	for _, x := range exps {
		if st, d := itemStatus(t, u, x.h, "HyperThreading_00A1"); st != x.st || !strings.Contains(d, x.text) {
			t.Errorf("%s (%s), 기대 %s %q", st, d, x.st, x.text)
		}
		if n := len(patchBodies(x.s)); n != 1 {
			t.Errorf("PATCH %d회 (다시 보내지 않아야 함)", n)
		}
		if g := pendOf(x.s, smcSD); g != "" {
			t.Errorf("Pending = %q", g)
		}
		assertNoReboot(t, x.s)
	}
	if st, _ := itemStatus(t, u, up, "HyperThreading_00A1"); st != StatusApplied {
		t.Errorf("일부 적용: HT = %s", st)
	}
	if st, _ := itemStatus(t, u, up, "QuietPost_00A7"); st != StatusApplyUnconfirmed {
		t.Errorf("일부 적용: 버려진 속성 = %s", st)
	}
	if n := len(patchBodies(partial)); n != 1 {
		t.Errorf("일부 적용 PATCH %d회", n)
	}
	if st, _ := itemStatus(t, u, uok, "HyperThreading_00A1"); st != StatusApplied || pendOf(ok, smcSD) == "" {
		t.Errorf("403 뒤 서버 = %s", st)
	}
}

// 대표서버 기준·표준값(check Y) 경로도 같은 조건을 탄다.
func TestGenericAlignAndProfile(t *testing.T) {
	fastPoll(t)
	ref, ur := genSrv(t, "supermicro-x13", smcOpts(), func(s *mockbmc.Server) {
		setAttrs(t, s, map[string]interface{}{"LLCPrefetch_00A2": "Disable", "BootModeSelect_00A8": "Legacy", "OwnerNote_00AB": "x"})
	})
	h, uh := genSrv(t, "supermicro-x13", smcOpts(), nil)
	rc := checkRCFor(t, 2, "", ur, uh)
	u := runUnifiedSet(t, rc)
	cmp, err := u.Compare(compareRef{Hosts: []string{ur}}, progStage{})
	must(t, err)
	c := buildAlignCands(rc.Conf, u, cmp)
	var pick []int
	for i, r := range c.Rows() {
		if !r.Group && !r.Disabled {
			pick = append(pick, i)
		}
	}
	applyT(t, rc, u, alignPlan(c, pick), false, nil, nil)
	if g := pendOf(h, smcSD); g != "LLCPrefetch_00A2=Disable" { // 문자열(OwnerNote)·부팅은 보내지 않음
		t.Errorf("Pending = %q", g)
	}
	if ref.Writes() != 0 {
		t.Error("대표서버에 씀")
	}

	s2, _ := genSrv(t, "supermicro-x13", smcOpts(), nil)
	w2, _ := genSrv(t, "whitebox-ami", amiOpts(), nil)
	prof := setProf(t, `vendor,model,std_name,attribute,value,verified
SUPERMICRO,SYS-MOCK-X13,hyper_threading,HyperThreading_00A1,Disable,Y
SUPERMICRO,SYS-MOCK-X13,llc_prefetch,LLCPrefetch_00A2,Disable,N
MOCKBUILD Computer,MB-2U4N,hyper_threading,ABCD001,ABCD001Disabled,Y
`)
	rc2 := checkRCFor(t, 2, "", s2.URL(), w2.URL())
	run := runCheckP(t, rc2, prof)
	applyY(t, rc2, run)
	if a, b := pendOf(s2, smcSD), pendOf(w2, amiSD); a != "HyperThreading_00A1=Disable" || b != "ABCD001=ABCD001Disabled" {
		t.Errorf("Pending = %q, %q (verified=Y 만)", a, b)
	}
	// 다시 점검하면 PENDING_OK 이고 다시 보내지 않는다
	run = runCheckP(t, checkRCFor(t, 2, "", s2.URL(), w2.URL()), prof)
	for _, hc := range run.Hosts {
		for _, it := range hc.Items {
			if it.Std == "hyper_threading" && it.Result != StatusPendingOK {
				t.Errorf("재점검 %s = %s", it.Attr, it.Result)
			}
		}
	}
}

// Dell·HPE·Lenovo 는 예전과 같다: If-Match 없음, 직전 재확인 GET 없음, Bios/SD 는 여전히 막힘.
func TestGenericLeavesKnownVendorsAlone(t *testing.T) {
	fastPoll(t)
	s, us := genSrv(t, "hpe-dl360gen11", mockbmc.SettingsOptions{ETag: true, Allow: "GET"}, nil)
	rc := checkRCFor(t, 1, "", us)
	u := runUnifiedSet(t, rc)
	before := s.Count("GET", hpeSettings[:len(hpeSettings)-1])
	directApply(t, rc, u, "ProcTurbo Disabled")
	if fmt.Sprint(s.IfMatches()) != "[]" && s.IfMatches()[0] != "" {
		t.Errorf("If-Match = %q", s.IfMatches())
	}
	if n := s.Count("GET", hpeSettings[:len(hpeSettings)-1]) - before; n != 2 { // 재조회 1 + PATCH 뒤 1
		t.Errorf("Settings GET %d회, 기대 2", n)
	}
	if pendOf(s, pendKeyHPE) != "ProcTurbo=Disabled" {
		t.Errorf("Pending = %q", pendOf(s, pendKeyHPE))
	}
	hc, uc := genSrv(t, "whitebox-ami", amiOpts(), func(s *mockbmc.Server) { // AMI 계열 BMC 를 쓰는 HPE 제품
		must(t, s.Modify("/redfish/v1/Systems/Self", func(m map[string]interface{}) { m["Manufacturer"] = "HPE" }))
	})
	rc = checkRCFor(t, 1, "", uc)
	u = runUnifiedSet(t, rc)
	directApply(t, rc, u, "ABCD001 ABCD001Disabled")
	if st, _ := itemStatus(t, u, uc, "ABCD001"); st != StatusSetUnsupported || hc.Writes() != 0 {
		t.Errorf("HPE Bios/SD = %s, Writes %d", st, hc.Writes())
	}
}

func TestProtText(t *testing.T) {
	for s, want := range map[string]bool{
		"Boot mode select": true, "Quiet Boot": true, "CSM Support": true, "NVMe Firmware Source": true, "SATA Mode": true, "Onboard LAN1": true,
		"Trusted Computing": true, "Administrator Password": true, "Network Stack": true, "PCIe Slot 1 OPROM": true, "NICs": true, "TPM State": true,
		"SMT Control": false, "Hyper-Threading": false, "Serial Communication Port": false, "LLC Prefetch": false, "NUMA nodes per socket": false,
		"Power Technology": false, "Determinism Slider": false, "cTDP": false, "Global C-state Control": false, "Electronic": false, "Plane": false,
		"SR-IOV Support": false, "IOMMU": false, "Above 4G Decoding": false, "Landing Zone": false, "Patrol Scrub": false, "Intel VT for Directed I/O": false,
	} {
		if got := protText(s) != ""; got != want {
			t.Errorf("protText(%q) = %q, 기대 %v", s, protText(s), want)
		}
	}
}

func TestRegistryPathOutsideRedfish(t *testing.T) {
	if _, err := checkAllowed("GET", "/registries/BiosAttributeRegistry.1.0.0.json", ModeReadOnly, ""); err != nil {
		t.Error(err)
	}
	for _, c := range [][2]string{{"PATCH", "/registries/a.json"}, {"POST", "/registries/a.json"}, {"DELETE", "/registries/a.json"}, {"GET", "/registries/a/b.json"},
		{"GET", "/registries/../cgi/a.json"}, {"GET", "/registries/a"}, {"GET", "/cgi/login.json"}} {
		if _, err := checkAllowed(c[0], c[1], ModeSet, ""); err == nil {
			t.Errorf("%s %s 가 허용됨", c[0], c[1])
		}
	}
}
