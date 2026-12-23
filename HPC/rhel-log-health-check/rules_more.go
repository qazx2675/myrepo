package main

import (
	"fmt"
	"strings"
)

// 탐지 확대(2026-12)로 더한 크리티컬 규칙. 문구는 커널 3.10·4.18·5.14·6.12, NVIDIA open-gpu-kernel-modules,
// systemd, mdadm, smartmontools 소스에서 가져왔다. 규칙별 실제 문구와 출처는 testdata/coverage/cases.txt 참고.

// coreServices는 죽으면 접속·로그·작업 배포가 끊기는 핵심 서비스다.
const coreServices = `sshd|sssd|nslcd|dbus|dbus-broker|NetworkManager|rsyslog|chronyd|crond|multipathd|iscsid|autofs|rpcbind|munge|slurmd|slurmctld|docker|containerd|kubelet|libvirtd|openibd|opensm|systemd-(?:logind|journald|udevd|networkd|resolved)`

// degradedPairs는 "active with 1 out of 2"처럼 앞 수가 뒤 수보다 작은 조합을 정규식으로 만든다(디스크 32개까지).
func degradedPairs() string {
	var alts []string
	for k := 1; k < 32; k++ {
		var ns []string
		for n := k + 1; n <= 32; n++ {
			ns = append(ns, fmt.Sprint(n))
		}
		alts = append(alts, fmt.Sprintf(`%d out of (?:%s)`, k, strings.Join(ns, "|")))
	}
	return `active with (?:` + strings.Join(alts, "|") + `)\b`
}

func moreRules() []Rule {
	return []Rule{
		// 커널
		{
			ID: "os_mem_corrupt", Group: "critical_os", Tag: "OS:커널메모리손상",
			Hint:      "커널 내부 자료구조 손상 — 메모리(DIMM) 점검과 최근 바뀐 커널·드라이버 확인 필요",
			Pattern:   `(list_(?:add|del) corruption|(?:swap_info_get|get_swap_device|swap_free|swap_dup|swap_duplicate|_swap_info_get): (?:Bad|Unused) swap)`,
			Prefilter: `list_(add|del) corruption|(Bad|Unused) swap (file|offset) entry`,
			Weight:    100, Desc: "커널 자료구조 손상",
		},
		{
			ID: "os_swap_io", Group: "critical_os", Tag: "OS:스왑-I/O",
			Hint:      "스왑 디스크 읽기·쓰기 실패 — 스왑이 있는 디스크 상태 확인 필요",
			Pattern:   `(?:Read|Write)-error on swap-device`,
			Prefilter: `-error on swap-device`,
			Weight:    100, HighCertainty: true, Desc: "스왑 디스크 I/O 오류",
		},
		{
			ID: "os_file_max", Group: "critical_os", Tag: "OS:파일핸들고갈",
			Hint:      "시스템 전체 파일 핸들 한도 도달 — /proc/sys/fs/file-nr 와 많이 연 프로세스 확인 필요",
			Pattern:   `VFS: file-max limit [0-9]+ reached`,
			Prefilter: `file-max limit`,
			Weight:    100, HighCertainty: true, Desc: "파일 핸들 고갈",
		},

		// CPU·PCIe
		{
			ID: "hw_nmi_serr", Group: "hardware", Tag: "HW:NMI-하드웨어",
			Hint:      "하드웨어가 올린 NMI(PCI SERR/IOCK) — BMC/SEL 이벤트와 PCIe 장치·메모리 점검 필요",
			Pattern:   `NMI: (?:IOCK error|PCI system error)`,
			Prefilter: `NMI: (IOCK|PCI system) error`,
			Weight:    100, HighCertainty: true, Desc: "하드웨어 NMI",
		},
		{
			ID: "hw_pcie_dpc", Group: "hardware", Tag: "HW:PCIe-DPC",
			Hint:      "PCIe 오류로 포트가 격리됨 — 아래 장치(GPU·NVMe·NIC)가 사라졌는지 lspci 와 슬롯 확인 필요",
			Pattern:   `\bDPC:? .*(?:containment event|unmasked uncorrectable error|ERR_(?:NON)?FATAL detected|RP PIO error detected)`,
			Prefilter: `DPC:? .*(containment event|uncorrectable error|FATAL detected|RP PIO error)`,
			Weight:    100, HighCertainty: true, Desc: "PCIe DPC 격리",
		},
		{
			ID: "hw_pcie_dead", Group: "hardware", Tag: "HW:PCIe-장치응답없음",
			Hint:      "PCIe 장치가 리셋 뒤에도 응답하지 않거나 슬롯 전원 이상 — 장치 재장착·슬롯·전원 점검 필요",
			Pattern:   `(not ready [0-9]+ms after .*; giving up|pciehp.*Power fault|Unable to change power state from \S+ to D0, device inaccessible)`,
			Prefilter: `ms after .* giving up|pciehp.*Power fault|power state .*device inaccessible`,
			Weight:    100, HighCertainty: true, Desc: "PCIe 장치 무응답/슬롯 전원 이상",
		},
		{
			ID: "hw_iommu", Group: "hardware", Tag: "HW:IOMMU오류",
			Hint:      "IOMMU 하드웨어 응답 없음 — 직전에 사라진 PCIe 장치와 BIOS/펌웨어 확인 필요",
			Pattern:   `(VT-d detected Invalidation|Completion-Wait loop timed out|Command buffer timeout|Event logged \[(?:IOTLB_INV_TIMEOUT|[A-Z_]*HARDWARE_ERROR))`,
			Prefilter: `VT-d detected Invalidation|Completion-Wait loop|Command buffer timeout|IOTLB_INV_TIMEOUT|HARDWARE_ERROR`,
			Weight:    100, Desc: "IOMMU 하드웨어 오류",
		},

		// 디스크·RAID
		{
			ID: "st_dev_gone", Group: "storage_hw", Tag: "HW:디스크-이탈",
			Hint:      "디스크가 응답하지 않아 커널이 떼어 냄 — 디스크·케이블·백플레인 점검 필요",
			Pattern:   `(Device offlined - |Offlining disk!|offlined scsi [0-9]|\bata[0-9]+(?:\.[0-9]+)?: (?:disabled|disable device|reset failed, giving up)\s*$)`,
			Prefilter: `Device offlined - |Offlining disk|offlined scsi |ata[0-9.]+: (disable|reset failed)`,
			Weight:    100, HighCertainty: true, Desc: "디스크 이탈",
		},
		{
			ID: "st_md_degraded", Group: "storage_hw", Tag: "HW:SW-RAID",
			Hint: "mdadm --detail 로 이탈 디스크 확인 및 물리 디스크 교체/리빌드 필요",
			Pattern: `(md: kicking non-fresh|md: super_written gets error|md/raid[0-9]*:.*(?:not enough operational|failed to run raid set|unrecoverable I/O|read error not correct|Too many read errors|exceeded read_error threshold|starting dirty degraded|failing (?:drive|device|array)|Cannot continue operation|` +
				degradedPairs() + `)|mdadm(?:\[[0-9]+\])?:\s*(?:Fail|FailSpare|DegradedArray) event detected|device-mapper: raid: (?:Failed to read superblock|Failing raid device))`,
			Prefilter: `md: kicking|md: super_written gets error|md/raid|mdadm.*event detected|device-mapper: raid: Fail`,
			Weight:    100, HighCertainty: true, Desc: "소프트웨어 RAID 디스크 빠짐",
		},

		// 파일시스템·마운트
		{
			ID: "fs_lustre", Group: "storage_san_fs", Tag: "OS:파일시스템-Lustre",
			Hint:      "Lustre 클라이언트 추방/치명 오류 — 서버(OSS/MDS) 상태와 IB 통신 확인, 실행 중이던 작업 결과 점검 필요",
			Pattern:   `(LustreError:.*(?:was evicted|\bLBUG|ASSERTION ?\()|LDISKFS-fs error)`,
			Prefilter: `LustreError:|LDISKFS-fs error`,
			Weight:    100, HighCertainty: true, Desc: "Lustre 추방/LBUG",
		},
		{
			ID: "fs_gpfs", Group: "storage_san_fs", Tag: "OS:파일시스템-GPFS",
			Hint:      "GPFS(Storage Scale) 강제 언마운트/디스크 오류 — mmgetstate, mmlsdisk 와 mmfs.log 확인 필요",
			Pattern:   `mmfs.*(?:MMFS_(?:SYSTEM_UNMOUNT|DISKFAIL|FSSTRUCT|ABNORMAL_SHUTDOWN)|Deadman Switch)`,
			Prefilter: `MMFS_(SYSTEM_UNMOUNT|DISKFAIL|FSSTRUCT|ABNORMAL_)|Deadman Switch`,
			Weight:    100, Desc: "GPFS 치명 오류",
		},
		{
			ID: "fs_gfs2", Group: "storage_san_fs", Tag: "OS:파일시스템-GFS2",
			Hint:      "GFS2 파일시스템 손상/철회 — 공유 스토리지와 클러스터 상태 확인 후 fsck.gfs2 점검 필요",
			Pattern:   `GFS2: fsid=.*(?:fatal|withdraw)`,
			Prefilter: `GFS2: fsid=.*(fatal|withdraw)`,
			Weight:    100, Desc: "GFS2 치명 오류",
		},
		{
			ID: "fs_mount_fail", Group: "storage_san_fs", Tag: "OS:마운트실패",
			Hint: "파일시스템 마운트 실패 — fstab 항목, 디스크/NFS 서버 연결, 파일시스템 손상 여부 확인 필요",
			// 부팅을 막지 않는 마운트 한 번 실패(백업·NFS 등)는 경고로 충분하다. 반복되면 크리티컬.
			Pattern:   `systemd(?:\[1\])?: (?:Failed to mount (?:\S+\.mount - )?/|Timed out waiting for device .*(?:/dev/|dev-)(?:disk|mapper|sd|nvme))`,
			Prefilter: `Failed to mount |Timed out waiting for device`,
			Weight:    60, RepeatBonus: 40, RepeatMin: 3, Desc: "파일시스템 마운트 실패 반복",
		},
		{
			ID: "st_nvmeof", Group: "storage_san_fs", Tag: "OS:SAN-NVMeoF단절",
			Hint:      "NVMe-oF 연결 끊김 — 스토리지 네트워크와 대상 서버 상태 확인 필요",
			Pattern:   `nvme nvme[0-9]+: (?:Failed reconnect attempt|keep-alive failed|failed nvme_keep_alive_end_io)`,
			Prefilter: `Failed reconnect attempt|keep-alive failed|nvme_keep_alive_end_io`,
			Weight:    60, RepeatBonus: 40, RepeatMin: 3, Desc: "NVMe-oF 재연결 실패",
		},
		{
			ID: "sys_nospace", Group: "system_daemon", Tag: "OS:디스크가득참",
			Hint:      "디스크(또는 inode) 가득 참 — df -h, df -i 로 확인 후 정리 필요. /var 가 차면 이후 로그도 남지 않음",
			Pattern:   `No space left on device`,
			Prefilter: `No space left on device`,
			Weight:    60, RepeatBonus: 40, RepeatMin: 3, Desc: "디스크 가득 참 반복",
		},

		// GPU·IB
		{
			ID: "gpu_init_fail", Group: "hpc_gpu_ib", Tag: "HW:GPU-초기화실패",
			Hint:      "GPU 드라이버 초기화 실패 — nvidia-smi 확인, 판 불일치면 재기동, 특정 GPU만이면 HW 점검 필요",
			Pattern:   `NVRM:.*(?:RmInitAdapter failed|rm_init_adapter failed|probe routine failed|None of the NVIDIA devices were initialized|rm_init_rm\(\) failed|NVSwitch init failed|NVLink core init failed|API mismatch|\bGPU is lost)`,
			Prefilter: `NVRM:.*(RmInitAdapter failed|rm_init_adapter failed|probe routine failed|None of the NVIDIA|rm_init_rm|init failed|API mismatch|GPU is lost)`,
			Weight:    100, HighCertainty: true, Desc: "GPU 초기화 실패",
		},
		{
			ID: "gpu_fm_fail", Group: "hpc_gpu_ib", Tag: "OS:GPU-FabricManager",
			Hint:      "Fabric Manager 실행 실패(NVSwitch 서버는 CUDA 사용 불가) — 드라이버와 같은 판인지, /var/log/fabricmanager.log 확인 필요",
			Pattern:   `(nvidia-fabricmanager\.service.*(?:Failed with result|entered failed state)|Failed to start .*(?:NVIDIA fabric ?manager|nvidia-fabricmanager))`,
			Prefilter: `nvidia-fabricmanager|Failed to start .*fabric ?manager`,
			Weight:    100, HighCertainty: true, Desc: "Fabric Manager 실패",
		},
		{
			ID: "ib_link", Group: "hpc_gpu_ib", Tag: "HW:IB-링크",
			Hint:      "IB/NIC 케이블·포트 이상 반복 — ibstat, mlxlink 로 링크 상태와 케이블·모듈 점검 필요",
			Pattern:   `(: transmit timeout: latency [0-9]+|Port module event\[error\])`,
			Prefilter: `transmit timeout: latency|Port module event\[error\]`,
			Weight:    60, RepeatBonus: 40, RepeatMin: 3, Desc: "IB 전송 정체/케이블 오류 반복",
		},

		// 네트워크
		{
			ID: "net_nic_reset", Group: "network", Tag: "OS:네트워크-NIC행",
			Hint:      "NIC TX 큐 타임아웃 — ethtool 링크·드라이버/펌웨어 및 물리 포트 상태 확인 필요",
			Pattern:   `(TX timeout detected|TX timeout on queue|: transmit timed out, resetting|tx_timeout recovery unsuccessful)`,
			Prefilter: `TX timeout (detected|on queue)|transmit timed out, resetting|tx_timeout recovery unsuccessful`,
			Weight:    100, Desc: "NIC 멈춤(드라이버 문구)",
		},
		{
			ID: "net_unit_hang", Group: "network", Tag: "OS:네트워크-NIC행",
			Hint:      "NIC 전송 장치 멈춤 반복 — 드라이버/펌웨어와 오프로드(TSO/GSO) 설정 확인 필요",
			Pattern:   `Detected (?:Tx|Hardware) Unit Hang`,
			Prefilter: `Detected (Tx|Hardware) Unit Hang`,
			Weight:    60, RepeatBonus: 40, RepeatMin: 3, Desc: "NIC Unit Hang 반복",
		},
		{
			ID: "net_nic_hw", Group: "hardware", Tag: "HW:NIC-하드웨어",
			Hint:      "NIC가 PCIe에서 사라졌거나 과열·펌웨어 이상으로 멈춤 — 슬롯·쿨링·펌웨어 점검 및 교체 검토 필요",
			Pattern:   `\b(?:ixgbe|igb|igc|i40e|ice|e1000e|bnxt_en|tg3|be2net)\b.*(?:Adapter removed|PCIe link lost|over ?heated|Fan has stopped|firmware fatal condition|Firmware not responding|Rebuild failed, unload|unrecoverable ECC|unrecoverable device error|device is unrecoverable|Entering recovery mode|Firmware recovery mode detected)`,
			Prefilter: `Adapter removed|PCIe link lost|over ?heated|Fan has stopped|firmware fatal condition|Firmware not responding|Rebuild failed, unload|unrecoverable (ECC|device)|device is unrecoverable|Entering recovery mode|Firmware recovery mode`,
			Weight:    100, HighCertainty: true, Desc: "NIC 하드웨어 이상",
		},
		{
			ID: "net_table_full", Group: "network", Tag: "OS:네트워크-테이블고갈",
			Hint:      "커널 네트워크 표 고갈로 통신이 버려짐 — conntrack_max, neigh gc_thresh, tcp_mem 값 확인 필요",
			Pattern:   `(nf_conntrack: table full|neighbou?r table overflow|TCP: out of memory -- consider tuning)`,
			Prefilter: `nf_conntrack: table full|neighbou?r table overflow|consider tuning tcp_mem`,
			Weight:    60, RepeatBonus: 40, RepeatMin: 3, Desc: "conntrack/ARP/TCP 메모리 고갈 반복",
		},

		// 데몬
		{
			ID: "sys_core_service", Group: "system_daemon", Tag: "OS:핵심데몬크래시",
			Hint:      "핵심 서비스가 비정상 종료됨 — systemctl status 와 journalctl -u 로 원인 확인 필요",
			Pattern:   `systemd(?:\[1\])?: (?:Unit )?(?:` + coreServices + `)\.service(?:: Failed with result| entered failed state)`,
			Prefilter: `\.service: Failed with result|entered failed state`,
			Weight:    70, RepeatBonus: 30, RepeatMin: 2, Desc: "핵심 서비스 실패 반복",
		},
	}
}
