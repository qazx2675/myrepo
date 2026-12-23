package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 코드 리뷰에서 나온 문제의 재현 시험이다. 번호는 리뷰 번호다.

func statuses(rs []ResultRow) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Status+" "+r.Item+" "+r.Value)
	}
	return strings.Join(out, "\n")
}

func TestReviewAnalyze(t *testing.T) {
	runCases(t, []ruleCase{
		{"1-break-flag", `bad=0
[ -f /etc/a ] || bad=1
for s in s1 s2; do
  if ! systemctl is-active $s; then bad=1; break; fi
done
[ $bad -eq 1 ] && echo "FAIL x"`, `x | /etc/a | 있음
x | systemctl is-active s1 | active
x | systemctl is-active s2 | active`},
		{"1-found-break", `found=0
for f in /etc/a /etc/b; do
  if [ -f $f ]; then found=1; break; fi
done
[ $found -eq 0 ] && echo "FAIL x"`, `x | /etc/a, /etc/b | /etc/a: 있음 또는 /etc/b: 있음`},
		{"1-continue-flag", `bad=0
for s in s1 s2; do
  systemctl is-active $s && continue
  bad=1
done
[ $bad -eq 1 ] && echo "FAIL x"`, `x | systemctl is-active s1 | active
x | systemctl is-active s2 | active`},
		{"1-return-flag", `bad=0
chk() {
  if [ ! -f /etc/a ]; then bad=1; return; fi
  [ -f /etc/b ] || bad=1
}
chk
[ $bad -eq 1 ] && echo "FAIL x"`, `x | /etc/a | 있음
x | /etc/b | 있음`},
		{"1-while-break", `bad=0
while read l; do
  if [ ! -f /etc/a ]; then bad=1; break; fi
done < /etc/list
[ $bad -eq 1 ] && echo "FAIL x"`, `x | /etc/a | 있음`},
		{"4-var", `FAIL=0
[ -f /etc/a ] || FAIL=1
[ $FAIL -eq 1 ] && echo "FAIL x"`, `x | /etc/a | 있음`},
		{"4-func", `FAIL() { echo "FAIL $1"; }
[ -f /etc/a ] || FAIL nofile`, `nofile | /etc/a | 있음`},
		{"5-args", `chk() { for s in "$@"; do systemctl is-active $s || echo "FAIL $s"; done; }
chk sshd chronyd`, `sshd | systemctl is-active sshd | active
chronyd | systemctl is-active chronyd | active`},
		{"5-pass", `one() { systemctl is-active $1 || echo "FAIL $1"; systemctl is-active $2 || echo "FAIL $2"; }
all() { one "$@"; }
all sshd chronyd`, `sshd | systemctl is-active sshd | active
chronyd | systemctl is-active chronyd | active`},
		{"5-many", `chk() { for s in $@; do [ -f /etc/$s ] || echo "FAIL $s"; done; }
chk a b c d e f g h i j`, `a | /etc/a | 있음
b | /etc/b | 있음
c | /etc/c | 있음
d | /etc/d | 있음
e | /etc/e | 있음
f | /etc/f | 있음
g | /etc/g | 있음
h | /etc/h | 있음
i | /etc/i | 있음
j | /etc/j | 있음`},
		{"6-width", `[ -f /etc/a ] || printf "%-8s%s\n" FAIL chrony`, `chrony | /etc/a | 있음`},
		{"8-repeat", `[ -f /etc/a ] || printf '%s\n' "FAIL a missing" "FAIL b skipped"`, `a | /etc/a | 있음
b | /etc/a | 있음`},
	})
}

func TestReviewMatch(t *testing.T) {
	limits := `a=$(ulimit -n); b=$(ulimit -u)
[ "$a" = 65536 ] || echo "FAIL limits nofile $a"
[ "$b" = 4096 ] || echo "FAIL limits nproc $b"`
	same := `v=$(cat /etc/$1); [ "$v" = 1 ] || echo "FAIL ulimit $v"`
	for _, c := range []struct {
		name, out, want string
		srcs            []string
	}{
		{"2-second", "FAIL limits nproc 100", "OK limits -\nFAIL limits 100", []string{limits}},
		{"2-both", "FAIL limits nofile 1\nFAIL limits nproc 2", "FAIL limits 1\nFAIL limits 2", []string{limits}},
		{"3-both", "FAIL ulimit 1\nFAIL ulimit 2", "FAIL ulimit 1\nFAIL ulimit 2", []string{same, same}},
		{"3-one", "FAIL ulimit 1", "? ulimit 1\n? ulimit 1", []string{same, same}},
		{"flag-causes", "FAIL x", "? x -\n? x -", []string{"b=0\n[ -f /etc/a ] || b=1\n[ -f /etc/b ] || b=1\n[ $b -eq 1 ] && echo \"FAIL x\""}},
		{"6-pad", "FAIL   chrony inactive", "FAIL chrony inactive",
			[]string{"s=$(systemctl is-active chronyd)\n[ \"$s\" = active ] || printf \"%-6s %s %s\\n\" FAIL chrony \"$s\""}},
		{"7-percent", "FAIL disk 90% 95", "FAIL disk 95",
			[]string{"v=$(cat /etc/a)\n[ \"$v\" = 1 ] || printf 'FAIL disk 90%% %s\\n' \"$v\""}},
		{"8-second", "FAIL b skipped", "OK a -\nFAIL b -",
			[]string{`[ -f /etc/a ] || printf '%s\n' "FAIL a missing" "FAIL b skipped"`}},
		{"9-syntax", "FAIL x 1", "? s1 -\nFAIL 연결 안 됨 FAIL x 1", []string{"if then fi ("}},
		{"10-generic", "FAIL ntp_drift 3.2s", "? ? -\nFAIL 연결 안 됨 FAIL ntp_drift 3.2s",
			[]string{"fail() { echo \"FAIL $1\"; }\nwhile read x; do [ -f \"$x\" ] || fail \"$x\"; done < /etc/list"}},
		{"12-late-value", "OK\nINFO kernel 4.18", "OK s1 4.18", []string{"echo OK\nv=$(uname -r)\necho \"INFO kernel $v\""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var its []Item
			for i, s := range c.srcs {
				its = append(its, mkItem(i+1, "check_s"+string(rune('1'+i))+".sh", s, nil))
			}
			if got := statuses(MatchResult(c.out, its)); got != c.want {
				t.Errorf("\ngot:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
	miss := Item{Entry: Entry{No: 1, Name: "check_x.sh", Err: "파일 없음: /x"}}
	if r := MatchResult("FAIL x 1", []Item{miss}); r[0].Status != "?" || !strings.Contains(r[0].Where, "파일 없음") {
		t.Errorf("9-missing %+v", r)
	}
	for _, l := range strings.Split(strings.TrimSpace(ResultTSV(MatchResult("FAIL ntp\tdrift\t3.2s", nil))), "\n") {
		if strings.Count(l, "\t") != 3 {
			t.Errorf("11-tab %q", l)
		}
	}
}

func TestReviewList(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "check_a.sh"), []byte("echo OK\n"), 0o644)
	run := filepath.Join(d, "run.txt")
	for _, l := range []string{"bash -x check_a.sh pd", "/bin/bash check_a.sh pd", "bash -o pipefail -e check_a.sh pd", "sh -- check_a.sh pd"} {
		os.WriteFile(run, []byte(l+"\n"), 0o644)
		es, err := LoadList(run, d)
		if err != nil || len(es) != 1 || es[0].Err != "" || es[0].Name != "check_a.sh" || len(es[0].Args) != 1 {
			t.Errorf("13 %q: %+v %v", l, es, err)
		}
	}
	euc := "\xc4\xbf\xb3\xce" // 커널
	for _, c := range [][2]string{
		{"FAIL 커널 4.18\nFAIL " + euc + " 5", "FAIL 커널 4.18\nFAIL 커널 5"},
		{euc + "\n" + euc, "커널\n커널"},
	} {
		if got := DecodeText([]byte(c[0])); got != c[1] {
			t.Errorf("14 got %q want %q", got, c[1])
		}
	}
	if got := DecodeText([]byte("FAIL 커널 4.18\nFAIL 메모\xeb\xa6")); !strings.HasPrefix(got, "FAIL 커널 4.18\nFAIL 메모") {
		t.Errorf("14-cut %q", got)
	}
}

func TestReviewStatus(t *testing.T) {
	u := &ui{rows: []ResultRow{{Status: "OK", No: 1}, {Status: "?", No: 1}, {Status: "OK", No: 1}, {Status: "?", No: 2}, {Status: "FAIL", No: 2}, {Status: "?", No: 2}}}
	if u.status(1) != "?" || u.status(2) != "FAIL" {
		t.Errorf("%q %q", u.status(1), u.status(2))
	}
}
