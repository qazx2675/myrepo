package shell

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestMnKeyFor(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	logs := filepath.Join(d, "real-logs")
	os.MkdirAll(app, 0755)
	os.MkdirAll(logs, 0755)
	os.Symlink(logs, filepath.Join(d, "logs"))
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "work"), 0755)
	t.Setenv("HOME", home)
	conf := filepath.Join(d, "dir.conf")
	os.WriteFile(conf, []byte("# 주석 "+app+"\n[운영/앱]\n"+app+"/ | 앱 폴더\n  "+logs+" 들여쓴 설명\n"+
		filepath.Join(d, "logs")+" | 링크\n~/work | 홈 작업\n일반 작업 | 경로 아님\n"), 0644)
	for _, c := range []struct{ dir, want string }{
		{app, app + "/"},                 // 같은 글자 (끝 / 차이)
		{logs, filepath.Join(d, "logs")}, // 링크 따라 같은 폴더
		{filepath.Join(home, "work"), "~/work"},
		{d, ""}, // dir.conf 에 없음
		{filepath.Join(d, "nope"), ""},
	} {
		if got := mnKeyFor(conf, c.dir); got != c.want {
			t.Errorf("mnKeyFor(%s) = %q, want %q", c.dir, got, c.want)
		}
	}
	if got := mnKeyFor(filepath.Join(d, "none.conf"), app); got != "" {
		t.Errorf("없는 dir.conf: %q", got)
	}
}

func TestAppendMnStat(t *testing.T) {
	d := t.TempDir()
	// 없으면 만들지 않음
	p := filepath.Join(d, "mn_stats.log")
	appendMnStat(p, "/a")
	if _, err := os.Stat(p); err == nil {
		t.Fatal("없는 파일을 만들었음")
	}
	// 있으면 toolhub 형식으로 한 줄
	os.WriteFile(p, []byte("2026-01-01T00:00\t/old\n"), 0666)
	appendMnStat(p, "/a\tb")
	b, _ := os.ReadFile(p)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[1], "\t/a b") || len(strings.SplitN(lines[1], "\t", 2)[0]) != 16 {
		t.Fatalf("형식이 다름: %q", b)
	}
	// 폴더·링크·읽는 쪽 없는 FIFO 는 건너뛰고 바로 돌아옴
	os.Mkdir(filepath.Join(d, "dir"), 0755)
	appendMnStat(filepath.Join(d, "dir"), "/a")
	os.Symlink(p, filepath.Join(d, "link"))
	appendMnStat(filepath.Join(d, "link"), "/via-link")
	if b2, _ := os.ReadFile(p); string(b2) != string(b) {
		t.Errorf("링크를 따라가 기록함: %q", b2)
	}
	fifo := filepath.Join(d, "fifo")
	if err := syscall.Mkfifo(fifo, 0666); err == nil {
		done := make(chan bool)
		go func() { appendMnStat(fifo, "/a"); done <- true }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("FIFO 에서 멈춤")
		}
	}
}

// 기록이 느려도(NFS 지연) recordMnMove 는 바로 돌아오고, 앞 기록이 끝나기 전 것은 건너뛴다
func TestRecordMnMoveSlow(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "etc"), 0755)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(home, "etc", "dir.conf"), []byte(dir+" | 시험\n"), 0644)
	stats := filepath.Join(home, "etc", "mn_stats.log")
	os.WriteFile(stats, nil, 0666)
	t.Setenv("MN_CONF", "")
	t.Setenv("MN_STATS", "")
	t.Setenv("GOSH_MN_STATS", "")
	var opens atomic.Int32
	old := mnStatOpen
	mnStatOpen = func(p string) (*os.File, error) {
		opens.Add(1)
		time.Sleep(700 * time.Millisecond)
		return old(p)
	}
	defer func() { mnStatOpen = old }()
	s := &Session{cfg: Config{Home: home}}
	start := time.Now()
	for i := 0; i < 5; i++ {
		s.recordMnMove(dir)
	}
	if el := time.Since(start); el > 100*time.Millisecond {
		t.Fatalf("기록을 기다림: %v", el)
	}
	deadline := time.Now().Add(3 * time.Second)
	for mnStatBusy.Load() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := opens.Load(); n != 1 {
		t.Errorf("앞 기록 중엔 건너뛰어야 함: 연 횟수 %d", n)
	}
	b, _ := os.ReadFile(stats)
	if strings.Count(string(b), "\t"+dir+"\n") != 1 {
		t.Errorf("기록 한 줄이 없음: %q", b)
	}
	// 끄기
	t.Setenv("GOSH_MN_STATS", "off")
	s.recordMnMove(dir)
	time.Sleep(50 * time.Millisecond)
	if n := opens.Load(); n != 1 {
		t.Errorf("GOSH_MN_STATS off 인데 기록함")
	}
}
