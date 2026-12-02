package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// confRelPath 는 실행 파일이 있는 디렉터리 기준 설정 파일 경로다.
const confRelPath = "conf/conf.toml"

// infraCol 은 TSV 행에서 인프라망 컬럼 인덱스다 (hostname,위치,상태,설정값,[인프라망],appl,특이사항).
const infraCol = 4

// splitSDC 는 rows 중 인프라망 값이 "SDC" 인 행을 sdc 로 옮기고 나머지를 rest 로 돌려준다.
func splitSDC(sdc, rows [][]string) (outSDC, rest [][]string) {
	outSDC = sdc
	for _, r := range rows {
		if len(r) > infraCol && strings.TrimSpace(r[infraCol]) == sdcInfraValue {
			outSDC = append(outSDC, r)
		} else {
			rest = append(rest, r)
		}
	}
	return outSDC, rest
}

func confPath() string {
	exe, err := os.Executable()
	if err != nil {
		return confRelPath
	}
	return filepath.Join(filepath.Dir(exe), confRelPath)
}

// buildMainRows 는 수집된 결과를 표2 TSV 행 목록으로 조립한다.
// 조사 중간(result_progress.tsv)과 최종(result_*.tsv)이 동일한 형식을 유지한다.
func buildMainRows(cfg *Config, hostnames []string, assets map[string]AssetRow, collected map[string]CollectResult, esxiSet map[string]bool, infra map[string]InfraResult) (rows [][]string, okCnt, failCnt int) {
	rows = make([][]string, 0, len(hostnames))
	for _, h := range hostnames {
		a := assets[h]

		// ESXi 물리장비: 인프라·설정값 조사를 하지 않고 모두 "없음" 으로, 비고는 "esxi"
		if esxiSet[h] {
			rows = append(rows, []string{h, a.Location, a.Status, "없음", "없음", "없음", "esxi"})
			okCnt++
			continue
		}

		c := collected[h]

		var notes []string
		if c.Note != "" {
			notes = append(notes, c.Note)
		}

		var configCell, mark, mnote string
		switch {
		case !c.Reached:
			// 접속불가/조사중 등 — 사유는 특이사항에 있음. 설정값/판정은 공란.
		case c.ConfigValue == "":
			configCell = "없음"
			mark = "없음"
		default:
			configCell = c.ConfigValue
			mark, mnote = ApplStatus(cfg.Mounts, c.ConfigValue, a.Location)
		}
		if mnote != "" {
			notes = append(notes, mnote)
		}

		ir := infra[h]
		if ir.Note != "" {
			notes = append(notes, ir.Note)
		}

		if c.Note == "" {
			okCnt++
		} else {
			failCnt++
		}

		rows = append(rows, []string{
			h, a.Location, a.Status, configCell, ir.Value, mark, strings.Join(notes, "; "),
		})
	}
	return rows, okCnt, failCnt
}

func main() {
	cfg, err := LoadConfig(confPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, "[error] conf 로드 실패:", err)
		os.Exit(1)
	}

	hostnames, assets, err := LoadAsset(cfg.AssetFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "[error] 자산양식 로드 실패:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "[info] 조사 대상 %d대\n", len(hostnames))

	progressPath := strings.TrimSpace(os.Getenv("SURVEY_PROGRESS_FILE"))
	managedByWrapper := progressPath != ""
	if !managedByWrapper {
		progressPath = "result_progress.tsv"
	}
	fmt.Fprintf(os.Stderr, "[info] 중간 결과 파일: %s\n", progressPath)

	saveProgress := func(stage string, col map[string]CollectResult, esxi map[string]bool, inf map[string]InfraResult) {
		rows, _, _ := buildMainRows(cfg, hostnames, assets, col, esxi, inf)
		if werr := WriteTSVAtomic(progressPath, rows); werr != nil {
			fmt.Fprintf(os.Stderr, "[warn] 중간 결과 저장 실패(%s): %v\n", stage, werr)
		}
	}

	collected := CollectWithProgress(cfg, hostnames, "설정값(appl)", func(partial map[string]CollectResult) {
		saveProgress("설정값(appl)", partial, nil, nil)
	})
	saveProgress("설정값(appl) 완료", collected, nil, nil)

	// 설정값이 "없음"(응답 O) 인 호스트 → uname 으로 ESXi(VMkernel) 판별
	var noneHosts []string
	for _, h := range hostnames {
		if c := collected[h]; c.Reached && c.ConfigValue == "" {
			noneHosts = append(noneHosts, h)
		}
	}
	esxiSet := DetectESXi(cfg, noneHosts)
	if len(noneHosts) > 0 {
		saveProgress("ESXi 판별 완료", collected, esxiSet, nil)
	}

	// 인프라 조사는 ESXi 물리장비 및 접속 실패(미응답) 호스트를 제외하고 진행한다
	var infraHosts []string
	for _, h := range hostnames {
		if !esxiSet[h] && collected[h].Reached {
			infraHosts = append(infraHosts, h)
		}
	}
	infra := CollectInfra(cfg, infraHosts)
	saveProgress("인프라망 완료", collected, esxiSet, infra)

	// 일반서버(표1) 재조사: DNS 미등록/타임아웃 은 1회 더 시도.
	// 재조사는 답을 더 기다리도록 retry_timeout(설정 시)을 쓴다(VM 타임아웃 재조사에도 적용).
	var retryHosts []string
	for _, h := range hostnames {
		if esxiSet[h] {
			continue
		}
		switch collected[h].Note {
		case "DNS 미등록", "타임아웃":
			retryHosts = append(retryHosts, h)
		}
	}
	if len(retryHosts) > 0 {
		rcfg := *cfg
		if cfg.GosshRetryTimeout > 0 {
			rcfg.GosshTimeout = cfg.GosshRetryTimeout
		}
		fmt.Fprintf(os.Stderr, "[info] 재조사 %d대 (DNS 미등록/타임아웃, timeout=%ds)\n", len(retryHosts), rcfg.GosshTimeout)
		for h, r := range Collect(&rcfg, retryHosts) {
			collected[h] = r
		}

		// 1차에서 타임아웃/DNS 미등록이라 ESXi 판별을 못 한 호스트가 있다.
		// 재조사에서 응답했고 설정값이 없으면 여기서 다시 ESXi 를 판별한다.
		var retryNone []string
		for _, h := range retryHosts {
			if c := collected[h]; c.Reached && c.ConfigValue == "" {
				retryNone = append(retryNone, h)
			}
		}
		for h := range DetectESXi(&rcfg, retryNone) {
			esxiSet[h] = true
		}

		// 인프라 조사는 여기서도 ESXi 및 접속 실패 호스트를 제외한다
		var retryInfra []string
		for _, h := range retryHosts {
			if !esxiSet[h] && collected[h].Reached {
				retryInfra = append(retryInfra, h)
			}
		}
		for h, r := range CollectInfra(&rcfg, retryInfra) {
			infra[h] = r
		}
		saveProgress("재조사 완료", collected, esxiSet, infra)
	}

	ts := time.Now().Format("20060102_1504")

	rows, okCnt, failCnt := buildMainRows(cfg, hostnames, assets, collected, esxiSet, infra)

	// 인프라망 == "SDC" 인 행은 result_sdc 로 분리 (A/B/SDC 호스트 중복 없음)
	var sdcRows [][]string
	sdcRows, rows = splitSDC(sdcRows, rows)

	out := fmt.Sprintf("result_%s.tsv", ts)
	if err := WriteTSV(out, rows); err != nil {
		fmt.Fprintln(os.Stderr, "[error] 결과 파일 저장 실패:", err)
		os.Exit(1)
	}
	if !managedByWrapper {
		_ = os.Remove(progressPath)
	}
	fmt.Fprintf(os.Stderr, "[info] 완료: 성공 %d / 실패 %d -> %s\n", okCnt, failCnt, out)

	// ESXi 가 있으면 그 VM(<esxi>ev01~자동 탐색)을 별도 파일로 조사
	if len(esxiSet) > 0 {
		var esxiHosts []string
		for _, h := range hostnames {
			if esxiSet[h] {
				esxiHosts = append(esxiHosts, h)
			}
		}
		vmRows := SurveyVMs(cfg, esxiHosts, assets)
		sdcRows, vmRows = splitSDC(sdcRows, vmRows)
		if len(vmRows) > 0 {
			vmOut := fmt.Sprintf("result_vm_%s.tsv", ts)
			if err := WriteTSV(vmOut, vmRows); err != nil {
				fmt.Fprintln(os.Stderr, "[error] VM 결과 파일 저장 실패:", err)
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "[info] VM 조사: ESXi %d대 -> %s (%d행)\n", len(esxiHosts), vmOut, len(vmRows))
		}
	}

	if len(sdcRows) > 0 {
		sdcOut := fmt.Sprintf("result_sdc_%s.tsv", ts)
		if err := WriteTSV(sdcOut, sdcRows); err != nil {
			fmt.Fprintln(os.Stderr, "[error] SDC 결과 파일 저장 실패:", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "[info] SDC 분리: %s (%d행)\n", sdcOut, len(sdcRows))
	}
}
