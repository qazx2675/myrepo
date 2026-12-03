#!/bin/bash
###############################################################################
# ldap_check.sh — 노드 로컬 LDAP/DNS/NTP/autofs 설정 정합성 검사
#
# 배치 위치
#   보통 /user/asdf/ 에 두고 gossh 로 전 노드에서 로컬 실행합니다.
#   같은 디렉터리의 ldap_config.conf 를 읽습니다.
#
# 판별 방식 (3중 교차 검증)
#   DNS/NTP : resolv.conf 의 nameserver + chrony/ntp.conf 의 server 집합
#             (인프라 기본값, 또는 그 인프라의 VIP 대역 하나의 값. DNS 와 NTP 가 같은 묶음이어야 함.
#              노드 IP 가 그 대역에 속하는지는 보지 않음)
#   LDAP    : ldap.conf 의 URI 집합 + binddn + bindpw (키는 소문자)
#   storage : auto.appl 의 storage 이름
#
#   세 가지가 모두 맞는 인프라를 찾습니다. 그런 인프라가 없으면
#   (하나라도 다르면) 그 노드는 인프라가 섞인 것이므로 FAIL 입니다.
#   /etc/sudo-ldap.conf 는 보지 않습니다.
#
#   site 는 auto.appl 의 storage 로 결정합니다.
#   (URI 순서는 사이트마다 겹칠 수 있어 판별 키로 쓸 수 없습니다. 판별이 아니라
#    '결정된 사이트의 기대 순서와 맞는지' 검증에만 씁니다. 순서는 인프라 전용
#    site.<사이트>.uri_order 가 있으면 그것을, 없으면 공통 site.<사이트>.uri_order 를 씁니다.)
#
# 출력   한 줄 요약만 찍습니다.
#          정상: INFO<TAB>LDAP<TAB><infra><TAB><site>
#          실패: FAIL<TAB>LDAP<TAB>UNDEFINED  (원인은 이 스크립트 안에서만 판정, 밖으로는 안 찍음)
# 종료코드  0 = 전부 OK,  1 = 설정 불일치,  2 = 판별 불가 또는 파일 없음
#
# jq 를 쓰지 않습니다. 설정 파일이 평문 key=value 이기 때문입니다.
#
# 기대값 지정 모드 (LDAP_CHECK_EXPECT=1)
#   ldap-config-engine -check 만 씁니다. 엔진이 이 파일 앞에 그 노드 묶음의 기대값(EX_*)을 붙여 보냅니다.
#   인프라를 추측하지 않고 설정 파일도 읽지 않습니다. 파일을 비교한 뒤 /appl 마운트도 확인합니다.
#   이 파일만 단독으로 실행하면 위의 한 줄 출력 그대로이고 df 는 실행하지 않습니다.
###############################################################################

LDAP_CHECK_EXPECT="${LDAP_CHECK_EXPECT:-0}"
CONFIG_FILE="${LDAP_CONFIG:-$(dirname "$0")/ldap_config.conf}"
ROOT="${ROOT:-}"

if [ "$LDAP_CHECK_EXPECT" != "1" ] && [ ! -f "$CONFIG_FILE" ]; then
    echo "FAIL	LDAP	UNDEFINED"
    exit 2
fi

###############################################################################
# 설정 파일 읽기
###############################################################################

# 양식 블록(@template ~ @end)을 뺀 설정 내용. 양식 안의 내용은 설정으로 읽지 않습니다.
CONF_TEXT=""
if [ "$LDAP_CHECK_EXPECT" != "1" ]; then
    CONF_TEXT="$(awk '
    { t = $0; sub(/^[ \t]+/, "", t); sub(/[ \t\r]+$/, "", t) }
    t ~ /^@template([ \t]|$)/ { inside = 1; next }
    inside { if (t == "@end") inside = 0; next }
    { print }
' "$CONFIG_FILE")"
fi

# conf_get <키> : 평문 key=value 에서 값 하나를 꺼냅니다. 키의 '.' 은 그대로 매칭.
conf_get()
{
    local key esc
    key="$1"
    esc="$(printf '%s' "$key" | sed 's/[.[\*^$]/\\&/g')"
    printf '%s\n' "$CONF_TEXT" \
        | sed -n "s/^[[:space:]]*${esc}[[:space:]]*=[[:space:]]*\(.*\)\$/\1/p" \
        | head -n1 | sed 's/[[:space:]]*$//'
}

# conf_list <키> : 쉼표로 구분된 값을 한 줄에 하나씩.
conf_list()
{
    conf_get "$1" | tr ',' '\n' | sed 's/^[[:space:]]*//; s/[[:space:]]*$//' | sed '/^$/d'
}

# 정의된 인프라 이름들
INFRAS="$(printf '%s\n' "$CONF_TEXT" | sed -n 's/^[[:space:]]*infra\.\([^.]*\)\..*$/\1/p' | sort -u)"

if [ "$LDAP_CHECK_EXPECT" != "1" ] && [ -z "$INFRAS" ]; then
    echo "FAIL	LDAP	UNDEFINED"
    exit 2
fi

# 인프라의 VIP 대역 이름들 (infra.<이름>.vip.<VIP 이름>.net/dns/ntp)
vip_names()
{
    printf '%s\n' "$CONF_TEXT" | sed -n "s/^[[:space:]]*infra\.$1\.vip\.\([^.]*\)\..*\$/\1/p" | sort -u
}

# 인프라의 사이트 이름들
site_names()
{
    printf '%s\n' "$CONF_TEXT" | sed -n "s/^[[:space:]]*infra\.$1\.site\.\([^.]*\)\..*\$/\1/p" | sort -u
}

S4_ENABLED="$(conf_get s4.enabled)"
S4_PREFIX="$(conf_get s4.prefix)"
S4_SERVICES="$(conf_get s4.services)"
if [ "$LDAP_CHECK_EXPECT" = "1" ]; then
    S4_ENABLED="$EX_S4_ENABLED"; S4_PREFIX="$EX_S4_PREFIX"; S4_SERVICES="$EX_S4_SERVICES"
fi

###############################################################################
# 공통 : 순서 무관 집합 비교 (기준값 = 실제값)
###############################################################################

same_set()
{
    local a b
    a="$(printf '%s\n' "$1" | sed '/^$/d' | sort -u)"
    b="$(printf '%s\n' "$2" | sed '/^$/d' | sort -u)"
    [ -n "$a" ] && [ "$a" = "$b" ]
}

###############################################################################
# 이 노드의 실제 설정값 읽기
###############################################################################

NODE_HOST="$(hostname -s 2>/dev/null || hostname)"

OS_MAJOR="$(sed -n 's/.*release \([0-9][0-9]*\).*/\1/p' "$ROOT/etc/redhat-release" 2>/dev/null | head -n1)"
if [ -z "$OS_MAJOR" ]; then
    OS_MAJOR="$(sed -n 's/^VERSION_ID="\{0,1\}\([0-9][0-9]*\).*/\1/p' "$ROOT/etc/os-release" 2>/dev/null | head -n1)"
fi
if [ -z "$OS_MAJOR" ]; then
    echo "FAIL	LDAP	UNDEFINED"
    exit 2
fi

# s4 예외 판정 (설정 파일의 규칙을 그대로 따릅니다)
IS_S4=0
if [ "$S4_ENABLED" = "true" ] && [ -n "$S4_PREFIX" ]; then
    case "$NODE_HOST" in
        "$S4_PREFIX"*) IS_S4=1 ;;
    esac
fi

s4_has()
{
    case ",$S4_SERVICES," in
        *",$1,"*) return 0 ;;
    esac
    return 1
}

if [ "$OS_MAJOR" -le 7 ]; then
    AUTH_FILE="/etc/nslcd.conf";     AUTH_KIND=nslcd
elif [ "$IS_S4" = "1" ] && s4_has nslcd; then
    AUTH_FILE="/etc/nslcd.conf";     AUTH_KIND=nslcd
else
    AUTH_FILE="/etc/sssd/sssd.conf"; AUTH_KIND=sssd
fi

if [ "$OS_MAJOR" -le 7 ]; then
    TIME_FILE="/etc/ntp.conf";    TIME_KIND=ntp
elif [ "$IS_S4" = "1" ] && s4_has ntp; then
    TIME_FILE="/etc/ntp.conf";    TIME_KIND=ntp
else
    TIME_FILE="/etc/chrony.conf"; TIME_KIND=chrony
fi

# --- DNS : resolv.conf 의 nameserver ---
ACTUAL_DNS="$(awk '$1 == "nameserver" { print $2 }' "$ROOT/etc/resolv.conf" 2>/dev/null)"

# --- NTP : server / pool 의 대상 주소 ---
ACTUAL_NTP="$(awk '$1 == "server" || $1 == "pool" { print $2 }' "$ROOT$TIME_FILE" 2>/dev/null)"

# --- LDAP : ldap.conf 의 URI 순서 / BINDDN / BINDPW ---
ACTUAL_URI_LINE="$(awk 'tolower($1) == "uri" { $1=""; sub(/^[ \t]+/,""); print; exit }' \
                    "$ROOT/etc/openldap/ldap.conf" 2>/dev/null)"
ACTUAL_URIS="$(printf '%s\n' "$ACTUAL_URI_LINE" | tr ' \t' '\n\n' | sed '/^$/d')"
ACTUAL_BINDDN="$(awk '$1 == "binddn" { $1=""; sub(/^[ \t]+/,""); print; exit }' \
                    "$ROOT/etc/openldap/ldap.conf" 2>/dev/null)"
ACTUAL_BINDPW="$(awk '$1 == "bindpw" { $1=""; sub(/^[ \t]+/,""); print; exit }' \
                    "$ROOT/etc/openldap/ldap.conf" 2>/dev/null)"

# --- auto.appl : /appl 로 시작하는 줄의 storage ---
#     "store:/appl1" 과 "store/appl1" 두 형식 모두 처리합니다.
ACTUAL_STORAGE="$(awk '$1 ~ /^\/appl/ { t=$3; sub(/[:/].*$/,"",t); if (t != "") print t }' \
                    "$ROOT/etc/auto.appl" 2>/dev/null | sort -u)"
ACTUAL_MOUNT="$(awk '$1 ~ /^\/appl/ { t=$3; sub(/^[^:/]*[:]/,"",t); if (t != "") print t; exit }' \
                    "$ROOT/etc/auto.appl" 2>/dev/null)"

# --- auto.appl : /wappl 로 시작하는 줄의 mountpoint (있을 때만 검사, 선택 항목) ---
ACTUAL_WAPPL_MOUNT="$(awk '$1 ~ /^\/wappl/ { t=$3; sub(/^[^:/]*[:]/,"",t); if (t != "") print t; exit }' \
                    "$ROOT/etc/auto.appl" 2>/dev/null)"

###############################################################################
# 기대값 지정 모드 (LDAP_CHECK_EXPECT=1, ldap-config-engine -check 가 씀)
#
# 엔진이 앞에 붙이는 값
#   EX_URI_LINE EX_BINDDN EX_BINDPW EX_STORAGE EX_MOUNT EX_WAPPL
#   EX_DNS EX_NTP      한 줄에 하나씩
#   EX_SHA             양식 파일마다 "<경로> <SHA-256>" 한 줄. 여기 있는 파일은 내용 전체를 비교
#   EX_APPL            비교할 auto.appl (/etc/auto.appl 또는 /root/auto.appl)
#   EX_MOUNT_MODE      strict = 다르면 FAIL, soft = 재시작하지 않은 직후라 WARN,
#                      hold   = /root 로 이동한 상태라 df 를 실행하지 않고 보류(HOLD)
#
# 출력 (엔진이 읽는 줄. 비밀번호 등 설정값은 넣지 않음)
#   NCHK|WHY|<파일>|<다른 항목>
#   NCHK|STORAGE|<auto.appl 의 storage 이름>      엔진이 사이트 이름으로 바꿔 보여줌
#   NCHK|FILES|<OK|FAIL>|<다른 파일(쉼표로 구분) 또는 ->
#   NCHK|MOUNT|<OK|WARN|HOLD|FAIL>|<이유>|<현재>|<설정>|<안내>
#   RESULT|<호스트>|<OK|WARN|HOLD|FAIL>
# MOUNT 의 이유: same, mismatch, unmounted, timeout, noappl, badappl, error, moved
###############################################################################

EX_DIFF=""
differ()   # differ <파일> <다른 항목>
{
    case ",$EX_DIFF," in
        *",$1,"*) ;;
        *) EX_DIFF="${EX_DIFF:+$EX_DIFF,}$1" ;;
    esac
    echo "NCHK|WHY|$1|$2"
}

# same_value <파일> <항목> <기대값> <실제값> : 같은 키가 두 번 있으면 실제값이 여러 줄이라 다르다고 봅니다.
same_value()
{
    [ "$3" = "$4" ] || differ "$1" "$2"
}

# begin_file <논리 경로> : 키별로 비교해야 하면 0. 파일이 없거나 양식 파일이라 여기서 끝났으면 1
begin_file()
{
    local real="$ROOT$1" want got
    if [ ! -f "$real" ] || [ ! -r "$real" ]; then
        differ "$1" "파일이 없거나 읽을 수 없음"
        return 1
    fi
    want="$(printf '%s\n' "$EX_SHA" | awk -v p="$1" '$1 == p { print $2 }')"
    [ -n "$want" ] || return 0
    got="$(sha256sum < "$real" 2>/dev/null | awk '{ print $1 }')"
    if [ -z "$got" ]; then
        differ "$1" "sha256sum 을 실행할 수 없음"
    elif [ "$got" != "$want" ]; then
        differ "$1" "양식으로 만든 내용과 다름"
    fi
    return 1
}

# "KEY value" 형식에서 키(대소문자 무시)의 값 또는 적힌 그대로의 키 이름을 모두 출력합니다.
word_values() { awk -v k="$2" -v what=value "$WORD_AWK" "$1"; }
word_keys()   { awk -v k="$2" -v what=key   "$WORD_AWK" "$1"; }
WORD_AWK='
    { line = $0; sub(/^[ \t]+/, "", line) }
    line ~ /^#/ { next }
    {
        key = line; sub(/[ \t].*$/, "", key)
        if (tolower(key) != k) next
        if (what == "key") { print key; next }
        sub(/^[^ \t]+[ \t]*/, "", line); print line
    }'

# "key = value" 형식에서 키의 값을 모두 출력합니다. 셋째 인자가 있으면 그 글자로 시작하는 섹션만 봅니다.
ini_values()
{
    awk -v k="$2" -v sec="${3:-}" '
        BEGIN { on = (sec == "") }
        { line = $0; sub(/^[ \t]+/, "", line) }
        line ~ /^[#;]/ { next }
        sec != "" && substr(line, 1, 1) == "[" { on = (index(line, sec) == 1); next }
        on {
            p = index(line, "=")
            if (!p) next
            key = substr(line, 1, p - 1); sub(/[ \t]+$/, "", key)
            if (key != k) next
            line = substr(line, p + 1); sub(/^[ \t]+/, "", line); print line
        }' "$1"
}

# auto.appl 과 df 의 "서버:경로" 를 나눕니다. 결과는 SRV, PTH, COLON(서버 뒤에 : 이 있었는지). 문제가 있으면 이유를 돌려줍니다.
# "서버/경로" 형식도 받고, 경로 끝의 / 는 뺍니다. IPv6 주소는 [주소]:/경로 형식입니다.
LOC_AWK='
    function loc(s,   p) {
        SRV = ""; PTH = ""; COLON = 0
        if (s ~ /^\[[0-9A-Fa-f:.]+\]:\//) {
            p = index(s, "]"); SRV = substr(s, 2, p - 2); PTH = substr(s, p + 2); COLON = 1
        } else {
            p = index(s, "/")
            if (!p) return "서버와 경로를 읽을 수 없는 형식"
            SRV = substr(s, 1, p - 1); PTH = substr(s, p)
            if (SRV ~ /:$/) { COLON = 1; sub(/:$/, "", SRV) }
            if (SRV ~ /,/ || PTH ~ /,[^\/,]*:\//) return "서버가 여러 대"
            if (SRV !~ /^[A-Za-z0-9._-]+$/) return "서버와 경로를 읽을 수 없는 형식"
        }
        if (PTH ~ /["\\$&]/) return "서버와 경로를 읽을 수 없는 형식"
        sub(/\/+$/, "", PTH)
        if (PTH == "") PTH = "/"
        return ""
    }'

# appl_entry </appl 또는 /wappl> <auto.appl 파일> : 첫 칸이 정확히 그 이름인 줄의 서버와 경로를 ENTRY_* 에 넣습니다.
#   ENTRY_N = 줄 수, ENTRY_ERR = 읽을 수 없는 이유
appl_entry()
{
    local out
    out="$(awk -v key="$1" "$LOC_AWK"'
        { sub(/\r$/, "") }
        $1 == key {
            n++; cnt = 0
            for (i = 2; i <= NF; i++) if (substr($i, 1, 1) != "-") cnt++
            if (n > 1) next
            if (cnt == 0) err = "서버와 경로가 없음"
            else if (cnt > 1) err = "서버(마운트 위치)가 여러 개"
            else err = loc($NF)
            srv = SRV; pth = PTH
        }
        END {
            if (n > 1) err = "줄이 여러 개"
            printf "%d\n%s\n%s\n%s\n", n, err, srv, pth
        }' "$2" 2>/dev/null)"
    { read -r ENTRY_N; IFS= read -r ENTRY_ERR; IFS= read -r ENTRY_SRV; IFS= read -r ENTRY_PATH; } <<ENTRY_EOF
$out
ENTRY_EOF
}

expect_files()
{
    local f a logical

    f=/etc/openldap/ldap.conf
    if begin_file $f; then
        same_value $f "URI" "$EX_URI_LINE" "$(word_values "$ROOT$f" uri)"
        same_value $f "binddn" "$EX_BINDDN" "$(word_values "$ROOT$f" binddn)"
        same_value $f "bindpw" "$EX_BINDPW" "$(word_values "$ROOT$f" bindpw)"
        for a in binddn bindpw; do
            case "$(word_keys "$ROOT$f" $a)" in
                *[A-Z]*) differ $f "$a 키가 소문자가 아님" ;;
            esac
        done
    fi

    f=/etc/autofs.conf
    if begin_file $f; then
        a="$(ini_values "$ROOT$f" ldap_uri | sed 's/^"//; s/"[[:space:]]*$//')"
        same_value $f "ldap_uri" "$EX_URI_LINE" "$a"
    fi

    f=/etc/autofs_ldap_auth.conf
    if begin_file $f; then
        a="$(sed -n 's/^\(.*[[:space:]]\)\{0,1\}user="\([^"]*\)".*/\2/p' "$ROOT$f" | xml_unescape)"
        same_value $f "user" "$EX_BINDDN" "$a"
        a="$(sed -n 's/^\(.*[[:space:]]\)\{0,1\}secret="\([^"]*\)".*/\2/p' "$ROOT$f" | xml_unescape)"
        same_value $f "secret" "$EX_BINDPW" "$a"
    fi

    f="$AUTH_FILE"
    if begin_file $f; then
        if [ "$AUTH_KIND" = "nslcd" ]; then
            same_value $f "uri" "$EX_URI_LINE" "$(word_values "$ROOT$f" uri)"
            same_value $f "binddn" "$EX_BINDDN" "$(word_values "$ROOT$f" binddn)"
            same_value $f "bindpw" "$EX_BINDPW" "$(word_values "$ROOT$f" bindpw)"
        else
            same_value $f "ldap_uri" "$EX_URI_LINE" "$(ini_values "$ROOT$f" ldap_uri '[domain/')"
            same_value $f "ldap_default_bind_dn" "$EX_BINDDN" "$(ini_values "$ROOT$f" ldap_default_bind_dn '[domain/')"
            same_value $f "ldap_default_authtok" "$EX_BINDPW" "$(ini_values "$ROOT$f" ldap_default_authtok '[domain/')"
        fi
    fi

    f=/etc/resolv.conf
    if begin_file $f; then
        same_set "$EX_DNS" "$ACTUAL_DNS" || differ $f "nameserver(DNS)"
    fi

    f="$TIME_FILE"
    if begin_file $f; then
        same_set "$EX_NTP" "$ACTUAL_NTP" || differ $f "server(NTP)"
    fi

    # auto.appl 은 고른 위치의 파일을 보고, 양식은 항상 /etc/auto.appl 이름으로 찾습니다.
    logical="$EX_APPL"
    EX_SHA="$(printf '%s\n' "$EX_SHA" | sed "s#^/etc/auto.appl #$logical #")"
    if [ -f "$ROOT$logical" ]; then
        appl_entry /appl "$ROOT$logical"
        if [ -n "$ENTRY_SRV" ]; then
            echo "NCHK|STORAGE|$ENTRY_SRV"
        fi
    fi
    if begin_file "$logical"; then
        if [ "$ENTRY_N" != "1" ] || [ -n "$ENTRY_ERR" ]; then
            differ "$logical" "/appl 줄 (${ENTRY_ERR:-줄이 없음})"
        else
            [ "$ENTRY_SRV" = "$EX_STORAGE" ] || differ "$logical" "/appl 의 storage"
            [ "$ENTRY_PATH" = "$(trim_slash "$EX_MOUNT")" ] || differ "$logical" "/appl 의 경로"
        fi
        if [ -n "$EX_WAPPL" ]; then
            appl_entry /wappl "$ROOT$logical"
            if [ "$ENTRY_N" != "1" ] || [ -n "$ENTRY_ERR" ] || [ "$ENTRY_SRV" != "$EX_STORAGE" ] ||
               [ "$ENTRY_PATH" != "$(trim_slash "$EX_WAPPL")" ]; then
                differ "$logical" "/wappl 줄"
            fi
        fi
    fi
}

trim_slash()
{
    printf '%s\n' "$1" | sed -e 's#//*$##' -e 's#^$#/#'
}

#------------------------------------------------------------------------------
# /appl 마운트 확인
#
#   df 와 getent 는 NFS 나 DNS 가 응답하지 않으면 끝나지 않을 수 있습니다.
#   - 출력을 gossh 와 분리된 임시파일로 보내고 별도 프로세스 그룹에서 백그라운드로 실행합니다.
#   - 노드마다 합쳐서 15초까지만 기다리고, 넘으면 종료 신호(KILL)만 보낸 뒤 끝나기를 기다리지 않습니다.
#     커널에서 대기 중인(D 상태) 프로세스는 신호를 받아도 바로 끝나지 않으므로 wait 를 쓰지 않습니다.
#   - 시간은 /proc/uptime 으로 잽니다. 재시작한 chronyd/ntpd 가 시계를 바꿔도 영향을 받지 않습니다.
#   - df 말고는 /appl 을 건드리는 명령을 쓰지 않습니다.
#------------------------------------------------------------------------------

MOUNT_LIMIT=1500    # 1/100초 단위 (15초)
MT_DIR=""
MT_PIDS=""

uptime_cs()
{
    local up
    read -r up _ < /proc/uptime
    up="${up/./}"
    case "$up" in
        ""|*[!0-9]*) return 1 ;;
    esac
    UPTIME_CS=$((10#$up))
}

# bg_start <결과 파일 이름> <명령...> : 끝나면 결과 파일 끝에 "@rc=<종료 코드>" 줄이 붙습니다.
bg_start()
{
    local out="$MT_DIR/$1"
    shift
    : > "$out"
    # set -m : 이 작업만의 새 프로세스 그룹을 만듭니다. 만들지 못해도 kill_job 이 확인하고 처리합니다.
    set -m
    ( "$@"; printf '\n@rc=%s\n' "$?" ) </dev/null >"$out" 2>/dev/null &
    # 번호가 다른 프로세스에 다시 쓰인 것을 알 수 있게 시작 시각도 기록합니다. 읽지 못하면 비워 둡니다.
    proc_stat "$!"
    MT_PIDS="$MT_PIDS $!:$PS_START:$out"
    disown "$!"
    set +m
}

# proc_stat <PID> : 부모 PID, 프로세스 그룹, 시작 시각을 PS_* 에 넣습니다. 읽지 못하면 모두 비우고 1
proc_stat()
{
    local st="" f
    PS_PPID=""; PS_PGRP=""; PS_START=""
    { IFS= read -r st < "/proc/$1/stat"; } 2>/dev/null
    case "$st" in
        *")"*) ;;
        *) return 1 ;;
    esac
    f=( ${st##*)} )
    [ "${#f[@]}" -ge 20 ] || return 1
    PS_PPID="${f[1]}"; PS_PGRP="${f[2]}"; PS_START="${f[19]}"
}

# kill_job <PID> <시작 시각> : bg_start 가 만든 작업에만 종료 신호를 보냅니다.
#   - PID 가 1보다 큰 숫자이고, 지금도 이 스크립트의 자식이며 시작 시각이 기록과 같아야 합니다.
#     하나라도 확인하지 못하면(끝났거나, 번호가 다시 쓰였거나, 읽지 못함) 아무 신호도 보내지 않습니다.
#   - 그 작업만의 새 그룹(그룹 번호 = PID)이고 이 스크립트의 그룹이 아닐 때만 그룹 전체에 보냅니다.
#     새 그룹이 만들어지지 않았으면 그 자식 하나에만 보냅니다(sshd, 다른 프로세스는 건드리지 않음).
kill_job()
{
    local own
    case "$1" in ""|*[!0-9]*) return 0 ;; esac
    case "$2" in ""|*[!0-9]*) return 0 ;; esac
    if [ "$1" -le 1 ] || [ "$1" = "$$" ]; then return 0; fi
    proc_stat "$$" || return 0
    own="$PS_PGRP"
    proc_stat "$1" || return 0
    if [ "$PS_PPID" != "$$" ] || [ "$PS_START" != "$2" ]; then return 0; fi
    if [ "$PS_PGRP" = "$1" ] && [ "$PS_PGRP" != "$own" ]; then
        kill -KILL -- "-$1" 2>/dev/null
    else
        kill -KILL "$1" 2>/dev/null
    fi
    return 0
}

bg_done() { grep -q '^@rc=' "$1" 2>/dev/null; }

# 제한 시간 안에 모두 끝나면 0
bg_wait()
{
    local p all
    while :; do
        all=1
        for p in $MT_PIDS; do
            bg_done "${p##*:}" || all=0
        done
        [ "$all" = "1" ] && return 0
        uptime_cs
        [ "$UPTIME_CS" -lt "$MT_DEADLINE" ] || return 1
        sleep 0.2
    done
}

# 끝나지 않은 작업에 종료 신호만 보내고 임시파일을 지웁니다. 어느 것도 기다리지 않습니다.
mount_cleanup()
{
    local p rest
    for p in $MT_PIDS; do
        bg_done "${p##*:}" && continue
        rest="${p#*:}"
        kill_job "${p%%:*}" "${rest%%:*}"
    done
    MT_PIDS=""
    if [ -n "$MT_DIR" ]; then
        rm -f "$MT_DIR/df" "$MT_DIR/ns1" "$MT_DIR/ns2"
        rmdir "$MT_DIR" 2>/dev/null
        MT_DIR=""
    fi
}

# 결과 줄의 칸을 나누는 | 와 제어문자를 바꿉니다.
clean_field() { printf '%s' "$1" | tr '|\000-\037\177' '[?*]'; }

# put_mount <상태> <이유> <현재> <설정> <안내>
#   재시작하지 않은 직후(soft)에는 다름, 미마운트, 응답 없음만 WARN 으로 낮춥니다.
put_mount()
{
    MOUNT_ST="$1"
    if [ "$1" = "FAIL" ] && [ "$EX_MOUNT_MODE" = "soft" ]; then
        case "$2" in
            mismatch|unmounted|timeout) MOUNT_ST=WARN ;;
        esac
    fi
    echo "NCHK|MOUNT|$MOUNT_ST|$2|$(clean_field "${3:--}")|$(clean_field "${4:--}")|$5"
}

is_ip()
{
    case "$1" in
        *:*) return 0 ;;
        *[!0-9.]*|"") return 1 ;;
        *.*.*.*) return 0 ;;
    esac
    return 1
}

# ip_list <서버> <getent 결과 파일> : 비교할 IP 목록. 서버가 IP 이면 조회하지 않고 그대로 씁니다.
ip_list()
{
    if is_ip "$1"; then
        printf '%s\n' "$1"
    else
        awk '/^@rc=/ { exit } NF { print $1 }' "$2"
    fi | tr 'A-F' 'a-f' | sed 's/^::ffff:\([0-9.]*\)$/\1/' | sort -u
}

# 서버 이름이 같거나, 찾은 IP 중 같은 값이 있으면 0. 시간이 넘으면 2
same_server()
{
    local ip
    [ "$1" = "$2" ] && return 0
    is_ip "$1" || bg_start ns1 getent ahosts "$1"
    is_ip "$2" || bg_start ns2 getent ahosts "$2"
    bg_wait || return 2
    for ip in $(ip_list "$1" "$MT_DIR/ns1"); do
        ip_list "$2" "$MT_DIR/ns2" | grep -qxF "$ip" && return 0
    done
    return 1
}

mount_check()
{
    local f="$ROOT/etc/auto.appl" want srv pth out rc rows fs on err csrv cpth colon cur

    if [ "$EX_MOUNT_MODE" = "hold" ]; then
        put_mount HOLD moved - - "/etc/auto.appl 이 /root 로 이동됨 → mv_appl.sh 실행 후 다시 체크"
        return
    fi
    if [ ! -f "$f" ] || [ ! -r "$f" ]; then
        put_mount FAIL noappl - - "/etc/auto.appl 이 없거나 읽을 수 없음"
        return
    fi
    appl_entry /appl "$f"
    if [ "$ENTRY_N" = "0" ]; then
        put_mount FAIL noappl - - "/etc/auto.appl 에 /appl 줄이 없음"
        return
    fi
    if [ "$ENTRY_N" != "1" ] || [ -n "$ENTRY_ERR" ]; then
        put_mount FAIL badappl - - "/etc/auto.appl 의 /appl 줄: ${ENTRY_ERR:-읽을 수 없음}"
        return
    fi
    srv="$ENTRY_SRV"; pth="$ENTRY_PATH"; want="$srv:$pth"

    if ! MT_DIR="$(mktemp -d /tmp/ldap_mount.XXXXXX 2>/dev/null)" || ! uptime_cs 2>/dev/null; then
        put_mount FAIL error - "$want" "마운트 확인을 시작하지 못함 (/tmp, /proc 확인 필요)"
        return
    fi
    MT_DEADLINE=$((UPTIME_CS + MOUNT_LIMIT))

    bg_start df env LC_ALL=C df -hP /appl
    if ! bg_wait; then
        put_mount FAIL timeout - "$want" "15초 안에 df 가 끝나지 않음(응답 없음)"
        return
    fi

    # 첫 줄은 제목. 둘째 줄부터 Filesystem 칸과 Mounted on 칸(여섯째 칸부터 끝까지)을 읽습니다.
    out="$(awk "$LOC_AWK"'
        /^@rc=/ { rc = substr($0, 5); next }
        NR > 1 && NF {
            rows++
            if (rows > 1) next
            fs = $1; on = $6
            for (i = 7; i <= NF; i++) on = on " " $i
            err = loc(fs); srv = SRV; pth = PTH; colon = COLON
        }
        END { printf "%s\n%d\n%s\n%s\n%s\n%s\n%s\n%d\n", rc, rows, fs, on, err, srv, pth, colon }' "$MT_DIR/df")"
    {
        read -r rc; read -r rows; IFS= read -r fs; IFS= read -r on
        IFS= read -r err; IFS= read -r csrv; IFS= read -r cpth; read -r colon
    } <<DF_EOF
$out
DF_EOF

    case "$rc" in
        126|127) put_mount FAIL error - "$want" "df 를 실행할 수 없음"; return ;;
    esac
    if [ "$rc" != "0" ] || [ "$rows" != "1" ]; then
        put_mount FAIL unmounted - "$want" "마운트되지 않음(df 로 /appl 을 확인할 수 없음)"
        return
    fi
    cur="$fs"
    [ "$on" = "/appl" ] || cur="$fs (Mounted on $on)"
    # NFS 는 "서버:/경로" 입니다. 로컬 디스크나 autofs(ldap:... 포함)만 보이면 마운트되지 않은 것입니다.
    case "$colon $fs" in
        1\ ldap://*|1\ ldaps://*|0\ *)
            put_mount FAIL unmounted "$cur" "$want" "마운트되지 않음"
            return ;;
    esac
    if [ -n "$err" ] || [ "$on" != "/appl" ] || [ "$cpth" != "$pth" ]; then
        put_mount FAIL mismatch "$cur" "$want" "설정과 다름"
        return
    fi
    same_server "$csrv" "$srv"
    case $? in
        0) put_mount OK same "$cur" "$want" "" ;;
        2) put_mount FAIL timeout "$cur" "$want" "15초 안에 서버 이름 조회(getent)가 끝나지 않음(응답 없음)" ;;
        *) put_mount FAIL mismatch "$cur" "$want" "설정과 다름(같은 서버 IP 를 찾지 못함)" ;;
    esac
}

expect_main()
{
    local files=OK final
    # 언어 설정에 따라 글자 비교와 명령 출력이 달라지지 않게 합니다.
    export LC_ALL=C
    expect_files
    [ -z "$EX_DIFF" ] || files=FAIL
    echo "NCHK|FILES|$files|${EX_DIFF:--}"

    trap mount_cleanup EXIT
    trap 'exit 1' HUP INT TERM
    MOUNT_ST=FAIL
    mount_check
    mount_cleanup

    final="$MOUNT_ST"
    [ "$files" = "OK" ] || final=FAIL
    echo "RESULT|$NODE_HOST|$final"
    [ "$final" != "FAIL" ]
    exit
}

# 적용이 & < > " 를 XML 형식으로 바꿔 넣으므로, 비교 전에 원래 값으로 되돌립니다(& 는 마지막에).
xml_unescape()
{
    sed -e 's/&lt;/</g' -e 's/&gt;/>/g' -e 's/&quot;/"/g' -e 's/&amp;/\&/g'
}

if [ "$LDAP_CHECK_EXPECT" = "1" ]; then
    expect_main
fi

###############################################################################
# 인프라 판별 : DNS/NTP, LDAP, storage 가 모두 맞는 인프라를 찾습니다.
#
#   DNS/NTP 나 LDAP 값을 여러 인프라가 같이 쓰더라도, 세 가지가 모두 맞는 인프라만 고릅니다.
#   세 가지가 한 인프라에서 모두 맞지 않으면(인프라가 섞인 노드) 판별하지 않고 FAIL 입니다.
#   사이트는 그 인프라 안에서 auto.appl 의 storage 로 정합니다(같은 storage 의 사이트가 여럿이면 mountpoint, URI 순서 순으로 맞는 쪽).
###############################################################################

# ldap_matches <인프라> : ldap.conf 의 URI 집합 + binddn + bindpw 가 그 인프라 값과 같은가
ldap_matches()
{
    local i="$1" k v expect_uris=""
    for k in uri1 uri2 uri3; do
        v="$(conf_get "infra.$i.$k")"
        [ -z "$v" ] && continue
        [ "$v" = "NONE" ] && continue
        expect_uris="$expect_uris$v
"
    done
    same_set "$expect_uris" "$ACTUAL_URIS" &&
        [ "$(conf_get "infra.$i.binddn")" = "$ACTUAL_BINDDN" ] &&
        [ "$(conf_get "infra.$i.bindpw")" = "$ACTUAL_BINDPW" ]
}

# site_order <인프라> <사이트> : 그 사이트의 URI 순서(쉼표 구분). 인프라 전용 순서가 없으면 공통 순서.
site_order()
{
    local o
    o="$(conf_list "infra.$1.site.$2.uri_order")"
    [ -n "$o" ] || o="$(conf_list "site.$2.uri_order")"
    printf '%s\n' "$o"
}

# site_uri_line <인프라> <사이트> : 그 사이트의 기대 ldap.conf uri 줄 (NONE 은 건너뜀)
site_uri_line()
{
    local k v line=""
    for k in $(site_order "$1" "$2"); do
        v="$(conf_get "infra.$1.$k")"
        [ -z "$v" ] && continue
        [ "$v" = "NONE" ] && continue
        line="$line${line:+ }$v"
    done
    printf '%s\n' "$line"
}

# dnsntp_matches <인프라> : 노드의 DNS 와 NTP 가 같은 묶음(인프라 기본값 또는 VIP 대역 하나)의 값과 모두 같은가.
#   맞으면 DNSNTP_SET 에 그 묶음 이름을 넣습니다(기본값이면 빈 문자열).
DNSNTP_SET=""
dnsntp_matches()
{
    local i="$1" v
    DNSNTP_SET=""
    if same_set "$(conf_list "infra.$i.dns")" "$ACTUAL_DNS" &&
       same_set "$(conf_list "infra.$i.ntp")" "$ACTUAL_NTP"; then
        return 0
    fi
    for v in $(vip_names "$i"); do
        if same_set "$(conf_list "infra.$i.vip.$v.dns")" "$ACTUAL_DNS" &&
           same_set "$(conf_list "infra.$i.vip.$v.ntp")" "$ACTUAL_NTP"; then
            DNSNTP_SET="$v"
            return 0
        fi
    done
    return 1
}

# storage 가 여러 개 잡히면 auto.appl 이 오염된 것이므로 판별하지 않습니다.
ONE_STORAGE=0
if [ "$(printf '%s\n' "$ACTUAL_STORAGE" | sed '/^$/d' | wc -l)" = "1" ]; then
    ONE_STORAGE=1
fi

INFRA=""
SITE=""
SET=""
if [ "$ONE_STORAGE" = "1" ]; then
    for i in $INFRAS; do
        dnsntp_matches "$i" || continue
        ldap_matches "$i" || continue
        # storage 가 같은 사이트가 여럿이면 mountpoint 가 맞는 사이트, 그다음 URI 순서까지 맞는 사이트를 고릅니다.
        best="" best_score=-1
        for s in $(site_names "$i"); do
            [ "$(conf_get "infra.$i.site.$s.storage")" = "$ACTUAL_STORAGE" ] || continue
            score=0
            [ "$(conf_get "infra.$i.site.$s.mountpoint")" = "$ACTUAL_MOUNT" ] && score=$((score + 2))
            [ "$(site_uri_line "$i" "$s")" = "$ACTUAL_URI_LINE" ] && score=$((score + 1))
            if [ "$score" -gt "$best_score" ]; then
                best="$s"
                best_score=$score
            fi
        done
        if [ -n "$best" ]; then
            INFRA="$i"
            SITE="$best"
            SET="$DNSNTP_SET"
        fi
        [ -n "$INFRA" ] && break
    done
fi

if [ -z "$INFRA" ]; then
    echo "FAIL	LDAP	UNDEFINED"
    exit 1
fi

RC=0
# 파일별 결과는 더 이상 화면에 찍지 않고, RC 만 조용히 추적합니다.
# 사람이 원인을 봐야 할 때는 이 스크립트를 노드에서 직접 실행해 디버깅하십시오.
report()
{
    [ "$1" = "0" ] || RC=1
}

###############################################################################
# 파일별 최종 검사
###############################################################################

EXPECT_BINDDN="$(conf_get "infra.$INFRA.binddn")"
EXPECT_BINDPW="$(conf_get "infra.$INFRA.bindpw")"

# 결정된 사이트의 기대 URI 순서 (NONE 은 건너뜀)
EXPECT_URI_LINE=""
for k in $(site_order "$INFRA" "$SITE"); do
    v="$(conf_get "infra.$INFRA.$k")"
    [ -z "$v" ] && continue
    [ "$v" = "NONE" ] && continue
    if [ -z "$EXPECT_URI_LINE" ]; then
        EXPECT_URI_LINE="$v"
    else
        EXPECT_URI_LINE="$EXPECT_URI_LINE $v"
    fi
done

# DNS/NTP 의 기대값: 판별 때 맞았던 묶음(인프라 기본값 또는 VIP 대역 하나)
if [ -n "$SET" ]; then
    EXPECT_DNS="$(conf_list "infra.$INFRA.vip.$SET.dns")"
    EXPECT_NTP="$(conf_list "infra.$INFRA.vip.$SET.ntp")"
else
    EXPECT_DNS="$(conf_list "infra.$INFRA.dns")"
    EXPECT_NTP="$(conf_list "infra.$INFRA.ntp")"
fi

# 1. resolv.conf — 집합 비교 (순서 무관)
same_set "$EXPECT_DNS" "$ACTUAL_DNS"
report $? resolv.conf

# 2. chrony.conf / ntp.conf — 집합 비교 (순서 무관)
same_set "$EXPECT_NTP" "$ACTUAL_NTP"
report $? "$(basename "$TIME_FILE")" "$TIME_KIND"

# 3. ldap.conf — URI 는 '순서까지' 엄격 비교, binddn/bindpw 는 완전 일치
if [ "$ACTUAL_URI_LINE" = "$EXPECT_URI_LINE" ] &&
   [ "$ACTUAL_BINDDN" = "$EXPECT_BINDDN" ] &&
   [ "$ACTUAL_BINDPW" = "$EXPECT_BINDPW" ]; then
    report 0 ldap.conf "$SITE"
else
    report 1 ldap.conf "기대순서=[$EXPECT_URI_LINE] 실제=[$ACTUAL_URI_LINE]"
fi

# 4. autofs.conf — ldap_uri 가 ldap.conf 와 같은 순서인지
AUTOFS_URI="$(sed -n 's/^[[:space:]]*ldap_uri[[:space:]]*=[[:space:]]*//p' \
                "$ROOT/etc/autofs.conf" 2>/dev/null | head -n1 | sed 's/^"//; s/"[[:space:]]*$//')"
[ "$AUTOFS_URI" = "$EXPECT_URI_LINE" ]
report $? autofs.conf

# 5. autofs_ldap_auth.conf — user / secret
AUTH_USER="$(sed -n 's/.*[[:space:]]user="\([^"]*\)".*/\1/p' \
                "$ROOT/etc/autofs_ldap_auth.conf" 2>/dev/null | head -n1 | xml_unescape)"
AUTH_SECRET="$(sed -n 's/.*[[:space:]]secret="\([^"]*\)".*/\1/p' \
                "$ROOT/etc/autofs_ldap_auth.conf" 2>/dev/null | head -n1 | xml_unescape)"
[ "$AUTH_USER" = "$EXPECT_BINDDN" ] && [ "$AUTH_SECRET" = "$EXPECT_BINDPW" ]
report $? autofs_ldap_auth.conf

# 6. nslcd.conf 또는 sssd.conf
if [ "$AUTH_KIND" = "nslcd" ]; then
    N_URI="$(awk 'tolower($1)=="uri" { $1=""; sub(/^[ \t]+/,""); print; exit }' "$ROOT$AUTH_FILE" 2>/dev/null)"
    N_DN="$(awk  'tolower($1)=="binddn" { $1=""; sub(/^[ \t]+/,""); print; exit }' "$ROOT$AUTH_FILE" 2>/dev/null)"
    N_PW="$(awk  'tolower($1)=="bindpw" { $1=""; sub(/^[ \t]+/,""); print; exit }' "$ROOT$AUTH_FILE" 2>/dev/null)"
    [ "$N_URI" = "$EXPECT_URI_LINE" ] && [ "$N_DN" = "$EXPECT_BINDDN" ] && [ "$N_PW" = "$EXPECT_BINDPW" ]
    report $? nslcd.conf
else
    ini_get()
    {
        awk -v want="$1" '
            /^[ \t]*\[/ { inSec = (index($0, "[domain/") == 1) ? 1 : 0; next }
            inSec {
                line = $0; sub(/^[ \t]+/, "", line)
                if (line ~ /^[#;]/) next
                split(line, a, "=")
                k = a[1]; gsub(/[ \t]+$/, "", k)
                if (k == want) {
                    sub(/^[^=]*=[ \t]*/, "", line)
                    print line; exit
                }
            }
        ' "$ROOT$AUTH_FILE" 2>/dev/null
    }
    S_URI="$(ini_get ldap_uri)"
    S_DN="$(ini_get ldap_default_bind_dn)"
    S_PW="$(ini_get ldap_default_authtok)"
    [ "$S_URI" = "$EXPECT_URI_LINE" ] && [ "$S_DN" = "$EXPECT_BINDDN" ] && [ "$S_PW" = "$EXPECT_BINDPW" ]
    report $? sssd.conf
fi

# 7. auto.appl — storage 와 mountpoint
EXPECT_STORAGE="$(conf_get "infra.$INFRA.site.$SITE.storage")"
EXPECT_MOUNT="$(conf_get "infra.$INFRA.site.$SITE.mountpoint")"
[ "$ACTUAL_STORAGE" = "$EXPECT_STORAGE" ] && [ "$ACTUAL_MOUNT" = "$EXPECT_MOUNT" ]
report $? auto.appl "$SITE"

# 8. auto.appl(/wappl) — 이 site 에 wappl_mount 가 설정된 경우에만 검사(선택 항목)
EXPECT_WAPPL_MOUNT="$(conf_get "infra.$INFRA.site.$SITE.wappl_mount")"
if [ -n "$EXPECT_WAPPL_MOUNT" ]; then
    [ "$ACTUAL_WAPPL_MOUNT" = "$EXPECT_WAPPL_MOUNT" ]
    report $? auto.appl-wappl "$SITE"
fi

if [ "$RC" = "0" ]; then
    echo "INFO	LDAP	$INFRA	$SITE"
else
    echo "FAIL	LDAP	UNDEFINED"
fi
exit $RC
