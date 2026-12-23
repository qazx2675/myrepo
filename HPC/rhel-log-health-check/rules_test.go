package main

import (
	"fmt"
	"strings"
	"testing"
)

func mustCompileDefaultConfig(t *testing.T) *Config {
	t.Helper()
	cfg := defaultConfig()
	if err := cfg.compile(); err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	return cfg
}

func TestPrefilterNoGosshDangerWords(t *testing.T) {
	cfg := mustCompileDefaultConfig(t)
	lower := strings.ToLower(cfg.prefilterRE + "|" + cfg.hwPrefiltRE + "|" + cfg.bootRE)
	for _, w := range []string{"reboot", "poweroff", "shutdown", "halt", "init 0", "init 6", "ddc"} {
		if strings.Contains(lower, w) {
			t.Errorf("prefilter contains gossh danger substring %q", w)
		}
	}
}

func TestWeightedCriticalDomainsAndTags(t *testing.T) {
	cfg := mustCompileDefaultConfig(t)
	opt := Options{RebootDepth: 300, MinScore: 100}

	cases := []struct {
		name    string
		lines   []RawLogLine
		dmesg   []string
		reboots map[string][]int
		wantTag string
		wantMin int
	}{
		{
			name: "KernelPanic",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: Kernel panic - not syncing: Fatal exception"},
			},
			wantTag: "OS:커널패닉", wantMin: 90,
		},
		{
			name: "KernelBUG",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: BUG: unable to handle kernel NULL pointer dereference"},
			},
			wantTag: "OS:커널BUG", wantMin: 90,
		},
		{
			name: "KernelOops",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: Oops: 0002 [#1] SMP NOPTI"},
			},
			wantTag: "OS:커널Oops", wantMin: 90,
		},
		{
			name: "HungTaskRepeated",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: INFO: task jbd2/dm-0:812 blocked for more than 120 seconds."},
				{File: "/var/log/messages", Line: 120, Text: "Dec 11 10:02:01 h1 kernel: INFO: task jbd2/dm-0:812 blocked for more than 120 seconds."},
			},
			wantTag: "OS:태스크Hang", wantMin: 85,
		},
		{
			name: "RCUStall",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: INFO: rcu_sched self-detected stall on CPU"},
			},
			wantTag: "OS:RCU-Stall", wantMin: 90,
		},
		{
			name: "OOMKiller",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: Out of memory: Killed process 4412 (java) total-vm:16384000kB"},
			},
			wantTag: "OS:메모리고갈(OOM)", wantMin: 90,
		},
		{
			name: "CallTracePlusRIP",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: RIP: 0010:ext4_writepages+0x120/0x900"},
				{File: "/var/log/messages", Line: 12, Text: "Dec 11 10:00:01 h1 kernel: Call Trace:"},
			},
			wantTag: "OS:커널크래시", wantMin: 85,
		},
		{
			name: "MCEFatal",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: mce: [Hardware Error]: Machine check events logged"},
			},
			wantTag: "HW:CPU-MCE", wantMin: 90,
		},
		{
			name: "EDACUncorrected",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: EDAC MC0: 1 UE memory read error on CPU_SrcID#0_MC#0"},
			},
			wantTag: "HW:메모리-ECC(UE)", wantMin: 90,
		},
		{
			name: "PCIeAERFatal",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: pcieport 0000:00:03.0: AER: Fatal error received: 0000:04:00.0"},
			},
			wantTag: "HW:PCIe-AER", wantMin: 90,
		},
		{
			name: "ThermalCritical",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: CPU0: Package temperature above threshold, cpu clock throttled"},
			},
			wantTag: "HW:임계과열", wantMin: 90,
		},
		{
			name: "IPMIPSUFail",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: ipmi_si: Power supply redundancy lost - critical"},
			},
			wantTag: "HW:전원/팬-IPMI", wantMin: 90,
		},
		{
			name: "XFSShutdown",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: XFS (dm-2): xfs_force_shutdown(0x8) called from line 123"},
			},
			wantTag: "OS:파일시스템-XFS", wantMin: 90,
		},
		{
			name: "EXT4Error",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: EXT4-fs error (device sda1): ext4_find_entry:1536: inode #2"},
			},
			wantTag: "OS:파일시스템-EXT4", wantMin: 90,
		},
		{
			name: "NVMeTimeout",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: nvme nvme0: I/O 412 QID 3 timeout, resetting controller"},
			},
			wantTag: "HW:디스크-NVMe", wantMin: 90,
		},
		{
			name: "MegaRAIDFault",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: megaraid_sas 0000:18:00.0: FW in FAULT state, Fault code:0x2600"},
			},
			wantTag: "HW:RAID컨트롤러", wantMin: 90,
		},
		{
			name: "MDRaidFailure",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: md/raid1:md0: Disk failure on sdb1, disabling device."},
			},
			wantTag: "HW:SW-RAID", wantMin: 90,
		},
		{
			name: "MultipathAllPathsDown",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: device-mapper: multipath: 253:4: Failing path 8:16. all paths down"},
			},
			wantTag: "OS:Multipath단절", wantMin: 90,
		},
		{
			name: "RepeatedBlkUpdateRequest",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: blk_update_request: critical target error, dev nvme0n1, sector 1024"},
				{File: "/var/log/messages", Line: 11, Text: "Dec 11 10:00:02 h1 kernel: blk_update_request: critical target error, dev nvme0n1, sector 2048"},
				{File: "/var/log/messages", Line: 12, Text: "Dec 11 10:00:03 h1 kernel: blk_update_request: critical target error, dev nvme0n1, sector 4096"},
			},
			wantTag: "HW:디스크-I/O", wantMin: 85,
		},
		{
			name: "RepeatedNFSHang",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: nfs: server 10.10.1.5 not responding, still trying"},
				{File: "/var/log/messages", Line: 90, Text: "Dec 11 10:02:01 h1 kernel: nfs: server 10.10.1.5 not responding, still trying"},
				{File: "/var/log/messages", Line: 180, Text: "Dec 11 10:04:01 h1 kernel: nfs: server 10.10.1.5 not responding, still trying"},
			},
			wantTag: "OS:스토리지-NFS", wantMin: 85,
		},
		{
			name: "NvidiaXidFatal79",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: NVRM: Xid (PCI:0000:3b:00): 79, pid='<unknown>', GPU has fallen off the bus."},
			},
			wantTag: "HW:GPU-Xid", wantMin: 90,
		},
		{
			name: "MellanoxIBFatal",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: mlx5_core 0000:af:00.0: mlx5_health_try_recover:312:(pid 0): device's health compromised"},
			},
			wantTag: "HW:IB-HCA", wantMin: 90,
		},
		{
			name: "BondingAllDown",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: bond0: now running without any active interface!"},
			},
			wantTag: "OS:네트워크-Bonding", wantMin: 90,
		},
		{
			name: "NetdevWatchdog",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: NETDEV WATCHDOG: ens1f0 (ixgbe): transmit queue 0 timed out"},
			},
			wantTag: "OS:네트워크-NIC행", wantMin: 90,
		},
		{
			name: "EmergencyMode",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 systemd[1]: Entering emergency mode."},
			},
			wantTag: "OS:부팅실패", wantMin: 90,
		},
		{
			name: "SSSDWatchdog",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 sssd[be[LDAP]][1200]: watchdog detected that process is not responding, terminating"},
			},
			wantTag: "OS:데몬-SSSD", wantMin: 90,
		},
		{
			name: "SystemDaemonSegfaultRepeated",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: sshd[2100]: segfault at 0 ip 00007f sp 00007f error 4"},
				{File: "/var/log/messages", Line: 80, Text: "Dec 11 10:01:01 h1 kernel: sshd[2155]: segfault at 0 ip 00007f sp 00007f error 4"},
			},
			wantTag: "OS:핵심데몬크래시", wantMin: 85,
		},
		{
			name: "DmesgCrossConfirmBonus",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: [Hardware Error]: Hardware Error reported on DIMM A1"},
			},
			dmesg:   []string{"[Wed Dec 11 10:00:01 2026] [Hardware Error]: Hardware Error reported on DIMM A1"},
			wantTag: "HW:하드웨어오류", wantMin: 90,
		},
		{
			name: "PreRebootBonus",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 50, Text: "Dec 11 10:00:01 h1 kernel: blk_update_request: I/O error, dev sda, sector 512"},
			},
			reboots: map[string][]int{"/var/log/messages": {120}},
			wantTag: "HW:디스크-I/O", wantMin: 90,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := evaluateLogs(tc.lines, tc.dmesg, tc.reboots, opt, cfg)
			if len(res.Criticals) == 0 {
				t.Fatalf("expected critical tag incident, got 0 (filtered=%d, below=%d)", res.FilteredCount, res.BelowThresholdCount)
			}
			c := res.Criticals[0]
			if c.Tag != tc.wantTag {
				t.Errorf("Tag=%q, want %q", c.Tag, tc.wantTag)
			}
			if c.Confidence < tc.wantMin || c.Confidence > 100 {
				t.Errorf("Confidence=%d, want [%d, 100]", c.Confidence, tc.wantMin)
			}
			if c.Hint == "" {
				t.Error("expected non-empty Hint")
			}
		})
	}
}

func TestFloodCompressionAndInlineDmesgLinking(t *testing.T) {
	cfg := mustCompileDefaultConfig(t)
	opt := Options{RebootDepth: 300, MinScore: 100}

	var lines []RawLogLine
	lines = append(lines, RawLogLine{
		File: "/var/log/messages", Line: 1,
		Text: "Dec 11 03:00:01 gpu01 kernel: nvme nvme0: I/O 412 QID 3 timeout, resetting controller",
	})
	lines = append(lines, RawLogLine{
		File: "/var/log/messages", Line: 2,
		Text: "Dec 11 03:05:00 gpu01 kernel: NVRM: Xid (PCI:0000:3b:00): 79, pid='<unknown>', GPU has fallen off the bus.",
	})
	for i := 0; i < 8; i++ {
		lines = append(lines, RawLogLine{
			File: "/var/log/messages",
			Line: 10 + i*5,
			Text: fmt.Sprintf("Dec 11 03:1%d:00 gpu01 kernel: nfs: server 10.20.1.10 not responding, still trying", i),
		})
	}

	dmesg := []string{
		"[Dec 11 03:00:01] nvme nvme0: I/O 412 QID 3 timeout, resetting controller",
		"[Dec 11 03:20:00] NVRM: Xid (PCI:0000:3b:00): 79, pid='<unknown>', GPU has fallen off the bus.",
		"[Dec 11 03:30:00] pcieport 0000:00:03.0: AER: Fatal error received: 0000:04:00.0",
	}

	res := evaluateLogs(lines, dmesg, nil, opt, cfg)
	if len(res.Criticals) != 3 {
		t.Fatalf("Criticals=%d, want 3 separate tag incidents", len(res.Criticals))
	}
	if !res.HWCrossConfirmed {
		t.Error("expected HWCrossConfirmed=true")
	}

	var foundNFS, foundNVMe, foundXid bool
	for _, c := range res.Criticals {
		switch c.Tag {
		case "OS:스토리지-NFS":
			foundNFS = true
			if c.TotalCount != 8 {
				t.Errorf("NFS TotalCount=%d, want 8", c.TotalCount)
			}
			if c.FirstTime != "Dec 11 03:10:00" || c.LastTime != "Dec 11 03:17:00" {
				t.Errorf("NFS time range=%s~%s", c.FirstTime, c.LastTime)
			}
		case "HW:디스크-NVMe":
			foundNVMe = true
			if len(c.LinkedDmesg) != 1 || !strings.Contains(c.LinkedDmesg[0].Reason, "nvme0") {
				t.Errorf("NVMe LinkedDmesg unexpected: %+v", c.LinkedDmesg)
			}
		case "HW:GPU-Xid":
			foundXid = true
			if len(c.LinkedDmesg) != 1 || !strings.Contains(c.LinkedDmesg[0].Reason, "xid:79") {
				t.Errorf("Xid LinkedDmesg unexpected: %+v", c.LinkedDmesg)
			}
		}
	}
	if !foundNFS || !foundNVMe || !foundXid {
		t.Errorf("missing expected tag incidents: nfs=%v nvme=%v xid=%v", foundNFS, foundNVMe, foundXid)
	}

	if len(res.UnlinkedDmesg) != 1 || res.UnlinkedDmesg[0].Tag != "HW:PCIe-AER" {
		t.Fatalf("UnlinkedDmesg=%+v, want 1 HW:PCIe-AER", res.UnlinkedDmesg)
	}
}

func TestZeroFalsePositives(t *testing.T) {
	cfg := mustCompileDefaultConfig(t)
	opt := Options{RebootDepth: 300, MinScore: 100}

	noise := []RawLogLine{
		{File: "/var/log/messages", Line: 1, Text: "Dec 11 10:00:01 h1 myapp: debug: checking BUG: handler path"},
		{File: "/var/log/messages", Line: 2, Text: "Dec 11 10:00:02 h1 app: level=debug msg=\"test Hardware Error\""},
		{File: "/var/log/messages", Line: 3, Text: "Dec 11 10:00:03 h1 kernel: EDAC MC0: 1 CE memory read error (Corrected error)"},
		{File: "/var/log/messages", Line: 4, Text: "Dec 11 10:00:04 h1 kernel: EDAC MC: Ver: 3.0.0"},
		{File: "/var/log/messages", Line: 5, Text: "Dec 11 10:00:05 h1 kernel: CPU0: Core temperature/speed normal"},
		{File: "/var/log/messages", Line: 6, Text: "Dec 11 10:00:06 h1 kernel: EXT4-fs (sda1): warning: mounting fs with errors, running e2fsck is recommended"},
		{File: "/var/log/messages", Line: 7, Text: "Dec 11 10:00:07 h1 kernel: pcieport 0000:00:01.0: AER: Corrected error received: 0000:01:00.0"},
		{File: "/var/log/messages", Line: 8, Text: "Dec 11 10:00:08 h1 kernel: ixgbe 0000:05:00.1 eth1: NIC Link is Down"},
		{File: "/var/log/messages", Line: 9, Text: "Dec 11 10:00:09 h1 kernel: python3[9911]: segfault at 10 ip 00007f error 4 in libfoo.so"},
		{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:09 h1 kernel: traps: tracker-extract[2483901] general protection fault ip:7f0dac382910 sp:7ffd41399a18 error:0 in libgobject-2.0.so.0.5600.4"},
		{File: "/var/log/messages", Line: 11, Text: "Dec 11 10:00:09 h1 systemd[1]: Started Machine Check Exception Logging Daemon."},
		{File: "/var/log/messages", Line: 12, Text: "Dec 11 10:00:10 h1 kernel: NVRM: Xid (PCI:0000:3b:00): 31, pid=4401, Ch 00000008, intr 00000000"},
		{File: "/var/log/messages", Line: 13, Text: "Dec 11 10:00:11 h1 kernel: NVRM: Xid (PCI:0000:3b:00): 13, pid=4402, Graphics Exception"},
		// 비치명 커널 WARNING 추적 (WARNING: CPU: + Call Trace: + RIP:) -> 반드시 억제
		{File: "/var/log/messages", Line: 20, Text: "Dec 11 10:00:20 h1 kernel: WARNING: CPU: 3 PID: 1234 at net/sched/sch_generic.c:472"},
		{File: "/var/log/messages", Line: 21, Text: "Dec 11 10:00:20 h1 kernel: RIP: 0010:dev_watchdog+0x25c/0x270"},
		{File: "/var/log/messages", Line: 22, Text: "Dec 11 10:00:20 h1 kernel: Call Trace:"},
		// 빈 가상 ODD(sr0) 프로브 오류 -> 광학 드라이브 제외 규칙으로 배제
		{File: "/var/log/messages", Line: 200, Text: "Dec 11 10:05:00 h1 kernel: blk_update_request: I/O error, dev sr0, sector 0"},
		// 단발성 임계미달 I/O 오류 (로컬 블록 디스크 1건, 재부팅/반복/dmesg 교차 없음) -> 임계미달 억제
		{File: "/var/log/messages", Line: 250, Text: "Dec 11 10:06:00 h1 kernel: INFO: task jbd2/dm-0:812 blocked for more than 120 seconds."},
	}

	dmesgNoise := []string{
		"[Dec 11 09:00:00] EDAC MC: Ver: 3.0.0",
		"[Dec 11 09:05:00] mce: Corrected error on CPU 1",
		"[Dec 11 09:10:00] NVRM: Xid (PCI:0000:3b:00): 43, pid=5512, Ch 00000004",
	}

	res := evaluateLogs(noise, dmesgNoise, nil, opt, cfg)
	if len(res.Criticals) != 0 {
		t.Fatalf("expected 0 criticals for warning/noise logs, got %d: %+v", len(res.Criticals), res.Criticals)
	}
	if len(res.UnlinkedDmesg) != 0 {
		t.Fatalf("expected 0 unlinked dmesg criticals, got %d: %+v", len(res.UnlinkedDmesg), res.UnlinkedDmesg)
	}
	if res.FilteredCount == 0 {
		t.Error("expected FilteredCount > 0")
	}
	if res.BelowThresholdCount == 0 {
		t.Error("expected BelowThresholdCount > 0")
	}
}
