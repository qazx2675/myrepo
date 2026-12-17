package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteCd(t *testing.T) {
	f := filepath.Join(t.TempDir(), ".mn_cd")
	if err := WriteCd(f, "/appl/tools/한글 dir"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	if string(b) != "cd \"/appl/tools/한글 dir\"\n" {
		t.Errorf("content = %q", b)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(f)
		if st.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", st.Mode().Perm())
		}
	}
	// a second write replaces the first (one line only)
	if err := WriteCd(f, "/b"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(f)
	if string(b) != "cd \"/b\"\n" {
		t.Errorf("second write = %q", b)
	}
}

func TestWriteCdRefusesUnsafe(t *testing.T) {
	for _, p := range []string{"/a\"b", "/a`b", "/a$b", "/a\\b", "/a\nb"} {
		f := filepath.Join(t.TempDir(), ".mn_cd")
		err := WriteCd(f, p)
		if !errors.Is(err, ErrUnsafePath) {
			t.Errorf("%q: err = %v, want ErrUnsafePath", p, err)
		}
		if _, e := os.Stat(f); e == nil {
			t.Errorf("%q: file must not be created", p)
		}
	}
	// other special characters are allowed (old mn only refuses the five)
	f := filepath.Join(t.TempDir(), ".mn_cd")
	if err := WriteCd(f, "/a b'c;d&e"); err != nil {
		t.Errorf("safe path refused: %v", err)
	}
}

func TestWriteCdKeepsOldContentOnRefuse(t *testing.T) {
	f := filepath.Join(t.TempDir(), ".mn_cd")
	_ = os.WriteFile(f, []byte("cd \"/old\"\n"), 0o600)
	_ = WriteCd(f, "/bad$")
	b, _ := os.ReadFile(f)
	if string(b) != "cd \"/old\"\n" {
		t.Errorf("content changed: %q", b)
	}
}

func TestWriteCdUnwritable(t *testing.T) {
	err := WriteCd(filepath.Join(t.TempDir(), "no", "such", "dir", "f"), "/a")
	if err == nil || errors.Is(err, ErrUnsafePath) {
		t.Errorf("err = %v", err)
	}
}

func TestMoveMessage(t *testing.T) {
	if got := MoveMessage("/a/b"); got != "이동: /a/b" {
		t.Errorf("got %q", got)
	}
}

// Started directly but not on a terminal (pipe, script): no new shell, the move line stays.
func TestDirectShellNotTerminal(t *testing.T) {
	cd := filepath.Join(t.TempDir(), "cd")
	if err := WriteCd(cd, "/tmp"); err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	directShell(&App{CdFile: cd, Direct: true, Out: &out}, &errw, "/tmp")
	if errw.Len() != 0 {
		t.Fatalf("unexpected notice: %q", errw.String())
	}
	if b, _ := os.ReadFile(cd); string(b) != "cd \"/tmp\"\n" {
		t.Fatalf("cd file changed: %q", b)
	}
}
