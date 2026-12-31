package main

import "testing"

func TestHostRules(t *testing.T) {
	const tpl = "OO 서버 OS 패치(OO대)"
	for detail, want := range map[string]string{
		"S2SBR0001 서버 패치 요청":                               "S2SBR0001 서버 OS 패치(1대)",
		"대상\nSBR0001\nSBR0002\nSPR0002\nSPR0003\n패치":       "SBR,SPR 서버 OS 패치(4대)",
		"S3ABC0001, S3ABC0002, S4XYZ0001 and raid5 nvme01": "S3ABC,S4XYZ 서버 OS 패치(3대)",
		"PMNODE12345 PMNODE12346":                          "PMNODE 서버 OS 패치(2대)",
		"H0001-H0009 작업":                                   "H 서버 OS 패치(OO대)",
		"web01 서버":                                         "web01 서버 OS 패치(1대)",
	} {
		if got := fillSlots(detail, tpl, newHostCfg(Settings{})).Text; got != want {
			t.Errorf("%q: got %q want %q", detail, got, want)
		}
	}
	custom := newHostCfg(Settings{HostRules: []string{"KR@@###"}, HostWorks: []string{"점검 대상 OO 확인"}})
	if got := fillSlots("KRab001 그리고 KRab002, web01", "점검 대상 OO 확인", custom).Text; got != "점검 대상 KRab 확인" {
		t.Errorf("더한 규칙과 고른 작업내용: %q", got)
	}
	if _, err := NormalizeSettings(Settings{Target: 450, HostRules: []string{"*"}}); err == nil {
		t.Error("숫자 자리 없는 규칙은 거절해야 한다")
	}
}
