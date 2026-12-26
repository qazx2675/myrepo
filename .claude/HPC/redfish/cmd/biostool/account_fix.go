//go:build acctonly

package main

// account fix: cron 이 남긴 mgmt_account_todo.txt(조치 필요)와 mgmt_account_hold.txt(보류된 user1 비밀번호 조치)를 읽어
// 케이스별로 조치합니다 (auth_info fix / account_fix_crontab.sh 가 부름).
//
//   - 대상: 두 파일의 첫 열 (# 줄·빈 줄·읽을 수 없는 줄은 건너뜀, user.txt 에 없는 호스트도 허용).
//     이름을 해석하지 못하고 둘째 열에 IP 가 있으면 그 IP 로 접속합니다. 상태 파일에서 제안 중지(Muted)한 호스트는 뺍니다.
//   - 먼저 지금 상태를 읽기 전용으로 다시 확인(probeVerify)하고 케이스로 나눕니다:
//     1 user1 없음 → user1+user2 생성 (rf.conf 벤더 관리자, rf.conf 도 거부되면 관리자 직접 입력 manualCreate)
//     2 user2 없음·권한 다름 → user1 세션으로 user2 생성/권한 변경
//     3 user2 로그인 실패 → user1 세션으로 user2 비밀번호를 pass2.enc 값으로 (resetUser2Pass)
//     4 user1 로그인 실패(계정은 있음) → rf.conf 벤더 관리자로 user1 비밀번호를 pass.enc 값으로 (resetUser1Pass) — 따로 묻고 기본 N,
//     N 이면 mgmt_account_hold.txt 에 남김
//     5 통신불가 → 조치 없음 (결과표에만)
//     기본은 user1 만 다시 확인하므로 케이스 2·3 이 없고 케이스 1 은 user1 만 만듭니다. -user2 를 주면 위 1~5 그대로입니다.
//   - 1~3 은 목록을 보여 주고 한 번 [y/N], 4 는 따로 [y/N]. -y 면 묻지 않고 모두 진행합니다. -no-prompt 는 목록만, -dry-run 은 계획만.
//     user1 비밀번호 오입력이 의심되면(fixPassSuspect) y 대신 서버 수를 받고, -y 여도 user1 을 만들거나 바꾸지 않습니다.
//   - 조치가 성공했다고 나온 호스트는 다시 읽기 전용 확인을 해 OK 일 때만 성공으로 칩니다
//     (예: user1 을 만들었지만 user2 비밀번호가 여전히 다르면 실패로 남겨 cron 이 한 달 동안 놓치지 않게).
//   - 결과: 상태 파일(성공 = Checked 오늘·OK·FixFails 0, 시도했으나 실패 = FixFails+1), todo 재작성(성공 호스트 빠짐),
//     보류 파일 갱신(성공 호스트 빠짐, 남은 것이 없으면 지움), account_fix_<일시>.tsv (0600), 케이스별 결과표.
//   - 재실행(runAccountFixLoop): 실패 0 이면 다시 묻지 않고 끝, 실패 ≥1 이면 "실패 N대만 다시 조치할까요? [y/N]" → y 면 실패 대상만 반복
//     (-y 는 실패 대상만 한 번 자동 재조치). 끝나면 FixFails ≥ 2 호스트에 "더 이상 묻지 않을까요? [y/N]" (-y 로 자동 답 안 함) →
//     y 면 케이스별 수동 조치 방법을 출력하고 Muted 로 기록 (todo 에는 #muted 줄, 이후 제안 제외, cron 이 정상 확인하면 자동 해제).
//   - cmdAccountFix 는 cron 과 같은 잠금(state/account_cron.lock)을 잡습니다 — cron 이 실행 중이면 안내 후 종료코드 1.
//   - 비밀번호는 화면·파일 어디에도 남기지 않습니다.

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	acctHoldName   = "mgmt_account_hold.txt"
	acctHoldHeader = "# 보류 — user1 비밀번호 조치 (auth_info fix)"
	// fixUser1Question 은 케이스 4 의 별도 질문입니다 (Confirm 이 " [y/N]: " 를 붙임).
	fixUser1Question = "user1 비밀번호를 rf.conf 벤더 관리자 계정으로 pass.enc 값에 맞춥니다. 진행할까요?"
)

// 케이스 번호 (fixRow.Case). 0 = 이미 정상, 6 = 확인불가 (둘 다 조치 없음).
const (
	fixCaseOK      = 0
	fixCaseNoU1    = 1
	fixCaseU2      = 2
	fixCaseU2Login = 3
	fixCaseU1Login = 4
	fixCaseUnreach = 5
	fixCaseUnknown = 6
)

// fixCaseOrder 는 목록·결과표의 묶음 순서입니다.
var fixCaseOrder = []int{fixCaseNoU1, fixCaseU2, fixCaseU2Login, fixCaseU1Login, fixCaseUnreach, fixCaseUnknown, fixCaseOK}

var fixCaseTitle = map[int]string{
	fixCaseNoU1:    "1. user1 없음 → user1+user2 생성",
	fixCaseU2:      "2. user2 없음·권한 다름 → user1 세션으로 user2 생성/권한 변경",
	fixCaseU2Login: "3. user2 로그인 실패 → user2 비밀번호 재설정 (pass2.enc)",
	fixCaseU1Login: "4. user1 로그인 실패 → rf.conf 관리자로 user1 비밀번호 재설정 (pass.enc, 따로 확인)",
	fixCaseUnreach: "5. 통신불가 → 조치 없음",
	fixCaseUnknown: "확인불가 → 조치 없음 (BMC 에서 직접 확인)",
	fixCaseOK:      "이미 정상 → 조치 불필요",
}

// fixCaseNoU1User1Only 는 user1 만 확인할 때(-user2 없음) 케이스 1 묶음 제목입니다.
const fixCaseNoU1User1Only = "1. user1 없음 → user1 생성"

// fixTitle 은 묶음 제목입니다. 케이스 1 묶음의 조치에 user2 가 없으면(user1 만 확인) user1 생성 제목을 씁니다.
func fixTitle(cs int, rs []fixRow) string {
	if cs == fixCaseNoU1 {
		u2 := false
		for _, r := range rs {
			u2 = u2 || strings.Contains(r.Action, "user2")
		}
		if !u2 {
			return fixCaseNoU1User1Only
		}
	}
	return fixCaseTitle[cs]
}

// 결과 칸 값 (fixRow.Result).
const (
	fixResOK      = "성공"
	fixResFail    = "실패"
	fixResHold    = "보류"
	fixResUnreach = "통신불가"
	fixResSkip    = "미조치"
	fixResUnknown = "확인불가"
	fixResPlan    = "계획"
)

// fixNow 는 결과 파일 이름·상태 날짜의 시각입니다 (시험에서 바꿈).
var fixNow = time.Now

// fixRow 는 결과표·account_fix_*.tsv 한 줄입니다 (비밀번호 없음).
type fixRow struct {
	Key      string // 상태 키 (normalizeAcctKey(첫 열))
	Host     string
	IP       string
	Case     int
	CaseText string // user1없음 / user1 인증실패 / user2없음 / 권한다름 / user2 로그인실패 / user1 로그인실패 / 통신불가 / 확인불가 / 정상
	Action   string
	Result   string // 성공 / 실패 / 보류 / 통신불가 / 미조치 / 확인불가 / 계획
	Detail   string
}

// fixResult 는 account fix 한 번의 결과입니다.
type fixResult struct{ Rows []fixRow }

// Failed 는 조치를 시도했으나 실패한 호스트의 상태 키입니다 (Task 7: 실패 대상만 다시 조치).
func (r fixResult) Failed() []string {
	var out []string
	for _, x := range r.Rows {
		if x.Result == fixResFail {
			out = append(out, x.Key)
		}
	}
	return out
}

// Count 는 결과 칸 값이 res 인 줄 수입니다.
func (r fixResult) Count(res string) int {
	n := 0
	for _, x := range r.Rows {
		if x.Result == res {
			n++
		}
	}
	return n
}

// ---- todo·보류 파일 읽기 ----

// fixEntry 는 todo·보류 파일의 한 줄입니다.
type fixEntry struct {
	Key, Input, IP, Result, Detail string
	Hold                           bool // 보류 파일에 있음
}

// readFixFile 은 todo·보류 파일 하나를 읽습니다. 없으면 (nil, 0, nil). skipped 는 건너뛴 깨진 줄 수입니다.
func readFixFile(path string, hold bool) ([]fixEntry, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	var out []fixEntry
	skipped := 0
	for _, raw := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var cols []string
		if strings.Contains(line, "\t") {
			cols = strings.Split(line, "\t")
		} else {
			cols = strings.Fields(line)
		}
		for i := range cols {
			cols[i] = strings.TrimSpace(cols[i])
		}
		if !fixInputOK(cols[0]) {
			skipped++
			continue
		}
		e := fixEntry{Key: normalizeAcctKey(cols[0]), Input: cols[0], Hold: hold}
		if len(cols) > 1 && net.ParseIP(acctUnDash(cols[1])) != nil {
			e.IP = acctUnDash(cols[1])
		}
		if len(cols) > 2 && utf8.ValidString(cols[2]) {
			e.Result = acctUnDash(cols[2])
		}
		if len(cols) > 3 && utf8.ValidString(cols[3]) {
			e.Detail = acctUnDash(strings.Join(cols[3:], " "))
		}
		out = append(out, e)
	}
	return out, skipped, nil
}

// readFixEntries 는 dir 의 todo·보류 파일을 읽어 호스트당 한 줄로 합칩니다 (todo 순서 → 보류에만 있는 호스트).
func readFixEntries(dir string) ([]fixEntry, int, error) {
	todo, s1, err := readFixFile(filepath.Join(dir, acctTodoName), false)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", acctTodoName, err)
	}
	hold, s2, err := readFixFile(filepath.Join(dir, acctHoldName), true)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", acctHoldName, err)
	}
	var out []fixEntry
	idx := map[string]int{}
	for _, e := range append(todo, hold...) {
		if i, ok := idx[e.Key]; ok {
			if e.Hold {
				out[i].Hold = true
			}
			if out[i].IP == "" {
				out[i].IP = e.IP
			}
			continue
		}
		idx[e.Key] = len(out)
		out = append(out, e)
	}
	return out, s1 + s2, nil
}

// confirmStaleIPs 는 이름을 해석하지 못해 todo·보류 파일의 IP 로 접속하게 되는 대상을 접속 전에 따로 확인합니다.
// 그 IP 는 예전에 적은 것이라 지금은 다른 서버일 수 있습니다. 상태 확인(읽기 전용)도 로그인하므로 그보다 먼저 묻고,
// -y·-no-prompt·터미널이 아닌 실행은 승인하지 않습니다. 승인받지 못한 대상은 접속하지 않고 todo 에 남습니다.
func confirmStaleIPs(pr acctPrompter, env *acctEnv, af *accountFlags, es []fixEntry, targets []Target) {
	if env.staleOK == nil {
		env.staleOK = map[string]bool{}
	}
	var ask []int
	for i, t := range targets {
		if t.staleErr == "" {
			continue
		}
		if _, ok := env.staleOK[es[i].Key]; !ok {
			ask = append(ask, i)
		}
	}
	if len(ask) > 0 {
		w := pr.Out()
		fmt.Fprintf(w, "\n※ 아래 %d대는 이름을 hosts 파일에서 찾지 못했습니다. todo·보류 파일에 적힌 예전 IP 로만 접속할 수 있습니다:\n", len(ask))
		for _, i := range ask {
			fmt.Fprintf(w, "  %s  →  %s\n", es[i].Input, targets[i].IP)
		}
		ok := false
		switch {
		case af.noPrompt || af.yes:
			fmt.Fprintln(w, "-y·-no-prompt 로는 예전 IP 에 접속하지 않습니다 (맞다면 옵션 없이 실행해 확인하거나 hosts 에 이름을 넣으십시오).")
		case !prInteractive(pr):
			fmt.Fprintln(w, "터미널이 아니어서 예전 IP 에 접속하지 않습니다.")
		default:
			yes, err := pr.Confirm("\n위 IP 가 지금도 그 서버가 맞습니까? 맞으면 그 IP 로 접속해 조치합니다", false)
			ok = yes && err == nil
		}
		for _, i := range ask {
			env.staleOK[es[i].Key] = ok
		}
	}
	for i := range targets {
		if t := &targets[i]; t.staleErr != "" && !env.staleOK[es[i].Key] {
			t.IP, t.Err = "", t.staleErr
		}
	}
}

// fixTargets 는 항목마다 접속 대상을 정합니다: rc.Targets 에서 같은 키를 찾고, 없거나 이름을 해석하지 못했으면 파일의 IP 열을 씁니다.
func fixTargets(rc *runContext, es []fixEntry) []Target {
	byKey := map[string]Target{}
	if rc != nil {
		for _, t := range rc.Targets {
			k := normalizeAcctKey(t.Input)
			if _, ok := byKey[k]; !ok {
				byKey[k] = t
			}
		}
	}
	out := make([]Target, len(es))
	for i, e := range es {
		t, ok := byKey[e.Key]
		if !ok {
			t = Target{Input: e.Input, Hostname: e.Input, Err: StatusNoHostsEntry}
		}
		if t.Err != "" && e.IP != "" {
			t.staleErr = t.Err
			t.IP, t.Err = e.IP, ""
		}
		out[i] = t
	}
	return out
}

// ---- 케이스 분류 ----

// fixPlan 은 호스트 1대의 분류와 조치 칸입니다.
type fixPlan struct {
	row    fixRow
	ent    fixEntry    // todo·보류 파일의 줄
	g      []*acctHost // probeVerify 결과 [user1 칸, user2 칸]
	st     string      // 조치 전 cron 상태 (classifyVerifyDetail)
	det    string
	manual bool        // 케이스 1 중 rf.conf 도 거부(AUTH_FAIL) → 관리자 직접 입력
	cells  []*acctHost // 조치에 쓴 칸 (결과 판정)
	tried  bool        // 실제로 조치를 시도함 (실패 시 FixFails+1)
}

// classifyFix 는 probeVerify 결과를 케이스로 나눕니다 (cron 상태 문자열이 아니라 칸으로 — "로그인실패" 는 케이스 1·3·4 에 걸침).
func classifyFix(g []*acctHost) (cs int, caseText, action string, manual bool) {
	st, _ := classifyVerifyDetail(g)
	switch st {
	case acctResOK:
		return fixCaseOK, "정상", "-", false
	case acctResUnreach:
		return fixCaseUnreach, acctResUnreach, "-", false
	case acctResUnknown:
		return fixCaseUnknown, acctResUnknown, "-", false
	}
	h := g[0]
	if h.Status == acctNeedCreate && h.u1Listed && h.disabled {
		return fixCaseUnknown, "user1 비활성 (수동)", "- (BMC 에서 활성화)", false
	}
	if len(g) > 1 && g[1] != nil && g[1].disabled && (g[1].Status == acctPresent || g[1].Status == acctNeedRoleUpdate) {
		return fixCaseUnknown, "user2 비활성 (수동)", "- (BMC 에서 활성화)", false
	}
	mk := "user1+user2 생성"
	if len(g) < 2 { // user1 만 확인 (-user2 없음)
		mk = "user1 생성"
	}
	switch {
	case h.Status == StatusAuthFail:
		return fixCaseNoU1, "user1 인증실패", mk + " (관리자 직접 입력)", true
	case h.Status == acctNeedCreate && h.u1Listed:
		return fixCaseU1Login, "user1 로그인실패", "user1 비밀번호 재설정 (rf.conf 관리자)", false
	case h.Status == acctNeedCreate:
		return fixCaseNoU1, acctResNoU1, mk + " (rf.conf 관리자)", false
	}
	if len(g) > 1 && g[1] != nil {
		u := g[1]
		switch {
		case u.Login == acctLoginFail:
			return fixCaseU2Login, "user2 로그인실패", "user2 비밀번호 재설정", false
		case u.Status == acctNeedRoleUpdate:
			return fixCaseU2, acctResRole, "user2 권한 변경", false
		case u.Status == acctNeedCreate:
			return fixCaseU2, acctResNoU2, "user2 생성", false
		}
	}
	if h.u1RoleDiff { // -role: user1 권한은 자동으로 바꾸지 않는다 (로그인한 관리자 계정 자신의 권한)
		return fixCaseUnknown, "user1 권한 다름 (수동)", "- (BMC 에서 Administrator 로 변경)", false
	}
	return fixCaseUnknown, acctResUnknown, "-", false
}

// ---- 실행 ----

// runAccountFix 는 dir 의 todo·보류 파일 전체를 조치합니다 (runAccountFixOn 의 only=nil).
func runAccountFix(rc *runContext, env *acctEnv, af *accountFlags, dir string, pr acctPrompter) (fixResult, error) {
	return runAccountFixOn(rc, env, af, dir, pr, nil)
}

// fixMaxRetryYes 는 -y 일 때 실패 대상만 자동으로 다시 조치하는 최대 횟수입니다 (무한 반복 방지).
// -y 가 아닐 때는 사용자가 N 이라고 하거나 실패가 없어질 때까지 묻습니다.
const fixMaxRetryYes = 1

// fixMuteFails 는 이 횟수 이상 조치에 실패한 호스트에 "더 이상 묻지 않을까요?" 를 묻습니다 (D8).
const fixMuteFails = 2

// runAccountFixLoop 는 runAccountFix 를 돌리고, 실패가 있으면 실패 대상만 다시 조치할지 묻습니다 (Task 7).
//   - 실패 0: 다시 묻지 않고 끝 (보류 파일은 runAccountFixOn 이 성공 호스트를 빼고, 남은 게 없으면 지움).
//   - 실패 ≥1: "실패 N대만 다시 조치할까요? [y/N]" → y 면 실패한 호스트만 같은 흐름 반복, 실패가 없어지거나 N 이면 끝.
//     -y: 묻지 않고 실패 대상만 최대 fixMaxRetryYes(1)번 자동 재조치. 터미널이 아니면(입력 없음) 묻지 않고 끝.
//   - 끝나면 조치에 fixMuteFails(2)번 이상 실패한 호스트(제안 중지 아님)에 대해 제안 중지를 묻습니다 (-y 로 자동 답하지 않음).
//
// 돌려주는 결과는 호스트별 마지막 줄을 모은 것입니다.
func runAccountFixLoop(rc *runContext, env *acctEnv, af *accountFlags, dir string, pr acctPrompter) (fixResult, error) {
	w := pr.Out()
	var merged fixResult
	idx := map[string]int{}
	add := func(r fixResult) {
		for _, x := range r.Rows {
			if i, ok := idx[x.Key]; ok {
				merged.Rows[i] = x
			} else {
				idx[x.Key] = len(merged.Rows)
				merged.Rows = append(merged.Rows, x)
			}
		}
	}
	res, err := runAccountFixOn(rc, env, af, dir, pr, nil)
	add(res)
	auto := 0
	for err == nil && !env.dryRun && !af.noPrompt {
		failed := res.Failed()
		if len(failed) == 0 {
			break
		}
		if af.yes {
			if auto >= fixMaxRetryYes {
				fmt.Fprintf(w, "\n실패 %d대는 -y 로 다시 조치했지만 해결되지 않았습니다 (-y 는 실패 대상을 한 번만 자동으로 다시 조치합니다).\n", len(failed))
				break
			}
			auto++
			fmt.Fprintf(w, "\n실패 %d대만 다시 조치할까요? [y/N]: y (-y, 1회)\n", len(failed))
		} else {
			if !prInteractive(pr) {
				break
			}
			prFlushInput(pr)
			ok, cerr := pr.Confirm(fmt.Sprintf("\n실패 %d대만 다시 조치할까요?", len(failed)), false)
			if cerr != nil || !ok {
				break
			}
		}
		only := map[string]bool{}
		for _, k := range failed {
			only[k] = true
		}
		res, err = runAccountFixOn(rc, env, af, dir, pr, only)
		add(res)
	}
	if merr := fixMuteStep(pr, env, af, dir, merged.Rows); merr != nil && err == nil {
		err = merr
	}
	return merged, err
}

// fixMuteStep 은 조치에 2번 이상 실패한 호스트(제안 중지 아님)를 보여 주고 "더 이상 묻지 않을까요? [y/N]" 을 묻습니다.
// y 면 호스트별 수동 조치 방법을 출력하고 상태 파일에 Muted 를 기록해 todo 에는 #muted 줄로 남깁니다.
// -y 로 자동 답하지 않으며, 물을 수 없으면(터미널 아님) 묻지 않습니다. dry-run·-no-prompt 에서도 묻지 않습니다.
func fixMuteStep(pr acctPrompter, env *acctEnv, af *accountFlags, dir string, rows []fixRow) error {
	if env.dryRun || af.noPrompt || len(rows) == 0 {
		return nil
	}
	w := pr.Out()
	defer prFlushOut(pr)
	statePath := acctStatePath(dir)
	m, err := loadAcctState(statePath)
	if err != nil {
		return fmt.Errorf("상태 파일 %s: %w", statePath, err)
	}
	var cand []fixRow
	for _, r := range rows {
		if st := m[r.Key]; st != nil && st.FixFails >= fixMuteFails && !st.Muted {
			cand = append(cand, r)
		}
	}
	if len(cand) == 0 {
		return nil
	}
	fmt.Fprintf(w, "\n조치에 %d번 이상 실패한 호스트 %d대:\n", fixMuteFails, len(cand))
	for _, r := range cand {
		fmt.Fprintf(w, "  %s  %s  (%s, 실패 %d회)\n", padDisp(sanitizeDetail(r.Host), 28), acctDash(r.IP), r.CaseText, m[r.Key].FixFails)
	}
	if !prInteractive(pr) {
		fmt.Fprintf(w, "(%s — 제안 중지는 묻지 않습니다)\n", msgNonInteractive)
		return nil
	}
	prFlushInput(pr)
	ok, cerr := pr.Confirm("\n다음 호스트는 조치에 2번 이상 실패했습니다. 더 이상 묻지 않을까요?", false)
	if cerr != nil || !ok {
		return nil
	}
	specs := env.accounts()
	u1, u2, role := specs[0].User, "", ""
	if len(specs) > 1 {
		u2, role = specs[1].User, specs[1].Role
	}
	fmt.Fprintf(w, "\n== 수동 조치 방법 ==\n")
	muted := map[string]bool{}
	for _, r := range cand {
		fmt.Fprint(w, fixManualText(r, u1, u2, role))
		m[r.Key].Muted = true
		muted[r.Key] = true
	}
	var errs []string
	if err := saveAcctState(statePath, m); err != nil {
		errs = append(errs, "상태 저장: "+err.Error())
	}
	// 제안 중지한 호스트는 보류 파일에서도 뺀다: 남겨 두면 래퍼가 "보류 N대 — 다시 제안합니다" 라고 안내하는데
	// 실제로는 제안 중지로 빠져 "조치 대상 0대" 가 되어 안내가 서로 어긋난다.
	if err := dropHoldKeys(dir, muted); err != nil {
		errs = append(errs, "보류 파일 저장: "+err.Error())
	}
	if _, err := writeAcctTodo(dir, m, todoListedKeys(dir)); err != nil {
		errs = append(errs, "todo 저장: "+err.Error())
	}
	fmt.Fprintf(w, "\n위 %d대는 %s 에 #muted 로 남기고 다음 조치 제안에서 뺍니다. 다음 cron 점검에서 정상이거나, 수동 조치 뒤 auth_info verify -from %s 로 정상이 확인되면 자동으로 해제됩니다.\n", len(cand), acctTodoName, acctTodoName)
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// fixManualText 는 한 호스트의 수동 조치 방법입니다 (케이스별 고정 문구, 계정 이름만 설정값, 비밀번호는 쓰지 않음).
func fixManualText(r fixRow, user1, user2, role2 string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n[%s] %s  (%s)\n", sanitizeDetail(r.Host), acctDash(r.IP), r.CaseText)
	url := "https://" + orDefault(r.IP, "<BMC IP>")
	web := "BMC 웹(" + url + ") 에 벤더 관리자 계정으로 로그인 → 사용자/계정 메뉴"
	if role2 == "" {
		role2 = "bios.conf user2_role"
	} else {
		role2 += " (bios.conf user2_role)"
	}
	switch {
	case r.Case == fixCaseNoU1:
		fmt.Fprintf(&b, "  1. %s → %s 이름·pass.enc 비밀번호로 계정 생성, 권한 Administrator\n", web, user1)
		if user2 != "" { // user1 만 확인(-user2 없음)이면 user2 안내는 하지 않는다
			fmt.Fprintf(&b, "  2. %s 도 없으면 같은 메뉴에서 %s 이름·pass2.enc 비밀번호로 생성, 권한 %s\n", user2, user2, role2)
		}
	case r.Case == fixCaseU2 && r.CaseText == acctResRole:
		fmt.Fprintf(&b, "  1. %s → %s 계정의 권한을 bios.conf user2_role 권한(%s)으로 변경\n", web, user2, role2)
	case r.Case == fixCaseU2:
		fmt.Fprintf(&b, "  1. %s → %s 이름·pass2.enc 비밀번호로 계정 생성, 권한 %s\n", web, user2, role2)
	case r.Case == fixCaseU2Login:
		fmt.Fprintf(&b, "  1. %s → %s 계정의 비밀번호를 pass2.enc 값으로 재설정, 잠금 해제 확인\n", web, user2)
	case r.Case == fixCaseU1Login:
		fmt.Fprintf(&b, "  1. %s → %s 계정의 비밀번호를 pass.enc 값으로 재설정, 잠금 해제 확인\n", web, user1)
	case user2 == "":
		fmt.Fprintf(&b, "  1. %s → %s 계정 이름·권한·비밀번호(pass.enc)·잠금 상태 확인\n", web, user1)
	default:
		fmt.Fprintf(&b, "  1. %s → %s·%s 계정 이름·권한·비밀번호(pass.enc/pass2.enc)·잠금 상태 확인\n", web, user1, user2)
	}
	chk := "auth_info verify -from mgmt_account_todo.txt"
	if user2 != "" { // -user2 로 조치 중이면 확인도 user2 까지 (없으면 user1 만 확인해 user2 문제가 정상으로 지워짐)
		chk += " -user2"
	}
	if strings.Contains(r.CaseText, "권한") {
		chk += " -role"
	}
	b.WriteString("  조치 후 확인: " + chk + "\n")
	return b.String()
}

// runAccountFixOn 은 only 가 nil 이 아니면 그 상태 키의 호스트만 조치합니다 (Task 7: 실패 대상만 다시).
func runAccountFixOn(rc *runContext, env *acctEnv, af *accountFlags, dir string, pr acctPrompter, only map[string]bool) (fixResult, error) {
	w := pr.Out()
	defer prFlushOut(pr)
	p := painter{af.color}
	var res fixResult

	all, skipped, err := readFixEntries(dir)
	if err != nil {
		return res, err
	}
	statePath := acctStatePath(dir)
	m, err := loadAcctState(statePath)
	if err != nil {
		return res, fmt.Errorf("상태 파일 %s: %w", statePath, err)
	}
	var es []fixEntry
	muted, nHold := 0, 0
	for _, e := range all {
		if only != nil && !only[e.Key] {
			continue
		}
		if st := m[e.Key]; st != nil && st.Muted {
			muted++
			continue
		}
		es = append(es, e)
	}
	targets := fixTargets(rc, es)
	confirmStaleIPs(pr, env, af, es, targets)
	if keep, dup, first := splitDup(targets); len(dup) > 0 { // 같은 서버를 다른 이름으로 적은 줄: 한 번만 조치하고 파일에서도 뺀다
		dedupeTargets(w, targets)
		gone := map[string]bool{}
		for _, d := range dup {
			gone[normalizeAcctKey(d.Input)] = true
		}
		without := func(in []fixEntry) (out []fixEntry) {
			for _, e := range in {
				if !gone[e.Key] {
					out = append(out, e)
				}
			}
			return out
		}
		es, all = without(es), without(all)
		dropDupStates(m, dup, first)
		targets = keep
	}
	for _, e := range es {
		if e.Hold {
			nHold++
		}
	}
	note := ""
	if muted > 0 {
		note += fmt.Sprintf(", 제안 중지 %d대 제외", muted)
	}
	if skipped > 0 {
		note += fmt.Sprintf(", 읽을 수 없는 줄 %d개 건너뜀", skipped)
	}
	fmt.Fprintf(w, "\n조치 대상: %d대 (보류 %d대 포함%s) — %s, %s\n", len(es), nHold, note, acctTodoName, acctHoldName)
	if len(es) == 0 {
		fmt.Fprintln(w, "조치할 호스트가 없습니다 (mgmt_account.log 확인)")
		return res, nil
	}

	specs := env.accounts()
	workers := 1
	if rc != nil && rc.Conf != nil {
		workers = acctWorkers(af.workers, rc.Conf.Concurrency)
	}
	var groups [][]*acctHost
	pr.Progress("현재 상태 확인 중 (읽기 전용)", func() { groups = fixProbeAll(env, targets, workers) })

	plans := make([]*fixPlan, len(es))
	for i, g := range groups {
		st, det := classifyVerifyDetail(g)
		cs, ct, act, manual := classifyFix(g)
		host := targets[i].Hostname
		if host == "" {
			host = es[i].Input
		}
		ip := targets[i].IP
		if ip == "" {
			ip = es[i].IP
		}
		pl := &fixPlan{ent: es[i], g: g, st: st, det: det, manual: manual,
			row: fixRow{Key: es[i].Key, Host: host, IP: ip, Case: cs, CaseText: ct, Action: act, Detail: det}}
		switch cs {
		case fixCaseOK:
			pl.row.Result, pl.row.Detail = fixResOK, "이미 정상 (조치 없이 todo 에서 뺌)"
		case fixCaseUnreach:
			pl.row.Result = fixResUnreach
		case fixCaseUnknown:
			pl.row.Result = fixResUnknown
		default:
			pl.row.Result = fixResSkip
		}
		plans[i] = pl
	}

	fmt.Fprintf(w, "\n== 케이스별 목록 (%d대) ==\n", len(plans))
	printFixTable(w, fixRowsOf(plans), p, af.listMax, false)

	if af.noPrompt {
		fmt.Fprintln(w, "\n-no-prompt 이므로 목록만 보여 줍니다 (BMC·상태 파일·todo·보류 파일 변경 없음).")
		res.Rows = fixRowsOf(plans)
		return res, nil
	}

	by := map[int][]*fixPlan{}
	for _, pl := range plans {
		by[pl.row.Case] = append(by[pl.row.Case], pl)
	}
	dry := env.dryRun
	if dry {
		fmt.Fprintln(w, "\ndry-run: 아래는 조치 계획입니다 (BMC 에 쓰지 않음, 상태 파일·todo·보류 파일 그대로).")
	}

	// 1·2 의 user2 권한 (설정에 없으면 묻는다). 실패하면 그 호스트만 빼고 계속한다.
	var fbPl, u2Pl, manPl []*fixPlan
	var needFB, needU2 [][]*acctHost
	for _, pl := range by[fixCaseNoU1] {
		if pl.manual {
			manPl = append(manPl, pl)
			continue
		}
		if n := needCreateGroups([][]*acctHost{pl.g}); len(n) > 0 {
			pl.cells = n[0]
			fbPl = append(fbPl, pl)
			needFB = append(needFB, n[0])
		}
	}
	for _, pl := range by[fixCaseU2] {
		if n := needCreateGroups([][]*acctHost{pl.g}); len(n) > 0 {
			pl.cells = n[0]
			u2Pl = append(u2Pl, pl)
			needU2 = append(needU2, n[0])
		}
	}
	if both := append(append([][]*acctHost(nil), needFB...), needU2...); len(both) > 0 {
		if rerr := env.askUser2RolesP(pr, both, af); rerr != nil {
			fmt.Fprintln(w, "user2 권한을 정하지 못한 호스트는 조치하지 않습니다: "+rerr.Error())
			fbPl, needFB = dropNoRole(fbPl, rerr)
			u2Pl, needU2 = dropNoRole(u2Pl, rerr)
		}
	}
	u2Reset := by[fixCaseU2Login]
	n13 := len(fbPl) + len(u2Pl) + len(manPl) + len(u2Reset)
	n4 := len(by[fixCaseU1Login])

	// user1 비밀번호 오입력이 의심되면 y 대신 서버 수를 받고, -y 로는 user1 을 만들거나 바꾸지 않는다.
	// 의심할 때는 user1 로 로그인된 서버가 없으므로 1~3 은 모두 케이스 1(user1 생성)이다.
	suspect := false
	if n13+n4 > 0 {
		limit := 0
		if rc != nil && rc.Conf != nil {
			limit = rc.Conf.AuthFailStop
		}
		pr.Progress("user1 비밀번호 확인 중 (읽기 전용)", func() { suspect = fixPassSuspect(w, env, plans, m, limit) })
	}

	go13, go4 := dry, dry
	if !dry && n13 > 0 {
		if q := fmt.Sprintf("\n위 1~3 케이스 %d대를 조치할까요? 재부팅·BIOS 변경은 없습니다.", n13); suspect {
			go13 = fixConfirmSuspect(pr, af, q, "user1 을 만들", n13)
		} else {
			go13 = fixConfirm(pr, af, q)
		}
		if !go13 {
			fmt.Fprintln(w, "1~3 케이스는 조치하지 않습니다.")
		}
	}
	if !dry && n4 > 0 {
		fmt.Fprintf(w, "\n케이스 4: user1 계정은 있지만 비밀번호가 pass.enc 와 다른 호스트 %d대\n", n4)
		if suspect {
			go4 = fixConfirmSuspect(pr, af, fixUser1Question, "비밀번호를 덮어쓸", n4)
		} else {
			go4 = fixConfirm(pr, af, fixUser1Question)
		}
		if !go4 {
			fmt.Fprintf(w, "user1 비밀번호를 바꾸지 않습니다. %d대를 %s 에 보류로 남깁니다.\n", n4, acctHoldName)
		}
	}
	if !go13 {
		why13 := "답: N"
		if suspect {
			why13 = "user1 비밀번호 의심"
		}
		for _, pl := range append(append(append(append([]*fixPlan(nil), fbPl...), u2Pl...), manPl...), u2Reset...) {
			pl.row.Detail = "조치하지 않음 (" + why13 + ") — " + pl.det
		}
		fbPl, u2Pl, manPl, u2Reset, needFB, needU2 = nil, nil, nil, nil, nil, nil
	}
	if !go4 {
		for _, pl := range by[fixCaseU1Login] {
			pl.row.Result = fixResHold
			pl.row.Detail = "보류 (user1 비밀번호 재설정 안 함) — " + pl.det
		}
	}

	base := *env
	base.admin = nil // rf.conf 벤더 관리자
	var u1Cells []*acctHost
	if go4 && n4 > 0 {
		for _, pl := range by[fixCaseU1Login] {
			h := newAcctHost(pl.g[0].Target, "reset1")
			h.spec, h.User = &specs[0], specs[0].User
			pl.cells = []*acctHost{h}
			u1Cells = append(u1Cells, h)
		}
	}
	var u2Cells []*acctHost
	for _, pl := range u2Reset {
		cp := *pl.g[1] // 확인 칸과 결과 칸을 섞지 않게 복사본으로 재설정
		pl.cells = []*acctHost{&cp}
		u2Cells = append(u2Cells, &cp)
	}
	if len(needFB)+len(needU2)+len(u2Cells)+len(u1Cells) > 0 {
		pr.Progress("조치 중", func() {
			createHosts(&base, needFB, workers)
			if len(needU2) > 0 {
				pe := *env
				pe.admin = &fallbackAcct{user: specs[0].User, pass: specs[0].Pass}
				createHosts(&pe, needU2, workers)
			}
			fixPool(u2Cells, workers, env.resetUser2Pass)
			fixPool(u1Cells, workers, base.resetUser1Pass)
		})
		for _, pl := range append(append(fbPl, u2Pl...), u2Reset...) {
			pl.tried = true
		}
		for _, pl := range by[fixCaseU1Login] {
			pl.tried = go4
		}
	}
	if len(manPl) > 0 {
		hcs := make([]*hostCheck, len(manPl))
		fmt.Fprintf(w, "\n%s\n", p.yellow(fmt.Sprintf("※ user1 이 거부되고 rf.conf 관리자 계정으로도 접속되지 않는 호스트 %d대 — 관리자 계정을 직접 입력해 없는 계정을 만듭니다", len(manPl))))
		for i, pl := range manPl {
			hcs[i] = &hostCheck{Target: pl.g[0].Target, Status: StatusAuthFail, Detail: pl.g[0].Detail, authVendor: fallbackVendorKey(pl.g[0].Vendor)}
			fmt.Fprintf(w, "  %s  %s\n", padDisp(sanitizeDetail(pl.row.Host), 28), acctDash(pl.row.IP))
		}
		maf := *af
		maf.noPrompt = false
		got := manualCreate(&base, hcs, &maf, dry, fixYesPrompter{pr}, p, workers)
		byIn := map[string][]*acctHost{}
		for _, g := range got {
			if len(g) > 0 {
				byIn[g[0].Target.Input] = g
			}
		}
		for _, pl := range manPl {
			if g := byIn[pl.g[0].Target.Input]; g != nil {
				pl.cells, pl.tried = g, true
			} else {
				pl.row.Detail = "관리자 계정을 입력하지 않아 조치하지 않음 — " + pl.det
			}
		}
	}

	// 조치 결과 판정 → 성공 후보는 다시 확인 (읽기 전용)
	var recheck []*fixPlan
	for _, pl := range plans {
		if !pl.tried || len(pl.cells) == 0 {
			continue
		}
		v, why := fixCellsVerdict(pl.cells)
		switch v {
		case fixVPlan:
			pl.row.Result, pl.row.Detail = fixResPlan, why
		case fixVSkip: // 웜업 중단으로 시도하지 않음 — 실패로 세지 않는다 (FixFails 그대로)
			pl.row.Result, pl.row.Detail, pl.tried = fixResSkip, why, false
		case fixVOK:
			recheck = append(recheck, pl)
		default:
			pl.row.Result, pl.row.Detail = fixResFail, why
		}
	}
	if len(recheck) > 0 {
		ts := make([]Target, len(recheck))
		for i, pl := range recheck {
			ts[i] = pl.g[0].Target
		}
		var after [][]*acctHost
		pr.Progress("조치 결과 확인 중 (읽기 전용)", func() { after = fixProbeAll(env, ts, workers) })
		for i, pl := range recheck {
			st, det := classifyVerifyDetail(after[i])
			if st == acctResOK {
				pl.row.Result, pl.row.Detail = fixResOK, fixOKText(pl.cells)
				continue
			}
			// 다시 확인이 통신불가·확인불가면 상태 파일에는 조치 전 상태를 남긴다 (todo 에서 빠지지 않게), 사유 칸에만 적음
			if acctTodoResult(st) {
				pl.st, pl.det = st, det
			}
			pl.row.Result = fixResFail
			pl.row.Detail = "조치 후 다시 확인: " + st + " — " + orDefault(sanitizeDetail(det), "-")
		}
	}
	res.Rows = fixRowsOf(plans)

	// 결과표
	fmt.Fprintf(w, "\n== 조치 결과 (%d대) ==\n", len(res.Rows))
	printFixTable(w, res.Rows, p, af.listMax, true)
	fmt.Fprintln(w, fixSummary(res, p))
	if dry {
		fmt.Fprintln(w, "\n※ 미리보기(-dry-run)라서 BMC·상태 파일·todo·보류 파일에 아무것도 쓰지 않았습니다.")
		return res, nil
	}

	var errs []string
	now := fixNow()
	for _, pl := range plans {
		r := pl.row
		switch {
		case r.Case == fixCaseUnreach || r.Case == fixCaseUnknown:
			// 통신불가·확인불가는 결과를 기록하지 않는다 (todo 에서 빠지지 않게). 손으로 넣어 상태 행이 없는 호스트는
			// 파일의 상태로 행을 만들어 todo 재작성 때 사라지지 않게 한다 (Checked 비움 → cron 이 먼저 확인).
			if m[r.Key] == nil {
				res := pl.ent.Result
				if !acctTodoResult(res) {
					res = acctResLogin
				}
				m[r.Key] = &acctState{Host: r.Key, Result: res, IP: r.IP, Detail: orDefault(pl.ent.Detail, "fix: "+r.CaseText+" — 확인하지 못함")}
			}
			continue
		case r.Result == fixResOK:
			recordAcctResult(m, r.Key, acctResOK, now)
			setAcctInfo(m, r.Key, r.IP, "")
		default:
			recordAcctResult(m, r.Key, pl.st, now)
			setAcctInfo(m, r.Key, r.IP, pl.det)
			if r.Result == fixResFail && pl.tried {
				m[normalizeAcctKey(r.Key)].FixFails++
			}
		}
	}
	if err := saveAcctState(statePath, m); err != nil {
		errs = append(errs, "상태 저장: "+err.Error())
	}
	if _, err := writeAcctTodo(dir, m, todoListedKeys(dir)); err != nil {
		errs = append(errs, "todo 저장: "+err.Error())
	}
	if err := writeFixHold(dir, all, plans); err != nil {
		errs = append(errs, "보류 파일 저장: "+err.Error())
	}
	path, terr := writeFixTSV(dir, res.Rows, now)
	if terr != nil {
		errs = append(errs, "결과 파일: "+terr.Error())
	} else {
		fmt.Fprintf(w, "결과 파일: %s\n", filepath.ToSlash(path))
	}
	if n := res.Count(fixResHold); n > 0 {
		fmt.Fprintf(w, "보류 %d대: %s — 다시 조치하려면 auth_info fix\n", n, filepath.ToSlash(filepath.Join(dir, acctHoldName)))
	}
	printAcctDisclaimer(w, "create", false)
	if len(errs) > 0 {
		return res, errors.New(strings.Join(errs, "; "))
	}
	return res, nil
}

// dropNoRole 은 user2 권한이 정해지지 않은 호스트를 조치 대상에서 빼고 미조치 사유를 적습니다.
func dropNoRole(pls []*fixPlan, err error) ([]*fixPlan, [][]*acctHost) {
	var keep []*fixPlan
	var groups [][]*acctHost
	for _, pl := range pls {
		missing := false
		for _, c := range pl.cells {
			if c.spec != nil && c.spec.Second && c.acctRole() == "" {
				missing = true
			}
		}
		if missing {
			pl.cells = nil
			pl.row.Detail = "user2 권한 미정으로 조치하지 않음 (" + sanitizeDetail(err.Error()) + ")"
			continue
		}
		keep = append(keep, pl)
		groups = append(groups, pl.cells)
	}
	return keep, groups
}

// fixConfirm 은 [y/N] (기본 N) 을 묻습니다. -y 면 묻지 않고 예, 물을 수 없거나(터미널 아님) 입력이 끝났으면 아니오.
func fixConfirm(pr acctPrompter, af *accountFlags, q string) bool {
	w := pr.Out()
	if af.yes {
		fmt.Fprintln(w, q+" [y/N]: y (-y)")
		return true
	}
	if !prInteractive(pr) {
		fmt.Fprintf(w, "\n%s (조치하지 않음).\n", msgNonInteractive)
		return false
	}
	prFlushInput(pr)
	ok, err := pr.Confirm(q, false)
	return err == nil && ok
}

// fixCanaries 는 user1 비밀번호가 맞는지 볼 때 로그인해 보는 "전에 정상이던 서버" 수입니다.
const fixCanaries = 3

// fixPassSuspect 는 fix 목록에서 user1 비밀번호 오입력을 의심하는지 봅니다 (passSuspectState).
func fixPassSuspect(w io.Writer, env *acctEnv, plans []*fixPlan, m map[string]*acctState, limit int) bool {
	rejected := 0
	here := map[string]bool{}
	for _, pl := range plans {
		here[pl.row.Key] = true
		switch {
		case pl.g[0].Status == acctPrimaryOK:
			return false
		case pl.row.Case == fixCaseU1Login || pl.manual:
			rejected++
		}
	}
	return passSuspectState(w, env, rejected, here, m, limit, "이대로 진행하면 그 비밀번호가 서버에 들어가고 이전 비밀번호로 되돌릴 수 없습니다.")
}

// verifyPassSuspect 는 access(account verify) 목록에서 user1 비밀번호 오입력을 의심하는지 봅니다 (passSuspectState).
func verifyPassSuspect(w io.Writer, env *acctEnv, groups [][]*acctHost, m map[string]*acctState, limit int) bool {
	rejected := 0
	here := map[string]bool{}
	for _, g := range groups {
		h := g[0]
		here[normalizeAcctKey(h.Target.Input)] = true
		switch {
		case h.Status == acctPrimaryOK:
			return false
		case h.Status == StatusAuthFail || (h.Status == acctNeedCreate && h.u1Listed && !h.disabled):
			rejected++
		}
	}
	return passSuspectState(w, env, rejected, here, m, limit, "이대로 진행하면 user1 이 없는 서버에 그 비밀번호로 계정이 만들어집니다.")
}

// passSuspectState 는 이 목록(here)에 user1 로 로그인된 서버가 없을 때, 설정한 user1 비밀번호가 틀린 것으로 의심되는지 봅니다
// (읽기 전용, 의심하면 risk 를 넣은 경고를 씀). 상태 파일(m)에서 마지막 결과가 OK 인 다른 서버에 user1 로 로그인해 봅니다
// (최근 순 fixCanaries 대, 되면 멈춤).
//   - 그 서버에서 user1 로 로그인되면 비밀번호는 맞습니다.
//   - 그 서버들이 거부하면 의심합니다 (거부 대수와 관계없이).
//   - 답한 서버가 없으면(첫 실행 등) 이 목록에서 거부한 서버(rejected)가 limit(auth_fail_stop) 이상일 때 의심합니다. limit 0 이면 이 판정은 하지 않습니다.
func passSuspectState(w io.Writer, env *acctEnv, rejected int, here map[string]bool, m map[string]*acctState, limit int, risk string) bool {
	var ts []Target
	for k, st := range m {
		host, port, ok := splitPort(k)
		if !ok {
			host = k
		}
		if st != nil && !here[k] && net.ParseIP(st.IP) != nil {
			ts = append(ts, Target{Input: k, Hostname: host, IP: st.IP, Port: port})
		}
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].Input < ts[j].Input })
	u := env.accounts()[0]
	refused := 0
	for _, t := range cronCanaries(ts, m, nil, fixCanaries) {
		err := env.verifyLogin(t, u.User, u.Pass)
		if err == nil {
			return false
		}
		if st, _ := errStatus(err); st == StatusAuthFail {
			refused++
		}
	}
	if refused == 0 && (limit <= 0 || rejected < limit) {
		return false
	}
	fmt.Fprintf(w, "\n경고: 1순위 계정 %s 의 비밀번호(pass.enc)가 틀렸을 수 있습니다. 로그인된 서버가 없고 이 목록 %d대에서 거부되었습니다.\n", u.User, rejected)
	if refused > 0 {
		fmt.Fprintf(w, "  전에 정상이던 서버 %d대도 지금은 거부합니다.\n", refused)
	}
	fmt.Fprintln(w, "  "+risk+"\n  멈추고 서버 1대에 직접 로그인해 확인하십시오. 틀렸으면 bash encrypt.sh 로 다시 입력합니다.")
	return true
}

// fixConfirmSuspect 는 user1 비밀번호가 의심될 때의 확인입니다: y 대신 서버 수를 입력해야 예. -y 는 예로 치지 않습니다.
func fixConfirmSuspect(pr acctPrompter, af *accountFlags, q, what string, n int) bool {
	if af.yes {
		fmt.Fprintln(pr.Out(), q+" [y/N]: N (비밀번호가 의심되어 -y 로는 진행하지 않음 — 맞다면 -y 없이 실행해 서버 수를 입력)")
		return false
	}
	if !prInteractive(pr) {
		return fixConfirm(pr, af, q)
	}
	fmt.Fprintln(pr.Out(), q)
	return confirmCount(pr, what, n)
}

// fixYesPrompter 는 이미 승인한 조치 안에서 다시 나오는 확인 질문(manualCreate 의 생성 확인 등)에 예로 답합니다.
// ID·비밀번호 입력과 선택은 그대로 원래 prompter 로 받습니다.
type fixYesPrompter struct{ acctPrompter }

func (y fixYesPrompter) Confirm(q string, _ bool) (bool, error) {
	fmt.Fprintln(y.Out(), q+" [y/N]: y (위에서 승인)")
	return true, nil
}
func (y fixYesPrompter) interactive() bool { return prInteractive(y.acctPrompter) }
func (y fixYesPrompter) secretOK() bool    { return prSecretOK(y.acctPrompter) }
func (y fixYesPrompter) flushInput()       { prFlushInput(y.acctPrompter) }
func (y fixYesPrompter) flushOut()         { prFlushOut(y.acctPrompter) }
func (y fixYesPrompter) menuChoose() bool  { return prMenu(y.acctPrompter) }

// fixProbeAll 은 대상마다 probeVerify 를 workers 개씩 병렬로 합니다 (읽기 전용). 인증 차단기는 쓰지 않습니다
// (todo 는 원래 인증 실패 호스트가 많아 차단기가 나머지를 건너뛰게 됨 — 호스트마다 로그인 1회는 같음).
func fixProbeAll(env *acctEnv, ts []Target, workers int) [][]*acctHost {
	out := make([][]*acctHost, len(ts))
	pg := newAcctProgressOne()
	pg.start(1, "상태 확인", len(ts), "정상", "조치 필요")
	defer pg.stop()
	pool := newPool(workers, len(ts))
	defer pool.done()
	var wg sync.WaitGroup
	for i := range ts {
		wg.Add(1)
		pool.acquire()
		go func(i int) {
			defer func() {
				if v := recover(); v != nil {
					h := newAcctHost(ts[i], "verify")
					h.Status, h.Detail = "INTERNAL_ERROR", fmt.Sprint("내부 오류: ", v)
					out[i] = []*acctHost{h}
				}
				pool.release()
				wg.Done()
			}()
			out[i] = env.probeVerify(ts[i])
			ok := true
			for k, h := range out[i] {
				ok = ok && (k == 0 && h.Status == acctPrimaryOK || k > 0 && verifyUser2Text(h) == "OK")
			}
			if ok {
				pg.add(acctTagOK)
			} else {
				pg.add(acctTagFail)
			}
		}(i)
	}
	wg.Wait()
	return out
}

// fixPool 은 칸마다 fn 을 부릅니다 (runAcctPool 웜업: 처음 10대 중 절반 이상 실패면 나머지는 건너뜀).
func fixPool(cells []*acctHost, workers int, fn func(*acctHost)) {
	if len(cells) == 0 {
		return
	}
	pg := newAcctProgressOne()
	pg.start(1, "비밀번호 재설정", len(cells), "성공", "실패")
	defer pg.stop()
	runAcctPool(len(cells), workers, acctWarmup,
		func(i int) string {
			fn(cells[i])
			if st := cells[i].Status; st == acctPassReset || st == acctWouldReset {
				pg.add(acctTagOK)
			} else {
				pg.add(acctTagFail)
			}
			if cells[i].Status == acctResetFail {
				return acctRejected // 웜업에서 실패로 센다
			}
			return cells[i].Status
		},
		func(i int) {
			pg.add(acctTagSkip)
			cells[i].Rollback = "-"
			cells[i].Status = acctSkippedWarmup
			cells[i].Detail = "웜업(처음 10대)에서 실패가 많아 중단 — 원인 확인 후 다시 실행"
		})
}

// 조치 칸 판정 (fixCellsVerdict).
const (
	fixVOK   = "ok"   // 모두 성공 상태 → 다시 확인
	fixVPlan = "plan" // dry-run 계획
	fixVSkip = "skip" // 웜업 중단으로 시도하지 않음
	fixVFail = "fail"
)

// fixCellsVerdict 는 조치 칸들의 판정과 사유(실패·계획·건너뜀)입니다.
func fixCellsVerdict(cells []*acctHost) (string, string) {
	var plans []string
	for _, c := range cells {
		if c.Status == acctSkippedWarmup {
			return fixVSkip, "시도하지 않음 — " + orDefault(sanitizeDetail(c.Detail), "웜업 중단")
		}
	}
	for _, c := range cells {
		switch c.Status {
		case acctCreated, acctRoleUpdated, acctPassReset:
			continue
		case acctExists:
			if c.spec != nil && c.spec.Second { // user2 가 이미 있음 — user2 쪽은 할 일이 없었음
				continue
			}
		case acctWouldCreate, acctWouldRoleUpdate, acctWouldReset:
			plans = append(plans, sanitizeDetail(c.User)+" "+c.Status)
			continue
		}
		return fixVFail, strings.TrimSpace(sanitizeDetail(c.User) + " " + c.Status + ": " + orDefault(sanitizeDetail(c.Detail), "-"))
	}
	if len(plans) > 0 {
		return fixVPlan, strings.Join(plans, ", ")
	}
	return fixVOK, ""
}

// fixOKText 는 성공 줄의 사유 칸입니다 (한 일 요약).
func fixOKText(cells []*acctHost) string {
	var parts []string
	for _, c := range cells {
		if c.Status == acctExists {
			continue
		}
		parts = append(parts, sanitizeDetail(c.User)+" "+c.Status)
	}
	return strings.Join(parts, ", ") + " — 다시 확인 OK"
}

func fixRowsOf(plans []*fixPlan) []fixRow {
	out := make([]fixRow, len(plans))
	for i, pl := range plans {
		out[i] = pl.row
	}
	return out
}

// ---- 출력 ----

// padDisp 는 표시 폭(한글 2칸) 기준으로 오른쪽을 공백으로 채웁니다.
func padDisp(s string, width int) string {
	if d := width - dispWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func fixPaint(p painter, res, s string) string {
	switch res {
	case fixResOK:
		return p.green(s)
	case fixResFail:
		return p.red(s)
	case fixResHold:
		return p.yellow(s)
	}
	return s
}

// printFixTable 은 케이스별로 묶어 "호스트 IP 케이스 조치 [결과] 사유" 표를 출력합니다 (묶음마다 max 대까지, 0 이면 20).
// 폭은 표시 폭으로 맞추고 색은 맞춘 뒤에 칠합니다 (색 코드가 정렬을 깨지 않게).
func printFixTable(w io.Writer, rows []fixRow, p painter, max int, withResult bool) {
	if max <= 0 {
		max = 20
	}
	cols := []string{"호스트", "IP", "케이스", "조치"}
	if withResult {
		cols = append(cols, "결과")
	}
	cols = append(cols, "사유")
	cell := func(r fixRow) []string {
		c := []string{sanitizeDetail(r.Host), acctDash(r.IP), r.CaseText, r.Action}
		if withResult {
			c = append(c, r.Result)
		}
		return append(c, orDefault(sanitizeDetail(r.Detail), "-"))
	}
	wd := make([]int, len(cols)-1) // 마지막 칸(사유)은 맞추지 않음
	for i := range wd {
		wd[i] = dispWidth(cols[i])
	}
	for _, r := range rows {
		for i, s := range cell(r)[:len(wd)] {
			if d := dispWidth(s); d > wd[i] {
				wd[i] = d
			}
		}
	}
	line := func(c []string, res string) string {
		var b strings.Builder
		b.WriteString("  ")
		for i, s := range c {
			if i < len(wd) {
				s = padDisp(s, wd[i]) + "  "
			}
			if withResult && i == 4 {
				s = fixPaint(p, res, s)
			}
			b.WriteString(s)
		}
		return strings.TrimRight(b.String(), " ")
	}
	by := map[int][]fixRow{}
	for _, r := range rows {
		by[r.Case] = append(by[r.Case], r)
	}
	for _, cs := range fixCaseOrder {
		rs := by[cs]
		if len(rs) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s (%d대)\n", fixTitle(cs, rs), len(rs))
		fmt.Fprintln(w, line(cols, ""))
		for i, r := range rs {
			if i >= max {
				fmt.Fprintf(w, "  ... 외 %d대 (account_fix_*.tsv 참고)\n", len(rs)-max)
				break
			}
			fmt.Fprintln(w, line(cell(r), r.Result))
		}
	}
}

// fixSummary 는 "성공 N / 실패 N / 보류 N / 통신불가 N" 요약줄입니다 (미조치·확인불가·계획은 있을 때만 덧붙임).
func fixSummary(r fixResult, p painter) string {
	s := fmt.Sprintf("\n%s / %s / %s / 통신불가 %d",
		p.green(fmt.Sprintf("성공 %d", r.Count(fixResOK))), p.red(fmt.Sprintf("실패 %d", r.Count(fixResFail))),
		p.yellow(fmt.Sprintf("보류 %d", r.Count(fixResHold))), r.Count(fixResUnreach))
	for _, x := range []string{fixResSkip, fixResUnknown, fixResPlan} {
		if n := r.Count(x); n > 0 {
			s += fmt.Sprintf(" / %s %d", x, n)
		}
	}
	return s
}

// writeFixTSV 는 account_fix_<YYYYmmdd_HHMMSS>.tsv 를 씁니다 (0600). 열: host ip case action result detail.
func writeFixTSV(dir string, rows []fixRow, now time.Time) (string, error) {
	var out [][]string
	for _, r := range rows {
		out = append(out, []string{acctDash(r.Host), acctDash(r.IP), strconv.Itoa(r.Case) + ":" + r.CaseText, acctDash(r.Action), r.Result, acctDash(sanitizeDetail(r.Detail))})
	}
	p := filepath.Join(dir, "account_fix_"+now.Format("20060102_150405")+".tsv")
	return p, writeTSV(p, []string{"host", "ip", "case", "action", "result", "detail"}, out)
}

// writeFixHold 는 보류 파일을 다시 씁니다: 이전 보류 호스트 중 이번에 성공하지 않은 것 + 이번에 보류한 것.
// 남은 호스트가 없으면 파일을 지웁니다. 형식은 todo 와 같은 탭 구분 "host ip 상태 detail" (0600, 임시파일+rename).
func writeFixHold(dir string, all []fixEntry, plans []*fixPlan) error {
	type line struct{ key, input, ip, st, det string }
	var keep []line
	seen := map[string]bool{}
	cur := map[string]*fixPlan{}
	for _, pl := range plans {
		cur[pl.row.Key] = pl
	}
	for _, e := range all {
		if !e.Hold || seen[e.Key] {
			continue
		}
		if pl := cur[e.Key]; pl != nil {
			if pl.row.Result == fixResOK {
				continue
			}
			if pl.row.Case != fixCaseUnreach && pl.row.Case != fixCaseUnknown {
				keep = append(keep, line{e.Key, e.Input, pl.row.IP, pl.st, pl.det})
				seen[e.Key] = true
				continue
			}
		}
		keep = append(keep, line{e.Key, e.Input, e.IP, orDefault(e.Result, acctResLogin), e.Detail})
		seen[e.Key] = true
	}
	for _, pl := range plans {
		if pl.row.Result == fixResHold && !seen[pl.row.Key] {
			keep = append(keep, line{pl.row.Key, pl.row.Key, pl.row.IP, pl.st, pl.det})
			seen[pl.row.Key] = true
		}
	}
	p := filepath.Join(dir, acctHoldName)
	if len(keep) == 0 {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	sort.SliceStable(keep, func(i, j int) bool { return keep[i].key < keep[j].key })
	var b strings.Builder
	b.WriteString(acctHoldHeader + "\n")
	b.WriteString("# host\tip\t상태\tdetail\n")
	for _, l := range keep {
		b.WriteString(acctClean(l.input) + "\t" + acctDash(l.ip) + "\t" + acctDash(l.st) + "\t" + acctDash(sanitizeDetail(l.det)) + "\n")
	}
	return writeFileAtomic(p, []byte(b.String()), 0o600)
}

// dropHoldKeys 는 보류 파일에서 keys 에 든 호스트 줄을 뺍니다 (남은 호스트가 없으면 파일을 지움). 주석 줄은 그대로 둡니다.
func dropHoldKeys(dir string, keys map[string]bool) error {
	p := filepath.Join(dir, acctHoldName)
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var b strings.Builder
	left := 0
	for _, raw := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line != "" && !strings.HasPrefix(line, "#") {
			if f := strings.Fields(line); len(f) > 0 && keys[normalizeAcctKey(f[0])] {
				continue
			}
			left++
		}
		b.WriteString(raw + "\n")
	}
	if left == 0 {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return writeFileAtomic(p, []byte(b.String()), 0o600)
}

// ---- user1 비밀번호 재설정 (케이스 4) ----

// resetUser1Pass 는 user1 칸 h 의 비밀번호를 rf.conf 벤더 관리자 세션으로 pass.enc 값으로 재설정합니다 (Op="reset1").
// resetUser2Pass 와 같은 순서(관리자 로그인 → 목록 → AllowAccountTarget → AccountPatch {"Password"} → user1 로그인 1회 확인)이고
// 되돌리지 않습니다 (옛 비밀번호는 원래 로그인되지 않던 값). 이름이 정확히 같은 계정만, rf.conf 관리자 계정 이름이 user1 과 같으면
// 바꾸지 않습니다 (관리자 자신의 비밀번호를 바꾸게 됨). rf.conf 에 그 벤더 관리자가 없으면 RESET_FAIL. 비밀번호는 어떤 필드에도 넣지 않습니다.
func (e *acctEnv) resetUser1Pass(h *acctHost) {
	h.Op, h.Rollback = "reset1", "-"
	t := h.Target
	if t.Err != "" {
		h.Status = t.Err
		return
	}
	sp := e.accounts()[0]
	h.User = sp.User
	be := *e
	be.admin = nil // 항상 rf.conf 벤더 관리자
	c, vendor, err := be.openAdmin(t)
	defer func() {
		_ = c.Close()
		h.Stats = c.Stats()
	}()
	if err != nil {
		if vendor != "" {
			if _, _, ok := e.fb.forTarget(t).lookup(vendor); !ok {
				h.Status, h.Detail = acctResetFail, "rf.conf 에 "+vendorLabel(vendor)+" 관리자 계정 없음"
				return
			}
		}
		h.setErr(err)
		h.Detail = "rf.conf 관리자 계정으로 로그인되지 않아 재설정하지 않음 (" + h.Detail + ")"
		return
	}
	c.AddSecret(e.password)
	c.AddSecret(sp.Pass)
	h.Source = credFallback
	h.Vendor, h.Model = lightInfo(c)
	if vendor == "" { // 서버별 계정으로 붙어 ServiceRoot 로는 벤더를 몰랐을 때: 로그인 뒤 확인한 값
		vendor = h.Vendor
	}
	if why := e.keepReason(t, vendor, sp.User); why != "" {
		h.Status, h.Detail = acctResetFail, why
		return
	}
	members, err := listAccounts(c, accountsCollection(c))
	if err != nil {
		h.setErr(err)
		return
	}
	m := findAccountExact(members, sp.User)
	if m == nil {
		h.Status, h.Detail = acctNoAccount, "이름이 정확히 같은 계정이 없음 — 재설정하지 않음"
		return
	}
	h.Method = "PATCH " + m.Path
	if e.dryRun {
		h.Status = acctWouldReset
		h.Detail = `요청 본문(비밀번호 제외): PATCH ` + m.Path + ` {"Password":"*****"}`
		return
	}
	if err := c.AllowAccountTarget(m.Path); err != nil {
		h.Status, h.Detail = acctRejected, "내부 오류: "+err.Error()
		return
	}
	st, _, perr := c.AccountPatch(m.Path, map[string]interface{}{"Password": sp.Pass})
	if perr != nil {
		if st >= 200 && st < 300 {
			h.Status = acctVerifyUnknown
			h.Detail = "BMC 가 HTTP " + strconv.Itoa(st) + " 로 받았으나 응답을 끝까지 못 받음 — 재설정됐을 수 있음, 수동 확인"
			return
		}
		h.Status, h.Detail = acctRejected, writeBrief(st, perr)
		if s2, _ := errStatus(perr); s2 == StatusAuthFail {
			h.Status = StatusAuthFail
		}
		return
	}
	verr := e.verifyLogin(t, sp.User, sp.Pass)
	if verr == nil {
		h.Status = acctPassReset
		return
	}
	if vst, _ := errStatus(verr); vst == StatusAuthFail {
		h.Status = acctResetFail
		h.Detail = "재설정했으나 로그인 실패 — 계정이 비활성·잠금일 수 있음, BMC 에서 확인 (옛 비밀번호는 원래 안 되던 값이라 되돌리지 않음)"
		return
	}
	h.Status = acctVerifyUnknown
	h.Detail = "재설정은 했으나 검증 로그인을 통신 오류로 하지 못함 (" + errBrief(verr) + ") — 수동 확인"
}

// ---- 명령 ----

// cmdAccountFix 는 account fix 입니다: 툴 폴더의 todo·보류 파일 → 준비 → runAccountFix. 결과 파일은 툴 폴더에 씁니다.
func cmdAccountFix(co *commonOpts, af *accountFlags) error {
	dir := acctHome(co.conf)
	// cron 점검과 같은 잠금 — 두 쪽이 상태 파일·todo 를 동시에 다시 쓰지 않게 한다 (실행 중이면 종료코드 1).
	release, ok, lerr := acctCronLock(dir)
	if lerr != nil {
		return fmt.Errorf("잠금 파일: %w", lerr)
	}
	if !ok {
		msg := "cron 점검이 실행 중입니다"
		if pid := cronLockPID(filepath.Join(dir, "state", acctLockFile)); pid > 0 {
			msg += fmt.Sprintf(" (PID %d)", pid)
		}
		return errors.New(msg + " — 끝난 뒤 다시 실행하십시오")
	}
	defer release()
	es, _, err := readFixEntries(dir)
	if err != nil {
		return err
	}
	if len(es) == 0 {
		fmt.Println("조치할 호스트가 없습니다 (mgmt_account.log 확인)")
		return nil
	}
	inputs := make([]string, len(es))
	for i, e := range es {
		inputs[i] = e.Input
	}
	co.targetsPaste = true
	rc, err := prepare(co, strings.Join(inputs, "\n"), "")
	if err != nil {
		return err
	}
	nameTargets(rc.Targets, co.hosts, co.user, newColReader(dir, af.yes || af.noPrompt, os.Stdout))
	if af.user2 && rc.Conf.User2 == "" {
		return errors.New("bios.conf 에 user2 가 없습니다 — user2= 를 적고 bash encrypt.sh 2 로 pass2.enc 를 만드십시오 (user1 만 조치하려면 -user2 없이)")
	}
	// -user2 가 없으면 user1 만 다시 확인·조치합니다 (user2 케이스 2·3 없음, user1 이 정상이면 "이미 정상" 으로 todo 에서 빠짐).
	rc, env, err := acctScopeEnv(rc, co.dryRun, af.user2, af.role)
	if err != nil {
		return err
	}
	af.color = useColor()
	ids := acctSpecsText(env.accounts())
	if !af.user2 {
		ids += " — user1 만 확인·조치 (user2 도 하려면 -user2)"
	}
	if !af.role {
		ids += ", 권한 비교 없음 (-role)"
	}
	fmt.Printf("설정: %s (id=%s%s)\n", co.conf, ids, dryText(co.dryRun))
	fmt.Printf("툴 폴더: %s\n", filepath.ToSlash(dir))
	if rc.Fallback == nil || len(rc.Fallback.vendors()) == 0 {
		fmt.Println("※ rf.conf 에 벤더 관리자 계정이 없습니다 — user1 없음은 관리자 직접 입력으로만, user1 비밀번호 재설정은 할 수 없습니다.")
	}
	_, err = runAccountFixLoop(rc, env, af, dir, newTermPrompter(os.Stdin, uiOut(os.Stdout), af.stdinOK))
	return err
}
