package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// 사용성 개선(결과 없음 사유, usb0 FAIL 무시, 새로고침=재판정 요청) 시험.

// usb0 가 든 FAIL 줄은 세지 않고(다른 FAIL 이 있으면 X), 결과 줄이 없으면 gossh 접속 실패 사유가 값이 된다.
func TestParseCheckResUSB0AndGone(t *testing.T) {
	text := "u1: OK selinux\nu1: FAIL usb0 interface is up\n" +
		"u2: FAIL usb0 interface\nu2: FAIL selinux enforcing\n" +
		"u3: FAIL USB0 Interface\n" +
		"ok: OK all\n"
	hosts := []string{"u1", "u2", "u3", "ok", "g1", "g2", "g3", "none"}
	gone := map[string]string{"g1": ccOff, "g2": ccNoSvr, "g3": ccRefused, "u1": ccOff}
	got, usb0 := parseCheckRes(text, "", hosts, gone)
	want := map[string]string{"u1": "O", "u2": "X", "u3": "O", "ok": "O", "g1": ccOff, "g2": ccNoSvr, "g3": ccRefused, "none": noOutput}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("값\n got %v\nwant %v", got, want)
	}
	if !reflect.DeepEqual(usb0, map[string]bool{"u1": true, "u2": true, "u3": true}) {
		t.Errorf("usb0 무시 호스트: %v", usb0)
	}
	for _, v := range []string{ccOff, ccRefused, ccInstall, ccNoSvr, ccNoPath, noOutput, "출력없음"} {
		if !isNoResult(v) || checkPass(false, v) || valColor(v) != cRed {
			t.Errorf("%s: 결과 없음 계열이어야 함(통과 아님, 빨강)", v)
		}
	}
	if n := countNoResult(map[string]int{"O": 3, "X": 1, ccOff: 2, "출력없음": 1, "-": 4}); n != 3 {
		t.Errorf("countNoResult = %d (3 기대)", n)
	}
	if got := joinNote("", "팬 소음", "", usb0Note); got != "팬 소음, usb0 무시" {
		t.Errorf("joinNote: %q", got)
	}
}

// 판정 결과의 usb0 비고는 장애 목록 사유 뒤에 붙는다.
func TestApplyCheckNote(t *testing.T) {
	w := newWorker(t.TempDir(), &runState{}, newFake(t, nil, nil), testConf(), map[string]string{"a": "팬 소음"}, &strings.Builder{})
	w.apply(w.st, &judgeResult{Hosts: []hostResult{
		{Host: "a", Status: stDone, Check: "O", CheckNote: usb0Note},
		{Host: "b", Status: stDone, Check: "O", CheckNote: usb0Note},
		{Host: "c", Status: stDone, Check: "O"},
	}})
	for h, want := range map[string]string{"a": "팬 소음, usb0 무시", "b": "usb0 무시", "c": ""} {
		if got := w.st.row(h).Note; got != want {
			t.Errorf("%s 비고 %q (%q 기대)", h, got, want)
		}
	}
}

// -auto 재기동: 설정수정을 포기했던 호스트가 다시 판정해 O 가 되면(usb0 무시로 통과 등) 포기를 풀고 부하테스트까지 간다.
func TestAutoUnGiveUpWhenCheckBecomesO(t *testing.T) {
	hosts := map[string]*autoHost{"u": {check: "O", cpu: cpuNotRun, stress: cpuNotRun, cpuAfter: 45 * time.Minute}}
	f := newAutoFake(t, autoT0, []string{"u"}, hosts)
	f.logb = &strings.Builder{}
	st := &runState{Version: stateVersion, User: "tester", Stage: stageJudge, Auto: &autoState{},
		Hosts: []hostRow{{Host: "u", Status: stDone, Check: "X", CPU: cpuNotRun, Stress: cpuNotRun, GaveUp: "설정수정", AutoErr: "설정체크 X", FixTries: autoMaxTries}}}
	w := newWorker(t.TempDir(), st, f, testConf(), nil, f.logb)
	f.w = w
	w.run()
	u := w.st.row("u")
	if u.GaveUp != "" || u.AutoErr != "" || u.CPU != "O" || u.Stress != "O" {
		t.Errorf("u: %+v", *u)
	}
	if !strings.Contains(f.logb.String(), "포기를 풀고 다시 진행 1대: u") {
		t.Errorf("로그에 포기 해제 줄이 없음:\n%s", f.logb.String())
	}
}

// -auto 재기동(옛 상태): 설정체크 X 로 설정수정을 포기했던 호스트는 이제 X 도 부하로 가므로 포기를 풀고 부하테스트까지 간다.
// FixTries 는 그대로라 설정수정은 다시 하지 않는다.
func TestAutoUnGiveUpOldX(t *testing.T) {
	hosts := map[string]*autoHost{"u": {check: "X", cpu: cpuNotRun, stress: cpuNotRun, cpuAfter: 45 * time.Minute}}
	f := newAutoFake(t, autoT0, []string{"u"}, hosts)
	f.logb = &strings.Builder{}
	st := &runState{Version: stateVersion, User: "tester", Stage: stageJudge, Auto: &autoState{},
		Hosts: []hostRow{{Host: "u", Status: stDone, Check: "X", CPU: cpuNotRun, Stress: cpuNotRun, GaveUp: "설정수정", AutoErr: "설정체크 X", FixTries: autoMaxTries}}}
	w := newWorker(t.TempDir(), st, f, testConf(), nil, f.logb)
	f.w = w
	w.run()
	u := w.st.row("u")
	if u.GaveUp != "" || u.FixTries != autoMaxTries || u.Check != "X" || u.CPU != "O" || u.Stress != "O" {
		t.Errorf("u: %+v", *u)
	}
	if got := f.pick("fix"); got != "" {
		t.Errorf("설정수정을 다시 함: %s", got)
	}
	if !strings.Contains(f.logb.String(), "설정수정 포기를 풀고 부하로 진행 1대(설정수정은 다시 하지 않음): u") {
		t.Errorf("로그에 포기 해제 줄이 없음:\n%s", f.logb.String())
	}
	if w.st.Stage != stageFinish {
		t.Errorf("끝 상태: %s", w.st.Detail)
	}
}

// 질문을 기다리는 동안 새로고침 요청을 받으면 표만 다시 판정하고 질문은 그대로 둔다.
func TestRefreshJudgeWhileAsking(t *testing.T) {
	world := map[string]*fakeHost{"a": {status: stDone, check: "O", cpu: "O", stress: cpuNotRun}}
	f := newFake(t, []string{"a"}, world)
	st := &runState{Version: stateVersion, User: "tester", Stage: stageFix,
		Hosts:    []hostRow{{Host: "a", Status: stDone, Check: "X", CPU: cpuNotRun, Stress: cpuNotRun}},
		Question: &question{ID: "q1", Stage: stageFix, Text: "질문"}}
	w := newWorker(t.TempDir(), st, f, testConf(), nil, &strings.Builder{})
	f.w = w
	w.refreshJudge(stageFix)
	a := w.st.row("a")
	if a.Check != "O" || a.CPU != "O" {
		t.Errorf("재판정 결과가 반영되지 않음: %+v", *a)
	}
	if w.st.Question == nil || w.st.Question.ID != "q1" || w.st.Busy || !strings.Contains(w.st.Detail, "답을 기다리는 중") {
		t.Errorf("질문·상태: %+v busy=%v detail=%q", w.st.Question, w.st.Busy, w.st.Detail)
	}
}

// 재판정 요청 파일: 쓰고, 판정이 시작되면 가져가고(지움), -auto 워커는 요청이 있는 동안 쉬는 것을 깨운다.
func TestRejudgeRequestFile(t *testing.T) {
	dir := t.TempDir()
	if takeRejudgeReq(dir) || rejudgeRequested(dir) {
		t.Fatal("요청이 없는데 있다고 함")
	}
	if err := writeRejudgeReq(dir); err != nil {
		t.Fatal(err)
	}
	if !rejudgeRequested(dir) || !takeRejudgeReq(dir) || rejudgeRequested(dir) || takeRejudgeReq(dir) {
		t.Fatal("요청은 한 번 가져가면 없어져야 함")
	}

	old := stopPoll
	stopPoll = 5 * time.Millisecond
	defer func() { stopPoll = old }()
	w := newWorker(dir, &runState{}, newFake(t, nil, nil), testConf(), nil, &strings.Builder{})
	select { // 남은 신호 비우기
	case <-wakeCh:
	default:
	}
	done := make(chan struct{})
	go w.watchStop(done, true)
	defer close(done)
	if err := writeRejudgeReq(dir); err != nil {
		t.Fatal(err)
	}
	select {
	case <-wakeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("요청이 있는데 워커를 깨우지 않음")
	}
	takeRejudgeReq(dir)
}

// 판정(rejudge)이 시작되면 쌓인 새로고침 요청도 처리된 것으로 지운다.
func TestRejudgeConsumesRequest(t *testing.T) {
	world := map[string]*fakeHost{"a": {status: stDone, check: "O", cpu: "O", stress: "O"}}
	f := newFake(t, []string{"a"}, world)
	w := newWorker(t.TempDir(), &runState{Version: stateVersion, Stage: stageJudge}, f, testConf(), nil, &strings.Builder{})
	f.w = w
	if err := writeRejudgeReq(w.dir); err != nil {
		t.Fatal(err)
	}
	if !w.rejudge(stageJudge) {
		t.Fatal("rejudge 실패")
	}
	if rejudgeRequested(w.dir) {
		t.Error("판정 뒤에도 요청 파일이 남음")
	}
}

// Ctrl-L: 워커가 살아 있으면 재판정을 요청하고, 없으면 요청하지 않는다(어느 쪽이든 알림).
func TestHandleKeyCtrlLRefresh(t *testing.T) {
	var s sent
	n := 0
	act := s.actions()
	act.rejudge = func() error { n++; return nil }
	st := sampleState()
	v := viewState{}
	press(&v, st, true, act, "ctrl-l")
	if n != 1 || !strings.Contains(v.Flash, "재판정을 요청") {
		t.Errorf("살아 있음: 요청 %d번, 알림 %q", n, v.Flash)
	}
	v = viewState{}
	press(&v, st, false, act, "ctrl-l")
	if n != 1 || !strings.Contains(v.Flash, "워커가 실행 중이 아니라") {
		t.Errorf("워커 없음: 요청 %d번, 알림 %q", n, v.Flash)
	}
}

// 다시 붙기(워커 살아 있음): 표가 낡았을 수 있으므로 재판정을 요청한다.
func TestRunAttachRequestsRejudge(t *testing.T) {
	h := newHarness(t)
	dir := h.writeState(stageLoad, false)
	h.alive = true
	if code := runEntry("hosts.txt", "", "", "", h.deps()); code != 0 {
		t.Fatalf("종료 코드 %d: %s", code, h.errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(dir, rejudgeReqFile)); err != nil {
		t.Errorf("재판정 요청 파일이 없음: %v", err)
	}
	if !strings.Contains(h.errBuf.String(), "재판정을 요청했습니다") {
		t.Errorf("안내 없음: %s", h.errBuf.String())
	}
}

// refreshFake 는 시작 뒤 at 이 지나면 한 번 화면의 새로고침(재판정) 요청을 쓴다.
type refreshFake struct {
	*autoFake
	at   time.Duration
	sent bool
}

func (f *refreshFake) Sleep(d time.Duration) {
	f.autoFake.Sleep(d)
	if !f.sent && f.Now().Sub(f.start) >= f.at {
		f.sent = true
		if err := writeRejudgeReq(f.w.dir); err != nil {
			f.t.Error(err)
		}
	}
}

// -auto 진행 중 새로고침 요청이 오면 다음 깨어날 때 바로 판정을 다시 돌린다(접속 안 되는 호스트가 없어 원래는 재판정하지 않는 상황).
func TestAutoRefreshRequestRejudges(t *testing.T) {
	hosts := map[string]*autoHost{"a": {check: "O", cpu: cpuNotRun, stress: cpuNotRun, cpuAfter: 45 * time.Minute}}
	f := &refreshFake{autoFake: newAutoFake(t, autoT0, []string{"a"}, hosts), at: 20 * time.Minute}
	f.logb = &strings.Builder{}
	w := newWorker(t.TempDir(), &runState{Version: stateVersion, User: "tester", Stage: stageJudge, Auto: &autoState{}}, f, testConf(), nil, f.logb)
	f.w = w
	w.run()
	got := f.pick("judge")
	if !strings.HasPrefix(got, "judge:@0 judge:@2") || strings.Count(got, "judge:") < 2 {
		t.Errorf("요청 뒤 재판정이 없음: %s", got)
	}
	if rejudgeRequested(w.dir) || !strings.Contains(f.logb.String(), "새로고침(재판정) 요청을 받았습니다") {
		t.Errorf("요청이 처리되지 않음(파일 남음=%v)", rejudgeRequested(w.dir))
	}
	if a := w.st.row("a"); a.CPU != "O" || a.Stress != "O" {
		t.Errorf("a: %+v", *a)
	}
}
