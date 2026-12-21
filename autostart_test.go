package main

import "testing"

func TestHostMatches(t *testing.T) {
	pats := []string{"svr*", "db0[1-3]"}
	cases := map[string]bool{
		"svr1": true, "svr2.example.com": true, "SVR10": true, "web1": false,
		"db02": true, "db04": false, "mysvr1": false, "": false,
	}
	for h, want := range cases {
		if _, got := hostMatches(h, pats); got != want {
			t.Errorf("%q: got %v want %v", h, got, want)
		}
	}
}

func TestAutostartCheckNonTTY(t *testing.T) {
	// go test 는 터미널이 아니므로 언제나 "안 함"(1) 이어야 한다 (scp·ssh 명령 실행과 같은 경우)
	t.Setenv("GOSH_ACTIVE", "")
	t.Setenv("GOSH_NO_AUTO", "")
	if got := autostartCheck(t.TempDir(), false); got != 1 {
		t.Fatalf("비대화형인데 자동 실행: %d", got)
	}
}
