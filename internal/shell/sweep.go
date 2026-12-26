package shell

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"gosh/internal/rundir"
)

// sweepRuntime 은 끝난 gosh 가 남긴 내 파일을 지운다 (실행 파일 자리와 예전 자리 TMPDIR·/tmp).
// 이름이 gosh 가 만드는 모양이고, 내 것이며, 그 PID 가 없거나 gosh 가 아닌 것만 지운다. 링크는 지우지 않는다.
func sweepRuntime(run string) {
	done := map[string]bool{"": true}
	for _, d := range []string{run, os.TempDir(), "/tmp"} {
		if done[d] {
			continue
		}
		done[d] = true
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			uid, pid, ok := rundir.ParseName(e.Name())
			if !ok || uid != os.Getuid() || !goshGone(pid) {
				continue
			}
			p := filepath.Join(d, e.Name())
			fi, err := os.Lstat(p)
			if err != nil {
				continue
			}
			if st, sok := fi.Sys().(*syscall.Stat_t); !sok || int(st.Uid) != uid {
				continue
			}
			switch {
			case strings.HasPrefix(e.Name(), "gosh-init-"):
				if fi.IsDir() {
					os.RemoveAll(p)
				}
			case fi.Mode().IsRegular():
				os.Remove(p)
			}
		}
	}
}

// goshGone 은 pid 가 없거나 gosh 가 아닌 것이 확실할 때만 참이다.
func goshGone(pid int) bool {
	if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
		return true
	}
	exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return false
	}
	b := filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
	return !strings.HasPrefix(b, "gosh") && !strings.HasPrefix(b, ".gosh.old.")
}
