package bridge

import "testing"

func TestConvert(t *testing.T) {
	cases := []struct {
		in, out string
		kind    Kind
	}{
		{"export FOO=bar", `setenv FOO "bar"`, Converted},
		{"export FOO='a b' X=1", `setenv FOO 'a b'; setenv X "1"`, Converted},
		{`export P="$HOME/bin:$PATH"`, `setenv P "$HOME/bin:$PATH"`, Converted},
		{"export D=$(date +%F)", "setenv D \"`date +%F`\"", Converted},
		{"export FOO", `if ( $?FOO ) setenv FOO "$FOO"`, Converted},
		{"export", "printenv", Converted},
		{"unset FOO", "unset FOO", Unchanged},
		{"echo ${#arr}", "echo ${#arr}", Unchanged},
		{"echo ${%name}", "echo ${%name}", Unchanged},
		{"echo ${file:r}", "echo ${file:r}", Unchanged},
		{"X=5", `set X="5"`, Converted},
		{"ls -l", "ls -l", Unchanged},
		{"setenv A b", "setenv A b", Unchanged},
		{"echo $(hostname)", `/bin/bash -u -c 'echo $(hostname)'`, Bash},
		{"make 2>&1 | tee log", `/bin/bash -u -c 'make 2>&1 | tee log'`, Bash},
		{"for i in 1 2 3; do echo $i; done", `/bin/bash -u -c 'for i in 1 2 3; do echo $i; done'`, Bash},
		{"if [ -f x ]; then echo y; fi", `/bin/bash -u -c 'if [ -f x ]; then echo y; fi'`, Bash},
		{"echo ${A:-def}", `/bin/bash -u -c 'echo ${A:-def}'`, Bash},
		{"echo ${f#pre}", `/bin/bash -u -c 'echo ${f#pre}'`, Bash},
		{"echo 'it''s' 2>/dev/null", `/bin/bash -u -c 'echo '\''it'\'''\''s'\'' 2>/dev/null'`, Bash},
		{"LANG=C date", `/bin/bash -u -c 'LANG=C date'`, Bash},
		{"echo hi!", `echo hi!`, Unchanged},
		{":b echo !x", `/bin/bash -u -c 'echo \!x'`, Bash},
		{":c export A=1", "export A=1", Unchanged},
		{"grep '2>&1' f", "grep '2>&1' f", Unchanged},
		{`echo "a 2>&1 b"`, `echo "a 2>&1 b"`, Unchanged},
		{`echo "$(id)"`, `/bin/bash -u -c 'echo "$(id)"'`, Bash},
		{"ls >& out", "ls >& out", Unchanged},
		{"a && b", "a && b", Unchanged},
	}
	for _, c := range cases {
		r := Convert(c.in)
		if r.Line != c.out || r.Kind != c.kind {
			t.Errorf("%q: got (%q,%d) want (%q,%d)", c.in, r.Line, r.Kind, c.out, c.kind)
		}
	}
}
