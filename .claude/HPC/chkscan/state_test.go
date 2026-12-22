package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func readFile(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestStateRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".chkscan_state.json")
	s := State{Sel: map[string]bool{"check_a.sh": true}, Memo: map[string]string{"check_a.sh": "메모"}}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	g, err := LoadState(p)
	if err != nil || !reflect.DeepEqual(g, s) {
		t.Fatalf("%v %+v", err, g)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestStateMissingAndCorrupt(t *testing.T) {
	d := t.TempDir()
	g, err := LoadState(filepath.Join(d, "none.json"))
	if err != nil || g.Sel == nil || g.Memo == nil || len(g.Sel)+len(g.Memo) != 0 {
		t.Fatalf("%v %+v", err, g)
	}
	p := filepath.Join(d, "bad.json")
	if err := os.WriteFile(p, []byte("{깨짐"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState(p); err == nil {
		t.Fatal("want error")
	}
	if string(readFile(t, p)) != "{깨짐" {
		t.Fatal("file changed")
	}
}
