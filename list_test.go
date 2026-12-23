package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadListForms(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"a.sh", "b.sh", "c.sh", "d.sh"} {
		write(t, filepath.Join(d, n), "echo "+n+"\n")
	}
	abs := filepath.Join(d, "d.sh")
	write(t, filepath.Join(d, "run.txt"), "a.sh\n./b.sh\n\n# 주석\nbash c.sh x y\nsh a.sh\n"+abs+"\n")
	es, err := LoadList(filepath.Join(d, "run.txt"), d)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		name string
		path string
		args []string
	}{
		{"a.sh", filepath.Join(d, "a.sh"), nil},
		{"b.sh", filepath.Join(d, "b.sh"), nil},
		{"c.sh", filepath.Join(d, "c.sh"), []string{"x", "y"}},
		{"a.sh", filepath.Join(d, "a.sh"), nil},
		{"d.sh", abs, nil},
	}
	if len(es) != len(want) {
		t.Fatalf("항목 수 %d, 기대 %d", len(es), len(want))
	}
	for i, w := range want {
		e := es[i]
		if e.No != i+1 || e.Name != w.name || e.Path != w.path || strings.Join(e.Args, " ") != strings.Join(w.args, " ") || e.Err != "" {
			t.Errorf("%d: %+v", i, e)
		}
	}
	if es[2].Raw != "bash c.sh x y" {
		t.Errorf("Raw=%q", es[2].Raw)
	}
}

func TestLoadListFallback(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "x.sh"), "echo x\n")
	write(t, filepath.Join(d, "run.txt"), "/no/such/dir/x.sh\n")
	es, _ := LoadList(filepath.Join(d, "run.txt"), d)
	if len(es) != 1 || es[0].Path != filepath.Join(d, "x.sh") || es[0].Err != "" || es[0].Src != "echo x\n" {
		t.Fatalf("%+v", es)
	}
}

func TestLoadListMissing(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "ok.sh"), "echo ok\n")
	write(t, filepath.Join(d, "run.txt"), "gone.sh\nok.sh\n")
	es, _ := LoadList(filepath.Join(d, "run.txt"), d)
	if len(es) != 2 {
		t.Fatalf("%+v", es)
	}
	if es[0].Err != "파일 없음: "+filepath.Join(d, "gone.sh") || es[0].Name != "gone.sh" {
		t.Errorf("%+v", es[0])
	}
	if es[1].Err != "" || es[1].Src == "" || es[1].No != 2 {
		t.Errorf("%+v", es[1])
	}
}

func TestLoadListCRLF(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "a.sh"), "#!/bin/bash\r\necho a\r\n")
	write(t, filepath.Join(d, "run.txt"), "a.sh\r\nbash a.sh z\r\n")
	es, _ := LoadList(filepath.Join(d, "run.txt"), d)
	if len(es) != 2 {
		t.Fatalf("%+v", es)
	}
	for _, e := range es {
		if strings.Contains(e.Path, "\r") || strings.Contains(e.Src, "\r") || strings.Contains(e.Raw, "\r") || e.Err != "" {
			t.Errorf("%+v", e)
		}
		for _, a := range e.Args {
			if strings.Contains(a, "\r") {
				t.Errorf("arg %q", a)
			}
		}
	}
}

func TestDecodeEUCKR(t *testing.T) {
	if got := DecodeText([]byte{0xB0, 0xA1}); got != "가" {
		t.Errorf("got %q", got)
	}
	if got := DecodeText([]byte("\xef\xbb\xbf가\r\n")); got != "가\n" {
		t.Errorf("got %q", got)
	}
}

func TestRunEnv(t *testing.T) {
	m := RunEnv("export BASE=/etc/x\nexport D=$(date)\nexport Q=\"a b\" S='c'\nexport N\n")
	if m["BASE"] != "/etc/x" || m["Q"] != "a b" || m["S"] != "c" {
		t.Errorf("%v", m)
	}
	if _, ok := m["D"]; ok {
		t.Errorf("D 는 값이 없어야 함: %v", m)
	}
	if _, ok := m["N"]; ok {
		t.Errorf("N 은 값이 없어야 함: %v", m)
	}
}

func TestDemoLoads(t *testing.T) {
	es, err := LoadList("demo/run.txt", "demo/scripts")
	if err != nil || len(es) != 5 {
		t.Fatalf("%v %d", err, len(es))
	}
	names := []string{"check_selinux.sh", "check_chrony.sh", "check_ulimit.sh", "check_ldap.sh", "check_kdump.sh"}
	for i, e := range es {
		if e.Name != names[i] || e.Err != "" {
			t.Errorf("%+v", e)
		}
	}
	if !reflect.DeepEqual(es[2].Args, []string{"pd"}) {
		t.Errorf("%v", es[2].Args)
	}
}
