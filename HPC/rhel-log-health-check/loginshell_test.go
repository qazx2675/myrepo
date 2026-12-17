package main

import (
	"os/exec"
	"testing"
	"time"
)

// 원격 계정의 로그인 셸이 csh/tcsh여도 점검 스크립트는 bash로 돌아야 한다.
// ssh·gossh는 원격 명령을 "로그인셸 -c 명령"으로 실행하므로, csh 계정에서 bash 문법을 그대로 보내면
// echo 줄만 실행되고 나머지는 오류로 빠져 재부팅·last·날짜 결과가 비어 나온다.
func TestLoginShellCsh(t *testing.T) {
	ran := false
	for _, sh := range []string{"tcsh", "csh"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		ran = true
		t.Run(sh, func(t *testing.T) {
			cfg := setupHost(t, []logFile{
				{"messages", "rot_current.log", 0},
				{"messages.1", "rot_dot1.log", 72 * time.Hour},
				{"messages.2.gz", "rot_dot2.log", 240 * time.Hour},
			})
			cfg.Runner = []string{sh, "-f", "-c", "{cmd}"}
			r := runHost(t, cfg, Options{AllReboots: true, Rotated: -1, Date: "2026-11-30"})
			if len(r.Reboots) != 2 {
				t.Errorf("Reboots=%d, want 2", len(r.Reboots))
			}
			if !r.LastChecked || len(r.LastBoots) == 0 {
				t.Errorf("last 재부팅 기록을 못 읽음: checked=%v err=%q", r.LastChecked, r.LastErr)
			}
			if r.Date == nil || !r.Date.Present {
				t.Errorf("날짜 로그 존재 미검출")
			}
		})
	}
	if !ran {
		t.Skip("csh/tcsh가 없어 건너뜀")
	}
}
