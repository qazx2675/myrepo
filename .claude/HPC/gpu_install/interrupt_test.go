package main

import (
	"testing"
	"time"
)

func TestCtrlCPress(t *testing.T) {
	t0 := time.Now()
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	var c ctrlC
	for i, s := range []struct {
		ms   int
		want bool
	}{
		{0, false},    // 첫 번째
		{3500, false}, // 3초가 지나면 다시 첫 번째
		{7000, false}, // 또 3초 초과
		{10000, true}, // 정확히 3초
	} {
		if got := c.press(at(s.ms)); got != s.want {
			t.Errorf("%d(%dms): %v", i, s.ms, got)
		}
	}
}
