package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "LOG", "history.log")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("이전 기록\n"), 0o644)
	var h history
	if err := h.open(path, "kim"); err != nil {
		t.Fatal(err)
	}
	f := h.f
	defer f.Close()
	tg := func(host, cur string) *Target {
		return &Target{Entry: Entry{Host: host, Version: "580.1"}, Status: &HostStatus{Driver: cur}}
	}
	ok := tg("ok", "550.1")
	h.track(ok, func() { ok.NewDriver = "580.1" })
	fresh := tg("new", "")
	h.track(fresh, func() { fresh.NewDriver = "580.1"; fresh.Fail = "dcgm inactive" })
	bad := tg("bad", "550.1")
	h.track(bad, func() { bad.Fail = "no gcc" })
	skip := tg("skip", "550.1")
	h.track(skip, func() { skip.Skip = "GPU 없음" })
	only := tg("only", "580.1")
	only.DcgmOnly = true
	h.track(only, func() { only.NewDriver = "580.1" })
	rm := tg("rm", "580.1")
	rm.RemoveOnly = true
	h.track(rm, func() {})

	// 취소: 작업 중이던 호스트는 '취소' 한 줄만 남고, 끊겨서 실패해도 '실패' 를 또 쓰지 않는다.
	started, killed, done := make(chan bool), make(chan bool), make(chan bool)
	run := tg("run", "550.1")
	go func() {
		h.track(run, func() { close(started); <-killed; run.Fail = "install result unknown(no retry)" })
		close(done)
	}()
	<-started
	h.cancel(func() { close(killed) })
	<-done

	b, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	stamp := regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d `)
	for i, l := range lines[1:] {
		if !stamp.MatchString(l) {
			t.Errorf("시각 없음: %q", l)
		}
		lines[i+1] = stamp.ReplaceAllString(l, "")
	}
	want := []string{
		"이전 기록",
		"user=kim ok 550.1 -> 580.1 성공",
		"user=kim new 없음/미확인 -> 580.1 성공(이후 단계 실패: dcgm inactive)",
		"user=kim bad 550.1 -> 580.1 실패(no gcc)",
		"user=kim run 550.1 -> 580.1 취소(대상 서버에서 결과 확인 필요)",
	}
	if got := strings.Join(lines, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("이력:\n%s", got)
	}
}

func TestHistoryOff(t *testing.T) {
	var h history
	if err := h.open("", ""); err != nil {
		t.Fatal(err)
	}
	a := &Target{Entry: Entry{Host: "a", Version: "1"}, Status: &HostStatus{}}
	h.track(a, func() {})
	c, err := ParseArgs([]string{"/a", "l", "-user", "kim", "-history", "/x/LOG/history.log"})
	if err != nil || c.User != "kim" || c.History != "/x/LOG/history.log" {
		t.Errorf("ParseArgs: %+v %v", c, err)
	}
}
