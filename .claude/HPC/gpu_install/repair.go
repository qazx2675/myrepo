// repair.go - 드라이버가 같은 버전이라 건너뛰는 서버에서 빠진 것(DCGM·Fabric Manager·rc.local 설정)만 진행한다.
package main

import (
	"fmt"
	"io"
	"strings"
)

// fmSurveyScript 는 설치된 Fabric Manager 패키지("이름 버전")와 서비스 상태를 찍는다.
const fmSurveyScript = `rpm -qa --qf '%{NAME} %{VERSION}\n' 2>/dev/null | grep -iE '^nvidia-fabric-?manager(-[0-9]+|-direct)? ' | sed 's/^/GI_FMPKG=/'
echo "GI_FMSVC=$(systemctl is-active nvidia-fabricmanager 2>/dev/null) $(systemctl is-enabled nvidia-fabricmanager 2>/dev/null)"
`

// fmProblem 은 드라이버 ver 기준으로 Fabric Manager 에 빠진 것이다. 필요 없거나 정상이면 "".
// 620 계열부터는 FM 버전이 드라이버와 달라 nvidia-fabricmanager-direct 가 있는지만 본다.
func fmProblem(st *HostStatus, ver string) string {
	if !needFM(st) {
		return ""
	}
	found := false
	for _, p := range st.FMPkgs {
		name, v, _ := strings.Cut(p, " ")
		if fmDirect(ver) {
			found = found || strings.HasSuffix(name, "-direct")
		} else {
			found = found || v == ver
		}
	}
	switch {
	case !found && len(st.FMPkgs) == 0:
		return "Fabric Manager 없음"
	case !found:
		return "Fabric Manager 버전 다름(" + strings.Join(st.FMPkgs, ", ") + ")"
	case st.NVSwitch && st.FMService != "active enabled":
		return "Fabric Manager 서비스 꺼짐"
	}
	return ""
}

// MarkRepair 는 같은 버전이라 건너뛴 서버(DCGM 복구·삭제만 하는 서버 포함)에서 Fabric Manager 나
// 컴퓨트 모드 설정이 빠졌으면 그것도 진행하게 한다.
func MarkRepair(out io.Writer, dir string, ts []*Target) {
	for _, t := range ts {
		same := t.Skip == skipSameVersion || t.Skip == skipSameRpm
		if t.Fail != "" || t.Status.GPUs == 0 || !(same || t.DcgmOnly || t.RemoveOnly) {
			continue
		}
		var what []string
		if p := fmProblem(t.Status, t.Version); p != "" {
			if _, need := fmFile(dir, t); need != "" {
				fmt.Fprintf(out, yellow+"%s: %s - 설치 파일이 없어 진행하지 못합니다 (%s)"+reset+"\n", t.Host, p, need)
			} else {
				t.FixFM = true
				what = append(what, p)
			}
		}
		if _, _, res := compareCMode(t.Status); res == cmodeDiff {
			t.FixRc = true
			what = append(what, "컴퓨트 모드가 rc.local 설정과 다름")
		}
		if len(what) == 0 {
			continue
		}
		if same {
			t.Skip, t.DcgmOnly, t.NoDcgm = "", true, true
		}
		fmt.Fprintf(out, "%s: 드라이버 %s 는 같은 버전이라 건너뛰고 빠진 것을 진행합니다 (%s)\n", t.Host, t.Status.Driver, strings.Join(what, ", "))
	}
}

// repairHost 는 드라이버를 건너뛰는 서버에서 Fabric Manager → DCGM → rc.local 순서로 필요한 것만 한다.
func repairHost(cfg *Config, t *Target, l *hostLog) {
	if t.FixFM && (!prepareFM(cfg, t, l) || !installFM(cfg, t, l)) {
		return
	}
	if t.DcgmOnly && !t.NoDcgm {
		installDCGM(cfg, t, l)
	}
	if t.FixRc && t.Fail == "" {
		runRcLocal(cfg, t, l)
	}
}
