package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 실행 중인 프로그램에 괄호 표시 없이 한 번에 몰려 온 입력이 순서대로 가야 한다.
func TestE2ERawBurstOrder(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	var want strings.Builder
	for i := 0; want.Len() < 4000; i++ {
		want.WriteString("abcdefghij"[i%10:i%10+1] + "0123456789"[i/10%10:i/10%10+1])
	}
	p := startGosh(t, 24, 100)
	m := p.mark()
	p.send("sh -c 'stty raw -echo; echo R''EADY; head -c 4000 > " + out + "; stty sane; echo D''ONE'\r")
	if !p.waitFor2(m, "READY", 5*time.Second) {
		t.Fatalf("자식이 준비되지 않음: %q", p.since(m))
	}
	p.send(want.String())
	if !p.waitFor2(m, "DONE", 10*time.Second) {
		t.Fatalf("끝나지 않음: %q", p.since(m))
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(got); s != want.String() {
		i := 0
		for i < len(s) && i < want.Len() && s[i] == want.String()[i] {
			i++
		}
		t.Fatalf("받은 %d바이트, %d번째부터 다름", len(s), i)
	}
}
