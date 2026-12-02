package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Config struct {
	Worklist    string
	Fanout      int
	TimeoutSec  int
	DialSec     int
	DryRun      bool
	ForceDelete bool
	NamePrefix  string
	StripeBytes int
	ShowHelp    bool
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `사용법: bash raid0.sh [옵션]

HPE ProLiant (Gen10 / Gen10 Plus / Gen11) 서버들의 iLO 관리망(Redfish HTTPS)에
직접 병렬 접속하여 대량 서버(500대+)의 RAID를 빠르게 일괄 구성합니다.

옵션:
  -w, --worklist FILE   대상 iLO IP 목록 파일 경로 (기본값: ./worklist.txt)
  -f, --fanout N        동시 접속 고루틴 수 (기본값: 64)
  --timeout SEC         개별 HTTP 요청 타임아웃 초 (기본값: 15)
  --dial-timeout SEC    TCP/TLS 연결 타임아웃 초 (기본값: 4)
  --dry-run             실제 변경 없이 조회 및 적용 예정 페이로드만 미리보기
  --force-delete        기존 RAID 볼륨에 할당된 디스크 충돌 시 기존 볼륨 삭제 후 재생성
  --name PREFIX         생성할 논리 볼륨 이름 접두사
  --stripe BYTES        스트라이프 크기(바이트, 예: 262144)
  -h, --help            이 도움말 출력

예시:
  bash raid0.sh
  bash raid0.sh -w ./worklist.txt -f 64 --dry-run
  bash raid0.sh -w ./servers.txt --force-delete --name DATA_VOL
`)
}

// normalizeArgs 는 GNU 스타일 --flag 를 Go flag 패키지가 받을 수 있게 정리한다.
func normalizeArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		switch {
		case a == "--worklist":
			out = append(out, "-w")
		case strings.HasPrefix(a, "--worklist="):
			out = append(out, "-w="+strings.TrimPrefix(a, "--worklist="))
		case a == "--fanout":
			out = append(out, "-f")
		case strings.HasPrefix(a, "--fanout="):
			out = append(out, "-f="+strings.TrimPrefix(a, "--fanout="))
		case a == "--help":
			out = append(out, "-h")
		case strings.HasPrefix(a, "--"):
			out = append(out, "-"+strings.TrimPrefix(a, "--"))
		default:
			out = append(out, a)
		}
	}
	return out
}

func parseArgs(args []string) (Config, error) {
	cfg := Config{
		Worklist:   "./worklist.txt",
		Fanout:     64,
		TimeoutSec: 15,
		DialSec:    4,
	}
	fs := flag.NewFlagSet("iloraid", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.Worklist, "w", "./worklist.txt", "")
	fs.IntVar(&cfg.Fanout, "f", 64, "")
	fs.IntVar(&cfg.TimeoutSec, "timeout", 15, "")
	fs.IntVar(&cfg.DialSec, "dial-timeout", 4, "")
	fs.BoolVar(&cfg.DryRun, "dry-run", false, "")
	fs.BoolVar(&cfg.ForceDelete, "force-delete", false, "")
	fs.StringVar(&cfg.NamePrefix, "name", "", "")
	fs.IntVar(&cfg.StripeBytes, "stripe", 0, "")
	fs.BoolVar(&cfg.ShowHelp, "h", false, "")

	if err := fs.Parse(normalizeArgs(args)); err != nil {
		return cfg, err
	}
	if cfg.Fanout < 1 {
		return cfg, fmt.Errorf("--fanout 값은 1 이상이어야 합니다: %d", cfg.Fanout)
	}
	if cfg.TimeoutSec < 1 || cfg.DialSec < 1 {
		return cfg, fmt.Errorf("타임아웃 값은 1초 이상이어야 합니다")
	}
	if cfg.StripeBytes < 0 {
		return cfg, fmt.Errorf("--stripe 값은 0 이상이어야 합니다")
	}
	return cfg, nil
}

func loadWorklist(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var hosts []string
	lines := strings.Split(string(data), "\n")
	for _, raw := range lines {
		ln := strings.TrimRight(raw, "\r")
		if idx := strings.IndexByte(ln, '#'); idx >= 0 {
			ln = ln[:idx]
		}
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		if !seen[ln] {
			seen[ln] = true
			hosts = append(hosts, ln)
		}
	}
	if len(hosts) == 0 {
		return nil, fmt.Errorf("%s 에 유효한 iLO IP가 없습니다", path)
	}
	return hosts, nil
}

func readLinePrompt(prompt string, reader *bufio.Reader, out io.Writer) (string, error) {
	fmt.Fprint(out, prompt)
	s, err := reader.ReadString('\n')
	if err != nil && s == "" {
		return "", err
	}
	return strings.TrimSpace(strings.TrimRight(s, "\r\n")), nil
}

func writeLogFile(path, content string) {
	_ = os.WriteFile(path, []byte(content), 0644)
}

func joinLinesLF(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func formatStageCode(stage, code string) string {
	switch {
	case stage != "" && code != "":
		return stage + "/" + code
	case code != "":
		return code
	case stage != "":
		return stage
	default:
		return "-"
	}
}

func writeDiscoveryFailureFiles(logDir string, invs []ServerInventory) (failCnt, timeoutCnt int) {
	var failedIPs, timeoutIPs []string
	var detail strings.Builder
	fmt.Fprintf(&detail, "%-16s | %-10s | %-16s | %s\n", "IP", "단계", "오류코드", "상세 사유")
	detail.WriteString(strings.Repeat("-", 100) + "\n")

	for _, inv := range invs {
		if inv.Status == StatusOK {
			continue
		}
		failCnt++
		code := inv.Status
		if code == "" {
			code = "DISCOVERY_ERROR"
		}
		failedIPs = append(failedIPs, inv.IP)
		if code == StatusTimeout || code == StatusUnreachable {
			timeoutCnt++
			timeoutIPs = append(timeoutIPs, inv.IP)
		}
		fmt.Fprintf(&detail, "%-16s | %-10s | %-16s | %s\n", inv.IP, "DISCOVERY", code, inv.Error)
	}

	if failCnt > 0 {
		writeLogFile(filepath.Join(logDir, "failed_ips.txt"), joinLinesLF(failedIPs))
		writeLogFile(filepath.Join(logDir, "timeout_unreachable_ips.txt"), joinLinesLF(timeoutIPs))
		writeLogFile(filepath.Join(logDir, "failed_detail.txt"), detail.String())
	}
	return failCnt, timeoutCnt
}

func writeDryRunFiles(logDir string, plans []ServerPlan) (readyCnt, failCnt, timeoutCnt, skipCnt int) {
	var readyIPs, failedIPs, timeoutIPs, skippedIPs []string
	var detail strings.Builder
	fmt.Fprintf(&detail, "%-16s | %-10s | %-16s | %s\n", "IP", "단계", "오류코드", "상세 사유")
	detail.WriteString(strings.Repeat("-", 100) + "\n")

	for _, p := range plans {
		switch p.Status {
		case "READY", "READY_WITH_DELETE":
			readyCnt++
			readyIPs = append(readyIPs, p.IP)
		case "CONFLICT":
			skipCnt++
			skippedIPs = append(skippedIPs, p.IP)
		default:
			failCnt++
			stage := p.Stage
			if stage == "" {
				stage = "PLAN"
			}
			code := p.ErrorCode
			if code == "" {
				code = "PLAN_ERROR"
			}
			failedIPs = append(failedIPs, p.IP)
			if code == StatusTimeout || code == StatusUnreachable {
				timeoutCnt++
				timeoutIPs = append(timeoutIPs, p.IP)
			}
			fmt.Fprintf(&detail, "%-16s | %-10s | %-16s | %s\n", p.IP, stage, code, p.Reason)
		}
	}

	writeLogFile(filepath.Join(logDir, "dryrun_ready_ips.txt"), joinLinesLF(readyIPs))
	if failCnt > 0 {
		writeLogFile(filepath.Join(logDir, "failed_ips.txt"), joinLinesLF(failedIPs))
		writeLogFile(filepath.Join(logDir, "timeout_unreachable_ips.txt"), joinLinesLF(timeoutIPs))
		writeLogFile(filepath.Join(logDir, "failed_detail.txt"), detail.String())
	}
	if skipCnt > 0 {
		writeLogFile(filepath.Join(logDir, "skipped_ips.txt"), joinLinesLF(skippedIPs))
	}
	return readyCnt, failCnt, timeoutCnt, skipCnt
}

type ApplyReportStats struct {
	AppliedCnt    int
	RebootReqCnt  int
	SuccessCnt    int
	SkipCnt       int
	FailCnt       int
	TimeoutCnt    int
	RebootTargets []ServerPlan
	FailedItems   []ApplyResult
}

func writeApplyReports(logDir string, plans []ServerPlan, results []ApplyResult) ApplyReportStats {
	var st ApplyReportStats
	var successIPs, failedIPs, timeoutIPs, skippedIPs []string
	typeCounts := make(map[string]int)

	var summaryBuf strings.Builder
	fmt.Fprintf(&summaryBuf, "%-16s | %-22s | %-9s | %-15s | %-22s | %s\n", "IP", "모델", "세대", "결과", "단계/코드", "상세 메시지")
	summaryBuf.WriteString(strings.Repeat("-", 125) + "\n")

	for i, r := range results {
		sc := formatStageCode(r.Stage, r.ErrorCode)
		switch r.Status {
		case "APPLIED":
			st.AppliedCnt++
			st.SuccessCnt++
			successIPs = append(successIPs, r.IP)
		case "REBOOT_REQUIRED":
			st.RebootReqCnt++
			st.SuccessCnt++
			successIPs = append(successIPs, r.IP)
			st.RebootTargets = append(st.RebootTargets, plans[i])
		case "SKIPPED":
			st.SkipCnt++
			skippedIPs = append(skippedIPs, r.IP)
		default:
			st.FailCnt++
			st.FailedItems = append(st.FailedItems, r)
			failedIPs = append(failedIPs, r.IP)
			if r.ErrorCode == StatusTimeout || r.ErrorCode == StatusUnreachable {
				st.TimeoutCnt++
				timeoutIPs = append(timeoutIPs, r.IP)
			}
			typeCounts[sc]++
		}
		model := r.Model
		if model == "" {
			model = "-"
		}
		gen := r.Generation
		if gen == "" {
			gen = "-"
		}
		fmt.Fprintf(&summaryBuf, "%-16s | %-22s | %-9s | %-15s | %-22s | %s\n",
			r.IP, truncStr(model, 22), gen, r.Status, sc, r.Message)
	}

	writeLogFile(filepath.Join(logDir, "apply_results.txt"), summaryBuf.String())
	writeLogFile(filepath.Join(logDir, "success_ips.txt"), joinLinesLF(successIPs))
	writeLogFile(filepath.Join(logDir, "failed_ips.txt"), joinLinesLF(failedIPs))
	writeLogFile(filepath.Join(logDir, "timeout_unreachable_ips.txt"), joinLinesLF(timeoutIPs))

	if st.FailCnt > 0 {
		var detailBuf strings.Builder
		fmt.Fprintf(&detailBuf, "=== 실패 / 실행 불가 상세 리포트 (총 %d대 | 타임아웃/연결불가 %d대) ===\n", st.FailCnt, st.TimeoutCnt)
		var keys []string
		for k := range typeCounts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var sumParts []string
		for _, k := range keys {
			sumParts = append(sumParts, fmt.Sprintf("[%s] %d대", k, typeCounts[k]))
		}
		fmt.Fprintf(&detailBuf, "유형별 집계: %s\n\n", strings.Join(sumParts, ", "))
		fmt.Fprintf(&detailBuf, "%-16s | %-22s | %-20s | %-9s | %s\n", "IP", "단계/코드", "모델", "세대", "상세 사유")
		detailBuf.WriteString(strings.Repeat("-", 120) + "\n")
		for _, r := range st.FailedItems {
			model := r.Model
			if model == "" {
				model = "-"
			}
			gen := r.Generation
			if gen == "" {
				gen = "-"
			}
			fmt.Fprintf(&detailBuf, "%-16s | %-22s | %-20s | %-9s | %s\n",
				r.IP, formatStageCode(r.Stage, r.ErrorCode), truncStr(model, 20), gen, r.Message)
		}
		writeLogFile(filepath.Join(logDir, "failed_detail.txt"), detailBuf.String())
	} else {
		_ = os.Remove(filepath.Join(logDir, "failed_detail.txt"))
	}

	if st.SkipCnt > 0 {
		writeLogFile(filepath.Join(logDir, "skipped_ips.txt"), joinLinesLF(skippedIPs))
	} else {
		_ = os.Remove(filepath.Join(logDir, "skipped_ips.txt"))
	}
	return st
}

func colorizeApplyLine(st Styler, status, line string) string {
	switch status {
	case "APPLIED":
		return st.Green(line)
	case "REBOOT_REQUIRED", "SKIPPED":
		return st.Yellow(line)
	default:
		return st.Red(line)
	}
}

func printApplySummary(out io.Writer, outSt Styler, logDir string, results []ApplyResult, stats ApplyReportStats) {
	if len(results) <= 30 {
		fmt.Fprintf(out, "%-16s | %-22s | %-9s | %-15s | %-22s | %s\n", "IP", "모델", "세대", "결과", "단계/코드", "상세 메시지")
		fmt.Fprintln(out, strings.Repeat("-", 125))
		for _, r := range results {
			model := r.Model
			if model == "" {
				model = "-"
			}
			gen := r.Generation
			if gen == "" {
				gen = "-"
			}
			line := fmt.Sprintf("%-16s | %-22s | %-9s | %-15s | %-22s | %s",
				r.IP, truncStr(model, 22), gen, r.Status, formatStageCode(r.Stage, r.ErrorCode), r.Message)
			fmt.Fprintln(out, colorizeApplyLine(outSt, r.Status, line))
		}
	}

	succLine := outSt.Green(fmt.Sprintf(" - 성공: %d대 (즉시 완료 %d대 / 재부팅 필요 %d대)", stats.SuccessCnt, stats.AppliedCnt, stats.RebootReqCnt))
	skipLine := fmt.Sprintf(" - 스킵(충돌 제외): %d대", stats.SkipCnt)
	if stats.SkipCnt > 0 {
		skipLine = outSt.Yellow(skipLine)
	}
	failLine := fmt.Sprintf(" - 실패/실행불가: %d대 (타임아웃/연결불가 %d대 포함)", stats.FailCnt, stats.TimeoutCnt)
	if stats.FailCnt > 0 {
		failLine = outSt.BoldRed(failLine)
	}
	fmt.Fprintln(out, succLine)
	fmt.Fprintln(out, skipLine)
	fmt.Fprintln(out, failLine)

	if stats.FailCnt > 0 {
		typeCounts := make(map[string]int)
		for _, r := range stats.FailedItems {
			typeCounts[formatStageCode(r.Stage, r.ErrorCode)]++
		}
		var keys []string
		for k := range typeCounts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var sumParts []string
		for _, k := range keys {
			sumParts = append(sumParts, fmt.Sprintf("[%s] %d대", k, typeCounts[k]))
		}
		fmt.Fprintln(out, outSt.BoldRed(fmt.Sprintf("\n=== 실패 / 실행 불가 상세 내역 (%d대) ===", stats.FailCnt)))
		fmt.Fprintln(out, outSt.Red("유형별 집계: "+strings.Join(sumParts, ", ")))

		limit := len(stats.FailedItems)
		if limit > 50 {
			limit = 30
		}
		for i := 0; i < limit; i++ {
			r := stats.FailedItems[i]
			fmt.Fprintln(out, outSt.Red(fmt.Sprintf("  - %-16s | %-22s | %s",
				r.IP, formatStageCode(r.Stage, r.ErrorCode), r.Message)))
		}
		if len(stats.FailedItems) > limit {
			fmt.Fprintln(out, outSt.Red(fmt.Sprintf("  ... 외 %d대 상세 내용은 %s 참조",
				len(stats.FailedItems)-limit, filepath.Join(logDir, "failed_detail.txt"))))
		}
	}

	fmt.Fprintln(out, "\n--- 저장된 결과 파일 ---")
	fmt.Fprintf(out, " - 전체 결과 상세       : %s\n", filepath.Join(logDir, "apply_results.txt"))
	fmt.Fprintf(out, " - 성공 IP 목록         : %s (%d대)\n", filepath.Join(logDir, "success_ips.txt"), stats.SuccessCnt)
	if stats.FailCnt > 0 {
		fmt.Fprintln(out, outSt.Red(fmt.Sprintf(" - 실패/실행불가 IP     : %s (%d대)", filepath.Join(logDir, "failed_ips.txt"), stats.FailCnt)))
		fmt.Fprintln(out, outSt.Red(fmt.Sprintf(" - 타임아웃/연결불가 IP : %s (%d대)", filepath.Join(logDir, "timeout_unreachable_ips.txt"), stats.TimeoutCnt)))
		fmt.Fprintln(out, outSt.Red(fmt.Sprintf(" - 실패 상세 리포트     : %s", filepath.Join(logDir, "failed_detail.txt"))))
	} else {
		fmt.Fprintf(out, " - 실패/실행불가 IP     : %s (0대)\n", filepath.Join(logDir, "failed_ips.txt"))
		fmt.Fprintf(out, " - 타임아웃/연결불가 IP : %s (0대)\n", filepath.Join(logDir, "timeout_unreachable_ips.txt"))
	}
	if stats.SkipCnt > 0 {
		fmt.Fprintln(out, outSt.Yellow(fmt.Sprintf(" - 스킵(충돌) IP 목록   : %s (%d대)", filepath.Join(logDir, "skipped_ips.txt"), stats.SkipCnt)))
	}
}

func formatFullInventoryTable(invs []ServerInventory) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%-16s | %-24s | %-9s | %-18s | %-6s | %s\n", "IP", "모델", "세대", "백엔드", "디스크", "상태 / 컨트롤러")
	sb.WriteString(strings.Repeat("-", 110) + "\n")
	for _, inv := range invs {
		if inv.Status != StatusOK {
			fmt.Fprintf(&sb, "%-16s | %-24s | %-9s | %-18s | %-6s | [%s] %s\n", inv.IP, "-", "-", "-", "-", inv.Status, inv.Error)
			continue
		}
		var ctrls []string
		totalDrv := 0
		backend := "-"
		for _, c := range inv.Controllers {
			lbl := c.Model
			if lbl == "" {
				lbl = c.Name
			}
			if c.IsBoot {
				lbl += "[BOOT]"
			} else {
				totalDrv += len(c.Drives)
				backend = c.Backend
			}
			ctrls = append(ctrls, fmt.Sprintf("%s(%d)", lbl, len(c.Drives)))
		}
		fmt.Fprintf(&sb, "%-16s | %-24s | %-9s | %-18s | %-6d | %s\n",
			inv.IP, truncStr(inv.Model, 24), inv.Generation, backend, totalDrv, strings.Join(ctrls, ", "))
	}
	return sb.String()
}

func runInteractive(cfg Config, in io.Reader, out, errOut io.Writer, passPromptFn func(string, *bufio.Reader) (string, error)) int {
	outSt := newStyler(out)
	errSt := newStyler(errOut)

	hosts, err := loadWorklist(cfg.Worklist)
	if err != nil {
		fmt.Fprintln(errOut, errSt.BoldRed(fmt.Sprintf("[ERROR] 작업 대상 파일(%s) 오류: %v", cfg.Worklist, err)))
		fmt.Fprintln(errOut, "        worklist.txt.example 을 복사하여 iLO IP를 입력한 뒤 다시 실행하세요.")
		return 1
	}

	ts := time.Now().Format("20060102_150405")
	logDir := filepath.Join("logs", "raid_"+ts)
	_ = os.MkdirAll(logDir, 0755)
	forceDelete := cfg.ForceDelete

	fmt.Fprintln(out, "========================================================================")
	fmt.Fprintln(out, " HPE iLO 관리망 다중 서버 RAID 구성 도구 (Go 직접 Redfish 엔진)")
	fmt.Fprintln(out, "========================================================================")
	fmt.Fprintf(out, " - 대상 파일 : %s (%d대)\n", cfg.Worklist, len(hosts))
	fmt.Fprintf(out, " - 동시 실행 : fanout=%d (TCP %ds / HTTP %ds)\n", cfg.Fanout, cfg.DialSec, cfg.TimeoutSec)
	if cfg.DryRun {
		fmt.Fprintln(out, " - 실행 모드 : DRY-RUN (실제 변경 없음)")
	} else {
		fmt.Fprintln(out, " - 실행 모드 : 실제 적용")
	}
	if forceDelete {
		fmt.Fprintln(out, " - 충돌 정책 : --force-delete 활성화 (기존 충돌 볼륨 삭제 후 재생성)")
	} else {
		fmt.Fprintln(out, " - 충돌 정책 : 안전 모드 (기존 볼륨 충돌 시 보호)")
	}
	fmt.Fprintf(out, " - 로그 경로 : %s\n", logDir)
	fmt.Fprintln(out, "------------------------------------------------------------------------")

	reader := bufio.NewReader(in)
	user, err := readLinePrompt("iLO ID: ", reader, out)
	if err != nil || user == "" {
		fmt.Fprintln(errOut, errSt.BoldRed("[ERROR] iLO ID는 비어 있을 수 없습니다."))
		return 1
	}
	pass, err := passPromptFn("iLO Password: ", reader)
	if err != nil || pass == "" {
		fmt.Fprintln(errOut, errSt.BoldRed("[ERROR] iLO Password는 비어 있을 수 없습니다."))
		return 1
	}

	dialT := time.Duration(cfg.DialSec) * time.Second
	reqT := time.Duration(cfg.TimeoutSec) * time.Second
	writeT := reqT * 2
	if writeT < 30*time.Second {
		writeT = 30 * time.Second
	}

	ctx := context.Background()
	fmt.Fprintf(out, "\n[1/4] 대상 서버(%d대) Redfish 하드웨어/디스크 정보 병렬 조회 중...\n", len(hosts))
	invs, warmErr := DiscoverFleet(ctx, hosts, user, pass, cfg.Fanout, dialT, reqT, writeT, errOut)
	writeLogFile(filepath.Join(logDir, "discovery_summary.txt"), formatFullInventoryTable(invs))
	discFailCnt, discTimeoutCnt := writeDiscoveryFailureFiles(logDir, invs)
	if warmErr != nil {
		fmt.Fprintln(errOut, errSt.BoldRed(fmt.Sprintf("\n[ERROR] %v", warmErr)))
		if discFailCnt > 0 {
			fmt.Fprintln(errOut, errSt.Red(fmt.Sprintf("        실패 목록(%d대): %s", discFailCnt, filepath.Join(logDir, "failed_ips.txt"))))
		}
		return 1
	}

	menu := buildControllerMenu(invs)
	okCount, _ := PrintDiscoverySummary(out, invs, menu)
	if discFailCnt > 0 {
		fmt.Fprintln(out, outSt.Red(fmt.Sprintf(" - 조회 실패(%d대, 타임아웃/연결불가 %d대) 목록 저장: %s, %s",
			discFailCnt, discTimeoutCnt, filepath.Join(logDir, "failed_ips.txt"), filepath.Join(logDir, "timeout_unreachable_ips.txt"))))
		fmt.Fprintln(out, outSt.Red(fmt.Sprintf(" - 조회 실패 상세 사유: %s", filepath.Join(logDir, "failed_detail.txt"))))
	}
	if okCount == 0 {
		fmt.Fprintln(errOut, errSt.BoldRed("\n[ERROR] 정상 조회된 서버가 없습니다. iLO IP, 계정/비밀번호, 네트워크 연결을 확인하세요."))
		fmt.Fprintf(errOut, "        상세 로그: %s\n", filepath.Join(logDir, "discovery_summary.txt"))
		if discFailCnt > 0 {
			fmt.Fprintln(errOut, errSt.Red(fmt.Sprintf("        실패 상세: %s", filepath.Join(logDir, "failed_detail.txt"))))
		}
		return 1
	}

	ctrlSel, err := readLinePrompt("\n대상 컨트롤러 선택 [기본값: auto]: ", reader, out)
	if err != nil {
		return 1
	}
	if ctrlSel == "" {
		ctrlSel = "auto"
	}

	PrintControllerDrives(out, invs, ctrlSel, menu)

	fmt.Fprintln(out, "\n[2/4] 디스크 범위 및 RAID 설정")
	fmt.Fprintln(out, " - 디스크 범위 예시: sda-sdh (SAS/SATA), nvme0n1-nvme7n1 (NVMe), 1-8 (번호), 1I:1:1-1I:1:8 (물리위치)")
	rangeSpec, err := readLinePrompt("디스크 범위 입력: ", reader, out)
	if err != nil || rangeSpec == "" {
		fmt.Fprintln(errOut, errSt.BoldRed("[ERROR] 디스크 범위를 입력해야 합니다."))
		return 1
	}

	raidLevel, err := readLinePrompt("RAID 레벨 입력 (0, 1, 5, 6, 10, 50, 60) [기본값: 0]: ", reader, out)
	if err != nil {
		return 1
	}
	if raidLevel == "" {
		raidLevel = "0"
	}

	raid0Mode := "combined"
	if raidLevel == "0" {
		fmt.Fprintln(out, "RAID 0 구성 방식 선택:")
		fmt.Fprintln(out, "  1) 전체 통합 RAID 0 (선택한 디스크 전체를 1개 볼륨으로 묶음)")
		fmt.Fprintln(out, "  2) 디스크별 개별 RAID 0 (1디스크 = 1볼륨, 총 N개 볼륨 생성)")
		modeAns, merr := readLinePrompt("선택 [1/2, 기본값: 1]: ", reader, out)
		if merr != nil {
			return 1
		}
		if modeAns == "2" {
			raid0Mode = "per-disk"
		}
	}

	planSum := BuildExecutionPlans(invs, menu, ctrlSel, rangeSpec, raidLevel, raid0Mode, cfg.NamePrefix, cfg.StripeBytes, forceDelete)
	PrintPlanPreview(out, planSum)

	if planSum.ConflictCount > 0 && !forceDelete {
		fmt.Fprintln(errOut, errSt.Yellow(fmt.Sprintf("\n[경고] %s", planSum.RemediationMsg)))
		if planSum.ReadyCount > 0 {
			fmt.Fprintln(out, "충돌 장비 처리 방법을 선택하세요:")
			fmt.Fprintf(out, "  1) 충돌 장비(%d대)는 스킵(제외)하고 정상 장비(%d대)만 진행 [기본값: 1]\n", planSum.ConflictCount, planSum.ReadyCount)
			fmt.Fprintf(out, "  2) 충돌 장비(%d대)의 기존 볼륨 삭제 후 강제 시도 (--force-delete와 동일)\n", planSum.ConflictCount)
			fmt.Fprintln(out, "  3) 작업 중단")
			ans, _ := readLinePrompt("선택 [1/2/3, 기본값: 1]: ", reader, out)
			ans = strings.TrimSpace(ans)
			switch {
			case ans == "" || ans == "1" || strings.EqualFold(ans, "y"):
				// 충돌 장비는 스킵 상태로 진행
			case ans == "2":
				forceDelete = true
				planSum = BuildExecutionPlans(invs, menu, ctrlSel, rangeSpec, raidLevel, raid0Mode, cfg.NamePrefix, cfg.StripeBytes, true)
				PrintPlanPreview(out, planSum)
			default:
				fmt.Fprintln(out, "작업을 중단했습니다.")
				return 1
			}
		} else {
			ans, _ := readLinePrompt(fmt.Sprintf("적용 가능한 정상 장비가 없습니다. 충돌 장비(%d대)의 기존 볼륨을 삭제하고 강제 시도하시겠습니까? (y/N): ", planSum.ConflictCount), reader, out)
			if strings.EqualFold(strings.TrimSpace(ans), "y") {
				forceDelete = true
				planSum = BuildExecutionPlans(invs, menu, ctrlSel, rangeSpec, raidLevel, raid0Mode, cfg.NamePrefix, cfg.StripeBytes, true)
				PrintPlanPreview(out, planSum)
			} else {
				fmt.Fprintln(out, "작업을 중단했습니다.")
				return 1
			}
		}
	}
	if planSum.ReadyCount == 0 {
		fmt.Fprintln(errOut, errSt.BoldRed("\n[ERROR] 적용 가능한 서버가 없습니다."))
		if planSum.ErrorCount > 0 {
			_, failCnt, timeoutCnt, _ := writeDryRunFiles(logDir, planSum.Plans)
			fmt.Fprintln(errOut, errSt.Red(fmt.Sprintf("        오류/실행불가 %d대 (타임아웃/연결불가 %d대) 상세: %s",
				failCnt, timeoutCnt, filepath.Join(logDir, "failed_detail.txt"))))
		}
		return 1
	}

	// Dry-run preview
	if cfg.DryRun {
		dryReady, dryFail, dryTimeout, drySkip := writeDryRunFiles(logDir, planSum.Plans)
		fmt.Fprintln(out, "\n[3/4] DRY-RUN 모드: 생성 예정 Redfish 페이로드 샘플(첫 적용 대상 기준)")
		for _, p := range planSum.Plans {
			if p.Status != "READY" && p.Status != "READY_WITH_DELETE" {
				continue
			}
			fmt.Fprintf(out, "--- 대상: %s (%s / %s) ---\n", p.IP, p.Generation, p.Backend)
			if p.Backend == "smartstorageconfig" {
				preview := BuildSSCPayload(map[string]interface{}{"LogicalDrives": []interface{}{}}, p)
				b, _ := json.MarshalIndent(map[string]interface{}{"path": p.SettingsURI, "body": preview}, "", "  ")
				fmt.Fprintln(out, string(b))
			} else {
				for _, dv := range p.DeleteVolumes {
					fmt.Fprintf(out, "DELETE %s (%s)\n", dv.ODataID, dv.Name)
				}
				for _, cv := range p.CreateVolumes {
					b, _ := json.MarshalIndent(map[string]interface{}{"path": p.VolumesURI, "body": BuildRedfishCreateBody(cv)}, "", "  ")
					fmt.Fprintln(out, string(b))
				}
			}
			break
		}
		fmt.Fprintf(out, "\nDRY-RUN 대상 저장: %s (%d대)\n", filepath.Join(logDir, "dryrun_ready_ips.txt"), dryReady)
		if dryFail > 0 {
			fmt.Fprintln(out, outSt.Red(fmt.Sprintf("DRY-RUN 오류/실행불가(%d대, 타임아웃/연결불가 %d대): %s, %s",
				dryFail, dryTimeout, filepath.Join(logDir, "failed_ips.txt"), filepath.Join(logDir, "failed_detail.txt"))))
		}
		if drySkip > 0 {
			fmt.Fprintln(out, outSt.Yellow(fmt.Sprintf("DRY-RUN 충돌 제외(%d대): %s", drySkip, filepath.Join(logDir, "skipped_ips.txt"))))
		}
		fmt.Fprintln(out, "\nDRY-RUN 완료: 어떤 서버에도 변경 요청을 전송하지 않았습니다.")
		return 0
	}

	// Final confirmation
	fmt.Fprintln(out, "\n[3/4] 최종 확인 및 RAID 적용")
	if planSum.HasDeletes {
		confirmDel, _ := readLinePrompt(fmt.Sprintf("경고: %d대 서버의 기존 볼륨이 영구 삭제됩니다! 계속하려면 정확히 DELETE 를 입력하세요: ", planSum.DeleteCount), reader, out)
		if confirmDel != "DELETE" {
			fmt.Fprintln(out, "확인이 취소되어 작업을 중단합니다.")
			return 1
		}
	} else {
		confirmGo, _ := readLinePrompt(fmt.Sprintf("총 %d대 서버에 RAID 설정을 적용하시겠습니까? (y/N): ", planSum.ReadyCount), reader, out)
		if !strings.EqualFold(confirmGo, "y") {
			fmt.Fprintln(out, "작업을 중단했습니다.")
			return 1
		}
	}

	applyResults := ApplyFleet(ctx, planSum.Plans, user, pass, cfg.Fanout, dialT, reqT, writeT, errOut)

	// Summary & Optional Force Retry of Skipped Hosts
	fmt.Fprintln(out, "\n[4/4] 작업 결과 요약")
	stats := writeApplyReports(logDir, planSum.Plans, applyResults)
	printApplySummary(out, outSt, logDir, applyResults, stats)

	if stats.SkipCnt > 0 {
		fmt.Fprintln(out, outSt.Yellow(fmt.Sprintf("\n[안내] 충돌로 스킵된 장비(%d대)가 있습니다. 스킵된 장비도 강제로 시도해 보시겠습니까? (실패 시 FAILED로 표기되어 실패 리스트에 기록됩니다)", stats.SkipCnt)))
		fmt.Fprintln(out, "  1) 건너뛰기 유지 (시도 안 함) [기본값: 1]")
		fmt.Fprintln(out, "  2) 기존 볼륨 삭제 없이 그대로 RAID 생성만 강제 시도 (컨트롤러 거부 시 FAILED 기록)")
		fmt.Fprintln(out, "  3) 기존 볼륨 삭제 후 강제 재생성 (--force-delete, DELETE 확인 필요)")
		retryAns, _ := readLinePrompt("선택 [1/2/3, 기본값: 1]: ", reader, out)
		retryAns = strings.TrimSpace(retryAns)

		if retryAns == "2" || retryAns == "3" {
			allowDelete := retryAns == "3"
			if allowDelete {
				confirmDel, _ := readLinePrompt(fmt.Sprintf("경고: 스킵된 %d대 서버의 기존 충돌 볼륨이 영구 삭제됩니다! 계속하려면 정확히 DELETE 를 입력하세요: ", stats.SkipCnt), reader, out)
				if confirmDel != "DELETE" {
					fmt.Fprintln(out, "확인이 취소되어 스킵된 장비 강제 시도를 건너뛰었습니다.")
					allowDelete = false
					retryAns = ""
				}
			}

			if retryAns == "2" || retryAns == "3" {
				var skipIndices []int
				var retryPlans []ServerPlan
				for i, r := range applyResults {
					if r.Status != "SKIPPED" {
						continue
					}
					p := planSum.Plans[i]
					p.Reason = ""
					p.Stage = ""
					p.ErrorCode = ""
					if allowDelete {
						p.Status = "READY_WITH_DELETE"
					} else {
						p.Status = "READY"
						p.DeleteVolumes = nil
					}
					skipIndices = append(skipIndices, i)
					retryPlans = append(retryPlans, p)
				}

				if len(retryPlans) > 0 {
					fmt.Fprintf(out, "\n스킵된 장비(%d대) 강제 시도 중...\n", len(retryPlans))
					retryResults := ApplyFleet(ctx, retryPlans, user, pass, cfg.Fanout, dialT, reqT, writeT, errOut)
					for k, origIdx := range skipIndices {
						applyResults[origIdx] = retryResults[k]
						planSum.Plans[origIdx] = retryPlans[k]
					}
					fmt.Fprintln(out, "\n[4/4] 스킵 장비 강제 시도 반영 후 최종 결과 요약")
					stats = writeApplyReports(logDir, planSum.Plans, applyResults)
					printApplySummary(out, outSt, logDir, applyResults, stats)
				}
			}
		}
	}

	if len(stats.RebootTargets) > 0 {
		fmt.Fprintf(out, "\n=== 재부팅이 필요한 서버 목록 (%d대) ===\n", len(stats.RebootTargets))
		for _, rt := range stats.RebootTargets {
			fmt.Fprintf(out, "  - %-16s | %-24s | %s (전원: %s)\n", rt.IP, rt.Model, rt.Generation, rt.PowerState)
		}
		rebAns, _ := readLinePrompt("\n위 재부팅 필요 장비들을 지금 일괄 재부팅하시겠습니까? (y/N): ", reader, out)
		if strings.EqualFold(rebAns, "y") {
			rebRes := RebootFleet(ctx, stats.RebootTargets, user, pass, cfg.Fanout, dialT, reqT, writeT, errOut)
			var rebBuf strings.Builder
			var rebFailedIPs []string
			rebFailCnt := 0
			for _, rr := range rebRes {
				fmt.Fprintf(&rebBuf, "  %-16s | %-8s | %s\n", rr.IP, rr.Status, rr.Message)
				if rr.Status != "APPLIED" {
					rebFailCnt++
					rebFailedIPs = append(rebFailedIPs, rr.IP)
				}
			}
			writeLogFile(filepath.Join(logDir, "reboot_results.txt"), rebBuf.String())
			if rebFailCnt > 0 {
				writeLogFile(filepath.Join(logDir, "reboot_failed_ips.txt"), joinLinesLF(rebFailedIPs))
			}
			if len(rebRes) <= 30 {
				for _, rr := range rebRes {
					line := fmt.Sprintf("  %-16s | %-8s | %s", rr.IP, rr.Status, rr.Message)
					if rr.Status != "APPLIED" {
						fmt.Fprintln(out, outSt.Red(line))
					} else {
						fmt.Fprintln(out, outSt.Green(line))
					}
				}
			} else {
				fmt.Fprintf(out, "재부팅 결과 상세 저장: %s (실패: %d대)\n", filepath.Join(logDir, "reboot_results.txt"), rebFailCnt)
			}
			if rebFailCnt > 0 {
				fmt.Fprintln(out, outSt.Red(fmt.Sprintf(" - 재부팅 실패 IP 목록: %s (%d대)", filepath.Join(logDir, "reboot_failed_ips.txt"), rebFailCnt)))
			}
		} else {
			fmt.Fprintln(out, "재부팅을 건너뛰었습니다. 추후 서버를 재부팅하면 설정이 반영됩니다.")
		}
	}

	if stats.FailCnt > 0 {
		return 1
	}
	return 0
}

func main() {
	cfg, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "[ERROR] %v\n", err)
		printUsage(os.Stderr)
		os.Exit(1)
	}
	if cfg.ShowHelp {
		printUsage(os.Stdout)
		os.Exit(0)
	}
	os.Exit(runInteractive(cfg, os.Stdin, os.Stdout, os.Stderr, promptPassword))
}
