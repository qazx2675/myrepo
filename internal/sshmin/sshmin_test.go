package sshmin

import (
	"os/exec"
	"strings"
	"testing"
)

func TestFromLine(t *testing.T) {
	for line, want := range map[string]string{
		"ssh -min svr1":             "svr1",
		"ssh -p 22 -min root@svr1":  "-p 22 root@svr1",
		"ssh -min -p 22 svr1":       "-p 22 svr1",
		"ssh svr1":                  "-",
		"ssh svr1 -min":             "-",
		"ssh -m hmac-sha2-256 svr1": "-",
		"ssh -l -min svr1":          "-",
		"gossh -min svr1":           "-",
		"ssh -min":                  "",
	} {
		a, ok := FromLine(line)
		got := strings.Join(a, " ")
		if !ok {
			got = "-"
		}
		if got != want {
			t.Errorf("%q: got %q want %q", line, got, want)
		}
	}
}

func TestSplit(t *testing.T) {
	for in, want := range map[string]string{
		"svr1":                          "|svr1",
		"-J jumphost -p 2222 root@svr1": "-J jumphost -p 2222|root@svr1",
		"-t svr1 exec foo -p 1":         "|svr1",
		"-tp2222 -L 1:a:2 -X -4 svr1":   "-p 2222 -4|svr1",
		"-o Port=22 -i key svr1":        "-o Port=22 -i key|svr1",
		"-p":                            "|",
	} {
		o, d := split(strings.Fields(in))
		if got := strings.Join(o, " ") + "|" + d; got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

// 원격 명령은 csh -c 와 sh -c 에서 같은 뜻이어야 하고, 로컬 폴더만 찾는 깨끗한 셸이 떠야 한다.
func TestRemoteCommand(t *testing.T) {
	cmd := remoteCommand("xterm", "svr1")
	for _, sh := range []string{"sh", "bash", "tcsh"} {
		p, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		c := exec.Command(p, "-c", cmd)
		c.Env = []string{"PATH=/nfs/bin:/usr/bin", "HOME=/nfs/home", "LD_LIBRARY_PATH=/nfs/lib"}
		c.Stdin = strings.NewReader("echo \"$PATH|$HOME|$HISTFILE|$LD_LIBRARY_PATH|$PS1|\"\n")
		out, err := c.CombinedOutput()
		// 대화형이 아니면 sh 가 PS1 을 지우는 경우가 있어 앞부분만 본다
		if want := localPath + "|/|||"; err != nil || !strings.Contains(string(out), want) {
			t.Errorf("%s: %v %q", sh, err, out)
		}
	}
	if s := remoteCommand("x;y", "a'b"); strings.Contains(s, ";") || strings.Contains(s, "a'b") {
		t.Errorf("안전하지 않은 글자: %q", s)
	}
}

func TestProbeScript(t *testing.T) {
	c := exec.Command("/bin/sh")
	c.Stdin = strings.NewReader(probeScript)
	out, err := c.CombinedOutput()
	if err != nil || !strings.HasPrefix(string(out), "GOSH-PROBE:") {
		t.Fatalf("%v %q", err, out)
	}
	for _, c := range []struct {
		out  string
		to   bool
		want Cause
	}{{"motd\nGOSH-PROBE:autofs\n", false, Autofs}, {"GOSH-PROBE:nfs", true, NFS}, {"GOSH-PROBE:none", false, Reached}, {"", true, Stuck}, {"", false, Unknown}} {
		if g := parseProbe(c.out, c.to); g != c.want {
			t.Errorf("%q %v: %v", c.out, c.to, g)
		}
	}
}
