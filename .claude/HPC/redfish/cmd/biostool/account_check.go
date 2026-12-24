package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// account_check.go 는 점검(biostool check, bios.sh 의 bios) 끝에서 빠진 공용 계정을 만들자고 제안합니다 (Cisco XML 대상은 뺌).
//
//  1. 1순위 계정이 없어 2순위(rf.conf)로 접속한 호스트 → rf.conf 계정으로 1순위 계정을 만듭니다.
//     bios.conf 에 user2 가 있으면 같은 호스트에 두 번째 계정도 함께 만듭니다 (이미 있으면 건너뜀).
//  2. 1순위 계정으로 접속했지만 user2 가 없는 호스트 (bios.conf 에 user2 가 있을 때, 점검 중 같은 세션의 계정 목록 GET 으로 확인)
//     → 1순위 계정으로 로그인해 user2 만 만듭니다. 목록을 읽지 못한 호스트는 추측하지 않고 뺍니다.
//     user2 는 있지만 권한(RoleId)이 설정(user2_role_<vendor>, 없으면 user2_role)과 다른 호스트도 같은 방식으로 권한만 바꿉니다.
//  3. 1순위·2순위 모두 인증 실패(AUTH_FAIL) → 목록을 보여 주고, 운영자가 관리자 ID·비밀번호를 직접 입력하면 그 계정으로
//     호스트마다 1회만 로그인해 없는 계정만 만듭니다. 다른 벤더의 rf.conf 계정은 돌려가며 시험하지 않습니다 (계정 잠금 위험).
//     입력한 계정으로도 로그인되지 않은 호스트는 다시 보여 주고 다른 계정을 받습니다 (최대 manualMaxRounds 번).
//     관리자 ID 를 빈 값으로 넣으면 user1 없는 호스트를 건너뛸지 [y/N] 로 묻고, n 이면 ID 를 다시 받습니다.
//     user2 권한은 로그인 전에 인증 없는 ServiceRoot 로 확인한 벤더로 묻습니다 (resolveVendor).
//  user1 로 로그인된 서버가 한 대도 없고 비밀번호 오입력이 의심되면(checkPassSuspect) 1·2·3 은 Enter·y 대신 서버 수를 입력해야 만듭니다.
//  1·2 의 user2 권한 질문이 실패해도 그 묶음만 만들지 않고 3·4 는 계속합니다.
//
//  4. (user2 설정 시) 1순위 계정으로 접속했고 user2 가 목록에 있는 호스트 → user2 로 로그인을 호스트당 1회만 해 봅니다 (읽기 전용).
//     로그인 거부(LOGIN_FAIL)인 호스트는 목록(최대 10대)과 account_user2_loginfail.txt(0600)로 보여 주고, [y/N] (기본 N) 으로
//     1순위 계정 세션에서 user2 비밀번호를 pass2.enc 값으로 재설정합니다 (PASS_RESET, 재부팅·BIOS 변경 없음).
//     통신 오류 등으로 확인하지 못한 호스트(LOGIN_UNKNOWN)는 경고 한 줄만 내고 건드리지 않습니다. dry-run 이면 WOULD_RESET 계획만 보여 줍니다.
//     결과는 account_result.tsv 에 함께 남고, 재설정만 한 호스트는 다시 점검하지 않습니다. 1·2 단계에서 권한을 바꾼 호스트도 여기서 한 번 더 확인합니다.
//
// 1·2 는 확인 한 번으로 함께 만들고, 3 은 계정을 입력받은 뒤 따로 묻습니다. 기본 응답은 Y 입니다 (빈 입력도 생성).
// 터미널이 아니면 -stdin-ok 없이는 묻지 않고, -no-prompt 면 안내만 합니다. dry-run 이면 1·2 는 계획만 보여 주고 3 은 묻지 않습니다.
// 생성·검증·롤백은 biostool account create 와 같은 코드(createHosts)이고 로그인할 계정만 다릅니다 (acctEnv.admin).
// 직접 입력한 비밀번호는 메모리에서만 쓰며 화면·로그·결과 파일 어디에도 남기지 않습니다.
//
// 결과 폴더에 대상 목록을 따로 남깁니다 (호스트 이름·IP 만, 0600):
//   - account_targets.txt       생성 대상 (2순위 계정으로만 로그인된 호스트)
//   - account_user2_targets.txt user2 생성 대상 (1순위 계정으로 로그인, user2 없음)
//   - account_unfixable.txt     rf.conf 로는 생성 불가 (1순위 인증 실패 + rf.conf 계정도 없거나 거부 → AUTH_FAIL)
//
// 생성한 뒤에는 1순위 계정을 만든(CREATED) 호스트만 1순위 계정으로 다시 점검하고(결과 폴더/recheck/<일시>/),
// 원래 결과와 합쳐 보여 줍니다. dry-run 이면 BMC 에 쓰지 않으므로 다시 점검하지 않습니다.

// 대상 목록 파일 이름 (결과 폴더 안).
const (
	acctTargetsFile   = "account_targets.txt"
	acctUser2File     = "account_user2_targets.txt"
	acctUnfixableFile = "account_unfixable.txt"
	// acctUser2LoginFailFile 은 user2 로그인이 거부된 호스트 목록입니다 (4단계).
	acctUser2LoginFailFile = "account_user2_loginfail.txt"
)

// credManual 은 운영자가 직접 입력한 관리자 계정으로 로그인했다는 표시입니다 (acctHost.Source).
const credManual = "manual"

// manualMaxRounds 는 관리자 계정을 직접 입력받는 최대 횟수입니다. 대상 호스트는 점검에서 이미 1~2회 인증 실패했으므로
// 입력이 틀릴 때마다 호스트마다 실패가 1회씩 늘어 계정 잠금에 가까워집니다.
const manualMaxRounds = 3

// offerAccountCreate 는 check 결과에서 계정이 빠진 호스트를 모아 계정 생성을 제안합니다 (위 1·2·3).
// 대상이 없거나 덤프 읽기면 아무것도 하지 않습니다.
func offerAccountCreate(rc *runContext, run *checkRun, dryRun, noPrompt, stdinOK bool, in *os.File, w io.Writer, o reportOpts) error {
	changed, err := offerAccountCreateP(rc, run, dryRun, noPrompt, newTermPrompter(in, w, stdinOK), o)
	// 바뀐 호스트 전부(user2 만 만든 호스트 포함)를 다시 점검해 원래 결과 파일을 갱신한다 (TUI 는 accountStep 이 TUI 안에서 한다).
	if !dryRun && len(changed) > 0 {
		if rerr := recheckChanged(rc, run, changed, w, o.Color); rerr != nil {
			fmt.Fprintln(w, "경고: 재점검 결과 기록 중 오류: "+rerr.Error())
		}
	}
	return err
}

// offerAccountCreateP 는 offerAccountCreate 와 같은 흐름이며 질문·입력·진행 표시를 pr 로 합니다 (터미널 newTermPrompter, TUI newTUIPrompter).
// changed 는 계정이 만들어졌거나(CREATED) 비밀번호를 다시 정했거나(PASS_RESET) 권한을 바꾼(ROLE_UPDATED) 호스트 전부입니다
// (user2 만 만든 호스트 포함, 처리한 순서·중복 없음).
func offerAccountCreateP(rc *runContext, run *checkRun, dryRun, noPrompt bool, pr acctPrompter, o reportOpts) (changed []Target, err error) {
	if run == nil || run.FromDump != "" {
		return nil, nil
	}
	w := pr.Out()
	defer prFlushOut(pr)
	var fb, u2, unfix, chk2 []*hostCheck
	seen := map[string]bool{} // 같은 서버를 두 이름으로 적었으면 처음 것만 (한 BMC 에 두 번 만들지 않게)
	for _, h := range run.Hosts {
		if h != nil {
			k := serverKey(h.Target)
			if seen[k] {
				continue
			}
			seen[k] = true
		}
		if h != nil && !h.Target.XML && h.Status == "" && h.CredSource == credPrimary && h.user2 == acctPresent && rc.Conf.User2 != "" {
			chk2 = append(chk2, h) // 4단계: user2 가 목록에 있음 → 실제로 로그인되는지 확인 (아래 switch 와 별개로 겹칠 수 있음)
		}
		switch {
		case h == nil || h.Target.XML:
		case h.Status == "" && h.CredSource == credFallback:
			if rc.Fallback != nil {
				fb = append(fb, h)
			}
		case h.Status == "" && h.CredSource == credPrimary && h.user2 == acctNeedCreate && rc.Conf.User2 != "":
			u2 = append(u2, h)
		case h.Status == "" && h.CredSource == credPrimary && h.user2 == acctPresent && rc.Conf.User2 != "" && !rc.Conf.roleOff &&
			user2RoleDiffers(&acctMember{RoleID: h.user2Role}, rc.Conf.user2RoleFor(hostVendor(h))):
			u2 = append(u2, h) // user2 는 있지만 권한이 설정과 다름 → 권한만 바꿀 대상
		case h.Status == StatusAuthFail:
			unfix = append(unfix, h)
		}
	}
	p := painter{o.Color}
	if len(unfix) > 0 {
		path, err := writeAcctHostList(run.Dir, acctUnfixableFile, unfix)
		if err != nil {
			fmt.Fprintln(w, "경고: "+acctUnfixableFile+" 기록 실패: "+err.Error())
		}
		fmt.Fprintf(w, "\n%s\n", p.yellow(fmt.Sprintf("※ rf.conf 계정으로는 계정을 만들 수 없는 호스트 %d대 — 1순위 계정(%s) 인증 실패, 2순위(rf.conf) 계정도 없거나 거부됨 → %s", len(unfix), rc.Conf.User, filepath.ToSlash(path))))
		for i, h := range unfix {
			if i >= 10 {
				fmt.Fprintf(w, "  ... 외 %d대\n", len(unfix)-i)
				break
			}
			v := "-"
			if h.authVendor != "" {
				v = vendorLabel(h.authVendor)
			}
			fmt.Fprintf(w, "  %-28s %-15s %-10s %s\n", sanitizeDetail(h.Target.Hostname), orDefault(sanitizeDetail(h.Target.IP), "-"), v, orDefault(sanitizeDetail(h.Detail), "-"))
		}
	}
	if len(fb) > 0 {
		fmt.Fprintf(w, "\n%s\n", p.cyan(fmt.Sprintf("※ 1순위 계정(%s)으로 로그인되지 않아 2순위(rf.conf) 계정으로 점검한 호스트 %d대 — 1순위 계정을 만들 수 있습니다.", rc.Conf.User, len(fb))))
		if path, err := writeAcctHostList(run.Dir, acctTargetsFile, fb); err != nil {
			fmt.Fprintln(w, "경고: "+acctTargetsFile+" 기록 실패: "+err.Error())
		} else {
			fmt.Fprintf(w, "생성 대상 목록: %s\n", filepath.ToSlash(path))
		}
	}
	if len(u2) > 0 {
		miss := 0
		for _, h := range u2 {
			if h.user2 == acctNeedCreate {
				miss++
			}
		}
		if miss > 0 {
			fmt.Fprintf(w, "\n%s\n", p.cyan(fmt.Sprintf("※ 1순위 계정(%s)으로 점검했지만 두 번째 계정 %s 가 없는 호스트 %d대 — 1순위 계정으로 로그인해 %s 만 만들 수 있습니다.", rc.Conf.User, rc.Conf.User2, miss, rc.Conf.User2)))
		}
		if len(u2) > miss {
			fmt.Fprintf(w, "\n%s\n", p.cyan(fmt.Sprintf("※ 두 번째 계정 %s 의 권한이 설정(%s)과 다른 호스트 %d대 — 1순위 계정으로 로그인해 %s 의 권한(RoleId)만 바꿀 수 있습니다.", rc.Conf.User2, rc.Conf.user2RolesText(), len(u2)-miss, rc.Conf.User2)))
		}
		if path, err := writeAcctHostList(run.Dir, acctUser2File, u2); err != nil {
			fmt.Fprintln(w, "경고: "+acctUser2File+" 기록 실패: "+err.Error())
		} else {
			fmt.Fprintf(w, "user2 생성 대상 목록: %s\n", filepath.ToSlash(path))
		}
	}
	if len(fb)+len(u2)+len(unfix)+len(chk2) == 0 {
		return nil, nil
	}
	env, err := newAcctEnv(rc, dryRun)
	if err != nil {
		fmt.Fprintln(w, "계정을 만들지 않습니다: "+err.Error())
		return nil, nil
	}
	specs := env.accounts()
	af := &accountFlags{noPrompt: noPrompt, listMax: 20}
	workers := acctWorkers(0, rc.Conf.Concurrency)
	var done [][]*acctHost // 실제로 처리한 호스트별 계정 칸 (결과 파일·재점검)

	// 1·2: 확인 한 번으로 함께 만든다.
	// user1 비밀번호 오입력이 의심되면 Enter·y 대신 서버 수를 받는다 (틀린 비밀번호로 user1 을 만들면 다음 실행의 의심 판정까지 풀린다).
	suspect := false
	if len(fb)+len(unfix) > 0 && !dryRun && !noPrompt && prInteractive(pr) && !primaryWorks(run) {
		var warn strings.Builder // 진행 표시 중에는 화면에 쓰지 않고 모았다가 쓴다 (TUI)
		pr.Progress("1순위 비밀번호 확인 중", func() {
			suspect = checkPassSuspect(&warn, env, rc.ToolDir, run, fb, unfix, rc.Conf.AuthFailStop, workers)
		})
		fmt.Fprint(w, warn.String())
	}
	var needFB, needU2 [][]*acctHost
	for _, h := range fb {
		g := markNeed(newCreateHosts(h.Target, specs), h, credFallback)
		env.setRoles(g, hostVendor(h))
		needFB = append(needFB, g)
	}
	if len(specs) > 1 {
		for _, h := range u2 {
			g := markNeed(newCreateHosts(h.Target, specs[1:]), h, credPrimary)
			env.setRoles(g, hostVendor(h))
			if h.user2 == acctPresent {
				g[0].Status, g[0].curRole = acctNeedRoleUpdate, h.user2Role
			}
			needU2 = append(needU2, g)
		}
	}
	if both := append(append([][]*acctHost(nil), needFB...), needU2...); len(both) > 0 {
		if len(needFB) > 0 && len(specs) > 1 {
			how := "이미 있으면 건너뜀, 권한이 다르면 권한만 바꿈"
			if rc.Conf.roleOff {
				how = "이미 있으면 건너뜀, 권한은 비교하지 않음 — -role"
			}
			fmt.Fprintf(w, "두 번째 계정 %s(%s)도 같은 호스트에 함께 만듭니다 (%s).\n", specs[1].User, rc.Conf.user2RolesText(), how)
		}
		proceed := true
		if !noPrompt { // -no-prompt 는 만들지 않으므로 묻지 않는다
			if err := env.askUser2RolesP(pr, both, af); err != nil {
				// 이 묶음(1·2)만 만들지 않고 user1 없는 호스트(3)·user2 로그인 확인(4)은 계속한다.
				fmt.Fprintln(w, "계정을 만들지 않습니다: "+err.Error())
				proceed = false
			}
		}
		if proceed {
			printAcctTargets(w, flattenAcct(both), 10)
		}
		switch {
		case !proceed:
		case dryRun:
			fmt.Fprintln(w, "dry-run: 아래는 만들 계획입니다 (BMC 에 쓰지 않음, 다시 점검하지 않음).")
		case noPrompt:
			fmt.Fprintln(w, "-no-prompt 이므로 묻지 않습니다. 만들려면: bash bios.sh account (또는 bash account_create.sh)")
			return nil, nil
		default:
			if len(needFB) > 0 {
				fmt.Fprintln(w, "만든 뒤에는 계정을 만들거나 바꾼 호스트를 모두 다시 점검해 결과를 합쳐 보여 줍니다.")
			}
			ok, err := confirmVerifyCreate(pr, createWhat(both), len(both), suspect, af)
			if err != nil {
				return nil, err
			}
			if !ok {
				fmt.Fprintln(w, "계정을 만들지 않습니다. 나중에: bash bios.sh account (또는 bash account_create.sh)")
				proceed = false
			}
		}
		if proceed {
			pr.Progress("계정 만드는 중", func() {
				createHosts(env, needFB, workers)
				if len(needU2) > 0 {
					pe := *env
					pe.admin = &fallbackAcct{user: rc.Conf.User, pass: rc.Password}
					createHosts(&pe, needU2, workers)
				}
			})
			fmt.Fprintln(w)
			writeAcctReport(w, flattenAcct(both), 20, p)
			done = append(done, both...)
		}
	}

	// 3: AUTH_FAIL 호스트는 운영자가 입력한 관리자 계정으로.
	if len(unfix) > 0 && suspect && prSecretOK(pr) && !confirmCount(pr, "user1 을 만들", len(unfix)) {
		fmt.Fprintln(w, "관리자 계정으로 만들지 않습니다.")
	} else if len(unfix) > 0 {
		done = append(done, manualCreate(env, unfix, af, dryRun, pr, p, workers)...)
	}
	// 4: 1순위 계정으로 접속한 호스트의 user2 로그인 확인 → 거부되면 [y/N] 으로 비밀번호 재설정.
	if len(chk2) > 0 {
		done = append(done, verifyAndResetUser2(env, rc, run, chk2, af, dryRun, pr, p, workers)...)
	}
	if len(done) == 0 {
		return nil, nil
	}
	changed = changedTargets(done)
	path, err := writeAcctResult(run.Dir, flattenAcct(done))
	fmt.Fprintf(w, "\n계정 생성 결과 파일: %s\n", path)
	printAcctDisclaimer(w, "create", dryRun)
	if dryRun {
		return nil, err // dry-run 은 BMC 에 쓰지 않았으므로 바뀐 호스트가 없다 (다시 점검하지 않음)
	}
	return changed, err
}

// primaryWorks 는 점검한 서버 중 1순위 계정으로 로그인된 서버가 있는지 봅니다 (있으면 비밀번호는 맞음, Cisco XML 대상은 보지 않음).
func primaryWorks(run *checkRun) bool {
	for _, h := range run.Hosts {
		if h != nil && !h.Target.XML && h.Status == "" && h.CredSource == credPrimary {
			return true
		}
	}
	return false
}

// checkPassSuspect 는 점검한 목록에서 user1 비밀번호 오입력을 의심하는지 봅니다 (읽기 전용, passSuspectState).
// 1순위 계정으로 로그인된 서버가 한 대도 없을 때(primaryWorks)만 부릅니다. fb 는 user1 이 "없어서" 거부됐을 수 있으므로, rf.conf 계정으로
// 계정 목록을 봐서 user1 이 있는데(활성) 거부한 서버만 거부로 셉니다 (user1 은 다시 로그인해 보지 않음).
func checkPassSuspect(w io.Writer, env *acctEnv, dir string, run *checkRun, fb, unfix []*hostCheck, limit, workers int) bool {
	here := map[string]bool{}
	for _, h := range run.Hosts {
		if h != nil {
			here[normalizeAcctKey(h.Target.Input)] = true
		}
	}
	rejected := len(unfix)
	if limit > 0 && rejected < limit {
		rejected += env.countUser1Listed(fb, workers)
	}
	var m map[string]*acctState
	if dir != "" {
		var err error
		if m, err = loadAcctState(acctStatePath(dir)); err != nil {
			fmt.Fprintln(w, "경고: 상태 파일을 읽지 못했습니다: "+err.Error())
		}
	}
	return passSuspectState(w, env, rejected, here, m, limit, "이대로 진행하면 user1 이 없는 서버에 그 비밀번호로 계정이 만들어집니다.")
}

// countUser1Listed 는 rf.conf 계정으로 계정 목록을 봐서 user1 이 활성으로 있는 서버 수입니다 (GET 만, 읽지 못한 서버는 세지 않음).
func (e *acctEnv) countUser1Listed(hs []*hostCheck, workers int) int {
	listed := make([]bool, len(hs))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := range hs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer func() { <-sem; wg.Done() }()
			adm := e.loginAdminRO(hs[i].Target)
			if adm.c == nil {
				return
			}
			defer adm.c.Close()
			h := newAcctHost(hs[i].Target, "verify")
			h.User = e.conf.User
			ms, err := listAccounts(adm.c, accountsCollection(adm.c))
			h.markUser1(ms, err)
			listed[i] = h.u1Listed && !h.disabled
		}(i)
	}
	wg.Wait()
	n := 0
	for _, v := range listed {
		if v {
			n++
		}
	}
	return n
}

// changedTargets 는 실제로 바뀐 호스트입니다: 계정 칸 중 하나라도 CREATED·ROLE_UPDATED·PASS_RESET 이면 포함합니다
// (user2 만 만든 호스트도 포함). 같은 호스트(Input)는 한 번만, 처리한 순서대로.
func changedTargets(done [][]*acctHost) []Target {
	var out []Target
	seen := map[string]bool{}
	for _, g := range done {
		for _, h := range g {
			if h == nil {
				continue
			}
			if h.Status != acctCreated && h.Status != acctRoleUpdated && h.Status != acctPassReset {
				continue
			}
			if !seen[h.Target.Input] {
				seen[h.Target.Input] = true
				out = append(out, h.Target)
			}
		}
	}
	return out
}

// verifyUser2Logins 는 점검에서 1순위 계정으로 접속했고 user2 가 목록에 있던 호스트 hs 에 user2 로 로그인을 호스트당 1회만 해 봅니다
// (읽기 전용, 재시도 없음). 돌려주는 값은 hs 와 같은 순서의 user2 칸이며 Login 에 acctLoginOK/Fail/Unknown 이 들어갑니다.
// 로그인 거부(AUTH_FAIL)만 LOGIN_FAIL 이고 통신 오류는 LOGIN_UNKNOWN 입니다. 비밀번호는 어떤 필드에도 넣지 않습니다.
func verifyUser2Logins(env *acctEnv, hs []*hostCheck, workers int) []*acctHost {
	specs := env.accounts()
	if len(specs) < 2 {
		return nil
	}
	if workers < 1 {
		workers = 1
	}
	out := make([]*acctHost, len(hs))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, h := range hs {
		g := newCreateHosts(h.Target, specs[1:])[0]
		g.Source, g.Status = credPrimary, acctPresent
		if h.Info != nil {
			g.Vendor, g.Model = h.Info.Vendor, h.Info.Model
		}
		env.setRoles([]*acctHost{g}, hostVendor(h))
		out[i] = g
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			err := env.verifyLogin(g.Target, g.spec.User, g.spec.Pass)
			switch {
			case err == nil:
				g.Login = acctLoginOK
			default:
				if st, _ := errStatus(err); st == StatusAuthFail {
					g.Login = acctLoginFail
				} else {
					g.Login, g.Detail = acctLoginUnknown, "로그인 여부를 확인하지 못함: "+errBrief(err)
				}
			}
		}()
	}
	wg.Wait()
	return out
}

// verifyAndResetUser2 는 위 4단계입니다: user2 로그인 확인 → 거부된 호스트(LOGIN_FAIL)만 목록·파일로 보이고 [y/N](기본 N) 로
// 1순위 계정 세션으로 비밀번호를 pass2.enc 값으로 재설정합니다 (dry-run 이면 WOULD_RESET 계획만). LOGIN_UNKNOWN 은 경고 한 줄만 내고
// 재설정 대상이 아닙니다. 돌려주는 값은 재설정을 시도한 호스트의 user2 칸입니다 (account_result.tsv 용, 재점검 대상 아님).
func verifyAndResetUser2(env *acctEnv, rc *runContext, run *checkRun, hs []*hostCheck, af *accountFlags, dryRun bool, pr acctPrompter, p painter, workers int) [][]*acctHost {
	w := pr.Out()
	var cells []*acctHost
	pr.Progress("user2 로그인 확인 중", func() { cells = verifyUser2Logins(env, hs, workers) })
	var ok, unknown int
	var fails []*acctHost
	var failHC []*hostCheck
	for i, c := range cells {
		switch c.Login {
		case acctLoginOK:
			ok++
		case acctLoginFail:
			fails = append(fails, c)
			failHC = append(failHC, hs[i])
		default:
			unknown++
		}
	}
	user2 := sanitizeDetail(rc.Conf.User2)
	fmt.Fprintf(w, "\n두 번째 계정 %s 로그인 확인 (1순위 계정으로 접속한 호스트 %d대, 호스트당 1회): OK %d / 거부 %d / 미확인 %d\n", user2, len(cells), ok, len(fails), unknown)
	if unknown > 0 {
		fmt.Fprintln(w, p.yellow(fmt.Sprintf("※ %s 로그인 여부를 확인하지 못한 호스트 %d대 (통신 오류 등) — 재설정 대상이 아닙니다. bash bios.sh access 로 다시 확인하십시오.", user2, unknown)))
	}
	if len(fails) == 0 {
		return nil
	}
	fmt.Fprintf(w, "\n%s\n", p.yellow(fmt.Sprintf("※ %s 가 있지만 로그인이 거부되는 호스트 %d대 (%s) — 비밀번호가 pass2.enc 와 다릅니다", user2, len(fails), acctLoginFail)))
	printVerifyHosts(w, fails, 10, func(*acctHost) string { return "" })
	if path, err := writeAcctHostList(run.Dir, acctUser2LoginFailFile, failHC); err != nil {
		fmt.Fprintln(w, "경고: "+acctUser2LoginFailFile+" 기록 실패: "+err.Error())
	} else {
		fmt.Fprintf(w, "로그인 거부 목록: %s\n", filepath.ToSlash(path))
	}
	if dryRun {
		fmt.Fprintln(w, "dry-run: 아래는 재설정할 계획입니다 (BMC 에 쓰지 않음).")
	} else {
		yes, err := confirmResetP(pr, len(fails), rc.Conf.User2, af)
		if err != nil {
			fmt.Fprintln(w, "비밀번호를 재설정하지 않습니다: "+err.Error())
			return nil
		}
		if !yes {
			fmt.Fprintln(w, "비밀번호를 재설정하지 않습니다. 나중에: bash bios.sh access")
			return nil
		}
	}
	pr.Progress("user2 비밀번호 재설정 중", func() {
		runAcctPool(len(fails), workers, acctWarmup,
			func(i int) string {
				env.resetUser2Pass(fails[i])
				return fails[i].Status
			},
			func(i int) {
				fails[i].Op, fails[i].Rollback = "reset", "-"
				fails[i].Status = acctSkippedWarmup
				fails[i].Detail = "웜업(처음 10대)에서 실패가 많아 중단 — 원인 확인 후 다시 실행"
			})
	})
	fmt.Fprintln(w)
	writeAcctReport(w, fails, 20, p)
	out := make([][]*acctHost, len(fails))
	for i, c := range fails {
		out[i] = []*acctHost{c}
	}
	return out
}

// markNeed 는 점검 결과 h 의 계정 칸들을 생성 대상으로 표시합니다 (src: 로그인할 계정 출처, 벤더·모델은 점검에서 읽은 값).
func markNeed(g []*acctHost, h *hostCheck, src string) []*acctHost {
	for _, ah := range g {
		ah.Source, ah.Status = src, acctNeedCreate
		if h.Info != nil {
			ah.Vendor, ah.Model = h.Info.Vendor, h.Info.Model
		}
	}
	return g
}

// hostVendor 는 점검 결과 h 의 벤더입니다 (Info 가 없으면 AUTH_FAIL 때 식별한 벤더 키, 모르면 "").
func hostVendor(h *hostCheck) string {
	if h.Info != nil && h.Info.Vendor != "" {
		return h.Info.Vendor
	}
	return h.authVendor
}

// manualCreate 는 AUTH_FAIL 호스트에 운영자가 직접 입력한 관리자 계정으로 없는 계정을 만듭니다 (위 3).
// 입력한 계정으로 호스트마다 로그인 1회 (재시도 없음)이고, 처음 10대는 한 대씩 처리해 절반 이상 실패하면 남은 호스트는
// 시도하지 않습니다 (runAcctPool 웜업 — 틀린 계정으로 전체에 인증 실패를 남기지 않음). 로그인되지 않았거나 시도하지 않은
// 호스트만 다시 보여 주고 다른 계정을 받습니다. 돌려주는 값은 시도한 호스트별 계정 칸입니다 (호스트마다 마지막 시도).
func manualCreate(env *acctEnv, hs []*hostCheck, af *accountFlags, dryRun bool, pr acctPrompter, p painter, workers int) [][]*acctHost {
	w := pr.Out()
	switch {
	case dryRun:
		fmt.Fprintln(w, "\ndry-run 이므로 관리자 계정 직접 입력은 묻지 않습니다 (로그인 시도 없음).")
		return nil
	case af.noPrompt:
		fmt.Fprintln(w, "\n-no-prompt 이므로 관리자 계정 직접 입력은 묻지 않습니다.")
		return nil
	case !prInteractive(pr):
		fmt.Fprintf(w, "\n%s — 관리자 계정 직접 입력은 묻지 않습니다.\n", msgNonInteractive)
		return nil
	case !prSecretOK(pr): // -stdin-ok 파이프: ID 를 물으면 뒤 질문의 답(Y)을 삼키고, 비밀번호는 받을 수 없다
		fmt.Fprintln(w, "\n표준입력이 터미널이 아니므로 관리자 계정 직접 입력은 묻지 않습니다 (비밀번호는 터미널에서만 입력).")
		return nil
	}
	specs := env.accounts()
	vendors := manualVendors(env, hs, workers)
	last := make([][]*acctHost, len(hs)) // 호스트마다 마지막 시도
	remain := make([]int, len(hs))
	for i := range hs {
		remain[i] = i
	}
	for round := 0; len(remain) > 0; round++ {
		if round > 0 {
			fmt.Fprintf(w, "\n%s\n", p.yellow(fmt.Sprintf("※ 입력한 관리자 계정으로 로그인되지 않았거나 시도하지 않은 호스트 %d대", len(remain))))
			for k, i := range remain {
				if k >= 10 {
					fmt.Fprintf(w, "  ... 외 %d대\n", len(remain)-k)
					break
				}
				g := last[i][0]
				fmt.Fprintf(w, "  %-28s %-15s %s %s\n", sanitizeDetail(g.Target.Hostname), orDefault(sanitizeDetail(g.Target.IP), "-"), g.Status, orDefault(sanitizeDetail(g.Detail), ""))
			}
			if round >= manualMaxRounds {
				fmt.Fprintf(w, "관리자 계정 입력은 %d번까지입니다 (호스트마다 인증 실패가 늘어 잠길 수 있음). BMC 에서 직접 확인하십시오.\n", manualMaxRounds)
				break
			}
		}
		fmt.Fprintf(w, "\n위 %d대는 관리자 ID·비밀번호를 직접 입력하면 그 계정으로 호스트마다 1회만 로그인해 없는 계정만 만듭니다.\n", len(remain))
		fmt.Fprintln(w, "틀리면 호스트마다 인증 실패가 1회 늘어납니다 (계정 잠금 주의). 다른 벤더의 rf.conf 계정은 시도하지 않습니다.")
		fmt.Fprintln(w, "(서버마다 관리자가 정해져 있으면 rf.conf 에 host:<호스트>_user=<ID> 를 적고 bash encrypt.sh rf-host <호스트> 로 저장해 두면 다음부터 자동으로 씁니다)")
		prFlushInput(pr) // 앞에서 눌러 둔 Enter 가 ID 로 읽히지 않게 비운다 (터미널)
		id, skip := readAdminID(pr, len(remain))
		if skip {
			fmt.Fprintln(w, "관리자 계정 직접 입력을 건너뜁니다.")
			fmt.Fprintf(w, "건너뜀: %d대 (남은 조치: bash bios.sh fix)\n", len(remain))
			break
		}
		if err := validAcctText(id, acctNameMax, false); err != nil {
			fmt.Fprintln(w, "관리자 ID 가 올바르지 않아 건너뜁니다: "+err.Error())
			break
		}
		pw, err := pr.Secret("관리자 비밀번호: ")
		if err != nil || pw == "" {
			msg := "비어 있음"
			if err != nil {
				msg = err.Error()
			}
			fmt.Fprintln(w, "관리자 비밀번호를 입력받지 못해 건너뜁니다: "+msg)
			break
		}
		groups := make([][]*acctHost, len(remain))
		for k, i := range remain {
			groups[k] = markNeed(newCreateHosts(hs[i].Target, specs), hs[i], credManual)
			// 권한 질문이 실제 벤더로 묶이도록 로그인 전에 확인한 벤더로 정한다 (로그인 뒤 createGroup 이 다시 정함).
			env.setRoles(groups[k], vendors[i])
		}
		fmt.Fprintf(w, "관리자 계정 %s 로 %d대에 로그인해 없는 계정만 만듭니다 (이미 있는 계정은 건너뜀).\n", sanitizeDetail(id), len(remain))
		if err := env.askUser2RolesP(pr, groups, af); err != nil {
			fmt.Fprintln(w, "관리자 계정으로 만들지 않습니다: "+err.Error())
			break
		}
		ok, err := confirmCreateP(pr, createWhat(groups), af)
		if err != nil || !ok {
			fmt.Fprintln(w, "관리자 계정으로 만들지 않습니다.")
			break
		}
		me := *env
		me.admin = &fallbackAcct{user: id, pass: pw}
		pr.Progress("관리자 계정으로 만드는 중", func() { createHosts(&me, groups, workers) })
		fmt.Fprintln(w)
		writeAcctReport(w, flattenAcct(groups), 20, p)
		var next []int
		for k, i := range remain {
			last[i] = groups[k]
			if st := groups[k][0].Status; st == StatusAuthFail || st == acctSkippedWarmup {
				next = append(next, i)
			}
		}
		remain = next
	}
	var out [][]*acctHost
	for _, g := range last {
		if g != nil {
			out = append(out, g)
		}
	}
	return out
}

// manualVendors 는 hs 와 같은 순서의 벤더 키입니다: 점검에서 알게 된 벤더(hostVendor), 모르면 인증 없는 ServiceRoot 로
// 확인한 값(resolveVendor, 로그인 없음), 그래도 모르면 "" 입니다. user2 권한 질문을 실제 벤더로 묻기 위함입니다.
func manualVendors(env *acctEnv, hs []*hostCheck, workers int) []string {
	out := make([]string, len(hs))
	if workers < 1 {
		workers = 1
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, h := range hs {
		if v := fallbackVendorKey(hostVendor(h)); v != "" {
			out[i] = v
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, t Target) {
			defer func() { <-sem; wg.Done() }()
			out[i] = env.resolveVendor(t)
		}(i, h.Target)
	}
	wg.Wait()
	return out
}

// readAdminID 는 관리자 ID 를 받습니다. 빈 입력이면 바로 끝내지 않고 user1 없는 호스트 n대를 건너뛸지 [y/N] 로 묻고,
// n(기본)이면 ID 를 다시 받습니다. y 이거나 입력이 끝났거나 취소했으면(EOF·취소) skip=true 입니다.
func readAdminID(pr acctPrompter, n int) (id string, skip bool) {
	for {
		line, err := pr.Line("관리자 ID (빈 입력: 건너뜀): ")
		if err != nil { // 줄 끝 없이 입력이 끝남(또는 취소) → 더 받을 수 없으므로 건너뜀
			return "", true
		}
		if id = line; id != "" {
			return id, false
		}
		yes, err := pr.Confirm(fmt.Sprintf("user1 없는 호스트 %d대를 건너뛸까요?", n), false)
		if err != nil {
			return "", true // 입력이 끝나 더 받을 수 없음
		}
		if yes {
			return "", true
		}
	}
}

// probeUser2 는 점검 세션 c(1순위 계정, 읽기 전용)로 계정 목록을 읽어 name 이 있는지 봅니다 (account create 의 점검과 같은
// accountsCollection + listAccounts: AccountService·컬렉션 GET 2회 + 멤버마다 GET 1회, 멤버 상한 acctMaxMembers).
// 있으면 acctPresent 와 그 계정의 RoleId (이름이 정확히 같을 때만, 권한 변경 판단용), 없으면 acctNeedCreate.
// 목록을 읽지 못했거나 읽지 못한 멤버가 있는데 찾지 못했으면 "" (추측하지 않음).
func probeUser2(c *Client, name string) (state, roleID string) {
	ms, err := listAccounts(c, accountsCollection(c))
	if err != nil {
		return "", ""
	}
	if findAccount(ms, name) != nil {
		if m := findAccountExact(ms, name); m != nil {
			roleID = m.RoleID
		}
		return acctPresent, roleID
	}
	for _, m := range ms {
		if m.Unknown {
			return "", ""
		}
	}
	return acctNeedCreate, ""
}

// writeAcctHostList 는 대상 목록 파일을 씁니다 (0600). 한 줄에 "입력값<TAB># 호스트이름 IP" — 첫 열은 user.txt
// 원문이라 그대로 대상 목록(-user)으로 다시 쓸 수 있습니다 (# 뒤는 주석). 비밀번호·계정 정보는 없습니다.
func writeAcctHostList(dir, name string, hs []*hostCheck) (string, error) {
	lines := []string{"# 대상(user.txt 원문)\t# 호스트이름 IP"}
	for _, h := range hs {
		t := h.Target
		lines = append(lines, fmt.Sprintf("%s\t# %s %s", sanitizeDetail(t.ListLine()), orDefault(sanitizeDetail(t.Hostname), "-"), orDefault(sanitizeDetail(t.IP), "-")))
	}
	p := filepath.Join(dir, name)
	return p, writeLines(p, lines)
}

// recheckChanged 는 계정을 만들거나 바꾼 호스트 전부(changed — user2 만 만든 호스트 포함)를 다시 점검하고(1순위 계정, 안 되면 rf.conf 2순위),
// 원래 결과에서 그 호스트를 재점검 결과로 바꿔 합친 결과를 보여 줍니다. 바뀌지 않은 호스트는 다시 접속하지 않습니다
// (1순위 인증 실패 기록을 늘리지 않기 위함). 재점검 결과는 결과 폴더/recheck/<일시>/ 에 check 와 같은 파일 +
// 합친 결과 CSV(profile_merged_*) 로 남기고, 원래 결과 폴더의 result.tsv·ok.txt·fail.tsv·profile CSV 도 합친 결과로 다시 씁니다
// (이전 파일은 <이름>_before.<확장자> 로 보관, replaceRunResults). 쓰기(PATCH/POST)는 없습니다 (check 와 같은 읽기 전용).
func recheckChanged(rc *runContext, run *checkRun, changed []Target, w io.Writer, color bool) error {
	var ts []Target
	for _, t := range changed {
		for _, h := range run.Hosts {
			if h != nil && h.Target.Input == t.Input {
				ts = append(ts, t)
				break
			}
		}
	}
	if len(ts) == 0 || run.prof == nil {
		return nil
	}
	fmt.Fprintf(w, "\n계정을 만들거나 바꾼 호스트 %d대를 다시 점검합니다 ...\n", len(ts))
	sub := *rc
	sub.Targets = ts
	re, err := doCheck(&sub, checkOpts{Profile: run.prof, ResultDir: filepath.Join(run.Dir, "recheck")})
	if re == nil {
		return err
	}
	byInput := map[string]*hostCheck{}
	for _, h := range re.Hosts {
		if h != nil {
			byInput[h.Target.Input] = h
		}
	}
	merged := make([]*hostCheck, len(run.Hosts))
	cnt := map[string]int{}
	for i, h := range run.Hosts {
		merged[i] = h
		if h == nil {
			continue
		}
		if r := byInput[h.Target.Input]; r != nil {
			merged[i] = r
		}
		cnt[hostProgTag(merged[i])]++
	}
	fmt.Fprintf(w, "\n== 재점검 (%d대) ==\n", len(ts))
	writeResultLines(w, profileLines(re.Hosts), color)
	fmt.Fprintf(w, "\n합친 결과 (전체 %d대, 재점검 %d대 반영): %s %d대 / %s %d대 / %s %d대 / %s %d대\n",
		len(merged), len(ts), TagOK, cnt[TagOK], TagDiff, cnt[TagDiff], TagNA, cnt[TagNA], progTagErr, cnt[progTagErr])
	paths, cerr := writeResultCSVs(re.Dir, "profile_merged_", profileLines(merged))
	fmt.Fprintf(w, "재점검 결과 폴더: %s/ (result.tsv, 합친 결과 CSV %d개)\n", filepath.ToSlash(re.Dir), len(paths))
	if err == nil {
		err = cerr
	}
	saved, rerr := replaceRunResults(run.Dir, merged)
	csvN := 0
	for _, p := range saved {
		if strings.HasSuffix(p, ".csv") {
			csvN++
			continue
		}
		fmt.Fprintf(w, "결과 저장: %s\n", filepath.ToSlash(p))
	}
	if csvN > 0 {
		fmt.Fprintf(w, "결과 저장: 프로파일 CSV %d개 (%s/profile_*.csv)\n", csvN, filepath.ToSlash(run.Dir))
	}
	if len(saved) > 0 {
		fmt.Fprintln(w, "원래 결과를 합친 결과로 바꿨습니다 (이전 파일은 *_before.* 로 보관)")
	}
	if err == nil {
		err = rerr
	}
	return err
}

// runResultTables 는 replaceRunResults 가 옮기고 다시 쓰는 결과 파일 이름입니다 (profile_*.csv 는 따로 찾는다).
var runResultTables = []string{"result.tsv", "ok.txt", "fail.tsv", "retry.txt"}

// beforeName 은 result.tsv → result_before.tsv 입니다.
func beforeName(name string) string {
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext) + "_before" + ext
}

// replaceRunResults 는 원래 결과 폴더 dir 의 result.tsv·ok.txt·fail.tsv·retry.txt 와 프로파일 CSV(profile_*.csv)를
// <이름>_before.<확장자> 로 옮기고, merged(합친 호스트 결과, 점검 순서)로 같은 파일을 다시 씁니다 (모두 0600).
// 이미 *_before 가 있으면(두 번째 재점검) 처음 것을 지키고 그 파일은 새로 덮어씁니다. 돌려주는 값은 새로 쓴 파일 경로입니다.
// 전체비교 CSV(compare_*)·run_info.txt 는 건드리지 않습니다.
func replaceRunResults(dir string, merged []*hostCheck) ([]string, error) {
	profile := ""
	if b, err := os.ReadFile(filepath.Join(dir, "result.tsv")); err == nil {
		if lines := strings.Split(string(b), "\n"); len(lines) > 1 {
			if f := strings.Split(lines[1], "\t"); len(f) > 2 {
				profile = f[2]
			}
		}
	}
	names := append([]string(nil), runResultTables...)
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			n := e.Name()
			if !e.IsDir() && strings.HasPrefix(n, "profile_") && strings.HasSuffix(n, ".csv") && !strings.HasSuffix(n, "_before.csv") {
				names = append(names, n)
			}
		}
	}
	for _, n := range names {
		src, dst := filepath.Join(dir, n), filepath.Join(dir, beforeName(n))
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			continue // 처음 것(_before)을 지킨다. src 는 아래에서 덮어쓴다
		}
		if err := os.Rename(src, dst); err != nil {
			return nil, fmt.Errorf("이전 결과 보관 %s: %w", n, err)
		}
	}
	var hosts []*hostCheck
	for _, h := range merged {
		if h != nil {
			hosts = append(hosts, h)
		}
	}
	r := &checkRun{Dir: dir, Profile: profile, Hosts: hosts}
	if _, err := r.writeResultTables(); err != nil {
		return nil, err
	}
	var saved []string
	for _, n := range runResultTables {
		saved = append(saved, filepath.Join(dir, n))
	}
	paths, err := writeResultCSVs(dir, "profile_", profileLines(hosts))
	saved = append(saved, paths...)
	return saved, err
}
