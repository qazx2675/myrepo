package history

import (
	"fmt"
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

// Ctrl+R 는 메모리 한도(파일 끝 2MB)를 넘는 오래된 기록과 tcsh ~/.history 까지 찾는다
func TestFuzzyArchive(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "history")
	var b strings.Builder
	b.WriteString("echo ancient-first-cmd\n")
	for b.Len() < MaxLoadBytes+100000 {
		fmt.Fprintf(&b, "echo filler-%d\n", b.Len())
	}
	os.WriteFile(p, []byte(b.String()), 0600)
	csh := filepath.Join(d, ".history")
	os.WriteFile(csh, []byte("#+1700000000\nls /very/old/csh/dir\n#+1700000001\necho filler-x\n"), 0600)
	h := Load(p)
	if len(h.Fuzzy("ancientfirst", 10)) != 0 {
		t.Fatal("메모리 목록에 이미 있음 (시험 전제가 틀림)")
	}
	h.LoadArchive([]string{csh, p})
	if m := h.Fuzzy("ancientfirst", 10); len(m) == 0 || m[0].Text != "echo ancient-first-cmd" {
		t.Fatalf("오래된 기록을 못 찾음: %+v", m)
	}
	if m := h.Fuzzy("veryoldcsh", 10); len(m) == 0 {
		t.Fatal("tcsh 기록을 못 찾음")
	}
	for _, m := range h.Fuzzy("1700000000", 10) {
		if strings.HasPrefix(m.Text, "#+") {
			t.Fatal("tcsh 시각 줄이 결과에 나옴")
		}
	}
}
