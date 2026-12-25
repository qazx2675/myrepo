// RHEL/Rocky 다중 호스트 크리티컬 장애·OS설치일·사용량 점검 도구 (Go, 읽기 전용)
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	hostsPath := flag.String("hosts", "hosts.txt", "점검 대상 호스트 목록 파일 (한 줄에 하나, # 주석 허용)")
	configPath := flag.String("config", "", "설정 JSON 경로 (없으면 내장 기본값 사용)")
	gosshBin := flag.String("gossh-bin", "", "gossh 실행 파일 경로 (미지정 시 GOSSH_BIN 환경변수 -> PATH -> /usr/local/bin/gossh)")
	rotated := flag.Int("rotated", -1, "현재 messages 외 추가로 검사할 최근 로테이션 로그 파일 개수 (-1=보관된 전체, 0=현재 파일만)")
	allLogs := flag.Bool("all-logs", false, "보관된 모든 로테이션 로그(messages-*) 전체 검사")
	minScore := flag.Int("min-score", 0, "크리티컬 판정 최소 가중치 점수 (0=설정값/기본 100 사용)")
	date := flag.String("date", "", "특정일 로그 검사 (YYYY-MM-DD). 지정하면 해당일 로그 존재/크리티컬 이상 여부를 추가 점검")
	rebootDepth := flag.Int("reboot-depth", 1000, "재부팅 전후로 볼 로그 줄 수")
	allReboots := flag.Bool("all-reboots", true, "보관 로그 내 모든 재부팅 확인 (기본: 전체)")
	from := flag.String("from", "", "sar 시작일 (YYYY-MM-DD, 기본: 30일 전)")
	to := flag.String("to", "", "sar 종료일 (YYYY-MM-DD, 기본: 오늘)")
	threshold := flag.Float64("threshold", 90, "사용률 경보 임계값(%) — 이 값 이상인 구간을 보고")
	concurrency := flag.Int("concurrency", 10, "동시 접속/컨텍스트 수집 수")
	batchSize := flag.Int("batch-size", 100, "gossh 일괄 실행 시 배치당 최대 호스트 수 (0=분할 없음)")
	timeout := flag.Int("timeout", 120, "호스트별/배치 원격 명령 타임아웃(초)")
	colorFlag := flag.String("color", "auto", "터미널 색상 출력 (auto|always|never)")
	out := flag.String("out", "", "리포트 저장 경로 (기본: health-report-<시각>.txt)")
	noSar := flag.Bool("no-sar", false, "sar 사용량 점검 생략")
	noLast := flag.Bool("no-last", false, "last(wtmp) 재부팅 기록과 로그 부팅 마커 대조 생략")
	noWarn := flag.Bool("no-warn", false, "경고 단계 생략(크리티컬만 표시)")
	noCompare := flag.Bool("no-compare", false, "지난 점검과 비교하지 않음 (비교 기록도 바꾸지 않음)")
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

	effMinScore := cfg.MinScore
	if *minScore > 0 {
		effMinScore = *minScore
	}

	opt := Options{
		Date:        *date,
		RebootDepth: *rebootDepth,
		AllReboots:  *allReboots,
		Rotated:     *rotated,
		AllLogs:     *allLogs,
		From:        *from,
		To:          *to,
		Threshold:   *threshold,
		NoSar:       *noSar,
		NoLast:      *noLast,
		NoWarn:      *noWarn,
		GosshBin:    *gosshBin,
		MinScore:    effMinScore,
		Color:       *colorFlag,
		Concurrency: *concurrency,
		BatchSize:   *batchSize,
		useColor:    shouldUseColor(*colorFlag),
	}
	if err := opt.resolveDates(); err != nil {
		fail("%v", err)
	}
	if err := cfg.compile(); err != nil {
		fail("패턴 컴파일 실패: %v", err)
	}

	fmt.Fprintln(os.Stderr, progressLine("점검 시작: 호스트 %d대, 모드 %s (%s)",
		len(hosts), cfg.RunnerMode, time.Now().Format("2006-01-02 15:04:05")))

	reports := checkAllHosts(cfg, opt, hosts)
	report := RenderReport(reports, opt)
	outPath := *out
	if outPath == "" {
		outPath = fmt.Sprintf("health-report-%s.txt", time.Now().Format("20060102-150405"))
	}
	if !*noCompare {
		lastPath := filepath.Join(filepath.Dir(outPath), lastFileName)
		last, lerr := loadLastRun(lastPath)
		if lerr != nil {
			fmt.Fprintln(os.Stderr, progressLine("지난 점검 기록: %v", lerr))
		}
		report += CompareLast(last, reports, opt, time.Now())
		if err := last.save(lastPath); err != nil {
			fmt.Fprintln(os.Stderr, progressLine("비교 기록 저장 실패: %v", err))
		}
	}
	saveErr := os.WriteFile(outPath, []byte(stripANSI(report)), 0644)

	fmt.Print(report)
	_ = os.Stdout.Sync()
	if saveErr != nil {
		fmt.Fprintln(os.Stderr, progressLine("리포트 저장 실패: %v", saveErr))
	} else {
		fmt.Fprintln(os.Stderr, progressLine("리포트 저장: %s", outPath))
	}
}

func shouldUseColor(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "always":
		return true
	case "never":
		return false
	default:
		if os.Getenv("NO_COLOR") != "" {
			return false
		}
		if os.Getenv("FORCE_COLOR") != "" {
			return true
		}
		fi, err := os.Stdout.Stat()
		if err != nil {
			return false
		}
		return (fi.Mode() & os.ModeCharDevice) != 0
	}
}

func fail(format string, a ...any) {
	fmt.Fprintln(os.Stderr, progressLine(format, a...))
	os.Exit(1)
}
