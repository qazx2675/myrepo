package main

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func resetPace(t *testing.T) {
	t.Helper()
	f := func() {
		pace.Lock()
		pace.pool, pace.user, pace.buf, pace.keys, pace.tui, pace.off = nil, 0, "", false, false, false
		pace.why, pace.note = "", nil
		pace.Unlock()
	}
	f()
	pace.off = true // 시험에서는 표준입력을 읽지 않는다
	t.Cleanup(f)
}

func TestPaceStep(t *testing.T) {
	for _, c := range []struct{ n, up, down int }{{1, 2, 0}, {9, 10, 8}, {10, 15, 9}, {12, 15, 10}, {45, 50, 40}, {50, 60, 45}, {100, 110, 90}, {104, 110, 100}} {
		if u, d := paceStep(c.n, true), paceStep(c.n, false); u != c.up || d != c.down {
			t.Errorf("%d: +%d -%d, 기대 +%d -%d", c.n, u, d, c.up, c.down)
		}
	}
}

func paceKeys(s string) {
	for _, r := range s {
		paceKey(r)
	}
}

func TestPaceKeys(t *testing.T) {
	resetPace(t)
	if paceKey('+') {
		t.Fatal("처리하는 단계가 없는데 키를 받음")
	}
	p := newPool(100, 5)
	defer p.done()
	for _, c := range []struct {
		in   string
		want int
	}{{"+", 110}, {"--", 90}, {"20\r", 20}, {"7\x1b", 20}, {"999\r", 300}, {"+", 300}, {"0", 300}, {"15\x7f\r", 1}, {"-", 1}, {"5\r", 5}} {
		if paceKeys(c.in); p.limit != c.want {
			t.Errorf("%q → %d, 기대 %d", c.in, p.limit, c.want)
		}
	}
	for _, r := range []rune{'\r', 0x1b, 0x7f, 'q', 'a'} {
		if paceKey(r) {
			t.Errorf("%q: 숫자를 입력하는 중이 아닌데 키를 가로챔", r)
		}
	}
	if s := paceText(); s != "" {
		t.Errorf("키를 받지 않는 실행인데 안내가 나옴: %s", s)
	}
	pace.keys = true
	if s := paceText(); !strings.Contains(s, "동시 5") || !strings.Contains(s, "+/-") {
		t.Error(s)
	}
	paceKeys("12")
	if s := paceText(); !strings.Contains(s, "→ 12_") {
		t.Error(s)
	}
}

// 줄이면 새 서버만 덜 시작하고, 늘리면 바로 더 시작한다. 다음 단계도 그 수로 시작한다. 모든 서버를 한 번씩 처리한다.
func TestPaceChangesRunning(t *testing.T) {
	resetPace(t)
	var cur, seen int32
	gate := make(chan struct{})
	var mu sync.Mutex
	did := map[int]int{}
	fin := make(chan struct{})
	go func() {
		defer close(fin)
		sweepHosts(60, 10, 0, func(i int) hostOutcome {
			atomic.AddInt32(&cur, 1)
			<-gate
			atomic.AddInt32(&cur, -1)
			mu.Lock()
			did[i]++
			mu.Unlock()
			return outLoggedIn
		}, func(int) { t.Error("건너뜀") })
	}()
	wait := func(n int32) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if seen = atomic.LoadInt32(&cur); seen == n {
				time.Sleep(20 * time.Millisecond)
				if seen = atomic.LoadInt32(&cur); seen == n {
					return
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("동시 %d, 기대 %d", seen, n)
	}
	wait(10)
	paceKeys("25\r")
	wait(25)
	paceKeys("3\r")
	time.Sleep(30 * time.Millisecond)
	wait(25) // 이미 시작한 것은 그대로
	for i := 0; i < 24; i++ {
		gate <- struct{}{}
	}
	wait(3)
	close(gate)
	<-fin
	if len(did) != 60 {
		t.Fatalf("%d대 처리", len(did))
	}
	for i, n := range did {
		if n != 1 {
			t.Errorf("%d번을 %d번 처리", i, n)
		}
	}
	p := newPool(100, 5)
	defer p.done()
	if p.limit != 3 {
		t.Errorf("다음 단계가 %d 로 시작", p.limit)
	}
}

// 첫 확인(한 대씩)은 수를 올려도 한 대씩이다 (계정 잠금 방지).
func TestPaceKeepsWarmup(t *testing.T) {
	resetPace(t)
	var cur, most, skipped int32
	sweepHosts(50, 10, 3, func(i int) hostOutcome {
		paceKeys("50\r")
		if n := atomic.AddInt32(&cur, 1); n > most {
			most = n
		}
		time.Sleep(time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return outAuthFail
	}, func(int) { atomic.AddInt32(&skipped, 1) })
	if most != 1 || skipped != 47 {
		t.Fatalf("동시 %d, 건너뜀 %d", most, skipped)
	}
}
