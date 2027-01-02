package recent

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteLoad(t *testing.T) {
	d := Dir(filepath.Join(t.TempDir(), "history"))
	w := NewWriter(d, "kim", "svr0001")
	now := time.Now().UnixMilli()
	x := 2
	w.Add(Event{K: "S", T: now, ID: "a", Cmd: "ls /none", Dir: "/root"})
	w.Add(Event{K: "E", T: now + 5, ID: "a", Code: &x, Ms: 5})
	w.Add(Event{K: "S", T: now + 9, ID: "b", Cmd: "make"})
	w.Close()
	l := Load(d, "kim", false, 0)
	if len(l) != 2 || l[0].Cmd != "make" || l[0].End || l[1].Code == nil || *l[1].Code != 2 {
		t.Fatalf("%+v", l)
	}
	if n := len(Load(d, "lee", false, 0)); n != 0 {
		t.Errorf("다른 사람 기록이 보임: %d", n)
	}
	if n := len(Load(d, "lee", true, 0)); n != 2 {
		t.Errorf("모두 보기: %d", n)
	}
	fs, _ := filepath.Glob(filepath.Join(d, "kim", "*"))
	fi, _ := os.Stat(fs[0])
	di, _ := os.Stat(d)
	if fi.Mode().Perm() != 0600 || di.Mode().Perm() != 0700 {
		t.Errorf("권한 %v %v", fi.Mode(), di.Mode())
	}
	var tl Tail
	if n := len(tl.Read(d, "svr0001")); n != 3 {
		t.Errorf("Tail %d", n)
	}
	if n := len(tl.Read(d, "svr0001")); n != 0 {
		t.Errorf("Tail 두 번째 %d", n)
	}
}

func TestUsers(t *testing.T) {
	d := filepath.Join(t.TempDir(), "r")
	if err := SetUser(d, "h|:1", "김"); err != nil {
		t.Fatal(err)
	}
	SetUser(d, "h|:2", "lee")
	if UserOf(d, "h|:1") != "김" || UserOf(d, "h|:3") != "" || len(Names(d)) != 2 {
		t.Errorf("%v", readUsers(d))
	}
	if Clean("../a/b") != "ab" || Clean("  ") != "" {
		t.Errorf("Clean %q", Clean("../a/b"))
	}
}

// 기록 폴더에 쓸 수 없어도(또는 멈춰도) Add 는 기다리지 않는다.
func TestAddNeverBlocks(t *testing.T) {
	w := &Writer{ch: make(chan Event, 2), done: make(chan struct{})} // 읽는 쪽이 멈춤
	st := time.Now()
	for i := 0; i < 1000; i++ {
		w.Add(Event{K: "S"})
	}
	if time.Since(st) > 100*time.Millisecond {
		t.Error("막힘")
	}
}
