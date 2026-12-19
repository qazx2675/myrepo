package unzi

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func mkTree(t *testing.T) string {
	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "top", "sub"), 0755)
	os.WriteFile(filepath.Join(src, "top", "a.txt"), []byte("hello a\n"), 0644)
	os.WriteFile(filepath.Join(src, "top", "sub", "b.sh"), []byte("#!/bin/sh\necho b\n"), 0755)
	return src
}

func check(t *testing.T, dest string) {
	b, err := os.ReadFile(filepath.Join(dest, "top", "a.txt"))
	if err != nil || string(b) != "hello a\n" {
		t.Fatalf("a.txt: %v %q", err, b)
	}
	fi, err := os.Stat(filepath.Join(dest, "top", "sub", "b.sh"))
	if err != nil || fi.Mode().Perm()&0100 == 0 {
		t.Fatalf("b.sh mode: %v %v", err, fi)
	}
}

func TestSystemFormats(t *testing.T) {
	src := mkTree(t)
	work := t.TempDir()
	type c struct {
		name string
		cmd  []string
		need string
	}
	cases := []c{
		{"x.tar.gz", []string{"tar", "czf", "OUT", "-C", src, "top"}, "tar"},
		{"x.tgz", []string{"tar", "czf", "OUT", "-C", src, "top"}, "tar"},
		{"x.tar.bz2", []string{"tar", "cjf", "OUT", "-C", src, "top"}, "bzip2"},
		{"x.tar.xz", []string{"tar", "cJf", "OUT", "-C", src, "top"}, "xz"},
		{"x.tar.zst", []string{"tar", "--zstd", "-cf", "OUT", "-C", src, "top"}, "zstd"},
		{"x.tar", []string{"tar", "cf", "OUT", "-C", src, "top"}, "tar"},
		{"x.7z", []string{"sh", "-c", "cd " + src + " && 7z a -bd OUT top >/dev/null"}, "7z"},
		{"wrongname.zip", []string{"tar", "czf", "OUT", "-C", src, "top"}, "tar"}, // 내용으로 판별
	}
	for _, cs := range cases {
		if _, err := exec.LookPath(cs.need); err != nil {
			t.Logf("skip %s (no %s)", cs.name, cs.need)
			continue
		}
		out := filepath.Join(work, cs.name)
		args := append([]string(nil), cs.cmd...)
		for i := range args {
			args[i] = replace(args[i], "OUT", out)
		}
		if o, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", cs.name, err, o)
		}
		dest := filepath.Join(work, "d-"+cs.name)
		if _, err := Extract(out, Options{Dest: dest}); err != nil {
			t.Fatalf("%s: %v", cs.name, err)
		}
		check(t, dest)
	}
}

func replace(s, a, b string) string { return string(bytes.ReplaceAll([]byte(s), []byte(a), []byte(b))) }

func TestSingleGzAndZip(t *testing.T) {
	work := t.TempDir()
	// .gz 단일 파일
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	g.Write([]byte("log line\n"))
	g.Close()
	gz := filepath.Join(work, "app.log.gz")
	os.WriteFile(gz, b.Bytes(), 0644)
	dest := filepath.Join(work, "out")
	if _, err := Extract(gz, Options{Dest: dest}); err != nil {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(filepath.Join(dest, "app.log")); string(d) != "log line\n" {
		t.Fatalf("gz content %q", d)
	}
	// zip
	zp := filepath.Join(work, "a.zip")
	zf, _ := os.Create(zp)
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("top/a.txt")
	w.Write([]byte("hello a\n"))
	h := &zip.FileHeader{Name: "top/sub/b.sh", Method: zip.Deflate}
	h.SetMode(0755)
	w, _ = zw.CreateHeader(h)
	w.Write([]byte("x"))
	zw.Close()
	zf.Close()
	dz := filepath.Join(work, "dz")
	if _, err := Extract(zp, Options{Dest: dz}); err != nil {
		t.Fatal(err)
	}
	check(t, dz)
}

func TestZipSlip(t *testing.T) {
	work := t.TempDir()
	tp := filepath.Join(work, "evil.tar")
	f, _ := os.Create(tp)
	tw := tar.NewWriter(f)
	for _, n := range []string{"../escape.txt", "/abs.txt"} {
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0644, Size: 1, Typeflag: tar.TypeReg})
		tw.Write([]byte("x"))
	}
	// 링크를 통해 밖으로 쓰기
	tw.WriteHeader(&tar.Header{Name: "lnk", Linkname: work, Typeflag: tar.TypeSymlink})
	tw.WriteHeader(&tar.Header{Name: "lnk/through.txt", Mode: 0644, Size: 1, Typeflag: tar.TypeReg})
	tw.Write([]byte("x"))
	tw.Close()
	f.Close()
	dest := filepath.Join(work, "dest")
	if _, err := Extract(tp, Options{Dest: dest}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(work, "escape.txt"), "/abs.txt", filepath.Join(work, "through.txt")} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("escaped: %s", p)
		}
	}
}

func TestNoOverwrite(t *testing.T) {
	work := t.TempDir()
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	g.Write([]byte("new"))
	g.Close()
	gz := filepath.Join(work, "f.gz")
	os.WriteFile(gz, b.Bytes(), 0644)
	os.WriteFile(filepath.Join(work, "f"), []byte("old"), 0644)
	st, err := Extract(gz, Options{Dest: work})
	if err != nil || st.Skipped != 1 {
		t.Fatalf("skip: %v %+v", err, st)
	}
	if d, _ := os.ReadFile(filepath.Join(work, "f")); string(d) != "old" {
		t.Fatal("overwritten")
	}
	Extract(gz, Options{Dest: work, Overwrite: true})
	if d, _ := os.ReadFile(filepath.Join(work, "f")); string(d) != "new" {
		t.Fatal("not overwritten with -o")
	}
}

func TestDetect(t *testing.T) {
	if DetectByMagic([]byte("Rar!\x1a\x07\x00")) != Rar || DetectByName("A.TAR.GZ") != TarGz {
		t.Fatal("detect")
	}
}
