###############################################################################
# 설정 적용 본체. (Go 엔진이 위 헤더에 사이트별 값을, 앞에 lib_common.sh 를 붙입니다)
#
# 동작
#   1. 이 노드의 RHEL 메이저 버전과 hostname 으로 nslcd/sssd, ntp/chrony 를 결정
#   2. 대상 파일의 '해당 키만' 갱신 (전체 덮어쓰기 아님). 바뀌면 .bak.<STAMP> 백업
#      양식이 있는 파일(TEMPLATE_FILES)은 백업한 뒤 엔진이 완성한 내용으로 전체를 바꿈
#   3. auto.appl 처리 (APPL_MODE, 아래 7번)
#      legacy  : /etc/auto.appl.bak 에 대기, /root/auto_appl_restore.sh 로 원복 (기본)
#      inplace : /etc/auto.appl 에 바로 적용
#      move    : /root/auto.appl 에 대기, /root/mv_appl.sh 로 원복과 재시작
#   4. RESTART=1 이면 파일 적용이 모두 성공했을 때만 서비스를 재시작합니다(아래 8번).
#      그 밖에는 재시작하지 않습니다. autofs 가 /etc/auto.appl 때문에 행이 걸릴 수 있습니다.
#
# 한 번의 실행이 남기는 백업은 전부 같은 STAMP 를 씁니다.
# rollback 은 이 STAMP 를 복원 단위로 사용합니다.
###############################################################################

STAMP="$(date +%Y%m%d%H%M%S)"

if [ -z "$OS_MAJOR" ]; then
    fail "OS 버전을 판정할 수 없습니다 (redhat-release / os-release 없음)"
    echo "RESULT|$NODE_HOST|FAIL|os-detect"
    exit 1
fi

# s4 접두사 예외
IS_S4=0
if [ "$S4_ENABLED" = "1" ] && [ -n "$S4_PREFIX" ]; then
    case "$NODE_HOST" in
        "$S4_PREFIX"*) IS_S4=1 ;;
    esac
fi

# 인증 백엔드 결정: RHEL 7 이하는 nslcd, 8 이상은 sssd. 단 s4 예외면 nslcd 강제.
if [ "$OS_MAJOR" -le 7 ]; then
    AUTH_BACKEND="nslcd"
elif [ "$IS_S4" = "1" ] && [ "$S4_NSLCD" = "1" ]; then
    AUTH_BACKEND="nslcd"
else
    AUTH_BACKEND="sssd"
fi

# 시각 동기화 결정: RHEL 7 이하는 ntp, 8 이상은 chrony. 단 s4 예외면 ntp 강제.
if [ "$OS_MAJOR" -le 7 ]; then
    TIME_BACKEND="ntp"
elif [ "$IS_S4" = "1" ] && [ "$S4_NTP" = "1" ]; then
    TIME_BACKEND="ntp"
else
    TIME_BACKEND="chrony"
fi

log INFO "host=$NODE_HOST os=$OS_MAJOR s4=$IS_S4 auth=$AUTH_BACKEND time=$TIME_BACKEND infra=$INFRA site=$SITE"

# 재시작할 서비스 (RESTART=1 과 mv_appl.sh 가 씁니다)
SERVICES="autofs $AUTH_BACKEND"
if [ "$TIME_BACKEND" = "ntp" ]; then
    SERVICES="$SERVICES ntpd"
else
    SERVICES="$SERVICES chronyd"
fi

#------------------------------------------------------------------------------
# 다른 사람이 만든 파일 확인 : 어떤 파일이든 바꾸기 전에 합니다.
#------------------------------------------------------------------------------

if [ "$APPL_MODE" != "legacy" ] && [ -z "$(file_sha /dev/null)" ]; then
    fail "sha256sum 을 실행할 수 없어 아무것도 바꾸지 않았습니다"
    echo "RESULT|$NODE_HOST|FAIL|sha256sum"
    exit 1
fi
inspect_pending
if [ "${IS_CCC:-0}" != "1" ] && [ "$APPL_MODE" != "legacy" ] && [ "$PEND" = "foreign" ]; then
    fail "$PEND_WHY 은(는) 이 툴이 만든 파일이 아닙니다. 아무것도 바꾸지 않았습니다"
    echo "RESULT|$NODE_HOST|FAIL|foreign"
    exit 1
fi
# 이 툴이 만들지 않은 /root/auto.appl 은 무시하고 진행합니다(지우거나 /etc 로 옮기지 않음).
# 이동 방식은 그 자리에 새 파일을 둬야 하므로 덮어쓰기 전에 /root/auto.appl.old.<시각> 으로 복사해 둡니다.
# 일반 파일이 아니면(디렉터리, 심볼릭 링크) 복사할 수 없어 이동 방식에서만 멈춥니다.
if [ "${IS_CCC:-0}" != "1" ] && [ "$APPL_MODE" != "legacy" ] && [ -n "$PEND_FOREIGN" ]; then
    if [ "$APPL_MODE" = "move" ] && ! plain_file "$ROOT$PEND_FOREIGN"; then
        fail "$PEND_FOREIGN 은(는) 이 툴이 만든 파일이 아니고 일반 파일도 아니어서 이동 방식으로 바꿀 수 없습니다. 아무것도 바꾸지 않았습니다"
        echo "RESULT|$NODE_HOST|FAIL|foreign"
        exit 1
    elif [ "$APPL_MODE" = "move" ]; then
        log NOTE "$PEND_FOREIGN 은(는) 이 툴이 만든 파일이 아니라 무시합니다 (새 파일을 두기 전에 /root/auto.appl.old.<시각> 으로 복사해 둠)"
    else
        log NOTE "$PEND_FOREIGN 은(는) 이 툴이 만든 파일이 아니라 무시하고 그대로 둡니다"
    fi
fi

#------------------------------------------------------------------------------
# 공통 : 백업과 권한
#
# ★ 백업은 이 실행에서 파일당 딱 한 번만 뜹니다.
#   한 파일을 여러 번 고치기 때문에(ldap.conf 의 URI/BINDDN/BINDPW 등), 매번 덮어쓰면
#   백업이 '이미 일부 수정된 상태' 가 되어 롤백해도 원본으로 돌아가지 않습니다.
#------------------------------------------------------------------------------

backup_once()
{
    local real="$ROOT$1"
    snapshot_appl || return 1
    if [ -f "$real" ] && [ ! -f "$real.bak.$STAMP" ]; then
        cp -p "$real" "$real.bak.$STAMP" || { fail "백업 실패: $1"; return 1; }
    fi
    return 0
}

# 이 실행에서 처음 파일을 바꾸기 직전에, 그때의 auto.appl 을 이 STAMP 로 백업합니다.
#
#   auto.appl 은 /root 에 대기 중일 수 있어 /etc 만 백업하면 되돌릴 내용이 빠집니다.
#   어떤 시점으로 롤백해도 그때의 auto.appl 로 돌아가게 하려고, auto.appl 이 바뀌지 않는
#   실행에서도 남깁니다. 기존 방식은 /etc/auto.appl 이 있으면 종전처럼 바뀔 때만 백업합니다.
SNAP_DONE=0
snapshot_appl()
{
    local src bak="$ROOT/etc/auto.appl.bak.$STAMP"
    [ "$SNAP_DONE" = "1" ] && return 0
    [ "${IS_CCC:-0}" = "1" ] && { SNAP_DONE=1; return 0; }
    src="$(effective_appl)"
    if [ "$APPL_MODE" = "legacy" ] && [ "$src" = "$ROOT/etc/auto.appl" ]; then
        return 0
    fi
    if [ -n "$src" ] && [ ! -e "$bak" ]; then
        cp -p "$src" "$bak" || { fail "백업 실패: /etc/auto.appl"; return 1; }
    fi
    SNAP_DONE=1
}

# 비밀번호가 들어가는 파일은 권한을 600 으로 맞춥니다.
# 권한만 바꿀 때도 백업을 떠 두어야 롤백이 원래 권한을 되돌릴 수 있습니다.
secure_mode()
{
    local real="$ROOT$1"
    [ -f "$real" ] || return 0
    [ "$(stat -L -c %a "$real")" = "600" ] && return 0
    if [ "$DRYRUN" = "1" ]; then
        log WOULD-CHANGE "$1 (권한 600)"
        mark_changed "$1"
        return 0
    fi
    backup_once "$1" || return 1
    chmod 600 "$real" || { fail "권한 변경 실패: $1"; return 1; }
    mark_changed "$1"
    log CHANGED "$1 (권한 600)"
}

is_secret_file()
{
    case "$1" in
        /etc/autofs_ldap_auth.conf|/etc/sssd/sssd.conf|/etc/nslcd.conf) return 0 ;;
    esac
    return 1
}

#------------------------------------------------------------------------------
# 공통 : 파일 커밋 (내용이 다를 때만 백업 후 교체)
#
# $1 = 논리 경로 (/etc/...)  $2 = 새 내용이 들어있는 임시파일
# $3 = template 이면 양식으로 만든 파일 (dry-run 은 전체 diff, 쓰기 전에 권한부터 맞춤)
#------------------------------------------------------------------------------

commit_file()
{
    local logical="$1"
    local tmp="$2"
    local how="${3:-}"
    local real="$ROOT$logical"
    local mode

    # 안전장치: 원본에 내용이 있었는데 결과가 비었다면 편집 로직이 깨진 것이므로
    # 절대 반영하지 않습니다. (awk 오류 등으로 파일을 날려먹는 사고 방지)
    # 단 allow_empty(CCC 에서 auto.master 의 유일한 줄을 지우는 경우)는 허용합니다.
    if [ "$how" != "allow_empty" ] && [ -s "$real" ] && [ ! -s "$tmp" ]; then
        rm -f "$tmp"
        fail "생성 결과가 비어 있어 반영하지 않았습니다: $logical"
        return 1
    fi

    if [ -f "$real" ] && cmp -s "$real" "$tmp"; then
        rm -f "$tmp"
        log SAME "$logical"
        return 0
    fi

    if [ "$DRYRUN" = "1" ]; then
        log WOULD-CHANGE "$logical"
        if [ "$how" = "template" ]; then
            show_diff "$logical" "$real" "$tmp" TDIFF
        elif [ -f "$real" ]; then
            show_diff "$logical" "$real" "$tmp"
        fi
        rm -f "$tmp"
        mark_changed "$logical"
        return 0
    fi

    mkdir -p "$(dirname "$real")" || { fail "디렉터리 생성 실패: $logical"; rm -f "$tmp"; return 1; }

    backup_once "$logical" || { rm -f "$tmp"; return 1; }

    # 양식: 비밀번호를 쓰기 전에 권한부터 맞춥니다. 새 파일은 비밀번호 파일이면 600, 아니면 644 입니다.
    if [ "$how" = "template" ]; then
        mode=""
        [ -f "$real" ] || { mode=644; ( umask 077; : > "$real" ); }
        is_secret_file "$logical" && mode=600
        if [ -n "$mode" ] && ! chmod "$mode" "$real"; then
            fail "권한 변경 실패: $logical"; rm -f "$tmp"; return 1
        fi
    fi

    # 원본 퍼미션/소유자를 유지하고 내용만 바꿉니다.
    if [ -f "$real" ]; then
        cat "$tmp" > "$real" || { fail "쓰기 실패: $logical"; rm -f "$tmp"; return 1; }
        rm -f "$tmp"
    else
        mv "$tmp" "$real" || { fail "쓰기 실패: $logical"; return 1; }
    fi

    mark_changed "$logical"
    log CHANGED "$logical"
    return 0
}

#------------------------------------------------------------------------------
# 공통 : 양식 (엔진이 값을 넣어 완성한 내용으로 파일 전체를 바꿉니다)
#
#   TEMPLATE_FILES 와 template_b64 는 엔진이 헤더에 넣습니다.
#------------------------------------------------------------------------------

has_template()
{
    case " $TEMPLATE_FILES " in
        *" $1 "*) return 0 ;;
    esac
    return 1
}

# $1 = 논리 경로  $2 = 내용을 쓸 임시파일
write_template()
{
    if ! template_b64 "$1" | base64 -d > "$2"; then
        fail "양식 내용을 풀지 못했습니다: $1"
        rm -f "$2"
        return 1
    fi
}

# $1 = 논리 경로
apply_template()
{
    local tmp; tmp="$(mktemp)"
    write_template "$1" "$tmp" || return 1
    commit_file "$1" "$tmp" template || return 1
    if is_secret_file "$1"; then
        secure_mode "$1"
    fi
}

#------------------------------------------------------------------------------
# 공통 : "KEY value" 형태 지시자 갱신 (ldap.conf, nslcd.conf)
#
# 해당 키로 시작하는 줄을 새 값으로 바꾸고, 없으면 파일 끝에 추가합니다.
# 다른 줄은 건드리지 않습니다.
#
# $1 = 논리 경로  $2 = 키  $3 = 값
#------------------------------------------------------------------------------

set_directive()
{
    local logical="$1" key="$2" val="$3"
    local real="$ROOT$logical"
    local tmp; tmp="$(mktemp)"

    if [ -f "$real" ]; then
        # 값에 백슬래시가 들어가도 깨지지 않도록 -v 대신 환경변수로 넘깁니다.
        # (awk 는 -v 값의 \n, \t, \[ 같은 이스케이프를 해석해버립니다)
        AWK_K="$key" AWK_V="$val" awk '
            BEGIN { k = ENVIRON["AWK_K"]; v = ENVIRON["AWK_V"]; done = 0 }
            {
                # 주석이 아니고 첫 필드가 키와 같으면 교체 (대소문자 무시)
                line = $0
                sub(/^[ \t]+/, "", line)
                first = line
                sub(/[ \t].*$/, "", first)
                if (tolower(first) == tolower(k) && line !~ /^#/) {
                    if (!done) { print k " " v; done = 1 }
                    next
                }
                print
            }
            END { if (!done) print k " " v }
        ' "$real" > "$tmp"
    else
        printf '%s %s\n' "$key" "$val" > "$tmp"
    fi

    commit_file "$logical" "$tmp"
}

#------------------------------------------------------------------------------
# 공통 : "key = value" 형태 갱신 (autofs.conf)
#
# $1 = 논리 경로  $2 = 키  $3 = 값(따옴표 포함해서 넘김)
#------------------------------------------------------------------------------

set_kv()
{
    local logical="$1" key="$2" val="$3"
    local real="$ROOT$logical"
    local tmp; tmp="$(mktemp)"

    if [ ! -f "$real" ]; then
        fail "파일이 없습니다: $logical"
        rm -f "$tmp"
        return 1
    fi

    AWK_K="$key" AWK_V="$val" awk '
        BEGIN { k = ENVIRON["AWK_K"]; v = ENVIRON["AWK_V"]; done = 0 }
        {
            line = $0
            sub(/^[ \t]+/, "", line)
            if (line ~ /^#/) { print; next }
            split(line, a, "=")
            lk = a[1]
            gsub(/[ \t]+$/, "", lk)
            if (lk == k) {
                if (!done) { print k " = " v; done = 1 }
                next
            }
            print
        }
        END { if (!done) print k " = " v }
    ' "$real" > "$tmp"

    commit_file "$logical" "$tmp"
}

#------------------------------------------------------------------------------
# 공통 : ini 섹션 안의 key 갱신 (sssd.conf 의 [domain/...])
#
# $1 = 논리 경로  $2 = 섹션 이름 접두사(정규식 아님, 예: "[domain/")  $3 = 키  $4 = 값
#------------------------------------------------------------------------------

set_ini_in_section()
{
    local logical="$1" secpfx="$2" key="$3" val="$4"
    local real="$ROOT$logical"
    local tmp; tmp="$(mktemp)"

    if [ ! -f "$real" ]; then
        fail "파일이 없습니다: $logical"
        rm -f "$tmp"
        return 1
    fi

    # 섹션 판정은 정규식이 아니라 문자열 접두사 비교로 합니다.
    # (정규식을 -v 로 넘기면 awk 가 \[ 를 [ 로 바꿔 문자클래스가 깨집니다)
    AWK_P="$secpfx" AWK_K="$key" AWK_V="$val" awk '
        BEGIN { p = ENVIRON["AWK_P"]; k = ENVIRON["AWK_K"]; v = ENVIRON["AWK_V"]
                inSec = 0; done = 0; found = 0 }
        {
            head = $0
            sub(/^[ \t]+/, "", head)
        }
        substr(head, 1, 1) == "[" {
            # 섹션을 벗어나는 시점에 키가 없었으면 여기서 추가
            if (inSec && !done) { print k " = " v; done = 1 }
            inSec = (substr(head, 1, length(p)) == p) ? 1 : 0
            if (inSec) found = 1
            print
            next
        }
        {
            if (inSec) {
                line = $0
                sub(/^[ \t]+/, "", line)
                if (line !~ /^[#;]/) {
                    split(line, a, "=")
                    lk = a[1]
                    gsub(/[ \t]+$/, "", lk)
                    if (lk == k) {
                        if (!done) { print k " = " v; done = 1 }
                        next
                    }
                }
            }
            print
        }
        END {
            if (inSec && !done) { print k " = " v; done = 1 }
            if (!found) { print "__NO_SECTION__" > "/dev/stderr" }
        }
    ' "$real" > "$tmp" 2>"$tmp.err"

    if grep -q __NO_SECTION__ "$tmp.err" 2>/dev/null; then
        rm -f "$tmp" "$tmp.err"
        fail "$logical 에 도메인 섹션이 없습니다 (sssd 미구성 노드로 판단)"
        return 1
    fi
    rm -f "$tmp.err"

    commit_file "$logical" "$tmp"
}

#------------------------------------------------------------------------------
# 공통 : 특정 지시자로 시작하는 줄 전체를 목록으로 교체
#        (resolv.conf 의 nameserver, ntp/chrony 의 server)
#
# $1 = 논리 경로  $2 = 지시자  $3 = 값 목록(줄바꿈 구분)  $4 = 값 뒤에 붙일 옵션
# $5 = (선택) 같이 걷어낼 다른 지시자들. 공백 구분.
#      예) chrony.conf 는 server 뿐 아니라 pool 줄도 NTP 소스이므로 함께 제거해야
#          체크 스크립트의 기준값 비교가 맞습니다.
#------------------------------------------------------------------------------

set_line_list()
{
    local logical="$1" key="$2" list="$3" opts="$4" also="${5:-}"
    local real="$ROOT$logical"
    local tmp; tmp="$(mktemp)"
    local first_seen=0 line stripped k hit

    emit_list()
    {
        local item
        printf '%s\n' "$list" | while IFS= read -r item; do
            [ -z "$item" ] && continue
            if [ -n "$opts" ]; then
                printf '%s %s %s\n' "$key" "$item" "$opts"
            else
                printf '%s %s\n' "$key" "$item"
            fi
        done
    }

    if [ -f "$real" ]; then
        # 기존 지시자 줄은 모두 걷어내되, 첫 번째가 있던 자리에 새 목록을 넣습니다.
        while IFS= read -r line || [ -n "$line" ]; do
            stripped="${line#"${line%%[![:space:]]*}"}"
            hit=0
            for k in $key $also; do
                case "$stripped" in
                    "$k "*|"$k	"*) hit=1; break ;;
                esac
            done
            if [ "$hit" = "1" ]; then
                if [ "$first_seen" = "0" ]; then
                    first_seen=1
                    emit_list
                fi
            else
                printf '%s\n' "$line"
            fi
        done < "$real" > "$tmp"
    fi

    if [ "$first_seen" = "0" ]; then
        emit_list >> "$tmp"
    fi

    commit_file "$logical" "$tmp"
}

###############################################################################
# 1. /etc/openldap/ldap.conf
###############################################################################

# URI 는 대문자, binddn/bindpw 는 소문자 키로 씁니다. 기존에 대문자(BINDDN/BINDPW)로 적힌 줄은
# set_directive 가 대소문자 구분 없이 찾아 그 자리에서 소문자 키로 바꾸고, 중복 줄은 지웁니다.
if has_template /etc/openldap/ldap.conf; then
    apply_template /etc/openldap/ldap.conf
else
    set_directive /etc/openldap/ldap.conf URI     "$URI_LINE"
    set_directive /etc/openldap/ldap.conf binddn  "$BINDDN"
    set_directive /etc/openldap/ldap.conf bindpw  "$BINDPW"
fi

# /etc/sudo-ldap.conf 는 적용·체크·롤백 어디서도 건드리지 않습니다.

###############################################################################
# 2. /etc/autofs_ldap_auth.conf   (XML 한 덩어리라 전체 생성)
###############################################################################

apply_autofs_auth()
{
    local tmp; tmp="$(mktemp)"
    local xml_dn xml_pw
    xml_dn="$(xml_escape "$BINDDN")"
    xml_pw="$(xml_escape "$BINDPW")"
    cat > "$tmp" <<XMLEOF
<?xml version="1.0" ?>
<autofs_ldap_sasl_conf
    usetls="no"
    tlsrequired="no"
    authrequired="simple"
    user="$xml_dn"
    secret="$xml_pw"
/>
XMLEOF
    commit_file /etc/autofs_ldap_auth.conf "$tmp"
    # 자격증명 파일이라 퍼미션을 조입니다.
    secure_mode /etc/autofs_ldap_auth.conf
}
if has_template /etc/autofs_ldap_auth.conf; then
    apply_template /etc/autofs_ldap_auth.conf
else
    apply_autofs_auth
fi

###############################################################################
# 3. /etc/autofs.conf
###############################################################################

if has_template /etc/autofs.conf; then
    apply_template /etc/autofs.conf
else
    set_kv /etc/autofs.conf ldap_uri "\"$URI_LINE\""
fi

###############################################################################
# 4. 인증 백엔드 : nslcd.conf 또는 sssd.conf
###############################################################################

if [ "$AUTH_BACKEND" = "nslcd" ]; then
    AUTH_FILE=/etc/nslcd.conf
else
    AUTH_FILE=/etc/sssd/sssd.conf
fi

if has_template "$AUTH_FILE"; then
    apply_template "$AUTH_FILE"
elif [ "$AUTH_BACKEND" = "nslcd" ]; then
    set_directive /etc/nslcd.conf uri     "$URI_LINE"
    set_directive /etc/nslcd.conf binddn  "$BINDDN"
    set_directive /etc/nslcd.conf bindpw  "$BINDPW"
    secure_mode /etc/nslcd.conf
else
    set_ini_in_section /etc/sssd/sssd.conf '[domain/' ldap_uri              "$URI_LINE"
    set_ini_in_section /etc/sssd/sssd.conf '[domain/' ldap_default_bind_dn  "$BINDDN"
    set_ini_in_section /etc/sssd/sssd.conf '[domain/' ldap_default_authtok  "$BINDPW"
    secure_mode /etc/sssd/sssd.conf
fi

###############################################################################
# 5. /etc/resolv.conf
###############################################################################

if has_template /etc/resolv.conf; then
    apply_template /etc/resolv.conf
else
    set_line_list /etc/resolv.conf nameserver "$DNS_LIST" ""
fi

###############################################################################
# 6. 시각 동기화 : ntp.conf 또는 chrony.conf
###############################################################################

if [ "$TIME_BACKEND" = "ntp" ]; then
    TIME_FILE=/etc/ntp.conf
else
    TIME_FILE=/etc/chrony.conf
fi

if has_template "$TIME_FILE"; then
    apply_template "$TIME_FILE"
else
    set_line_list "$TIME_FILE" server "$NTP_LIST" "iburst" "pool"
fi

###############################################################################
# 7. /etc/auto.appl
#
# 이 파일은 우리가 전적으로 관리하는 파일이라, 기존 내용을 보존하며 고치지
# 않고 통째로 덮어씁니다(위 다른 파일들과 다른 방식입니다 — autofs.conf/
# sssd.conf 처럼 운영자가 손댄 다른 설정과 섞여 있지 않기 때문입니다).
#
# /wappl 은 site 에 wappl_mount 가 설정된 경우에만 줄을 추가합니다(선택 항목).
###############################################################################

# $1 = 새 auto.appl 내용을 쓸 임시파일
make_auto_appl()
{
    if has_template /etc/auto.appl; then
        write_template /etc/auto.appl "$1"
        return
    fi
    {
        printf '/appl%s-ro,hard,tcp,vers=3%s%s:%s\n' "$TAB" "$TAB" "$APPL_STORAGE" "$APPL_MOUNT" &&
        if [ -n "$WAPPL_MOUNT" ]; then
            printf '/wappl%s-rw,hard,tcp,vers=3%s%s:%s\n' "$TAB" "$TAB" "$APPL_STORAGE" "$WAPPL_MOUNT"
        fi
    } > "$1" || { fail "임시파일 쓰기 실패: /etc/auto.appl"; rm -f "$1"; return 1; }
}

# 기존 방식 (APPL_MODE=legacy)
apply_auto_appl()
{
    local logical=/etc/auto.appl
    local real="$ROOT$logical"
    local tmp; tmp="$(mktemp)"

    make_auto_appl "$tmp" || return 1

    # 새 내용은 /etc/auto.appl 에 바로 쓰지 않고 /etc/auto.appl.bak 에 대기시킵니다.
    # autofs 는 auto.appl 이 없으면 그 맵을 읽지 않아 행이 걸리지 않습니다.
    # 네트워크 설정이 끝난 뒤 /root/auto_appl_restore.sh 가 .bak 을 auto.appl 로 원복합니다.
    # 기존 /etc/auto.appl 은 rollback 용 .bak.$STAMP 로 옮깁니다.
    local staged="$real.bak"

    if [ ! -f "$real" ] && [ -f "$staged" ] && cmp -s "$staged" "$tmp"; then
        rm -f "$tmp"
        log SAME "$logical (대기 중: /etc/auto.appl.bak)"
        return 0
    fi
    if [ -f "$real" ] && cmp -s "$real" "$tmp"; then
        rm -f "$tmp"
        log SAME "$logical"
        return 0
    fi

    if [ "$DRYRUN" = "1" ]; then
        log WOULD-CHANGE "$logical (새 내용은 /etc/auto.appl.bak 에 대기)"
        if has_template "$logical"; then
            if [ -f "$real" ]; then
                show_diff "$logical" "$real" "$tmp" TDIFF
            else
                show_diff "$logical" "$staged" "$tmp" TDIFF
            fi
        fi
        rm -f "$tmp"
        mark_changed "$logical"
        return 0
    fi

    mkdir -p "$ROOT/etc" "$ROOT/root" || { fail "디렉터리 생성 실패: /etc, /root"; rm -f "$tmp"; return 1; }

    # 양식은 기존 파일(이미 대기 중이면 대기 파일)의 권한과 소유자를 유지하고, 둘 다 없으면 644 로 둡니다.
    # 대기 파일은 mv 로 원복되므로 여기서 맞춘 권한이 /etc/auto.appl 의 권한이 됩니다.
    if has_template "$logical"; then
        local ref=""
        [ -f "$staged" ] && ref="$staged"
        [ -f "$real" ] && ref="$real"
        if [ -n "$ref" ]; then
            chown --reference="$ref" "$tmp" && chmod --reference="$ref" "$tmp"
        else
            chmod 644 "$tmp"
        fi || { fail "권한 변경 실패: $logical"; rm -f "$tmp"; return 1; }
    fi

    # 이미 대기 중인 예전 내용(/etc/auto.appl.bak, /root/auto.appl)도 롤백할 수 있게 남깁니다.
    snapshot_appl || { rm -f "$tmp"; return 1; }

    # 기존 파일은 이 실행의 STAMP 로 백업(rollback 이 이 백업을 씁니다)한 뒤 auto.appl 자리에서 치웁니다.
    if [ -f "$real" ]; then
        if [ ! -f "$real.bak.$STAMP" ]; then
            cp -p "$real" "$real.bak.$STAMP" || { fail "백업 실패: $logical"; rm -f "$tmp"; return 1; }
        fi
        # 고정 이름 사본도 그대로 남깁니다(기존 동작 유지, 참고용).
        cp -p "$real" "${ROOT}/etc/auto.appl_back" || { fail "백업 실패: /etc/auto.appl_back"; rm -f "$tmp"; return 1; }
        rm -f "$real" || { fail "기존 auto.appl 을 치우지 못했습니다: $logical"; rm -f "$tmp"; return 1; }
    fi
    mv "$tmp" "$staged" || { fail "쓰기 실패: $logical.bak"; return 1; }

    write_auto_appl_restore
    mark_changed "$logical"
    log CHANGED "$logical (새 내용은 /etc/auto.appl.bak 에 대기, 원복: /root/auto_appl_restore.sh)"
    return 0
}

# /root/auto_appl_restore.sh : 대기 중인 /etc/auto.appl.bak 을 /etc/auto.appl 로 원복합니다.
# 서비스는 재시작하지 않습니다(필요하면 운영자가 직접).
write_auto_appl_restore()
{
    local f="$ROOT/root/auto_appl_restore.sh"
    cat > "$f" <<'RESTORE_EOF' || { fail "원복 스크립트 쓰기 실패: /root/auto_appl_restore.sh"; return 1; }
#!/bin/bash
# ldap 설정 적용이 만든 /etc/auto.appl.bak 을 /etc/auto.appl 로 원복합니다.
# 네트워크 설정이 모두 끝난 뒤에 실행하십시오. autofs 는 재시작하지 않습니다.
SRC=/etc/auto.appl.bak
DST=/etc/auto.appl
if [ ! -f "$SRC" ]; then
    echo "원복할 파일이 없습니다: $SRC"
    exit 1
fi
if [ -f "$DST" ]; then
    cp -p "$DST" "$DST.before_restore.$(date +%Y%m%d%H%M%S)" || { echo "기존 $DST 백업 실패"; exit 1; }
fi
mv -f "$SRC" "$DST" || { echo "원복 실패: $SRC -> $DST"; exit 1; }
echo "원복 완료: $DST"
RESTORE_EOF
    chmod 700 "$f" 2>/dev/null
}

# 새 방식에서 쓸 임시파일의 권한과 소유자를 기존 파일(대기 중이면 대기 파일)에 맞춥니다. 없으면 644 입니다.
appl_perm()
{
    local ref; ref="$(effective_appl)"
    if [ -n "$ref" ]; then
        chown --reference="$ref" "$1" && chmod --reference="$ref" "$1"
    else
        chmod 644 "$1"
    fi
}

show_appl_diff()
{
    local tag=DIFF cur; cur="$(effective_appl)"
    has_template /etc/auto.appl && tag=TDIFF
    show_diff /etc/auto.appl "${cur:-$ROOT/etc/auto.appl}" "$1" "$tag"
}

# APPL_MODE=inplace : /etc/auto.appl 에 바로 적용하고, 남아 있는 대기 파일은 치웁니다(내용이 같아도 치움).
apply_appl_inplace()
{
    local real="$ROOT/etc/auto.appl" tmp; tmp="$(mktemp)"

    make_auto_appl "$tmp" || return 1

    if exists "$real" && [ ! -f "$real" ]; then
        fail "일반 파일이 아니라 바꾸지 않았습니다: /etc/auto.appl"; rm -f "$tmp"; return 1
    fi
    if [ -f "$real" ] && cmp -s "$real" "$tmp"; then
        log SAME /etc/auto.appl
    elif [ "$DRYRUN" = "1" ]; then
        log WOULD-CHANGE /etc/auto.appl
        show_appl_diff "$tmp"
        mark_changed /etc/auto.appl
    else
        if [ ! -s "$tmp" ] || ! mkdir -p "$ROOT/etc" || ! backup_once /etc/auto.appl; then
            fail "쓸 준비를 하지 못해 바꾸지 않았습니다: /etc/auto.appl"; rm -f "$tmp"; return 1
        fi
        if [ -f "$real" ]; then
            cat "$tmp" > "$real"
        else
            appl_perm "$tmp" && cp -p "$tmp" "$real"
        fi || { fail "쓰기 실패: /etc/auto.appl"; rm -f "$tmp"; return 1; }
        mark_changed /etc/auto.appl
        log CHANGED /etc/auto.appl
    fi
    rm -f "$tmp"
    retire_new_pending && retire_legacy_pending
}

# mv_appl.sh 내용을 만듭니다. $1 = 대기 파일의 SHA-256  $2 = 그 대기 파일을 처음 만든 STAMP
make_mv_script()
{
    printf '%s\n' '#!/bin/bash' "$MV_MARK" \
        '# ldap-config-engine 이 만든 파일입니다. 직접 고치지 마십시오.' \
        '# 네트워크 작업이 끝난 뒤 실행하면 /root/auto.appl 을 /etc 로 옮기고 서비스를 재시작합니다.' \
        "APPL_SHA256='$1'" "APPL_STAMP='$2'" "SERVICES='$SERVICES'" "OS_MAJOR='$OS_MAJOR'" \
        "MADE_IN='$ROOT'" "ROOT=''" "DRYRUN=0" "FAILED=0" \
        'log()  { echo "MVAPPL|$1|$2"; }' \
        'fail() { echo "MVAPPL|FAIL|$1"; FAILED=1; }' &&
    printf '%s' "$MV_APPL_B64" | base64 -d
}

# keep_old <논리 경로> : 새 파일로 바꾸기 전에 이전 파일을 /root/<이름>.old.<시각> 으로 복사해 남깁니다.
keep_old()
{
    local dst
    exists "$ROOT$1" || return 0
    dst="$(old_name "$1")"
    if ! cp -p "$ROOT$1" "$dst" || ! cmp -s "$ROOT$1" "$dst"; then
        fail "이전 대기 파일을 백업하지 못했습니다: $1"
        return 1
    fi
    chmod a-x "$dst" 2>/dev/null
    log RETIRED "$1 → ${dst#"$ROOT"}"
}

# place <준비한 파일> <논리 경로> : 같은 폴더에 복사한 뒤 rename 으로 바꿉니다.
#   중간에 끊겨도 일부만 쓰인 파일이 그 이름으로 남지 않습니다.
place()
{
    local new; new="$(mktemp "$ROOT$2.new.XXXXXX")" || { fail "쓰기 실패: $2"; return 1; }
    if ! cp -p "$1" "$new" || ! cmp -s "$1" "$new" || ! mv -f "$new" "$ROOT$2"; then
        rm -f "$new"
        fail "쓰기 실패: $2"
        return 1
    fi
}

# APPL_MODE=move : 새 내용은 /root/auto.appl 에 두고 /etc/auto.appl 은 백업한 뒤 치웁니다(내용이 같아도 이동).
#
#   /etc/auto.appl 은 새 파일과 mv_appl.sh 를 모두 준비한 다음 마지막에 치웁니다.
#   mv_appl.sh 를 대기 파일보다 먼저 놓아, 중간에 끊겨도 다음 실행이 이 툴의 파일로 알아봅니다.
apply_appl_move()
{
    local tmp nmv rc
    tmp="$(mktemp)"; nmv="$(mktemp)"
    make_auto_appl "$tmp" && move_appl "$tmp" "$nmv" && retire_legacy_pending
    rc=$?
    rm -f "$tmp" "$nmv"
    return $rc
}

# $1 = 새 auto.appl 내용  $2 = mv_appl.sh 를 만들 임시파일
move_appl()
{
    local tmp="$1" nmv="$2" real="$ROOT/etc/auto.appl" sha stamp="$STAMP" keep_file=0 keep_script=0

    if [ "$FAILED" = "1" ]; then
        log NOTE "앞에서 실패한 파일이 있어 /etc/auto.appl 은 이동하지 않았습니다"
        return 1
    fi
    if exists "$real" && [ ! -f "$real" ]; then
        fail "일반 파일이 아니라 이동하지 않았습니다: /etc/auto.appl"
        return 1
    fi
    sha="$(file_sha "$tmp")"
    if [ ! -s "$tmp" ] || [ -z "$sha" ]; then
        fail "새 내용을 확인하지 못해 이동하지 않았습니다: /etc/auto.appl"
        return 1
    fi

    # 같은 내용으로 다시 적용하면 대기 파일을 처음 만든 STAMP 를 유지합니다.
    if [ "$PEND" = "own" ] && [ "$PEND_SHA" = "$sha" ]; then
        keep_file=1
        stamp="${PEND_STAMP:-$STAMP}"
    fi
    if ! make_mv_script "$sha" "$stamp" > "$nmv" || ! bash -n "$nmv" 2>/dev/null; then
        fail "원복 스크립트를 만들지 못했습니다: /root/mv_appl.sh"
        return 1
    fi
    [ "$keep_file" = "1" ] && cmp -s "$nmv" "$ROOT/root/mv_appl.sh" && keep_script=1

    if [ "$keep_script" = "1" ] && ! exists "$real"; then
        log SAME "/etc/auto.appl (이동한 상태: /root/auto.appl)"
        return 0
    fi

    if [ "$DRYRUN" = "1" ]; then
        log WOULD-CHANGE "/etc/auto.appl (새 내용은 /root/auto.appl 로 이동, 원복: /root/mv_appl.sh)"
        show_appl_diff "$tmp"
        mark_changed /etc/auto.appl
        return 0
    fi

    if ! mkdir -p "$ROOT/etc" "$ROOT/root" || ! backup_once /etc/auto.appl; then
        fail "이동할 준비를 하지 못해 옮기지 않았습니다: /etc/auto.appl"
        return 1
    fi
    if ! appl_perm "$tmp" || ! chmod 700 "$nmv"; then
        fail "권한 변경 실패: /root/auto.appl, /root/mv_appl.sh"
        return 1
    fi
    if [ "$keep_script" = "0" ]; then
        keep_old /root/mv_appl.sh && place "$nmv" /root/mv_appl.sh || return 1
    fi
    if [ "$keep_file" = "0" ]; then
        keep_old /root/auto.appl && place "$tmp" /root/auto.appl || return 1
    fi

    if [ -f "$real" ]; then
        if ! cmp -s "$real" "$real.bak.$STAMP"; then
            fail "백업 확인 실패: /etc/auto.appl 을 치우지 않았습니다"
            return 1
        fi
        rm -f "$real" || { fail "기존 파일을 치우지 못했습니다: /etc/auto.appl"; return 1; }
    fi
    mark_changed /etc/auto.appl
    log CHANGED "/etc/auto.appl (새 내용은 /root/auto.appl 로 이동, 원복: /root/mv_appl.sh)"
}

# /etc/auto.master 에 /etc/auto.appl 을 가리키는 주석 아닌 줄(두 번째 필드가 /etc/auto.appl)이 있는지 봅니다.
has_auto_master_appl()
{
    awk '
        {
            line = $0
            sub(/\r$/, "", line)
            n = split(line, f)
            if (n >= 2 && substr(f[1], 1, 1) != "#" && f[2] == "/etc/auto.appl") {
                found = 1
                exit 0
            }
        }
        END { exit (found ? 0 : 1) }
    ' "$1"
}

# 일반/일회성 인프라: /etc/auto.master 에 /etc/auto.appl 을 가리키는 주석 아닌 줄이 없으면
# "/- /etc/auto.appl" 한 줄을 추가합니다(추가 전 백업, 로그). 이미 있으면 그대로 둡니다.
ensure_auto_master_appl()
{
    local logical=/etc/auto.master
    local real="$ROOT$logical"
    local tmp

    if exists "$real" && [ ! -f "$real" ]; then
        fail "일반 파일이 아니라 바꾸지 않았습니다: $logical"
        return 1
    fi
    # auto.master 가 없는 노드(autofs 미설치 등)에는 새로 만들지 않습니다.
    # 적용이 새로 만든 파일은 롤백이 지우지 않으므로, 만들면 롤백 후에도 남습니다.
    if ! exists "$real"; then
        log INFO "$logical 이 없어 /- /etc/auto.appl 줄을 추가하지 않았습니다"
        return 0
    fi
    if has_auto_master_appl "$real"; then
        log SAME "$logical"
        return 0
    fi

    tmp="$(mktemp)" || { fail "임시파일 생성 실패: $logical"; return 1; }
    awk '{ print } END { print "/- /etc/auto.appl" }' "$real" > "$tmp" || {
        rm -f "$tmp"; fail "임시파일 쓰기 실패: $logical"; return 1
    }
    commit_file "$logical" "$tmp"
}

# CCC 전용: /etc/auto.appl 이 있으면 /etc/auto.appl.bak.<STAMP> 로 옮깁니다.
# 이미 없으면 건너뛰고 로그에 남깁니다(멱등).
remove_auto_appl_ccc()
{
    local logical=/etc/auto.appl
    local real="$ROOT$logical"

    if ! exists "$real"; then
        log SAME "$logical (CCC: 파일 없음, 건너뜀)"
        retire_new_pending && retire_legacy_pending
        return 0
    fi
    if [ ! -f "$real" ]; then
        fail "일반 파일이 아니라 이동하지 않았습니다: $logical"
        return 1
    fi
    if [ "$DRYRUN" = "1" ]; then
        log WOULD-CHANGE "$logical (CCC: $logical.bak.$STAMP 로 이동)"
        mark_changed "$logical"
        retire_new_pending && retire_legacy_pending
        return 0
    fi
    mv -f "$real" "$real.bak.$STAMP" || { fail "백업 이동 실패: $logical"; return 1; }
    mark_changed "$logical"
    log CHANGED "$logical (CCC: $logical.bak.$STAMP 로 이동)"
    retire_new_pending && retire_legacy_pending
}

# CCC 전용: /etc/auto.master 에서 /etc/auto.appl 을 가리키는 주석 아닌 줄(두 번째 필드가 /etc/auto.appl)을
# 지웁니다. 지우기 전에 기존 백업 규칙으로 백업합니다. 파일이나 해당 줄이 없으면 건너뜁니다(멱등).
remove_auto_master_appl()
{
    local logical=/etc/auto.master
    local real="$ROOT$logical"
    local tmp

    if ! exists "$real"; then
        log SAME "$logical (CCC: 파일 없음, 건너뜀)"
        return 0
    fi
    if [ ! -f "$real" ]; then
        fail "일반 파일이 아니라 바꾸지 않았습니다: $logical"
        return 1
    fi
    if ! has_auto_master_appl "$real"; then
        log SAME "$logical (CCC: /etc/auto.appl 항목 없음, 건너뜀)"
        return 0
    fi

    tmp="$(mktemp)" || { fail "임시파일 생성 실패: $logical"; return 1; }
    awk '
        {
            line = $0
            sub(/\r$/, "", line)
            n = split(line, f)
            if (n >= 2 && substr(f[1], 1, 1) != "#" && f[2] == "/etc/auto.appl") next
            print
        }
    ' "$real" > "$tmp" || {
        rm -f "$tmp"; fail "임시파일 쓰기 실패: $logical"; return 1
    }
    commit_file "$logical" "$tmp" allow_empty
}

if [ "${IS_CCC:-0}" = "1" ]; then
    remove_auto_appl_ccc
    remove_auto_master_appl
else
    case "$APPL_MODE" in
        inplace) apply_appl_inplace ;;
        move)    apply_appl_move ;;
        *)
            # 새 방식의 대기 파일이 남아 있으면, 나중에 예전 설정으로 돌아가지 않게 치웁니다.
            if apply_auto_appl && [ "$PEND" != "foreign" ]; then
                retire_new_pending
            fi
            ;;
    esac
    ensure_auto_master_appl
fi

###############################################################################
# 8. 서비스 재시작 (RESTART=1 일 때만, 바뀐 파일이 없어도 재시작)
#    파일 적용에 실패한 노드는 재시작하지 않습니다. rollback 은 lib_common.sh 의 표를 그대로 씁니다.
###############################################################################
if [ "$RESTART" = "1" ]; then
    if [ "$FAILED" = "1" ]; then
        log SKIP-RESTART "$SERVICES (파일 적용에 실패해 재시작하지 않음)"
    else
        for svc in $SERVICES; do
            restart_svc "$svc"
        done
    fi
else
    if [ "${IS_CCC:-0}" = "1" ]; then
        log INFO "서비스 재시작 안 함"
    else
        case "$APPL_MODE" in
            inplace) log INFO "서비스 재시작 안 함" ;;
            move)    log INFO "서비스 재시작 안 함. auto.appl 원복과 재시작은 /root/mv_appl.sh" ;;
            *)       log INFO "서비스 재시작 안 함. auto.appl 원복은 /root/auto_appl_restore.sh" ;;
        esac
    fi
fi

###############################################################################
# 9. 결과 한 줄 요약
###############################################################################

if [ "$FAILED" = "1" ]; then
    echo "RESULT|$NODE_HOST|FAIL|$INFRA|$SITE"
    exit 1
fi

# 이전 대기 파일만 치운 것도 바뀐 것으로 알립니다.
CHANGED="$CHANGED$RETIRED"
if [ -z "$CHANGED" ]; then
    echo "RESULT|$NODE_HOST|NOCHANGE|$INFRA|$SITE"
else
    echo "RESULT|$NODE_HOST|OK|$INFRA|$SITE|changed:$(echo $CHANGED | tr ' ' ',')"
fi
exit 0
