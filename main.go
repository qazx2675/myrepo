// gpu_install - list 의 GPU 서버에 NVIDIA 드라이버(.run)와 DCGM 4 를 설치한다 (PLAN.md 참고).
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// errHostsFailed 는 실패한 호스트가 있을 때 돌려준다(목록은 이미 출력했으므로 종료코드 1 만 낸다).
var errHostsFailed = errors.New("실패한 호스트가 있습니다")

// errHelp 는 -h 를 받았을 때 돌려준다(사용법을 출력하고 종료코드 0).
var errHelp = errors.New("help")

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, errHelp) {
			fmt.Print(helpText)
			return
		}
		if errors.Is(err, errHostsFailed) {
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cfg, err := ParseArgs(args)
	if err != nil {
		return err
	}
	defer cfg.removeTmp()
	watchInterrupt()
	entries, err := LoadList(cfg.ListFile)
	if err != nil {
		return err
	}
	in := bufio.NewReader(os.Stdin)
	if err := ResolveVersions(cfg.AutofsPath, entries, in, os.Stdout, cfg.Security); err != nil {
		return err
	}
	fmt.Printf("동시 실행 수: 최대 %d대 (-p 옵션으로 변경할 수 있습니다. 예: bash gpu_install.sh list -p 50, 최대 %d)\n", cfg.Parallel, maxParallel)
	fmt.Println("scp 전송은 goscp 기준으로 제한합니다: 1MB 미만 200대, 50MB 미만 50대, 500MB 미만 10대, 500MB 이상 3대")
	if cfg.SkipDcgm {
		fmt.Println("--skip-dcgm: DCGM 을 설치하지 않습니다. 설치된 DCGM 을 삭제할지는 현황 수집 뒤에 묻습니다.")
	}
	if !ConfirmStart(in, os.Stdout, entries) {
		fmt.Println("취소했습니다.")
		return nil
	}
	if cfg.MountUser == "" {
		fmt.Println("MOUNT_USER 가 비어 있어 모든 서버를 scp 방식으로 처리합니다.")
	}
	fmt.Printf("현황 수집 중 (%d대)...\n", len(entries))
	sts, err := Survey(cfg, entries)
	if err != nil {
		return err
	}
	ts := BuildTargets(entries, sts)
	PrintStatus(os.Stdout, ts)
	CleanLeftover(cfg, os.Stdout, ts)
	PrintComputeModes(os.Stdout, ts)
	SkipSameRpm(os.Stdout, ts)
	if err := AskReinstall(in, os.Stdout, ts); err != nil {
		return err
	}
	if !ConfirmSecurity(in, os.Stdout, cfg.Security, ts) {
		fmt.Println("취소했습니다.")
		return nil
	}
	PrintFM(os.Stdout, cfg.AutofsPath, ts)
	ConfirmRpm(in, os.Stdout, ts)
	if cfg.SkipDcgm {
		if err := AskRemoveDcgm(in, os.Stdout, ts); err != nil {
			return err
		}
	} else {
		MarkDcgmRepair(os.Stdout, ts)
	}
	MarkRepair(os.Stdout, cfg.AutofsPath, ts)
	_, busy := splitBusy(ts)
	if len(busy) > 0 {
		fmt.Printf("GPU 를 사용 중인 프로세스가 있는 서버 %d대는 다른 서버 작업이 끝난 뒤에 진행할지 묻습니다.\n", len(busy))
	}
	if needGoscp(ts) {
		if cfg.Goscp, err = findGoscp(cfg); err != nil {
			return fmt.Errorf("scp 방식 서버에 필요한 goscp 를 찾을 수 없습니다 (gpu_install_os8 과 같은 폴더에 두거나 gpu_install.sh 의 GOSCP 를 채우세요): %w", err)
		}
	} else if anyFM(ts) {
		// mount 방식 서버가 FM rpm 을 읽지 못하면 goscp 로 보낸다. 없어도 여기서는 멈추지 않는다.
		if p, err := findGoscp(cfg); err == nil {
			cfg.Goscp = p
		}
	}
	cfg.LogDir = filepath.Join("logs", time.Now().Format("20060102_150405"))
	if err := os.MkdirAll(cfg.LogDir, 0o755); err != nil {
		return err
	}
	if err := hist.open(cfg.History, cfg.User); err != nil {
		return fmt.Errorf("이력 파일을 열 수 없습니다: %w", err)
	}
	fmt.Printf("호스트별 로그: %s\n", cfg.LogDir)
	if cfg.History != "" {
		fmt.Printf("작업 이력: %s\n", cfg.History)
	}
	install := func(t *Target) {
		hist.track(t, func() {
			installHost(cfg, t)
			if isExcluded(t.Host) {
				t.Fail = excludedFail
			}
		})
		if t.Fail == "" {
			unfinished.finish(t)
		}
	}
	unfinished.start(ts)
	installInOrder(in, os.Stdout, ts, cfg.Parallel, install)
	fmt.Println()
	PrintResults(os.Stdout, ts)
	fs := Failed(ts)
	if err := WriteFailLists(os.Stdout, fs); err != nil {
		return err
	}
	if len(fs) > 0 {
		return errHostsFailed
	}
	return nil
}
