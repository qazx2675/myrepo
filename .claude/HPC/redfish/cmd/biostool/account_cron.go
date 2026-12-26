//go:build acctonly

package main

// account verify -cron: crontab 으로 매일 00:00 에 돌려 "점검 예정" 호스트만 읽기 전용으로 확인합니다.
//
//   - 대상: 상태 파일(state/account_check.tsv)에 없거나 마지막 확인 날짜가 30일 이상 지난 호스트 (dueTargets).
//   - 확인은 probeVerify(1순위 로그인 → 목록 → user2 로그인 1회) 하나뿐이고 BMC 쓰기·질문·표준입력 읽기가 없습니다.
//     기본은 user1 만 확인합니다 (-user2 일 때만 user2 목록·로그인 확인, User1Only).
//   - 시간창: 새 시작 마감 = WindowEnd-5분 (기본 07:55), 목표 종료 = WindowEnd-30분 (07:30).
//     마감은 "시작 시각 뒤에 오는 첫 WindowEnd" 기준입니다: 00:00~07:59 에 시작하면 그날 07:55,
//     08:00 이후 손으로 시작하면 다음 날 07:55 (07:55~07:59 에 시작하면 새로 시작하는 호스트 없음).
//   - 동시 수: 첫 1분은 MinJ, 그 뒤 매 1분 "남은 예정 × 실측 호스트당 초 ÷ 목표 종료까지 초" 를 [MinJ, MaxJ] 로 자름.
//     호스트당 초는 처리량으로 잼 (구간 초 × 동시 수 ÷ 구간 완료 수).
//   - 인증 차단(auth_fail_stop): 처음 N대를 한 대씩 확인해 모두 AUTH_FAIL 이면 멈춤 (공통 비밀번호 오류로 7만 대 잠금 방지).
//     먼저 이전에 정상이던 호스트(카나리)로 확인해 그 호스트가 되면 차단하지 않습니다. 카나리 없이 웜업이 차단되면
//     걸린 호스트는 로그인실패로 기록해 다음 실행이 같은 호스트에서 다시 멈추지 않게 합니다.
//   - 상태는 100대마다(최소 30초 간격)·종료 시(SIGINT/SIGTERM 포함) 임시파일+rename 으로 저장합니다.
//   - 결과: mgmt_account.log (실행 요약·부하·정상 외 호스트 줄, 이어 쓰기), mgmt_account_todo.txt (조치 필요, 매번 재작성).

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"biostool/internal/uitext"
	"biostool/internal/via"
)

const (
	acctLogName      = cronLogName
	acctTodoName     = "mgmt_account_todo.txt"
	acctStateFile    = "account_check.tsv"
	acctLockFile     = "account_cron.lock"
	cronTimeout      = 10 * time.Second
	cronRecalc       = 60 * time.Second
	cronSampleGap    = 5 * time.Second
	cronFlushEvery   = 100
	cronFlushGap     = 30 * time.Second // 중간 저장 사이 최소 간격 (실제 시간)
	cronStopBefore   = 5 * time.Minute  // WindowEnd 이만큼 전부터 새 호스트 시작 안 함
	cronTargetBefore = 30 * time.Minute // WindowEnd 이만큼 전까지 끝내는 것이 목표
	cronLockMaxAge   = 24 * time.Hour   // 이보다 오래된 잠금은 PID 와 무관하게 회수 (PID 재사용 대비)
	cronLockFresh    = 10 * time.Second // PID 가 아직 안 적힌 새 잠금은 이 시간 동안 회수하지 않음
)

// cron 결과 상태 (D5). recordAcctResult 의 "OK"·"통신불가" 와 같은 문자열입니다.
const (
	acctResOK      = "OK"
	acctResUnreach = "통신불가"
	acctResNoU1    = "user1없음"
	acctResNoU2    = "user2없음"
	acctResRole    = "권한다름"
	acctResLogin   = "로그인실패"
	acctResUnknown = "확인불가"
)

// 중단 사유 (cronSummary.Stop)
const (
	cronStopDeadline = "마감"
	cronStopSignal   = "신호"
	cronStopAuth     = "인증차단"
)

func acctStatePath(dir string) string { return filepath.Join(dir, "state", acctStateFile) }

// cronOpts 는 runAccountCron 의 설정입니다. Now·Probe 는 시험에서 바꿔 넣습니다.
type cronOpts struct {
	Dir        string                   // 툴 폴더 (로그·todo·state 위치)
	Hosts      string                   // hosts 파일 (실행 로그의 이름 찾기, "" 이면 실행 로그를 쓰지 않음)
	Now        func() time.Time         // 기본 time.Now
	WindowEnd  string                   // "08:00"; 새 시작 마감 = WindowEnd-5분, 목표 종료 = WindowEnd-30분
	MinJ, MaxJ int                      // 5, 30
	Probe      func(Target) []*acctHost // 기본 env.probeVerify
	FlushEvery int                      // 상태 저장 간격(대), 기본 100
	FlushGap   time.Duration            // 중간 저장 사이 최소 실제 시간, 기본 30초 (음수면 간격 없음 — 시험용)
	FromList   bool                     // -from 으로 대상을 받음 (todo 를 user.txt 기준으로 거르지 않음)
	CycleDays  int                      // 확인 주기(일), 기본 30
	Note       string                   // 둘째 칸을 태그로 읽은 값의 안내 (로그에만)
	Warns      []string                 // 준비 단계 경고 (rf.conf 권한·평문·서버별 계정 비밀번호 없음 등) — 로그에 "경고:" 로 남김
	// User1Only 는 -user2 없이 돌린 cron 입니다 (user1 만 확인). 시작할 때 상태 파일의 user2 관련 행(acctUser2State)을
	// 미확인으로 되돌려 이번 실행에서 user1 기준으로 다시 확인하고, todo 에도 남기지 않습니다 (resetUser2States).
	User1Only bool
	// NoRole 은 -role 없이 돌린 cron 입니다 (권한 비교 없음). 시작할 때 상태 파일의 권한다름 행을 미확인으로 되돌립니다 (resetScopeStates).
	NoRole bool

	cancel <-chan struct{} // 시험용 취소 (nil 이면 SIGINT/SIGTERM 을 받음)
	onJobs func(int)       // 시험용: 동시 수가 정해질 때마다 불림
}

// cronSummary 는 cron 1회 실행 요약입니다.
type cronSummary struct {
	Due, Done, Abnormal, Unfinished int
	CPUAvg, CPUPeak                 float64
	MemAvgMB, MemPeakMB             float64
	Start, End                      time.Time
	JMin, JMax                      int       // 실제로 쓴 동시 수 범위 (병렬 단계 기준)
	Deadline                        time.Time // 새 시작 마감
	Stop                            string    // "" | 마감 | 신호 | 인증차단
	Canary                          int       // 인증 확인에 쓴 이전 정상 호스트 수 (기록하지 않음)
	CanaryTrip                      bool      // 이전 정상 호스트(카나리)가 모두 1순위 인증 실패해 멈춤
	Spread                          bool      // 앞 N대가 AUTH_FAIL 이었지만 목록 뒤쪽 확인에서 접속되어 계속함
	TripHosts                       []string  // 웜업 차단에 걸린 호스트 (로그 안내용)
	NoFallback                      bool      // rf.conf(2순위 계정)를 읽지 못함 — user1없음과 비밀번호 다름을 가르지 못함
}

// cronCanaries 는 인증 확인용 호스트를 고릅니다: 지금 대상(ts) 중 오늘 예정이 아니고 상태 파일의 마지막 결과가 OK 인 호스트,
// 최근 확인 순으로 최대 n 대.
func cronCanaries(ts []Target, m map[string]*acctState, due []Target, n int) []Target {
	isDue := map[string]bool{}
	for _, t := range due {
		isDue[normalizeAcctKey(t.Input)] = true
	}
	type c struct {
		t       Target
		checked string
	}
	var cs []c
	seen := map[string]bool{}
	for _, t := range ts {
		k := normalizeAcctKey(t.Input)
		if k == "" || seen[k] || isDue[k] || t.Err != "" {
			continue
		}
		seen[k] = true
		if st := m[k]; st != nil && st.Result == acctResOK && st.Checked != "" {
			cs = append(cs, c{t, st.Checked})
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].checked > cs[j].checked })
	var out []Target
	for i := 0; i < len(cs) && i < n; i++ {
		out = append(out, cs[i].t)
	}
	return out
}

// classifyVerify 는 probeVerify 결과(호스트 1대의 [user1 칸, user2 칸])를 cron 상태 1개로 줄입니다.
func classifyVerify(g []*acctHost) string {
	s, _ := classifyVerifyDetail(g)
	return s
}

// classifyVerifyDetail 은 상태와 로그·todo 의 사유 칸을 돌려줍니다 (비밀번호 없음). 우선순위:
//
//	이름 해석 실패(NO_HOSTS_ENTRY 등)              → 확인불가
//	user1 칸 UNREACHABLE/TIMEOUT                  → 통신불가 (날짜를 넣지 않아 다음 날 재시도)
//	user1 칸 AUTH_FAIL (2순위도 안 되거나 없음)      → 로그인실패 ("user1 ..." 사유)
//	user1 칸 2순위로만 접속 + 목록에 user1 이름 있음 → 로그인실패 ("user1 ... 비밀번호 다름")
//	user1 칸 2순위로만 접속 + 이름 없음             → user1없음
//	user1 칸 그 밖(BMC_ERROR·UNSUPPORTED 등)        → 확인불가
//	user2 로그인 거부(LOGIN_FAIL)                   → 로그인실패 ("user2 ..." 사유, 권한이 달라도 로그인실패 우선)
//	user2 로그인 통신 오류(LOGIN_UNKNOWN)           → 통신불가
//	user2 권한 다름(NEED_ROLE_UPDATE, 로그인 OK)     → 권한다름
//	user2 목록에 없음                               → user2없음 (목록을 못 읽었으면 확인불가)
//	user2 있고 로그인 OK                            → OK
func classifyVerifyDetail(g []*acctHost) (string, string) {
	if len(g) == 0 || g[0] == nil {
		return acctResUnknown, "점검 결과 없음"
	}
	h := g[0]
	u1 := "user1(" + sanitizeDetail(h.User) + ")"
	if h.Target.Err != "" {
		return acctResUnknown, "이름 해석 실패 (" + h.Target.Err + ")"
	}
	switch h.Status {
	case StatusUnreachable, StatusTimeout:
		return acctResUnreach, h.Detail
	case StatusAuthFail:
		return acctResLogin, u1 + " 로그인 거부 (2순위 계정도 안 됨/없음): " + h.Detail
	case acctNeedCreate:
		if h.u1Listed && h.disabled {
			return acctResLogin, u1 + " " + acctDisabledText
		}
		if h.u1Listed {
			return acctResLogin, u1 + " 계정은 있으나 비밀번호 다름 — 2순위로만 접속"
		}
		if h.u1ListErr || (len(g) > 1 && g[1] != nil && g[1].Status == acctNeedCreate && g[1].Detail != "") {
			// 같은 세션에서 계정 목록을 읽지 못함 → user1 이 없는지 비밀번호가 다른지 모름
			return acctResUnknown, u1 + " 로그인 거부, 2순위로만 접속 — 계정 목록을 읽지 못해 user1 유무 모름"
		}
		if h.Detail == acctListPartial {
			return acctResUnknown, u1 + " 로그인 거부, 2순위로만 접속 — 계정 목록 일부를 읽지 못해 user1 유무 모름"
		}
		return acctResNoU1, u1 + " 없음 — 2순위(rf.conf)로만 접속"
	case acctPrimaryOK:
	default:
		return acctResUnknown, strings.TrimSpace(h.Status + " " + h.Detail)
	}
	if len(g) < 2 || g[1] == nil {
		return u1RoleResult(h)
	}
	u := g[1]
	u2 := "user2(" + sanitizeDetail(u.User) + ")"
	switch {
	case u.disabled && (u.Status == acctPresent || u.Status == acctNeedRoleUpdate):
		return acctResLogin, u2 + " " + acctDisabledText
	case u.Login == acctLoginFail:
		return acctResLogin, u2 + " 로그인 거부 (비밀번호 다름·잠금 등)"
	case u.Login == acctLoginUnknown:
		return acctResUnreach, u2 + " " + u.Detail
	case u.Status == acctNeedRoleUpdate:
		return acctResRole, u2 + " 권한 " + orDefault(sanitizeDetail(u.curRole), "?") + " → " + orDefault(sanitizeDetail(u.acctRole()), "?")
	case u.Status == acctNeedCreate && u.Detail == "":
		return acctResNoU2, u2 + " 없음"
	case u.Status == acctNeedCreate:
		return acctResUnknown, u2 + " " + u.Detail
	case u.Status == acctPresent && u.Login == acctLoginOK:
		return u1RoleResult(h)
	case u.Status == StatusUnreachable || u.Status == StatusTimeout:
		return acctResUnreach, u.Detail
	}
	return acctResUnknown, strings.TrimSpace(u2 + " " + u.Status + " " + u.Detail)
}

// u1RoleResult 는 user1(1순위 접속 OK)·user2 가 모두 정상일 때의 결과입니다: -role 로 user1 권한이 Administrator 계열이 아니면 권한다름.
func u1RoleResult(h *acctHost) (string, string) {
	if h.u1RoleErr != "" {
		return acctResUnknown, "user1(" + sanitizeDetail(h.User) + ") " + h.u1RoleErr
	}
	if h.u1RoleDiff {
		return acctResRole, "user1(" + sanitizeDetail(h.User) + ") 권한 " + orDefault(sanitizeDetail(h.curRole), "?") + " → " + roleAdministrator
	}
	return acctResOK, ""
}

// acctDisabledText 는 계정 목록에 있으나 Enabled=false 인 계정의 사유입니다 (fix 는 이 계정의 비밀번호를 바꾸지 않음).
const acctDisabledText = "계정 비활성(Enabled=false) — 비밀번호 재설정으로는 해결 안 됨, BMC 에서 활성화 필요"

// acctTodoResult 는 todo(조치 필요)에 넣는 상태입니다 (통신불가·확인불가는 log 에만).
func acctTodoResult(r string) bool {
	switch r {
	case acctResNoU1, acctResNoU2, acctResRole, acctResLogin:
		return true
	}
	return false
}

// acctUser2State 는 상태 행이 user2 때문에 정상 외인지 봅니다: user2없음·권한다름, 또는 사유가 "user2(" 로 시작하는 로그인실패.
func acctUser2State(st *acctState) bool {
	if st == nil {
		return false
	}
	switch st.Result {
	case acctResNoU2:
		return true
	case acctResRole:
		return !strings.HasPrefix(st.Detail, "user1(") // user1 권한다름(-role)은 user2 행이 아님
	case acctResLogin:
		return strings.HasPrefix(st.Detail, "user2(")
	}
	return false
}

// resetScopeStates 는 이번 실행이 조사하지 않는 항목의 행을 미확인으로 되돌립니다: user1Only 면 user2 관련 행(acctUser2State),
// noRole 이면 권한다름 행(user1·user2 모두). 옛 결과가 정상 외로 계속 남지 않고 이번 실행에서 다시 확인됩니다. 되돌린 행 수를 돌려줍니다.
func resetScopeStates(m map[string]*acctState, user1Only, noRole bool) int {
	n := 0
	for _, st := range m {
		if (user1Only && acctUser2State(st)) || (noRole && st != nil && st.Result == acctResRole) {
			st.Checked, st.Result, st.Detail, st.FixFails, st.Muted = "", "", "", 0, false
			n++
		}
	}
	return n
}

// resetUser2States 는 user2 관련 행(acctUser2State)을 미확인으로 되돌립니다 (Checked·Result·사유·FixFails·Muted 초기화, IP 는 유지).
// -user2 없이(user1 만) 돌릴 때 옛 user2 결과가 정상 외로 계속 남지 않게 하고, 그 호스트는 다음 확인에서 user1 기준으로 다시 봅니다.
// 되돌린 행 수를 돌려줍니다.
func resetUser2States(m map[string]*acctState) int { return resetScopeStates(m, true, false) }

// cronHardenConf 는 cron 모드 요청 설정입니다: 타임아웃 10초, 통신 오류 재시도 1회 (로그인 거부는 재시도 없음).
func cronHardenConf(c *Config) {
	if c == nil {
		return
	}
	c.Timeout = cronTimeout
	c.Retries = 1
}

// cronDeadline 은 새 시작 마감(시작 뒤 첫 WindowEnd 의 5분 전)입니다.
func cronDeadline(start time.Time, windowEnd string) (time.Time, error) {
	hh, mm, ok := parseHHMM(windowEnd)
	if !ok {
		return time.Time{}, fmt.Errorf("-window %q 형식 오류 (HH:MM, 예 08:00)", windowEnd)
	}
	end := time.Date(start.Year(), start.Month(), start.Day(), hh, mm, 0, 0, start.Location())
	if !start.Before(end) {
		end = end.AddDate(0, 0, 1)
	}
	return end.Add(-cronStopBefore), nil
}

func parseHHMM(s string) (int, int, bool) {
	p := strings.Split(strings.TrimSpace(s), ":")
	if len(p) != 2 {
		return 0, 0, false
	}
	h, e1 := strconv.Atoi(p[0])
	m, e2 := strconv.Atoi(p[1])
	if e1 != nil || e2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

// ---- 부하 측정 ----

type loadMeter struct {
	now             func() time.Time
	t0, last        time.Time
	cpu0, lastCPU   float64
	cpuPeak         float64
	memSum, memPeak float64
	memN            int
	cpuAvg          float64
	sampleFn        func() (float64, float64)
}

func newLoadMeter(now func() time.Time) *loadMeter {
	m := &loadMeter{now: now, sampleFn: sampleLoad}
	t := now()
	c, r := m.sampleFn()
	m.t0, m.last, m.cpu0, m.lastCPU = t, t, c, c
	m.addMem(r)
	return m
}

func (m *loadMeter) addMem(r float64) {
	m.memSum += r
	m.memN++
	if r > m.memPeak {
		m.memPeak = r
	}
}

// maybe 는 마지막 샘플에서 5초 이상 지났으면 샘플합니다.
func (m *loadMeter) maybe(t time.Time) {
	if t.Sub(m.last) >= cronSampleGap {
		m.sample(t)
	}
}

func (m *loadMeter) sample(t time.Time) {
	c, r := m.sampleFn()
	// CPU 시간은 클록 틱(보통 10ms) 단위라 1초보다 짧은 구간으로 나누면 수십~수백 % 로 튄다 (0초 실행 → 148.9% 같은 값).
	// 1초 미만 구간은 퍼센트를 계산하지 않고 다음 샘플로 넘긴다 (last 를 옮기지 않음).
	if dt := t.Sub(m.last).Seconds(); dt >= 1 {
		if pct := (c - m.lastCPU) / dt * 100; pct > m.cpuPeak {
			m.cpuPeak = pct
		}
		m.last, m.lastCPU = t, c
	}
	if dt := t.Sub(m.t0).Seconds(); dt >= 1 {
		m.cpuAvg = (c - m.cpu0) / dt * 100
	}
	m.addMem(r)
}

func (m *loadMeter) fill(s *cronSummary) {
	m.sample(m.now())
	if m.cpuPeak < m.cpuAvg {
		m.cpuPeak = m.cpuAvg
	}
	s.CPUAvg, s.CPUPeak = m.cpuAvg, m.cpuPeak
	if m.memN > 0 {
		s.MemAvgMB = m.memSum / float64(m.memN)
	}
	s.MemPeakMB = m.memPeak
}

// ---- 실행 ----

type cronExec struct {
	o         cronOpts
	deadline  time.Time
	statePath string
	m         map[string]*acctState
	seen      []Target // 이번에 확인한 서버 (실행 로그)

	mu       sync.Mutex
	cond     *sync.Cond
	inflight int
	limit    int
	done     int
	abnormal int
	lines    []string
	saveErr  error
	saveMu   sync.Mutex // 중간 저장끼리 차례 (마지막 저장은 워커가 모두 끝난 뒤)
	// 마지막 중간 저장 시점 (완료 수·실제 시각)
	flushedAt   int
	flushedWall time.Time
	jmin        int
	jmax        int
}

func (x *cronExec) probe(t Target) (g []*acctHost) {
	defer func() {
		if v := recover(); v != nil {
			h := newAcctHost(t, "verify")
			h.Status, h.Detail = "INTERNAL_ERROR", fmt.Sprint("내부 오류: ", v)
			g = []*acctHost{h}
		}
	}()
	return x.o.Probe(t)
}

// record 는 한 호스트 결과를 상태 맵·로그 줄에 넣고 FlushEvery 대마다 상태 파일을 저장합니다.
func (x *cronExec) record(t Target, g []*acctHost) {
	st, det := classifyVerifyDetail(g)
	now := x.o.Now()
	host := t.Hostname
	if host == "" {
		host = t.Input
	}
	key := normalizeAcctKey(t.Input)
	x.mu.Lock()
	defer x.mu.Unlock()
	prev := ""
	if p := x.m[key]; p != nil {
		prev = p.Checked
	}
	recordAcctResult(x.m, key, st, now)
	if x.o.Hosts != "" {
		x.seen = append(x.seen, t)
	}
	if t.Err != "" {
		// 이름 해석 실패(hosts 항목 없음 등)는 BMC 에 접속하지 않은 것이라 날짜를 넣지 않는다 (통신불가와 같음):
		// 새 서버를 user.txt 에 먼저 넣고 hosts 를 나중에 고쳐도 한 달을 기다리지 않고 다음 실행에서 확인.
		x.m[key].Checked = prev
	}
	setAcctInfo(x.m, key, t.IP, det)
	x.done++
	if st != acctResOK {
		x.abnormal++
		x.lines = append(x.lines, cronLogLine(now, host, t.IP, st, det))
	}
	// 중간 저장: FlushEvery 대마다, 단 실제 시간으로 cronFlushGap 이상 간격을 둔다. 7만 대 상태 파일(약 5MB)을
	// 100대마다 fsync 하며 다시 쓰면 밤새 수 GB 를 쓰고(빨리 끝나는 호스트가 많으면 CPU 100% 이상), 저장하는 동안
	// 잠금을 잡고 있어 다른 워커가 모두 멈췄다. 이제 사본을 떠서 잠금 밖에서 저장한다 (저장끼리는 saveMu 로 차례).
	if x.done-x.flushedAt >= x.o.FlushEvery && time.Since(x.flushedWall) >= x.o.FlushGap {
		x.flushedAt, x.flushedWall = x.done, time.Now()
		snap := make(map[string]*acctState, len(x.m))
		for k, v := range x.m {
			c := *v
			snap[k] = &c
		}
		x.mu.Unlock()
		x.saveMu.Lock()
		err := saveAcctState(x.statePath, snap)
		x.saveMu.Unlock()
		x.mu.Lock()
		if err != nil && x.saveErr == nil {
			x.saveErr = err
		}
	}
}

func (x *cronExec) stopReason(now time.Time) string {
	if x.o.cancel != nil && chanClosed(x.o.cancel) {
		return cronStopSignal
	}
	if !now.Before(x.deadline) {
		return cronStopDeadline
	}
	return ""
}

func (x *cronExec) setLimitLocked(j int) {
	if j < x.o.MinJ {
		j = x.o.MinJ
	}
	if j > x.o.MaxJ {
		j = x.o.MaxJ
	}
	x.limit = j
	if x.jmin == 0 || j < x.jmin {
		x.jmin = j
	}
	if j > x.jmax {
		x.jmax = j
	}
	x.cond.Broadcast()
	if x.o.onJobs != nil {
		x.o.onJobs(j)
	}
}

// recalc 는 지난 구간(last~now)의 처리량으로 동시 수를 다시 정합니다.
func (x *cronExec) recalc(now, last time.Time, doneBefore, remaining int, target time.Time) int {
	x.mu.Lock()
	defer x.mu.Unlock()
	doneWin := x.done - doneBefore
	need := x.limit * 2 // 구간 안에 끝난 호스트가 없으면 (모두 느림) 두 배로
	if doneWin > 0 {
		perHost := now.Sub(last).Seconds() * float64(x.limit) / float64(doneWin)
		left := target.Sub(now).Seconds()
		if left <= 0 {
			need = x.o.MaxJ
		} else {
			need = int(math.Ceil(float64(remaining) * perHost / left))
		}
	}
	x.setLimitLocked(need)
	return x.done
}

// runAccountCron 은 점검 예정 호스트를 시간창 안에서 읽기 전용으로 확인하고 상태·로그·todo 를 씁니다.
// 쓰기 경로(생성·재설정·권한 변경)는 부르지 않고 o.Probe(기본 env.probeVerify)만 부릅니다. 표준입력을 읽지 않습니다.
// 반환 오류: 시작 전 오류(시간창 형식·상태 파일 읽기)는 sum.End 가 비고 로그를 쓰지 않습니다 (호출자가 한 줄 남김).
// 실행 뒤 오류(상태·todo·로그 저장)는 로그를 쓴 뒤 돌려줍니다.
func runAccountCron(rc *runContext, env *acctEnv, o cronOpts) (cronSummary, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.WindowEnd == "" {
		o.WindowEnd = "08:00"
	}
	if o.MinJ <= 0 {
		o.MinJ = 5
	}
	if o.MaxJ <= 0 {
		o.MaxJ = 30
	}
	if c := fileCap(openFiles(), connPerHost); o.MaxJ > c { // 열린 파일 수 한도 (pace_files.go)
		noteFiles(o.MaxJ, c, connPerHost)
		o.MaxJ = c
		if o.MinJ > c {
			o.MinJ = c
		}
	}
	if o.MaxJ < o.MinJ {
		o.MaxJ = o.MinJ
	}
	if o.FlushEvery <= 0 {
		o.FlushEvery = cronFlushEvery
	}
	if o.FlushGap == 0 {
		o.FlushGap = cronFlushGap
	}
	if o.Probe == nil {
		if env == nil {
			return cronSummary{}, errors.New("내부 오류: 확인 함수 없음")
		}
		o.Probe = env.probeVerify
	}
	if rc != nil {
		cronHardenConf(rc.Conf)
	}
	if env != nil && (rc == nil || env.conf != rc.Conf) {
		cronHardenConf(env.conf)
	}
	start := o.Now()
	sum := cronSummary{Start: start}
	deadline, err := cronDeadline(start, o.WindowEnd)
	if err != nil {
		return sum, err
	}
	sum.Deadline = deadline
	target := deadline.Add(cronStopBefore - cronTargetBefore)
	x := &cronExec{o: o, deadline: deadline, statePath: acctStatePath(o.Dir)}
	x.cond = sync.NewCond(&x.mu)
	if x.m, err = loadAcctState(x.statePath); err != nil {
		return sum, fmt.Errorf("상태 파일 %s: %w", x.statePath, err)
	}
	if o.User1Only || o.NoRole {
		resetScopeStates(x.m, o.User1Only, o.NoRole) // 미확인 → 이번 실행의 점검 예정 맨 앞, todo 에서도 빠짐
	}

	if o.cancel == nil {
		cancel := make(chan struct{})
		sigc := make(chan os.Signal, 1)
		signal.Notify(sigc, os.Interrupt, syscall.SIGTERM)
		quit := make(chan struct{})
		defer func() {
			signal.Stop(sigc)
			close(quit)
		}()
		go func() {
			select {
			case <-sigc:
				close(cancel)
			case <-quit:
			}
		}()
		x.o.cancel = cancel
	}

	var ts []Target // Cisco XML 대상은 확인하지 않는다 (account verify 와 같음)
	authStop := 0
	if rc != nil {
		for _, t := range rc.Targets {
			if !t.XML {
				ts = append(ts, t)
			}
		}
		var dup, first []Target // 같은 서버를 다른 이름으로 다시 적은 것: 한 번만 확인한다
		ts, dup, first = splitDup(ts)
		dropDupStates(x.m, dup, first)
		if rc.Conf != nil {
			authStop = rc.Conf.AuthFailStop
		}
		sum.NoFallback = rc.Fallback == nil || (len(rc.Fallback.vendors()) == 0 && rc.Fallback.hostCount() == 0)
	}
	due := dueTargets(ts, x.m, start, o.CycleDays)
	sum.Due = len(due)
	meter := newLoadMeter(o.Now)

	next := 0
	// 카나리: 상태 파일에서 마지막 결과가 OK(1순위 계정으로 되던) 호스트를 authStop 대까지 골라 먼저 확인합니다 (기록하지 않음).
	// 평소 예정 호스트는 새로 추가한 호스트·통신불가·한 달 지난 호스트라, 새 랙처럼 계정이 아직 없는 호스트가 앞에 오면
	// 웜업이 그 호스트들로만 차단되어 밤마다 0대 처리로 멈춥니다. 공통 비밀번호가 틀렸는지는 "되던 호스트" 로 판단해야 합니다.
	//   - 카나리 중 1순위 계정으로 접속되는 호스트가 있으면 비밀번호는 맞음 → 예정 호스트 웜업 차단을 하지 않습니다.
	//   - 카나리가 모두 1순위 인증 실패면 공통 비밀번호 오류로 보고 멈춥니다 (예정 호스트는 건드리지 않음).
	//   - 카나리가 없거나(첫 실행) 통신불가뿐이면 예전처럼 예정 호스트로 웜업합니다.
	if authStop > 0 && len(due) > 0 {
		canaries := cronCanaries(ts, x.m, due, authStop)
		ok, fails, answered := 0, 0, 0
		for _, ct := range canaries {
			if r := x.stopReason(o.Now()); r != "" {
				sum.Stop = r
				break
			}
			g := x.probe(ct)
			sum.Canary++
			if len(g) == 0 || g[0] == nil {
				continue
			}
			switch h := g[0]; {
			case h.Status == acctPrimaryOK:
				ok++
				answered++
			case h.Status == StatusAuthFail || h.Status == acctNeedCreate:
				fails++
				answered++
			}
			if ok > 0 {
				break
			}
		}
		switch {
		case sum.Stop != "":
		case ok > 0:
			authStop = 0
		case answered > 0 && fails == answered && answered == len(canaries):
			sum.Stop = cronStopAuth
			sum.CanaryTrip = true
		}
	}
	// 웜업: 처음 authStop 대(접속한 호스트 기준)를 한 대씩. 모두 AUTH_FAIL 이면 멈춘다.
	if sum.Stop == "" && authStop > 0 && len(due) > 0 {
		type res struct {
			t Target
			g []*acctHost
		}
		var warm []res
		// round 는 due[next:] 에서 한 대씩 확인합니다: 접속(1순위·2순위) 되면 멈추고, 아니면 authStop 대(접속 시도 기준)까지.
		round := func() (fails int, loggedIn bool) {
			attempts := 0
			for next < len(due) && !loggedIn && attempts < authStop {
				if r := x.stopReason(o.Now()); r != "" {
					sum.Stop = r
					break
				}
				g := x.probe(due[next])
				warm = append(warm, res{due[next], g})
				next++
				var h *acctHost
				if len(g) > 0 {
					h = g[0]
				}
				switch {
				case h == nil:
					attempts++
				case h.Status == StatusAuthFail:
					fails++
					attempts++
				case h.Target.Err != "":
				case h.Source != "":
					loggedIn = true
					attempts++
				default:
					attempts++
				}
				meter.maybe(o.Now())
			}
			return fails, loggedIn
		}
		fails, loggedIn := round()
		// 앞 N대가 모두 AUTH_FAIL 인데 비교할 이전 정상 호스트(카나리)가 없으면(첫 실행 등) 목록 뒤쪽에서 고르게 N대를 더 확인합니다.
		// 새 랙(계정 없음·관리자 비밀번호 다름)이 목록 앞에 수십 대 몰려 있으면 밤마다 N대씩만 기록되고 멈추기 때문입니다.
		// 뒤쪽 호스트 중 하나라도 접속되면 공통 계정은 맞는 것이므로 계속하고, 모두 AUTH_FAIL 이면 멈춥니다 (시도는 최대 2N대).
		if sum.Stop == "" && !loggedIn && fails >= authStop && sum.Canary == 0 && next < len(due) {
			rest := len(due) - next
			k := authStop
			if k > rest {
				k = rest
			}
			for i := 0; i < k; i++ {
				j := next + i + (rest-i)*(i+1)/(k+1) // 남은 구간을 k+1 등분한 지점 (앞으로 당긴 자리는 피함)
				if j >= len(due) {
					j = len(due) - 1
				}
				if j > next+i {
					due[next+i], due[j] = due[j], due[next+i]
				}
			}
			f2, l2 := round()
			fails += f2
			if l2 {
				loggedIn = true
				sum.Spread = true
			}
		}
		tripped := !loggedIn && fails >= authStop
		for _, w := range warm {
			if tripped && len(w.g) > 0 && w.g[0].Status == StatusAuthFail {
				h := w.t.Hostname
				if h == "" {
					h = w.t.Input
				}
				sum.TripHosts = append(sum.TripHosts, h)
				// 기록한다(로그인실패, 오늘 날짜): 기록하지 않으면 다음 밤에도 같은 호스트가 맨 앞에 와서 다시 차단되고,
				// 이전 정상 호스트(카나리)도 생기지 않아 첫 실행부터 매일 0대 처리로 멈춘다 (목록 맨 앞이 계정 없는 새 서버일 때).
				// 공통 비밀번호가 정말 틀렸어도 밤마다 새 호스트 N대에 1회씩만 시도하므로 잠금 위험은 없다.
			}
			x.record(w.t, w.g)
		}
		if tripped {
			sum.Stop = cronStopAuth
		}
	}

	if sum.Stop == "" && next < len(due) {
		x.mu.Lock()
		x.setLimitLocked(o.MinJ)
		x.mu.Unlock()
		idx := make(chan int)
		var wg sync.WaitGroup
		for w := 0; w < o.MaxJ; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range idx {
					x.record(due[i], x.probe(due[i]))
					x.mu.Lock()
					x.inflight--
					x.cond.Broadcast()
					x.mu.Unlock()
				}
			}()
		}
		lastRecalc := o.Now()
		x.mu.Lock()
		doneAt := x.done
		x.mu.Unlock()
		for ; next < len(due); next++ {
			now := o.Now()
			if r := x.stopReason(now); r != "" {
				sum.Stop = r
				break
			}
			if now.Sub(lastRecalc) >= cronRecalc {
				doneAt = x.recalc(now, lastRecalc, doneAt, len(due)-next, target)
				lastRecalc = now
			}
			meter.maybe(now)
			x.mu.Lock()
			for x.inflight >= x.limit {
				x.cond.Wait()
			}
			x.inflight++
			x.mu.Unlock()
			if r := x.stopReason(o.Now()); r != "" { // 자리를 기다리는 사이 마감·신호
				x.mu.Lock()
				x.inflight--
				x.mu.Unlock()
				sum.Stop = r
				break
			}
			idx <- next
		}
		close(idx)
		wg.Wait()
	}

	x.mu.Lock()
	sum.Done, sum.Abnormal = x.done, x.abnormal
	if len(x.seen) > 0 {
		addHistory(o.Dir, o.Hosts, x.seen, sum.Start)
	}
	sum.JMin, sum.JMax = x.jmin, x.jmax
	lines := x.lines
	serr := x.saveErr
	x.mu.Unlock()
	sum.Unfinished = sum.Due - sum.Done
	meter.fill(&sum)
	sum.End = o.Now()

	var errs []string
	if serr != nil {
		errs = append(errs, "상태 저장(중간): "+serr.Error())
	}
	if err := saveAcctState(x.statePath, x.m); err != nil {
		errs = append(errs, "상태 저장: "+err.Error())
	}
	// todo 에 쓸 호스트: 평소에는 지금 user.txt 의 호스트. -from 실행은 대상이 todo 파일이라 user.txt 를 모르므로
	// 지금 todo·보류 파일에 있던 호스트 + 이번 대상만 (user.txt 에서 빠져 todo 에 없던 호스트를 되살리지 않음).
	listed := map[string]bool{}
	if o.FromList {
		listed = todoListedKeys(o.Dir)
	}
	for _, t := range ts {
		listed[normalizeAcctKey(t.Input)] = true
	}
	if _, err := writeAcctTodo(o.Dir, x.m, listed); err != nil {
		errs = append(errs, "todo 저장: "+err.Error())
	}
	if w := fileNoteBrief(); w != "" {
		o.Warns = append(append([]string(nil), o.Warns...), w)
	}
	block := cronLogBlock(sum, lines, append(append(append([]string(nil), o.Warns...), noteList(o.Note)...), errs...)) // 경고는 로그에만 (종료코드는 오류만)
	if err := appendCronLog(o.Dir, block); err != nil {
		errs = append(errs, "로그 저장: "+err.Error())
	}
	if len(errs) > 0 {
		return sum, errors.New(strings.Join(errs, "; "))
	}
	return sum, nil
}

// ---- 로그·todo ----

const cronTimeLayout = "2006-01-02 15:04:05"

// dispWidth 는 터미널 표시 폭입니다 (한글 등 넓은 글자는 2칸).
func dispWidth(s string) int {
	w := 0
	for _, r := range s {
		if r >= 0x1100 && (r <= 0x115f || (r >= 0x2e80 && r <= 0xa4cf) || (r >= 0xac00 && r <= 0xd7a3) || (r >= 0xf900 && r <= 0xfaff) || (r >= 0xff00 && r <= 0xff60)) {
			w += 2
		} else {
			w++
		}
	}
	return w
}

// cronLogLine 은 정상 외 호스트 한 줄입니다: 시각 호스트 IP 상태(12칸 맞춤) 사유.
func cronLogLine(t time.Time, host, ip, st, det string) string {
	pad := 12 - dispWidth(st)
	if pad < 2 {
		pad = 2
	}
	return fmt.Sprintf("%s  %s  %s  %s%s%s\n", t.Format(cronTimeLayout), acctDash(sanitizeDetail(host)), acctDash(ip), st,
		strings.Repeat(" ", pad), acctDash(uitext.Net(sanitizeDetail(det))))
}

func noteList(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

func cronLogBlock(s cronSummary, lines []string, errs []string) string {
	var b strings.Builder
	end := s.End.Format("15:04:05")
	if s.End.Format("2006-01-02") != s.Start.Format("2006-01-02") {
		end = s.End.Format(cronTimeLayout)
	}
	fmt.Fprintf(&b, "=== %s ~ %s  auth_info verify -cron  예정 %d대 · 점검 %d대 · 정상 %d · 정상 외 %d · 미완료 %d\n",
		s.Start.Format(cronTimeLayout), end, s.Due, s.Done, s.Done-s.Abnormal, s.Abnormal, s.Unfinished)
	jmin, jmax := s.JMin, s.JMax
	if jmax == 0 && s.Done > 0 { // 모두 웜업(한 대씩)에서 끝남
		jmin, jmax = 1, 1
	}
	fmt.Fprintf(&b, "    부하: CPU 평균 %.1f%% 최대 %.1f%% · 메모리 평균 %.0fMB 최대 %.0fMB · 동시 %d~%d\n",
		s.CPUAvg, s.CPUPeak, s.MemAvgMB, s.MemPeakMB, jmin, jmax)
	switch s.Stop {
	case cronStopDeadline:
		fmt.Fprintf(&b, "    중단: %s 이후 새 호스트를 시작하지 않음 — 미완료 %d대는 다음 실행에서 먼저 점검\n", s.Deadline.Format("15:04"), s.Unfinished)
	case cronStopSignal:
		fmt.Fprintf(&b, "    중단: 종료 신호(SIGINT/SIGTERM) — 진행 중 호스트만 마치고 저장, 미완료 %d대는 다음 실행에서 점검\n", s.Unfinished)
	case cronStopAuth:
		if s.CanaryTrip {
			fmt.Fprintf(&b, "    중단: 이전에 정상이던 호스트 %d대도 모두 1순위 계정 인증 실패(auth_fail_stop) — bios.conf user / pass.enc 확인, 미완료 %d대\n", s.Canary, s.Unfinished)
		} else {
			fmt.Fprintf(&b, "    중단: 처음 확인한 호스트가 모두 1순위 계정 인증 실패(auth_fail_stop) — bios.conf user / pass.enc 확인, 미완료 %d대\n", s.Unfinished)
			if len(s.TripHosts) > 0 {
				fmt.Fprintf(&b, "    차단에 걸린 호스트: %s — 로그인실패로 기록, 다음 실행은 그다음 호스트로 확인 (새 서버라면 auth_info fix, 공통 비밀번호가 틀렸다면 고친 뒤 auth_info fix)\n", sanitizeDetail(strings.Join(s.TripHosts, ", ")))
			}
		}
	}
	if s.NoFallback {
		fmt.Fprintf(&b, "    경고: rf.conf(2순위 계정)를 읽지 못함 — user1 없음과 user1 비밀번호 다름을 가르지 못하고 '로그인실패' 로 기록됩니다 (crontab 줄에 RF_TOOL_CONF 확인)\n")
	}
	for _, e := range errs {
		if strings.HasPrefix(e, rfNotePrefix) || strings.HasPrefix(e, "태그로 읽음: ") || strings.HasPrefix(e, "로그 정리: ") {
			fmt.Fprintf(&b, "    %s\n", sanitizeDetail(e))
			continue
		}
		fmt.Fprintf(&b, "    경고: %s\n", sanitizeDetail(e))
	}
	for _, l := range lines {
		b.WriteString(l)
	}
	return b.String()
}

// appendCronLog 는 mgmt_account.log 에 이어 씁니다 (없으면 0600 으로 만듦).
func appendCronLog(dir, text string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	splitCronLog(dir, text)
	f, err := os.OpenFile(filepath.Join(dir, acctLogName), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// cronNoteLine 은 실행 요약 대신 남기는 한 줄입니다 (잠금으로 건너뜀·설정 오류 등).
func cronNoteLine(t time.Time, msg string) string {
	ls := strings.Split(msg, "\n") // rf.conf 목록처럼 여러 줄이면 줄마다
	out := fmt.Sprintf("=== %s  %s\n", t.Format(cronTimeLayout), sanitizeDetail(ls[0]))
	for _, l := range ls[1:] {
		out += "    " + sanitizeDetail(strings.TrimSpace(l)) + "\n"
	}
	return out
}

// writeAcctTodo 는 상태 파일 기준으로 mgmt_account_todo.txt 를 다시 씁니다 (0600, 임시파일+rename).
// 조치가 필요한 상태(user1없음·user2없음·권한다름·로그인실패)만, 제안 중지(Muted) 호스트는 "#muted" 주석 줄.
// listed 가 nil 이 아니면 그 키(cron: 지금 user.txt 의 호스트, fix: 지금 todo·보류 파일에 있던 호스트)만 씁니다 —
// user.txt 에서 뺀 호스트는 상태 파일에 행이 남아도(D10) todo·조치 대상에 다시 나오지 않습니다.
// 첫 열은 상태 키(정규화한 user.txt 입력)라 -from 으로 다시 읽으면 같은 호스트·같은 상태 행이 됩니다.
func writeAcctTodo(dir string, m map[string]*acctState, listed map[string]bool) (string, error) {
	keys := make([]string, 0, len(m))
	for k, st := range m {
		if st != nil && acctTodoResult(st.Result) && (listed == nil || listed[k]) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# 조치 필요 (auth_info fix)\n")
	b.WriteString("# host\tip\t상태\tdetail   (#muted 줄 = 제안 중지, 조치 대상 아님)\n")
	for _, k := range keys {
		st := m[k]
		line := acctClean(k) + "\t" + acctDash(st.IP) + "\t" + st.Result + "\t" + acctDash(st.Detail) + "\n"
		if st.Muted {
			line = mutedPrefix + "\t" + line
		}
		b.WriteString(line)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dir, acctTodoName)
	return p, writeFileAtomic(p, []byte(b.String()), 0o600)
}

// todoListedKeys 는 지금 todo(#muted 줄 포함)·보류 파일에 있는 호스트 키입니다 (fix·verify -from 이 todo 를 다시 쓸 때
// 이 밖의 호스트 — user.txt 에서 빠져 cron 이 todo 에 넣지 않은 호스트 — 를 되살리지 않기 위함).
func todoListedKeys(dir string) map[string]bool {
	out := map[string]bool{}
	for _, name := range []string{acctTodoName, acctHoldName} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		for _, raw := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
			line := strings.TrimSpace(raw)
			line = strings.TrimSpace(strings.TrimPrefix(line, mutedPrefix))
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if f := strings.Fields(line); len(f) > 0 {
				out[normalizeAcctKey(f[0])] = true
			}
		}
	}
	return out
}

// mutedPrefix 는 todo 에서 제안 중지 호스트 줄 앞에 붙는 표시입니다.
const mutedPrefix = "#muted"

// readFromList 는 -from 파일(todo·보류 로그 등)의 첫 열을 대상으로 읽습니다.
// "#" 로 시작하는 줄(#muted 포함)·빈 줄은 건너뛰고, 같은 호스트(대소문자·공백 무시)는 한 번만.
func readFromList(path string) ([]string, error) {
	fl, err := readFromListOpt(path, true)
	return fl.Hosts, err
}

// fromList 는 -from 파일을 읽은 결과입니다.
type fromList struct {
	Hosts []string
	Muted int // withMuted=false 일 때 뺀 #muted 줄 수
	// AdminFail 은 기록된 상태가 "rf.conf 관리자(2순위)로도 로그인 안 됨" 인 호스트입니다 (키 normalizeAcctKey,
	// 같은 호스트가 여러 줄이면 마지막 줄 기준). 계정 생성은 이 호스트를 뒤로 미루고 차단기에 세지 않습니다.
	AdminFail map[string]bool
}

// readFromListOpt 는 readFromList 이고, withMuted 가 false 면 #muted 줄(제안 중지)을 빼고 그 수를 Muted 로 돌려줍니다
// (account create -from: 제안 중지한 호스트에는 계정을 만들지 않음).
func readFromListOpt(path string, withMuted bool) (fl fromList, err error) {
	var out []string
	muted := 0
	fl.AdminFail = map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fl, fmt.Errorf("-from %s 이(가) 없습니다", path)
		}
		return fl, fmt.Errorf("-from %s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, raw := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		// mgmt_account.log 형식도 받는다: "=== …" 요약 줄과 들여 쓴 줄(부하·중단·경고)은 건너뛰고,
		// "YYYY-MM-DD HH:MM:SS  호스트  IP  상태  사유" 줄은 셋째 열(호스트)을 쓴다.
		if strings.HasPrefix(raw, "===") || strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t") {
			continue
		}
		line := strings.TrimSpace(raw)
		// "#muted<TAB>호스트 …" 줄(제안 중지)도 대상으로 읽는다: 수동 조치 뒤 안내대로
		// auth_info verify -from mgmt_account_todo.txt 로 확인할 수 있어야 한다.
		if strings.HasPrefix(line, mutedPrefix+"\t") || strings.HasPrefix(line, mutedPrefix+" ") {
			if !withMuted {
				muted++
				continue
			}
			line = strings.TrimSpace(line[len(mutedPrefix):])
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) >= 3 && isLogDate(f[0]) && isLogClock(f[1]) {
			f = f[2:]
		}
		if len(f) == 0 || !utf8.ValidString(f[0]) || f[0] == "-" {
			continue
		}
		k := normalizeAcctKey(f[0])
		// todo·로그 줄: 호스트 IP 상태 사유… — 상태가 로그인실패이고 사유에 2순위도 안 됨이 있으면 관리자로도 안 되는 서버
		fl.AdminFail[k] = len(f) >= 4 && f[2] == acctResLogin && strings.Contains(strings.Join(f[3:], " "), "2순위 계정도")
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, f[0])
	}
	fl.Hosts, fl.Muted = out, muted
	if len(out) == 0 {
		if muted > 0 {
			return fl, fmt.Errorf("-from %s 에 대상이 없습니다 (제안 중지 #muted %d줄은 제외)", path, muted)
		}
		return fl, fmt.Errorf("-from %s 에 대상이 없습니다", path)
	}
	return fl, nil
}

// isLogDate·isLogClock 은 mgmt_account.log 줄 앞의 날짜(2006-01-02)·시각(15:04:05) 열인지 봅니다.
func isLogDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func isLogClock(s string) bool {
	_, err := time.Parse("15:04:05", s)
	return err == nil
}

// ---- 잠금 ----

// acctCronLock 은 dir/state/account_cron.lock 을 O_EXCL 로 만들어 PID 를 적습니다.
// 이미 있으면: PID 가 비었거나(10초 이상 지난 경우)·숫자가 아니거나·그 프로세스가 없거나·24시간 넘은 잠금은 회수하고,
// 아니면 ok=false (다른 cron 이 실행 중). release 는 자기 PID 가 적힌 잠금만 지웁니다.
func acctCronLock(dir string) (release func(), ok bool, err error) {
	sd := filepath.Join(dir, "state")
	if err := os.MkdirAll(sd, 0o700); err != nil {
		return nil, false, err
	}
	p := filepath.Join(sd, acctLockFile)
	me := strconv.Itoa(os.Getpid())
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, werr := f.WriteString(me + "\n")
			cerr := f.Close()
			if werr != nil || cerr != nil {
				os.Remove(p)
				if werr == nil {
					werr = cerr
				}
				return nil, false, werr
			}
			return func() {
				if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) == me {
					os.Remove(p)
				}
			}, true, nil
		}
		if !os.IsExist(err) {
			return nil, false, err
		}
		if !cronLockStale(p) {
			return nil, false, nil
		}
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return nil, false, err
		}
	}
	return nil, false, nil
}

func cronLockStale(p string) bool {
	fi, err := os.Stat(p)
	if err != nil {
		return os.IsNotExist(err)
	}
	age := time.Since(fi.ModTime())
	if age > cronLockMaxAge {
		return true
	}
	pid := cronLockPID(p)
	if pid == 0 {
		return age > cronLockFresh // 막 만들어져 PID 를 쓰는 중일 수 있음
	}
	return !pidAlive(pid)
}

// cronLockPID 는 잠금 파일의 PID (없거나 숫자가 아니면 0) 입니다.
func cronLockPID(p string) int {
	b, err := os.ReadFile(p)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// cronLineText 는 crontab 에 넣을 줄입니다 (매일 00:00, 툴 폴더로 이동해 래퍼 실행, 출력은 버림 — 결과는 mgmt_account.log).
// rfConf 가 기본 위치(/etc/rf_tool/rf.conf)가 아니면(-rf-conf·RF_TOOL_CONF 로 바꿨으면) 그 절대 경로를 RF_TOOL_CONF 로 넣습니다:
// cron 은 로그인 셸 환경변수를 받지 않으므로, 넣지 않으면 cron 실행만 rf.conf 없이 돌아 user1 없음·비밀번호 다름을 가르지 못합니다.
// withUser2 면 user2 도 확인하도록 -user2 를, withRole 이면 권한도 비교하도록 -role 을 붙입니다 (기본은 user1 계정 유무·로그인만).
func cronLineText(dir, rfConf string, withUser2, withRole bool, extra ...string) string {
	env := ""
	if rfConf != "" && rfConf != defaultRFConf {
		if a, err := filepath.Abs(rfConf); err == nil {
			rfConf = a
		}
		env = envRFConf + "=" + shQuote(rfConf) + " "
	}
	opt := "-cron"
	if withUser2 {
		opt += " -user2"
	}
	if withRole {
		opt += " -role"
	}
	if j := via.Name(); j != "" {
		opt += " -J " + shQuote(j)
	}
	for _, a := range extra {
		opt += " " + shQuote(a)
	}
	return "0 0 * * * cd " + shQuote(dir) + " && " + env + "bash account_verify.sh " + opt + " >/dev/null 2>&1"
}

// cronTargetOpts 는 -cron-line 에 직접 준 대상·설정 옵션을 crontab 줄에도 넣을 인자로 돌려줍니다. 빼면 cron 만 기본
// user.txt·bios.conf·/etc/hosts 로 돌아 확인한 것과 다른 서버를 점검합니다. 파일 경로는 절대경로로 바꿉니다.
func cronTargetOpts(fs *flag.FlagSet) []string {
	var out []string
	fs.Visit(func(f *flag.Flag) {
		v := f.Value.String()
		switch f.Name {
		case "conf", "user", "hosts", "from":
			if a, err := filepath.Abs(v); err == nil {
				v = a
			}
		case "window":
		default:
			return
		}
		out = append(out, "-"+f.Name, v)
	})
	return out
}

// shQuote 는 sh 에 그대로 넘길 수 있게 필요할 때만 작은따옴표로 감쌉니다.
func shQuote(s string) string {
	safe := s != ""
	for _, r := range s {
		if !(r == '/' || r == '.' || r == '_' || r == '-' || r == '+' || r == ':' || r == ',' || r == '@' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r > 0x7f) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
