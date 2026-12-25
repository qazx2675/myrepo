package main

import "testing"

// 장애 기록 경로는 hw_info 빌드의 ModeHW 에서만, 정해 둔 기록만 열린다.
func TestHWLogGate(t *testing.T) {
	logs := []string{
		"/redfish/v1/Systems/1/LogServices", "/redfish/v1/Systems/1/LogServices/IML/Entries/",
		"/redfish/v1/Systems/1/LogServices/IML/Entries/12", "/redfish/v1/Managers/iDRAC.Embedded.1/LogServices/Sel/Entries",
		"/redfish/v1/Systems/1/LogServices/ActiveLog/Entries", "/redfish/v1/Systems/1/LogServices/Log1",
	}
	for _, p := range logs {
		for _, m := range []Mode{ModeReadOnly, ModeSet, ModeAccount} {
			if _, err := checkAllowed("GET", p, m, ""); err == nil {
				t.Errorf("모드 %d 에서 로그 경로가 열림: %s", m, p)
			}
		}
		if _, err := checkAllowed("GET", p, ModeHW, ""); (err == nil) != hwBuild {
			t.Errorf("hwBuild=%t ModeHW %s: %v", hwBuild, p, err)
		}
	}
	for _, p := range []string{
		"/redfish/v1/Systems/1/LogServices/IML/Actions/LogService.ClearLog", "/redfish/v1/Managers/1/LogServices/IEL/Entries",
		"/redfish/v1/Managers/iDRAC.Embedded.1/LogServices/Lclog/Entries", "/redfish/v1/Systems/1/LogServices/IML/Entries/1/Actions",
		"/redfish/v1/Systems/1/LogServices/IML/../../Actions", "/redfish/v1/Systems/1/LogServices/SL/Entries", "/redfish/v1/EventService/SSE",
	} {
		if _, err := checkAllowed("GET", p, ModeHW, ""); err == nil {
			t.Errorf("열리면 안 되는 경로: %s", p)
		}
	}
	for _, c := range [][2]string{
		{"POST", "/redfish/v1/Systems/1/LogServices/IML/Actions/LogService.ClearLog"}, {"PATCH", "/redfish/v1/Systems/1/LogServices/IML/Entries/1"},
		{"DELETE", "/redfish/v1/Systems/1/LogServices/IML/Entries/1"}, {"PATCH", "/redfish/v1/Systems/1/Bios/Settings"},
		{"POST", "/redfish/v1/Systems/1/Actions/ComputerSystem.Reset"}, {"POST", "/redfish/v1/AccountService/Accounts"},
	} {
		if _, err := checkAllowed(c[0], c[1], ModeHW, ""); err == nil {
			t.Errorf("ModeHW 에서 쓰기가 열림: %s %s", c[0], c[1])
		}
	}
	for q, want := range map[string]bool{"$expand=.": true, "$skip=50": true, "$expand=*": false, "$skip=1&x=2": false, "$filter=Severity eq 'OK'": false} {
		if reHWQuery.MatchString(q) != want {
			t.Errorf("쿼리 %q = %t", q, !want)
		}
	}
}
