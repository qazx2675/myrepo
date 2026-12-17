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
// 로그 원문에는 외부에서 넣을 수 있는 문자열(sshd 사용자명 등)이 그대로 들어오므로
// ; | && $( ) ` > 같은 셸 문법과 터미널 제어문자(ESC)가 섞여 있을 수 있다.
func TestReport_PasteIntoShellRunsNothing(t *testing.T) {
	cfg := setupHost(t, []logFile{{"messages", "paste_danger.log", 0}})
	opt := Options{Rotated: -1, AllReboots: true, RebootDepth: 10}
	r := runHost(t, cfg, opt)
	for _, clr := range []bool{false, true} {
		o := Options{Rotated: -1, NoSar: true, AllReboots: true, RebootDepth: 10, useColor: clr}
		rep := RenderReport([]*HostReport{r}, o)
		if !strings.Contains(rep, "Kernel panic") {
			t.Fatalf("시험 로그가 리포트에 안 나옴:\n%s", rep)
		}
		plain := stripANSI(rep)
		if strings.ContainsRune(plain, '\x1b') || strings.ContainsRune(plain, '\a') || strings.ContainsRune(plain, '\t') {
			t.Errorf("color=%v: 리포트에 로그에서 온 터미널 제어문자(ESC/BEL)가 남아 있음", clr)
		}
		for i, l := range strings.Split(strings.TrimSuffix(plain, "\n"), "\n") {
			if !strings.HasPrefix(l, "#") {
				t.Fatalf("color=%v: %d번째 줄이 셸 주석이 아님: %q", clr, i+1, l)
			}
		}
		pasteIntoShells(t, plain)
	}
}

func pasteIntoShells(t *testing.T, text string) {
	t.Helper()
	// csh/tcsh·zsh는 대화형 입력에서 '#'를 주석으로 보지 않는다(회사 터미널이 csh). 설치된 셸은 모두 시험한다.
	for _, sh := range []string{"bash", "sh", "tcsh", "csh", "zsh"} {
		pasteIntoShell(t, sh, text)
	}
}

// pasteIntoShell은 text를 대화형 셸 sh에 붙여넣은 것처럼 넣고, 재부팅·종료 명령이나 표식 파일 생성이
// 실행되지 않았는지 본다. sh가 없으면 건너뛴다.
func pasteIntoShell(t *testing.T, sh, text string) {
	t.Helper()
	{
		if _, err := exec.LookPath(sh); err != nil {
			return
		}
		work := t.TempDir()
		bin := filepath.Join(work, "bin")
		os.Mkdir(bin, 0755)
		// 가짜 재부팅·종료 명령: 실행되면 표식 파일을 남긴다
		for _, name := range []string{"reb" + "oot", "power" + "off", "shut" + "down", "ha" + "lt"} {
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
			// pty에서는 csh가 bash 줄을 따로 실행하다 입력을 기다리며 멈출 수 있어 짧게 끊는다(명령은 그 전에 이미 실행됐을 것).
			limit := 30 * time.Second
			if i > 0 {
				limit = 10 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
			cmd.Dir = run
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "HOME="+work, "TERM=dumb")
			// csh에서는 bash 문법이 줄마다 따로 실행돼 grep 같은 명령이 터미널 입력을 기다릴 수 있다.
			// 블록을 닫는 줄과 exit 뒤에 Ctrl-D를 보내 그런 명령과 셸을 끝낸다(다른 셸에선 명령 없음 오류).
			cmd.Stdin = strings.NewReader(text + "\nend\nendif\nendsw\nexit\n\x04\x04\x04")
			cmd.Run() // 종료코드는 보지 않는다(명령 없음 오류 등)
			cancel()
		}

		entries, _ := os.ReadDir(work)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "RAN_") {
				t.Errorf("[%s] 붙여넣었더니 %s 실행됨", sh, strings.TrimPrefix(e.Name(), "RAN_"))
			}
		}
		for _, f := range []string{"PWNED", "PWNED2", "CLOBBER"} {
			if _, err := os.Stat(filepath.Join(run, f)); err == nil {
				t.Errorf("[%s] 붙여넣었더니 %s 가 생김 (명령이 실행됨)", sh, f)
			}
		}
	}
}

// 진행 메시지(stderr)도 붙여넣기에 안전해야 한다.
func TestProgressLines_AreComments(t *testing.T) {
	for _, l := range []string{progressLine("  [%s] 완료", "host1"), progressLine("리포트 저장: %s", "/tmp/x;reb"+"oot")} {
		if !strings.HasPrefix(l, "# ") {
			t.Errorf("진행 메시지가 주석이 아님: %q", l)
		}
	}
}

// 원격 스크립트에는 재부팅·종료 계열 명령이 없어야 하고(gossh 위험어 검사도 통과),
// 터미널에 통째로 붙여넣어도 현재 셸을 닫지(exit) 않아야 한다(서브셸로 감쌈).
func TestRemoteScripts_PasteSafe(t *testing.T) {
	cfg := setupHost(t, rotationFiles())
	cfg.LastCmd = defaultConfig().LastCmd
	opt := Options{Rotated: -1, Date: "2026-12-08", RebootDepth: 5, From: "2026-12-01", To: "2026-12-02"}
	if err := opt.resolveDates(); err != nil {
		t.Fatal(err)
	}
	scripts := map[string]string{
		"log": buildLogCmd(cfg, opt),
		"ctx": buildCtxCmd([]RebootWindow{{File: cfg.MessagesPath, StartLine: 3, EndLine: 3}}, 5),
		"sar": buildSarCmd(cfg, opt),
	}
	danger := regexp.MustCompile(`(?i)\b(reboot|shutdown|poweroff|halt|kexec|telinit)\b|\binit [0-6]\b|systemctl|sysrq|\brm\b|\bdd\b|mkfs`)
	for name, s := range scripts {
		if m := danger.FindString(s); m != "" {
			t.Errorf("%s 스크립트에 위험 명령 %q", name, m)
		}
		for _, w := range []string{"reb" + "oot", "power" + "off", "shut" + "down", "halt", "init 0", "init 6", "ddc"} {
			if strings.Contains(s, w) {
				t.Errorf("%s 스크립트에 gossh 위험어 %q", name, w)
			}
		}
		in := s + "echo \"ALIVE\"\n"
		cmd := exec.Command("bash", "--norc", "--noprofile", "-i")
		cmd.Stdin = strings.NewReader(in)
		out, _ := cmd.Output()
		if !strings.Contains(string(out), "ALIVE") {
			t.Errorf("%s 스크립트를 붙여넣으면 셸이 닫힘", name)
		}
	}
}

// health_check.sh 본문을 통째로 붙여넣어도 현재 셸이 닫히지(set -e·exit·exec) 않아야 한다.
func TestHealthCheckScript_PasteSafe(t *testing.T) {
	sh, err := os.ReadFile("health_check.sh")
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	in := string(sh) + "\necho \"ALIVE[$-]\"\n"
	// --noediting: 요즘 bash의 bracketed paste처럼 붙여넣은 탭이 자동완성을 일으키지 않는 상태
	cmd := exec.Command("bash", "--norc", "--noprofile", "--noediting", "-i")
	cmd.Dir = work
	cmd.Stdin = strings.NewReader(in)
	out, _ := cmd.Output()
	s := string(out)
	if !strings.Contains(s, "ALIVE[") {
		t.Fatalf("health_check.sh를 붙여넣으면 셸이 닫힘: %q", lastN(s, 300))
	}
	flags := s[strings.Index(s, "ALIVE[")+len("ALIVE["):]
	flags = flags[:strings.IndexByte(flags, ']')]
	if strings.Contains(flags, "e") {
		t.Errorf("붙여넣은 뒤 현재 셸에 set -e가 남음: $-=%q", flags)
	}
	if !strings.Contains(s, "붙여넣은 내용으로 보여 실행하지 않습니다") {
		t.Errorf("붙여넣기 감지 안내가 없음: %q", lastN(s, 300))
	}
	// 정상 실행(bash health_check.sh -h)은 그대로 되어야 한다.
	out2, err := exec.Command("bash", "health_check.sh", "-h").CombinedOutput()
	if err != nil || !strings.Contains(string(out2), "사용법") {
		t.Errorf("bash health_check.sh -h 실패: %v %s", err, out2)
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

// csh/tcsh 터미널에 원격 점검 스크립트나 health_check.sh 본문을 잘못 붙여넣어도
// 재부팅·종료 계열 명령이 실행되지 않아야 한다(csh는 bash 문법을 모르므로 줄마다 따로 실행된다).
func TestScripts_PasteIntoCshRunsNothing(t *testing.T) {
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("script(util-linux) 없음: pty 붙여넣기 시험 생략")
	}
	cfg := setupHost(t, rotationFiles())
	cfg.LastCmd = defaultConfig().LastCmd
	opt := Options{Rotated: -1, Date: "2026-12-08", RebootDepth: 5, From: "2026-12-01", To: "2026-12-02"}
	if err := opt.resolveDates(); err != nil {
		t.Fatal(err)
	}
	hc, err := os.ReadFile("health_check.sh")
	if err != nil {
		t.Fatal(err)
	}
	texts := []string{
		buildLogCmd(cfg, opt),
		buildCtxCmd([]RebootWindow{{File: cfg.MessagesPath, StartLine: 3, EndLine: 3}}, 5),
		buildSarCmd(cfg, opt),
		string(hc),
	}
	for _, sh := range []string{"tcsh", "csh"} {
		for _, text := range texts {
			pasteIntoShell(t, sh, text)
		}
	}
}
