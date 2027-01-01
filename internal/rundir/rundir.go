// Package rundir 는 gosh 가 실행 중에 만드는 파일(표지·cd·pick·hl·붙여넣기·초기화 사본)의 자리를 정한다.
//
// 자리는 <GOSH_HOME>/run/<서버이름>/ (1777) 이고, 쓸 수 없거나 믿을 수 없으면 예전처럼 TMPDIR(/tmp)을 쓴다.
// 세션은 시작할 때 한 번 정해서 하위 셸에 GOSH_RUN 으로 알린다. GOSH_RUN 이 없으면(예전 버전 세션) 도우미 도구도 /tmp 를 쓴다.
package rundir

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Env 는 하위 셸에 자리를 알리는 환경 변수이다.
const Env = "GOSH_RUN"

// 이 프로세스(gosh 세션)가 쓰는 자리. 비면 TMPDIR.
var current string

// Set 은 이 세션의 자리를 정한다. 빈 값이면 TMPDIR.
func Set(dir string) { current = dir }

// Current 는 Set 으로 정한 값이다 (TMPDIR 을 쓰면 "").
func Current() string { return current }

// Dir 은 이 세션이 파일을 만드는 폴더이다.
func Dir() string {
	if current != "" {
		return current
	}
	return os.TempDir()
}

// ClientDir 은 gosh 안에서 실행된 도구(hl 등)가 부모 gosh 의 파일을 찾는 폴더이다.
func ClientDir() string {
	if d := os.Getenv(Env); filepath.IsAbs(d) {
		return d
	}
	return os.TempDir()
}

// Path 는 <home>/run/<서버이름> 이다. 정할 수 없으면 "".
func Path(home string) string {
	h, err := os.Hostname()
	if err != nil || h == "" || h == "." || h == ".." || strings.ContainsAny(h, "/\x00") || !filepath.IsAbs(home) {
		return ""
	}
	return filepath.Join(home, "run", h)
}

// Prepare 는 자리를 만들거나 확인해서 돌려준다. 쓸 수 없으면 "".
//
// 폴더 주인은 안의 파일 이름을 바꿀 수 있으므로 root 나 GOSH_HOME 주인이 만든 폴더만 쓴다.
// (아무나 만든 폴더를 쓰면 그 사람이 root 의 초기화 파일 사본을 바꿔치기할 수 있다.)
// 그래서 폴더를 새로 만드는 것도 root 와 GOSH_HOME 주인만 한다.
func Prepare(home string) string {
	dir := Path(home)
	if dir == "" {
		return ""
	}
	hfi, err := os.Stat(home)
	if err != nil {
		return ""
	}
	owner := ownerOf(hfi)
	var made []string // 이번에 만든 폴더. 못 쓰게 되면 지운다 (NFS root squash 에서 nobody 폴더가 남지 않게)
	undo := func() string {
		for i := len(made) - 1; i >= 0; i-- {
			os.Remove(made[i]) // 빈 폴더만 지워진다
		}
		return ""
	}
	for _, d := range []string{filepath.Dir(dir), dir} {
		if me := os.Geteuid(); me == 0 || me == owner {
			if os.Mkdir(d, 0700) == nil {
				made = append(made, d)
				os.Chmod(d, os.ModeSticky|0777) // umask 와 관계없이 1777
			}
		}
		if !trusted(d, owner) {
			return undo()
		}
	}
	// NFS root squash 처럼 만든 파일의 주인이 달라지는 곳은 쓰지 않는다
	f, err := os.CreateTemp(dir, ".probe_*")
	if err != nil {
		return undo()
	}
	fi, err := f.Stat()
	f.Close()
	os.Remove(f.Name())
	if err != nil || ownerOf(fi) != os.Getuid() {
		return undo()
	}
	return dir
}

// trusted 는 d 가 링크가 아닌 폴더이고, 주인이 root·GOSH_HOME 주인·나 이며, 남이 쓸 수 있으면 sticky 인지 본다.
func trusted(d string, homeOwner int) bool {
	fi, err := os.Lstat(d)
	if err != nil || !fi.IsDir() {
		return false
	}
	if u := ownerOf(fi); u != 0 && u != homeOwner && u != os.Geteuid() {
		return false
	}
	return fi.Mode().Perm()&0022 == 0 || fi.Mode()&os.ModeSticky != 0
}

func ownerOf(fi os.FileInfo) int {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return -1
}

var kinds = map[string]bool{"cd": true, "hl": true, "hlstate": true, "pick": true, "sess": true, "ver": true}

// ParseName 은 gosh 가 만든 파일 이름에서 주인 uid 와 gosh pid 를 읽는다.
//
//	gosh_<cd|hl|hlstate|pick|sess|ver>_<uid>_<pid>
//	gosh_paste_<uid>_<pid>_<임의>   .gosh_ver_<uid>_<pid>_<임의>   gosh-init-<uid>-<pid>-<임의> (폴더)
func ParseName(name string) (uid, pid int, ok bool) {
	var f []string
	switch {
	case strings.HasPrefix(name, "gosh-init-"):
		f = strings.Split(name[len("gosh-init-"):], "-")
		if len(f) != 3 {
			return 0, 0, false
		}
		f = f[:2]
	case strings.HasPrefix(name, "gosh_paste_"), strings.HasPrefix(name, ".gosh_ver_"):
		p := strings.Split(strings.TrimPrefix(name, "."), "_")
		if len(p) != 5 {
			return 0, 0, false
		}
		f = p[2:4]
	default:
		p := strings.Split(name, "_")
		if len(p) != 4 || p[0] != "gosh" || !kinds[p[1]] {
			return 0, 0, false
		}
		f = p[2:4]
	}
	uid, e1 := strconv.Atoi(f[0])
	pid, e2 := strconv.Atoi(f[1])
	return uid, pid, e1 == nil && e2 == nil && uid >= 0 && pid > 0
}
