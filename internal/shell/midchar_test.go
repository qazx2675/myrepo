package shell

import (
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// 프로그램 출력은 아무 데서나 잘려 온다. 글자나 제어열 중간에 상태줄이 끼어들면 그 글자가 화면에서 사라진다.
func TestStatusNotInsideChar(t *testing.T) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer m.Close()
	fd := int(m.Fd())
	for _, alt := range []bool{false, true} {
		for _, in := range []string{"줄 삭제 끝", "é─", "a\x1b[1;31m가😀b"} {
			for cut := 1; cut < len(in); cut++ {
				setWinsize(fd, 30, 100)
				s := &Session{mode: mRunning, alt: alt, statusOn: true, rows: 24, cols: 80, ttyFd: fd, ptmFd: fd}
				s.handleOutput([]byte(in[:cut]))
				s.needStatus = true
				s.afterOutput()
				if alt {
					s.resize()
				}
				s.handleOutput([]byte(in[cut:]))
				s.afterOutput()
				if g := s.out.String(); !utf8.ValidString(g) {
					t.Errorf("alt=%v %q 를 %d 에서 자름: %q", alt, in, cut, g)
				}
				if !strings.Contains(s.out.String(), "\x1b8") {
					t.Errorf("alt=%v %q 를 %d 에서 자름: 상태줄을 안 그림", alt, in, cut)
				}
				if alt && s.rows != 30 {
					t.Errorf("alt=%v %q 를 %d 에서 자름: 크기를 안 맞춤", alt, in, cut)
				}
			}
		}
	}
}

// 글자가 끝나지 않은 채 멈춘 출력(다른 글자 체계, 깨진 파일)이 상태줄을 붙잡아 두지 않는다.
func TestStatusAfterBrokenChar(t *testing.T) {
	s := &Session{mode: mRunning, statusOn: true, rows: 24, cols: 80}
	s.handleOutput([]byte("\xc7\xd1\xb1\xdb\xec"))
	s.needStatus = true
	s.afterOutput()
	if s.out.Len() > 10 {
		t.Fatal("기다리지 않음")
	}
	if d := time.Until(s.nextDeadline()); d > time.Second {
		t.Errorf("다시 볼 시각이 너무 늦음: %v", d)
	}
	s.lastOut = s.lastOut.Add(-time.Second)
	s.onTimer()
	if s.out.Len() < 20 {
		t.Error("상태줄을 안 그림")
	}
}
