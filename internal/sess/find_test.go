package sess

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// 부탁은 받는 쪽이 파일을 지워야 대답이 된다. 모르는 프로그램은 죽지 않고 파일도 남지 않는다.
func TestAsk(t *testing.T) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGWINCH)
	defer signal.Stop(c)
	ok := make(chan bool, 1)
	for _, on := range []Find{FindOn, FindEnd, FindLong} {
		go func() { <-c; g, o := Asked(); ok <- o && g == on }()
		if !Ask(os.Getpid(), on) || !<-ok {
			t.Error("부탁을 못 받음", on)
		}
	}
	if _, o := Asked(); o {
		t.Error("두 번 받음")
	}
	p := exec.Command("sleep", "9")
	if err := p.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { p.Process.Kill(); p.Wait() }()
	if Mine(p.Process.Pid) {
		t.Error("gosh 가 아닌 것을 gosh 로 봄")
	}
	if Ask(p.Process.Pid, FindOn) {
		t.Error("모르는 프로그램이 대답함")
	}
	if p.Process.Signal(syscall.Signal(0)) != nil {
		t.Error("모르는 프로그램이 죽음")
	}
	if _, err := os.Lstat(findPath(p.Process.Pid, FindOn)); err == nil {
		t.Error("부탁 파일이 남음")
	}
	// 오래된 부탁은 버린다
	f := findPath(os.Getpid(), FindOn)
	os.WriteFile(f, nil, 0600)
	old := time.Now().Add(-time.Minute)
	os.Chtimes(f, old, old)
	if _, o := Asked(); o {
		t.Error("오래된 부탁을 받음")
	}
	if _, err := os.Lstat(f); err == nil {
		t.Error("오래된 부탁이 남음")
	}
}
