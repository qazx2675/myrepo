// dcgm_skip.go - --skip-dcgm: DCGM 설치를 건너뛰고, 사용자가 y 로 답하면 설치된 DCGM 을 삭제
package main

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strings"
)

// dcgmUninstallScript 는 설치된 DCGM(3·4) 패키지를 모두 지운다. 다른 패키지가 DCGM 을 필요로 하면
// 그 패키지까지 지우지 않고 실패하도록 dnf 대신 rpm -e 를 쓴다(저장소도 필요 없다).
const dcgmUninstallScript = `(
pkgs=$(rpm -qa --qf '%{NAME}\n' 'datacenter-gpu-manager*' | sort -u)
if [ -z "$pkgs" ]; then exit 0; fi
echo "DCGM 패키지 삭제:" $pkgs
rpm -e --test $pkgs || exit 1
systemctl disable --now nvidia-dcgm 2>/dev/null
rpm -e $pkgs
)`

// dcgmLabel 은 질문 목록에 쓸 설치된 DCGM 패키지 설명이다.
func dcgmLabel(d *DcgmState) string {
	if s := d.summary(); s != "-" {
		return s
	}
	var n []string
	for k, v := range d.Pkgs {
		n = append(n, k+" "+v)
	}
	sort.Strings(n)
	return strings.Join(n, ", ")
}

// AskRemoveDcgm 은 DCGM 이 설치된 서버를 보여 주고 삭제할지 한 번만 묻는다. y 면 드라이버를 건너뛰는
// 서버도 포함해 모두 삭제 대상으로 표시한다. 현황 수집에 실패한 서버는 뺀다.
func AskRemoveDcgm(in *bufio.Reader, out io.Writer, ts []*Target) error {
	var cand []*Target
	for _, t := range ts {
		if t.Fail == "" && len(t.Status.DCGM.Pkgs) > 0 {
			cand = append(cand, t)
		}
	}
	if len(cand) == 0 {
		fmt.Fprintln(out, "DCGM 이 설치된 서버가 없습니다.")
		return nil
	}
	fmt.Fprintln(out, "DCGM 이 설치된 서버:")
	for _, t := range cand {
		note := ""
		if t.Skip != "" {
			note = "  (드라이버는 건너뜀)"
		}
		fmt.Fprintf(out, "  %s  %s%s\n", t.Host, dcgmLabel(&t.Status.DCGM), note)
	}
	for {
		fmt.Fprintf(out, "위 %d대의 DCGM 을 삭제할까요? y(삭제)/n(그대로 둠): ", len(cand))
		s, err := in.ReadString('\n')
		switch strings.TrimSpace(s) {
		case "y", "Y":
			for _, t := range cand {
				t.RemoveDcgm = true
				if t.Skip != "" {
					t.Skip, t.RemoveOnly = "", true
				}
			}
			return nil
		case "n", "N":
			return nil
		}
		if err != nil {
			return fmt.Errorf("DCGM 삭제 여부를 받지 못했습니다: %w", err)
		}
		fmt.Fprintln(out, "잘못된 입력입니다.")
	}
}

// needGoscp 는 파일을 보낼 scp 방식 서버가 있는지 본다.
func needGoscp(ts []*Target) bool {
	for _, t := range ts {
		if t.Skip == "" && t.Fail == "" && (!t.RemoveOnly || t.FixFM) && t.Method == methodScp {
			return true
		}
	}
	return false
}

// removeDCGM 은 설치된 DCGM 을 삭제한다. 실패하면 t.Fail 을 채우고 false(드라이버 설치도 하지 않는다).
func removeDCGM(cfg *Config, t *Target, l *hostLog) bool {
	l.say("DCGM 삭제 중 (%s)", dcgmLabel(&t.Status.DCGM))
	if _, rc := l.run(cfg, "DCGM 삭제", dcgmUninstallScript, shortTimeout); rc != 0 {
		t.Fail = "dcgm uninstall failed"
		l.say("fail: DCGM 을 삭제하지 못했습니다. 자세한 내용은 호스트 로그를 보세요")
		return false
	}
	t.Dcgm = &DcgmState{}
	t.DcgmNote = "삭제됨"
	l.say("DCGM 삭제 완료")
	return true
}

// keepDCGM 은 DCGM 설치를 건너뛴다. 남겨 둔 DCGM 이 설치 전에 켜져 있었으면 다시 켠다
// (모듈을 내리느라 멈췄을 수 있다).
func keepDCGM(cfg *Config, t *Target, l *hostLog) {
	if t.RemoveDcgm {
		return
	}
	t.DcgmNote = "skip(--skip-dcgm)"
	if t.Status.DCGM.Active != "active" {
		return
	}
	if _, rc := l.run(cfg, "nvidia-dcgm 시작", "systemctl start nvidia-dcgm", shortTimeout); rc != 0 {
		l.say("경고: nvidia-dcgm 을 다시 켜지 못했습니다(드라이버는 성공)")
	}
}
