package main

import (
	"strings"
	"testing"
)

func TestPrefilterNoGosshDangerWords(t *testing.T) {
	cfg := mustCompileDefaultConfig(t)
	lower := strings.ToLower(cfg.prefilterRE + "|" + cfg.hwPrefiltRE + "|" + cfg.bootRE)
	for _, w := range []string{"reboot", "poweroff", "shutdown", "halt", "init 0", "init 6", "ddc"} {
		if strings.Contains(lower, w) {
			t.Errorf("prefilter contains gossh danger substring %q", w)
		}
	}
}

func mustCompileDefaultConfig(t *testing.T) *Config {
	t.Helper()
	cfg := defaultConfig()
	if err := cfg.compile(); err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	return cfg
}

func TestWeightedCriticalDomains(t *testing.T) {
	cfg := mustCompileDefaultConfig(t)
	opt := Options{RebootDepth: 300, MinScore: 100}

	cases := []struct {
		name      string
		lines     []RawLogLine
		dmesg     []string
		reboots   map[string][]int
		wantGroup string
		wantMin   int
	}{
		{
			name: "KernelPanic",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: Kernel panic - not syncing: Fatal exception"},
			},
			wantGroup: "critical_os", wantMin: 100,
		},
		{
			name: "KernelBUG",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: BUG: unable to handle kernel NULL pointer dereference"},
			},
			wantGroup: "critical_os", wantMin: 100,
		},
		{
			name: "KernelOops",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: Oops: 0002 [#1] SMP NOPTI"},
			},
			wantGroup: "critical_os", wantMin: 100,
		},
		{
			name: "HungTaskRepeated",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: INFO: task jbd2/dm-0:812 blocked for more than 120 seconds."},
				{File: "/var/log/messages", Line: 120, Text: "Dec 11 10:02:01 h1 kernel: INFO: task jbd2/dm-0:812 blocked for more than 120 seconds."},
			},
			wantGroup: "critical_os", wantMin: 100,
		},
		{
			name: "RCUStall",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: INFO: rcu_sched self-detected stall on CPU"},
			},
			wantGroup: "critical_os", wantMin: 100,
		},
		{
			name: "OOMKiller",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: Out of memory: Killed process 4412 (java) total-vm:16384000kB"},
			},
			wantGroup: "critical_os", wantMin: 100,
		},
		{
			name: "CallTracePlusRIP",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: RIP: 0010:ext4_writepages+0x120/0x900"},
				{File: "/var/log/messages", Line: 12, Text: "Dec 11 10:00:01 h1 kernel: Call Trace:"},
			},
			wantGroup: "critical_os", wantMin: 100,
		},
		{
			name: "MCEFatal",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: mce: [Hardware Error]: Machine check events logged"},
			},
			wantGroup: "hardware", wantMin: 100,
		},
		{
			name: "EDACUncorrected",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: EDAC MC0: 1 UE memory read error on CPU_SrcID#0_MC#0"},
			},
			wantGroup: "hardware", wantMin: 100,
		},
		{
			name: "PCIeAERFatal",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: pcieport 0000:00:03.0: AER: Fatal error received: 0000:04:00.0"},
			},
			wantGroup: "hardware", wantMin: 100,
		},
		{
			name: "ThermalCritical",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: CPU0: Package temperature above threshold, cpu clock throttled"},
			},
			wantGroup: "hardware", wantMin: 100,
		},
		{
			name: "IPMIPSUFail",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: ipmi_si: Power supply redundancy lost - critical"},
			},
			wantGroup: "hardware", wantMin: 100,
		},
		{
			name: "XFSShutdown",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: XFS (dm-2): xfs_force_shutdown(0x8) called from line 123"},
			},
			wantGroup: "storage_fs", wantMin: 100,
		},
		{
			name: "EXT4Error",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: EXT4-fs error (device sda1): ext4_find_entry:1536: inode #2"},
			},
			wantGroup: "storage_fs", wantMin: 100,
		},
		{
			name: "NVMeTimeout",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: nvme nvme0: I/O 412 QID 3 timeout, resetting controller"},
			},
			wantGroup: "storage_fs", wantMin: 100,
		},
		{
			name: "MegaRAIDFault",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: megaraid_sas 0000:18:00.0: FW in FAULT state, Fault code:0x2600"},
			},
			wantGroup: "storage_fs", wantMin: 100,
		},
		{
			name: "MDRaidFailure",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: md/raid1:md0: Disk failure on sdb1, disabling device."},
			},
			wantGroup: "storage_fs", wantMin: 100,
		},
		{
			name: "MultipathAllPathsDown",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: device-mapper: multipath: 253:4: Failing path 8:16. all paths down"},
			},
			wantGroup: "storage_fs", wantMin: 100,
		},
		{
			name: "RepeatedBlkUpdateRequest",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: blk_update_request: critical target error, dev nvme0n1, sector 1024"},
				{File: "/var/log/messages", Line: 11, Text: "Dec 11 10:00:02 h1 kernel: blk_update_request: critical target error, dev nvme0n1, sector 2048"},
				{File: "/var/log/messages", Line: 12, Text: "Dec 11 10:00:03 h1 kernel: blk_update_request: critical target error, dev nvme0n1, sector 4096"},
			},
			wantGroup: "storage_fs", wantMin: 100,
		},
		{
			name: "RepeatedNFSHang",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: nfs: server 10.10.1.5 not responding, still trying"},
				{File: "/var/log/messages", Line: 90, Text: "Dec 11 10:02:01 h1 kernel: nfs: server 10.10.1.5 not responding, still trying"},
				{File: "/var/log/messages", Line: 180, Text: "Dec 11 10:04:01 h1 kernel: nfs: server 10.10.1.5 not responding, still trying"},
			},
			wantGroup: "storage_fs", wantMin: 100,
		},
		{
			name: "NvidiaXidFatal79",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: NVRM: Xid (PCI:0000:3b:00): 79, pid='<unknown>', GPU has fallen off the bus."},
			},
			wantGroup: "hpc_gpu_ib", wantMin: 100,
		},
		{
			name: "MellanoxIBFatal",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: mlx5_core 0000:af:00.0: mlx5_health_try_recover:312:(pid 0): device's health compromised"},
			},
			wantGroup: "hpc_gpu_ib", wantMin: 100,
		},
		{
			name: "BondingAllDown",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: bond0: now running without any active interface!"},
			},
			wantGroup: "network", wantMin: 100,
		},
		{
			name: "NetdevWatchdog",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: NETDEV WATCHDOG: ens1f0 (ixgbe): transmit queue 0 timed out"},
			},
			wantGroup: "network", wantMin: 100,
		},
		{
			name: "EmergencyMode",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 systemd[1]: Entering emergency mode."},
			},
			wantGroup: "system_daemon", wantMin: 100,
		},
		{
			name: "SSSDWatchdog",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 sssd[be[LDAP]][1200]: watchdog detected that process is not responding, terminating"},
			},
			wantGroup: "system_daemon", wantMin: 100,
		},
		{
			name: "SystemDaemonSegfaultRepeated",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: sshd[2100]: segfault at 0 ip 00007f sp 00007f error 4"},
				{File: "/var/log/messages", Line: 80, Text: "Dec 11 10:01:01 h1 kernel: sshd[2155]: segfault at 0 ip 00007f sp 00007f error 4"},
			},
			wantGroup: "system_daemon", wantMin: 100,
		},
		{
			name: "DmesgCrossConfirmBonus",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:01 h1 kernel: [Hardware Error]: Hardware Error reported on DIMM A1"},
			},
			dmesg:     []string{"[Wed Dec 11 10:00:01 2026] [Hardware Error]: Hardware Error reported on DIMM A1"},
			wantGroup: "hardware", wantMin: 100,
		},
		{
			name: "PreRebootBonus",
			lines: []RawLogLine{
				{File: "/var/log/messages", Line: 50, Text: "Dec 11 10:00:01 h1 kernel: blk_update_request: I/O error, dev sda, sector 512"},
			},
			reboots:   map[string][]int{"/var/log/messages": {120}},
			wantGroup: "storage_fs", wantMin: 100,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := evaluateLogs(tc.lines, tc.dmesg, tc.reboots, opt, cfg)
			if len(res.Criticals) == 0 {
				t.Fatalf("expected critical cluster, got 0 (filtered=%d, below=%d)", res.FilteredCount, res.BelowThresholdCount)
			}
			c := res.Criticals[0]
			if c.PrimaryGroup != tc.wantGroup {
				t.Errorf("PrimaryGroup=%q, want %q", c.PrimaryGroup, tc.wantGroup)
			}
			if c.Score < tc.wantMin {
				t.Errorf("Score=%d, want >=%d", c.Score, tc.wantMin)
			}
		})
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
		{File: "/var/log/messages", Line: 10, Text: "Dec 11 10:00:10 h1 kernel: NVRM: Xid (PCI:0000:3b:00): 31, pid=4401, Ch 00000008, intr 00000000"},
		{File: "/var/log/messages", Line: 11, Text: "Dec 11 10:00:11 h1 kernel: NVRM: Xid (PCI:0000:3b:00): 13, pid=4402, Graphics Exception"},
		// 비치명 커널 WARNING 추적 (WARNING: CPU: + Call Trace: + RIP:) -> 반드시 억제
		{File: "/var/log/messages", Line: 20, Text: "Dec 11 10:00:20 h1 kernel: WARNING: CPU: 3 PID: 1234 at net/sched/sch_generic.c:472"},
		{File: "/var/log/messages", Line: 21, Text: "Dec 11 10:00:20 h1 kernel: RIP: 0010:dev_watchdog+0x25c/0x270"},
		{File: "/var/log/messages", Line: 22, Text: "Dec 11 10:00:20 h1 kernel: Call Trace:"},
		// 단발성 I/O 오류 (재부팅/반복/dmesg 교차 없음 -> 60점 < 100)
		{File: "/var/log/messages", Line: 200, Text: "Dec 11 10:05:00 h1 kernel: blk_update_request: I/O error, dev sr0, sector 0"},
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
	if len(res.DmesgCriticals) != 0 {
		t.Fatalf("expected 0 dmesg criticals, got %d: %+v", len(res.DmesgCriticals), res.DmesgCriticals)
	}
	if res.FilteredCount == 0 {
		t.Error("expected FilteredCount > 0")
	}
	if res.BelowThresholdCount == 0 {
		t.Error("expected BelowThresholdCount > 0")
	}
}
