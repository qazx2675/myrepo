package rundir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrepare(t *testing.T) {
	home := t.TempDir()
	d := Prepare(home)
	if d == "" || d != Path(home) {
		t.Fatalf("Prepare = %q", d)
	}
	for _, p := range []string{filepath.Dir(d), d} {
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode().Perm() != 0777 || fi.Mode()&os.ModeSticky == 0 {
			t.Fatalf("%s 는 1777 이어야 함: %v %v", p, fi, err)
		}
	}
	// 링크는 쓰지 않는다
	other := t.TempDir()
	os.RemoveAll(filepath.Join(home, "run"))
	os.Symlink(other, filepath.Join(home, "run"))
	if got := Prepare(home); got != "" {
		t.Fatalf("링크를 씀: %q", got)
	}
	// sticky 없이 남이 쓸 수 있으면 쓰지 않는다
	os.Remove(filepath.Join(home, "run"))
	Prepare(home)
	os.Chmod(d, 0777)
	if got := Prepare(home); got != "" {
		t.Fatalf("sticky 없는 폴더를 씀: %q", got)
	}
	if Prepare("relative") != "" || Prepare(filepath.Join(home, "none")) != "" {
		t.Fatal("없는 설치 폴더")
	}
}

func TestPrepareForeignOwner(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("root 필요")
	}
	home := t.TempDir()
	d := Prepare(home)
	if err := os.Chown(d, 65534, 65534); err != nil {
		t.Skip(err)
	}
	if got := Prepare(home); got != "" {
		t.Fatalf("다른 사람이 주인인 폴더를 씀: %q", got)
	}
}

func TestParseName(t *testing.T) {
	ok := []string{"gosh_cd_0_12", "gosh_ver_0_12", "gosh_paste_0_12_345", ".gosh_ver_0_12_345", "gosh-init-0-12-345"}
	for _, n := range ok {
		if u, p, k := ParseName(n); !k || u != 0 || p != 12 {
			t.Errorf("%s: %d %d %v", n, u, p, k)
		}
	}
	for _, n := range []string{"gosh-init-12345", "gosh_paste_12345", "gosh-e2e-1", "gosh_x_0_12", "gosh_cd_0_0", "gosh-install.ab"} {
		if _, _, k := ParseName(n); k {
			t.Errorf("%s 를 gosh 파일로 봄", n)
		}
	}
}
