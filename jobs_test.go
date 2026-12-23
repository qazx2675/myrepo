package main

import (
	"fmt"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func linesOf(text string) []listLine {
	var out []listLine
	for i, l := range strings.Split(text, "\n") {
		if t, ok := listLineText(l); ok {
			out = append(out, listLine{no: i + 1, text: t})
		}
	}
	return out
}

func TestColumnFields(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"svrA A.txt /root", []string{"svrA", "A.txt", "/root"}},
		{"svrA\tA.txt\t/root", []string{"svrA", "A.txt", "/root"}},
		{"svrB, X, /tmp", []string{"svrB", "X", "/tmp"}},
		{"svrB,X,/tmp", []string{"svrB", "X", "/tmp"}},
		{"svrB , X , /tmp", []string{"svrB", "X", "/tmp"}},
		{"svr[1,3-4],db1 X /tmp", []string{"svr[1,3-4],db1", "X", "/tmp"}},
		{"svr1 svr2 svr3", []string{"svr1", "svr2", "svr3"}},
		{"svr[01-03],db[1-2]", []string{"svr[01-03],db[1-2]"}},
		{"svr1 a,b.txt /tmp", []string{"svr1", "a,b.txt", "/tmp"}},
	}
	for _, c := range cases {
		if got := columnFields(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("columnFields(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestHasJobLine(t *testing.T) {
	for in, want := range map[string]bool{
		"svrA A.txt /root":            true,
		"svrA A.txt ~/conf":           true,
		"svrA A.txt ~":                true,
		"svrA A.txt backup/":          true,
		"svr1 svr2 svr3":              false,
		"svr1,svr2,svr3":              false,
		"svr[01-10]":                  false,
		"svr1\nsvr2\nsvrA A.txt /opt": true,
	} {
		if got := hasJobLine(linesOf(in)); got != want {
			t.Errorf("hasJobLine(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestParseJobLinesExpandsAndDedupes(t *testing.T) {
	dir := t.TempDir()
	a := writeTempFile(t, dir, "A.txt", []byte("aaa"))
	b := writeTempFile(t, dir, "B.txt", []byte("bb"))
	jobs, probs := parseJobLines(linesOf(fmt.Sprintf(
		"# 주석\nsvrA %s /root\nsvr[01-03],db1 %s /tmp\n\nsvrA %s /root\nsvrA %s /opt/b.conf", a, b, a, b)), jobOptions{})
	if len(probs) != 0 {
		t.Fatalf("문제 없는 목록인데 오류: %+v", probs)
	}
	var got []string
	for _, j := range jobs {
		got = append(got, fmt.Sprintf("%d:%s:%s:%s", j.line, j.host, filepath.Base(j.src), j.dest))
	}
	want := []string{"2:svrA:A.txt:/root", "3:svr01:B.txt:/tmp", "3:svr02:B.txt:/tmp", "3:svr03:B.txt:/tmp", "3:db1:B.txt:/tmp", "6:svrA:B.txt:/opt/b.conf"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("jobs = %q\nwant %q", got, want)
	}
	if jobs[1].manifest != jobs[5].manifest {
		t.Errorf("같은 원본인데 매니페스트를 다시 만듦")
	}
}

func TestParseJobLinesReportsEveryBadLine(t *testing.T) {
	dir := t.TempDir()
	a := writeTempFile(t, dir, "A.txt", []byte("aaa"))
	empty := writeTempFile(t, dir, "empty", nil)
	_, probs := parseJobLines(linesOf(strings.Join([]string{
		"svrA " + a + " /root",
		"svrB " + a,
		"svrC " + dir + "/none.txt /tmp",
		"svrD " + a + " /tmp extra",
		"svrE " + a + " tmp",
		"svrF " + dir + " /tmp",
		"svrG " + empty + " /tmp",
		"svrH",
	}, "\n")), jobOptions{})
	var nos []int
	for _, p := range probs {
		nos = append(nos, p.line)
	}
	if want := []int{2, 3, 4, 5, 6, 7, 8}; !reflect.DeepEqual(nos, want) {
		t.Fatalf("오류 줄 = %v, want %v (%+v)", nos, want, probs)
	}
	for i, want := range []string{"2칸", "파일이 없습니다", "4칸", "/tmp", "-r", "-allow-empty", "1칸"} {
		if !strings.Contains(probs[i].reason, want) {
			t.Errorf("%d번째 줄 안내에 %q 없음: %s", probs[i].line, want, probs[i].reason)
		}
	}
}

// 같은 서버의 같은 자리에 서로 다른 파일 두 개가 가면 하나가 사라지므로 보내기 전에 막아야 한다.
func TestParseJobLinesCollision(t *testing.T) {
	dir := t.TempDir()
	a := writeTempFile(t, dir, "x/app.conf", []byte("1"))
	b := writeTempFile(t, dir, "y/app.conf", []byte("2"))
	c := writeTempFile(t, dir, "z/other", []byte("3"))
	for name, tc := range map[string]struct {
		text string
		bad  bool
	}{
		"같은 이름 같은 경로": {"s " + a + " /opt\ns " + b + " /opt/", true},
		"폴더와 전체 경로":   {"s " + a + " /opt\ns " + c + " /opt/app.conf", true},
		"다른 서버":       {"s1 " + a + " /opt\ns2 " + b + " /opt", false},
		"같은 경로 다른 이름": {"s " + a + " /opt\ns " + c + " /opt", false},
		"같은 이름 다른 경로": {"s " + a + " /opt\ns " + b + " /srv", false},
	} {
		_, probs := parseJobLines(linesOf(tc.text), jobOptions{})
		if (len(probs) > 0) != tc.bad {
			t.Errorf("%s: 문제 = %+v, want 문제 있음=%v", name, probs, tc.bad)
		}
	}
}

// 한 서버의 같은 경로로 파일이 여러 개 가면 그 경로는 폴더여야 한다(아니면 서로 덮어씀).
func TestParseJobLinesSharedDestIsDirectory(t *testing.T) {
	dir := t.TempDir()
	a := writeTempFile(t, dir, "a", []byte("1"))
	b := writeTempFile(t, dir, "b", []byte("2"))
	jobs, _ := parseJobLines(linesOf("s1 "+a+" /opt/x\ns1 "+b+" /opt/x\ns2 "+a+" /opt/x"), jobOptions{})
	if got := []string{jobs[0].dest, jobs[1].dest, jobs[2].dest}; !reflect.DeepEqual(got, []string{"/opt/x/", "/opt/x/", "/opt/x"}) {
		t.Errorf("dest = %q", got)
	}
	if jobs[0].origDest != "/opt/x" {
		t.Errorf("origDest = %q", jobs[0].origDest)
	}
}

func TestHorizontalLinesAndRewrite(t *testing.T) {
	for in, want := range map[string]int{
		"svr1 svr2 svr3":               1,
		"svr1, svr2, svr3\nsvr4":       1,
		"svr1\nsvr2":                   0,
		"svr[01-10],db[1-2]":           0, // gossh -b 요약 그대로는 묻지 않는다
		"svr[1, 3] ":                   0,
		"svr1 svr2\nsvr[1-3] svr[7-9]": 2,
	} {
		if got := horizontalLines(linesOf(in)); len(got) != want {
			t.Errorf("horizontalLines(%q) = %d줄, want %d", in, len(got), want)
		}
	}

	dir := t.TempDir()
	orig := "# 웹 서버\r\nsvr1 svr2, svr[03-05]\r\n\r\ndb1\r\n"
	p := writeTempFile(t, dir, "hosts", []byte(orig))
	os.Chmod(p, 0640)
	writeTempFile(t, dir, "hosts.bak", []byte("예전 백업"))
	before, _ := loadHostsFile(p)
	bak, err := rewriteVertical(p)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if want := "# 웹 서버\nsvr1\nsvr2\nsvr[03-05]\n\ndb1\n"; string(got) != want {
		t.Errorf("정렬 결과 = %q, want %q", got, want)
	}
	if b, _ := os.ReadFile(bak); string(b) != orig {
		t.Errorf("백업(%s) = %q", bak, b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "hosts.bak")); string(b) != "예전 백업" {
		t.Errorf("예전 백업을 덮어씀: %q", b)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0640 {
		t.Errorf("권한이 바뀜: %v", fi.Mode())
	}
	if after, _ := loadHostsFile(p); !reflect.DeepEqual(before, after) {
		t.Errorf("정렬 뒤 대상이 달라짐: %v -> %v", before, after)
	}
}

func TestJobPlanText(t *testing.T) {
	dir := t.TempDir()
	a := writeTempFile(t, dir, "A.txt", []byte("aaa"))
	b := writeTempFile(t, dir, "run.sh", []byte("bb"))
	jobs, probs := parseJobLines(linesOf(strings.Join([]string{
		"서버A " + a + " /root",
		"svr01 " + b + " /tmp",
		"svr02 " + b + " /tmp",
		"svr[01-02] " + a + " /etc/app.conf",
	}, "\n")), jobOptions{})
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	text := jobPlanText("jobs.txt", jobs)
	if !strings.Contains(text, "서버 3대") || !strings.Contains(text, "파일 5건") {
		t.Errorf("합계가 없음:\n%s", text)
	}
	if n := strings.Count(text, "svr[01-02]"); n != 1 {
		t.Errorf("같은 파일들을 받는 서버는 한 번만 묶어 보여야 함(%d번):\n%s", n, text)
	}
	// 모든 줄의 화살표가 같은 칸에 있어야 한다.
	cols := map[int]bool{}
	for _, l := range strings.Split(text, "\n") {
		if i := strings.Index(l, "->"); i >= 0 {
			cols[displayWidth(l[:i])] = true
		}
	}
	if len(cols) != 1 {
		t.Errorf("화살표 위치가 줄마다 다름 %v:\n%s", cols, text)
	}
}

func TestCompressHostsKeepsWidths(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a1 a02 a3", "a[1,3],a02"},
		{"svr01 svr1", "svr01,svr1"},
		{"svr08 svr09 svr10", "svr[08-10]"},
		{"svr8 svr9 svr10", "svr[8-10]"},
		{"n098 n099 n100", "n[098-100]"},
		{"h1r01 h1r02 h01r01 h01r02", "h1r[01-02],h01r[01-02]"},
	} {
		if got := strings.Join(compressHosts(strings.Fields(c.in)), ","); got != c.want {
			t.Errorf("compressHosts(%s) = %s, want %s", c.in, got, c.want)
		}
	}
	// 무작위 이름을 요약했다가 다시 펼치면 원래 목록과 같아야 한다.
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 3000; i++ {
		set := map[string]bool{}
		for k := rng.Intn(12) + 1; k > 0; k-- {
			h := []string{"a", "svr", "n0x", "10.0.0."}[rng.Intn(4)]
			h += fmt.Sprintf("%0*d", rng.Intn(4), rng.Intn(120))
			if rng.Intn(3) == 0 {
				h += "ev" + fmt.Sprintf("%0*d", rng.Intn(3), rng.Intn(5))
			}
			set[h] = true
		}
		var in []string
		for h := range set {
			in = append(in, h)
		}
		sort.Strings(in)
		sum := strings.Join(compressHosts(in), ",")
		var out []string
		for _, tok := range splitHostTokens(sum, ",") {
			out = append(out, expandHostLine(tok)...)
		}
		sort.Strings(out)
		if !reflect.DeepEqual(in, out) {
			t.Fatalf("요약 왕복 불일치\n 입력 %v\n 요약 %s\n 펼침 %v", in, sum, out)
		}
	}
}

func TestJobModeEndToEnd(t *testing.T) {
	privPEM, signer := generateTestKeyPair(t)
	tmp := t.TempDir()
	key := writeTempFile(t, tmp, "id_ed25519", privPEM)
	a := writeTempFile(t, tmp, "A.txt", []byte("for A"))
	x := writeTempFile(t, tmp, "X", []byte("for B"))
	n1 := startMockNode(t, signer.PublicKey(), "")
	n2 := startMockNode(t, signer.PublicKey(), "")
	for _, n := range []*mockNode{n1, n2} {
		os.MkdirAll(n.mapPath("/root"), 0755)
		os.MkdirAll(n.mapPath("/tmp"), 0755)
	}
	list := writeTempFile(t, tmp, "jobs", []byte(fmt.Sprintf("%s %s /root\n%s %s /tmp\n%s %s /tmp/renamed\n", n1.addr, a, n2.addr, x, n1.addr, x)))

	var code int
	out := captureOutput(func() { code = runCLI([]string{"goscp", "-i", key, "-w", list}) })
	if code != 0 {
		t.Fatalf("exit=%d\n%s", code, out)
	}
	for _, c := range []struct {
		n       *mockNode
		p, want string
	}{{n1, "/root/A.txt", "for A"}, {n2, "/tmp/X", "for B"}, {n1, "/tmp/renamed", "for B"}} {
		if got, _ := os.ReadFile(c.n.mapPath(c.p)); string(got) != c.want {
			t.Errorf("%s = %q, want %q", c.p, got, c.want)
		}
	}
	for _, c := range []struct {
		n *mockNode
		p string
	}{{n1, "/tmp/X"}, {n2, "/root/A.txt"}} {
		if _, err := os.Stat(c.n.mapPath(c.p)); err == nil {
			t.Errorf("%s 는 가면 안 되는 서버에 갔음", c.p)
		}
	}
	if plan, first := strings.Index(out, "서버 2대"), strings.Index(out, "완료 ->"); plan < 0 || first < 0 || plan > first {
		t.Errorf("미리보기가 전송보다 먼저 나와야 함:\n%s", out)
	}
}

func TestJobModeBadLineSendsNothing(t *testing.T) {
	privPEM, signer := generateTestKeyPair(t)
	tmp := t.TempDir()
	key := writeTempFile(t, tmp, "id_ed25519", privPEM)
	a := writeTempFile(t, tmp, "A.txt", []byte("for A"))
	n := startMockNode(t, signer.PublicKey(), "")
	os.MkdirAll(n.mapPath("/root"), 0755)
	list := writeTempFile(t, tmp, "jobs", []byte(n.addr+" "+a+" /root\n"+n.addr+" "+tmp+"/none /root\n"))
	var code int
	out := captureOutput(func() { code = runCLI([]string{"goscp", "-i", key, "-w", list}) })
	if code != 1 || !strings.Contains(out, "2번째 줄") {
		t.Errorf("exit=%d\n%s", code, out)
	}
	if _, err := os.Stat(n.mapPath("/root/A.txt")); err == nil {
		t.Errorf("틀린 줄이 있는데 일부가 전송됨")
	}

	// 세 칸 목록에 파일·경로 인자를 또 주면 어느 쪽인지 알 수 없으므로 보내지 않는다.
	good := writeTempFile(t, tmp, "good", []byte(n.addr+" "+a+" /root\n"))
	out = captureOutput(func() { code = runCLI([]string{"goscp", "-i", key, "-w", good, a, "/tmp"}) })
	if code != 1 || len(n.authHits) != 0 {
		t.Errorf("exit=%d 접속=%v\n%s", code, n.authHits, out)
	}
}

// 실패 목록은 세 칸 그대로 남아 다시 -w 로 쓸 수 있어야 하고, 접속이 안 되는 서버의 나머지 파일도 빠지면 안 된다.
func TestJobModeResultFilesAreRerunnable(t *testing.T) {
	privPEM, signer := generateTestKeyPair(t)
	tmp := t.TempDir()
	key := writeTempFile(t, tmp, "id_ed25519", privPEM)
	a := writeTempFile(t, tmp, "A.txt", []byte("for A"))
	x := writeTempFile(t, tmp, "X", []byte("for B"))
	n := startMockNode(t, signer.PublicKey(), "")
	os.MkdirAll(n.mapPath("/tmp"), 0755)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()
	list := writeTempFile(t, tmp, "jobs", []byte(strings.Join([]string{
		n.addr + " " + a + " /tmp",
		n.addr + " " + x + " /no/such/dir",
		closed + " " + a + " /tmp",
		closed + " " + x + " /tmp",
	}, "\n")))
	var code int
	out := captureOutput(func() { code = runCLI([]string{"goscp", "-script", "-i", key, "-w", list}) })
	if code != 1 {
		t.Fatalf("exit=%d\n%s", code, out)
	}
	if got, _ := os.ReadFile(list + sufResFail); string(got) != n.addr+"  "+x+"  /no/such/dir\n" {
		t.Errorf("_res_fail = %q", got)
	}
	if got, _ := os.ReadFile(list + sufResRefused); string(got) != closed+"  "+a+"  /tmp\n"+closed+"  "+x+"  /tmp\n" {
		t.Errorf("_res_refsed = %q", got)
	}
	if jobs, probs := parseJobLines(linesOf(closed+"  "+a+"  /tmp"), jobOptions{}); len(jobs) != 1 || len(probs) != 0 {
		t.Errorf("결과 파일을 다시 읽지 못함: %v %v", jobs, probs)
	}
}

func TestCriticalPathIsNotBlocked(t *testing.T) {
	privPEM, signer := generateTestKeyPair(t)
	tmp := t.TempDir()
	key := writeTempFile(t, tmp, "id_ed25519", privPEM)
	src := writeTempFile(t, tmp, "passwd.new", []byte("root:x:0:0\n"))
	n := startMockNode(t, signer.PublicKey(), "")
	os.MkdirAll(n.mapPath("/etc"), 0755)
	hosts := writeTempFile(t, tmp, "hosts", []byte(n.addr+"\n"))
	if code := runCLI([]string{"goscp", "-script", "-i", key, "-w", hosts, src, "/etc/passwd"}); code != 0 {
		t.Errorf("병렬 모드 exit=%d", code)
	}
	if code := runCLI([]string{"goscp", "-script", "-i", key, "-P", n.port, src, "127.0.0.1:/etc/shadow"}); code != 0 {
		t.Errorf("단일 모드 exit=%d", code)
	}
	for _, p := range []string{"/etc/passwd", "/etc/shadow"} {
		if got, _ := os.ReadFile(n.mapPath(p)); string(got) != "root:x:0:0\n" {
			t.Errorf("%s = %q", p, got)
		}
	}
}

func TestOfferVerticalAnswers(t *testing.T) {
	dir := t.TempDir()
	for ans, want := range map[string]string{"y": "a1\nb1\n", "n": "a1 b1\n", "": "a1 b1\n"} {
		p := writeTempFile(t, dir, "h"+ans, []byte("a1 b1\n"))
		lines, _ := readListLines(p)
		captureOutput(func() { offerVertical(p, lines, func(string) string { return ans }) })
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("답 %q: 파일 = %q, want %q", ans, got, want)
		}
	}
	p := writeTempFile(t, dir, "sum", []byte("svr[01-10],db1\n"))
	lines, _ := readListLines(p)
	offerVertical(p, lines, func(string) string { t.Error("gossh -b 요약인데 물어봄"); return "" })
}

// 서로 다른 파일이 많아도 메모리에 올리는 합계는 64MB 를 넘지 않아야 한다.
func TestJobMemoryBudget(t *testing.T) {
	dir := t.TempDir()
	var list []string
	for i := 0; i < 3; i++ {
		p := writeTempFile(t, dir, fmt.Sprintf("big%d", i), make([]byte, 30<<20))
		list = append(list, fmt.Sprintf("s%d %s /tmp", i, p))
	}
	jobs, probs := parseJobLines(linesOf(strings.Join(list, "\n")), jobOptions{})
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	if got := []bool{jobs[0].manifest.inMemory, jobs[1].manifest.inMemory, jobs[2].manifest.inMemory}; !reflect.DeepEqual(got, []bool{true, true, false}) {
		t.Errorf("inMemory = %v", got)
	}
}

func TestBatchTrackerMixedSizes(t *testing.T) {
	pt := newBatchTracker([]sendJob{{manifest: &sourceManifest{totalBytes: 100}, listed: true}, {manifest: &sourceManifest{totalBytes: 1000}, listed: true}})
	pt.addBytes(0, 100)
	pt.markDone(0)
	pt.addBytes(1, 500)
	if pct, _, _, total, _, _ := pt.snapshot(); pct != 75 || total != 1100 {
		t.Errorf("pct=%d total=%d", pct, total)
	}
	if l := pt.formatLine(); !strings.Contains(l, "1/2건") {
		t.Errorf("진행률 = %q", l)
	}
}
