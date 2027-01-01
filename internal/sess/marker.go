package sess

import (
	"gosh/internal/rundir"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// 세션 표지: 실행 중인 gosh 의 버전·능력을 다른 프로세스가 읽기만으로 알 수 있게 하는 작은 파일.
//
//	위치: <GOSH_HOME>/run/<서버이름> (못 쓰면 세션의 TMPDIR 또는 /tmp)/gosh_ver_<uid>_<gosh pid>   (0600, 정상 종료 때 지움)
//	내용:
//	  gosh-session 1
//	  version=<버전>
//	  pid=<gosh pid>
//	  start=<시작 틱: /proc/<pid>/stat 22번째 항목>   (PID 재사용 구별)
//	  home=<GOSH_HOME>
//	  caps=<쉼표로 나눈 능력. 무중단 교체(U)를 지원하면 upgrade>
//	  seq=<받은 교체 요청 수>
//	  state=<마지막 요청의 상태: waiting | done | failed <이유>>   (요청을 받은 적이 있을 때만)
//
// 읽는 쪽은 보통 파일이고, 주인이 그 프로세스의 사용자이고, 남이 쓸 수 없고,
// pid·start 가 맞을 때만 믿는다.

const (
	markerHead = "gosh-session 1"
	markerMax  = 8192
	// CapUpgrade 는 접속을 끊지 않고 새 버전으로 바꿀 수 있는 세션의 표시다.
	CapUpgrade = "upgrade"
	// CapSave 는 안에서 실행한 gosh -r·gosh -save 의 요청을 받는 세션의 표시다.
	CapSave = "save"

	StateWaiting = "waiting" // 프롬프트가 비기를 기다림
	StateDone    = "done"    // 새 버전으로 바뀜
	StateFailed  = "failed"  // 바꾸지 못함 ("failed <이유>"). 세션은 예전 버전으로 계속
)

// Marker 는 표지의 내용이다.
type Marker struct {
	Version string
	Home    string
	Caps    []string
	Seq     int
	State   string
}

func markerPath(dir string, uid, pid int) string {
	return filepath.Join(dir, "gosh_ver_"+strconv.Itoa(uid)+"_"+strconv.Itoa(pid))
}

// WriteMarker 는 지금 프로세스의 표지를 쓴다. 실패해도 세션에는 영향이 없다.
// 새 임시 파일(O_EXCL, 0600)에 쓰고 이름을 바꾸므로 링크를 따라가지 않는다.
func WriteMarker(m Marker) {
	p, ok := readStat("/proc", os.Getpid())
	if !ok {
		return
	}
	one := strings.NewReplacer("\n", "", "\r", "")
	body := markerHead + "\nversion=" + one.Replace(m.Version) + "\npid=" + strconv.Itoa(p.PID) +
		"\nstart=" + strconv.FormatUint(p.Start, 10) + "\nhome=" + one.Replace(m.Home) +
		"\ncaps=" + strings.Join(m.Caps, ",") + "\n"
	if m.Seq > 0 {
		body += "seq=" + strconv.Itoa(m.Seq) + "\nstate=" + one.Replace(m.State) + "\n"
	}
	f, err := os.CreateTemp(rundir.Dir(), ".gosh_ver_"+strconv.Itoa(os.Getuid())+"_"+strconv.Itoa(p.PID)+"_*")
	if err != nil {
		return
	}
	_, werr := f.WriteString(body)
	if rundir.Current() != "" {
		// NFS root squash 에서도 root 의 -doctor 가 읽을 수 있게 (버전·PID·설치 경로뿐)
		f.Chmod(0o644)
	}
	cerr := f.Close()
	if werr != nil || cerr != nil || os.Rename(f.Name(), markerPath(rundir.Dir(), os.Getuid(), p.PID)) != nil {
		os.Remove(f.Name()) // 방금 만든 자기 임시 파일
	}
}

// ParentHasCap 은 이 프로세스를 띄운 gosh(pid)의 표지에 능력이 있는지 본다.
func ParentHasCap(pid int, c string) bool {
	p, ok := readStat("/proc", pid)
	if !ok {
		return false
	}
	for _, d := range []string{rundir.ClientDir(), os.TempDir()} {
		if m, ok := readMarker(d, os.Getuid(), pid, p.Start); ok {
			return (Session{Caps: m.Caps}).HasCap(c)
		}
	}
	return false
}

// readMarker 는 pid 의 표지를 읽는다. 믿을 수 없으면 ok=false.
func readMarker(dir string, uid, pid int, start uint64) (m Marker, ok bool) {
	// O_NONBLOCK: 누가 그 이름에 FIFO 를 만들어 놓아도 멈추지 않는다
	f, err := os.OpenFile(markerPath(dir, uid, pid), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return m, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o022 != 0 || fi.Size() > markerMax {
		return m, false
	}
	if st, sok := fi.Sys().(*syscall.Stat_t); !sok || int(st.Uid) != uid {
		return m, false
	}
	b, err := io.ReadAll(io.LimitReader(f, markerMax))
	if err != nil {
		return m, false
	}
	lines := strings.Split(string(b), "\n")
	if lines[0] != markerHead {
		return m, false
	}
	kv := map[string]string{}
	for _, l := range lines[1:] {
		if i := strings.IndexByte(l, '='); i > 0 {
			kv[l[:i]] = l[i+1:]
		}
	}
	if kv["pid"] != strconv.Itoa(pid) || kv["start"] != strconv.FormatUint(start, 10) || kv["version"] == "" {
		return m, false
	}
	m.Version, m.Home = Clean(kv["version"]), kv["home"]
	if c := Clean(kv["caps"]); c != "" {
		m.Caps = strings.Split(c, ",")
	}
	m.Seq, _ = strconv.Atoi(kv["seq"])
	m.State = Clean(kv["state"])
	return m, true
}
