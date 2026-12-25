package main

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// 안내문에 있어야 하는 상황별 제목입니다.
var helpHeadings = []string{
	"[1] 기본 실행",
	"[2] 미리보기 -check",
	"[3] DHCP 노드 -> 고정 IP 전환",
	"[4] 비밀번호가 필요한 노드 -p",
	"[5] 옛 게이트웨이 WARN -> y/N 질문, -fix-gateway",
	"[6] 롤백 -rollback",
	"[7] bond 새 프로필 -bond-mode lacp",
	"[8] gossh 를 못 찾을 때: -gossh, 환경변수 IP_CHANGE_GOSSH",
	"[9] 목록 파일 형식",
	"[10] 옵션 전체",
	"[11] 결과 상태의 뜻",
	"[12] 백업 위치",
	"[13] 안전 규칙",
	"[14] 종료 코드",
}

func TestHelpRequested(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"-h"}, true},
		{[]string{"-help"}, true},
		{[]string{"--help"}, true},
		{[]string{"list", "-h"}, true},
		{[]string{"-check", "list"}, false},
		{nil, false},
		{[]string{"--", "-h"}, false},
	}
	for _, c := range cases {
		if got := helpRequested(c.args); got != c.want {
			t.Errorf("helpRequested(%v) = %v, want %v", c.args, got, c.want)
		}
	}
}

func TestHelpTextHeadingsAndOptions(t *testing.T) {
	for _, h := range helpHeadings {
		if !strings.Contains(helpText, "\n"+h) {
			t.Errorf("안내문에 제목이 없습니다: %q", h)
		}
	}
	// 실제 옵션이 안내문에 모두 있어야 합니다 (옵션을 추가하고 안내문을 빠뜨리는 실수를 막음).
	for _, opt := range []string{"-h, -help, --help", "-check", "-ignore-dns", "-p ", "-rollback ", "-rollback-to", "-fix-gateway",
		"-bond-mode", "-gossh", "-targets", "-config", "-u ", "-i ", "-P ", "-c ", "-t ", "-remote-path", "-monitor", "-machine",
		"IP_CHANGE_GOSSH", "/var/lib/ip_change/backup", "재시작", "IPC_DNS", "확인 불가"} {
		if !strings.Contains(helpText, opt) {
			t.Errorf("안내문에 %q 설명이 없습니다", opt)
		}
	}
}

// 예시 출력(4칸 들여쓴 줄)이 아닌 설명 줄은 80칸 터미널에 들어가야 합니다.
func TestHelpProseFitsEightyColumns(t *testing.T) {
	for i, l := range strings.Split(helpText, "\n") {
		if strings.HasPrefix(l, "    ") {
			continue
		}
		if w := dispWidth(l); w > 80 {
			t.Errorf("%d번째 줄이 %d칸입니다: %s", i+1, w, l)
		}
	}
}

func TestHelpHasNoCRLF(t *testing.T) {
	if strings.Contains(helpText, "\r") {
		t.Error("안내문에 CR 이 있습니다")
	}
}

// TestHelperMain 은 아래 테스트가 자기 자신을 새 프로세스로 실행해 main() 을 돌리는 통로입니다.
func TestHelperMain(t *testing.T) {
	if os.Getenv("IPC_HELP_HELPER") != "1" {
		t.Skip("helper only")
	}
	args := []string{"ip-change-engine_os8"}
	if a := os.Getenv("IPC_HELP_ARGS"); a != "" {
		args = append(args, strings.Fields(a)...)
	}
	os.Args = args
	main()
	os.Exit(0)
}

func runSelf(t *testing.T, args string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperMain$")
	cmd.Env = append(os.Environ(), "IPC_HELP_HELPER=1", "IPC_HELP_ARGS="+args, "IP_CHANGE_NOPAGER=1")
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("실행 실패: %v", err)
	}
	return so.String(), se.String(), code
}

func TestHelpFlagsExitZeroWithAllHeadings(t *testing.T) {
	for _, a := range []string{"-h", "-help", "--help"} {
		so, _, code := runSelf(t, a)
		if code != 0 {
			t.Errorf("%s: 종료 코드 %d, 기대 0", a, code)
		}
		for _, h := range helpHeadings {
			if !strings.Contains(so, h) {
				t.Errorf("%s: 출력에 %q 가 없습니다", a, h)
			}
		}
	}
}

func TestNoListFilePrintsHelp(t *testing.T) {
	so, se, code := runSelf(t, "")
	if code != 1 {
		t.Errorf("종료 코드 %d, 기대 1", code)
	}
	if !strings.Contains(se, "목록파일을 지정하십시오") {
		t.Errorf("표준오류에 오류 안내가 없습니다: %q", se)
	}
	for _, h := range helpHeadings {
		if !strings.Contains(so, h) {
			t.Errorf("목록파일 없이 실행했을 때 출력에 %q 가 없습니다", h)
		}
	}
}
