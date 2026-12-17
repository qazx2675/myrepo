package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// 리포트(콘솔 출력·저장 파일)를 실수로 터미널에 통째로 붙여넣어도 아무 명령도 실행되지 않아야 한다.
// 로그 원문에는 공격자가 넣을 수 있는 문자열(sshd 사용자명 등)이 그대로 들어오므로
// ; | && $( ) ` > 같은 셸 문법과 터미널 제어문자(ESC)가 섞여 있을 수 있다.
func TestReport_PasteIntoShellRunsNothing(t *testing.T) {
	cfg := setupHost(t, []logFile{{"messages", "paste_danger.log", 0}})
	r := runHost(t, cfg, Options{Rotated: -1, AllReboots: true, RebootDepth: 10})
	rep := RenderReport([]*HostReport{r}, Options{Rotated: -1, NoSar: true, AllReboots: true, RebootDepth: 10})

	if strings.ContainsRune(rep, '\x1b') || strings.ContainsRune(rep, '\a') || strings.ContainsRune(rep, '\t') {
		t.Error("리포트에 터미널 제어문자(ESC/BEL)가 그대로 남아 있음")
	}
	if !strings.Contains(rep, "Kernel panic") {
		t.Fatalf("시험 로그가 리포트에 안 나옴:\n%s", rep)
	}

	// csh/tcsh·zsh는 대화형 입력에서 '#'를 주석으로 보지 않는다(회사 터미널이 csh). 설치된 셸은 모두 시험한다.
	for _, sh := range []string{"bash", "sh", "tcsh", "csh", "zsh"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		work := t.TempDir()
		bin := filepath.Join(work, "bin")
		os.Mkdir(bin, 0755)
		// 가짜 reboot/poweroff: 실행되면 표식 파일을 남긴다
		for _, name := range []string{"reboot", "poweroff", "shutdown"} {
			os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\ntouch \"$(dirname \"$0\")/../RAN_"+name+"\"\n"), 0755)
		}
		run := filepath.Join(work, "run")
		os.Mkdir(run, 0755)
		// [2] 같은 대괄호가 글롭으로 파일명과 맞는 경우까지 재현
		for _, n := range []string{"2", "3", "h", "o", "s", "t"} {
			os.WriteFile(filepath.Join(run, n), []byte(""), 0644)
		}
		args := []string{"-i"}
		switch sh {
		case "bash":
			args = []string{"--norc", "--noprofile", "-i"}
		case "tcsh", "csh", "zsh":
			args = []string{"-f", "-i"}
		}
		// 파이프 입력과 실제 터미널(pty) 입력을 모두 시험한다. csh는 입력이 터미널일 때만 '#'를
		// 주석으로 보지 않으므로, 붙여넣기를 제대로 재현하려면 pty가 필요하다(util-linux script 사용).
		modes := [][]string{append([]string{sh}, args...)}
		if scriptBin, err := exec.LookPath("script"); err == nil {
			modes = append(modes, []string{scriptBin, "-qec", sh + " " + strings.Join(args, " "), "/dev/null"})
		}
		for i, argv := range modes {
			limit := 30 * time.Second
			if i > 0 {
				limit = 10 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
			cmd.Dir = run
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "HOME="+work, "TERM=dumb")
			cmd.Stdin = strings.NewReader(rep + "\nexit\n")
			cmd.Run() // 종료코드는 보지 않는다(명령 없음 오류 등)
			cancel()
		}

		for _, f := range []string{"RAN_reboot", "RAN_poweroff", "RAN_shutdown", "run/PWNED", "run/PWNED2", "run/CLOBBER"} {
			if _, err := os.Stat(filepath.Join(work, f)); err == nil {
				t.Errorf("[%s] 리포트를 붙여넣었더니 %s 가 생김 (명령이 실행됨)", sh, f)
			}
		}
	}
}

// 진행 메시지(stderr)도 붙여넣기에 안전해야 한다.
func TestProgressLines_AreComments(t *testing.T) {
	for _, l := range []string{progressLine("  [%s] 완료", "host1"), progressLine("리포트 저장: %s", "/tmp/x;reboot")} {
		if !strings.HasPrefix(l, "# ") {
			t.Errorf("진행 메시지가 주석이 아님: %q", l)
		}
	}
}

// 원격 스크립트에는 재부팅·종료 계열 명령이 없어야 하고, 터미널에 통째로 붙여넣어도
// 현재 셸을 닫거나(exit) IFS를 바꾸지 않아야 한다(서브셸로 감쌈).
func TestRemoteScripts_PasteSafe(t *testing.T) {
	cfg := setupHost(t, rotationFiles())
	cfg.LastCmd = "last -F reboot"
	opt := Options{Rotated: -1, Date: "2026-12-08", RebootDepth: 5, From: "2026-12-01", To: "2026-12-02"}
	if err := opt.resolveDates(); err != nil {
		t.Fatal(err)
	}
	scripts := map[string]string{
		"log": buildLogCmd(cfg, opt),
		"ctx": buildCtxCmd(cfg, []bootRef{{File: cfg.MessagesPath, Line: 3}}, 5),
		"sar": buildSarCmd(cfg, opt),
	}
	danger := regexp.MustCompile(`(?i)\b(reboot|shutdown|poweroff|halt|kexec|telinit)\b|\binit [0-6]\b|systemctl|sysrq|\brm\b|\bdd\b|mkfs`)
	for name, s := range scripts {
		clean := strings.ReplaceAll(s, "last -F reboot", "") // last의 조회 인자만 허용
		if m := danger.FindString(clean); m != "" {
			t.Errorf("%s 스크립트에 위험 명령 %q", name, m)
		}
		in := s + "echo \"ALIVE[$IFS]\"\n"
		cmd := exec.Command("bash", "--norc", "--noprofile", "-i")
		cmd.Stdin = strings.NewReader(in)
		out, _ := cmd.Output()
		if !strings.Contains(string(out), "ALIVE[ \t\n]") {
			t.Errorf("%s 스크립트를 붙여넣으면 셸이 닫히거나 IFS가 바뀜: %q", name, lastN(string(out), 200))
		}
	}
}

func lastN(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// 탭은 공백으로 바꾼다(구버전 bash에 붙여넣을 때 탭 자동완성의 y/n 질문이 다음 줄의 '#'를 먹지 않게).
func TestPasteSafe_TabsAndControls(t *testing.T) {
	got := pasteSafe("a\tb\x1b]52;c;x\x07\r\u202ez")
	if strings.ContainsAny(got, "\t\x1b\x07\r\u202e") {
		t.Errorf("제어문자가 남음: %q", got)
	}
	if !strings.HasPrefix(got, "# a    b") {
		t.Errorf("got %q", got)
	}
}
