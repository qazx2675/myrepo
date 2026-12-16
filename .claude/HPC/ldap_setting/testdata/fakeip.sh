#!/bin/bash
###############################################################################
# 시험용 가짜 IP 엔진 (test_change.sh 가 IPC_ENGINE 으로 씀) — ip-change-engine 의 결과 표만 흉내 낸다.
#   마지막 인자 = 대상 파일("hostname 새IP"). 호스트별 결과는 FAKEIP_MAP 파일("호스트 OK|WARN|FAIL|already")에서 읽고,
#   없으면 OK. WARN 이나 FAIL 이 있으면 종료 코드 2. FAKEIP_LOG 에 받은 인자를 남긴다.
###############################################################################
echo "args: $*" >> "${FAKEIP_LOG:-/dev/null}"
last="${!#}"
ok=0; warn=0; fail=0
rb=0; for a in "$@"; do [ "$a" = -rollback ] && rb=1; done
echo "IP 변경  대상 $(grep -c . "$last")대"
if [ "$rb" = 1 ]; then echo "hostname  | 결과 | STAMP          | 복원 | 제거 | 비고"; else echo "hostname  | 결과 | 기존IP -> 새IP | 장치 | 방식 | OS | 설정파일 | 비고"; fi
echo "-----------------------------------------------------------------------"
while read -r h ip _; do
    [ -n "$h" ] || continue
    s="$(awk -v h="$h" '$1==h{print $2}' "${FAKEIP_MAP:-/dev/null}" 2>/dev/null)"
    meth=static; res=OK; note="BACKUP=20261130101010"
    case "$s" in
        WARN) res=WARN; note="시험용 경고"; warn=$((warn+1)) ;;
        FAIL) res=FAIL; note="시험용 실패"; fail=$((fail+1)) ;;
        already) meth=already; note=""; ok=$((ok+1)) ;;
        *) ok=$((ok+1)) ;;
    esac
    if [ "$rb" = 1 ]; then
        [ "$res" = OK ] && note=""
        printf '%-9s | %-4s | 20261130101010 | 1    | 0    | %s\n' "$h" "$res" "$note"
    else
        printf '%-9s | %-4s | 10.0.0.1 -> %s | eth0 | %s | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | %s\n' "$h" "$res" "$ip" "$meth" "$note"
    fi
done < "$last"
echo
echo "총 대상  OK $ok   WARN $warn   FAIL $fail"
[ $((warn+fail)) -gt 0 ] && exit 2
exit 0
