package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const head = "hostname\tip\tvendor\tmodel\top\tmethod\tresult\trollback\tdetail\twarn\taccount\trole\n"

func line(host, result, detail string) string {
	return host + "\t" + rrIP(host) + "\tdell\tR660\tcreate\t-\t" + result + "\t-\t" + detail + "\t-\tadmin1\tAdministrator\n"
}

func sample(t *testing.T) *table {
	t.Helper()
	tb, err := parse(strings.NewReader(head + line("n1", "TIMEOUT", "i/o timeout") + line("n2", "AUTH_FAIL", "401") +
		line("n3", "SKIP_EXISTS", "-") + line("n4", "NEW_STATE", "한글 상세") + line("n4", "CREATED", "a\x1b[2Jb")))
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

func TestClassify(t *testing.T) {
	for s, want := range map[string]int{"TIMEOUT": catConn, "UNREACHABLE": catConn, "NO_HOSTS_ENTRY": catConn, "AUTH_FAIL": catAuth,
		"NO_ACCOUNT": catFail, "XML_ERROR": catFail, "INTERNAL_ERROR": catFail, "-": catFail, "NEW_STATE": catFail,
		"CANCELED": catSkip, "SKIPPED_AUTH_STOP": catSkip, "WOULD_X": catSkip, "NEED_X": catSkip,
		"SKIP_EXISTS": catOK, "PRIMARY_OK": catOK, "PASS_RESET": catOK} {
		if got := classify(s); got != want {
			t.Errorf("classify(%s)=%d want %d", s, got, want)
		}
	}
}

func TestParse(t *testing.T) {
	tb := sample(t)
	if len(tb.rows) != 5 || tb.rows[4].detail != "a?[2Jb" {
		t.Fatalf("%+v", tb.rows)
	}
	// 열 순서가 달라도 이름으로 찾고, 짧은 줄·CRLF 도 읽는다.
	tb, err := parse(strings.NewReader("result\tdetail\tip\thostname\r\nOK\r\n\n"))
	if err != nil || len(tb.rows) != 1 || tb.rows[0].result != "OK" || tb.rows[0].host != "-" || tb.rows[0].vendor != "-" {
		t.Fatalf("%v %+v", err, tb)
	}
	if tb, err = parse(strings.NewReader(head)); err != nil || len(tb.rows) != 0 {
		t.Fatal("header only", err)
	}
	for in, want := range map[string]string{"": "빈 파일", "hostname\tip\n": "result, detail"} {
		if _, err := parse(strings.NewReader(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", in, err)
		}
	}
	if _, err := load(filepath.Join(t.TempDir(), "none")); err == nil || !strings.Contains(err.Error(), "파일이 없습니다") {
		t.Error(err)
	}
}

func TestItemsFilter(t *testing.T) {
	tb := sample(t)
	var got []string
	for _, it := range items(tb.rows, "") {
		got = append(got, it.key)
	}
	if want := "*PROBLEM *C:접속불가 TIMEOUT *C:로그인 거부 AUTH_FAIL *C:작업 실패 NEW_STATE *C:정상 CREATED SKIP_EXISTS *S:BOTH *S:U1 *S:U2 *S:NONE *ALL"; strings.Join(got, " ") != want {
		t.Fatal(got)
	}
	its := items(tb.rows, "")
	if len(its[0].rows) != 3 || len(its[len(its)-1].rows) != 4 {
		t.Fatal(its)
	}
	for q, n := range map[string]int{"한글": 1, "r660": 4, "new_state": 1, "없음": 0} {
		if its := items(tb.rows, q); len(its[len(its)-1].rows) != n {
			t.Errorf("%s: %d", q, len(its[len(its)-1].rows))
		}
	}
}

func TestSave(t *testing.T) {
	d := t.TempDir()
	tb := sample(t)
	src := filepath.Join(d, "account_result_전체.tsv")
	os.WriteFile(src, []byte("원본"), 0o644)
	its := items(tb.rows, "")
	if _, err := saveOne(d, src, its[len(its)-1]); err == nil {
		t.Fatal("원본 덮어씀")
	}
	if b, _ := os.ReadFile(src); string(b) != "원본" {
		t.Fatal(string(b))
	}
	p := filepath.Join(d, "account_result_문제전체.tsv")
	os.WriteFile(p, []byte("old"), 0o644)
	if _, err := saveOne(d, src, its[0]); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), "hostname\tservice_ip\tmgmt_ip\tstatus\tdetail\nn1\t-\t"+rrIP("n1")+"\tuser1=TIMEOUT\ti/o timeout\n") || strings.Count(string(b), "\n") != 4 {
		t.Fatalf("%q", b)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Error(fi.Mode())
	}
	// 합친 상태를 원래 상태로 잘못 읽지 않게, 저장한 목록은 결과 파일로 불러오지 못한다.
	if _, err := load(p); err == nil || !strings.Contains(err.Error(), "result") {
		t.Error("저장 파일 다시 읽기", err)
	}
	// 파일에서 온 상태 값이 폴더를 벗어나지 않는다.
	out, n, err := saveStates(d, src, []item{{key: "../x", rows: tb.rows}, {key: ".._x"}})
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if ents, _ := os.ReadDir(out); len(ents) != 2 || ents[0].Name() != "___x.tsv" {
		t.Fatal(ents)
	}
}

func TestLatest(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	mk := func(d, run string, age time.Duration) string {
		p := filepath.Join(d, "results", run, "account_result.tsv")
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(head), 0o600)
		os.Chtimes(p, time.Now().Add(-age), time.Now().Add(-age))
		return p
	}
	if latest(a, b) != "" {
		t.Fatal("없어야 함")
	}
	newer := mk(b, "r1", time.Hour)
	if latest(a, b) != newer {
		t.Fatal(latest(a, b))
	}
	mk(a, "z_old", 3*time.Hour)
	want := mk(a, "a_new", 2*time.Hour)
	if got := latest(a, b); got != want { // 앞 폴더 우선, 그 안에서는 수정 시각
		t.Fatal(got)
	}
}

func TestRenderWidth(t *testing.T) {
	if tuiStrWidth("한a") != 3 || tuiTrunc("한글상세", 5) != "한글…" || tuiPadR("한", 4) != "한  " {
		t.Fatal("width")
	}
	tb := sample(t)
	tb.path = strings.Repeat("긴경로", 80)
	s := newState(tb, t.TempDir())
	strip := func(l string) string {
		var sb strings.Builder
		for i := 0; i < len(l); i++ {
			if l[i] == 0x1b {
				for l[i] != 'm' {
					i++
				}
				continue
			}
			sb.WriteByte(l[i])
		}
		return sb.String()
	}
	for _, size := range [][2]int{{80, 24}, {200, 50}, {40, 10}, {20, 5}, {1, 1}, {0, 0}} {
		for _, mode := range []func(){func() {}, func() { s.right, s.detail = true, true }, func() { s.detail, s.typing, s.q = false, true, "한글" }} {
			mode()
			out := s.render(size[0], size[1])
			if len(out) > size[1] && size[1] >= 10 {
				t.Errorf("%v: %d줄", size, len(out))
			}
			for _, l := range out {
				if w := tuiStrWidth(strip(l)); w > size[0]-1 && w > 0 {
					t.Errorf("%v: 폭 %d %q", size, w, strip(l))
				}
			}
			s.right, s.detail, s.typing, s.q = false, false, false, ""
		}
	}
}

func TestKeys(t *testing.T) {
	s := newState(sample(t), t.TempDir())
	press := func(in string) bool {
		q := false
		for _, k := range tuiParseKeys([]byte(in)) {
			q = s.key(k) || q
		}
		return q
	}
	press("\x1b[B")
	if s.sel != "*C:접속불가" {
		t.Fatal(s.sel)
	}
	press("2")
	press("5")
	if s.sel != "*C:접속불가" || s.msg == "" {
		t.Fatal(s.sel, s.msg)
	}
	press("/sq1한\x7f\r")
	if s.q != "sq1" || s.typing {
		t.Fatal(s.q)
	}
	press("\x1b")
	press("\r\r") // 오른쪽 → 상세
	if !s.detail || press("q") || s.detail {
		t.Fatal("상세")
	}
	if !press("q") || !press("\x03") {
		t.Fatal("종료")
	}
	if n := incompleteTail([]byte("a\x1b[")); n != 1 {
		t.Fatal(n)
	}
	if n := incompleteTail([]byte("a\x1b")); n != 2 {
		t.Fatal(n)
	}
	if n := incompleteTail([]byte("a\xed\x95")); n != 1 {
		t.Fatal(n)
	}
}

func TestGroupItems(t *testing.T) {
	tb, err := parse(strings.NewReader("hostname\tip\tresult\tdetail\na\t-\tUNREACHABLE\tx\nb\t-\tCREATED\tx\nc\t-\tTIMEOUT\tx\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items(tb.rows, "") {
		if it.key != catKey(catConn) {
			continue
		}
		if len(it.rows) != 2 || it.rows[0].host != "a" || it.rows[1].host != "c" || fileName(it.key) != "접속불가전체" {
			t.Fatal(it.rows, fileName(it.key))
		}
		return
	}
	t.Fatal("접속불가 전체 줄이 없습니다")
}
