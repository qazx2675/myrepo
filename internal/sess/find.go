package sess

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gosh/internal/rundir"
)

// 다른 창 찾기: gosh -split 의 왼쪽 목록에서 다른 창을 누르면, 그 창의 gosh 가 제 화면과 제목에 잠깐 표시한다.
//
//	부탁: /tmp/gosh_find_<uid>_<pid> 를 만들고 SIGWINCH 를 보낸다
//	      (파일이 비어 있지 않으면 표시를 그만두라는 부탁이다)
//	대답: 받은 쪽이 그 파일을 지운다. 지우지 않으면 이 기능이 없는 판이다
//
// SIGWINCH 는 모르는 프로그램에는 아무 일도 아니고 예전 gosh 에는 "크기를 다시 봐라" 일 뿐이라, 어느 것도 죽지 않는다.

// CapFind 는 이 부탁을 받는 세션의 표시다.
const CapFind = "find"

const (
	findMax  = 1500 * time.Millisecond // 대답을 기다리는 시간
	findLive = 5 * time.Second         // 이보다 오래된 부탁은 버린다
)

func findPath(pid int) string {
	return "/tmp/gosh_find_" + strconv.Itoa(os.Getuid()) + "_" + strconv.Itoa(pid)
}

// Mine 은 pid 가 지금 살아 있는 내 gosh 인지이다.
func Mine(pid int) bool {
	d := "/proc/" + strconv.Itoa(pid)
	b, err := os.ReadFile(d + "/comm")
	if err != nil || !strings.HasPrefix(string(b), "gosh") {
		return false
	}
	fi, err := os.Stat(d)
	if err != nil {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// Look 은 pid 의 표지를 읽는다.
func Look(pid int) (Marker, bool) {
	p, ok := readStat("/proc", pid)
	if !ok {
		return Marker{}, false
	}
	for _, d := range []string{rundir.Dir(), rundir.ClientDir(), os.TempDir(), "/tmp"} {
		if m, ok := readMarker(d, os.Getuid(), pid, p.Start); ok {
			return m, true
		}
	}
	return Marker{}, false
}

// Ask 는 pid 의 창에 표시(on)나 그만두기를 부탁하고 받았는지 돌려준다. 받지 못하면 부탁을 거둔다.
func Ask(pid int, on bool) bool {
	p := findPath(pid)
	os.Remove(p) // 지난번에 남은 내 것 (남의 것이면 /tmp 에서 지워지지 않고 아래에서 실패한다)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return false
	}
	if !on {
		f.WriteString("end")
	}
	f.Close()
	defer os.Remove(p)
	if syscall.Kill(pid, syscall.SIGWINCH) != nil {
		return false
	}
	for end := time.Now().Add(findMax); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return true
		}
	}
	return false
}

// Asked 는 이 창을 찾는 부탁이 와 있는지 보고, 있으면 받는다. on 이 거짓이면 그만두라는 부탁이다.
func Asked() (on, ok bool) {
	p := findPath(os.Getpid())
	fi, err := os.Lstat(p)
	if err != nil {
		return false, false
	}
	st, mine := fi.Sys().(*syscall.Stat_t)
	if !mine || int(st.Uid) != os.Getuid() || !fi.Mode().IsRegular() {
		return false, false
	}
	return fi.Size() == 0, os.Remove(p) == nil && time.Since(fi.ModTime()) < findLive
}
