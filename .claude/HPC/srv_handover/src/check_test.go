package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func runCheck(t *testing.T, e *Engine) CheckReport {
	t.Helper()
	l, err := e.LockCheck()
	must(t, err)
	return e.RunCheck(context.Background(), l, "수동")
}

func TestCheck(t *testing.T) {
	v := newEnv(t)
	v.write("nothread.txt", "new1\n")
	r := runCheck(t, v.e)
	must(t, r.Err)
	// 대상: web1 web2 db1 (장애) + new1 (서비스 전). db2 는 Y 라 제외
	if r.Target != 4 || r.OK != 2 || len(r.On) != 2 || len(r.Off) != 0 || r.Same != 2 {
		t.Fatalf("%+v", r)
	}
	if h := host(t, v.e, "web1"); h.Status != Ready || h.HTReal != "ON" || h.SeenAt != "12-26 08:12" {
		t.Fatal(h)
	}
	if h := host(t, v.e, "new1"); h.Status != PlanOK || h.HTReal != "?" {
		t.Fatal(h)
	}
	if h := host(t, v.e, "web2"); h.Status != Down || h.HTReal != "" {
		t.Fatal(h)
	}
	v.write("up.txt", "web2\n")
	r = runCheck(t, v.e)
	must(t, r.Err)
	want := "대상 4대 (서비스 전 일자는 전체, 지난 일자는 HW장애만) · 접속 1대\n새로 접속됨 1대\n  web2  (2026-12-12, HW장애)\n접속 끊김 2대\n  web1  (2026-12-12, HW장애)\n  new1  (2026-12-28, 서비스 전)\n변화 없음 1대"
	if r.Text() != want {
		t.Fatal(r.Text())
	}
	log := v.read("data/check.log")
	if strings.Count(log, "\n") != 2 || !strings.HasPrefix(log, "2026-12-26 08:12:00 수동 완료 대상 4 접속 2") {
		t.Fatal(log)
	}
	if left, _ := os.ReadDir(v.cfg.tmpDir()); len(left) != 0 {
		t.Fatal("임시 폴더가 남음", left)
	}
	if lc := v.e.Snapshot().LastCheck; lc == nil || lc.Target != 4 || lc.OK != 1 {
		t.Fatal(lc)
	}
}

// 접속은 됐는데 Thread 줄이 없으면 알고 있던 HT 를 "?" 로 바꾸지 않는다.
func TestCheckKeepsKnownHT(t *testing.T) {
	v := newEnv(t)
	must(t, runCheck(t, v.e).Err)
	v.write("nothread.txt", "web1\n")
	v.now = v.now.Add(time.Hour)
	must(t, runCheck(t, v.e).Err)
	if h := host(t, v.e, "web1"); h.HTReal != "ON" || !h.Reach || h.SeenAt != "12-26 09:12" {
		t.Fatalf("%+v", h.HostData)
	}
}

func TestCheckArgs(t *testing.T) {
	v := newEnv(t)
	t.Setenv("GOSH_SSH_JUMP", "envjump")
	must(t, runCheck(t, v.e).Err)
	args := v.read("args")
	if !strings.Contains(args, "-t\n10\n-J\nenvjump\necho __SH_OK__; env LANG=C lscpu | grep \"^Thread(s) per core\"\n") || strings.Contains(args, "-script") {
		t.Fatal(args)
	}
	v.write("srv_handover.conf", "JUMP=confjump\n")
	v.e.Cfg.User = "admin"
	must(t, runCheck(t, v.e).Err)
	if args = v.read("args"); !strings.Contains(args, "-J\nconfjump\n-u\nadmin\n") {
		t.Fatal(args)
	}
}

func TestCheckFailureKeepsState(t *testing.T) {
	v := newEnv(t)
	must(t, runCheck(t, v.e).Err)
	before := v.read("data/state.json")
	for name, gossh := range map[string]string{"없음": filepath.Join(v.dir, "nogossh"), "실패 종료": "/bin/false"} {
		v.e.Cfg.Gossh = gossh
		r := runCheck(t, v.e)
		if r.Err == nil || !strings.Contains(r.Text(), "상태는 바꾸지 않았습니다") {
			t.Fatal(name, r)
		}
		if v.read("data/state.json") != before {
			t.Fatal(name, "상태가 바뀜")
		}
	}
	if !strings.Contains(v.read("data/check.log"), "수동 실패 gossh") {
		t.Fatal(v.read("data/check.log"))
	}
}

func TestCheckTimeoutKillsGroup(t *testing.T) {
	v := newEnv(t)
	must(t, runCheck(t, v.e).Err) // web1, new1 접속
	v.write("gossh", hangGossh)
	v.e.Cfg.CheckTimeout = time.Second
	start := time.Now()
	r := runCheck(t, v.e)
	el := time.Since(start)
	must(t, r.Err)
	if el > 2500*time.Millisecond || !strings.Contains(r.Text(), "시간 제한으로 중단") || r.Unknown != 3 || len(r.Off) != 0 || r.OK != 2 {
		t.Fatalf("%v %+v", el, r)
	}
	if !host(t, v.e, "new1").Reach || !host(t, v.e, "web1").Reach {
		t.Fatal("끊긴 점검이 상태를 바꿈")
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(v.read("pid")))
	time.Sleep(200 * time.Millisecond)
	if err := syscall.Kill(pid, 0); err == nil {
		if b, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status"); !strings.Contains(string(b), "State:\tZ") {
			t.Fatal("자식 프로세스가 남음", pid)
		}
	}
}

func TestCheckCancel(t *testing.T) {
	v := newEnv(t)
	v.write("gossh", hangGossh)
	l, err := v.e.LockCheck()
	must(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	go func() { time.Sleep(500 * time.Millisecond); cancel() }()
	r := v.e.RunCheck(ctx, l, "수동")
	if r.Err == nil || host(t, v.e, "web1").Reach {
		t.Fatal(r)
	}
}

// 점검 중: 다른 점검·요청 문구는 막히고, 사용자가 바꾼 값은 점검 결과가 덮지 않는다.
func TestDuringCheck(t *testing.T) {
	v := newEnv(t)
	b := v.open("userB")
	v.write("sleep", "1")
	l, err := v.e.LockCheck()
	must(t, err)
	done := make(chan CheckReport)
	go func() { done <- v.e.RunCheck(context.Background(), l, "수동") }()
	time.Sleep(300 * time.Millisecond)

	var busy *BusyError
	if _, err := b.LockCheck(); !errors.As(err, &busy) || err.Error() != "userA 점검 중" {
		t.Fatal(err)
	}
	if _, err := b.ConfirmRequest(); !errors.As(err, &busy) {
		t.Fatal(err)
	}
	b.Refresh()
	if c := b.Snapshot().Checking; c == nil || c.ID != "userA" {
		t.Fatal(c)
	}
	start := time.Now()
	memo(t, b, "web1", "점검 중 메모")
	_, err = b.Record(nil, ParseRecord("web2 INC-7"))
	must(t, err)
	v.e.Refresh() // 같은 프로세스의 화면도 막히지 않는다
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatal("점검이 저장을 막음", d)
	}
	must(t, (<-done).Err)
	if h := host(t, b, "web1"); h.Memo != "점검 중 메모" || !h.Reach {
		t.Fatal(h)
	}
	if h := host(t, b, "web2"); h.Inc != "INC-7" || h.Status != Done {
		t.Fatal(h)
	}
	if b.Snapshot().Checking != nil {
		t.Fatal("점검 표시가 남음")
	}
}

func TestHTAndTexts(t *testing.T) {
	v := newEnv(t)
	v.write("up.txt", "web1\nweb2\ndb1\n")
	ht := func(hosts ...string) HTReport {
		l, err := v.e.LockCheck()
		must(t, err)
		return v.e.RunHT(context.Background(), l, hosts)
	}
	if _, err := v.e.ConfirmRequest(); !errors.Is(err, ErrNoReady) {
		t.Fatal(err)
	}
	r := ht("web1", "web2")
	want := "안녕하세요. CF 담당자 님\n해당장비들 서비스일자에 hw 장애로인해 이관되지못한 장비들로 서비스 가동요청드립니다.\n서비스투입일 : 2026-12-26\nhostname|job종류|사업부\nweb1|web|A사업부\nweb2|web|A사업부"
	if r.Text != want || r.Message() != "" {
		t.Fatalf("%q %q", r.Text, r.Message())
	}
	if host(t, v.e, "web1").Reach {
		t.Fatal("HT 조사가 접속 상태를 바꿈")
	}
	v.write("ht_on.txt", "web1\ndb1\n")
	v.write("up.txt", "web1\ndb1\n")
	r = ht("web1", "web2", "db1")
	if r.Text != "" || r.Message() != "HT 가 일치하지 않아 코멘트를 만들지 않았습니다.\nweb2: HT ON · 확인 불가\ndb1: HT 목록 OFF ≠ 실제 ON" {
		t.Fatalf("%q", r.Message())
	}
	v.e.Refresh()
	if v.e.Snapshot().HTMismatch() != 1 {
		t.Fatal("불일치 수")
	}
	v.e.Cfg.Gossh = "/nonexistent"
	if r = ht("web1"); r.Err == nil || r.Text != "" || host(t, v.e, "web1").HTReal != "ON" {
		t.Fatal(r)
	}
	v.e.Cfg.Gossh = filepath.Join(v.dir, "gossh")

	v.write("up.txt", "web1\n")
	must(t, runCheck(t, v.e).Err)
	got, err := v.e.ConfirmRequest()
	must(t, err)
	want = "아래서버 1대는 현재 접속가능한 것으로 확인됩니다. 해당장비들 서비스 가능여부 확인부탁드립니다.\n\n- web1 / DELL 2026005, A사업부 (web, HT ON) / 서비스일자 2026-12-12 / 접속 확인 12-26 08:12"
	if got != want {
		t.Fatalf("%q", got)
	}
	v.write("templates/confirm.txt", "\ufeff{today} {count}대\r\n{list}\r\n")
	if got, _ = v.e.ConfirmRequest(); !strings.HasPrefix(got, "2026-12-26 1대\n- web1 /") {
		t.Fatalf("%q", got)
	}

	_, err = v.e.Record(nil, ParseRecord("web1 INC-5\nweb2"))
	must(t, err)
	v.e.Refresh()
	s := v.e.Snapshot()
	one, today := s.ExcelChoice("web1")
	if one == nil || len(today) != 2 || ExcelText(today) != "Y\tINC-5\t2026-12-26\nY\t확인후 기록필요\t확인후 기록필요" {
		t.Fatalf("%q", ExcelText(today))
	}
	p1, err := v.e.SaveOut("excel", "a")
	must(t, err)
	p2, err := v.e.SaveOut("excel", "b")
	must(t, err)
	if p1 == p2 || v.read("out/"+filepath.Base(p2)) != "b\n" {
		t.Fatal(p1, p2)
	}
}
