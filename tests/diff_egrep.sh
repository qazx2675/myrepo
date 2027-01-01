#!/bin/bash
# Runs the same command line through egrep and rgrep and compares output and exit code.
# usage: tests/diff_egrep.sh [rgrep binary] [egrep|grep]
BIN=$(readlink -f "${1:-target/release/rgrep}")
MODE=${2:-egrep}
# compare rgrep's own search; RGREP_NO_DELEGATE= to include handing over to grep
export RGREP_NO_DELEGATE=${RGREP_NO_DELEGATE-1}
[ -n "$RGREP_NO_DELEGATE" ] || unset RGREP_NO_DELEGATE
EG=/usr/bin/$MODE
T=$(mktemp -d) && mkdir "$T/w" "$T/o" "$T/l" && cd "$T/w" || exit 1
trap 'rm -rf "$T"' EXIT
# rgrep runs under the same name as the original, as on the server
ln -s "$BIN" "$T/l/$MODE"; RG="$T/l/$MODE"; O=$T/o
mkdir -p d/sub d/.hidden d/skip
printf 'alpha\nBeta beta\ngamma123\n\nfoo.bar\nfooXbar\n  indented line\n[x] (y) {z} a+b\nerror: disk\nERROR again\nword_end word end-word\naaa aaaa\nlast line no newline' > d/a.txt
printf 'one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\neleven\n' > d/sub/nums.log
printf 'hidden alpha\n' > d/.hidden/h.conf
printf 'skip alpha\n' > d/skip/s.txt
printf 'alpha\0binary\n' > d/bin.dat
printf '한글 줄입니다\nabc 가나다 xyz\ncafé CAFÉ\n' > d/ko.txt
printf 'cr line\r\nplain\r\n' > d/crlf.txt
: > d/empty
printf 'alpha\ngamma\n' > pats
printf '' > nopats
ln -s a.txt d/link.txt
ln -s sub d/linkdir
pass=0; fail=0
# program name and grep 3.8+ "warning: * at start of expression" lines are not output
norm() { grep -v ': warning: ' "$1" | sed 's/^[a-z/]*grep: //' | sort; }
cmp1() {
  local name="$*" o1 o2 c1 c2
  "$EG" "$@" >$O/o1 2>$O/e1 </dev/null; c1=$?
  timeout 20 "$RG" "$@" >$O/o2 2>$O/e2 </dev/null; c2=$?
  # file order is free in a recursive search
  case " $* " in *" -r"*|*" -R"*|*" -c"*) sort $O/o1 -o $O/o1; sort $O/o2 -o $O/o2;; esac
  if cmp -s $O/o1 $O/o2 && cmp -s <(norm $O/e1) <(norm $O/e2) && [ $c1 = $c2 ]; then pass=$((pass+1)); else
    fail=$((fail+1)); echo "FAIL: $name  (egrep $c1, rgrep $c2)"; diff $O/o1 $O/o2 | head -6; diff $O/e1 $O/e2 | head -4; fi
}
F=d/a.txt; N=d/sub/nums.log
for p in alpha 'be.a' 'a(l|m)' '^$' '^Beta' 'end$' 'foo\.bar' 'foo.bar' 'a\+b' '\[x\]' '[[:digit:]]+' '[[:space:]]{2,}' '[^[:alpha:] ]' '[]x]' '[a-c]{3}' 'a{2,3}' 'a{,2}b' 'x{' '*foo' '(*foo)' 'a|*b' 'fo+?bar' 'a{2}{2}' '\<word\>' '\bend\b' '\Bord' '\w+_\w+' '\s+line' '(y)' '\(y\)' 'y)' 'e.*r' '' 'nomatch' 'error|ERROR' '(a)(b)?c*' '[\]' '[a\]b]' '[.[.]' '#&~-' 'a}'; do
  cmp1 "$p" $F
done
for o in -n -i -v -w -x -c -o -l -L -h -H -q -b -s; do
  cmp1 $o alpha $F; cmp1 $o 'word|end' $F; cmp1 $o alpha $F $N; cmp1 $o -r alpha d
done
cmp1 -in beta $F; cmp1 -vn a $F; cmp1 -vc a $F; cmp1 -ow 'word|end' $F; cmp1 -on 'a+' $F; cmp1 -ob 'a+' $F
cmp1 -o 'foo|foobar|fooXbar' $F; cmp1 -o 'a|aa|aaa' $F; cmp1 -wo 'aaa|aaaa' $F; cmp1 -x 'alpha|gamma123' $F; cmp1 -x 'foo.bar' $F
cmp1 -F 'foo.bar' $F; cmp1 -E 'a|b' $F; cmp1 -G 'a\|b' $F; cmp1 -P 'a\d?' $F; cmp1 -z alpha $F; cmp1 -F '[x]' $F; cmp1 -F 'a+b' $F; cmp1 -Fi 'ERROR' $F; cmp1 -Fw 'word' $F
cmp1 -e alpha -e gamma $F; cmp1 -f pats $F; cmp1 -f nopats $F; cmp1 -vf nopats $F; cmp1 -ealpha -n $F
for c in '-A2' '-B2' '-C1' '-1' '-A1 -B3'; do cmp1 $c 'two|nine' $N; cmp1 -n $c 'two|nine' $N; cmp1 $c -v 'two|nine' $N; cmp1 $c two $N $F; done
cmp1 -m2 e $N; cmp1 -m0 e $N; cmp1 -c -m3 e $N; cmp1 -m1 -A3 two $N
cmp1 alpha d/bin.dat; cmp1 -a alpha d/bin.dat; cmp1 -I alpha d/bin.dat; cmp1 -c alpha d/bin.dat; cmp1 -l alpha d/bin.dat
cmp1 한글 d/ko.txt; cmp1 '가.다' d/ko.txt; cmp1 -i 'café' d/ko.txt; cmp1 -o '[[:alpha:]]+' d/ko.txt
cmp1 'line$' d/crlf.txt; cmp1 plain d/crlf.txt
cmp1 alpha d; cmp1 alpha nofile; cmp1 alpha nofile $F; cmp1 -s alpha nofile; cmp1 -q alpha nofile $F
cmp1 alpha d/empty; cmp1 -c alpha d/empty; cmp1 -L alpha d/empty
cmp1 -r alpha d; cmp1 -rn alpha d; cmp1 -R alpha d; cmp1 -rn alpha d/; cmp1 -r alpha $F; cmp1 -rh alpha d
cmp1 -r --include='*.txt' alpha d; cmp1 -r --exclude='*.txt' alpha d; cmp1 -r --exclude-dir=skip alpha d
cmp1 -r --exclude-dir='.*' alpha d; cmp1 -r --include='*.log' --include='*.conf' . d; cmp1 --include='*.log' alpha $F
cmp1 -r -C1 two d; cmp1 -r nomatch d
cd d; cmp1 -r alpha; cmp1 -rn alpha .; cmp1 -rl alpha; cd ..
cmp1 --color=always alpha $F; cmp1 --color=always -n 'a+' $F; cmp1 --color=always -C1 two $N; cmp1 --color=always -c alpha $F $N; cmp1 --color=always -o alpha $F
# BRE spellings, back-references and many operands
for p in 'a\(l\|m\)' '\(a\)\1' 'a\{2,3\}' 'a\{,2\}b' 'fo\+' 'foo\.\?bar' '(y)' 'a+b' '{z}' 'a|b' '^*' '*foo' 'a^b' 'x$y' '\(^al\|end$\)' '$' '^' 'a\{' '(' '[' '\' 'a)' '\)' 'a**' '+' '?x' ; do
  cmp1 "$p" $F; cmp1 -o -- "$p" $F
done
for i in $(seq 1 40); do printf 'alpha %s\nz\n' $i > d/m$i.txt; done
printf 'f1\n' | "$EG" alpha -f - d/a.txt >/dev/null 2>&1
cmp1 -n alpha d/m*.txt; cmp1 -C1 alpha d/m*.txt $F nofile d/bin.dat; cmp1 -L alpha d/m*.txt $N; cmp1 -h z d/m*.txt
for x in 'al' 'zz'; do a1=$("$EG" -f <(echo $x) $F); c1=$?; a2=$("$RG" -f <(echo $x) $F); c2=$?
  [ "$a1" = "$a2" ] && [ $c1 = $c2 ] && pass=$((pass+1)) || { fail=$((fail+1)); echo "FAIL -f pipe $x"; }; done
# read errors still get their -c count and -L line
for o in -c -L -l -n; do cmp1 $o alpha /proc/self/mem $F; done
# many operands with an output per file keep their order
mkdir many; for i in $(seq 1000 3000); do echo "alpha $i" > many/f$i; done
cmp1 -H -e alpha many/f*; for o in -c -n -L; do a1=$("$EG" $o alpha many/f*); a2=$("$RG" $o alpha many/f*); [ "$a1" = "$a2" ] && pass=$((pass+1)) || { fail=$((fail+1)); echo "FAIL many $o"; }; done
# stdin
for a in 'al' '-n al' '-c al' '-l al' '-H al' '-v al' '-o a.' '-q al'; do
  o1=$("$EG" $a < d/a.txt); c1=$?; o2=$("$RG" $a < d/a.txt); c2=$?
  if [ "$o1" = "$o2" ] && [ $c1 = $c2 ]; then pass=$((pass+1)); else fail=$((fail+1)); echo "FAIL stdin: $a"; fi
done
o1=$(printf 'x\nalpha\n' | "$EG" -n alpha - $F); o2=$(printf 'x\nalpha\n' | "$RG" -n alpha - $F)
[ "$o1" = "$o2" ] && pass=$((pass+1)) || { fail=$((fail+1)); echo "FAIL stdin dash"; }
echo "pass=$pass fail=$fail"
[ $fail = 0 ]
