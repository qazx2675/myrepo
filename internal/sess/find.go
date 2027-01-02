package sess

import (
	"os"
	"path/filepath"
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
//	      /tmp/gosh_long_<uid>_<pid> 는 하고 있는 표시를 끝까지 깜빡이라는 부탁이다. 1.35.6 까지는 이 이름을 모른다
//	대답: 받은 쪽이 그 파일을 지운다. 지우지 않으면 이 기능이 없는 판이다
//
// SIGWINCH 는 모르는 프로그램에는 아무 일도 아니고 예전 gosh 에는 "크기를 다시 봐라" 일 뿐이라, 어느 것도 죽지 않는다.

// CapFind 는 이 부탁을 받는 세션의 표시다.
const CapFind = "find"

// Find 는 부탁하는 것이다.
type Find int

const (
	FindOn   Find = iota // 표시해 달라
	FindEnd              // 그만두라
	FindLong             // 하고 있는 표시를 끝까지 깜빡여라
)

const (
	findMax  = 1500 * time.Millisecond // 대답을 기다리는 시간
	findLive = 5 * time.Second         // 이보다 오래된 부탁은 버린다
)

func findPath(pid int, req Find) string {
	n := "find"
	if req == FindLong {
		n = "long"
	}
	return "/tmp/gosh_" + n + "_" + strconv.Itoa(os.Getuid()) + "_" + strconv.Itoa(pid)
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
	dirs := []string{rundir.Dir(), rundir.ClientDir(), os.TempDir(), "/tmp"}
	if exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe"); err == nil { // <설치경로>/bin/gosh
		dirs = append(dirs, rundir.Path(filepath.Dir(filepath.Dir(exe))))
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if m, ok := readMarker(d, os.Getuid(), pid, p.Start); ok {
			return m, true
		}
	}
	return Marker{}, false
}

// Ask 는 pid 의 창에 req 를 부탁하고 받았는지 돌려준다. 받지 못하면 부탁을 거둔다.
func Ask(pid int, req Find) bool {
	p := findPath(pid, req)
	os.Remove(p) // 지난번에 남은 내 것 (남의 것이면 /tmp 에서 지워지지 않고 아래에서 실패한다)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return false
	}
	if req == FindEnd {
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

// Asked 는 이 창을 찾는 부탁이 와 있는지 보고, 있으면 받는다.
func Asked() (Find, bool) {
	if req, ok := asked(FindOn); ok {
		return req, true
	}
	return asked(FindLong)
}

func asked(req Find) (Find, bool) {
	p := findPath(os.Getpid(), req)
	fi, err := os.Lstat(p)
	if err != nil {
		return 0, false
	}
	st, mine := fi.Sys().(*syscall.Stat_t)
	if !mine || int(st.Uid) != os.Getuid() || !fi.Mode().IsRegular() {
		return 0, false
	}
	if req == FindOn && fi.Size() > 0 {
		req = FindEnd
	}
	return req, os.Remove(p) == nil && time.Since(fi.ModTime()) < findLive
}
