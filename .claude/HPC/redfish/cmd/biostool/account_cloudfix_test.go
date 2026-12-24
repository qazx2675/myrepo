//go:build acctonly

package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 2026-12-19 클라우드 시험에서 찾은 문제의 재현·회귀 시험.

// 새로 추가한 호스트(계정 아직 없음)가 예정 목록 앞에 오면 웜업이 그 호스트들로 차단되어 밤마다 0대 처리로 멈추던 문제:
// 이전에 정상이던 호스트(카나리)가 1순위 계정으로 접속되면 차단하지 않고 계속한다.
func TestCronCanaryNewHostsDoNotStall(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(10)
	m := map[string]*acctState{}
	for _, x := range ts[:5] {
		k := normalizeAcctKey(x.Input)
		m[k] = &acctState{Host: k, Checked: "2026-12-18", Result: acctResOK}
	}
	must(t, saveAcctState(acctStatePath(dir), m))
	var canaryHits int64
	probe := func(tg Target) []*acctHost {
		for _, c := range ts[:5] {
			if c.Input == tg.Input {
				atomic.AddInt64(&canaryHits, 1)
				return cronGroup(tg, acctResOK)
			}
		}
		for _, b := range ts[5:8] { // 새 랙: user1 도 rf.conf 계정도 안 됨
			if b.Input == tg.Input {
				return authFailGroup(tg)
			}
		}
		return cronGroup(tg, acctResOK)
	}
	rc := cronRC(ts)
	rc.Conf.AuthFailStop = 3
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(rc, nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	if sum.Stop != "" || sum.Done != 5 || sum.Abnormal != 3 {
		t.Fatalf("stop %q done %d abnormal %d", sum.Stop, sum.Done, sum.Abnormal)
	}
	if canaryHits != 1 {
		t.Errorf("카나리 확인 %d회 (첫 대가 되면 1회)", canaryHits)
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	for _, b := range ts[5:8] {
		if s := st[normalizeAcctKey(b.Input)]; s == nil || s.Result != acctResLogin {
			t.Errorf("%s: %+v", b.Input, s)
		}
	}
	// 카나리는 기록하지 않음 (날짜 그대로)
	if s := st[normalizeAcctKey(ts[0].Input)]; s.Checked != "2026-12-18" {
		t.Errorf("카나리 날짜가 바뀜: %+v", s)
	}
}

// 공통 비밀번호가 틀렸으면(이전 정상 호스트도 모두 1순위 인증 실패) 예정 호스트를 건드리지 않고 멈춘다.
func TestCronCanaryAuthFailStops(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(8)
	m := map[string]*acctState{}
	for _, x := range ts[:4] {
		k := normalizeAcctKey(x.Input)
		m[k] = &acctState{Host: k, Checked: "2026-12-18", Result: acctResOK}
	}
	must(t, saveAcctState(acctStatePath(dir), m))
	var n int64
	probe := func(tg Target) []*acctHost {
		atomic.AddInt64(&n, 1)
		return authFailGroup(tg)
	}
	rc := cronRC(ts)
	rc.Conf.AuthFailStop = 3
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(rc, nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	if n != 3 || sum.Stop != cronStopAuth || !sum.CanaryTrip || sum.Done != 0 || sum.Unfinished != 4 {
		t.Fatalf("probe %d stop %q canaryTrip %t done %d unfinished %d", n, sum.Stop, sum.CanaryTrip, sum.Done, sum.Unfinished)
	}
	if log := readFileT(t, filepath.Join(dir, acctLogName)); !strings.Contains(log, "이전에 정상이던 호스트 3대도 모두 1순위 계정 인증 실패") {
		t.Errorf("log:\n%s", log)
	}
}

// 첫 실행(카나리 없음)에서 차단되면 걸린 호스트 이름을 로그에 남긴다 (앞 3대 + 뒤쪽에서 더 확인한 2대).
func TestCronAuthStopLogsTripHosts(t *testing.T) {
	dir := t.TempDir()
	rc := cronRC(cronTargets(5))
	rc.Conf.AuthFailStop = 3
	clk := newCronClock(cronAt(19, 0, 0, 1))
	_, err := runAccountCron(rc, nil, cronOpts{Dir: dir, Now: clk.Now, Probe: authFailGroup, cancel: make(chan struct{})})
	must(t, err)
	if log := readFileT(t, filepath.Join(dir, acctLogName)); !strings.Contains(log, "차단에 걸린 호스트: node00000, node00001, node00002, node00003, node00004 — 로그인실패로 기록") {
		t.Errorf("log:\n%s", log)
	}
}

// user.txt 에서 뺀 호스트는 상태 파일에 행이 남아도 todo 에 다시 나오지 않는다 (D10).
func TestCronTodoSkipsRemovedHosts(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(3)
	m := map[string]*acctState{
		"gone-host": {Host: "gone-host", Checked: "2026-12-18", Result: acctResNoU2},
	}
	must(t, saveAcctState(acctStatePath(dir), m))
	probe := func(tg Target) []*acctHost { return cronGroup(tg, acctResNoU2) }
	clk := newCronClock(cronAt(19, 0, 0, 1))
	_, err := runAccountCron(cronRC(ts), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	if strings.Contains(todo, "gone-host") || !strings.Contains(todo, "node00002") {
		t.Errorf("todo:\n%s", todo)
	}
	st, _ := loadAcctState(acctStatePath(dir))
	if st["gone-host"] == nil {
		t.Error("뺀 호스트의 상태 행은 지우지 않아야 함")
	}
	// fix·verify -from 이 todo 를 다시 써도 되살리지 않는다
	_, err = writeAcctTodo(dir, st, todoListedKeys(dir))
	must(t, err)
	if strings.Contains(readFileT(t, filepath.Join(dir, acctTodoName)), "gone-host") {
		t.Error("todo 재작성 때 뺀 호스트가 되살아남")
	}
}

// 제안 중지(#muted) 줄도 -from 대상이 된다: 수동 조치 안내의 "access -from mgmt_account_todo.txt" 가 동작해야 함.
func TestReadFromListIncludesMuted(t *testing.T) {
	p := filepath.Join(t.TempDir(), acctTodoName)
	must(t, os.WriteFile(p, []byte("# 조치 필요\n# host\tip\n#muted\thost-a\t10.0.0.1\tuser1없음\t-\nhost-b\t-\t권한다름\t-\n"), 0o600))
	got, err := readFromList(p)
	must(t, err)
	if strings.Join(got, ",") != "host-a,host-b" {
		t.Errorf("got %v", got)
	}
	keys := todoListedKeys(filepath.Dir(p))
	if !keys["host-a"] || !keys["host-b"] || len(keys) != 2 {
		t.Errorf("keys %v", keys)
	}
}

// verify -from 으로 정상이 확인되면 제안 중지가 풀리고 todo·보류 파일에서 빠진다.
func TestSyncVerifyOKUnmutes(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(2)
	k0, k1 := normalizeAcctKey(ts[0].Input), normalizeAcctKey(ts[1].Input)
	m := map[string]*acctState{
		k0: {Host: k0, Checked: "2026-12-01", Result: acctResNoU1, FixFails: 2, Muted: true},
		k1: {Host: k1, Checked: "2026-12-01", Result: acctResLogin},
	}
	must(t, saveAcctState(acctStatePath(dir), m))
	_, err := writeAcctTodo(dir, m, nil)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, acctHoldName), []byte(acctHoldHeader+"\n"+k1+"\t-\t로그인실패\t-\n"), 0o600))
	groups := [][]*acctHost{cronGroup(ts[0], acctResOK), cronGroup(ts[1], acctResOK)}
	var out strings.Builder
	syncVerifyOK(dir, ts, groups, &out)
	st, _ := loadAcctState(acctStatePath(dir))
	if s := st[k0]; s.Muted || s.FixFails != 0 || s.Result != acctResOK || s.Checked != time.Now().Format(acctDateLayout) {
		t.Errorf("k0 %+v", s)
	}
	if todo := readFileT(t, filepath.Join(dir, acctTodoName)); strings.Contains(todo, k0) || strings.Contains(todo, k1) {
		t.Errorf("todo:\n%s", todo)
	}
	if _, err := os.Stat(filepath.Join(dir, acctHoldName)); !os.IsNotExist(err) {
		t.Errorf("보류 파일이 남음: %v", err)
	}
	if !strings.Contains(out.String(), "제안 중지 해제 1대") {
		t.Errorf("out: %s", out.String())
	}
}

// 제안 중지한 호스트는 보류 파일에서도 빠진다 (래퍼 "보류 N대 다시 제안" 과 "조치 대상 0대" 가 어긋나지 않게).
func TestDropHoldKeys(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, acctHoldName)
	must(t, os.WriteFile(p, []byte(acctHoldHeader+"\n# host\tip\nh1\t-\t로그인실패\t-\nh2\t-\t로그인실패\t-\n"), 0o600))
	must(t, dropHoldKeys(dir, map[string]bool{"h1": true}))
	got := readFileT(t, p)
	if strings.Contains(got, "h1\t") || !strings.Contains(got, "h2\t") || !strings.HasPrefix(got, acctHoldHeader) {
		t.Errorf("hold:\n%s", got)
	}
	must(t, dropHoldKeys(dir, map[string]bool{"h2": true}))
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("남은 호스트가 없는데 파일이 있음")
	}
}

// 계정이 비활성(Enabled=false)이면 비밀번호 다름으로 보지 않고, fix 는 비밀번호를 바꾸지 않는다.
func TestClassifyDisabledAccounts(t *testing.T) {
	tg := Target{Input: "h", Hostname: "h", IP: "1.2.3.4"}
	g := cronGroup(tg, acctResNoU1)
	g[0].u1Listed, g[0].disabled = true, true
	if s, d := classifyVerifyDetail(g); s != acctResLogin || !strings.Contains(d, "비활성") {
		t.Errorf("user1 disabled: %s %q", s, d)
	}
	if cs, _, _, _ := classifyFix(g); cs != fixCaseUnknown {
		t.Errorf("user1 disabled fix case %d", cs)
	}
	g = cronGroup(tg, acctResOK)
	g[1].disabled, g[1].Login = true, ""
	if s, d := classifyVerifyDetail(g); s != acctResLogin || !strings.Contains(d, "user2") || !strings.Contains(d, "비활성") {
		t.Errorf("user2 disabled: %s %q", s, d)
	}
	if cs, _, _, _ := classifyFix(g); cs != fixCaseUnknown {
		t.Errorf("user2 disabled fix case %d", cs)
	}
}

// 0초에 가까운 실행에서 CPU 퍼센트가 튀지 않는다 (예: 148.9%).
func TestLoadMeterShortRunNoSpike(t *testing.T) {
	clk := newCronClock(cronAt(19, 0, 0, 0))
	cpu := 0.0
	m := &loadMeter{now: clk.Now, sampleFn: func() (float64, float64) { return cpu, 10 }}
	t0 := clk.Now()
	m.t0, m.last = t0, t0
	cpu = 0.03 // 30ms CPU
	clk.Advance(20 * time.Millisecond)
	var s cronSummary
	m.fill(&s)
	if s.CPUAvg != 0 || s.CPUPeak != 0 {
		t.Errorf("짧은 실행 CPU avg %.1f peak %.1f", s.CPUAvg, s.CPUPeak)
	}
}

// rf.conf 를 읽지 못한 cron 실행은 로그에 경고를 남기고, -cron-line 은 바꾼 rf.conf 경로를 RF_TOOL_CONF 로 넣는다.
func TestCronNoFallbackWarnAndCronLineEnv(t *testing.T) {
	dir := t.TempDir()
	clk := newCronClock(cronAt(19, 0, 0, 1))
	_, err := runAccountCron(cronRC(cronTargets(1)), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: func(tg Target) []*acctHost { return cronGroup(tg, acctResOK) }, cancel: make(chan struct{})})
	must(t, err)
	if log := readFileT(t, filepath.Join(dir, acctLogName)); !strings.Contains(log, "경고: rf.conf(2순위 계정)를 읽지 못함") {
		t.Errorf("log:\n%s", log)
	}
	if got := cronLineText("/opt/tool", "/opt/tool/rf.conf", false, false); got != "0 0 * * * cd /opt/tool && RF_TOOL_CONF=/opt/tool/rf.conf bash account_verify.sh -cron >/dev/null 2>&1" {
		t.Errorf("cron line %q", got)
	}
	if got := cronLineText("/opt/tool", defaultRFConf, false, false); strings.Contains(got, "RF_TOOL_CONF") {
		t.Errorf("기본 경로인데 env 를 넣음: %q", got)
	}
}

// 열린 파일 수 한도가 낮으면 cron 은 멈추지 않고 낮춰서 돌고 로그에 한 줄 남긴다.
func TestCronFileLimit(t *testing.T) {
	resetPace(t)
	setOpenFiles(t, 60)
	dir := t.TempDir()
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(cronRC(cronTargets(12)), nil, cronOpts{Dir: dir, Now: clk.Now, MinJ: 5, MaxJ: 30, Probe: func(tg Target) []*acctHost { return cronGroup(tg, acctResOK) }, cancel: make(chan struct{})})
	must(t, err)
	if log := readFileT(t, filepath.Join(dir, acctLogName)); sum.Done != 12 || strings.Count(log, "동시 실행 수를 30 에서 10(으)로 낮춰") != 1 {
		t.Errorf("done %d log:\n%s", sum.Done, log)
	}
}

// 첫 실행에 목록 맨 앞 N대가 계정 없는 새 서버여도 목록 뒤쪽 확인에서 접속되면 첫날부터 끝까지 진행한다
// (예전: 기록하지 않아 매일 같은 호스트에서 0대 처리로 멈춤 → 이후: 밤마다 N대씩만 기록하고 멈춤).
func TestCronFirstRunNewHostsFrontRecovers(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(10)
	probe := func(tg Target) []*acctHost {
		for _, b := range ts[:3] {
			if b.Input == tg.Input {
				return authFailGroup(tg)
			}
		}
		return cronGroup(tg, acctResOK)
	}
	rc := cronRC(ts)
	rc.Conf.AuthFailStop = 3
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(rc, nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	if sum.Stop != "" || sum.Done != 10 || !sum.Spread {
		t.Fatalf("1일차 stop %q done %d spread %t", sum.Stop, sum.Done, sum.Spread)
	}
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	for _, b := range ts[:3] {
		if !strings.Contains(todo, b.Input) {
			t.Errorf("새 서버 %s 가 todo 에 없음:\n%s", b.Input, todo)
		}
	}
}

// 계정 멤버 일부를 읽지 못했으면(멤버 GET 실패) 그 계정이 "없다" 고 단정하지 않는다 → 확인불가 (fix 가 409 로 실패하는 생성 시도 방지).
func TestClassifyPartialAccountList(t *testing.T) {
	tg := Target{Input: "h", Hostname: "h", IP: "1.2.3.4"}
	g := cronGroup(tg, acctResNoU2)
	g[1].Detail = acctListPartial
	if s, _ := classifyVerifyDetail(g); s != acctResUnknown {
		t.Errorf("user2 partial: %s", s)
	}
	g = cronGroup(tg, acctResNoU1)
	g[0].Detail = acctListPartial
	if s, d := classifyVerifyDetail(g); s != acctResUnknown || !strings.Contains(d, "user1") {
		t.Errorf("user1 partial: %s %q", s, d)
	}
	if cs, _, _, _ := classifyFix(g); cs != fixCaseUnknown {
		t.Errorf("user1 partial fix case %d", cs)
	}
}

// -cron -from 실행도 user.txt 에서 빠진(지금 todo 에 없는) 호스트를 todo 에 되살리지 않는다.
func TestCronFromListKeepsRemovedOut(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(2)
	k0, k1 := normalizeAcctKey(ts[0].Input), normalizeAcctKey(ts[1].Input)
	m := map[string]*acctState{
		"gone-host": {Host: "gone-host", Checked: "2026-12-18", Result: acctResNoU2},
		k1:          {Host: k1, Checked: "2026-12-18", Result: acctResRole},
	}
	must(t, saveAcctState(acctStatePath(dir), m))
	must(t, os.WriteFile(filepath.Join(dir, acctTodoName), []byte("# todo\n"+k0+"\t-\tuser2없음\t-\n"+k1+"\t-\t권한다름\t-\n"), 0o600))
	probe := func(tg Target) []*acctHost { return cronGroup(tg, acctResNoU2) }
	clk := newCronClock(cronAt(19, 0, 0, 1))
	_, err := runAccountCron(cronRC(ts[:1]), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, FromList: true, cancel: make(chan struct{})})
	must(t, err)
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	if strings.Contains(todo, "gone-host") || !strings.Contains(todo, k0) || !strings.Contains(todo, k1) {
		t.Errorf("todo:\n%s", todo)
	}
}

// 이름 해석에 실패한 호스트(새 서버를 hosts 보다 먼저 user.txt 에 넣은 경우)는 날짜를 넣지 않아 다음 실행에서 다시 확인한다.
func TestCronNameErrorNotDated(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(2)
	ts[1].Err, ts[1].IP = StatusNoHostsEntry, ""
	clk := newCronClock(cronAt(19, 0, 0, 1))
	probe := func(tg Target) []*acctHost { return cronGroup(tg, acctResOK) }
	_, err := runAccountCron(cronRC(ts), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	st, _ := loadAcctState(acctStatePath(dir))
	if s := st[normalizeAcctKey(ts[1].Input)]; s == nil || s.Checked != "" || s.Result != acctResUnknown {
		t.Fatalf("이름 해석 실패 행 %+v", s)
	}
	clk2 := newCronClock(cronAt(20, 0, 0, 1))
	sum, err := runAccountCron(cronRC(ts), nil, cronOpts{Dir: dir, Now: clk2.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	if sum.Due != 1 {
		t.Errorf("다음 날 예정 %d (기대 1)", sum.Due)
	}
}

// 잠금 PID 판정: 살아 있는 자기 자신은 살아 있고, 없는 PID·좀비는 아님 (리눅스에서만 의미 있음).
func TestPidAliveSelfAndMissing(t *testing.T) {
	if !pidAlive(os.Getpid()) {
		t.Error("자기 PID 를 죽었다고 봄")
	}
	if pidAlive(0) || pidAlive(-1) {
		t.Error("0/-1 을 살아 있다고 봄")
	}
}
