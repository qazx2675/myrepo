package sess

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestMain 은 아래 시험이 "gosh" 라는 이름으로 복사해 띄운 시험 파일이면 잠만 잔다.
// 시스템의 sleep 을 복사하면 여러 명령을 한 파일에 담은 배포판에서 이름이 달라 바로 끝난다.
func TestMain(m *testing.M) {
	if os.Getenv("GOSH_TEST_SLEEP") != "" {
		time.Sleep(time.Minute)
		return
	}
	os.Exit(m.Run())
}

// 시작 틱·주인·실행 파일·능력 중 하나라도 다르면 신호를 보내지 않는다.
func TestSignalOnlyVerified(t *testing.T) {
	src, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	run := func(name string) (Session, *exec.Cmd) {
		exe := filepath.Join(dir, name)
		b, _ := os.ReadFile(src)
		if err := os.WriteFile(exe, b, 0755); err != nil {
			t.Fatal(err)
		}
		c := exec.Command(exe)
		c.Env = append(os.Environ(), "GOSH_TEST_SLEEP=1")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Process.Kill(); c.Wait() })
		p, ok := parseStat(readSmall("/proc/" + strconv.Itoa(c.Process.Pid) + "/stat"))
		if !ok {
			t.Fatal("stat")
		}
		return Session{PID: c.Process.Pid, Start: p.Start, UID: os.Getuid(), tmp: dir}, c
	}
	s, c := run("gosh")
	alive := func(what string) {
		t.Helper()
		if !Alive(s) {
			t.Fatalf("%s: 신호가 감", what)
		}
	}
	bad := s
	bad.Start++
	if err := Stop(bad, true); err != ErrGone {
		t.Errorf("시작 틱: %v", err)
	}
	alive("시작 틱")
	bad = s
	bad.UID++
	if err := Stop(bad, true); err == nil {
		t.Error("주인이 다른데 성공")
	}
	alive("주인")
	if _, err := Request(s); err == nil {
		t.Error("능력이 없는데 요청함") // SIGUSR1 의 기본 동작은 종료다
	}
	alive("능력")
	o, _ := run("other")
	if err := Stop(o, true); err == nil || !Alive(o) {
		t.Errorf("gosh 가 아닌데 신호가 감: %v", err)
	}
	if err := Stop(Session{PID: 1, Start: 1}, false); err == nil {
		t.Error("PID 1")
	}
	if err := Stop(s, false); err != nil {
		t.Fatal(err)
	}
	c.Wait()
	if err := Stop(s, false); err != ErrGone {
		t.Errorf("끝난 뒤: %v", err)
	}
}
