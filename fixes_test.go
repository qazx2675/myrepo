package main

// 2026-12-22 버그 수정 묶음(-c/-cf/-t/-P 검사, 점프 동시 수 -c 상한, 대화형 점프 로그인 제한시간 없음,
// 점프 실패 기억 재검증 때 초기화, 재검증 경유 생략, 작업 요약 점프 줄, -script 실패 줄 한 번, 키 교환 뒤 점프 안 함) 테스트.

import (
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// captureStderr는 f 가 표준에러에 쓴 내용을 돌려준다.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	save := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = save
	w.Close()
	return <-done
}

func TestCheckOptionValuesCf(t *testing.T) {
	type c struct {
		conc  int
		cfSet bool
		cf    string
		tsec  int
		port  string
	}
	ok := []c{
		{1000, false, "", 15, "22"},
		{1, true, "500", 1, "1"},
		{1, true, " 7 ", 3, "65535"},
	}
	for _, v := range ok {
		if _, err := checkOptionValues(v.conc, v.cfSet, v.cf, v.tsec, v.port); err != nil {
			t.Errorf("%+v: 오류가 나면 안 됨: %v", v, err)
		}
	}
	if fc, _ := checkOptionValues(10, true, "500", 15, "22"); fc != 500 {
		t.Errorf("-cf 500 → %d", fc)
	}
	if fc, _ := checkOptionValues(10, false, "", 15, "22"); fc != 0 {
		t.Errorf("-cf 없음 → %d, 0 이어야 함(기본 동작)", fc)
	}
	bad := map[string]c{
		"-c 값":     {0, false, "", 15, "22"},
		"-c 값 ":    {-1, false, "", 15, "22"},
		"-cf 값":    {10, true, "0", 15, "22"},
		"-cf 값 ":   {10, true, "-1", 15, "22"},
		"-cf 값  ":  {10, true, "abc", 15, "22"},
		"-t 값":     {10, false, "", 0, "22"},
		"-t 값 ":    {10, false, "", -3, "22"},
		"-P 값":     {10, false, "", 15, "99999"},
		"-P 값 ":    {10, false, "", 15, "0"},
		"-P 값  ":   {10, false, "", 15, "abc"},
		"-P 값   ":  {10, false, "", 15, "-5"},
		"-P 값    ": {10, false, "", 15, "+22"},
	}
	for want, v := range bad {
		_, err := checkOptionValues(v.conc, v.cfSet, v.cf, v.tsec, v.port)
		if err == nil || !strings.HasPrefix(err.Error(), strings.TrimSpace(want)+"이 올바르지 않습니다") {
			t.Errorf("%+v: 오류 = %v, %q 로 시작해야 함", v, err, strings.TrimSpace(want))
		}
	}
}

// 점프 동시 수는 min(-Jc, -c): -c 1 이면 점프 경유 세션도 한 번에 하나.
func TestJumpCapToConcurrency(t *testing.T) {
	var cur, max int32
	target := startTarget(t, func(string) string {
		n := atomic.AddInt32(&cur, 1)
		for {
			m := atomic.LoadInt32(&max)
			if n <= m || atomic.CompareAndSwapInt32(&max, m, n) {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return "ok\n"
	})
	remap := map[string]string{}
	var hosts []string
	for i := 0; i < 4; i++ {
		c := closedAddr(t)
		remap[c] = target
		hosts = append(hosts, c)
	}
	fj := startJump(t, false, remap)
	j, _ := setJump(t, fj.addr, 50, 5*time.Second)
	j.capTo(1000)
	if j.effLimit() != 50 {
		t.Errorf("-c 1000 -Jc 50 → %d, 50 이어야 함", j.effLimit())
	}
	j.capTo(1)
	if j.effLimit() != 1 {
		t.Fatalf("-c 1 → %d, 1 이어야 함", j.effLimit())
	}
	var wg sync.WaitGroup
	for _, h := range hosts {
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			if out, via, err := runHost(h, testPW, 5*time.Second, dialOpts{}); err != nil || !via || out != "ok\n" {
				t.Errorf("%s: out=%q via=%v err=%v", h, out, via, err)
			}
		}(h)
	}
	wg.Wait()
	if m := atomic.LoadInt32(&max); m != 1 {
		t.Errorf("-c 1 인데 동시 점프 경유 세션 최대 = %d", m)
	}
}

// slowAuthServer는 비밀번호 확인을 delay 만큼 늦게 하는 SSH 서버(점프 또는 대상)다. 키 교환은 바로 된다.
func slowAuthServer(t *testing.T, delay time.Duration) string {
	l := listenLocal(t)
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			time.Sleep(delay)
			if string(pw) == testPW {
				return nil, nil
			}
			return nil, errors.New("wrong password")
		},
	}
	cfg.AddHostKey(testSigner(t))
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					c.Close()
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					nc.Reject(ssh.UnknownChannelType, "")
				}
			}(c)
		}
	}()
	return l.Addr().String()
}

// -i 대화형: 점프 서버 로그인(사람이 비밀번호 치는 시간)이 -t 보다 길어도 끊지 않는다. 대화형이 아니면 -t 로 끊는다.
func TestJumpInteractiveNoLoginDeadline(t *testing.T) {
	addr := slowAuthServer(t, 1500*time.Millisecond)
	j, _ := setJump(t, addr, 50, 500*time.Millisecond)
	if _, err := j.connect(); err == nil {
		t.Fatal("대화형이 아닌데 -t(0.5초)보다 긴 점프 로그인이 성공함")
	}
	j2, _ := setJump(t, addr, 50, 500*time.Millisecond)
	j2.noLoginLimit = true
	if _, err := j2.connect(); err != nil {
		t.Fatalf("대화형인데 점프 로그인이 끊김: %v", err)
	}
}

// 점프 서버 접속의 일시적 실패(EOF)는 재검증 시작 때 한 번 더 접속한다. 인증 실패는 다시 하지 않는다.
func TestJumpRecheckRetriesTransientOnly(t *testing.T) {
	// 첫 연결은 바로 끊고(일시적 실패), 그 뒤로는 정상 SSH 서버처럼 동작
	l := listenLocal(t)
	cfg := testServerConfig(t)
	var accepts int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			if atomic.AddInt32(&accepts, 1) == 1 {
				c.Close()
				continue
			}
			go func(c net.Conn) {
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					c.Close()
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					nc.Reject(ssh.UnknownChannelType, "")
				}
			}(c)
		}
	}()
	j, msgs := setJump(t, l.Addr().String(), 50, 2*time.Second)
	if _, err := j.connect(); err == nil {
		t.Fatal("첫 접속은 실패해야 함")
	}
	if _, err := j.connect(); err == nil || atomic.LoadInt32(&j.dials) != 1 {
		t.Fatalf("1차 안에서는 실패를 기억해야 함: dials=%d", j.dials)
	}
	j.beginRecheck()
	if _, err := j.connect(); err != nil {
		t.Fatalf("재검증에서 다시 접속해야 함: %v", err)
	}
	if n := atomic.LoadInt32(&j.dials); n != 2 {
		t.Errorf("점프 접속 시도 = %d, 2 여야 함", n)
	}
	if m := msgs(); len(m) != 1 {
		t.Errorf("[점프] 안내는 한 번: %q", m)
	}

	// 인증 실패는 재검증에서도 다시 접속하지 않는다
	fj := startJump(t, false, nil)
	h, p, _ := net.SplitHostPort(fj.addr)
	ja := newJumpConfig("u", h, p, []ssh.AuthMethod{ssh.Password("wrong")}, 2*time.Second, 50)
	ja.notify = func(string) {}
	defer ja.close()
	if _, err := ja.connect(); err == nil {
		t.Fatal("틀린 비밀번호인데 성공")
	}
	ja.beginRecheck()
	ja.connect()
	if n := atomic.LoadInt32(&ja.dials); n != 1 {
		t.Errorf("인증 실패 뒤 재검증 점프 접속 시도 = %d, 1 이어야 함", n)
	}
}

// 점프 서버 자체에 접속하지 못해 실패한 호스트는 "직접·점프 모두 실패" 로 기록하지 않는다.
// 그래야 재검증(retry)에서 점프 서버가 살아났을 때 점프 경유를 다시 쓸 수 있다(beginRecheck).
func TestJumpConnFailNotMarkedForRetry(t *testing.T) {
	down := closedAddr(t)
	j, _ := setJump(t, closedAddr(t), 50, 2*time.Second) // 점프 서버도 Refused
	if _, via, err := runHost(down, testPW, 2*time.Second, dialOpts{}); err == nil || via {
		t.Fatalf("1차: 실패해야 함 via=%v err=%v", via, err)
	}
	if _, ok := j.takeFail(down); ok {
		t.Error("점프 서버 접속 실패인데 재검증 점프 생략 기록이 남음")
	}

	// 점프 서버까지는 됐는데 경유가 실패한 경우는 기록한다(재검증은 직접만)
	fj := startJump(t, false, nil)
	j2, _ := setJump(t, fj.addr, 50, 2*time.Second)
	runHost(down, testPW, 2*time.Second, dialOpts{})
	if _, ok := j2.takeFail(down); !ok {
		t.Error("경유 실패인데 기록이 없음")
	}
}

// 직접 접속이 키 교환까지 된 호스트는 그 뒤 시간초과(느린 인증 실패)가 나도 점프로 다시 시도하지 않는다.
func TestNoJumpAfterKexReached(t *testing.T) {
	target := slowAuthServer(t, 1500*time.Millisecond)
	fj := startJump(t, false, nil)
	j, _ := setJump(t, fj.addr, 50, 2*time.Second)
	_, via, err := runHost(target, "wrong", 500*time.Millisecond, dialOpts{})
	if err == nil || via {
		t.Fatalf("결과 via=%v err=%v", via, err)
	}
	if !isConnLevelErr(err) {
		t.Logf("참고: 오류가 접속 단계 오류로 보이지 않음: %v", err)
	}
	if atomic.LoadInt32(&fj.accepts) != 0 || j.used() {
		t.Errorf("키 교환까지 된 호스트인데 점프를 시도함: accepts=%d used=%v err=%v", fj.accepts, j.used(), err)
	}
}

// 작업 요약의 점프 줄은 점프 경유를 시도한 호스트가 있을 때만(직접만 성공하면 used=false, 요약에 점프 줄 없음).
func TestSummaryJumpLineOnlyWhenUsed(t *testing.T) {
	target := startTarget(t, echoOK)
	fj := startJump(t, false, map[string]string{})
	j, _ := setJump(t, fj.addr, 50, 3*time.Second)
	if _, via, err := runHost(target, testPW, 3*time.Second, dialOpts{}); err != nil || via {
		t.Fatalf("직접 접속 via=%v err=%v", via, err)
	}
	if j.used() {
		t.Error("직접만 성공했는데 used=true")
	}
	out := captureStderr(t, func() { printSummary(runSummary{total: 1, concurrency: 1000, success: 1}) })
	if strings.Contains(out, "점프") {
		t.Errorf("점프 안 쓴 요약에 점프 줄: %q", out)
	}
	runHost(closedAddr(t), testPW, 3*time.Second, dialOpts{})
	if !j.used() {
		t.Error("점프 경유를 시도했는데 used=false")
	}
	out = captureStderr(t, func() {
		printSummary(runSummary{total: 1, concurrency: 1, jumpOn: true, jumpConcurrency: j.effLimit()})
	})
	if !strings.Contains(out, " 점프 동시 접속 수 : 50") {
		t.Errorf("점프 쓴 요약에 점프 줄 없음: %q", out)
	}
}

// -script: 1차 실패 줄은 모아 두고, 재검증에서 다시 실행한 호스트는 재검증 결과만, 다시 실행 못 한 호스트는 끝에 1차 줄.
func TestScriptHeldFailsPrintedOnce(t *testing.T) {
	out := captureStderr(t, func() {
		holdFails(true)
		forgetHeldFail("a")
		printFail("a", errors.New("first-a"))
		printFail("b", errors.New("first-b"))
		holdFails(false)
		forgetHeldFail("a") // 재검증에서 a 만 다시 실행
		printFail("a", errors.New("final-a"))
		flushHeldFails([]string{"a", "b"})
	})
	want := "a: ERROR: final-a\nb: ERROR: first-b\n"
	if out != want {
		t.Errorf("출력 = %q, want %q", out, want)
	}
	// -script 가 아니면(보류 안 함) 바로 찍는다
	out = captureStderr(t, func() {
		forgetHeldFail("c")
		printFail("c", errors.New("x"))
		flushHeldFails([]string{"c"})
	})
	if out != "c: ERROR: x\n" {
		t.Errorf("보류 없을 때 출력 = %q", out)
	}
}
