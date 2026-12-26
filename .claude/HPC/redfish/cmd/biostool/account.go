//go:build acctonly

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// account.go 는 BMC 계정 생성(create)·비밀번호 변경(change)입니다 (확정 사양: ACCOUNT_SPEC.md).
//
//   - create: 1순위 계정(bios.conf user + pass.enc)이 BMC 에 없을 때, rf.conf 의 벤더 admin(2순위) 계정으로
//     로그인해 같은 id/pw 의 관리자 계정을 만든다. 같은 id 가 이미 있으면 덮어쓰지 않고 건너뛴다.
//     만든 뒤 새 계정으로 1회 로그인해 검증하고, 실패한 서버만 이번에 만든 계정을 되돌린다(롤백).
//   - change: 1순위 계정의 비밀번호를 새 비밀번호로 바꾼다 (새 비밀번호는 터미널에서 직접 2번 입력).
//     바꾼 뒤 새 비밀번호로 로그인 검증, 실패한 서버만 이전 비밀번호로 되돌린다. pass.enc 는 자동 갱신하지 않는다.
//   - 두 번째 공용 계정(bios.conf user2 + pass2.enc, 권한 user2_role)이 있으면 create 가 같은 호스트에 그 계정도 만든다
//     (2순위 로그인 1회로 두 계정을 차례로 만들고 각각 검증·롤백). change 는 1순위 계정만 바꾼다.
//   - 비밀번호는 어떤 출력·결과 파일·오류 메시지에도 싣지 않는다. 쓰기는 account*.go 만 하며
//     redfish.go 의 ModeAccount 허용목록(계정 경로·고정 본문 형태)과 ucsmxml 계정 모드를 지난다.

// 계정 작업 결과 상태 (account_result.tsv 의 result 열). 호스트 오류는 AUTH_FAIL/UNREACHABLE/TIMEOUT 등 기존 상태를 쓴다.
const (
	acctCreated        = "CREATED"                 // 만들고 새 계정 로그인 검증까지 통과
	acctWouldCreate    = "WOULD_CREATE"            // dry-run: 만들 계획 (전송 안 함)
	acctNeedCreate     = "NEED_CREATE"             // 점검: 2순위 계정으로만 로그인됨 (생성 대상)
	acctPrimaryOK      = "PRIMARY_OK"              // 1순위 계정으로 이미 로그인됨 (만들 필요 없음)
	acctPresent        = "PRESENT"                 // 두 번째 계정(user2)이 BMC 계정 목록에 이미 있음 (만들 필요 없음)
	acctExists         = "SKIP_EXISTS"             // 같은 id 가 이미 있어 만들지 않음
	acctNoAdmin        = "NO_ADMIN"                // rf.conf 에 이 벤더의 admin 계정이 없거나 벤더를 식별 못 함
	acctNoSlot         = "NO_FREE_SLOT"            // 빈 슬롯 없음
	acctRejected       = "REJECTED"                // BMC 가 요청을 거부
	acctVerifyFailRB   = "VERIFY_FAIL_ROLLED_BACK" // 검증 로그인 실패 → 롤백 완료
	acctRollbackFailed = "ROLLBACK_FAILED"         // 검증 실패 + 롤백도 실패 (수동 조치 필요)
	acctVerifyUnknown  = "VERIFY_UNKNOWN"          // 통신 오류로 검증하지 못함 (롤백하지 않음, 수동 확인)
	acctChanged        = "CHANGED"                 // 비밀번호 변경 + 새 비밀번호 로그인 검증 통과
	acctWouldChange    = "WOULD_CHANGE"            // dry-run
	acctNoAccount      = "NO_ACCOUNT"              // 변경할 id 가 BMC 에 없음 (create 필요)
	acctDisabled       = "ACCT_DISABLED"           // create 점검: 계정은 있으나 비활성 (비밀번호를 바꿔도 안 되므로 손대지 않음)
	acctCaseDiff       = "NAME_CASE_DIFF"          // create 점검: 이름의 대소문자만 다른 계정이 있음 (만들지도 바꾸지도 않음)
	acctSkippedWarmup  = "SKIPPED_WARMUP_FAIL"     // 웜업에서 실패가 많아 건너뜀
	// 두 번째 계정(user2)이 이미 있는데 권한이 설정(user2_role / user2_role_<vendor>)과 다를 때 (1순위 계정 권한은 바꾸지 않음).
	acctNeedRoleUpdate  = "NEED_ROLE_UPDATE"  // 점검: user2 권한이 설정과 다름 (권한 변경 대상)
	acctRoleUpdated     = "ROLE_UPDATED"      // RoleId 만 PATCH 하고 다시 읽어 확인까지 통과
	acctWouldRoleUpdate = "WOULD_ROLE_UPDATE" // dry-run: 권한 변경 계획 (전송 안 함)
	acctRoleUpdateFail  = "ROLE_UPDATE_FAIL"  // BMC 가 거부했거나 확인 실패 → 이전 권한으로 되돌림 (rollback 열)
)

const (
	acctDefaultWorkers = paceStart
	acctMaxWorkers     = 300
	acctWarmup         = 10 // 처음 10대는 한 대씩 처리 (이상 징후 확인)
	acctWarmFailMin    = 3  // 웜업 표본이 이만큼 이상이고 절반 이상 실패면 중단
	acctMaxMembers     = 64 // 계정 컬렉션 멤버 조회 상한
)

// acctHost 는 호스트 1대의 계정 작업 결과입니다.
type acctHost struct {
	Target   Target
	Vendor   string
	Model    string
	Op       string // create / change
	Source   string // 점검에서 로그인에 성공한 계정 출처 (credPrimary / credFallback)
	Status   string // 결과 상태 또는 호스트 오류 상태
	Method   string // 사용한 방식 (예: "POST /redfish/v1/AccountService/Accounts", "PATCH slot 5")
	Rollback string // "-" | "완료" | "실패"
	Detail   string
	Warn     string // 실장비 미확인 방식 경고
	User     string // 작업한 계정 ID (account_result.tsv 의 account 열)
	Login    string // user2 칸: 실제 로그인 확인 결과 (acctLoginOK/Fail/Unknown, "" = 시도 안 함)
	Stats    CallStats

	spec          *acctSpec // create: 만들 계정 (nil 이면 1순위 계정)
	createdMember string    // POST 로 만든 멤버 경로 (롤백용)
	slotPath      string    // 슬롯 PATCH 로 만든 슬롯 경로 (롤백용)
	// Role 은 이 호스트에 적용할 권한입니다 (setRoles: user2 는 벤더별 user2_role_<vendor>, 비면 spec 권한).
	Role    string
	curRole string // 이미 있는 user2 의 BMC RoleId (점검에서 읽은 값, 표시용)
	// vkey 는 setRoles 가 권한을 정할 때 쓴 벤더 키(fallbackVendorKey, 모르면 "")입니다. 권한을 묻는 질문의 묶음 기준.
	vkey string
	// roleAsked 는 Role 이 설정(user2_role*)이 아니라 운영자 답(askUser2Roles)에서 왔다는 표시입니다.
	// 설정에 없는 권한으로는 이미 있는 계정의 권한을 바꾸지 않습니다 (updateRole).
	roleAsked bool
	// u1Listed 는 1순위 칸에서 2순위로만 접속했을 때 그 세션의 계정 목록에 1순위 계정 이름이 있었다는 표시입니다
	// (있는데 거부됨 = 비밀번호 다름. cron 분류 classifyVerify 가 user1없음과 로그인실패를 가르는 데 씀).
	u1Listed bool
	// disabled 는 계정 목록에 이름이 있지만 Enabled=false 인 계정이라는 표시입니다 (user1 칸: u1Listed 와 함께, user2 칸: PRESENT 와 함께).
	// 비밀번호를 바꿔도 로그인되지 않으므로 cron·fix 는 비밀번호 재설정 대상으로 보지 않고 수동 조치로 남깁니다.
	disabled bool
	// otherName 은 계정 목록에 대소문자만 다른 이름으로 있을 때 그 이름입니다 (정확히 같은 이름이 있으면 "").
	otherName string
	// u1Rejected 는 create 점검에서 1순위 계정 로그인이 거부됐다는 표시입니다 (비밀번호 오타 의심 판정에 씀, passSuspect).
	u1Rejected bool
	// u1ListErr 는 2순위로만 접속한 세션에서 계정 목록을 읽지 못했다는 표시입니다 (user1 만 확인할 때 —
	// user1 이 없는지 비밀번호가 다른지 모름. 두 계정을 볼 때는 user2 칸의 Detail 로 같은 것을 알 수 있음).
	u1ListErr bool
	// reset 은 account create 에서 이 칸의 기존 계정 비밀번호를 설정값으로 덮어쓸 대상이라는 표시입니다.
	reset bool
	// u1RoleDiff 는 -role 로 user1 권한을 비교했을 때 1순위 계정의 BMC RoleId 가 Administrator 계열이 아니라는 표시입니다 (curRole 에 현재 값).
	u1RoleDiff bool
	// u1RoleErr 는 -role 인데 user1 권한을 판정하지 못한 이유입니다 (목록 못 읽음·목록에 user1 없음·RoleId 모름) — 정상으로 보지 않고 확인불가.
	u1RoleErr string
}

func newAcctHost(t Target, op string) *acctHost { return &acctHost{Target: t, Op: op, Rollback: "-"} }

// acctRole 은 이 칸에 적용할 권한입니다 (Role → spec 권한 → 관리자).
func (h *acctHost) acctRole() string {
	switch {
	case h.Role != "":
		return h.Role
	case h.spec != nil:
		return h.spec.Role
	}
	return roleAdministrator
}

// roleFor 는 계정 sp 를 벤더 vendor(아무 표기) 호스트에 만들 때의 권한입니다. 1순위 계정은 늘 sp.Role(관리자),
// 두 번째 계정은 user2_role_<vendor> 가 있으면 그 값, 없거나 벤더를 모르면 sp.Role(user2_role).
// 설정에 둘 다 없으면 운영자가 이번 실행에서 답한 값(askUser2Roles), 그것도 없으면 "" 입니다.
func (e *acctEnv) roleFor(sp acctSpec, vendor string) string {
	if !sp.Second || e.conf == nil {
		return sp.Role
	}
	key := fallbackVendorKey(vendor)
	if r := e.conf.User2Roles[key]; r != "" {
		return r
	}
	if sp.Role == "" {
		return e.asked[key]
	}
	return sp.Role
}

// setRoles 는 같은 호스트의 계정 칸들에 벤더 vendor 기준 권한을 정합니다 (벤더를 알게 된 뒤마다 다시 부름).
func (e *acctEnv) setRoles(hs []*acctHost, vendor string) {
	for _, h := range hs {
		if h.spec != nil {
			h.Role = e.roleFor(*h.spec, vendor)
			h.vkey = fallbackVendorKey(vendor)
			h.roleAsked = e.roleIsAsked(*h.spec, h.vkey, h.Role)
		}
	}
}

// acctSpec 은 만들 공용 계정 1개입니다: 1순위(bios.conf user + pass.enc, 관리자) 또는
// 두 번째(user2 + pass2.enc, 권한 user2_role). Pass 는 메모리에서만 쓴다.
type acctSpec struct {
	User, Pass string
	Role       string // roleAdministrator / roleOperator / roleReadOnly
	Second     bool   // 두 번째 계정 (user2)
}

// newCreateHosts 는 호스트 t 에 만들 계정마다 결과 칸을 만듭니다 (1순위 계정이 첫 칸).
func newCreateHosts(t Target, specs []acctSpec) []*acctHost {
	hs := make([]*acctHost, len(specs))
	for i := range specs {
		hs[i] = newAcctHost(t, "create")
		hs[i].spec, hs[i].User = &specs[i], specs[i].User
	}
	return hs
}

// name 은 요약·목록에 보일 이름입니다 (두 번째 계정 칸이면 "호스트(계정)").
func (h *acctHost) name() string {
	n := sanitizeDetail(h.Target.Hostname)
	if h.spec != nil && h.spec.Second {
		n += "(" + sanitizeDetail(h.spec.User) + ")"
	}
	return n
}

// setErr 는 호스트 오류(로그인·조회 실패)를 기록합니다.
func (h *acctHost) setErr(err error) {
	h.Status, _ = errStatus(err)
	h.Detail = errBrief(err)
	var rf *RFError
	if errors.As(err, &rf) && rf.Detail != "" {
		h.Detail = rf.Detail
	}
}

// acctEnv 는 계정 작업 실행 환경입니다. 비밀번호는 메모리에서만 쓴다.
type acctEnv struct {
	conf     *Config
	password string // 1순위 비밀번호 (create: 만들 계정의 비밀번호, change: 이전 비밀번호)
	newPass  string // change 의 새 비밀번호
	fb       *fallbackCreds
	dryRun   bool
	gap      time.Duration // 0 이면 Client 기본값 (테스트에서 -1)
	specs    []acctSpec    // create 로 만들 계정 (비면 1순위 계정 하나, newAcctEnv 가 채움)
	// admin 이 있으면 create 가 rf.conf 대신 이 계정으로 로그인합니다 (점검 끝: 1순위 계정 또는 운영자가 직접 입력한 관리자 계정).
	admin *fallbackAcct
	// asked 는 설정에 user2 권한이 없는 벤더(키 fallbackVendorKey, 모르는 벤더는 "")에 운영자가 이번 실행에서 답한 권한입니다
	// (askUser2Roles. 파일에는 쓰지 않음). createHosts 가 env 를 복사해도 같은 map 을 씁니다.
	asked map[string]string
	// staleOK 는 fix 가 todo 의 예전 IP 로 접속해도 되는지 물어 받은 답입니다 (키: fixEntry.Key, 다시 조치할 때 또 묻지 않음).
	staleOK map[string]bool
	// u1Only 는 user1 만 확인한다는 표시입니다 (access·-cron·fix·점검 끝 계정 단계에서 -user2 를 주지 않음, acctScopeEnv).
	// 2순위로만 접속한 호스트는 user1 이 없는지 비밀번호가 다른지 가르려고 같은 세션에서 계정 목록을 읽습니다.
	u1Only bool
	// skipRole 이면 권한을 비교하지 않습니다 (-role 없음: user2 권한다름 판정·권한 변경 없음). u1Role 이면 user1 권한도 비교합니다 (-role).
	skipRole bool
	// createMode 는 account create 의 덮어쓰기 규칙(planOverwrite)을 켭니다. loginCheck 는 -verify 입니다.
	createMode, loginCheck bool
	u1Role                 bool
	// gate 는 create 점검에서 틀린 벤더 관리자 비밀번호를 모든 서버에 시도하지 않게 막습니다 (nil 이면 막지 않음).
	gate *adminGate
	// prog 는 create 의 진행 줄입니다 (nil 이면 없음).
	prog *acctProgress
}

// newAcctEnv 는 계정 작업 환경을 만듭니다. bios.conf 에 user2 가 있으면 pass2_file 을 key_file 로 복호화해
// 두 번째 계정으로 넣습니다 (없거나 복호화하지 못하면 오류 — 만들 계정의 비밀번호를 모르는 채로 진행하지 않음).
func newAcctEnv(rc *runContext, dryRun bool) (*acctEnv, error) {
	e := &acctEnv{conf: rc.Conf, password: rc.Password, fb: rc.Fallback, dryRun: dryRun, asked: map[string]string{},
		skipRole: rc.Conf.roleOff, u1Role: rc.Conf.u1Role}
	e.specs = []acctSpec{{User: rc.Conf.User, Pass: rc.Password, Role: roleAdministrator}}
	if rc.Conf.User2 != "" {
		p2, err := readPassword(rc.Conf.Pass2File, rc.Conf.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("두 번째 계정(user2=%s) 비밀번호를 읽지 못함 — bash encrypt.sh 2 로 %s 를 만드십시오: %w", rc.Conf.User2, rc.Conf.Pass2File, err)
		}
		e.specs = append(e.specs, acctSpec{User: rc.Conf.User2, Pass: p2, Role: rc.Conf.User2Role, Second: true})
	}
	return e, nil
}

// acctScope 는 로그인 확인 경로(access·-cron·fix·점검 끝 계정 단계)의 실행 문맥(rc 의 복사본, 원본은 바꾸지 않음)입니다.
// 기본 조사는 user1 계정이 있고 로그인되는지뿐입니다. withUser2(-user2)가 아니면 bios.conf 의 user2 설정을 지워
// user2 로그인·목록 확인·생성·재설정·권한 질문이 모두 빠지고 pass2.enc 도 읽지 않습니다.
// withRole(-role)이 아니면 권한을 비교하지 않습니다 (user2 권한다름·권한 변경 없음, user1 권한 비교 없음).
// account create(auth_info create)는 이 함수를 쓰지 않습니다 (예전 그대로).
func acctScope(rc *runContext, withUser2, withRole bool) *runContext {
	if rc == nil || rc.Conf == nil {
		return rc
	}
	c := *rc.Conf
	c.roleOff, c.u1Role = !withRole, withRole
	if !withUser2 {
		c.User2, c.User2Role, c.User2Roles = "", "", nil
	}
	r := *rc
	r.Conf = &c
	return &r
}

// acctScopeEnv 는 acctScope 한 문맥과 그 계정 환경입니다. withUser2 가 아니면 user1 만 확인합니다 (u1Only).
func acctScopeEnv(rc *runContext, dryRun, withUser2, withRole bool) (*runContext, *acctEnv, error) {
	src := acctScope(rc, withUser2, withRole)
	env, err := newAcctEnv(src, dryRun)
	if err != nil {
		return src, nil, err
	}
	env.u1Only = !withUser2
	return src, env, nil
}

// accounts 는 만들 계정 목록입니다 (specs 가 비면 1순위 계정 하나, 관리자).
func (e *acctEnv) accounts() []acctSpec {
	if len(e.specs) > 0 {
		return e.specs
	}
	return []acctSpec{{User: e.conf.User, Pass: e.password, Role: roleAdministrator}}
}

// specOf 는 결과 칸 h 가 만들 계정입니다 (권한은 이 호스트에 정한 h.Role 이 있으면 그 값).
func (e *acctEnv) specOf(h *acctHost) acctSpec {
	sp := e.accounts()[0]
	if h.spec != nil {
		sp = *h.spec
	}
	if h.Role != "" {
		sp.Role = h.Role
	}
	return sp
}

func (e *acctEnv) opts(t Target, user, pass string, mode Mode, retries int) ClientOpts {
	return ClientOpts{
		BaseURL: t.BaseURL(), User: user, Pass: pass, Insecure: e.conf.Insecure,
		Timeout: e.conf.Timeout, Retries: retries, Mode: mode, Gap: e.gap,
	}
}

// ---- 계정 컬렉션 조회 (읽기) ----

// acctMember 는 BMC 계정 컬렉션의 멤버 1개입니다.
type acctMember struct {
	Path     string // 멤버의 @odata.id
	ID       string
	UserName string
	Enabled  bool
	RoleID   string
	Unknown  bool // 멤버를 읽지 못함 (빈 슬롯으로 취급하지 않음)
	Disabled bool // BMC 가 Enabled=false 라고 명시함 (Enabled 필드가 없으면 false)
}

// isEmptySlot 은 쓸 수 있는 빈 슬롯인지 봅니다: 이름이 비어 있고 비활성이며 숫자 Id 이고
// Dell 은 Id 3 이상 (1=익명 IPMI, 2=root).
func (m acctMember) isEmptySlot(vendor string) bool {
	if m.Unknown || m.UserName != "" || m.Enabled {
		return false
	}
	n, err := strconv.Atoi(m.ID)
	if err != nil || n < 2 { // Id 1 은 익명/예약 슬롯인 BMC 가 있어 쓰지 않는다
		return false
	}
	if strings.EqualFold(vendor, "Dell") && n < 3 {
		return false
	}
	return true
}

// accountsCollection 은 AccountService 가 알려 주는 계정 컬렉션 경로입니다 (읽지 못하면 기본값).
func accountsCollection(c *Client) string {
	const def = "/redfish/v1/AccountService/Accounts"
	var svc struct{ Accounts odataLink }
	if err := c.GetJSON("/redfish/v1/AccountService", &svc); err != nil {
		return def
	}
	if p, _, err := normalizePath(svc.Accounts.ID); err == nil && reAcctColl.MatchString(strings.ToLower(p)) {
		return p
	}
	return def
}

// listAccounts 는 계정 컬렉션의 멤버를 읽습니다 (GET 뿐, 상한 acctMaxMembers).
func listAccounts(c *Client, coll string) ([]acctMember, error) {
	var col struct {
		Members []odataLink `json:"Members"`
	}
	if err := c.GetJSON(coll, &col); err != nil {
		return nil, err
	}
	var out []acctMember
	for i, ml := range col.Members {
		if i >= acctMaxMembers {
			break
		}
		p, _, err := normalizePath(ml.ID)
		if err != nil || !reAcctMember.MatchString(strings.ToLower(p)) {
			continue
		}
		var m struct {
			ID       string
			UserName string
			Enabled  *bool
			RoleID   string `json:"RoleId"`
		}
		am := acctMember{Path: p, ID: p[strings.LastIndex(p, "/")+1:]}
		if err := c.GetJSON(p, &m); err != nil {
			am.Unknown = true
			out = append(out, am)
			continue
		}
		if m.ID != "" {
			am.ID = m.ID
		}
		am.UserName, am.RoleID = m.UserName, m.RoleID
		am.Enabled = m.Enabled != nil && *m.Enabled
		am.Disabled = m.Enabled != nil && !*m.Enabled // Enabled 가 없는 BMC 는 비활성으로 보지 않음
		out = append(out, am)
	}
	return out, nil
}

// findAccountExact 는 이름이 정확히 같은 멤버만 찾습니다 (change 용: 대소문자만 다른 남의 계정을 건드리지 않음).
func findAccountExact(ms []acctMember, name string) *acctMember {
	for i := range ms {
		if !ms[i].Unknown && ms[i].UserName != "" && ms[i].UserName == name {
			return &ms[i]
		}
	}
	return nil
}

func findAccount(ms []acctMember, name string) *acctMember {
	for i := range ms {
		if !ms[i].Unknown && ms[i].UserName != "" && strings.EqualFold(ms[i].UserName, name) {
			return &ms[i]
		}
	}
	return nil
}

// pickRole 은 BMC 의 Roles 컬렉션에서 권한 role 에 맞는 RoleId 를 고릅니다 (acctRoleIDs 후보 순서,
// 관리자면 Administrator → Admin → admin). 읽지 못하거나 맞는 것이 없으면 "" 이며 호출자가 후보를 순서대로 시도합니다.
func pickRole(c *Client, role string) string {
	var col struct {
		Members []odataLink `json:"Members"`
	}
	if err := c.GetJSON("/redfish/v1/AccountService/Roles", &col); err != nil {
		return ""
	}
	have := map[string]bool{}
	for _, m := range col.Members {
		if i := strings.LastIndex(strings.TrimRight(m.ID, "/"), "/"); i >= 0 {
			have[strings.TrimRight(m.ID, "/")[i+1:]] = true
		}
	}
	for _, r := range acctRoleIDs[role] {
		if have[r] {
			return r
		}
	}
	return ""
}

// roleCandidates 는 보낼 RoleId 를 시도 순서대로 돌려줍니다: BMC Roles 에서 고른 picked 가 있으면 그것 하나,
// 없으면 권한 role 의 후보 전체 (Cisco CIMC 는 소문자 이름 admin / user / read-only 먼저). 생성·권한 변경이 같이 씁니다.
func roleCandidates(role, vendor, picked string) []string {
	if picked != "" {
		return []string{picked}
	}
	ids := acctRoleIDs[role]
	if strings.EqualFold(vendor, "Cisco") {
		return []string{ids[len(ids)-1], ids[0]}
	}
	return ids
}

// lightInfo 는 벤더·모델만 가볍게 읽습니다 (ServiceRoot 와 Systems 첫 멤버, GET 2~3회).
func lightInfo(c *Client) (vendor, model string) {
	b, err := c.GetRaw(rootPath)
	if err != nil {
		return "", ""
	}
	vendor = vendorFromServiceRoot(b)
	var root struct{ Systems odataLink }
	_ = json.Unmarshal(b, &root)
	sys := orDefault(root.Systems.ID, defaultSystemsPath)
	var col struct {
		Members []odataLink `json:"Members"`
	}
	if c.GetJSON(sys, &col) == nil && len(col.Members) > 0 {
		var s struct{ Manufacturer, Model string }
		if c.GetJSON(col.Members[0].ID, &s) == nil {
			model = s.Model
			if v := fallbackVendorKey(s.Manufacturer); v != "" {
				vendor = v
			}
		}
	}
	return vendor, model
}

// ---- 관리자(2순위) 계정으로 계정 모드 로그인 ----

// openAdmin 은 대상 BMC 의 벤더를 비인증 ServiceRoot 로 식별하고 rf.conf 의 그 벤더 admin 계정으로
// ModeAccount Client 를 로그인해 돌려줍니다 (로그인 1회, 재시도 없음). 실패해도 Client 는 nil 이 아닙니다.
func (e *acctEnv) openAdmin(t Target) (*Client, string, error) {
	if e.admin != nil { // 지정한 계정: 벤더와 무관하게 그 계정으로 로그인 1회 (벤더는 로그인 뒤 lightInfo 로)
		c := NewClient(e.opts(t, e.admin.user, e.admin.pass, ModeAccount, 0))
		return c, "", c.Login()
	}
	probe := NewClient(e.opts(t, "", "", ModeReadOnly, 0))
	b, err := probe.ServiceRootNoAuth()
	_ = probe.Close()
	if fb := e.fb.forTarget(t); fb.hostSet() {
		// 이 서버만 rf.conf 에 따로 적은 관리자 계정(host:<호스트>_user): 벤더 식별과 무관하게 그 계정으로 로그인 1회
		vendor := ""
		if err == nil {
			vendor = vendorFromServiceRoot(b)
		}
		user, pass, _ := fb.lookup(vendor)
		c := NewClient(e.opts(t, user, pass, ModeAccount, 0))
		return c, vendor, c.Login()
	}
	if err != nil {
		return NewClient(e.opts(t, "", "", ModeAccount, 0)), "", err
	}
	vendor := vendorFromServiceRoot(b)
	if vendor == "" {
		return NewClient(e.opts(t, "", "", ModeAccount, 0)), "", &RFError{Status: StatusAuthFail, Detail: "BMC 벤더를 식별하지 못해 admin 계정을 고르지 않음"}
	}
	user, pass, ok := e.fb.lookup(vendor)
	if !ok {
		return NewClient(e.opts(t, "", "", ModeAccount, 0)), vendor, &RFError{Status: StatusAuthFail, Detail: "rf.conf 에 " + vendorLabel(vendor) + " admin 계정 없음"}
	}
	c := NewClient(e.opts(t, user, pass, ModeAccount, 0))
	return c, vendor, c.Login()
}

// resolveVendor 는 대상 BMC 의 벤더 키를 인증 없는 ServiceRoot 로 식별합니다 (openAdmin 과 같은 경로, 로그인 없음 —
// 인증 실패 기록을 남기지 않음). 접속하지 못하거나 식별하지 못하면 "" 입니다.
func (e *acctEnv) resolveVendor(t Target) string {
	if t.Err != "" || t.XML {
		return ""
	}
	probe := NewClient(e.opts(t, "", "", ModeReadOnly, 0))
	b, err := probe.ServiceRootNoAuth()
	_ = probe.Close()
	if err != nil {
		return ""
	}
	return vendorFromServiceRoot(b)
}

// verifyLogin 은 계정 user/pass 로 1회 로그인해 봅니다 (읽기 전용 Client, 재시도 없음).
func (e *acctEnv) verifyLogin(t Target, user, pass string) error {
	c := NewClient(e.opts(t, user, pass, ModeReadOnly, 0))
	err := loginChecked(c)
	_ = c.Close()
	return err
}

// ---- 점검 (create 의 1단계) ----

// probeCreate 는 1순위 계정 칸만 돌려줍니다 (probeCreateAll 참고).
func (e *acctEnv) probeCreate(t Target) *acctHost { return e.probeCreateAll(t)[0] }

// probeCreateAll 은 1순위 계정으로 로그인해 보고 (실패하면 2순위로) 어느 쪽으로 붙는지 기록합니다. 쓰기 없음.
// 두 번째 계정이 있으면 같은 세션에서 계정 목록을 읽어 그 이름이 있는지(PRESENT) 없는지(NEED_CREATE) 봅니다
// (두 번째 계정으로 로그인해 보지 않음 — 인증 실패 기록을 남기지 않기 위함). 목록을 못 읽으면 생성 단계에서 다시 확인합니다.
// account create(createMode)는 순서가 다릅니다: 관리자 먼저 (probeAdminFirst).
func (e *acctEnv) probeCreateAll(t Target) []*acctHost {
	hs := newCreateHosts(t, e.accounts())
	h := hs[0]
	if t.Err != "" {
		for _, x := range hs {
			x.Status = t.Err
		}
		return hs
	}
	if e.createMode {
		e.probeAdminFirst(t, hs)
		e.planOverwrite(t, hs)
		return hs
	}
	c, li, err := loginWithFallback(e.opts(t, e.conf.User, e.password, ModeReadOnly, e.conf.Retries), e.fb.forTarget(t))
	defer func() {
		_ = c.Close()
		h.Stats = li.stats(c)
	}()
	if err != nil {
		for _, x := range hs {
			x.setErr(err)
		}
		return hs
	}
	h.Source = li.Source
	h.Vendor, h.Model = lightInfo(c)
	e.setRoles(hs, h.Vendor)
	h.Status = acctNeedCreate
	if li.Source == credPrimary {
		h.Status = acctPrimaryOK
	}
	// 계정 목록은 user2 를 볼 때, user1 만 보며 2순위로 접속했을 때(user1 없음/비밀번호 다름 판정), -role 로 user1 권한을 볼 때만 읽는다.
	if len(hs) > 1 || (e.u1Only && li.Source != credPrimary) || (e.u1Role && li.Source == credPrimary) {
		members, lerr := listAccounts(c, accountsCollection(c))
		if e.u1Role && li.Source == credPrimary {
			h.u1RoleDiff, h.u1RoleErr, h.curRole = u1RoleCheck(members, lerr, h.User)
		}
		if li.Source != credPrimary {
			h.markUser1(members, lerr)
		}
		e.markUser2(hs, members, lerr)
	}
	return hs
}

// anyUnknown 은 읽지 못한 멤버가 있는지 봅니다 (멤버 GET 실패) — 이름이 안 보여도 "없다" 고 단정하지 않는다.
func anyUnknown(members []acctMember) bool {
	for _, m := range members {
		if m.Unknown {
			return true
		}
	}
	return false
}

// otherName 은 findAccount 로 찾은 m 이 이름의 대소문자만 다른 계정이면 그 이름입니다 (정확히 같은 계정이 있으면 "").
func otherName(members []acctMember, m *acctMember, name string) string {
	if findAccountExact(members, name) != nil {
		return ""
	}
	return m.UserName
}

// markUser1 은 관리자 세션의 계정 목록으로 user1 칸에 이름이 있는지·비활성인지·목록을 못 읽었는지 적습니다.
func (h *acctHost) markUser1(members []acctMember, lerr error) {
	h.u1ListErr = lerr != nil
	if lerr != nil {
		return
	}
	if m := findAccount(members, h.User); m != nil {
		h.u1Listed = true
		h.disabled = m.Disabled
		h.otherName = otherName(members, m, h.User)
	} else if anyUnknown(members) {
		h.Detail = acctListPartial
	}
}

// markUser2 는 계정 목록으로 두 번째 계정 칸을 판정합니다 (있음 / 권한 다름 / 없음, 목록이 불완전하면 Detail 에 사유).
func (e *acctEnv) markUser2(hs []*acctHost, members []acctMember, lerr error) {
	h := hs[0]
	for _, x := range hs[1:] {
		x.Source, x.Vendor, x.Model = h.Source, h.Vendor, h.Model
		m := findAccount(members, x.User)
		switch {
		case lerr != nil:
			x.Status, x.Detail = acctNeedCreate, "계정 목록을 읽지 못함 — 생성 단계에서 다시 확인"
		case m != nil:
			x.Status, x.curRole, x.disabled = acctPresent, m.RoleID, m.Disabled
			x.otherName = otherName(members, m, x.User)
			if !e.skipRole && user2RoleDiffers(findAccountExact(members, x.User), x.acctRole()) {
				x.Status = acctNeedRoleUpdate
			}
		case anyUnknown(members):
			x.Status, x.Detail = acctNeedCreate, acctListPartial
		default:
			x.Status = acctNeedCreate
		}
	}
}

// acctListPartial 은 계정 목록은 읽었지만 멤버 일부를 읽지 못해 그 계정이 있는지 모를 때의 사유입니다 (cron·fix 는 확인불가로 봄).
const acctListPartial = "계정 목록 일부를 읽지 못함 — 계정 유무 모름, 생성 단계에서 다시 확인"

// user2RoleDiffers 는 이미 있는 user2 멤버 m(이름이 정확히 같은 것, 없으면 nil)의 권한이 want 와 달라 바꿀 대상인지 봅니다.
// 현재 RoleId 가 허용 범위(acctRoleIDs) 밖이거나 모르면 바꾸지 않습니다 (되돌릴 값도 허용 범위여야 하므로).
// u1RoleCheck 는 -role 의 user1 권한 판정입니다: Administrator 계열이 아니면 diff, 판정할 수 없으면 errText(정상으로 보지 않음).
// 권한이 낮은 user1 은 계정 목록을 못 읽는 BMC 가 많아, 목록 실패·user1 안 보임·RoleId 모름을 모두 확인불가로 둡니다.
func u1RoleCheck(members []acctMember, lerr error, user string) (diff bool, errText, cur string) {
	if lerr != nil {
		return false, "권한 확인 못 함 — 계정 목록을 읽지 못함 (" + errBrief(lerr) + ")", ""
	}
	m := findAccountExact(members, user)
	switch {
	case m == nil:
		return false, "권한 확인 못 함 — 계정 목록에 보이지 않음", ""
	case acctRoleOf(m.RoleID) == "":
		return false, "권한 확인 못 함 — RoleId " + orDefault(sanitizeDetail(m.RoleID), "없음"), m.RoleID
	}
	return user2RoleDiffers(m, roleAdministrator), "", m.RoleID
}

func user2RoleDiffers(m *acctMember, want string) bool {
	if m == nil || want == "" { // 설정에 권한이 없으면(want "") 비교할 기준이 없어 바꾸지 않는다
		return false
	}
	cur := acctRoleOf(m.RoleID)
	return cur != "" && cur != want
}

// ---- 생성 (create 의 2단계) ----

// createOnHost 는 계정 칸 하나를 만듭니다 (createGroup 참고).
func (e *acctEnv) createOnHost(h *acctHost) { e.createGroup([]*acctHost{h}) }

// createGroup 은 같은 호스트(hs 는 모두 같은 Target)에 만들 계정들을 2순위 계정 로그인 1회로 차례로 만들고
// 각각 새 계정 로그인으로 검증·롤백합니다 (dry-run 이면 계획만). 호출 수는 첫 칸에 모읍니다.
func (e *acctEnv) createGroup(hs []*acctHost) {
	h0 := hs[0]
	t := h0.Target
	c, vendor, err := e.openAdmin(t)
	defer func() {
		_ = c.Close()
		st := c.Stats()
		h0.Stats.Gets += st.Gets
		h0.Stats.Posts += st.Posts
		h0.Stats.Patches += st.Patches
		h0.Stats.Deletes += st.Deletes
	}()
	if err != nil {
		for _, h := range hs {
			if e.admin == nil && (vendor == "" || strings.Contains(err.Error(), "admin 계정 없음")) {
				h.Status, h.Detail = acctNoAdmin, errDetail(err)
			} else {
				h.setErr(err)
			}
		}
		return
	}
	for _, s := range e.accounts() {
		c.AddSecret(s.Pass)
	}
	if h0.Vendor == "" || h0.Model == "" {
		v, m := lightInfo(c)
		if h0.Vendor == "" {
			h0.Vendor = v
		}
		if h0.Model == "" {
			h0.Model = m
		}
	}
	if vendor == "" {
		vendor = fallbackVendorKey(h0.Vendor)
	}
	prevKey := make([]string, len(hs))
	for i, h := range hs {
		prevKey[i] = h.vkey
	}
	e.setRoles(hs, vendor) // 로그인 뒤 확인한 벤더로 user2 권한을 다시 정한다
	// 로그인 전에 벤더를 몰라("") 운영자가 "벤더 미확인"으로 답한 권한은 실제 벤더 키로 옮겨 쓴다 (다시 묻지 않음).
	// e.asked 는 여러 고루틴이 함께 읽으므로 여기서는 쓰지 않고 칸에만 넣는다.
	if r := e.asked[""]; r != "" {
		for i, h := range hs {
			if h.spec != nil && h.spec.Second && h.Role == "" && prevKey[i] == "" {
				h.Role, h.roleAsked = r, true
			}
		}
	}
	coll := accountsCollection(c)
	for _, h := range hs {
		if h.Vendor == "" {
			h.Vendor = h0.Vendor
		}
		if h.Model == "" {
			h.Model = h0.Model
		}
		e.createOne(c, h, vendor, coll)
	}
}

// createOne 은 열린 admin 세션 c 로 계정 칸 h 의 계정을 만들고 검증·롤백합니다.
// 계정 목록은 매번 다시 읽는다 (앞 계정이 빈 슬롯을 썼을 수 있음).
func (e *acctEnv) createOne(c *Client, h *acctHost, vendor, coll string) {
	t := h.Target
	sp := e.specOf(h)
	h.User = sp.User
	if sp.Role == "" { // 권한이 정해지지 않은 채로는 보내지 않는다 (askUser2Roles 가 먼저 채움)
		h.Status, h.Detail = acctRejected, noRoleDetail(sp.User)
		return
	}
	members, err := listAccounts(c, coll)
	if err != nil {
		h.setErr(err)
		return
	}
	if m := findAccount(members, sp.User); m != nil {
		h.Status = acctExists
		h.Detail = fmt.Sprintf("id 가 이미 있음 (slot %s, enabled=%t, role=%s) — 덮어쓰지 않음. 비밀번호가 다르면 change 또는 BMC 에서 확인", m.ID, m.Enabled, orDefault(m.RoleID, "-"))
		if sp.Second {
			h.curRole = m.RoleID
			e.updateRole(c, h, findAccountExact(members, sp.User), sp, vendor)
		} else if e.createMode {
			// 점검 때 목록을 못 읽어 생성 대상이 됐지만 실은 있는 계정이다. 로그인은 되지 않았으므로 완료로 두지 않는다.
			h.Status = acctNeedReset
			h.Detail = "계정이 이미 있으나 설정 비밀번호로 로그인되는 것을 확인하지 못함 — 다시 실행하면 확인하고 덮어쓸지 묻습니다"
		}
		return
	}
	var slots []acctMember
	for _, m := range members {
		if m.isEmptySlot(vendor) {
			slots = append(slots, m)
		}
	}
	role := pickRole(c, sp.Role)

	plan := e.planCreate(sp, vendor, coll, slots, role)
	h.Method, h.Warn = plan.method, plan.warn
	if e.dryRun {
		h.Status = acctWouldCreate
		h.Detail = plan.dryText
		return
	}
	h.Status = "" // 점검 상태(NEED_CREATE)를 지운다: runCreate 가 정하지 않은 실패는 아래에서 REJECTED 로 (예전: NEED_CREATE 로 남아 실패로 안 셈)
	created, errText := e.runCreate(c, h, plan)
	if !created {
		if h.Status == "" {
			h.Status = acctRejected
			if len(slots) == 0 && (strings.Contains(errText, "HTTP 405") || strings.Contains(errText, "HTTP 501")) {
				h.Status = acctNoSlot
				errText += " — 빈 슬롯도 없음"
			}
			if !strings.Contains(errText, "HTTP ") && !strings.Contains(errText, "허용목록") {
				// 응답을 못 받음(연결 끊김·시간 초과): 요청이 BMC 에 닿아 만들어졌을 수 있다
				errText += " — 응답을 받지 못함, 만들어졌을 수 있음 (다시 실행하면 점검에서 '이미 있음' 으로 확인)"
			}
		}
		h.Detail = errText
		return
	}

	// 검증: 새 계정으로 1회 로그인
	verr := e.verifyLogin(t, sp.User, sp.Pass)
	if verr == nil {
		h.Status = acctCreated
		return
	}
	st, _ := errStatus(verr)
	if st != StatusAuthFail {
		h.Status = acctVerifyUnknown
		h.Detail = "계정은 만들었으나 검증 로그인을 통신 오류로 하지 못함 (" + errBrief(verr) + ") — 롤백하지 않음, 수동 확인"
		return
	}
	// 검증 로그인이 인증 거부 → 이번에 만든 계정을 되돌린다.
	if e.rollbackCreate(c, h, coll, vendor) {
		h.Status, h.Rollback = acctVerifyFailRB, "완료"
		h.Detail = "새 계정 로그인 검증 실패(" + errBrief(verr) + ") — 만든 계정을 되돌림"
	} else {
		h.Status, h.Rollback = acctRollbackFailed, "실패"
		h.Detail = "새 계정 로그인 검증 실패 + 롤백 실패 — BMC 에서 계정 " + sp.User + " 를 수동 확인/삭제하십시오"
	}
}

// updateRole 은 이미 있는 두 번째 계정(user2) m 의 권한이 sp.Role 과 다르면 RoleId 만 바꿉니다 (h 는 SKIP_EXISTS 로 채워져 들어옴).
// 이름이 정확히 같은 user2 멤버(m)만, 현재·새 RoleId 모두 허용 범위(acctRoleIDs)일 때만, 로그인한 관리자 계정이 아닐 때만 바꿉니다.
// 그 멤버를 AllowAccountRoleTarget 로 등록해 {"RoleId": R} PATCH 만 보내고 (비밀번호·Enabled·잠금은 건드리지 않음),
// 다시 읽어 권한 계열이 맞는지 확인합니다. 맞지 않으면 이전 RoleId 로 되돌리고 다시 읽어 확인합니다. dry-run 이면 계획만.
func (e *acctEnv) updateRole(c *Client, h *acctHost, m *acctMember, sp acctSpec, vendor string) {
	if e.skipRole { // -role 없는 로그인 확인 경로: 권한은 조사·변경하지 않는다
		return
	}
	if h.roleAsked { // 권한이 설정에 없어 운영자가 이번에 고른 값이므로 이미 있는 계정의 권한은 바꾸지 않는다
		h.Detail += " — 권한이 설정(user2_role*)에 없어 이미 있는 계정의 권한은 바꾸지 않음"
		return
	}
	if m == nil {
		if h.curRole != "" && acctRoleOf(h.curRole) != sp.Role {
			h.Detail += " — 이름의 대소문자가 달라 권한을 바꾸지 않음"
		}
		return
	}
	cur := acctRoleOf(m.RoleID)
	switch {
	case cur == sp.Role:
		return
	case cur == "":
		h.Detail += " — 현재 권한이 Administrator/Operator/ReadOnly 계열이 아니라 권한을 바꾸지 않음 (BMC 에서 확인)"
		return
	case strings.EqualFold(e.loginUser(h.Target, vendor), sp.User):
		h.Detail += " — 로그인한 관리자 계정과 같아 권한을 바꾸지 않음"
		return
	}
	if why := e.keepReason(h.Target, vendor, sp.User); why != "" {
		h.Detail += " — " + why
		return
	}
	cands := roleCandidates(sp.Role, vendor, pickRole(c, sp.Role))
	h.Method = "PATCH " + m.Path + " RoleId"
	if e.dryRun {
		h.Status = acctWouldRoleUpdate
		h.Detail = fmt.Sprintf("권한 변경 계획 %s → %s: PATCH %s {\"RoleId\":%q} (RoleId 만, 다른 속성은 보내지 않음)", m.RoleID, sp.Role, m.Path, cands[0])
		return
	}
	if err := c.AllowAccountRoleTarget(m.Path); err != nil {
		h.Status, h.Detail = acctRoleUpdateFail, "내부 오류: "+err.Error()
		return
	}
	sent, last := "", ""
	for i, r := range cands {
		st, _, err := c.AccountPatch(m.Path, map[string]interface{}{"RoleId": r})
		if err == nil || (st >= 200 && st < 300) { // 2xx 인데 응답을 끝까지 못 받았어도 다시 읽어 확인한다
			sent = r
			break
		}
		last = writeBrief(st, err)
		if (st == http.StatusBadRequest || st == http.StatusMethodNotAllowed || st == http.StatusNotImplemented || st == http.StatusNotFound) && i+1 < len(cands) {
			continue
		}
		break
	}
	if sent == "" {
		h.Status, h.Detail = acctRoleUpdateFail, "권한 변경 거부 ("+last+") — 권한은 그대로 "+m.RoleID
		return
	}
	h.Method = "PATCH " + m.Path + " RoleId=" + sent
	got, rerr := readRoleID(c, m.Path)
	if rerr != nil {
		h.Status = acctVerifyUnknown
		h.Detail = "권한 변경을 보냈으나 다시 읽지 못함 (" + errBrief(rerr) + ") — 되돌리지 않음, BMC 에서 " + sp.User + " 권한을 수동 확인"
		return
	}
	if acctRoleOf(got) == sp.Role {
		h.Status, h.Detail = acctRoleUpdated, "권한 "+m.RoleID+" → "+got
		return
	}
	// 다시 읽은 권한이 다르다 → 이전 RoleId 로 되돌리고 확인한다.
	if _, _, perr := c.AccountPatch(m.Path, map[string]interface{}{"RoleId": m.RoleID}); perr == nil {
		if back, berr := readRoleID(c, m.Path); berr == nil && back == m.RoleID {
			h.Status, h.Rollback = acctRoleUpdateFail, "완료"
			h.Detail = "권한 변경 확인 실패 (다시 읽은 RoleId=" + orDefault(got, "-") + ") — 이전 권한 " + m.RoleID + " 으로 되돌림"
			return
		}
	}
	h.Status, h.Rollback = acctRollbackFailed, "실패"
	h.Detail = "권한 변경 확인 실패 + 되돌리기 실패 — BMC 에서 계정 " + sp.User + " 의 권한을 수동 확인하십시오 (이전 " + m.RoleID + ")"
}

// loginUser 는 createGroup 이 로그인한 관리자 계정 이름입니다 (openAdmin 과 같은 선택: 지정 계정, 없으면 rf.conf 의 벤더 계정).
func (e *acctEnv) loginUser(t Target, vendor string) string {
	if e.admin != nil {
		return e.admin.user
	}
	u, _, _ := e.fb.forTarget(t).lookup(vendor)
	return u
}

// readRoleID 는 계정 멤버의 RoleId 를 다시 읽습니다 (GET 1회).
func readRoleID(c *Client, member string) (string, error) {
	var m struct {
		RoleID string `json:"RoleId"`
	}
	err := c.GetJSON(member, &m)
	return m.RoleID, err
}

func errDetail(err error) string {
	var rf *RFError
	if errors.As(err, &rf) && rf.Detail != "" {
		return rf.Detail
	}
	return errBrief(err)
}

// createStep 은 계정 생성 시도 1회(POST 본문 또는 슬롯 PATCH)입니다.
type createStep struct {
	kind   string // "POST" | "PATCH"
	path   string // POST: 컬렉션, PATCH: 멤버
	body   map[string]interface{}
	slotID string
}

type createPlan struct {
	steps   []createStep
	method  string
	warn    string
	dryText string
}

// planCreate 는 벤더별 생성 순서를 정합니다.
//   - Dell: 빈 슬롯이 있으면 슬롯 PATCH (iDRAC8/9 verified), 없으면 POST (iDRAC10 verified).
//   - HPE: POST(RoleId) → 거부(400)면 POST(Oem 권한: iLO4). 슬롯 없음.
//   - 그 밖: POST → 405/501/404 면 빈 슬롯 PATCH (Lenovo Purley).
//
// 미확인 방식(실장비 검증 전)은 warn 에 사유를 적고 그대로 적용을 허용한다 (사양: 경고만).
// role 은 BMC Roles 에서 고른 RoleId (비면 sp.Role 의 후보를 순서대로, Cisco CIMC 는 소문자 이름 먼저).
func (e *acctEnv) planCreate(sp acctSpec, vendor, coll string, slots []acctMember, role string) *createPlan {
	roles := roleCandidates(sp.Role, vendor, role)
	postBody := func(r string) map[string]interface{} {
		b := map[string]interface{}{"UserName": sp.User, "Password": sp.Pass, "RoleId": r}
		if !strings.EqualFold(vendor, "HPE") {
			b["Enabled"] = true
		}
		if strings.EqualFold(vendor, "cray") {
			b["PasswordChangeRequired"] = false // AMI: 생략하면 true 로 처리되어 첫 로그인 전에 변경을 요구함
		}
		return b
	}
	p := &createPlan{}
	addPost := func() {
		for _, r := range roles {
			p.steps = append(p.steps, createStep{kind: "POST", path: coll, body: postBody(r)})
		}
		if strings.EqualFold(vendor, "HPE") {
			priv := hpeOemPrivileges(sp.Role)
			for _, ok := range []string{"Hpe", "Hp"} {
				p.steps = append(p.steps, createStep{kind: "POST", path: coll, body: map[string]interface{}{
					"UserName": sp.User, "Password": sp.Pass,
					"Oem": map[string]interface{}{ok: map[string]interface{}{"LoginName": sp.User, "Privileges": priv}},
				}})
			}
		}
	}
	addSlot := func() {
		if len(slots) == 0 {
			return
		}
		s := slots[0]
		for _, r := range roles {
			p.steps = append(p.steps, createStep{kind: "PATCH", path: s.Path, slotID: s.ID, body: map[string]interface{}{
				"UserName": sp.User, "Password": sp.Pass, "RoleId": r, "Enabled": true,
			}})
		}
	}
	switch {
	case strings.EqualFold(vendor, "Dell"):
		addSlot()
		addPost()
		if len(slots) > 0 {
			p.method = "PATCH 빈 슬롯 " + slots[0].ID + " (iDRAC8/9 방식)"
			p.warn = "Dell 빈 슬롯 PATCH 는 iDRAC8/9 에서 verified, iDRAC10 은 POST 만 verified — 거부되면 POST 로 다시 시도"
		} else {
			p.method = "POST " + coll + " (iDRAC10 방식)"
		}
	default:
		addPost()
		addSlot()
		p.method = "POST " + coll
		if len(slots) > 0 {
			p.method += " (거부 시 슬롯 PATCH)"
		}
		switch strings.ToLower(vendor) {
		case "cisco", "cray", "supermicro":
			p.warn = "실장비 미확인 방식 (id_json 문서 근거)"
		}
	}
	p.dryText = "생성 요청 본문(비밀번호 제외): " + maskedBody(p.steps)
	return p
}

// hpeOemPrivileges 는 RoleId 를 거부하는 HPE iLO4 에 보낼 Oem 권한입니다 (iLO 의 기본 역할 구성과 같게).
func hpeOemPrivileges(role string) map[string]bool {
	switch role {
	case roleReadOnly:
		return map[string]bool{"LoginPriv": true}
	case roleOperator:
		return map[string]bool{"LoginPriv": true, "RemoteConsolePriv": true, "VirtualMediaPriv": true, "VirtualPowerAndResetPriv": true}
	}
	return map[string]bool{"LoginPriv": true, "RemoteConsolePriv": true, "VirtualMediaPriv": true,
		"VirtualPowerAndResetPriv": true, "iLOConfigPriv": true, "UserConfigPriv": true}
}

// maskedBody 는 dry-run 에 보여 줄 첫 단계 본문입니다. Password 값은 ***** 로 가립니다.
func maskedBody(steps []createStep) string {
	if len(steps) == 0 {
		return "(보낼 요청 없음)"
	}
	cp := map[string]interface{}{}
	for k, v := range steps[0].body {
		cp[k] = v
	}
	if _, ok := cp["Password"]; ok {
		cp["Password"] = "*****"
	}
	b, _ := json.Marshal(cp)
	return steps[0].kind + " " + steps[0].path + " " + string(b)
}

// runCreate 는 단계를 순서대로 시도합니다. 400/405/501/404(요청 형태 거부) 만 다음 단계로 넘어가고
// 인증·권한(401/403)·그 밖의 오류는 즉시 멈춥니다 (같은 요청을 반복해 보내지 않음).
func (e *acctEnv) runCreate(c *Client, h *acctHost, p *createPlan) (bool, string) {
	var last string
	for i, s := range p.steps {
		var st int
		var err error
		member := ""
		switch s.kind {
		case "POST":
			st, member, _, err = c.AccountPost(s.path, s.body)
		case "PATCH":
			if aerr := c.AllowAccountTarget(s.path); aerr != nil {
				return false, "내부 오류: " + aerr.Error()
			}
			st, _, err = c.AccountPatch(s.path, s.body)
		}
		if err == nil {
			h.Method = s.kind + " " + s.path
			if s.kind == "POST" {
				h.createdMember = member
			}
			if s.kind == "PATCH" {
				h.slotPath = s.path
			}
			return true, ""
		}
		last = writeBrief(st, err)
		switch st {
		case http.StatusBadRequest, http.StatusMethodNotAllowed, http.StatusNotImplemented, http.StatusNotFound:
			if i+1 < len(p.steps) {
				continue
			}
		case http.StatusUnauthorized, http.StatusForbidden:
			h.Status = acctRejected
			return false, "권한 없음 또는 인증 거부 (" + last + ") — admin 계정에 사용자 관리 권한이 있는지 확인"
		}
		if st >= 200 && st < 300 {
			// 2xx 인데 응답을 끝까지 받지 못함: 만들어졌을 수 있다.
			h.Status = acctVerifyUnknown
			return false, "BMC 가 HTTP " + strconv.Itoa(st) + " 로 받았으나 응답을 끝까지 못 받음 — 만들어졌을 수 있음, 수동 확인"
		}
		return false, last
	}
	return false, last
}

// writeBrief 는 쓰기 실패의 한 줄 설명입니다 (BMC 메시지만, 비밀번호는 Client 가 이미 지움).
func writeBrief(code int, err error) string {
	if errors.Is(err, ErrNotAllowed) {
		return "허용목록·본문 검사에서 막혀 보내지 않음"
	}
	if code != 0 {
		return fmt.Sprintf("HTTP %d: %s", code, bmcMessage(err))
	}
	return errBrief(err)
}

// rollbackCreate 는 이번 실행이 만든 계정을 되돌립니다. POST 로 만들었으면 멤버 DELETE(없으면 슬롯 비우기),
// 슬롯 PATCH 로 만들었으면 비활성 → 이름 비우기. 하나라도 성공하지 못하면 false.
func (e *acctEnv) rollbackCreate(c *Client, h *acctHost, coll, vendor string) bool {
	target := h.createdMember
	if target == "" {
		target = h.slotPath
	}
	if target == "" { // Location 이 없었다: 다시 읽어서 우리 이름의 멤버를 찾는다 (이름이 같은 멤버는 우리가 만든 것뿐)
		if ms, err := listAccounts(c, coll); err == nil {
			if m := findAccount(ms, e.specOf(h).User); m != nil {
				target = m.Path
			}
		}
	}
	if target == "" {
		return false
	}
	if err := c.AllowAccountTarget(target); err != nil {
		return false
	}
	if h.slotPath == "" { // POST 로 만든 멤버: DELETE
		if st, _, err := c.AccountDelete(target); err == nil || st == http.StatusNotFound {
			return true
		}
	}
	// DELETE 가 안 되는 BMC(슬롯 방식)나 슬롯 PATCH 로 만든 경우: 비활성 → 이름 비우기
	if _, _, err := c.AccountPatch(target, map[string]interface{}{"Enabled": false, "RoleId": "None"}); err != nil {
		return false
	}
	_, _, err := c.AccountPatch(target, map[string]interface{}{"UserName": ""})
	return err == nil
}

// ---- 변경 (change) ----

// changeOnHost 는 1순위 계정의 비밀번호를 바꾸고 검증·롤백합니다 (dry-run 이면 대상 확인만).
func (e *acctEnv) changeOnHost(h *acctHost) {
	t := h.Target
	if t.Err != "" {
		h.Status = t.Err
		return
	}
	// 변경은 1순위 계정으로 로그인된 호스트에만 합니다 (admin 세션으로 남의 계정 비밀번호를 바꾸지 않음,
	// 1순위 로그인이 안 되면 이전 비밀번호를 알 수 없어 롤백도 할 수 없다).
	c := NewClient(e.opts(t, e.conf.User, e.password, ModeAccount, e.conf.Retries))
	defer func() {
		_ = c.Close()
		h.Stats = c.Stats()
	}()
	if err := c.Login(); err != nil {
		h.setErr(err)
		if h.Status == StatusAuthFail {
			h.Detail = "1순위 계정으로 로그인되지 않아 변경하지 않음 (계정이 없거나 비밀번호 불일치 — auth_info create 또는 BMC 에서 확인)"
		}
		return
	}
	h.Source = credPrimary
	h.Vendor, h.Model = lightInfo(c)
	c.AddSecret(e.password)
	c.AddSecret(e.newPass)
	coll := accountsCollection(c)
	members, err := listAccounts(c, coll)
	if err != nil {
		h.setErr(err)
		return
	}
	own := findAccountExact(members, e.conf.User)
	if own == nil {
		h.Status, h.Detail = acctNoAccount, "BMC 에 id 가 없음 — auth_info create 로 먼저 만드십시오"
		return
	}
	h.Method = "PATCH " + own.Path
	if e.dryRun {
		h.Status = acctWouldChange
		h.Detail = `요청 본문(비밀번호 제외): PATCH ` + own.Path + ` {"Password":"*****"}`
		return
	}
	if err := c.AllowAccountTarget(own.Path); err != nil {
		h.Status, h.Detail = acctRejected, "내부 오류: "+err.Error()
		return
	}
	st, _, perr := c.AccountPatch(own.Path, map[string]interface{}{"Password": e.newPass})
	if perr != nil {
		if st >= 200 && st < 300 {
			h.Status = acctVerifyUnknown
			h.Detail = "BMC 가 HTTP " + strconv.Itoa(st) + " 로 받았으나 응답을 끝까지 못 받음 — 변경됐을 수 있음, 수동 확인"
			return
		}
		h.Status, h.Detail = acctRejected, writeBrief(st, perr)
		if s2, _ := errStatus(perr); s2 == StatusAuthFail {
			h.Status = StatusAuthFail
		}
		return
	}
	verr := e.verifyLogin(t, e.conf.User, e.newPass)
	if verr == nil {
		h.Status = acctChanged
		return
	}
	vst, _ := errStatus(verr)
	if vst != StatusAuthFail {
		h.Status = acctVerifyUnknown
		h.Detail = "변경은 했으나 새 비밀번호 검증 로그인을 통신 오류로 하지 못함 (" + errBrief(verr) + ") — 롤백하지 않음, 수동 확인"
		return
	}
	// 새 비밀번호로 로그인이 거부됨 → 열려 있는 세션으로 이전 비밀번호를 되돌린다.
	if _, _, rerr := c.AccountPatch(own.Path, map[string]interface{}{"Password": e.password}); rerr == nil {
		if e.verifyLogin(t, e.conf.User, e.password) == nil {
			h.Status, h.Rollback = acctVerifyFailRB, "완료"
			h.Detail = "새 비밀번호 로그인 검증 실패 — 이전 비밀번호로 되돌림"
			return
		}
	}
	h.Status, h.Rollback = acctRollbackFailed, "실패"
	h.Detail = "새 비밀번호 로그인 검증 실패 + 되돌리기 실패 — BMC 에서 " + e.conf.User + " 계정 상태를 수동 확인하십시오"
}

// ---- 병렬 처리 ----

// isAcctFailure 는 웜업에서 "이상 징후"로 세는 상태입니다.
func isAcctFailure(st string) bool {
	switch st {
	case acctRejected, acctVerifyFailRB, acctRollbackFailed, acctRoleUpdateFail, acctResetFail, StatusAuthFail:
		return true
	}
	return false
}

// runAcctPool 은 호스트 n 대를 처리합니다. 처음 warm 대는 한 대씩 처리하고, 실패가 절반 이상이면
// (표본 acctWarmFailMin 이상) 남은 호스트는 skip 합니다. 그 뒤는 workers 개 워커로 병렬 처리합니다.
// fn(i) 은 i 번째 호스트의 최종 상태를 돌려줍니다. 각 호출은 자기 칸에만 써야 합니다.
func runAcctPool(n, workers, warm int, fn func(i int) string, skip func(i int)) {
	pool := newPool(workers, n)
	defer pool.done()
	pool.setWarm(warm > 0)
	next := 0
	if warm > n {
		warm = n
	}
	fails := 0
	for ; next < warm; next++ {
		if isAcctFailure(fn(next)) {
			fails++
		}
	}
	if warm >= acctWarmFailMin && fails*2 >= warm {
		for ; next < n; next++ {
			skip(next)
		}
		return
	}
	pool.setWarm(false)
	var wg sync.WaitGroup
	for ; next < n; next++ {
		pool.acquire()
		wg.Add(1)
		go func(i int) {
			defer func() { pool.release(); wg.Done() }()
			fn(i)
		}(next)
	}
	wg.Wait()
}

// ---- 결과 출력 ----

// account·role·tag 열은 맨 끝에 둔다 (result 가 7번째 열인 기존 awk 명령이 그대로 맞게).
// role 은 create 에서 이 호스트에 적용한(적용할) 권한입니다 (user2 는 벤더별 값, change 는 "-").
var acctResultHeader = []string{"hostname", "ip", "vendor", "model", "op", "method", "result", "rollback", "detail", "warn", "account", "role", "tag"}

func (h *acctHost) row() []string {
	f := func(s string) string {
		s = sanitizeDetail(s)
		if s == "" {
			return "-"
		}
		return s
	}
	role := "-"
	if h.Op == "create" {
		role = h.acctRole()
	}
	detail := h.Detail
	if detail == "" && h.Status == StatusNoHostsEntry && h.Target.Tag != "" {
		detail = noHostsDetail + h.Target.Input // hostname 열은 2번째 칸이라 찾지 못한 이름을 남긴다 (auth_info 가 재실행 목록에 씀)
	}
	return []string{h.Target.Hostname, f(h.Target.IP), f(h.Vendor), f(h.Model), h.Op, f(h.Method), f(h.Status), f(h.Rollback), f(detail), f(h.Warn), f(h.User), role, f(h.Target.group)}
}

// label 은 요약에 보일 이름입니다: 두 번째 계정 칸은 "호스트(계정/권한)", 그 밖은 name().
func (h *acctHost) label() string {
	if h.spec != nil && h.spec.Second {
		return sanitizeDetail(h.Target.Hostname) + "(" + sanitizeDetail(h.spec.User) + "/" + h.acctRole() + ")"
	}
	return h.name()
}

// writeAcctResult 는 account_result.tsv 를 씁니다 (0600). 비밀번호·계정 해시는 어디에도 없다.
func writeAcctResult(dir string, hosts []*acctHost) (string, error) {
	var rows [][]string
	for _, h := range hosts {
		if h != nil {
			rows = append(rows, h.row())
		}
	}
	p := filepath.Join(dir, "account_result.tsv")
	return p, writeTSV(p, acctResultHeader, rows)
}

// acctSummaryOrder 는 요약에 보여 줄 상태 순서입니다.
var acctSummaryOrder = []string{
	acctCreated, acctChanged, acctRoleUpdated, acctPassReset, acctWouldCreate, acctWouldChange, acctWouldRoleUpdate, acctWouldReset, acctPrimaryOK, acctPresent,
	acctExists, acctNeedCreate, acctNeedRoleUpdate, acctNeedReset, acctDisabled, acctCaseDiff,
	acctVerifyFailRB, acctRollbackFailed, acctRoleUpdateFail, acctResetFail, acctVerifyUnknown, acctRejected, acctNoSlot, acctNoAdmin, acctNoAccount,
	acctSkippedWarmup,
}

// writeAcctReport 는 결과 요약을 출력합니다. listMax 는 상태별로 나열할 호스트 이름 수입니다.
func writeAcctReport(w io.Writer, hosts []*acctHost, listMax int, p painter) {
	by := map[string][]*acctHost{}
	var order []string
	for _, h := range hosts {
		if h == nil {
			continue
		}
		if _, ok := by[h.Status]; !ok {
			order = append(order, h.Status)
		}
		by[h.Status] = append(by[h.Status], h)
	}
	known := map[string]bool{}
	var states []string
	for _, s := range acctSummaryOrder {
		if len(by[s]) > 0 {
			states = append(states, s)
		}
		known[s] = true
	}
	var rest []string
	for _, s := range order {
		if !known[s] {
			rest = append(rest, s)
		}
	}
	sort.Strings(rest)
	states = append(states, rest...)
	for _, s := range states {
		hs := by[s]
		servers := acctByServer(hs) // 계정 칸이 아니라 서버(IP) 단위로 센다
		label := fmt.Sprintf("[%s] %d대", s, len(servers))
		switch s {
		case acctCreated, acctChanged, acctRoleUpdated, acctPassReset:
			label = p.green(label)
		case acctRollbackFailed, acctVerifyUnknown:
			label = p.boldRed(label)
		case acctVerifyFailRB, acctRoleUpdateFail, acctResetFail, acctRejected, acctNoSlot, acctNoAdmin, acctNoAccount, StatusAuthFail:
			label = p.red(label)
		case acctExists, acctSkippedWarmup, acctNeedReset, acctDisabled, acctCaseDiff:
			label = p.yellow(label)
		}
		fmt.Fprintln(w, label)
		names := make([]string, 0, len(servers))
		for _, g := range servers {
			names = append(names, serverLabel(g))
		}
		sort.Strings(names)
		shown := names
		if listMax >= 0 && len(shown) > listMax {
			shown = shown[:listMax]
		}
		for _, l := range wrapNames(shown, "  ", 100) {
			fmt.Fprintln(w, l)
		}
		if len(names) > len(shown) {
			fmt.Fprintf(w, "  ... 외 %d대 (account_result.tsv 참고)\n", len(names)-len(shown))
		}
		// 원인이 있는 상태는 첫 몇 건의 사유를 보여 준다.
		switch s {
		case acctRejected, acctVerifyFailRB, acctRollbackFailed, acctVerifyUnknown, acctNoSlot, acctNoAdmin, acctNoAccount, acctExists, StatusAuthFail,
			acctRoleUpdated, acctRoleUpdateFail, acctWouldRoleUpdate, acctResetFail:
			shownN := 0
			for _, h := range hs {
				if h.Detail == "" {
					continue
				}
				if shownN >= 3 {
					break
				}
				shownN++
				fmt.Fprintf(w, "    - %s: %s\n", h.label(), sanitizeDetail(h.Detail))
			}
		}
	}
	warned := map[string]bool{}
	for _, h := range hosts {
		if h != nil && h.Warn != "" && !warned[h.Warn] {
			warned[h.Warn] = true
			fmt.Fprintln(w, p.yellow("※ 경고: "+sanitizeDetail(h.Warn)))
		}
	}
}

// ---- Y/n 확인 ----

// askYesNo 는 한 줄을 읽어 y/n 을 판정합니다. defaultYes 면 빈 입력도 y 입니다. EOF 는 n 입니다.
func askYesNo(in io.Reader, w io.Writer, prompt string, defaultYes bool) bool {
	fmt.Fprint(w, prompt)
	line := readRawLine(in)
	if !strings.HasSuffix(line, "\n") {
		fmt.Fprintln(w)
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	case "":
		return defaultYes && strings.HasSuffix(line, "\n")
	}
	return false
}

// acctWorkers 는 -j 값을 정합니다 (0 이면 min(conf.Concurrency, 100), 상한 300).
func acctWorkers(flagVal, confConc int) int {
	w := flagVal
	if w <= 0 {
		w = confConc
		if w <= 0 || w > acctDefaultWorkers {
			w = acctDefaultWorkers
		}
	}
	if w > acctMaxWorkers {
		w = acctMaxWorkers
	}
	return w
}

// ---- 명령 ----

const accountUsage = `사용법:
  biostool account create [옵션]   1순위 계정이 없는 BMC 에 계정 생성 (점검 → 목록 → Y/n → 생성·검증·롤백)
                                   bios.conf 에 user2(+pass2.enc, user2_role)가 있으면 두 번째 계정도 없는 곳에 만든다
                                   (벤더별 user2_role_<vendor> 우선, 이미 있는 user2 의 권한이 다르면 권한만 바꾼다)
                                   user2 권한이 설정에 없으면 터미널에서 벤더마다 한 번 묻는다 (터미널이 아니면 만들지 않음)
                                   점검은 rf.conf 관리자로 먼저 로그인해 계정 목록을 보고, user1 은 목록에 있을 때만 로그인해 본다
                                   (관리자로 안 되는 서버만 user1 로 확인)
                                   계정이 있으면 완료로 본다. user1·user2 중 하나라도 없으면 있는 쪽 비밀번호도 덮어써 맞추고,
                                   user1 이 로그인되지 않아도 덮어쓴다 (덮어쓰기 전에 따로 [y/N]). -verify 면 user2 도 로그인 확인
  biostool account change [옵션]   1순위 계정의 비밀번호 변경 (새 비밀번호는 터미널에서 직접 2번 입력)
  biostool account verify [옵션]   1순위 계정(user1)으로 실제 로그인되는지 확인 (호스트당 1회). 기본은 user1 만 확인하고
                                   -user2 를 주면 두 번째 계정(user2)도 확인한다 (user2·pass2.enc 필요, 계정마다 호스트당 1회)
                                   안 되는 호스트를 보여 준 뒤 [y/N](기본 N)으로 없는 계정 생성(-user2 면 user2 비밀번호 재설정도)
  biostool account fix [옵션]      cron 이 남긴 mgmt_account_todo.txt·mgmt_account_hold.txt 를 케이스별로 조치 (auth_info fix)
                                   user1 없음→생성 을 한 번 [y/N] (-user2 면 user2 없음·권한→생성/변경, user2 로그인 실패→재설정 도),
                                   user1 로그인 실패(rf.conf 관리자로 user1 비밀번호 재설정)는 따로 [y/N] — N 이면 보류 파일에 남김

옵션:
  -conf <파일>      설정 파일 (기본 bios.conf)        -user <파일>   대상 목록 (기본 user.txt)
  -hosts <파일>     이름 해석용 hosts (기본 /etc/hosts)  -rf-conf <파일> 2순위(admin) 계정 파일 (기본 /etc/rf_tool/rf.conf)
  -dry-run          전송 없이 계획만 출력              -no-prompt     묻지 않고 목록만 출력
  -stdin-ok         (create·verify·fix) 터미널이 아닌 입력의 y/n 허용
  -y                (fix) 묻지 않고 모두 예 (user1 비밀번호 재설정 포함)
                    (create) 묻지 않고 만든다 (터미널이 아니어도 됨). 기존 계정 비밀번호는 덮어쓰지 않는다
  -overwrite        (create, -y 와 함께만) 기존 계정 비밀번호 덮어쓰기도 묻지 않고 한다 (이전 비밀번호는 되돌릴 수 없음)
  -j <N>            동시 처리 수 (기본 100, 최대 300)    -list-max <N>  상태별로 나열할 호스트 수 (기본 20)
  -ucsm             대상이 Cisco UCSM (XML API, 로컬 사용자). 대상은 UCSM 주소
  -verify           (create) 있는 계정도 실제 로그인까지 확인하고, 안 되면 물어본 뒤 설정 비밀번호로 덮어쓴다
  -from <파일>      (verify·create) 대상 목록 대신 mgmt_account_todo.txt·mgmt_account_hold.txt 의 첫 열 (# 줄·빈 줄 무시)
                    또는 mgmt_account.log (날짜·시각 다음 열이 호스트, === 요약·들여 쓴 줄 무시). create 는 #muted 줄 제외
  -cron             (verify) crontab 모드: 점검 예정 호스트만(30일 주기) 읽기 전용 확인, 질문·BMC 쓰기 없음
                    결과는 툴 폴더 mgmt_account.log(이어 쓰기)·mgmt_account_todo.txt·state/account_check.tsv
  -window HH:MM     (verify -cron) 시간창 끝 (기본 08:00, 5분 전부터 새 호스트 시작 안 함)
  -cron-line        (verify) crontab 에 넣을 줄만 출력 (-user2·-role 과 함께 주면 그 줄에도 들어감)
  -user2            (verify·fix, -cron 포함) user2 도 확인·조치 (없으면 user1 만 — user2 로그인 시도·user2 케이스 없음)
  -role             (verify·fix, -cron 포함) 계정 권한도 비교 — user1 은 Administrator 인지(보고·수동 조치만),
                    -user2 면 user2 는 user2_role* 과 같은지(권한 변경). 없으면 권한 조사·권한다름 케이스 없음
`

type accountFlags struct {
	hosts    string // -hosts 가 기본값이 아닐 때 그 경로 (다시 실행할 명령 안내에 씀)
	co       *commonOpts
	dup      []Target // 대상 목록에서 뺀, 같은 서버를 다시 적은 줄 (dedupeTargets)
	noPrompt bool
	stdinOK  bool
	workers  int
	listMax  int
	ucsm     bool

	// defaultNo 면 생성 확인(confirmCreate)이 [y/N] 으로 묻고 빈 입력을 N 으로 봅니다 (verify). 기본은 [Y/n].
	defaultNo bool

	// yes 는 fix 의 -y: 묻지 않고 모두 예 (user1 비밀번호 재설정 포함). color 는 fix 결과표 색.
	// create 의 -y 는 생성만 묻지 않고 예이고, 기존 계정 덮어쓰기는 overwrite(-overwrite)도 있어야 합니다.
	yes       bool
	overwrite bool
	color     bool

	// stateDir 가 있으면(verify -from) 정상으로 확인된 호스트를 상태 파일·todo·보류 파일에 반영합니다 (제안 중지 해제 포함).
	stateDir string
	// toolDir 는 verify 가 user1 비밀번호 의심 판정에 쓸 상태 파일의 폴더입니다 (읽기만, passSuspectState).
	toolDir string

	// create -from: from 은 그 파일 이름(안내용), adminFail 은 기록상 rf.conf 관리자로도 로그인 안 되던 호스트
	// (서버별 계정이 없는 것만) — 뒤로 미루고 AUTH_FAIL 차단기에 세지 않습니다 (공장 기본값 서버 몇 대가 앞에 있어도 멈추지 않게).
	from      string
	adminFail map[string]bool

	// user2 는 -user2: verify·fix(-cron 포함)에서 user2 도 확인·조치합니다 (없으면 user1 만, acctScopeEnv).
	user2 bool
	// role 은 -role: verify·fix(-cron 포함)에서 권한도 비교합니다 (user1 은 Administrator, -user2 면 user2 는 user2_role*). 없으면 권한 조사 없음.
	role bool
}

func cmdAccount(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Print(accountUsage)
		return nil
	}
	op := args[0]
	if op != "create" && op != "change" && op != "verify" && op != "fix" {
		return fmt.Errorf("알 수 없는 account 동작 %q (create, change, verify 또는 fix)\n\n%s", op, accountUsage)
	}
	fs, co := newFlagSet("account " + op)
	af := &accountFlags{co: co}
	fs.BoolVar(&af.noPrompt, "no-prompt", false, "묻지 않고 목록만 출력")
	fs.BoolVar(&af.stdinOK, "stdin-ok", false, "(create) 터미널이 아닌 입력의 y/n 허용")
	fs.IntVar(&af.workers, "j", 0, "동시 처리 수 (기본 100, 최대 300)")
	fs.IntVar(&af.listMax, "list-max", 20, "상태별로 나열할 호스트 수")
	fs.BoolVar(&af.ucsm, "ucsm", false, "대상이 Cisco UCSM (XML API)")
	fs.BoolVar(&af.yes, "y", false, "(fix) 묻지 않고 모두 예 (user1 비밀번호 재설정 포함), (create) 묻지 않고 생성 (기존 계정 덮어쓰기는 -overwrite 도 필요)")
	fs.BoolVar(&af.overwrite, "overwrite", false, "(create, -y 와 함께만) 기존 계정 비밀번호도 묻지 않고 덮어씀")
	cronMode := fs.Bool("cron", false, "(verify) crontab 모드: 점검 예정 호스트만 읽기 전용 확인 (질문·쓰기 없음, 결과는 mgmt_account.log)")
	cronLine := fs.Bool("cron-line", false, "(verify) crontab 에 넣을 줄만 출력")
	window := fs.String("window", "08:00", "(verify -cron) 시간창 끝 HH:MM — 5분 전부터 새 호스트 시작 안 함")
	loginCheck := fs.Bool("verify", false, "(create) 있는 계정도 실제 로그인까지 확인하고, 안 되면 설정 비밀번호로 덮어쓸 대상으로")
	from := fs.String("from", "", "(verify·create) 대상 목록 대신 todo·보류 파일의 첫 열 또는 mgmt_account.log 의 호스트")
	fs.BoolVar(&af.user2, "user2", false, "(verify·fix) user2 도 확인·조치 (없으면 user1 만)")
	fs.BoolVar(&af.role, "role", false, "(verify·fix) 계정 권한도 비교 (없으면 권한 조사 없음)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if err := noExtraArgs(fs); err != nil {
		return err
	}
	if af.listMax < 0 {
		return errors.New("-list-max 는 0 이상이어야 합니다")
	}
	if op == "verify" && af.ucsm {
		return errors.New("auth_info verify 는 -ucsm(Cisco UCSM XML API)과 함께 쓸 수 없습니다")
	}
	if op != "verify" && (*cronMode || *cronLine) {
		return errors.New("-cron, -cron-line 은 auth_info verify 에서만 씁니다")
	}
	if *loginCheck && (op != "create" || af.ucsm) {
		return errors.New("-verify 는 auth_info create 에서만 씁니다 (-ucsm 제외)")
	}
	if *from != "" && op != "verify" && op != "create" {
		return errors.New("-from 은 auth_info verify·create 에서만 씁니다")
	}
	if *from != "" && af.ucsm {
		return errors.New("-from 은 -ucsm 과 함께 쓸 수 없습니다")
	}
	if op != "fix" && op != "create" && af.yes {
		return errors.New("-y 는 auth_info fix·create 에서만 씁니다")
	}
	if af.overwrite && (op != "create" || af.ucsm) {
		return errors.New("-overwrite 는 auth_info create 에서만 씁니다 (-ucsm 제외)")
	}
	if af.overwrite && !af.yes {
		return errors.New("-overwrite 는 -y 와 함께만 씁니다 (-y 없이는 덮어쓰기 전에 [y/N] 으로 묻습니다)")
	}
	if op != "verify" && op != "fix" && af.user2 {
		return errors.New("-user2 는 auth_info verify·fix 에서만 씁니다 (auth_info create 는 bios.conf 에 user2 가 있으면 늘 함께 만듭니다)")
	}
	if op != "verify" && op != "fix" && af.role {
		return errors.New("-role 은 auth_info verify·fix 에서만 씁니다 (auth_info create 는 예전 그대로 user2 권한을 맞춥니다)")
	}
	if op == "fix" {
		if af.ucsm {
			return errors.New("auth_info fix 는 -ucsm(Cisco UCSM XML API)과 함께 쓸 수 없습니다")
		}
		return cmdAccountFix(co, af)
	}
	if *cronLine {
		rfp := orDefault(co.rfConf, os.Getenv(envRFConf)) // 저장한 선택은 bios.conf 에 있어 cron 도 스스로 읽는다
		fmt.Println(cronLineText(acctHome(co.conf), rfp, af.user2, af.role, cronTargetOpts(fs)...))
		return nil
	}
	if *cronMode {
		return cmdAccountCron(co, *window, *from, af.user2, af.role)
	}
	var rc *runContext
	var err error
	if op == "create" && *from != "" {
		// 생성은 제안 중지(#muted)한 호스트를 빼고 만듭니다. 정상인 호스트는 probe 에서 "이미 있음" 으로 건너뜁니다.
		fl, ferr := readFromListOpt(*from, false)
		if ferr != nil {
			return ferr
		}
		if fl.Muted > 0 {
			fmt.Printf("-from %s: 제안 중지(#muted) %d대는 만들지 않습니다\n", *from, fl.Muted)
		}
		co.targetsPaste = true
		rc, err = prepare(co, strings.Join(fl.Hosts, "\n"), "")
		af.from, af.adminFail = *from, fl.AdminFail
	} else {
		rc, err = prepareFrom(co, *from)
		if op == "create" && !af.ucsm {
			// user.txt 로 만들 때도 cron 상태 파일(state/account_check.tsv)에 "rf.conf 관리자로도 안 됨" 으로 남은 호스트는
			// 뒤로 미루고 차단기에 세지 않습니다 (새 랙이 목록 앞에 있어도 멈추지 않게). 파일이 없거나 못 읽으면 쓰지 않습니다.
			af.adminFail = stateAdminFail(acctHome(co.conf))
		}
	}
	if err != nil {
		return err
	}
	if co.hosts != "/etc/hosts" {
		af.hosts = co.hosts
	}
	nameTargets(rc.Targets, co.hosts, co.user, newColReader(acctHome(co.conf), af.yes || af.noPrompt, os.Stdout))
	rc.Targets, af.dup = dedupeTargets(os.Stdout, rc.Targets)
	if op == "verify" {
		// rf.conf(2순위 계정)가 없어도 오류가 아닙니다: 1순위 계정이 안 되는 호스트는 보고·직접 입력만 합니다.
		// user2 는 -user2 일 때만 필요합니다 (기본은 user1 만 확인).
		if af.user2 && rc.Conf.User2 == "" {
			return errors.New("bios.conf 에 user2 가 없습니다 — user2= 를 적고 bash encrypt.sh 2 로 pass2.enc 를 만드십시오 (user1 만 확인하려면 -user2 없이)")
		}
		af.defaultNo = true
		af.toolDir = acctHome(co.conf)
		if *from != "" && !co.dryRun {
			af.stateDir = acctHome(co.conf)
		}
	}
	if op == "create" && (rc.Fallback == nil || (len(rc.Fallback.vendors()) == 0 && rc.Fallback.hostCount() == 0)) {
		return errors.New("rf.conf 에 벤더 admin 계정이 없습니다. 계정 생성은 2순위(admin) 계정이 필요합니다 — /etc/rf_tool/rf.conf 를 확인하십시오 (-rf-conf)")
	}
	env := &acctEnv{conf: rc.Conf, password: rc.Password, fb: rc.Fallback, dryRun: co.dryRun}
	switch op {
	case "create":
		if env, err = newAcctEnv(rc, co.dryRun); err != nil {
			return err
		}
		env.createMode, env.loginCheck = !af.ucsm, *loginCheck
	case "verify":
		if rc, env, err = acctScopeEnv(rc, co.dryRun, af.user2, af.role); err != nil {
			return err
		}
	}
	workers := acctWorkers(af.workers, rc.Conf.Concurrency)
	p := painter{useColor()}
	dir, err := newRunDir(absPath(rc.Conf.ResultDir), time.Now())
	if err != nil {
		return fmt.Errorf("결과 폴더: %w", err)
	}
	ids := rc.Conf.User
	if op == "create" || op == "verify" {
		ids = acctSpecsText(env.accounts())
		if len(rc.Conf.User2Roles) > 0 && rc.Conf.User2 != "" {
			ids += " [" + rc.Conf.User2 + " 벤더별 권한: " + rc.Conf.user2RolesText() + "]"
		}
		if op == "verify" && !af.user2 {
			ids += " — user1 만 확인 (user2 도 확인하려면 -user2)"
		}
	}
	fmt.Printf("설정: %s (id=%s, 동시 %d%s)\n", co.conf, ids, workers, dryText(co.dryRun))
	fmt.Printf("대상: %d대, 결과 폴더: %s\n", len(rc.Targets), dir)

	switch {
	case op == "verify":
		return runAccountVerify(rc, env, af, dir, workers, p, os.Stdin, uiOut(os.Stdout))
	case af.ucsm && op == "create":
		return ucsmAccountCreate(rc, env, af, dir, p)
	case af.ucsm:
		return ucsmAccountChange(rc, env, af, dir, p)
	case op == "create":
		return runAccountCreate(rc, env, af, dir, workers, p)
	}
	return runAccountChange(rc, env, af, dir, workers, p)
}

// prepareFrom 은 from 이 있으면 그 파일의 첫 열(readFromList)을 대상으로, 없으면 -user 목록으로 prepare 합니다.
func prepareFrom(co *commonOpts, from string) (*runContext, error) {
	if from == "" {
		return prepare(co, "", "")
	}
	list, err := readFromList(from)
	if err != nil {
		return nil, err
	}
	co.targetsPaste = true
	return prepare(co, strings.Join(list, "\n"), "")
}

// cmdAccountCron 은 account verify -cron 입니다: 잠금 → 준비 → runAccountCron. 표준입력을 열지 않고 결과 폴더도 만들지 않습니다.
// 실행 전 실패(잠금·설정·대상)는 mgmt_account.log 에 한 줄 남깁니다 (cron 은 출력을 버리므로).
// 다른 cron 이 실행 중이면 한 줄 남기고 종료코드 0.
// withUser2(-user2)가 아니면 user1 만 확인하고, 상태 파일에 남은 user2 관련 행은 미확인으로 되돌립니다 (resetUser2States).
// withRole(-role)이 아니면 권한을 비교하지 않고, 남은 권한다름 행도 미확인으로 되돌립니다 (resetScopeStates).
func cmdAccountCron(co *commonOpts, window, from string, withUser2, withRole bool) error {
	dir := acctHome(co.conf)
	co.noAsk, co.noHistory = true, true // 실행 로그는 실제로 확인한 서버만 (cronExec.record)
	fail := func(err error) error {
		_ = appendCronLog(dir, cronNoteLine(time.Now(), "실행 실패: "+err.Error()))
		return err
	}
	release, ok, err := acctCronLock(dir)
	if err != nil {
		return fail(fmt.Errorf("잠금 파일: %w", err))
	}
	if !ok {
		msg := "이미 실행 중"
		if pid := cronLockPID(filepath.Join(dir, "state", acctLockFile)); pid > 0 {
			msg += fmt.Sprintf(" (PID %d)", pid)
		}
		msg += " — 이번 실행은 건너뜀"
		_ = appendCronLog(dir, cronNoteLine(time.Now(), msg))
		fmt.Println(msg)
		return nil
	}
	defer release()
	// cron 은 출력을 버리므로 준비 단계 경고(rf.conf)를 모아 로그에 남긴다 ("알림:" 은 NoFallback 경고와 겹쳐 뺌).
	var warnBuf bytes.Buffer
	oldWarn := prepareWarnOut
	prepareWarnOut = &warnBuf
	rc, err := prepareFrom(co, from)
	prepareWarnOut = oldWarn
	var warns []string
	for _, l := range strings.Split(warnBuf.String(), "\n") {
		if l = strings.TrimSpace(strings.TrimPrefix(l, "경고:")); l != "" && !strings.HasPrefix(l, "알림:") && !cleanDetail(l) {
			warns = append(warns, l)
		}
	}
	if err != nil {
		return fail(err)
	}
	cols := newColReader(dir, true, nil)
	nameTargets(rc.Targets, co.hosts, co.user, cols)
	if withUser2 && rc.Conf.User2 == "" {
		return fail(errors.New("bios.conf 에 user2 가 없습니다 — user2= 를 적고 bash encrypt.sh 2 로 pass2.enc 를 만드십시오 (user1 만 확인하려면 -user2 없이)"))
	}
	rc, env, err := acctScopeEnv(rc, false, withUser2, withRole)
	if err != nil {
		return fail(err)
	}
	sum, err := runAccountCron(rc, env, cronOpts{Dir: dir, WindowEnd: window, MinJ: 5, MaxJ: 30, FromList: from != "", Warns: warns, Note: cols.noteText(), User1Only: !withUser2, NoRole: !withRole, Hosts: co.hosts})
	if sum.End.IsZero() && err != nil {
		return fail(err)
	}
	fmt.Printf("account cron: 예정 %d / 완료 %d / 정상 외 %d / 미완료 %d — %s\n", sum.Due, sum.Done, sum.Abnormal, sum.Unfinished,
		filepath.ToSlash(filepath.Join(dir, acctLogName)))
	return err
}

// runAccountCreate: 점검 → 목록 → Y/n → 생성·검증·롤백.
func runAccountCreate(rc *runContext, env *acctEnv, af *accountFlags, dir string, workers int, p painter) error {
	known := deferAdminFail(rc, env, af)
	if known > 0 {
		fmt.Printf("기록상 rf.conf 관리자로도 로그인되지 않던 서버 %d대는 뒤에서 확인하고 차단기(auth_fail_stop)에 세지 않습니다\n", known)
	}
	n := len(rc.Targets)
	groups := make([][]*acctHost, n) // 호스트마다 계정 칸 (1순위가 첫 칸)
	authStop := rc.Conf.AuthFailStop
	fmt.Printf("\n[1/2] 점검 중 (읽기 전용, rf.conf 관리자로 계정 목록 확인 → 1순위 계정이 있으면 로그인 1회, 관리자가 안 되는 서버는 1순위 계정으로)\n")
	env.gate = &adminGate{limit: authStop, known: func(t Target) bool { return af.isAdminFail(t, env) }}
	env.prog = newAcctProgress()
	env.prog.start(1, "점검", n, "접속", "안 됨")
	defer env.prog.stop() // 패닉으로 빠져나갈 때도 줄을 바꾼다
	sweepHosts(n, workers, authStop,
		func(i int) hostOutcome {
			groups[i] = env.probeCreateAll(rc.Targets[i])
			h := groups[i][0]
			env.prog.add(probeTag(h))
			// 관리자든 1순위든 하나로 접속되면 차단기에는 로그인 성공으로 센다 (틀린 관리자 비밀번호는 env.gate 가 따로 막음).
			switch {
			case h.Status == StatusAuthFail && af.isAdminFail(rc.Targets[i], env):
				return outOther // 이미 안 되던 서버: 공통 계정이 틀렸다는 증거가 아님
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
			groups[i] = newCreateHosts(rc.Targets[i], env.accounts())
			for _, h := range groups[i] {
				h.Status = StatusSkippedAuthStop
			}
			env.prog.add(acctTagSkip)
		})
	env.prog.stop()

	hosts := flattenAcct(groups)
	need := needCreateGroups(groups)
	fmt.Println()
	tot := map[string]int{}
	for _, g := range groups {
		tot[g[0].Status]++
	}
	fmt.Printf("점검 결과: 1순위 계정 로그인 됨 %d대, 1순위 계정 생성 대상 %d대, 있으나 로그인 안 됨(비밀번호 덮어쓰기 대상) %d대, 그 밖 %d대\n",
		tot[acctPrimaryOK], tot[acctNeedCreate], tot[acctNeedReset], n-tot[acctPrimaryOK]-tot[acctNeedCreate]-tot[acctNeedReset])
	if specs := env.accounts(); len(specs) > 1 {
		t2 := map[string]int{}
		for _, g := range groups {
			t2[g[1].Status]++
		}
		fmt.Printf("두 번째 계정 %s(%s): 이미 있음 %d대, 생성 대상 %d대, 권한 변경 대상 %d대\n", specs[1].User, rc.Conf.user2RolesText(),
			t2[acctPresent], t2[acctNeedCreate], t2[acctNeedRoleUpdate])
	}
	env.gate.report(os.Stdout)
	resets := countResets(need)
	suspect := passSuspect(groups, authStop)
	if suspect > 0 && len(need) > 0 {
		fmt.Printf("\n경고: 1순위 계정 %s 로 로그인된 서버가 한 대도 없고 %d대에서 거부되었습니다. 설정한 비밀번호(pass.enc)가 틀렸을 수 있습니다.\n", rc.Conf.User, suspect)
		fmt.Println("  이대로 진행하면 모든 서버에 그 비밀번호가 들어갑니다. 확실하지 않으면 멈추고 bash encrypt.sh 로 다시 입력하십시오.")
	}
	if len(need) == 0 {
		defer printCreateTail(uiOut(os.Stdout), dir, groups, env.loginCheck, af.hosts)
		writeAcctReport(uiOut(os.Stdout), hosts, af.listMax, p)
		path, werr := writeAcctResult(dir, hosts)
		fmt.Printf("\n생성할 호스트가 없습니다. 결과: %s\n", path)
		printHostAdminHint(uiOut(os.Stdout), groups, env, af.listMax)
		return werr
	}
	if err := env.askUser2Roles(os.Stdin, os.Stdout, need, af); err != nil {
		path, _ := writeAcctResult(dir, hosts)
		fmt.Printf("\n생성하지 않고 종료합니다. 점검 결과: %s\n", path)
		return err
	}
	if suspect > 0 && af.yes && !af.noPrompt {
		var hostsN, cleared int
		need, hostsN, cleared = dropUser1Creates(need)
		if hostsN > 0 {
			resets -= cleared
			fmt.Printf("\n1순위 계정 비밀번호가 의심되어 -y 로는 서버 %d대에 1순위 계정을 만들지 않습니다 ("+uiName("NEED_CREATE")+" 상태로 남음). pass.enc 를 확인한 뒤, 맞다면 -y 없이 실행해 답하십시오.\n", hostsN)
		}
		if len(need) == 0 {
			path, werr := writeAcctResult(dir, hosts)
			fmt.Printf("점검 결과: %s\n", path)
			printCreateTail(uiOut(os.Stdout), dir, groups, env.loginCheck, af.hosts)
			return werr
		}
	}
	what := createWhat(need)
	if what != "" {
		fmt.Printf("\n만들 계정: %s (서버 %d대)\n", what, countHosts(need, func(h *acctHost) bool { return h.Status != acctNeedReset }))
	}
	if resets > 0 {
		fmt.Printf("\n비밀번호를 설정값으로 덮어쓸 서버: %d대 (계정 %d개)\n", resetServers(need), resets)
		if env.dryRun && af.yes && !af.overwrite {
			fmt.Println("(실제 실행에서 -y 만 주면 이 계정들은 덮어쓰지 않습니다 — 덮어쓰려면 -y -overwrite)")
		}
	}
	printAcctTargets(uiOut(os.Stdout), flattenAcct(need), af.listMax)

	if !env.dryRun {
		pr := newTermPrompter(os.Stdin, uiOut(os.Stdout), af.stdinOK)
		if what != "" {
			ok, err := confirmCreateYes(pr, what, af)
			if err == nil && ok && suspect > 0 && !af.yes {
				ok = confirmCount(pr, "만들", countHosts(need, func(h *acctHost) bool { return h.Status != acctNeedReset }))
			}
			if err != nil || !ok {
				path, _ := writeAcctResult(dir, hosts)
				fmt.Printf("생성하지 않고 종료합니다. 점검 결과: %s\n", path)
				return err
			}
		}
		if resets > 0 {
			if suspect > 0 && af.yes && af.overwrite && !af.noPrompt {
				before := resetServers(need)
				if n := dropUser1Resets(need); n > 0 {
					fmt.Printf("\n1순위 계정 비밀번호가 의심되어 -y -overwrite 여도 서버 %d대의 기존 계정은 덮어쓰지 않습니다 ("+uiName("NEED_RESET")+" 상태로 남음). pass.enc 를 확인한 뒤, 맞다면 -y 없이 실행해 답하십시오.\n", before-resetServers(need))
					resets -= n
				}
			}
			if resets > 0 && !confirmOverwrite(pr, af, need, suspect > 0) {
				fmt.Printf("덮어쓰지 않습니다. 서버 %d대의 기존 계정은 결과에 "+uiName("NEED_RESET")+" 상태로 남고, 덮어쓸 때까지 다음 실행에도 대상으로 나옵니다.\n", resetServers(need))
				for _, h := range flattenAcct(need) {
					h.reset = false
				}
			}
			{ // 덮어쓰지 않기로 한 칸은 대상에서 뺀다 (NEED_RESET 으로 결과에 남음).
				need = needCreateGroups(need)
				if len(need) == 0 {
					path, werr := writeAcctResult(dir, hosts)
					fmt.Printf("점검 결과: %s\n", path)
					printCreateTail(uiOut(os.Stdout), dir, groups, env.loginCheck, af.hosts)
					return werr
				}
			}
		}
	}
	fmt.Printf("\n[2/2] %s\n", map[bool]string{true: "dry-run: 보낼 계획만 확인 (쓰기 없음)", false: "계정 생성 · 로그인 검증 · 실패 서버 롤백"}[env.dryRun])
	env.prog.start(2, map[bool]string{true: "계획 확인", false: "생성"}[env.dryRun], len(need), "성공", "실패")
	createHosts(env, need, workers)
	env.prog.stop()
	fmt.Println()
	writeAcctReport(uiOut(os.Stdout), flattenAcct(need), af.listMax, p)
	path, werr := writeAcctResult(dir, hosts)
	fmt.Printf("\n결과 파일: %s\n", path)
	acctHTTPNotes(os.Stdout, need...)
	printHostAdminHint(uiOut(os.Stdout), groups, env, af.listMax)
	if af.from != "" && !env.dryRun {
		fmt.Printf("확인: auth_info verify -from %s  (정상이면 todo·보류 파일에서 빠집니다)\n", af.from)
	}
	printCreateTail(uiOut(os.Stdout), dir, groups, env.loginCheck, af.hosts)
	printAcctDisclaimer(os.Stdout, "create", env.dryRun)
	return werr
}

// stateAdminFail 은 cron 상태 파일에서 마지막 결과가 "rf.conf 관리자로도 로그인 안 됨" 인 호스트 키입니다.
func stateAdminFail(dir string) map[string]bool {
	m, err := loadAcctState(acctStatePath(dir))
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	for k, st := range m {
		if st.Result == acctResLogin && strings.Contains(st.Detail, "2순위 계정도") {
			out[k] = true
		}
	}
	return out
}

// isAdminFail 은 t 가 -from 기록상 rf.conf 관리자로도 안 되던 서버이고 서버별 계정도 없는지 봅니다.
func (af *accountFlags) isAdminFail(t Target, env *acctEnv) bool {
	if af == nil || len(af.adminFail) == 0 || env.fb.forTarget(t).hostSet() {
		return false
	}
	for _, k := range t.keys() {
		if af.adminFail[k] {
			return true
		}
	}
	return false
}

// deferAdminFail 은 isAdminFail 인 대상을 순서를 지킨 채 뒤로 옮기고 그 수를 돌려줍니다.
func deferAdminFail(rc *runContext, env *acctEnv, af *accountFlags) int {
	var front, back []Target
	for _, t := range rc.Targets {
		if af.isAdminFail(t, env) {
			back = append(back, t)
		} else {
			front = append(front, t)
		}
	}
	if len(back) > 0 {
		rc.Targets = append(front, back...)
	}
	return len(back)
}

// printHostAdminHint 는 rf.conf 관리자로도 로그인되지 않은(서버별 계정 없음) 호스트에 서버별 계정을 적는 방법을 알려 줍니다.
func printHostAdminHint(w io.Writer, groups [][]*acctHost, env *acctEnv, max int) {
	var names []string
	for _, g := range groups {
		h := g[0]
		if h.Status != StatusAuthFail || !strings.Contains(h.Detail, "2순위") || env.fb.forTarget(h.Target).hostSet() {
			continue
		}
		names = append(names, sanitizeDetail(h.Target.Input))
	}
	if len(names) == 0 {
		return
	}
	fmt.Fprintf(w, "\nrf.conf 관리자로 로그인되지 않은 서버 %d대 (공장 기본값 등): 그 서버만 다른 관리자로 만들려면\n", len(names))
	fmt.Fprintf(w, "  rf.conf 에 host:<호스트>_user=<관리자 ID> 한 줄 → bash encrypt.sh rf-host <호스트> → 다시 실행\n")
	shown := names
	if max > 0 && len(shown) > max {
		shown = shown[:max]
	}
	fmt.Fprintf(w, "  %s", strings.Join(shown, "  "))
	if len(shown) < len(names) {
		fmt.Fprintf(w, "  … 외 %d대", len(names)-len(shown))
	}
	fmt.Fprintln(w)
}

// flattenAcct 는 호스트별 계정 칸을 한 줄로 폅니다 (결과 파일·요약용).
func flattenAcct(groups [][]*acctHost) []*acctHost {
	var out []*acctHost
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

// needCreateGroups 는 호스트마다 생성 대상(NEED_CREATE)·user2 권한 변경 대상(NEED_ROLE_UPDATE) 칸만 남깁니다 (없는 호스트는 뺌).
func needCreateGroups(groups [][]*acctHost) [][]*acctHost {
	var out [][]*acctHost
	for _, g := range groups {
		var keep []*acctHost
		for _, h := range g {
			if h != nil && (h.Status == acctNeedCreate || h.Status == acctNeedRoleUpdate || (h.Status == acctNeedReset && h.reset)) {
				keep = append(keep, h)
			}
		}
		if len(keep) > 0 {
			out = append(out, keep)
		}
	}
	return out
}

// createWhat 은 확인 질문에 넣을 "계정(권한) N대" 목록입니다 (계정·권한 조합은 처음 나온 순서).
// user2 권한이 벤더별로 다르면 권한마다 따로 세고, 권한 변경 대상은 "계정 권한 변경(새 권한) N대" 로 셉니다.
func createWhat(groups [][]*acctHost) string {
	cnt := map[string]int{}
	var order []string
	for _, h := range flattenAcct(groups) {
		if h.Status == acctNeedReset {
			continue // 덮어쓰기는 따로 센다 (countResets)
		}
		k := fmt.Sprintf("%s(%s)", sanitizeDetail(h.User), h.acctRole())
		if h.Status == acctNeedRoleUpdate {
			k = fmt.Sprintf("%s 권한 변경(%s)", sanitizeDetail(h.User), h.acctRole())
		}
		if _, ok := cnt[k]; !ok {
			order = append(order, k)
		}
		cnt[k]++
	}
	parts := make([]string, 0, len(order))
	for _, k := range order {
		parts = append(parts, fmt.Sprintf("%s %d대", k, cnt[k]))
	}
	return strings.Join(parts, ", ")
}

// acctSpecsText 는 설정 요약용 "계정(권한)" 목록입니다.
func acctSpecsText(specs []acctSpec) string {
	parts := make([]string, 0, len(specs))
	for _, s := range specs {
		parts = append(parts, s.User+"("+orDefault(s.Role, "미지정")+")")
	}
	return strings.Join(parts, ", ")
}

// createHosts 는 대상 호스트들에 계정을 만듭니다 (웜업 + 병렬, 호스트마다 admin 로그인 1회).
func createHosts(env *acctEnv, need [][]*acctHost, workers int) {
	if env.prog == nil && len(need) > 0 {
		e := *env
		env = &e
		env.prog = newAcctProgress()
		env.prog.start(2, "생성", len(need), "성공", "실패")
		defer env.prog.stop()
	}
	runAcctPool(len(need), workers, acctWarmup,
		func(i int) string {
			env.applyGroup(need[i])
			env.prog.add(applyTag(need[i]))
			for _, h := range need[i] {
				if isAcctFailure(h.Status) {
					return h.Status
				}
			}
			return need[i][0].Status
		},
		func(i int) {
			for _, h := range need[i] {
				h.Status = acctSkippedWarmup
				h.Detail = "웜업(처음 10대)에서 실패가 많아 중단 — 원인 확인 후 다시 실행"
			}
			env.prog.add(acctTagSkip)
		})
}

func printAcctTargets(w io.Writer, hs []*acctHost, max int) {
	servers := acctByServer(hs)
	for i, g := range servers {
		if max >= 0 && i >= max {
			fmt.Fprintf(w, "  ... 외 %d대\n", len(servers)-max)
			return
		}
		h := g[0]
		name, plan := h.name(), h.planText()
		if len(g) > 1 { // 한 서버에 할 일이 여럿이면 한 줄에 "계정 할일" 을 이어 쓴다
			name = sanitizeDetail(h.Target.Hostname)
			plans := make([]string, len(g))
			for k, c := range g {
				plans[k] = sanitizeDetail(c.User) + " " + c.planText()
			}
			plan = strings.Join(plans, ", ")
		}
		if h.Target.group != "" {
			name += " [" + sanitizeDetail(h.Target.group) + "]"
		}
		fmt.Fprintf(w, "  %-28s %-12s %-20s %s\n", name, orDefault(sanitizeDetail(h.Vendor), "-"), orDefault(sanitizeDetail(h.Model), "-"), plan)
	}
}

// planText 는 대상 목록에 보일 할 일입니다: "권한 X" (만들 때) 또는 "권한 변경 현재 → 새" (user2 권한 변경).
func (h *acctHost) planText() string {
	if h.Status == acctNeedReset {
		return "비밀번호 덮어쓰기"
	}
	if h.Status == acctNeedRoleUpdate {
		return "권한 변경 " + orDefault(sanitizeDetail(h.curRole), "-") + " → " + h.acctRole()
	}
	return "권한 " + orDefault(h.acctRole(), "미정")
}

// confirmCreate 는 생성 여부를 묻습니다 (기본 Y: 빈 입력도 생성). 터미널이 아니면 -stdin-ok 없이는 묻지 않고 N.
// what 은 만들 계정 목록 (createWhat, 예: "admin1(Administrator) 3대, ops1(Operator) 5대").
func confirmCreate(in *os.File, w io.Writer, what string, af *accountFlags) (bool, error) {
	return confirmCreateP(newTermPrompter(in, w, af.stdinOK), what, af)
}

// confirmCreateYes 는 account create 의 확인입니다: -y 면 묻지 않고 예 (터미널이 아니어도), 아니면 confirmCreateP. -no-prompt 가 우선합니다.
func confirmCreateYes(pr acctPrompter, what string, af *accountFlags) (bool, error) {
	if af.yes && !af.noPrompt {
		fmt.Fprintf(pr.Out(), "\n-y 이므로 묻지 않고 진행합니다 [%s].\n", what)
		return true, nil
	}
	return confirmCreateP(pr, what, af)
}

// confirmCreateP 는 confirmCreate 의 질문·출력을 pr 로 합니다 (터미널 아님·-no-prompt 규칙은 그대로, TUI 는 항상 물음).
func confirmCreateP(pr acctPrompter, what string, af *accountFlags) (bool, error) {
	w := pr.Out()
	if af.noPrompt {
		fmt.Fprintln(w, "\n-no-prompt 이므로 묻지 않고 종료합니다 (아무것도 만들지 않음).")
		return false, nil
	}
	if !prInteractive(pr) {
		fmt.Fprintf(w, "\n%s (아무것도 만들지 않음).\n", msgNonInteractive)
		return false, nil
	}
	prFlushInput(pr) // 점검 중 눌러 둔 Enter 가 기본 Y 로 읽히지 않게 비운다 (터미널)
	q := "계정을 만들까요?"
	if strings.Contains(what, "권한 변경") {
		q = "계정을 만들거나 권한을 바꿀까요?"
	}
	// verify(defaultNo): 빈 입력은 아무것도 하지 않음. 입력이 끝나면(EOF) n.
	ok, err := pr.Confirm(fmt.Sprintf("\n%s [%s] 재부팅·BIOS 변경은 없습니다.", q, what), !af.defaultNo)
	if err != nil {
		return false, nil
	}
	return ok, nil
}

// runAccountChange: 대상 확인 → 새 비밀번호 입력 → y 확인 → 변경·검증·롤백 → pass.enc 안내.
func runAccountChange(rc *runContext, env *acctEnv, af *accountFlags, dir string, workers int, p painter) error {
	n := len(rc.Targets)
	hosts := make([]*acctHost, n)
	for i, t := range rc.Targets {
		hosts[i] = newAcctHost(t, "change")
		hosts[i].User = rc.Conf.User
	}
	if !env.dryRun {
		ok, err := acquireNewPassword(rc, env, af, n)
		if err != nil || !ok {
			return err
		}
	}
	fmt.Printf("\n비밀번호 변경 · 새 비밀번호 로그인 검증 · 실패 서버 롤백%s\n", map[bool]string{true: " (미리보기: 보내지 않음)", false: ""}[env.dryRun])
	pg := newAcctProgressOne()
	pg.start(1, "비밀번호 변경", n, "성공", "실패")
	defer pg.stop()
	runAcctPool(n, workers, acctWarmup,
		func(i int) string {
			env.changeOnHost(hosts[i])
			if st := hosts[i].Status; st == acctChanged || st == acctWouldChange {
				pg.add(acctTagOK)
			} else {
				pg.add(acctTagFail)
			}
			return hosts[i].Status
		},
		func(i int) {
			pg.add(acctTagSkip)
			hosts[i].Status = acctSkippedWarmup
			hosts[i].Detail = "웜업(처음 10대)에서 실패가 많아 중단 — 원인 확인 후 다시 실행"
		})
	pg.stop()
	fmt.Println()
	writeAcctReport(uiOut(os.Stdout), hosts, af.listMax, p)
	path, werr := writeAcctResult(dir, hosts)
	fmt.Printf("\n결과 파일: %s\n", path)
	acctHTTPNotes(os.Stdout, hosts)
	if !env.dryRun {
		printEncryptGuide(os.Stdout, hosts, rc.Conf)
	}
	printAcctDisclaimer(os.Stdout, "change", env.dryRun)
	return werr
}

// acquireNewPassword 는 change 의 새 비밀번호를 터미널에서 직접 입력받고 진행 여부(y/N, 기본 N)를 묻습니다.
// 입력한 비밀번호는 env.newPass 에만 둡니다. false 면 아무것도 바꾸지 않고 끝냅니다.
func acquireNewPassword(rc *runContext, env *acctEnv, af *accountFlags, n int) (bool, error) {
	if af.noPrompt {
		fmt.Println("\n-no-prompt 이므로 묻지 않고 종료합니다 (아무것도 바꾸지 않음).")
		return false, nil
	}
	printChangeTargets(os.Stdout, rc.Targets, af)
	fmt.Printf("\n%d대의 계정 %q 비밀번호를 바꿉니다. 새 비밀번호를 입력하십시오.\n", n, rc.Conf.User)
	pw, err := readNewPassword(os.Stdin, os.Stdout)
	if err != nil {
		return false, err
	}
	env.newPass = pw
	if !askYesNo(os.Stdin, os.Stdout, fmt.Sprintf("\n%d대의 %s 비밀번호를 지금 바꿉니다. 계속할까요? [y/N]: ", n, rc.Conf.User), false) {
		fmt.Println("바꾸지 않고 종료합니다.")
		return false, nil
	}
	return true, nil
}

// changeListMax 는 비밀번호를 바꾸기 전에 이름을 보여 주는 최대 대수입니다.
const changeListMax = 30

// printChangeTargets 는 비밀번호를 바꾸기 전에 어느 목록의 어느 서버인지 보여 줍니다 (대수만으로는 다른 목록을 알아채지 못함).
func printChangeTargets(w io.Writer, ts []Target, af *accountFlags) {
	if af.co != nil && !af.co.targetsPaste {
		src := af.co.user
		if af.co.retryFrom != "" {
			src = af.co.retryFrom
		}
		if src != "" {
			fmt.Fprintf(w, "\n대상 목록: %s\n", absPath(src))
		}
	}
	for i, t := range ts {
		if i == changeListMax {
			fmt.Fprintf(w, "  … 외 %d대\n", len(ts)-i)
			break
		}
		fmt.Fprintf(w, "  %s  %s\n", orDefault(t.Hostname, t.Input), orDefault(t.IP, t.Err))
	}
}

// printEncryptGuide 는 변경 후 pass.enc 를 새 비밀번호로 바꾸는 명령을 csh 에서 그대로 복사해 쓸 수 있게 출력합니다.
// pass.enc 는 자동 갱신하지 않으며, 명령에는 비밀번호를 넣지 않습니다 (encrypt.sh 가 직접 입력받음).
func printEncryptGuide(w io.Writer, hosts []*acctHost, conf *Config) {
	ok, bad := 0, 0
	for _, h := range hosts {
		switch h.Status {
		case acctChanged:
			ok++
		case acctVerifyFailRB, acctRollbackFailed, acctVerifyUnknown, acctRejected, acctNoAccount, acctSkippedWarmup, StatusAuthFail:
			bad++
		}
	}
	if ok == 0 {
		return
	}
	wd, err := os.Getwd()
	if err != nil {
		wd = "."
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "※ pass.enc 는 자동으로 바꾸지 않았습니다. 새 비밀번호로 바꾸려면 아래 명령을 복사해 실행하십시오 (csh/tcsh/bash 공통, 비밀번호는 실행 중 직접 입력):")
	fmt.Fprintf(w, "    cd %s; bash encrypt.sh\n", cshQuote(wd))
	if bad > 0 {
		fmt.Fprintf(w, "※ 변경되지 않은 호스트 %d대는 이전 비밀번호가 그대로입니다. pass.enc 를 바꾸면 그 호스트는 점검에서 "+uiName("AUTH_FAIL")+" 상태가 됩니다.\n", bad)
		fmt.Fprintln(w, "  전부 성공한 뒤에 바꾸거나, 실패 호스트를 먼저 정리하십시오 (결과 파일의 result 열 참고).")
	}
}

// printAcctDisclaimer 는 쓰기 작업 뒤의 확인 안내입니다 (git-upload 문서 표준의 Disclaimer).
func printAcctDisclaimer(w io.Writer, op string, dry bool) {
	if dry {
		fmt.Fprintln(w, "\n※ 미리보기(-dry-run)라서 BMC 에는 아무것도 쓰지 않았습니다.")
		return
	}
	fmt.Fprintln(w, "\n※ 주의: 이 도구는 참고용(보조 도구)입니다. 계정을 "+map[string]string{"create": "만든", "change": "바꾼"}[op]+" 뒤에는 랜덤한 서버 몇 대를 직접 골라 실제로 로그인되는지 확인하십시오.")
}

// dryText 는 설정 줄에 붙이는 미리보기 표시입니다.
func dryText(dry bool) string {
	if dry {
		return ", 미리보기: 보내지 않음"
	}
	return ""
}
