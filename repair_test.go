package main

import (
	"bytes"
	"reflect"
	"testing"
)

func TestFMProblem(t *testing.T) {
	for _, c := range []struct {
		name string
		st   HostStatus
		ver  string
		want string
	}{
		{"필요 없음", HostStatus{}, "580.1", ""},
		{"없음", HostStatus{NVSwitch: true}, "580.1", "Fabric Manager 없음"},
		{"버전 다름", HostStatus{FabricManager: "x", FMPkgs: []string{"nvidia-fabricmanager 570.1"}}, "580.1", "Fabric Manager 버전 다름(nvidia-fabricmanager 570.1)"},
		{"서비스 꺼짐", HostStatus{NVSwitch: true, FMPkgs: []string{"nvidia-fabricmanager 580.1"}, FMService: "inactive enabled"}, "580.1", "Fabric Manager 서비스 꺼짐"},
		{"정상", HostStatus{NVSwitch: true, FMPkgs: []string{"nvidia-fabricmanager 580.1"}, FMService: "active enabled"}, "580.1", ""},
		{"NVSwitch 없으면 서비스는 보지 않음", HostStatus{FabricManager: "x", FMPkgs: []string{"nvidia-fabricmanager 580.1"}}, "580.1", ""},
		{"620 direct", HostStatus{NVSwitch: true, FMPkgs: []string{"nvidia-fabricmanager-direct 1.2"}, FMService: "active enabled"}, "620.70.10", ""},
	} {
		if got := fmProblem(&c.st, c.ver); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

// 같은 버전 서버는 빠진 것이 있으면 건너뛰지 않고, 모두 정상이면 그대로 건너뛴다.
func TestMarkRepair(t *testing.T) {
	st := okStatus()
	st.Driver = "550.54.14"
	st.CMode = map[int]string{0: "DEFAULT"}
	st.RcModes = []string{"nvidia-smi -c EXCLUSIVE_PROCESS"}
	diff := newTarget(methodMount, st)
	diff.Skip = skipSameRpm
	ok := newTarget(methodMount, okStatus())
	ok.Skip = skipSameVersion
	other := newTarget(methodMount, st)
	other.Skip = "재설치 안 함"
	var out bytes.Buffer
	MarkRepair(&out, t.TempDir(), []*Target{diff, ok, other})
	if diff.Skip != "" || !diff.DcgmOnly || !diff.NoDcgm || !diff.FixRc || diff.FixFM {
		t.Errorf("설정 다름: %+v", diff)
	}
	if ok.Skip != skipSameVersion || other.Skip != "재설치 안 함" {
		t.Errorf("정상·다른 버전: %q %q", ok.Skip, other.Skip)
	}
}

// 드라이버는 건드리지 않고 빠진 설정만 적용한다.
func TestRepairHostRcOnly(t *testing.T) {
	f := &fakeHost{}
	f.use(t)
	tg := newTarget(methodMount, okStatus())
	tg.DcgmOnly, tg.NoDcgm, tg.FixRc = true, true, true
	installHost(&Config{AutofsPath: "/auto"}, tg)
	if tg.Fail != "" || !reflect.DeepEqual(f.kinds(), []string{"rc.local"}) {
		t.Errorf("fail=%q %q", tg.Fail, f.kinds())
	}
}
