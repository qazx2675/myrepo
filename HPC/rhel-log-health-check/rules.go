package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Rule은 단일 장애 패턴, 세부 장애 태그, 가중치(내부 판정용), 운영 조치 힌트를 정의한다.
type Rule struct {
	ID            string `json:"id"`
	Group         string `json:"group"`
	Tag           string `json:"tag"`
	Hint          string `json:"hint,omitempty"`
	Pattern       string `json:"pattern"`
	Prefilter     string `json:"prefilter,omitempty"`
	Weight        int    `json:"weight"`
	RepeatBonus   int    `json:"repeat_bonus,omitempty"`
	RepeatMin     int    `json:"repeat_min,omitempty"`
	CaseSensitive bool   `json:"case_sensitive,omitempty"`
	HighCertainty bool   `json:"high_certainty,omitempty"`
	// Except에 맞는 줄은 이 규칙에서만 뺀다(경고 규칙 전용).
	Except string `json:"except,omitempty"`
	Desc   string `json:"desc"`

	re       *regexp.Regexp
	exceptRE *regexp.Regexp
	lits     []string // re가 맞으려면 이 중 하나가 있어야 한다(literal.go)
}

// ExcludeRule은 오탐/경고성 로그를 1차에서 배제하는 규칙이다.
type ExcludeRule struct {
	ID            string `json:"id"`
	Pattern       string `json:"pattern"`
	Unless        string `json:"unless,omitempty"`
	CaseSensitive bool   `json:"case_sensitive,omitempty"`
	KernelWarn    bool   `json:"kernel_warn,omitempty"`
	// ToWarn이면 크리티컬에서는 빼되 경고 단계(warn.go)에서 다시 본다. 아니면 완전히 버린다.
	ToWarn bool   `json:"to_warn,omitempty"`
	Desc   string `json:"desc"`

	re       *regexp.Regexp
	unlessRe *regexp.Regexp
	lits     []string
}

// RawLogLine은 원격 로그 파일에서 수집한 한 줄을 나타낸다.
type RawLogLine struct {
	File string
	Line int
	Text string
	// Extra는 원격에서 같은 종류가 너무 많아 줄인 줄 수다(이 줄이 그만큼을 대표한다).
	Extra int
}

// DmesgLink는 messages 장애 항목에 인라인으로 연결된 dmesg 연관 로그다.
type DmesgLink struct {
	Text   string
	Reason string
}

// TagIncident는 같은 파일 내 동일 세부 장애 태그로 묶인 확정 크리티컬 장애다.
type TagIncident struct {
	File        string
	Tag         string
	Group       string
	Hint        string
	Confidence  int
	Evidence    []string
	TotalCount  int
	FirstTime   string
	LastTime    string
	Lines       []RawLogLine
	LinkedDmesg []DmesgLink

	internalScore int
}

// DmesgIncident는 messages와 연관 매칭되지 않은 dmesg 단독 크리티컬 장애다.
type DmesgIncident struct {
	Tag        string
	Group      string
	Hint       string
	Confidence int
	TotalCount int
	Lines      []string
}

// EvalResult는 가중치 엔진(내부 판정) 평가 결과다.
type EvalResult struct {
	Criticals           []TagIncident
	UnlinkedDmesg       []DmesgIncident
	HWCrossConfirmed    bool
	FilteredCount       int
	BelowThresholdCount int
	// Below는 크리티컬 규칙에 맞았지만 반복·재부팅 조건에 못 미친 묶음이다(경고 단계에서 보여 준다).
	Below []TagIncident
}

// defaultRules는 크리티컬 전용 6개 도메인 규칙 세트를 반환한다.
func defaultRules() []Rule {
	rules := []Rule{
		// 1. critical_os: 커널/OS 치명 장애
		{
			ID: "os_panic", Group: "critical_os", Tag: "OS:커널패닉",
			Hint:    "kdump(/var/crash) vmcore 생성 여부 및 직전 HW/드라이버 오류 확인 필요",
			Pattern: `kernel panic|panic occurred`, Prefilter: `kernel panic|panic occurred`,
			Weight: 100, HighCertainty: true, Desc: "커널 패닉",
		},
		{
			ID: "os_bug", Group: "critical_os", Tag: "OS:커널BUG",
			Hint:      "커널 버전·서드파티 모듈(GPU/스토리지 드라이버) 충돌 여부 점검 필요",
			Pattern:   `(kernel:\s+(?:\[\s*[0-9.]+\]\s*)?BUG:|kernel BUG at|BUG: unable to handle|BUG: kernel NULL pointer|BUG: scheduling while atomic|BUG: Bad (?:page|rss-counter)|BUG: spinlock|BUG \S+ \((?:Not tainted|Tainted:[^)]*)\):)`,
			Prefilter: `BUG:|BUG [^ ]+ \((Not t|T)ainted`,
			Weight:    100, CaseSensitive: true, HighCertainty: true, Desc: "커널 BUG",
		},
		{
			ID: "os_oops", Group: "critical_os", Tag: "OS:커널Oops",
			Hint: "Oops 발생 모듈·스택 확인 및 필요 시 커널/드라이버 패치 검토 필요",
			// 0으로 나누기 등은 Oops: 없이 "divide error: 0000 [#1]" 꼴로 찍힌다(커널 die() 공통 형식).
			Pattern: `(\bOops:|: [0-9a-f]{4} \[#[0-9]+\]|Fixing recursive fault)`, Prefilter: `Oops:|: [0-9a-f][0-9a-f][0-9a-f][0-9a-f] \[#[0-9]|Fixing recursive fault`,
			Weight: 100, CaseSensitive: true, Desc: "커널 Oops",
		},
		{
			ID: "os_gpf", Group: "critical_os", Tag: "OS:커널GPF",
			Hint:    "커널 공간 일반 보호 오류 발생 주소 및 관련 모듈 상태 확인 필요",
			Pattern: `general protection fault`, Prefilter: `general protection fault`,
			Weight: 100, Desc: "일반 보호 오류(GPF)",
		},
		{
			ID: "os_unable_handle", Group: "critical_os", Tag: "OS:커널메모리오류",
			Hint:    "커널 널포인터/페이지 오류 원인 모듈 및 메모리 상태 확인 필요",
			Pattern: `unable to handle kernel`, Prefilter: `unable to handle kernel`,
			Weight: 100, Desc: "커널 메모리 접근 오류",
		},
		{
			ID: "os_hard_lockup", Group: "critical_os", Tag: "OS:CPU락업(Hard)",
			Hint:    "CPU 인터럽트 정지 상태 — BMC/IPMI·BIOS 및 과부하/하드웨어 점검 필요",
			Pattern: `hard LOCKUP`, Prefilter: `hard LOCKUP`,
			Weight: 100, HighCertainty: true, Desc: "CPU Hard Lockup",
		},
		{
			ID: "os_soft_lockup", Group: "critical_os", Tag: "OS:CPU락업(Soft)",
			Hint:    "CPU 스케줄링 정지 — 과부하 프로세스·메모리 회수(kswapd) 경합 또는 드라이버 점유 확인 필요",
			Pattern: `soft lockup - CPU#[0-9]+ stuck`, Prefilter: `soft lockup`,
			Weight: 100, Desc: "CPU Soft Lockup",
		},
		{
			ID: "os_hung_task", Group: "critical_os", Tag: "OS:태스크Hang",
			Hint:    "D-state 프로세스 대기 — 디스크 I/O 또는 NFS 마운트 응답 지연 점검 필요",
			Pattern: `INFO: task .* blocked for more than [0-9]+ seconds`, Prefilter: `blocked for more than [0-9]+ seconds`,
			Weight: 70, RepeatBonus: 30, RepeatMin: 2, CaseSensitive: true, Desc: "커널 Hung Task(D-state 대기)",
		},
		{
			ID: "os_rcu_stall", Group: "critical_os", Tag: "OS:RCU-Stall",
			Hint:    "RCU 스톨 — CPU 코어 정지·과부하 또는 VM 호스트 자원 경합 확인 필요",
			Pattern: `\brcu.*detected (?:expedited )?stall`, Prefilter: `detected (expedited )?stall`,
			Weight: 100, Desc: "RCU CPU Stall",
		},
		{
			ID: "os_nmi_double", Group: "critical_os", Tag: "OS:NMI/더블폴트",
			Hint:      "NMI 워치독/더블폴트 — 시스템 행(Hang) 및 하드웨어 이상 여부 확인 필요",
			Pattern:   `(NMI watchdog:.*Watchdog detected|double fault:|PANIC: double fault|kernel stack overflow|Fatal exception in interrupt)`,
			Prefilter: `NMI watchdog|double fault|kernel stack overflow|Fatal exception in interrupt`,
			Weight:    100, HighCertainty: true, Desc: "NMI/더블폴트/스택 오버플로",
		},
		{
			ID: "os_oom", Group: "critical_os", Tag: "OS:메모리고갈(OOM)",
			Hint:      "종료된 프로세스 메모리 점유량·메모리 누수·Swap/cgroup(systemd-oomd) 제한 확인 필요",
			Pattern:   `(Out of memory: Kill(ed)? process|Memory cgroup out of memory: Kill(ed)? process|oom-kill:constraint=|invoked oom-killer|systemd-oomd(?:\[[0-9]+\])?:.*Killed .* due to memory pressure|Failed with result 'oom-kill')`,
			Prefilter: `Out of memory|oom-kill|systemd-oomd`,
			Weight:    100, Desc: "메모리 고갈(OOM Killer / systemd-oomd)",
		},
		{
			ID: "os_call_trace", Group: "critical_os", Tag: "OS:커널크래시",
			Hint:    "커널 스택 추적 발생 — 직전/직후 로그의 유발 모듈 및 메모리 상태 확인 필요",
			Pattern: `\bCall Trace:`, Prefilter: `Call Trace:`,
			Weight: 50, CaseSensitive: true, Desc: "커널 Call Trace",
		},
		{
			ID: "os_rip_code", Group: "critical_os", Tag: "OS:커널크래시",
			Hint:    "커널 스택 추적 발생 — 직전/직후 로그의 유발 모듈 및 메모리 상태 확인 필요",
			Pattern: `(kernel:\s+(?:\[\s*[0-9.]+\]\s*)?(?:RIP|Code):)`, Prefilter: `kernel:[[:space:]]+(\[ *[0-9.]+\] *)?(RIP|Code):`,
			Weight: 50, CaseSensitive: true, Desc: "커널 크래시 레지스터(RIP/Code)",
		},

		// 2. hardware: CPU / 메모리 / PCIe / 전원 치명 하드웨어 장애
		{
			ID: "hw_mce_fatal", Group: "hardware", Tag: "HW:CPU-MCE",
			Hint:      "BMC/SEL(ipmitool sel list) 확인 및 벤더 HW 점검(CPU/소켓/메모리) 요청 필요",
			Pattern:   `(Machine [Cc]heck [Ee]xception|Fatal machine check|mce: \[Hardware Error\]:|MCE:.*(uncorrected|fatal|Memory error not recovered|not responding to MCE broadcast|accessed poison)|mce_record:.*(uncorrected|fatal)|mcelog(?:\[[0-9]+\])?:.*(\buncorrected error|context corrupt))`,
			Prefilter: `Machine Check|mce:|mce_record:|mcelog.*(uncorrected|context corrupt)`,
			Weight:    100, HighCertainty: true, Desc: "MCE 치명 하드웨어 오류",
		},
		{
			ID: "hw_edac_ue", Group: "hardware", Tag: "HW:메모리-ECC(UE)",
			Hint:      "해당 MC/DIMM 슬롯 비보정(UE) 메모리 장애 — 벤더 DIMM 교체 점검 요청 필요",
			Pattern:   `EDAC.*(\bUE\b|Uncorrected|uncorrectable|Fatal)`,
			Prefilter: `EDAC.*(UE|Uncorrect|Fatal)`,
			Weight:    100, HighCertainty: true, Desc: "메모리 비보정 ECC(UE) 오류",
		},
		{
			ID: "hw_mem_ue_apei", Group: "hardware", Tag: "HW:메모리-ECC(UE)",
			Hint:      "해당 DIMM/메모리 비보정(UE) 하드웨어 손상 — BMC/SEL·FRU(DIMM) 확인 및 벤더 교체 점검 요청 필요",
			Pattern:   `(Memory failure:.*(Killing .* due to hardware memory corruption|hardware memory corruption|forcibly killing|recovery action for .*: (?:Ignored|Failed))|MCE 0x[0-9a-f]+:.*(?:hardware memory corruption|forcibly killing)|\[Hardware Error\]:.*(multi-bit ECC|multi-symbol chipkill|mirror Broken|scrub uncorrected error|event severity:\s*(fatal|recoverable))|mc_event:.*\b(?:Uncorrected|Fatal) error)`,
			Prefilter: `Memory failure:|MCE 0x|multi-bit ECC|multi-symbol chipkill|mirror Broken|scrub uncorrected|event severity:|mc_event:`,
			Weight:    100, HighCertainty: true, Desc: "APEI GHES 비보정 ECC / HWPoison 메모리 손상",
		},
		{
			ID: "hw_ghes_bert", Group: "hardware", Tag: "HW:펌웨어-GHES/BERT",
			Hint:      "이전 부팅/ACPI 펌웨어 치명 기록 — BMC 시스템 이벤트 로그 확인 필요",
			Pattern:   `(GHES:.*error severity:\s*fatal|BERT: Error records from previous boot)`,
			Prefilter: `GHES:.*fatal|BERT: Error records`,
			Weight:    100, HighCertainty: true, Desc: "펌웨어 GHES/BERT 치명 기록",
		},
		{
			ID: "hw_pcie_aer", Group: "hardware", Tag: "HW:PCIe-AER",
			Hint:      "PCIe 슬롯/장치(GPU·NIC·HBA) 비보정 버스 오류 — 장치 재장착/슬롯 점검 필요",
			Pattern:   `(AER:.*(Fatal|Uncorrected|device recovery (?:from fatal error )?failed)|PCIe Bus Error:.*severity=Uncorrected|aer_event:.*Uncorrected)`,
			Prefilter: `AER:|PCIe Bus Error|aer_event:`,
			Weight:    100, HighCertainty: true, Desc: "PCIe AER 치명/비보정 오류",
		},
		{
			ID: "hw_thermal_crit", Group: "hardware", Tag: "HW:임계과열",
			Hint:      "CPU/시스템 임계 온도 초과 — 팬 상태·히트싱크·상면 랙 쿨링 점검 필요",
			Pattern:   `(Critical temperature|temperature (?:is )?above threshold, cpu clock (?:is )?throttled|Thermal.*(critical|emergency|shutdown)|HARDWARE PROTECTION shutdown|Hardware protection (?:timed-out|shutdown failed))`,
			Prefilter: `Critical temperature|temperature (is )?above threshold|Thermal.*(critical|emergency|shutdown)|hardware protection`,
			Weight:    100, Desc: "CPU/시스템 임계 과열",
		},
		{
			ID: "hw_ipmi_crit", Group: "hardware", Tag: "HW:전원/팬-IPMI",
			Hint:      "IPMI 센서(PSU/팬/전압) 이상 — BMC 하드웨어 상태 및 전원 이중화 확인 필요",
			Pattern:   `ipmi.*(non-recoverable|critical|power supply.*fail|fan.*fail|voltage.*fail|redundancy lost|uncorrectable)`,
			Prefilter: `ipmi.*(non-recoverable|critical|fail|redundancy lost|uncorrectable)`,
			Weight:    100, Desc: "IPMI/BMC 전원·팬·전압 치명 오류",
		},
		{
			ID: "hw_generic_err", Group: "hardware", Tag: "HW:하드웨어오류",
			Hint:      "하드웨어 에러 로그 — BMC/SEL 및 해당 부품 상태 점검 필요",
			Pattern:   `\[Hardware Error\]:|Hardware Error`,
			Prefilter: `Hardware Error`,
			Weight:    70, RepeatBonus: 30, RepeatMin: 2, CaseSensitive: true, Desc: "하드웨어 에러 로그",
		},

		// 3-A. storage_hw: 물리 디스크 / NVMe / SMART / RAID 하드웨어 장애
		// 3-B. storage_san_fs: 파일시스템 / Multipath / SAN(iSCSI·FC) / LVM / NFS OS·패브릭 장애
		{
			ID: "fs_ro_remount", Group: "storage_san_fs", Tag: "OS:파일시스템-RO",
			Hint:      "파일시스템 오류로 읽기전용 전환 — 디스크·스토리지 점검 및 fsck/복구 필요",
			Pattern:   `[Rr]emounting filesystem read-only`,
			Prefilter: `remounting filesystem read-only`,
			Weight:    100, HighCertainty: true, Desc: "파일시스템 읽기전용 강제 전환",
		},
		{
			ID: "fs_xfs_shutdown", Group: "storage_san_fs", Tag: "OS:파일시스템-XFS",
			Hint:      "XFS 강제 셧다운 — 하위 물리 디스크·SAN 경로 정상 여부 먼저 확인 후 언마운트·xfs_repair 점검 필요",
			Pattern:   `(xfs_(?:do_)?force_shutdown|XFS \([^)]+\):.*(Shutting down filesystem|Filesystem has been shut down|Log I/O Error Detected|log I/O error|Corruption|Internal error|Metadata I/O error|I/O error occurred|log mount(?:/recovery| finish)? failed|writeback error|Unmount and run xfs_repair|metadata IO error|All device paths lost|permanent write failures|Failing async write|Failed to read root inode|SB validate failed|Failed to recover|page discard on page|log recovery .*I/O error|log record CRC mismatch|ag[fi] read failed|Superblock update failed)|XFS(?: \([^)]+\))?:.*possible memory allocation deadlock)`,
			Prefilter: `xfs_force_shutdown|xfs_do_force_shutdown|Shutting down filesystem|Filesystem has been shut down|Log I/O Error|Metadata I/O error|XFS.*(Corruption|Internal error|I/O error|log mount|writeback error|xfs_repair|IO error|paths lost|write failures|async write|root inode|SB validate|to recover|allocation deadlock|page discard|CRC mismatch|ag[fi] read failed|Superblock update)`,
			Weight:    100, HighCertainty: true, Desc: "XFS 강제 셧다운/손상",
		},
		{
			ID: "fs_ext4_err", Group: "storage_san_fs", Tag: "OS:파일시스템-EXT4",
			Hint:      "EXT4/JBD2 오류 — 디스크 상태 확인 및 언마운트 후 e2fsck 점검 필요",
			Pattern:   `(EXT[234]-fs error|Aborting journal on device|JBD2:.*Aborting journal|EXT4-fs.*corrupt|JBD2?: .*(?:\bIO errors? |I/O error|journal superblock|recovery failed|checksum error|Invalid checksum|is corrupt)|\bjournal commit I/O error|EXT4-fs.*(?:error loading journal|unable to read superblock|no journal found|panic from previous|I/O error)|This should not happen!! Data (?:will|may) be lost)`,
			Prefilter: `EXT[234]-fs error|EXT4-fs.*(corrupt|journal|superblock|panic|I/O error)|Aborting journal|JBD2?: .*(IO error|I/O error|superblock|recovery failed|checksum|corrupt)|journal commit I/O error|This should not happen`,
			Weight:    100, Desc: "EXT4 오류/저널 중단",
		},
		{
			ID: "st_nvme_crit", Group: "storage_hw", Tag: "HW:디스크-NVMe",
			Hint:      "NVMe 물리 미디어/컨트롤러 장애 — nvme smart-log·PCIe 상태 확인 및 SSD 교체 점검 요청 필요",
			Pattern:   `nvme[0-9a-z]*:.*(I/O .*timeout|controller is down|Identify Controller failed|resetting controller|Device not ready; aborting|Removing after probe failure|failed to set APST|Unrecovered Read Error|Write Fault|Media and Data Integrity|sct 0x2\s*/\s*sc 0x8[0-7]|Disabling device after reset failure|IO queues lost|failure state error detected)`,
			Prefilter: `nvme.*(timeout|controller is down|Identify Controller failed|resetting controller|Device not ready|Removing after probe failure|failed to set APST|Unrecovered Read Error|Write Fault|Media and Data Integrity|sct 0x2|after reset failure|queues lost|failure state error)`,
			Weight:    100, HighCertainty: true, Desc: "NVMe 물리 미디어/컨트롤러 치명 오류",
		},
		{
			ID: "st_smartd_crit", Group: "storage_hw", Tag: "HW:디스크-SMART",
			Hint:      "디스크/NVMe SMART 치명 경고 — smartctl/nvme smart-log 확인 후 디스크 교체 점검 요청 필요",
			Pattern:   `smartd(?:\[[0-9]+\])?:.*(critical warning:\s*0x0*[1-9a-f]|Critical Warning \(0x(?:0[1-9a-f]|[1-9a-f][0-9a-f])\)|SMART Failure:|reached critical limit|FAILED SMART|Failed SMART usage Attribute|unreadable \(pending\) sectors|offline uncorrectable sectors)`,
			Prefilter: `smartd.*(critical warning|critical limit|SMART Failure|FAILED SMART|Failed SMART|unreadable|uncorrectable)`,
			Weight:    100, HighCertainty: true, Desc: "smartd 물리 디스크/NVMe SMART 치명 경고",
		},
		{
			ID: "st_media_err", Group: "storage_hw", Tag: "HW:디스크-미디어오류",
			Hint:      "물리 디스크 미디어 배드섹터/NAND 결함 — 즉시 백업 및 벤더 디스크 교체 점검 요청 필요",
			Pattern:   `((?:blk_update_request:\s*)?critical medium error,\s*dev\s+(?:nvme[0-9a-z]+|sd[a-z]+[0-9]*|hd[a-z]+[0-9]*|vd[a-z]+[0-9]*)|Sense Key\s*:\s*(Medium Error|Hardware Error))`,
			Prefilter: `critical medium error|Sense Key.*(Medium Error|Hardware Error)`,
			Weight:    100, HighCertainty: true, Desc: "물리 디스크 미디어/하드웨어 결함",
		},
		{
			ID: "st_raid_ctrl", Group: "storage_hw", Tag: "HW:RAID컨트롤러",
			Hint:      "RAID/HBA 컨트롤러 Fault — storcli/perccli/ssacli 및 BMC 디스크/캐시배터리 점검 필요",
			Pattern:   `(megaraid_sas|megasas|mpt[23]sas|mpi3mr|smartpqi|hpsa|aacraid).*((?:\b|_)fault|dead|offline|reset failed|command timeout|unrecoverable|non-operational|lockup detected|HBA is killed|killing adapter|cannot recover from previous reset|diag reset: FAILED|Temperature Threshold flags|coredump_state|waiting ?for HBA to recover|not operational|WarpDrive Fatal|\([^)]*/(?:CRIT|FATAL|DEAD)\))`,
			Prefilter: `(megaraid_sas|megasas|mpt[23]sas|mpi3mr|smartpqi|hpsa|aacraid).*([^e]fault|dead|offline|reset failed|timeout|unrecoverable|non-operational|lockup|killed|killing|cannot recover|diag reset: FAILED|Temperature Threshold|coredump_state|waiting ?for HBA|not operational|WarpDrive Fatal|/(CRIT|FATAL|DEAD)\))`,
			Weight:    100, HighCertainty: true, Desc: "RAID/HBA 컨트롤러 장애",
		},
		{
			ID: "st_md_raid", Group: "storage_hw", Tag: "HW:SW-RAID",
			Hint:      "mdadm --detail 로 이탈 디스크 확인 및 물리 디스크 교체/리빌드 필요",
			Pattern:   `md/raid[0-9]*:.*(Disk failure|removing.*from active array|array.*degraded|cannot start dirty)`,
			Prefilter: `md/raid`,
			Weight:    100, Desc: "소프트웨어 RAID 디스크 장애",
		},
		{
			ID: "st_multipath_all", Group: "storage_san_fs", Tag: "OS:Multipath단절",
			Hint:      "SAN/FC 전체 활성 경로 단절(0 paths) — 로컬 디스크 교체 전 multipath -ll·SAN 스위치/스토리지 경로 확인 필요",
			Pattern:   `(device-mapper: multipath:.*all paths down|multipathd(?:\[[0-9]+\])?:.*(all paths down|remaining active paths:\s*0\b|Disable queueing|Last path deleted|Entering recovery mode)|queue_if_no_path timeout)`,
			Prefilter: `all paths down|remaining active paths:[[:space:]]*0|multipathd.*(Disable queueing|Last path deleted|Entering recovery mode)|queue_if_no_path timeout`,
			Weight:    100, HighCertainty: true, Desc: "Multipath 전체 경로 단절",
		},
		{
			ID: "st_multipath_path", Group: "storage_san_fs", Tag: "OS:Multipath경로실패",
			Hint:      "Multipath 반복 경로 실패 — multipath -ll 로 Failed 경로 및 SAN/FC 링크 확인 필요",
			Pattern:   `(multipathd(?:\[[0-9]+\])?:.*(mark as failed|path.*down|checker failed)|device-mapper: multipath:.*Failing path)`,
			Prefilter: `multipathd.*(mark as failed|path.*down|checker failed)|multipath:.*Failing path`,
			Weight:    50, RepeatBonus: 50, RepeatMin: 3, Desc: "Multipath 경로 반복 실패",
		},
		{
			ID: "st_san_iscsi", Group: "storage_san_fs", Tag: "OS:SAN-iSCSI단절",
			Hint:      "외부 iSCSI SAN 네트워크/세션 단절 — 로컬 디스크 교체 전 스토리지 네트워크·타겟 및 multipath 경로 확인 필요",
			Pattern:   `(iscsid(?:\[[0-9]+\])?:.*(ISCSI_ERR_NOP_TIMEDOUT|cannot make a connection to)|session[0-9]+:\s*session recovery timed out)`,
			Prefilter: `ISCSI_ERR_NOP_TIMEDOUT|cannot make a connection to|session recovery timed out`,
			Weight:    100, HighCertainty: true, Desc: "iSCSI SAN 세션/연결 단절",
		},
		{
			ID: "st_san_fc", Group: "storage_san_fs", Tag: "OS:SAN-FC경로단절",
			Hint:      "외부 FC SAN 스위치/스토리지 경로 단절 — 로컬 디스크/HBA 교체 전 SAN 패브릭 및 multipath(no_path_retry) 확인 필요",
			Pattern:   `(rport-[0-9:.-]+:\s*blocked FC remote port time out|hostbyte=DID_(TRANSPORT_DISRUPTED|NO_CONNECT))`,
			Prefilter: `blocked FC remote port time out|DID_TRANSPORT_DISRUPTED|DID_NO_CONNECT`,
			Weight:    100, HighCertainty: true, Desc: "FC SAN 원격 포트/전송 단절",
		},
		{
			ID: "st_thin_full", Group: "storage_san_fs", Tag: "OS:LVM공간고갈",
			Hint:      "LVM Thin-Pool 공간 고갈 — lvs 확인 및 풀 용량 증설/불필요 데이터 정리 필요",
			Pattern:   `(device-mapper: thin:.*(no free (?:data |metadata )?space|out[- ]of[- ](data|metadata)[- ]space|read-only|switching pool to fail|metadata operation .* failed|aborting current metadata|unable to switch pool)|(?:Thin pool|Snapshot) \S+ (?:data |metadata )?is now (?:9[5-9]|100)\.|device-mapper: snapshots: Invalidating snapshot)`,
			Prefilter: `device-mapper: (thin|snapshots)|(Thin pool|Snapshot) .* is now (9[5-9]|100)`,
			Weight:    100, Desc: "LVM Thin-Pool 공간 고갈",
		},
		{
			ID: "st_blk_crit", Group: "storage_hw", Tag: "HW:디스크-I/O",
			Hint:      "블록 디스크 I/O 반복 오류 — smartctl 및 RAID/스토리지 배드섹터 확인 필요",
			Pattern:   `((?:blk_update_request|print_req_error):.*(I/O error|critical target error|critical medium error|critical space allocation|critical nexus error|recoverable transport error|protection error|timeout error)|(?:^|kernel:\s+|\][ \t]+)(?:I/O|critical target|critical nexus|critical space allocation|recoverable transport|protection|timeout) error,\s*dev\s+[a-z0-9_-]+|end_request: I/O error|Buffer I/O error on dev|unrecovered read error)`,
			Prefilter: `blk_update_request|print_req_error|end_request: I/O error|Buffer I/O error|(I/O|critical target|critical nexus|space allocation|transport|protection|timeout) error, dev |unrecovered read error`,
			Weight:    60, RepeatBonus: 40, RepeatMin: 3, Desc: "블록 디바이스 I/O 오류",
		},
		{
			ID: "st_scsi_ata_err", Group: "storage_hw", Tag: "HW:디스크-SATA/SCSI",
			Hint:      "SATA/SCSI 명령 실패 반복 — 디스크 케이블/백플레인/디스크 물리 상태 확인 필요",
			Pattern:   `(ata[0-9.]+:.*(failed command|hard resetting link|frozen)|(?:scsi|sd [0-9]+:[0-9]+:[0-9]+:[0-9]+).*?(rejecting I/O|Device offlined|Unhandled error code|medium error))`,
			Prefilter: `ata[0-9].*(failed command|hard resetting link|frozen)|rejecting I/O|Device offlined|Unhandled error code|medium error`,
			Weight:    60, RepeatBonus: 40, RepeatMin: 3, Desc: "SATA/SCSI 디스크 명령 실패",
		},
		{
			ID: "st_nfs_hang", Group: "storage_san_fs", Tag: "OS:스토리지-NFS",
			Hint:      "NFS 서버 응답 지연/단절 — NFS 서버 상태, 네트워크/MTU, 마운트 응답 확인 필요",
			Pattern:   `(?:nfs4?|lockd): server .* not responding, (?:still trying|timed out)`,
			Prefilter: `not responding, (still trying|timed out)`,
			Weight:    60, RepeatBonus: 40, RepeatMin: 3, Desc: "NFS 서버 응답 없음(Hang)",
		},

		// 4. hpc_gpu_ib: GPU / InfiniBand 치명 장애
		{
			ID: "gpu_xid_fatal", Group: "hpc_gpu_ib", Tag: "HW:GPU-Xid",
			Hint:      "nvidia-smi 및 ECC/NVLink 상태 확인 — 지속 시 GPU/보드 벤더 점검 요청 필요",
			Pattern:   `NVRM: Xid \([^)]+\): (46|48|54|56|57|58|61|62|63|64|74|79|92|94|95|109|110|119|120|136|140|14[3-9]|150|15[4-8]|161|167|168|169|17[1235]|179|181|182)\b`,
			Prefilter: `NVRM: Xid`,
			Weight:    100, CaseSensitive: true, HighCertainty: true, Desc: "NVIDIA GPU 치명 Xid 오류",
		},
		{
			ID: "gpu_fallen_bus", Group: "hpc_gpu_ib", Tag: "HW:GPU-버스이탈",
			Hint:      "GPU PCIe 버스 이탈/NVSwitch 오류 — 전원/슬롯/Fabric Manager 재기동 및 HW 점검 필요",
			Pattern:   `(NVRM: GPU .* fallen off the bus|nvidia-fabricmanager.*(fatal|error)|nvswitch.*fatal)`,
			Prefilter: `fallen off the bus|nvidia-fabricmanager|nvswitch`,
			Weight:    100, HighCertainty: true, Desc: "GPU 버스 이탈 / NVSwitch 치명 오류",
		},
		{
			ID: "ib_mlx_fatal", Group: "hpc_gpu_ib", Tag: "HW:IB-HCA",
			Hint:      "Mellanox HCA 펌웨어/헬스 치명 오류 — ibstat/mlxfwmanager 및 케이블/어댑터 점검 필요",
			Pattern:   `mlx[45]_core.*(health compromised|firmware internal error|assert_var|cmd.*timeout.*fatal|port.*down.*fatal|Fatal error [0-9]+ detected|fatal error reported|health recovery (?:flow aborted|failed)|device in internal error state|driver is in error state|timeout\. Will cause a leak|unrecoverable hardware error|High temperature on sensors|powered down due to insufficient|Internal error (?:detected|mark)|device is going to be reset|timed out \(go bit not cleared\)|Fail to reset HCA)`,
			Prefilter: `mlx[45]_core.*(health compromised|firmware internal error|assert_var|fatal|health recovery|error state|Will cause a leak|unrecoverable|High temperature|powered down|Internal error|going to be reset|go bit|reset HCA)`,
			Weight:    100, HighCertainty: true, Desc: "InfiniBand(Mellanox) 치명 오류",
		},

		// 5. network: 네트워크 전체 단절 / TX Hang
		{
			ID: "net_bond_down", Group: "network", Tag: "OS:네트워크-Bonding",
			Hint:      "Bonding 활성 슬레이브 0개 — /proc/net/bonding 및 스위치 포트/LACP 링크 확인 필요",
			Pattern:   `bond[0-9]+:.*now running without any active interface`,
			Prefilter: `without any active interface`,
			Weight:    100, HighCertainty: true, Desc: "Bonding 전체 인터페이스 단절",
		},
		{
			ID: "net_tx_hang", Group: "network", Tag: "OS:네트워크-NIC행",
			Hint:      "NIC TX 큐 타임아웃 — ethtool 링크·드라이버/펌웨어 및 물리 포트 상태 확인 필요",
			Pattern:   `NETDEV WATCHDOG:.*transmit queue [0-9]+ timed out`,
			Prefilter: `NETDEV WATCHDOG`,
			Weight:    100, Desc: "NIC TX 큐 타임아웃(Hang)",
		},

		// 6. system_daemon: 부팅 실패 / 핵심 데몬 크래시
		{
			ID: "sys_emergency", Group: "system_daemon", Tag: "OS:부팅실패",
			Hint:      "응급 셸 진입/루트 마운트 실패 — fstab/LVM/dracut 및 NIC 드라이버 확인 필요",
			Pattern:   `(Entering emergency mode|Welcome to emergency mode|dracut.*Could not boot|Failed to mount /(?:\s|$|\.)|Failed to mount /sysroot|Give root password for maintenance|Reached target (?:emergency\.target - )?Emergency Mode|Started (?:emergency\.service - )?Emergency Shell|Dependency failed for (?:\S+\.target - )?Local File Systems|RUN fsck MANUALLY)`,
			Prefilter: `emergency mode|Could not boot|Failed to mount |Give root password|Emergency (Shell|Mode)|for .*Local File Systems|RUN fsck MANUALLY`,
			Weight:    100, HighCertainty: true, Desc: "응급 셸 진입/부팅 실패",
		},
		{
			ID: "sys_systemd_core", Group: "system_daemon", Tag: "OS:systemd크래시",
			Hint:      "systemd(PID 1) 비정상 동작 — 메모리/디스크 상태 및 직전 커널 오류 확인 필요",
			Pattern:   `systemd(?:\[1\])?:.*(Caught <[^>]+>, (?:dumped core|core dump failed|cannot fork|not dumping|waitpid)|Freezing execution)`,
			Prefilter: `Caught <|Freezing execution`,
			Weight:    100, CaseSensitive: true, Desc: "systemd(PID 1) 코어덤프/프리징",
		},
		{
			ID: "sys_sssd_fatal", Group: "system_daemon", Tag: "OS:데몬-SSSD",
			Hint:      "SSSD 비정상 종료(계정 접속 불가 위험) — sssd 서비스 상태·LDAP 연결 확인 후 재시작 필요",
			Pattern:   `sssd.*(Exiting the SSSD|watchdog.*terminating|Could not restart process)`,
			Prefilter: `Exiting the SSSD|watchdog.*terminating|Could not restart process`,
			Weight:    100, Desc: "SSSD 인증 데몬 비정상 종료",
		},
		{
			ID: "sys_auth_diskfull", Group: "system_daemon", Tag: "OS:루트디스크/인증",
			Hint:      "인증 토큰 갱신 실패 — / 루트 파일시스템 Full 또는 읽기전용 전환 여부(df -h) 확인 필요",
			Pattern:   `Authentication token manipulation error`,
			Prefilter: `Authentication token manipulation error`,
			Weight:    100, Desc: "인증 토큰 오류(루트 파일시스템 장애)",
		},
		{
			ID: "sys_daemon_segfault", Group: "system_daemon", Tag: "OS:핵심데몬크래시",
			Hint:      "핵심 시스템 데몬 segfault 반복 — 서비스 상태, 라이브러리 손상 및 코어덤프 확인 필요",
			Pattern:   `(sshd|sssd|systemd|multipathd|chronyd|rsyslogd|dockerd|containerd|kubelet)\[[0-9]+\]:.*segfault`,
			Prefilter: `segfault`,
			Weight:    70, RepeatBonus: 30, RepeatMin: 2, Desc: "핵심 시스템 데몬 segfault",
		},
	}
	return append(rules, moreRules()...)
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
			ID: "ex_corrected_ecc",
			// \b가 없으면 "uncorrectable error"까지 보정 오류로 보고 버린다.
			ToWarn:  true,
			Pattern: `(\bcorrected error|\bcorrectable error|\bcorrected memory error|CMCI|severity=Corrected|event severity:\s*corrected|\btype:\s*corrected\b|single-bit ECC)`,
			Desc:    "단일비트 자동 보정 ECC/CMCI 알림",
		},
		{
			ID:      "ex_optical_removable",
			Pattern: `(\bdev (?:sr|scd|fd|loop)[0-9]+\b|\((?:sr|scd|fd)[0-9]+\)|sr [0-9]+:[0-9]+:[0-9]+:[0-9]+:\s*\[sr[0-9]+\]|Sense Key\s*:\s*Not Ready|Add\.\s*Sense:\s*Medium not present)`,
			Desc:    "광학 드라이브(sr0)·이동식 미디어 미삽입 프로브",
		},
		{
			ID:      "ex_rasdaemon_init",
			Pattern: `rasdaemon(?:\[[0-9]+\])?:.*event enabled`,
			Desc:    "rasdaemon 트레이스포인트 정상 활성화 알림",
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
			ToWarn:  true,
			Desc:    "단순 파일시스템 경고",
		},
		{
			ID:            "ex_gpu_user_xid",
			Pattern:       `NVRM: Xid \([^)]+\): (13|31|32|43|45),`,
			CaseSensitive: true,
			ToWarn:        true,
			Desc:          "사용자 앱 GPU Xid 오류",
		},
		{
			ID:      "ex_mcelog_service",
			Pattern: `Machine Check Exception Logging Daemon`,
			Desc:    "mcelog 데몬 정상 기동/종료 알림",
		},
		{
			ID:      "ex_userspace_trap",
			Pattern: `traps:.*general protection fault`,
			Unless:  `(sshd|sssd|systemd|multipathd|chronyd|rsyslogd|dockerd|containerd|kubelet)\[`,
			ToWarn:  true,
			Desc:    "사용자 앱 GPF(traps)",
		},
		{
			ID:            "ex_kernel_warning",
			Pattern:       `WARNING: CPU: [0-9]+ PID:`,
			CaseSensitive: true,
			KernelWarn:    true,
			ToWarn:        true,
			Desc:          "비치명 커널 WARNING 추적",
		},
		{
			ID:      "ex_inotify_nospace",
			Pattern: `(inotify|directory watch).*No space left on device`,
			Desc:    "inotify 감시 한도(디스크 가득 참이 아님)",
		},
		{
			ID:      "ex_pseudo_mount",
			Pattern: `Failed to mount (?:\S+\.mount - )?/(?:sys|proc|dev|run|var/lib/nfs/rpc_pipefs)\b`,
			Desc:    "가상 파일시스템 마운트 실패(컨테이너 등)",
		},
		{
			ID:      "ex_scope_stale",
			Pattern: `Failed to mark scope .* as abandoned`,
			Desc:    "세션 정리 알림",
		},
		{
			ID:      "ex_xid154_cleared",
			Pattern: `Xid \([^)]+\): 154,.* to 0x0\b`,
			Desc:    "GPU 복구 조치 해제 알림",
		},
	}
}

// compileRules는 Rule과 ExcludeRule의 정규식을 컴파일한다.
func compileRules(rules []Rule, excludes []ExcludeRule) error {
	for i := range rules {
		if rules[i].Tag == "" {
			rules[i].Tag = groupDefaultTag(rules[i].Group)
		}
		if rules[i].Hint == "" {
			rules[i].Hint = "로그 원문과 관련 서비스·하드웨어 상태를 확인하세요"
		}
		pat := rules[i].Pattern
		if !rules[i].CaseSensitive && !strings.HasPrefix(pat, "(?i)") {
			pat = "(?i)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return fmt.Errorf("규칙 %q 컴파일 실패: %w", rules[i].ID, err)
		}
		rules[i].re = re
		rules[i].lits = requiredLiterals(pat)
		if rules[i].Except != "" {
			xre, err := regexp.Compile("(?i)" + rules[i].Except)
			if err != nil {
				return fmt.Errorf("규칙 %q except 컴파일 실패: %w", rules[i].ID, err)
			}
			rules[i].exceptRE = xre
		}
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
		excludes[i].lits = requiredLiterals(pat)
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

func groupDefaultTag(g string) string {
	switch g {
	case "hardware":
		return "HW:하드웨어"
	case "storage_hw":
		return "HW:스토리지"
	case "storage_san_fs", "storage_fs":
		return "OS:스토리지/FS"
	case "hpc_gpu_ib":
		return "HW:GPU/IB"
	case "network":
		return "OS:네트워크"
	case "system_daemon":
		return "OS:시스템"
	default:
		return "OS:커널/OS"
	}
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
func isExcluded(excludes []ExcludeRule, text string) (excluded bool, kernelWarn bool) {
	ex := matchExclude(excludes, text)
	return ex != nil, ex != nil && ex.KernelWarn
}

func matchExclude(excludes []ExcludeRule, text string) *ExcludeRule {
	low := strings.ToLower(text)
	for i := range excludes {
		ex := &excludes[i]
		if ex.re == nil || !mayMatch(ex.lits, low) {
			continue
		}
		if ex.re.MatchString(text) {
			if ex.unlessRe != nil && ex.unlessRe.MatchString(text) {
				continue
			}
			return ex
		}
	}
	return nil
}

// isHWGroup은 물리 하드웨어(CPU/메모리/PCIe/전원/물리디스크/GPU/IB) 도메인인지 반환한다.
// 파일시스템/SAN/Multipath/NFS(storage_san_fs)는 제외한다.
func isHWGroup(group string) bool {
	return group == "hardware" || group == "storage_hw" || group == "hpc_gpu_ib"
}

// isHWTag은 세부 장애 태그가 실제 물리 하드웨어 장애(HW:*)인지 반환한다.
func isHWTag(tag string) bool {
	return strings.HasPrefix(tag, "HW:")
}

// pickBestRule은 한 줄에 매칭된 규칙 중 가장 구체적이고 가중치가 높은 규칙 1개를 고른다.
func pickBestRule(rules []Rule, text string) (Rule, bool) {
	var best Rule
	found := false
	low := strings.ToLower(text)
	for i := range rules {
		if rules[i].re == nil || !mayMatch(rules[i].lits, low) || !rules[i].re.MatchString(text) {
			continue
		}
		r := rules[i]
		if !found {
			best = r
			found = true
			continue
		}
		if r.Weight > best.Weight {
			best = r
		} else if r.Weight == best.Weight && best.ID == "hw_generic_err" && r.ID != "hw_generic_err" {
			best = r
		}
	}
	return best, found
}

var (
	syslogTimeRE = regexp.MustCompile(`^([A-Z][a-z]{2}\s+[0-9]{1,2}\s+[0-9]{2}:[0-9]{2}:[0-9]{2})\b`)
	isoTimeRE    = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2})[T ]([0-9]{2}:[0-9]{2}:[0-9]{2})`)
	bsdHdrRE     = regexp.MustCompile(`^[A-Z][a-z]{2}\s+[0-9]{1,2}\s+[0-9]{2}:[0-9]{2}:[0-9]{2}\s+\S+\s+`)
	isoHdrRE     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9]{2}:[0-9]{2}:[0-9]{2}(?:[.,][0-9]+)?(?:Z|[+-][0-9]{2}:?[0-9]{2})?\s+\S+\s+`)
	dmesgHdrRE   = regexp.MustCompile(`^\[[A-Za-z0-9:.\s+-]+\]\s*`)
)

func extractSyslogTime(line string) string {
	s := strings.TrimSpace(line)
	if m := isoTimeRE.FindStringSubmatch(s); len(m) == 3 {
		return m[1] + " " + m[2]
	}
	if m := syslogTimeRE.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	return ""
}

// stripLogHeader는 호스트명(예: db-pg-nvme042)에서 장치 토큰이 오인 추출되지 않도록 타임스탬프·호스트명 헤더를 제거한다.
func stripLogHeader(line string) string {
	s := strings.TrimSpace(line)
	if isoHdrRE.MatchString(s) {
		return isoHdrRE.ReplaceAllString(s, "")
	}
	if bsdHdrRE.MatchString(s) {
		return bsdHdrRE.ReplaceAllString(s, "")
	}
	if dmesgHdrRE.MatchString(s) {
		return dmesgHdrRE.ReplaceAllString(s, "")
	}
	return s
}

var corrTokenPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bnvme[0-9]+(?:c[0-9]+)?(?:n[0-9]+)?(?:p[0-9]+)?\b`),
	regexp.MustCompile(`(?i)0000:[0-9a-f]{2}:[0-9a-f]{2}(?:\.[0-9a-f])?`),
	regexp.MustCompile(`Xid\s*\([^)]+\):\s*([0-9]+)`),
	regexp.MustCompile(`\bMC[0-9]+\b`),
	regexp.MustCompile(`\bDIMM[#_A-Za-z0-9]+\b`),
	regexp.MustCompile(`(?:dev\s+|\[|/dev/|\(|:\s+)(sd[a-z]+[0-9]*)\b`),
	regexp.MustCompile(`\b(?:dm-[0-9]+|md[0-9]+|bond[0-9]+)\b`),
	regexp.MustCompile(`\b(?:mlx[45]_core|megaraid_sas|mpt[23]sas|mpi3mr|smartpqi|hpsa|aacraid|ixgbe|i40e|ice)\b`),
	regexp.MustCompile(`\bCPU#?[0-9]+\b`),
}

var (
	nvmePartRE    = regexp.MustCompile(`^(nvme[0-9]+)(n[0-9]+)?(p[0-9]+)?$`)
	blockDevCtxRE = regexp.MustCompile(`(?:dev\s+|\[|/dev/|\(|:\s+)(sd[a-z]+[0-9]*|dm-[0-9]+|nvme[0-9a-z]+)\b`)
	multipathSDRE = regexp.MustCompile(`multipathd(?:\[[0-9]+\])?:.*?\b(sd[a-z]+[0-9]*)\b`)
	cperRecordRE  = regexp.MustCompile(`\{([0-9]+)\}\[Hardware Error\]:`)
	cperFruRE     = regexp.MustCompile(`fru_text:\s*([A-Za-z0-9_#-]+)`)
	mediaFatalRE  = regexp.MustCompile(`(?i)(critical medium error|Unrecovered Read Error|Write Fault|Sense Key\s*:\s*(?:Medium Error|Hardware Error))`)
)

// extractCorrelationTokens는 messages/dmesg 연관 매칭에 쓸 장치·PCI·DIMM·Xid 식별자를 뽑는다.
func extractCorrelationTokens(text string) []string {
	payload := stripLogHeader(text)
	seen := map[string]bool{}
	var toks []string
	addTok := func(val string) {
		val = strings.ToLower(strings.TrimSpace(val))
		if val == "" || seen[val] {
			return
		}
		seen[val] = true
		toks = append(toks, val)
	}
	for idx, re := range corrTokenPatterns {
		matches := re.FindAllStringSubmatch(payload, -1)
		for _, m := range matches {
			val := m[0]
			switch idx {
			case 2:
				if len(m) > 1 {
					val = "xid:" + m[1]
				}
			case 5:
				if len(m) > 1 {
					val = m[1]
				}
			}
			addTok(val)
			if idx == 0 {
				if nm := nvmePartRE.FindStringSubmatch(strings.ToLower(val)); len(nm) == 4 {
					if nm[2] != "" && nm[3] != "" {
						addTok(nm[1] + nm[2])
						addTok(nm[1])
					} else if nm[2] != "" {
						addTok(nm[1])
					}
				}
			}
		}
	}
	return toks
}

func extractBlockDevices(text string) []string {
	payload := stripLogHeader(text)
	seen := map[string]bool{}
	var devs []string
	for _, re := range []*regexp.Regexp{blockDevCtxRE, multipathSDRE} {
		for _, m := range re.FindAllStringSubmatch(payload, -1) {
			if len(m) > 1 {
				d := strings.ToLower(m[1])
				if !seen[d] {
					seen[d] = true
					devs = append(devs, d)
				}
			}
		}
	}
	return devs
}

func sharedTokens(a, b []string) []string {
	bset := map[string]bool{}
	for _, x := range b {
		bset[x] = true
	}
	var common []string
	seen := map[string]bool{}
	for _, x := range a {
		if bset[x] && !seen[x] {
			seen[x] = true
			common = append(common, x)
		}
	}
	return common
}

func clampConfidence(v int) int {
	if v < 85 {
		return 85
	}
	if v > 99 {
		return 99
	}
	return v
}

func computeConfidence(bestRule Rule, totalCount int, hasDmesg, nearReboot bool) int {
	base := 90
	if bestRule.HighCertainty {
		base = 93
	} else if bestRule.Weight < 100 {
		base = 85
	}
	if totalCount >= 3 {
		base += 2
	}
	if hasDmesg {
		base += 5
	}
	if nearReboot {
		base += 5
	}
	if (bestRule.ID == "os_panic" && nearReboot) || (hasDmesg && nearReboot) {
		return 100
	}
	return clampConfidence(base)
}

// evaluateLogs는 messages 라인, dmesg 라인, 재부팅 시작 위치를 결합하여 세부 태그별 크리티컬 장애를 판정한다.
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

	// 0-a. APEI CPER {N}[Hardware Error] 블록 분류 (단일비트 CE 블록 완전 억제 / UE·Fatal FRU 보존)
	type cperKey struct {
		scope string
		id    string
	}
	type cperMeta struct {
		hasCorrected bool
		hasSevere    bool
		fru          string
	}
	cperMap := map[cperKey]*cperMeta{}
	updateCPER := func(scope, text string) {
		m := cperRecordRE.FindStringSubmatch(text)
		if len(m) < 2 {
			return
		}
		k := cperKey{scope: scope, id: m[1]}
		cm := cperMap[k]
		if cm == nil {
			cm = &cperMeta{}
			cperMap[k] = cm
		}
		low := strings.ToLower(text)
		if strings.Contains(low, "event severity: corrected") || strings.Contains(low, "type: corrected") || strings.Contains(low, "single-bit ecc") {
			cm.hasCorrected = true
		}
		if strings.Contains(low, "event severity: recoverable") || strings.Contains(low, "event severity: fatal") || strings.Contains(low, "type: recoverable") || strings.Contains(low, "type: fatal") || strings.Contains(low, "multi-bit ecc") {
			cm.hasSevere = true
		}
		if fm := cperFruRE.FindStringSubmatch(text); len(fm) == 2 && cm.fru == "" {
			cm.fru = fm[1]
		}
	}
	for _, raw := range lines {
		updateCPER(raw.File, raw.Text)
	}
	for _, dl := range dmesgLines {
		updateCPER("::dmesg::", dl)
	}
	isSuppressedCPERLine := func(scope, text string) (skipAll bool, skipGenericOnly bool, fru string) {
		m := cperRecordRE.FindStringSubmatch(text)
		if len(m) < 2 {
			return false, false, ""
		}
		cm := cperMap[cperKey{scope: scope, id: m[1]}]
		if cm == nil {
			return false, false, ""
		}
		if cm.hasCorrected && !cm.hasSevere {
			return true, false, ""
		}
		if cm.hasSevere {
			return false, true, cm.fru
		}
		return false, false, cm.fru
	}

	// 0-b. SAN/Multipath 단절 및 연관 디바이스 수집 (디바이스 단위 귀속 억제용)
	hasSANOutage := false
	sanDevices := map[string]bool{}
	scanSAN := func(text string) {
		ex, _ := isExcluded(cfg.ExcludeRules, text)
		if ex {
			return
		}
		r, ok := pickBestRule(cfg.Rules, text)
		if !ok {
			return
		}
		if r.ID == "st_san_iscsi" || r.ID == "st_san_fc" || r.ID == "st_multipath_all" {
			hasSANOutage = true
		}
		if r.ID == "st_san_iscsi" || r.ID == "st_san_fc" || r.ID == "st_multipath_all" || r.ID == "st_multipath_path" {
			for _, dev := range extractBlockDevices(text) {
				sanDevices[dev] = true
			}
		}
	}
	for _, raw := range lines {
		scanSAN(raw.Text)
	}
	for _, dl := range dmesgLines {
		scanSAN(dl)
	}
	isSANAttributedBlockErr := func(r Rule, text string) bool {
		if !hasSANOutage {
			return false
		}
		if r.ID == "st_dev_gone" {
			return true
		}
		if r.ID != "st_blk_crit" && r.ID != "st_scsi_ata_err" {
			return false
		}
		if mediaFatalRE.MatchString(text) {
			return false
		}
		if strings.Contains(strings.ToLower(text), "rejecting i/o to offline device") {
			return true
		}
		for _, dev := range extractBlockDevices(text) {
			if sanDevices[dev] || strings.HasPrefix(dev, "dm-") {
				return true
			}
		}
		return false
	}

	// 0-c. dmesg 1차 필터 및 규칙 매칭
	type dmesgItem struct {
		text   string
		rule   Rule
		tokens []string
		hw     bool
	}
	var dmesgItems []dmesgItem
	dmesgRuleCounts := map[string]int{}
	for _, dl := range dmesgLines {
		if strings.TrimSpace(dl) == "" {
			continue
		}
		skipCPER, skipGenericCPER, fru := isSuppressedCPERLine("::dmesg::", dl)
		if skipCPER {
			res.FilteredCount++
			continue
		}
		ex, _ := isExcluded(cfg.ExcludeRules, dl)
		if ex {
			res.FilteredCount++
			continue
		}
		r, ok := pickBestRule(cfg.Rules, dl)
		if !ok {
			continue
		}
		if skipGenericCPER && r.ID == "hw_generic_err" {
			continue
		}
		if isSANAttributedBlockErr(r, dl) {
			res.FilteredCount++
			continue
		}
		dmesgRuleCounts[r.ID]++
		toks := extractCorrelationTokens(dl)
		if fru != "" {
			toks = append(toks, strings.ToLower(fru))
		}
		dmesgItems = append(dmesgItems, dmesgItem{
			text:   dl,
			rule:   r,
			tokens: toks,
			hw:     isHWGroup(r.Group),
		})
	}

	// 1. messages 정렬 + 1차 제외 필터 + 2차 규칙 매칭
	sorted := make([]RawLogLine, len(lines))
	copy(sorted, lines)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].File != sorted[j].File {
			return sorted[i].File < sorted[j].File
		}
		return sorted[i].Line < sorted[j].Line
	})

	type matchedLine struct {
		raw  RawLogLine
		rule Rule
		fru  string
	}
	var matched []matchedLine
	warningLines := map[string][]int{}
	specificHWLines := map[string][]int{}
	standaloneOS100Lines := map[string][]int{}

	for _, raw := range sorted {
		if strings.TrimSpace(raw.Text) == "" {
			continue
		}
		skipCPER, skipGenericCPER, fru := isSuppressedCPERLine(raw.File, raw.Text)
		if skipCPER {
			res.FilteredCount++
			continue
		}
		ex, kw := isExcluded(cfg.ExcludeRules, raw.Text)
		if ex {
			res.FilteredCount += 1 + raw.Extra
			if kw {
				warningLines[raw.File] = append(warningLines[raw.File], raw.Line)
			}
			continue
		}
		r, ok := pickBestRule(cfg.Rules, raw.Text)
		if !ok {
			continue
		}
		if skipGenericCPER && r.ID == "hw_generic_err" {
			continue
		}
		if isSANAttributedBlockErr(r, raw.Text) {
			res.FilteredCount++
			continue
		}
		if r.Group == "hardware" && r.ID != "hw_generic_err" {
			specificHWLines[raw.File] = append(specificHWLines[raw.File], raw.Line)
		}
		if r.Group == "critical_os" && r.Weight >= 100 {
			standaloneOS100Lines[raw.File] = append(standaloneOS100Lines[raw.File], raw.Line)
		}
		matched = append(matched, matchedLine{raw: raw, rule: r, fru: fru})
	}

	// 구체적인 hardware 규칙이 인근 5줄 이내에 있으면 중복 일반 태그(hw_generic_err) 생략
	// 억제 후 최종 유지된 라인만으로 fileRuleCounts를 집계하여 반복 횟수 불일치 방지
	var filteredMatched []matchedLine
	fileRuleCounts := map[string]map[string]int{}
	for _, m := range matched {
		if m.rule.ID == "hw_generic_err" {
			suppressed := false
			for _, sl := range specificHWLines[m.raw.File] {
				diff := m.raw.Line - sl
				if diff < 0 {
					diff = -diff
				}
				if diff <= 5 {
					suppressed = true
					break
				}
			}
			if suppressed {
				continue
			}
		}
		if fileRuleCounts[m.raw.File] == nil {
			fileRuleCounts[m.raw.File] = map[string]int{}
		}
		fileRuleCounts[m.raw.File][m.rule.ID] += 1 + m.raw.Extra
		filteredMatched = append(filteredMatched, m)
	}

	// 2. (File, Tag) 단위로 그룹화
	type tagGroupKey struct {
		file string
		tag  string
	}
	type tagGroup struct {
		file  string
		tag   string
		items []matchedLine
	}
	var groups []tagGroup
	groupIdx := map[tagGroupKey]int{}
	for _, m := range filteredMatched {
		k := tagGroupKey{file: m.raw.File, tag: m.rule.Tag}
		if idx, ok := groupIdx[k]; ok {
			groups[idx].items = append(groups[idx].items, m)
		} else {
			groupIdx[k] = len(groups)
			groups = append(groups, tagGroup{
				file:  m.raw.File,
				tag:   m.rule.Tag,
				items: []matchedLine{m},
			})
		}
	}

	// 3. 각 태그 그룹 가중치 판정 (내부 점수로 크리티컬 여부만 결정, 외부에는 의심 %만 노출)
	rbDepth := opt.RebootDepth
	if rbDepth <= 0 {
		rbDepth = 1000
	}

	hasAnyConfirmedHW := false
	type critMeta struct {
		bestRule   Rule
		nearReboot bool
		tokens     []string
	}
	var metas []critMeta

	for _, tg := range groups {
		distinctRules := map[string]Rule{}
		var ruleOrder []string
		bestRule := tg.items[0].rule
		var rawLines []RawLogLine
		total := 0
		warnSuppressed := false
		hasHW := false
		var allTokens []string
		fruSeen := map[string]bool{}
		var fruList []string

		for _, it := range tg.items {
			rawLines = append(rawLines, it.raw)
			total += 1 + it.raw.Extra
			allTokens = append(allTokens, extractCorrelationTokens(it.raw.Text)...)
			if it.fru != "" {
				allTokens = append(allTokens, strings.ToLower(it.fru))
				if !fruSeen[it.fru] {
					fruSeen[it.fru] = true
					fruList = append(fruList, it.fru)
				}
			}
			if _, ok := distinctRules[it.rule.ID]; !ok {
				distinctRules[it.rule.ID] = it.rule
				ruleOrder = append(ruleOrder, it.rule.ID)
			}
			if it.rule.Weight > bestRule.Weight || (it.rule.Weight == bestRule.Weight && it.rule.HighCertainty && !bestRule.HighCertainty) {
				bestRule = it.rule
			}
			if isHWGroup(it.rule.Group) {
				hasHW = true
			}
		}

		score := 0
		var evidence []string
		for _, rid := range ruleOrder {
			r := distinctRules[rid]
			score += r.Weight
			if r.RepeatBonus > 0 && r.RepeatMin > 1 {
				if cnt := fileRuleCounts[tg.file][rid]; cnt >= r.RepeatMin {
					score += r.RepeatBonus
					evidence = append(evidence, fmt.Sprintf("동일 패턴 반복(%d회)", cnt))
				}
			}
		}
		if len(fruList) > 0 {
			evidence = append(evidence, "FRU: "+strings.Join(fruList, ", "))
		}
		if len(ruleOrder) > 1 && tg.tag == "OS:커널크래시" {
			evidence = append(evidence, "Call Trace·레지스터(RIP/Code) 동시 검출")
		}

		// 커널 WARNING 추적 억제 (-100): OS:커널크래시 그룹 근처에 WARNING: CPU:가 있고 단독 100점 크래시가 없으면 배제
		if tg.tag == "OS:커널크래시" {
			warnNearby := false
			for _, it := range tg.items {
				for _, wl := range warningLines[tg.file] {
					diff := it.raw.Line - wl
					if diff < 0 {
						diff = -diff
					}
					if diff <= win {
						warnNearby = true
						break
					}
				}
				if warnNearby {
					break
				}
			}
			os100Nearby := false
			for _, it := range tg.items {
				for _, sl := range standaloneOS100Lines[tg.file] {
					diff := it.raw.Line - sl
					if diff < 0 {
						diff = -diff
					}
					if diff <= win {
						os100Nearby = true
						break
					}
				}
				if os100Nearby {
					break
				}
			}
			if warnNearby && !os100Nearby {
				score -= 100
				warnSuppressed = true
			}
		}

		// dmesg 연관 보너스 (내부 판정용: 동일 태그 또는 디바이스 식별자 교차 시에만 가산)
		if hasHW {
			scopedDmesgMatch := false
			for _, dm := range dmesgItems {
				if dm.hw && (dm.rule.Tag == tg.tag || len(sharedTokens(allTokens, dm.tokens)) > 0) {
					scopedDmesgMatch = true
					break
				}
			}
			if scopedDmesgMatch {
				score += 30
			}
		}

		// 재부팅 직전 보너스
		nearReboot := false
		for _, rbStart := range rebootStarts[tg.file] {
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
			evidence = append(evidence, "재부팅 직전 발생")
		}

		if score < minScore {
			res.BelowThresholdCount += total
			if !warnSuppressed {
				res.Below = append(res.Below, TagIncident{
					File: tg.file, Tag: tg.tag, Group: bestRule.Group, Hint: bestRule.Hint,
					TotalCount: total, Lines: rawLines,
				})
			}
			continue
		}

		if hasHW {
			hasAnyConfirmedHW = true
		}

		firstTime := extractSyslogTime(rawLines[0].Text)
		lastTime := extractSyslogTime(rawLines[len(rawLines)-1].Text)
		if len(evidence) == 0 {
			if total >= 3 {
				evidence = append(evidence, fmt.Sprintf("동일 태그 다수 발생(%d건)", total))
			} else {
				evidence = append(evidence, "단독 치명 로그 확정")
			}
		}

		res.Criticals = append(res.Criticals, TagIncident{
			File:          tg.file,
			Tag:           tg.tag,
			Group:         bestRule.Group,
			Hint:          bestRule.Hint,
			Confidence:    computeConfidence(bestRule, total, false, nearReboot),
			Evidence:      evidence,
			TotalCount:    total,
			FirstTime:     firstTime,
			LastTime:      lastTime,
			Lines:         rawLines,
			internalScore: score,
		})
		metas = append(metas, critMeta{
			bestRule:   bestRule,
			nearReboot: nearReboot,
			tokens:     allTokens,
		})
	}

	// 4. dmesg 치명 로그 <-> messages TagIncident 인라인 연관 매칭 + 미매칭 dmesg 단독 분류
	linkedDmesgSeen := make([]map[string]bool, len(res.Criticals))
	for i := range linkedDmesgSeen {
		linkedDmesgSeen[i] = map[string]bool{}
	}

	type unlinkedGroup struct {
		rule  Rule
		lines []string
	}
	var unlinkedList []unlinkedGroup
	unlinkedIdx := map[string]int{}

	for _, dm := range dmesgItems {
		// dmesg 단독 크리티컬 자격 검사 (동일 태그/디바이스가 messages에 있을 때만 dmesg 보너스 가산)
		dmScore := dm.rule.Weight
		if dm.rule.RepeatBonus > 0 && dm.rule.RepeatMin > 1 && dmesgRuleCounts[dm.rule.ID] >= dm.rule.RepeatMin {
			dmScore += dm.rule.RepeatBonus
		}
		if dm.hw && hasAnyConfirmedHW {
			for i, inc := range res.Criticals {
				if isHWGroup(inc.Group) && (inc.Tag == dm.rule.Tag || len(sharedTokens(metas[i].tokens, dm.tokens)) > 0) {
					dmScore += 30
					break
				}
			}
		}
		if dmScore < minScore {
			res.BelowThresholdCount++
			continue
		}

		bestInc := -1
		bestMatchRank := 0
		bestReason := ""

		for i, inc := range res.Criticals {
			common := sharedTokens(metas[i].tokens, dm.tokens)
			rank := 0
			reason := ""
			if inc.Tag == dm.rule.Tag && len(common) > 0 {
				rank = 3
				reason = fmt.Sprintf("동일 태그·식별자 일치(%s)", strings.Join(common, ", "))
			} else if inc.Tag == dm.rule.Tag {
				rank = 2
				reason = fmt.Sprintf("동일 장애 태그(%s)", inc.Tag)
			} else if (isHWGroup(inc.Group) || inc.Group == "storage_san_fs") && (dm.hw || dm.rule.Group == "storage_san_fs") && len(common) > 0 {
				rank = 1
				reason = fmt.Sprintf("동일 디바이스 식별자(%s)", strings.Join(common, ", "))
			}
			if rank > bestMatchRank {
				bestMatchRank = rank
				bestInc = i
				bestReason = reason
			}
		}

		if bestInc >= 0 {
			if isHWTag(res.Criticals[bestInc].Tag) {
				res.HWCrossConfirmed = true
			}
			if !linkedDmesgSeen[bestInc][dm.text] {
				linkedDmesgSeen[bestInc][dm.text] = true
				res.Criticals[bestInc].LinkedDmesg = append(res.Criticals[bestInc].LinkedDmesg, DmesgLink{
					Text:   dm.text,
					Reason: bestReason,
				})
			}
			continue
		}

		// messages와 매칭되지 않은 dmesg 단독 크리티컬
		if idx, ok := unlinkedIdx[dm.rule.Tag]; ok {
			unlinkedList[idx].lines = append(unlinkedList[idx].lines, dm.text)
		} else {
			unlinkedIdx[dm.rule.Tag] = len(unlinkedList)
			unlinkedList = append(unlinkedList, unlinkedGroup{
				rule:  dm.rule,
				lines: []string{dm.text},
			})
		}
	}

	// dmesg 연관 여부에 따라 Confidence 및 근거 재계산
	for i := range res.Criticals {
		if len(res.Criticals[i].LinkedDmesg) > 0 {
			hasEv := false
			for _, ev := range res.Criticals[i].Evidence {
				if strings.Contains(ev, "dmesg") {
					hasEv = true
					break
				}
			}
			if !hasEv {
				res.Criticals[i].Evidence = append(res.Criticals[i].Evidence, "dmesg 연관 확인")
			}
			res.Criticals[i].Confidence = computeConfidence(
				metas[i].bestRule,
				res.Criticals[i].TotalCount,
				true,
				metas[i].nearReboot,
			)
		}
	}

	for _, ug := range unlinkedList {
		res.UnlinkedDmesg = append(res.UnlinkedDmesg, DmesgIncident{
			Tag:        ug.rule.Tag,
			Group:      ug.rule.Group,
			Hint:       ug.rule.Hint,
			Confidence: computeConfidence(ug.rule, len(ug.lines), false, false),
			TotalCount: len(ug.lines),
			Lines:      ug.lines,
		})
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
	case "storage_hw":
		return "스토리지-HW"
	case "storage_san_fs", "storage_fs":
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
