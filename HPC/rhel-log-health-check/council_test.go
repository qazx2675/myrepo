package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func toRawLines(file string, txt string) []RawLogLine {
	var out []RawLogLine
	for i, ln := range strings.Split(strings.TrimSpace(txt), "\n") {
		out = append(out, RawLogLine{File: file, Line: i + 1, Text: ln})
	}
	return out
}

func toDmesgSlice(txt string) []string {
	var out []string
	for _, ln := range strings.Split(strings.TrimSpace(txt), "\n") {
		if strings.TrimSpace(ln) != "" {
			out = append(out, ln)
		}
	}
	return out
}

func tagSet(r *HostReport) map[string]bool {
	m := map[string]bool{}
	for _, c := range r.Criticals {
		m[c.Tag] = true
	}
	for _, d := range r.UnlinkedDmesg {
		m[d.Tag] = true
	}
	return m
}

func TestCouncil12IncidentsEndToEnd(t *testing.T) {
	cfg := mustCompileDefaultConfig(t)
	cfg.RunnerMode = "per_host"
	cfg.TimeoutSec = 30
	opt := Options{
		Date:        "2026-12-12",
		RebootDepth: 300,
		MinScore:    100,
		Threshold:   90,
		Concurrency: 1,
	}
	if err := opt.resolveDates(); err != nil {
		t.Fatal(err)
	}

	makeReport := func(host, msgText, dmesgText string, hasSar bool, sarRaw string) *HostReport {
		r := &HostReport{
			Host:      host,
			OSRelease: "Red Hat Enterprise Linux",
			OSInstall: OSInstallInfo{Date: "2024-12-31"},
		}
		lines := toRawLines("/var/log/messages", msgText)
		dm := toDmesgSlice(dmesgText)
		ev := evaluateLogs(lines, dm, nil, opt, cfg)
		r.Criticals = ev.Criticals
		r.UnlinkedDmesg = ev.UnlinkedDmesg
		r.HWCrossConfirmed = ev.HWCrossConfirmed
		r.FilteredCount = ev.FilteredCount
		r.BelowThresholdCount = ev.BelowThresholdCount

		// -date 2026-12-12 동작 검증 (collect.go와 동일한 ERE/dmesg 날짜 필터 사용)
		dateRE := regexp.MustCompile("^" + syslogDatePrefix(opt.DateT))
		var dateLines []RawLogLine
		for _, ln := range lines {
			if dateRE.MatchString(ln.Text) {
				dateLines = append(dateLines, ln)
			}
		}
		r.Date = &DateResult{Present: len(dateLines) > 0}
		if len(dateLines) > 0 {
			dev := evaluateLogs(dateLines, filterDmesgByDate(dm, opt.DateT), nil, opt, cfg)
			r.Date.Criticals = dev.Criticals
		}
		if hasSar {
			r.Sar = parseSar(sarRaw, opt.Threshold)
		}
		return r
	}

	// INC-R7-01: RHEL 7.9 Physical DIMM UE (TRUE_HW)
	r701 := makeReport("prd-ora-db04", `Dec 12 03:10:01 prd-ora-db04 systemd: Started Session 8421 of user oracle.
Dec 12 03:13:58 prd-ora-db04 kernel: mce: [Hardware Error]: Machine check events logged
Dec 12 03:13:58 prd-ora-db04 kernel: EDAC sbridge: HANDLING MCE MEMORY ERROR
Dec 12 03:13:58 prd-ora-db04 kernel: EDAC MC1: 1 UE memory read error on CPU_SrcID#1_Ha#0_Chan#1_DIMM#0 (channel:1 slot:0 page:0x28f4a21 offset:0xc00 grain:32 -  area:DRAM err_code:0001:0091 socket:1 channel_mask:2 rank:0)
Dec 12 03:13:58 prd-ora-db04 kernel: Memory failure: 0x28f4a21: Killing oracle_18422_pr:18422 due to hardware memory corruption
Dec 12 03:13:58 prd-ora-db04 kernel: Memory failure: 0x28f4a21: recovery action for dirty LRU page: Recovered
Dec 12 03:13:59 prd-ora-db04 mcelog: SOCKET 1 CHANNEL 1 DIMM 0`, `[Sat Dec 12 03:13:58 2026] mce: [Hardware Error]: Machine check events logged
[Sat Dec 12 03:13:58 2026] EDAC MC1: 1 UE memory read error on CPU_SrcID#1_Ha#0_Chan#1_DIMM#0
[Sat Dec 12 03:13:58 2026] Memory failure: 0x28f4a21: Killing oracle_18422_pr:18422 due to hardware memory corruption`, false, "")
	if !isHostCritical(r701) || !hasConfirmedHW(r701) {
		t.Fatalf("INC-R7-01 should be CRITICAL + HW, got %+v", r701)
	}
	if !tagSet(r701)["HW:메모리-ECC(UE)"] || !tagSet(r701)["HW:CPU-MCE"] {
		t.Errorf("INC-R7-01 tags=%v", tagSet(r701))
	}
	if !r701.Date.Present || len(r701.Date.Criticals) == 0 {
		t.Errorf("INC-R7-01 -date missing: %+v", r701.Date)
	}

	// INC-R7-02: RHEL 7.9 kswapd0 soft lockup + OOM (TRUE_OS, NO OS:커널BUG, NO HW)
	r702 := makeReport("prd-was-app12", `Dec 12 09:42:17 prd-was-app12 kernel: NMI watchdog: BUG: soft lockup - CPU#3 stuck for 22s! [kswapd0:87]
Dec 12 09:43:05 prd-was-app12 kernel: INFO: task java:21044 blocked for more than 120 seconds.
Dec 12 09:43:48 prd-was-app12 kernel: java invoked oom-killer: gfp_mask=0x201da, order=0, oom_score_adj=0
Dec 12 09:43:48 prd-was-app12 kernel: Out of memory: Kill process 21044 (java) score 842 or sacrifice child`, `[Sat Dec 12 09:42:17 2026] NMI watchdog: BUG: soft lockup - CPU#3 stuck for 22s! [kswapd0:87]
[Sat Dec 12 09:43:48 2026] Out of memory: Kill process 21044 (java) score 842 or sacrifice child`, false, "")
	if !isHostCritical(r702) || hasConfirmedHW(r702) {
		t.Fatalf("INC-R7-02 should be CRITICAL non-HW, got crit=%v hw=%v", isHostCritical(r702), hasConfirmedHW(r702))
	}
	if !tagSet(r702)["OS:CPU락업(Soft)"] || !tagSet(r702)["OS:메모리고갈(OOM)"] || tagSet(r702)["OS:커널BUG"] {
		t.Errorf("INC-R7-02 unexpected tags=%v", tagSet(r702))
	}

	// INC-R7-03: RHEL 7.9 Dual iSCSI SAN Outage (TRUE_NETWORK_STORAGE, NO HW:디스크-I/O!)
	r703 := makeReport("prd-erp-db02", `Dec 12 14:18:42 prd-erp-db02 iscsid: Kernel reported iSCSI connection 1:0 error (1022 - ISCSI_ERR_NOP_TIMEDOUT: A NOP has timed out) state (3)
Dec 12 14:18:43 prd-erp-db02 iscsid: Kernel reported iSCSI connection 2:0 error (1022 - ISCSI_ERR_NOP_TIMEDOUT: A NOP has timed out) state (3)
Dec 12 14:18:48 prd-erp-db02 multipathd: mpatha: sdb - tur checker reports path is down
Dec 12 14:18:48 prd-erp-db02 multipathd: mpatha: remaining active paths: 1
Dec 12 14:18:49 prd-erp-db02 multipathd: mpatha: sdc - tur checker reports path is down
Dec 12 14:18:49 prd-erp-db02 multipathd: mpatha: remaining active paths: 0
Dec 12 14:19:15 prd-erp-db02 iscsid: cannot make a connection to 10.200.40.11:3260 (-1,113)
Dec 12 14:20:42 prd-erp-db02 kernel:  session1: session recovery timed out after 120 secs
Dec 12 14:20:43 prd-erp-db02 kernel:  session2: session recovery timed out after 120 secs
Dec 12 14:20:43 prd-erp-db02 kernel: sd 3:0:0:1: rejecting I/O to offline device
Dec 12 14:20:43 prd-erp-db02 kernel: blk_update_request: I/O error, dev sdb, sector 88219648
Dec 12 14:20:43 prd-erp-db02 kernel: blk_update_request: I/O error, dev dm-3, sector 88219648
Dec 12 14:20:43 prd-erp-db02 kernel: XFS (dm-3): xfs_do_force_shutdown(0x2) called from line 1238
Dec 12 14:20:43 prd-erp-db02 kernel: XFS (dm-3): Log I/O Error Detected.  Shutting down filesystem`, `[Sat Dec 12 14:20:42 2026]  session1: session recovery timed out after 120 secs
[Sat Dec 12 14:20:43 2026] blk_update_request: I/O error, dev sdb, sector 88219648
[Sat Dec 12 14:20:43 2026] blk_update_request: I/O error, dev sdc, sector 88219648
[Sat Dec 12 14:20:43 2026] blk_update_request: I/O error, dev dm-3, sector 88219648
[Sat Dec 12 14:20:43 2026] XFS (dm-3): Log I/O Error Detected.  Shutting down filesystem`, false, "")
	if hasConfirmedHW(r703) {
		t.Fatalf("INC-R7-03 iSCSI SAN outage falsely marked HW! tags=%v", tagSet(r703))
	}
	if tagSet(r703)["HW:디스크-I/O"] {
		t.Errorf("INC-R7-03 must NOT emit HW:디스크-I/O; got tags=%v", tagSet(r703))
	}
	if !tagSet(r703)["OS:SAN-iSCSI단절"] || !tagSet(r703)["OS:Multipath단절"] || !tagSet(r703)["OS:파일시스템-XFS"] {
		t.Errorf("INC-R7-03 expected SAN/Multipath/XFS tags, got %v", tagSet(r703))
	}

	// INC-R7-04: RHEL 7.9 Normal post-patch boot + AM/PM sar (NO_FAULT_NOISE)
	r704 := makeReport("prd-bat-07", `Dec 12 02:04:11 prd-bat-07 kernel: ERST: Error Record Serialization Table (ERST) support is initialized.
Dec 12 02:04:11 prd-bat-07 kernel: RAS: Correctable Errors collector initialized.
Dec 12 02:04:11 prd-bat-07 kernel: acpi PNP0A08:00: _OSC failed (AE_ERROR); disabling ASPM
Dec 12 02:04:13 prd-bat-07 kernel: sd 0:2:0:0: [sda] No Caching mode page found
Dec 12 02:04:19 prd-bat-07 systemd: Started Machine Check Exception Logging Daemon.
Dec 12 02:04:20 prd-bat-07 systemd: Started Crash recovery kernel arming.
Dec 12 02:10:02 prd-bat-07 systemd: Failed to mark scope session-3.scope as abandoned : Stale file handle`, `[Sat Dec 12 02:04:11 2026] ERST: Error Record Serialization Table (ERST) support is initialized.
[Sat Dec 12 02:04:11 2026] acpi PNP0A08:00: _OSC failed (AE_ERROR); disabling ASPM`, true, `===SAR 2026-12-12===
--CPU--
02:04:15 AM       LINUX RESTART
02:10:01 AM     CPU     %user     %nice   %system   %iowait    %steal     %idle
02:20:01 AM     all      4.15      0.00      1.10      0.24      0.00     94.51`)
	if isHostCritical(r704) || !r704.Date.Present || r704.Sar.CPU.Peak > 10 {
		t.Fatalf("INC-R7-04 should be OK with low CPU, got crit=%v cpuPeak=%.1f", isHostCritical(r704), r704.Sar.CPU.Peak)
	}

	// INC-R8-01: RHEL 8.10 NVMe PCIe AER Fatal drop + hostname nvme042 leak trap (TRUE_HW)
	r801 := makeReport("db-pg-nvme042", `May 14 02:18:11 db-pg-nvme042 kernel: nvme nvme1: I/O 623 QID 12 timeout, aborting
May 14 02:18:41 db-pg-nvme042 kernel: pcieport 0000:85:00.0: AER: Uncorrected (Fatal) error received: 0000:85:00.0
May 14 02:18:41 db-pg-nvme042 kernel: nvme nvme1: controller is down; will reset: CSTS=0xffffffff, PCI_STATUS=0xffff
May 14 02:18:42 db-pg-nvme042 kernel: nvme nvme1: Device not ready; aborting reset, CSTS=0xffffffff
May 14 02:18:42 db-pg-nvme042 kernel: XFS (nvme1n1p1): Log I/O Error Detected. Shutting down filesystem`, `[Thu May 14 02:18:11 2026] nvme nvme1: I/O 623 QID 12 timeout, aborting
[Thu May 14 02:18:41 2026] pcieport 0000:85:00.0: AER: Uncorrected (Fatal) error received: 0000:85:00.0
[Thu May 14 02:18:42 2026] XFS (nvme1n1p1): Log I/O Error Detected. Shutting down filesystem`, false, "")
	if !isHostCritical(r801) || !hasConfirmedHW(r801) {
		t.Fatalf("INC-R8-01 should be CRITICAL + HW")
	}
	for _, c := range r801.Criticals {
		for _, dl := range c.LinkedDmesg {
			if strings.Contains(dl.Reason, "nvme042") {
				t.Errorf("INC-R8-01 leaked hostname token nvme042 into dmesg correlation: %s", dl.Reason)
			}
		}
	}

	// INC-R8-02: RHEL 8.10 cgroup OOM (TRUE_OS)
	r802 := makeReport("app-es-node014", `May 13 11:42:07 app-es-node014 kernel: java invoked oom-killer: gfp_mask=0xcc0(GFP_KERNEL), order=0, oom_score_adj=0
May 13 11:42:07 app-es-node014 kernel: oom-kill:constraint=CONSTRAINT_MEMCG,nodemask=(null),cpuset=/,mems_allowed=0-1,oom_memcg=/system.slice/elasticsearch.service,task=java,pid=41102,uid=992
May 13 11:42:07 app-es-node014 kernel: Memory cgroup out of memory: Killed process 41102 (java) total-vm:89675648kB`, "", false, "")
	if !isHostCritical(r802) || hasConfirmedHW(r802) || !tagSet(r802)["OS:메모리고갈(OOM)"] {
		t.Fatalf("INC-R8-02 unexpected result: crit=%v hw=%v tags=%v", isHostCritical(r802), hasConfirmedHW(r802), tagSet(r802))
	}

	// INC-R8-03: RHEL 8.10 FC SAN Transport Blip (TRUE_NETWORK_STORAGE, NO HW:디스크-I/O!)
	r803 := makeReport("db-ora-rac07", `May 15 15:08:14 db-ora-rac07 kernel: rport-1:0-2: blocked FC remote port time out: removing target and saving binding
May 15 15:08:14 db-ora-rac07 kernel: sd 1:0:2:3: [sde] tag#214 FAILED Result: hostbyte=DID_TRANSPORT_DISRUPTED driverbyte=DRIVER_OK cmd_age=15s
May 15 15:08:14 db-ora-rac07 kernel: blk_update_request: I/O error, dev sde, sector 77731840 op 0x0:(READ)
May 15 15:08:14 db-ora-rac07 multipathd[1542]: sde: mark as failed
May 15 15:08:14 db-ora-rac07 multipathd[1542]: mpath_ora_data01: remaining active paths: 1
May 15 15:08:15 db-ora-rac07 kernel: rport-2:0-2: blocked FC remote port time out: removing target and saving binding
May 15 15:08:15 db-ora-rac07 kernel: sd 2:0:2:3: [sdi] tag#89 FAILED Result: hostbyte=DID_TRANSPORT_DISRUPTED driverbyte=DRIVER_OK cmd_age=15s
May 15 15:08:15 db-ora-rac07 kernel: blk_update_request: I/O error, dev sdi, sector 77731840 op 0x0:(READ)
May 15 15:08:15 db-ora-rac07 multipathd[1542]: sdi: mark as failed
May 15 15:08:15 db-ora-rac07 multipathd[1542]: mpath_ora_data01: remaining active paths: 0
May 15 15:08:15 db-ora-rac07 kernel: blk_update_request: I/O error, dev dm-4, sector 77731840 op 0x0:(READ)`, `[Fri May 15 15:08:14 2026] rport-1:0-2: blocked FC remote port time out: removing target and saving binding
[Fri May 15 15:08:14 2026] blk_update_request: I/O error, dev sde, sector 77731840
[Fri May 15 15:08:15 2026] blk_update_request: I/O error, dev dm-4, sector 77731840`, false, "")
	if hasConfirmedHW(r803) || tagSet(r803)["HW:디스크-I/O"] {
		t.Fatalf("INC-R8-03 FC SAN outage must NOT tag HW: tags=%v", tagSet(r803))
	}
	if !tagSet(r803)["OS:SAN-FC경로단절"] || !tagSet(r803)["OS:Multipath단절"] {
		t.Errorf("INC-R8-03 missing SAN FC/Multipath tags: %v", tagSet(r803))
	}

	// INC-R8-04: Rocky 8.10 Empty Virtual CD-ROM sr0 (NO_FAULT_NOISE -> OK!)
	r804 := makeReport("hpc-gpu-019", `May 12 04:00:02 hpc-gpu-019 kernel: sr 6:0:0:0: [sr0] tag#0 Sense Key : Not Ready [current]
May 12 04:00:02 hpc-gpu-019 kernel: sr 6:0:0:0: [sr0] tag#0 Add. Sense: Medium not present
May 12 04:00:02 hpc-gpu-019 kernel: blk_update_request: I/O error, dev sr0, sector 0 op 0x0:(READ)
May 12 04:00:02 hpc-gpu-019 kernel: Buffer I/O error on dev sr0, logical block 0, async page read
May 12 04:00:02 hpc-gpu-019 kernel: blk_update_request: I/O error, dev sr0, sector 0 op 0x0:(READ)
May 12 04:00:02 hpc-gpu-019 kernel: Buffer I/O error on dev sr0, logical block 0, async page read`, `[Tue May 12 04:00:02 2026] blk_update_request: I/O error, dev sr0, sector 0
[Tue May 12 04:00:02 2026] Buffer I/O error on dev sr0, logical block 0, async page read`, false, "")
	if isHostCritical(r804) || hasConfirmedHW(r804) {
		t.Fatalf("INC-R8-04 empty sr0 must be OK (0 criticals), got tags=%v unlinked=%+v", tagSet(r804), r804.UnlinkedDmesg)
	}

	// INC-R9-01: RHEL 9.4 ISO-8601 Dying Physical NVMe + smartd + XFS (TRUE_HW)
	r901 := makeReport("prod-ora-r9-14", `2026-12-12T02:18:41.382914+09:00 prod-ora-r9-14 kernel: nvme0n1: Read(0x2) @ LBA 293847104, 8 blocks, Unrecovered Read Error (sct 0x2 / sc 0x81) DNR
2026-12-12T02:18:41.382951+09:00 prod-ora-r9-14 kernel: critical medium error, dev nvme0n1, sector 293847104 op 0x0:(READ) flags 0x1000 phys_seg 1 prio class 2
2026-12-12T02:18:41.382988+09:00 prod-ora-r9-14 kernel: critical medium error, dev dm-2, sector 291745856 op 0x0:(READ) flags 0x1000 phys_seg 1 prio class 2
2026-12-12T02:18:41.383104+09:00 prod-ora-r9-14 kernel: XFS (dm-2): metadata I/O error in "xfs_trans_read_buf_map+0x293/0x300 [xfs]" at daddr 0x1163b040 len 8 error 5
2026-12-12T02:18:45.104728+09:00 prod-ora-r9-14 kernel: nvme0n1: Write(0x1) @ LBA 104861920, 16 blocks, Write Fault (sct 0x2 / sc 0x80) DNR
2026-12-12T02:18:45.104762+09:00 prod-ora-r9-14 kernel: I/O error, dev nvme0n1, sector 104861920 op 0x1:(WRITE) flags 0x800 phys_seg 2 prio class 2
2026-12-12T02:18:45.104901+09:00 prod-ora-r9-14 kernel: XFS (dm-2): log I/O error -5
2026-12-12T02:18:45.104934+09:00 prod-ora-r9-14 kernel: XFS (dm-2): Filesystem has been shut down due to log error (0x2).
2026-12-12T02:19:02.441812+09:00 prod-ora-r9-14 smartd[1428]: Device: /dev/nvme0, critical warning: 0x04`, `[Sat Dec 12 02:18:41 2026] nvme0n1: Read(0x2) @ LBA 293847104, 8 blocks, Unrecovered Read Error (sct 0x2 / sc 0x81) DNR
[Sat Dec 12 02:18:41 2026] critical medium error, dev nvme0n1, sector 293847104 op 0x0:(READ)
[Sat Dec 12 02:18:45 2026] XFS (dm-2): Filesystem has been shut down due to log error (0x2).`, false, "")
	if !isHostCritical(r901) || !hasConfirmedHW(r901) {
		t.Fatalf("INC-R9-01 must be CRITICAL + HW, got tags=%v", tagSet(r901))
	}
	for _, want := range []string{"HW:디스크-NVMe", "HW:디스크-미디어오류", "HW:디스크-SMART", "OS:파일시스템-XFS"} {
		if !tagSet(r901)[want] {
			t.Errorf("INC-R9-01 missing tag %q; got %v", want, tagSet(r901))
		}
	}
	if !r901.Date.Present || len(r901.Date.Criticals) == 0 {
		t.Errorf("INC-R9-01 ISO-8601 -date 2026-12-12 failed: %+v", r901.Date)
	}

	// INC-R9-02: RHEL 9.4 systemd-oomd + Kernel OOM (TRUE_OS)
	r902 := makeReport("prod-was-r9-22", `Dec 11 23:41:12 prod-was-r9-22 systemd-oomd[1104]: Killed /system.slice/order-api.service due to memory pressure for /system.slice/order-api.service being 82.47% > 60.00% for > 20s
Dec 11 23:41:12 prod-was-r9-22 systemd[1]: order-api.service: Failed with result 'oom-kill'.
Dec 11 23:42:08 prod-was-r9-22 kernel: oom-kill:constraint=CONSTRAINT_NONE,nodemask=(null),cpuset=/,mems_allowed=0-1,global_oom,task=java,pid=52880,uid=1002
Dec 11 23:42:08 prod-was-r9-22 kernel: Out of memory: Killed process 52880 (java) total-vm:51284912kB`, "", false, "")
	if !isHostCritical(r902) || hasConfirmedHW(r902) {
		t.Fatalf("INC-R9-02 unexpected: %+v", r902)
	}
	var oomLines int
	for _, c := range r902.Criticals {
		if c.Tag == "OS:메모리고갈(OOM)" {
			oomLines = c.TotalCount
		}
	}
	if oomLines < 3 {
		t.Errorf("INC-R9-02 expected systemd-oomd + kernel OOM lines (>=3), got %d", oomLines)
	}

	// INC-R9-03: RHEL 9.5 APEI GHES Multi-bit ECC DIMM_B1 + Memory failure SIGBUS (TRUE_HW)
	r903 := makeReport("prod-pgdb-r9-07", `2026-12-12T03:12:04.118420+09:00 prod-pgdb-r9-07 kernel: {2}[Hardware Error]: Hardware error from APEI Generic Hardware Error Source: 0
2026-12-12T03:12:04.118448+09:00 prod-pgdb-r9-07 kernel: {2}[Hardware Error]: event severity: corrected
2026-12-12T03:12:04.118461+09:00 prod-pgdb-r9-07 kernel: {2}[Hardware Error]:  Error 0, type: corrected
2026-12-12T03:12:04.118474+09:00 prod-pgdb-r9-07 kernel: {2}[Hardware Error]:  fru_text: DIMM_B1
2026-12-12T03:12:04.118499+09:00 prod-pgdb-r9-07 kernel: {2}[Hardware Error]:   error_type: 2, single-bit ECC
2026-12-12T03:14:22.418902+09:00 prod-pgdb-r9-07 kernel: {3}[Hardware Error]: Hardware error from APEI Generic Hardware Error Source: 0
2026-12-12T03:14:22.418931+09:00 prod-pgdb-r9-07 kernel: {3}[Hardware Error]: event severity: recoverable
2026-12-12T03:14:22.418944+09:00 prod-pgdb-r9-07 kernel: {3}[Hardware Error]:  Error 0, type: recoverable
2026-12-12T03:14:22.418956+09:00 prod-pgdb-r9-07 kernel: {3}[Hardware Error]:  fru_text: DIMM_B1
2026-12-12T03:14:22.419005+09:00 prod-pgdb-r9-07 kernel: {3}[Hardware Error]:   error_type: 3, multi-bit ECC
2026-12-12T03:14:22.419142+09:00 prod-pgdb-r9-07 kernel: Memory failure: 0x18a4f2c: Killing postgres:28419 due to hardware memory corruption
2026-12-12T03:14:22.419355+09:00 prod-pgdb-r9-07 kernel: mce: [Hardware Error]: Machine check events logged`, `[Sat Dec 12 03:12:04 2026] {2}[Hardware Error]: Hardware error from APEI Generic Hardware Error Source: 0
[Sat Dec 12 03:12:04 2026] {2}[Hardware Error]: event severity: corrected
[Sat Dec 12 03:12:04 2026] {2}[Hardware Error]:   error_type: 2, single-bit ECC
[Sat Dec 12 03:14:22 2026] {3}[Hardware Error]: event severity: recoverable
[Sat Dec 12 03:14:22 2026] {3}[Hardware Error]:  fru_text: DIMM_B1
[Sat Dec 12 03:14:22 2026] {3}[Hardware Error]:   error_type: 3, multi-bit ECC
[Sat Dec 12 03:14:22 2026] Memory failure: 0x18a4f2c: Killing postgres:28419 due to hardware memory corruption
[Sat Dec 12 03:14:22 2026] mce: [Hardware Error]: Machine check events logged`, false, "")
	if !isHostCritical(r903) || !hasConfirmedHW(r903) {
		t.Fatalf("INC-R9-03 must be CRITICAL + HW")
	}
	if !tagSet(r903)["HW:메모리-ECC(UE)"] || !tagSet(r903)["HW:CPU-MCE"] {
		t.Errorf("INC-R9-03 missing ECC(UE)/MCE tags: %v", tagSet(r903))
	}
	if tagSet(r903)["HW:하드웨어오류"] {
		t.Errorf("INC-R9-03 should NOT emit vague HW:하드웨어오류 alongside ECC(UE)")
	}
	if !r903.Date.Present || len(r903.Date.Criticals) == 0 {
		t.Errorf("INC-R9-03 ISO-8601 -date missing: %+v", r903.Date)
	}
	plainR903 := stripANSI(RenderReport([]*HostReport{r903}, opt))
	if !strings.Contains(plainR903, "FRU: DIMM_B1") {
		t.Errorf("INC-R9-03 rendered report missing FRU: DIMM_B1:\n%s", plainR903)
	}

	// INC-R9-04: RHEL 9.5 Clean Post-Patch Boot + rasdaemon + fapolicyd (NO_FAULT_NOISE)
	r904 := makeReport("prod-web-r9-88", `2026-12-12T06:02:11.104823+09:00 prod-web-r9-88 kernel: ERST: Error Record Serialization Table (ERST) support is initialized.
2026-12-12T06:02:11.105112+09:00 prod-web-r9-88 kernel: GHES: APEI firmware first mode is enabled by APEI bit and WHEA _OSC.
2026-12-12T06:02:11.105409+09:00 prod-web-r9-88 kernel: RAS: Correctable Errors collector initialized.
2026-12-12T06:02:13.412640+09:00 prod-web-r9-88 kernel: sd 0:2:0:0: [sda] Asking for cache data failed
2026-12-12T06:02:19.218944+09:00 prod-web-r9-88 rasdaemon[1310]: rasdaemon: ras:mc_event event enabled
2026-12-12T06:02:20.041782+09:00 prod-web-r9-88 smartd[1402]: Device: /dev/bus/0 [megaraid_disk_00], is SMART capable. Adding to "monitor" list.
2026-12-12T06:04:10.629114+09:00 prod-web-r9-88 fapolicyd[1455]: rule=13 dec=deny_audit perm=execute path=/tmp/post_patch_check.sh`, `[Sat Dec 12 06:02:11 2026] GHES: APEI firmware first mode is enabled by APEI bit and WHEA _OSC.
[Sat Dec 12 06:02:13 2026] sd 0:2:0:0: [sda] Asking for cache data failed`, false, "")
	if isHostCritical(r904) || hasConfirmedHW(r904) {
		t.Fatalf("INC-R9-04 should be OK (0 criticals), got tags=%v", tagSet(r904))
	}
	if !r904.Date.Present || len(r904.Date.Criticals) != 0 {
		t.Errorf("INC-R9-04 ISO-8601 -date expected Present=true & 0 criticals, got %+v", r904.Date)
	}
}

func TestCouncilEdgeCasesAndSafety(t *testing.T) {
	cfg := mustCompileDefaultConfig(t)
	opt := Options{RebootDepth: 300, MinScore: 100}

	// 1. Standalone APEI single-bit corrected ECC CPER block -> MUST NOT fire CRITICAL
	ceLines := toRawLines("/var/log/messages", `2026-12-12T03:12:04+09:00 host kernel: {2}[Hardware Error]: Hardware error from APEI Generic Hardware Error Source: 0
2026-12-12T03:12:04+09:00 host kernel: {2}[Hardware Error]: event severity: corrected
2026-12-12T03:12:04+09:00 host kernel: {2}[Hardware Error]:  Error 0, type: corrected
2026-12-12T03:12:04+09:00 host kernel: {2}[Hardware Error]:  fru_text: DIMM_B1
2026-12-12T03:12:04+09:00 host kernel: {2}[Hardware Error]:   error_type: 2, single-bit ECC`)
	ceRes := evaluateLogs(ceLines, nil, nil, opt, cfg)
	if len(ceRes.Criticals) != 0 {
		t.Fatalf("standalone APEI single-bit CE must NOT fire CRITICAL, got %+v", ceRes.Criticals)
	}

	// 2. Concurrent FC SAN disruption (sde/dm-4) AND local failing NVMe -> MUST catch BOTH
	mixed := toRawLines("/var/log/messages", `Dec 12 10:00:01 db01 kernel: rport-1:0-2: blocked FC remote port time out: removing target
Dec 12 10:00:01 db01 kernel: sd 1:0:2:3: [sde] tag#214 FAILED Result: hostbyte=DID_TRANSPORT_DISRUPTED driverbyte=DRIVER_OK
Dec 12 10:00:01 db01 kernel: blk_update_request: I/O error, dev sde, sector 100
Dec 12 10:00:01 db01 multipathd[1542]: mpath_ora: remaining active paths: 0
Dec 12 10:00:02 db01 kernel: nvme0n1: Read(0x2) @ LBA 200, 8 blocks, Unrecovered Read Error (sct 0x2 / sc 0x81) DNR
Dec 12 10:00:02 db01 kernel: critical medium error, dev nvme0n1, sector 200 op 0x0:(READ)`)
	mixRes := evaluateLogs(mixed, nil, nil, opt, cfg)
	mixTags := map[string]bool{}
	for _, c := range mixRes.Criticals {
		mixTags[c.Tag] = true
	}
	if !mixTags["OS:SAN-FC경로단절"] || !mixTags["HW:디스크-NVMe"] || !mixTags["HW:디스크-미디어오류"] || mixTags["HW:디스크-I/O"] {
		t.Fatalf("device-scoped SAN attribution failed on mixed host: tags=%v", mixTags)
	}

	// 3. Standalone systemd-oomd on RHEL 9
	oomdRes := evaluateLogs(toRawLines("/var/log/messages",
		`Dec 12 04:00:01 r9 systemd-oomd[1104]: Killed /system.slice/api.service due to memory pressure`), nil, nil, opt, cfg)
	if len(oomdRes.Criticals) != 1 || oomdRes.Criticals[0].Tag != "OS:메모리고갈(OOM)" {
		t.Fatalf("standalone systemd-oomd missed: %+v", oomdRes.Criticals)
	}

	// 4. Non-root mount failure must NOT trigger OS:부팅실패, while /sysroot MUST
	mntOK := evaluateLogs(toRawLines("/var/log/messages",
		`Dec 12 04:00:01 h1 systemd[1]: Failed to mount /mnt/backup.`), nil, nil, opt, cfg)
	if len(mntOK.Criticals) != 0 {
		t.Fatalf("Failed to mount /mnt/backup falsely triggered boot failure: %+v", mntOK.Criticals)
	}
	mntFail := evaluateLogs(toRawLines("/var/log/messages",
		`Dec 12 04:00:01 h1 systemd[1]: Failed to mount /sysroot.`), nil, nil, opt, cfg)
	if len(mntFail.Criticals) != 1 || mntFail.Criticals[0].Tag != "OS:부팅실패" {
		t.Fatalf("Failed to mount /sysroot missed: %+v", mntFail.Criticals)
	}

	// 5. Prefilter invariant: every rule's representative line MUST match posix ERE prefilter
	// Convert POSIX ERE back roughly to Go regex for in-process verification as well as Linux grep check
	posixToGo := strings.ReplaceAll(cfg.prefilterRE, "[[:space:]]", `\s`)
	preRE := regexp.MustCompile("(?i)(" + posixToGo + ")")
	fixtures := map[string]string{
		"os_panic":            "kernel: Kernel panic - not syncing: Fatal exception",
		"os_bug":              "kernel: BUG: unable to handle kernel NULL pointer dereference",
		"os_oops":             "kernel: Oops: 0002 [#1] SMP",
		"os_gpf":              "kernel: general protection fault: 0000 [#1]",
		"os_unable_handle":    "kernel: unable to handle kernel paging request",
		"os_hard_lockup":      "kernel: Watchdog detected hard LOCKUP on cpu 3",
		"os_soft_lockup":      "kernel: NMI watchdog: BUG: soft lockup - CPU#3 stuck for 22s!",
		"os_hung_task":        "kernel: INFO: task java:21044 blocked for more than 120 seconds.",
		"os_rcu_stall":        "kernel: INFO: rcu_sched self-detected stall on CPU",
		"os_nmi_double":       "kernel: NMI watchdog: Watchdog detected hard LOCKUP on cpu 0",
		"os_oom":              "systemd-oomd[1104]: Killed /system.slice/order-api.service due to memory pressure",
		"os_call_trace":       "kernel: Call Trace:",
		"os_rip_code":         "kernel: RIP: 0010:foo+0x1/0x10",
		"hw_mce_fatal":        "kernel: mce: [Hardware Error]: Machine check events logged",
		"hw_edac_ue":          "kernel: EDAC MC1: 1 UE memory read error",
		"hw_mem_ue_apei":      "kernel: Memory failure: 0x18a4f2c: Killing postgres:28419 due to hardware memory corruption",
		"hw_ghes_bert":        "kernel: BERT: Error records from previous boot:",
		"hw_pcie_aer":         "kernel: pcieport 0000:85:00.0: AER: Uncorrected (Fatal) error received",
		"hw_thermal_crit":     "kernel: CPU0: Package temperature above threshold, cpu clock throttled",
		"hw_ipmi_crit":        "kernel: ipmi_si: Power supply failed critical",
		"hw_generic_err":      "kernel: {3}[Hardware Error]:  fru_text: DIMM_B1",
		"fs_ro_remount":       "kernel: EXT4-fs (sda1): Remounting filesystem read-only",
		"fs_xfs_shutdown":     "kernel: XFS (dm-2): Filesystem has been shut down due to log error (0x2).",
		"fs_ext4_err":         "kernel: EXT4-fs error (device sda1): ext4_find_entry",
		"st_nvme_crit":        "kernel: nvme0n1: Read(0x2) @ LBA 10, 8 blocks, Unrecovered Read Error (sct 0x2 / sc 0x81) DNR",
		"st_smartd_crit":      "smartd[1428]: Device: /dev/nvme0, critical warning: 0x04",
		"st_media_err":        "kernel: critical medium error, dev nvme0n1, sector 293847104",
		"st_raid_ctrl":        "kernel: mpi3mr 0000:18:00.0: controller fault",
		"st_md_raid":          "kernel: md/raid1:md0: Disk failure on sdb1",
		"st_multipath_all":    "multipathd[1542]: mpath_ora_data01: remaining active paths: 0",
		"st_multipath_path":   "multipathd[1542]: sde: mark as failed",
		"st_san_iscsi":        "iscsid: Kernel reported iSCSI connection 1:0 error (1022 - ISCSI_ERR_NOP_TIMEDOUT)",
		"st_san_fc":           "kernel: rport-1:0-2: blocked FC remote port time out",
		"st_thin_full":        "kernel: device-mapper: thin: 253:3: no free space",
		"st_blk_crit":         "kernel: I/O error, dev nvme0n1, sector 104861920 op 0x1:(WRITE)",
		"st_scsi_ata_err":     "kernel: sd 3:0:0:1: rejecting I/O to offline device",
		"st_nfs_hang":         "kernel: nfs: server 10.1.1.1 not responding, still trying",
		"gpu_xid_fatal":       "kernel: NVRM: Xid (PCI:0000:3b:00): 79, pid=1",
		"gpu_fallen_bus":      "kernel: NVRM: GPU at 0000:3b:00.0 has fallen off the bus.",
		"ib_mlx_fatal":        "kernel: mlx5_core 0000:af:00.0: device's health compromised",
		"net_bond_down":       "kernel: bond0: now running without any active interface",
		"net_tx_hang":         "kernel: NETDEV WATCHDOG: eth0: transmit queue 0 timed out",
		"sys_emergency":       "systemd[1]: Entering emergency mode.",
		"sys_systemd_core":    "systemd[1]: Caught <SEGV>, dumped core as pid 99",
		"sys_sssd_fatal":      "sssd: watchdog detected that process is not responding, terminating",
		"sys_auth_diskfull":   "unix_chkpwd[123]: Authentication token manipulation error",
		"sys_daemon_segfault": "kernel: sshd[1234]: segfault at 0",
		"os_mem_corrupt":      "kernel: list_del corruption. prev->next should be ffff8a1c2e3f4a00, but was dead000000000100",
		"os_swap_io":          "kernel: Read-error on swap-device (253:1:1845120)",
		"os_file_max":         "kernel: VFS: file-max limit 6553500 reached",
		"hw_nmi_serr":         "kernel: NMI: PCI system error (SERR) for reason b1 on CPU 0.",
		"hw_pcie_dpc":         "kernel: pcieport 0000:80:01.0: DPC: containment event, status:0x1f01 source:0x0000",
		"hw_pcie_dead":        "kernel: nvme 0000:82:00.0: not ready 65535ms after FLR; giving up",
		"hw_iommu":            "kernel: DMAR: VT-d detected Invalidation Time-out Error: SID 0",
		"st_dev_gone":         "kernel: sd 2:0:0:0: Device offlined - not ready after error recovery",
		"st_md_degraded":      "kernel: md: kicking non-fresh sdb1 from array!",
		"fs_lustre":           "kernel: LustreError: 167-0: scratch-OST0004-osc-ffff8a1c2e3f4a00: This client was evicted by scratch-OST0004; in progress operations using this service will fail.",
		"fs_gpfs":             "mmfs: [ID 702911 daemon.error] mmfs:Error=MMFS_SYSTEM_UNMOUNT, ID=0xC954F85D, Tag=1213",
		"fs_gfs2":             "kernel: GFS2: fsid=hpc:home.0: fatal: filesystem consistency error",
		"fs_mount_fail":       "systemd[1]: Failed to mount /data.",
		"st_nvmeof":           "kernel: nvme nvme5: Failed reconnect attempt 7",
		"sys_nospace":         "rsyslogd[1455]: file '/var/log/messages'[7] write error - see https://www.rsyslog.com/solving-rsyslog-write-errors/ for help OS error: No space left on device [v8.2102.0]",
		"gpu_init_fail":       "kernel: NVRM: GPU 0000:3b:00.0: RmInitAdapter failed! (0x26:0x56:1463)",
		"gpu_fm_fail":         "systemd[1]: nvidia-fabricmanager.service: Failed with result 'exit-code'.",
		"ib_link":             "kernel: ib0: transmit timeout: latency 1312 msecs",
		"net_nic_reset":       "kernel: bnxt_en 0000:19:00.0 ens1f0np0: TX timeout detected, starting reset task!",
		"net_unit_hang":       "kernel: e1000e 0000:00:1f.6 eno1: Detected Hardware Unit Hang:",
		"net_nic_hw":          "kernel: ixgbe 0000:05:00.0: Adapter removed",
		"net_table_full":      "kernel: nf_conntrack: nf_conntrack: table full, dropping packet",
		"sys_core_service":    "systemd[1]: sshd.service: Failed with result 'core-dump'.",
	}
	for _, r := range cfg.Rules {
		fx, ok := fixtures[r.ID]
		if !ok {
			t.Errorf("missing prefilter fixture for rule %q", r.ID)
			continue
		}
		if !preRE.MatchString(fx) {
			t.Errorf("rule %q fixture failed prefilterRE match: %s", r.ID, fx)
		}
		if !r.re.MatchString(fx) {
			t.Errorf("rule %q pattern failed own fixture: %s", r.ID, fx)
		}
	}

	// 6. Test SAR AM/PM sorting, LINUX RESTART boundary flush & gossh args order
	sarOut := `===SAR 2026-12-12===
--CPU--
08:50:01 AM     CPU     %user     %nice   %system   %iowait    %steal     %idle
09:00:01 AM     all     95.00      0.00      1.00      0.00      0.00      4.00
09:10:01 AM       LINUX RESTART
09:20:01 AM     all     94.00      0.00      1.00      0.00      0.00      5.00
--MEM--
08:50:01 AM kbmemfree kbavail kbmemused %memused kbbuffers
02:10:01 PM    100000  200000    900000    98.00      1000
`
	sar := parseSar(sarOut, 90)
	if len(sar.CPU.Ranges) != 2 {
		t.Errorf("LINUX RESTART must split pre/post 90%%+ CPU ranges (want 2, got %d)", len(sar.CPU.Ranges))
	}
	latest := formatLatestHighUsage(sar)
	if !strings.HasPrefix(latest, "MEM 12-12 02:10:01 PM") {
		t.Errorf("12h PM time must sort after 09:20 AM: got %q", latest)
	}

	args := buildGosshArgs("/tmp/hosts", []string{"-c", "50"}, "echo hi")
	wantArgs := []string{"-w", "/tmp/hosts", "-c", "50", "-script", "echo hi"}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Errorf("buildGosshArgs=%v, want %v", args, wantArgs)
	}

	// 7. Test LinkedDmesg >3 capping in RenderReport
	capRep := RenderReport([]*HostReport{
		{
			Host:      "cap-host",
			OSInstall: OSInstallInfo{Date: "2025-01-01"},
			Criticals: []TagIncident{
				{
					File:       "/var/log/messages",
					Tag:        "HW:PCIe-AER",
					Group:      "hardware",
					Confidence: 98,
					Evidence:   []string{"dmesg 연관 확인"},
					TotalCount: 1,
					Lines:      []RawLogLine{{File: "/var/log/messages", Line: 1, Text: "aer fatal"}},
					LinkedDmesg: []DmesgLink{
						{Text: "dm1", Reason: "r1"},
						{Text: "dm2", Reason: "r2"},
						{Text: "dm3", Reason: "r3"},
						{Text: "dm4", Reason: "r4"},
						{Text: "dm5", Reason: "r5"},
					},
				},
			},
		},
	}, opt)
	if !strings.Contains(capRep, "연관 dmesg 총 5건 중 대표 3건만 요약 표시") || strings.Contains(capRep, "dm3") {
		t.Errorf("LinkedDmesg cap failed:\n%s", capRep)
	}

	// Verify ISO-8601 + compressed archive support check via checkHostPerHost on tmpdir
	dir := t.TempDir()
	msg := filepath.Join(dir, "messages")
	if err := os.WriteFile(msg, []byte(fmt.Sprintf("2026-12-12T02:18:41.382914+09:00 iso-node kernel: nvme0n1: Write(0x1) @ LBA 10, 8 blocks, Write Fault (sct 0x2 / sc 0x80) DNR\n")), 0644); err != nil {
		t.Fatal(err)
	}
	cfg2 := defaultConfig()
	cfg2.RunnerMode = "per_host"
	cfg2.Runner = []string{"bash", "-c", "{cmd}"}
	cfg2.MessagesPath = msg
	cfg2.TimeoutSec = 30
	if err := cfg2.compile(); err != nil {
		t.Fatal(err)
	}
	opt2 := opt
	opt2.Date = "2026-12-12"
	opt2.NoSar = true
	if err := opt2.resolveDates(); err != nil {
		t.Fatal(err)
	}
	res2 := checkAllHosts(cfg2, opt2, []string{"iso-node"})
	if len(res2) != 1 || res2[0].Err != nil || !isHostCritical(res2[0]) || res2[0].Date == nil || !res2[0].Date.Present || len(res2[0].Date.Criticals) == 0 {
		t.Fatalf("end-to-end bash ISO-8601 check failed: %+v", res2[0])
	}
}
