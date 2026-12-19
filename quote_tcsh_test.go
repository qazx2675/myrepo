package main

import (
	"os/exec"
	"testing"
)

func TestQuoteBoth(t *testing.T) {
	inLab(t)
	for _, s := range []string{"", "a b", "it's", `"$HOME" $x ${y}`, "a!b", "!!", "!'!", `\`, `\!`, `a\`, "* ? [a] {}", "`id`", "#x", "~", "한글 !", "a;b|c&d", "%5 ^a^b"} {
		for _, sh := range []string{"bash", "tcsh"} {
			out, err := exec.Command(sh, "-c", "printf '<%s>' "+quoteBoth(s)).CombinedOutput()
			if err != nil || string(out) != "<"+s+">" {
				t.Errorf("%s: %q gives %q", sh, s, out)
			}
			// two levels, as in gossh: the inner script goes through bash -c
			out, err = exec.Command(sh, "-c", "bash -c "+quoteBoth("printf '<%s>' "+quoteBoth(s))).CombinedOutput()
			if err != nil || string(out) != "<"+s+">" {
				t.Errorf("%s two levels: %q gives %q", sh, s, out)
			}
		}
	}
}

func TestPutVar(t *testing.T) {
	inLab(t)
	for _, c := range []struct{ in, want, out string }{
		{`echo {}`, `echo "$h"`, "a  *"},
		{`echo "x {} y"`, `echo "x $h y"`, "x a  * y"},
		{`echo "{}_x" "{}가"`, `echo "${h}_x" "${h}가"`, "a  *_x a  *가"},
		{`echo a{}b{}`, `echo a"$h"b"$h"`, "aa  *ba  *"},
		{`echo "$(echo {})"`, `echo "$(echo "$h")"`, "a  *"},
		{"echo \"`echo {}`\"", "echo \"`echo \"$h\"`\"", "a  *"},
		{`echo "${zz:-{}}"`, `echo "${zz:-$h}"`, "a  *"},
		{`echo 'a' {} 'b'`, `echo 'a' "$h" 'b'`, "a a  * b"},
		{`echo "it's {}"`, `echo "it's $h"`, "it's a  *"},
		{`echo \{}`, `echo \{}`, "{}"},
		{`echo \'{}\'`, `echo \'"$h"\'`, "'a  *'"},
		{`echo $((1+(2*3))) {}`, `echo $((1+(2*3))) "$h"`, "7 a  *"},
		{`echo a#b {}`, `echo a#b "$h"`, "a#b a  *"},
	} {
		got, err := putVar(c.in, loopVar{"", "h"})
		if err != nil || got != c.want {
			t.Errorf("%s: %s %v", c.in, got, err)
			continue
		}
		if out := run(t, "h='a  *'\n"+got); out != c.out {
			t.Errorf("%s: output %q", got, out)
		}
	}
	for _, s := range []string{`echo '{}'`, `echo "$(echo '{}')"`, `echo $'{}'`, `echo "{}`, `echo $(a`, `echo 'a`} {
		if got, err := putVar(s, loopVar{"", "h"}); err == nil {
			t.Errorf("%s: no error, %s", s, got)
		}
	}
	if got, _ := putVar(`echo $(( {} + 1 )) {}`, loopVar{"n", "i"}); got != `echo $(( n$i + 1 )) n"$i"` {
		t.Error(got)
	}
}

func TestPutHole(t *testing.T) {
	inLab(t)
	for _, c := range [][3]string{
		{"nslookup node01", "node01", "nslookup {}"},
		{"nslookup node010 node01.a xnode01", "node01", "nslookup node010 {}.a xnode01"},
		{"ping 10.0.0.1 10.0.0.10", "10.0.0.1", "ping {} 10.0.0.10"},
		{`echo "node01" 'node01'`, "node01", `echo "{}" ''{}''`},
		{`find node01 -exec ls {} \;`, "node01", `find {} -exec ls \{} \;`},
		{"uptime", "", "uptime"},
	} {
		if got := putHole(c[0], c[1]); got != c[2] {
			t.Errorf("%v: %s", c, got)
		}
	}
	// A filter that finds the row by the host name follows the loop value.
	write(t, "hosts.txt", "node01\nnode02\n")
	write(t, "t", "node01 A\nnode02 B\n")
	s := templateFromFilter("cat t", `awk '$1=="node01"{print $2}'`, "node01")
	if got := run(t, build(t, s).Text); got != "node01 A\nnode02 B" {
		t.Error(got)
	}
}
