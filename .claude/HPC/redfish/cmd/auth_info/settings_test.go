package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestSetKey(t *testing.T) {
	in := "# dell_user=x\r\nDELL_user = old1\r\nhpe_user=h\r\n dell_user=old2\r\n# end\r\n"
	out, old, line := setKey(in, "dell_user", "new")
	if out != "# dell_user=x\r\nDELL_user = old1\r\nhpe_user=h\r\ndell_user=new\r\n# end\r\n" || old != " dell_user=old2" || line != "dell_user=new" {
		t.Fatalf("%q %q %q", out, old, line)
	}
	if out, old, _ := setKey("a=1", "user2", "u"); out != "a=1\nuser2=u\n" || old != "" {
		t.Fatalf("%q %q", out, old)
	}
	if out, _, _ := setKey("user=a\n", "user2", "u"); out != "user=a\nuser2=u\n" {
		t.Fatalf("user 와 user2 구분: %q", out)
	}
	if out, _, _ := setKey("", "host:n1_user", "u"); out != "host:n1_user=u\n" {
		t.Fatalf("%q", out)
	}
}

func TestWriteConf(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rf.conf")
	if err := writeConf(p, "a=1\n", 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chmod(p, 0o640)
	if err := writeConf(p, "a=2\n", 0o600); err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]string{p: "a=2\n", p + ".bak": "a=1\n"} {
		b, err := os.ReadFile(f)
		fi, _ := os.Stat(f)
		if err != nil || string(b) != want || fi.Mode().Perm() != 0o640 {
			t.Fatal(f, string(b), fi.Mode(), err)
		}
	}
}

func TestMenuText(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "rf.conf")
	body := ""
	for _, v := range rfVendors {
		body += v + "_user=administrator-" + v + "\n" + v + "_pass=secret\n"
	}
	os.WriteFile(p, []byte(body), 0o600)
	t.Setenv("RF_TOOL_CONF", p)
	m, _ := confValues(p)
	if _, ok := m["dell_pass"]; ok {
		t.Fatal("_pass 를 읽음")
	}
	esc := regexp.MustCompile("\x1b\\[[0-9;]*m")
	for _, l := range strings.Split(esc.ReplaceAllString(menuText(d, 3200), ""), "\n") {
		if tuiStrWidth(l) > 79 || strings.Contains(l, "secret") {
			t.Error(tuiStrWidth(l), l)
		}
	}
}

func TestValidate(t *testing.T) {
	for _, bad := range []string{"", " a", "a ", "a=b", "a#", "a\nb", "a\tb"} {
		if validID(bad) == nil {
			t.Error(bad)
		}
	}
	if validID("admin-1") != nil || !reHost.MatchString("node01-m:8443") || reHost.MatchString("-x") || reHost.MatchString("a b") {
		t.Error("ID·호스트 검사")
	}
	for in, want := range map[string]string{"Dell Inc.": "dell", "HPE": "hpe", "HP": "hpe", "Cisco": "cisco", "-": ""} {
		if got := guessVendor(in); got != want {
			t.Error(in, got)
		}
	}
}
