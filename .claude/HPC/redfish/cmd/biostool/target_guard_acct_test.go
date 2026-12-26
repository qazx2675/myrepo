//go:build acctonly

package main

import (
	"flag"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestCronLineKeepsTargetOptions(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for _, n := range []string{"conf", "user", "hosts", "from", "window", "j"} {
		fs.String(n, "", "")
	}
	if err := fs.Parse([]string{"-user", "my list.txt", "-window", "07:00", "-j", "5"}); err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs("my list.txt")
	if err != nil {
		t.Fatal(err)
	}
	line := cronLineText("/opt/auth_info", "", false, false, cronTargetOpts(fs)...)
	for _, want := range []string{"-cron", "-user " + shQuote(abs), "-window 07:00", ">/dev/null"} {
		if !strings.Contains(line, want) {
			t.Fatalf("%q 없음: %s", want, line)
		}
	}
	if strings.Contains(line, "-j ") || strings.Contains(line, "-hosts") {
		t.Fatal(line)
	}
}

func TestStaleIPNeedsOwnApproval(t *testing.T) {
	es := []fixEntry{{Key: "nohost-m", Input: "nohost-m", IP: "192.0.2.5"}}
	cases := []struct {
		name string
		yes  bool
		af   accountFlags
		want string
		asks int
	}{
		{"승인", true, accountFlags{}, "192.0.2.5", 1},
		{"거절", false, accountFlags{}, "", 1},
		{"-y", true, accountFlags{yes: true}, "", 0},
		{"-no-prompt", true, accountFlags{noPrompt: true}, "", 0},
	}
	for _, c := range cases {
		env := &acctEnv{}
		pr := &recPrompter{yes: c.yes}
		for i := 0; i < 2; i++ { // 다시 조치할 때는 또 묻지 않고 같은 답
			ts := fixTargets(&runContext{}, es)
			confirmStaleIPs(pr, env, &c.af, es, ts)
			if ts[0].IP != c.want || (c.want == "") != (ts[0].Err != "") {
				t.Fatalf("%s: %+v", c.name, ts[0])
			}
		}
		if len(pr.log) != c.asks {
			t.Fatalf("%s: 질문 %d번 %v", c.name, len(pr.log), pr.log)
		}
	}
}
