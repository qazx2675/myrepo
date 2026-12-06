package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 표준본 읽기 명령은 로그인 셸이 무엇이든 OS 버전과 파일을 읽어 오고, 아무것도 만들거나 바꾸지 않는다.
func TestBuildBaseReadCommand(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"etc/os-release":         "NAME=\"Rocky Linux\"\nVERSION_ID=\"8.6\"\n",
		"etc/redhat-release":     "Rocky Linux release 8.6 (Green Obsidian)\n",
		"etc/sssd/sssd.conf":     "[domain/a]\nldap_default_authtok = p|w 'x\"\n",
		"etc/openldap/ldap.conf": "",
		"etc/chrony.conf/.keep":  "", // 폴더라 읽지 못함
	}
	for p, body := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths := []string{"/etc/sssd/sssd.conf", "/etc/openldap/ldap.conf", "/etc/chrony.conf", "/etc/auto.appl"}
	cmd := BuildBaseReadCommand(paths, root)
	for _, w := range dangerWords {
		if strings.Contains(strings.ToLower(cmd), w) {
			t.Fatalf("위험 키워드 %q 가 섞임", w)
		}
	}
	for _, sh := range loginShells(t) {
		dir := t.TempDir()
		c := exec.Command(sh, "-c", cmd)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", sh, err, out)
		}
		r, err := ParseBaseRead(append([]string{"Last login: Mon"}, strings.Split(string(out), "\n")...))
		if err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		if r.VersionID != "8.6" || r.RedhatRelease != "Rocky Linux release 8.6 (Green Obsidian)" {
			t.Errorf("%s: OS %q %q", sh, r.VersionID, r.RedhatRelease)
		}
		if r.Files["/etc/sssd/sssd.conf"] != files["etc/sssd/sssd.conf"] {
			t.Errorf("%s: 내용이 다릅니다: %q", sh, r.Files["/etc/sssd/sssd.conf"])
		}
		if s, ok := r.Files["/etc/openldap/ldap.conf"]; !ok || s != "" {
			t.Errorf("%s: 빈 파일을 빈 내용으로 읽어야 합니다: %q %v", sh, s, ok)
		}
		if !r.Unreadable["/etc/chrony.conf"] || !r.Missing["/etc/auto.appl"] || len(r.Files) != 2 {
			t.Errorf("%s: %+v", sh, r)
		}
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Errorf("%s: 파일을 만들었습니다", sh)
		}
	}
}

// -root 경로에 공백이나 작은따옴표가 있어도 한 단어로 읽는다.
func TestBuildBaseReadCommandRootQuoting(t *testing.T) {
	root := filepath.Join(t.TempDir(), "r o'ot;x")
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc/resolv.conf"), []byte("nameserver 1.1.1.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := shellQuote("a'b"); got != `'a'\''b'` {
		t.Errorf("shellQuote: %s", got)
	}
	cmd := BuildBaseReadCommand([]string{"/etc/resolv.conf"}, root)
	for _, sh := range loginShells(t) {
		out, err := exec.Command(sh, "-c", cmd).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", sh, err, out)
		}
		r, err := ParseBaseRead(strings.Split(string(out), "\n"))
		if err != nil || r.Files["/etc/resolv.conf"] != "nameserver 1.1.1.1\n" {
			t.Errorf("%s: %+v %v", sh, r, err)
		}
	}
}

// 끝 표시가 없으면(출력이 잘림) 오류이고, base64 가 깨진 파일은 읽지 못한 것으로 본다.
func TestParseBaseRead(t *testing.T) {
	if _, err := ParseBaseRead([]string{"BASEREAD|OS|7|", "BASEREAD|FILE|/etc/ntp.conf|c2VydmVy"}); err == nil {
		t.Error("끝 표시가 없는데 오류가 아닙니다")
	}
	r, err := ParseBaseRead([]string{"BASEREAD|OS||CentOS release 6.10 (Final)\r", "BASEREAD|FILE|/etc/ntp.conf|!!", "BASEREAD|END"})
	if err != nil || r.RedhatRelease != "CentOS release 6.10 (Final)" || !r.Unreadable["/etc/ntp.conf"] {
		t.Errorf("%+v %v", r, err)
	}
}
