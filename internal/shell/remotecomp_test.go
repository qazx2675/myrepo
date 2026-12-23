package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRemoteComplete 는 gossh·pdsh·ssh 로 보내는 명령줄 안(따옴표 포함)의 Tab 완성과,
// 평범한 따옴표의 예전 동작이 그대로인지 본다. ^ 는 커서, @D 는 시험 폴더.
func TestRemoteComplete(t *testing.T) {
	s := testSession(t)
	s.cols, s.rows = 100, 24
	bin, d := t.TempDir(), t.TempDir()
	for _, n := range []string{"systemctl", "hostname", "hostnamectl", "uptimexx", "grepzz", "journalctl"} {
		os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\n"), 0755)
	}
	s.shellPATH = bin
	s.aliases = map[string]bool{"llzz": true}
	os.MkdirAll(filepath.Join(d, "logs"), 0755)
	os.MkdirAll(filepath.Join(d, "dir one"), 0755)
	for _, n := range []string{"hosts.txt", "my file.txt", "it's.txt", "upfile.txt", "a$b.txt"} {
		os.WriteFile(filepath.Join(d, n), nil, 0644)
	}
	wd, _ := os.Getwd()
	os.Chdir(d)
	defer os.Chdir(wd)

	const g = "gossh -w hosts.txt "
	for _, c := range [][2]string{
		// 명령 이름
		{g + `"syst^`, g + `"systemctl ^`},
		{g + `'syst^`, g + `'systemctl ^`},
		{g + `syst^`, g + `systemctl ^`},
		{g + `"hostn^`, g + `"hostname^`},
		{g + `"syst^"`, g + `"systemctl ^"`},
		{g + `" syst^`, g + `" systemctl ^`},
		{g + `"sudo syst^`, g + `"sudo systemctl ^`},
		{g + `"ls | grepz^`, g + `"ls | grepzz ^`},
		{g + `"ls; syst^; ls"`, g + `"ls; systemctl ^; ls"`},
		{g + `"ls 2>&1 | grepz^`, g + `"ls 2>&1 | grepzz ^`},
		{g + `"llz^`, g + `"llzz ^`},
		{g + `-b -J jump -c 10 "syst^`, g + `-b -J jump -c 10 "systemctl ^`},
		{`gossh -whosts.txt "syst^`, `gossh -whosts.txt "systemctl ^`},
		{`sudo /usr/local/bin/gossh -w hosts.txt 'syst^`, `sudo /usr/local/bin/gossh -w hosts.txt 'systemctl ^`},
		{`cd x; pdsh -w host1 "syst^`, `cd x; pdsh -w host1 "systemctl ^`},
		{`ssh -p 22 host "syst^`, `ssh -p 22 host "systemctl ^`},
		{g + `"zzz^`, g + `"zzz^`},
		{g + `"lk^`, g + `"lk^`}, // gosh 자신의 명령은 원격에 없다
		// 하위 명령·옵션·서비스
		{g + `"systemctl sta^`, g + `"systemctl sta^`},
		{g + `"systemctl stat^`, g + `"systemctl status ^`},
		{g + `'systemctl --no-p^`, g + `'systemctl --no-pager ^`},
		{g + `"systemctl status chr^`, g + `"systemctl status chronyd ^`},
		{g + `systemctl stat^`, g + `systemctl status ^`},
		// 경로: 여는 따옴표는 남고, 깨질 글자는 넣지 않는다
		{g + `"@D/lo^`, g + `"@D/logs/^`},
		{g + `"ls @D/lo^`, g + `"ls @D/logs/^`},
		{g + `"ls @D/lo^"`, g + `"ls @D/logs/^"`},
		{g + `"ls @D/my^`, g + `"ls @D/my\ file.txt ^`},
		{g + `"cat my\ f^`, g + `"cat my\ file.txt ^`},
		{g + `"cat 'my^`, g + `"cat my\ file.txt ^`},
		{g + `"upf^`, g + `"upfile.txt ^`},
		{g + `"cat it^`, g + `"cat it\'s.txt ^`},
		{g + `'cat i^`, g + `'cat it^`},
		{g + `"cat a^`, g + `"cat a^`},
		{g + `'cat a^`, g + `'cat a\$b.txt ^`},
		{g + `"grep 'x' @D/lo^`, g + `"grep 'x' @D/logs/^`},
		// gossh·ssh 자신의 인자 자리는 그대로
		{`gossh -w ho^`, `gossh -w hosts.txt ^`},
		{`gossh -w "ho^`, `gossh -w hosts.txt ^`},
		{g + `-J ho^`, g + `-J hosts.txt ^`},
		{g + `"ls" @D/lo^`, g + `"ls" @D/logs/^`},
		{g + `"ls" | grepz^`, g + `"ls" | grepzz ^`},
		{`goscp -w hosts.txt "upf^`, `goscp -w hosts.txt upfile.txt ^`},
		// 원격 명령이 아닌 따옴표는 예전 그대로
		{`cat "my^`, `cat my\ file.txt ^`},
		{`cat 'my^`, `cat my\ file.txt ^`},
		{`cat "dir^`, `cat dir\ one/^`},
		{`echo "syst^`, `echo "syst^`},
		{`grep "a b" ho^`, `grep "a b" hosts.txt ^`},
		{`"syst^`, `systemctl ^`},
		{`awk '{print $1}' ho^`, `awk '{print $1}' hosts.txt ^`},
	} {
		in, want := strings.ReplaceAll(c[0], "@D", d), strings.ReplaceAll(c[1], "@D", d)
		i := strings.Index(in, "^")
		s.out.Reset()
		s.buf.set(in[:i] + in[i+1:])
		s.buf.cur = len([]rune(in[:i]))
		s.complete()
		got := string(s.buf.r[:s.buf.cur]) + "^" + string(s.buf.r[s.buf.cur:])
		if got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}

	// 줄 끝 Ctrl+D 는 목록만 보여 주고 줄은 그대로
	s.out.Reset()
	s.buf.set(g + `"hostn`)
	s.listOnly()
	if o := s.out.String(); !strings.Contains(o, "hostname ") || !strings.Contains(o, "hostnamectl") || s.buf.String() != g+`"hostn` {
		t.Errorf("Ctrl+D 목록: %q %q", o, s.buf.String())
	}
}

// TestVarComplete 는 $변수 이름 완성이 $ 를 이스케이프하지 않고, 앞에 친 따옴표·역슬래시를 그대로 두는지 본다 (v1.16.1).
func TestVarComplete(t *testing.T) {
	s := testSession(t)
	s.cols, s.rows = 100, 24
	t.Setenv("ZZVAR_ONE", "/tmp")
	t.Setenv("QQV_A", "1")
	t.Setenv("QQV_B", "2")
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "$cash.txt"), nil, 0644)
	wd, _ := os.Getwd()
	os.Chdir(d)
	defer os.Chdir(wd)
	const g = "gossh -w hosts.txt "
	for _, c := range [][2]string{
		{`echo $ZZV`, `echo $ZZVAR_ONE `},
		{`$ZZV`, `$ZZVAR_ONE `},
		{`echo "$ZZV`, `echo "$ZZVAR_ONE`},
		{`echo '$ZZV`, `echo '$ZZVAR_ONE`},
		{`echo "a $ZZV`, `echo "a $ZZVAR_ONE`},
		{`echo \$ZZV`, `echo \$ZZVAR_ONE `},
		{`echo $QQ`, `echo $QQV_`},
		{`echo "$QQ`, `echo "$QQV_`},
		{`echo "$QQV_`, `echo "$QQV_`}, // 더 채울 것이 없으면 목록만
		{`echo $NOSUCH_`, `echo $NOSUCH_`},
		{g + `"echo $ZZV`, g + `"echo $ZZVAR_ONE `},
		{g + `'echo $ZZV`, g + `'echo $ZZVAR_ONE `},
		{g + `echo $ZZV`, g + `echo $ZZVAR_ONE `},
		// 이름에 진짜 $ 가 든 파일은 예전처럼 이스케이프
		{`cat `, `cat \$cash.txt `},
		{g + `'cat `, g + `'cat \$cash.txt `},
		{g + `"cat `, g + `"cat `},
	} {
		s.out.Reset()
		s.buf.set(c[0])
		s.complete()
		if got := s.buf.String(); got != c[1] {
			t.Errorf("%s\n got %q\nwant %q", c[0], got, c[1])
		}
	}
}
