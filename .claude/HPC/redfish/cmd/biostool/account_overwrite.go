package main

// account_overwrite.go — account create 전용 규칙.
//   - 계정이 있으면 완료로 본다. user1 은 점검 때 로그인하므로 안 되면 늘 덮어쓸지 묻고,
//     user2 는 -verify 일 때만 로그인해 보고 안 되면 덮어쓸지 묻는다.
//   - user1·user2 중 하나라도 없으면, 있는 쪽의 비밀번호도 설정값으로 덮어써 둘 다 맞춘다.
//   - 시도하지 못한 서버(차단·접속불가)는 목록 파일로 남겨 따로 다시 실행하게 한다.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	acctNeedReset = "NEED_RESET" // 계정은 있고, 비밀번호를 설정값으로 덮어쓸 대상
	acctRetryFile = "account_retry.txt"
)

// planOverwrite 는 점검을 마친 계정 칸 hs 에 위 규칙을 적용합니다 (BMC 에 쓰지 않음).
func (e *acctEnv) planOverwrite(t Target, hs []*acctHost) {
	h := hs[0]
	if h.Source == "" {
		return // 로그인하지 못한 서버
	}
	// user1 세션의 목록에서 user2 가 안 보이면 관리자 목록으로 다시 확인한다
	// (권한에 따라 자기 계정만 보이는 BMC 가 있어, 있는데도 매번 생성 대상으로 남는다).
	if h.Source == credPrimary && len(hs) > 1 && hs[1].Status == acctNeedCreate {
		e.recheckByAdmin(t, hs[1])
	}
	// user1: 2순위로 접속했고 이름이 목록에 있으면 비밀번호가 다른 것 → 덮어쓸지 묻는다 (-verify 없이도)
	if h.Status == acctNeedCreate && h.u1Listed {
		h.Status, h.reset = acctNeedReset, true
		h.Detail = "계정은 있으나 설정 비밀번호로 로그인되지 않음"
		if h.disabled {
			h.Detail += ", 비활성 상태"
		}
	}
	if e.loginCheck {
		for _, x := range hs[1:] {
			if x.Status != acctPresent && x.Status != acctNeedRoleUpdate {
				continue
			}
			err := e.verifyLogin(t, x.User, x.spec.Pass)
			switch st, _ := errStatus(err); {
			case err == nil:
			case st == StatusAuthFail:
				x.reset = true
				if x.Status == acctPresent {
					x.Status = acctNeedReset
				}
				x.Detail = "계정은 있으나 로그인되지 않음"
			default:
				x.Status, x.Detail = acctVerifyUnknown, "로그인 확인을 통신 오류로 하지 못함 ("+errBrief(err)+")"
			}
		}
	}
	// 하나라도 확실히 없으면 있는 쪽도 덮어쓴다 (목록을 못 읽어 "모름"인 경우는 제외).
	missing := false
	for i, x := range hs {
		if x.Status == acctNeedCreate && x.Detail == "" && !(i == 0 && x.u1ListErr) {
			missing = true
		}
	}
	if !missing {
		return
	}
	for _, x := range hs {
		switch x.Status {
		case acctPresent:
			x.Status, x.reset = acctNeedReset, true
		case acctNeedRoleUpdate:
			x.reset = true
		}
	}
}

// recheckByAdmin 은 rf.conf 관리자 세션으로 두 번째 계정 칸 x 가 정말 없는지 다시 봅니다. 실패하면 "모름"으로 둡니다.
func (e *acctEnv) recheckByAdmin(t Target, x *acctHost) {
	c, _, err := e.openAdmin(t)
	defer func() { _ = c.Close() }()
	if err != nil {
		x.Detail = "관리자로 계정 목록을 확인하지 못함 — 생성 단계에서 다시 확인"
		return
	}
	members, err := listAccounts(c, accountsCollection(c))
	if err != nil {
		x.Detail = "계정 목록을 읽지 못함 — 생성 단계에서 다시 확인"
		return
	}
	m := findAccount(members, x.User)
	if m == nil {
		for _, a := range members {
			if a.Unknown {
				x.Detail = acctListPartial
				return
			}
		}
		x.Detail = ""
		return
	}
	x.Status, x.Detail, x.curRole, x.disabled = acctPresent, "", m.RoleID, m.Disabled
	if !e.skipRole && user2RoleDiffers(findAccountExact(members, x.User), x.acctRole()) {
		x.Status = acctNeedRoleUpdate
	}
}

// applyGroup 은 한 서버의 대상 칸을 처리합니다: 생성(·권한 변경) 먼저, 그다음 비밀번호 덮어쓰기(user1 → user2).
func (e *acctEnv) applyGroup(hs []*acctHost) {
	var create []*acctHost
	for _, h := range hs {
		if h.Status != acctNeedReset {
			create = append(create, h)
		}
	}
	if len(create) > 0 {
		e.createGroup(create)
	}
	for _, h := range hs {
		if !h.reset || isAcctFailure(h.Status) {
			continue
		}
		h.Detail = "-"
		if e.dryRun { // 아직 만들지 않은 user1 로는 로그인할 수 없으므로 계획만 남긴다
			h.Status, h.Detail = acctWouldReset, "비밀번호를 설정값으로 덮어쓸 예정"
			continue
		}
		if h.spec == nil || !h.spec.Second {
			e.resetUser1Pass(h)
			continue
		}
		admin, _, _ := e.fb.forTarget(h.Target).lookup(fallbackVendorKey(h.Vendor))
		if admin != "" && strings.EqualFold(admin, h.User) {
			h.Status, h.Detail = acctResetFail, "rf.conf 관리자 계정 이름과 같아 바꾸지 않음"
			continue
		}
		e.resetUser2Pass(h)
	}
}

// countResets 는 덮어쓸 계정 칸 수입니다.
func countResets(groups [][]*acctHost) int {
	n := 0
	for _, h := range flattenAcct(groups) {
		if h.reset {
			n++
		}
	}
	return n
}

// printCreateTail 은 account create 끝의 안내입니다: 시도하지 못한 서버 목록과 다시 실행하는 명령, -verify 옵션.
func printCreateTail(w io.Writer, dir string, groups [][]*acctHost, verified bool) {
	var list []string
	for _, g := range groups {
		for _, h := range g {
			switch h.Status {
			case StatusSkippedAuthStop, acctSkippedWarmup, StatusTimeout, StatusUnreachable, "CANCELED":
				list = append(list, h.Target.Input)
			default:
				continue
			}
			break
		}
	}
	opt := ""
	if verified {
		opt = " -verify"
	}
	if len(list) > 0 {
		path := filepath.Join(dir, acctRetryFile)
		if err := os.WriteFile(path, []byte(strings.Join(list, "\n")+"\n"), 0o600); err != nil {
			fmt.Fprintln(w, "경고: "+acctRetryFile+" 기록 실패: "+err.Error())
		} else {
			fmt.Fprintf(w, "\n시도하지 못했거나 접속하지 못한 서버 %d대 — 이 서버만 다시 실행:\n  bash account_create.sh -user %s%s\n", len(list), filepath.ToSlash(path), opt)
		}
	}
	if !verified {
		fmt.Fprintln(w, "\n지금은 user2 계정이 있으면 완료로 봅니다. 실제 로그인까지 확인하려면: bash account_create.sh -verify")
		fmt.Fprintln(w, "  (로그인되지 않는 계정은 물어본 뒤 설정 비밀번호로 덮어씁니다)")
	}
}
