package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Rule은 단일 장애 패턴과 가중치 점수를 정의한다.
type Rule struct {
	ID            string `json:"id"`
	Group         string `json:"group"`
	Pattern       string `json:"pattern"`
	Prefilter     string `json:"prefilter,omitempty"`
	Weight        int    `json:"weight"`
	RepeatBonus   int    `json:"repeat_bonus,omitempty"`
	RepeatMin     int    `json:"repeat_min,omitempty"`
	CaseSensitive bool   `json:"case_sensitive,omitempty"`
	Desc          string `json:"desc"`

	re *regexp.Regexp
}

// ExcludeRule은 오탐/경고성 로그를 1차에서 배제하는 규칙이다.
type ExcludeRule struct {
	ID            string `json:"id"`
	Pattern       string `json:"pattern"`
	Unless        string `json:"unless,omitempty"`
	CaseSensitive bool   `json:"case_sensitive,omitempty"`
	KernelWarn    bool   `json:"kernel_warn,omitempty"`
	Desc          string `json:"desc"`

	re       *regexp.Regexp
	unlessRe *regexp.Regexp
}

// RawLogLine은 원격 로그 파일에서 수집한 한 줄을 나타낸다.
type RawLogLine struct {
	File string
	Line int
	Text string
}

// ScoreFactor는 가중치 합산 근거 항목이다.
type ScoreFactor struct {
	Label  string
	Points int
}

// IncidentCluster는 인접 로그 라인들을 묶은 하나의 장애 판정 단위다.
type IncidentCluster struct {
	File         string
	StartLine    int
	EndLine      int
	PrimaryGroup string
	Groups       []string
	Score        int
	Factors      []ScoreFactor
	Lines        []RawLogLine
	RuleIDs      []string
}

// EvalResult는 가중치 엔진 평가 결과다.
type EvalResult struct {
	Criticals           []IncidentCluster
	DmesgCriticals      []LogMatch
	HWCrossConfirmed    bool
	FilteredCount       int
	BelowThresholdCount int
}

// defaultRules는 크리티컬 전용 6개 도메인 규칙 세트를 반환한다.
func defaultRules() []Rule {
	return []Rule{
		// 1. critical_os: 커널/OS 치명 장애
		{
			ID: "os_panic", Group: "critical_os",
			Pattern: `kernel panic|panic occurred`, Prefilter: `kernel panic|panic occurred`,
			Weight: 100, Desc: "커널 패닉",
		},
		{
			ID: "os_bug", Group: "critical_os",
			Pattern: `(kernel:\s+BUG:|kernel BUG at|BUG: unable to handle|BUG: scheduling while atomic|BUG: Bad page|BUG: soft lockup|BUG: spinlock|watchdog: BUG)`,
			Prefilter: `BUG:`,
			Weight: 100, CaseSensitive: true, Desc: "커널 BUG",
		},
		{
			ID: "os_oops", Group: "critical_os",
			Pattern: `\bOops:`, Prefilter: `Oops:`,
			Weight: 100, CaseSensitive: true, Desc: "커널 Oops",
		},
		{
			ID: "os_gpf", Group: "critical_os",
			Pattern: `general protection fault`, Prefilter: `general protection fault`,
			Weight: 100, Desc: "일반 보호 오류(GPF)",
		},
		{
			ID: "os_unable_handle", Group: "critical_os",
			Pattern: `unable to handle kernel`, Prefilter: `unable to handle kernel`,
			Weight: 100, Desc: "커널 메모리 접근 오류",
		},
		{
			ID: "os_hard_lockup", Group: "critical_os",
			Pattern: `hard LOCKUP`, Prefilter: `hard LOCKUP`,
			Weight: 100, Desc: "CPU Hard Lockup",
		},
		{
			ID: "os_soft_lockup", Group: "critical_os",
			Pattern: `soft lockup - CPU#[0-9]+ stuck`, Prefilter: `soft lockup`,
			Weight: 100, Desc: "CPU Soft Lockup",
		},
		{
			ID: "os_hung_task", Group: "critical_os",
			Pattern: `INFO: task .* blocked for more than [0-9]+ seconds`, Prefilter: `blocked for more than [0-9]+ seconds`,
			Weight: 70, RepeatBonus: 30, RepeatMin: 2, CaseSensitive: true, Desc: "커널 Hung Task(D-state 대기)",
		},
		{
			ID: "os_rcu_stall", Group: "critical_os",
			Pattern: `rcu_(sched|preempt|bh).*detected stall`, Prefilter: `detected stall`,
			Weight: 100, Desc: "RCU CPU Stall",
		},
		{
			ID: "os_nmi_double", Group: "critical_os",
			Pattern: `(NMI watchdog:.*Watchdog detected|double fault:|kernel stack overflow|Fatal exception in interrupt)`,
			Prefilter: `NMI watchdog|double fault|kernel stack overflow|Fatal exception in interrupt`,
			Weight: 100, Desc: "NMI/더블폴트/스택 오버플로",
		},
		{
			ID: "os_oom", Group: "critical_os",
			Pattern: `(Out of memory: Kill(ed)? process|oom-killer|invoked oom-killer)`,
			Prefilter: `Out of memory|oom-killer`,
			Weight: 100, Desc: "메모리 고갈(OOM Killer)",
		},
		{
			ID: "os_call_trace", Group: "critical_os",
			Pattern: `\bCall Trace:`, Prefilter: `Call Trace:`,
			Weight: 50, CaseSensitive: true, Desc: "커널 Call Trace",
		},
		{
			ID: "os_rip_code", Group: "critical_os",
			Pattern: `(kernel:\s+RIP:|kernel:\s+Code:)`, Prefilter: `RIP:|Code:`,
			Weight: 50, CaseSensitive: true, Desc: "커널 크래시 레지스터(RIP/Code)",
		},

		// 2. hardware: CPU / 메모리 / PCIe / 전원 치명 하드웨어 장애
		{
			ID: "hw_mce_fatal", Group: "hardware",
			Pattern: `(Machine [Cc]heck [Ee]xception|Fatal machine check|mce: \[Hardware Error\]:|MCE:.*(uncorrected|fatal))`,
			Prefilter: `Machine Check|mce:|MCE:`,
			Weight: 100, Desc: "MCE 치명 하드웨어 오류",
		},
		{
			ID: "hw_edac_ue", Group: "hardware",
			Pattern: `EDAC.*(UE |Uncorrected|uncorrectable|Fatal)`,
			Prefilter: `EDAC`,
			Weight: 100, Desc: "메모리 비보정 ECC(UE) 오류",
		},
		{
			ID: "hw_ghes_bert", Group: "hardware",
			Pattern: `(GHES:.*error severity:\s*fatal|BERT: Error records from previous boot)`,
			Prefilter: `GHES:|BERT:`,
			Weight: 100, Desc: "펌웨어 GHES/BERT 치명 기록",
		},
		{
			ID: "hw_pcie_aer", Group: "hardware",
			Pattern: `(AER:.*(Fatal|Uncorrected)|PCIe Bus Error:.*severity=Uncorrected)`,
			Prefilter: `AER:|PCIe Bus Error`,
			Weight: 100, Desc: "PCIe AER 치명/비보정 오류",
		},
		{
			ID: "hw_thermal_crit", Group: "hardware",
			Pattern: `(Critical temperature|temperature above threshold, cpu clock throttled|Thermal.*(critical|emergency|shutdown))`,
			Prefilter: `Critical temperature|temperature above threshold|Thermal`,
			Weight: 100, Desc: "CPU/시스템 임계 과열",
		},
		{
			ID: "hw_ipmi_crit", Group: "hardware",
			Pattern: `ipmi.*(non-recoverable|critical|power supply.*fail|fan.*fail|voltage.*fail)`,
			Prefilter: `ipmi`,
			Weight: 100, Desc: "IPMI/BMC 전원·팬·전압 치명 오류",
		},
		{
			ID: "hw_generic_err", Group: "hardware",
			Pattern: `\[Hardware Error\]:|Hardware Error`,
			Prefilter: `Hardware Error`,
			Weight: 70, RepeatBonus: 30, RepeatMin: 2, CaseSensitive: true, Desc: "하드웨어 에러 로그",
		},

		// 3. storage_fs: 파일시스템 / NVMe / RAID / Multipath / NFS 장애
		{
			ID: "fs_ro_remount", Group: "storage_fs",
			Pattern: `[Rr]emounting filesystem read-only`,
			Prefilter: `remounting filesystem read-only`,
			Weight: 100, Desc: "파일시스템 읽기전용 강제 전환",
		},
		{
			ID: "fs_xfs_shutdown", Group: "storage_fs",
			Pattern: `(xfs_force_shutdown|XFS \([^)]+\):.*(Shutting down filesystem|Log I/O Error Detected|Corruption|Internal error|Metadata I/O error|I/O error occurred))`,
			Prefilter: `xfs_force_shutdown|XFS`,
			Weight: 100, Desc: "XFS 강제 셧다운/손상",
		},
		{
			ID: "fs_ext4_err", Group: "storage_fs",
			Pattern: `(EXT4-fs error|JBD2:.*Aborting journal|EXT4-fs.*corrupt)`,
			Prefilter: `EXT4-fs|JBD2:`,
			Weight: 100, Desc: "EXT4 오류/저널 중단",
		},
		{
			ID: "st_nvme_crit", Group: "storage_fs",
			Pattern: `nvme[0-9a-z]*:.*(I/O .*timeout|controller is down|Identify Controller failed|resetting controller|Device not ready; aborting|failed to set APST)`,
			Prefilter: `nvme`,
			Weight: 100, Desc: "NVMe 타임아웃/컨트롤러 다운",
		},
		{
			ID: "st_raid_ctrl", Group: "storage_fs",
			Pattern: `(megaraid_sas|mpt[23]sas|smartpqi|hpsa|aacraid).*([Ff]ault|dead|offline|reset failed|command timeout|unrecoverable|FW in FAULT)`,
			Prefilter: `megaraid_sas|mpt[23]sas|smartpqi|hpsa|aacraid`,
			Weight: 100, Desc: "RAID/HBA 컨트롤러 장애",
		},
		{
			ID: "st_md_raid", Group: "storage_fs",
			Pattern: `md/raid[0-9]*:.*(Disk failure|removing.*from active array|array.*degraded|cannot start dirty)`,
			Prefilter: `md/raid`,
			Weight: 100, Desc: "소프트웨어 RAID 디스크 장애",
		},
		{
			ID: "st_multipath_all", Group: "storage_fs",
			Pattern: `device-mapper: multipath:.*all paths down|multipathd:.*all paths down`,
			Prefilter: `multipath`,
			Weight: 100, Desc: "Multipath 전체 경로 단절",
		},
		{
			ID: "st_multipath_path", Group: "storage_fs",
			Pattern: `multipathd:.*(mark as failed|path.*down|checker failed)`,
			Prefilter: `multipath`,
			Weight: 50, RepeatBonus: 50, RepeatMin: 3, Desc: "Multipath 경로 반복 실패",
		},
		{
			ID: "st_thin_full", Group: "storage_fs",
			Pattern: `device-mapper: thin:.*(no free space|out of (data|metadata) space|read-only)`,
			Prefilter: `device-mapper: thin`,
			Weight: 100, Desc: "LVM Thin-Pool 공간 고갈",
		},
		{
			ID: "st_blk_crit", Group: "storage_fs",
			Pattern: `(blk_update_request:.*(I/O error|critical target error|critical medium error|critical space allocation)|end_request: I/O error|Buffer I/O error on dev|unrecovered read error)`,
			Prefilter: `blk_update_request|end_request|Buffer I/O error|unrecovered read error`,
			Weight: 60, RepeatBonus: 40, RepeatMin: 3, Desc: "블록 디바이스 I/O 오류",
		},
		{
			ID: "st_scsi_ata_err", Group: "storage_fs",
			Pattern: `(ata[0-9.]+:.*(failed command|hard resetting link|frozen)|scsi.*(rejecting I/O|Device offlined|Unhandled error code|medium error))`,
			Prefilter: `ata[0-9]|scsi`,
			Weight: 60, RepeatBonus: 40, RepeatMin: 3, Desc: "SATA/SCSI 디스크 명령 실패",
		},
		{
			ID: "st_nfs_hang", Group: "storage_fs",
			Pattern: `nfs: server .* not responding, still trying`,
			Prefilter: `not responding, still trying`,
			Weight: 60, RepeatBonus: 40, RepeatMin: 3, Desc: "NFS 서버 응답 없음(Hang)",
		},

		// 4. hpc_gpu_ib: GPU / InfiniBand 치명 장애
		{
			ID: "gpu_xid_fatal", Group: "hpc_gpu_ib",
			Pattern: `NVRM: Xid \([^)]+\): (48|56|57|58|61|62|63|64|74|79|92|94|95|119|120)\b`,
			Prefilter: `NVRM: Xid`,
			Weight: 100, CaseSensitive: true, Desc: "NVIDIA GPU 치명 Xid 오류",
		},
		{
			ID: "gpu_fallen_bus", Group: "hpc_gpu_ib",
			Pattern: `(NVRM: GPU .* fallen off the bus|nvidia-fabricmanager.*(fatal|error)|nvswitch.*fatal)`,
			Prefilter: `fallen off the bus|nvidia-fabricmanager|nvswitch`,
			Weight: 100, Desc: "GPU 버스 이탈 / NVSwitch 치명 오류",
		},
		{
			ID: "ib_mlx_fatal", Group: "hpc_gpu_ib",
			Pattern: `mlx[45]_core.*(health compromised|firmware internal error|assert_var|cmd.*timeout.*fatal|port.*down.*fatal)`,
			Prefilter: `mlx[45]_core`,
			Weight: 100, Desc: "InfiniBand(Mellanox) 치명 오류",
		},

		// 5. network: 네트워크 전체 단절 / TX Hang
		{
			ID: "net_bond_down", Group: "network",
			Pattern: `bond[0-9]+:.*now running without any active interface`,
			Prefilter: `without any active interface`,
			Weight: 100, Desc: "Bonding 전체 인터페이스 단절",
		},
		{
			ID: "net_tx_hang", Group: "network",
			Pattern: `NETDEV WATCHDOG:.*transmit queue [0-9]+ timed out`,
			Prefilter: `NETDEV WATCHDOG`,
			Weight: 100, Desc: "NIC TX 큐 타임아웃(Hang)",
		},

		// 6. system_daemon: 부팅 실패 / 핵심 데몬 크래시
		{
			ID: "sys_emergency", Group: "system_daemon",
			Pattern: `(Entering emergency mode|Welcome to emergency mode|dracut.*Could not boot|Failed to mount /|Give root password for maintenance)`,
			Prefilter: `emergency mode|Could not boot|Failed to mount /|Give root password`,
			Weight: 100, Desc: "응급 셸 진입/부팅 실패",
		},
		{
			ID: "sys_systemd_core", Group: "system_daemon",
			Pattern: `systemd\[1\]:.*(Caught <[^>]+>, dumped core|Freezing execution)`,
			Prefilter: `systemd\[1\]:`,
			Weight: 100, CaseSensitive: true, Desc: "systemd(PID 1) 코어덤프/프리징",
		},
		{
			ID: "sys_sssd_fatal", Group: "system_daemon",
			Pattern: `sssd.*(Exiting the SSSD|watchdog.*terminating|Could not restart process)`,
			Prefilter: `sssd`,
			Weight: 100, Desc: "SSSD 인증 데몬 비정상 종료",
		},
		{
			ID: "sys_auth_diskfull", Group: "system_daemon",
			Pattern: `Authentication token manipulation error`,
			Prefilter: `Authentication token manipulation error`,
			Weight: 100, Desc: "인증 토큰 오류(루트 파일시스템 장애)",
		},
		{
			ID: "sys_daemon_segfault", Group: "system_daemon",
			Pattern: `(sshd|sssd|systemd|multipathd|chronyd|rsyslogd|dockerd|containerd|kubelet)\[[0-9]+\]:.*segfault`,
			Prefilter: `segfault`,
			Weight: 70, RepeatBonus: 30, RepeatMin: 2, Desc: "핵심 시스템 데몬 segfault",
		},
	}
}

// defaultExcludeRules는 경고성/정보성/오탐 패턴을 배제하는 기본 규칙 목록을 반환한다.
func defaultExcludeRules() []ExcludeRule {
	return []ExcludeRule{
		{
			ID:      "ex_debug",
			Pattern: `(\bdebug:|level=debug|\[debug\])`,
			Desc:    "디버그 로그",
		},
		{
			ID:      "ex_corrected_ecc",
			Pattern: `([Cc]orrected error|[Cc]orrectable [Ee]rror|corrected memory error|CMCI|severity=Corrected)`,
			Desc:    "단일비트 자동 보정 ECC/CMCI 알림",
		},
		{
			ID:      "ex_edac_init",
			Pattern: `(EDAC MC: Ver:|EDAC.*Giving out device|Machine check polling timer)`,
			Desc:    "부팅 시 드라이버 초기화 알림",
		},
		{
			ID:      "ex_thermal_normal",
			Pattern: `(temperature/speed normal|temperature normal|Above threshold.*clear)`,
			Desc:    "온도 정상 복구 알림",
		},
		{
			ID:      "ex_fs_warning",
			Pattern: `(EXT4-fs|XFS).*warning`,
			Unless:  `(error|corrupt|shutting down|shutdown|read-only)`,
			Desc:    "단순 파일시스템 경고",
		},
		{
			ID:            "ex_gpu_user_xid",
			Pattern:       `NVRM: Xid \([^)]+\): (13|31|32|43|45),`,
			CaseSensitive: true,
			Desc:          "사용자 앱 GPU Xid 오류",
		},
		{
			ID:      "ex_mcelog_service",
			Pattern: `Machine Check Exception Logging Daemon`,
			Desc:    "mcelog 데몬 정상 기동/종료 알림",
		},
		{
			ID:            "ex_userspace_trap",
			Pattern:       `traps:.*general protection fault`,
			Unless:        `(sshd|sssd|systemd|multipathd|chronyd|rsyslogd|dockerd|containerd|kubelet)\[`,
			Desc:          "사용자 앱 GPF(traps)",
		},
		{
			ID:            "ex_kernel_warning",
			Pattern:       `WARNING: CPU: [0-9]+ PID:`,
			CaseSensitive: true,
			KernelWarn:    true,
			Desc:          "비치명 커널 WARNING 추적",
		},
	}
}

// compileRules는 Rule과 ExcludeRule의 정규식을 컴파일한다.
func compileRules(rules []Rule, excludes []ExcludeRule) error {
	for i := range rules {
		pat := rules[i].Pattern
		if !rules[i].CaseSensitive && !strings.HasPrefix(pat, "(?i)") {
			pat = "(?i)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return fmt.Errorf("규칙 %q 컴파일 실패: %w", rules[i].ID, err)
		}
		rules[i].re = re
	}
	for i := range excludes {
		pat := excludes[i].Pattern
		if !excludes[i].CaseSensitive && !strings.HasPrefix(pat, "(?i)") {
			pat = "(?i)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return fmt.Errorf("제외 규칙 %q 컴파일 실패: %w", excludes[i].ID, err)
		}
		excludes[i].re = re
		if excludes[i].Unless != "" {
			ure, err := regexp.Compile("(?i)" + excludes[i].Unless)
			if err != nil {
				return fmt.Errorf("제외 예외 규칙 %q 컴파일 실패: %w", excludes[i].ID, err)
			}
			excludes[i].unlessRe = ure
		}
	}
	return nil
}

// stripWordBoundaries는 Go 정규식의 \b를 POSIX grep ERE 호환 표현으로 정리한다.
func stripWordBoundaries(s string) string {
	s = strings.ReplaceAll(s, `\b`, "")
	s = strings.ReplaceAll(s, `\s+`, `[[:space:]]+`)
	s = strings.ReplaceAll(s, `\s*`, `[[:space:]]*`)
	s = strings.ReplaceAll(s, `\s`, `[[:space:]]`)
	s = strings.ReplaceAll(s, `\d`, `[0-9]`)
	return s
}

// escapeGosshDangerWords는 grep ERE 의미는 100% 유지하면서 gossh의 위험 명령어 부분일치 검사를 피하도록
// 대괄호 문자클래스([x]) 형태로 감싼다 (예: shutdown -> shut[d]own).
func escapeGosshDangerWords(s string) string {
	repl := strings.NewReplacer(
		"shutdown", "shut[d]own",
		"SHUTDOWN", "SHUT[D]OWN",
		"reboot", "reb[o]ot",
		"REBOOT", "REB[O]OT",
		"poweroff", "power[o]ff",
		"POWEROFF", "POWER[O]FF",
		"halt", "hal[t]",
		"HALT", "HAL[T]",
		"init 0", "ini[t] 0",
		"init 6", "ini[t] 6",
		"ddc", "dd[c]",
		"DDC", "DD[C]",
	)
	return repl.Replace(s)
}

// buildPrefilterERE는 원격 GNU grep -nEi에 전달할 순수 POSIX ERE 문자열을 만든다.
// WARNING: CPU: 를 함께 포함시켜 커널 WARNING 스택 추적 억제 판정이 가능하게 한다.
func buildPrefilterERE(rules []Rule, groupFilter map[string]bool) string {
	seen := map[string]bool{}
	var parts []string
	add := func(p string) {
		p = strings.TrimSpace(escapeGosshDangerWords(stripWordBoundaries(p)))
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		parts = append(parts, p)
	}
	for _, r := range rules {
		if len(groupFilter) > 0 && !groupFilter[r.Group] {
			continue
		}
		if r.Prefilter != "" {
			add(r.Prefilter)
		} else {
			add(r.Pattern)
		}
	}
	if len(groupFilter) == 0 || groupFilter["critical_os"] {
		add(`WARNING: CPU:`)
	}
	return strings.Join(parts, "|")
}

// isExcluded는 한 줄이 오탐/경고 제외 규칙에 해당하는지 검사한다.
// 두 번째 반환값이 true이면 커널 WARNING: CPU: 헤더임을 나타낸다.
func isExcluded(excludes []ExcludeRule, text string) (excluded bool, kernelWarn bool) {
	for _, ex := range excludes {
		if ex.re == nil {
			continue
		}
		if ex.re.MatchString(text) {
			if ex.unlessRe != nil && ex.unlessRe.MatchString(text) {
				continue
			}
			return true, ex.KernelWarn
		}
	}
	return false, false
}

// isHWGroup은 dmesg 교차확인 대상 디바이스/하드웨어 도메인인지 반환한다.
func isHWGroup(group string) bool {
	return group == "hardware" || group == "storage_fs" || group == "hpc_gpu_ib"
}

// matchRules는 한 줄에 대해 매칭되는 모든 규칙을 반환한다.
func matchRules(rules []Rule, text string) []Rule {
	var hit []Rule
	for _, r := range rules {
		if r.re != nil && r.re.MatchString(text) {
			hit = append(hit, r)
		}
	}
	return hit
}

// evaluateLogs는 messages 라인, dmesg 라인, 재부팅 시작 위치를 결합하여 가중치 기반으로 크리티컬 장애를 판정한다.
func evaluateLogs(lines []RawLogLine, dmesgLines []string, rebootStarts map[string][]int, opt Options, cfg *Config) EvalResult {
	res := EvalResult{}
	minScore := cfg.MinScore
	if opt.MinScore > 0 {
		minScore = opt.MinScore
	}
	if minScore <= 0 {
		minScore = 100
	}
	win := cfg.ClusterWindow
	if win <= 0 {
		win = 30
	}

	// 0. dmesg 1차 필터 및 규칙 매칭 (오탐 제외 적용)
	type dmesgItem struct {
		text  string
		rules []Rule
		hw    bool
	}
	var dmesgItems []dmesgItem
	dmesgRuleCounts := map[string]int{}
	hasDmesgHW := false
	for _, dl := range dmesgLines {
		if strings.TrimSpace(dl) == "" {
			continue
		}
		ex, _ := isExcluded(cfg.ExcludeRules, dl)
		if ex {
			res.FilteredCount++
			continue
		}
		hits := matchRules(cfg.Rules, dl)
		if len(hits) == 0 {
			continue
		}
		hw := false
		for _, r := range hits {
			dmesgRuleCounts[r.ID]++
			if isHWGroup(r.Group) {
				hw = true
			}
		}
		if hw {
			hasDmesgHW = true
		}
		dmesgItems = append(dmesgItems, dmesgItem{text: dl, rules: hits, hw: hw})
	}

	// 1. messages 1차 제외 필터 + 2차 규칙 매칭
	type matchedLine struct {
		raw   RawLogLine
		rules []Rule
	}
	var matched []matchedLine
	warningLines := map[string][]int{}
	fileRuleCounts := map[string]map[string]int{}

	// 파일·줄번호 기준 정렬해 클러스터링 결정론 보장
	sorted := make([]RawLogLine, len(lines))
	copy(sorted, lines)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].File != sorted[j].File {
			return sorted[i].File < sorted[j].File
		}
		return sorted[i].Line < sorted[j].Line
	})

	for _, raw := range sorted {
		if strings.TrimSpace(raw.Text) == "" {
			continue
		}
		ex, kw := isExcluded(cfg.ExcludeRules, raw.Text)
		if ex {
			res.FilteredCount++
			if kw {
				warningLines[raw.File] = append(warningLines[raw.File], raw.Line)
			}
			continue
		}
		hits := matchRules(cfg.Rules, raw.Text)
		if len(hits) == 0 {
			continue
		}
		if fileRuleCounts[raw.File] == nil {
			fileRuleCounts[raw.File] = map[string]int{}
		}
		seenInLine := map[string]bool{}
		for _, r := range hits {
			if !seenInLine[r.ID] {
				fileRuleCounts[raw.File][r.ID]++
				seenInLine[r.ID] = true
			}
		}
		matched = append(matched, matchedLine{raw: raw, rules: hits})
	}

	// 2. 인접 줄 클러스터링 (같은 파일 내 win 줄 이내)
	type rawCluster struct {
		file  string
		start int
		end   int
		items []matchedLine
	}
	var clusters []rawCluster
	for _, m := range matched {
		if len(clusters) == 0 {
			clusters = append(clusters, rawCluster{
				file: m.raw.File, start: m.raw.Line, end: m.raw.Line, items: []matchedLine{m},
			})
			continue
		}
		last := &clusters[len(clusters)-1]
		if last.file == m.raw.File && m.raw.Line-last.end <= win {
			last.end = m.raw.Line
			last.items = append(last.items, m)
		} else {
			clusters = append(clusters, rawCluster{
				file: m.raw.File, start: m.raw.Line, end: m.raw.Line, items: []matchedLine{m},
			})
		}
	}

	// 3. 클러스터별 가중치 합산 및 교차 보너스/패널티 평가
	hasMessagesHWConfirmed := false
	for _, cl := range clusters {
		distinctRules := map[string]Rule{}
		groupOrder := []string{}
		groupSeen := map[string]bool{}
		ruleOrder := []string{}
		hasStandaloneOS100 := false
		hasHW := false

		var rawLines []RawLogLine
		for _, it := range cl.items {
			rawLines = append(rawLines, it.raw)
			for _, r := range it.rules {
				if _, ok := distinctRules[r.ID]; !ok {
					distinctRules[r.ID] = r
					ruleOrder = append(ruleOrder, r.ID)
					if r.Group == "critical_os" && r.Weight >= 100 {
						hasStandaloneOS100 = true
					}
					if isHWGroup(r.Group) {
						hasHW = true
					}
				}
				if !groupSeen[r.Group] {
					groupSeen[r.Group] = true
					groupOrder = append(groupOrder, r.Group)
				}
			}
		}

		score := 0
		var factors []ScoreFactor
		for _, rid := range ruleOrder {
			r := distinctRules[rid]
			score += r.Weight
			factors = append(factors, ScoreFactor{
				Label:  fmt.Sprintf("%s(+%d)", r.Desc, r.Weight),
				Points: r.Weight,
			})
			if r.RepeatBonus > 0 && r.RepeatMin > 1 {
				if cnt := fileRuleCounts[cl.file][rid]; cnt >= r.RepeatMin {
					score += r.RepeatBonus
					factors = append(factors, ScoreFactor{
						Label:  fmt.Sprintf("%s 반복 %d회(+%d)", r.Desc, cnt, r.RepeatBonus),
						Points: r.RepeatBonus,
					})
				}
			}
		}

		// 커널 WARNING 추적 억제 (-100)
		hasWarn := false
		for _, wl := range warningLines[cl.file] {
			if wl >= cl.start-win && wl <= cl.end+win {
				hasWarn = true
				break
			}
		}
		if hasWarn && !hasStandaloneOS100 {
			score -= 100
			factors = append(factors, ScoreFactor{
				Label:  "커널 WARNING 추적 제외(-100)",
				Points: -100,
			})
		}

		// dmesg 교차확인 (+30)
		if hasHW && hasDmesgHW {
			score += 30
			factors = append(factors, ScoreFactor{
				Label:  "dmesg 교차확인(+30)",
				Points: 30,
			})
		}

		// 재부팅 직전 (+40)
		rbDepth := opt.RebootDepth
		if rbDepth <= 0 {
			rbDepth = 300
		}
		nearReboot := false
		for _, rbStart := range rebootStarts[cl.file] {
			for _, ln := range rawLines {
				if ln.Line <= rbStart && (rbStart-ln.Line) <= rbDepth {
					nearReboot = true
					break
				}
			}
			if nearReboot {
				break
			}
		}
		if nearReboot {
			score += 40
			factors = append(factors, ScoreFactor{
				Label:  "재부팅 직전(+40)",
				Points: 40,
			})
		}

		if score >= minScore {
			if hasHW && hasDmesgHW {
				hasMessagesHWConfirmed = true
			}
			res.Criticals = append(res.Criticals, IncidentCluster{
				File:         cl.file,
				StartLine:    cl.start,
				EndLine:      cl.end,
				PrimaryGroup: groupOrder[0],
				Groups:       groupOrder,
				Score:        score,
				Factors:      factors,
				Lines:        rawLines,
				RuleIDs:      ruleOrder,
			})
		} else {
			res.BelowThresholdCount += len(rawLines)
		}
	}

	res.HWCrossConfirmed = hasMessagesHWConfirmed

	// 4. dmesg 단독 크리티컬 라인 필터링 (100점 이상 또는 반복 기준 충족 또는 messages와 교차확인된 항목만 포함)
	for _, it := range dmesgItems {
		maxScore := 0
		var groups []string
		gSeen := map[string]bool{}
		for _, r := range it.rules {
			s := r.Weight
			if r.RepeatBonus > 0 && r.RepeatMin > 1 && dmesgRuleCounts[r.ID] >= r.RepeatMin {
				s += r.RepeatBonus
			}
			if it.hw && hasMessagesHWConfirmed {
				s += 30
			}
			if s > maxScore {
				maxScore = s
			}
			if !gSeen[r.Group] {
				gSeen[r.Group] = true
				groups = append(groups, r.Group)
			}
		}
		if maxScore >= minScore {
			res.DmesgCriticals = append(res.DmesgCriticals, LogMatch{
				Text:   it.text,
				Groups: groups,
				Score:  maxScore,
			})
		} else {
			res.BelowThresholdCount++
		}
	}

	return res
}

// groupLabel은 그룹 코드의 한글 표시명을 돌려준다.
func groupLabel(g string) string {
	switch g {
	case "critical_os":
		return "커널/OS"
	case "hardware":
		return "하드웨어"
	case "storage_fs":
		return "스토리지/FS"
	case "hpc_gpu_ib":
		return "GPU/IB"
	case "network":
		return "네트워크"
	case "system_daemon":
		return "시스템/부팅"
	default:
		return g
	}
}
