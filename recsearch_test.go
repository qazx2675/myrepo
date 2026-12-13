//go:build linux

// recsearch_test.go - TUI tests of the question search box (they use the linux-only
// frame helpers of tui_test.go).
package main

import (
	"strings"
	"testing"
)

func searchTUI(t *testing.T) *tui {
	t.Helper()
	u := newTUI(newTestApp(t, tuiConf, searchRec), 100, 24)
	u.frame()
	send(u, key(evTab))
	return u
}

func TestTUIRecSearch(t *testing.T) {
	u := searchTUI(t)
	pl := plainFrame(u)
	if !contains(pl, "검색할 작업 입력") {
		t.Fatalf("placeholder:\n%s", strings.Join(pl, "\n"))
	}
	send(u, ru('/'))
	send(u, typed("1000")...)
	send(u, Event{Kind: evFn, N: 2})
	send(u, typed("eo tjqjdml ")...) // 대 서버의
	send(u, Event{Kind: evFn, N: 2})
	send(u, typed("ldap")...)
	send(u, Event{Kind: evFn, N: 2})
	send(u, typed(" tjfwjdvkdlfdmf rmfnqquffh qlry")...) // 설정파일을 그룹별로 비교
	pl = plainFrame(u)
	if u.qbox.String() != "1000대 서버의 ldap 설정파일을 그룹별로 비교" || !contains(pl, "검색[한]: 1000대 서버의") {
		t.Fatalf("query %q\n%s", u.qbox.String(), strings.Join(pl, "\n"))
	}
	if len(u.qhits) == 0 || u.tools()[u.tool].Name != "gossh" || u.task != 1 {
		t.Fatalf("top hit: %+v tool %d task %d", u.qhits, u.tool, u.task)
	}
	if !contains(pl, "1. [gossh] 결과가 같은 서버끼리") || !contains(pl, "옵션 -b: 결과가 같은 호스트를") || !contains(pl, "< gossh >") {
		t.Fatalf("result screen:\n%s", strings.Join(pl, "\n"))
	}
	send(u, key(evEnter)) // keeps the results, leaves the box
	if u.searching || !u.qActive() {
		t.Fatal("Enter keeps the results")
	}
	send(u, key(evDown))
	if u.qsel != 1 || u.tool != u.qhits[1].Tool || u.task != u.qhits[1].Task {
		t.Fatalf("down follows the result: %d", u.qsel)
	}
	send(u, key(evUp))
	if !send(u, key(evEnter)) || u.out.kind != outTask || u.out.tool != 0 || u.out.task != 1 {
		t.Fatalf("Enter prints the command: %+v", u.out)
	}
}

func TestTUIRecSearchKeys(t *testing.T) {
	u := searchTUI(t)
	send(u, ru('/'))
	send(u, typed("설치")...)
	if !u.qActive() || u.tools()[u.tool].Name != "pm_monitor" {
		t.Fatalf("설치: %+v", u.qhits)
	}
	send(u, key(evTab)) // leaving the screen leaves the box
	if u.searching || u.screen != scrList {
		t.Fatal("Tab leaves the search box")
	}
	send(u, key(evTab))
	if !u.qActive() || u.searching {
		t.Fatal("the results stay")
	}
	send(u, ru('1'), key(evEnter))
	if u.out.kind != outTask || u.tools()[u.out.tool].Name != "pm_monitor" {
		t.Fatalf("number+Enter is the result number: %+v", u.out)
	}
	u = searchTUI(t)
	send(u, ru('/'))
	send(u, typed("zzzz")...)
	if !contains(plainFrame(u), "일치하는 작업이 없습니다: zzzz") {
		t.Fatal("no result text")
	}
	send(u, key(evEnter))
	if send(u, key(evEnter)) || u.out.kind != outNone || u.msg != "일치하는 작업이 없습니다" {
		t.Fatalf("Enter with no result: %+v %q", u.out, u.msg)
	}
	send(u, key(evEsc))
	if u.qActive() || u.screen != scrRec {
		t.Fatal("Esc clears the results first")
	}
	send(u, key(evEsc))
	if u.screen != scrList {
		t.Fatal("then Esc goes back")
	}
}

func TestTUIRecSearchMouse(t *testing.T) {
	u := searchTUI(t)
	clk := func(x, y int) { send(u, click(x, y)...) }
	clk(5, 2) // search row
	if !u.searching {
		t.Fatal("click on the search row focuses the box")
	}
	send(u, typed("hosts")...)
	if len(u.qhits) < 2 {
		t.Fatalf("hosts: %+v", u.qhits)
	}
	clk(5, 6) // second result
	if u.qsel != 1 {
		t.Fatalf("click selects result 2: %d", u.qsel)
	}
	u.lastClick = clickRec{}
	clk(5, 6)
	if u.out.kind != outTask {
		t.Fatal("second click prints the command")
	}
}
