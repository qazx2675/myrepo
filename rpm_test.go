package main

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

// GI_DUMP_RPM_SCRIPT=<파일> 로 실행하면 rpm 삭제 스크립트를 그대로 파일에 쓴다(VM 에서 시험용 rpm 으로 돌려 볼 때).
//
//	GI_DUMP_RPM_SCRIPT=/tmp/rpm_remove.sh go test -run TestDumpRpmRemoveScript .
func TestDumpRpmRemoveScript(t *testing.T) {
	p := os.Getenv("GI_DUMP_RPM_SCRIPT")
	if p == "" {
		t.Skip("GI_DUMP_RPM_SCRIPT 가 없음")
	}
	if err := os.WriteFile(p, []byte("#!/bin/bash\n"+rpmRemoveScript+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func findBash(t *testing.T) string {
	b, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash 없음")
	}
	return b
}

func TestRpmScriptsSyntax(t *testing.T) {
	b := findBash(t)
	for name, s := range map[string]string{"remove": rpmRemoveScript, "survey": buildSurveyScript("/a", "u", []string{"1"})} {
		if out, err := exec.Command(b, "-n", "-c", s).CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", name, err, out)
		}
	}
}

func TestRpmClass(t *testing.T) {
	b := findBash(t)
	want := map[string]string{
		"nvidia-driver": "body", "nvidia-driver-latest-dkms": "body", "kmod-nvidia-latest-dkms": "body",
		"kmod-nvidia-550.54.14-4.18.0-513": "body", "dkms-nvidia": "body", "akmod-nvidia": "body",
		"nvidia-kmod": "body", "xorg-x11-drv-nvidia": "body", "xorg-x11-drv-nvidia-cuda": "body",
		"cuda-drivers": "body", "cuda-drivers-550": "body", "nvidia-open": "body", "nvidia-open-dkms": "body",
		"nvidia-kmod-common": "rm", "nvidia-driver-libs": "rm", "nvidia-driver-cuda": "rm", "nvidia-driver-NVML": "rm",
		"libnvidia-ml": "rm", "libnvidia-nscq-550": "rm", "nvidia-modprobe": "rm", "nvidia-persistenced": "rm",
		"nvidia-settings": "rm", "nvidia-xconfig": "rm", "nvidia-libXNVCtrl-devel": "rm", "xorg-x11-nvidia": "rm",
		"nvidia-fabricmanager-550": "fm", "nvidia-fabric-manager": "fm", "cuda-drivers-fabricmanager-550": "fm",
		"nvidia-container-toolkit": "keep", "libnvidia-container1": "keep", "libnvidia-container-tools": "keep",
		"nvidia-docker2": "keep", "datacenter-gpu-manager-4-core": "keep",
		"cuda": "cuda", "cuda-12-4": "cuda", "cuda-toolkit-12-4": "cuda", "cuda-nvcc-12-4": "cuda",
		"cuda-libraries-12-4": "cuda", "cuda-runtime-12-4": "cuda", "cuda-devel-12-4": "cuda",
		"kernel": "", "nvidia-gds": "", "cuda-compat-12-4": "", "bash": "",
	}
	var s strings.Builder
	s.WriteString(rpmClassFunc)
	for n := range want {
		s.WriteString("gi_rpm_class " + n + "; echo \"" + n + "=$cls\"\n")
	}
	out, err := exec.Command(b, "-c", s.String()).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		n, c, _ := strings.Cut(strings.TrimSpace(l), "=")
		if want[n] != c {
			t.Errorf("%s: %q (기대 %q)", n, c, want[n])
		}
	}
}

func TestSurveyRpm(t *testing.T) {
	st := parseSurvey("a: GI_BEGIN\na: GI_RPM=body:nvidia-driver\na: GI_RPM=rm:nvidia-driver-libs\na: GI_RPM=fm:nvidia-fabricmanager-550\n"+
		"a: GI_RPM=cuda:cuda-12-4\na: GI_END\nb: GI_BEGIN\nb: GI_RPM=rm:libnvidia-ml\nb: GI_END\n", "", []string{"a", "b"})
	a, b := st["a"], st["b"]
	if !a.RpmBody || !reflect.DeepEqual(a.RpmDriver, []string{"nvidia-driver", "nvidia-driver-libs"}) ||
		!reflect.DeepEqual(a.RpmFM, []string{"nvidia-fabricmanager-550"}) || !reflect.DeepEqual(a.RpmCuda, []string{"cuda-12-4"}) {
		t.Errorf("a: %+v", a)
	}
	if b.RpmBody || len(a.DCGM.Pkgs) != 0 {
		t.Errorf("b: %+v", b)
	}
	if !strings.Contains(buildSurveyScript("/a", "", nil), "GI_RPM=$cls:$n") {
		t.Error("현황 수집에 rpm 목록이 없음")
	}
}

func rpmSt(driver string) *HostStatus {
	st := okStatus()
	st.Driver, st.RpmBody = driver, true
	st.RpmDriver = []string{"nvidia-driver", "kmod-nvidia-latest-dkms"}
	return st
}

// 같은 버전의 rpm 서버는 재설치 목록에 나오지 않고 건너뛴다. rpm 이 아닌 같은 버전 서버는 그대로 묻는다.
func TestSkipSameRpm(t *testing.T) {
	plain := okStatus()
	plain.Driver = "550.54.14"
	ts := []*Target{
		{Entry: Entry{"rpmsame", "550.54.14"}, Status: rpmSt("550.54.14")},
		{Entry: Entry{"rpmold", "550.54.14"}, Status: rpmSt("535.1")},
		{Entry: Entry{"plain", "550.54.14"}, Status: plain},
	}
	var out bytes.Buffer
	SkipSameRpm(&out, ts)
	if err := AskReinstall(bufio.NewReader(strings.NewReader("a\n")), &out, ts); err != nil {
		t.Fatal(err)
	}
	o := out.String()
	if ts[0].Skip != skipSameRpm || ts[1].Skip != "" || ts[2].Skip != skipSameVersion {
		t.Errorf("%q %q %q", ts[0].Skip, ts[1].Skip, ts[2].Skip)
	}
	if !strings.Contains(o, "같은 버전이 rpm 으로 설치된 서버 1대는 건너뜁니다 (rpmsame)") || strings.Contains(o, ") rpmsame") {
		t.Errorf("%s", o)
	}
	MarkDcgmRepair(&out, ts)
	if ts[0].DcgmOnly {
		t.Error("rpm 같은 버전 서버는 DCGM 만 맞추기로 바뀌면 안 됨")
	}
}

func TestConfirmRpm(t *testing.T) {
	mk := func() []*Target {
		fm := rpmSt("535.1")
		fm.RpmFM, fm.RpmCuda = []string{"nvidia-fabricmanager-535"}, []string{"cuda-12-2"}
		noGPU := rpmSt("535.1")
		noGPU.GPUs = 0
		return []*Target{
			{Entry: Entry{"r1", "550.54.14"}, Status: rpmSt("535.1")},
			{Entry: Entry{"r2", "550.54.14"}, Status: fm},
			{Entry: Entry{"plain", "550.54.14"}, Status: okStatus()},
			{Entry: Entry{"skipped", "550.54.14"}, Status: rpmSt("535.1"), Skip: "재설치 안 함"},
			{Entry: Entry{"nogpu", "550.54.14"}, Status: noGPU},
		}
	}
	for _, c := range []struct {
		in  string
		yes bool
	}{{"y\n", true}, {"Y\n", true}, {"n\n", false}, {"x\n", false}, {"", false}} {
		ts := mk()
		var out bytes.Buffer
		ConfirmRpm(bufio.NewReader(strings.NewReader(c.in)), &out, ts)
		o := out.String()
		for _, s := range []string{"r1\n    nvidia-driver kmod-nvidia-latest-dkms\n", "nvidia-driver kmod-nvidia-latest-dkms nvidia-fabricmanager-535",
			"[안내] fabricmanager 도 삭제합니다 (nvidia-fabricmanager-535)", "[경고] CUDA toolkit rpm 은 남깁니다 (cuda-12-2)", "위 2대의 rpm 드라이버를"} {
			if !strings.Contains(o, s) {
				t.Errorf("%q: %q 없음\n%s", c.in, s, o)
			}
		}
		for i, tg := range ts[:2] {
			if tg.RemoveRpm != c.yes || (tg.Fail == failRpmKept) == c.yes {
				t.Errorf("%q: %d %+v", c.in, i, tg)
			}
		}
		for _, tg := range ts[2:] {
			if tg.RemoveRpm || tg.Fail != "" {
				t.Errorf("%q: 대상 아님 %s %+v", c.in, tg.Host, tg)
			}
		}
	}
	// rpm 서버가 없으면 묻지 않는다
	var out bytes.Buffer
	ConfirmRpm(bufio.NewReader(strings.NewReader("")), &out, []*Target{{Entry: Entry{"p", "1"}, Status: okStatus()}})
	if out.Len() != 0 {
		t.Errorf("%s", out.String())
	}
}

// rpm 삭제는 파일 전송·GPU job 종료 뒤, .run 설치 직전에 한다.
func TestInstallRemoveRpm(t *testing.T) {
	scpRun := installCmd + "'/tmp/gpu_install/NVIDIA-Linux-x86_64-550.54.14.run' -s"
	rmRun := "rm -f '/tmp/gpu_install/NVIDIA-Linux-x86_64-550.54.14.run'"
	for _, c := range []struct {
		name   string
		method string
		kill   bool
		rc     int
		fail   string
		kinds  []string
	}{
		{"mount", methodMount, false, 0, "", []string{"unload", "rpm-remove", mountRun, "restore", "verify", "rc.local"}},
		{"scp+kill", methodScp, true, 0, "", []string{"mkdir", "kill-jobs", "rpm-remove", scpRun, "restore", rmRun, "verify", "rc.local"}},
		{"삭제 실패", methodScp, true, 1, "rpm remove failed", []string{"mkdir", "kill-jobs", "rpm-remove", "restore", rmRun}},
		{"결과 모름", methodScp, true, -1, "rpm remove result unknown", []string{"mkdir", "kill-jobs", "rpm-remove"}},
	} {
		f := &fakeHost{installRC: []int{0}, driver: "550.54.14", rpmRC: c.rc, rpmOut: "GI_SAY=삭제 대상: nvidia-driver\nGI_WHY=남음"}
		f.use(t)
		tg := newTarget(c.method, rpmSt("535.1"))
		tg.RemoveRpm, tg.KillJobs = true, c.kill
		installHost(&Config{AutofsPath: "/auto", SkipDcgm: true}, tg)
		if tg.Fail != c.fail || !reflect.DeepEqual(f.kinds(), c.kinds) {
			t.Errorf("%s: fail=%q %q", c.name, tg.Fail, f.kinds())
		}
		if s := screen.(*bytes.Buffer).String(); !strings.Contains(s, "삭제 대상: nvidia-driver") {
			t.Errorf("%s: GI_SAY 가 화면에 없음: %s", c.name, s)
		}
	}
	// scp 실패면 삭제하지 않는다
	f := &fakeHost{scpErr: os.ErrNotExist}
	f.use(t)
	tg := newTarget(methodScp, rpmSt("535.1"))
	tg.RemoveRpm = true
	installHost(&Config{AutofsPath: "/auto"}, tg)
	if tg.Fail != "scp failed" || !reflect.DeepEqual(f.kinds(), []string{"mkdir"}) {
		t.Errorf("scp 실패: %q %q", tg.Fail, f.kinds())
	}
}

// fakeRpm 은 디렉터리를 rpm DB 로 쓰는 bash 함수다. $DB/<이름> 이 있으면 설치된 것이고 내용은 Requires 이름들이다.
// 실제 rpm 처럼 "is needed by (installed)" 에는 epoch(3:)를 붙여 찍고, rpm -q 는 epoch 없는 이름만 받는다.
// $BAD/<이름> 이 있으면 scriptlet 이 실패한다(--noscripts 면 삭제됨). $STUCK/<이름> 은 어떻게 해도 삭제되지 않는다.
const fakeRpm = `rpm() {
  local test=0 nodeps=0 noscripts=0 mode="" qf=0 args=() a p r n rc bad
  while [ $# -gt 0 ]; do
    case "$1" in
      -qa) mode=qa ;; -q) mode=q ;; -e) mode=e ;;
      --test) test=1 ;; --nodeps) nodeps=1 ;; --noscripts) noscripts=1 ;; --allmatches) ;;
      --qf) qf=1; shift ;;
      *) args+=("$1") ;;
    esac
    shift
  done
  echo "rpm $mode test=$test nodeps=$nodeps noscripts=$noscripts ${args[*]}" >>"$LOG"
  case $mode in
    qa) ls "$DB" ;;
    q) rc=0
       for a in "${args[@]}"; do
         n=${a%-1.0-1.x86_64}
         if [ -e "$DB/$n" ]; then if [ $qf = 1 ]; then echo "$n"; else echo "$n-1.0-1.x86_64"; fi
         else echo "package $a is not installed"; rc=1; fi
       done
       return $rc ;;
    e) for a in "${args[@]}"; do [ -e "$DB/$a" ] || { echo "error: package $a is not installed"; return 1; }; done
       if [ $nodeps = 0 ]; then
         bad=0
         for p in $(ls "$DB"); do
           case " ${args[*]} " in *" $p "*) continue ;; esac
           for r in $(cat "$DB/$p"); do
             case " ${args[*]} " in *" $r "*) echo "error: Failed dependencies:"; echo "	$r is needed by (installed) $p-3:1.0-1.x86_64"; bad=1 ;; esac
           done
         done
         [ $bad = 1 ] && return 1
       fi
       [ $test = 1 ] && return 0
       rc=0
       for a in "${args[@]}"; do
         if [ -e "$STUCK/$a" ] || { [ $noscripts = 0 ] && [ -e "$BAD/$a" ]; }; then echo "error: %preun($a) scriptlet failed"; rc=1; continue; fi
         rm -f "$DB/$a"
       done
       return $rc ;;
  esac
}
`

// rpm 삭제 스크립트를 가짜 rpm DB 로 돌려 본다(실제 rpm 은 VM 에서 시험용 rpm 으로 확인).
func TestRpmRemoveScriptFake(t *testing.T) {
	b := findBash(t)
	type pkg = map[string]string // 이름 → Requires
	base := pkg{
		"nvidia-driver": "", "nvidia-driver-libs": "nvidia-driver", "kmod-nvidia-latest-dkms": "nvidia-driver",
		"nvidia-persistenced": "", "cuda-drivers": "nvidia-driver nvidia-driver-libs",
		"nvidia-container-toolkit": "libnvidia-container1", "libnvidia-container1": "",
		"datacenter-gpu-manager-4-core": "", "bash": "",
	}
	with := func(extra pkg) pkg {
		m := pkg{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	keep := []string{"bash", "datacenter-gpu-manager-4-core", "libnvidia-container1", "nvidia-container-toolkit"}
	plus := func(x ...string) []string {
		r := append(append([]string{}, keep...), x...)
		sort.Strings(r)
		return r
	}
	for _, c := range []struct {
		name    string
		db      pkg
		bad     []string // scriptlet 실패
		stuck   []string // 삭제 안 됨
		rc      int
		left    []string // 남아야 하는 패키지
		fmRec   bool     // fabricmanager 기록 파일
		altGone bool     // alternate-install-present 삭제됨
		nodeps  bool     // rpm -e --nodeps 를 썼는지
		says    []string
	}{
		{name: "기본+의존+FM", db: with(pkg{"nvidia-fabricmanager-550": "nvidia-driver", "nvidia-gds": "cuda-drivers"}),
			left: keep, fmRec: true, altGone: true,
			says: []string{"의존 패키지도 함께 삭제합니다: nvidia-gds", "fabricmanager 를 삭제합니다: nvidia-fabricmanager-550", "rpm 드라이버 삭제 완료"}},
		{name: "CUDA toolkit 의존", db: with(pkg{"cuda-runtime-12-4": "cuda-drivers", "cuda-12-4": "cuda-runtime-12-4", "nvidia-gds": "cuda-drivers"}),
			left: plus("cuda-12-4", "cuda-runtime-12-4", "nvidia-gds"), altGone: true, nodeps: true,
			says: []string{"[경고] CUDA toolkit rpm 은 남깁니다: cuda-12-4 cuda-runtime-12-4", "남길 패키지가 드라이버 rpm 에 의존합니다: cuda-runtime-12-4 → 대상 패키지만 --nodeps"}},
		{name: "DCGM 의존", db: with(pkg{"datacenter-gpu-manager-4-core": "libnvidia-ml", "libnvidia-ml": ""}),
			left: keep, altGone: true, nodeps: true,
			says: []string{"남길 패키지가 드라이버 rpm 에 의존합니다: datacenter-gpu-manager-4-core"}},
		{name: "시스템 패키지 의존", db: with(pkg{"myapp": "nvidia-driver-libs"}),
			left: plus("myapp"), altGone: true, nodeps: true,
			says: []string{"남길 패키지가 드라이버 rpm 에 의존합니다: myapp"}},
		{name: "scriptlet 실패", db: base, bad: []string{"nvidia-persistenced"},
			left: keep, altGone: true, nodeps: true,
			says: []string{"rpm -e  실패", "rpm -e --nodeps 실패", "rpm 드라이버 삭제 완료"}},
		{name: "본체 남음", db: base, stuck: []string{"kmod-nvidia-latest-dkms"}, rc: 1, nodeps: true,
			left: plus("kmod-nvidia-latest-dkms"),
			says: []string{"GI_WHY=삭제 후에도 rpm 드라이버 본체 패키지가 남아 있습니다: kmod-nvidia-latest-dkms"}},
		{name: "본체 없음", db: pkg{"libnvidia-ml": "", "bash": ""}, left: []string{"bash", "libnvidia-ml"},
			says: []string{"본체 패키지가 없어 삭제하지 않습니다"}},
	} {
		dir := filepath.ToSlash(t.TempDir())
		for _, d := range []string{"db", "bad", "stuck", "alt"} {
			os.MkdirAll(filepath.Join(dir, d), 0o755)
		}
		for n, req := range c.db {
			os.WriteFile(filepath.Join(dir, "db", n), []byte(req), 0o644)
		}
		for _, n := range c.bad {
			os.WriteFile(filepath.Join(dir, "bad", n), nil, 0o644)
		}
		for _, n := range c.stuck {
			os.WriteFile(filepath.Join(dir, "stuck", n), nil, 0o644)
		}
		os.WriteFile(filepath.Join(dir, "alt", "alternate-install-present"), nil, 0o644)
		s := strings.ReplaceAll(rpmRemoveScript, fmRecordFile, dir+"/rec/fm")
		s = strings.ReplaceAll(s, "alt_dir=/usr/lib/nvidia", "alt_dir="+dir+"/alt")
		cmd := exec.Command(b, "-c", fakeRpm+s)
		cmd.Env = append(os.Environ(), "DB="+dir+"/db", "BAD="+dir+"/bad", "STUCK="+dir+"/stuck", "LOG="+dir+"/log")
		outB, _ := cmd.CombinedOutput()
		out := string(outB)
		rc := cmd.ProcessState.ExitCode()
		var left []string
		ents, _ := os.ReadDir(filepath.Join(dir, "db"))
		for _, e := range ents {
			left = append(left, e.Name())
		}
		log, _ := os.ReadFile(filepath.Join(dir, "log"))
		_, recErr := os.Stat(filepath.Join(dir, "rec", "fm"))
		_, altErr := os.Stat(filepath.Join(dir, "alt", "alternate-install-present"))
		nodeps := strings.Contains(string(log), "rpm e test=0 nodeps=1")
		if rc != c.rc || !reflect.DeepEqual(left, c.left) || (recErr == nil) != c.fmRec || (altErr != nil) != c.altGone || nodeps != c.nodeps {
			t.Errorf("%s: rc=%d left=%q fmRec=%v altGone=%v nodeps=%v\n%s\n--- rpm 호출\n%s", c.name, rc, left, recErr == nil, altErr != nil, nodeps, out, log)
			continue
		}
		for _, w := range c.says {
			if !strings.Contains(out, w) {
				t.Errorf("%s: %q 없음\n%s", c.name, w, out)
			}
		}
		// 남겨야 하는 패키지는 어떤 rpm -e 에도 들어가면 안 된다
		for _, l := range strings.Split(string(log), "\n") {
			if !strings.HasPrefix(l, "rpm e test=0") {
				continue
			}
			for _, k := range c.left {
				if slices.Contains(c.stuck, k) {
					continue
				}
				if strings.Contains(l+" ", " "+k+" ") {
					t.Errorf("%s: 남길 패키지 %s 를 삭제 시도: %s", c.name, k, l)
				}
			}
		}
	}
}
