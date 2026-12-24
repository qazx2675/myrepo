package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const rrHead = "hostname\tip\tvendor\tmodel\taccount\tresult\tdetail\n"

func rrTable(t *testing.T, lines ...string) *table {
	t.Helper()
	tb, err := parse(strings.NewReader(rrHead + strings.Join(lines, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

// rrIP 는 시험용 서버마다 다른 IP 입니다 (처음 부른 순서).
var rrIPs = map[string]string{}

func rrIP(host string) string {
	if rrIPs[host] == "" {
		rrIPs[host] = fmt.Sprintf("10.0.%d.%d", len(rrIPs)/200, len(rrIPs)%200+1)
	}
	return rrIPs[host]
}

func rrLine(host, acct, result string) string {
	return host + "\t" + rrIP(host) + "\tv\tm\t" + acct + "\t" + result + "\t-"
}

// rrJob 은 script(회차, 대상) 가 돌려준 내용을 결과 파일로 쓰는 가짜 실행기입니다 ("" 이면 파일 없음).
func rrJob(t *testing.T, tb *table, script func(int, []string) string) (*rerunJob, *[][]string) {
	d := t.TempDir()
	var calls [][]string
	j := &rerunJob{t: tb, dir: d, dirs: []string{d, d}, out: io.Discard, interrupted: func() bool { return false }}
	j.run = func(f string) error {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var hosts []string // 줄은 "관리IP hostname"
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			f := strings.Fields(l)
			hosts = append(hosts, f[len(f)-1])
		}
		calls = append(calls, hosts)
		if len(calls) > 20 {
			t.Fatal("무한 반복")
		}
		if out := script(len(calls), hosts); out != "" {
			p := filepath.Join(d, "results", strconv.Itoa(len(calls)))
			os.MkdirAll(p, 0o700)
			os.WriteFile(filepath.Join(p, "account_result.tsv"), []byte(out), 0o600)
		}
		return nil
	}
	return j, &calls
}

func TestDoneHosts(t *testing.T) {
	tb := rrTable(t,
		rrLine("a", "u1", "PRESENT"), rrLine("a", "u2", "SKIP_EXISTS"),
		rrLine("b", "u1", "PRIMARY_OK"), rrLine("b", "u2", "NEED_RESET"),
		rrLine("c", "-", "TIMEOUT"),
		rrLine("d", "u2", "CREATED"), rrLine("d", "u1", "CHANGED"))
	if d := doneHosts(tb.rows); !d["a"] || d["b"] || d["c"] || !d["d"] {
		t.Fatal(d)
	}
	// user1 의 SKIP_EXISTS 는 로그인이 확인되지 않은 것
	late := rrTable(t, rrLine("a", "u1", "SKIP_EXISTS"), rrLine("a", "u2", "PRESENT"))
	if d := doneHosts(late.rows); d["a"] {
		t.Fatal("user1 SKIP_EXISTS 를 완료로 봄")
	}
	if got := rerunTargets(tb.rows, tb.rows); strings.Join(got, ",") != "b,c" {
		t.Fatal(got)
	}
	one := rrTable(t, rrLine("a", "u1", "PRESENT"), rrLine("b", "u1", "AUTH_FAIL"))
	if d := doneHosts(one.rows); !d["a"] || d["b"] {
		t.Fatal("user1 만", d)
	}
	if !resetOnly(tb.rows[2:4], "u1", "u2") || resetOnly(tb.rows[4:5], "u1", "u2") {
		t.Fatal("resetOnly")
	}
}

func TestRerunLimits(t *testing.T) {
	tb := rrTable(t, rrLine("slow", "-", "TIMEOUT"), rrLine("auth", "-", "UNREACHABLE"), rrLine("cancel", "-", "TIMEOUT"),
		rrLine("ok", "u1", "NEED_CREATE"))
	res := map[string]string{"slow": "TIMEOUT", "auth": "AUTH_FAIL", "cancel": "CANCELED", "ok": "CREATED"}
	j, calls := rrJob(t, tb, func(_ int, hosts []string) string {
		out := rrHead
		for _, h := range hosts {
			out += rrLine(h, "u1", res[h]) + "\n"
		}
		return out
	})
	targets := []string{"slow", "auth", "cancel", "ok"}
	j.loop(targets)
	count := map[string]int{}
	for _, c := range *calls {
		for _, h := range c {
			count[h]++
		}
	}
	// cancel 은 횟수에 안 들어가고, 혼자 남은 회차에서 시도 0건으로 멈춘다
	if count["slow"] != 3 || count["auth"] != 2 || count["ok"] != 1 || count["cancel"] != 4 || j.tries["cancel"] != 0 {
		t.Fatal(count, j.tries)
	}
}

func TestRerunStops(t *testing.T) {
	tb := rrTable(t, rrLine("a", "-", "TIMEOUT"))
	// 새 결과 파일이 없으면 한 번에 멈춤
	j, calls := rrJob(t, tb, func(int, []string) string { return "" })
	j.loop([]string{"a"})
	if len(*calls) != 1 {
		t.Fatal(*calls)
	}
	// 중단 요청
	j, calls = rrJob(t, tb, func(int, []string) string { return rrHead + rrLine("a", "u1", "TIMEOUT") })
	j.interrupted = func() bool { return true }
	j.loop([]string{"a"})
	if len(*calls) != 1 || j.t.rows[0].account != "u1" {
		t.Fatal(*calls, j.t.rows)
	}
	// 덮어쓰기 N: NEED_RESET 만 남은 서버는 빠짐
	j, calls = rrJob(t, rrTable(t, rrLine("a", "u1", "PRESENT"), rrLine("a", "u2", "NEED_RESET")), nil)
	j.loop([]string{"a"})
	if len(*calls) != 0 {
		t.Fatal(*calls)
	}
}

func TestMergeAndFinish(t *testing.T) {
	tb := rrTable(t, rrLine("a", "-", "TIMEOUT"), rrLine("b", "u1", "PRESENT"), rrLine("b", "u2", "PRESENT"), rrLine("c", "-", "TIMEOUT"))
	// 열 순서가 다른 새 파일
	nt, err := parse(strings.NewReader("result\thostname\taccount\tip\tdetail\textra\n" +
		"CREATED\ta\tu1\t10.9.9.9\t-\tx\nCREATED\ta\tu2\t10.9.9.9\t-\tx\n"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := mergeTable(tb, nt)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(m.header, " ") != "hostname ip vendor model account result detail extra" || len(m.rows) != 5 ||
		m.rows[0].host != "a" || m.rows[0].ip != "10.9.9.9" || m.rows[1].account != "u2" || m.rows[4].host != "c" || m.rows[2].cells[7] != "-" {
		t.Fatal(m.header, m.rows)
	}
	d := t.TempDir()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	for i := 0; i < 2; i++ {
		j := &rerunJob{t: m, dir: d, out: io.Discard, tries: map[string]int{}, authFail: map[string]bool{}}
		j.finish([]string{"a", "c"}, now)
	}
	for _, name := range []string{"done_20260102030405.list", "done_20260102030405_2.list"} {
		if b, err := os.ReadFile(filepath.Join(d, name)); err != nil || string(b) != "a\t-\t10.9.9.9\nb\t-\t"+rrIP("b")+"\n" {
			t.Fatal(name, string(b), err)
		}
	}
	back, err := load(filepath.Join(d, "auth_info_out", "merged_20260102030405.tsv"))
	if err != nil || len(back.rows) != 5 || len(back.header) != 8 {
		t.Fatal(err)
	}
}

func TestSummary(t *testing.T) {
	tb := rrTable(t,
		rrLine("ok", "user1", "PRESENT"), rrLine("ok", "user2", "SKIP_EXISTS"),
		rrLine("one", "user1", "PRESENT"), rrLine("one", "user2", "REJECTED"),
		rrLine("two", "user1", "AUTH_FAIL"), rrLine("two", "user2", "CREATED"),
		rrLine("none", "user1", "AUTH_FAIL"), rrLine("none", "user2", "REJECTED"),
		"down\t-\tv\tm\t-\tTIMEOUT\t-")
	d := t.TempDir()
	s := newState(tb, d)
	s.q = "ok" // 검색 중이어도 전체
	s.key(tuiKey{k: tkRune, r: 'S'})
	want := "ok\t-\t" + tb.rows[0].ip + "\t[완료]\none\t-\t" + tb.rows[2].ip + "\t[user1만 있음: REJECTED]\ntwo\t-\t" + tb.rows[4].ip +
		"\t[user2만 있음: AUTH_FAIL]\nnone\t-\t" + tb.rows[6].ip + "\t[둘 다 확인 안됨: AUTH_FAIL, REJECTED]\ndown\t-\t-\t[접속불가: TIMEOUT]\n"
	b, err := os.ReadFile(filepath.Join(d, "auth_info_out", "summary.tsv"))
	if err != nil || string(b) != want || !strings.Contains(s.msg, "summary.tsv") {
		t.Fatal(err, string(b), s.msg)
	}
	one := rrTable(t, rrLine("a", "user1", "NO_ADMIN"))
	if got := summaryStatus(one.rows, "user1", ""); got != "user1 확인 안됨: NO_ADMIN" {
		t.Fatal(got)
	}
}

func TestCreateKeyTargets(t *testing.T) {
	tb := rrTable(t, rrLine("done", "u1", "PRESENT"), rrLine("done", "u2", "PRESENT"), rrLine("todo", "u1", "TIMEOUT"))
	press := func(right bool) *state {
		s := newState(tb, t.TempDir())
		s.sel, s.right = keyAll, right
		s.render(120, 30)
		s.key(tuiKey{k: tkRune, r: 'c'})
		return s
	}
	if s := press(false); s.action == nil {
		t.Fatal("왼쪽: 완료를 뺀 대상이 있어야 함")
	}
	// 오른쪽에서는 완료 서버 1대도 대상
	if s := press(true); s.action == nil {
		t.Fatal("오른쪽: 고른 완료 서버")
	}
	s := newState(rrTable(t, rrLine("done", "u1", "PRESENT"), rrLine("done", "u2", "PRESENT")), t.TempDir())
	s.sel = keyAll
	s.key(tuiKey{k: tkRune, r: 'c'})
	if s.action != nil || s.msg == "" {
		t.Fatal("모두 완료면 안내만")
	}
}

// 캐시를 써도 새로 계산한 화면과 같아야 한다.
func TestViewCache(t *testing.T) {
	s := benchState(t)
	keys := []tuiKey{{k: tkDown}, {k: tkRight}, {k: tkPgDn}, {k: tkRune, r: '/'}, {k: tkRune, r: '1'}, {k: tkEnter},
		{k: tkLeft}, {k: tkDown}, {k: tkRune, r: '7'}, {k: tkEsc}, {k: tkRune, r: '0'}}
	for i, k := range keys {
		s.key(k)
		a := strings.Join(s.render(100, 30), "\n")
		s.view = viewCache{}
		if b := strings.Join(s.render(100, 30), "\n"); a != b {
			t.Fatal(i, "캐시 화면이 다름")
		}
	}
	s.t = rrTable(t, rrLine("a", "u1", "PRESENT")) // 표가 바뀌면 다시 계산
	if !strings.Contains(strings.Join(s.render(100, 30), "\n"), "전체 1대") {
		t.Fatal("표 교체가 반영되지 않음")
	}
}

// 확인하지 못한 서버를 "없음" 이라고 적지 않는다. 없음은 NEED_CREATE(목록에 없는 것을 봄)일 때만.
func TestSummaryUnknownIsNotMissing(t *testing.T) {
	for _, c := range []struct{ u1, u2, want string }{
		{"NEED_CREATE", "NEED_CREATE", "둘 다 없음: NEED_CREATE"},
		{"BMC_ERROR", "BMC_ERROR", "둘 다 확인 안됨: BMC_ERROR"},
		{"AUTH_FAIL", "NEED_CREATE", "둘 다 확인 안됨: AUTH_FAIL, NEED_CREATE"},
		{"NEED_CREATE", "", "user1 없음: NEED_CREATE"},
		{"NO_ADMIN", "", "user1 확인 안됨: NO_ADMIN"},
	} {
		lines, u2 := []string{rrLine("a", "user1", c.u1)}, ""
		if c.u2 != "" {
			lines, u2 = append(lines, rrLine("a", "user2", c.u2)), "user2"
		}
		if got := summaryStatus(rrTable(t, lines...).rows, "user1", u2); got != c.want {
			t.Errorf("%s/%s: %q, 기대 %q", c.u1, c.u2, got, c.want)
		}
	}
}
