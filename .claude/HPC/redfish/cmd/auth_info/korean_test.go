package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 화면은 한글 상태 이름과 태그, 지금 목록에 나온 HTTP 코드 설명만 보이고, 저장하는 파일은 코드 그대로다.
func TestKoreanScreen(t *testing.T) {
	d := t.TempDir()
	h := strings.TrimSuffix(head, "\n") + "\ttag\n"
	row := func(host, ip, account, result, detail, tag string) string {
		return strings.Join([]string{host, ip, "dell", "R660", "create", "-", result, "-", detail, "-", account, "-", tag}, "\t") + "\n"
	}
	p := filepath.Join(d, "account_result.tsv")
	os.WriteFile(p, []byte(h+row("svr001", "10.0.9.1", "u1", "PRESENT", "-", "svr")+row("svr002", "10.0.9.2", "u1", "HTTP_ERROR", "세션 생성 실패 (HTTP 503)", "svr")+
		row("ser003", "10.0.9.3", "u1", "REJECTED", "계정 생성 거부 (HTTP 403)", "ser")+
		row("ser004", "10.0.9.4", "u1", "UNREACHABLE", "dial tcp 10.0.9.4:443: connect: connection refused", "-")), 0o600)
	tb, err := load(p)
	if err != nil {
		t.Fatal(err)
	}
	s := newState(tb, d)
	s.sel = keyAll
	out := esc.ReplaceAllString(strings.Join(s.render(170, 40), "\n"), "")
	for _, w := range []string{"호스트 이름", "svr002 [svr]", "user1 정상", "요청 오류", "거부됨", "연결 거부 (포트가 닫혀 있음)", "HTTP 503  BMC가 바쁨", "HTTP 403  권한 없음"} {
		if !strings.Contains(out, w) {
			t.Errorf("%q 없음\n%s", w, out)
		}
	}
	if m := regexp.MustCompile(`PRESENT|HTTP_ERROR|REJECTED|UNREACHABLE|hostname|dial tcp`).FindString(out); m != "" {
		t.Errorf("영어가 남음 %q\n%s", m, out)
	}
	for _, x := range strings.Split(out, "\n") {
		if strings.Contains(x, "BMC가 바쁨") && !strings.HasPrefix(x, strings.Repeat(" ", 60)) {
			t.Errorf("오른쪽이 아님 %q", x)
		}
	}
	s.sel = catKey(catOK)
	if out = strings.Join(s.render(170, 40), "\n"); strings.Contains(out, "HTTP ") {
		t.Errorf("오류가 없는 목록에 설명이 나옴\n%s", out)
	}
	s.sel = keyAll
	s.key(tuiKey{k: tkRune, r: 's'})
	b, _ := os.ReadFile(filepath.Join(d, "account_result_전체.tsv"))
	if !strings.Contains(string(b), "user1=HTTP_ERROR") || !strings.Contains(string(b), "svr002\t") {
		t.Errorf("저장 파일은 코드 그대로여야 함\n%s", b)
	}
	s.key(tuiKey{k: tkRune, r: '?'})
	for i := 0; i < 10; i++ {
		s.key(tuiKey{k: tkPgDn})
	}
	if out = strings.Join(s.render(120, 30), "\n"); !strings.Contains(out, "504") {
		t.Errorf("도움말 끝에 HTTP 표가 없음\n%s", out)
	}
}
