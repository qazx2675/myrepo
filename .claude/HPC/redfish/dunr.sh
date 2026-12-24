#!/usr/bin/env bash
# dunr.sh — UNREACHABLE/TIMEOUT 진단 (관리망 접속·ping 확인). 읽기 전용: 계정·비밀번호를 쓰지 않고 서버를 바꾸지 않습니다.
# 사용: bash dunr.sh <호스트목록 파일 | account_result.tsv>
#   호스트목록: 한 줄에 IP 또는 호스트명 1개 (호스트명은 /etc/hosts 의 호스트명-m 주소 = biostool 과 같음)
#   account_result.tsv: result 가 UNREACHABLE·TIMEOUT 인 행만 진단
# 출력: 같은 증상끼리 묶은 그룹(화면은 짧게), 그룹별 전체 목록은 dunr_g<번호>.txt
#   다른 hosts 파일을 쓰면 HOSTS_FILE=<경로> bash dunr.sh <파일>
set -u
f=${1:-}
[ -r "$f" ] || { echo "사용: bash $0 <호스트목록 | account_result.tsv>"; exit 1; }
for c in curl ip ping getent timeout; do command -v $c >/dev/null || { echo "$c 가 없습니다"; exit 1; }; done
HF=${HOSTS_FILE:-/etc/hosts}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; mkdir "$T/out"; export T HF

# 목록 한 줄: 이름 <TAB> tsv의 IP(-) <TAB> 도구 오류 분류(-) <TAB> 도구 오류 원문 앞부분(-)
if head -1 "$f" | grep -q $'^hostname\tip\t'; then
  awk -F'\t' 'NR>1 && ($7=="UNREACHABLE" || $7=="TIMEOUT") {
    d=tolower($9); e="기타"
    if (d ~ /refused/) e="refused"
    else if (d ~ /no route/) e="no-route"
    else if (d ~ /network is unreachable/) e="net-unreach"
    else if (d ~ /no such host/) e="no-such-host"
    else if (d ~ /x509|certificate/) e="x509"
    else if (d ~ /protocol version/) e="tls-version"
    else if (d ~ /tls:|handshake failure/) e="tls"
    else if (d ~ /reset by peer/) e="reset"
    else if (d ~ /eof/) e="EOF"
    else if ($7=="TIMEOUT" || d ~ /timeout|deadline/) e="timeout"
    print $1 "\t" ($2=="" ? "-" : $2) "\t" e "\t" ($9=="" ? "-" : substr($9,1,90)) }' "$f"
else
  sed 's/\r//; s/#.*//' "$f" | awk 'NF{print $1 "\t-\t-\t-"}'
fi | awk '!s[$1]++' > "$T/list"
[ -s "$T/list" ] || { echo "대상이 없습니다 (tsv 면 UNREACHABLE/TIMEOUT 행이 없음)"; exit 1; }

# hip <이름> → hosts 파일의 IP들 (biostool 은 첫 번째 것을 씀, 대소문자 무시)
hip() { awk -v n="$1" '{sub(/#.*/,""); sub(/\r/,""); for (i=2;i<=NF;i++) if (tolower($i)==tolower(n) && !s[$1]++) print $1}' "$HF"; }

# tcp <IP> <포트> → O=열림 R=거부 T=무응답 H=no route N=네트워크없음 E=기타
tcp() {
  local e rc
  e=$(LC_ALL=C timeout 5 bash -c 'exec 3<>"/dev/tcp/$1/$2"' _ "$1" "$2" 2>&1); rc=$?
  case $rc in
    0) echo O ;;
    124) echo T ;;
    *) case $e in *refused*) echo R ;; *"No route"*) echo H ;; *"Network is unreachable"*) echo N ;; *"timed out"*) echo T ;; *) echo E ;; esac ;;
  esac
}

# web <curl 옵션...> → "상태코드 걸린초 curl종료코드"  (헤더 $W/h, 본문 $W/b, 오류 $W/e)
web() {
  local r rc
  : > "$W/h"; : > "$W/b"; : > "$W/e"
  r=$(curl -sSkv --noproxy '*' --connect-timeout 8 -m 25 "$@" -D "$W/h" -o "$W/b" -w '%{http_code} %{time_total}' "$U" 2>"$W/e"); rc=$?
  echo "$r $rc"
}

one() {
  local n=$1 tip=$2 terr=$3 raw=$4 tls="" name port=443 base ip="" all="" flag="" osip="" os="-" kind=ip
  local p p443 p80 p22 ban="" r arp="-" hs="-" code sec rc pol="" who="" via j x
  W=$(mktemp -d "$T/w.XXXXXX")
  name=$n
  if [[ $name =~ ^([^:]+):([0-9]+)$ ]]; then name=${BASH_REMATCH[1]}; port=${BASH_REMATCH[2]}; fi

  # 1) 이름 해석
  if [[ $name =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ || $name == *:* ]]; then
    ip=$name
  else
    kind=name
    base=${name%-[mM]}
    all=$(hip "$base-m"); ip=$(head -1 <<<"$all")
    [ "$(grep -c . <<<"$all")" -gt 1 ] && flag="$flag,hosts중복"
    osip=$(hip "$base" | head -1)
    [ -n "$osip" ] || osip=$(getent ahostsv4 "$base" 2>/dev/null | awk 'NR==1{print $1}')
  fi
  if [ "$tip" != - ]; then
    [ "$kind" = name ] && [ "$ip" != "$tip" ] && flag="$flag,hostsIP≠실행때"
    ip=$tip
  fi

  # 브라우저에서 이름으로 접속했다면 DNS 주소일 수 있음 (biostool 은 hosts 파일 주소만 사용)
  if [ "$kind" = name ] && [ -n "$ip" ]; then
    for x in "$base-m" "$base"; do
      r=$(timeout 5 getent -s dns ahostsv4 "$x" 2>/dev/null | awk 'NR==1{print $1}')
      [ -n "$r" ] && [ "$r" != "$ip" ] && [ "$r" != "$osip" ] && { flag="$flag,DNS≠hosts($r)"; break; }
    done
  fi

  # 2) OS 쪽(호스트명) — 관리망 주소와 따로 확인
  if [ -n "$osip" ]; then
    if [ "$osip" = "$ip" ]; then os="IP같음"
    else
      ping -n -q -c 2 -W 2 "$osip" >/dev/null 2>&1 && x=O || x=X
      os="ping:$x,22:$(tcp "$osip" 22)"
    fi
  fi

  if [ -z "$ip" ]; then
    printf '%s\t%s\t%s\t%s\t%s\n' "-m 이름이 hosts 에 없음 OS=$os" "도구오류=$terr" "biostool 은 $HF 의 이름-m 만 봄 → 등록/이름 확인" "$n" "$n" > "$T/out/${W##*/}"
    return
  fi
  U="https://$ip:$port/redfish/v1/"; [[ $ip == *:* ]] && U="https://[$ip]:$port/redfish/v1/"

  # 3) ping·포트
  ping -n -q -c 2 -W 2 "$ip" >/dev/null 2>&1 && p=O || p=X
  p443=$(tcp "$ip" "$port"); p80=$(tcp "$ip" 80); p22=$(tcp "$ip" 22)
  if [ "$p22" = O ]; then
    ban=$(timeout 6 bash -c 'exec 3<>"/dev/tcp/$1/22"; IFS= read -r -t 4 l <&3; printf %s "$l"' _ "$ip" 2>/dev/null)
    case $ban in *mpSSH*) ban="(iLO)" ;; *OpenSSH*) ban="(OpenSSH)" ;; *) ban="" ;; esac
  fi

  # 4) 경로·ARP
  r=$(ip route get "$ip" 2>/dev/null | head -1)
  if [ -z "$r" ]; then via="경로없음"
  elif [[ $r == local* ]]; then via="자기자신"
  elif [[ $r == *" via "* ]]; then via="GW경유"
  else
    via="같은대역"
    x=$(ip neigh show to "$ip" 2>/dev/null)
    case $x in
      *lladdr*REACHABLE*|*lladdr*PERMANENT*) arp=O ;;
      *lladdr*FAILED*) arp=X ;;
      *lladdr*) arp="?" ;;
      *) arp=X ;;
    esac
  fi

  # 5) HTTPS
  if [ "$p443" = O ]; then
    read -r code sec rc <<<"$(web --tlsv1.2)"
    if [ "$rc" != 0 ]; then
      # 프록시 환경변수가 있으면 프록시 경유로는 되는지 확인 (브라우저는 프록시를 쓸 수 있고 biostool 은 안 씀)
      if env | grep -qiE '^(https|all)_proxy=.'; then
        x=$(curl -sk --connect-timeout 8 -m 25 --noproxy '' -o /dev/null -w '%{http_code}' "$U" 2>/dev/null) && flag="$flag,프록시로는됨($x)"
      fi
      case $rc in
        28) hs="무응답" ;;
        52|56) hs="끊김" ;;
        35) case $(cat "$W/e") in
              *"dh key too small"*) hs="TLS실패(dh)" ;;
              *"wrong version number"*|*"unknown protocol"*) hs="TLS실패(TLS아님)" ;;
              *"unsupported protocol"*|*"protocol version"*) hs="TLS실패(버전)" ;;
              *"handshake failure"*) hs="TLS실패(암호)" ;;
              *SYSCALL*) hs="TLS실패(끊김)" ;;
              *) hs="TLS실패(기타)" ;;
            esac ;;
        *) hs="curl$rc" ;;
      esac
      # RHEL8 시스템 암호정책 때문인지 확인: 아래 3번만 정책 파일을 끄고 시도
      #  ① TLS1.2 + biostool(Go)이 쓰는 방식(ECDHE·RSA)  ② TLS1.2 + DHE 포함 전부  ③ TLS1.0/1.1
      read -r code sec rc <<<"$(OPENSSL_CONF=/dev/null web --tlsv1.2 --ciphers 'ECDHE:kRSA:!aNULL:!eNULL:@SECLEVEL=0')"
      if [ "$rc" = 0 ]; then pol="정책차단"
      else
        read -r code sec rc <<<"$(OPENSSL_CONF=/dev/null web --tlsv1.2 --ciphers 'DEFAULT:@SECLEVEL=0')"
        if [ "$rc" = 0 ]; then pol="DHE전용"
        else
          read -r code sec rc <<<"$(OPENSSL_CONF=/dev/null web --tlsv1.0 --tls-max 1.1 --ciphers 'DEFAULT:@SECLEVEL=0')"
          [ "$rc" = 0 ] && pol="구형TLS"
        fi
      fi
    fi
    if [ "$rc" = 0 ]; then
      hs=${pol:-$code}
      # 협상된 TLS 버전/키교환
      x=$(grep -m1 -o 'SSL connection using TLSv[0-9.]* / [A-Za-z0-9_-]*' "$W/e")
      if [ -n "$x" ]; then
        r=${x##* }; x=${x#*TLSv}; x=${x%% *}
        case $r in ECDHE-*) r=ECDHE ;; DHE-*) r=DHE ;; TLS_*) r="" ;; *) r=RSA ;; esac
        tls=" TLS=$x${r:+/$r}"
      fi
      if grep -qiE '^Server:.*iLO' "$W/h" || grep -qE '"Vendor" *: *"(HPE?|Hp)' "$W/b"; then who="(iLO)"
      elif grep -q '"RedfishVersion"' "$W/b"; then who="(BMC)"
      else who="(Redfish아님)"; fi
      [ -z "$pol" ] && [ "${sec%.*}" -ge 10 ] 2>/dev/null && flag="$flag,느림"
    fi
  fi

  if [ "$p443" != O ] && env | grep -qiE '^(https|all)_proxy=.'; then
    x=$(curl -sk --connect-timeout 8 -m 25 --noproxy '' -o /dev/null -w '%{http_code}' "$U" 2>/dev/null) && flag="$flag,프록시로는됨($x)"
  fi

  # 6) 판정
  if [ "$p443" = O ]; then
    case $hs in
      구형TLS) j="TLS1.0/1.1만 됨 → biostool 접속불가, iLO 펌웨어/TLS 설정" ;;
      정책차단) j="curl 만 RHEL8 암호정책에 막힘(약한 키) → biostool 원인 아닐 수 있음, 재실행" ;;
      DHE전용) j="DHE 암호만 지원 → biostool 접속불가, iLO 펌웨어/암호 설정" ;;
      TLS실패*) j="443 열림+TLS 실패 → iLO 리셋·펌웨어 확인" ;;
      무응답)  j="443 열림+응답없음 → iLO 멈춤(리셋) 또는 MTU/방화벽" ;;
      끊김|curl*) j="연결 중 끊김 → iLO 리셋, 중간 방화벽/보안장비" ;;
      *) if [ "$who" = "(Redfish아님)" ]; then j="BMC 가 아닌 웹서버일 수 있음 → hosts 의 -m IP 확인"
         elif [ "$p" = X ]; then j="BMC 접속 정상, ping 만 무응답(ICMP 차단 추정), ping 은 원인 아님 → 재실행"
         else j="지금은 정상(일시적) → 재실행"; fi
         case $terr in x509|tls*|EOF|reset|기타) j="curl 은 되고 도구만 $terr → 도구 오류 원문 전달" ;; esac
         [[ $flag == *느림* ]] && j="$j, conf timeout 늘리기" ;;
    esac
  elif [ "$via" = 경로없음 ] || [ "$p443" = N ]; then j="이 서버에 그 대역 경로 없음 → 라우팅/GW 확인"
  elif [ "$ban" = "(OpenSSH)" ] && [ "$p80" != O ]; then j="이 IP 는 BMC 아닌 OS 로 보임 → hosts 의 -m IP 확인"
  elif [ "$p80" = O ] || [ "$p22" = O ]; then j="장비는 살아있고 443 만 안됨 → iLO 웹포트 설정/ACL/방화벽, iLO 리셋"
  elif [[ "$p443$p80$p22" == *R* ]]; then j="장비는 있는데 접속 거부 → IP 주인 확인, iLO 웹 설정"
  elif [ "$p" = O ]; then j="ping 만 되고 포트 전부 막힘 → 방화벽 또는 다른 장비"
  elif [ "$arp" = X ]; then j="ARP 응답없음 → iLO 전원/케이블/VLAN 또는 IP 틀림"
  elif [ "$arp" != - ]; then j="MAC 은 보이는데 전부 무응답 → IP 충돌/방화벽/iLO 멈춤, 스위치 MAC 확인"
  else j="GW 너머 무응답 → IP·iLO 게이트웨이·중간 방화벽·iLO 전원 확인"
  fi
  # OS 는 되는데 관리망 주소가 안 되면, OS 에서 iLO 의 실제 IP 를 대조
  if [ "$p443" != O ] && [[ $os == ping:O* || $os == *22:O ]]; then
    j="$j. OS 접속됨 → OS 에서 ipmitool lan print 2 로 IP/GW 대조"
  fi

  if [[ $flag == *프록시로는됨* ]]; then j="직접 접속은 안되고 프록시로만 됨 → biostool 은 프록시 미사용, 직접 경로 필요"; fi

  x=$ip; [[ $ip == *:* ]] && x="[$ip]"
  x="$n https://$x"; [ "$port" != 443 ] && x="$x:$port"
  [ "$raw" != - ] && x="$x | 도구: ${raw:0:90}"
  printf '%s\t%s\t%s\t%s\t%s\n' \
    "ping=$p 443=$p443 80=$p80 22=$p22$ban HTTPS=$hs$who$tls" \
    "$via ARP=$arp OS=$os 도구오류=$terr${flag:+ !${flag#,}}" \
    "$j" "$n" "$x" > "$T/out/${W##*/}"
}
export -f hip tcp web one

env | grep -qiE '^(https?|all)_proxy=.' && echo "참고: 프록시 환경변수 있음 (biostool·진단 모두 무시함)"
echo "진단 중: $(wc -l < "$T/list")대"
tr '\t\n' '\0\0' < "$T/list" | xargs -0 -P 50 -n 4 bash -c 'one "$@"' _

rm -f dunr_g[0-9]*.txt
cat "$T/out"/* | awk -F'\t' '{k=$1 FS $2 FS $3; c[k]++; h[k]=h[k] " " $4; if (!(k in x)) x[k]=$5}
  END{for (k in c) print c[k] FS k FS h[k] FS x[k]}' | sort -t$'\t' -k1,1nr -k2,4 |
{
  n=0
  echo "O=됨 X=안됨 R=거부 T=무응답 H=no route N=경로없음"
  while IFS=$'\t' read -r cnt s1 s2 j hosts ex; do
    n=$((n+1)); tr ' ' '\n' <<<"${hosts# }" > "dunr_g$n.txt"
    echo "[$n] ${cnt}대 $s1"
    echo " $s2"
    echo " → $j"
    echo " 예: $ex"
  done
  echo "그룹 $n개, 목록: dunr_g1.txt ~ dunr_g$n.txt"
}
