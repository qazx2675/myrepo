package xclip

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// startX 는 보이지 않는 X 서버를 띄운다. 없으면 시험을 건너뛴다.
func startX(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("Xvfb 없음")
	}
	for _, d := range []string{":91", ":92", ":93"} {
		cmd := exec.Command(p, d, "-screen", "0", "200x200x24", "-nolisten", "tcp")
		if cmd.Start() != nil {
			continue
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		for i := 0; i < 50; i++ {
			if c, _, _, err := dial(d); err == nil {
				c.Close()
				return d
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	t.Skip("X 서버를 띄울 수 없음")
	return ""
}

func TestCopyPaste(t *testing.T) {
	d := startX(t)
	a, b := &Clip{Display: d}, &Clip{Display: d}
	defer a.Close()
	defer b.Close()
	if s, err := b.Get(false); s != "" || err != nil {
		t.Errorf("아무것도 없을 때 %q %v", s, err)
	}
	long := strings.Repeat("한글과 abc 가 섞인 긴 줄\n", 30000) // 나눠 보낼 만큼 길다
	for _, v := range []string{"svr0001 한글", "", long, "끝"} {
		if err := a.Set(v); err != nil {
			t.Fatal(err)
		}
		for _, p := range []bool{true, false} {
			if s, err := b.Get(p); s != v || err != nil {
				t.Errorf("primary=%v: %d 글자를 넣고 %d 글자를 읽음 (%v)", p, len(v), len(s), err)
			}
		}
	}
	// 다른 쪽이 새로 복사하면 그쪽 글을 읽는다
	if err := b.Set("새 글"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if s, err := a.Get(false); s != "새 글" {
		t.Errorf("다른 프로그램이 복사한 뒤 %q %v", s, err)
	}
	// 들고 있던 쪽이 사라지면 비고, 다시 쓸 수 있다
	b.Close()
	time.Sleep(50 * time.Millisecond)
	if s, _ := a.Get(false); s != "" {
		t.Errorf("들고 있던 쪽이 끝난 뒤 %q", s)
	}
	if err := b.Set("다시"); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.Get(true); s != "다시" {
		t.Errorf("다시 접속한 뒤 %q", s)
	}
}

func TestNoDisplay(t *testing.T) {
	for _, d := range []string{"", ":9999", "localhost:1"} {
		if (&Clip{Display: d}).Set("a") == nil {
			t.Errorf("DISPLAY=%q 인데 복사됨", d)
		}
	}
}
