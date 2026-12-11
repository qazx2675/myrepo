package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// 설치가 아직 도는 서버는 작업 대상에서 뺀다.
func TestInstallingHostExcluded(t *testing.T) {
	st := parseSurvey("h1: "+mkBegin+"\nh1: GI_INSTALLING=1\nh1: GI_LEFTOVER=1\nh1: "+mkEnd+"\n", "", []string{"h1"})
	ts := BuildTargets([]Entry{{Host: "h1", Version: "550.54.14"}}, st)
	if ts[0].Fail != installingFail || !ts[0].Status.Leftover {
		t.Errorf("%+v", ts[0])
	}
}

// 실행 중인 설치 프로세스만 찾는다(검사 명령 자신은 아니다).
func TestInstallingPattern(t *testing.T) {
	_, rest, _ := strings.Cut(interruptedScript, "grep -qE '")
	re, _, _ := strings.Cut(rest, "'")
	for args, want := range map[string]bool{
		"sh /tmp/gpu_install/NVIDIA-Linux-x86_64-550.54.14.run -s":            true,
		"timeout -k 30 2280 sh /user/a/NVIDIA-Linux-x86_64-580.196.11.run -s": true,
		"./nvidia-installer -s":                             true,
		"grep -qE " + re:                                    false,
		"vi /root/nvidia-installer.log":                     false,
		"scp NVIDIA-Linux-x86_64-550.54.14.run root@h:/tmp": false,
	} {
		c := exec.Command(findBash(t), "-c", `grep -qE "$1"`, "bash", re)
		c.Stdin = strings.NewReader(args + "\n")
		if got := c.Run() == nil; got != want {
			t.Errorf("%q: %v", args, got)
		}
	}
}

// 취소하면 성공하지 못한 서버만 fail_list.retry 에 남는다. 설치 전이면 파일을 건드리지 않는다.
func TestUnfinishedWrite(t *testing.T) {
	t.Chdir(t.TempDir())
	var u unfinishedList
	if n, err := u.write(); n != -1 || err != nil {
		t.Fatalf("시작 전: %d %v", n, err)
	}
	a := &Target{Entry: Entry{Host: "a", Version: "1.1"}}
	b := &Target{Entry: Entry{Host: "b", Version: "1.1"}}
	c := &Target{Entry: Entry{Host: "c", Version: "1.1"}, Skip: "같은 버전"}
	u.start([]*Target{a, b, c})
	u.finish(a)
	if n, err := u.write(); n != 1 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	if got, _ := os.ReadFile(retryListFile); string(got) != "b 1.1\n" {
		t.Errorf("%q", got)
	}
}
