package main

// 두 번째 공용 계정(user2) 실제 로그인 확인·재설정.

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
