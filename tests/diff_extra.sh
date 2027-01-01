#!/bin/bash
# Options that used to be handed to the system grep: compare stdout+stderr and exit code.
# usage: tests/diff_extra.sh [rgrep binary] [grep|egrep]
BIN=$(readlink -f "${1:-./rgrep}"); MODE=${2:-grep}; EG=/usr/bin/$MODE
T=$(mktemp -d) && mkdir "$T/w" "$T/l" && cd "$T/w" || exit 1
trap 'rm -rf "$T"' EXIT
ln -s "$BIN" "$T/l/$MODE"; RG="$T/l/$MODE"
printf 'alpha beta\naa bb aa\nfoo123 bar\nBaBa\n\n{z} z}\n가나 가나\nfoo.bar\nx\n' > a
printf 'one\0two\nthree\0alpha\0' > z
printf 'caf\xe9 au lait\n\xc7\xd1\xb1\xdb line\nplain\n' > raw
seq 1 12000 > big; printf '\n\n' > nl; : > empty
printf 'alpha\nx\n' > pats; mkdir -p dd/sub; echo hit > dd/f; echo hit > dd/sub/g; mkfifo dd/p
pass=0; fail=0
t() { # command line with $G
  local a b ra rb
  a=$(G=$EG; export G; timeout 10 bash -c "$1" 2>&1 | od -c | sed 's#/ *u *s *r */ *b *i *n */##'; echo ${PIPESTATUS[0]})
  b=$(G=$RG; export G; timeout 10 bash -c "$1" 2>&1 | od -c; echo ${PIPESTATUS[0]})
  ra=$(G=$EG timeout 10 bash -c "export G=$EG; $1" 2>&1 | sed "s#^/usr/bin/##"; echo "rc=${PIPESTATUS[0]}")
  rb=$(timeout 10 bash -c "export G=$RG; $1" 2>&1; echo "x" >/dev/null)
  rb=$(timeout 10 bash -c "export G=$RG; $1" 2>&1 | cat; echo "rc=${PIPESTATUS[0]}")
  ra=$(timeout 10 bash -c "export G=$EG; $1" 2>&1 | sed "s#^/usr/bin/##"; echo "rc=${PIPESTATUS[0]}")
  local c1 c2
  timeout 10 bash -c "export G=$EG; $1" >/dev/null 2>&1; c1=$?
  timeout 10 bash -c "export G=$RG; $1" >/dev/null 2>&1; c2=$?
  local h1 h2
  h1=$(timeout 10 bash -c "export G=$EG; $1" 2>&1 | sed "s#^/usr/bin/##" | od -c); h2=$(timeout 10 bash -c "export G=$RG; $1" 2>&1 | od -c)
  if [ "$h1" = "$h2" ] && [ $c1 = $c2 ]; then pass=$((pass+1)); else fail=$((fail+1)); echo "FAIL [$c1/$c2] $1"; diff <(echo "$ra") <(echo "$rb") | head -6; fi
}
if [ $MODE = grep ]; then
 for o in '' -c -o -n -i -w -x -v -l -L -b; do
  t "\$G $o -P '\\d+' a"; t "\$G $o -P '(?<=foo)\\d+|^x\$' a"; t "\$G $o '\\(a\\)\\1' a"; t "\$G $o -E '(b|B)a\\1a' a"; t "\$G $o -E '\\<(..) .. \\1\\>' a"
 done
 t '$G -P "(" a'; t '$G -P -e a -e b a'; t '$G -P -E a a'; t '$G -P "가." a'; t '$G -Pi "ALPHA\s+BETA" a'; t '$G -E "(a)\1" -e "(b)\1" a'; t '$G "\(a\)\1\|\(b\)\2" a'; t 'echo aa | $G -P "a(?=a)"'; t '$G -P "x" raw a'; t 'printf "a\nb\n" | $G -zP "a\nb"'
fi
for o in '' -c -n -o -l -L -b -v -h -H -q; do
 t "\$G $o -z alpha z"; t "\$G $o -z 'two.three' z"; t "\$G $o -Z a a pats"; t "\$G $o -T a a"; t "\$G $o -T -n -b a big"
done
t '$G -z "^three$" z'; t '$G -zn "^two" z'; t '$G -Tn "" nl'; t 'seq 5 | $G -Tn 3'; t '$G -Tn -A1 "^5$" big'; t '$G -TH a a'; t '$G -Zn -A1 a a pats'
t '$G -d skip hit dd a'; t '$G -d read hit dd'; t '$G hit dd'; t '$G -D skip hit dd/p dd/f'; t '$G -r -D skip hit dd | sort'; t '$G --directories=recurse hit dd | sort'
t 'printf "alpha\nx\n" | $G -f - a'; t 'cat a | $G -f pats'; t '$G -f <(cat pats) a'; t '$G -f nofile a'; t '$G -f empty a'; t '$G -f empty -v a'
t '$G -r --exclude-from=pats hit dd | sort'; t '$G --label=L -H a < a'; t '$G --lin 1 a'; t '$G --col=always a a'; t '$G --recur hit dd | sort'; t '$G --e a'; t '$G --zzz a'
t '$G -U alpha a'; t '$G --binary-files=without-match alpha z'; t '$G --group-separator=== -A1 a a'; t '$G --no-group-separator -A1 a a'
t '$G -v "" a'; t '$G -vc "" a'; t '$G -v -e "" nofile'; t '$G -c "" a'; t '$G "" empty'; t '$G -x "" a'; t '$G -w "" a'; t '$G -o "" a'
t "\$G \$'caf\\xe9' raw"; t "\$G -i \$'CAF\\xe9' raw"; t "\$G \$'\\xc7\\xd1' raw"; t "LC_ALL=C \$G '가나' a"; t "LC_ALL=C \$G '[가]' a"; t "\$G -F \$'\\xe9' raw"
t '$G alpha a >&-'; t '$G zzz a >&-'; t '$G alpha a nofile >/dev/null'; t '$G alpha a >/dev/full'
t 'echo 가a | $G -E "\w\w"'; t '$G -E "\w+ \w+" a'; t '$G -E "[[:alpha:]]+$" a'; t '$G -oi "\bfoo\w*\b" a'; t 'cat a | $G -E "\W가\W"'
echo "pass=$pass fail=$fail"
