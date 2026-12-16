// RHEL/Rocky 다중 호스트 로그·사용량 점검 도구 — 크리티컬/OS/하드웨어 로그 이상과 sar 사용량을 수집해 리포트(읽기 전용)
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

func main() {
	hostsPath := flag.String("hosts", "hosts.txt", "점검 대상 호스트 목록 파일 (한 줄에 하나, # 주석 허용)")
	configPath := flag.String("config", "", "설정 JSON 경로 (없으면 내장 기본값 사용)")
	date := flag.String("date", "", "특정일 로그 검사 (YYYY-MM-DD). 지정하면 해당일 로그 존재/이상 여부를 추가 점검")
	rebootDepth := flag.Int("reboot-depth", 300, "재부팅 전후로 볼 로그 줄 수")
	allReboots := flag.Bool("all-reboots", false, "보관 로그 내 모든 재부팅 확인 (기본: 최근 재부팅만)")
	from := flag.String("from", "", "sar 시작일 (YYYY-MM-DD, 기본: 30일 전)")
	to := flag.String("to", "", "sar 종료일 (YYYY-MM-DD, 기본: 오늘)")
	threshold := flag.Float64("threshold", 90, "사용률 경보 임계값(%) — 이 값 이상인 구간을 보고")
	concurrency := flag.Int("concurrency", 10, "동시 접속 호스트 수 (worker pool)")
	timeout := flag.Int("timeout", 120, "호스트별 원격 명령 타임아웃(초)")
	out := flag.String("out", "", "리포트 저장 경로 (기본: health-report-<시각>.txt)")
	noSar := flag.Bool("no-sar", false, "sar 사용량 점검 생략")
	rotated := flag.Int("rotated", -1, "재부팅 검사에 포함할 로테이션 파일 수(최신 순, messages-* · messages.N · .gz). -1=남아 있는 전체, 0=현재 파일만")
	noLast := flag.Bool("no-last", false, "last(wtmp) 재부팅 기록과의 대조 생략")
	flag.Parse()

	cfg, err := LoadConfig(*configPath)
	if err != nil {
		fail("설정 로드 실패: %v", err)
	}
	cfg.TimeoutSec = *timeout

	hosts, err := readHosts(*hostsPath)
	if err != nil {
		fail("호스트 목록 읽기 실패: %v", err)
	}
	if len(hosts) == 0 {
		fail("호스트 목록이 비어 있습니다: %s", *hostsPath)
	}

	opt := Options{
		Date:        *date,
		RebootDepth: *rebootDepth,
		AllReboots:  *allReboots,
		From:        *from,
		To:          *to,
		Threshold:   *threshold,
		NoSar:       *noSar,
		Rotated:     *rotated,
		NoLast:      *noLast,
	}
	if err := opt.resolveDates(); err != nil {
		fail("%v", err)
	}
	if err := cfg.compile(); err != nil {
		fail("패턴 컴파일 실패: %v", err)
	}

	fmt.Fprintln(os.Stderr, progressLine("점검 시작: 호스트 %d대, 동시 %d (%s)", len(hosts), *concurrency, time.Now().Format("2006-01-02 15:04:05")))

	sem := make(chan struct{}, *concurrency)
	var wg sync.WaitGroup
	reports := make([]*HostReport, len(hosts))
	for i, h := range hosts {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, h string) {
			defer wg.Done()
			defer func() { <-sem }()
			reports[i] = checkHost(cfg, opt, h)
			fmt.Fprintln(os.Stderr, progressLine("  [%s] 완료", h))
		}(i, h)
	}
	wg.Wait()

	report := RenderReport(reports, opt)
	fmt.Print(report)

	outPath := *out
	if outPath == "" {
		outPath = fmt.Sprintf("health-report-%s.txt", time.Now().Format("20060102-150405"))
	}
	if err := os.WriteFile(outPath, []byte(report), 0644); err != nil {
		fmt.Fprintln(os.Stderr, progressLine("리포트 저장 실패: %v", err))
	} else {
		fmt.Fprintln(os.Stderr, progressLine("리포트 저장: %s", outPath))
	}
}

func fail(format string, a ...any) {
	fmt.Fprintln(os.Stderr, progressLine(format, a...))
	os.Exit(1)
}

// progressLine은 진행 메시지를 셸 주석("# ...") 한 줄로 만든다. 터미널에 잘못 붙여넣어도 실행되지 않게.
func progressLine(format string, a ...any) string {
	return strings.TrimSuffix(pasteSafe(fmt.Sprintf(format, a...)), "\n")
}
