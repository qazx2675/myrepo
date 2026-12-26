package shell

import (
	"reflect"
	"strings"
	"testing"
)

func TestSplitCommandKeepsEscapedWords(t *testing.T) {
	yes := func(string) bool { return true }
	for _, c := range []struct {
		line, word string
		idx        int
		joins      func(string) bool
	}{
		{`cat backup\ old/`, `backup\ old/`, 1, nil},
		{`cat "my dir/x`, `"my dir/x`, 1, yes},
		{`gossh -w h "cat /var/`, `/var/`, 4, nil},
		{`cat "a b" c`, `c`, 2, nil},
		{`ls; cat a`, `a`, 1, nil},
	} {
		b := &lineBuf{quoteJoins: c.joins}
		b.set(c.line)
		word, _, idx := b.currentWord()
		if word != c.word || idx != c.idx {
			t.Errorf("%q: %q %d", c.line, word, idx)
		}
	}
	if got := quotedFields(`hl -d a\ b "c d"`); !reflect.DeepEqual(got, []string{"hl", "-d", "a b", "c d"}) {
		t.Errorf("quotedFields %q", got)
	}
}

func TestControlCharAndBlockChecks(t *testing.T) {
	if !hasCtl("a\x15rm") || !hasCtl("a\rb") || hasCtl("a\tb 한글") {
		t.Fatal("hasCtl")
	}
	for _, l := range []string{"foreach h (a b)", "if ($?x) then", "while (1)", `echo a \`, "cat <<EOF"} {
		if !isBlock([]string{l}) {
			t.Errorf("block 이어야 함: %q", l)
		}
	}
	for _, l := range []string{"if ($?x) echo a", "ls -l", `echo a\\`, "# foreach"} {
		if isBlock([]string{l}) {
			t.Errorf("block 이 아님: %q", l)
		}
	}
}

func TestInteractiveSSH(t *testing.T) {
	for _, l := range []string{"ssh web01", "ssh -i ~/.ssh/key web01", `ssh "web01"`, "ssh $h", "ssh -min web01",
		"sleep 1; ssh web01", "ssh -t root@web01", "sudo ssh web01", "ssh web01 > log", `\ssh web01`, "ssh web01 | tee x",
		"sudo -E ssh web01", "sudo -u admin ssh web01", "nice -n 5 ssh web01", "ssh -t web01 bash", "ssh -t db01 sudo su -"} {
		if !interactiveSSH(l) {
			t.Errorf("접속으로 봐야 함: %s", l)
		}
	}
	for _, l := range []string{"ssh web01 uptime", "ssh web01 'ls -l'", "ssh -N -L 1:a:2 web01", "cat x | ssh web01",
		"ssh web01 < script.sh", `echo "ssh web01"`, "ssh-keygen -R web01", "grep ssh x", "ssh -t web01 top", "ssh web01 bash -c ls", "sudo -u a ssh h uptime"} {
		if interactiveSSH(l) {
			t.Errorf("접속이 아님: %s", l)
		}
	}
}

func TestLkMixed(t *testing.T) {
	for _, l := range []string{"lk a; rm x", "lk a && ls", "lk a | cat", "lk a || ls", "sleep 1; lk a", "lk a;", "(lk a; ls)"} {
		if !lkMixed(l) {
			t.Errorf("섞인 lk: %s", l)
		}
	}
	for _, l := range []string{"lk a", "lk -s", `echo "x; lk"`, "ls; echo lk", "lk a > f"} {
		if lkMixed(l) {
			t.Errorf("섞이지 않음: %s", l)
		}
	}
}

func TestIsBlockForms(t *testing.T) {
	for _, l := range []string{"if ($x == 1) then # 주석", "if (-e f) then", "while (1)", "while (($i < 5) && ($j > 0))", "foreach f (a b)", "switch ($x)", `rm -rf \`, "cat << EOF", "cat <<'EOF'"} {
		if !isBlock([]string{l}) {
			t.Errorf("블록: %s", l)
		}
	}
	for _, l := range []string{"while read x; do echo $x; done", "for x in a b; do echo $x; done", "if [ -f x ]; then echo y; fi",
		"cat <<< hi", "echo $((1<<2))", "while ((i<3)); do i=$((i+1)); done", "echo then", "if (-e f) echo y"} {
		if isBlock([]string{l}) {
			t.Errorf("블록 아님: %s", l)
		}
	}
	if got := logicalLines([]string{`rm -rf \`, "/", "ls"}); len(got) != 2 || strings.Join(strings.Fields(got[0]), " ") != "rm -rf /" {
		t.Errorf("이어 쓴 줄: %q", got)
	}
}

func TestShadowedVar(t *testing.T) {
	s := &Session{}
	s.trackSet("set HOST=web01; @ n = 1; set d = /tmp")
	for _, l := range []string{"ssh $HOST uptime 2>&1", "echo ${d}/x 2>/dev/null", "echo $(echo $n)"} {
		if shadowedVar(l, s.setVars) == "" {
			t.Errorf("막아야 함: %s", l)
		}
	}
	for _, l := range []string{"for d in a b; do echo $d; done", "read HOST; echo $HOST", "echo $PATH 2>&1", "d=/x; echo $d"} {
		if n := shadowedVar(l, s.setVars); n != "" {
			t.Errorf("오탐 %s: %s", n, l)
		}
	}
	s.trackSet("foreach USER (a b)")
	s.trackSet("if (1) set TERM=x")
	if !s.setVars["USER"] || !s.setVars["TERM"] || s.setVars["a"] {
		t.Errorf("foreach·한 줄 if: %v", s.setVars)
	}
	s.trackSet("unset d")
	if s.setVars["d"] || !s.setVars["HOST"] {
		t.Error("unset")
	}
}
