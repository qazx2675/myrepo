//go:build acctonly

package main

import (
	"strings"
)

// 화면의 대수는 계정 칸(user1·user2)이 아니라 서버 단위로 셉니다. 여기는 서버를 구분하는 함수들입니다.

// noHostsDetail 은 hosts 파일에서 이름을 찾지 못한 서버의 detail 앞부분입니다 (뒤에 찾은 이름).
const noHostsDetail = "hosts 에 없음: "

// dropDupStates 는 상태 파일에서 같은 서버를 다시 적은 이름(dup)의 행을 뺍니다. 남는 이름(first)의 행이 없으면 그 행을 이어받습니다.
func dropDupStates(m map[string]*acctState, dup, first []Target) {
	for i := range dup {
		d, k := normalizeAcctKey(dup[i].Input), normalizeAcctKey(first[i].Input)
		st := m[d]
		if st == nil || d == k {
			continue
		}
		if m[k] == nil {
			st.Host = k
			m[k] = st
		}
		delete(m, d)
	}
}

// acctByServer 는 계정 칸을 서버별로 묶습니다 (처음 나온 순서).
func acctByServer(hs []*acctHost) [][]*acctHost {
	at := map[string]int{}
	var out [][]*acctHost
	for _, h := range hs {
		k := serverKey(h.Target)
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], h)
	}
	return out
}

// serverLabel 은 요약에 보일 서버 하나의 이름입니다. 계정 칸이 여럿이면 "호스트(user1, user2/권한)" 으로 합칩니다.
func serverLabel(g []*acctHost) string {
	if len(g) == 1 {
		return g[0].label()
	}
	names := make([]string, len(g))
	for i, h := range g {
		names[i] = sanitizeDetail(h.User)
		if h.spec != nil && h.spec.Second {
			names[i] += "/" + h.acctRole()
		}
	}
	return sanitizeDetail(g[0].Target.Hostname) + "(" + strings.Join(names, ", ") + ")"
}
