package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func statsFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "mn_stats.log")
	if err := os.WriteFile(p, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStatsRoundTrip(t *testing.T) {
	p := statsFile(t, "")
	RecordMove(p, "/a")
	RecordMove(p, "/a")
	RecordMove(p, "/b")
	s := LoadStats(p)
	if s.Count["/a"] != 2 || s.Count["/b"] != 1 || len(s.Count) != 2 {
		t.Errorf("Count = %v", s.Count)
	}
	data, _ := os.ReadFile(p)
	for _, l := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 2 || len(f[0]) != len("2006-01-02T15:04") || f[0][10] != 'T' {
			t.Errorf("bad line %q", l)
		}
	}
}

func TestStatsNoCreate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "none.log")
	RecordMove(p, "/a")
	if _, err := os.Stat(p); err == nil {
		t.Error("file was created")
	}
	RecordMove(filepath.Join(t.TempDir(), "no", "dir", "x.log"), "/a")
	if s := LoadStats(p); s == nil || len(s.Count) != 0 {
		t.Errorf("LoadStats of missing file = %v", s)
	}
}

func TestStatsEmptyPath(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	RecordMove("", "/a")
	if s := LoadStats(""); s == nil || len(s.Count) != 0 {
		t.Errorf("LoadStats(\"\") = %v", s)
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Errorf("files created: %v", es)
	}
}

func TestStatsBadLines(t *testing.T) {
	p := statsFile(t, "\n"+
		"no tab here\n"+
		"2026-12-13T08:49\t\n"+
		"2026-12-13T08:49\t/a\n"+
		"\t/b\n"+
		"2026-12-13T08:49\t/a\r\n"+
		"\n")
	s := LoadStats(p)
	if s.Count["/a"] != 1 || s.Count["/b"] != 1 || s.Count["/a\r"] != 1 || len(s.Count) != 3 {
		t.Errorf("Count = %v", s.Count)
	}
}

func TestStatsTabInKey(t *testing.T) {
	p := statsFile(t, "")
	RecordMove(p, "/a\tb\r\nc")
	data, _ := os.ReadFile(p)
	if strings.Count(string(data), "\n") != 1 || strings.Count(string(data), "\t") != 1 {
		t.Errorf("file = %q", data)
	}
	if s := LoadStats(p); s.Count["/a b  c"] != 1 {
		t.Errorf("Count = %v", s.Count)
	}
}

func TestStatsTop(t *testing.T) {
	// 6 path items /p1../p6, one plain item, keys: p1..p6
	conf := "[A]\n/p1\n/p2\nplain\n/p3\n/p4\n/p5\n/p6\n"
	c := confFrom(t, conf)
	var b strings.Builder
	add := func(k string, n int) {
		for i := 0; i < n; i++ {
			b.WriteString("2026-12-13T08:49\t" + k + "\n")
		}
	}
	add("/gone", 9) // not in dir.conf
	add("plain", 5) // not a path item
	add("/p3", 4)
	add("/p1", 2)
	add("/p2", 2) // ties with /p1: list order
	add("/p4", 1)
	add("/p5", 1)
	add("/p6", 1)
	s := LoadStats(statsFile(t, b.String()))
	top, total := s.Top(c, 5)
	if total != 11 {
		t.Errorf("total = %d, want 11", total)
	}
	var keys []string
	for _, r := range top {
		keys = append(keys, c.Items[r.Idx].Key)
	}
	want := "/p3 /p1 /p2 /p4 /p5"
	if strings.Join(keys, " ") != want {
		t.Errorf("order = %v, want %s", keys, want)
	}
	if top[0].Count != 4 || top[1].Count != 2 || top[4].Count != 1 {
		t.Errorf("top = %v", top)
	}
	// zero counts are dropped
	top, total = (&Stats{Count: map[string]int{"/p2": 3}}).Top(c, 5)
	if len(top) != 1 || total != 3 || c.Items[top[0].Idx].Key != "/p2" {
		t.Errorf("top = %v total = %d", top, total)
	}
	// nil receiver / nil map are safe
	var ns *Stats
	if top, total := ns.Top(c, 5); len(top) != 0 || total != 0 {
		t.Errorf("nil: %v %d", top, total)
	}
	if top, total := (&Stats{}).Top(c, 5); len(top) != 0 || total != 0 {
		t.Errorf("nil map: %v %d", top, total)
	}
}

func TestStatsTail(t *testing.T) {
	line := "2026-12-13T08:49\t/old\n"
	var b strings.Builder
	for b.Len() < 5<<20 {
		b.WriteString(line)
	}
	b.WriteString("2026-12-13T08:49\t/new\n")
	p := statsFile(t, b.String())
	s := LoadStats(p)
	if s.Count["/new"] != 1 {
		t.Errorf("last line not counted: %v", s.Count)
	}
	total := 0
	for k, n := range s.Count {
		total += n
		if k != "/old" && k != "/new" {
			t.Errorf("partial line counted as key %q", k)
		}
	}
	if total > (4<<20)/len(line)+2 || total < (4<<20)/len(line)-2 {
		t.Errorf("total = %d, expected about 4 MiB of lines", total)
	}
}

func TestConfKeyKeepsTilde(t *testing.T) {
	c := confFrom(t, "[A]\n~/tools | d\n/abs\nplain\n")
	if c.Items[0].Name != "/home/u/tools" || c.Items[0].Key != "~/tools" {
		t.Errorf("item0 = %+v", c.Items[0])
	}
	if c.Items[1].Key != "/abs" || c.Items[2].Key != "plain" {
		t.Errorf("keys = %q %q", c.Items[1].Key, c.Items[2].Key)
	}
}

func TestCLIMoveRecords(t *testing.T) {
	a, _, errb, _ := newApp(t, sampleConf)
	a.StatsPath = statsFile(t, "")
	if rc := RunList(a, errb, []string{"1"}); rc != 0 {
		t.Fatalf("rc=%d err=%s", rc, errb)
	}
	data, _ := os.ReadFile(a.StatsPath)
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 1 || !strings.HasSuffix(lines[0], "\t/path/OS_config_check") {
		t.Errorf("stats = %q", data)
	}
	// a search that moves records too
	if rc := RunList(a, errb, []string{"VMsetup"}); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	if s := LoadStats(a.StatsPath); s.Count["/path/VMsetup"] != 1 {
		t.Errorf("Count = %v", s.Count)
	}
	// a failed move does not record
	a2, _, errb2, _ := newApp(t, "[A]\n/p/$x\n")
	a2.StatsPath = statsFile(t, "")
	if rc := RunList(a2, errb2, []string{"1"}); rc != 1 {
		t.Fatalf("rc=%d", rc)
	}
	if data, _ := os.ReadFile(a2.StatsPath); len(data) != 0 {
		t.Errorf("recorded a failed move: %q", data)
	}
}

func TestCLINoRecordOnList(t *testing.T) {
	for _, args := range [][]string{nil, {"-q", "x"}, {"-r", "gossh", "1"}, {"-r"}, {"gossh"}} {
		a, _, errb, _ := newApp(t, sampleConf)
		a.Rec = recFrom(t, "[gossh]\nQ 접속\nA gossh -w a\n", a.Conf)
		a.StatsPath = statsFile(t, "")
		Dispatch(a, errb, args)
		if data, _ := os.ReadFile(a.StatsPath); len(data) != 0 {
			t.Errorf("%v recorded: %q", args, data)
		}
	}
}

func TestTUIMoveRecords(t *testing.T) {
	a, _, errb, _ := newApp(t, sampleConf)
	a.StatsPath = statsFile(t, "")
	if rc := finishAction(a, outcome{kind: outMove, path: "/x", key: "~/x"}, errb); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	if s := LoadStats(a.StatsPath); s.Count["~/x"] != 1 {
		t.Errorf("Count = %v", s.Count)
	}
	if rc := finishAction(a, outcome{kind: outMove, path: "/p/$x", key: "/p/$x"}, errb); rc != 1 {
		t.Fatalf("rc=%d", rc)
	}
	if s := LoadStats(a.StatsPath); len(s.Count) != 1 {
		t.Errorf("failed move recorded: %v", s.Count)
	}
}
