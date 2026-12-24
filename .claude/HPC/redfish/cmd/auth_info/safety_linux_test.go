//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// openPty 는 os.Stdin 을 가짜 터미널로 바꾸고 반대쪽(키보드)을 돌려줍니다.
func openPty(t *testing.T) *os.File {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	var unlock, n int32
	syscall.Syscall(syscall.SYS_IOCTL, m.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock)))
	syscall.Syscall(syscall.SYS_IOCTL, m.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n)))
	sl, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	old := os.Stdin
	os.Stdin = sl
	t.Cleanup(func() { os.Stdin = old; sl.Close(); m.Close() })
	return m
}

// typeLines 는 잠시 뒤부터 한 줄씩 칩니다 (질문이 나온 뒤에 치는 것과 같음).
func typeLines(m *os.File, lines ...string) {
	go func() {
		for _, l := range lines {
			time.Sleep(300 * time.Millisecond)
			m.WriteString(l + "\n")
		}
	}()
}

func TestAskDropsTypedAhead(t *testing.T) {
	m := openPty(t)
	c := newConsole(func() {})
	defer c.close()
	m.WriteString("y\n") // 질문 전에 친 y
	time.Sleep(100 * time.Millisecond)
	typeLines(m, "")
	if c.ask("덮어쓸까요?") {
		t.Fatal("미리 친 y 가 답이 됨")
	}
	typeLines(m, "y")
	if !c.ask("덮어쓸까요?") {
		t.Fatal("질문 뒤에 친 y")
	}
}

// 비밀번호 저장(encrypt.sh)이 실패하면 앞에서 바꾼 ID 를 되돌린다.
func TestMenuRestoresOnEncryptFail(t *testing.T) {
	m := openPty(t)
	d := t.TempDir()
	wd, _ := os.Getwd()
	os.Chdir(d)
	defer os.Chdir(wd)
	rf := filepath.Join(d, "rf.conf")
	t.Setenv("RF_TOOL_CONF", rf)
	write := func(p, s string) { os.WriteFile(p, []byte(s), 0o600) }
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	s := newState(rrTable(t, rrLine("a", "u1", "PRESENT")), d)
	c := newConsole(func() {})
	defer c.close()

	write("encrypt.sh", "exit 1\n")
	write(rf, "dell_user=old\n")
	typeLines(m, "dell", "new", "y")
	if err := s.menuItem(c, "1", row{}, nil); err == nil || read(rf) != "dell_user=old\n" {
		t.Fatal(err, read(rf))
	}
	// user1 은 저장, user2 에서 실패: user1 의 새 ID 는 남긴다
	write("encrypt.sh", "[ \"$1\" != 2 ]\n")
	write("bios.conf", "user=o1\nuser2=o2\n")
	typeLines(m, "n1", "n2", "", "y", "y", "y")
	err := s.menuItem(c, "3", row{}, nil)
	if got := read("bios.conf"); err == nil || got != "user=n1\nuser2=o2\n" || !strings.Contains(err.Error(), "되돌렸습니다") {
		t.Fatal(err, got)
	}
}
