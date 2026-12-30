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
	"esxi-vm-delete/internal/vcenter"
)

func main() {
	listPath := flag.String("list", "list.txt", "대상 ESXi/VM 리스트 파일 경로")
	dryRun := flag.Bool("dry-run", false, "삭제하지 않고 대상 VM 상태와 경로만 조회")
	yes := flag.Bool("y", false, "삭제 전 확인 프롬프트 생략")
	modeFlag := flag.String("mode", "vcenter", "실행 모드: vcenter(기본) 또는 esxi")
	concurrency := flag.Int("c", 0, "동시 작업 수 (기본: vcenter=24, esxi=50)")

	// vCenter API options (기본 모드: vCenter 연결 ESXi 권장)
	vcFile := flag.String("vc-file", "vcenter.txt", "vCenter IP 목록 파일 경로 (-vc 미지정 시 사용)")
	vcIP := flag.String("vc", "", "단일 vCenter IP 또는 호스트명 (지정 시 -vc-file 대신 사용)")
	vcID := flag.String("vc-id", "lscsystems@vsphere.local", "vCenter 로그인 계정 ID")
	vcPass := flag.String("vc-pass", "", "vCenter 비밀번호 (미지정 시 VC_PASSWORD 환경변수 사용)")
	vcTimeout := flag.Int("vc-timeout", 10, "vCenter 연결 타임아웃(초, 초과/실패 시 스킵)")
	datacenter := flag.String("datacenter", "", "vCenter 데이터센터 이름 (미지정 시 전체 자동 탐색)")

	// ESXi direct gossh options (-mode esxi 전용)
	gosshPath := flag.String("gossh", "", "gossh 실행 파일 경로 (기본: PATH, 실행 파일 옆, 현재 디렉터리 자동 탐색)")
	user := flag.String("u", "", "gossh SSH 접속 계정")
	password := flag.String("p", "", "gossh SSH 비밀번호")
	keyPath := flag.String("i", "", "gossh SSH 개인키 경로")
	port := flag.String("P", "", "gossh SSH 포트")
	timeoutSec := flag.Int("t", 15, "gossh SSH 접속 타임아웃(초)")
	poweroffTimeout := flag.Int("poweroff-timeout", 15, "VM 강제 전원 종료 대기 시간(초)")
	flag.Parse()

	mode := strings.ToLower(strings.TrimSpace(*modeFlag))
	if mode != "vcenter" && mode != "esxi" {
		fmt.Fprintf(os.Stderr, "오류: -mode 값은 vcenter 또는 esxi 여야 합니다: %q\n", *modeFlag)
		os.Exit(1)
	}

	targets, err := list.ParseFile(*listPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "오류: %v\n", err)
		os.Exit(1)
	}

	totalVMs := 0
	for _, t := range targets {
		totalVMs += len(t.VMs)
	}

	actionLabel := "DELETE"
	if *dryRun {
		actionLabel = "DRY-RUN"
	}

	if mode == "vcenter" {
		var vcIPs []string
		vcSource := ""
		if *vcIP != "" {
			vcIPs = []string{strings.TrimSpace(*vcIP)}
			vcSource = *vcIP
		} else {
			vcIPs, err = vcenter.ParseVCenterFile(*vcFile)
			if err != nil {
				fmt.Fprintf(os.Stderr, "오류: %v\n", err)
				fmt.Fprintln(os.Stderr, "      vcenter.txt 에 vCenter IP를 한 줄에 하나씩 입력하거나 -vc <vcenter_ip> 를 지정하십시오.")
				os.Exit(1)
			}
			vcSource = fmt.Sprintf("%s (%d대)", *vcFile, len(vcIPs))
		}

		pw := *vcPass
		if pw == "" {
			pw = os.Getenv("VC_PASSWORD")
		}
		if pw == "" {
			fmt.Fprintln(os.Stderr, "오류: VC_PASSWORD 환경 변수 또는 -vc-pass 옵션으로 vCenter 비밀번호를 지정하십시오.")
			os.Exit(1)
		}
		conc := *concurrency
		if conc <= 0 {
			conc = 24
		}
		connTimeout := time.Duration(*vcTimeout) * time.Second
		if connTimeout <= 0 {
			connTimeout = 10 * time.Second
		}

		fmt.Printf("모드: VCENTER-%s | vCenter: %s | 계정: %s | 대상 ESXi: %d대 | 대상 VM: %d개\n",
			actionLabel, vcSource, *vcID, len(targets), totalVMs)
		printTargets(targets)

		if !confirmProceed(*dryRun, *yes) {
			os.Exit(0)
		}

		start := time.Now()
		report, err := vcenter.RunAll(context.Background(), targets, vcenter.Options{
			VCenterIPs:     vcIPs,
			User:           *vcID,
			Password:       pw,
			Datacenter:     *datacenter,
			Concurrency:    conc,
			ConnectTimeout: connTimeout,
			DryRun:         *dryRun,
		})
		elapsed := time.Since(start)

		for _, sk := range report.Skipped {
			fmt.Fprintf(os.Stderr, "[경고] 미연결 vCenter 스킵: %s (%s)\n", sk.IP, sk.Reason)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "오류: %v\n", err)
			os.Exit(1)
		}

		if printVCResults(report, elapsed) > 0 {
			os.Exit(1)
		}
		return
	}

	// ESXi direct mode via gossh (for standalone ESXi hosts only)
	bin, err := gossh.FindBinary(*gosshPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "오류: %v\n", err)
		os.Exit(1)
	}
	conc := *concurrency
	if conc <= 0 {
		conc = 50
	}

	fmt.Printf("모드: ESXI-GOSSH-%s | 대상 ESXi: %d대 | 대상 VM: %d개 | gossh: %s\n",
		actionLabel, len(targets), totalVMs, bin)
	printTargets(targets)

	if !confirmProceed(*dryRun, *yes) {
		os.Exit(0)
	}

	start := time.Now()
	results, err := gossh.RunAll(context.Background(), targets, gossh.Options{
		GosshPath:       bin,
		User:            *user,
		Password:        *password,
		KeyPath:         *keyPath,
		Port:            *port,
		Concurrency:     conc,
		TimeoutSec:      *timeoutSec,
		PoweroffTimeout: *poweroffTimeout,
		DryRun:          *dryRun,
	})
	elapsed := time.Since(start)
	if err != nil {
		fmt.Fprintf(os.Stderr, "오류: %v\n", err)
		os.Exit(1)
	}

	if printGosshResults(results, elapsed) > 0 {
		os.Exit(1)
	}
}

func printTargets(targets []list.HostTarget) {
	for _, t := range targets {
		fmt.Printf("  - %s: %s\n", t.Host, strings.Join(t.VMs, ", "))
	}
}

func confirmProceed(dryRun, yes bool) bool {
	if dryRun || yes {
		return true
	}
	fmt.Print("\n위 대상 VM만 삭제합니다. 진행하시겠습니까? [y/N]: ")
	reader := bufio.NewReader(os.Stdin)
	ans, _ := reader.ReadString('\n')
	ans = strings.ToLower(strings.TrimSpace(ans))
	if ans != "y" && ans != "yes" {
		fmt.Println("취소되었습니다.")
		return false
	}
	return true
}

func countStatus(st string, nDeleted, nCleaned, nNotFound, nDryRun, nFail *int) {
	switch st {
	case "DELETED":
		*nDeleted++
	case "CLEANED_DIR":
		*nCleaned++
	case "NOT_FOUND":
		*nNotFound++
	case "DRYRUN":
		*nDryRun++
	default:
		*nFail++
	}
}

func printVCResults(report vcenter.RunReport, elapsed time.Duration) int {
	fmt.Printf("\n연결된 vCenter: %d대 | 스킵된 vCenter: %d대\n", len(report.Connected), len(report.Skipped))
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "VCENTER\tHOST\tVM\tSTATUS\tDETAIL")

	var nDeleted, nCleaned, nNotFound, nDryRun, nFail int
	for _, hr := range report.Results {
		vc := hr.VCenter
		if vc == "" {
			vc = "-"
		}
		if hr.HostError != "" {
			fmt.Fprintf(tw, "%s\t%s\t-\t%s\t%s\n", vc, hr.Host, hr.HostError, hr.ErrorText)
			nFail++
			continue
		}
		for _, vr := range hr.VMs {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", vc, hr.Host, vr.VM, vr.Status, vr.Detail)
			countStatus(vr.Status, &nDeleted, &nCleaned, &nNotFound, &nDryRun, &nFail)
		}
	}
	_ = tw.Flush()
	fmt.Printf("\n요약: DELETED=%d CLEANED_DIR=%d NOT_FOUND=%d DRYRUN=%d FAIL=%d | 소요시간=%.2fs\n",
		nDeleted, nCleaned, nNotFound, nDryRun, nFail, elapsed.Seconds())
	return nFail
}

func printGosshResults(results []gossh.HostResult, elapsed time.Duration) int {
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
			countStatus(vr.Status, &nDeleted, &nCleaned, &nNotFound, &nDryRun, &nFail)
		}
	}
	_ = tw.Flush()
	fmt.Printf("\n요약: DELETED=%d CLEANED_DIR=%d NOT_FOUND=%d DRYRUN=%d FAIL=%d | 소요시간=%.2fs\n",
		nDeleted, nCleaned, nNotFound, nDryRun, nFail, elapsed.Seconds())
	return nFail
}
