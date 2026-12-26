package shell

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func TestSweepRuntime(t *testing.T) {
	d := t.TempDir()
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Skip(err)
	}
	dead, uid := strconv.Itoa(c.Process.Pid), strconv.Itoa(os.Getuid())
	live := strconv.Itoa(os.Getpid()) // 시험 실행 파일은 이름이 gosh 가 아니므로 아래에서 따로 본다
	gone := []string{"gosh_ver_" + uid + "_" + dead, "gosh_pick_" + uid + "_" + dead, "gosh_paste_" + uid + "_" + dead + "_1"}
	keep := []string{"gosh_ver_" + uid + "9_" + dead, "gosh_note_" + uid + "_" + dead, "other_" + live}
	for _, n := range append(append([]string{}, gone...), keep...) {
		os.WriteFile(filepath.Join(d, n), []byte("x"), 0600)
	}
	initDir := filepath.Join(d, "gosh-init-"+uid+"-"+dead+"-1")
	os.Mkdir(initDir, 0700)
	os.WriteFile(filepath.Join(initDir, "vimrc"), []byte("x"), 0600)
	link := filepath.Join(d, "gosh_cd_"+uid+"_"+dead)
	os.Symlink("/etc/passwd", link)
	sweepRuntime(d)
	for _, p := range append(gone, filepath.Base(initDir)) {
		if _, err := os.Lstat(filepath.Join(d, p)); !os.IsNotExist(err) {
			t.Errorf("%s 가 남음", p)
		}
	}
	for _, p := range append(keep, filepath.Base(link)) {
		if _, err := os.Lstat(filepath.Join(d, p)); err != nil {
			t.Errorf("%s 를 지움", p)
		}
	}
}
