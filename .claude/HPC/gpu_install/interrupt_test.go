package main

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestCtrlCPress(t *testing.T) {
	t0 := time.Now()
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	var c ctrlC
	for i, s := range []struct {
		ms   int
		want int
	}{
		{0, 1},     // 첫 번째
		{3500, 1},  // 3초가 지나면 다시 첫 번째
		{6500, 2},  // 정확히 3초
		{7000, 3},  // 세 번째 = 전체 취소
		{11000, 1}, // 다시 처음부터
	} {
		if got := c.press(at(s.ms)); got != s.want {
			t.Errorf("%d(%dms): %d", i, s.ms, got)
		}
	}
}

// 5분 넘게 끝나지 않은 서버만 제외하고, 제외한 서버에는 다시 실행하지 않는다.
func TestExcludeSlow(t *testing.T) {
	now := time.Now()
	slow, fast := longCmd(t), longCmd(t)
	done := make(chan error, 2)
	go func() { done <- runHostChild(slow, "hung01") }()
	go func() { done <- runHostChild(fast, "ok01") }()
	for i := 0; len(runningHosts(time.Now(), 0)) < 2; i++ {
		if i > 500 {
			t.Fatal("시작하지 않음")
		}
		time.Sleep(10 * time.Millisecond)
	}
	procs.Lock()
	procs.run[slow] = child{"hung01", now.Add(-6 * time.Minute)}
	procs.Unlock()
	t.Cleanup(func() {
		procs.Lock()
		delete(procs.excluded, "hung01")
		procs.Unlock()
	})
	got := excludeSlow(now)
	if len(got) != 1 || !strings.HasPrefix(got[0], "hung01(6분") || !isExcluded("hung01") || isExcluded("ok01") {
		t.Errorf("제외: %q", got)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("제외한 서버의 프로세스가 끝나지 않음")
	}
	if err := runHostChild(longCmd(t), "hung01"); err == nil {
		t.Error("제외한 서버에 다시 실행됨")
	}
	if r := runningHosts(time.Now(), 0); len(r) != 1 || !strings.HasPrefix(r[0], "ok01(") {
		t.Errorf("다른 서버는 계속 실행: %q", r)
	}
	procs.Lock()
	killGroup(fast)
	procs.Unlock()
	<-done
}

// longCmd 는 30초 동안 끝나지 않는 명령이다.
func longCmd(t *testing.T) *exec.Cmd {
	return exec.Command(findBash(t), "-c", "exec sleep 30")
}
