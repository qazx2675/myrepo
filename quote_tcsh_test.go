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

// inLab skips the test without bash and tcsh.
func inLab(t *testing.T) {
	t.Helper()
	for _, p := range []string{"bash", "tcsh"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skip(p + " is not installed")
		}
	}
}
