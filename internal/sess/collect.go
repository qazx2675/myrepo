package sess

import (
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Opts 는 Collect 의 입력이다.
type Opts struct {
	ProcRoot string        // "/proc"
	DevRoot  string        // "/dev"
	TmpDirs  []string      // 남은 임시 파일·표지를 찾을 곳
	Home     string        // 점검하는 gosh 의 GOSH_HOME
	Version  string        // 점검하는 gosh 의 버전
	SelfExe  string        // 점검하는 gosh 의 실행 파일 ("" = 비교 안 함)
	Self     int           // 점검하는 프로세스 (목록에서 뺀다)
	Viewer   int           // 보는 사용자 uid. 0 이면 전부, 아니면 자기 것만
	Only     map[int]bool  // nil 이 아니면 이 PID 의 세션·하위 셸만 (시험용)
	Sample   time.Duration // CPU 를 재는 간격 (0 = 재지 않음)
}

// Session 은 gosh 세션 하나다. 글자 항목은 모두 Clean 을 거쳤다.
type Session struct {
	PID       int
	Start     uint64 // 시작 틱. PID 와 함께 "그 프로세스" 를 가리킨다
	UID       int
	User      string
	TTY       string   // "" = 모름
	Version   string   // "" = 알 수 없음 (표지를 남기지 않는 예전 버전)
	Caps      []string // 표지의 능력
	Replaced  bool     // 실행 파일이 바뀐 뒤 예전 것으로 실행 중
	Old       bool     // Replaced 이거나 버전이 다르거나 모름
	Unsure    bool     // 표지가 있는데 믿을 수 없거나 제때 읽지 못함. 옛 버전이라고 단정하지 않는다
	OtherHome bool     // 다른 GOSH_HOME 의 gosh
	Current   bool     // 점검을 실행한 세션
	Uptime    time.Duration
	Idle      time.Duration // <0 = 모름
	CPU       float64       // % (자식 포함)
	Mem       int64         // 바이트 (자식 포함, RSS 합)
	Procs     int
	Running   string // 실행 중인 명령의 이름만. "" = 대기, "-" = 모름

	tmp string // 표지를 찾을 폴더 (그 세션의 TMPDIR)
}

// HasCap 은 표지에 그 능력이 있는지 본다.
func (s Session) HasCap(c string) bool {
	for _, x := range s.Caps {
		if x == c {
			return true
		}
	}
	return false
}

// Snapshot 은 한 번 모은 결과다. 합계는 겹친 세션을 두 번 세지 않는다.
type Snapshot struct {
	Sessions          []Session
	Users, Procs, Old int
	Mem               int64
	CPU               float64
	TmpFiles          int
	TmpBytes          int64
	Orphans           []int // gosh 가 죽고 남은 하위 셸
}

// probeWait 는 세션 주인이 고른 경로(TMPDIR·GOSH_HOME·실행 파일)를 보는 데 모두 합쳐 기다리는 시간이다.
const probeWait = 2 * time.Second

// looking 은 아직 돌아오지 않은 조회다. 같은 것을 다시 시작하지 않아 멈춘 스레드가 쌓이지 않는다.
var looking sync.Map

// look 은 f 를 따로 돌린다. 멈춘 NFS·자동 마운트를 가리키는 경로에 대시보드 전체가 붙잡히지 않게 한다.
// 앞의 같은 조회가 아직 멈춰 있으면 nil (답이 오지 않는 채널).
func look[T any](key string, f func() T) <-chan T {
	if _, dup := looking.LoadOrStore(key, true); dup {
		return nil
	}
	ch := make(chan T, 1)
	go func() {
		v := f()
		looking.Delete(key)
		ch <- v
	}()
	return ch
}

func lookKey(kind string, pid int, start uint64) string {
	return kind + strconv.Itoa(pid) + "/" + strconv.FormatUint(start, 10)
}

// probed 는 세션 주인이 고른 경로에서 읽은 것이다.
type probed struct {
	m                                Marker
	marked, present, differs, isSelf bool
	home                             string
}

func probe(tmp, exeLink, exePath, childHome, selfExe string, p *proc) (r probed) {
	r.m, r.marked = readMarker(tmp, p.UID, p.PID, p.Start)
	if !r.marked {
		_, err := os.Lstat(markerPath(tmp, p.UID, p.PID))
		r.present = !os.IsNotExist(err)
	}
	r.differs = differs(exeLink, exePath)
	r.isSelf = selfExe != "" && same(exeLink, selfExe)
	r.home = r.m.Home
	if r.home == "" {
		r.home = childHome
	}
	if r.home == "" && filepath.Base(filepath.Dir(exePath)) == "bin" {
		r.home = filepath.Dir(filepath.Dir(exePath))
	}
	if r.home != "" {
		r.home = resolve(r.home)
	}
	return r
}

// Collect 는 세션·남은 것들을 모은다. 읽기만 한다.
func Collect(o Opts) Snapshot {
	var sn Snapshot
	all := readProcs(o.ProcRoot)
	cpu := map[int]float64{}
	if o.Sample > 0 {
		t := time.Now()
		time.Sleep(o.Sample)
		for pid, p := range all {
			if q, ok := readStat(o.ProcRoot, pid); ok && q.Start == p.Start && q.CPU >= p.CPU {
				cpu[pid] = float64(q.CPU-p.CPU) / hz / time.Since(t).Seconds() * 100
			}
		}
	}

	// 점검 프로세스의 조상 = 지금 세션 찾기. 점검 프로세스와 그 자식은 세지 않는다.
	ancestor := map[int]bool{}
	selfPGrp := 0
	if p := all[o.Self]; p != nil {
		selfPGrp = p.PGrp
		for a := all[p.PPID]; a != nil && !ancestor[a.PID]; a = all[a.PPID] {
			ancestor[a.PID] = true
		}
	}
	kids := map[int][]*proc{}
	for _, p := range all {
		if p.PID != o.Self {
			kids[p.PPID] = append(kids[p.PPID], p)
		}
	}

	visible := func(p *proc) bool { return (o.Viewer == 0 || p.UID == o.Viewer) && (o.Only == nil || o.Only[p.PID]) }
	upSec := 0.0
	if f := strings.Fields(readSmall(filepath.Join(o.ProcRoot, "uptime"))); len(f) > 0 {
		upSec, _ = strconv.ParseFloat(f[0], 64)
	}

	names := map[int]string{}
	users := map[int]bool{}
	counted := map[int]bool{}
	type found struct {
		p, child *proc
		tmp      string
		ch       <-chan probed
	}
	var list []found
	for _, p := range all {
		if p.PID == o.Self || !visible(p) || !isGoshExe(p.Exe) {
			continue
		}
		// 세션 = gosh 이고, 자기 PID 를 GOSH_PID 로 받은 하위 셸(세션 리더)이 있다.
		// ipinfo 등 다른 이름으로 도는 것과 -sshjump 같은 도우미는 그런 자식이 없다.
		var child *proc
		for _, c := range kids[p.PID] {
			if c.SID == c.PID && c.Env["GOSH_PID"] == strconv.Itoa(p.PID) {
				child = c
				break
			}
		}
		if child == nil {
			continue
		}
		tmp := p.Env["TMPDIR"]
		if tmp == "" {
			tmp = "/tmp"
		}
		p, exeLink, exePath := p, filepath.Join(o.ProcRoot, strconv.Itoa(p.PID), "exe"), strings.TrimSuffix(p.Exe, " (deleted)")
		childHome := child.Env["GOSH_HOME"]
		list = append(list, found{p, child, tmp, look(lookKey("p", p.PID, p.Start), func() probed {
			return probe(tmp, exeLink, exePath, childHome, o.SelfExe, p)
		})})
	}
	late, home := time.After(probeWait), resolve(o.Home)
	expired := false
	for _, x := range list {
		p, child := x.p, x.child
		var r probed
		got := false
		if !expired {
			select {
			case r = <-x.ch:
				got = true
			case <-late:
				expired = true
			}
		}
		if !got {
			select {
			case r = <-x.ch:
				got = true
			default:
			}
		}
		s := Session{PID: p.PID, Start: p.Start, UID: p.UID, TTY: ttyName(p.TTYNr), Current: ancestor[p.PID], Idle: -1}
		if _, ok := names[p.UID]; !ok {
			names[p.UID] = strconv.Itoa(p.UID)
			if u, err := user.LookupId(names[p.UID]); err == nil {
				names[p.UID] = Clean(u.Username)
			}
		}
		s.User = names[p.UID]

		s.tmp = x.tmp
		s.Replaced = strings.HasSuffix(p.Exe, " (deleted)") || strings.HasPrefix(exeBase(p.Exe), ".gosh.old.") || r.differs
		switch {
		case r.marked:
			s.Version, s.Caps = r.m.Version, r.m.Caps
		case r.isSelf:
			s.Version = Clean(o.Version) // 점검하는 gosh 와 같은 파일
		case !got || r.present:
			// 표지 자리를 다른 사용자가 차지했거나 root 가 읽을 수 없는 NFS 등. 예전 버전과 구별한다
			s.Unsure = true
		}
		s.Old = s.Replaced || !s.Unsure && s.Version != Clean(o.Version)
		s.OtherHome = r.home != "" && r.home != home

		if upSec > 0 {
			if d := upSec - float64(p.Start)/hz; d > 0 {
				s.Uptime = time.Duration(d * float64(time.Second))
			}
		}
		if s.TTY != "" {
			var st syscall.Stat_t
			if syscall.Stat(filepath.Join(o.DevRoot, s.TTY), &st) == nil {
				// 터미널의 마지막 입력 시각 (w 의 IDLE 과 같은 방식)
				if d := time.Since(time.Unix(st.Atim.Unix())); d >= 0 {
					s.Idle = d
				}
			}
		}

		// 자기와 모든 자손
		seen := map[int]bool{}
		for q := []*proc{p}; len(q) > 0; {
			c := q[len(q)-1]
			q = q[:len(q)-1]
			if seen[c.PID] {
				continue
			}
			seen[c.PID] = true
			s.Procs++
			s.Mem += c.RSS
			s.CPU += cpu[c.PID]
			if !counted[c.PID] {
				counted[c.PID] = true
				sn.Procs++
				sn.Mem += c.RSS
				sn.CPU += cpu[c.PID]
			}
			q = append(q, kids[c.PID]...)
		}

		s.Running = running(all, child, o.Self, selfPGrp, s.Current)
		users[p.UID] = true
		if s.Old && !s.OtherHome {
			sn.Old++
		}
		sn.Sessions = append(sn.Sessions, s)
	}
	sort.Slice(sn.Sessions, func(i, j int) bool { return sn.Sessions[i].PID < sn.Sessions[j].PID })
	sn.Users = len(users)

	for _, p := range all {
		if p.PID != o.Self && visible(p) && isOrphan(all, p) {
			sn.Orphans = append(sn.Orphans, p.PID)
		}
	}
	sort.Ints(sn.Orphans)
	sn.TmpFiles, sn.TmpBytes = staleTmp(all, o.TmpDirs, o.Viewer)
	return sn
}

// running 은 하위 셸의 터미널에서 앞에 있는 명령의 이름이다.
// 인자(cmdline)는 비밀번호가 있을 수 있어 읽어도 내보내지 않는다.
func running(all map[int]*proc, shell *proc, self, selfPGrp int, current bool) string {
	switch {
	case shell.TPGID <= 0:
		return "-"
	case shell.TPGID == shell.PGrp:
		return ""
	case current && all[self] != nil && inGroupTree(all, self, shell.TPGID, selfPGrp):
		return "(점검)"
	}
	if p := all[shell.TPGID]; p != nil && p.PGrp == shell.TPGID {
		return Clean(p.Comm)
	}
	best := 0
	for _, p := range all {
		if p.PGrp == shell.TPGID && (best == 0 || p.PID < best) {
			best = p.PID
		}
	}
	if best != 0 {
		return Clean(all[best].Comm)
	}
	return "-"
}

// inGroupTree: 점검 프로세스(또는 그 조상)가 그 터미널의 앞 작업인가.
func inGroupTree(all map[int]*proc, self, tpgid, selfPGrp int) bool {
	if tpgid == selfPGrp {
		return true
	}
	seen := map[int]bool{}
	for p := all[self]; p != nil && !seen[p.PID]; p = all[p.PPID] {
		seen[p.PID] = true
		if p.PGrp == tpgid {
			return true
		}
	}
	return false
}

// isOrphan: gosh 가 띄운 하위 셸(인자 없는 csh/tcsh 세션 리더)인데 그 gosh 가 없다.
func isOrphan(all map[int]*proc, p *proc) bool {
	c := strings.TrimPrefix(p.Comm, "-")
	if (c != "tcsh" && c != "csh") || p.SID != p.PID || p.NArgs != 1 || p.Env["GOSH_ACTIVE"] != "1" {
		return false
	}
	g, err := strconv.Atoi(p.Env["GOSH_PID"])
	if err != nil || g == p.PPID {
		return false
	}
	o := all[g]
	return o == nil || (o.Exe != "" && !isGoshExe(o.Exe))
}

// tmpKinds 는 gosh 가 /tmp 에 gosh_<종류>_<uid>_<pid> 로 만드는 파일이다.
var tmpKinds = map[string]bool{"cd": true, "hl": true, "hlstate": true, "pick": true, "ver": true}

func parseTmpName(name string) (uid, pid int, ok bool) {
	f := strings.Split(name, "_")
	if len(f) != 4 || f[0] != "gosh" || !tmpKinds[f[1]] {
		return 0, 0, false
	}
	uid, e1 := strconv.Atoi(f[2])
	pid, e2 := strconv.Atoi(f[3])
	return uid, pid, e1 == nil && e2 == nil && uid >= 0 && pid > 0
}

// staleTmp 는 끝난 gosh 가 남긴 임시 파일을 센다 (Lstat 만, 열지 않음).
// 그 PID 가 아직 gosh 이거나 무엇인지 알 수 없으면 세지 않는다.
func staleTmp(all map[int]*proc, dirs []string, viewer int) (n int, size int64) {
	done := map[string]bool{}
	for _, d := range dirs {
		d = filepath.Clean(d)
		if done[d] {
			continue
		}
		done[d] = true
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			uid, pid, ok := parseTmpName(e.Name())
			if !ok || (viewer != 0 && uid != viewer) {
				continue
			}
			if p := all[pid]; p != nil && (p.Exe == "" || isGoshExe(p.Exe)) {
				continue
			}
			fi, err := os.Lstat(filepath.Join(d, e.Name()))
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if st, sok := fi.Sys().(*syscall.Stat_t); !sok || int(st.Uid) != uid {
				continue
			}
			n++
			size += fi.Size()
		}
	}
	return n, size
}

func same(a, b string) bool {
	x, e1 := os.Stat(a)
	y, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(x, y)
}

// differs 는 둘 다 읽히는데 다른 파일인 경우만 참이다.
func differs(a, b string) bool {
	x, e1 := os.Stat(a)
	y, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && !os.SameFile(x, y)
}

func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}
