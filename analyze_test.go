package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func demo(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("demo", "scripts", "check_"+name+".sh"))
	if err != nil {
		t.Fatal(err)
	}
	return DecodeText(b)
}

// rows 는 체크를 "항목 | 대상 | 기준" 으로 적는다.
func rows(a Analysis) string {
	var out []string
	for _, c := range a.Checks {
		out = append(out, c.Item+" | "+c.Target+" | "+c.Std)
	}
	return strings.Join(out, "\n")
}

func texts(rs []Ref) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Text)
	}
	return strings.Join(out, "\n")
}

func TestDemo(t *testing.T) {
	for _, c := range []struct {
		name string
		want Check
	}{
		{"selinux", Check{"selinux", "/etc/selinux/config", "SELINUX=disabled", 4, false, ""}},
		{"chrony", Check{"chrony", "systemctl is-active chronyd", "active", 3, false, ""}},
		{"ulimit", Check{"ulimit", "/etc/security/limits.conf", "nofile>=65536", 5, false, ""}},
		{"ldap", Check{"ldap_site", "/etc/sssd/sssd.conf", "ldap_uri 값 있음", 4, false, ""}},
		{"kdump", Check{"kdump", "/sys/kernel/kexec_crash_size", "?get_kdump_size", 4, true, ""}},
	} {
		a := Analyze(demo(t, c.name), nil)
		if len(a.Checks) == 1 {
			if a.Checks[0].Msg == "" {
				t.Errorf("%s: 문구 없음", c.name)
			}
			a.Checks[0].Msg = ""
		}
		if a.Err != "" || len(a.Checks) != 1 || a.Checks[0] != c.want {
			t.Errorf("%s: err=%q got %+v want %+v", c.name, a.Err, a.Checks, c.want)
		}
	}
}

func TestDemoRefs(t *testing.T) {
	a := Analyze(demo(t, "selinux"), nil)
	if len(a.Files) != 1 || a.Files[0] != (Ref{"/etc/selinux/config", 2, false}) {
		t.Errorf("files %+v", a.Files)
	}
	if len(a.Cmds) != 1 || a.Cmds[0] != (Ref{"grep, cut", 3, false}) {
		t.Errorf("cmds %+v", a.Cmds)
	}
	if len(a.Stds) != 1 || a.Stds[0] != (Ref{"SELINUX=disabled", 4, false}) {
		t.Errorf("stds %+v", a.Stds)
	}
	if texts(a.Msgs) != "OK\nFAIL selinux <값>" {
		t.Errorf("msgs %+v", a.Msgs)
	}
	if got := texts(Analyze(demo(t, "chrony"), nil).Cmds); got != "systemctl is-active chronyd" {
		t.Errorf("chrony cmds %q", got)
	}
	if got := texts(Analyze(demo(t, "ulimit"), nil).Files); got != "/etc/security/limits.conf" {
		t.Errorf("ulimit files %q", got)
	}
	if got := texts(Analyze(demo(t, "ldap"), nil).Msgs); got != "FAIL ldap_site empty\nINFO ldap <값>" {
		t.Errorf("ldap msgs %q", got)
	}
	if got := texts(Analyze(demo(t, "kdump"), nil).Cmds); got != "get_kdump_size, uname\ncat" {
		t.Errorf("kdump cmds %q", got)
	}
}

type ruleCase struct{ name, src, want string }

func runCases(t *testing.T, cs []ruleCase) {
	t.Helper()
	for _, c := range cs {
		t.Run(c.name, func(t *testing.T) {
			a := Analyze(c.src, nil)
			if a.Err != "" {
				t.Fatal(a.Err)
			}
			if got := rows(a); got != c.want {
				t.Errorf("\ngot:\n%s\nwant:\n%s", got, c.want)
			}
			for _, k := range a.Checks {
				if k.Unknown != strings.Contains(k.Std, "?") {
					t.Errorf("Unknown 불일치 %+v", k)
				}
			}
		})
	}
}

const sel = "v=$(grep ^SELINUX= /etc/selinux/config | cut -d= -f2)\n"

func TestRules(t *testing.T) {
	runCases(t, []ruleCase{
		{"for", `for s in chronyd sshd rsyslog; do
  if [ "$(systemctl is-active $s)" != active ]; then echo "FAIL $s down"; fi
done`, `chronyd | systemctl is-active chronyd | active
sshd | systemctl is-active sshd | active
rsyslog | systemctl is-active rsyslog | active`},
		{"case", sel + `case "$v" in
  disabled|permissive) echo OK ;;
  *) echo "FAIL selinux $v" ;;
esac`, `selinux | /etc/selinux/config | SELINUX=disabled 또는 SELINUX=permissive`},
		{"case-fail-item", sel + `case $v in enforcing) echo "FAIL selinux" ;; *) echo OK ;; esac`,
			`selinux | /etc/selinux/config | SELINUX!=enforcing`},
		{"or", sel + `[ "$v" = disabled ] || echo "FAIL selinux $v"`, `selinux | /etc/selinux/config | SELINUX=disabled`},
		{"and", sel + `[ "$v" != disabled ] && echo "FAIL selinux $v"`, `selinux | /etc/selinux/config | SELINUX=disabled`},
		{"and-or", sel + `[ "$v" = disabled ] && echo OK || echo "FAIL selinux $v"`, `selinux | /etc/selinux/config | SELINUX=disabled`},
		{"grep-else", `if grep -q "^server ntp1" /etc/chrony.conf; then echo OK; else echo "FAIL ntp"; fi`,
			`ntp | /etc/chrony.conf | "^server ntp1" 있음`},
		{"grep-then", `if grep -q nfs /etc/fstab; then echo "FAIL fstab"; fi`, `fstab | /etc/fstab | "nfs" 없음`},
		{"status", `grep -q "^PermitRootLogin no" /etc/ssh/sshd_config
if [ $? -ne 0 ]; then echo "FAIL root_login"; else echo OK; fi`, `root_login | /etc/ssh/sshd_config | "^PermitRootLogin no" 있음`},
		{"status-var", `systemctl is-active chronyd > /dev/null 2>&1
rc=$?
if [ $rc -eq 0 ]; then echo OK; else echo "FAIL chrony"; fi`, `chrony | systemctl is-active chronyd | active`},
		{"func-fail", `fail() { echo "FAIL $1 $2"; }
` + sel + `[ "$v" = disabled ] || fail selinux "$v"
[ -f /etc/hosts ] || fail hosts missing`, `selinux | /etc/selinux/config | SELINUX=disabled
hosts | /etc/hosts | 있음`},
		{"de-morgan", `a=$(grep ^A= /etc/x.conf | cut -d= -f2)
b=$(grep ^B= /etc/x.conf | cut -d= -f2)
if [ "$a" = 1 ] && [ "$b" = 2 ]; then echo OK; else echo "FAIL x"; fi
if [ "$a" = 1 ] && [ "$b" = 2 ]; then echo "FAIL y"; fi`, `x | /etc/x.conf | A=1 그리고 B=2
y | /etc/x.conf | A!=1 또는 B!=2`},
		{"two-values", `if [ -f /etc/new ]; then want=1; else want=2; fi
v=$(cat /proc/sys/vm/swappiness)
[ "$v" = "$want" ] || echo "FAIL swap $v"`, `swap | /proc/sys/vm/swappiness | ?$want`},
		{"two-checks", sel + `[ "$v" = disabled ] || echo "FAIL selinux $v"
[ -d /var/crash ] || echo "FAIL crash"`, `selinux | /etc/selinux/config | SELINUX=disabled
crash | /var/crash | 있음`},
		{"no-condition", `echo "FAIL always"`, `always |  | ?조건 없음`},
		{"positional", `[ "$1" = 3 ] || echo "FAIL arg"`, `arg | ?$1 | ?[ "$1" = 3 ]`},
		{"empty", "", ""},
		{"no-fail", `cat /etc/hosts`, ""},
		{"duplicate", sel + `[ "$v" = disabled ] || echo "FAIL selinux $v"
[ "$v" = disabled ] || echo "FAIL selinux again"`, `selinux | /etc/selinux/config | SELINUX=disabled`},
		{"elif-else", sel + `if [ "$v" = disabled ]; then echo OK
elif [ "$v" = permissive ]; then echo OK
else echo "FAIL selinux"; fi`, `selinux | /etc/selinux/config | SELINUX=disabled 또는 SELINUX=permissive`},
		{"elif-fail", `f=/etc/x.conf
v=$(grep ^A= $f | cut -d= -f2)
if [ ! -f $f ]; then echo "FAIL x nofile"
elif [ "$v" != 1 ]; then echo "FAIL x $v"
else echo OK; fi`, `x | /etc/x.conf | 있음
x | /etc/x.conf | A=1`},
	})
}

func TestVariableReuse(t *testing.T) {
	runCases(t, []ruleCase{
		{"reassign", `f=/etc/a.conf
v=$(grep ^A= $f | cut -d= -f2)
[ "$v" = 1 ] || echo "FAIL a $v"
f=/etc/b.conf
v=$(grep ^B= $f | cut -d= -f2)
[ "$v" = 2 ] || echo "FAIL b $v"`, `a | /etc/a.conf | A=1
b | /etc/b.conf | B=2`},
		{"loop-counter", `i=0
while [ $i -lt 3 ]; do
  [ $i -gt 5 ] && echo "FAIL i"
  i=$((i+1))
done`, `i | ?$i | ?[ $i -gt 5 ] 아님`},
		{"eval", `want=1
eval "$(cat /etc/override)"
[ "$(cat /etc/v)" = "$want" ] || echo "FAIL v"`, `v | /etc/v | ?$want`},
		{"source", `want=1
. /opt/common/env.sh
[ "$(cat /etc/v)" = "$want" ] || echo "FAIL v"`, `v | /etc/v | ?$want`},
		{"read", `want=1
read want < /etc/want
[ "$(cat /etc/v)" = "$want" ] || echo "FAIL v"`, `v | /etc/v | ?$want`},
		{"local", `want=1
f() { local want=2; echo $want > /dev/null; }
f
[ "$(cat /etc/v)" = "$want" ] || echo "FAIL v"`, `v | /etc/v | 1`},
	})
}

func TestEnvValue(t *testing.T) {
	src := `v=$(grep ^A= $BASE/x.conf | cut -d= -f2)
[ "$v" = 1 ] || echo "FAIL x"`
	if got := rows(Analyze(src, map[string]string{"BASE": "/etc/std"})); got != "x | /etc/std/x.conf | A=1" {
		t.Error(got)
	}
	if got := rows(Analyze(src, nil)); got != "x | ?$BASE/x.conf | A=1" {
		t.Error(got)
	}
}

func TestCommands(t *testing.T) {
	a := Analyze(`#!/bin/bash
log() { echo "$1"; }
log start
/usr/bin/grep x /etc/hosts | /bin/sort
$TOOL -v
get_size 3
rpm -q "$p" kernel
`, nil)
	if got := texts(a.Cmds); got != "grep, sort\n?$TOOL\nget_size\nrpm -q kernel" {
		t.Errorf("%q", got)
	}
	if !a.Cmds[1].Unknown || a.Cmds[0].Unknown {
		t.Errorf("%+v", a.Cmds)
	}
	if got := texts(a.Files); got != "/etc/hosts" {
		t.Errorf("%q", got)
	}
}

func TestParseError(t *testing.T) {
	a := Analyze("#!/bin/bash\nf=/etc/selinux/config\ngrep x /etc/hosts >/dev/null\nif [ x ; then\n", nil)
	if !strings.HasPrefix(a.Err, "문법 오류 ") || !strings.Contains(a.Err, "행: ") {
		t.Errorf("err %q", a.Err)
	}
	if got := texts(a.Files); got != "/etc/selinux/config\n/etc/hosts" {
		t.Errorf("files %q", got)
	}
	if len(a.Checks) != 0 {
		t.Errorf("%+v", a.Checks)
	}
}

func TestCRLF(t *testing.T) {
	src := strings.ReplaceAll(demo(t, "selinux"), "\n", "\r\n")
	a := Analyze(DecodeText([]byte(src)), nil)
	if got := rows(a); got != "selinux | /etc/selinux/config | SELINUX=disabled" {
		t.Error(got)
	}
}

// 실제 스크립트에서 흔한 모양. 결과는 맞거나 ? 여야 한다.
func TestStyles(t *testing.T) {
	runCases(t, []ruleCase{
		{"backtick-legacy", "V=`cat /etc/selinux/config | grep -v ^# | grep SELINUX= | awk -F= '{print $2}'`\n" +
			`if [ x$V = xdisabled ]
then
  echo OK
else
  echo "FAIL selinux $V"
fi`, `selinux | /etc/selinux/config | SELINUX=disabled`},
		{"cat-grep-awk", `n=$(cat /etc/chrony.conf | grep -v ^# | grep maxpoll | awk '{print $2}')
if [[ $n -gt 10 ]]; then echo "FAIL maxpoll $n"; else echo "OK"; fi`, `maxpoll | /etc/chrony.conf | maxpoll<=10`},
		{"column-is-named", `n=$(grep ^server /etc/chrony.conf | awk '{print $4}')
[ "$n" = 10 ] || echo "FAIL maxpoll $n"`, `maxpoll | /etc/chrony.conf | server 4열=10`},
		{"rpm", `rpm -q sssd > /dev/null 2>&1 || echo "FAIL sssd not installed"
if rpm -q telnet &>/dev/null; then echo "FAIL telnet"; fi`, `sssd | rpm -q sssd | 설치됨
telnet | rpm -q telnet | 설치 안 됨`},
		{"rpm-count", `if [ $(rpm -qa | grep -c ^chrony) -eq 0 ]; then echo "FAIL chrony_pkg"; fi`, `chrony_pkg | rpm -qa | "^chrony" 있음`},
		{"sysctl-n", `cur=$(sysctl -n vm.swappiness)
if (( cur > 10 )); then echo "FAIL swappiness $cur"; else echo OK; fi`, `swappiness | sysctl -n vm.swappiness | <=10`},
		{"sysctl-awk", `cur=$(sysctl net.core.somaxconn | awk '{print $3}')
(( cur == 1024 )) || echo "FAIL somaxconn $cur"`, `somaxconn | sysctl net.core.somaxconn | 3열=1024`},
		{"wc", `cnt=$(ps -ef | grep chronyd | grep -v grep | wc -l)
if [ $cnt -lt 1 ]; then echo "FAIL chronyd process"; else echo OK; fi`, `chronyd | ps -ef | "chronyd" 있음`},
		{"wc-number", "cnt=`grep ^server /etc/chrony.conf | wc -l`\n" + `[ "$cnt" -ge 2 ] || echo "FAIL ntp_server $cnt"`,
			`ntp_server | /etc/chrony.conf | "^server" 줄 수>=2`},
		{"grep-c", `cnt=$(grep -c nofile /etc/security/limits.conf)
[ $cnt -ge 1 ] || echo "FAIL nofile"`, `nofile | /etc/security/limits.conf | "nofile" 있음`},
		{"ps-status", `ps -ef | grep sssd | grep -v grep > /dev/null
if [ $? != 0 ]; then echo "FAIL sssd down"; fi`, `sssd | ps -ef | "sssd" 있음`},
		{"flag-string", `RESULT=OK
` + sel + `if [ "$v" != disabled ]; then
  RESULT=FAIL
fi
[ -f /etc/hosts ] || RESULT=FAIL
echo "$RESULT selinux $v"`, `selinux | /etc/selinux/config | SELINUX=disabled
selinux | /etc/hosts | 있음`},
		{"flag-default-fail", `r=FAIL
` + sel + `if [ "$v" = disabled ]; then r=OK; fi
echo $r selinux`, `selinux | /etc/selinux/config | SELINUX=disabled`},
		{"flag-number", `err=0
` + sel + `[ "$v" = disabled ] || err=1
for s in chronyd sssd; do
  systemctl is-active $s >/dev/null || err=$((err+1))
done
if [ $err -gt 0 ]; then echo "FAIL base"; else echo OK; fi`, `base | /etc/selinux/config | SELINUX=disabled
base | systemctl is-active chronyd | active
base | systemctl is-active sssd | active`},
		{"flag-eq-0-else", `ret=0
grep -q ldap /etc/nsswitch.conf || ret=1
if [ $ret -eq 0 ]; then echo OK; else echo "FAIL nsswitch"; fi`, `nsswitch | /etc/nsswitch.conf | "ldap" 있음`},
		{"flag-message", `msg="OK"
` + sel + `[ "$v" = disabled ] || msg="FAIL selinux $v"
echo "$msg"`, `selinux | /etc/selinux/config | SELINUX=disabled`},
		{"flag-in-while", `err=0
while read h; do
  grep -q "$h" /etc/hosts || err=1
done < /opt/std/hosts.txt
[ $err -eq 1 ] && echo "FAIL hosts"`, `hosts | /etc/hosts | ?grep -q "$h" /etc/hosts`},
		{"early-ok-exit", sel + `if [ "$v" = disabled ]; then
  echo OK
  exit 0
fi
echo "FAIL selinux $v"
exit 1`, `selinux | /etc/selinux/config | SELINUX=disabled`},
		{"early-skip", `f=/etc/x.conf
[ -f $f ] || exit 0
v=$(grep ^A= $f | cut -d= -f2)
[ "$v" = 1 ] || echo "FAIL x $v"`, `x | /etc/x.conf | A=1 (조건: 대상 있음)`},
		{"root-check", `if [ $(id -u) -ne 0 ]; then echo "root only"; exit 1; fi
[ -f /etc/x ] || echo "FAIL x"`, `x | /etc/x | 있음`},
		{"nested-guard", `os=$(uname -r)
v=$(cat /etc/v)
if [[ $os == *el8* ]]; then
  if [ "$v" = 8 ]; then echo OK; else echo "FAIL v"; fi
else
  if [ "$v" = 7 ]; then echo OK; else echo "FAIL v"; fi
fi`, `v | /etc/v | 8 (조건: ?[[ $os == *el8* ]])
v | /etc/v | 7 (조건: ?[[ $os == *el8* ]] 아님)`},
		{"nested-file", `f=/etc/x.conf
if [ -f $f ]; then
  if grep -q ^A $f; then echo OK; else echo "FAIL x A"; fi
else
  echo "FAIL x nofile"
fi`, `x | /etc/x.conf | "^A" 있음
x | /etc/x.conf | 있음`},
		{"helper", `check() {
  if [ "$2" = "$3" ]; then echo "OK"; else echo "FAIL $1 $2"; fi
}
` + sel + `check selinux "$v" disabled
check chrony "$(systemctl is-active chronyd)" active`, `selinux | /etc/selinux/config | SELINUX=disabled
chrony | systemctl is-active chronyd | active`},
		{"getter", `get() { grep "^$1=" $2 | cut -d= -f2; }
v=$(get SELINUX /etc/selinux/config)
[ "$v" = disabled ] || echo "FAIL selinux $v"`, `selinux | ?get SELINUX /etc/selinux/config | ?[ "$v" = disabled ]`},
		{"whole-line", `l=$(grep ^SELINUX= /etc/selinux/config)
[ "$l" = "SELINUX=disabled" ] || echo "FAIL selinux $l"
[ -z "$l" ] && echo "FAIL selinux empty"`, `selinux | /etc/selinux/config | SELINUX=disabled
selinux | /etc/selinux/config | "^SELINUX=" 있음`},
		{"glob", `r=$(cat /etc/redhat-release)
if [[ "$r" != *"release 8"* ]]; then echo "FAIL os $r"; fi`, `os | /etc/redhat-release | ?[[ "$r" != *"release 8"* ]] 아님`},
		{"regex", `r=$(uname -r)
[[ $r =~ ^4\.18 ]] || echo "FAIL kernel $r"`, `kernel | uname -r | ?[[ $r =~ ^4\.18 ]]`},
		{"df", `u=$(df -h /var | tail -1 | awk '{print $5}' | sed 's/%//')
if [ $u -gt 80 ]; then echo "FAIL disk $u"; fi`, `disk | df -h /var | 마지막 행 5열<=80`},
		{"stat", `p=$(stat -c %a /etc/shadow)
[ "$p" = 600 ] || echo "FAIL shadow $p"`, `shadow | stat -c %a /etc/shadow | 600`},
		{"passwd-field", `s=$(grep ^root: /etc/passwd | cut -d: -f7)
[ "$s" = /bin/bash ] || echo "FAIL shell"`, `shell | /etc/passwd | root 7열=/bin/bash`},
		{"uid0", `n=$(awk -F: '$3==0{print $1}' /etc/passwd)
[ "$n" = root ] || echo "FAIL uid0 $n"`, `uid0 | /etc/passwd | "$3==0" 1열=root`},
		{"soft-hard", `h=$(awk '$2=="hard" && $3=="nofile" {print $4}' /etc/security/limits.conf)
[ "$h" -ge 65536 ] || echo "FAIL hard $h"`, `hard | /etc/security/limits.conf | hard nofile>=65536`},
		{"default-passes", `v=$(grep ^A= /etc/x | cut -d= -f2)
[ "${v:-1}" = 1 ] || echo "FAIL a"`, `a | /etc/x | A=1 또는 값 없음`},
		{"or-in-test", sel + `if [ "$v" = disabled -o "$v" = permissive ]; then echo OK; else echo "FAIL selinux"; fi`,
			`selinux | /etc/selinux/config | SELINUX=disabled 또는 SELINUX=permissive`},
		{"literal-left", sel + `[ disabled = "$v" ] || echo "FAIL selinux"`, `selinux | /etc/selinux/config | SELINUX=disabled`},
		{"two-targets", `if [ ! -f /etc/a ] || [ ! -f /etc/b ]; then echo "FAIL files"; fi`,
			`files | /etc/a, /etc/b | /etc/a: 있음 그리고 /etc/b: 있음`},
		{"two-named-targets", `a=$(grep ^A= /etc/a | cut -d= -f2)
if [ "$a" = 1 ] && grep -q y /etc/b; then echo OK; else echo "FAIL ab"; fi`, `ab | /etc/a, /etc/b | /etc/a: A=1 그리고 /etc/b: "y" 있음`},
		{"count-without-comments", `n=$(grep -v "^#" /etc/exports | wc -l)
[ $n -eq 0 ] || echo "FAIL exports"`, `exports | /etc/exports | 줄 수=0 ("^#" 제외)`},
		{"any-flag", `ok=0
[ -f /etc/a ] && ok=1
[ -f /etc/b ] && ok=1
[ $ok = 1 ] || echo "FAIL ab"`, `ab | /etc/b, /etc/a | /etc/b: 있음 또는 /etc/a: 있음`},
		{"counter", `cnt=0
for s in a b; do systemctl is-active $s || ((cnt++)); done
[ $cnt -ge 2 ] && echo "FAIL two"`, `two |  | ?[ $cnt -ge 2 ] 아님`},
		{"shared-helper-flag", `rc=0
chk() { [ "$1" = "$2" ] || rc=1; }
chk "$(cat /etc/a)" 1
chk "$(cat /etc/b)" 2
if [ $rc -ne 0 ]; then echo "FAIL ab"; else echo OK; fi`, `ab | /etc/a | 1
ab | /etc/b | 2`},
		{"set-args", `set -- 1 2
[ "$(cat /etc/v)" = "$1" ] || echo "FAIL v"`, `v | /etc/v | ?$1`},
		{"value-trimmed", `v=$(grep ^A= /etc/x | cut -d= -f2)
v=${v%%#*}
[ "$v" = 1 ] || echo "FAIL a"`, `a | ?${v%%#*} | ?[ "$v" = 1 ]`},
		{"printf-v", `w=1
printf -v w "%s" 2
[ "$(cat /etc/v)" = "$w" ] || echo "FAIL v"`, `v | /etc/v | ?$w`},
		{"assign-default", `w=$(cat /etc/w)
: ${w:=5}
[ "$w" = 5 ] || echo "FAIL w"`, `w | ?$w | ?[ "$w" = 5 ]`},
		{"side-effect", `n=1
m=$((n++))
[ "$(cat /etc/v)" = $n ] || echo "FAIL v"`, `v | /etc/v | ?$n`},
		{"counter-swapped", `n=0
[ -f /etc/a ] || n=$((n+1))
[ -f /etc/b ] || n=$((n+1))
[ 0 -lt $n ] && echo "FAIL ab"`, `ab | /etc/a | 있음
ab | /etc/b | 있음`},
		{"counter-in-command", `n=0
((n++))
[ "$(sysctl -n net.if$n.x)" = 1 ] || echo "FAIL x"`, `x | ?sysctl -n net.if$n.x | 1`},
		{"loop-read", `a=1
k=1
while read l; do
  [ $a = 2 ] && k=5
  a=2
done < /etc/f
[ "$(cat /etc/v)" = $k ] || echo "FAIL v"`, `v | /etc/v | ?$k`},
		{"loop-other-counter", `a=1
k=1
while read l; do
  n=$((k+1))
  k=7
done < /etc/f
[ "$(cat /etc/v)" = "$n" ] || echo "FAIL v"`, `v | /etc/v | ?$n`},
		{"color", `RED='\033[31m'; NC='\033[0m'
[ -f /etc/a ] || echo -e "${RED}FAIL${NC} a missing"`, `a | /etc/a | 있음`},
		{"printf", `[ -f /etc/a ] || printf "FAIL %s %s\n" afile missing`, `afile | /etc/a | 있음`},
		{"temp-file", `sysctl -a > /tmp/s.out
v=$(grep vm.swappiness /tmp/s.out | cut -d= -f2)
[ $v -le 10 ] || echo "FAIL swap $v"`, `swap | ?/tmp/s.out | vm.swappiness<=10`},
		{"echo-pipe", `l=$(grep ^SELINUX= /etc/selinux/config)
v=$(echo $l | cut -d= -f2)
[ "$v" = disabled ] || echo "FAIL selinux"`, `selinux | ?echo $l | ?[ "$v" = disabled ]`},
		{"array", `svcs=(chronyd sssd)
for s in "${svcs[@]}"; do systemctl is-enabled "$s" >/dev/null 2>&1 || echo "FAIL $s"; done`,
			`? | ?systemctl is-enabled $s | 성공`},
		{"while-read", `while read name val; do
  cur=$(sysctl -n $name)
  if [ "$cur" != "$val" ]; then echo "FAIL $name $cur"; fi
done < /opt/std/sysctl.txt`, `? | ?sysctl -n $name | ?$val`},
		{"value-changed", `v=$(uname -r | cut -d. -f1 | rev)
[ "$v" = 4 ] || echo "FAIL k"`, `k | uname -r | ?[ "$v" = 4 ]`},
		{"major", `m=$(uname -r | cut -d. -f1)
[ "$m" = 4 ] || echo "FAIL k"`, `k | uname -r | '.' 구분 1열=4`},
		{"var-both-ways", `if [ "$(hostname)" = pd01 ]; then MIN=100; else MIN=10; fi
n=$(cat /proc/sys/kernel/x)
[ $n -ge $MIN ] || echo "FAIL x $n"`, `x | /proc/sys/kernel/x | ?>=$MIN`},
		{"fail-in-subst", `out=$(if [ -f /etc/a ]; then echo OK; else echo "FAIL a"; fi)
echo "$out"`, `a |  | ?조건 확인 필요`},
		{"continue", `for f in /etc/a /etc/b; do
  [ -f $f ] || continue
  grep -q x $f || echo "FAIL $f"
done`, `/etc/a | /etc/a | "x" 있음 (조건: 대상 있음)
/etc/b | /etc/b | "x" 있음 (조건: 대상 있음)`},
		{"case-in-loop", `for s in a b; do
  case $s in a) want=1 ;; b) want=2 ;; esac
  [ "$(cat /etc/$s)" = $want ] || echo "FAIL $s"
done`, `a | /etc/a | 1
b | /etc/b | 2`},
	})
}

// 화면이 멈추지 않게, 이상한 입력도 곧 끝나야 한다.
func TestSlowInput(t *testing.T) {
	for name, src := range map[string]string{
		"nested-subst": "v=" + strings.Repeat("$(cat ", 25) + "/etc/a" + strings.Repeat(")", 25) + "\n[ \"$v\" = 1 ] || echo \"FAIL a\"",
		"many-flags":   "e=0\n" + strings.Repeat("[ -f /etc/a ] && [ -d /etc/b ] || e=1\n", 3000) + "[ $e = 1 ] && echo \"FAIL a\"",
		"recursion":    "f() { for i in 1 2 3 4 5 6 7 8 9; do f $i; [ -f /$i ] || e=$i; done; }\nf\necho \"FAIL $e\"",
		"flag-words":   "for i in a b c d e f; do [ -f /$i ] && $i=1; done\n" + strings.Repeat("[ -f /x ] && r=FAIL || r=OK; s=$r; echo \"$r\" \"$s\" \"$r\" \"$s\"\n", 200),
	} {
		start := time.Now()
		a := Analyze(src, nil)
		if d := time.Since(start); d > 2*time.Second || a.Err != "" || len(a.Checks) == 0 {
			t.Errorf("%s: %v err=%q checks=%d", name, d, a.Err, len(a.Checks))
		}
	}
}

// 많은 반복은 모두 나오거나 ? 로 보여야 한다. 말없이 잘리면 안 된다.
func TestLongLoop(t *testing.T) {
	loop := func(n int, body string) Analysis {
		src := "for p in"
		for i := 1; i <= n; i++ {
			src += fmt.Sprint(" a", i)
		}
		return Analyze(src+"; do "+body+"; done", nil)
	}
	one := `rpm -q $p >/dev/null || echo "FAIL pkg $p"`
	if a := loop(120, one); len(a.Checks) != 120 || a.Checks[119].Target != "rpm -q a120" {
		t.Errorf("120개: %d", len(a.Checks))
	}
	if a := loop(501, one); len(a.Checks) != 1 || !strings.Contains(a.Checks[0].Target, "?") {
		t.Errorf("501개: %+v", a.Checks)
	}
	a := loop(500, strings.Repeat(one+"; ", 30)+"true")
	if last := a.Checks[len(a.Checks)-1]; last.Std != "?스크립트가 커서 일부만 분석" {
		t.Errorf("한도 초과: %+v", last)
	}
}

func FuzzAnalyze(f *testing.F) {
	for _, n := range []string{"selinux", "chrony", "ulimit", "ldap", "kdump"} {
		f.Add(demo(f, n))
	}
	f.Add("e=0\nfor s in a b; do case $s in a*) e=$((e+1));; *) continue;; esac; done\n[ $e -gt 0 -a ! -f /x ] && echo \"FAIL $e\" || { echo OK; exit 1; }")
	f.Add("f() { local a=$1; shift; [[ $a =~ ^x ]] && return 1; f \"$@\"; }\nf 1 2\nwhile read x; do ((n++)); done < <(ls)\n(( n > 1 )) && printf 'FAIL %s\\n' \"$n\"")
	f.Add("a | \\\\\\\n | \"\" | b") // 이름이 빈 명령
	f.Add("\f |\\\\\\\\\\||\f")
	f.Fuzz(func(t *testing.T, src string) {
		// 끝나지 않는 입력은 fuzz 시간이 다 되면 그냥 PASS 로 끝나므로 직접 멈춘다.
		w := time.AfterFunc(3*time.Second, func() { panic("너무 느림") })
		a := Analyze(src, map[string]string{"BASE": "/etc"})
		w.Stop()
		if strings.HasPrefix(a.Err, "분석 오류") {
			t.Fatal(a.Err)
		}
		for _, c := range a.Checks {
			if c.Std == "" || c.Unknown != strings.Contains(c.Std, "?") {
				t.Fatalf("%+v", c)
			}
		}
	})
}
