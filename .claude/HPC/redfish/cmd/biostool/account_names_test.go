//go:build acctonly

package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 계획서 5장 표의 모든 경우: 없음 / 숫자 없음 / hosts 에서 확인 / hosts 에 없음 / 다른 서버 / 여러 서버.
func TestSecondColumn(t *testing.T) {
	d := t.TempDir()
	hosts := filepath.Join(d, "hosts")
	must(t, os.WriteFile(hosts, []byte("192.0.2.13 svr003-m svr003\n192.0.2.31 ser001-m\n192.0.2.40 web\n192.0.2.50 other7-m\n"), 0o600))
	list := []string{"192.0.2.11 svr", "192.0.2.12 SVR", "192.0.2.13 svr003", "192.0.2.31 gen11", "192.0.2.32 gen11", "192.0.2.33", "192.0.2.40 dmz", "192.0.2.41 other7", "192.0.2.42 app9"}
	run := func(ask string) ([]string, string, *colReader) {
		ts, err := resolveTargets(list, hosts)
		must(t, err)
		var out bytes.Buffer
		c := &colReader{path: filepath.Join(d, "state", colAnswerName), out: &out}
		if ask != "" {
			c.ask = &rfAsk{in: bufio.NewReader(strings.NewReader(ask)), out: &out}
		}
		nameTargets(ts, hosts, "", c)
		var got []string
		for i := range ts {
			got = append(got, shownName(ts[i]))
			if ts[i].IP != strings.Fields(list[i])[0] {
				t.Errorf("접속 대상이 바뀜: %+v", ts[i])
			}
		}
		return got, out.String(), c
	}
	same := func(got []string, want ...string) {
		t.Helper()
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%q\n기대 %q", got, want)
		}
	}
	// 물을 수 없음: 태그로 읽고 알림을 남긴다. 저장하지 않는다.
	got, out, c := run("")
	same(got, "192.0.2.11 [svr]", "192.0.2.12 [SVR]", "svr003", "ser001 [gen11]", "192.0.2.32 [gen11]", "192.0.2.33", "web [dmz]", "192.0.2.41 [other7]", "192.0.2.42 [app9]")
	if n := c.noteText(); !strings.Contains(n, "gen11(2대), other7(1대), app9(1대)") {
		t.Error(n)
	}
	if _, err := os.Stat(c.path); err == nil {
		t.Error("묻지 않았는데 저장함")
	}
	// 터미널: 값마다 한 번만 묻는다 (gen11=태그, other7=호스트 이름, app9=호스트 이름)
	got, out, _ = run("1\n2\n9\n2\n")
	same(got, "192.0.2.11 [svr]", "192.0.2.12 [SVR]", "svr003", "ser001 [gen11]", "192.0.2.32 [gen11]", "192.0.2.33", "web [dmz]", "other7", "app9")
	for _, w := range []string{"둘째 칸 8줄 확인", "숫자 없음", "hosts 에서 확인", "2대에 적혀 있고 hosts 에 없습니다", "다른 서버(192.0.2.50)", "저장했습니다"} {
		if !strings.Contains(out, w) {
			t.Errorf("%q 없음\n%s", w, out)
		}
	}
	// 다음 실행은 묻지 않는다
	got, out, c = run("")
	same(got[7:], "other7", "app9")
	if c.noteText() != "" || strings.Contains(out, "무엇인가요") || !strings.Contains(out, "저장한 답") {
		t.Error(out)
	}
}
