package main

import (
	"strings"
	"testing"
)

// The built-in catalogue (recommend.default.conf) is what users see on the deploy
// branch without a recommend.conf, so its content is tested like code.

func builtinTools(t *testing.T) []Tool {
	t.Helper()
	tools, warns := parseRecText(defaultRec, builtinLabel)
	if len(warns) != 0 {
		t.Fatalf("built-in catalogue warnings: %q", warns)
	}
	return tools
}

// Every option word in a command has an O line, in the tool itself or in the tool
// that the command runs (gossh in another tool's task), so the detail pane explains
// every option the user copies.
func TestCatalogOptionsExplained(t *testing.T) {
	tools := builtinTools(t)
	for ti := range tools {
		tl := &tools[ti]
		for _, tk := range tl.Tasks {
			got := map[string]bool{}
			for _, o := range taskOpts(tools, tl, &tk) {
				got[o.Flag] = true
			}
			for _, a := range tk.A {
				for _, w := range commandWords(a) {
					if len(w) < 2 || w[0] != '-' {
						continue
					}
					f := w
					if i := strings.IndexByte(f, '='); i > 0 {
						f = f[:i]
					}
					if !got[f] {
						t.Errorf("[%s] %q: option %s has no O line", tl.Name, tk.Q, f)
					}
				}
			}
		}
	}
}

// Every tool has keywords and at least two tasks, and every task has a command.
func TestCatalogShape(t *testing.T) {
	tools := builtinTools(t)
	if len(tools) < 19 {
		t.Fatalf("tools %d, want every HPC/공통 project (19)", len(tools))
	}
	seenQ := map[string]string{}
	for _, tl := range tools {
		if len(tl.K) == 0 {
			t.Errorf("[%s] has no tool K line", tl.Name)
		}
		if len(tl.Tasks) < 2 {
			t.Errorf("[%s] has %d tasks, want 2 or more", tl.Name, len(tl.Tasks))
		}
		for _, tk := range tl.Tasks {
			if len(tk.A) == 0 || len(tk.D) == 0 {
				t.Errorf("[%s] %q needs A and D lines", tl.Name, tk.Q)
			}
			if prev, ok := seenQ[tk.Q]; ok {
				t.Errorf("Q %q in [%s] and [%s]", tk.Q, prev, tl.Name)
			}
			seenQ[tk.Q] = tl.Name
		}
	}
}

// The user's example question finds the gossh grouping task in the top 3, with the
// -w and -b option descriptions.
func TestCatalogExampleQuestion(t *testing.T) {
	useBuiltin(t)
	r := LoadRec("/nonexistent/recommend.conf", &Conf{})
	hits := buildQIndex(r).Search("1000대 서버에 대한 ldap설정파일을 그룹별로 확인하려면 어떻게 해야해?", 3)
	for _, h := range hits {
		tl := &r.Tools[h.Tool]
		tk := &tl.Tasks[h.Task]
		if tl.Name != "gossh" || !hasOptionWord(commandWords(tk.A[0]), "-b") {
			continue
		}
		flags := map[string]bool{}
		for _, o := range taskOpts(r.Tools, tl, tk) {
			flags[o.Flag] = true
		}
		if !flags["-w"] || !flags["-b"] {
			t.Fatalf("options of %q: %v", tk.Q, flags)
		}
		return
	}
	var got []string
	for _, h := range hits {
		got = append(got, r.Tools[h.Tool].Name+": "+r.Tools[h.Tool].Tasks[h.Task].Q)
	}
	t.Fatalf("no gossh -b task in the top 3: %q", got)
}

// A gossh command in another tool's task shows the gossh option descriptions, and
// words after a pipe (sort -u) or inside quotes (yum -y) are not options.
func TestTaskOptsOtherTool(t *testing.T) {
	tools := []Tool{
		{Name: "gossh", Opts: []Opt{{"-w", "hosts"}, {"-u", "user"}, {"-script", "raw"}, {"-y", "x"}}},
		{Name: "ldap_check", Opts: []Opt{{"-v", "verbose"}}},
	}
	tk := &Task{A: []string{`gossh -script -w h.txt "bash /a/ldap_check.sh -v" | sort -u > ng.txt`, `gossh -w h "yum -y update"`}}
	o := taskOpts(tools, &tools[1], tk)
	if len(o) != 2 || o[0].Flag != "-w" || o[1].Flag != "-script" {
		t.Fatalf("got %+v", o)
	}
	if n := commandName(commandWords("AWX_AUTO=1 bash /x/01.AWX.sh -a")); n != "01.AWX" {
		t.Fatalf("command name %q", n)
	}
}
