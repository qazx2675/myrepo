package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 원격 계정의 로그인 셸이 csh/tcsh여도 점검 스크립트는 bash로 돌아야 한다.
// ssh·gossh는 원격 명령을 "로그인셸 -c 명령"으로 실행하므로, csh 계정에서 bash 문법을 그대로 보내면
// echo 줄만 실행되고 나머지는 오류로 빠져 설치일 '확인 불가'·재부팅 '-'로 나온다.
func TestLoginShellCsh_PerHost(t *testing.T) {
	for _, sh := range []string{"tcsh", "csh"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		t.Run(sh, func(t *testing.T) {
			cfg := setupHost(t, rotationFiles())
			cfg.InstallDatePaths = []string{cfg.MessagesPath}
			cfg.Runner = []string{sh, "-f", "-c", "{cmd}"}
			r := runHost(t, cfg, Options{Rotated: -1})
			checkLoginShellReport(t, r)
		})
	}
}

// gossh 모드: 가짜 gossh가 각 호스트에서 "로그인셸 -c 명령"을 실행하고 "host: 줄" 형식으로 출력한다.
func TestLoginShellCsh_Gossh(t *testing.T) {
	for _, sh := range []string{"tcsh", "csh", "bash"} {
		shPath, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		t.Run(sh, func(t *testing.T) {
			cfg := setupHost(t, rotationFiles())
			cfg.InstallDatePaths = []string{cfg.MessagesPath}
			fake := filepath.Join(t.TempDir(), "gossh")
			// 인자: -w 호스트파일 [추가인자] -script 명령
			script := "#!/bin/bash\n" +
				"hf=''; while [ $# -gt 1 ]; do case \"$1\" in -w) hf=$2; shift 2;; -script) shift;; *) shift;; esac; done\n" +
				"cmd=$1\n" +
				"while read -r h; do [ -n \"$h\" ] || continue; " + shPath + " " + shFlag(sh) + " -c \"$cmd\" 2>/dev/null | sed \"s/^/$h: /\"; done < \"$hf\"\n"
			if err := os.WriteFile(fake, []byte(script), 0755); err != nil {
				t.Fatal(err)
			}
			cfg.RunnerMode = "gossh"
			cfg.GosshBin = fake
			opt := Options{Rotated: -1, NoSar: true, RebootDepth: 3}
			if err := opt.resolveDates(); err != nil {
				t.Fatal(err)
			}
			reps := checkAllHosts(cfg, opt, []string{"host1"})
			if len(reps) != 1 || reps[0].Err != nil {
				t.Fatalf("gossh 모드 실패: %+v", reps)
			}
			checkLoginShellReport(t, reps[0])
		})
	}
}

func checkLoginShellReport(t *testing.T, r *HostReport) {
	t.Helper()
	if r.OSInstall.Date == "" {
		t.Errorf("설치일을 못 찾음(확인 불가): %+v", r.OSInstall)
	}
	if len(r.Reboots) == 0 {
		t.Errorf("재부팅을 못 찾음")
	}
	if len(r.LastBoots) == 0 {
		t.Errorf("last 재부팅 기록을 못 읽음")
	}
}

// shFlag는 시험용 셸에서 사용자 설정 파일을 읽지 않게 하는 옵션이다(bash의 -f는 글롭을 끄므로 쓰지 않는다).
func shFlag(sh string) string {
	if sh == "bash" {
		return "--norc"
	}
	return "-f"
}

// root가 아닌 계정이라 messages를 못 읽으면 리포트에 이유가 나와야 한다(빈 '-'만 보이지 않게).
func TestAccess_MessagesNotReadable(t *testing.T) {
	cfg := defaultConfig()
	if err := cfg.compile(); err != nil {
		t.Fatal(err)
	}
	r := &HostReport{Host: "h1"}
	out := "===ACCESS===\nuser=opsuser\nmsg=noread\n===OSINSTALL===\n===PROBLEMS===\n"
	parseHostLogPhase(cfg, Options{Rotated: -1}, r, out)
	if !r.MsgNoRead || r.LoginUser != "opsuser" {
		t.Fatalf("ACCESS 해석 실패: %+v", r)
	}
	rep := RenderReport([]*HostReport{r}, Options{Rotated: -1, NoSar: true})
	if !strings.Contains(rep, "opsuser") || !strings.Contains(rep, "읽을 권한이 없어") {
		t.Errorf("권한 안내가 리포트에 없음:\n%s", rep)
	}
}
