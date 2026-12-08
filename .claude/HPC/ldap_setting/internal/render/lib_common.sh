###############################################################################
# 공통 라이브러리 — apply_body.sh 와 rollback_body.sh 양쪽에서 씁니다.
#
# 서비스 재시작 표가 두 곳으로 갈라지면 반드시 어긋나므로 여기 한 곳에만 둡니다.
#
# 환경변수
#   ROOT   기록 대상 루트. 기본 "" (= 실제 /etc). 테스트 시 /tmp/fixture 등을 넣음
#   DRYRUN 1 이면 아무것도 바꾸지 않고 무엇이 바뀔지만 보고
###############################################################################

ROOT="${ROOT:-}"
DRYRUN="${DRYRUN:-0}"

CHANGED=""
FAILED=0

log()  { echo "APPLY|$1|$2"; }
fail() { echo "APPLY|FAIL|$1"; FAILED=1; }

changed_has()
{
    case " $CHANGED " in
        *" $1 "*) return 0 ;;
    esac
    return 1
}

# 같은 파일을 여러 번 손대도 목록에는 한 번만 남깁니다.
mark_changed()
{
    changed_has "$1" || CHANGED="$CHANGED $1"
}

#------------------------------------------------------------------------------
# 이 노드 정보 판정
#------------------------------------------------------------------------------

NODE_HOST="$(hostname -s 2>/dev/null || hostname)"

detect_os_major()
{
    local v=""
    if [ -f "$ROOT/etc/redhat-release" ]; then
        v="$(sed -n 's/.*release \([0-9][0-9]*\).*/\1/p' "$ROOT/etc/redhat-release" | head -n1)"
    fi
    if [ -z "$v" ] && [ -f "$ROOT/etc/os-release" ]; then
        v="$(sed -n 's/^VERSION_ID="\{0,1\}\([0-9][0-9]*\).*/\1/p' "$ROOT/etc/os-release" | head -n1)"
    fi
    echo "$v"
}

OS_MAJOR="$(detect_os_major)"

#------------------------------------------------------------------------------
# 비밀번호를 가린 diff
#
#   비밀번호가 노드 밖으로 나가지 않도록, 현재 파일과 새 파일을 먼저 가린 뒤 비교합니다.
#------------------------------------------------------------------------------

# XML 속성값에 넣을 수 있게 & < > " 를 바꿉니다. (& 를 가장 먼저 바꿔야 합니다)
xml_escape()
{
    printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g' -e 's/"/\&quot;/g'
}

# mask_secrets <논리 경로> <파일> : 비밀번호를 **** 로 바꿔 표준출력으로 냅니다.
#
#   1. 비밀번호 키(bindpw, rootpwmodpw, ldap_default_authtok, secret, password, crypto pw 등)
#      뒤는 그 줄 끝까지 모두 가립니다. 대소문자, 주석, 따옴표, = 유무와 관계없이 가립니다.
#   2. 값이 다음 줄로 이어지면(들여쓴 줄, 줄 끝의 \) 이어진 줄도 가립니다.
#      autofs_ldap_auth.conf 는 XML 이라, 값의 닫는 따옴표가 나올 때까지 가립니다.
#   3. 이번에 적용할 비밀번호(BINDPW)와 그 XML 형식은 어느 줄에 있어도 가립니다.
mask_secrets()
{
    local kind=line xml=""
    [ "$1" = "/etc/autofs_ldap_auth.conf" ] && kind=xml
    [ -n "${BINDPW:-}" ] && xml="$(xml_escape "$BINDPW")"
    LC_ALL=C MASK_KIND="$kind" MASK_PW="${BINDPW:-}" MASK_XML="$xml" awk '
        # 비밀번호 키 이름이 끝나는 위치. 없으면 0
        function key_end(s,   low, off, id) {
            low = tolower(s); off = 0
            while (match(low, /[a-z0-9_]+/)) {
                id = substr(low, RSTART, RLENGTH)
                off += RSTART + RLENGTH - 1
                low = substr(low, RSTART + RLENGTH)
                if (id ~ /(pw|pwd|pass|password|passphrase|secret|authtok|token|auth_header_value)[0-9]*$/) return off
                if (id == "passwd" && low ~ /^[ \t]*[=:]/) return off
            }
            return 0
        }
        function hide(s, v,   out, i) {
            if (v == "") return s
            out = ""
            while ((i = index(s, v)) > 0) {
                out = out substr(s, 1, i - 1) "****"
                s = substr(s, i + length(v))
            }
            return out s
        }
        # XML 값이 어디서 끝나는지 따라갑니다. st: 0=밖, 1=여는 따옴표를 찾는 중, 2=값 안
        function xml_scan(s,   p) {
            while (1) {
                if (st == 0) {
                    p = key_end(s)
                    if (!p) return
                    s = substr(s, p + 1); st = 1
                }
                if (st == 1) {
                    if (!match(s, /["\047]/)) return
                    q = substr(s, RSTART, 1); s = substr(s, RSTART + 1); st = 2
                }
                p = index(s, q)
                if (!p) return
                s = substr(s, p + 1); st = 0
            }
        }
        BEGIN {
            kind = ENVIRON["MASK_KIND"]; pw = ENVIRON["MASK_PW"]; xml = ENVIRON["MASK_XML"]
            st = 0; cont = 0; joined = 0
        }
        {
            line = $0
            if (kind == "xml") {
                if (st > 0) { xml_scan(line); print "****"; next }
                p = key_end(line)
                if (p) xml_scan(line)
            } else {
                if (cont && (joined || line ~ /^[ \t]+[^ \t\r]/)) {
                    joined = (line ~ /\\\r?$/)
                    print "****"; next
                }
                p = key_end(line)
                joined = 0
                if (p) { cont = 1; joined = (line ~ /\\\r?$/) }
                else if (line !~ /^[ \t\r]*$/ && line !~ /^[#;]/) cont = 0
            }
            if (p) print hide(hide(substr(line, 1, p), xml), pw) " ****"
            else   print hide(hide(line, xml), pw)
        }
    ' "$2"
}

# show_diff <논리 경로> <현재 파일(없으면 새 파일)> <새 파일> [줄 앞글자]
#   DIFF(기본 방식, 롤백)는 앞부분 40줄만, TDIFF(양식)는 전부 보냅니다.
show_diff()
{
    local logical="$1" cur="$2" new="$3" tag="${4:-DIFF}" a b d rc=2
    a="$(mktemp)"; b="$(mktemp)"
    if { [ ! -f "$cur" ] || mask_secrets "$logical" "$cur" > "$a"; } &&
       mask_secrets "$logical" "$new" > "$b"; then
        d="$(diff -u -L "$logical (현재)" -L "$logical (변경 후)" "$a" "$b" 2>/dev/null)"
        rc=$?
    fi
    # diff 종료 코드: 0 = 같음, 1 = 다름, 그 밖에는 diff 가 없거나 실패
    case "$rc" in
        0) d="$logical: 가려진 값이나 파일 끝 줄바꿈만 다릅니다" ;;
        1) ;;
        *) d="$logical: 비교 내용을 표시하지 못했습니다 (diff, awk 확인 필요)" ;;
    esac
    [ "$tag" = "DIFF" ] && d="$(printf '%s\n' "$d" | head -40)"
    printf '%s\n' "$d" | sed "s/^/$tag|/"
    rm -f "$a" "$b"
}

#------------------------------------------------------------------------------
# /root 대기 파일 (auto.appl 을 /root 로 이동하는 방식, 기존 방식)
#
#   새 방식  /root/auto.appl + /root/mv_appl.sh
#            mv_appl.sh 의 둘째 줄이 MV_MARK 이고 APPL_SHA256 이 적혀 있어야 이 툴의 파일입니다.
#            /root/auto.appl 은 그 mv_appl.sh 가 있을 때만 이 툴의 파일로 봅니다.
#   기존 방식 /etc/auto.appl.bak + /root/auto_appl_restore.sh
#            원복 스크립트에 LEGACY_MARK 줄이 있을 때만 이 툴의 파일로 봅니다.
#
#   치울 때는 지우지 않고 /root/<이름>.old.<시각> 으로 이름을 바꿉니다. 사람이 고친 내용도 남습니다.
#   (/etc 에 auto.appl.bak.* 이름으로 두면 롤백이 백업 시점으로 잘못 읽습니다)
#------------------------------------------------------------------------------

MV_MARK='# LDAP-CHANGE-MV-APPL-V1'
LEGACY_MARK='# ldap 설정 적용이 만든 /etc/auto.appl.bak 을 /etc/auto.appl 로 원복합니다.'

exists()     { [ -e "$1" ] || [ -L "$1" ]; }
plain_file() { [ -f "$1" ] && [ ! -L "$1" ]; }
file_sha()   { sha256sum < "$1" 2>/dev/null | awk '{ print $1 }'; }

# 새 방식의 대기 상태를 PEND 에 넣습니다.
#   none    없음
#   script  mv_appl.sh 만 있음 (파일은 이미 옮김)
#   own     기록한 내용 그대로의 대기 파일
#   edited  이 툴의 대기 파일을 사람이 고침
#   foreign 이 툴이 만들지 않은 /root/mv_appl.sh 가 있음 (PEND_WHY 에 경로)
# 이 툴이 만들지 않은 /root/auto.appl 은 PEND 에 넣지 않고 PEND_FOREIGN 에만 적어 무시합니다
# (PEND 는 그 파일이 없는 것처럼 none 또는 script).
PEND=none; PEND_WHY=""; PEND_SHA=""; PEND_STAMP=""; PEND_FOREIGN=""
inspect_pending()
{
    local mv="$ROOT/root/mv_appl.sh" pf="$ROOT/root/auto.appl"
    PEND=none; PEND_WHY=""; PEND_SHA=""; PEND_STAMP=""; PEND_FOREIGN=""
    if exists "$mv"; then
        if plain_file "$mv" && [ "$(sed -n '2p' "$mv")" = "$MV_MARK" ]; then
            PEND_SHA="$(sed -n "s/^APPL_SHA256='\([0-9a-f]*\)'\$/\1/p" "$mv" | head -n1)"
            PEND_STAMP="$(sed -n "s/^APPL_STAMP='\([0-9]*\)'\$/\1/p" "$mv" | head -n1)"
        fi
        if [ "${#PEND_SHA}" != "64" ]; then
            PEND=foreign; PEND_WHY=/root/mv_appl.sh
            return 0
        fi
        PEND=script
    fi
    exists "$pf" || return 0
    if [ "$PEND" = "none" ] || ! plain_file "$pf"; then
        PEND_FOREIGN=/root/auto.appl
    elif [ "$(file_sha "$pf")" = "$PEND_SHA" ]; then
        PEND=own
    elif [ -f "$ROOT/etc/auto.appl" ] && [ "$(file_sha "$ROOT/etc/auto.appl")" = "$PEND_SHA" ]; then
        # 우리 대기 파일은 이미 /etc 에 있으므로, /root 의 파일은 다른 사람이 만든 것입니다.
        PEND_FOREIGN=/root/auto.appl
    else
        PEND=edited
    fi
}

legacy_script() { plain_file "$ROOT/root/auto_appl_restore.sh" && grep -qxF "$LEGACY_MARK" "$ROOT/root/auto_appl_restore.sh"; }

# 지금 이 노드의 auto.appl 내용이 들어 있는 파일(대기 중이면 대기 파일). 없으면 아무것도 출력하지 않습니다.
effective_appl()
{
    if [ -f "$ROOT/etc/auto.appl" ]; then
        echo "$ROOT/etc/auto.appl"
    elif [ "$PEND" = "own" ] || [ "$PEND" = "edited" ]; then
        echo "$ROOT/root/auto.appl"
    elif legacy_script && plain_file "$ROOT/etc/auto.appl.bak"; then
        echo "$ROOT/etc/auto.appl.bak"
    fi
}

# old_name <논리 경로> : 치울 때 쓸, 아직 없는 이름
old_name()
{
    local base="$ROOT/root/${1##*/}.old.$(date +%Y%m%d%H%M%S)" dst n=0
    dst="$base"
    while exists "$dst"; do n=$((n+1)); dst="$base.$n"; done
    echo "$dst"
}

# retire <논리 경로> : 파일 하나를 /root/<이름>.old.<시각> 으로 옮기고 실행 권한을 뺍니다.
RETIRED=""
retire()
{
    local dst
    exists "$ROOT$1" || return 0
    RETIRED="$RETIRED $1"
    if [ "$DRYRUN" = "1" ]; then
        log WOULD-RETIRE "$1"
        return 0
    fi
    dst="$(old_name "$1")"
    mv "$ROOT$1" "$dst" || { fail "이전 대기 파일을 치우지 못했습니다: $1"; return 1; }
    chmod a-x "$dst" 2>/dev/null
    log RETIRED "$1 → ${dst#"$ROOT"}"
}

# 파일을 먼저 치웁니다. 중간에 끊겨 스크립트만 남아도 다음 실행이 이 툴의 파일로 알아봅니다.
retire_new_pending()
{
    case "$PEND" in
        own|edited) retire /root/auto.appl && retire /root/mv_appl.sh ;;
        script)     retire /root/mv_appl.sh ;;
        foreign)    log NOTE "$PEND_WHY 은(는) 이 툴이 만든 파일이 아니어서 그대로 둡니다" ;;
    esac
}

retire_legacy_pending()
{
    legacy_script || return 0
    if plain_file "$ROOT/etc/auto.appl.bak"; then
        retire /etc/auto.appl.bak || return 1
    fi
    retire /root/auto_appl_restore.sh
}

#------------------------------------------------------------------------------
# 서비스 재시작 대상
#
#   ldap.conf / resolv.conf 는 대응 서비스가 없습니다(라이브러리·리졸버 설정).
#   재시작 방법(restart_svc)은 restart_lib.sh 에 있습니다.
#------------------------------------------------------------------------------

# CHANGED 목록을 보고 대응 서비스만 재시작합니다.
restart_for_changed()
{
    local need_autofs=0

    changed_has /etc/autofs.conf            && need_autofs=1
    changed_has /etc/autofs_ldap_auth.conf  && need_autofs=1
    changed_has /etc/auto.appl              && need_autofs=1
    changed_has /etc/auto.master            && need_autofs=1

    if changed_has /etc/nslcd.conf; then
        restart_svc nslcd
    fi

    if changed_has /etc/sssd/sssd.conf; then
        restart_svc sssd
    fi

    if [ "$need_autofs" = "1" ]; then
        restart_svc autofs
    fi

    if changed_has /etc/ntp.conf; then
        restart_svc ntpd
    fi

    if changed_has /etc/chrony.conf; then
        restart_svc chronyd
    fi
}
