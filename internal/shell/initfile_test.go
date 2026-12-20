package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareInit(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "etc"), 0755)
	orig := filepath.Join(home, "etc", "gosh.csh")

	// 정상 파일: 그대로
	os.WriteFile(orig, []byte("set a=1\n"), 0644)
	p, done := prepareInit(home, []byte("builtin\n"))
	if p != orig {
		t.Fatalf("plain file: got %s", p)
	}
	done()

	// CRLF 파일: CR 을 뺀 사본, 정리 후 사라짐
	os.WriteFile(orig, []byte("set a=1\r\nset b=2\r\n"), 0644)
	p, done = prepareInit(home, nil)
	if p == orig {
		t.Fatal("CRLF file used as is")
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "set a=1\nset b=2\n" {
		t.Fatalf("copy = %q %v", b, err)
	}
	if fi, _ := os.Stat(filepath.Dir(p)); fi.Mode().Perm() != 0700 {
		t.Fatalf("dir perm %v", fi.Mode().Perm())
	}
	done()
	done()
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("copy not removed")
	}

	// 파일 없음: 기본본
	os.Remove(orig)
	p, done = prepareInit(home, []byte("builtin\n"))
	b, _ = os.ReadFile(p)
	if string(b) != "builtin\n" {
		t.Fatalf("builtin = %q", b)
	}
	done()
}

func TestCleanStartup(t *testing.T) {
	cmd := "source $GOSH_INIT"
	in := cmd + "\r\nroot@h:~# " + cmd + "\r\n^Mclear\r\n]7766;P;/usr/bin:/bin\x07]7766;L;ll\x07\x1b]7766;A\x07root@h:~# \x1b]7766;B\x07"
	out := string(cleanStartup([]byte(in), cmd, "HELP\r\n"))
	if strings.Contains(out, "7766") || strings.Contains(out, "^M") || strings.Contains(out, cmd) {
		t.Fatalf("leak: %q", out)
	}
	if !strings.HasSuffix(out, "HELP\r\nroot@h:~# ") {
		t.Fatalf("help not before prompt: %q", out)
	}
}
