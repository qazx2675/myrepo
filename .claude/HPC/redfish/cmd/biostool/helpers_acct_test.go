package main

import (
	"os"
	"testing"

	"biostool/internal/mockbmc"
)

func acctMock(t *testing.T, tree string, ao *mockbmc.AccountOptions) *mockbmc.Server {
	t.Helper()
	return startMockTree(t, tree, func(o *mockbmc.Options) {
		o.User, o.Pass, o.OpenServiceRoot, o.Accounts = fbUser, fbPass, true, ao
	})
}

func findMockAcct(s *mockbmc.Server, name string) (mockbmc.Account, bool) {
	for _, a := range s.Accounts() {
		if a.UserName == name {
			return a, true
		}
	}
	return mockbmc.Account{}, false
}

func acctTarget(t *testing.T, s *mockbmc.Server) Target {
	t.Helper()
	return checkRCFor(t, 1, "", s.URL()).Targets[0]
}

// dellPrimarySlots 는 1순위 계정(testUser)만 있고 user2 는 없는 Dell 슬롯 목록입니다.
func dellPrimarySlots() []mockbmc.Account {
	return []mockbmc.Account{
		{}, // 1: 익명
		{UserName: "root", Password: "calvin", RoleID: "Administrator", Enabled: true},
		{UserName: testUser, Password: testPass, RoleID: "Administrator", Enabled: true},
		{}, {}, {},
	}
}

// feedStdin 은 터미널로 보이는 입력 파이프입니다.
func feedStdin(t *testing.T, text string) *os.File {
	t.Helper()
	old := stdinIsTerminal
	stdinIsTerminal = func(*os.File) bool { return true }
	t.Cleanup(func() { stdinIsTerminal = old })
	pr, pw, err := os.Pipe()
	must(t, err)
	_, _ = pw.WriteString(text)
	pw.Close()
	return pr
}
