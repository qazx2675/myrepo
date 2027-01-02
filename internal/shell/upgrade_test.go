package shell

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// root 세션은 그룹이 쓸 수 있는 파일로 바꾸지 않는다. 일반 사용자의 자기 파일(umask 002)은 괜찮다.
func TestOpenTrustedGroupWrite(t *testing.T) {
	home := t.TempDir()
	os.Chmod(home, 0755)
	os.Mkdir(filepath.Join(home, "bin"), 0755)
	bin := filepath.Join(home, "bin", "gosh")
	os.WriteFile(bin, []byte("\x7fELF...."), 0755)
	for mode, want := range map[os.FileMode]bool{0755: true, 0775: os.Getuid() != 0, 0757: false} {
		os.Chmod(bin, mode)
		f, err := openTrusted(home, os.Getuid(), os.Getuid())
		if (err == nil) != want {
			t.Errorf("%o: %v", mode, err)
		}
		if f != nil {
			f.Close()
		}
	}
}

// 세션을 시작한 실행 파일의 주인(관리자 계정)이 둔 새 파일은 받아들이되, 그룹·아무나 쓸 수 있거나 다른 사람 것이면 거절한다.
func TestOpenTrustedStartOwner(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("주인을 바꾸려면 root 가 필요")
	}
	const admin, user, other = 54321, 54322, 54323 // 계정을 만들지 않고 번호만 쓴다
	home := t.TempDir()
	os.Chmod(home, 0755)
	dir := filepath.Join(home, "bin")
	os.Mkdir(dir, 0755)
	bin := filepath.Join(dir, "gosh")
	os.WriteFile(bin, []byte("\x7fELF...."), 0755)
	for i, c := range []struct {
		dirUID, binUID, uid, owner int
		mode                       os.FileMode
		want                       bool
	}{
		{admin, admin, user, admin, 0755, true},
		{admin, admin, 0, admin, 0755, true},
		{admin, admin, user, 0, 0755, false}, // root 것으로 시작한 세션
		{admin, admin, 0, 0, 0755, false},
		{admin, admin, user, admin, 0775, false},
		{admin, admin, user, admin, 0757, false},
		{admin, other, user, admin, 0755, false},
		{other, admin, user, admin, 0755, false},
		{admin, 0, user, admin, 0755, true},
	} {
		os.Chown(home, c.dirUID, 0)
		os.Chown(dir, c.dirUID, 0)
		os.Chown(bin, c.binUID, 0)
		os.Chmod(bin, c.mode)
		f, err := openTrusted(home, c.uid, c.owner)
		if (err == nil) != c.want {
			t.Errorf("%d %+v: %v", i, c, err)
		}
		if f != nil {
			f.Close()
		}
	}
}

// 표지는 때가 되면 다시 쓴다: 지워졌으면 되살리고, 오래됐으면 시각을 새로 하고, 그 자리의 링크는 따라가지 않는다.
func TestMarkerRefresh(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	mk := filepath.Join(dir, "gosh_ver_"+strconv.Itoa(os.Getuid())+"_"+strconv.Itoa(os.Getpid()))
	victim := filepath.Join(dir, "victim")
	os.WriteFile(victim, []byte("keep"), 0644)
	s := &Session{cfg: Config{Version: "9.9.9", Home: "/opt/g"}, mode: mStartup, startAt: time.Now()}
	s.up.can = true
	s.upMark()
	if d := time.Until(s.nextDeadline()); d > markEvery {
		t.Errorf("다음 시각이 너무 늦음: %v", d)
	}
	old := time.Now().Add(-240 * time.Hour)
	for name, prep := range map[string]func(){
		"지워짐": func() { os.Remove(mk) },
		"오래됨": func() { os.Chtimes(mk, old, old) },
		"링크":  func() { os.Remove(mk); os.Symlink(victim, mk) },
	} {
		prep()
		before, _ := os.Lstat(mk)
		s.onTimer() // 아직 때가 아님
		if after, _ := os.Lstat(mk); (before == nil) != (after == nil) || before != nil && !os.SameFile(before, after) {
			t.Errorf("%s: 때가 아닌데 다시 씀", name)
		}
		s.up.markAt = time.Now().Add(-time.Second)
		s.onTimer()
		fi, err := os.Lstat(mk)
		if err != nil || fi.Mode() != 0600 || time.Since(fi.ModTime()) > time.Minute {
			t.Fatalf("%s: %v %v", name, fi, err)
		}
		if b, _ := os.ReadFile(mk); !strings.Contains(string(b), "version=9.9.9\n") || !strings.Contains(string(b), "caps=upgrade,save,find\n") {
			t.Errorf("%s: %q", name, b)
		}
		if !s.up.markAt.After(time.Now()) {
			t.Errorf("%s: 다음 시각을 정하지 않음", name)
		}
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("링크를 따라가 씀: %q", b)
	}
}
