#!/bin/bash
# demo_gossh.sh - 데모용 가짜 gossh. 어떤 서버에도 접속하지 않는다.
# up.txt 의 서버만 "접속됨" 으로 답하고, ht_on.txt 의 서버는 HT ON(코어당 스레드 2)이다.
# delay.txt 의 초만큼 기다린 뒤 답한다 (점검 중 잠금을 눈으로 보기 위한 것).
VERSION="1.0.0"
d=$(dirname "$(readlink -f "$0")")   # gossh 는 임시 폴더에서 실행되므로 자기 위치를 쓴다

list=
while [ $# -gt 0 ]; do
    case "$1" in
        -w) list=$2; shift ;;
        -t|-J|-u) shift ;;
    esac
    shift
done
[ -r "$list" ] || { echo "demo_gossh.sh: -w 파일이 없습니다" >&2; exit 2; }

sleep "$(cat "$d/delay.txt" 2>/dev/null || echo 0)" 2>/dev/null

# 줄 앞뒤 공백과 CR 을 지우고 정확히 같은 이름만 찾는다
has() { sed 's/[[:space:]]*$//; s/^[[:space:]]*//' "$d/$2" 2>/dev/null | grep -Fxq -- "$1"; }

while read -r h; do
    [ -n "$h" ] || continue
    if has "$h" up.txt; then
        n=1; has "$h" ht_on.txt && n=2
        echo "$h: __SH_OK__"
        echo "$h: Thread(s) per core:  $n"
    else
        echo "$h: ssh: connect to host $h port 22: No route to host" >&2
    fi
done < "$list"
exit 0
