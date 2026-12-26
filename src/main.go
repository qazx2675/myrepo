package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
)

const Version = "1.1.2"

// helpText 는 실행한 이름으로 안내한다 (gosh 에서는 srv_handover, 단독 배포는 ./srv_handover_os8).
func helpText(run string) string {
	name := filepath.Base(run)
	s := "srv_handover - 서비스 이관 대상 서버 점검·기록 도구\n"
	for _, l := range [][2]string{
		{"", "화면(TUI) 실행"},
		{" check", "점검 1회 (화면 없음)"},
		{" cron install", "08:00 14:00 16:30 자동 점검 등록"},
		{" cron remove", "자동 점검 해제"},
		{" -v", "버전"},
		{" -h", "도움말"},
	} {
		s += fmt.Sprintf("  %s  %s  예) %s%s\n", pad(name+l[0], len(name)+14), pad(l[1], 34), run, l[0])
	}
	return s
}

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch {
	case cmd == "-v" && len(args) == 1:
		fmt.Println("srv_handover " + Version)
		return 0
	case cmd == "-h" && len(args) == 1:
		fmt.Print(helpText(os.Args[0]))
		return 0
	case cmd == "" && len(args) == 0:
	case cmd == "check" && len(args) == 1:
	case cmd == "cron" && len(args) == 2 && (args[1] == "install" || args[1] == "remove"):
	default:
		fmt.Fprint(os.Stderr, helpText(os.Args[0]))
		return 2
	}

	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "실행 위치를 알 수 없습니다:", err)
		return 1
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	cfg, err := LoadConfig(filepath.Dir(exe))
	if err != nil {
		fmt.Fprintln(os.Stderr, "설정 오류:", err)
		return 1
	}

	if cmd == "cron" {
		if args[1] == "install" {
			err = CronInstall(cfg, exe, os.Stdout)
		} else {
			err = CronRemove(cfg, os.Stdout)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "cron 작업 실패:", err)
			return 1
		}
		return 0
	}

	e, err := Open(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "시작 실패:", err)
		return 1
	}
	if cmd == "check" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		return cliCheck(ctx, e)
	}
	return runTUI(e)
}

func cliCheck(ctx context.Context, e *Engine) int {
	if jump, saved, _ := e.Cfg.sharedJump(); saved {
		fmt.Printf("점프 서버를 %s 에 저장했습니다: JUMP=%s\n", confName, jump)
	}
	l, err := e.LockCheck()
	var busy *BusyError
	if err != nil && !errors.As(err, &busy) {
		fmt.Fprintln(os.Stderr, "점검 실패: 점검 잠금을 만들 수 없습니다:", err)
		return 1
	}
	if err != nil {
		e.LogSkipped(err)
		fmt.Println("점검을 건너뜁니다:", err)
		return 0
	}
	r := e.RunCheck(ctx, l, "자동")
	fmt.Println(r.Text())
	if r.Err != nil || len(r.Warn) > 0 {
		return 1
	}
	return 0
}
