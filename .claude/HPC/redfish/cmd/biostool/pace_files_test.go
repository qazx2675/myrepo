package main

import (
	"bytes"
	"strings"
	"testing"
)

func setOpenFiles(t *testing.T, n int) {
	old := openFiles
	openFiles = func() int { return n }
	t.Cleanup(func() { openFiles = old })
}

func TestFileCap(t *testing.T) {
	for _, c := range []struct{ limit, per, want int }{{0, 1, 1 << 30}, {32, 1, 1}, {256, 1, 216}, {256, 2, 108}, {1024, 1, 984}, {1024, 2, 492}, {4096, 2, 2028}} {
		if got := fileCap(c.limit, c.per); got != c.want {
			t.Errorf("한도 %d, 서버당 %d: %d, 기대 %d", c.limit, c.per, got, c.want)
		}
	}
	if fileCap(1024, 2) < paceMax {
		t.Error("1024 면 실행 중 상한 300 까지 막지 않아야 함")
	}
}

// 한도가 낮으면 그만큼만 올라가고 까닭·방법이 한 번 나온다. 내리는 것은 그대로 된다.
func TestPaceFileLimitKeys(t *testing.T) {
	resetPace(t)
	setOpenFiles(t, 100)
	p := newPoolPer(20, 500, 1)
	defer p.done()
	pace.keys = true
	if s := paceText(); !strings.Contains(s, "+/-") || takeFileNote(true) != "" {
		t.Fatal("막히지 않았는데 안내가 나옴: " + s)
	} else if !strings.Contains(s, "동시 20/최대 60") {
		t.Error("최대 수가 늘 보여야 함: " + s)
	}
	paceKeys("200\r")
	if p.limit != 60 {
		t.Fatalf("동시 %d, 기대 60", p.limit)
	}
	if s := paceText(); !strings.Contains(s, "동시 60/최대 60 (열린 파일 수 한도 100)") {
		t.Error(s)
	}
	g := takeFileNote(true)
	for _, w := range []string{"60까지만", "가 100입니다", "동시 200에는 240 이상", "/etc/security/limits.conf", "hard nofile 4096", "확인: "} {
		if !strings.Contains(g, w) {
			t.Errorf("안내에 %q 없음:\n%s", w, g)
		}
	}
	for _, l := range strings.Split(g, "\n") {
		if tuiStrWidth(l) > 79 {
			t.Errorf("80칸을 넘음(%d): %s", tuiStrWidth(l), l)
		}
	}
	paceKeys("+")
	if p.limit != 60 || takeFileNote(true) != "" {
		t.Error("다시 눌러도 60, 안내는 한 번")
	}
	paceKeys("-")
	if s := paceText(); p.limit != 50 || !strings.Contains(s, "+/-") {
		t.Errorf("내리기: %d %s", p.limit, s)
	}
	paceKeys("+")
	if p.limit != 60 || !strings.Contains(paceText(), "+/-") {
		t.Errorf("한도와 같은 수는 막힌 것이 아님: %d %s", p.limit, paceText())
	}
}

// 처음부터 크게 시작하면 낮춰서 시작한다. 대상이 한도보다 적거나 한도가 넉넉하면 그대로다.
func TestPaceFileLimitStart(t *testing.T) {
	for _, c := range []struct{ limit, workers, n, want int }{{100, 200, 500, 60}, {100, 200, 60, 60}, {4096, 500, 5000, 500}, {0, 500, 5000, 500}} {
		resetPace(t)
		setOpenFiles(t, c.limit)
		p := newPoolPer(c.workers, c.n, 1)
		if p.limit != c.want || (pace.note != nil) != (c.want < c.workers && c.n > c.want) {
			t.Errorf("%+v → %d, 안내 %v", c, p.limit, pace.note)
		}
		p.done()
	}
	resetPace(t)
	setOpenFiles(t, 100)
	p := newPoolPer(200, 500, 1)
	defer p.done()
	if s := fileNoteBrief(); !strings.Contains(s, "200 에서 60") || strings.Contains(s, "\n") {
		t.Error(s)
	}
	if s := strings.Join(fileGuide(), "\n"); !strings.Contains(s, "200에서 60(으)로 낮췄습니다") {
		t.Error(s)
	}
	var b bytes.Buffer // 진행 줄이 그려져 있으면 지우고 그 위에 찍은 뒤 다시 그린다
	pg := newProgress(&b, true, 0)
	pg.Stage(1, "덤프", 5)
	if s := b.String(); !strings.HasPrefix(s, "[안내] ") || !strings.HasSuffix(s, "\x1b[K") || strings.Count(s, "[덤프]") != 1 {
		t.Errorf("%q", s)
	}
}

// csh 를 쓰면 csh 의 명령으로 알려 준다.
func TestFileGuideShell(t *testing.T) {
	n := &fileNote{want: 300, cap: 216, limit: 256, need: 5000}
	t.Setenv("SHELL", "/bin/tcsh")
	if s := strings.Join(n.guide(), "\n"); !strings.Contains(s, "확인: limit -h descriptors") || strings.Contains(s, "ulimit -Hn") || !strings.Contains(s, "nofile 8192") {
		t.Error(s)
	}
	t.Setenv("SHELL", "/bin/bash")
	if s := strings.Join(n.guide(), "\n"); !strings.Contains(s, "확인: ulimit -Hn") {
		t.Error(s)
	}
}

// 늘 100 으로 시작한다: bios.conf 에 더 크게 적어도 100, 낮게 적으면 그 수, -j 는 적은 수(300 까지).
func TestStartWorkers(t *testing.T) {
	for in, want := range map[string]int{"": 100, "concurrency=100\n": 100, "concurrency=300\n": 100, "concurrency=30\n": 30} {
		c, err := parseConf("user=u\n"+in, "bios.conf")
		if err != nil || c.Concurrency != want {
			t.Errorf("%q → %d (%v), 기대 %d", in, c.Concurrency, err, want)
		}
		if s := c.concText(); (in == "concurrency=300\n") != strings.Contains(s, "bios.conf 는 300") {
			t.Error(s)
		}
	}
}
