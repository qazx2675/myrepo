package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ldap-automation/internal/config"
	"ldap-automation/internal/remote"
	"ldap-automation/internal/tui"
)

func TestCheckImportFlags(t *testing.T) {
	cases := []struct {
		on       bool
		el8, el7 string
		set      []string
		bad      string // 오류에 들어갈 글자. 비면 통과
	}{
		{false, "", "", []string{"infra"}, ""},
		{false, "n8", "", []string{"base-el8"}, "-import-base 와 함께만"},
		{true, "", "", []string{"import-base"}, "-base-el8"},
		{true, "n8", "", []string{"import-base", "base-el8", "config", "gossh", "u", "p", "i", "P", "c", "t", "root"}, ""},
		{true, "", "n7", []string{"import-base", "base-el7"}, ""},
		{true, "n8", "", []string{"import-base", "base-el8", "infra"}, "-infra"},
		{true, "n1", "n1", []string{"import-base", "base-el8", "base-el7"}, "같은 노드"},
		{true, "a b", "", []string{"import-base", "base-el8"}, "노드 이름"},
	}
	for i, c := range cases {
		err := checkImportFlags(c.on, c.el8, c.el7, c.set)
		if (c.bad == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.bad)) {
			t.Errorf("%d: %v (기대 %q)", i, err, c.bad)
		}
	}
}

func TestOSMajor(t *testing.T) {
	for _, c := range []struct {
		vid, rel string
		want     int
	}{
		{"8.6", "", 8}, {"9", "", 9}, {"7", "CentOS Linux release 7.9.2009 (Core)", 7},
		{"", "Red Hat Enterprise Linux Server release 6.10 (Santiago)", 6}, {"", "", 0}, {"x", "", 0},
	} {
		if got := osMajor(c.vid, c.rel); got != c.want {
			t.Errorf("%q %q: %d, 기대 %d", c.vid, c.rel, got, c.want)
		}
	}
}

// 시험용 노드: n8(Rocky 8) 과 n7(CentOS 7). 같은 bindpw 가 여러 파일에 있다.
const testPW = "Imp0rt#Secret"

var fakeNodes = map[string]map[string]string{
	"n8": {
		"etc/os-release":            "ID=\"rocky\"\nVERSION_ID=\"8.6\"\n",
		"etc/openldap/ldap.conf":    "BASE dc=e\nURI ldap://10.0.0.1/ ldap://10.0.0.2/\nbinddn uid=svc,dc=e\nbindpw " + testPW + "\n",
		"etc/autofs.conf":           "[ autofs ]\nldap_uri = \"ldap://10.0.0.1/\"\n",
		"etc/autofs_ldap_auth.conf": "<autofs_ldap_sasl_conf user=\"uid=svc,dc=e\" secret=\"" + testPW + "\" />\n",
		"etc/resolv.conf":           "search e.com\nnameserver 10.0.1.1\nnameserver 10.0.1.2\n",
		"etc/sssd/sssd.conf":        "[domain/default]\nldap_uri = ldap://10.0.0.1/\nldap_default_bind_dn = uid=svc,dc=e\nldap_default_authtok = " + testPW + "\n",
		"etc/chrony.conf":           "pool 2.rhel.pool.ntp.org iburst\nserver 10.0.2.1 iburst\n",
		// auto.appl 없음
	},
	"n7": {
		"etc/os-release":  "ID=\"centos\"\nVERSION_ID=\"7\"\n",
		"etc/nslcd.conf":  "uid nslcd\nuri ldap://10.0.0.1/\nuri ldap://10.0.0.2/\nbinddn uid=svc,dc=e\nbindpw " + testPW + "\n# was: bindpw " + testPW + "\n",
		"etc/ntp.conf":    "driftfile /var/lib/ntp/drift\nserver 10.0.2.1 iburst\n",
		"etc/resolv.conf": "nameserver 10.0.1.1\n",
	},
}

// fakeImport 는 testdata/fakegossh.sh 로 노드 파일을 흉내 낼 준비를 하고 옵션을 돌려줍니다.
func fakeImport(t *testing.T) (importOpts, string) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	gossh, err := filepath.Abs(filepath.Join("..", "..", "testdata", "fakegossh.sh"))
	if err != nil {
		t.Fatal(err)
	}
	d := t.TempDir()
	base := filepath.Join(d, "nodes")
	for h, files := range fakeNodes {
		for p, body := range files {
			full := filepath.Join(base, h, p)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("FAKE_BASE", base)
	t.Setenv("FAKE_LOG", filepath.Join(d, "gossh.log"))
	t.Setenv("FAKE_BIN", filepath.Join(d, "bin"))
	conf := filepath.Join(d, "conf")
	if err := os.Mkdir(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	return importOpts{
		confPath: filepath.Join(conf, "ldap_config.conf"), root: "/fake",
		remote: remote.Options{GosshPath: "bash", User: "root"},
		now:    func() time.Time { return time.Date(2026, 12, 7, 10, 11, 12, 0, time.Local) },
	}, gossh
}

// 묶음에 FAIL 파일이 있으면 그 파일의 이전 표준본은 새 폴더로 옮겨 유지하고(MISSING 은 빠짐) 출력 줄에 표시한다.
func TestSaveBaseGroupKeepsOldOnFail(t *testing.T) {
	conf := t.TempDir()
	g := config.BaseGroups[0] // common
	old := map[string]string{"/etc/openldap/ldap.conf": "old ldap\n", "/etc/autofs.conf": "old autofs\n", "/etc/resolv.conf": "old resolv\n"}
	for p, b := range old {
		if err := writeBaseFile(config.BaseFilePath(conf, g, p), b); err != nil {
			t.Fatal(err)
		}
	}
	mk := func(p, status string, body string) *baseItem {
		return &baseItem{group: g, path: p, status: status, conv: config.BaseImport{Body: body}}
	}
	items := []*baseItem{
		mk("/etc/openldap/ldap.conf", "SAVED", "new ldap\n"),
		mk("/etc/autofs.conf", "FAIL", ""),
		mk("/etc/autofs_ldap_auth.conf", "FAIL", ""), // 이전 표준본 없음
		mk("/etc/resolv.conf", "MISSING", ""),
	}
	items[1].reason, items[2].reason = "검사 실패", "검사 실패"
	backup := saveBaseGroup(conf, g, items, "20261207-101112")
	if backup == "-" {
		t.Fatal("이전 묶음을 옮기지 않았습니다")
	}
	read := func(p string) string {
		b, _ := os.ReadFile(config.BaseFilePath(conf, g, p))
		return string(b)
	}
	if read("/etc/openldap/ldap.conf") != "new ldap\n" || read("/etc/autofs.conf") != "old autofs\n" {
		t.Errorf("새 표준본/유지한 표준본이 다릅니다: %q %q", read("/etc/openldap/ldap.conf"), read("/etc/autofs.conf"))
	}
	if _, err := os.Stat(config.BaseFilePath(conf, g, "/etc/resolv.conf")); err == nil {
		t.Error("MISSING 파일은 새 묶음에 없어야 합니다")
	}
	if !items[1].kept || items[2].kept || items[3].kept {
		t.Errorf("kept 표시가 다릅니다: %v %v %v", items[1].kept, items[2].kept, items[3].kept)
	}
	if l := items[1].line(); !strings.HasSuffix(l, "검사 실패 — 이전 표준본 유지") {
		t.Errorf("출력 줄: %s", l)
	}
	if l := items[2].line(); strings.Contains(l, "이전 표준본 유지") {
		t.Errorf("이전 표준본이 없는데 유지로 표시했습니다: %s", l)
	}
	if st, err := os.Stat(config.BaseFilePath(conf, g, "/etc/autofs.conf")); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("유지한 파일 권한: %v %v", st, err)
	}

	// 저장할 파일이 하나도 없으면 폴더를 그대로 두므로 이전 표준본이 이미 유지된 것입니다.
	it := mk("/etc/autofs.conf", "FAIL", "")
	if b := saveBaseGroup(conf, g, []*baseItem{it}, "20261207-101113"); b != "-" || !it.kept {
		t.Errorf("전부 실패: backup=%s kept=%v", b, it.kept)
	}
}

// 두 노드에서 불러오면 묶음별로 저장하고, 변수로 바꾼 파일에 bindpw 가 남지 않는다.
// 주석에 bindpw 가 남은 nslcd.conf 는 저장하지 않고 종료 코드 1. 다시 불러오면 이전 묶음을 .bak 으로 옮긴다.
func TestRunImportBase(t *testing.T) {
	o, gossh := fakeImport(t)
	o.remote.GosshPath = gossh
	o.el8, o.el7 = "n8", "n7"
	var out bytes.Buffer
	code := runImportBase(o, &out)
	got := out.String()
	if code != 1 {
		t.Errorf("종료 코드 %d (nslcd.conf 오류로 1 이어야 함)\n%s", code, got)
	}
	for _, want := range []string{
		"BASENODE|el8|n8|OK|RHEL 8\n", "BASENODE|el7|n7|OK|RHEL 7\n",
		"BASE|common|/etc/openldap/ldap.conf|SAVED|저장 (변수 5개)\n",
		"BASE|common|/etc/autofs_ldap_auth.conf|SAVED|저장 (변수 2개)\n",
		"BASE|common|/etc/auto.appl|MISSING|없음 — 노드에 없어 건너뜀\n",
		"BASE|el8|/etc/sssd/sssd.conf|SAVED|저장 (변수 5개)\n",
		"BASE|el8|/etc/chrony.conf|SAVED|저장 (변수 3개)\n",
		"BASE|el7|/etc/nslcd.conf|FAIL|오류 — 원래 bindpw 가 5번째 줄에",
		"BASE|el7|/etc/ntp.conf|SAVED|저장 (변수 3개)\n",
		"BASEGROUP|common|from=n8|saved=4|missing=1|fail=0|backup=-\n",
		"BASEGROUP|el7|from=n7|saved=1|missing=0|fail=1|backup=-\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("출력에 %q 가 없습니다:\n%s", want, got)
		}
	}
	if strings.Contains(got, testPW) || strings.Contains(got, "10.0.0.1") || strings.Contains(got, "uid=svc") {
		t.Errorf("원래 값이 출력에 나왔습니다:\n%s", got)
	}

	confDir := filepath.Dir(o.confPath)
	b, err := config.LoadBase(confDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Files) != 7 || len(b.Problems) != 0 {
		t.Errorf("표준본 %d개, 문제 %v", len(b.Files), b.Problems)
	}
	if s, _ := b.Get("/etc/resolv.conf"); s != "search e.com\nnameserver {dns1}\nnameserver {dns2}\nnameserver {dns3}\n" {
		t.Errorf("공통 resolv.conf 는 el8 노드에서 읽어야 합니다: %q", s)
	}
	err = filepath.Walk(filepath.Join(confDir, "base"), func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		want := os.FileMode(0o600)
		if fi.IsDir() {
			want = 0o700
		}
		if fi.Mode().Perm() != want {
			t.Errorf("%s: 권한 %v, 기대 %v", p, fi.Mode().Perm(), want)
		}
		if strings.Contains(filepath.Base(p), ".tmp-") {
			t.Errorf("임시 파일이 남았습니다: %s", p)
		}
		if data, _ := os.ReadFile(p); !fi.IsDir() && strings.Contains(string(data), testPW) {
			t.Errorf("%s 에 bindpw 가 남았습니다", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// el7 만 다시 불러오면 공통도 n7 에서 읽고, 이전 common·el7 은 .bak 으로 옮기며 el8 은 그대로 둔다.
	os.WriteFile(filepath.Join(os.Getenv("FAKE_BASE"), "n7", "etc", "nslcd.conf"), []byte("uri ldap://a/\nbinddn x\nbindpw "+testPW+"\n"), 0o600)
	o.el8 = ""
	out.Reset()
	if code := runImportBase(o, &out); code != 0 {
		t.Errorf("종료 코드 %d\n%s", code, out.String())
	}
	bak := filepath.Join(confDir, "base", "common.bak.20261207-101112")
	if !strings.Contains(out.String(), "BASEGROUP|common|from=n7|saved=1|missing=4|fail=0|backup="+bak+"\n") {
		t.Errorf("다시 불러온 결과가 다릅니다:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(bak, "etc", "openldap", "ldap.conf")); err != nil {
		t.Errorf("이전 표준본이 .bak 에 없습니다: %v", err)
	}
	if _, err := os.Stat(filepath.Join(confDir, "base", "el8", "etc", "sssd", "sssd.conf")); err != nil {
		t.Errorf("el8 표준본이 남아 있어야 합니다: %v", err)
	}
	if _, err := os.Stat(filepath.Join(confDir, "base", "common", "etc", "openldap", "ldap.conf")); err == nil {
		t.Errorf("n7 에 없는 ldap.conf 가 새 common 에 있으면 안 됩니다")
	}
}

// OS 가 맞지 않는 노드가 하나라도 있으면 아무것도 쓰지 않고 1, 응답 없는 노드도 마찬가지다.
func TestRunImportBaseWrongOS(t *testing.T) {
	o, gossh := fakeImport(t)
	o.remote.GosshPath = gossh
	o.el8, o.el7 = "n7", "n8" // 서로 바꿔 줌
	var out bytes.Buffer
	if code := runImportBase(o, &out); code != 1 {
		t.Errorf("종료 코드 %d", code)
	}
	for _, want := range []string{"BASENODE|el8|n7|FAIL|RHEL 8·9 노드가 아닙니다", "BASENODE|el7|n8|FAIL|RHEL 6·7 노드가 아닙니다", "아무것도 저장하지 않았습니다"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("출력에 %q 가 없습니다:\n%s", want, out.String())
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(o.confPath), "base")); err == nil {
		t.Errorf("base 폴더를 만들었습니다")
	}

	o.el8, o.el7 = "n8", ""
	t.Setenv("FAKE_DOWN", "n8")
	out.Reset()
	if code := runImportBase(o, &out); code != 1 || !strings.Contains(out.String(), "BASENODE|el8|n8|FAIL|gossh 응답 없음") {
		t.Errorf("종료 코드 %d\n%s", code, out.String())
	}
}

// 미리보기 화면의 i(파일 하나): 공통 파일을 RHEL 6·7 노드에서 읽고, 저장하면 같은 묶음의 다른 표준본은 그대로 둔다.
func TestTUIImportOneFileKeepsOthers(t *testing.T) {
	o, gossh := fakeImport(t)
	o.remote.GosshPath = gossh
	confDir := filepath.Dir(o.confPath)
	g := config.BaseGroups[0] // common
	for _, p := range []string{"/etc/openldap/ldap.conf", "/etc/resolv.conf"} {
		if err := writeBaseFile(config.BaseFilePath(confDir, g, p), "old "+p+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	h := tuiImport(confDir, o)
	r := h.Read(tui.ImportRequest{EL7: "n7", Path: "/etc/resolv.conf"})
	if r.Err != "" || len(r.Files) != 1 || r.Files[0].Status != "OK" || r.Files[0].Host != "n7" || r.Files[0].Group != "common" {
		t.Fatalf("%+v", r)
	}
	if r.Files[0].Body != "nameserver {dns1}\nnameserver {dns2}\nnameserver {dns3}\n" {
		t.Errorf("변수로 바꾼 내용 %q", r.Files[0].Body)
	}
	baks, err := h.Save(r.Files)
	if err != nil || len(baks) != 1 || !strings.HasSuffix(baks[0], "common.bak.20261207-101112") {
		t.Fatalf("저장 %v %v", baks, err)
	}
	b, err := config.LoadBase(confDir)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := b.Get("/etc/openldap/ldap.conf"); s != "old /etc/openldap/ldap.conf\n" {
		t.Errorf("불러오지 않은 파일의 표준본이 사라지거나 바뀌었습니다: %q", s)
	}
	if s, _ := b.Get("/etc/resolv.conf"); !strings.HasPrefix(s, "nameserver {dns1}") {
		t.Errorf("불러온 파일 %q", s)
	}
	if data, _ := os.ReadFile(filepath.Join(baks[0], "etc", "resolv.conf")); string(data) != "old /etc/resolv.conf\n" {
		t.Errorf(".bak 에 이전 표준본이 없습니다: %q", data)
	}
}

// 미리보기 화면의 I(모두): 노드 OS 가 맞지 않으면 오류만 돌려주고, 원래 bindpw 가 남는 파일은 FAIL 로 돌려준다.
func TestTUIImportAllChecks(t *testing.T) {
	o, gossh := fakeImport(t)
	o.remote.GosshPath = gossh
	h := tuiImport(filepath.Dir(o.confPath), o)
	if r := h.Read(tui.ImportRequest{EL8: "n7"}); !strings.Contains(r.Err, "RHEL 8·9 노드 n7: RHEL 8·9 노드가 아닙니다") || len(r.Files) != 0 {
		t.Errorf("OS 확인: %+v", r)
	}
	r := h.Read(tui.ImportRequest{EL8: "n8", EL7: "n7"})
	st := map[string]string{}
	for _, f := range r.Files {
		st[f.Path] = f.Status
		if strings.Contains(f.Body, testPW) {
			t.Errorf("%s 에 bindpw 가 남았습니다", f.Path)
		}
	}
	if len(r.Files) != 9 || st["/etc/nslcd.conf"] != "FAIL" || st["/etc/auto.appl"] != "MISSING" || st["/etc/sssd/sssd.conf"] != "OK" {
		t.Errorf("%d개 %v", len(r.Files), st)
	}
}
