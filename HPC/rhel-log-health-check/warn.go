package main

import (
	"regexp"
	"sort"
	"strings"
)

// 경고 단계: 크리티컬은 아니지만 알아 둘 이상 징후를 종류별 횟수로 보여 준다.
// 크리티컬 판정(rules.go)을 먼저 하고, 거기서 쓰이지 않은 줄만 여기서 본다.

// WarnIncident는 같은 태그로 묶인 경고다.
type WarnIncident struct {
	Tag       string
	Group     string
	Hint      string
	Count     int
	Keys      map[string]int // 장치·서비스별 횟수(규칙의 캡처 그룹)
	FirstTime string
	LastTime  string
	Last      RawLogLine
	FromDmesg bool // messages에는 없고 dmesg에만 있음
}

// defaultWarnRules는 위에서부터 먼저 맞는 규칙 하나를 쓴다. 캡처 그룹은 장치·서비스 이름이다.
// RepeatMin이 있으면 그 횟수 이상일 때만 보여 준다.
// miscDrivers는 서버 장애와 관계있는 커널 드라이버·계층 이름이다(앞부분만 맞으면 됨).
const miscDrivers = `mpt[23]sas|mpi3mr|mega|smartpqi|hpsa|aacraid|ahci|ata[0-9]|scsi|sd |sg |ses |nvme|qla2|qla4|lpfc|bnx|bfa|be2|fnic|iscsi|connection[0-9]|rport|device-mapper|dm-|md[:/0-9]|block |blk_|Buffer I/O|XFS|EXT[234]|JBD|BTRFS|FAT-fs|SQUASHFS|overlayfs|NFS|nfs|RPC|rpc|svc|FS-Cache|CIFS|libceph|ceph|Lustre|LNet|LDISKFS|beegfs|mlx|ib_|ibdev|infiniband|rdma|hfi1|opa_|irdma|nvidia|NVRM|nvswitch|i40e|iavf|ice |igb|igc|ixgbe|e1000|tg3|qed|cxgb|sfc |atlantic|ena |vmxnet3|bond|team|br[0-9]|EDAC|mce|GHES|ERST|BERT|pcieport|pciehp|pci |PCI|DMAR|AMD-Vi|iommu|ipmi|hpwdt|iTCO|swap|SLUB|Memory failure|kvm|vfio|vhost`

const miscWords = `\berrors?\b|\bfail(?:ed|ure|ures|ing|s)?\b|\bfatal\b|corrupt|tim(?:ed?|ing) ?out|\bhung\b|\bhang\b|unable to|could ?n.t |could not |abort|\boffline|\bdead\b|unrecover|incomplete|\blost\b|cannot (?:re-?enable|restart|start)|bad .*log record|out of (?:memory|range)`

// miscBenign은 멀쩡한 서버의 부팅·운영 중에도 흔히 찍히는 줄이다.
const miscBenign = `(?i)(?:error handler registered|error containment capab|Error recovery info|DCB init failed|DCB configuration failed|either miimon|error recovery (?:enabled|support)|errors?=|\berrors?[ :=]+0x?0*\b|\bno errors?\b|without errors?|\b0 errors?\b|Error Record Serialization|Errors collector|Direct firmware load|firmware: failed to load|module verification failed|cache data failed|No Caching mode|Assuming drive cache|_OSC|_DSM|BAR [0-9]+: |can't claim|fail_?over|error -517|EPROBE_DEFER|deferred probe|timeout set to|timeouts? ?(?:of|=|is|value)|\btimeout [0-9]+|not supported|unsupported|invalid parameter|sr[0-9]+|\bfd0\b|\bloop[0-9]+\b|ECC disabled|Fast Dial|max_?abort|soft lockup)`

func defaultWarnRules() []Rule {
	return []Rule{
		// 하드웨어
		{
			ID: "w_ce_storm", Group: "hardware", Tag: "HW:메모리-ECC(CE)폭주",
			Hint:      "보정 오류가 한계를 넘음 — 곧 비보정(UE)으로 번질 수 있어 DIMM 교체 검토",
			Pattern:   `(?:CMCI storm detected|\bcorrected .*(?:memory|cache) error.* exceed(?:ed)? threshold|Large number of corrected|Soft-offlining pfn|soft offline: 0x)`,
			Prefilter: `CMCI storm detected|corrected .*exceed(ed)? threshold|Large number of corrected|soft.offlin`,
		},
		{
			ID: "w_ce", Group: "hardware", Tag: "HW:메모리-ECC(CE)",
			Hint:      "보정된 메모리 오류 — 같은 DIMM에서 계속 늘면 교체 검토",
			Pattern:   `(?:EDAC.*\bCE\b.*? on (\S+)|mc_event:.*\bCorrected error.*? on (\S+)|EDAC.*\bCE\b|event severity:\s*corrected|\bCorrected error, no action required)`,
			Prefilter: `EDAC.* CE |mc_event:|event severity:|Corrected error, no action`,
		},
		{
			ID: "w_aer_corr", Group: "hardware", Tag: "HW:PCIe-AER(보정)",
			Hint:      "보정된 PCIe 오류 — 많으면 슬롯·라이저·케이블 접촉 확인",
			Pattern:   `AER: (?:Multiple )?Correct(?:ed|able) error (?:message )?received(?: from|:) (?:id=)?([0-9a-f:.]+)`,
			Prefilter: `AER: (Multiple )?Correct(ed|able) error`,
		},
		{
			ID: "w_pciehp", Group: "hardware", Tag: "HW:PCIe-슬롯링크",
			Hint:      "PCIe 슬롯 링크가 끊김 — 장치를 뺀 적이 없으면 GPU·NVMe 이탈 여부 확인",
			Pattern:   `pciehp.*Slot\(([^)]+)\): (?:Link Down|Card not present)\s*$`,
			Prefilter: `pciehp.*(Link Down|Card not present)`,
		},
		{
			ID: "w_nmi_unknown", Group: "hardware", Tag: "HW:NMI-원인미상",
			Hint:      "원인을 모르는 NMI — BMC/SEL 이벤트 확인",
			Pattern:   `NMI received for unknown reason`,
			Prefilter: `NMI received for unknown reason`,
		},
		{
			ID: "w_iommu_fault", Group: "hardware", Tag: "HW:IOMMU-접근오류",
			Hint:      "장치가 허용되지 않은 메모리에 접근 — 해당 PCIe 장치의 드라이버·펌웨어 확인",
			Pattern:   `(?:DMAR: \[.*Request device \[([^\]]+)\]|Event logged \[(?:IO_PAGE_FAULT|INVALID_DEVICE_REQUEST|ILLEGAL_DEV_TABLE_ENTRY)(?: device=([0-9a-f:.]+))?)`,
			Prefilter: `DMAR: \[.*Request device|Event logged \[(IO_PAGE_FAULT|INVALID_DEV|ILLEGAL_DEV)`,
		},
		{
			ID: "w_bmc", Group: "hardware", Tag: "HW:BMC통신",
			Hint:      "BMC(IPMI) 응답 이상 — BMC 상태 확인, 필요하면 BMC만 재기동",
			Pattern:   `ipmi.*(?:BMC returned (?:an )?incorrect|timed out|not responding|hosed)`,
			Prefilter: `ipmi.*(incorrect|timed out|not responding|hosed)`,
		},
		{
			ID: "w_vendor_agent", Group: "hardware", Tag: "HW:서버관리에이전트",
			Hint:      "서버 제조사 관리 에이전트가 알린 이상 — iDRAC·iLO 등 BMC 화면에서 확인",
			Pattern:   `\b(dsm_ism_srvmgrd|dcismeng|Server Administrator|hp-ams|amsd|hpasmlited|hpasmd|cmanicd)\b.*(?:critical|fail|fault|degraded|lost|not redundant|error)`,
			Prefilter: `(dsm_ism_srvmgrd|dcismeng|Server Administrator|hp-ams|amsd|hpasm|cmanicd).*(critical|fail|fault|degraded|lost|redundant|error)`,
		},
		{
			ID: "w_usb", Group: "hardware", Tag: "HW:USB",
			Hint:      "USB 컨트롤러 멈춤/과전류 — 연결된 USB 장치 확인",
			Pattern:   `(?:over-current condition|xHCI host controller (?:not responding|is dead)|HC died)`,
			Prefilter: `over-current condition|xHCI host controller|HC died`,
		},

		// 디스크·RAID
		{
			ID: "w_smart", Group: "storage_hw", Tag: "HW:디스크-SMART경고",
			Hint:      "디스크 오류 횟수가 늘었거나 SMART를 못 읽음 — smartctl -a 로 추이 확인",
			Pattern:   `smartd.*Device: (/dev/[^\s,]+).*(?:error count increased|new Self-Test Log error|failed to read (?:SMART|NVMe)|Read SMART .* Failed|unable to open)`,
			Prefilter: `smartd.*(error count increased|Self-Test Log error|failed to read|Read SMART|unable to open)`,
		},
		{
			ID: "w_sata_link", Group: "storage_hw", Tag: "HW:디스크-SATA링크",
			Hint:      "SATA 링크 불안정 — 케이블·백플레인·디스크 확인",
			Pattern:   `\b(ata[0-9]+)(?:\.[0-9]+)?: (?:COMRESET failed|limiting (?:SATA link )?speed|NCQ disabled due)`,
			Prefilter: `COMRESET failed|limiting (SATA link )?speed|NCQ disabled due`,
		},
		{
			ID: "w_raid_event", Group: "storage_hw", Tag: "HW:RAID-이벤트",
			Hint:      "RAID 컨트롤러 경고 이벤트 — storcli/perccli 로 디스크 상태 확인",
			Pattern:   `megaraid_sas (\S+): .*\([^)]*/WARN\)`,
			Prefilter: `megaraid_sas.*/WARN\)`,
		},
		{
			ID: "w_hba_reset", Group: "storage_hw", Tag: "HW:RAID-리셋",
			Hint:      "RAID/HBA 리셋 또는 SAS 링크 오류 — 많으면 케이블·확장기·디스크 확인",
			Pattern:   `\b(mpt[23]sas_cm[0-9]+|mpi3mr[0-9]*|megaraid_sas [0-9a-f:.]+|hpsa [0-9a-f:.]+|smartpqi [0-9a-f:.]+):.*(?:log_info\(|(?:host|hard|target|device|controller) reset|resetting (?:scsi|device|controller))`,
			Prefilter: `(mpt[23]sas|mpi3mr|megaraid_sas|hpsa|smartpqi).*(log_info\(|(host|hard|target|device|controller) reset|resetting )`,
		},
		{
			ID: "w_capacity_zero", Group: "storage_hw", Tag: "HW:디스크-용량변경",
			Hint:      "디스크 용량이 0으로 바뀜(장치가 사라짐) — 뺀 적이 없으면 디스크 확인",
			Pattern:   `\b(sd[a-z]+|nvme[0-9]+n[0-9]+|dm-[0-9]+)\]?: detected capacity change from [1-9][0-9]* to 0\b`,
			Prefilter: `detected capacity change from [0-9]+ to 0`,
		},

		// GPU·IB
		{
			ID: "w_xid_app", Group: "hpc_gpu_ib", Tag: "HW:GPU-Xid(앱)",
			Hint:      "주로 앱(CUDA 작업)이 낸 GPU 오류 — 여러 앱에서 같은 GPU만 반복되면 HW 확인",
			Pattern:   `NVRM: Xid \([^)]+\): (8|11|13|25|31|32|39|4[0135]|6[89]|7[0-2567]|8[0-689]|9[6-9]|10[0-5]|12[6-9]|13[0-59])\b`,
			Prefilter: `NVRM: Xid`,
		},
		{
			ID: "w_xid_other", Group: "hpc_gpu_ib", Tag: "HW:GPU-Xid(기타)",
			Hint:      "치명·앱 목록에 없는 Xid — NVIDIA Xid 문서에서 번호 확인",
			Pattern:   `NVRM: Xid \([^)]+\): ([0-9]+)`,
			Prefilter: `NVRM: Xid`,
		},
		{
			ID: "w_sxid", Group: "hpc_gpu_ib", Tag: "HW:GPU-SXid",
			Hint:      "NVSwitch가 알린 오류(치명 아님) — 같은 링크에서 반복되면 점검",
			Pattern:   `SXid \([^)]+\): ([0-9]+)`,
			Prefilter: `SXid `,
		},
		{
			ID: "w_ib", Group: "hpc_gpu_ib", Tag: "HW:IB-경고",
			Hint:      "IB/NIC 어댑터 경고(슬롯 전력 부족, 통신 요청 오류) — 반복되면 ibstat·펌웨어 확인",
			Pattern:   `(?:mlx5_core (\S+?):? .*Detected insufficient power|(mlx[45]_[0-9]+): .*dump error cqe)`,
			Prefilter: `Detected insufficient power|dump error cqe`,
		},

		// 커널·OS
		{
			ID: "w_kernel_warning", Group: "critical_os", Tag: "OS:커널경고",
			Hint:      "커널 WARNING(멈추지는 않음) — 같은 위치가 반복되면 드라이버·커널 갱신 확인",
			Pattern:   `WARNING: CPU: [0-9]+ PID: [0-9]+ (?:Comm: .* )?at (\S+)`,
			Prefilter: `WARNING: CPU:`,
		},
		{
			ID: "w_alloc_fail", Group: "critical_os", Tag: "OS:메모리할당실패",
			Hint:      "커널이 연속된 메모리를 못 얻음 — 메모리 단편화·부족, vm.min_free_kbytes 확인",
			Pattern:   `(?:kernel:|\]) (?:\[[^\]]*\] )?(\S+): page allocation failure|SLUB: Unable to allocate memory|oom_reaper: unable to reap`,
			Prefilter: `page allocation failure|SLUB: Unable to allocate|unable to reap`,
		},
		{
			ID: "w_clocksource", Group: "critical_os", Tag: "OS:시계불안정",
			Hint:      "TSC 시계를 못 믿어 느린 시계로 바뀜 — 성능 저하 가능, BIOS·CPU 상태 확인",
			Pattern:   `(?:Marking clocksource '([^']+)' as unstable|Clocksource (\S+) unstable)`,
			Prefilter: `Marking clocksource|Clocksource .* unstable`,
		},
		{
			ID: "w_proc_limit", Group: "critical_os", Tag: "OS:프로세스제한",
			Hint:      "프로세스·파일 수 또는 메모리 한도에 걸림 — ulimit, cgroup pids.max 확인",
			Pattern:   `(?:fork rejected by pids controller in (\S+)|(?:fork|pthread_create).*Resource temporarily unavailable|Too many open files|[Ff]ork.*Cannot allocate memory)`,
			Prefilter: `fork rejected by pids|Resource temporarily unavailable|Too many open files|fork.*Cannot allocate memory`,
		},
		{
			ID: "w_app_crash", Group: "system_daemon", Tag: "OS:앱크래시",
			Hint:      "앱이 비정상 종료됨 — 같은 앱이 반복되면 앱 담당자 확인",
			Pattern:   `(?:(?:kernel:|\]) (?:\[[^\]]*\] )?(?:traps: )?([^\s\[]+)\[[0-9]+\]:? (?:segfault at|general protection|trap )|systemd-coredump.*Process [0-9]+ \(([^)]+)\) of user)`,
			Prefilter: `segfault at|traps: |systemd-coredump.*Process`,
		},
		{
			ID: "w_kdump", Group: "critical_os", Tag: "OS:kdump불가",
			Hint:      "kdump가 준비되지 않아 패닉이 나도 원인이 남지 않음 — crashkernel 설정 확인",
			Pattern:   `kdump.*(?:No memory reserved|failed to load|Starting kdump: \[FAILED\]|mkdumprd: failed)`,
			Prefilter: `kdump.*(No memory reserved|failed)`,
		},
		{
			ID: "w_audit", Group: "system_daemon", Tag: "OS:감사로그",
			Hint:      "감사 로그가 밀리거나 저장 공간 부족 — auditd 상태와 /var/log/audit 용량 확인",
			Pattern:   `(?:audit: backlog limit exceeded|kauditd hold queue overflow|auditd.*(?:suspending logging|no space left on logging|low on disk space))`,
			Prefilter: `backlog limit exceeded|hold queue overflow|auditd.*(suspending logging|space)`,
		},

		// 파일시스템·원격 저장소
		{
			ID: "w_fs", Group: "storage_san_fs", Tag: "OS:파일시스템-경고",
			Hint:      "파일시스템에 지난 오류 기록이 있음 — 점검 시간에 fsck/xfs_repair 검토",
			Pattern:   `(?:EXT4-fs|XFS) ?\(([^)]+)\):.*(?:warning|error count since last fsck)`,
			Prefilter: `(EXT4-fs|XFS).*(warning|error count since)`,
		},
		{
			ID: "w_lustre", Group: "storage_san_fs", Tag: "OS:파일시스템-Lustre",
			Hint:      "Lustre 서버와 연결이 끊기거나 오류 — 서버 상태와 IB 통신 확인",
			Pattern:   `(?:Lustre: (\S+?)-osc-|Lustre: |LustreError: ).*(?:was lost|rc = -[0-9]+|failed)`,
			Prefilter: `Lustre: .*was lost|LustreError:`,
		},
		{
			ID: "w_nfs", Group: "storage_san_fs", Tag: "OS:스토리지-NFS경고",
			Hint:      "NFS 잠금·세션 복구 실패 — NFS 서버 상태와 마운트 확인",
			Pattern:   `(?:NFS: state manager.* failed on NFSv4 server (\S+)|Lock reclaim failed|NFSv4: state recovery failed|Stale file handle)`,
			Prefilter: `NFS: state manager|Lock reclaim failed|state recovery failed|Stale file handle`,
		},
		{
			ID: "w_netfs", Group: "storage_san_fs", Tag: "OS:네트워크스토리지",
			Hint:      "CIFS·Ceph 서버 응답 없음 — 서버와 네트워크 확인",
			Pattern:   `(?:CIFS: .*has not responded|libceph: (\S+) .*(?:session lost|socket error|down))`,
			Prefilter: `CIFS: .*has not responded|libceph: `,
		},
		{
			ID: "w_automount", Group: "storage_san_fs", Tag: "OS:자동마운트",
			Hint:      "autofs 마운트 실패 — 맵(LDAP) 조회와 NFS 서버 확인",
			Pattern:   `automount(?:\[[0-9]+\])?: .*(?:mount failure|failed to mount|lookup_\S+: .*(?:failed|error|Unable)|bad map format)`,
			Prefilter: `automount.*(mount failure|failed|error|Unable|bad map)`,
		},

		// 네트워크
		{
			ID: "w_bond", Group: "network", Tag: "OS:네트워크-본딩일부",
			Hint:      "본딩의 한쪽 링크가 끊김(이중화 약해짐) — 해당 포트·케이블·스위치 확인",
			Pattern:   `(?:(bond\S*?): .*link status definitely down|(bond\S*?): Warning: No 802\.3ad response)`,
			Prefilter: `link status definitely down|No 802\.3ad response`,
		},
		{
			ID: "w_dup_ip", Group: "network", Tag: "OS:네트워크-IP충돌",
			Hint:      "같은 IP를 쓰는 다른 장비가 있음 — IP 할당 확인",
			Pattern:   `(?i)(?:duplicate address|address conflict|duplicate IP)`,
			Prefilter: `duplicate (address|IP)|address conflict`,
		},
		{
			ID: "w_link_down", Group: "network", Tag: "OS:네트워크-링크끊김", RepeatMin: 5,
			Hint:      "링크가 여러 번 끊김 — 케이블·모듈·스위치 포트 확인",
			Pattern:   `(?:(\S+):? NIC Link is Down|(\S+): Link (?:is )?down\s*$)`,
			Prefilter: `Link is down|: Link down`,
		},

		// 데몬·서비스
		{
			ID: "w_ldap", Group: "system_daemon", Tag: "OS:계정조회(LDAP)",
			Hint:      "LDAP 서버에 못 붙음 — 로그인·계정 조회가 느리거나 실패할 수 있음",
			Pattern:   `(?:Can't contact LDAP server|failed to bind to LDAP server|sssd.*(?:Backend is offline|own WATCHDOG))`,
			Prefilter: `contact LDAP server|bind to LDAP server|sssd.*(Backend is offline|own WATCHDOG)`,
		},
		{
			ID: "w_time_sync", Group: "system_daemon", Tag: "OS:시각동기실패", RepeatMin: 3,
			Hint:      "시각 동기 서버를 못 찾음 — chronyc sources 확인",
			Pattern:   `(?:chronyd.*Can't synchronise|ntpd.*no servers reachable|System clock wrong by -?[0-9]{3,}\.)`,
			Prefilter: `chronyd.*synchronise|ntpd.*no servers reachable|System clock wrong by`,
		},
		{
			ID: "w_log_loss", Group: "system_daemon", Tag: "OS:로그유실",
			Hint:      "로그가 너무 많아 일부가 버려짐 — 이 서버의 점검 결과에 빠진 것이 있을 수 있음",
			Pattern:   `(?:Suppressed [0-9]+ messages from (\S+)|messages lost due to rate-limiting|begin to drop messages)`,
			Prefilter: `Suppressed [0-9]+ messages from|messages lost due to rate|begin to drop messages`,
		},
		{
			ID: "w_power_key", Group: "system_daemon", Tag: "OS:전원버튼",
			Hint:      "전원 버튼(또는 BMC의 전원 신호)이 눌림 — 누가 껐는지 확인",
			Pattern:   `systemd-logind.*Power key pressed`,
			Prefilter: `Power key pressed`,
		},
		{
			ID: "w_service_fail", Group: "system_daemon", Tag: "OS:서비스실패",
			Hint:      "서비스 시작 실패 또는 비정상 종료 — systemctl status 로 확인",
			Pattern:   `systemd(?:\[1\])?: (?:(?:Unit )?(\S+\.service)(?:: Failed with result| entered failed state)|Failed to start (.+?)\.?\s*$)`,
			Prefilter: `\.service: Failed with result|entered failed state|Failed to start `,
		},
		{
			ID: "w_netdev_leak", Group: "network", Tag: "OS:네트워크-장치해제지연",
			Hint:      "네트워크 장치 해제가 끝나지 않음 — 컨테이너·네임스페이스 정리가 멈출 수 있음",
			Pattern:   `unregister_netdevice: waiting for (\S+) to become free`,
			Prefilter: `unregister_netdevice: waiting`,
		},

		// 위 규칙 어디에도 안 맞은 커널·드라이버 오류. 새 드라이버 문구도 빠지지 않게 마지막에 둔다.
		{
			ID: "w_kernel_misc", Group: "critical_os", Tag: "OS:커널오류(기타)",
			Hint:      "따로 분류되지 않은 커널·드라이버 오류 — 대상 장치 이름으로 앞뒤 로그 확인",
			Pattern:   `(?:kernel:|\]) (?:\[[^\]]*\] ?)?((?:` + miscDrivers + `)[^\s:]*)[ :(\[].*(?:` + miscWords + `)|swap is disabled`,
			Prefilter: `(kernel:|\]) (\[[^]]*\] ?)?(` + miscDrivers + `)[^ ]*[ :(].*(error|fail|fatal|corrupt|time?d? ?out|hung|hang|unable to|could ?n.t|could not|abort|offline|dead|unrecover|incomplete|lost|cannot (re|start)|bad .*log record|out of (memory|range))|swap is disabled`,
			Except:    miscBenign,
		},
	}
}

func compileWarnRules(rules []Rule) error { return compileRules(rules, nil) }

func matchWarn(rules []Rule, text string) (*Rule, string) {
	low := strings.ToLower(text)
	for i := range rules {
		if !mayMatch(rules[i].lits, low) {
			continue
		}
		m := rules[i].re.FindStringSubmatch(text)
		if m == nil || (rules[i].exceptRE != nil && rules[i].exceptRE.MatchString(text)) {
			continue
		}
		for _, g := range m[1:] {
			if g != "" {
				return &rules[i], g
			}
		}
		return &rules[i], ""
	}
	return nil, ""
}

// warnCandidate는 크리티컬 판정에 쓰이지 않은 줄인지 본다.
// 완전 제외(디버그·정상 알림)와 크리티컬 규칙에 맞은 줄은 뺀다(후자는 크리티컬이거나 Below로 이미 센다).
func warnCandidate(cfg *Config, text string) bool {
	if ex := matchExclude(cfg.ExcludeRules, text); ex != nil {
		return ex.ToWarn
	}
	_, crit := pickBestRule(cfg.Rules, text)
	return !crit
}

var wsRE = regexp.MustCompile(`\s+`)

// evaluateWarnings는 경고를 태그별로 묶는다. critTags에 있는 태그는 이미 크리티컬로 나왔으므로 Below에서 뺀다.
func evaluateWarnings(cfg *Config, lines []RawLogLine, dmesg []string, below []TagIncident, critTags map[string]bool) []WarnIncident {
	idx := map[string]*WarnIncident{}
	min := map[string]int{}
	var order []string
	add := func(tag, group, hint, key string, l RawLogLine, dm bool) {
		w := idx[tag]
		if w == nil {
			w = &WarnIncident{Tag: tag, Group: group, Hint: hint, Keys: map[string]int{}, FromDmesg: dm}
			idx[tag] = w
			order = append(order, tag)
		}
		n := 1 + l.Extra
		w.Count += n
		if key != "" {
			w.Keys[wsRE.ReplaceAllString(key, " ")] += n
		}
		if t := extractSyslogTime(l.Text); t != "" {
			if w.FirstTime == "" {
				w.FirstTime = t
			}
			w.LastTime = t
		}
		w.Last = l
	}
	for _, b := range below {
		if critTags[b.Tag] {
			continue
		}
		for _, l := range b.Lines {
			add(b.Tag, b.Group, b.Hint, "", l, false)
		}
	}
	for _, l := range lines {
		if !warnCandidate(cfg, l.Text) {
			continue
		}
		if r, key := matchWarn(cfg.WarnRules, l.Text); r != nil {
			min[r.Tag] = r.RepeatMin
			add(r.Tag, r.Group, r.Hint, key, l, false)
		}
	}
	// dmesg는 messages와 같은 줄이 겹치므로, messages에 없던 종류만 더한다.
	seen := map[string]bool{}
	for t := range idx {
		seen[t] = true
	}
	for _, d := range dmesg {
		if !warnCandidate(cfg, d) {
			continue
		}
		if r, key := matchWarn(cfg.WarnRules, d); r != nil && !seen[r.Tag] {
			min[r.Tag] = r.RepeatMin
			add(r.Tag, r.Group, r.Hint, key, RawLogLine{File: "dmesg", Text: d}, true)
		}
	}
	var out []WarnIncident
	for _, t := range order {
		if w := idx[t]; w.Count >= min[t] {
			out = append(out, *w)
		}
	}
	sortWarnings(out)
	return out
}

// sortWarnings는 하드웨어를 먼저, 그다음 횟수가 많은 순으로 놓는다.
func sortWarnings(ws []WarnIncident) {
	sort.SliceStable(ws, func(i, j int) bool {
		hi, hj := strings.HasPrefix(ws[i].Tag, "HW:"), strings.HasPrefix(ws[j].Tag, "HW:")
		if hi != hj {
			return hi
		}
		return ws[i].Count > ws[j].Count
	})
}
