//go:build acctonly

package main

// account_overwrite.go — account create 전용 규칙.
//   - 계정이 있으면 완료로 본다. user1 은 있으면 점검 때 로그인해 보므로 안 되면 늘 덮어쓸지 묻고,
//     user2 는 -verify 일 때만 로그인해 보고 안 되면 덮어쓸지 묻는다.
//   - user1·user2 중 하나라도 없으면, 있는 쪽의 비밀번호도 설정값으로 덮어써 둘 다 맞춘다.
//   - 시도하지 못한 서버(차단·접속불가)는 목록 파일로 남겨 따로 다시 실행하게 한다.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	acctNeedReset = "NEED_RESET" // 계정은 있고, 비밀번호를 설정값으로 덮어쓸 대상
	acctRetryFile = "account_retry.txt"
)

// keepReason 은 이미 있는 계정 name 의 비밀번호·권한을 바꾸면 안 되는 이유입니다 (바꿔도 되면 "").
// rf.conf 의 벤더 관리자나 이 서버의 관리자(host:)와 이름이 같으면(대소문자 무시) 다른 관리 작업까지 막히므로 바꾸지 않고,
// 벤더를 모르면 관리자 이름과 견줄 수 없으므로 바꾸지 않습니다. 로그인에 어느 관리자를 썼는지와는 상관없이 둘 다 봅니다.
func (e *acctEnv) keepReason(t Target, vendor, name string) string {
	key := fallbackVendorKey(vendor)
	if key == "" {
		return "벤더를 식별하지 못해 기존 계정을 바꾸지 않음 (rf.conf 관리자 계정인지 알 수 없음)"
	}
	const same = "rf.conf 관리자 계정 이름과 같아 바꾸지 않음 (BMC 에서 확인)"
	if e.fb == nil {
		return ""
	}
	if e.fb.accts != nil && strings.EqualFold(e.fb.accts()[key].user, name) {
		return same
	}
	if fb := e.fb.forTarget(t); fb.hostSet() && strings.EqualFold(fb.host.user, name) {
		return same
	}
	return ""
}

// blockReset 은 덮어쓸 대상으로 정한 칸 h 가 덮어써도 소용없거나 바꾸면 안 되는 계정이면 대상에서 빼고 그 상태를 적습니다.
func (e *acctEnv) blockReset(h *acctHost) {
	why := e.keepReason(h.Target, h.Vendor, h.User)
	switch {
	case h.disabled:
		h.Status, h.Detail = acctDisabled, "계정이 비활성 상태 — 덮어쓰지 않음, BMC 에서 활성화한 뒤 다시 실행"
	case h.otherName != "":
		h.Status, h.Detail = acctCaseDiff, "대소문자만 다른 계정 "+sanitizeDetail(h.otherName)+" 이 있음 — 만들지도 바꾸지도 않음, BMC 에서 정리하거나 설정의 이름을 맞추십시오"
	case why != "":
		h.Status, h.Detail = acctResetFail, why
	default:
		return
	}
	h.reset = false
}

// planOverwrite 는 점검을 마친 계정 칸 hs 에 위 규칙을 적용합니다 (BMC 에 쓰지 않음).
func (e *acctEnv) planOverwrite(t Target, hs []*acctHost) {
	h := hs[0]
	if h.Source == "" {
		return // 로그인하지 못한 서버
	}
	// user1: 이름이 목록에 있는데 로그인되지 않으면 비밀번호가 다른 것 → 덮어쓸지 묻는다 (-verify 없이도)
	if h.Status == acctNeedCreate && h.u1Listed {
		h.Status, h.reset = acctNeedReset, true
		h.Detail = "계정은 있으나 설정 비밀번호로 로그인되지 않음"
		e.blockReset(h)
	}
	for _, x := range hs[1:] {
		if x.Status != acctPresent && x.Status != acctNeedRoleUpdate {
			continue
		}
		if x.disabled { // 로그인해 봐야 거부되고 실패 기록만 늘어난다
			e.blockReset(x)
			continue
		}
		if why := e.keepReason(t, x.Vendor, x.User); why != "" && x.Status == acctNeedRoleUpdate {
			x.Status, x.Detail = acctPresent, why
		}
		if !e.loginCheck {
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
			e.blockReset(x)
		default:
			x.Status, x.Detail = acctVerifyUnknown, "로그인 확인을 통신 오류로 하지 못함 ("+errBrief(err)+")"
		}
	}
	// 하나라도 확실히 없으면 있는 쪽도 덮어쓴다 (목록을 못 읽어 "모름"인 경우는 제외).
	missing := false
	for i, x := range hs {
		if x.Status == acctNeedCreate && x.Detail == "" && !(i == 0 && x.u1ListErr) {
			missing = true
		}
	}
	for _, x := range hs[1:] {
		if !missing || (x.Status != acctPresent && x.Status != acctNeedRoleUpdate) {
			continue
		}
		if why := e.keepReason(t, x.Vendor, x.User); why != "" { // 관리자 계정: 있는 그대로 둔다
			x.Detail = why
			continue
		}
		if x.reset = true; x.Status == acctPresent {
			x.Status = acctNeedReset
		}
		e.blockReset(x)
	}
	// user2 는 user1 로 로그인해 덮어쓴다. user1 을 쓸 수 없으면 실패할 로그인만 늘어나므로 하지 않는다.
	if h.Status != acctPrimaryOK && h.Status != acctNeedCreate && !h.reset {
		for _, x := range hs[1:] {
			if x.reset {
				x.reset, x.Detail = false, acctNoUser1
				if x.Status == acctNeedRoleUpdate {
					x.Status = acctNeedReset
				}
			}
		}
	}
}

const acctNoUser1 = "user1 로 로그인할 수 없어 user2 비밀번호를 덮어쓰지 않음"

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
	user1 := true // user1 로 로그인할 수 있는가 (칸이 없으면 점검에서 이미 로그인됨)
	for _, h := range hs {
		second := h.spec != nil && h.spec.Second
		if h.reset && !isAcctFailure(h.Status) {
			switch {
			case e.dryRun: // 아직 만들지 않은 user1 로는 로그인할 수 없으므로 계획만 남긴다
				h.Status, h.Detail = acctWouldReset, "비밀번호를 설정값으로 덮어쓸 예정"
			case !second:
				h.Detail = "-"
				e.resetUser1Pass(h)
			case !user1:
				h.Status, h.Detail = acctNeedReset, acctNoUser1
			default:
				h.Detail = "-"
				e.resetUser2Pass(h)
			}
		}
		if !second {
			user1 = h.Status == acctCreated || h.Status == acctPassReset || h.Status == acctPrimaryOK
		}
	}
}

// dropUser1Creates 는 1순위 계정을 만들 칸을 대상에서 뺍니다 (의심되는 비밀번호로 만들면 다음 실행에서 "로그인 됨" 이 생겨 의심이 풀립니다).
// 그 서버의 덮어쓰기 표시도 지웁니다 (1순위 계정 로그인이 필요). 남은 대상, 만들지 않는 서버 수, 지운 덮어쓰기 칸 수를 돌려줍니다.
func dropUser1Creates(groups [][]*acctHost) (out [][]*acctHost, servers, cleared int) {
	for _, g := range groups {
		if h := g[0]; h.Status != acctNeedCreate || (h.spec != nil && h.spec.Second) {
			out = append(out, g)
			continue
		}
		servers++
		for _, h := range g[1:] {
			if h.reset {
				h.reset = false
				cleared++
			}
		}
		if rest := needCreateGroups([][]*acctHost{g[1:]}); len(rest) > 0 {
			out = append(out, rest[0])
		}
	}
	return out, servers, cleared
}

// passSuspect 는 설정한 1순위 비밀번호가 틀린 것으로 의심할 때 로그인을 거부한 서버 수입니다 (의심하지 않으면 0).
// 1순위 계정으로 로그인된 서버가 한 대도 없고, 거부한 서버가 limit(auth_fail_stop) 이상이면 의심합니다.
// 계정이 목록에 없거나 비활성인 서버의 거부는 비밀번호 때문이 아니므로 세지 않습니다. limit 0 이면 판정하지 않습니다.
func passSuspect(groups [][]*acctHost, limit int) int {
	n := 0
	for _, g := range groups {
		h := g[0]
		switch {
		case h.Status == acctPrimaryOK:
			return 0
		case h.Status == StatusAuthFail:
			n++
		case h.u1Rejected && !h.disabled && (h.u1Listed || h.u1ListErr || h.Detail != ""):
			n++
		}
	}
	if limit <= 0 || n < limit {
		return 0
	}
	return n
}

// countHosts 는 fn 이 참인 칸이 하나라도 있는 서버 수입니다.
func countHosts(groups [][]*acctHost, fn func(*acctHost) bool) int {
	n := 0
	for _, g := range groups {
		for _, h := range g {
			if fn(h) {
				n++
				break
			}
		}
	}
	return n
}

// dropUser1Resets 는 user1 을 덮어쓸 서버의 덮어쓰기 표시를 모두 지우고 (user2 도: user1 로 로그인해야 함) 지운 칸 수를 돌려줍니다.
func dropUser1Resets(groups [][]*acctHost) int {
	n := 0
	for _, g := range groups {
		if h := g[0]; !h.reset || (h.spec != nil && h.spec.Second) {
			continue
		}
		for _, h := range g {
			if h.reset {
				h.reset = false
				n++
			}
		}
	}
	return n
}

// confirmOverwrite 는 기존 계정의 비밀번호를 덮어쓸지 정합니다. suspect(비밀번호 오타 의심)면 y 대신 서버 수를 입력해야 합니다.
func confirmOverwrite(pr acctPrompter, af *accountFlags, need [][]*acctHost, suspect bool) bool {
	n := countResets(need)
	switch {
	case af.noPrompt:
	case af.yes && af.overwrite:
		fmt.Fprintf(pr.Out(), "\n-y -overwrite 이므로 묻지 않고 서버 %d대의 기존 계정(%d개) 비밀번호를 덮어씁니다. 이전 비밀번호는 되돌릴 수 없습니다.\n", resetServers(need), n)
		return true
	case af.yes:
		fmt.Fprintln(pr.Out(), "\n-y 만으로는 기존 계정의 비밀번호를 덮어쓰지 않습니다 (덮어쓰려면 -y -overwrite).")
	case prInteractive(pr) && suspect:
		return confirmCount(pr, "비밀번호를 덮어쓸", resetServers(need))
	case prInteractive(pr):
		prFlushInput(pr) // 점검 중이나 앞 질문에서 눌러 둔 y 가 답으로 읽히지 않게 비운다
		ok, err := pr.Confirm(fmt.Sprintf("\n서버 %d대의 기존 계정(%d개) 비밀번호를 덮어쓸까요? 이전 비밀번호는 되돌릴 수 없습니다.", resetServers(need), n), false)
		return ok && err == nil
	}
	return false
}

// confirmCount 는 서버 수 n 을 그대로 입력해야 참입니다 (비밀번호가 의심될 때의 확인).
func confirmCount(pr acctPrompter, what string, n int) bool {
	prFlushInput(pr)
	s, err := pr.Line(fmt.Sprintf("\n비밀번호가 틀렸을 수 있습니다. 그래도 진행하려면 %s 서버 수 %d 을(를) 입력하십시오 (그 밖은 취소): ", what, n))
	return (err == nil || errors.Is(err, io.EOF)) && s == strconv.Itoa(n)
}

// resetServers 는 덮어쓸 계정이 하나라도 있는 서버 수입니다.
func resetServers(groups [][]*acctHost) int {
	return countHosts(groups, func(h *acctHost) bool { return h.reset })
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
func printCreateTail(w io.Writer, dir string, groups [][]*acctHost, verified bool, hosts string) {
	var list []string
	for _, g := range groups {
		for _, h := range g {
			switch h.Status {
			case StatusSkippedAuthStop, acctSkippedWarmup, StatusTimeout, StatusUnreachable, "CANCELED":
				list = append(list, h.Target.ListLine())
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
	if hosts != "" {
		opt = " -hosts " + shQuote(hosts) + opt
	}
	if len(list) > 0 {
		path := filepath.Join(dir, acctRetryFile)
		if err := os.WriteFile(path, []byte(strings.Join(list, "\n")+"\n"), 0o600); err != nil {
			fmt.Fprintln(w, "경고: "+acctRetryFile+" 기록 실패: "+err.Error())
		} else {
			fmt.Fprintf(w, "\n시도하지 못했거나 접속하지 못한 서버 %d대 — 이 서버만 다시 실행:\n  auth_info create -user %s%s\n", len(list), filepath.ToSlash(path), opt)
		}
	}
	if !verified {
		fmt.Fprintln(w, "\n지금은 user2 계정이 있으면 완료로 봅니다. 실제 로그인까지 확인하려면: auth_info create -verify")
		fmt.Fprintln(w, "  (로그인되지 않는 계정은 물어본 뒤 설정 비밀번호로 덮어씁니다)")
	}
}
