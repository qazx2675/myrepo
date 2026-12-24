package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// biostool 이 비밀번호 문제로 멈춘 회차 뒤에는 다음 회차를 돌리지 않는다 (돌리면 3대씩 전체에 실패가 쌓인다).
func TestLoopStopsOnAuthStop(t *testing.T) {
	for _, skip := range []string{"SKIPPED_AUTH_STOP", "SKIPPED_WARMUP_FAIL"} {
		tb := rrTable(t, rrLine("a", "-", "TIMEOUT"), rrLine("b", "-", "TIMEOUT"))
		j, calls := rrJob(t, tb, func(int, []string) string {
			return rrHead + rrLine("a", "u1", "AUTH_FAIL") + "\n" + rrLine("b", "-", skip)
		})
		var out bytes.Buffer
		j.out = &out
		j.loop([]string{"a", "b"})
		if len(*calls) != 1 || !strings.Contains(out.String(), "비밀번호를 확인하십시오") {
			t.Fatal(skip, *calls, out.String())
		}
	}
}

// 다시 해도 같은 결과인 서버는 r 이 실행하지 않는다.
func TestLoopSkipsNoRetry(t *testing.T) {
	var lines, hosts []string
	for _, r := range []string{"RESET_FAIL", "NO_ACCOUNT", "ACCT_DISABLED", "NAME_CASE_DIFF"} {
		lines, hosts = append(lines, rrLine(r, "u1", r), rrLine(r, "u2", "NEED_CREATE")), append(hosts, r)
	}
	j, calls := rrJob(t, rrTable(t, append(lines, rrLine("t", "u1", "TIMEOUT"))...), func(_ int, hs []string) string {
		return rrHead + rrLine("t", "u1", "RESET_FAIL")
	})
	j.loop(append(hosts, "t"))
	if len(*calls) != 1 || strings.Join((*calls)[0], ",") != "t" {
		t.Fatal(*calls)
	}
	// 덮어쓰기로 실행했는데도 NEED_RESET 이면 (비밀번호 오타 의심으로 거부) 한 번으로 끝
	j, calls = rrJob(t, rrTable(t, rrLine("a", "u1", "NEED_RESET")), func(int, []string) string {
		return rrHead + rrLine("a", "u1", "NEED_RESET")
	})
	j.overwrite = true
	j.loop([]string{"a"})
	if len(*calls) != 1 {
		t.Fatal(*calls)
	}
}

// 계정 이름은 bios.conf 를 따르고, 이름을 바꾸면 옛 이름의 결과는 완료가 아니다.
func TestNamesFromConf(t *testing.T) {
	d := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(d); err != nil {
		t.Fatal(err)
	}
	defer func() { os.Chdir(wd); confUser1, confUser2 = "", "" }()
	conf := func(s string) {
		os.WriteFile("bios.conf", []byte(s), 0o600)
		loadNames()
	}
	os.WriteFile(rerunScript, nil, 0o600)
	tb := rrTable(t, rrLine("a", "u1", "PRESENT"), rrLine("a", "u2", "CREATED"))
	conf("user=u1\nuser2=u2\n")
	if !doneHosts(tb.rows)["a"] || len(groupOf(tb, 0)) != 1 {
		t.Fatal("같은 이름")
	}
	conf("user=u1\nuser2=new\n")
	if doneHosts(tb.rows)["a"] || len(groupOf(tb, 1)) != 1 {
		t.Fatal("바뀐 user2")
	}
	conf("user=\n") // 설정에 이름이 없으면 파일의 이름
	if !doneHosts(tb.rows)["a"] {
		t.Fatal("파일의 이름")
	}
}

func TestResultDirConf(t *testing.T) {
	d, abs := t.TempDir(), t.TempDir()
	put := func(root string) string {
		p := filepath.Join(root, "x", "account_result.tsv")
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(rrHead), 0o600)
		return p
	}
	def, rel, far := put(filepath.Join(d, "results")), put(filepath.Join(d, "out")), put(abs)
	for conf, want := range map[string]string{"": def, "result_dir=\n": def, "result_dir = out\n": rel, "result_dir=" + abs + "\n": far} {
		os.WriteFile(filepath.Join(d, "bios.conf"), []byte(conf), 0o600)
		if got := latest(d); got != want {
			t.Errorf("%q: %s, 기대 %s", conf, got, want)
		}
		s := newState(rrTable(t, rrLine("a", "u1", "PRESENT")), d)
		if s.openPicker(); s.pick == nil || len(s.pick.list) != 1 || s.pick.list[0].path != want {
			t.Errorf("%q: o 목록", conf)
		}
	}
}

func TestReplaceFileKeepsLink(t *testing.T) {
	d := t.TempDir()
	real, link := filepath.Join(d, "real.conf"), filepath.Join(d, "bios.conf")
	os.WriteFile(real, []byte("a=1\n"), 0o600)
	os.Chmod(real, 0o640)
	if err := os.Symlink("real.conf", link); err != nil {
		t.Skip(err)
	}
	if err := writeConf(link, "a=2\n", 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(real)
	fi, _ := os.Lstat(link)
	ri, _ := os.Stat(real)
	left, _ := filepath.Glob(filepath.Join(d, ".*tmp*"))
	if string(b) != "a=2\n" || fi.Mode()&os.ModeSymlink == 0 || ri.Mode().Perm() != 0o640 || len(left) != 0 {
		t.Fatal(string(b), fi.Mode(), ri.Mode(), left)
	}
}

func TestRevert(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bios.conf")
	read := func() string { b, _ := os.ReadFile(p); return string(b) }
	before, after := "user=old\nuser2=o2\n", "user=new\nuser2=n2\n"
	os.WriteFile(p, []byte(after), 0o600)
	v := &savedConf{path: p, before: before, after: after}
	if err := v.revert(change{"user", "new"}); err != nil || read() != "user=new\nuser2=o2\n" {
		t.Fatal(err, read())
	}
	if err := v.revert(); err == nil || read() != "user=new\nuser2=o2\n" { // 그 사이 바뀐 파일은 건드리지 않음
		t.Fatal(err, read())
	}
	v.after, v.isNew = read(), true
	if err := v.revert(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("새로 만든 파일은 지워야 함")
	}
}

// r 은 일부 서버만 넘기므로, 표 전체로 비밀번호 의심을 판정한다. IP 없는 같은 이름은 합치지 않는다.
func TestRerunSuspectAndSharedName(t *testing.T) {
	mk := func(host, ip, acct, result string) row { return row{host: host, ip: ip, account: acct, result: result} }
	old1, old2 := confUser1, confUser2
	confUser1, confUser2 = "u1", "u2"
	defer func() { confUser1, confUser2 = old1, old2 }()
	rows := []row{mk("a", "10.0.0.1", "u1", "NEED_RESET"), mk("b", "10.0.0.2", "u1", "NEED_RESET"), mk("c", "10.0.0.3", "u1", "NEED_RESET"), mk("d", "10.0.0.4", "u1", "NEED_CREATE")}
	setServers(rows)
	if !suspect(rows) {
		t.Error("의심해야 함")
	}
	ok := append(rows, mk("e", "10.0.0.5", "u1", "PRIMARY_OK"))
	setServers(ok)
	if suspect(ok) {
		t.Error("되는 서버가 있으면 의심하지 않음")
	}
	sh := []row{mk("asdf", "10.0.1.1", "u1", "PRIMARY_OK"), {host: "asdf", ip: "-", account: "u1", result: "NO_HOSTS_ENTRY", detail: "hosts 에 없음: nohost1-m"}, {host: "asdf", ip: "-", account: "u1", result: "NO_HOSTS_ENTRY", detail: "hosts 에 없음: nohost2-m"}}
	setServers(sh)
	if order, _ := byHost(sh); len(order) != 3 {
		t.Errorf("서버 수 %d: %v", len(order), order)
	}
}
