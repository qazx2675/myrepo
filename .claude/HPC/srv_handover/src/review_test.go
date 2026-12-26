package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// 점프 서버가 죽으면 gossh 는 표준 오류에 안내만 하고 0 으로 끝난다. web2 는 직접 접속된 서버다.
const deadJumpGossh = `#!/bin/bash
head -c 200000 /dev/zero | tr '\0' x >&2
printf '\nweb1: ERROR: SSH 접속 실패: (점프 서버 경유도 실패: 점프 서버 접속 실패: x)\n' >&2
printf '\033[33m[점프] 점프 서버 접속 실패: dial tcp 10.0.0.9:22: no route to host\033[0m\n' >&2
echo "web2: __SH_OK__"
exit 0
`

func TestDeadJumpKeepsState(t *testing.T) {
	v := newEnv(t)
	must(t, runCheck(t, v.e).Err) // web1, new1 접속
	v.write("gossh", deadJumpGossh)
	r := runCheck(t, v.e)
	must(t, r.Err)
	if r.Unknown != 3 || len(r.Off) != 0 || len(r.On) != 1 || strings.Contains(r.Text(), "시간 제한") ||
		!strings.Contains(r.Text(), "점프 서버 접속 실패: dial tcp 10.0.0.9:22: no route to host\n결과가 없는 3대는") {
		t.Fatalf("%+v\n%s", r, r.Text())
	}
	if !host(t, v.e, "web1").Reach || !host(t, v.e, "new1").Reach || !host(t, v.e, "web2").Reach {
		t.Fatal("접속 상태가 바뀜")
	}
	if log := v.read("data/check.log"); !strings.Contains(log, "일부 미확인 대상 4 접속 3 미확인 3 (점프 서버 접속 실패") {
		t.Fatal(log)
	}
	l, err := v.e.LockCheck()
	must(t, err)
	if h := v.e.RunHT(context.Background(), l, []string{"web1"}); !strings.Contains(h.Message(), "점프 서버 접속 실패") || host(t, v.e, "web1").HTReal != "ON" {
		t.Fatalf("%+v", h)
	}
}

func TestJumpSinkBounded(t *testing.T) {
	s := &jumpSink{}
	for range 1000 {
		s.Write([]byte(strings.Repeat("x", 4096)))
	}
	if len(s.buf) > maxErrLine {
		t.Fatal(len(s.buf))
	}
	s.Write([]byte("\n[점프] j1 경유로 접속합니다.\n"))
	if s.why != "" {
		t.Fatal(s.why)
	}
	s.Write([]byte("[점프] 점프 서버가 TCP 포워딩을"))
	s.Write([]byte(" 허용하지 않습니다 (AllowTcpForwarding)\n"))
	if !strings.HasPrefix(s.why, "점프 서버가 TCP 포워딩을 허용하지") {
		t.Fatal(s.why)
	}
}

// 먼저 열린 화면(환경변수 없음)도 다른 세션이 저장한 점프 서버를 쓴다.
func TestJumpShared(t *testing.T) {
	v := newEnv(t)
	v.write("srv_handover.conf", "# 설명\nLIST=servers.txt\nJUMP=\nCHECK_TIMEOUT=1m\n")
	b := v.open("userB")
	t.Setenv("GOSH_SSH_JUMP", "jump1")
	if j, saved, err := v.e.Cfg.sharedJump(); j != "jump1" || !saved || err != nil {
		t.Fatal(j, saved, err)
	}
	if got := v.read("srv_handover.conf"); got != "# 설명\nLIST=servers.txt\nJUMP=jump1\nCHECK_TIMEOUT=1m\n" {
		t.Fatalf("%q", got)
	}
	for _, env := range []string{"", "other"} {
		t.Setenv("GOSH_SSH_JUMP", env)
		must(t, runCheck(t, b).Err)
		if !strings.Contains(v.read("args"), "-J\njump1\n") {
			t.Fatal(env, v.read("args"))
		}
	}
	if !strings.Contains(v.read("srv_handover.conf"), "JUMP=jump1\n") {
		t.Fatal("저장한 값이 바뀜")
	}
}

func TestOnlyBackupNotRecreated(t *testing.T) {
	v := newEnv(t)
	memo(t, v.e, "web1", "one")
	memo(t, v.e, "web1", "two")
	p := v.cfg.statePath()
	bak := v.read("data/state.json.bak")
	must(t, os.Remove(p))
	b := v.open("userB")
	cmd := "cp -p '" + p + "'{.bak,}"
	if got := b.Snapshot().StateErr; got != "state.json 이 없습니다. 복구: "+cmd {
		t.Fatal(got)
	}
	l, err := v.e.LockHosts("web1")
	must(t, err)
	defer l.Release()
	if v.e.SetMemo(l, "web1", "three") == nil || fileExists(p) || v.read("data/state.json.bak") != bak {
		t.Fatal("새로 만들었거나 백업이 바뀜")
	}
	v.write("data/state.json", bak)
	b.Refresh()
	if s := b.Snapshot(); s.StateErr != "" || s.Hosts[0].Memo != "one" {
		t.Fatal(s.StateErr)
	}
	// 둘 다 없으면 새로 만든다
	must(t, os.Remove(p))
	must(t, os.Remove(p+".bak"))
	if c := v.open("userC"); c.Snapshot().StateErr != "" || !fileExists(p) {
		t.Fatal(c.Snapshot().StateErr)
	}
}

func TestOnlyBackupBanner(t *testing.T) {
	msg := (&errOnlyBackup{"/root/srv_handover-demo/data/state.json"}).Error()
	if width(msg) > minW-6 {
		t.Fatal("복구 명령이 알림줄에서 잘림", width(msg))
	}
}

// 접속 변화는 서버 이력에만 남고, 전체 작업 이력에는 요약 한 줄만 남는다.
func TestCheckLogsSummaryOnly(t *testing.T) {
	v := newEnv(t)
	n := len(v.e.Snapshot().Log)
	must(t, runCheck(t, v.e).Err)
	h := host(t, v.e, "web1")
	log := v.e.Snapshot().Log
	if len(log) != n+1 || !strings.Contains(log[n], "수동 점검: 대상 4대") || h.Hist[len(h.Hist)-1] != "12-26 08:12 접속 확인" {
		t.Fatal(log, h.Hist)
	}
}

func TestTemporaryErrorRetries(t *testing.T) {
	v := newEnv(t)
	memo(t, v.e, "web1", "one")
	good := v.read("data/state.json")
	p := v.cfg.statePath()
	b := v.open("userB")
	// 읽기 오류: 잠시 폴더로 바꾼다 (root 라서 권한으로는 막을 수 없다)
	must(t, os.Rename(p, p+".save"))
	must(t, os.Mkdir(p, 0o755))
	b.Refresh()
	if !strings.Contains(b.Snapshot().StateErr, "자동으로 다시 시도") {
		t.Fatal(b.Snapshot().StateErr)
	}
	if b.retryWait != time.Second {
		t.Fatal(b.retryWait)
	}
	for range 6 {
		v.now = v.now.Add(b.retryWait)
		b.Refresh()
	}
	if b.retryWait != maxRetryWait {
		t.Fatal("간격", b.retryWait)
	}
	must(t, os.Remove(p))
	must(t, os.Rename(p+".save", p))
	if v.read("data/state.json") != good {
		t.Fatal("파일이 바뀜")
	}
	v.now = v.now.Add(maxRetryWait)
	b.Refresh()
	if s := b.Snapshot(); s.StateErr != "" || s.Hosts[0].Memo != "one" || !b.retryAt.IsZero() {
		t.Fatal(s.StateErr)
	}
}

// 파일이 그대로여도 잠금 오류가 풀리면 다음 확인에서 돌아온다.
func TestLockErrorRetries(t *testing.T) {
	v := newEnv(t)
	lock := filepath.Join(v.cfg.locksDir(), "state.lock")
	must(t, os.Remove(lock))
	must(t, os.Mkdir(lock, 0o755))
	v.now = v.now.AddDate(0, 0, 1) // 날짜가 바뀌어 다시 읽는다
	v.e.Refresh()
	if v.e.Snapshot().StateErr == "" {
		t.Fatal("오류가 없음")
	}
	must(t, os.Remove(lock))
	v.e.Refresh() // 아직 기다린다
	if v.e.Snapshot().StateErr == "" {
		t.Fatal("간격 없이 다시 시도함")
	}
	v.now = v.now.Add(time.Second)
	if changed, _ := v.e.Refresh(); !changed || v.e.Snapshot().StateErr != "" {
		t.Fatal(v.e.Snapshot().StateErr)
	}
	// 손상된 파일은 다시 시도하지 않는다
	v.write("data/state.json", "{broken")
	v.e.Refresh()
	if !v.e.retryAt.IsZero() || !strings.Contains(v.e.Snapshot().StateErr, "손상") {
		t.Fatal(v.e.Snapshot().StateErr)
	}
}

func TestBadListKeepsRows(t *testing.T) {
	v := newEnv(t)
	v.write("servers.txt", testList+"# \xb0\xa1\n")
	v.e.Refresh()
	if s := v.e.Snapshot(); len(s.Hosts) != 5 || len(s.ListErrs) != 1 || s.ListErrs[0] != "파일이 UTF-8 이 아닙니다" {
		t.Fatal(len(s.Hosts), s.ListErrs)
	}
}

func TestCheckLogFailure(t *testing.T) {
	v := newEnv(t)
	must(t, os.Mkdir(v.cfg.logPath(), 0o755))
	r := runCheck(t, v.e)
	if r.Err != nil || strings.Contains(r.Text(), "바꾸지 않았습니다") || !strings.Contains(r.Text(), "check.log 에 기록하지 못했습니다") || !host(t, v.e, "web1").Reach {
		t.Fatal(r.Text())
	}
}

func TestCliCheckLockErrors(t *testing.T) {
	v := newEnv(t)
	l, err := v.e.LockCheck()
	must(t, err)
	if rc := cliCheck(context.Background(), v.open("b")); rc != 0 || !strings.Contains(v.read("data/check.log"), "건너뜀") {
		t.Fatal("점검 중", rc)
	}
	l.Release()
	p := filepath.Join(v.cfg.locksDir(), checkLockName)
	must(t, os.Remove(p))
	must(t, os.Mkdir(p, 0o755))
	if _, err := v.e.LockCheck(); !errors.Is(err, syscall.EISDIR) {
		t.Fatal(err)
	}
	if rc := cliCheck(context.Background(), v.e); rc != 1 || strings.Count(v.read("data/check.log"), "건너뜀") != 1 {
		t.Fatal("잠금 오류", rc, v.read("data/check.log"))
	}
}

func TestRecordHTSkipsCancelled(t *testing.T) {
	v := newEnv(t)
	v.write("up.txt", "web1\nweb2\n")
	rec := func(s string) {
		t.Helper()
		_, err := v.e.Record(nil, ParseRecord(s))
		must(t, err)
	}
	rec("web1 INC-1\nweb2 INC-1")
	v.write("sleep", "0.6")
	l, err := v.e.LockCheck()
	must(t, err)
	done := make(chan HTReport)
	go func() { done <- v.e.RunRecordHT(context.Background(), l, []string{"web1", "web2"}) }()
	time.Sleep(200 * time.Millisecond)
	rec("web2 취소") // 조사하는 동안
	r := <-done
	if r.Err != nil || !strings.Contains(r.Text, "web1|web") || strings.Contains(r.Text, "web2") || r.Note() != "이관 기록이 취소되어 뺀 서버: web2" {
		t.Fatalf("%+v", r)
	}
	if h := host(t, v.e, "web2"); h.HTReal != "" {
		t.Fatal("취소한 서버의 HT 를 저장함", h.HTReal)
	}
	rec("web1 취소") // 조사 전에 모두 취소
	l, err = v.e.LockCheck()
	must(t, err)
	r = v.e.RunRecordHT(context.Background(), l, []string{"web1", "web2"})
	if r.Text != "" || r.Message() != "이관 기록이 취소되어 뺀 서버: web1, web2" {
		t.Fatalf("%+v", r)
	}
}

func TestRecordCancelledShown(t *testing.T) {
	v := mockEnv(t)
	v.write("up.txt", "app-b01\napp-c01\n")
	v.write("ht_on.txt", "")
	v.write("sleep", "0.5")
	x := newTester(t, v.e, 120, 42)
	x.press("i")
	x.paste("app-b01 INC-9\napp-c01 INC-9")
	x.press(tcell.KeyCtrlS)
	time.Sleep(100 * time.Millisecond)
	_, err := v.open("b").Record(nil, ParseRecord("app-c01 취소"))
	must(t, err)
	x.job()
	x.has("이관 기록이 취소되어 뺀 서버: app-c01", "서비스 가동요청드립니다", "app-b01|compute")
	if len(x.copies) != 1 || strings.Contains(x.copies[0], "app-c01|") || !strings.Contains(x.copies[0], "뺀 서버: app-c01") {
		t.Fatal(x.copies)
	}
}
