package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

func runProgressReporter(label string, total int, doneCnt, okCnt, failCnt *int64, out io.Writer) func() {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	start := time.Now()
	st := newStyler(out)
	isTTY := false
	if f, ok := out.(*os.File); ok {
		if fi, err := f.Stat(); err == nil {
			isTTY = (fi.Mode() & os.ModeCharDevice) != 0
		}
	}
	fmtFail := func(f int64) string {
		s := fmt.Sprintf("실패: %d", f)
		if f > 0 {
			return st.Red(s)
		}
		return s
	}

	go func() {
		defer wg.Done()
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				d := atomic.LoadInt64(doneCnt)
				o := atomic.LoadInt64(okCnt)
				f := atomic.LoadInt64(failCnt)
				if isTTY {
					fmt.Fprintf(out, "\r  [%s] %d/%d 완료 (성공: %d, %s, 경과: %.1fs)          \n",
						label, d, total, o, fmtFail(f), time.Since(start).Seconds())
				} else {
					fmt.Fprintf(out, "  [%s] %d/%d 완료 (성공: %d, %s, 경과: %.1fs)\n",
						label, d, total, o, fmtFail(f), time.Since(start).Seconds())
				}
				return
			case <-ticker.C:
				if isTTY {
					d := atomic.LoadInt64(doneCnt)
					o := atomic.LoadInt64(okCnt)
					f := atomic.LoadInt64(failCnt)
					fmt.Fprintf(out, "\r  [%s] %d/%d 진행 중 (성공: %d, %s, 경과: %.1fs)   ",
						label, d, total, o, fmtFail(f), time.Since(start).Seconds())
				}
			}
		}
	}()
	return func() {
		close(stop)
		wg.Wait()
	}
}

// DiscoverFleet 은 첫 연결 가능 장비 1대로 사전 인증(Warmup)을 검증한 뒤
// 나머지 장비를 fanout 수만큼 고루틴 워커풀로 병렬 조회한다.
// 401/403 인증 실패 시 나머지 수백 대의 iLO 계정 잠금을 방지하기 위해 즉시 중단한다.
func DiscoverFleet(
	ctx context.Context,
	hosts []string,
	user, pass string,
	fanout int,
	dialTimeout, reqTimeout, writeTimeout time.Duration,
	progressOut io.Writer,
) ([]ServerInventory, error) {
	total := len(hosts)
	results := make([]ServerInventory, total)
	if total == 0 {
		return results, nil
	}

	var doneCnt, okCnt, failCnt int64
	stopProg := runProgressReporter("조회", total, &doneCnt, &okCnt, &failCnt, progressOut)

	// Warmup: 첫 응답(또는 최대 5대 순차 확인)에서 AUTH_FAIL 이 나오면 즉시 전체 중단
	startIdx := 0
	for i := 0; i < total && i < 5; i++ {
		c := NewClient(hosts[i], user, pass, dialTimeout, reqTimeout, writeTimeout)
		inv := DiscoverHost(ctx, c)
		c.Close()
		results[i] = inv
		atomic.AddInt64(&doneCnt, 1)
		startIdx = i + 1
		if inv.Status == StatusAuthFail {
			atomic.AddInt64(&failCnt, 1)
			stopProg()
			return results[:startIdx], fmt.Errorf("인증 실패(%s): %s — 계정/비밀번호를 확인하세요 (대량 잠금 방지를 위해 나머지 %d대 조회 중단)", inv.IP, inv.Error, total-startIdx)
		}
		if inv.Status == StatusOK {
			atomic.AddInt64(&okCnt, 1)
			break
		}
		atomic.AddInt64(&failCnt, 1)
	}

	if startIdx >= total {
		stopProg()
		return results, nil
	}

	workers := fanout
	if workers > total-startIdx {
		workers = total - startIdx
	}
	if workers < 1 {
		workers = 1
	}

	jobs := make(chan int, total-startIdx)
	for i := startIdx; i < total; i++ {
		jobs <- i
	}
	close(jobs)

	var authStop int32
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if atomic.LoadInt32(&authStop) == 1 {
					results[idx] = ServerInventory{
						IP:     hosts[idx],
						Status: "SKIPPED",
						Error:  "인증 실패 차단에 의해 건너뜀",
					}
					atomic.AddInt64(&doneCnt, 1)
					atomic.AddInt64(&failCnt, 1)
					continue
				}
				c := NewClient(hosts[idx], user, pass, dialTimeout, reqTimeout, writeTimeout)
				inv := DiscoverHost(ctx, c)
				c.Close()
				results[idx] = inv
				atomic.AddInt64(&doneCnt, 1)
				if inv.Status == StatusOK {
					atomic.AddInt64(&okCnt, 1)
				} else {
					atomic.AddInt64(&failCnt, 1)
					if inv.Status == StatusAuthFail {
						atomic.StoreInt32(&authStop, 1)
					}
				}
			}
		}()
	}
	wg.Wait()
	stopProg()

	if atomic.LoadInt32(&authStop) == 1 {
		for _, inv := range results {
			if inv.Status == StatusAuthFail {
				return results, fmt.Errorf("인증 실패 감지(%s): %s", inv.IP, inv.Error)
			}
		}
	}
	return results, nil
}

func ApplyFleet(
	ctx context.Context,
	plans []ServerPlan,
	user, pass string,
	fanout int,
	dialTimeout, reqTimeout, writeTimeout time.Duration,
	progressOut io.Writer,
) []ApplyResult {
	total := len(plans)
	results := make([]ApplyResult, total)
	if total == 0 {
		return results
	}

	var doneCnt, okCnt, failCnt int64
	stopProg := runProgressReporter("적용", total, &doneCnt, &okCnt, &failCnt, progressOut)

	workers := fanout
	if workers > total {
		workers = total
	}
	if workers < 1 {
		workers = 1
	}

	jobs := make(chan int, total)
	for i := 0; i < total; i++ {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				p := plans[idx]
				if p.Status == "CONFLICT" {
					results[idx] = ApplyResult{
						IP:         p.IP,
						Model:      p.Model,
						Generation: p.Generation,
						PowerState: p.PowerState,
						Backend:    p.Backend,
						Status:     "SKIPPED",
						Stage:      "PLAN",
						ErrorCode:  "CONFLICT",
						Message:    p.Reason,
					}
					atomic.AddInt64(&doneCnt, 1)
					continue
				}
				if p.Status != "READY" && p.Status != "READY_WITH_DELETE" {
					stage := p.Stage
					if stage == "" {
						stage = "PLAN"
					}
					code := p.ErrorCode
					if code == "" {
						code = "PLAN_ERROR"
					}
					results[idx] = ApplyResult{
						IP:         p.IP,
						Model:      p.Model,
						Generation: p.Generation,
						PowerState: p.PowerState,
						Backend:    p.Backend,
						Status:     "FAILED",
						Stage:      stage,
						ErrorCode:  code,
						Message:    p.Reason,
					}
					atomic.AddInt64(&doneCnt, 1)
					atomic.AddInt64(&failCnt, 1)
					continue
				}
				c := NewClient(p.IP, user, pass, dialTimeout, reqTimeout, writeTimeout)
				res := ApplyHost(ctx, c, p)
				c.Close()
				results[idx] = res
				atomic.AddInt64(&doneCnt, 1)
				if res.Status == "APPLIED" || res.Status == "REBOOT_REQUIRED" {
					atomic.AddInt64(&okCnt, 1)
				} else {
					atomic.AddInt64(&failCnt, 1)
				}
			}
		}()
	}
	wg.Wait()
	stopProg()
	return results
}

func RebootFleet(
	ctx context.Context,
	targets []ServerPlan,
	user, pass string,
	fanout int,
	dialTimeout, reqTimeout, writeTimeout time.Duration,
	progressOut io.Writer,
) []ApplyResult {
	total := len(targets)
	results := make([]ApplyResult, total)
	if total == 0 {
		return results
	}

	var doneCnt, okCnt, failCnt int64
	stopProg := runProgressReporter("재부팅", total, &doneCnt, &okCnt, &failCnt, progressOut)

	workers := fanout
	if workers > total {
		workers = total
	}
	if workers < 1 {
		workers = 1
	}

	jobs := make(chan int, total)
	for i := 0; i < total; i++ {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				t := targets[idx]
				c := NewClient(t.IP, user, pass, dialTimeout, reqTimeout, writeTimeout)
				res := RebootHost(ctx, c, t)
				c.Close()
				results[idx] = res
				atomic.AddInt64(&doneCnt, 1)
				if res.Status == "APPLIED" {
					atomic.AddInt64(&okCnt, 1)
				} else {
					atomic.AddInt64(&failCnt, 1)
				}
			}
		}()
	}
	wg.Wait()
	stopProg()
	return results
}
