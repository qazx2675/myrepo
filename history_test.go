package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func tmpHist(t *testing.T) string {
	p := filepath.Join(t.TempDir(), "history.tsv")
	if err := os.WriteFile(p, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHistoryRoundTripMultiline(t *testing.T) {
	p := tmpHist(t)
	cmd := "for h in a b; do\n\tssh $h 'ls\\n'\ndone\\"
	e := Entry{Time: "2026-01-02 03:04:05", Name: "n\tame", Desc: "설명", Target: "h1", Command: cmd,
		Loop: &LoopSpec{Template: "hosts", Fields: map[string]string{"cmd": "ls\n-l", "x": "a\\b"}, Cond: "c", Remote: "h9"}}
	if err := AppendHistory(p, e); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if strings.Count(string(raw), "\n") != 1 {
		t.Fatalf("not one line: %q", raw)
	}
	got, err := LoadHistory(p)
	if err != nil || len(got) != 1 {
		t.Fatalf("load: %v %v", got, err)
	}
	g := got[0]
	// control characters (the tab in Name) are removed for display
	if g.Name != "name" || g.Desc != e.Desc || g.Command != cmd || g.Time != e.Time || g.Target != "h1" {
		t.Fatalf("mismatch: %+v", g)
	}
	if g.Loop == nil || g.Loop.Template != "hosts" || g.Loop.Fields["cmd"] != "ls\n-l" || g.Loop.Fields["x"] != "a\\b" || g.Loop.Remote != "h9" {
		t.Fatalf("loop mismatch: %+v", g.Loop)
	}
}

func TestHistoryNoDescAndNoLoop(t *testing.T) {
	p := tmpHist(t)
	if err := AppendHistory(p, Entry{Name: "x", Command: "ls"}); err != nil {
		t.Fatal(err)
	}
	got, _ := LoadHistory(p)
	if len(got) != 1 || got[0].Desc != "" || got[0].Loop != nil || got[0].Time == "" {
		t.Fatalf("%+v", got)
	}
}

func TestHistoryBrokenLinesSkipped(t *testing.T) {
	p := tmpHist(t)
	good := "t\tn\td\th\tls\t\n"
	data := good + "garbage\n\n" + "a\tb\n" + "t\tn\td\th\tls\t{bad json\n" + "t\tn\td\th\t\t\n" + "t\tn\td\th\tpwd" // last has no newline
	os.WriteFile(p, []byte(data), 0o666)
	got, err := LoadHistory(p)
	if err != nil || len(got) != 2 || got[1].Command != "pwd" {
		t.Fatalf("%v %v", got, err)
	}
	// append after a line without newline keeps both lines whole
	if err := AppendHistory(p, Entry{Name: "z", Command: "date"}); err != nil {
		t.Fatal(err)
	}
	got, _ = LoadHistory(p)
	if len(got) != 3 || got[2].Command != "date" {
		t.Fatalf("%v", got)
	}
}

func TestHistoryMissingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "none")
	_, err := LoadHistory(p)
	if err == nil || !strings.Contains(err.Error(), "install.sh") || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("load err: %v", err)
	}
	err = AppendHistory(p, Entry{Command: "ls"})
	if err == nil || !strings.Contains(err.Error(), "install.sh") {
		t.Fatalf("append err: %v", err)
	}
	if _, e := os.Stat(p); e == nil {
		t.Fatal("file was created")
	}
}

func TestHistoryControlCharsRemoved(t *testing.T) {
	p := tmpHist(t)
	os.WriteFile(p, []byte("t\tn\x1b[31mX\td\x07\th\tls\x1b[0m\\n\\tab\\r\t\n"), 0o666)
	got, _ := LoadHistory(p)
	if len(got) != 1 {
		t.Fatal(got)
	}
	if strings.ContainsAny(got[0].Name+got[0].Desc, "\x1b\x07") || strings.Contains(got[0].Command, "\x1b") {
		t.Fatalf("control chars left: %+v", got[0])
	}
	if got[0].Command != "ls[0m\n\tab\\r" {
		t.Fatalf("command %q", got[0].Command)
	}
}

func TestHistoryConcurrentGoroutines(t *testing.T) {
	p := tmpHist(t)
	var wg sync.WaitGroup
	long := strings.Repeat("가나다 x\n", 3000)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				if err := AppendHistory(p, Entry{Name: fmt.Sprintf("g%d-%d", g, i), Command: fmt.Sprintf("echo %d %d\n", g, i) + long}); err != nil {
					t.Error(err)
				}
			}
		}(g)
	}
	wg.Wait()
	checkAll(t, p, 16*25, long)
}

func checkAll(t *testing.T, p string, want int, long string) {
	raw, _ := os.ReadFile(p)
	if n := strings.Count(string(raw), "\n"); n != want {
		t.Fatalf("lines %d want %d", n, want)
	}
	got, _ := LoadHistory(p)
	if len(got) != want {
		t.Fatalf("entries %d want %d (damaged lines)", len(got), want)
	}
	for _, e := range got {
		if !strings.HasSuffix(e.Command, long) {
			t.Fatalf("damaged command %q", e.Name)
		}
	}
}

func TestHistoryConcurrentProcesses(t *testing.T) {
	p := tmpHist(t)
	long := strings.Repeat("가나다 x\n", 3000)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=TestHelperAppendProc")
			cmd.Env = append(os.Environ(), "CMDPICK_HELPER=1", "CMDPICK_HFILE="+p, fmt.Sprintf("CMDPICK_HID=%d", i))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("proc %d: %v %s", i, err, out)
			}
		}(i)
	}
	wg.Wait()
	checkAll(t, p, 4*50, long)
}

// TestHelperAppendProc runs in a child process only.
func TestHelperAppendProc(t *testing.T) {
	if os.Getenv("CMDPICK_HELPER") != "1" {
		t.Skip("child helper")
	}
	long := strings.Repeat("가나다 x\n", 3000)
	for i := 0; i < 50; i++ {
		e := Entry{Name: fmt.Sprintf("p%s-%d", os.Getenv("CMDPICK_HID"), i), Command: "echo\n" + long}
		if err := AppendHistory(os.Getenv("CMDPICK_HFILE"), e); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSearchHistory(t *testing.T) {
	es := []Entry{
		{Name: "디스크 확인", Desc: "용량", Command: "df -h"},
		{Name: "Memory", Desc: "free mem", Command: "free -m"},
		{Name: "x", Command: "UPTIME"},
	}
	cases := map[string]int{"디스크": 1, "용량": 1, "df": 1, "MEMORY": 1, "uptime": 1, "FREE": 1, "": 3, "zzz": 0}
	for q, want := range cases {
		if got := SearchHistory(es, q); len(got) != want {
			t.Errorf("%q: %d want %d", q, len(got), want)
		}
	}
}

func TestLooksSecret(t *testing.T) {
	yes := []string{
		"mysql -u root -p secret123", "mysql -uroot -pSecret", "sshpass -p pass ssh host", "foo -p hunter2",
		"foo -pPASS123", "curl x --password abc", "export password=abc", "PASSWD=x ls", "token=abc", "secret=1",
		"mysqldump -pab db", "DB_PASSWORD=x cmd", "ls; mysql -p pw",
	}
	no := []string{
		"mkdir -p dir", "ssh -p 22 host", "ssh -p 2222 user@h ls", "mkdir -p a/b/c", "sudo mkdir -p dir",
		"docker run -p 8080:80 nginx", "ls -l", "cp -pr a b", "df -h", "echo password", "ps -p 1234", "mkdir -pv x",
		"for h in a b; do ssh -p 22 $h date; done",
	}
	for _, s := range yes {
		if !looksSecret(s) {
			t.Errorf("want secret: %q", s)
		}
	}
	for _, s := range no {
		if looksSecret(s) {
			t.Errorf("want not secret: %q", s)
		}
	}
}
