package hl

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestClassify(t *testing.T) {
	d := t.TempDir()
	w := func(name, body string, mode os.FileMode) string {
		p := filepath.Join(d, name)
		os.WriteFile(p, []byte(body), mode)
		return p
	}
	os.Mkdir(filepath.Join(d, "sub"), 0755)
	cases := map[string]Kind{
		filepath.Join(d, "sub"):             KDir,
		w("a.sh", "echo", 0644):             KScript,
		w("run", "#!/bin/sh\necho", 0755):   KScript,
		w("notes.txt", "hi", 0644):          KText,
		w("plain", "hello\n", 0644):         KText,
		w("prog", "\x7fELF\x02\x01", 0755):  KBinary,
		w("obj.o", "\x7fELF\x02\x01", 0644): KOther,
		w("blob", "a\x00b", 0644):           KOther,
		filepath.Join(d, "nothing"):         KMissing,
	}
	for p, want := range cases {
		if got := Classify(p); got != want {
			t.Errorf("Classify(%s) = %s, want %s", filepath.Base(p), got.Name(), want.Name())
		}
	}
}

func TestBoundary(t *testing.T) {
	var f Filter
	f.Boundary = true
	f.SetItems([]Item{{"auto_setup", KDir.Badge()}, {"/root/auto_setup", KDir.Badge()}})
	hit := func(in string) bool {
		var b bytes.Buffer
		f.prev = '\n'
		f.Process([]byte(in), &b)
		f.Flush(&b)
		return bytes.Contains(b.Bytes(), []byte(KDir.Badge()))
	}
	yes := []string{"auto_setup", "drwx 2 root auto_setup\n", "auto_setup/", "ls auto_setup*", "/root/auto_setup/x", "cd /root/auto_setup", "\x1b[01;34mauto_setup\x1b[0m"}
	no := []string{"/tmp/auto_setup", "auto_setup_old", "my_auto_setup", "auto_setup.bak", "/mnt/root/auto_setup", "xauto_setup"}
	for _, s := range yes {
		if !hit(s) {
			t.Errorf("should highlight %q", s)
		}
	}
	for _, s := range no {
		if hit(s) {
			t.Errorf("should not highlight %q", s)
		}
	}
	// 청크가 단어 끝에서 잘려도 뒤 글자를 보고 판단한다
	var b bytes.Buffer
	f.prev = ' '
	f.Process([]byte("x auto_setup"), &b)
	f.Process([]byte("_old y"), &b)
	f.Flush(&b)
	if bytes.Contains(b.Bytes(), []byte(KDir.Badge())) {
		t.Errorf("split chunk wrongly highlighted: %q", b.String())
	}
}
