package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestBareRemote(t *testing.T) {
	cases := []struct{ in, want string }{
		{`df -h | awk 'NR==6{print $2,$3,$4}'`, `df -h | awk NR==6\{print\ \$2,\$3,\$4\}`},
		{`df -h | grep -F -e '/data'`, `df -h | grep -F -e /data`},
		{`cat f | sed -n '2,3p'`, `cat f | sed -n 2,3p`},
		{`ls | grep "a b"`, `ls | grep a\ b`},
		{`echo "$HOME"`, `echo "$HOME"`}, // $ in "..." stays (ok=false)
	}
	for _, c := range cases {
		got, _ := bareRemote(c.in)
		if got != c.want {
			t.Errorf("%q -> %q, want %q", c.in, got, c.want)
		}
	}
}

// TestRemoteTextShells runs the R form the way the operator does: the local csh reads it, then the
// remote shell (bash or tcsh) reads the one word again, also after a gossh that cuts outer quotes.
func TestRemoteTextShells(t *testing.T) {
	tc, err1 := exec.LookPath("tcsh")
	bash, err2 := exec.LookPath("bash")
	if err1 != nil || err2 != nil {
		t.Skip("tcsh·bash 없음")
	}
	data := "Filesystem Size Used Avail Use% Mounted\n/dev/sda2 50G 21G 30G 42% /\n/dev/sdb1 500G 412G 89G 83% /data\n"
	filters := []string{
		`awk 'NR==2{print $2,$3,$4}'`,
		`awk 'NR>1{print $5}'`,
		`awk '{print $NF}'`,
		`awk -F' ' '$5+0>50{print $1}'`,
		`awk '{gsub(/%/,"",$5); print $5}'`,
		`grep -F -e '/data'`,
		`grep -E 'sda|sdb'`,
		`sed -n '2,3p'`,
		`sed 's/%//g'`,
		`awk '{printf "%s=%s\n", $1, $5}'`,
	}
	dir := t.TempDir()
	file := dir + "/df.txt"
	if err := os.WriteFile(file, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.out.cap = &Capture{Command: "cat " + file}
	for _, f := range filters {
		want := run(t, bash, withFilter(*a.out.cap, f))
		r, err := a.remoteText(Candidate{Filter: f})
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		// 로컬 csh 가 한 단어로 읽은 값 (gossh 가 받는 인자)
		arg := run(t, tc, "printf '%s' "+r)
		for _, remote := range []string{bash, tc} {
			for _, cut := range []bool{false, true} {
				cmd := arg
				if cut {
					cmd = strings.Trim(cmd, `"'`) // 앞뒤 따옴표를 잘라 내는 예전 gossh
				}
				if got := run(t, remote, cmd); got != want {
					t.Errorf("%s (원격 %s, 따옴표 자름 %v)\n 받은 글 %q\n got %q\nwant %q", f, remote, cut, cmd, got, want)
				}
			}
		}
	}
}

func run(t *testing.T, sh, cmd string) string {
	t.Helper()
	args := []string{"-c", cmd}
	if strings.HasSuffix(sh, "tcsh") {
		args = []string{"-f", "-c", cmd}
	}
	out, err := exec.Command(sh, args...).CombinedOutput()
	if err != nil {
		t.Logf("%s -c %q: %v %s", sh, cmd, err, out)
	}
	return string(out)
}

func TestLetterHangul(t *testing.T) {
	for r, want := range map[rune]rune{'R': 'r', 'ㄱ': 'r', 'ㄲ': 'r', 'ㅁ': 'a', 'ㅂ': 'q', 'ㅃ': 'q', 'x': 'x'} {
		if got := letter(Event{Kind: evRune, R: r}); got != want {
			t.Errorf("%q -> %q, want %q", r, got, want)
		}
	}
}
