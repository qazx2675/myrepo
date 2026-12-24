//go:build acctonly

package main

// 두 번째 공용 계정(user2) 실제 로그인 확인·재설정.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// user2 로그인 확인·재설정 결과 상태 (대문자 문자열은 여기 상수만 쓴다).
const (
	acctLoginOK      = "LOGIN_OK"      // user2 로그인 성공
	acctLoginFail    = "LOGIN_FAIL"    // user2 가 목록에 있으나 로그인 거부(AUTH_FAIL) — 재설정 대상
	acctLoginUnknown = "LOGIN_UNKNOWN" // 통신 오류 등으로 로그인 여부를 모름 — 재설정 대상 아님
	acctPassReset    = "PASS_RESET"    // user2 비밀번호를 재설정하고 로그인까지 확인함
	acctWouldReset   = "WOULD_RESET"   // -dry-run: 재설정할 예정
	acctResetFail    = "RESET_FAIL"    // 재설정했으나 로그인 실패 (비활성·잠금일 수 있음)
)

// probeVerify 는 probeCreateAll 로 1순위 계정 점검과 계정 목록 확인을 한 뒤, user2 가 목록에 있으면
// (PRESENT 또는 NEED_ROLE_UPDATE) user2 로 로그인을 호스트당 1회만 시도해 hs[1].Login 에 남깁니다.
// 로그인 거부(AUTH_FAIL)만 LOGIN_FAIL 이고, 타임아웃·TLS 같은 통신 오류는 LOGIN_UNKNOWN 입니다 (계정 잠금 방지로 재시도 없음).
// user2 가 설정에 없으면 probeCreateAll 과 같습니다. 비밀번호는 어떤 필드에도 넣지 않습니다.
func (e *acctEnv) probeVerify(t Target) []*acctHost {
	hs := e.probeCreateAll(t)
	if len(hs) < 2 {
		return hs
	}
	h := hs[1]
	if h.spec == nil || (h.Status != acctPresent && h.Status != acctNeedRoleUpdate) {
		return hs
	}
	if h.disabled {
		return hs // 비활성 계정은 로그인해 봐야 거부되고 인증 실패 기록만 늘어난다 (잠금 방지)
	}
	err := e.verifyLogin(t, h.spec.User, h.spec.Pass)
	switch {
	case err == nil:
		h.Login = acctLoginOK
	default:
		if st, _ := errStatus(err); st == StatusAuthFail {
			h.Login = acctLoginFail
		} else {
			h.Login, h.Detail = acctLoginUnknown, "로그인 여부를 확인하지 못함: "+errBrief(err)
		}
	}
	return hs
}

// resetUser2Pass 는 user2 칸 h(h.spec = user2)의 비밀번호를 1순위 계정 세션으로 pass2.enc 값으로 재설정합니다.
// changeOnHost 와 같은 순서(1순위 로그인 → 목록 → AllowAccountTarget → AccountPatch → 검증 로그인 1회)이되 되돌리지 않습니다
// (옛 비밀번호는 원래 로그인되지 않던 값). 본문은 허용목록에 있는 {"Password"} 만 보내고 Enabled·잠금은 건드리지 않습니다.
// 이름이 정확히 같은 계정(findAccountExact)이 없으면 재설정하지 않습니다. 비밀번호는 어떤 필드에도 넣지 않습니다.
func (e *acctEnv) resetUser2Pass(h *acctHost) {
	h.Op, h.Rollback = "reset", "-"
	t := h.Target
	if t.Err != "" {
		h.Status = t.Err
		return
	}
	if h.spec == nil {
		h.Status, h.Detail = acctRejected, "내부 오류: 재설정할 계정(user2)이 정해지지 않음"
		return
	}
	sp := *h.spec
	if h.User == "" {
		h.User = sp.User
	}
	c := NewClient(e.opts(t, e.conf.User, e.password, ModeAccount, e.conf.Retries))
	defer func() {
		_ = c.Close()
		h.Stats = c.Stats()
	}()
	if err := c.Login(); err != nil {
		h.setErr(err)
		h.Detail = "1순위 계정으로 로그인되지 않아 재설정하지 않음 (" + h.Detail + ")"
		return
	}
	h.Source = credPrimary
	h.Vendor, h.Model = lightInfo(c)
	c.AddSecret(e.password)
	c.AddSecret(sp.Pass)
	coll := accountsCollection(c)
	members, err := listAccounts(c, coll)
	if err != nil {
		h.setErr(err)
		return
	}
	m := findAccountExact(members, sp.User)
	if m == nil {
		h.Status, h.Detail = acctNoAccount, "이름이 정확히 같은 계정이 없음 — 재설정하지 않음"
		return
	}
	if why := e.keepReason(t, h.Vendor, sp.User); why != "" {
		h.Status, h.Detail = acctResetFail, why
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

// ---- account verify 명령 ----

// verifyUser1Text 는 account_verify.tsv 의 user1 칸 값입니다: OK(1순위 계정으로 접속) / FALLBACK(2순위로만 접속) / 그 밖은 상태.
// -role 로 user1 권한을 비교해 Administrator 계열이 아니면 ROLE(<현재 RoleId>) 입니다.
func verifyUser1Text(h *acctHost) string {
	switch h.Status {
	case acctPrimaryOK:
		if h.u1RoleDiff {
			return "ROLE(" + orDefault(sanitizeDetail(h.curRole), "?") + ")"
		}
		if h.u1RoleErr != "" {
			return "ROLE(?)"
		}
		return "OK"
	case acctNeedCreate:
		return "FALLBACK"
	}
	return h.Status
}

// verifyUser2Text 는 user2 칸 값입니다: OK / FAIL / MISSING(목록에 없음) / UNKNOWN(통신 오류·목록을 못 읽음) / 그 밖은 상태.
// user2 를 확인하지 않았으면(-user2 없음, 칸 없음) "-" 입니다.
func verifyUser2Text(h *acctHost) string {
	switch {
	case h == nil:
		return "-"
	case h.Login == acctLoginOK:
		return "OK"
	case h.Login == acctLoginFail:
		return "FAIL"
	case h.Login == acctLoginUnknown:
		return "UNKNOWN"
	case h.Status == acctNeedCreate && h.Detail == "":
		return "MISSING"
	case h.Status == acctNeedCreate: // 계정 목록을 읽지 못해 없는지 모름
		return "UNKNOWN"
	}
	return h.Status
}

// u2Cell 은 호스트 칸 묶음 g 의 user2 칸입니다 (user1 만 확인했으면 nil).
func u2Cell(g []*acctHost) *acctHost {
	if len(g) < 2 {
		return nil
	}
	return g[1]
}

// writeVerifyResult 는 account_verify.tsv 를 씁니다 (0600). 열: host ip vendor model user1 user2 detail. 비밀번호는 없습니다.
// user1 만 확인했으면 user2 열은 "-" 입니다 (열은 그대로).
func writeVerifyResult(dir string, groups [][]*acctHost) (string, error) {
	f := func(s string) string {
		s = sanitizeDetail(s)
		if s == "" {
			return "-"
		}
		return s
	}
	var rows [][]string
	for _, g := range groups {
		if len(g) < 1 || g[0] == nil || (len(g) > 1 && g[1] == nil) {
			continue
		}
		var det []string
		for _, h := range g {
			if h.Detail != "" && (len(det) == 0 || det[0] != h.Detail) { // user1 실패가 user2 칸에 복사된 경우 한 번만
				det = append(det, h.Detail)
			}
		}
		rows = append(rows, []string{g[0].Target.Hostname, f(g[0].Target.IP), f(g[0].Vendor), f(g[0].Model),
			verifyUser1Text(g[0]), verifyUser2Text(u2Cell(g)), f(strings.Join(det, "; "))})
	}
	p := filepath.Join(dir, "account_verify.tsv")
	return p, writeTSV(p, []string{"host", "ip", "vendor", "model", "user1", "user2", "detail"}, rows)
}

// confirmVerifyCreate 는 access 의 생성 확인입니다: user1 비밀번호가 의심되면 y 대신 서버 수 n 을 입력해야 예.
// 물을 수 없을 때(-no-prompt, 터미널 아님)의 안내는 confirmCreateP 와 같습니다.
func confirmVerifyCreate(pr acctPrompter, what string, n int, suspect bool, af *accountFlags) (bool, error) {
	if !suspect || af.noPrompt || !prInteractive(pr) {
		return confirmCreateP(pr, what, af)
	}
	fmt.Fprintf(pr.Out(), "\n계정을 만들까요? [%s] 재부팅·BIOS 변경은 없습니다.\n", what)
	return confirmCount(pr, "만들", n), nil
}

// confirmReset 은 user2 비밀번호 재설정 여부를 묻습니다 (기본 N: 빈 입력·n·-no-prompt·터미널 아님 = 하지 않음).
func confirmReset(in *os.File, w io.Writer, n int, user2 string, af *accountFlags) (bool, error) {
	return confirmResetP(newTermPrompter(in, w, af.stdinOK), n, user2, af)
}

// confirmResetP 는 confirmReset 의 질문·출력을 pr 로 합니다.
func confirmResetP(pr acctPrompter, n int, user2 string, af *accountFlags) (bool, error) {
	w := pr.Out()
	if af.noPrompt {
		fmt.Fprintln(w, "\n-no-prompt 이므로 묻지 않고 종료합니다 (아무것도 재설정하지 않음).")
		return false, nil
	}
	if !prInteractive(pr) {
		fmt.Fprintf(w, "\n%s (아무것도 재설정하지 않음).\n", msgNonInteractive)
		return false, nil
	}
	prFlushInput(pr) // 앞에서 눌러 둔 Enter 가 기본 N 으로 읽히지 않게 비운다 (터미널)
	ok, err := pr.Confirm(fmt.Sprintf("\n1순위 계정으로 로그인해 %s 의 비밀번호를 pass2.enc 값으로 재설정할까요? [%d대] 재부팅·BIOS 변경은 없습니다.", sanitizeDetail(user2), n), false)
	if err != nil {
		return false, nil
	}
	return ok, nil
}

// printVerifyHosts 는 "이름 IP 사유" 목록을 max 대까지 출력합니다.
func printVerifyHosts(w io.Writer, hs []*acctHost, max int, note func(h *acctHost) string) {
	for i, h := range hs {
		if max >= 0 && i >= max {
			fmt.Fprintf(w, "  ... 외 %d대 (account_verify.tsv 참고)\n", len(hs)-max)
			return
		}
		fmt.Fprintf(w, "  %-28s %-15s %s\n", shownName(h.Target), orDefault(sanitizeDetail(h.Target.IP), "-"), note(h))
	}
}

// runAccountVerify: 접근 확인 → 요약·목록 → [y/N] 생성 → [y/N] user2 비밀번호 재설정 → 결과.
// in·w 는 질문 입력과 화면 출력입니다 (cmdAccount 는 os.Stdin·os.Stdout, 시험은 파이프·버퍼).
// env 가 user1 만 확인하면(env.u1Only, -user2 없음) user2 로그인·목록 확인·생성·재설정을 하지 않습니다.
func runAccountVerify(rc *runContext, env *acctEnv, af *accountFlags, dir string, workers int, p painter, in *os.File, w io.Writer) error {
	specs := env.accounts()
	if len(specs) < 2 && !env.u1Only {
		return errors.New("bios.conf 에 user2 가 없습니다 — user2= 를 적고 bash encrypt.sh 2 로 pass2.enc 를 만드십시오")
	}
	withU2 := len(specs) > 1
	user1, user2 := specs[0].User, ""
	if withU2 {
		user2 = specs[1].User
	}
	var targets []Target // Cisco XML 대상은 확인·생성하지 않는다
	for _, t := range rc.Targets {
		if !t.XML {
			targets = append(targets, t)
		}
	}
	if k := len(rc.Targets) - len(targets); k > 0 {
		fmt.Fprintf(w, "Cisco XML 대상 %d대는 확인하지 않습니다.\n", k)
	}
	n := len(targets)

	// 1. 접근 확인
	groups := make([][]*acctHost, n) // 호스트마다 [user1 칸, user2 칸] (user1 만 확인하면 [user1 칸])
	if withU2 {
		fmt.Fprintf(w, "\n[1/3] 접근 확인 중 (읽기 전용, 계정마다 호스트당 로그인 1회 — 1순위 계정이 안 되면 2순위 계정 1회)\n")
	} else {
		fmt.Fprintf(w, "\n[1/2] 접근 확인 중 (읽기 전용, user1 만 호스트당 로그인 1회 — 1순위 계정이 안 되면 2순위 계정 1회, user2 는 -user2 로 확인)\n")
	}
	pg := newAcctProgressOne()
	pg.start(1, "로그인 확인", n, "정상", "실패")
	defer pg.stop()
	sweepHosts(n, workers, rc.Conf.AuthFailStop,
		func(i int) hostOutcome {
			groups[i] = env.probeVerify(targets[i])
			h := groups[i][0]
			if h.Status == acctPrimaryOK && (len(groups[i]) < 2 || verifyUser2Text(groups[i][1]) == "OK") {
				pg.add(acctTagOK)
			} else {
				pg.add(acctTagFail)
			}
			switch {
			case h.Status == StatusAuthFail:
				return outAuthFail
			case h.Target.Err != "":
				return outNone
			case h.Source != "":
				return outLoggedIn
			}
			return outOther
		},
		func(i int) {
			groups[i] = newCreateHosts(targets[i], specs)
			for _, h := range groups[i] {
				h.Status = StatusSkippedAuthStop
			}
			pg.add(acctTagSkip)
		})
	pg.stop()

	if af.stateDir != "" {
		ts, gs := targets, groups // 같은 서버를 다른 이름으로 다시 적은 줄(dup)의 상태도 함께 갱신한다
		at := map[string]int{}
		for i, t := range targets {
			at[serverKey(t)] = i
		}
		for _, d := range af.dup {
			if i, ok := at[serverKey(d)]; ok {
				ts, gs = append(ts[:len(ts):len(ts)], d), append(gs[:len(gs):len(gs)], groups[i])
			}
		}
		syncVerifyOK(af.stateDir, ts, gs, w)
	}

	// 2. 요약·목록·결과 파일
	var c1 struct{ ok, fb, auth, other, role, roleUnk int }
	var c2 struct{ ok, fail, missing, unknown int }
	var bad []*acctHost // 접근이 안 되는 호스트 (user1 칸 기준 목록 행)
	for _, g := range groups {
		switch g[0].Status {
		case acctPrimaryOK:
			c1.ok++
			if g[0].u1RoleDiff {
				c1.role++
			} else if g[0].u1RoleErr != "" {
				c1.roleUnk++
			}
		case acctNeedCreate:
			c1.fb++
		case StatusAuthFail:
			c1.auth++
		default:
			c1.other++
		}
		u2 := "OK" // user1 만 확인하면 user2 는 따지지 않는다
		if withU2 {
			u2 = verifyUser2Text(g[1])
			switch u2 {
			case "OK":
				c2.ok++
			case "FAIL":
				c2.fail++
			case "MISSING":
				c2.missing++
			default:
				c2.unknown++
			}
		}
		if g[0].Status != acctPrimaryOK || g[0].u1RoleDiff || g[0].u1RoleErr != "" || u2 != "OK" {
			bad = append(bad, g[0])
		}
	}
	fmt.Fprintf(w, "\n접근 확인 결과 (%d대)\n", n)
	fmt.Fprintf(w, "  user1(%s) 정상 %d / 2순위로만 %d / 로그인 거부 %d / 그 밖 %d\n", sanitizeDetail(user1), c1.ok, c1.fb, c1.auth, c1.other)
	if env.u1Role {
		fmt.Fprintf(w, "  user1 권한(-role): Administrator 아님 %d / 확인 못 함 %d — 다르면 BMC 에서 직접 바꾸십시오 (자동 변경 없음)\n", c1.role, c1.roleUnk)
	} else {
		fmt.Fprintln(w, "  권한은 비교하지 않았습니다 (비교하려면 -role)")
	}
	if withU2 {
		fmt.Fprintf(w, "  user2(%s) 정상 %d / 로그인 거부 %d / 계정 없음 %d / 확인 못 함 %d\n", sanitizeDetail(user2), c2.ok, c2.fail, c2.missing, c2.unknown)
	} else {
		fmt.Fprintln(w, "  user2 는 확인하지 않았습니다 (확인하려면 -user2)")
	}
	byHost := map[*acctHost][]*acctHost{}
	for _, g := range groups {
		byHost[g[0]] = g
	}
	if len(bad) > 0 {
		what := "접근이 안 되는 호스트"
		if env.u1Role {
			what = "접근이 안 되거나 user1 권한이 다른(확인 못 한) 호스트"
		}
		fmt.Fprintf(w, "\n%s\n", p.yellow(fmt.Sprintf("※ %s %d대", what, len(bad))))
		printVerifyHosts(w, bad, af.listMax, func(h *acctHost) string {
			g := byHost[h]
			s := "user1=" + verifyUser1Text(g[0])
			d1, d2 := g[0].Detail, ""
			if withU2 {
				s += " user2=" + verifyUser2Text(g[1])
				d2 = g[1].Detail
			}
			if d2 == d1 { // user1 로그인 실패가 user2 칸에도 그대로 복사된 경우 한 번만
				d2 = ""
			}
			if d := sanitizeDetail(strings.TrimSpace(d1 + " " + d2)); d != "" {
				s += "  " + d
			}
			return s
		})
	}
	vpath, werr := writeVerifyResult(dir, groups)
	fmt.Fprintf(w, "\n확인 결과 파일: %s\n", filepath.ToSlash(vpath))
	acctHTTPNotes(w, groups...)
	if len(bad) == 0 {
		if withU2 {
			fmt.Fprintln(w, "모든 호스트에서 두 계정이 로그인됩니다. 할 일이 없습니다.")
		} else {
			fmt.Fprintln(w, "모든 호스트에서 user1 이 로그인됩니다. 할 일이 없습니다.")
		}
		return werr
	}

	// 재설정 대상은 생성 단계에서 칸이 바뀌기 전에 정한다: user1 으로 접속되고 user2 로그인이 거부된 호스트만.
	// user1 이 2순위로만 붙은 호스트는 재설정에 쓸 1순위 세션이 없다. user1 만 확인하면 재설정 대상이 없다.
	var resets, blocked []*acctHost
	for _, g := range groups {
		if !withU2 || g[1].Login != acctLoginFail {
			continue
		}
		if g[0].Status == acctPrimaryOK {
			cp := *g[1] // 생성 단계의 칸(NEED_ROLE_UPDATE 등)과 결과가 섞이지 않게 복사본으로 재설정
			resets = append(resets, &cp)
		} else {
			blocked = append(blocked, g[1])
		}
	}

	var done [][]*acctHost // 실제로 처리한 호스트별 계정 칸 (결과 파일·결과 요약)

	// 3. 없는 계정 생성 (user1 접속 불가 → rf.conf 2순위, 그것도 안 되면 관리자 직접 입력)
	need := needCreateGroups(groups)
	var manual []*hostCheck
	for _, g := range groups {
		if g[0].Status == StatusAuthFail {
			manual = append(manual, &hostCheck{Target: g[0].Target, Status: StatusAuthFail, Detail: g[0].Detail})
		}
	}
	// user1 비밀번호 오입력이 의심되면 y 대신 서버 수를 받는다 (틀린 비밀번호로 user1 을 만들면 다음 실행의 의심 판정까지 풀린다).
	suspect := false
	if len(need)+len(manual) > 0 {
		var m map[string]*acctState
		if af.toolDir != "" && !af.noPrompt { // -no-prompt 는 만들지 않으므로 목록에 없는 서버에 로그인해 보지 않는다
			var err error
			if m, err = loadAcctState(acctStatePath(af.toolDir)); err != nil {
				fmt.Fprintln(w, "경고: 상태 파일을 읽지 못했습니다: "+err.Error())
			}
		}
		suspect = verifyPassSuspect(w, env, groups, m, rc.Conf.AuthFailStop)
	}
	createStep := "[2/3]"
	if !withU2 {
		createStep = "[2/2]"
	}
	if len(need) > 0 {
		fmt.Fprintf(w, "\n%s 없는 계정 생성\n", createStep)
		if err := env.askUser2Roles(in, w, need, af); err != nil {
			fmt.Fprintln(w, "계정을 만들지 않습니다: "+err.Error())
			need = nil
		}
	}
	if len(need) > 0 {
		var needFB, needU2 [][]*acctHost
		for _, g := range need {
			if g[0].Source == credPrimary {
				needU2 = append(needU2, g) // 1순위 계정으로 접속한 호스트 → user2 만 만들거나 권한만 바꿈
			} else {
				needFB = append(needFB, g)
			}
		}
		what := createWhat(need)
		fmt.Fprintf(w, "\n만들 계정: %s (서버 %d대)\n", what, len(need))
		printAcctTargets(w, flattenAcct(need), af.listMax)
		proceed := true
		if env.dryRun {
			fmt.Fprintln(w, "dry-run: 위는 만들 계획입니다 (BMC 에 쓰지 않음).")
		} else {
			ok, err := confirmVerifyCreate(newTermPrompter(in, w, af.stdinOK), what, len(need), suspect, af)
			if err != nil {
				return err
			}
			if !ok {
				fmt.Fprintln(w, "계정을 만들지 않습니다.")
				proceed = false
			}
		}
		if proceed {
			createHosts(env, needFB, workers)
			if len(needU2) > 0 {
				pe := *env
				pe.admin = &fallbackAcct{user: specs[0].User, pass: specs[0].Pass}
				createHosts(&pe, needU2, workers)
			}
			done = append(done, need...)
		}
	}
	if len(manual) > 0 {
		if len(need) == 0 {
			fmt.Fprintf(w, "\n%s 없는 계정 생성\n", createStep)
		}
		// manualCreate 의 "위 N대" 안내가 가리킬 목록 (생성 대상 목록과 헷갈리지 않게 따로 보여 준다)
		fmt.Fprintf(w, "\n%s\n", p.yellow(fmt.Sprintf("※ 1순위 계정(%s)이 거부되고 rf.conf 로도 만들 수 없는 호스트 %d대 — 관리자 계정을 직접 입력해 만들 수 있습니다", sanitizeDetail(specs[0].User), len(manual))))
		for i, h := range manual {
			if i >= af.listMax {
				fmt.Fprintf(w, "  ... 외 %d대\n", len(manual)-i)
				break
			}
			fmt.Fprintf(w, "  %-28s %s\n", shownName(h.Target), orDefault(sanitizeDetail(h.Target.IP), "-"))
		}
		pr := newTermPrompter(in, w, af.stdinOK)
		if suspect && !env.dryRun && !af.noPrompt && prInteractive(pr) && !confirmCount(pr, "user1 을 만들", len(manual)) {
			fmt.Fprintln(w, "계정을 만들지 않습니다.")
		} else {
			done = append(done, manualCreate(env, manual, af, env.dryRun, pr, p, workers)...)
		}
	}

	// 4. user2 비밀번호 재설정
	if len(resets)+len(blocked) > 0 {
		fmt.Fprintf(w, "\n[3/3] %s 비밀번호 재설정\n", sanitizeDetail(user2))
	}
	if len(blocked) > 0 {
		fmt.Fprintf(w, "%s\n", p.yellow(fmt.Sprintf("※ %s 로그인이 안 되지만 1순위 계정(%s)으로 접속되지 않아(2순위로만 접속) 비밀번호를 재설정할 수 없는 호스트 %d대 — 1순위 계정을 만든 뒤 auth_info verify 를 다시 실행하십시오.",
			sanitizeDetail(user2), sanitizeDetail(user1), len(blocked))))
		printVerifyHosts(w, blocked, af.listMax, func(*acctHost) string { return "" })
	}
	if len(resets) > 0 {
		fmt.Fprintf(w, "\n%s 로그인이 거부되는 호스트 %d대:\n", sanitizeDetail(user2), len(resets))
		printVerifyHosts(w, resets, af.listMax, func(*acctHost) string { return "" })
		proceed := true
		if env.dryRun {
			fmt.Fprintln(w, "dry-run: 위는 재설정할 계획입니다 (BMC 에 쓰지 않음).")
		} else {
			ok, err := confirmReset(in, w, len(resets), user2, af)
			if err != nil {
				return err
			}
			if !ok {
				fmt.Fprintln(w, "비밀번호를 재설정하지 않습니다.")
				proceed = false
			}
		}
		if proceed {
			runAcctPool(len(resets), workers, acctWarmup,
				func(i int) string {
					env.resetUser2Pass(resets[i])
					return resets[i].Status
				},
				func(i int) {
					resets[i].Op, resets[i].Rollback = "reset", "-"
					resets[i].Status = acctSkippedWarmup
					resets[i].Detail = "웜업(처음 10대)에서 실패가 많아 중단 — 원인 확인 후 다시 실행"
				})
			for _, h := range resets {
				done = append(done, []*acctHost{h})
			}
		}
	}

	// 5. 결과
	if len(done) == 0 {
		return werr
	}
	fmt.Fprintln(w)
	writeAcctReport(w, flattenAcct(done), af.listMax, p)
	path, err := writeAcctResult(dir, flattenAcct(done))
	fmt.Fprintf(w, "\n계정 작업 결과 파일: %s\n", filepath.ToSlash(path))
	acctHTTPNotes(w, done...)
	printAcctDisclaimer(w, "create", env.dryRun)
	if err == nil {
		err = werr
	}
	return err
}

// syncVerifyOK 는 verify -from 으로 다시 확인해 정상(OK)인 호스트를 상태 파일에 반영합니다:
// 확인 날짜 오늘·결과 OK·실패 횟수 0·제안 중지 해제, todo·보류 파일에서 뺌. 정상이 아닌 결과는 건드리지 않습니다
// (cron 만 이상 상태를 기록). 수동 조치 안내의 "조치 후 확인: auth_info verify -from mgmt_account_todo.txt" 가
// 실제로 제안 중지를 풀어야 cron 의 다음 확인(최대 30일 뒤)까지 기다리지 않습니다. cron 이 실행 중이면 건너뜁니다.
func syncVerifyOK(dir string, targets []Target, groups [][]*acctHost, w io.Writer) {
	release, ok, err := acctCronLock(dir)
	if err != nil || !ok {
		fmt.Fprintf(w, "※ cron 점검이 실행 중이거나 잠금을 잡지 못해 상태 파일은 갱신하지 않습니다.\n")
		return
	}
	defer release()
	statePath := acctStatePath(dir)
	m, err := loadAcctState(statePath)
	if err != nil {
		fmt.Fprintf(w, "※ 상태 파일 %s 을(를) 읽지 못해 갱신하지 않습니다: %v\n", statePath, err)
		return
	}
	now := time.Now()
	okKeys := map[string]bool{}
	okServers, unmuted := map[string]bool{}, map[string]bool{}
	for i, g := range groups {
		if i >= len(targets) || classifyVerify(g) != acctResOK {
			continue
		}
		k := normalizeAcctKey(targets[i].Input)
		st := m[k]
		if st == nil {
			continue
		}
		if st.Muted {
			unmuted[serverKey(targets[i])] = true
		}
		recordAcctResult(m, k, acctResOK, now)
		setAcctInfo(m, k, targets[i].IP, "")
		okKeys[k] = true
		okServers[serverKey(targets[i])] = true
	}
	if len(okKeys) == 0 {
		return
	}
	listed := todoListedKeys(dir)
	var errs []string
	if err := saveAcctState(statePath, m); err != nil {
		errs = append(errs, "상태 저장: "+err.Error())
	}
	if _, err := writeAcctTodo(dir, m, listed); err != nil {
		errs = append(errs, "todo 저장: "+err.Error())
	}
	if err := dropHoldKeys(dir, okKeys); err != nil {
		errs = append(errs, "보류 파일 저장: "+err.Error())
	}
	fmt.Fprintf(w, "상태 파일 갱신: 정상 확인 %d대 (제안 중지 해제 %d대) — %s 에서 뺌\n", len(okServers), len(unmuted), acctTodoName)
	for _, e := range errs {
		fmt.Fprintf(w, "※ %s\n", e)
	}
}
