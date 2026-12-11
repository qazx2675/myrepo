package main

import (
	"bufio"
	"bytes"
	"os/exec"
	"reflect"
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
		f := &fakeHost{installRC: c.install, driver: "550.54.14", killRC: c.rc, kill2RC: c.rc2}
		f.use(t)
		tg := newTarget(methodMount, okStatus())
		tg.KillJobs = true
		installHost(&Config{AutofsPath: "/auto"}, tg)
		if tg.Fail != c.fail || !reflect.DeepEqual(f.kinds(), c.kinds) {
			t.Errorf("rc=%d: fail=%q %q", c.rc, tg.Fail, f.kinds())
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
}

// wait_gone 은 프로세스가 끝나면 바로 돌아온다.
func TestWaitGone(t *testing.T) {
	b := findBash(t)
	out, err := exec.Command(b, "-c", gpuKillFunc+`sleep 30 & p=$!
(sleep 1; kill $p) &
s=$SECONDS
wait_gone $p; echo "rc=$? t=$((SECONDS-s))"`).CombinedOutput()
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
