package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"ip-change/internal/config"
	"ip-change/internal/remote"
	"ip-change/internal/render"
	"ip-change/internal/target"
)

// -machine 결과 줄: 상태별 형식, 응답 없음은 UNREACHABLE, 게이트웨이 고침은 IPC_GW.
func TestMachineApplyText(t *testing.T) {
	hosts := []string{"ok1", "warn2", "fail3", "dead4", "auth5"}
	results := []remote.Result{
		{Host: "ok1", Lines: []string{"RESULT|OK|ok1|10.0.0.1|10.1.0.1|10.1.0.1|eth0|static|Rocky 8.10|/etc/f|BACKUP=1"}},
		{Host: "warn2", Lines: []string{"RESULT|WARN|warn2|10.0.0.2|10.1.0.2|10.1.0.1|eth0|static|Rocky 8.10|/etc/f|a; b|c"}},
		{Host: "fail3", Lines: []string{"RESULT|FAIL|fail3|설정 파일 없음"}},
		{Host: "dead4", Errs: []string{"ERROR: SSH 접속 실패: i/o timeout"}},
		{Host: "auth5", Errs: []string{"ssh: unable to authenticate"}},
	}
	rows := buildRows(hosts, results)
	gw := []gwRow{{Host: "warn2", Status: "OK", Files: "/etc/sysconfig/network", Stamp: "1"}}
	got := machineApplyText(rows, unreachableHosts(hosts, results), gw)
	want := []string{
		"IPC|ok1|OK|10.0.0.1|10.1.0.1|10.1.0.1|eth0|static|Rocky 8.10|/etc/f|BACKUP=1",
		"IPC|warn2|WARN|10.0.0.2|10.1.0.2|10.1.0.1|eth0|static|Rocky 8.10|/etc/f|a; b|c",
		"IPC|fail3|FAIL||||||||설정 파일 없음",
		"IPC|dead4|UNREACHABLE||||||||ERROR: SSH 접속 실패: i/o timeout",
		"IPC|auth5|FAIL||||||||" + noteNeedPassword,
		"IPC_GW|warn2|OK|/etc/sysconfig/network|1|",
	}
	if got != strings.Join(want, "\n")+"\n" {
		t.Errorf("기계용 출력이 다릅니다:\n%s\n기대:\n%s", got, strings.Join(want, "\n"))
	}
}

func TestUnreachableHosts(t *testing.T) {
	results := []remote.Result{
		{Host: "lines", Lines: []string{"bash: gzip: command not found"}},
		{Host: "conn", Errs: []string{"ERROR: dial tcp: connection refused"}},
		{Host: "auth", Errs: []string{"unable to authenticate"}},
		{Host: "note", Note: "패스워드를 입력받지 못했습니다"},
	}
	u := unreachableHosts([]string{"lines", "conn", "auth", "note", "missing"}, results)
	for h, want := range map[string]bool{"lines": false, "conn": true, "auth": false, "note": false, "missing": true} {
		if u[h] != want {
			t.Errorf("%s: UNREACHABLE=%v, 기대 %v", h, u[h], want)
		}
	}
}

func TestMachineLineFlattensNewlines(t *testing.T) {
	if got := machineLine("IPC", "h", "FAIL", "a\nb\rc"); got != "IPC|h|FAIL|a b c\n" {
		t.Errorf("machineLine = %q", got)
	}
}

// 표준입력이 /dev/null 이면 터미널이 아니다 (auto_setup·cron 에서 y/N 을 묻지 않음).
func TestStdinDevNullIsNotTerminal(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	saved := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = saved }()
	if stdinIsTerminal() {
		t.Error("/dev/null 을 터미널로 판단했습니다")
	}
}

// 압축 전송이면 1000대 목록도 명령 한 줄 상한 안에 든다 (압축 전에는 약 470대에서 넘었음).
func TestApplyCommandFitsThousandHosts(t *testing.T) {
	var entries []target.Entry
	for i := 1; i <= 1000; i++ {
		entries = append(entries, target.Entry{Host: fmt.Sprintf("gpu-node-%04d.cluster.local", i), NewIP: fmt.Sprintf("10.%d.%d.%d", i/62500, (i/250)%250, i%250+1)})
	}
	script, err := render.ApplyScript(entries, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	n := len(remote.BuildCommand(script, remote.Options{}))
	t.Logf("스크립트 %d바이트 → 명령 %d바이트 (상한 %d)", len(script), n, remote.MaxCommandBytes)
	if n > remote.MaxCommandBytes {
		t.Errorf("1000대 명령이 상한을 넘습니다: %d", n)
	}
}

func TestRunnerRejectsTooLongCommand(t *testing.T) {
	big := make([]byte, 0, 400000)
	x := uint32(1)
	for len(big) < cap(big) { // 압축이 거의 안 되는 내용
		x = x*1664525 + 1013904223
		big = append(big, byte('!'+x>>24%90))
	}
	r := &remote.Runner{Opts: remote.Options{GosshPath: "/nonexistent/gossh"}}
	_, _, err := r.Run([]string{"h1"}, string(big))
	if !errors.Is(err, remote.ErrCommandTooLong) {
		t.Fatalf("ErrCommandTooLong 이어야 합니다: %v", err)
	}
}
