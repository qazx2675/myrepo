package sess

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// 이 파일만 다른 프로세스에 신호를 보낸다. 부르는 쪽은 Collect 가 돌려준 세션만 넘긴다.
//
// 신호는 한 프로세스에게만, 보내기 직전에 같은 프로세스인지(시작 틱·주인·실행 파일) 다시 본 뒤 보낸다.
// 커널이 pidfd 를 지원하면 확인하는 동안 그 프로세스를 붙잡아 PID 재사용을 완전히 막는다.

// SigUpgrade 는 교체 요청이다. 능력(upgrade)을 표지에 적은 세션에만 보낸다.
const SigUpgrade = syscall.SIGUSR1

var (
	ErrGone   = errors.New("이미 끝남")
	ErrDenied = errors.New("다른 사용자의 세션")
	errOther  = errors.New("그 세션이 아님")
)

// Request 는 접속을 끊지 않는 교체를 요청한다. 돌려주는 seq 보다 큰 Marker.Seq 의 상태가 이번 요청의 답이다.
func Request(s Session) (seq int, err error) {
	err = signalSession(s, SigUpgrade, func() error {
		m, ok := markerSoon(s)
		if !ok || !(Session{Caps: m.Caps}).HasCap(CapUpgrade) {
			return errors.New("교체를 지원하지 않는 세션")
		}
		seq = m.Seq
		return nil
	})
	return seq, err
}

// Status 는 요청한 세션의 표지를 다시 읽는다. alive=false 면 그 세션은 끝났다.
func Status(s Session) (m Marker, alive bool) {
	if !Alive(s) {
		return m, false
	}
	m, _ = markerSoon(s)
	return m, true
}

// markerSoon 은 표지를 다시 읽되 멈춘 파일시스템에 붙잡히지 않는다.
func markerSoon(s Session) (m Marker, ok bool) {
	ch := look(lookKey("m", s.PID, s.Start), func() func() (Marker, bool) {
		m, ok := readMarker(s.tmp, s.UID, s.PID, s.Start)
		return func() (Marker, bool) { return m, ok }
	})
	select {
	case r := <-ch:
		return r()
	case <-time.After(probeWait / 4):
		return m, false
	}
}

// Stop 은 세션을 끝낸다. force=false 는 SIGTERM (gosh 가 하위 셸을 끊고 터미널을 되돌린 뒤 끝남), true 는 SIGKILL.
func Stop(s Session, force bool) error {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	return signalSession(s, sig, nil)
}

// Alive 는 그 프로세스가 아직 있는지 본다 (좀비는 끝난 것).
func Alive(s Session) bool {
	st := readSmall(filepath.Join("/proc", strconv.Itoa(s.PID), "stat"))
	p, ok := parseStat(st)
	if !ok || p.Start != s.Start {
		return false
	}
	f := strings.Fields(st[strings.LastIndexByte(st, ')')+1:])
	return f[0] != "Z" && f[0] != "X"
}

func signalSession(s Session, sig syscall.Signal, also func() error) error {
	if me := os.Getuid(); me != 0 && s.UID != me {
		return ErrDenied
	}
	if s.PID <= 1 || s.Start == 0 || s.PID == os.Getpid() {
		return errOther
	}
	fd, err := unix.PidfdOpen(s.PID, 0)
	if err == unix.ESRCH {
		return ErrGone
	}
	if err == nil {
		defer unix.Close(fd)
	} else {
		fd = -1 // 옛 커널: 아래 확인 직후에 보내는 것으로 대신한다
	}
	if also != nil {
		if err := also(); err != nil {
			return err
		}
	}
	if err := verify(s); err != nil {
		return err
	}
	if fd >= 0 {
		err = unix.PidfdSendSignal(fd, sig, nil, 0)
	}
	if fd < 0 || err == unix.ENOSYS {
		err = syscall.Kill(s.PID, sig)
	}
	if err == syscall.ESRCH {
		return ErrGone
	}
	return err
}

// verify 는 Collect 때 본 그 gosh 가 맞는지 다시 본다.
func verify(s Session) error {
	if !Alive(s) {
		return ErrGone
	}
	dir := filepath.Join("/proc", strconv.Itoa(s.PID))
	uid := -1
	for _, l := range strings.Split(readSmall(filepath.Join(dir, "status")), "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "Uid:" {
			uid, _ = strconv.Atoi(f[1])
			break
		}
	}
	if exe, _ := os.Readlink(filepath.Join(dir, "exe")); uid != s.UID || !isGoshExe(exe) {
		return errOther
	}
	if !Alive(s) { // 위에서 읽은 것이 같은 프로세스의 것이었는지
		return ErrGone
	}
	return nil
}
