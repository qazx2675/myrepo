package main

import (
	"strings"
	"testing"
)

func TestRenderReportANSIStripAndAlignment(t *testing.T) {
	opt := Options{
		RebootDepth: 300,
		Threshold:   90,
		MinScore:    100,
		useColor:    true,
	}
	opt.resolveDates()

	reports := []*HostReport{
		{
			Host:            "web-ok-01",
			OSRelease:       "Rocky Linux 8.10",
			OSInstallDate:   "2025-03-14",
			OSInstallSource: "/var/log/anaconda/anaconda.log",
			FilteredCount:   4,
			Sar: &SarResult{
				Days: 1,
				CPU:  SarMetric{Avg: 12.5, Peak: 45.0, Samples: 10},
				Mem:  SarMetric{Avg: 35.0, Peak: 52.0, Samples: 10},
			},
		},
		{
			Host:            "db-crit-02",
			OSRelease:       "Rocky Linux 8.10",
			OSInstallDate:   "2024-11-02",
			OSInstallSource: "/var/log/anaconda/anaconda.log",
			HWCrossConfirmed: true,
			Criticals: []IncidentCluster{
				{
					File:         "/var/log/messages",
					StartLine:    100,
					EndLine:      101,
					PrimaryGroup: "critical_os",
					Score:        140,
					Factors: []ScoreFactor{
						{Label: "커널 패닉(+100)", Points: 100},
						{Label: "재부팅 직전(+40)", Points: 40},
					},
					Lines: []RawLogLine{{File: "/var/log/messages", Line: 100, Text: "Kernel panic - not syncing"}},
				},
			},
		},
	}

	colored := RenderReport(reports, opt)
	if !strings.Contains(colored, "\033[") {
		t.Error("expected ANSI escape sequences when useColor=true")
	}

	plain := stripANSI(colored)
	if strings.Contains(plain, "\033[") {
		t.Error("stripANSI left ANSI sequences behind")
	}
	if !strings.Contains(plain, "2025-03-14 (/var/log/anaconda/anaconda.log)") {
		t.Error("missing OS install date in report")
	}
	if !strings.Contains(plain, "점수 140") {
		t.Error("missing score breakdown in report")
	}
	if !strings.Contains(plain, "경고/오탐 제외 4건") {
		t.Error("missing filtered false-positive count")
	}
}
