package main

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// 같은 scp 방식 서버라도 요청 버전과 CUDA 가 다르면 서버마다 자기 .run 과 자기 DCGM rpm 만 받아야 한다.
func TestMixedVersionsParallel(t *testing.T) {
	repo := t.TempDir()
	for _, major := range []int{12, 13} {
		for _, p := range dcgmPackages(major) {
			if err := os.WriteFile(filepath.Join(repo, p+"-4.2.3-1.x86_64.rpm"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	vers := []string{"550.54.14", "570.172.08", "580.65.06"}
	cuda := map[string]string{vers[0]: "12.4", vers[1]: "12.8", vers[2]: "13.0"}
	var ts []*Target
	want := map[string]string{}
	for i := 0; i < 60; i++ {
		v := vers[i%3]
		st := okStatus()
		st.BaseURLs = []string{"file://" + filepath.ToSlash(repo)}
		h := fmt.Sprintf("gpu%02d", i)
		want[h] = v
		ts = append(ts, &Target{Entry: Entry{h, v}, Status: st, Method: methodScp})
	}

	var mu sync.Mutex
	copied, ran, inst := map[string][]string{}, map[string][]string{}, map[string][]string{}
	r, c, s := remoteRun, copyFile, screen
	t.Cleanup(func() { remoteRun, copyFile, screen = r, c, s })
	screen = &bytes.Buffer{}
	copyFile = func(cfg *Config, local, host, dir string, timeout time.Duration) error {
		time.Sleep(time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		copied[host] = append(copied[host], filepath.Base(local))
		return nil
	}
	remoteRun = func(cfg *Config, host, script string, timeout time.Duration) (string, int, error) {
		mu.Lock()
		defer mu.Unlock()
		v := want[host]
		switch {
		case strings.HasPrefix(script, installCmd):
			ran[host] = append(ran[host], script)
		case script == verifyScript:
			return "GI_DRIVER=" + v + "\nGI_CUDA=" + cuda[v], 0, nil
		case script == dcgmStartScript:
			return goodDcgm(cudaMajor(cuda[v])), 0, nil
		case strings.Contains(script, "dnf localinstall"):
			inst[host] = append(inst[host], script)
		}
		return "", 0, nil
	}
	cfg := &Config{AutofsPath: "/auto", Parallel: 60}
	RunParallel(ts, cfg.Parallel, func(tg *Target) { installHost(cfg, tg) })

	for _, tg := range ts {
		run := runPrefix + tg.Version + runSuffix
		major := cudaMajor(cuda[tg.Version])
		files := []string{run}
		for _, p := range dcgmPackages(major) {
			files = append(files, p+"-4.2.3-1.x86_64.rpm")
		}
		if tg.Fail != "" || tg.NewDriver != tg.Version || strings.Join(copied[tg.Host], " ") != strings.Join(files, " ") {
			t.Errorf("%s(%s): fail=%q 받은 파일=%q", tg.Host, tg.Version, tg.Fail, copied[tg.Host])
		}
		if cmd := installCmd + shQuote(path.Join(remoteTmp, run)) + " -s"; len(ran[tg.Host]) != 1 || ran[tg.Host][0] != cmd {
			t.Errorf("%s: 실행=%q", tg.Host, ran[tg.Host])
		}
		in := strings.Join(inst[tg.Host], "")
		_, pkgs, _ := strings.Cut(in, "dnf localinstall") // 앞부분에는 지울 반대 CUDA 패키지 이름이 있다
		if len(inst[tg.Host]) != 1 || !strings.Contains(pkgs, fmt.Sprintf("-cuda%d-", major)) ||
			strings.Contains(pkgs, fmt.Sprintf("-cuda%d-", 25-major)) {
			t.Errorf("%s: DCGM 설치=%q", tg.Host, pkgs)
		}
	}
}
