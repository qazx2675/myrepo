package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history")
	h := Load(p)
	for _, l := range []string{"ls -l", "cd /tmp", "ls -l", " secret cmd", "grep foo bar"} {
		if err := h.Add(l); err != nil {
			t.Fatal(err)
		}
	}
	h2 := Load(p)
	want := []string{"cd /tmp", "ls -l", "grep foo bar"}
	if strings.Join(h2.Entries, "|") != strings.Join(want, "|") {
		t.Fatalf("got %v", h2.Entries)
	}
	if h2.Suggest("gr") != "grep foo bar" || h2.Suggest("ls -l") != "" {
		t.Fatal("suggest")
	}
	m := h2.Fuzzy("gfb", 10)
	if len(m) != 1 || m[0].Text != "grep foo bar" {
		t.Fatalf("fuzzy %v", m)
	}
	m = h2.Fuzzy("p", 10)
	if len(m) != 2 || m[0].Text != "grep foo bar" {
		t.Fatalf("fuzzy order %v", m)
	}
}

func TestTailLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "h")
	var b strings.Builder
	for b.Len() < MaxLoadBytes+5000 {
		b.WriteString("echo aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n")
	}
	b.WriteString("last-command\n")
	os.WriteFile(p, []byte(b.String()), 0600)
	h := Load(p)
	if h.Entries[len(h.Entries)-1] != "last-command" {
		t.Fatal("tail")
	}
}
