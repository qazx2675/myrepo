package main

// servers.go — 서버 단위 분류: user1·user2 계정이 둘 다 있는지 (왼쪽 "서버 분류" 4줄).

import "strings"

// serverPrefix 로 시작하는 item 은 상태가 아니라 서버 분류입니다 (rows 는 서버 1대가 1줄).
const serverPrefix = "*S:"

var serverGroups = []struct{ key, label, color string }{
	{serverPrefix + "BOTH", "둘 다 있음", "32"},
	{serverPrefix + "U1", "user1만 있음", "33"},
	{serverPrefix + "U2", "user2만 있음", "33"},
	{serverPrefix + "NONE", "둘 다 확인 안됨", "31"},
}

// present 는 계정이 있다고 확인된 상태입니다. SKIP_EXISTS 는 같은 이름이 있을 뿐 로그인이 확인되지 않아 넣지 않습니다.
var present = map[string]bool{"PRIMARY_OK": true, "PRESENT": true, "CREATED": true, "CHANGED": true, "PASS_RESET": true,
	"ROLE_UPDATED": true, "NEED_ROLE_UPDATE": true, "WOULD_ROLE_UPDATE": true, "ROLE_UPDATE_FAIL": true}

// accountNames 는 user1·user2 계정 이름입니다. 파일에서 계정이 2개인 첫 서버의 순서(user1 행이 먼저)를 씁니다.
func accountNames(order []string, by map[string][]row) (u1, u2 string) {
	for _, h := range order {
		first := ""
		for _, r := range by[h] {
			switch {
			case r.account == "-":
			case first == "":
				first = r.account
			case r.account != first:
				return first, r.account
			}
		}
		if u1 == "" {
			u1 = first
		}
	}
	return u1, ""
}

// serverRows 는 serverGroups 순서의 서버 목록 4개를 만듭니다. 분류는 전체 행으로 하고,
// 검색어는 그 서버의 행 중 하나라도 맞으면 보입니다. 결과 행: account=user1 상태, result=user2 상태.
func serverRows(rows []row, q string) [4][]row {
	var order []string
	by := map[string][]row{}
	for _, r := range rows {
		if _, ok := by[r.host]; !ok {
			order = append(order, r.host)
		}
		by[r.host] = append(by[r.host], r)
	}
	u1, u2 := accountNames(order, by)

	var out [4][]row
	for _, h := range order {
		sub := by[h]
		s := row{host: h, ip: "-", vendor: "-", model: "-", account: "-", result: "-", sub: sub}
		var has1, has2, hit bool
		var why []string
		for _, r := range sub {
			hit = hit || matches(r, q)
			if s.ip == "-" {
				s.ip = r.ip
			}
			if s.vendor == "-" {
				s.vendor = r.vendor
			}
			if s.model == "-" {
				s.model = r.model
			}
			switch r.account {
			case u1:
				has1 = has1 || present[r.result]
				s.account = r.result
			case u2:
				has2 = has2 || present[r.result]
				s.result = r.result
			}
			if !present[r.result] && r.detail != "-" {
				why = append(why, r.account+": "+r.detail)
			}
		}
		if !hit {
			continue
		}
		s.detail = strings.Join(why, " | ")
		g := 3
		switch {
		case has1 && has2:
			g = 0
		case has1:
			g = 1
		case has2:
			g = 2
		}
		out[g] = append(out[g], s)
	}
	return out
}
