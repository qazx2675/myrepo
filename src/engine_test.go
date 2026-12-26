package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOtherUserSeesChanges(t *testing.T) {
	v := newEnv(t)
	b := v.open("userB")
	b.Refresh()
	if changed, _ := b.Refresh(); changed {
		t.Fatal("바뀐 것이 없는데 changed")
	}
	memo(t, v.e, "web1", " 전원 확인 ")
	if changed, _ := b.Refresh(); !changed {
		t.Fatal("changed 아님")
	}
	if got := b.Snapshot().Hosts[0].Memo; got != "전원 확인" {
		t.Fatal(got)
	}
	// 자기가 바꾼 것도 changed 로 알린다
	if changed, _ := v.e.Refresh(); !changed {
		t.Fatal("자기 변경이 changed 아님")
	}
}

func TestListReload(t *testing.T) {
	v := newEnv(t)
	b := v.open("userB")
	l, err := v.e.LockHosts("web2")
	must(t, err)
	res, err := v.e.Record(l, ParseRecord("web2 INC-1"))
	must(t, err)
	l.Release()
	if len(res.Saved) != 1 {
		t.Fatal(res)
	}
	time.Sleep(20 * time.Millisecond)
	next := strings.Replace(testList, "2026-12-12\t2026005\tDELL\tweb2\tweb\tA사업부\tON\tN\n", "", 1)
	next = strings.Replace(next, "메인보드 교체", "교체 완료", 1) + "2026-12-19,1,HPE,db9,db,B,ON,N\n"
	v.write("servers.txt", next)
	for _, e := range []*Engine{v.e, b} {
		changed, lc := e.Refresh()
		if !changed || lc == nil || lc.Text() != "파일 반영: 추가 1 삭제 1 변경 1" {
			t.Fatal(changed, lc)
		}
	}
	s := b.Snapshot()
	log := strings.Join(s.Log, "\n")
	if strings.Count(log, "db9 목록에 추가") != 1 || strings.Count(log, "web2 목록에서 삭제") != 1 {
		t.Fatal(log)
	}
	if len(s.History) != 1 || s.History[0].Host != "web2" || s.History[0].Date != "2026-12-12" {
		t.Fatalf("%+v", s.History)
	}

	// 오류가 있으면 이전 목록 유지, 새로 시작한 사용자도 저장된 목록을 쓴다
	v.write("servers.txt", "bad line\n")
	changed, lc := b.Refresh()
	if !changed || lc != nil || len(b.Snapshot().Hosts) != 5 || len(b.Snapshot().ListErrs) != 1 {
		t.Fatal(changed, lc, b.Snapshot().ListErrs)
	}
	c := v.open("userC")
	if len(c.Snapshot().Hosts) != 5 || len(c.Snapshot().ListErrs) != 1 {
		t.Fatal(c.Snapshot())
	}
}

func TestCorruptStateNotOverwritten(t *testing.T) {
	v := newEnv(t)
	memo(t, v.e, "web1", "one")
	memo(t, v.e, "web1", "two")
	bak := v.read("data/state.json.bak")
	if !strings.Contains(bak, `"memo":"one"`) {
		t.Fatal("백업이 직전 내용이 아님")
	}
	v.write("data/state.json", "{broken")
	l, err := v.e.LockHosts("web1")
	must(t, err)
	defer l.Release()
	if err := v.e.SetMemo(l, "web1", "three"); err == nil {
		t.Fatal("손상 파일에 저장됨")
	}
	b := v.open("userB")
	if !strings.Contains(b.Snapshot().StateErr, "손상") || len(b.Snapshot().Hosts) != 5 {
		t.Fatal(b.Snapshot().StateErr)
	}
	if v.read("data/state.json") != "{broken" || v.read("data/state.json.bak") != bak {
		t.Fatal("파일이 바뀜")
	}
	// 고치면 다시 동작한다
	v.write("data/state.json", bak)
	b.Refresh()
	if b.Snapshot().StateErr != "" || b.Snapshot().Hosts[0].Memo != "one" {
		t.Fatal(b.Snapshot().StateErr)
	}
}

func TestConcurrentWriters(t *testing.T) {
	v := newEnv(t)
	var list strings.Builder
	for i := range 20 {
		fmt.Fprintf(&list, "2026-12-12,m,DELL,h%02d,web,A,ON,N\n", i)
	}
	v.write("servers.txt", list.String())
	var wg sync.WaitGroup
	for i := range 20 {
		e := v.open(fmt.Sprint("u", i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := fmt.Sprintf("h%02d", i)
			l, err := e.LockHosts(name)
			if err == nil {
				err = e.SetMemo(l, name, name)
				l.Release()
			}
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	v.e.Refresh()
	for _, h := range v.e.Snapshot().Hosts {
		if h.Memo != h.Host {
			t.Error("사라진 변경", h.Host)
		}
	}
}

func TestEditLock(t *testing.T) {
	v := newEnv(t)
	b := v.open("userB")
	a, err := v.e.LockHosts("web1", "db1")
	must(t, err)

	_, err = b.LockHosts("web2", "web1", "db1")
	var busy *BusyError
	if !errors.As(err, &busy) || len(busy.Hosts) != 2 || err.Error() != "db1 (userA 수정 중), web1 (userA 수정 중)" {
		t.Fatal(err)
	}
	// 하나라도 잠겨 있으면 아무것도 바꾸지 않는다
	if _, err := b.Record(nil, ParseRecord("web2 INC-9\nweb1 INC-9")); !errors.As(err, &busy) {
		t.Fatal(err)
	}
	if h := host(t, b, "web2"); h.IDate != "" {
		t.Fatal("web2 가 바뀜")
	}
	l, err := b.LockHosts("web2") // 앞의 실패가 web2 를 잡고 있으면 안 된다
	must(t, err)
	l.Release()
	if h := b.Snapshot().Editing["web1"]; h.ID != "userA" {
		t.Fatal(b.Snapshot().Editing)
	}
	a.Release()
	if changed, _ := b.Refresh(); !changed || len(b.Snapshot().Editing) != 0 {
		t.Fatal("해제가 안 보임", b.Snapshot().Editing)
	}
	if err := v.e.SetMemo(a, "web1", "x"); err == nil {
		t.Fatal("잠금 없이 저장됨")
	}
}

// 잠금을 가진 프로세스가 죽으면 내용이 남아도 '수정 중' 이 아니어야 한다.
func TestHelperProcess(t *testing.T) {
	path := os.Getenv("LOCK_HELPER")
	if path == "" {
		t.Skip("helper")
	}
	f, err := tryLock(path, time.Second)
	must(t, err)
	must(t, writeHolder(f, Holder{ID: "other (pts/9)", PID: os.Getpid()}))
	fmt.Println("locked")
	time.Sleep(30 * time.Second)
}

func TestKilledHolder(t *testing.T) {
	v := newEnv(t)
	for _, path := range []string{v.e.editPath("web1"), filepath.Join(v.cfg.locksDir(), checkLockName)} {
		cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess$")
		cmd.Env = append(os.Environ(), "LOCK_HELPER="+path)
		out, _ := cmd.StdoutPipe()
		must(t, cmd.Start())
		buf := make([]byte, 6)
		out.Read(buf)
		v.e.Refresh()
		s := v.e.Snapshot()
		if len(s.Editing) == 0 && s.Checking == nil {
			t.Fatal("다른 프로세스의 잠금이 안 보임")
		}
		cmd.Process.Kill()
		cmd.Wait()
		v.e.Refresh()
		s = v.e.Snapshot()
		if len(s.Editing) != 0 || s.Checking != nil {
			t.Fatal("죽은 프로세스의 잠금이 남음", s.Editing, s.Checking)
		}
	}
}

func TestRecordMessages(t *testing.T) {
	v := newEnv(t)
	v.write("up.txt", "web1\n")
	run := func(input string) string {
		res, err := v.e.Record(nil, ParseRecord(input))
		must(t, err)
		v.e.Refresh()
		return strings.Join(res.Text(v.e.Snapshot()), "\n")
	}
	for _, c := range []struct{ in, want string }{
		{"# 주석\n\nnohost INC", "3번째 줄: 목록에 없는 hostname 입니다: nohost"},
		{"web1 취소", "web1: 취소할 이관 기록이 없습니다"},
		{"web1", "web1: 완료(기록필요) · HT ON (미조사)"},
		{"web1  INC 예시\t1", "web1: 완료 · HT ON (미조사)"},
		{"web1", "web1: 이미 인시던트명이 있어 바꾸지 않았습니다 (INC 예시 1)"},
		{"web1 INC-2", "web1: 완료 · HT ON (미조사)"},
		{"web1 취소", "web1: 이관 기록을 취소했습니다"},
	} {
		if got := run(c.in); got != c.want {
			t.Errorf("%q -> %q", c.in, got)
		}
	}
	if h := host(t, v.e, "web1"); h.IDate != "" || h.Inc != "" || h.Status != Down {
		t.Fatal(h)
	}

	// 엔지니어 확인과 그 취소
	l, err := v.e.LockHosts("web1")
	must(t, err)
	if err := v.e.ConfirmEngineer(l, "web1"); err == nil {
		t.Fatal("접속 불가인데 확인됨")
	}
	l.Release()
	cl, err := v.e.LockCheck()
	must(t, err)
	v.e.RunCheck(context.Background(), cl, "수동")
	l, err = v.e.LockHosts("web1")
	must(t, err)
	must(t, v.e.ConfirmEngineer(l, "web1"))
	l.Release()
	if h := host(t, v.e, "web1"); h.Status != Incident {
		t.Fatal(h.Status)
	}
	if got := run("web1 취소"); got != "web1: 확인 완료를 취소했습니다 (확인 필요)" || host(t, v.e, "web1").Status != Ready {
		t.Fatal(got)
	}
}

func TestMissedCheck(t *testing.T) {
	v := newEnv(t)
	at := func(day, h, m int) []string {
		v.now = time.Date(2026, 12, day, h, m, 0, 0, kst)
		v.e.Refresh()
		return v.e.Snapshot().Missed
	}
	eq := func(got []string, want string) {
		t.Helper()
		if strings.Join(got, ",") != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	eq(at(26, 13, 0), "") // 처음 쓴 때(08:12) 이전의 08:00 은 보지 않는다
	eq(at(26, 14, 9), "") // 아직 기다리는 시간
	eq(at(26, 14, 11), "12-26 14:00")
	must(t, v.e.appendLog(time.Date(2026, 12, 26, 14, 30, 0, 0, kst), "수동 완료"))
	eq(at(26, 14, 40), "")
	eq(at(27, 8, 11), "12-26 16:30,12-27 08:00")
	v.now = time.Date(2026, 12, 27, 8, 0, 1, 0, kst)
	must(t, v.e.LogSkipped(&BusyError{Check: true, By: Holder{ID: "u"}}))
	eq(at(27, 8, 11), "12-26 16:30")
}

func TestDailyAndTrend(t *testing.T) {
	v := newEnv(t)
	v.now = t0.AddDate(0, 0, 1)
	v.e.Refresh()
	_, err := v.e.Record(nil, ParseRecord("web1 INC"))
	must(t, err)
	tr := v.e.Snapshot().Trend()
	if len(tr) != 14 || tr[0].Recorded || tr[13].Day != "2026-12-27" {
		t.Fatal(tr)
	}
	if a, b := tr[12].ByDate, tr[13].ByDate; a["2026-12-12"] != 2 || a["2026-12-19"] != 1 || b["2026-12-12"] != 1 {
		t.Fatal(a, b)
	}
}

func TestPerf500(t *testing.T) {
	v := newEnv(t)
	var list, up strings.Builder
	for i := range 500 {
		fmt.Fprintf(&list, "2026-12-%02d,m%d,DELL,h%03d,web,A,ON,N\n", 1+i%28, i%9, i)
		if i%2 == 0 {
			fmt.Fprintf(&up, "h%03d\n", i)
		}
	}
	v.write("servers.txt", list.String())
	v.write("up.txt", up.String())
	v.e.Refresh()
	start := time.Now()
	l, err := v.e.LockCheck()
	must(t, err)
	rep := v.e.RunCheck(context.Background(), l, "수동")
	must(t, rep.Err)
	t.Logf("점검 500대 (가짜 gossh): %v, 접속 %d/%d", time.Since(start), rep.OK, rep.Target)
	for i := range 200 {
		memo(t, v.e, fmt.Sprintf("h%03d", i), "메모")
	}
	measure := func(name string, n int, f func()) {
		start := time.Now()
		for range n {
			f()
		}
		t.Logf("%s: %v", name, time.Since(start)/time.Duration(n))
	}
	b := v.open("userB")
	measure("변화 없는 Refresh (빈 잠금 파일 200개)", 50, func() { b.Refresh() })
	measure("Snapshot", 50, func() { b.Snapshot() })
	measure("Snapshot+Visible+DateStats", 50, func() { s := b.Snapshot(); s.Visible("", false); s.DateStats() })
	measure("저장 1회", 20, func() { memo(t, v.e, "h001", time.Now().String()) })
	fi, _ := os.Stat(v.cfg.statePath())
	t.Logf("state.json %d KB", fi.Size()/1024)
}
