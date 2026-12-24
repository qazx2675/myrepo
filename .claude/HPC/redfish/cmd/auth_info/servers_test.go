package main

import (
	"strings"
	"testing"
)

func TestServerGroups(t *testing.T) {
	line := func(h, acct, res string) string { return h + "\t" + rrIP(h) + "\t" + res + "\td\t" + acct + "\n" }
	tb, err := parse(strings.NewReader("hostname\tip\tresult\tdetail\taccount\n" +
		line("both", "a", "PRIMARY_OK") + line("both", "b", "PRESENT") +
		line("one", "a", "CREATED") + line("one", "b", "REJECTED") +
		line("two", "a", "SKIP_EXISTS") + line("two", "b", "CREATED") +
		line("none", "a", "TIMEOUT") + line("none", "b", "TIMEOUT") +
		line("only2", "b", "PASS_RESET")))
	if err != nil {
		t.Fatal(err)
	}
	groups := func(q string) (g [4][]row) {
		for _, it := range items(tb.rows, q) {
			for i := range serverGroups {
				if it.key == serverGroups[i].key {
					g[i] = it.rows
				}
			}
		}
		return g
	}
	g := groups("")
	for i, want := range []string{"both", "one", "two only2", "none"} {
		var got []string
		for _, r := range g[i] {
			got = append(got, r.host)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %v, 기대 %s", serverGroups[i].label, got, want)
		}
	}
	// 검색은 분류를 바꾸지 않는다 (한 행만 맞아도 그 서버는 원래 분류)
	if g = groups("rejected"); len(g[1]) != 1 || len(g[0])+len(g[2])+len(g[3]) != 0 {
		t.Errorf("검색: %v", g)
	}
}
