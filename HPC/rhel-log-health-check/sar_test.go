package main

import "testing"

func TestParseSar(t *testing.T) {
	out := `===SAR 2026-12-10===
--CPU--
Linux 4.18.0 (host) 	12/10/2026 	_x86_64_	(4 CPU)

00:00:01        CPU     %user     %nice   %system   %iowait    %steal     %idle
00:10:01        all      5.00      0.00      3.00      0.00      0.00     92.00
00:20:01        all     40.00      0.00     55.00      0.00      0.00      5.00
00:30:01        all     50.00      0.00     48.00      0.00      0.00      2.00
00:40:01        all     30.00      0.00     20.00      0.00      0.00     50.00
Average:        all     31.25      0.00     31.50      0.00      0.00     37.25
--MEM--
00:00:01    kbmemfree   kbavail kbmemused  %memused  kbbuffers
00:10:01       100000    200000    300000     95.00      1000
00:20:01       500000    600000    100000     40.00      1000
`
	res := parseSar(out, 90)
	if res.Days != 1 {
		t.Fatalf("Days=%d, want 1", res.Days)
	}
	// CPU usage = 100-idle: 8, 95, 98, 50 => avg 62.75, 2 samples >=90 consecutive => 1 range
	if res.CPU.Samples != 4 {
		t.Errorf("CPU.Samples=%d, want 4", res.CPU.Samples)
	}
	if res.CPU.Avg < 62.7 || res.CPU.Avg > 62.8 {
		t.Errorf("CPU.Avg=%.2f, want ~62.75", res.CPU.Avg)
	}
	if len(res.CPU.Ranges) != 1 {
		t.Fatalf("CPU.Ranges=%d, want 1", len(res.CPU.Ranges))
	}
	rg := res.CPU.Ranges[0]
	if rg.Start != "00:20:01" || rg.End != "00:30:01" {
		t.Errorf("CPU range=%s~%s, want 00:20:01~00:30:01", rg.Start, rg.End)
	}
	if rg.Peak < 97.9 || rg.Peak > 98.1 {
		t.Errorf("CPU peak=%.1f, want ~98", rg.Peak)
	}
	// MEM: 95 (>=90), 40 => avg 67.5, 1 range single sample
	if res.Mem.Samples != 2 {
		t.Errorf("Mem.Samples=%d, want 2", res.Mem.Samples)
	}
	if len(res.Mem.Ranges) != 1 {
		t.Fatalf("Mem.Ranges=%d, want 1", len(res.Mem.Ranges))
	}
	if res.Mem.Ranges[0].Start != "00:10:01" || res.Mem.Ranges[0].Start != res.Mem.Ranges[0].End {
		t.Errorf("Mem range=%s~%s, want single 00:10:01", res.Mem.Ranges[0].Start, res.Mem.Ranges[0].End)
	}
}
