package main

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestAskKillJobs(t *testing.T) {
	mk := func() []*Target {
		st := func(procs ...string) *HostStatus { return &HostStatus{GPUs: 8, GPUProcs: procs} }
		return []*Target{
			{Entry: Entry{"busy", "1"}, Status: st("123 kim 01:02 python3")},
			{Entry: Entry{"idle", "1"}, Status: st()},
			{Entry: Entry{"skipped", "1"}, Status: st("9 a 00:01 x"), Skip: skipSameVersion},
			{Entry: Entry{"down", "1"}, Status: st("9 a 00:01 x"), Fail: "응답 없음"},
		}
	}
	var out bytes.Buffer
	ts := mk()
	if err := AskKillJobs(bufio.NewReader(strings.NewReader("\ny\n")), &out, ts); err != nil {
		t.Fatal(err)
	}
	if !ts[0].KillJobs || ts[0].Fail != "" || ts[1].KillJobs || ts[2].KillJobs || ts[3].KillJobs {
		t.Errorf("y: %+v", ts[0])
	}
	if s := out.String(); !strings.Contains(s, "123 kim 01:02 python3") || strings.Contains(s, "skipped") || !strings.Contains(s, "1대") {
		t.Errorf("%s", s)
	}
	ts = mk()
	if err := AskKillJobs(bufio.NewReader(strings.NewReader("n\n")), &out, ts); err != nil || ts[0].KillJobs ||
		ts[0].Fail != "gpu in use(not killed)" || ts[1].Fail != "" || ts[2].Fail != "" {
		t.Errorf("n: %v %+v", err, ts[0])
	}
	if err := AskKillJobs(bufio.NewReader(strings.NewReader("")), &out, mk()); err == nil {
		t.Error("EOF 는 오류여야 함")
	}
	out.Reset()
	if err := AskKillJobs(bufio.NewReader(strings.NewReader("")), &out, mk()[1:]); err != nil || out.Len() != 0 {
		t.Errorf("대상이 없으면 묻지 않아야 함: %v %s", err, out.String())
	}
}

func TestKillJobs(t *testing.T) {
	for _, c := range []struct {
		rc, rc2 int
		install []int
		fail    string
		kinds   []string
	}{
		{0, 0, []int{0}, "", []string{"kill-jobs", mountRun, "restore", "verify", "dcgm-mount", "dcgm-start", "rc.local"}},
		{0, 0, []int{1, 0}, "", []string{"kill-jobs", mountRun, "verify", "kill-again", mountRun, "restore", "verify", "dcgm-mount", "dcgm-start", "rc.local"}},
		{0, 1, []int{1}, "gpu process kill failed", []string{"kill-jobs", mountRun, "verify", "kill-again", "diag", "restore"}},
		{0, -1, []int{1}, "gpu process kill failed", []string{"kill-jobs", mountRun, "verify", "kill-again"}},
		{1, 0, nil, "gpu process kill failed", []string{"kill-jobs", "restore"}},
		{-1, 0, nil, "gpu process kill failed", []string{"kill-jobs"}},
	} {
		f := &fakeHost{installRC: c.install, driver: "550.54.14", killRC: c.rc, kill2RC: c.rc2, killOut: "GI_WHY=모듈 nvidia_uvm 사용 수 1, 사용 모듈: 없음"}
		f.use(t)
		tg := newTarget(methodMount, okStatus())
		tg.KillJobs = true
		installHost(&Config{AutofsPath: "/auto"}, tg)
		if tg.Fail != c.fail || !reflect.DeepEqual(f.kinds(), c.kinds) {
			t.Errorf("rc=%d: fail=%q %q", c.rc, tg.Fail, f.kinds())
		}
		if c.rc == 1 && !strings.Contains(screen.(*bytes.Buffer).String(), "원인: 모듈 nvidia_uvm 사용 수 1") {
			t.Errorf("GI_WHY 가 화면에 없음: %s", screen)
		}
	}
}

func TestUnloadUnknown(t *testing.T) {
	f := &fakeHost{installRC: []int{1}, unloadRC: -1}
	f.use(t)
	tg := newTarget(methodMount, okStatus())
	installHost(&Config{AutofsPath: "/auto"}, tg)
	if tg.Fail != "unload result unknown(no retry)" || !reflect.DeepEqual(f.kinds(), []string{"unload"}) {
		t.Errorf("fail=%q %q", tg.Fail, f.kinds())
	}
}

// unloadScript 경로에서도 모듈이 남아 실패(rc!=0)하면 설치를 진행하지 않고 원인을 표시한 뒤 서비스를 원복한다.
func TestUnloadFailed(t *testing.T) {
	for _, c := range []struct {
		name      string
		rc, rc2   int
		installRC []int
		fail      string
		kinds     []string
		wantWhy   bool
	}{
		{"첫 언로드 실패", 1, 0, []int{0}, "nvidia module unload failed", []string{"unload", "restore"}, true},
		{"재시도 전 언로드 실패", 0, 1, []int{1}, "nvidia module unload failed", []string{"unload", mountRun, "verify", "unload", "diag", "restore"}, true},
		{"재시도 전 언로드 결과 모름", 0, -1, []int{1}, "unload result unknown(no retry)", []string{"unload", mountRun, "verify", "unload"}, false},
	} {
		f := &fakeHost{installRC: c.installRC, unloadRC: c.rc, unload2RC: c.rc2, unloadOut: "GI_WHY=모듈 nvidia_uvm 사용 수 1, 사용 모듈: 없음"}
		f.use(t)
		tg := newTarget(methodMount, okStatus())
		installHost(&Config{AutofsPath: "/auto"}, tg)
		if tg.Fail != c.fail || !reflect.DeepEqual(f.kinds(), c.kinds) {
			t.Errorf("%s: fail=%q %q", c.name, tg.Fail, f.kinds())
		}
		if c.wantWhy && !strings.Contains(screen.(*bytes.Buffer).String(), "원인: 모듈 nvidia_uvm 사용 수 1") {
			t.Errorf("%s: GI_WHY 가 화면에 없음: %s", c.name, screen)
		}
	}
}

func TestParseGPUProcs(t *testing.T) {
	out := "h1: GI_BEGIN\nh1: GI_GPUPROC=12 kim 01:02 python3\nh1: GI_GPUPROC=34 lee 2-03:04:05 train\nh1: GI_END\n"
	st := parseSurvey(out, "", []string{"h1"})["h1"]
	if !reflect.DeepEqual(st.GPUProcs, []string{"12 kim 01:02 python3", "34 lee 2-03:04:05 train"}) {
		t.Errorf("%+v", st)
	}
}

// 설치할 서버는 모두 프로세스를 종료하고, 제외한 서버(n·건너뜀)는 그대로 둔다.
func TestKillAll(t *testing.T) {
	a := &Target{}
	b := &Target{Fail: "gpu in use(not killed)"}
	c := &Target{Skip: "같은 버전"}
	var out bytes.Buffer
	KillAll(&out, []*Target{a, b, c})
	if !a.KillJobs || b.KillJobs || c.KillJobs || out.Len() == 0 {
		t.Errorf("%v %v %v", a.KillJobs, b.KillJobs, c.KillJobs)
	}
}

// 프로세스 없는 서버를 먼저 설치한 뒤에 묻고, y 면 나머지를 종료하고 설치한다.
func TestInstallInOrder(t *testing.T) {
	for _, c := range []struct {
		input string
		want  []string
		fail  string
	}{
		{"y\n", []string{"free", "busy"}, ""},
		{"n\n", []string{"free"}, "gpu in use(not killed)"},
		{"", []string{"free"}, "gpu in use(not killed)"},
	} {
		free := &Target{Entry: Entry{Host: "free"}, Status: &HostStatus{GPUs: 1}}
		busy := &Target{Entry: Entry{Host: "busy"}, Status: &HostStatus{GPUs: 1, GPUProcs: []string{"12 kim 01:02 python3"}}}
		var out bytes.Buffer
		var done []string
		installInOrder(bufio.NewReader(strings.NewReader(c.input)), &out, []*Target{busy, free}, 1, func(tg *Target) {
			if tg.Host == "free" && strings.Contains(out.String(), "y/n") {
				t.Error("프로세스 없는 서버보다 질문이 먼저 나옴")
			}
			if !tg.KillJobs {
				t.Errorf("%s: KillJobs 아님", tg.Host)
			}
			done = append(done, tg.Host)
		})
		if !reflect.DeepEqual(done, c.want) || busy.Fail != c.fail {
			t.Errorf("%q: %q %q", c.input, done, busy.Fail)
		}
	}
}

// 원격 스크립트는 bash 문법 오류가 없어야 한다.
func TestGPUScriptsSyntax(t *testing.T) {
	b := findBash(t)
	for name, s := range map[string]string{"kill0": gpuKillScript(0), "kill1": gpuKillScript(1), "unload": unloadScript,
		"diag": diagScript, "restore": restoreScript, "leftover": leftoverScript, "proc": gpuProcScript} {
		// Windows 명령줄 길이(32K) 제한에 잘리지 않게 표준입력으로 넘긴다.
		cmd := exec.Command(b, "-n")
		cmd.Stdin = strings.NewReader(s)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", name, err, out)
		}
	}
}

// 강제 종료는 systemd 밖(컨테이너·스크립트)에서 띄운 nv-hostengine 등도 대상으로 하고,
// 종료한 프로세스가 끝날 때까지 기다린 뒤 모듈을 내린다.
func TestGPUKillScriptAll(t *testing.T) {
	s := gpuKillScript(0)
	if strings.Contains(s, "$(gpu_pids)") || !strings.Contains(s, "pids=$(gpu_pids all)") ||
		!strings.Contains(s, "[ -z \"$(gpu_pids all)\" ]") {
		t.Error("강제 종료 대상에 관리 데몬(nv-hostengine 등)이 빠짐")
	}
	if i, j := strings.Index(s, "wait_gone $killed"), strings.LastIndex(s, "\n  unload\n"); i < 0 || j < i {
		t.Error("종료한 프로세스가 끝나기를 기다린 뒤 unload 해야 함")
	}
	if !strings.HasSuffix(s, "\nwhy\nexit 1\n)") {
		t.Error("모듈이 남아 루프가 끝나면 why 후 exit 1 이어야 함")
	}
}

// wait_gone 은 프로세스가 끝나면 바로 돌아온다.
func TestWaitGone(t *testing.T) {
	b := findBash(t)
	out, err := exec.Command(b, "-c", gpuKillFunc+`sleep 30 & p=$!
(sleep 1; kill $p) &
s=$SECONDS
wait_gone $p; echo "rc=$? t=$((SECONDS-s))"`).Output()
	got := strings.TrimSpace(string(out))
	if err != nil || !strings.HasPrefix(got, "rc=0 t=") || len(got) > len("rc=0 t=9") {
		t.Errorf("%v %q", err, got)
	}
}

// DCGM 은 유닛 파일을 건드리지 않고 /run drop-in 으로 잠그고(중지보다 먼저), 원복 때 drop-in 을 지운 뒤 다시 켠다.
func TestDcgmDropInLock(t *testing.T) {
	lock := strings.Index(gpuFreeFunc, "lock_unit $s")
	stop := strings.Index(gpuFreeFunc, "do stop_unit $s")
	if lock < 0 || stop < 0 || lock > stop || !strings.Contains(gpuFreeFunc, `Restart=no`) ||
		!strings.Contains(gpuFreeFunc, `ConditionPathExists=!`) || strings.Contains(gpuFreeFunc, "systemctl mask") {
		t.Errorf("stop_daemons 잠금 순서/내용이 다릅니다")
	}
	rm := strings.Index(restoreScript, "rm -f $d/gpu_install.conf")
	start := strings.Index(restoreScript, "systemctl start")
	if rm < 0 || start < 0 || rm > start {
		t.Errorf("restore 가 drop-in 을 지우기 전에 서비스를 켭니다")
	}
}

// runFakeModuleScript 는 가짜 lsmod·rmmod·sleep·systemctl 환경에서 원격 스크립트를 runOnHost 래퍼와 같은 형태로 돌린다.
// unloadAt > 0 이면 sleep 30 이 unloadAt 번 일어난 뒤 rmmod 가 성공해 nvidia 모듈이 내려간 것으로 바뀐다(nvidiafb 는 남김).
func runFakeModuleScript(t *testing.T, script string, unloadAt int) (out string, rc int, sleeps int) {
	t.Helper()
	b := findBash(t)
	dir := filepath.ToSlash(t.TempDir())
	modFile := dir + "/mods"
	sleepFile := dir + "/sleeps"
	if err := os.WriteFile(modFile, []byte("nvidia 56789012 1 nvidia_uvm\nnvidia_uvm 1234567 1\nnvidiafb 53248 0\nnvidia_wmi_ec_backlight 16384 0\ni2c_nvidia_gpu 16384 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sleepFile, []byte("0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Windows MSYS2 fork 비용을 줄이기 위해 unload 안쪽 2초×15회 반복만 1회(가상 30초 경과)로 줄여 실행한다.
	if !strings.Contains(script, "for v2 in $(seq 15); do") {
		t.Fatal("unload 안쪽 반복 형식이 바뀜")
	}
	script = strings.Replace(script, "for v2 in $(seq 15); do", "for v2 in 1; do", 1)
	unloadStr := "999"
	if unloadAt > 0 {
		unloadStr = strconv.Itoa(unloadAt)
	}
	fake := "export GI_MODPROBED=" + shQuote(dir+"/modprobe.d") +
		"\nexport GI_MODPROBE_HELPER=" + shQuote(dir+"/gpu_install.modprobe") +
		"\nexport GI_BLOCKED_LOG=" + shQuote(dir+"/gpu_install.blocked") +
		"\nexport GI_STOP_STATE=" + shQuote(dir+"/stopped") +
		"\nexport GI_SYSTEMD_RUN=" + shQuote(dir+"/systemd") +
		"\nMODFILE=" + shQuote(modFile) + "\nSLEEPFILE=" + shQuote(sleepFile) + "\nUNLOAD_AT=" + unloadStr + "\n"
	fake += `lsmod() { printf '%s\n' "$(<"$MODFILE")"; }
rmmod() {
  local n=$(<"$SLEEPFILE")
  if [ "$n" -ge "$UNLOAD_AT" ]; then
    printf 'nvidiafb 53248 0\nnvidia_wmi_ec_backlight 16384 0\ni2c_nvidia_gpu 16384 0\n' >"$MODFILE"
    return 0
  fi
  return 1
}
sleep() {
  if [ "$1" = 2 ]; then
    SECONDS=$((SECONDS + 30))
  elif [ "$1" = 30 ]; then
    SECONDS=$((SECONDS + 30))
    local n=$(<"$SLEEPFILE")
    printf '%d\n' $((n+1)) >"$SLEEPFILE"
  fi
}
systemctl() {
  case "$1" in
    is-active) echo inactive; return 3 ;;
    show) echo LoadState=not-found; return 0 ;;
  esac
  return 0
}
timeout() {
  while [ $# -gt 0 ]; do
    case "$1" in
      -k) shift 2 ;;
      [0-9]*) shift; break ;;
      *) shift ;;
    esac
  done
  "$@"
}
find() { return 0; }
pkill() { return 1; }
pgrep() { return 1; }
nvidia-smi() { return 0; }
`
	full := fake + "{\n" + script + "\n} 2>&1\necho \"" + mkRC + "$?\"\nexit 0\n"
	cmd := exec.Command(b)
	cmd.Stdin = strings.NewReader(full)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash 실행 실패: %v\n%s", err, raw)
	}
	rc = -1
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		if v, ok := strings.CutPrefix(l, mkRC); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				rc = n
			}
			continue
		}
		lines = append(lines, l)
	}
	sb, _ := os.ReadFile(sleepFile)
	sleeps, _ = strconv.Atoi(strings.TrimSpace(string(sb)))
	return strings.Join(lines, "\n"), rc, sleeps
}

// 모듈이 끝까지 내려가지 않으면 보이는 프로세스가 없어도 rc=1 로 끝나고,
// 매 반복 점유 증거를 로그에 남기며 GI_WHY= 는 최종 실패 때만 찍는다.
func TestModuleRemainsFailsAndRetries(t *testing.T) {
	for name, script := range map[string]string{"kill0": gpuKillScript(0), "unload": unloadScript} {
		t.Run(name+"/모듈남음", func(t *testing.T) {
			out, rc, sleeps := runFakeModuleScript(t, script, 0)
			if rc != 1 {
				t.Fatalf("rc=%d (기대 1)\n%s", rc, out)
			}
			if sleeps != 5 {
				t.Errorf("약 5분 대기(30초×5회) 기대: sleeps=%d\n%s", sleeps, out)
			}
			evCount := strings.Count(out, "--- 점유 증거")
			if evCount != sleeps+1 {
				t.Errorf("반복마다 증거 기록 필요: 증거=%d회, 대기=%d회\n%s", evCount, sleeps, out)
			}
			if !strings.Contains(out, "GI_WHY=모듈 nvidia_uvm 사용 수 1") {
				t.Errorf("최종 GI_WHY 누락\n%s", out)
			}
			// GI_WHY 는 마지막 점유 증거 뒤(최종 실패 때)에만 나와야 한다.
			if strings.Index(out, "GI_WHY=") < strings.LastIndex(out, "--- 점유 증거") {
				t.Errorf("중간 반복에서 GI_WHY 가 출력됨\n%s", out)
			}
		})
		t.Run(name+"/반복후내려감", func(t *testing.T) {
			out, rc, sleeps := runFakeModuleScript(t, script, 2)
			if rc != 0 || sleeps != 2 {
				t.Fatalf("rc=%d sleeps=%d (기대 0, 2)\n%s", rc, sleeps, out)
			}
			if strings.Count(out, "--- 점유 증거") != 2 {
				t.Errorf("성공 전 2회만 증거가 찍혀야 함\n%s", out)
			}
			if strings.Contains(out, "GI_WHY=") {
				t.Errorf("성공했는데 GI_WHY 가 찍힘\n%s", out)
			}
		})
	}
}

// 매 반복 점유 증거가 refcnt·holders·nvidia/refcnt·uvm/caps PID(comm·cgroup 마지막 줄)·nvidia-dcgm 상태를 모두 남긴다.
func TestLogBusyEvidence(t *testing.T) {
	b := findBash(t)
	dir := filepath.ToSlash(t.TempDir())
	for _, p := range []string{
		dir + "/sys/module/nvidia_uvm/holders/test_holder",
		dir + "/sys/module/nvidia",
		dir + "/proc/12345",
		dir + "/proc/67890",
	} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(dir+"/sys/module/nvidia_uvm/refcnt", []byte("2\n"), 0o644)
	os.WriteFile(dir+"/sys/module/nvidia/refcnt", []byte("3\n"), 0o644)
	os.WriteFile(dir+"/proc/12345/comm", []byte("python3\n"), 0o644)
	os.WriteFile(dir+"/proc/12345/cgroup", []byte("1:name=systemd:/first.slice\n0::/kubepods/pod1\n"), 0o644)
	os.WriteFile(dir+"/proc/67890/comm", []byte("cap_holder\n"), 0o644)
	os.WriteFile(dir+"/proc/67890/cgroup", []byte("0::/system.slice/demo.service\n"), 0o644)

	fn := strings.ReplaceAll(gpuFreeFunc, "/sys/module", dir+"/sys/module")
	fn = strings.ReplaceAll(fn, "/proc/$p/", dir+"/proc/$p/")
	script := `systemctl() { echo inactive; return 3; }
timeout() { shift; "$@"; }
find() { printf '/proc/12345/fd/3\n/proc/67890/fd/9\n'; }
` + fn + "\nlog_busy 2 90\n"
	cmd := exec.Command(b)
	cmd.Stdin = strings.NewReader(script)
	raw, err := cmd.CombinedOutput()
	out := string(raw)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		"nvidia_uvm.refcnt=2",
		"nvidia_uvm.holders=test_holder",
		"nvidia.refcnt=3",
		"nvidia-dcgm=inactive",
		"pid=12345 comm=python3 cgroup=0::/kubepods/pod1",
		"pid=67890 comm=cap_holder cgroup=0::/system.slice/demo.service",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("%q 없음\n%s", want, out)
		}
	}
	if strings.Contains(out, "first.slice") || strings.Contains(out, "GI_WHY=") {
		t.Errorf("cgroup 첫 줄이나 GI_WHY 가 들어가면 안 됨\n%s", out)
	}
}

// 언로드 중에는 nvidia 전체·char-major-195 를 막고(all), 언로드 성공 뒤에는 installer 모드로 전환해
// 외부 프로세스의 nvidia/nvidia_uvm 재로드는 막고 nvidia-installer 의 modprobe nvidia-drm 만 통과시키며,
// restoreScript 는 차단 기록을 출력하고 임시 파일을 모두 정리한다.
func TestModprobeBlockAndRestore(t *testing.T) {
	b := findBash(t)
	for name, script := range map[string]string{"kill0": gpuKillScript(0), "unload": unloadScript} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.ToSlash(t.TempDir())
			modFile := dir + "/mods"
			capFile := dir + "/during_rmmod.conf"
			modprobeDir := dir + "/modprobe.d"
			helperFile := dir + "/gpu_install.modprobe"
			blockedLog := dir + "/gpu_install.blocked"
			stateFile := dir + "/stopped"
			systemdDir := dir + "/systemd"
			if err := os.WriteFile(modFile, []byte("nvidia 56789012 1 nvidia_uvm\nnvidia_uvm 1234567 0\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			env := fmtFakeModEnv(dir, modFile, capFile, modprobeDir, helperFile, blockedLog, stateFile, systemdDir)
			full := env + "{\n" + script + "\n} 2>&1\necho \"" + mkRC + "$?\"\nexit 0\n"
			cmd := exec.Command(b)
			cmd.Stdin = strings.NewReader(full)
			raw, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("실행 실패: %v\n%s", err, raw)
			}
			if !strings.Contains(string(raw), mkRC+"0") {
				t.Fatalf("기대 rc=0:\n%s", raw)
			}
			during, err := os.ReadFile(capFile)
			if err != nil {
				t.Fatalf("rmmod 중 캡처 실패: %v", err)
			}
			for _, want := range []string{"alias char-major-195* off", "softdep nvidia pre:", "softdep nvidia_uvm pre:", "block nvidia", "block nvidia_drm", "block nvidia_uvm"} {
				if !strings.Contains(string(during), want) {
					t.Errorf("언로드 중 %q 누락:\n%s", want, during)
				}
			}
			if _, err := os.Stat(helperFile); err != nil {
				t.Fatalf("modprobe helper 미생성: %v", err)
			}
			for _, cf := range []string{modprobeDir + "/00-gpu_install.conf", modprobeDir + "/zz-gpu_install.conf"} {
				after, err := os.ReadFile(cf)
				if err != nil {
					t.Fatalf("%s 읽기 실패: %v", cf, err)
				}
				for _, want := range []string{"alias char-major-195* off", "softdep nvidia pre:", "allow_installer nvidia ", "allow_installer nvidia_drm ", "softdep nvidia_uvm pre:", "block nvidia_uvm"} {
					if !strings.Contains(string(after), want) {
						t.Errorf("%s 에 %q 누락:\n%s", cf, want, after)
					}
				}
			}
			// 외부 호출자는 allow_installer 여도 차단되고 blockedLog 에 기록되어야 한다.
			realMP := dir + "/real_modprobe"
			realCalls := dir + "/real_calls"
			if err := os.WriteFile(realMP, []byte("#!/bin/sh\necho \"$*\" >>"+shQuote(realCalls)+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			instBin := dir + "/nvidia-installe"
			if err := os.WriteFile(instBin, []byte("#!/bin/sh\n\"$@\"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			hcmd := exec.Command(b)
			hcmd.Stdin = strings.NewReader("export GI_REAL_MODPROBE=" + shQuote(realMP) + "\n" +
				"if /bin/sh " + shQuote(helperFile) + " allow_installer nvidia_drm; then echo EXT_ALLOW; else echo EXT_BLOCK; fi\n" +
				"if /bin/sh " + shQuote(helperFile) + " block nvidia_uvm; then echo UVM_ALLOW; else echo UVM_BLOCK; fi\n" +
				"if " + shQuote(instBin) + " /bin/sh " + shQuote(helperFile) + " allow_installer nvidia_drm modeset=1; then echo INST_ALLOW; else echo INST_BLOCK; fi\n")
			hraw, err := hcmd.CombinedOutput()
			if err != nil {
				t.Fatalf("helper 테스트 실행 실패: %v\n%s", err, hraw)
			}
			hout := string(hraw)
			for _, want := range []string{"EXT_BLOCK", "UVM_BLOCK", "INST_ALLOW"} {
				if !strings.Contains(hout, want) {
					t.Errorf("helper 기대 %q 누락:\n%s", want, hout)
				}
			}
			rcalls, _ := os.ReadFile(realCalls)
			if strings.TrimSpace(string(rcalls)) != "nvidia_drm modeset=1" {
				t.Errorf("실제 modprobe 전달 불일치: %q", string(rcalls))
			}
			// installer 통과 후에는 nvidia/drm 차단은 풀리고 nvidia_uvm 차단만 남아야 한다.
			afterInst, _ := os.ReadFile(modprobeDir + "/00-gpu_install.conf")
			if strings.Contains(string(afterInst), "allow_installer nvidia_drm") || !strings.Contains(string(afterInst), "blacklist nvidia_uvm") {
				t.Errorf("installer 통과 후 conf 상태 이상:\n%s", afterInst)
			}
			// restoreScript 로 정리하면 차단 로그를 출력하고 차단·helper·로그·상태 파일을 모두 지워야 한다.
			rcmd := exec.Command(b)
			rcmd.Stdin = strings.NewReader(env + "{\n" + restoreScript + "\n} 2>&1\necho \"" + mkRC + "$?\"\nexit 0\n")
			rraw, err := rcmd.CombinedOutput()
			if err != nil || !strings.Contains(string(rraw), mkRC+"0") {
				t.Fatalf("restore 실패: %v\n%s", err, rraw)
			}
			if !strings.Contains(string(rraw), "설치 중 차단한 외부 모듈 로드 시도") || !strings.Contains(string(rraw), "nvidia_drm") {
				t.Errorf("restore 차단 로그 출력 누락:\n%s", rraw)
			}
			for _, p := range []string{modprobeDir + "/00-gpu_install.conf", modprobeDir + "/zz-gpu_install.conf", helperFile, blockedLog, stateFile} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Errorf("restore 후 %s 가 남아 있음", p)
				}
			}
		})
	}
}

func fmtFakeModEnv(dir, modFile, capFile, modprobeDir, helperFile, blockedLog, stateFile, systemdDir string) string {
	return "export GI_MODPROBED=" + shQuote(modprobeDir) +
		"\nexport GI_MODPROBE_HELPER=" + shQuote(helperFile) +
		"\nexport GI_BLOCKED_LOG=" + shQuote(blockedLog) +
		"\nexport GI_STOP_STATE=" + shQuote(stateFile) +
		"\nexport GI_SYSTEMD_RUN=" + shQuote(systemdDir) +
		"\nMODFILE=" + shQuote(modFile) +
		"\nCAPFILE=" + shQuote(capFile) +
		"\n" + `lsmod() { printf '%s\n' "$(<"$MODFILE")"; }
rmmod() {
  cp "$GI_MODPROBED/00-gpu_install.conf" "$CAPFILE" 2>/dev/null || true
  : >"$MODFILE"
  return 0
}
systemctl() {
  case "$1" in
    is-active) echo inactive; return 3 ;;
    show) echo LoadState=not-found; return 0 ;;
  esac
  return 0
}
timeout() {
  while [ $# -gt 0 ]; do
    case "$1" in
      -k) shift 2 ;;
      [0-9]*) shift; break ;;
      *) shift ;;
    esac
  done
  "$@"
}
find() { return 0; }
pkill() { return 1; }
pgrep() { return 1; }
udevadm() { return 0; }
nvidia-smi() { return 0; }
`
}

// stop_owner 는 1회차($2=0)에도 본체 서비스에 drop-in 잠금을 걸고 멈추며, RestartPolicy 가 있는 컨테이너도 중지한다.
func TestStopOwnerLocksUnitAndStopsContainerFirstRound(t *testing.T) {
	b := findBash(t)
	dir := filepath.ToSlash(t.TempDir())
	for _, p := range []string{dir + "/proc/4242", dir + "/proc/5252", dir + "/systemd"} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(dir+"/proc/4242/comm", []byte("python3\n"), 0o644)
	os.WriteFile(dir+"/proc/4242/cgroup", []byte("0::/system.slice/custom-gpu-worker.service\n"), 0o644)
	cid := strings.Repeat("a", 64)
	os.WriteFile(dir+"/proc/5252/comm", []byte("python3\n"), 0o644)
	os.WriteFile(dir+"/proc/5252/cgroup", []byte("0::/system.slice/docker-"+cid+".scope\n"), 0o644)

	fn := strings.ReplaceAll(gpuFreeFunc+gpuKillFunc, "/proc/$1/", dir+"/proc/$1/")
	script := "export GI_STOP_STATE=" + shQuote(dir+"/stopped") +
		"\nexport GI_SYSTEMD_RUN=" + shQuote(dir+"/systemd") +
		"\nCALLS=" + shQuote(dir+"/calls") + "\n" + `systemctl() {
  echo "systemctl $*" >>"$CALLS"
  case "$1" in
    show)
      case "$*" in
        *LoadState*) echo "LoadState=loaded" ;;
        *MainPID*) echo "MainPID=4242" ;;
        *Id*) echo "Id=custom-gpu-worker.service" ;;
      esac ;;
    is-active) echo "active" ;;
  esac
  return 0
}
docker() {
  echo "docker $*" >>"$CALLS"
  [ "$1" = inspect ] && echo "always"
  return 0
}
timeout() { shift; "$@"; }
` + fn + "\nstop_owner 4242 0\nstop_owner 5252 0\n"
	cmd := exec.Command(b)
	cmd.Stdin = strings.NewReader(script)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	dropIn := dir + "/systemd/custom-gpu-worker.service.d/gpu_install.conf"
	if _, err := os.Stat(dropIn); err != nil {
		t.Errorf("1회차에 서비스 drop-in 이 생성되지 않음: %v", err)
	}
	calls, _ := os.ReadFile(dir + "/calls")
	if !strings.Contains(string(calls), "systemctl stop custom-gpu-worker.service") {
		t.Errorf("서비스 중지 누락:\n%s", calls)
	}
	if !strings.Contains(string(calls), "docker stop -t 10 "+cid) {
		t.Errorf("1회차에 컨테이너 중지 누락:\n%s", calls)
	}
	st, _ := os.ReadFile(dir + "/stopped")
	for _, want := range []string{"lock custom-gpu-worker", "unit custom-gpu-worker.service", "docker " + cid} {
		if !strings.Contains(string(st), want) {
			t.Errorf("stopped 파일에 %q 누락:\n%s", want, st)
		}
	}
}

// why() 는 열린 프로세스가 없을 때 refcnt=0 재로드 상태와 refcnt>0 커널 정리 지연 상태를 구분해 안내한다.
func TestWhyDistinguishesReloadVsBusy(t *testing.T) {
	b := findBash(t)
	cases := []struct {
		name  string
		lsmod string
		want  string
	}{
		{"외부 재로드(refcnt=0)", "nvidia 56789012 1 nvidia_uvm\nnvidia_uvm 1234567 0 \n", "외부 모니터링·데몬이 NVIDIA 모듈을 다시 로드했습니다"},
		{"커널 점유(refcnt=1)", "nvidia 56789012 1 nvidia_uvm\nnvidia_uvm 1234567 1 \n", "모듈이 내려가지 않습니다(커널 GPU 메모리 정리 지연 등)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			script := "LSMOD_OUT=" + shQuote(c.lsmod) + "\n" + `lsmod() { printf '%s' "$LSMOD_OUT"; }
find() { return 0; }
timeout() { shift; "$@"; }
` + gpuFreeFunc + "\ngpu_pids() { :; }\nwhy\n"
			cmd := exec.Command(b)
			cmd.Stdin = strings.NewReader(script)
			raw, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, raw)
			}
			if !strings.Contains(string(raw), c.want) {
				t.Errorf("%q 없음:\n%s", c.want, raw)
			}
		})
	}
}
