package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	vmStopAfterMisses = 3   // 연속 3회 DNS 미등록 시 해당 ESXi 탐색 종료
	vmMaxPerEsxi      = 200 // 와일드카드 DNS 무한 탐색 방지 상한
	vmProbeBatchSize  = 3   // ESXi당 동시 조회 배치 크기 (0대 ESXi에서 3회만 조회)
	vmDNSWorkers      = 32  // 전체 동시 DNS 조회 워커 상한
	vmEsxiWorkers     = 8   // 동시 탐색할 ESXi 수 상한
)

// dnsLookupHostFn 은 DNS 조회 구현(단위 테스트에서 교체 가능).
var dnsLookupHostFn = func(ctx context.Context, host string) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}

// DetectESXi 는 설정값이 없는 호스트들에 `uname` 을 실행해
// 출력에 "VMkernel" 이 있으면 ESXi 로 판정한다.
func DetectESXi(cfg *Config, hosts []string) map[string]bool {
	res := map[string]bool{}
	if len(hosts) == 0 {
		return res
	}
	lines, _, _ := runGossh(cfg, hosts, "uname", true, "ESXi 판별", nil)
	for _, h := range hosts {
		if strings.Contains(strings.ToLower(strings.Join(lines[h], "\n")), "vmkernel") {
			res[h] = true
		}
	}
	return res
}

// vmName 은 ESXi 호스트네임으로 VM 이름을 만든다: <esxi>ev01, <esxi>ev02, ...
func vmName(esxi string, n int) string {
	return fmt.Sprintf("%sev%02d", esxi, n)
}

func isTimeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// dnsResolvable 은 host 가 DNS(또는 /etc/hosts)로 해석되는지 확인한다.
// 일시적인 DNS 지연(타임아웃)이면 1회 재시도한다.
func dnsResolvable(host string) bool {
	for attempt := 0; attempt < 2; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		addrs, err := dnsLookupHostFn(ctx, host)
		cancel()
		if err == nil && len(addrs) > 0 {
			return true
		}
		if attempt == 0 && isTimeoutErr(err) {
			continue
		}
		return false
	}
	return false
}

// discoverVMsForEsxi 는 단일 ESXi 에 대해 ev01 부터 배치 단위로 DNS 조회해
// 연속 stopAfter 회 미등록 시 해당 ESXi 의 최대 VM 에 도달한 것으로 보고 탐색을 종료한다.
func discoverVMsForEsxi(esxi string, lookup func(string) bool, stopAfter, maxPerEsxi, batchSize int) (vms []string, maxNum int, hitCap bool) {
	if stopAfter <= 0 || maxPerEsxi <= 0 || batchSize <= 0 {
		return nil, 0, false
	}
	misses := 0
	for start := 1; start <= maxPerEsxi; start += batchSize {
		end := start + batchSize - 1
		if end > maxPerEsxi {
			end = maxPerEsxi
		}
		count := end - start + 1
		batchRes := make([]bool, count)
		var wg sync.WaitGroup
		for idx := 0; idx < count; idx++ {
			wg.Add(1)
			go func(slot, num int) {
				defer wg.Done()
				batchRes[slot] = lookup(vmName(esxi, num))
			}(idx, start+idx)
		}
		wg.Wait()

		for idx := 0; idx < count; idx++ {
			n := start + idx
			if batchRes[idx] {
				vms = append(vms, vmName(esxi, n))
				maxNum = n
				misses = 0
				continue
			}
			misses++
			if misses >= stopAfter {
				return vms, maxNum, false
			}
		}
	}
	return vms, maxNum, true
}

// discoverVMs 는 ESXi 목록 전체에 대해 등록된 VM 을 병렬 동적 탐색한다.
// dnsSem 은 개별 DNS 조회 리프 호출에서만 점유해 워커 간 데드락을 방지한다.
func discoverVMs(esxiHosts []string, lookup func(string) bool) (vmNames []string, vmsByEsxi map[string][]string) {
	vmsByEsxi = make(map[string][]string, len(esxiHosts))
	if len(esxiHosts) == 0 {
		return nil, vmsByEsxi
	}

	type esxiDiscovery struct {
		vms    []string
		maxNum int
		hitCap bool
	}
	results := make([]esxiDiscovery, len(esxiHosts))

	dnsSem := make(chan struct{}, vmDNSWorkers)
	limitedLookup := func(name string) bool {
		dnsSem <- struct{}{}
		defer func() { <-dnsSem }()
		return lookup(name)
	}

	jobs := make(chan int, len(esxiHosts))
	for i := range esxiHosts {
		jobs <- i
	}
	close(jobs)

	var doneEsxi int64
	var foundVMs int64
	start := time.Now()
	done := make(chan struct{})
	var tickerWG sync.WaitGroup
	if progressInterval > 0 {
		tickerWG.Add(1)
		go func() {
			defer tickerWG.Done()
			tk := time.NewTicker(progressInterval)
			defer tk.Stop()
			for {
				select {
				case <-done:
					return
				case <-tk.C:
					elapsed := int(time.Since(start).Seconds())
					fmt.Fprintf(os.Stderr, "[진행] VM 탐색: %d/%d ESXi 완료 (VM %d대 발견, %ds)\n",
						atomic.LoadInt64(&doneEsxi), len(esxiHosts), atomic.LoadInt64(&foundVMs), elapsed)
				}
			}
		}()
	}

	workers := vmEsxiWorkers
	if workers > len(esxiHosts) {
		workers = len(esxiHosts)
	}
	var workerWG sync.WaitGroup
	for w := 0; w < workers; w++ {
		workerWG.Add(1)
		go func() {
			defer workerWG.Done()
			for idx := range jobs {
				vms, maxNum, hitCap := discoverVMsForEsxi(
					esxiHosts[idx], limitedLookup, vmStopAfterMisses, vmMaxPerEsxi, vmProbeBatchSize,
				)
				results[idx] = esxiDiscovery{vms: vms, maxNum: maxNum, hitCap: hitCap}
				atomic.AddInt64(&doneEsxi, 1)
				atomic.AddInt64(&foundVMs, int64(len(vms)))
			}
		}()
	}
	workerWG.Wait()
	close(done)
	tickerWG.Wait()

	overallMax := 0
	for i, e := range esxiHosts {
		r := results[i]
		if r.hitCap {
			fmt.Fprintf(os.Stderr, "[warn] ESXi %s: VM 탐색 상한(%d대) 도달 — 와일드카드 DNS 여부 확인\n", e, vmMaxPerEsxi)
		}
		if r.maxNum > overallMax {
			overallMax = r.maxNum
		}
		if len(r.vms) > 0 {
			vmsByEsxi[e] = r.vms
			vmNames = append(vmNames, r.vms...)
		}
	}

	elapsed := int(time.Since(start).Seconds())
	if len(vmNames) > 0 {
		fmt.Fprintf(os.Stderr, "[info] VM 탐색 완료: ESXi %d대 -> VM %d대 발견 (최대 ev%02d, %ds)\n",
			len(esxiHosts), len(vmNames), overallMax, elapsed)
	} else {
		fmt.Fprintf(os.Stderr, "[info] VM 탐색 완료: ESXi %d대 -> 발견된 VM 없음 (%ds)\n",
			len(esxiHosts), elapsed)
	}
	return vmNames, vmsByEsxi
}

// SurveyVMs 는 각 ESXi 의 VM(<esxi>ev01~)을 DNS 로 동적 탐색해 설정값·인프라망·O/X 를 수집하고 행 목록을 만든다.
//   - ev01 부터 연속 3회 DNS 미등록이면 해당 ESXi 탐색 종료(상한 200대).
//   - 미응답 VM 은 인프라망 조사를 건너뛰고, 타임아웃 VM 은 1회 재조사(retry_timeout 적용)한다.
//   - 위치/상태·O·X 기준 위치는 소속 ESXi(표1)의 값을 상속한다.
//   - 어떤 ESXi 의 조사 대상 VM 이 하나도 없으면(전부 미해석) 그 ESXi 이름으로 "접속불가" 1행.
func SurveyVMs(cfg *Config, esxiHosts []string, assets map[string]AssetRow) [][]string {
	vmNames, vmsByEsxi := discoverVMs(esxiHosts, dnsResolvable)

	collected := map[string]CollectResult{}
	infra := map[string]InfraResult{}
	if len(vmNames) > 0 {
		collected = CollectWithProgress(cfg, vmNames, "VM 설정값(appl)", nil)

		var infraTargets []string
		for _, v := range vmNames {
			if collected[v].Reached {
				infraTargets = append(infraTargets, v)
			}
		}
		infra = CollectInfraWithStage(cfg, infraTargets, "VM 인프라망")

		// 타임아웃 VM 재조사 (1회 제한, retry_timeout 설정 시 적용)
		var retry []string
		for _, v := range vmNames {
			if collected[v].Note == "타임아웃" {
				retry = append(retry, v)
			}
		}
		if len(retry) > 0 {
			rcfg := *cfg
			if cfg.GosshRetryTimeout > 0 {
				rcfg.GosshTimeout = cfg.GosshRetryTimeout
			}
			fmt.Fprintf(os.Stderr, "[info] VM 재조사 %d대 (타임아웃, timeout=%ds)\n", len(retry), rcfg.GosshTimeout)
			rc := CollectWithProgress(&rcfg, retry, "VM 재조사(appl)", nil)
			var retryInfra []string
			for _, v := range retry {
				if rc[v].Reached {
					retryInfra = append(retryInfra, v)
				}
			}
			ri := CollectInfraWithStage(&rcfg, retryInfra, "VM 재조사(인프라망)")
			for _, v := range retry {
				collected[v] = rc[v]
				if r, ok := ri[v]; ok {
					infra[v] = r
				}
			}
		}
	}

	var rows [][]string
	for _, e := range esxiHosts {
		loc := assets[e].Location
		st := assets[e].Status

		var esxiRows [][]string
		for _, v := range vmsByEsxi[e] {
			c := collected[v]
			var configCell, mark string
			var notes []string
			switch {
			case !c.Reached:
				notes = append(notes, c.Note) // 접속불가 / 타임아웃 / gossh 실행 실패
			case c.ConfigValue == "":
				configCell, mark = "없음", "없음"
			default:
				configCell = c.ConfigValue
				m, mn := ApplStatus(cfg.Mounts, c.ConfigValue, loc)
				mark = m
				if mn != "" {
					notes = append(notes, mn)
				}
			}
			ir := infra[v]
			if ir.Note != "" {
				notes = append(notes, ir.Note) // 예: "인프라 스크립트 없음" (파일 A 와 동일하게 표기)
			}
			esxiRows = append(esxiRows, []string{
				v, loc, st, configCell, ir.Value, mark, strings.Join(notes, "; "),
			})
		}

		if len(esxiRows) == 0 {
			// 조사할 수 있는 VM 이 하나도 없음
			rows = append(rows, []string{e, loc, st, "", "", "", "접속불가"})
			continue
		}
		rows = append(rows, esxiRows...)
	}
	return rows
}
