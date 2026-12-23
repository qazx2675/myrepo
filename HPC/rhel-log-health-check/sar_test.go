package main

import "testing"

func TestParseSarSortedAndAMPM(t *testing.T) {
	// 날짜가 역순으로 들어와도 날짜 오름차순으로 정렬되고, AM/PM 컬럼 오프셋이 정상 처리되어야 함
	out := `===SAR 2026-12-11===
--CPU--
Linux 4.18.0 (host) 	12/11/2026 	_x86_64_	(4 CPU)

12:00:01 AM     CPU     %user     %nice   %system   %iowait    %steal     %idle
12:10:01 AM     all      5.00      0.00      3.00      0.00      0.00     92.00
01:20:01 PM     all     60.00      0.00     35.00      0.00      0.00      5.00
--MEM--
12:00:01 AM kbmemfree   kbavail kbmemused  %memused  kbbuffers
12:10:01 AM    500000    600000    100000     40.00      1000
===SAR 2026-12-10===
--CPU--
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
	if res.Days != 2 {
		t.Fatalf("Days=%d, want 2", res.Days)
	}
	if res.CPU.Samples != 6 {
		t.Errorf("CPU.Samples=%d, want 6", res.CPU.Samples)
	}
	if res.CPU.Peak < 97.9 || res.CPU.Peak > 98.1 {
		t.Errorf("CPU.Peak=%.1f, want ~98.0", res.CPU.Peak)
	}
	if len(res.CPU.Ranges) != 2 {
		t.Fatalf("CPU.Ranges=%d, want 2", len(res.CPU.Ranges))
	}
	if res.CPU.Ranges[0].Date != "2026-12-10" || res.CPU.Ranges[1].Date != "2026-12-11" {
		t.Errorf("CPU ranges not sorted chronologically: %+v", res.CPU.Ranges)
	}
	if res.CPU.Ranges[1].Start != "01:20:01 PM" {
		t.Errorf("AM/PM timestamp mismatch: %q", res.CPU.Ranges[1].Start)
	}
	if res.Mem.Peak < 94.9 || res.Mem.Peak > 95.1 {
		t.Errorf("Mem.Peak=%.1f, want ~95.0", res.Mem.Peak)
	}
}
