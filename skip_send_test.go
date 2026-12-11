package main

import (
	"bufio"
	"bytes"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// 결과를 모르거나(-1) 제한시간을 넘기면(124·137) 언로드·재시도를 하지 않는다.
func TestInstallNoRetry(t *testing.T) {
	const rm = "rm -f '/tmp/gpu_install/NVIDIA-Linux-x86_64-550.54.14.run'"
	tmpRun := installCmd + "'/tmp/gpu_install/NVIDIA-Linux-x86_64-550.54.14.run' -s"
	cases := []struct {
		rcs   []int
		fail  string
		kinds []string
	}{
		{[]int{-1}, "install result unknown(no retry)", []string{"mkdir", "unload", tmpRun}},
		{[]int{124}, "install timeout(no retry)", []string{"mkdir", "unload", tmpRun, "restore", rm}},
		{[]int{137}, "install timeout(no retry)", []string{"mkdir", "unload", tmpRun, "restore", rm}},
		{[]int{1, -1}, "install result unknown(no retry)", []string{"mkdir", "unload", tmpRun, "verify", "unload", tmpRun}},
	}
	for _, c := range cases {
		f := &fakeHost{installRC: c.rcs}
		f.use(t)
		tg := newTarget(methodScp, okStatus())
		installHost(&Config{AutofsPath: "/auto"}, tg)
		if tg.Fail != c.fail || !reflect.DeepEqual(f.kinds(), c.kinds) {
			t.Errorf("%v: fail=%q %q", c.rcs, tg.Fail, f.kinds())
		}
	}
}

func TestSkipDcgm(t *testing.T) {
	cases := []struct {
		name        string
		active      string
		remove      bool
		only        bool
		uninstallRC int
		fail, note  string
		kinds       []string
	}{
		{"남김·꺼져 있음", "inactive", false, false, 0, "", "skip(--skip-dcgm)", []string{"unload", mountRun, "restore", "verify", "rc.local"}},
		{"남김·켜져 있음", "active", false, false, 0, "", "skip(--skip-dcgm)", []string{"unload", mountRun, "restore", "verify", "dcgm-resume", "rc.local"}},
		{"삭제 후 설치", "active", true, false, 0, "", "삭제됨", []string{"dcgm-uninstall", "unload", mountRun, "restore", "verify", "rc.local"}},
		{"삭제만", "active", true, true, 0, "", "삭제됨", []string{"dcgm-uninstall"}},
		{"삭제 실패", "active", true, false, 1, "dcgm uninstall failed", "", []string{"dcgm-uninstall"}},
	}
	for _, c := range cases {
		f := &fakeHost{installRC: []int{0}, driver: "550.54.14", uninstallRC: c.uninstallRC}
		f.use(t)
		st := okStatus()
		st.DCGM = DcgmState{Active: c.active, Pkgs: map[string]string{dcgmPrefix + "core": "4.2"}}
		tg := newTarget(methodMount, st)
		tg.RemoveDcgm, tg.RemoveOnly = c.remove, c.only
		installHost(&Config{AutofsPath: "/auto", SkipDcgm: true}, tg)
		if tg.Fail != c.fail || tg.DcgmNote != c.note || !reflect.DeepEqual(f.kinds(), c.kinds) {
			t.Errorf("%s: fail=%q note=%q %q", c.name, tg.Fail, tg.DcgmNote, f.kinds())
		}
	}
}

func TestAskRemoveDcgm(t *testing.T) {
	mk := func() []*Target {
		d := func(name string) *HostStatus {
			return &HostStatus{DCGM: DcgmState{Pkgs: map[string]string{name: "1.0"}}}
		}
		return []*Target{
			{Entry: Entry{"new", "1"}, Status: d(dcgmPrefix + "core"), Method: methodMount},
			{Entry: Entry{"same", "1"}, Status: d("datacenter-gpu-manager"), Skip: skipSameVersion, Method: methodScp},
			{Entry: Entry{"none", "1"}, Status: &HostStatus{}, Method: methodMount},
			{Entry: Entry{"down", "1"}, Status: d(dcgmPrefix + "core"), Fail: "응답 없음"},
		}
	}
	var out bytes.Buffer
	ts := mk()
	if err := AskRemoveDcgm(bufio.NewReader(strings.NewReader("x\ny\n")), &out, ts); err != nil {
		t.Fatal(err)
	}
	if !ts[0].RemoveDcgm || ts[0].RemoveOnly || !ts[1].RemoveDcgm || !ts[1].RemoveOnly || ts[1].Skip != "" ||
		ts[2].RemoveDcgm || ts[3].RemoveDcgm {
		t.Errorf("y: %+v %+v %+v %+v", ts[0], ts[1], ts[2], ts[3])
	}
	if s := out.String(); strings.Contains(s, "down") || strings.Contains(s, "none") || !strings.Contains(s, "2대") ||
		!strings.Contains(s, "datacenter-gpu-manager 1.0") {
		t.Errorf("%s", s)
	}
	if needGoscp(ts) { // scp 서버는 DCGM 삭제만 하므로 보낼 파일이 없다
		t.Error("goscp 가 필요 없어야 함")
	}
	ts = mk()
	if err := AskRemoveDcgm(bufio.NewReader(strings.NewReader("n\n")), &out, ts); err != nil || ts[0].RemoveDcgm || ts[1].Skip == "" {
		t.Errorf("n: %v %+v", err, ts[0])
	}
	if err := AskRemoveDcgm(bufio.NewReader(strings.NewReader("")), &out, mk()); err == nil {
		t.Error("EOF 는 오류여야 함")
	}
}

func TestSendLimit(t *testing.T) {
	for size, want := range map[int64]int{0: 200, 1<<20 - 1: 200, 1 << 20: 50, 50<<20 - 1: 50, 50 << 20: 10,
		500<<20 - 1: 10, 500 << 20: 3, 2 << 30: 3} {
		if got := sendLimit(size); got != want || cap(sendSlots[got]) != want {
			t.Errorf("%d: %d (slots %d), want %d", size, got, cap(sendSlots[got]), want)
		}
	}
}

func TestMemo(t *testing.T) {
	var m memo[int]
	var n atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := m.get("k", func() (int, error) { n.Add(1); return 7, nil }); v != 7 || err != nil {
				t.Errorf("%d %v", v, err)
			}
		}()
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Errorf("%d번 계산", n.Load())
	}
}
