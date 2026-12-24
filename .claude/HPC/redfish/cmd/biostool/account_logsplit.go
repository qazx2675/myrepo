//go:build acctonly

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var reLogMonth = regexp.MustCompile(`^(?:=== )?(20\d\d)-(\d\d)-\d\d[ T]`)

// splitCronLog 는 mgmt_account.log 에 지난달 기록이 있으면 달마다 mgmt_account_YYYYMM.log 로 나눕니다 (100MB 정리가 오래된 달부터 지울 수 있게).
// 이번 달은 새로 쓸 글 text 의 날짜로 봅니다. 나누지 못하면 한 파일에 계속 씁니다.
func splitCronLog(dir, text string) {
	m := reLogMonth.FindStringSubmatch(text)
	p := filepath.Join(dir, acctLogName)
	b, err := os.ReadFile(p)
	if m == nil || err != nil {
		return
	}
	now := m[1] + m[2]
	cur, first := "", true
	var order []string
	by := map[string]*strings.Builder{}
	for _, l := range strings.SplitAfter(string(b), "\n") {
		if x := reLogMonth.FindStringSubmatch(l); x != nil {
			cur = x[1] + x[2]
			if first && cur == now { // 보통은 첫 줄에서 끝난다
				return
			}
			first = false
		}
		if cur == "" {
			cur = now
		}
		if by[cur] == nil {
			by[cur] = &strings.Builder{}
			order = append(order, cur)
		}
		by[cur].WriteString(l)
	}
	for _, k := range order {
		if k == now {
			continue
		}
		q := filepath.Join(dir, "mgmt_account_"+k+".log")
		old, err := os.ReadFile(q)
		if err != nil && !os.IsNotExist(err) {
			return
		}
		if strings.HasSuffix(string(old), by[k].String()) { // 지난번에 여기까지 하고 멈춤
			continue
		}
		if writeFileAtomic(q, append(old, by[k].String()...), 0o600) != nil {
			return
		}
	}
	rest := ""
	if by[now] != nil {
		rest = by[now].String()
	}
	_ = writeFileAtomic(p, []byte(rest), 0o600)
}
