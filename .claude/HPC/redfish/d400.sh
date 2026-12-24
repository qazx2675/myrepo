#!/usr/bin/env bash
# d400.sh — 로그인/계정 생성 HTTP 400 진단. BMC 가 돌려주는 진짜 이유(MessageId)를 보여 줍니다.
# 사용: bash d400.sh <호스트목록 | account_result.tsv>          읽기 전용 (로그인·계정 수 확인)
#       bash d400.sh <파일> -try                                목록 첫 서버 1대에만 user2 생성을 실제로 시도
#   tsv 는 result 가 HTTP_ERROR·REJECTED 이고 detail 에 HTTP 400 이 있는 행만 진단합니다.
# 비밀번호는 실행 중에 입력받고 파일·화면·명령 인자에 남기지 않습니다.
# 로그인은 서버당 user1 1회, admin 1회입니다 (biostool 이 시도하는 횟수와 같음).
set -u
f=${1:-}; try=${2:-}
[ -r "$f" ] || { echo "사용: bash $0 <호스트목록 | account_result.tsv> [-try]"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; mkdir "$T/out"; export T

if head -1 "$f" | grep -q $'^hostname\tip\t'; then
  awk -F'\t' 'NR>1 && ($7=="HTTP_ERROR" || $7=="REJECTED") && $9 ~ /HTTP 400/ {a=$2; if (a=="-" || a=="") a=$1; print $1, a}' "$f"
else
  sed 's/\r//; s/#.*//' "$f" | awk 'NF{print $1, $1}'
fi | awk '!s[$0]++' > "$T/list"
[ -s "$T/list" ] || { echo "대상이 없습니다"; exit 1; }

read -rp  "user1 ID: " U1; read -rsp "user1 비밀번호: " P1; echo
read -rp  "벤더 admin ID: " UA; read -rsp "admin 비밀번호: " PA; echo
export U1 P1 UA PA

js() { local s=${1//\\/\\\\}; printf '%s' "${s//\"/\\\"}"; }   # JSON 문자열 이스케이프

# ids <파일> → MessageId 끝 이름들(+MessageArgs). 비밀번호는 가립니다.
ids() {
  local s r p
  s=$(tr -d '\r\n' < "$1")
  r=$(grep -oE '"MessageI[dD]" *: *"[^"]*"' <<<"$s" | awk -F'"' '{n=split($4,a,"."); print a[n]}' | paste -sd, -)
  p=$(grep -oE '"MessageArgs" *: *\[[^]]+\]' <<<"$s" | sed 's/.*\[//; s/\]$//; s/"//g' | paste -sd';' -)
  [ -n "$p" ] && r="$r($p)"
  for p in "${P1:-}" "${PA:-}" "${P2:-}"; do [ -n "$p" ] && r=${r//"$p"/***}; done
  echo "${r:--}" | cut -c1-90
}

# req <GET|POST|DELETE> <주소> <경로> [본문] → 상태코드. 본문은 $W/b, 헤더는 $W/h. TOK 이 있으면 토큰 사용.
req() {
  local m=$1 u="https://$2$3" d=${4:-}
  : > "$W/b"; : > "$W/h"
  { [ -n "${TOK:-}" ] && printf 'header = "X-Auth-Token: %s"\n' "$TOK"; } > "$W/k"
  if [ -n "$d" ]; then
    printf '%s' "$d" | curl -sk --noproxy '*' --connect-timeout 5 -m 30 -K "$W/k" -D "$W/h" -o "$W/b" -w '%{http_code}' -X "$m" -H 'Content-Type: application/json' --data-binary @- "$u" 2>/dev/null
  else
    curl -sk --noproxy '*' --connect-timeout 5 -m 30 -K "$W/k" -D "$W/h" -o "$W/b" -w '%{http_code}' -X "$m" "$u" 2>/dev/null
  fi
}

# login <주소> <id> <pw> → CODE, 성공하면 TOK·SES
login() {
  TOK=""; SES=""
  CODE=$(req POST "$1" /redfish/v1/SessionService/Sessions/ "{\"UserName\":\"$(js "$2")\",\"Password\":\"$(js "$3")\"}")
  TOK=$(tr -d '\r' < "$W/h" | awk 'tolower($1)=="x-auth-token:"{print $2}')
  SES=$(tr -d '\r' < "$W/h" | awk 'tolower($1)=="location:"{print $2}' | sed -E 's#^https?://[^/]+##')
}
logout() { [ -n "$TOK" ] && [ -n "$SES" ] && req DELETE "$1" "$SES" >/dev/null; TOK=""; }

one() {
  local name=$1 a=$2 fw="?" n="?" u1 ad
  W=$(mktemp -d "$T/w.XXXX")
  [ "$name" = "$a" ] && getent hosts "$a-m" >/dev/null 2>&1 && a="$a-m"
  login "$a" "$U1" "$P1"; u1=$CODE
  [ -n "$TOK" ] || u1="$u1 $(ids "$W/b")"
  logout "$a"
  login "$a" "$UA" "$PA"; ad=$CODE
  if [ -n "$TOK" ]; then
    req GET "$a" /redfish/v1/Managers/1/ >/dev/null
    fw=$(grep -oE '"FirmwareVersion" *: *"[^"]*"' "$W/b" | head -1 | cut -d'"' -f4)
    req GET "$a" /redfish/v1/AccountService/Accounts/ >/dev/null
    n=$(grep -oE '"(Members@odata.count|Total)" *: *[0-9]+' "$W/b" | head -1 | grep -oE '[0-9]+$')
    logout "$a"
  else
    ad="$ad $(ids "$W/b")"
  fi
  printf 'U1=%s | AD=%s | 계정수=%s\t%s\t%s\n' "$u1" "$ad" "${n:-?}" "${fw:-?}" "$name" > "$T/out/$BASHPID"
}
export -f js ids req login logout one

echo "진단 중: $(wc -l < "$T/list")대"
xargs -P 20 -n 2 bash -c 'one "$@"' _ < "$T/list"

rm -f d400_g*.txt
cat "$T/out"/* | awk -F'\t' '{k=$1 "\t" $2; c[k]++; h[k]=h[k] " " $3} END{for (k in c) print c[k] "\t" k "\t" h[k]}' |
  sort -t$'\t' -k1,1nr -k2,2 |
{
  n=0
  while IFS=$'\t' read -r cnt sig fw hosts; do
    n=$((n+1)); tr ' ' '\n' <<<"${hosts# }" > "d400_g$n.txt"
    echo "[$n] ${cnt}대 $fw"
    echo " $sig"
  done
  echo "그룹 $n개, 목록: d400_g1.txt ~ d400_g$n.txt"
}

[ "$try" = -try ] || exit 0
read -r name a < "$T/list"
[ "$name" = "$a" ] && getent hosts "$a-m" >/dev/null 2>&1 && a="$a-m"
echo; echo "[생성 시도] $name 1대에 user2 계정을 실제로 만듭니다."
read -rp "user2 ID: " U2; read -rsp "user2 비밀번호: " P2; echo
read -rp "권한 Administrator/Operator/ReadOnly [Operator]: " RO; RO=${RO:-Operator}
read -rp "$name 에 $U2 를 생성할까요? (y/N) " ans; [ "$ans" = y ] || exit 0
export P2
W=$(mktemp -d "$T/w.XXXX")
login "$a" "$UA" "$PA"
[ -n "$TOK" ] || { echo "admin 로그인 실패: $CODE $(ids "$W/b")"; exit 1; }
base="\"UserName\":\"$(js "$U2")\",\"Password\":\"$(js "$P2")\""
priv='"LoginPriv":true'
[ "$RO" != ReadOnly ] && priv="$priv,\"RemoteConsolePriv\":true,\"VirtualMediaPriv\":true,\"VirtualPowerAndResetPriv\":true"
[ "$RO" = Administrator ] && priv="$priv,\"iLOConfigPriv\":true,\"UserConfigPriv\":true"
c=$(req POST "$a" /redfish/v1/AccountService/Accounts/ "{$base,\"RoleId\":\"$RO\",\"Enabled\":true}")
echo " RoleId방식=$c $(ids "$W/b")"
case $c in
  2??) echo " → 생성됨" ;;
  *) c=$(req POST "$a" /redfish/v1/AccountService/Accounts/ "{$base,\"Oem\":{\"Hp\":{\"LoginName\":\"$(js "$U2")\",\"Privileges\":{$priv}}}}")
     echo " Oem방식=$c $(ids "$W/b")"
     case $c in 2??) echo " → 생성됨" ;; esac ;;
esac
logout "$a"
