package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPicker(t *testing.T) {
	d := t.TempDir()
	write := func(rel, body string, age time.Duration) string {
		p := filepath.Join(d, rel)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(body), 0o600)
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
		return p
	}
	write("results/a/account_result.tsv", rrHead+rrLine("h1", "u1", "TIMEOUT"), 2*time.Hour)
	good := write("auth_info_out/merged_1.tsv", rrHead+rrLine("h1", "u1", "PRESENT")+"\n"+rrLine("h2", "u1", "TIMEOUT"), time.Hour)
	write("results/bad/account_result.tsv", "nope\n", 0)
	first := rrTable(t, rrLine("x", "u1", "PRESENT"))
	s := newState(first, d)
	s.dirs = []string{d, d} // 중복 폴더
	s.q, s.right = "x", true
	press := func(k tuiKeyKind, r rune) { s.key(tuiKey{k: k, r: r}); s.render(100, 30) }
	press(tkRune, 'o')
	if s.pick == nil || len(s.pick.list) != 3 || s.pick.list[1].path != good {
		t.Fatal(s.pick)
	}
	for s.pending() {
		s.countOne()
	}
	if e := s.pick.list[1]; e.hosts != 2 || e.done != 1 || e.bad != 1 || s.pick.list[0].err == nil {
		t.Fatal(*e)
	}
	press(tkEnter, 0) // 깨진 파일: 지금 표 유지
	if s.t != first || s.msg == "" || s.pick == nil {
		t.Fatal(s.msg)
	}
	press(tkDown, 0)
	press(tkEnter, 0)
	if s.pick != nil || s.t.path != good || s.q != "" || s.right || s.sel != keyProblem {
		t.Fatal(s.t.path, s.q)
	}
	if !strings.Contains(strings.Join(s.render(100, 30), "\n"), "전체 2행 (2대)") {
		t.Fatal("캐시가 남음")
	}
	press(tkRune, '?')
	if !s.help || s.key(tuiKey{k: tkRune, r: 'q'}) || s.help {
		t.Fatal("도움말의 q 는 닫기")
	}
	press(tkRune, 'o')
	press(tkEsc, 0)
	if s.pick != nil {
		t.Fatal("Esc")
	}
}
