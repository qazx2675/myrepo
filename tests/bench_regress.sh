#!/bin/bash
# Every case that has once been slower than grep, timed side by side (median of N runs).
# usage: tests/bench_regress.sh [rgrep binary] [work folder]   (needs about 30 GB free; BIG=20 for the 20 GB case)
BIN=$(readlink -f "${1:-./rgrep}"); W=${2:-$(mktemp -d)}; N=${N:-5}
mkdir -p "$W/l" && cd "$W" && ln -sfn "$BIN" l/grep && R=$W/l/grep G=/usr/bin/grep
export LC_ALL=C.UTF-8
[ -f chunk ] || python3 -c "
import random
random.seed(7)
W=['link','down','up','mounted','session','opened','closed','retry','latency','queue','nvme0','eth1','GPU','fabric','manager','started']
with open('chunk','w') as f:
    n=0
    while n<100_000_000:
        l='2026-12-%02d svr%04d app[%d]: INFO %s\n'%(random.randint(1,28),random.randint(0,9999),random.randint(1,60000),' '.join(random.choices(W,k=5)))
        if random.random()<1e-5: l='2026-12-01 svr0001 kernel: ERROR nvme0 I/O timeout\n'
        f.write(l); n+=len(l)
"
[ -f big ] || for i in $(seq 80); do cat chunk; done > big
[ -z "$BIG" ] || [ -f huge ] || for i in $(seq $((BIG*10))); do cat chunk; done > huge
[ -d tiny ] || { mkdir tiny && python3 -c "
for i in range(100000): open('tiny/f%06d'%i,'w').write('alpha %d\n'%i if i%1000==0 else 'beta\n')"; }
mkdir -p small && head -c 100000 chunk > small/a && cp small/a small/b
t(){ local i s e; : > tm; for i in $(seq $N); do s=$(date +%s%N); bash -c "$1" 2>/dev/null | cat >/dev/null; e=$(date +%s%N); echo $(( (e-s)/1000000 )) >> tm; done; sort -n tm | awk '{a[NR]=$1/1000} END{printf "%.3f", a[int((NR+1)/2)]}'; }
row(){ local g r; g=$(t "$2"); r=$(t "${2//$G/$R}"); printf '%-34s grep %8s  rgrep %8s  %s\n' "$1" "$g" "$r" "$(echo "$g $r" | awk '{print ($2>$1*1.05 && $2-$1>0.002)?"SLOWER":(($1>$2*1.05)?"faster":"same")}')"; }
row "500 short calls"            "for i in {1..500}; do echo x | $G -q x; done"
row "500 short calls, UTF-8 \\w"  "for i in {1..500}; do echo x | $G -qE '\\w+'; done"
row "500 calls, small folder -r" "for i in {1..500}; do $G -rq zzz small; done"
row "pipe 8GB -c"                "cat big | $G -c INFO"
row "pipe 8GB -i"                "cat big | $G -i timeout"
row "100k tiny files as operands" "$G -c alpha tiny/f0*"
row "every line matches -c ''"   "$G -c '' big"
row "every line matches -c 'x*'" "$G -c 'x*' big"
row "-c literal on every line"    "$G -c INFO big"
row "-j 1 -c"                     "$G -j 1 -c INFO big"
row "-C2"                        "$G -C2 ERROR big"
row "-A3"                        "$G -A3 ERROR big"
row "-B3 -n"                     "$G -n -B3 ERROR big"
row "-cx '.*ERROR.*'"            "$G -cxE '.*ERROR.*' big"
row "-x -C1 '.*ERROR.*'"         "$G -x -C1 -E '.*ERROR.*' big"
row "-w -C2"                     "$G -w -C2 ERROR big"
row "-cw"                        "$G -cw nvme0 big"
row "-n regex"                   "$G -nE 'svr0001 kernel: [A-Z]+' big"
[ -z "$BIG" ] || row "${BIG}GB single file"      "$G -c ERROR huge"
