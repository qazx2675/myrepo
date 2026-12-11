package main

import (
	"bufio"
	"bytes"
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
		{0, 0, []int{1, 0}, "", []string{"kill-jobs", mountRun, "kill-again", mountRun, "restore", "verify", "dcgm-mount", "dcgm-start", "rc.local"}},
		{0, 1, []int{1}, "gpu process kill failed", []string{"kill-jobs", mountRun, "kill-again", "diag", "restore"}},
		{0, -1, []int{1}, "gpu process kill failed", []string{"kill-jobs", mountRun, "kill-again"}},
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

// 묻지 않은 프로세스로 실패한 서버만 묻고, y 면 KillJobs 로 바로 다시 설치할 대상이 된다.
func TestAskRetryBusy(t *testing.T) {
	mk := func() (busy, other *Target, ts []*Target) {
		busy = &Target{Entry: Entry{Host: "gpu01"}, Fail: "install failed(retry after unload)", BusyProcs: []string{"123 root S python"}, RemoveRpm: true}
		other = &Target{Entry: Entry{Host: "gpu02"}, Fail: "gpu in use(not killed)"}
		return busy, other, []*Target{busy, other}
	}
	busy, other, ts := mk()
	var out bytes.Buffer
	got := AskRetryBusy(bufio.NewReader(strings.NewReader("x\ny\n")), &out, ts)
	if len(got) != 1 || got[0] != busy || busy.Fail != "" || !busy.KillJobs || busy.RemoveRpm || other.KillJobs {
		t.Errorf("y: %+v %+v", busy, other)
	}
	if !strings.Contains(out.String(), "123 root S python") || strings.Contains(out.String(), "gpu02") {
		t.Errorf("출력: %s", out.String())
	}
	for _, in := range []string{"n\n", ""} {
		busy, _, ts = mk()
		if got := AskRetryBusy(bufio.NewReader(strings.NewReader(in)), &out, ts); got != nil || busy.Fail == "" || busy.KillJobs {
			t.Errorf("%q: %+v", in, busy)
		}
	}
}
