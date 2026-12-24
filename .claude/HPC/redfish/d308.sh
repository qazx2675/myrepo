#!/usr/bin/env bash
# d308.sh — HTTP 308(리다이렉트) 진단. 계정·비밀번호를 보내지 않고, 빈 요청({})만 보내므로 아무것도 바뀌지 않습니다.
# 사용: bash d308.sh <호스트목록 파일 | account_result.tsv>
#   호스트목록: 한 줄에 IP 또는 호스트명 1개 (호스트명-m 이 있으면 그 주소 사용)
#   account_result.tsv: detail 이 HTTP 30x 인 행만 골라 진단
# 출력: 같은 증상끼리 묶은 그룹(화면은 짧게), 그룹별 전체 목록은 d308_g<번호>.txt
set -u
f=${1:-}
[ -r "$f" ] || { echo "사용: bash $0 <호스트목록 | account_result.tsv>"; exit 1; }
command -v curl >/dev/null || { echo "curl 이 없습니다"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; mkdir "$T/out"; export T

if head -1 "$f" | grep -q $'^hostname\tip\t'; then
  awk -F'\t' 'NR>1 && $9 ~ /HTTP 30[12378]/ {a=$2; if (a=="-" || a=="") a=$1; print $1, a}' "$f"
else
  sed 's/\r//; s/#.*//' "$f" | awk 'NF{print $1, $1}'
fi | sort -u > "$T/list"
[ -s "$T/list" ] || { echo "대상이 없습니다 (tsv 면 HTTP 30x 행이 없음)"; exit 1; }

# req <GET|POST> <url> → "상태코드 Location"
req() {
  local b=(); [ "$1" = POST ] && b=(-H 'Content-Type: application/json' -d '{}')
  curl -sk --noproxy '*' --connect-timeout 5 -m 15 -o /dev/null -D - -X "$1" ${b[@]+"${b[@]}"} "$2" 2>/dev/null |
    tr -d '\r' | awk '/^HTTP/{c=$2} tolower($1)=="location:"{l=$2} END{print (c ? c : "000"), l}'
}

# trace <GET|POST> <주소> <경로> → 예) 308>/>400   (/=끝에 / 추가, -/=끝 / 제거, P:경로, X=다른 호스트, http)
# 같은 호스트의 https 만 따라갑니다.
trace() {
  local m=$1 a=$2 p=$3 out="" c l h s np i
  for i in 1 2 3; do
    read -r c l <<<"$(req "$m" "https://$a$p")"
    out+=$c
    case $c in 30[12378]) ;; *) break ;; esac
    s=https; h=$a; np=$l
    if [[ $l =~ ^(https?)://([^/]+)(.*)$ ]]; then s=${BASH_REMATCH[1]}; h=${BASH_REMATCH[2]}; np=${BASH_REMATCH[3]:-/}; fi
    [ "$s" = https ] || { out+=">http"; break; }
    [ "$h" = "$a" ] || [ "$h" = "$a:443" ] || { out+=">X"; break; }
    if   [ "$np" = "$p/" ]; then out+=">/>"
    elif [ "$np/" = "$p" ]; then out+=">-/>"
    elif [[ $np == /* ]];  then out+=">P:$np>"
    else out+=">?"; break; fi
    p=$np
  done
  echo "$out"
}

one() {
  local name=$1 a=$2 r s=- ac=- v="?" loc=""
  [ "$name" = "$a" ] && getent hosts "$a-m" >/dev/null 2>&1 && a="$a-m"
  r=$(trace GET "$a" /redfish/v1)
  if [ "$r" != 000 ]; then
    s=$(trace POST "$a" /redfish/v1/SessionService/Sessions)
    ac=$(trace POST "$a" /redfish/v1/AccountService/Accounts)
    v=$(curl -skL --noproxy '*' --connect-timeout 5 -m 15 "https://$a/redfish/v1/" 2>/dev/null |
        grep -oE '"(Vendor|Product)" *: *"[^"]*"' | awk -F'"' '{printf "%s%s", (NR>1 ? "/" : ""), $4}')
    case "$s $ac" in *'>X'*|*'>http'*|*'>P:'*) loc=$(req POST "https://$a/redfish/v1/SessionService/Sessions" | cut -s -d' ' -f2-) ;; esac
  fi
  printf 'R=%s S=%s A=%s\t%s\t%s\t%s\n' "$r" "$s" "$ac" "${v:-?}" "$name" "$loc" > "$T/out/$BASHPID"
}
export -f req trace one

echo "진단 중: $(wc -l < "$T/list")대"
xargs -P 20 -n 2 bash -c 'one "$@"' _ < "$T/list"

rm -f d308_g*.txt
cat "$T/out"/* | awk -F'\t' '{k=$1 FS $2; c[k]++; h[k]=h[k] " " $3; if ($4 != "") l[k]=$4}
  END{for (k in c) print c[k] FS k FS h[k] FS l[k]}' | sort -t$'\t' -k1,1nr -k2,2 |
{
  n=0
  while IFS=$'\037' read -r cnt sig ven hosts loc; do
    n=$((n+1)); tr ' ' '\n' <<<"${hosts# }" > "d308_g$n.txt"
    case $sig in
      *'>X'*|*'>http'*) j="다른호스트/http" ;;
      *'>P:'*|*'>?'*)   j="경로변경" ;;
      *'S=000'*|R=000*) j="접속불가" ;;
      *'>/>'*|*'>-/>'*) j="/차이" ;;
      *)                j="30x없음" ;;
    esac
    echo "[$n] ${cnt}대 $j $ven"
    echo " $sig"
    [ -n "$loc" ] && echo " L=$loc"
  done < <(tr '\t' '\037')
  echo "그룹 $n개, 목록: d308_g1.txt ~ d308_g$n.txt"
}
