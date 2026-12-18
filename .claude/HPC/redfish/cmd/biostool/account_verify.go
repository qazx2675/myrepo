package main

// 두 번째 공용 계정(user2) 실제 로그인 확인·재설정.

import "strconv"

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
