package main

import "testing"

func TestAutostartCheckNonTTY(t *testing.T) {
	// go test 는 터미널이 아니므로 언제나 "안 함"(1) 이어야 한다 (scp·ssh 명령 실행과 같은 경우)
	t.Setenv("GOSH_ACTIVE", "")
	t.Setenv("GOSH_NO_AUTO", "")
	if got := autostartCheck(t.TempDir(), false); got != 1 {
		t.Fatalf("비대화형인데 자동 실행: %d", got)
	}
}
