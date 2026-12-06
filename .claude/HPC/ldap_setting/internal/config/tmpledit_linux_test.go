package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// 공통 양식 저장도 설정 저장과 같은 잠금을 쓰므로, 동시에 서로 다른 파일의 양식을 저장해도 서로의 변경이 사라지지 않습니다.
func TestSaveCommonTemplateConcurrent(t *testing.T) {
	_, p, err := loadText(t, tplBase())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	paths := []string{"/etc/ntp.conf", "/etc/chrony.conf"}
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, e := SaveCommonTemplate(p, paths[i%2], fmt.Sprintf("server {ntp1} # %d\n", i), editNow)
			errs <- e
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	nc, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if _, ok := nc.CommonTemplate(path); !ok {
			t.Errorf("%s 의 양식이 사라졌습니다(동시 저장이 서로 덮어씀)", path)
		}
	}
	got, _ := os.ReadFile(p)
	if n := strings.Count(string(got), "@template "); n != 2 {
		t.Errorf("블록 수 %d\n%s", n, got)
	}
	baks, _ := filepath.Glob(p + ".bak.*")
	if len(baks) != 8 {
		t.Errorf("백업 %d개(8개여야 함, 같은 초에도 겹치지 않음)", len(baks))
	}
	for _, f := range append(baks, p) {
		if st, _ := os.Stat(f); st.Mode().Perm() != 0o640 {
			t.Errorf("%s 권한 %v", f, st.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+".lock")); err != nil {
		t.Errorf("저장 잠금 파일을 써야 합니다: %v", err)
	}
	if tmps, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".*.tmp.*")); len(tmps) != 0 {
		t.Errorf("임시 파일이 남았습니다: %v", tmps)
	}
}

// 설정 파일이 링크여도 링크가 가리키는 실제 파일이 바뀌고 링크는 그대로입니다.
func TestSaveCommonTemplateSymlink(t *testing.T) {
	_, p, err := loadText(t, tplBase())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link.conf")
	if err := os.Symlink(p, link); err != nil {
		t.Skip(err)
	}
	if _, err := SaveCommonTemplate(link, "/etc/ntp.conf", "server {ntp1}\n", editNow); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("링크가 일반 파일로 바뀌었습니다")
	}
	if got, _ := os.ReadFile(p); !strings.Contains(string(got), "@template /etc/ntp.conf\nserver {ntp1}\n@end") {
		t.Errorf("실제 파일이 바뀌지 않았습니다\n%s", got)
	}
}
