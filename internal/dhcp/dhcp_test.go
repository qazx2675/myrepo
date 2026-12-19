package dhcp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLookup(t *testing.T) {
	d := t.TempDir()
	conf := `# host old { hardware ethernet 11:11:11:11:11:11; fixed-address 10.1.1.9; }
host node01 {
  hardware ethernet 00:50:56:AA:10:11;
  fixed-address 10.1.1.11;
}
host other { hardware ethernet aa:bb:cc:dd:ee:ff; fixed-address 10.1.1.12; option host-name "alias12"; }
`
	os.WriteFile(filepath.Join(d, "10.1.1"), []byte(conf), 0644)
	c := NewCache(d)
	if r, ok, err := c.Lookup("node01.example.com", "10.1.1.11"); err != nil || !ok || r.MAC != "00:50:56:aa:10:11" {
		t.Fatalf("node01: %+v %v %v", r, ok, err)
	}
	if r, ok, _ := c.Lookup("unknown", "10.1.1.12"); !ok || r.MAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("by ip: %+v", r)
	}
	if _, ok, _ := c.Lookup("old", "10.1.1.9"); ok {
		t.Fatal("commented host must be ignored")
	}
	if _, _, err := c.Lookup("x", "10.9.9.9"); err == nil {
		t.Fatal("missing file should error")
	}
	if p, _ := Prefix3("1.1.1.1"); p != "1.1.1" {
		t.Fatal(p)
	}
}
