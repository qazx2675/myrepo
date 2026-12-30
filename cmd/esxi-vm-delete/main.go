package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"esxi-vm-delete/internal/gossh"
	"esxi-vm-delete/internal/list"
)

func main() {
	listPath := flag.String("list", "list.txt", "대상 ESXi/VM 리스트 파일 경로")
	dryRun := flag.Bool("dry-run", false, "삭제하지 않고 대상 VM 상태와 경로만 조회")
	yes := flag.Bool("y", false, "삭제 전 확인 프롬프트 생략")
	gosshPath := flag.String("gossh", "", "gossh 실행 파일 경로 (기본: PATH 및 실행 파일 인접 경로 자동 탐색)")
	user := flag.String("u", "", "gossh SSH 접속 계정")
	password := flag.String("p", "", "gossh SSH 비밀번호")
	keyPath := flag.String("i", "", "gossh SSH 개인키 경로")
	port := flag.String("P", "", "gossh SSH 포트")
	concurrency := flag.Int("c", 50, "동시 실행 ESXi 호스트 수")
	timeoutSec := flag.Int("t", 15, "gossh SSH 접속 타임아웃(초)")
	poweroffTimeout := flag.Int("poweroff-timeout", 15, "VM 강제 전원 종료 대기 시간(초)")
	flag.Parse()

	targets, err := list.ParseFile(*listPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "오류: %v\n", err)
		os.Exit(1)
	}

	totalVMs := 0
	for _, t := range targets {
		totalVMs += len(t.VMs)
	}

	bin, err := gossh.FindBinary(*gosshPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "오류: %v\n", err)
		os.Exit(1)
	}

	mode := "DELETE"
	if *dryRun {
		mode = "DRY-RUN"
	}
	fmt.Printf("모드: %s | 대상 ESXi: %d대 | 대상 VM: %d개 | gossh: %s\n", mode, len(targets), totalVMs, bin)
	for _, t := range targets {
		fmt.Printf("  - %s: %s\n", t.Host, strings.Join(t.VMs, ", "))
	}

	if !*dryRun && !*yes {
		fmt.Print("\n위 대상 VM만 삭제합니다. 진행하시겠습니까? [y/N]: ")
		reader := bufio.NewReader(os.Stdin)
		ans, _ := reader.ReadString('\n')
		ans = strings.ToLower(strings.TrimSpace(ans))
		if ans != "y" && ans != "yes" {
			fmt.Println("취소되었습니다.")
			os.Exit(0)
		}
	}

	start := time.Now()
	results, err := gossh.RunAll(context.Background(), targets, gossh.Options{
		GosshPath:       bin,
		User:            *user,
		Password:        *password,
		KeyPath:         *keyPath,
		Port:            *port,
		Concurrency:     *concurrency,
		TimeoutSec:      *timeoutSec,
		PoweroffTimeout: *poweroffTimeout,
		DryRun:          *dryRun,
	})
	elapsed := time.Since(start)
	if err != nil {
		fmt.Fprintf(os.Stderr, "오류: %v\n", err)
		os.Exit(1)
	}

	fmt.Println()
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "HOST\tVM\tSTATUS\tDETAIL")

	var nDeleted, nCleaned, nNotFound, nDryRun, nFail int
	for _, hr := range results {
		if hr.SSHError != "" {
			fmt.Fprintf(tw, "%s\t-\t%s\t%s\n", hr.Host, hr.SSHError, hr.ErrorText)
			nFail++
			continue
		}
		for _, vr := range hr.VMs {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", hr.Host, vr.VM, vr.Status, vr.Detail)
			switch vr.Status {
			case "DELETED":
				nDeleted++
			case "CLEANED_DIR":
				nCleaned++
			case "NOT_FOUND":
				nNotFound++
			case "DRYRUN":
				nDryRun++
			default:
				nFail++
			}
		}
	}
	_ = tw.Flush()

	fmt.Printf("\n요약: DELETED=%d CLEANED_DIR=%d NOT_FOUND=%d DRYRUN=%d FAIL=%d | 소요시간=%.2fs\n",
		nDeleted, nCleaned, nNotFound, nDryRun, nFail, elapsed.Seconds())

	if nFail > 0 {
		os.Exit(1)
	}
}
