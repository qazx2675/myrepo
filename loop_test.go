package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// inLab makes a work directory with stub commands, and skips the test without bash and tcsh.
func inLab(t *testing.T) {
	t.Helper()
	for _, p := range []string{"bash", "tcsh"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skip(p + " is not installed")
		}
	}
	old, _ := os.Getwd()
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	typedFile = ""
	t.Cleanup(func() { os.Chdir(old) })
	os.Mkdir("bin", 0o755)
	stub := func(name, text string) { write(t, "bin/"+name, "#!/bin/bash\n"+text); os.Chmod("bin/"+name, 0o755) }
	stub("nslookup", `echo "Server:		10.0.0.1"; echo "Address:	10.0.0.1#53"; echo
case $1 in
node0[0-9]*|node1) echo "Non-authoritative answer:"; echo "Name:	$1"; echo "Address: 10.0.0.1${1#node}"; echo "Name:	$1"; echo "Address: 10.9.9.9";;
*) echo "** server can't find $1: NXDOMAIN"; exit 1;;
esac
`)
	// The login shell of the "remote" server is $LOGIN. Standard input goes to the command.
	stub("ssh", `"$LOGIN" -c "${@: -1}"`)
	stub("gossh", `[ "$1" = -b ] && shift
for h in $(cat "$2"); do "$LOGIN" -c "$3" </dev/null | sed "s/^/$h: /"; done`)
	t.Setenv("PATH", filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
	t.Setenv("LOGIN", "tcsh")
}

func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, script string) string {
	t.Helper()
	out, _ := exec.Command("bash", "-c", script).CombinedOutput()
	return strings.TrimRight(string(out), "\n")
}

func build(t *testing.T, s LoopSpec) LoopResult {
	t.Helper()
	r, err := BuildLoop(s)
	if err != nil {
		t.Fatalf("%+v: %v", s, err)
	}
	for _, c := range r.Check {
		if out, err := exec.Command("bash", "-n", "-c", c).CombinedOutput(); err != nil {
			t.Fatalf("bash -n: %s\n%s", out, c)
		}
	}
	if strings.Contains(r.Text+r.FirstText, "while") {
		t.Fatalf("while in %s", r.Text)
	}
	return r
}

func TestPlanForm(t *testing.T) {
	inLab(t)
	write(t, "hosts.txt", "# list\nnode01\n\nnode02\nweb3\n")
	filter := `awk '/^Name:/{f=1} f&&/^Address/{print $2; exit}'`
	want := `for h in $(grep -v '^#' hosts.txt); do
  r=$(nslookup "$h" | awk '/^Name:/{f=1} f&&/^Address/{print $2; exit}')
  echo "$h ${r:-조회실패}"
done`
	s := templateFromFilter("nslookup node01", filter, "node01")
	r := build(t, s)
	if r.Text != want {
		t.Fatalf("got:\n%s", r.Text)
	}
	if got := run(t, r.Text); got != "node01 10.0.0.101\nnode02 10.0.0.102\nweb3 조회실패" {
		t.Fatal(got)
	}
	if got := run(t, r.FirstText); got != "node01 10.0.0.101" {
		t.Fatal(got)
	}
	// operator with a tcsh login shell
	write(t, "loop.sh", r.Text)
	if out, _ := exec.Command("tcsh", "-c", "bash loop.sh").CombinedOutput(); string(out) != run(t, r.Text)+"\n" {
		t.Error(string(out))
	}
	plain := build(t, LoopSpec{Template: tplHosts, Fields: map[string]string{"command": "echo {}", "filter": "", "output": ""}})
	if plain.Text != "for h in $(grep -v '^#' hosts.txt); do\n  echo \"$h\"\ndone" {
		t.Fatal(plain.Text)
	}
	s.Fields["empty"] = "it's $x \"`}"
	if got := run(t, build(t, s).Text); !strings.HasSuffix(got, "web3 it's $x \"`}") {
		t.Fatal(got)
	}
	s.Fields["output"], s.Fields["empty"] = "", "-"
	if got := run(t, build(t, s).Text); got != "10.0.0.101\n10.0.0.102\n-" {
		t.Fatal(got)
	}
}

// TestMatrix runs each template with each condition, here and as a remote loop with a tcsh login shell.
func TestMatrix(t *testing.T) {
	inLab(t)
	write(t, "hosts.txt", "a1\na2\na3\n")
	write(t, "a1", "")
	write(t, "a3", "")
	write(t, "src", "a1\n\na2\na3\n")
	os.Mkdir("d", 0o755)
	for _, n := range []string{"a1", "a2", "a3"} {
		write(t, "d/"+n, "")
	}
	cwd, _ := os.Getwd()
	// Each template gives three values.
	tpl := map[string]struct {
		f    map[string]string
		pre  string
		echo string
	}{
		tplCount:  {map[string]string{"start": "1", "end": "3", "command": "echo do {}"}, "", "do "},
		tplRange:  {map[string]string{"prefix": "a", "range": "1-3", "command": "echo do {}"}, "a", "do "},
		tplHosts:  {map[string]string{"command": "echo {}", "filter": "sed 's/^/do /'", "output": "<결과>"}, "a", "do "},
		tplValues: {map[string]string{"values": "a1 a2 a3", "command": "echo do {}"}, "a", "do "},
		tplFiles:  {map[string]string{"pattern": "d/*", "command": "echo do {}"}, "d/a", "do "},
		tplVals:   {map[string]string{"source": "cat src", "filter": "grep -v x", "command": "echo do {}"}, "a", "do "},
		tplRetry:  {map[string]string{"count": "3", "delay": "0", "command": "echo do {}; false"}, "", "do "},
	}
	for id, c := range tpl {
		v := func(n int) string { return c.pre + fmt.Sprint(n) }
		do := func(n ...int) string {
			s := ""
			for i := 1; i <= 3; i++ {
				word := "no "
				for _, k := range n {
					if k == i {
						word = "do "
					}
				}
				s += word + v(i) + "\n"
			}
			return strings.TrimSpace(s)
		}
		test2 := "[ {} != " + v(2) + " ]" // false for value 2 only
		conds := []struct {
			id   string
			args map[string]string
			want string
		}{
			{"", nil, do(1, 2, 3)},
			{condOK, map[string]string{"check": test2, "else": `echo "no {}"`}, do(1, 3)},
			{condFail, map[string]string{"check": test2, "else": `echo "no {}"`}, do(2)},
			{condWord, map[string]string{"check": "echo x{}x; echo y", "word": v(2) + "x", "else": "echo no {};"}, do(2)},
			{condNumber, map[string]string{"check": `echo {} | tr -dc 0-9`, "op": ">=", "number": "2", "else": "echo no {}"}, do(2, 3)},
			{condExists, map[string]string{"path": strings.ReplaceAll(cwd+"/{}", "/{}", map[bool]string{true: "/a{}", false: "/{}"}[c.pre == ""]), "else": "echo no {}"}, do(1, 3)},
			{condSkip, map[string]string{"value": v(2)}, "do " + v(1) + "\ndo " + v(3)},
		}
		if id == tplFiles {
			conds[5].args["path"], conds[5].want = cwd+"/{}x", do()
		}
		for _, k := range conds {
			for _, remote := range []string{"", "srv"} {
				s := LoopSpec{Template: id, Fields: c.f, Cond: k.id, CondArgs: k.args, Remote: remote}
				r := build(t, s)
				if got := run(t, r.Text); got != k.want {
					t.Errorf("%s/%s remote=%q\n%s\ngot:\n%s\nwant:\n%s", id, k.id, remote, r.Text, got, k.want)
				}
				first := strings.SplitN(k.want, "\n", 2)[0]
				if got := run(t, r.FirstText); got != first {
					t.Errorf("%s/%s remote=%q first\n%s\ngot:\n%s", id, k.id, remote, r.FirstText, got)
				}
			}
		}
	}
}

func TestCounts(t *testing.T) {
	inLab(t)
	lines := func(s LoopSpec) []string { return strings.Split(run(t, build(t, s).Text), "\n") }
	if got := lines(LoopSpec{Template: tplCount, Fields: map[string]string{"command": "echo {}"}}); len(got) != 11 || got[0] != "0" || got[10] != "10" {
		t.Error(got)
	}
	for in, want := range map[string]string{"001-050": "001 050 50", "1-50": "1 50 50", "08-10": "08 10 3"} {
		for _, s := range []LoopSpec{
			{Template: tplRange, Fields: map[string]string{"range": in, "command": "echo {}"}},
			{Template: tplLines, Fields: map[string]string{"range": in, "text": "{}"}},
		} {
			got := lines(s)
			if g := fmt.Sprint(got[0], " ", got[len(got)-1], " ", len(got)); g != want {
				t.Errorf("%s: %s", in, g)
			}
			if g := run(t, build(t, s).FirstText); g != got[0] {
				t.Errorf("first %s: %s", in, g)
			}
		}
	}
	if got := lines(LoopSpec{Template: tplLines, Fields: map[string]string{"range": "1-1", "text": `a"$x{}_{} 가{}나`}}); got[0] != `a"$x1_1 가1나` {
		t.Error(got)
	}
	for _, s := range []LoopSpec{
		{Template: tplValues, Fields: map[string]string{"values": "", "command": "echo {}"}},
		{Template: tplFiles, Fields: map[string]string{"pattern": "none/*.log", "command": "echo {}"}},
		{Template: tplVals, Fields: map[string]string{"source": "true", "command": "echo {}"}},
	} {
		r := build(t, s)
		if got := run(t, r.Text) + run(t, r.FirstText); got != "" {
			t.Error(s.Template, got)
		}
	}
}

func TestValuesStayWhole(t *testing.T) {
	inLab(t)
	os.Mkdir("my dir", 0o755)
	write(t, "my dir/x y.log", "")
	write(t, "src", "a b\n*\n")
	for _, s := range []LoopSpec{
		{Template: tplValues, Fields: map[string]string{"values": `"a b" * 'it"s'`, "command": "printf '<%s>' {}"}},
		{Template: tplVals, Fields: map[string]string{"source": "cat src; echo 'it\"s'", "command": "printf '<%s>' {}"}},
	} {
		if got := run(t, build(t, s).Text); got != `<a b><*><it"s>` {
			t.Error(s.Template, got)
		}
	}
	if got := run(t, build(t, LoopSpec{Template: tplFiles, Fields: map[string]string{"pattern": "my dir/*.{log,txt}", "command": "ls {}"}}).Text); got != "my dir/x y.log" {
		t.Error(got)
	}
}

func TestNumber(t *testing.T) {
	inLab(t)
	s := LoopSpec{Template: tplValues, Fields: map[string]string{"values": `95 40% "" 10`, "command": "echo big {}"},
		Cond: condNumber, CondArgs: map[string]string{"check": "echo {}", "op": ">=", "number": "90"}}
	want := "big 95\n40%: 정수가 아닌 값이라 건너뜁니다: '40%'\n: 정수가 아닌 값이라 건너뜁니다: ''"
	if got := run(t, build(t, s).Text); got != want {
		t.Error(got)
	}
}

func TestRetry(t *testing.T) {
	inLab(t)
	f := map[string]string{"count": "5", "delay": "0", "command": "echo {}; [ {} = 3 ]"}
	if got := run(t, build(t, LoopSpec{Template: tplRetry, Fields: f}).Text); got != "1\n2\n3" {
		t.Error(got)
	}
	f["command"] = "echo {}; false"
	if got := run(t, build(t, LoopSpec{Template: tplRetry, Fields: f}).Text); got != "1\n2\n3\n4\n5" {
		t.Error(got)
	}
}

func TestGossh(t *testing.T) {
	inLab(t)
	write(t, "hosts.txt", "n1\nn2\n")
	write(t, "f1", "")
	cwd, _ := os.Getwd()
	for _, login := range []string{"bash", "tcsh"} {
		t.Setenv("LOGIN", login)
		for _, c := range []struct {
			cond, want string
			args       map[string]string
		}{
			{"", "it's \"$5\" a!b", nil},
			{condOK, "it's \"$5\" a!b", map[string]string{"check": "true 2>&1"}},
			{condOK, "no!", map[string]string{"check": "! true", "else": "echo 'no!'"}},
			{condFail, "it's \"$5\" a!b", map[string]string{"check": "false;"}},
			{condWord, "it's \"$5\" a!b", map[string]string{"check": "echo a; echo 'x.y'", "word": "x.y"}},
			{condWord, "no", map[string]string{"check": "echo xzy", "word": "x.y", "else": "echo no"}},
			{condNumber, "no", map[string]string{"check": "echo 5", "op": ">", "number": "5", "else": "echo no"}},
			{condNumber, "정수가 아닌 값이라 건너뜁니다: '40%'", map[string]string{"check": "echo 40%", "op": ">", "number": "5"}},
			{condExists, "it's \"$5\" a!b", map[string]string{"path": cwd + "/f1"}},
		} {
			r := build(t, LoopSpec{Template: tplGossh, Cond: c.cond, CondArgs: c.args,
				Fields: map[string]string{"command": `echo "it's" '"$5" a!b'`, "group": "y"}})
			if strings.Contains(r.Text, "\n") || len(r.Warnings) == 0 {
				t.Errorf("%q %v", r.Text, r.Warnings)
			}
			if got := run(t, r.Text); got != "n1: "+c.want+"\nn2: "+c.want {
				t.Errorf("%s/%s\n%s\n%s", login, c.cond, r.Text, got)
			}
			if got := run(t, r.FirstText); got != "n1: "+c.want {
				t.Errorf("first %s/%s\n%s\n%s", login, c.cond, r.FirstText, got)
			}
		}
	}
	if text, warn := gosshCommand("my hosts", "uptime"); text != "gossh -w 'my hosts' 'uptime'" || warn != nil {
		t.Error(text, warn)
	}
}

func TestErrors(t *testing.T) {
	inLab(t)
	write(t, "hosts.txt", "a1\n")
	for _, s := range []LoopSpec{
		{Template: "x"},
		{Template: tplCount, Fields: map[string]string{"start": "5", "end": "1", "command": "echo"}},
		{Template: tplCount, Fields: map[string]string{"end": "1;reboot", "command": "echo"}},
		{Template: tplHosts, Fields: map[string]string{"command": "awk '{}'"}},
		{Template: tplHosts, Fields: map[string]string{"command": ""}},
		{Template: tplHosts, Fields: map[string]string{"command": "echo 'a"}},
		{Template: tplHosts, Fields: map[string]string{"command": "echo a # b"}},
		{Template: tplGossh, Fields: map[string]string{"command": "a"}, Cond: condSkip, CondArgs: map[string]string{"value": "a"}},
		{Template: tplLines, Cond: condOK},
	} {
		if r, err := BuildLoop(s); err == nil || !strings.ContainsAny(err.Error(), "가을를다오") {
			t.Errorf("%+v: %v %q", s, err, r.Text)
		}
	}
	// The heredoc end does not occur in the loop.
	r := build(t, LoopSpec{Template: tplCount, Fields: map[string]string{"end": "0", "command": "echo EOF EOF1"}, Remote: "srv"})
	if !strings.Contains(r.Text, "<<'EOF2'\n") || run(t, r.Text) != "EOF EOF1" {
		t.Error(r.Text)
	}
	// A command that reads its input does not consume the script.
	r = build(t, LoopSpec{Template: tplVals, Fields: map[string]string{"source": "cat; echo v", "command": "cat; echo {}"}, Remote: "srv"})
	if run(t, r.Text) != "v" {
		t.Error(r.Text)
	}
}
