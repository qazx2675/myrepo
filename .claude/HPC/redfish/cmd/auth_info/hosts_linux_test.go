package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 메뉴 6 으로 고른 hosts 파일이 로그인 확인·조치·계정 생성 스크립트에 넘어간다.
func TestHostsPassedToScripts(t *testing.T) {
	m := openPty(t)
	d := t.TempDir()
	wd, _ := os.Getwd()
	os.Chdir(d)
	defer func() { os.Chdir(wd); hosts = hostsTable{} }()
	hp := filepath.Join(d, "h2")
	os.WriteFile(hp, []byte("10.7.7.7 a-m\n"), 0o600)
	for _, f := range []string{"account_verify.sh", "account_fix_crontab.sh", "account_create.sh"} {
		os.WriteFile(f, []byte("echo \"$(basename \"$0\") $*\" >>calls\n"), 0o600)
	}
	os.WriteFile("encrypt.sh", nil, 0o600)
	os.WriteFile("mgmt_account_todo.txt", []byte("a\n"), 0o600)
	s := newState(rrTable(t, rrLine("a", "u1", "PRESENT")), d)
	c := newConsole(func() {})
	defer c.close()
	typeLines(m, "h2", "n", "y", "n")
	for _, n := range []string{"6", "4", "5"} {
		if err := s.menuItem(c, n, row{}, []string{"a"}); err != nil {
			t.Fatal(n, err)
		}
	}
	if err := s.job(c, "account_create.sh", false, "-y").run("F"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile("calls")
	abs, _ := filepath.EvalSymlinks(hp)
	got := strings.ReplaceAll(string(b), abs, hp)
	for _, want := range []string{"account_verify.sh -user ", "rerun_targets.txt -hosts " + hp, "account_fix_crontab.sh -hosts " + hp, "account_create.sh -user F -hosts " + hp + " -y"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q 없음:\n%s", want, got)
		}
	}
}

// 메뉴에서 hosts 파일을 바꾸면 열려 있던 목록의 hostname·서비스 IP 와 열 폭도 바뀐다.
func TestHostsChangeRefreshesView(t *testing.T) {
	m := openPty(t)
	d := t.TempDir()
	wd, _ := os.Getwd()
	os.Chdir(d)
	defer func() { os.Chdir(wd); hosts = hostsTable{} }()
	os.WriteFile("encrypt.sh", nil, 0o600)
	os.WriteFile("h2", []byte("192.168.111.222 longname0001\n10.0.0.1 longname0001-m\n"), 0o600)
	s := newState(rrTable(t, hostRow("10.0.0.1", "10.0.0.1", "u1", "PRESENT", "-")), d)
	s.sel = keyAll
	if out := strings.Join(s.render(140, 30), "\n"); strings.Contains(out, "longname") {
		t.Fatal(out)
	}
	c := newConsole(func() {})
	defer c.close()
	typeLines(m, "6", "h2", "")
	s.menu(c, row{}, nil)
	if out := strings.Join(s.render(140, 30), "\n"); !strings.Contains(out, "longname0001 ") || !strings.Contains(out, "192.168.111.222 ") {
		t.Error(out)
	}
}
