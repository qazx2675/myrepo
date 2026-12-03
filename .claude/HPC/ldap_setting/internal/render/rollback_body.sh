###############################################################################
# 롤백 본체. (Go 엔진이 위 헤더에 MODE/STAMP 를, 앞에 lib_common.sh 를 붙입니다)
#
# 적용 시 남긴 <파일>.bak.<STAMP> 를 되돌립니다.
# 한 번의 적용 실행이 남긴 백업은 전부 같은 STAMP 를 쓰므로, STAMP 하나가
# "그 적용 이전 상태" 를 정확히 가리킵니다.
#
# MODE
#   list    이 노드에 남아 있는 백업 시점 목록만 출력. 아무것도 바꾸지 않음
#   latest  가장 최근 시점으로 되돌림
#   stamp   STAMP 로 지정한 시점으로 되돌림
#
# 되돌린 파일에 대응하는 서비스만 재시작합니다.
#
# /root 대기 파일과 원복 스크립트(기존 방식 포함)는 나중에 새 설정으로 돌아가지 않게
# 지우지 않고 이름만 바꿔 치웁니다. 이 툴이 만들지 않은 파일은 그대로 둡니다.
#
# /etc/sudo-ldap.conf 는 되돌림 대상이 아닙니다. 이전 버전의 적용이 남긴 백업이 있으면
#       복원하지 않는다는 안내만 합니다.
#
# 주의: 적용이 '새로 만든' 파일(원래 없던 파일)은 백업이 없어 되돌릴 수 없습니다.
#       삭제는 위험하므로 하지 않고 NO-BACKUP 으로 보고만 합니다.
###############################################################################

# 되돌림 대상 후보. nslcd/sssd 와 ntp/chrony 는 둘 다 후보에 넣고,
# 실제로 백업이 있는 것만 처리합니다. (그 노드가 어느 쪽을 쓰는지와 무관하게 정확)
TARGETS="/etc/openldap/ldap.conf
/etc/autofs_ldap_auth.conf
/etc/autofs.conf
/etc/nslcd.conf
/etc/sssd/sssd.conf
/etc/resolv.conf
/etc/ntp.conf
/etc/chrony.conf
/etc/auto.appl
/etc/auto.master"

#------------------------------------------------------------------------------
# 이 노드에 남아 있는 백업 시점(STAMP) 전체를 새 것부터 나열
#------------------------------------------------------------------------------

all_stamps()
{
    local logical real f
    printf '%s\n' "$TARGETS" | while IFS= read -r logical; do
        [ -z "$logical" ] && continue
        real="$ROOT$logical"
        for f in "$real".bak.*; do
            [ -f "$f" ] || continue
            echo "${f##*.bak.}"
        done
    done | sort -ru
}

#------------------------------------------------------------------------------
# MODE=list : 시점별로 어떤 파일이 백업되어 있는지 보여주기만 함
#------------------------------------------------------------------------------

if [ "$MODE" = "list" ]; then
    stamps="$(all_stamps)"
    if [ -z "$stamps" ]; then
        echo "RESULT|$NODE_HOST|NOBACKUP"
        exit 0
    fi
    while IFS= read -r s; do
        [ -z "$s" ] && continue
        files=""
        while IFS= read -r logical; do
            [ -z "$logical" ] && continue
            [ -f "$ROOT$logical.bak.$s" ] && files="$files,$logical"
        done <<LIST_TARGETS
$TARGETS
LIST_TARGETS
        echo "BACKUP|$s|${files#,}"
    done <<LIST_STAMPS
$stamps
LIST_STAMPS
    echo "RESULT|$NODE_HOST|LISTED"
    exit 0
fi

#------------------------------------------------------------------------------
# 되돌릴 시점 결정
#------------------------------------------------------------------------------

inspect_pending

# 백업이 없어도 이 툴의 대기 파일이 있으면, 그 파일이 나중에 적용되지 않게 치웁니다.
no_backup()
{
    if [ "$MODE" = "latest" ] || { [ -n "$PEND_STAMP" ] && [ "$PEND_STAMP" = "$STAMP" ]; }; then
        retire_new_pending && retire_legacy_pending
    fi
    if [ "$FAILED" = "1" ]; then
        echo "RESULT|$NODE_HOST|FAIL|$STAMP"
        exit 1
    fi
    if [ -n "$RETIRED" ]; then
        echo "RESULT|$NODE_HOST|OK|$STAMP|retired:$(echo $RETIRED | tr ' ' ',')"
    else
        echo "RESULT|$NODE_HOST|NOBACKUP${STAMP:+|$STAMP}"
    fi
    exit 0
}

if [ "$MODE" = "latest" ]; then
    STAMP="$(all_stamps | head -n1)"
    [ -n "$STAMP" ] || no_backup
fi

if [ -z "$STAMP" ]; then
    fail "되돌릴 시점(STAMP)이 지정되지 않았습니다"
    echo "RESULT|$NODE_HOST|FAIL|rollback"
    exit 1
fi

log INFO "host=$NODE_HOST mode=$MODE stamp=$STAMP"

#------------------------------------------------------------------------------
# 복원
#
# 되돌리기 자체는 새 백업을 만들지 않습니다.
# 같은 시점으로 두 번 되돌리면 두 번째는 SAME 이 되어 아무것도 하지 않습니다.
#------------------------------------------------------------------------------

FOUND=0

# 이전 버전이 만든 /etc/sudo-ldap.conf 백업은 복원하지 않고 알리기만 합니다.
note_sudo_ldap_backup()
{
    if [ -f "$ROOT/etc/sudo-ldap.conf.bak.$STAMP" ]; then
        log NOTE "/etc/sudo-ldap.conf 이전 버전 백업(.bak.$STAMP)이 있으나 복원하지 않습니다"
    fi
}

restore_one()
{
    local logical="$1"
    local real="$ROOT$logical"
    local bak="$real.bak.$STAMP"

    if [ ! -f "$bak" ]; then
        return 0
    fi
    FOUND=$((FOUND+1))

    local same_mode=0
    if [ -f "$real" ] && [ "$(stat -L -c %a "$real")" = "$(stat -L -c %a "$bak")" ]; then
        same_mode=1
    fi

    if [ "$same_mode" = "1" ] && cmp -s "$real" "$bak"; then
        log SAME "$logical"
        return 0
    fi

    if [ "$DRYRUN" = "1" ]; then
        log WOULD-RESTORE "$logical"
        if [ -f "$real" ] && ! cmp -s "$real" "$bak"; then
            show_diff "$logical" "$real" "$bak"
        fi
        mark_changed "$logical"
        return 0
    fi

    if [ -f "$real" ]; then
        # 내용을 되돌리고, 적용이 권한을 바꿨으면(비밀번호 파일의 600) 백업의 권한으로 되돌립니다.
        # 바뀐 비밀번호가 넓은 권한으로 보이지 않도록 권한은 내용을 되돌린 뒤에 바꿉니다.
        if ! cat "$bak" > "$real"; then
            fail "복원 실패: $logical"
            return 1
        fi
        if [ "$same_mode" = "0" ] && ! chmod --reference="$bak" "$real"; then
            fail "권한 복원 실패: $logical"
            return 1
        fi
    else
        if ! cp -p "$bak" "$real"; then
            fail "복원 실패: $logical"
            return 1
        fi
    fi

    mark_changed "$logical"
    log RESTORED "$logical"
    return 0
}

while IFS= read -r t; do
    [ -z "$t" ] && continue
    restore_one "$t"
done <<TARGETS_EOF
$TARGETS
TARGETS_EOF

# 이 시점에 auto.appl 백업이 없는데 /etc/auto.appl 도 없으면(대기 중), 그때의 내용을 찾아 되돌립니다.
# 이전 버전은 auto.appl 이 바뀌지 않은 실행에서는 백업을 남기지 않았습니다. 대기 파일을 그냥 치우면
# 이 노드에 auto.appl 이 하나도 남지 않습니다.
#   1. 이 시점보다 나중에 만든 백업 중 가장 오래된 것
#   2. 이 시점보다 먼저 만든 대기 파일 (이 시점 이후에 만든 대기 파일은 새 설정이므로 쓰지 않음)
restore_pending_appl()
{
    local f s src="" best="" pend real="$ROOT/etc/auto.appl"
    if exists "$real" || [ -f "$real.bak.$STAMP" ]; then
        return 0
    fi
    for f in "$real".bak.*; do
        s="${f##*.bak.}"
        case "$s" in *[!0-9]*|"") continue ;; esac
        if [ "${#s}" = "14" ] && [ "$s" -gt "$STAMP" ] && { [ -z "$best" ] || [ "$s" -lt "$best" ]; }; then
            best="$s"; src="$f"
        fi
    done
    if [ -z "$src" ]; then
        pend="$(effective_appl)"
        [ -n "$pend" ] || return 0
        s="$PEND_STAMP"
        [ "$pend" = "$ROOT/root/auto.appl" ] || s="$(date -r "$pend" +%Y%m%d%H%M%S)"
        if [ -z "$s" ] || [ ! "$s" -lt "$STAMP" ]; then
            log NOTE "/etc/auto.appl 은 이 시점에 백업이 없어 되돌리지 못했습니다"
            return 0
        fi
        src="$pend"
    fi
    mark_changed /etc/auto.appl
    if [ "$DRYRUN" = "1" ]; then
        log WOULD-RESTORE "/etc/auto.appl (${src#"$ROOT"} 의 내용)"
        return 0
    fi
    cp -p "$src" "$real" || { fail "복원 실패: /etc/auto.appl"; return 1; }
    log RESTORED "/etc/auto.appl (${src#"$ROOT"} 의 내용)"
}

note_sudo_ldap_backup

[ "$FOUND" != "0" ] || no_backup

restore_pending_appl

# 대기 파일은 되돌린 다음에 치웁니다. 되돌리지 못한 파일이 있으면 다시 실행할 수 있게 그대로 둡니다.
if [ "$FAILED" = "0" ]; then
    retire_new_pending && retire_legacy_pending
else
    log NOTE "되돌리지 못한 파일이 있어 /root 대기 파일을 치우지 않았습니다. 고친 뒤 다시 롤백하십시오"
fi

# 적용은 했지만 백업이 없어 되돌릴 수 없는 파일을 알려줍니다.
# (적용이 새로 만들어낸 파일. 삭제는 하지 않습니다)
while IFS= read -r t; do
    [ -z "$t" ] && continue
    if [ -f "$ROOT$t" ] && [ ! -f "$ROOT$t.bak.$STAMP" ]; then
        case "$t" in
            /etc/autofs_ldap_auth.conf|/etc/auto.appl|/etc/nslcd.conf)
                log NO-BACKUP "$t (이 시점에 백업 없음. 적용이 새로 만든 파일일 수 있어 삭제하지 않습니다)"
                ;;
        esac
    fi
done <<TARGETS_EOF2
$TARGETS
TARGETS_EOF2

###############################################################################
# 되돌린 파일에 대응하는 서비스만 재시작 (표는 lib_common.sh 에 있습니다)
###############################################################################

restart_for_changed

###############################################################################
# 결과 한 줄 요약
###############################################################################

if [ "$FAILED" = "1" ]; then
    echo "RESULT|$NODE_HOST|FAIL|$STAMP"
    exit 1
fi

if [ -z "$CHANGED$RETIRED" ]; then
    echo "RESULT|$NODE_HOST|NOCHANGE|$STAMP"
else
    echo "RESULT|$NODE_HOST|OK|$STAMP|restored:$(echo $CHANGED | tr ' ' ',')${RETIRED:+|retired:$(echo $RETIRED | tr ' ' ',')}"
fi
exit 0
