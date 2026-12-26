//go:build acctonly

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"biostool/internal/mockbmc"
)

// account verify -cron 시험. 시계(Now)와 확인 함수(Probe)를 바꿔 넣어 7만 대도 즉시 끝난다.

// cronClock 은 시험용 가짜 시계입니다 (여러 고루틴에서 Advance).
type cronClock struct{ ns int64 }

func newCronClock(t time.Time) *cronClock    { return &cronClock{ns: t.UnixNano()} }
func (c *cronClock) Now() time.Time          { return time.Unix(0, atomic.LoadInt64(&c.ns)).In(time.Local) }
func (c *cronClock) Advance(d time.Duration) { atomic.AddInt64(&c.ns, int64(d)) }

func cronAt(day int, hh, mm, ss int) time.Time {
	return time.Date(2026, 12, day, hh, mm, ss, 0, time.Local)
}

func cronTargets(n int) []Target {
	ts := make([]Target, n)
	for i := range ts {
		h := fmt.Sprintf("node%05d", i)
		ts[i] = Target{Input: h, Hostname: h, IP: fmt.Sprintf("10.%d.%d.%d", i/65536, (i/256)%256, i%256)}
	}
	return ts
}

func cronRC(ts []Target) *runContext {
	return &runContext{Conf: &Config{User: testUser, User2: user2Name, Timeout: 20 * time.Second}, Targets: ts}
}

// cronGroup 은 상태 st(cron 상태 문자열)가 나오는 probeVerify 결과를 만듭니다.
func cronGroup(t Target, st string) []*acctHost {
	u1 := &acctHost{Target: t, User: testUser, Status: acctPrimaryOK, Source: credPrimary}
	u2 := &acctHost{Target: t, User: user2Name, Status: acctPresent, Login: acctLoginOK, Source: credPrimary}
	switch st {
	case acctResUnreach:
		u1.Status, u1.Source, u1.Detail = StatusTimeout, "", "connect timeout"
		u2.Status, u2.Login, u2.Detail = StatusTimeout, "", "connect timeout"
	case acctResNoU1:
		u1.Status, u1.Source = acctNeedCreate, credFallback
	case acctResNoU2:
		u2.Status, u2.Login = acctNeedCreate, ""
	case acctResRole:
		u2.Status, u2.curRole, u2.Role = acctNeedRoleUpdate, "ReadOnly", roleOperator
	case acctResLogin:
		u2.Login = acctLoginFail
	case acctResUnknown:
		u1.Status, u1.Source, u1.Detail = StatusBMCError, "", "HTTP 500"
		u2.Status, u2.Login = StatusBMCError, ""
	}
	return []*acctHost{u1, u2}
}

func okProbe(n *int64) func(Target) []*acctHost {
	return func(t Target) []*acctHost {
		atomic.AddInt64(n, 1)
		return cronGroup(t, acctResOK)
	}
}

func TestClassifyVerifyTable(t *testing.T) {
	tg := Target{Input: "h", Hostname: "h", IP: "1.2.3.4"}
	for _, st := range []string{acctResOK, acctResUnreach, acctResNoU1, acctResNoU2, acctResRole, acctResLogin, acctResUnknown} {
		if got := classifyVerify(cronGroup(tg, st)); got != st {
			t.Errorf("%s: got %s", st, got)
		}
	}
	// user1 이 목록에 있는데 2순위로만 접속 = 비밀번호 다름 → 로그인실패 (user1 사유)
	g := cronGroup(tg, acctResNoU1)
	g[0].u1Listed = true
	if s, d := classifyVerifyDetail(g); s != acctResLogin || !strings.HasPrefix(d, "user1") {
		t.Errorf("u1Listed: %s %q", s, d)
	}
	// user2 로그인 거부 사유는 user2 로 시작 (Task 6 이 user1/user2 로그인실패를 가름)
	if s, d := classifyVerifyDetail(cronGroup(tg, acctResLogin)); s != acctResLogin || !strings.HasPrefix(d, "user2") {
		t.Errorf("user2 login: %s %q", s, d)
	}
	g = cronGroup(tg, acctResOK)
	g[0].Status, g[0].Source = StatusAuthFail, ""
	if s, d := classifyVerifyDetail(g); s != acctResLogin || !strings.HasPrefix(d, "user1") {
		t.Errorf("auth fail: %s %q", s, d)
	}
	g = cronGroup(tg, acctResOK)
	g[1].Login, g[1].Detail = acctLoginUnknown, "로그인 여부를 확인하지 못함: timeout"
	if s := classifyVerify(g); s != acctResUnreach {
		t.Errorf("login unknown: %s", s)
	}
	g = cronGroup(Target{Input: "x", Err: StatusNoHostsEntry}, acctResOK)
	if s := classifyVerify(g); s != acctResUnknown {
		t.Errorf("no hosts entry: %s", s)
	}
	g = cronGroup(tg, acctResRole)
	g[1].Login = acctLoginFail
	if s := classifyVerify(g); s != acctResLogin {
		t.Errorf("role+loginfail: %s", s)
	}
}

func TestCronOnlyDueHosts(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(8)
	m := map[string]*acctState{}
	for _, x := range ts[:5] {
		m[normalizeAcctKey(x.Input)] = &acctState{Host: normalizeAcctKey(x.Input), Checked: "2026-12-18", Result: acctResOK}
	}
	must(t, saveAcctState(acctStatePath(dir), m))
	var n int64
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(cronRC(ts), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: okProbe(&n), cancel: make(chan struct{})})
	must(t, err)
	if n != 3 || sum.Due != 3 || sum.Done != 3 {
		t.Fatalf("probe %d due %d done %d", n, sum.Due, sum.Done)
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	for _, x := range ts[5:] {
		if s := st[normalizeAcctKey(x.Input)]; s == nil || s.Checked != "2026-12-19" || s.Result != acctResOK || s.IP != x.IP {
			t.Errorf("%s: %+v", x.Input, s)
		}
	}
}

func TestCronStopsAt0755(t *testing.T) {
	dir := t.TempDir()
	clk := newCronClock(cronAt(19, 7, 54, 30))
	var starts []time.Time
	var mu sync.Mutex
	probe := func(tg Target) []*acctHost {
		mu.Lock()
		starts = append(starts, clk.Now())
		mu.Unlock()
		clk.Advance(10 * time.Second)
		return cronGroup(tg, acctResOK)
	}
	sum, err := runAccountCron(cronRC(cronTargets(10)), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, MinJ: 1, MaxJ: 1, cancel: make(chan struct{})})
	must(t, err)
	if sum.Done != 3 || sum.Unfinished != 7 || sum.Stop != cronStopDeadline {
		t.Fatalf("done %d unfinished %d stop %q", sum.Done, sum.Unfinished, sum.Stop)
	}
	for _, s := range starts {
		if !s.Before(cronAt(19, 7, 55, 0)) {
			t.Errorf("07:55 이후 시작: %v", s)
		}
	}
	log := readFileT(t, filepath.Join(dir, acctLogName))
	if !strings.Contains(log, "미완료 7") || !strings.Contains(log, "07:55 이후 새 호스트를 시작하지 않음") {
		t.Errorf("log:\n%s", log)
	}
	// 07:56 에 시작하면 새 시작 0
	var n int64
	clk2 := newCronClock(cronAt(19, 7, 56, 0))
	sum, err = runAccountCron(cronRC(cronTargets(10)), nil, cronOpts{Dir: t.TempDir(), Now: clk2.Now, Probe: okProbe(&n), cancel: make(chan struct{})})
	must(t, err)
	if n != 0 || sum.Unfinished != 10 {
		t.Fatalf("07:56 시작: probe %d unfinished %d", n, sum.Unfinished)
	}
}

func TestCronDeadlineRule(t *testing.T) {
	for _, c := range []struct {
		start, want time.Time
	}{
		{cronAt(19, 0, 0, 0), cronAt(19, 7, 55, 0)},
		{cronAt(19, 7, 59, 0), cronAt(19, 7, 55, 0)},
		{cronAt(19, 8, 0, 0), cronAt(20, 7, 55, 0)},
		{cronAt(19, 23, 0, 0), cronAt(20, 7, 55, 0)},
	} {
		got, err := cronDeadline(c.start, "08:00")
		must(t, err)
		if !got.Equal(c.want) {
			t.Errorf("%v → %v, want %v", c.start, got, c.want)
		}
	}
	if _, err := cronDeadline(time.Now(), "8시"); err == nil {
		t.Error("잘못된 -window 를 받아들임")
	}
}

// 7만 대 중 30% 가 통신불가(10초 타임아웃×재시도 1 = 약 30초), 나머지 4초. 가짜 시계는 확인 1건마다 d/동시수 만큼 간다
// (동시 J 개가 돌면 벽시계는 그만큼 덜 간다). 동시 수가 30 까지 오르고, 07:55 전에 끝나거나 미완료를 남긴다.
func TestCronHighUnreachableFinishesOrStops(t *testing.T) {
	dir := t.TempDir()
	const n = 70000
	clk := newCronClock(cronAt(19, 0, 0, 0))
	var jobs int64 = 5
	var jmax int64
	probe := func(tg Target) []*acctHost {
		i, _ := strconv.Atoi(strings.TrimPrefix(tg.Input, "node"))
		d, st := 4*time.Second, acctResOK
		if i%10 < 3 {
			d, st = 30*time.Second, acctResUnreach
		}
		clk.Advance(d / time.Duration(atomic.LoadInt64(&jobs)))
		return cronGroup(tg, st)
	}
	onJobs := func(j int) {
		atomic.StoreInt64(&jobs, int64(j))
		for {
			old := atomic.LoadInt64(&jmax)
			if int64(j) <= old || atomic.CompareAndSwapInt64(&jmax, old, int64(j)) {
				break
			}
		}
	}
	began := time.Now()
	sum, err := runAccountCron(cronRC(cronTargets(n)), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, FlushEvery: 10000,
		cancel: make(chan struct{}), onJobs: onJobs})
	must(t, err)
	if el := time.Since(began); el > 20*time.Second {
		t.Errorf("7만 대 가짜 시계 시험이 느림: %v", el)
	}
	if jmax != 30 || sum.JMax != 30 || sum.JMin != 5 {
		t.Errorf("동시 수 최대 %d (summary %d~%d)", jmax, sum.JMin, sum.JMax)
	}
	if sum.Due != n || sum.Done+sum.Unfinished != n {
		t.Fatalf("due %d done %d unfinished %d", sum.Due, sum.Done, sum.Unfinished)
	}
	stopAt := cronAt(19, 7, 55, 0)
	if sum.End.After(stopAt.Add(time.Minute)) {
		t.Errorf("종료 %v 가 07:55 를 크게 넘음", sum.End)
	}
	log := readFileT(t, filepath.Join(dir, acctLogName))
	if sum.Unfinished > 0 && !strings.Contains(log, fmt.Sprintf("미완료 %d", sum.Unfinished)) {
		t.Errorf("미완료가 로그에 없음")
	}
	t.Logf("끝 %s, 완료 %d, 미완료 %d, 동시 %d~%d, 정상 외 %d", sum.End.Format("15:04:05"), sum.Done, sum.Unfinished, sum.JMin, sum.JMax, sum.Abnormal)
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	if strings.Contains(todo, acctResUnreach) {
		t.Error("todo 에 통신불가가 있음")
	}
}

func TestCronCancelKeepsDoneHosts(t *testing.T) {
	dir := t.TempDir()
	cancel := make(chan struct{})
	var n int64
	clk := newCronClock(cronAt(19, 0, 0, 0))
	probe := func(tg Target) []*acctHost {
		if atomic.AddInt64(&n, 1) == 7 {
			close(cancel)
		}
		clk.Advance(time.Second)
		return cronGroup(tg, acctResOK)
	}
	ts := cronTargets(20)
	sum, err := runAccountCron(cronRC(ts), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, MinJ: 1, MaxJ: 1, cancel: cancel})
	must(t, err)
	if sum.Done != 7 || sum.Unfinished != 13 || sum.Stop != cronStopSignal {
		t.Fatalf("done %d unfinished %d stop %q", sum.Done, sum.Unfinished, sum.Stop)
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	checked := 0
	for _, s := range st {
		if s.Checked == "2026-12-19" {
			checked++
		}
	}
	if checked != 7 {
		t.Errorf("저장된 완료분 %d (기대 7)", checked)
	}
	if log := readFileT(t, filepath.Join(dir, acctLogName)); !strings.Contains(log, "중단: 종료 신호") {
		t.Errorf("log:\n%s", log)
	}
}

// 실제 mockbmc 3대 (정상 / user2 없음 / user2 비밀번호 다름) 로 cron 확인: 계정 POST·PATCH·DELETE 0, 표준입력 그대로.
func TestCronNoWritesNoStdin(t *testing.T) {
	ok := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed(user2Pass, true)})
	miss := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("", false)})
	bad := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed("different", true)})
	rc := checkRCFor(t, 1, "", ok.URL(), miss.URL(), bad.URL())
	rc.Conf.User2 = user2Name
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)

	in := feedStdin(t, "y\ny\ny\n")
	oldIn := os.Stdin
	os.Stdin = in
	t.Cleanup(func() { os.Stdin = oldIn })

	dir := t.TempDir()
	sum, err := runAccountCron(rc, env, cronOpts{Dir: dir, cancel: make(chan struct{})})
	must(t, err)
	os.Stdin = oldIn
	if sum.Done != 3 || sum.Abnormal != 2 {
		t.Fatalf("done %d abnormal %d", sum.Done, sum.Abnormal)
	}
	for _, s := range []*mockbmc.Server{ok, miss, bad} {
		if w := s.Writes(); w != 0 {
			t.Errorf("mock 쓰기 요청 %d건", w)
		}
	}
	rest, err := io.ReadAll(in)
	must(t, err)
	if string(rest) != "y\ny\ny\n" {
		t.Errorf("표준입력을 읽음: 남은 %q", rest)
	}
	if rc.Conf.Timeout != cronTimeout || env.conf.Timeout != cronTimeout || env.conf.Retries != 1 {
		t.Errorf("cron 설정 timeout %v/%v retries %d", rc.Conf.Timeout, env.conf.Timeout, env.conf.Retries)
	}
	todo := readFileT(t, filepath.Join(dir, acctTodoName))
	if !strings.Contains(todo, "\t"+acctResNoU2+"\t") || !strings.Contains(todo, "\t"+acctResLogin+"\t") {
		t.Errorf("todo:\n%s", todo)
	}
	noSecretsUnder(t, dir, "")
}

func TestCronLockSecondExits(t *testing.T) {
	dir := t.TempDir()
	rel, ok, err := acctCronLock(dir)
	must(t, err)
	if !ok {
		t.Fatal("첫 잠금 실패")
	}
	if _, ok2, err := acctCronLock(dir); err != nil || ok2 {
		t.Fatalf("두 번째 잠금 ok=%v err=%v", ok2, err)
	}
	// 명령 경로: 잠금이 있으면 로그 한 줄 남기고 종료코드 0 (설정 파일을 읽기 전에 끝남)
	out, err := rtCapture(t, func() error {
		return cmdAccount([]string{"verify", "-cron", "-conf", filepath.Join(dir, "bios.conf")})
	})
	if err != nil {
		t.Fatalf("두 번째 cron 이 오류: %v", err)
	}
	log := readFileT(t, filepath.Join(dir, acctLogName))
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, "이미 실행 중 (PID "+strconv.Itoa(os.Getpid())+")") {
		t.Errorf("log %q out %q", log, out)
	}
	rel()
	if _, err := os.Stat(filepath.Join(dir, "state", acctLockFile)); !os.IsNotExist(err) {
		t.Error("release 뒤에도 잠금 파일이 남음")
	}
	rel2, ok3, err := acctCronLock(dir)
	must(t, err)
	if !ok3 {
		t.Fatal("해제 뒤 다시 잠그지 못함")
	}
	rel2()
}

func TestCronStaleLockReclaimed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state", acctLockFile)
	must(t, os.MkdirAll(filepath.Dir(p), 0o700))
	for _, c := range []struct {
		name, body string
		age        time.Duration
	}{
		{"죽은 PID", "999999999\n", 0},
		{"빈 파일(오래됨)", "", time.Minute},
		{"숫자 아님", "abc\n", time.Minute},
		{"24시간 넘음", strconv.Itoa(os.Getppid()) + "\n", 25 * time.Hour},
	} {
		must(t, os.WriteFile(p, []byte(c.body), 0o600))
		if c.age > 0 {
			old := time.Now().Add(-c.age)
			must(t, os.Chtimes(p, old, old))
		}
		rel, ok, err := acctCronLock(dir)
		if err != nil || !ok {
			t.Fatalf("%s: 회수 못 함 ok=%v err=%v", c.name, ok, err)
		}
		if got := cronLockPID(p); got != os.Getpid() {
			t.Errorf("%s: 잠금 PID %d", c.name, got)
		}
		rel()
	}
	// 살아 있는 다른 PID(부모) 의 새 잠금은 회수하지 않음
	must(t, os.WriteFile(p, []byte(strconv.Itoa(os.Getppid())+"\n"), 0o600))
	if _, ok, _ := acctCronLock(dir); ok {
		t.Error("살아 있는 PID 의 잠금을 회수함")
	}
	// 막 만든 빈 잠금(PID 쓰는 중)도 회수하지 않음
	must(t, os.WriteFile(p, nil, 0o600))
	if _, ok, _ := acctCronLock(dir); ok {
		t.Error("막 만든 빈 잠금을 회수함")
	}
}

func TestCronLogFormatAndLoad(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(8)
	sts := []string{acctResOK, acctResUnreach, acctResNoU1, acctResNoU2, acctResRole, acctResLogin, acctResUnknown}
	// node00007 은 이전 실행에서 user2없음 + 제안 중지, 오늘은 예정 아님 → todo 에 #muted 로 유지
	k7 := normalizeAcctKey(ts[7].Input)
	must(t, saveAcctState(acctStatePath(dir), map[string]*acctState{
		k7: {Host: k7, Checked: "2026-12-10", Result: acctResNoU2, Muted: true, FixFails: 2, IP: ts[7].IP},
	}))
	clk := newCronClock(cronAt(19, 0, 0, 1))
	probe := func(tg Target) []*acctHost {
		i, _ := strconv.Atoi(strings.TrimPrefix(tg.Input, "node"))
		clk.Advance(3 * time.Second)
		return cronGroup(tg, sts[i])
	}
	sum, err := runAccountCron(cronRC(ts), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	if sum.Due != 7 || sum.Abnormal != 6 {
		t.Fatalf("due %d abnormal %d", sum.Due, sum.Abnormal)
	}
	logp := filepath.Join(dir, acctLogName)
	log := readFileT(t, logp)
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(log, "\n"), "\n") {
		if !strings.HasPrefix(l, "    경고: rf.conf") { // 시험 rc 에는 rf.conf 가 없음 (TestCronNoFallbackWarnAndCronLineEnv)
			lines = append(lines, l)
		}
	}
	if !regexp.MustCompile(`^=== 2026-12-19 00:00:01 ~ \d\d:\d\d:\d\d  auth_info verify -cron  예정 7대 · 점검 7대 · 정상 1 · 정상 외 6 · 미완료 0$`).MatchString(lines[0]) {
		t.Errorf("요약줄 %q", lines[0])
	}
	if !regexp.MustCompile(`^    부하: CPU 평균 \d+\.\d% 최대 \d+\.\d% · 메모리 평균 \d+MB 최대 \d+MB · 동시 \d+~\d+$`).MatchString(lines[1]) {
		t.Errorf("부하줄 %q", lines[1])
	}
	if len(lines) != 2+6 {
		t.Errorf("정상 외 줄 수 %d\n%s", len(lines)-2, log)
	}
	hostLine := regexp.MustCompile(`^2026-12-19 \d\d:\d\d:\d\d  node\d{5}  10\.0\.0\.\d+  (\S+) +\S`)
	seen := map[string]bool{}
	for _, l := range lines[2:] {
		m := hostLine.FindStringSubmatch(l)
		if m == nil {
			t.Errorf("호스트 줄 형식 %q", l)
			continue
		}
		seen[m[1]] = true
	}
	for _, s := range sts[1:] {
		if !seen[s] {
			t.Errorf("로그에 상태 %s 없음", s)
		}
	}
	if strings.Contains(log, "node00000") {
		t.Error("정상 호스트가 로그에 나옴")
	}
	todop := filepath.Join(dir, acctTodoName)
	todo := readFileT(t, todop)
	if !strings.HasPrefix(todo, "# 조치 필요 (auth_info fix)\n") {
		t.Errorf("todo 머리줄:\n%s", todo)
	}
	for _, s := range []string{acctResNoU1, acctResNoU2, acctResRole, acctResLogin} {
		if !strings.Contains(todo, "\t"+s+"\t") {
			t.Errorf("todo 에 %s 없음", s)
		}
	}
	if strings.Contains(todo, acctResUnreach) || strings.Contains(todo, acctResUnknown) {
		t.Errorf("todo 에 통신불가·확인불가:\n%s", todo)
	}
	if !strings.Contains(todo, "#muted\t"+k7+"\t") {
		t.Errorf("muted 줄 없음:\n%s", todo)
	}
	for _, p := range []string{logp, todop, acctStatePath(dir)} {
		fi, err := os.Stat(p)
		must(t, err)
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s 권한 %v", p, fi.Mode().Perm())
		}
	}
	fi, err := os.Stat(filepath.Join(dir, "state"))
	must(t, err)
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("state 권한 %v", fi.Mode().Perm())
	}
	// 두 번째 실행: 통신불가만 다시 예정 (날짜를 안 넣었으므로), 로그는 이어 쓰기
	var n int64
	sum2, err := runAccountCron(cronRC(ts), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: okProbe(&n), cancel: make(chan struct{})})
	must(t, err)
	if sum2.Due != 1 || n != 1 {
		t.Errorf("두 번째 실행 예정 %d (기대 1, 통신불가만)", sum2.Due)
	}
	if c := strings.Count(readFileT(t, logp), "=== "); c != 2 {
		t.Errorf("로그 실행 블록 %d개", c)
	}
}

func TestCronLineOutput(t *testing.T) {
	dir := t.TempDir()
	out, err := rtCapture(t, func() error {
		return cmdAccount([]string{"verify", "-cron-line", "-conf", filepath.Join(dir, "bios.conf")})
	})
	must(t, err)
	want := "0 0 * * * cd " + dir + " && bash account_verify.sh -cron -conf " + filepath.Join(dir, "bios.conf") + " >/dev/null 2>&1\n"
	if out != want {
		t.Errorf("got %q\nwant %q", out, want)
	}
	if got := cronLineText("/opt/my tool", "", false, false); got != "0 0 * * * cd '/opt/my tool' && bash account_verify.sh -cron >/dev/null 2>&1" {
		t.Errorf("공백 경로 %q", got)
	}
	// -cron-line -user2 → 그 줄에도 -user2
	out, err = rtCapture(t, func() error {
		return cmdAccount([]string{"verify", "-cron-line", "-user2", "-conf", filepath.Join(dir, "bios.conf")})
	})
	must(t, err)
	if want := "0 0 * * * cd " + dir + " && bash account_verify.sh -cron -user2 -conf " + filepath.Join(dir, "bios.conf") + " >/dev/null 2>&1\n"; out != want {
		t.Errorf("-user2: got %q\nwant %q", out, want)
	}
	if err := cmdAccount([]string{"create", "-user2"}); err == nil {
		t.Error("create -user2 를 받아들임")
	}
	if err := cmdAccount([]string{"create", "-cron"}); err == nil {
		t.Error("create -cron 을 받아들임")
	}
}

func TestVerifyFromTodo(t *testing.T) {
	// 1) cron 이 쓴 todo 를 -from 으로 읽으면 첫 열 = 상태 키 (round-trip)
	dir := t.TempDir()
	ts := cronTargets(4)
	ts[1].Input = " Node00001 " // 대소문자·공백이 섞여도 같은 상태 키
	sts := []string{acctResOK, acctResNoU2, acctResUnreach, acctResRole}
	clk := newCronClock(cronAt(19, 0, 0, 1))
	probe := func(tg Target) []*acctHost {
		i, _ := strconv.Atoi(strings.TrimPrefix(normalizeAcctKey(tg.Input), "node"))
		return cronGroup(tg, sts[i])
	}
	_, err := runAccountCron(cronRC(ts), nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	todo := filepath.Join(dir, acctTodoName)
	got, err := readFromList(todo)
	must(t, err)
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	if strings.Join(got, ",") != "node00001,node00003" {
		t.Errorf("-from 대상 %v", got)
	}
	for _, h := range got {
		if s := st[normalizeAcctKey(h)]; s == nil || !acctTodoResult(s.Result) {
			t.Errorf("%s: 상태 행 %+v", h, s)
		}
	}

	// 2) 손으로 고친 todo (주석·빈 줄·#muted 줄도 읽음·중복) 를 account verify -from 으로: user.txt 없이 그 대상만
	s := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: verifySeed(user2Pass, true)})
	env := newRTEnv(t, 0, "")
	p2 := filepath.Join(env.dir, "pass2.enc")
	must(t, encryptFromReader(strings.NewReader(user2Pass), p2, filepath.Join(env.dir, "key.bin")))
	f, err := os.OpenFile(env.conf, os.O_APPEND|os.O_WRONLY, 0o600)
	must(t, err)
	_, err = fmt.Fprintf(f, "user2=%s\npass2_file=%s\nuser2_role=Operator\ninsecure=true\n", user2Name, p2)
	must(t, err)
	must(t, f.Close())
	host := strings.TrimPrefix(s.URL(), "https://")
	from := env.writeFile("todo.txt",
		"# 조치 필요 (auth_info fix)",
		"",
		"#muted\t"+host+"\t127.0.0.1\tuser2없음\t-", // 제안 중지 줄도 대상 (수동 조치 뒤 확인용)
		strings.ToUpper(host)+"\t127.0.0.1\tuser2없음\t-",
	)
	out, err := rtCapture(t, func() error {
		return cmdAccount([]string{"verify", "-user2", "-from", from, "-no-prompt", "-conf", env.conf, "-hosts", env.hosts,
			"-user", filepath.Join(env.dir, "no-user.txt")})
	})
	must(t, err)
	if !strings.Contains(out, "대상: 1대") || !strings.Contains(out, "모든 호스트에서 두 계정이 로그인됩니다") {
		t.Errorf("out:\n%s", out)
	}
	if _, err := readFromList(env.writeFile("empty.txt", "# only comment", "")); err == nil {
		t.Error("빈 -from 을 받아들임")
	}
}

func TestStateSevenColumnsRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", acctStateFile)
	m := map[string]*acctState{
		"a": {Host: "a", Checked: "2026-12-01", Result: acctResNoU2, IP: "10.0.0.1", Detail: "user2(ops1) 없음"},
		"b": {Host: "b", Result: acctResUnreach},
	}
	must(t, saveAcctState(p, m))
	got, err := loadAcctState(p)
	must(t, err)
	if a := got["a"]; a == nil || a.IP != "10.0.0.1" || a.Detail != "user2(ops1) 없음" {
		t.Errorf("a %+v", a)
	}
	if b := got["b"]; b == nil || b.IP != "" || b.Detail != "" {
		t.Errorf("b %+v", b)
	}
}

func authFailGroup(t Target) []*acctHost {
	g := cronGroup(t, acctResOK)
	g[0].Status, g[0].Source, g[0].Detail = StatusAuthFail, "", "HTTP 401"
	g[1].Status, g[1].Login, g[1].Detail = StatusAuthFail, "", "HTTP 401"
	return g
}

// 웜업 차단기: 처음 3대와 목록 뒤쪽 3대가 모두 1순위 AUTH_FAIL 이면 멈춘다 (공통 비밀번호 오류 — 시도는 최대 6대).
func TestCronAuthStopTrips(t *testing.T) {
	dir := t.TempDir()
	var n int64
	probe := func(tg Target) []*acctHost {
		atomic.AddInt64(&n, 1)
		return authFailGroup(tg)
	}
	rc := cronRC(cronTargets(20))
	rc.Conf.AuthFailStop = 3
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(rc, nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	if n != 6 || sum.Stop != cronStopAuth || sum.Done != 6 || sum.Unfinished != 14 {
		t.Fatalf("probe %d stop %q done %d unfinished %d", n, sum.Stop, sum.Done, sum.Unfinished)
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	// 차단에 걸린 6대는 로그인실패로 기록하고(다음 실행은 그다음 호스트로) 나머지는 건드리지 않는다
	if len(st) != 6 {
		t.Errorf("차단 시 상태 기록 %d행 (기대 6)", len(st))
	}
	for k, v := range st {
		if v.Result != acctResLogin || v.Checked != "2026-12-19" {
			t.Errorf("%s: %+v", k, v)
		}
	}
	if log := readFileT(t, filepath.Join(dir, acctLogName)); !strings.Contains(log, "중단: 처음 확인한 호스트가 모두 1순위 계정 인증 실패") {
		t.Errorf("log:\n%s", log)
	}
}

// 첫 호스트만 AUTH_FAIL 이고 다음이 로그인되면 계속하고, 실패한 호스트는 로그인실패로 기록한다.
func TestCronAuthStopFailThenOK(t *testing.T) {
	dir := t.TempDir()
	ts := cronTargets(6)
	probe := func(tg Target) []*acctHost {
		if tg.Input == ts[0].Input {
			return authFailGroup(tg)
		}
		return cronGroup(tg, acctResOK)
	}
	rc := cronRC(ts)
	rc.Conf.AuthFailStop = 3
	clk := newCronClock(cronAt(19, 0, 0, 1))
	sum, err := runAccountCron(rc, nil, cronOpts{Dir: dir, Now: clk.Now, Probe: probe, cancel: make(chan struct{})})
	must(t, err)
	if sum.Stop != "" || sum.Done != 6 || sum.Abnormal != 1 {
		t.Fatalf("stop %q done %d abnormal %d", sum.Stop, sum.Done, sum.Abnormal)
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	if s := st[normalizeAcctKey(ts[0].Input)]; s == nil || s.Result != acctResLogin || !strings.HasPrefix(s.Detail, "user1(") {
		t.Errorf("실패 호스트 상태 %+v", s)
	}
}

// 실제 mockbmc + rf.conf 2순위 계정(fallback)으로: user1 없음 / user1 비밀번호 다름 / 목록 못 읽음 — 쓰기 0.
func TestCronClassifyRealFallback(t *testing.T) {
	u2 := mockbmc.Account{UserName: user2Name, Password: user2Pass, RoleID: "Operator", Enabled: true}
	noU1 := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: []mockbmc.Account{u2}})
	badU1 := acctMock(t, "hpe-dl360gen10", &mockbmc.AccountOptions{Slots: []mockbmc.Account{
		{UserName: testUser, Password: "different", RoleID: "Administrator", Enabled: true}, u2}})
	noList := startMockTree(t, "hpe-dl360gen10", func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot = fbUser, fbPass, true
		o.Accounts = &mockbmc.AccountOptions{Slots: []mockbmc.Account{u2}}
		o.Fail = map[string]mockbmc.Fault{"GET /redfish/v1/AccountService/Accounts": {Status: 500}}
	})
	rc := checkRCFor(t, 1, "", noU1.URL(), badU1.URL(), noList.URL())
	rc.Conf.User2 = user2Name
	env := acctEnvFor(t, "hpe")
	twoSpecs(env, roleOperator)
	dir := t.TempDir()
	sum, err := runAccountCron(rc, env, cronOpts{Dir: dir, cancel: make(chan struct{})})
	must(t, err)
	if sum.Done != 3 {
		t.Fatalf("done %d", sum.Done)
	}
	st, err := loadAcctState(acctStatePath(dir))
	must(t, err)
	want := []struct {
		s          *mockbmc.Server
		res, dpref string
	}{
		{noU1, acctResNoU1, "user1("},
		{badU1, acctResLogin, "user1("},
		{noList, acctResUnknown, "user1("},
	}
	for i, w := range want {
		s := st[normalizeAcctKey(rc.Targets[i].Input)]
		if s == nil || s.Result != w.res || !strings.HasPrefix(s.Detail, w.dpref) {
			t.Errorf("%d: 기대 %s, 상태 %+v", i, w.res, s)
		}
		if n := w.s.Writes(); n != 0 {
			t.Errorf("%d: mock 쓰기 %d건", i, n)
		}
	}
	noSecretsUnder(t, dir, "")
}
