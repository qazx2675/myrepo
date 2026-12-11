package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fmDir(t *testing.T, names ...string) string {
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.ToSlash(dir)
}

func TestFindFM(t *testing.T) {
	dir := fmDir(t,
		"nvidia-fabricmanager-550.54.14-1.el8.x86_64.rpm",
		"nvidia-fabricmanager-550.54.14-10.el8.x86_64.rpm",
		"nvidia-fabricmanager-550.54.14-2.el8.x86_64.rpm",
		"nvidia-fabricmanager-550.54.14-11.el9.x86_64.rpm",
		"nvidia-fabricmanager-devel-550.54.14-12.el8.x86_64.rpm",
		"nvidia-fabricmanager-550.54.15-1.el8.x86_64.rpm")
	for _, c := range []struct{ ver, os, want string }{
		{"550.54.14", "8", "nvidia-fabricmanager-550.54.14-10.el8.x86_64.rpm"},
		{"550.54.14", "9", "nvidia-fabricmanager-550.54.14-11.el9.x86_64.rpm"},
		{"550.54.14", "10", ""},
		{"550.54.14", "", ""},
		{"550.54", "8", ""},
	} {
		if got := findFM(dir, c.ver, c.os); got != c.want {
			t.Errorf("%s el%s: %q (기대 %q)", c.ver, c.os, got, c.want)
		}
	}
}

func fmSt() *HostStatus {
	st := okStatus()
	st.OSMajor, st.NVSwitch = "8", true
	return st
}

func fmSt9() *HostStatus {
	st := fmSt()
	st.OSMajor = "9"
	return st
}

func TestNeedFM(t *testing.T) {
	if needFM(okStatus()) {
		t.Error("일반 서버는 대상이 아님")
	}
	st := parseSurvey("a: GI_BEGIN\na: GI_FMREC=1\na: GI_END\n", "", []string{"a"})["a"]
	if !st.FMRecord || !needFM(st) {
		t.Errorf("기록 파일이 있으면 대상: %+v", st)
	}
	for _, st := range []*HostStatus{{NVSwitch: true}, {FabricManager: "x"}, {RpmFM: []string{"x"}}} {
		if !needFM(st) {
			t.Errorf("대상이어야 함: %+v", st)
		}
	}
	if !strings.Contains(buildSurveyScript("/a", "", nil), fmRecordFile) {
		t.Error("현황 수집에 FM 기록 확인이 없음")
	}
}

func TestPrintFM(t *testing.T) {
	dir := fmDir(t, "nvidia-fabricmanager-550.54.14-1.el8.x86_64.rpm", fmRepoName("620.70.10", "9"))
	ts := []*Target{
		{Entry: Entry{"have", "550.54.14"}, Status: fmSt()},
		{Entry: Entry{"miss", "535.1"}, Status: fmSt()},
		{Entry: Entry{"new", "620.10.01"}, Status: fmSt()},
		{Entry: Entry{"new9", "620.70.10"}, Status: fmSt9()},
		{Entry: Entry{"plain", "535.1"}, Status: okStatus()},
		{Entry: Entry{"skipped", "535.1"}, Status: fmSt(), Skip: "재설치 안 함"},
	}
	var out bytes.Buffer
	PrintFM(&out, dir, ts)
	o := out.String()
	for _, s := range []string{"nvidia-fabricmanager-535.1-1.el8.x86_64.rpm 또는 nvidia-driver-local-repo-rhel8-535.1-1.0-1.x86_64.rpm (miss)", "FM 필요: nvidia-driver-local-repo-rhel8-620.10.01-1.0-1.x86_64.rpm (620 계열부터", "(new)"} {
		if !strings.Contains(o, s) {
			t.Errorf("%q 없음\n%s", s, o)
		}
	}
	for _, s := range []string{"have", "plain", "skipped", "new9"} {
		if strings.Contains(o, s) {
			t.Errorf("%q 는 나오면 안 됨\n%s", s, o)
		}
	}
}

func TestInstallFM(t *testing.T) {
	const rpm = "nvidia-fabricmanager-550.54.14-1.el8.x86_64.rpm"
	run := "NVIDIA-Linux-x86_64-550.54.14.run"
	scpRun := installCmd + "'/tmp/gpu_install/" + run + "' -s"
	rmRun := "rm -f '/tmp/gpu_install/" + run + "'"
	rmFM := "rm -f '/tmp/gpu_install/" + rpm + "'"
	for _, c := range []struct {
		name      string
		method    string
		readRC    int
		fmRC      int
		installRC []int
		fail      string
		note      string
		kinds     []string // "RUN" 은 mount 방식 .run 실행
		copies    int
	}{
		{"mount", methodMount, 0, 0, []int{0}, "", "FM 설치", []string{"fm-check", "unload", "RUN", "restore", "verify", "fm-install", "rc.local"}, 0},
		{"mount 인데 못 읽음", methodMount, 1, 0, []int{0}, "", "FM 설치", []string{"fm-check", "mkdir", "unload", "RUN", "restore", "verify", "fm-install", rmFM, "rc.local"}, 1},
		{"scp", methodScp, 0, 0, []int{0}, "", "FM 설치", []string{"mkdir", "mkdir", "unload", scpRun, "restore", rmRun, "verify", "fm-install", rmFM, "rc.local"}, 2},
		{"FM 실패", methodScp, 0, 1, []int{0}, "fm install failed", "", []string{"mkdir", "mkdir", "unload", scpRun, "restore", rmRun, "verify", "fm-install", rmFM}, 2},
		{"FM 결과 모름", methodScp, 0, -1, []int{0}, "fm install result unknown", "", []string{"mkdir", "mkdir", "unload", scpRun, "restore", rmRun, "verify", "fm-install"}, 2},
		{"드라이버 실패면 FM 설치 안 함", methodScp, 0, 0, []int{1, 1}, "install failed(retry after unload)", "", []string{"mkdir", "mkdir", "unload", scpRun, "verify", "unload", scpRun, "verify", "diag", "restore", rmFM, rmRun}, 2},
		{"확인 결과 모름", methodMount, -1, 0, nil, "fm file check result unknown", "", []string{"fm-check"}, 0},
	} {
		dir := fmDir(t, rpm)
		f := &fakeHost{installRC: c.installRC, driver: "550.54.14", fmReadRC: c.readRC, fmRC: c.fmRC}
		f.use(t)
		tg := newTarget(c.method, fmSt())
		installHost(&Config{AutofsPath: dir, SkipDcgm: true}, tg)
		var want []string
		for _, k := range c.kinds {
			if k == "RUN" {
				k = installCmd + shQuote(dir+"/"+run) + " -s"
			}
			want = append(want, k)
		}
		if tg.Fail != c.fail || tg.FMNote != c.note || !reflect.DeepEqual(f.kinds(), want) || len(f.copied) != c.copies {
			t.Errorf("%s: fail=%q note=%q copied=%q\n%q", c.name, tg.Fail, tg.FMNote, f.copied, f.kinds())
		}
		if c.fmRC == 1 && histResult(tg) != "성공(이후 단계 실패: fm install failed)" {
			t.Errorf("%s: 이력 %q", c.name, histResult(tg))
		}
	}
}

// 파일이 없으면 드라이버는 설치하고 결과 표에 받을 파일 이름을 남긴다.
func TestInstallFMMissing(t *testing.T) {
	f := &fakeHost{installRC: []int{0}, driver: "550.54.14"}
	f.use(t)
	tg := newTarget(methodMount, fmSt())
	installHost(&Config{AutofsPath: "/auto", SkipDcgm: true}, tg)
	if tg.Fail != "" || !reflect.DeepEqual(f.kinds(), []string{"unload", mountRun, "restore", "verify", "rc.local"}) {
		t.Errorf("fail=%q %q", tg.Fail, f.kinds())
	}
	var out bytes.Buffer
	PrintResults(&out, []*Target{tg})
	if !strings.Contains(out.String(), "ok (FM 필요: nvidia-fabricmanager-550.54.14-1.el8.x86_64.rpm 또는 nvidia-driver-local-repo-rhel8-550.54.14-1.0-1.x86_64.rpm)") {
		t.Errorf("%s", out.String())
	}
}

// NVSwitch 가 없는 서버(기존 FM 만 있음)는 FM 을 설치하되 서비스는 켜지 않고, 실패로 보지 않는다.
func TestInstallFMNoSwitch(t *testing.T) {
	dir := fmDir(t, "nvidia-fabricmanager-550.54.14-1.el8.x86_64.rpm")
	f := &fakeHost{installRC: []int{0}, driver: "550.54.14"}
	f.use(t)
	st := fmSt()
	st.NVSwitch, st.FabricManager = false, "nvidia-fabricmanager-550"
	tg := newTarget(methodMount, st)
	installHost(&Config{AutofsPath: dir, SkipDcgm: true}, tg)
	want := []string{"fm-check", "unload", installCmd + shQuote(dir+"/NVIDIA-Linux-x86_64-550.54.14.run") + " -s", "restore", "verify", "fm-install", "rc.local"}
	if tg.Fail != "" || tg.FMNote != "FM 설치(NVSwitch 없음, 서비스 안 켬)" || !reflect.DeepEqual(f.kinds(), want) {
		t.Errorf("fail=%q note=%q %q", tg.Fail, tg.FMNote, f.kinds())
	}
	for _, s := range f.scripts {
		if strings.Contains(s, "rpm -Uvh --oldpackage") && !strings.Contains(s, "서비스는 켜지 않습니다\"\nrm -f \"$fm_rec\"\nexit 0\n") {
			t.Errorf("NVSwitch 없는 서버에서 서비스를 켜면 안 됨\n%s", s)
		}
	}
}

// FM 설치 스크립트를 가짜 rpm·systemctl 로 돌려 본다.
func TestFMInstallScriptFake(t *testing.T) {
	b := findBash(t)
	const fake = `rpm() {
  echo "rpm $*" >>"$LOG"
  case "$1" in
    -qp) case "$2" in --qf) echo nvidia-fabricmanager ;; --requires) printf '%s\n' $REQ ;; *) echo nvidia-fabricmanager-9 ;; esac ;;
    -qa) printf '%s\n' $PKGS ;;
    -q) shift; [ "$1" != nvidia-fabricmanager-9 ] || return 1; printf '%s-1.0\n' "$@" ;;
  esac
  return 0
}
systemctl() { echo "systemctl $*" >>"$LOG"; [ "$1" != is-active ] || [ "$ACTIVE" = 1 ]; }
journalctl() { :; }
timeout() { shift; "$@"; }
ldconfig() { printf '%b' "$LDC"; }
`
	for _, c := range []struct {
		name, pkgs, active string
		rc                 int
		erase              string // rpm -e 대상 ("" 면 삭제 없음)
		rec                bool   // 기록 파일이 남아야 함
		noSwitch           bool   // NVSwitch 없음: 서비스를 건드리지 않음
	}{
		{"같은 이름만", "bash nvidia-fabricmanager", "1", 0, "", false, false},
		{"다른 이름 삭제", "nvidia-fabricmanager-550 cuda-drivers-fabricmanager-550 bash", "1", 0, "cuda-drivers-fabricmanager-550 nvidia-fabricmanager-550", false, false},
		{"서비스 실패", "nvidia-fabric-manager", "0", 1, "nvidia-fabric-manager", true, false},
		{"NVSwitch 없음", "nvidia-fabric-manager", "0", 0, "nvidia-fabric-manager", false, true},
	} {
		dir := filepath.ToSlash(t.TempDir())
		s := strings.ReplaceAll(fmInstallScript("/tmp/x.rpm", !c.noSwitch), fmRecordFile, dir+"/rec/fm")
		cmd := exec.Command(b, "-c", fake+s)
		cmd.Env = append(os.Environ(), "LOG="+dir+"/log", "PKGS="+c.pkgs, "ACTIVE="+c.active)
		out, _ := cmd.CombinedOutput()
		log, _ := os.ReadFile(filepath.Join(dir, "log"))
		_, recErr := os.Stat(filepath.Join(dir, "rec", "fm"))
		l := string(log)
		ok := cmd.ProcessState.ExitCode() == c.rc && (recErr == nil) == c.rec &&
			strings.Contains(l, "rpm -Uvh --oldpackage --replacepkgs /tmp/x.rpm") &&
			strings.Contains(l, "systemctl") != c.noSwitch
		if c.erase == "" {
			ok = ok && !strings.Contains(l, "rpm -e")
		} else {
			ok = ok && strings.Contains(l, "rpm -e --allmatches "+c.erase+"\n")
		}
		if !ok {
			t.Errorf("%s: rc=%d rec=%v\n%s\n%s", c.name, cmd.ProcessState.ExitCode(), recErr == nil, out, l)
		}
	}
}

// 서버 OS 와 같은 것을 먼저 쓰고, 없으면 RHEL8·9 를 서로 쓴다. FM rpm 이 없으면 로컬 저장소 rpm 을 고른다.
func TestFindFMSource(t *testing.T) {
	const ver = "580.196.11"
	rpm8, rpm9 := fmFileName(ver, "1", "8"), fmFileName(ver, "1", "9")
	repo8, repo9 := fmRepoName(ver, "8"), fmRepoName(ver, "9")
	for _, c := range []struct {
		files    []string
		os, want string
	}{
		{[]string{rpm8, repo8}, "8", rpm8},
		{[]string{repo8}, "8", repo8},
		{[]string{repo8}, "9", repo8},
		{[]string{rpm9}, "8", rpm9},
		{[]string{rpm8, repo9}, "9", repo9},
		{[]string{repo8}, "7", ""},
		{[]string{repo8}, "", ""},
		{[]string{fmRepoName("595.112.13", "8")}, "8", ""},
	} {
		if got := findFMSource(fmDir(t, c.files...), ver, c.os); got != c.want {
			t.Errorf("%v el%s: %q, want %q", c.files, c.os, got, c.want)
		}
	}
}

// rhel.repo 는 dnf 를 돌리는 동안만 enabled=1 이고, 성공·실패 모두 원래대로 돌아온다.
func TestFMRepoInstallFake(t *testing.T) {
	b := findBash(t)
	const orig = "[local]\nbaseurl=file:///x\nenabled=0\n"
	for _, rc := range []string{"0", "1"} {
		dir := filepath.ToSlash(t.TempDir())
		repo := dir + "/rhel.repo"
		if err := os.WriteFile(repo, []byte(strings.ReplaceAll(orig, "\\n", "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(repo)
		fake := "dnf() { echo \"dnf $*\"; cat " + shQuote(repo) + "; return " + rc + "; }\nf=/tmp/x.rpm\n"
		out, err := exec.Command(b, "-c", fake+fmRepoInstall(repo)).CombinedOutput()
		o := string(out)
		after, _ := os.ReadFile(repo)
		if err != nil || !strings.Contains(o, "enabled=1") || !strings.Contains(o, "--enablerepo=local /tmp/x.rpm") ||
			!strings.Contains(o, "GI_REPO_RESTORED=1") || string(after) != string(before) ||
			strings.Contains(o, "rpm 으로 설치합니다") != (rc == "1") {
			t.Errorf("dnf rc=%s err=%v\n%s\nafter:\n%s", rc, err, o, after)
		}
	}
}

// 620 계열: 따로 둔 FM rpm 은 쓰지 않고 로컬 저장소 rpm 만 쓴다. el8·el9 둘 다 있으면 서버 OS 에 맞는 것.
func TestFindFMSourceDirect(t *testing.T) {
	const ver = "620.70.10"
	repo8, repo9 := fmRepoName(ver, "8"), fmRepoName(ver, "9")
	direct := "nvidia-fabricmanager-direct-2.0.0.rel106-1.x86_64.rpm"
	for _, c := range []struct {
		files    []string
		os, want string
	}{
		{[]string{repo8, repo9}, "8", repo8},
		{[]string{repo8, repo9}, "9", repo9},
		{[]string{repo8}, "9", repo8},
		{[]string{repo9}, "8", repo9},
		{[]string{direct, fmFileName(ver, "1", "8")}, "8", ""},
		{[]string{fmRepoName("620.73.04", "8")}, "8", ""},
	} {
		if got := findFMSource(fmDir(t, c.files...), ver, c.os); got != c.want {
			t.Errorf("%v el%s: %q, want %q", c.files, c.os, got, c.want)
		}
	}
}

func TestIsFMPkg(t *testing.T) {
	for _, c := range []struct {
		name, ver string
		want      bool
	}{
		{"nvidia-fabricmanager-direct-2.0.0.rel106-1.x86_64.rpm", "620.70.10", true},
		{"nvidia-fabricmanager-direct-devel-2.0.0.rel106-1.x86_64.rpm", "620.70.10", false},
		{"nvidia-fabricmanager-620.70.10-1.x86_64.rpm", "620.70.10", false},
		{"nvidia-fabricmanager-595.112.13-1.el9.x86_64.rpm", "595.112.13", true},
		{"nvidia-fabricmanager-devel-595.112.13-1.el9.x86_64.rpm", "595.112.13", false},
		{"nvidia-fabricmanager-direct-2.0.0.rel106-1.x86_64.rpm", "595.112.13", false},
	} {
		if got := isFMPkg(c.name, fmPkgPrefix(c.ver)); got != c.want {
			t.Errorf("%s (%s): %v, want %v", c.name, c.ver, got, c.want)
		}
	}
}

// 620 FM(-direct)은 libnvidia-fmdrv.so.1 을 요구한다: 라이브러리가 있으면 --nodeps 로 설치, 없으면 이전 FM 을 지우기 전에 멈춘다.
func TestFMInstallScriptDirect(t *testing.T) {
	b := findBash(t)
	const fake = `rpm() {
  echo "rpm $*" >>"$LOG"
  case "$1" in
    -qp) case "$2" in --qf) echo nvidia-fabricmanager-direct ;; --requires) printf '%s\n' 'libnvidia-fmdrv.so.1()(64bit)' ;; *) echo nvidia-fabricmanager-direct-2.0.0 ;; esac ;;
    -qa) echo nvidia-fabricmanager ;;
    -q) shift; [ "$1" != nvidia-fabricmanager-direct-2.0.0 ] || return 1 ;;
  esac
  return 0
}
systemctl() { echo "systemctl $*" >>"$LOG"; }
journalctl() { :; }
timeout() { shift; "$@"; }
ldconfig() { printf '%b' "$LDC"; }
`
	for _, c := range []struct {
		name, ldc string
		rc        int
		want, not string
	}{
		{"라이브러리 있음", "\\tlibnvidia-fmdrv.so.1 (libc6,x86-64) => /usr/lib64/libnvidia-fmdrv.so.1\\n", 0,
			"rpm -Uvh --oldpackage --replacepkgs --nodeps /tmp/x.rpm", ""},
		{"라이브러리 없음", "", 1, "", "rpm -e"},
	} {
		dir := filepath.ToSlash(t.TempDir())
		s := strings.ReplaceAll(fmInstallScript("/tmp/x.rpm", true), fmRecordFile, dir+"/rec/fm")
		cmd := exec.Command(b, "-c", fake+s)
		cmd.Env = append(os.Environ(), "LOG="+dir+"/log", "LDC="+c.ldc)
		out, _ := cmd.CombinedOutput()
		log, _ := os.ReadFile(filepath.Join(dir, "log"))
		l := string(log)
		ok := cmd.ProcessState.ExitCode() == c.rc && (c.want == "" || strings.Contains(l, c.want)) &&
			(c.not == "" || !strings.Contains(l, c.not))
		if c.rc != 0 {
			ok = ok && strings.Contains(string(out), "GI_WHY=드라이버에 libnvidia-fmdrv.so.1 이 없어")
		}
		if !ok {
			t.Errorf("%s: rc=%d\n%s\n%s", c.name, cmd.ProcessState.ExitCode(), out, l)
		}
	}
}
