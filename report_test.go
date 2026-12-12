package main

import (
	"strings"
	"testing"
)

func TestRenderReportFeaturesAndNoScoreLeak(t *testing.T) {
	opt := Options{
		RebootDepth: 300,
		Threshold:   90,
		MinScore:    100,
		useColor:    true,
	}
	opt.resolveDates()

	reports := []*HostReport{
		{
			Host:      "app-warn-02",
			OSRelease: "Rocky Linux 8.10",
			OSInstall: OSInstallInfo{
				Date: "2025-06-22",
				Warnings: []InstallFileTamper{
					{Path: "/root/anaconda-ks.cfg", Reason: "시스템 기준 설치일(2025-06-22)과 파일 수정일(2026-12-01) 불일치"},
				},
			},
			FilteredCount:       10,
			BelowThresholdCount: 2,
			Sar: &SarResult{
				Days: 1,
				CPU:  SarMetric{Avg: 25.0, Peak: 45.0, Samples: 10},
				Mem:  SarMetric{Avg: 48.0, Peak: 62.0, Samples: 10},
			},
		},
		{
			Host:             "db-crit-03",
			OSRelease:        "Rocky Linux 8.10",
			OSInstall:        OSInstallInfo{Date: "2024-11-05"},
			HWCrossConfirmed: true,
			Criticals: []TagIncident{
				{
					File:       "/var/log/messages",
					Tag:        "HW:메모리-ECC(UE)",
					Group:      "hardware",
					Hint:       "해당 MC/DIMM 슬롯 비보정(UE) 메모리 장애 — 벤더 DIMM 교체 점검 요청 필요",
					Confidence: 100,
					Evidence:   []string{"dmesg 연관 확인", "재부팅 직전 발생"},
					TotalCount: 1,
					Lines: []RawLogLine{
						{File: "/var/log/messages", Line: 2, Text: "Dec 11 02:10:02 db-crit-03 kernel: EDAC MC0: 2 UE memory read error"},
					},
					LinkedDmesg: []DmesgLink{
						{Text: "[Thu Dec 11 02:12:15 2026] EDAC MC0: 2 UE memory read error", Reason: "동일 태그·식별자 일치(mc0)"},
					},
				},
			},
			UnlinkedDmesg: []DmesgIncident{
				{
					Tag:        "HW:PCIe-AER",
					Group:      "hardware",
					Hint:       "PCIe 슬롯/장치 비보정 버스 오류 — 장치 재장착 점검 필요",
					Confidence: 93,
					TotalCount: 1,
					Lines:      []string{"[Thu Dec 11 02:12:20 2026] pcieport 0000:00:03.0: AER: Fatal error received"},
				},
			},
			Sar: &SarResult{
				Days: 2,
				CPU: SarMetric{
					Avg: 68.0, Peak: 98.0, Samples: 6,
					Ranges: []SarRange{{Date: "2026-12-11", Start: "09:00:01", End: "09:10:01", Peak: 98.0}},
				},
				Mem: SarMetric{Avg: 70.0, Peak: 85.0, Samples: 6},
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

	// 내부 점수가 출력에 노출되지 않아야 함
	for _, forbidden := range []string{"점수", "최고점수", "(+100)", "(+40)", "(+30)", "/var/log/anaconda/anaconda.log"} {
		if strings.Contains(plain, forbidden) {
			t.Errorf("report leaked forbidden string %q", forbidden)
		}
	}

	// 필수 출력 요소 확인
	for _, required := range []string{
		"최고의심률",
		"주요태그",
		"90%+ 최신시점",
		"[90%+ 고부하 발생 시점 요약]",
		"2026-12-11 09:00:01~09:10:01 (피크 98.0%)",
		"2025-06-22(!)",
		"[경고] OS 설치일 참조 파일 수정 의심",
		"/root/anaconda-ks.cfg",
		"[HW:메모리-ECC(UE)] 의심 100%",
		"↳ [dmesg 연관: 동일 태그·식별자 일치(mc0)]",
		"[dmesg 단독 검출 (messages 미기록)]",
		"힌트(참고용·추가확인 필수):",
		"반드시 추가 확인 과정을 거쳐 조치하세요",
	} {
		if !strings.Contains(plain, required) {
			t.Errorf("missing required report content %q\nReport:\n%s", required, plain)
		}
	}

	// 요약 블록은 호스트별 상세 리포트 아래에 위치해야 함
	hostPos := strings.Index(plain, "### 호스트:")
	summaryPos := strings.Index(plain, "[전체 요약]")
	highPos := strings.Index(plain, "[90%+ 고부하 발생 시점 요약]")
	if hostPos < 0 || summaryPos < 0 || highPos < 0 {
		t.Fatalf("missing key sections: host=%d summary=%d high=%d", hostPos, summaryPos, highPos)
	}
	if !(hostPos < summaryPos && summaryPos < highPos) {
		t.Errorf("expected summary at bottom after host details: host=%d summary=%d high=%d", hostPos, summaryPos, highPos)
	}
}
