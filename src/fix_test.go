package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// 목록에 오류가 있으면 이전 목록을 점검하지 않는다.
func TestCheckStopsOnListError(t *testing.T) {
	v := newEnv(t)
	runCheck(t, v.e)
	before := v.read("data/state.json")
	must(t, os.Remove(filepath.Join(v.dir, "args")))
	v.write("servers.txt", strings.Replace(testList, "OFF", "OF", 1))
	r := runCheck(t, v.e)
	if r.Err == nil {
		t.Fatal(r.Text())
	}
	for _, want := range []string{"점검 중단", "4번째 줄", listFormat, "UTF-8"} {
		if !strings.Contains(r.Text(), want) {
			t.Fatal(want, r.Text())
		}
	}
	if _, err := os.Stat(filepath.Join(v.dir, "args")); !os.IsNotExist(err) {
		t.Fatal("gossh 를 실행함")
	}
	if v.read("data/state.json") != before {
		t.Fatal("상태가 바뀜")
	}
	if log, _ := os.ReadFile(v.cfg.logPath()); !strings.Contains(string(log), "점검 중단: 4번째 줄") {
		t.Fatal(string(log))
	}
}

// 서비스일자를 고른 상태의 Enter 는 그 일자의 대기 서버에만 저장한다.
func TestAskOnlyVisible(t *testing.T) {
	v := newEnv(t)
	v.now = t0.AddDate(0, 0, 30)
	v.write("up.txt", "web1\nweb2\ndb1\n")
	runCheck(t, v.e)
	for _, n := range []string{"web1", "web2", "db1"} {
		l, err := v.e.LockHosts(n)
		must(t, err)
		must(t, v.e.ConfirmEngineer(l, n))
		l.Release()
	}
	x := newTester(t, v.e, 120, 30)
	x.u.setFilter("2026-12-12")
	x.u.draw()
	x.sel("web1")
	x.press(tcell.KeyEnter)
	x.job()
	x.has("저장 대상 2대", "web1, web2")
	x.press("INC-1", tcell.KeyEnter)
	for n, want := range map[string]string{"web1": "INC-1", "web2": "INC-1", "db1": ""} {
		if h := host(t, v.e, n); h.Inc != want {
			t.Fatal(n, h.Inc)
		}
	}
}

func TestHostLines(t *testing.T) {
	var hosts []string
	for i := range 50 {
		hosts = append(hosts, fmt.Sprintf("server-%02d", i))
	}
	got := hostLines(hosts, 40)
	for _, l := range got {
		if width(l) > 41 {
			t.Fatal(l)
		}
	}
	if j := strings.Join(got, " "); j != strings.Join(hosts, ", ") {
		t.Fatal(j)
	}
}

// 대상 조사 명령은 csh/tcsh 에서도 돌아야 한다.
func TestRemoteCmdNoShAssign(t *testing.T) {
	if !strings.Contains(remoteCmd, "; env LANG=C lscpu") {
		t.Fatal(remoteCmd)
	}
}

// 대상이 많고 코멘트가 길어도 가장 낮은 창에서 죽지 않고, 대상을 끝까지 볼 수 있다.
func TestAskManyTargets(t *testing.T) {
	v := newEnv(t)
	x := newTester(t, v.e, 120, 30)
	var hosts []string
	for i := range 60 {
		hosts = append(hosts, fmt.Sprintf("very-long-server-name-%03d", i))
	}
	x.u.dlg = &askDlg{hosts: hosts, comment: strings.Repeat("코멘트 줄\n", 20), ed: newEditor("", false)}
	x.u.draw()
	x.has("저장 대상 60대", "(PgUp PgDn)", hosts[0], "인시던트명 또는 메일 제목", "Enter 위 60대에 저장")
	for range 10 {
		x.press(tcell.KeyPgDn)
	}
	x.has(hosts[59])
	t.Log("\n" + x.dump())
}
