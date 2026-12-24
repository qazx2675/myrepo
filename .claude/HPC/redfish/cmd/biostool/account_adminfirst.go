package main

// account_adminfirst.go — account create 점검([1/2])의 순서: rf.conf 관리자 먼저.
//   - 관리자로 로그인해 계정 목록을 읽고, user1 은 목록에 있을 때만(또는 목록이 불완전할 때) 한 번 로그인해 본다.
//     user1 이 없는 서버마다 실패 로그인을 남기지 않기 위함 (HPE iLO4 는 실패 로그인이 느림).
//   - 관리자를 쓸 수 없거나 로그인되지 않는 서버만 예전 순서(user1 → 관리자)로 본다. 한 서버에 관리자 로그인은 한 번만 한다.
//   - 관리자 비밀번호가 틀린 채 모든 서버에 시도하지 않도록 벤더별로 adminGate 가 막는다.

import (
	"fmt"
	"io"
	"sort"
	"sync"
)

const acctNoAdminView = "관리자로 계정 목록을 확인하지 못함 — 생성 단계에서 다시 확인"

// adminGate 는 rf.conf 벤더 관리자 계정의 거부 횟수를 벤더마다 셉니다. 관리자가 거부돼도 user1 로 접속되면
// 차단기(sweepHosts)에는 로그인 성공으로 세므로, 틀린 관리자 비밀번호는 여기서 따로 막습니다.
//
//   - 첫 성공 전에는 limit 번까지 한 대씩 시도합니다 (sweepHosts 의 웜업과 같은 뜻).
//   - 거부가 limit 이상이고 성공보다 많으면 그 벤더는 관리자 먼저 보기를 그만두고 예전 순서(user1 먼저)로 봅니다.
//     그 뒤 user1 도 안 되는 서버는 관리자까지 거부되면 AUTH_FAIL 이 되어 차단기가 멈춥니다.
type adminGate struct {
	limit int               // auth_fail_stop (0 이면 막지 않음)
	known func(Target) bool // 기록상 관리자로 안 되던 서버: 세지 않음
	mu    sync.Mutex
	m     map[string]*adminTry
}

type adminTry struct {
	mu                  sync.Mutex
	tries, ok, rejected int
	off                 bool
}

func (a *adminTry) count(err error, limit int) {
	a.tries++
	if err == nil {
		a.ok++
	} else if st, _ := errStatus(err); st == StatusAuthFail {
		a.rejected++
	}
	a.off = a.off || (a.rejected >= limit && a.rejected > a.ok)
}

// login 은 벤더 vendor 의 관리자 로그인 fn 을 부릅니다. 그 벤더를 그만두기로 했으면 부르지 않고 tried=false 입니다.
func (g *adminGate) login(t Target, vendor string, fn func() error) (tried bool, err error) {
	if g == nil || g.limit <= 0 {
		return true, fn()
	}
	g.mu.Lock()
	a := g.m[vendor]
	if a == nil {
		if g.m == nil {
			g.m = map[string]*adminTry{}
		}
		a = &adminTry{}
		g.m[vendor] = a
	}
	g.mu.Unlock()

	known := g.known != nil && g.known(t)
	a.mu.Lock()
	if a.off {
		a.mu.Unlock()
		return false, nil
	}
	if !known && a.ok == 0 && a.tries < g.limit { // 아직 맞는지 모름: 잠근 채 한 대씩
		defer a.mu.Unlock()
		err = fn()
		a.count(err, g.limit)
		return true, err
	}
	a.mu.Unlock()
	err = fn()
	if !known {
		a.mu.Lock()
		a.count(err, g.limit)
		a.mu.Unlock()
	}
	return true, err
}

// report 는 관리자 먼저 보기를 그만둔 벤더를 알립니다.
func (g *adminGate) report(w io.Writer) {
	var vs []string
	for v, a := range g.m {
		if a.off {
			vs = append(vs, v)
		}
	}
	sort.Strings(vs)
	for _, v := range vs {
		a := g.m[v]
		fmt.Fprintf(w, "경고: rf.conf %s 관리자 로그인이 %d대에서 거부되어(성공 %d대) 나머지 %s 서버는 1순위 계정부터 확인했습니다 — 관리자 비밀번호를 확인하십시오\n",
			vendorLabel(v), a.rejected, a.ok, vendorLabel(v))
	}
}

// adminLogin 은 점검에서 관리자로 로그인해 본 결과입니다.
type adminLogin struct {
	c      *Client   // 로그인된 관리자 세션 (안 되면 nil)
	vendor string    // ServiceRoot 로 식별한 벤더 키
	tried  bool      // 관리자 로그인을 실제로 보냄 (같은 서버에 다시 보내지 않음)
	same   bool      // 관리자 계정이 user1 과 같음 (따로 시도하지 않음)
	noConn bool      // ServiceRoot 부터 접속하지 못함
	err    error     // tried 인데 실패한 이유
	stats  CallStats // c 를 뺀 호출 수
}

// loginAdminRO 는 openAdmin 과 같은 계정 선택으로 읽기 전용 관리자 로그인을 한 번 합니다.
func (e *acctEnv) loginAdminRO(t Target) (a adminLogin) {
	probe := NewClient(e.opts(t, "", "", ModeReadOnly, 0))
	b, err := probe.ServiceRootNoAuth()
	_ = probe.Close()
	a.stats = probe.Stats()
	if err != nil {
		st, _ := errStatus(err)
		a.noConn = st == StatusUnreachable || st == StatusTimeout
	} else {
		a.vendor = vendorFromServiceRoot(b)
	}
	fb := e.fb.forTarget(t)
	user, pass, ok := fb.lookup(a.vendor)
	if !ok || a.noConn {
		return a
	}
	if user == e.conf.User && pass == e.password {
		a.same = true
		return a
	}
	gate := e.gate
	if fb.hostSet() { // 서버별 계정은 그 서버 한 대만의 비밀번호
		gate = nil
	}
	c := NewClient(e.opts(t, user, pass, ModeReadOnly, 0))
	a.tried, a.err = gate.login(t, a.vendor, func() error {
		err := c.Login()
		if err == nil && c.Stats().AuthMode == "basic" { // 세션이 없는 BMC: 읽어 봐야 비밀번호가 맞는지 안다
			var v struct{}
			if gerr := c.GetJSON("/redfish/v1/AccountService", &v); gerr != nil {
				if st, _ := errStatus(gerr); st == StatusAuthFail {
					err = gerr
				}
			}
		}
		return err
	})
	if a.tried && a.err == nil {
		a.c = c
		return a
	}
	_ = c.Close()
	a.stats = addStats(a.stats, c.Stats())
	return a
}

// addStats 는 두 Client 의 호출 수를 더합니다 (AuthMode 는 b, 없으면 a).
func addStats(a, b CallStats) CallStats {
	a.Gets += b.Gets
	a.Posts += b.Posts
	a.Patches += b.Patches
	a.Deletes += b.Deletes
	a.Sessions += b.Sessions
	if b.AuthMode != "" {
		a.AuthMode = b.AuthMode
	}
	a.Fallback = a.Fallback || b.Fallback
	return a
}

// probeAdminFirst 는 account create 의 점검입니다 (쓰기 없음). 관리자 목록으로 두 계정의 유무를 보고 user1 만 로그인해 봅니다.
func (e *acctEnv) probeAdminFirst(t Target, hs []*acctHost) {
	adm := e.loginAdminRO(t)
	if adm.c == nil {
		e.probeUser1First(t, hs, adm)
		return
	}
	h := hs[0]
	c1 := NewClient(e.opts(t, e.conf.User, e.password, ModeReadOnly, e.conf.Retries))
	defer func() {
		_ = c1.Close()
		_ = adm.c.Close()
		h.Stats = addStats(addStats(adm.stats, adm.c.Stats()), c1.Stats())
	}()
	h.Source, h.Status = credFallback, acctNeedCreate
	h.Vendor, h.Model = lightInfo(adm.c)
	e.setRoles(hs, h.Vendor)
	members, lerr := listAccounts(adm.c, accountsCollection(adm.c))
	h.markUser1(members, lerr)
	// 목록이 비었거나 일부를 못 읽었으면 "없다" 고 단정하지 않고 user1 로그인으로 확인한다.
	complete := lerr == nil && len(members) > 0 && !anyUnknown(members)
	if h.u1Listed || !complete {
		err := c1.Login()
		switch st, _ := errStatus(err); {
		case err == nil:
			h.Source, h.Status, h.Detail = credPrimary, acctPrimaryOK, ""
			h.u1Listed, h.u1ListErr, h.disabled = false, false, false
			if !complete && len(hs) > 1 && findAccount(members, hs[1].User) == nil {
				// 관리자 목록에서 못 본 user2 가 user1 세션에서 보이면 있는 것으로 본다 (안 보이는 것은 근거로 쓰지 않음)
				if ms, err := listAccounts(c1, accountsCollection(c1)); err == nil && findAccount(ms, hs[1].User) != nil {
					members, lerr = ms, nil
				}
			}
		case st != StatusAuthFail: // 통신 오류: 비밀번호가 다른지 모름
			for _, x := range hs {
				x.setErr(err)
			}
			return
		}
	}
	e.markUser2(hs, members, lerr)
}

// probeUser1First 는 관리자로 볼 수 없는 서버의 점검입니다: user1 로 로그인해 보고, 관리자를 아직 시도하지 않았으면 그다음 관리자로.
func (e *acctEnv) probeUser1First(t Target, hs []*acctHost, adm adminLogin) {
	h := hs[0]
	o := e.opts(t, e.conf.User, e.password, ModeReadOnly, e.conf.Retries)
	if adm.noConn && o.Retries > 0 {
		o.Retries-- // ServiceRoot 접속 실패를 한 번으로 쳐, 꺼진 서버에 쓰는 시간을 예전과 같게
	}
	fb := e.fb.forTarget(t)
	if adm.tried {
		fb = nil
	}
	c, li, err := loginWithFallback(o, fb)
	defer func() {
		_ = c.Close()
		h.Stats = addStats(adm.stats, li.stats(c))
	}()
	if err != nil {
		if st, code := errStatus(err); st == StatusAuthFail && adm.tried {
			err = bothFailedErr(code, adm.vendor, e.fb.forTarget(t).hostSet(), adm.err)
		}
		for _, x := range hs {
			x.setErr(err)
		}
		return
	}
	h.Source, h.Status = li.Source, acctNeedCreate
	if li.Source == credPrimary {
		h.Status = acctPrimaryOK
	}
	h.Vendor, h.Model = lightInfo(c)
	e.setRoles(hs, h.Vendor)
	if li.Source == credPrimary && len(hs) == 1 {
		return
	}
	members, lerr := listAccounts(c, accountsCollection(c))
	if li.Source != credPrimary {
		h.markUser1(members, lerr)
	}
	e.markUser2(hs, members, lerr)
	if li.Source != credPrimary || adm.same {
		return
	}
	// user1 세션의 목록에 user2 가 안 보여도 없다고 단정하지 않는다 (권한에 따라 자기 계정만 보이는 BMC 가 있음).
	for _, x := range hs[1:] {
		if x.Status == acctNeedCreate {
			x.Detail = acctNoAdminView
		}
	}
}
