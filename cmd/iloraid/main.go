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
	hosts, err := loadWorklist(cfg.Worklist)
	if err != nil {
		fmt.Fprintf(errOut, "[ERROR] 작업 대상 파일(%s) 오류: %v\n", cfg.Worklist, err)
		fmt.Fprintln(errOut, "        worklist.txt.example 을 복사하여 iLO IP를 입력한 뒤 다시 실행하세요.")
		return 1
	}

	ts := time.Now().Format("20060102_150405")
	logDir := filepath.Join("logs", "raid_"+ts)
	_ = os.MkdirAll(logDir, 0755)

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
	if cfg.ForceDelete {
		fmt.Fprintln(out, " - 충돌 정책 : --force-delete 활성화 (기존 충돌 볼륨 삭제 후 재생성)")
	} else {
		fmt.Fprintln(out, " - 충돌 정책 : 안전 모드 (기존 볼륨 충돌 시 보호)")
	}
	fmt.Fprintf(out, " - 로그 경로 : %s\n", logDir)
	fmt.Fprintln(out, "------------------------------------------------------------------------")

	reader := bufio.NewReader(in)
	user, err := readLinePrompt("iLO ID: ", reader, out)
	if err != nil || user == "" {
		fmt.Fprintln(errOut, "[ERROR] iLO ID는 비어 있을 수 없습니다.")
		return 1
	}
	pass, err := passPromptFn("iLO Password: ", reader)
	if err != nil || pass == "" {
		fmt.Fprintln(errOut, "[ERROR] iLO Password는 비어 있을 수 없습니다.")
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
	if warmErr != nil {
		fmt.Fprintf(errOut, "\n[ERROR] %v\n", warmErr)
		return 1
	}

	menu := buildControllerMenu(invs)
	okCount, _ := PrintDiscoverySummary(out, invs, menu)
	if okCount == 0 {
		fmt.Fprintln(errOut, "\n[ERROR] 정상 조회된 서버가 없습니다. iLO IP, 계정/비밀번호, 네트워크 연결을 확인하세요.")
		fmt.Fprintf(errOut, "        상세 로그: %s\n", filepath.Join(logDir, "discovery_summary.txt"))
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
		fmt.Fprintln(errOut, "[ERROR] 디스크 범위를 입력해야 합니다.")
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

	planSum := BuildExecutionPlans(invs, menu, ctrlSel, rangeSpec, raidLevel, raid0Mode, cfg.NamePrefix, cfg.StripeBytes, cfg.ForceDelete)
	PrintPlanPreview(out, planSum)

	if planSum.ConflictCount > 0 && !cfg.ForceDelete {
		fmt.Fprintf(errOut, "\n[경고] %s\n", planSum.RemediationMsg)
		if planSum.ReadyCount == 0 {
			return 1
		}
		ans, _ := readLinePrompt(fmt.Sprintf("충돌 장비(%d대)를 제외하고 정상 장비(%d대)만 진행하시겠습니까? (y/N): ", planSum.ConflictCount, planSum.ReadyCount), reader, out)
		if !strings.EqualFold(ans, "y") {
			fmt.Fprintln(out, "작업을 중단했습니다.")
			return 1
		}
	}
	if planSum.ReadyCount == 0 {
		fmt.Fprintln(errOut, "\n[ERROR] 적용 가능한 서버가 없습니다.")
		return 1
	}

	// Dry-run preview
	if cfg.DryRun {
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

	// Summary & Reboot
	fmt.Fprintln(out, "\n[4/4] 작업 결과 요약")
	var rebootTargets []ServerPlan
	appliedCnt, rebootReqCnt, skipCnt, failCnt := 0, 0, 0, 0
	var summaryBuf strings.Builder
	fmt.Fprintf(&summaryBuf, "%-16s | %-22s | %-9s | %-15s | %s\n", "IP", "모델", "세대", "결과", "상세 메시지")
	summaryBuf.WriteString(strings.Repeat("-", 100) + "\n")
	for i, r := range applyResults {
		switch r.Status {
		case "APPLIED":
			appliedCnt++
		case "REBOOT_REQUIRED":
			rebootReqCnt++
			rebootTargets = append(rebootTargets, planSum.Plans[i])
		case "SKIPPED":
			skipCnt++
		default:
			failCnt++
		}
		fmt.Fprintf(&summaryBuf, "%-16s | %-22s | %-9s | %-15s | %s\n",
			r.IP, truncStr(r.Model, 22), r.Generation, r.Status, r.Message)
	}
	writeLogFile(filepath.Join(logDir, "apply_results.txt"), summaryBuf.String())

	if len(applyResults) <= 30 {
		fmt.Fprint(out, summaryBuf.String())
	} else {
		fmt.Fprintf(out, " - 완료: %d대 | 재부팅 필요: %d대 | 건너뜀: %d대 | 실패: %d대\n", appliedCnt, rebootReqCnt, skipCnt, failCnt)
		fmt.Fprintf(out, " - 전체 결과 상세: %s\n", filepath.Join(logDir, "apply_results.txt"))
	}

	if len(rebootTargets) > 0 {
		fmt.Fprintf(out, "\n=== 재부팅이 필요한 서버 목록 (%d대) ===\n", len(rebootTargets))
		for _, rt := range rebootTargets {
			fmt.Fprintf(out, "  - %-16s | %-24s | %s (전원: %s)\n", rt.IP, rt.Model, rt.Generation, rt.PowerState)
		}
		rebAns, _ := readLinePrompt("\n위 재부팅 필요 장비들을 지금 일괄 재부팅하시겠습니까? (y/N): ", reader, out)
		if strings.EqualFold(rebAns, "y") {
			rebRes := RebootFleet(ctx, rebootTargets, user, pass, cfg.Fanout, dialT, reqT, writeT, errOut)
			var rebBuf strings.Builder
			for _, rr := range rebRes {
				fmt.Fprintf(&rebBuf, "  %-16s | %-8s | %s\n", rr.IP, rr.Status, rr.Message)
			}
			writeLogFile(filepath.Join(logDir, "reboot_results.txt"), rebBuf.String())
			if len(rebRes) <= 30 {
				fmt.Fprint(out, rebBuf.String())
			} else {
				fmt.Fprintf(out, "재부팅 결과 상세 저장: %s\n", filepath.Join(logDir, "reboot_results.txt"))
			}
		} else {
			fmt.Fprintln(out, "재부팅을 건너뛰었습니다. 추후 서버를 재부팅하면 설정이 반영됩니다.")
		}
	}

	if failCnt > 0 {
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
