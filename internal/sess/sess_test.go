package sess

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func statLine(pid int, comm string, ppid, pgrp, sid, tty, tpgid int) string {
	return strconv.Itoa(pid) + " (" + comm + ") S " + strconv.Itoa(ppid) + " " + strconv.Itoa(pgrp) + " " +
		strconv.Itoa(sid) + " " + strconv.Itoa(tty) + " " + strconv.Itoa(tpgid) +
		" 0 0 0 0 0 7 3 0 0 20 0 1 0 5000 1000 25 0 0 0\n"
}

func TestParseStat(t *testing.T) {
	p, ok := parseStat(statLine(12, "a) b (c", 1, 12, 12, 34816, 40))
	if !ok || p.PID != 12 || p.Comm != "a) b (c" || p.PPID != 1 || p.PGrp != 12 || p.SID != 12 ||
		p.TTYNr != 34816 || p.TPGID != 40 || p.CPU != 10 || p.Start != 5000 || p.RSS != 25*int64(os.Getpagesize()) {
		t.Fatalf("%v %+v", ok, p)
	}
	for _, bad := range []string{"", "1 (x) S 1", "junk"} {
		if _, ok := parseStat(bad); ok {
			t.Errorf("%q 를 받아들임", bad)
		}
	}
	for nr, want := range map[int]string{34816: "pts/0", 34820: "pts/4", 35072: "pts/256", 1025: "tty1", 1088: "ttyS0", 0: ""} {
		if got := ttyName(nr); got != want {
			t.Errorf("ttyName(%d) = %q, 원함 %q", nr, got, want)
		}
	}
	if got := Clean("a\x1b[31mb\u009b\u202ec\xff\n"); got != "a[31mbc" {
		t.Errorf("Clean = %q", got)
	}
	for exe, want := range map[string]bool{"/x/bin/gosh": true, "/x/bin/gosh (deleted)": true, "/x/bin/.gosh.old.2026": true,
		"/x/bin/gossh": false, "/x/bin/goscp": false, "/bin/tcsh": false, "": false} {
		if isGoshExe(exe) != want {
			t.Errorf("isGoshExe(%q)", exe)
		}
	}
}

type fake struct {
	t    *testing.T
	root string
}

func (f fake) add(pid int, stat, exe, cmdline string, env ...string) {
	d := filepath.Join(f.root, strconv.Itoa(pid))
	if err := os.MkdirAll(d, 0755); err != nil {
		f.t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "stat"), []byte(stat), 0644)
	os.WriteFile(filepath.Join(d, "status"), []byte("Name:\tx\nUid:\t"+strconv.Itoa(os.Getuid())+"\t0\t0\t0\n"), 0644)
	os.WriteFile(filepath.Join(d, "cmdline"), []byte(cmdline), 0644)
	os.WriteFile(filepath.Join(d, "environ"), []byte(strings.Join(env, "\x00")+"\x00"), 0644)
	if exe != "" {
		os.Symlink(exe, filepath.Join(d, "exe"))
	}
}

func TestCollectClassify(t *testing.T) {
	root, tmp, home := t.TempDir(), t.TempDir(), t.TempDir()
	f := fake{t, root}
	bin := filepath.Join(home, "bin", "gosh")
	os.MkdirAll(filepath.Dir(bin), 0755)
	os.WriteFile(bin, []byte("x"), 0755)
	os.WriteFile(filepath.Join(root, "uptime"), []byte("150.00 1.00\n"), 0644)
	uid := os.Getuid()
	te := "TMPDIR=" + tmp
	// 100: 표지 있는 세션, sleep 실행 중
	f.add(100, statLine(100, "gosh", 1, 100, 100, 34817, 100), bin, "gosh\x00", te)
	f.add(101, statLine(101, "tcsh", 100, 101, 101, 34818, 102), "/bin/tcsh", "tcsh\x00", "GOSH_PID=100", "GOSH_ACTIVE=1")
	f.add(102, statLine(102, "sleep", 101, 102, 101, 34818, 102), "/bin/sleep", "sleep\x00SECRET\x00")
	// 200: 표지 없는 세션, 지워진 실행 파일, 대기
	f.add(200, statLine(200, "gosh", 1, 200, 200, 34819, 200), bin+" (deleted)", "gosh\x00", te)
	f.add(201, statLine(201, "tcsh", 200, 201, 201, 34820, 201), "/bin/tcsh", "tcsh\x00", "GOSH_PID=200", "GOSH_ACTIVE=1")
	// 세션이 아님: 하위 셸 없는 gosh (ipinfo, -sshjump)
	f.add(300, statLine(300, "gosh", 101, 300, 101, 34818, 102), bin, "ipinfo\x00", "GOSH_PID=100")
	// 다른 터미널에서 도는 도구: 세션 리더이지만 자기 하위 셸이 없다. -doctor 는 tcsh 를 잠깐 돌린다
	for i, a := range []string{"gosh\x00ipinfo\x00", "gosh\x00-doctor\x00", "gosh\x00-autostart-check\x00"} {
		p := 310 + i
		f.add(p, statLine(p, "gosh", 1, p, p, 34821, p), bin, a, te, "GOSH_PID=100", "GOSH_ACTIVE=1")
	}
	f.add(320, statLine(320, "tcsh", 311, 311, 311, 34821, 311), "/bin/tcsh", "tcsh\x00-f\x00", "GOSH_PID=100", "GOSH_ACTIVE=1")
	f.add(330, statLine(330, "kspart", 1, 330, 330, 34822, 330), filepath.Join(home, "bin", "kspart"), "kspart\x00", "GOSH_PID=100")
	// 남겨진 하위 셸: gosh(999) 가 없음. 아닌 것: 스크립트 인자가 있는 것, 세션 리더가 아닌 것
	f.add(400, statLine(400, "tcsh", 1, 400, 400, 0, -1), "/bin/tcsh", "tcsh\x00", "GOSH_PID=999", "GOSH_ACTIVE=1")
	f.add(401, statLine(401, "tcsh", 1, 401, 401, 0, -1), "/bin/tcsh", "tcsh\x00job.csh\x00", "GOSH_PID=999", "GOSH_ACTIVE=1")
	f.add(402, statLine(402, "tcsh", 1, 401, 401, 0, -1), "/bin/tcsh", "tcsh\x00", "GOSH_PID=999", "GOSH_ACTIVE=1")

	marker := func(pid int, start string, mode os.FileMode) {
		os.WriteFile(markerPath(tmp, uid, pid), []byte(markerHead+"\nversion=2.0.0\npid="+strconv.Itoa(pid)+"\nstart="+start+"\nhome="+home+"\ncaps=upgrade\n"), mode)
	}
	marker(100, "5000", 0600)
	for _, n := range []string{"gosh_hl_" + strconv.Itoa(uid) + "_999", "gosh_cd_" + strconv.Itoa(uid) + "_100",
		"gosh_other_" + strconv.Itoa(uid) + "_999", "gosh_pick_x_999"} {
		os.WriteFile(filepath.Join(tmp, n), []byte("abc"), 0600)
	}
	os.Symlink("/etc/passwd", filepath.Join(tmp, "gosh_cd_"+strconv.Itoa(uid)+"_998"))

	o := Opts{ProcRoot: root, DevRoot: t.TempDir(), TmpDirs: []string{tmp, tmp}, Home: home, Version: "2.0.0"}
	sn := Collect(o)
	if len(sn.Sessions) != 2 || sn.Users != 1 || sn.Procs != 6 || sn.Old != 1 {
		t.Fatalf("%+v", sn)
	}
	a, b := sn.Sessions[0], sn.Sessions[1]
	if a.PID != 100 || a.Version != "2.0.0" || a.Old || a.Replaced || a.OtherHome || a.Running != "sleep" || a.Procs != 4 ||
		!a.HasCap(CapUpgrade) || a.TTY != "pts/1" || a.Uptime.Seconds() != 100 {
		t.Errorf("세션 100: %+v", a)
	}
	if b.PID != 200 || b.Version != "" || !b.Old || !b.Replaced || b.Running != "" || b.Procs != 2 {
		t.Errorf("세션 200: %+v", b)
	}
	if !reflect.DeepEqual(sn.Orphans, []int{400}) {
		t.Errorf("남겨진 셸: %v", sn.Orphans)
	}
	if sn.TmpFiles != 1 || sn.TmpBytes != 3 {
		t.Errorf("임시 파일: %d %d", sn.TmpFiles, sn.TmpBytes)
	}

	// 다른 사용자가 보면 아무것도 없다. PID 제한도 확인
	o.Viewer = uid + 12345
	if x := Collect(o); len(x.Sessions) != 0 || len(x.Orphans) != 0 || x.TmpFiles != 0 {
		t.Errorf("남의 것이 보임: %+v", x)
	}
	o.Viewer, o.Only = 0, map[int]bool{200: true}
	if x := Collect(o); len(x.Sessions) != 1 || x.Sessions[0].PID != 200 || len(x.Orphans) != 0 {
		t.Errorf("PID 제한: %+v", x)
	}
	o.Home = t.TempDir()
	if x := Collect(o); !x.Sessions[0].OtherHome || x.Old != 0 {
		t.Errorf("다른 GOSH_HOME: %+v", x)
	}

	// 믿지 않는 표지: 시작 시각 다름, 남이 쓸 수 있음, 링크, FIFO (멈추지 않아야 함)
	p := markerPath(tmp, uid, 100)
	for name, mk := range map[string]func(){
		"start": func() { marker(100, "4999", 0600) },
		"mode":  func() { marker(100, "5000", 0600); os.Chmod(p, 0666) },
		"link": func() {
			marker(100, "5000", 0600)
			os.Rename(p, p+".real")
			os.Symlink(p+".real", p)
		},
		"fifo": func() { syscall.Mkfifo(p, 0600) },
	} {
		os.Remove(p)
		mk()
		if _, ok := readMarker(tmp, uid, 100, 5000); ok {
			t.Errorf("%s: 표지를 믿음", name)
		}
	}
}

// 표지가 없는 것(예전 버전)과 믿을 수 없는 것·제때 읽지 못한 것을 구별한다.
func TestCollectUnsure(t *testing.T) {
	root, tmp, home := t.TempDir(), t.TempDir(), t.TempDir()
	f := fake{t, root}
	uid := os.Getuid()
	for _, pid := range []int{100, 200, 300, 400} {
		f.add(pid, statLine(pid, "gosh", 1, pid, pid, 0, pid), filepath.Join(home, "bin", "gosh"), "gosh\x00", "TMPDIR="+tmp)
		f.add(pid+1, statLine(pid+1, "tcsh", pid, pid+1, pid+1, 0, pid+1), "/bin/tcsh", "tcsh\x00", "GOSH_PID="+strconv.Itoa(pid))
	}
	os.Mkdir(markerPath(tmp, uid, 200), 0755) // 다른 사용자가 자리를 차지함
	syscall.Mkfifo(markerPath(tmp, uid, 300), 0600)
	key := lookKey("p", 400, 5000)
	looking.Store(key, true) // 앞의 조회가 멈춘 파일시스템에서 돌아오지 않음
	defer looking.Delete(key)
	at := time.Now()
	sn := Collect(Opts{ProcRoot: root, DevRoot: t.TempDir(), Home: home, Version: "2.0.0"})
	if d := time.Since(at); d > probeWait+2*time.Second {
		t.Errorf("너무 오래 기다림: %v", d)
	}
	if len(sn.Sessions) != 4 || sn.Old != 1 {
		t.Fatalf("%+v", sn)
	}
	for _, s := range sn.Sessions {
		if want := s.PID != 100; s.Unsure != want || s.Old == want {
			t.Errorf("%+v", s)
		}
	}
	s := Session{PID: 500, Start: 1, UID: uid, tmp: tmp}
	key = lookKey("m", 500, 1)
	looking.Store(key, true)
	defer looking.Delete(key)
	if _, ok := markerSoon(s); ok {
		t.Error("멈춘 표지를 읽음")
	}
}

func TestWriteMarker(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	WriteMarker(Marker{Version: "9.9.9", Home: "/opt/g", Caps: []string{"upgrade"}})
	self, _ := readStat("/proc", os.Getpid())
	m, ok := readMarker(dir, os.Getuid(), os.Getpid(), self.Start)
	if !ok || m.Version != "9.9.9" || m.Home != "/opt/g" || !reflect.DeepEqual(m.Caps, []string{"upgrade"}) {
		t.Fatalf("%v %+v", ok, m)
	}
	fi, err := os.Lstat(markerPath(dir, os.Getuid(), os.Getpid()))
	if err != nil || fi.Mode().Perm() != 0600 {
		t.Fatal(fi.Mode(), err)
	}
	if e, _ := os.ReadDir(dir); len(e) != 1 {
		t.Fatal("임시 파일이 남음:", e)
	}
}

func TestCheckBundle(t *testing.T) {
	h := t.TempDir()
	if s := CheckBundle(h).Summary(); s != "unknown" {
		t.Fatal(s)
	}
	os.MkdirAll(filepath.Join(h, "bin"), 0755)
	os.WriteFile(filepath.Join(h, "bin", "a"), []byte("abc"), 0755)
	const abc = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	os.WriteFile(filepath.Join(h, "SHA256SUMS"), []byte(abc+"  bin/a\n"), 0644)
	if b := CheckBundle(h); b.Summary() != "ok" || b.Total != 1 {
		t.Fatalf("%+v", b)
	}
	os.WriteFile(filepath.Join(h, "SHA256SUMS"), []byte("00  bin/a\n"+abc+"  bin/b\n"), 0644)
	if s := CheckBundle(h).Summary(); s != "changed:a;missing:b" {
		t.Fatal(s)
	}
}
