#!/usr/bin/env bash
###############################################################################
# test_all.sh — 실제 장비 없이 돌리는 회귀 테스트
#
# apply 스크립트를 fixture 디렉터리(/tmp/...)에 대고 실행한 뒤,
# 같은 fixture 를 체크 스크립트로 검사해 기대한 결과가 나오는지 확인합니다.
# gossh 도 네트워크도 필요하지 않습니다.
###############################################################################

set -u
cd "$(dirname "$0")" || exit 2

ENGINE="./bin/ldap-config-engine"
CHECK="${CHECK:-../ldap_check/ldap_check.sh}"
CONF="$(mktemp)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK" "$CONF"' EXIT

cp conf/ldap_config.conf.sample "$CONF"

PASS=0
FAIL=0

ok()   { PASS=$((PASS+1)); echo "  PASS  $1"; }
ng()   { FAIL=$((FAIL+1)); echo "  FAIL  $1"; [ -n "${2:-}" ] && printf '%s\n' "$2" | sed 's/^/        /'; }

if [ ! -x "$ENGINE" ]; then
    echo "오류: $ENGINE 이 없습니다. ./setup.sh 를 먼저 실행하십시오."
    exit 2
fi

# 적용(ldap_setting)과 검증(ldap_check)은 짝이라, 왕복 테스트에 두 쪽이 다 필요합니다.
if [ ! -f "$CHECK" ]; then
    echo "오류: 검증 스크립트를 찾을 수 없습니다: $CHECK"
    echo "      같은 저장소의 ../ldap_check/ 를 함께 내려받았는지 확인하십시오."
    echo "      다른 위치에 있으면 CHECK=<경로> 로 지정하십시오."
    exit 2
fi

###############################################################################
# fixture 만들기
#   $1 = 경로, $2 = OS 메이저(7|8)
###############################################################################

make_fixture()
{
    local d="$1" os="$2"
    rm -rf "$d"; mkdir -p "$d/etc/openldap" "$d/etc/sssd"

    if [ "$os" = "7" ]; then
        echo "Red Hat Enterprise Linux Server release 7.9 (Maipo)" > "$d/etc/redhat-release"
        printf '# nslcd\nuid nslcd\ngid ldap\nuri ldap://old/\nbase dc=e,dc=c\n' > "$d/etc/nslcd.conf"
        printf 'driftfile /var/lib/ntp/drift\nserver 0.rhel.pool.ntp.org iburst\nrestrict default nomodify\n' > "$d/etc/ntp.conf"
    else
        echo "Rocky Linux release 8.10 (Green Obsidian)" > "$d/etc/redhat-release"
        printf '[sssd]\nservices = nss, pam\ndomains = example.com\n\n[domain/example.com]\nid_provider = ldap\nldap_uri = ldap://old/\ncache_credentials = True\n' > "$d/etc/sssd/sssd.conf"
        printf '# chrony\npool 2.pool.ntp.org iburst\ndriftfile /var/lib/chrony/drift\n' > "$d/etc/chrony.conf"
        # s4 예외로 nslcd/ntp 가 선택될 수도 있으므로 양쪽 다 준비해 둡니다.
        printf '# nslcd\nuri ldap://old/\n' > "$d/etc/nslcd.conf"
        printf 'server old iburst\n' > "$d/etc/ntp.conf"
    fi

    printf '# ldap.conf\nBASE dc=example,dc=com\nURI ldap://old/\nTLS_CACERTDIR /etc/openldap/certs\n' > "$d/etc/openldap/ldap.conf"
    printf '[ autofs ]\ntimeout = 300\nbrowse_mode = no\nldap_uri="ldap://old/"\nmap_object_class = "automountMap"\n' > "$d/etc/autofs.conf"
    printf 'search example.com\nnameserver 8.8.8.8\noptions timeout:2\n' > "$d/etc/resolv.conf"
    printf '/appl\t-rw,soft,intr\toldstore:/applX\n' > "$d/etc/auto.appl"
    printf '# sudo-ldap\nuri ldap://old/\nbinddn uid=sudo,dc=e,dc=c\nbindpw sudopw\nsudoers_base ou=SUDOers,dc=example,dc=com\n' > "$d/etc/sudo-ldap.conf"
}

# hostname 을 위조해서 s4 예외를 테스트하기 위한 가짜 실행파일
FAKEBIN="$WORK/fakebin"
mkdir -p "$FAKEBIN"
printf '#!/bin/sh\necho s4node01\n' > "$FAKEBIN/hostname"
chmod +x "$FAKEBIN/hostname"

apply()   { ROOT="$1" bash "$2" >/dev/null 2>&1; }
# 대기 중인 auto.appl.bak 을 원복(=/root/auto_appl_restore.sh). 경로만 fixture 로 바꿔 실행합니다.
activate() { sed "s#/etc/#$1/etc/#g" "$1/root/auto_appl_restore.sh" | bash >/dev/null 2>&1; }
check()   { LDAP_CONFIG="$CONF" ROOT="$1" bash "$CHECK" 2>&1; }

###############################################################################
echo "[1] RHEL 8 : 사이트 a1~a4 적용 후 검증이 전부 OK 인가"
###############################################################################

for S in a1 a2 a3 a4; do
    "$ENGINE" -config "$CONF" -infra zxcv -site "$S" -print-script > "$WORK/ap_$S.sh" 2>/dev/null
    make_fixture "$WORK/f_$S" 8
    apply "$WORK/f_$S" "$WORK/ap_$S.sh"
    activate "$WORK/f_$S"
    out="$(check "$WORK/f_$S")"; rc=$?
    if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tzxcv\t%s' "$S")" ]; then
        ok "zxcv/$S 라운드트립"
    else
        ng "zxcv/$S 라운드트립 (rc=$rc)" "$out"
    fi
done

###############################################################################
echo "[2] 멱등성 : 두 번째 실행은 NOCHANGE 여야 한다"
###############################################################################

out="$(ROOT="$WORK/f_a1" bash "$WORK/ap_a1.sh" 2>&1)"
if printf '%s' "$out" | grep -q "NOCHANGE"; then
    ok "재실행 시 NOCHANGE"
else
    ng "재실행이 멱등하지 않음" "$out"
fi

###############################################################################
echo "[3] RHEL 7 : nslcd + ntp 를 쓰고 sssd/chrony 는 건드리지 않아야 한다"
###############################################################################

make_fixture "$WORK/f7" 7
apply "$WORK/f7" "$WORK/ap_a1.sh"
activate "$WORK/f7"
if grep -q "^binddn uid=svcaccount" "$WORK/f7/etc/nslcd.conf" 2>/dev/null &&
   grep -q "^server 10.20.1.10 iburst" "$WORK/f7/etc/ntp.conf" 2>/dev/null &&
   [ ! -f "$WORK/f7/etc/sssd/sssd.conf" ]; then
    ok "RHEL7 → nslcd + ntp"
else
    ng "RHEL7 분기 오류"
fi

out="$(check "$WORK/f7")"
if [ "$out" = "$(printf 'INFO\tLDAP\tzxcv\ta1')" ]; then
    ok "RHEL7 검증 OK"
else
    ng "RHEL7 검증 실패" "$out"
fi

###############################################################################
echo "[4] s4 예외 : RHEL 8 이어도 nslcd + ntp 를 강제해야 한다"
###############################################################################

make_fixture "$WORK/fs4" 8
PATH="$FAKEBIN:$PATH" apply "$WORK/fs4" "$WORK/ap_a1.sh"
if grep -q "^binddn uid=svcaccount" "$WORK/fs4/etc/nslcd.conf" 2>/dev/null &&
   grep -q "^server 10.20.1.10 iburst" "$WORK/fs4/etc/ntp.conf" 2>/dev/null &&
   ! grep -q "ldap_default_authtok" "$WORK/fs4/etc/sssd/sssd.conf" 2>/dev/null &&
   ! grep -q "10.20.1.10" "$WORK/fs4/etc/chrony.conf" 2>/dev/null; then
    ok "s4 → nslcd + ntp 강제, sssd/chrony 미변경"
else
    ng "s4 예외 처리 오류"
fi

###############################################################################
echo "[5] 인프라 혼재 : auto.appl 만 다른 인프라 값이면 전부 FAIL 이어야 한다"
###############################################################################

cp -a "$WORK/f_a1" "$WORK/fmix"
printf '/appl\t-rw,soft,intr\tqwer3:/appl3\n' > "$WORK/fmix/etc/auto.appl"
out="$(check "$WORK/fmix")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "인프라 혼재 감지"
else
    ng "인프라 혼재를 잡지 못함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[6] URI 순서 오류 : ldap.conf 만 FAIL 이고 나머지는 OK 여야 한다"
###############################################################################

cp -a "$WORK/f_a1" "$WORK/ford"
sed -i 's|^URI .*|URI ldap://10.10.1.21/ ldap://10.10.1.20/ ldap://10.10.1.22/|' "$WORK/ford/etc/openldap/ldap.conf"
out="$(check "$WORK/ford")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "URI 순서 오류 감지"
else
    ng "URI 순서 검사 오류 (rc=$rc)" "$out"
fi

###############################################################################
echo "[7] uri3=NONE : URI 순서가 같아지는 a1/a4 를 storage 로 구분해야 한다"
###############################################################################

for S in a1 a4; do
    "$ENGINE" -config "$CONF" -infra qwer -site "$S" -print-script > "$WORK/q_$S.sh" 2>/dev/null
    make_fixture "$WORK/fq_$S" 8
    apply "$WORK/fq_$S" "$WORK/q_$S.sh"
    activate "$WORK/fq_$S"
    out="$(check "$WORK/fq_$S")"; rc=$?
    if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tqwer\t%s' "$S")" ]; then
        ok "qwer/$S (uri3=NONE) 판별"
    else
        ng "qwer/$S 판별 실패 (rc=$rc)" "$out"
    fi
done

# 두 사이트의 URI 줄이 실제로 같은지 확인 — 같아야 이 테스트가 의미가 있습니다.
u1="$(awk 'tolower($1)=="uri"{$1="";sub(/^ +/,"");print}' "$WORK/fq_a1/etc/openldap/ldap.conf")"
u4="$(awk 'tolower($1)=="uri"{$1="";sub(/^ +/,"");print}' "$WORK/fq_a4/etc/openldap/ldap.conf")"
if [ "$u1" = "$u4" ] && [ -n "$u1" ]; then
    ok "a1/a4 의 URI 줄이 동일함을 확인 (storage 로만 구분 가능한 상황)"
else
    ng "테스트 전제가 깨짐: a1=[$u1] a4=[$u4]"
fi

###############################################################################
echo "[8] 설정 파일이 없으면 검증이 exit 2 로 끝나야 한다"
###############################################################################

out="$(LDAP_CONFIG=/nonexistent/x.conf bash "$CHECK" 2>&1)"; rc=$?
if [ "$rc" = "2" ]; then
    ok "설정 파일 부재 시 exit 2"
else
    ng "설정 파일 부재 처리 오류 (rc=$rc)" "$out"
fi

###############################################################################
echo "[9] 롤백 : 적용 전 상태로 정확히 되돌아가야 한다"
###############################################################################

"$ENGINE" -rollback      -print-script > "$WORK/rb_latest.sh" 2>/dev/null
"$ENGINE" -list-backups  -print-script > "$WORK/rb_list.sh"   2>/dev/null

make_fixture "$WORK/rb" 8
cp -a "$WORK/rb" "$WORK/rb_orig"

apply "$WORK/rb" "$WORK/ap_a1.sh"
out="$(ROOT="$WORK/rb" bash "$WORK/rb_latest.sh" 2>&1)"; rc=$?

# 백업 파일과, 적용이 새로 만들어 되돌릴 수 없는 파일은 비교에서 뺍니다.
if [ "$rc" = "0" ] &&
   diff -r --exclude='*.bak.*' --exclude='autofs_ldap_auth.conf' --exclude='auto.appl_back' --exclude='auto.appl.bak' --exclude='root' \
        "$WORK/rb_orig" "$WORK/rb" >/dev/null 2>&1; then
    ok "롤백 후 원본과 완전히 일치"
else
    ng "롤백 결과가 원본과 다름 (rc=$rc)" \
       "$(diff -r --exclude='*.bak.*' --exclude='autofs_ldap_auth.conf' --exclude='auto.appl_back' --exclude='auto.appl.bak' --exclude='root' "$WORK/rb_orig" "$WORK/rb" 2>&1 | head -20)"
fi

# 여러 번 고치는 파일(ldap.conf 는 URI/BINDDN/BINDPW 3회)이 제대로 돌아왔는지 콕 집어 확인.
# 백업을 매 수정마다 덮어쓰면 여기서 '부분 적용 상태' 가 남습니다.
if diff -q "$WORK/rb_orig/etc/openldap/ldap.conf" "$WORK/rb/etc/openldap/ldap.conf" >/dev/null 2>&1; then
    ok "여러 번 수정된 ldap.conf 도 원본으로 복원"
else
    ng "ldap.conf 가 부분 적용 상태로 복원됨" \
       "$(diff -u "$WORK/rb_orig/etc/openldap/ldap.conf" "$WORK/rb/etc/openldap/ldap.conf" 2>&1 | head -15)"
fi

###############################################################################
echo "[10] 롤백 재실행은 NOCHANGE 여야 한다"
###############################################################################

out="$(ROOT="$WORK/rb" bash "$WORK/rb_latest.sh" 2>&1)"
if printf '%s\n' "$out" | grep -q 'NOCHANGE'; then
    ok "롤백 멱등"
else
    ng "롤백이 멱등하지 않음" "$out"
fi

###############################################################################
echo "[11] 롤백 DRY-RUN 은 아무것도 바꾸지 않아야 한다"
###############################################################################

make_fixture "$WORK/rbd" 8
apply "$WORK/rbd" "$WORK/ap_a1.sh"
cp -a "$WORK/rbd" "$WORK/rbd_before"
out="$(ROOT="$WORK/rbd" DRYRUN=1 bash "$WORK/rb_latest.sh" 2>&1)"
if printf '%s\n' "$out" | grep -q 'WOULD-RESTORE' &&
   diff -r "$WORK/rbd_before" "$WORK/rbd" >/dev/null 2>&1; then
    ok "DRY-RUN 은 보고만 하고 파일을 건드리지 않음"
else
    ng "DRY-RUN 이 파일을 바꿨거나 보고하지 않음" "$out"
fi

###############################################################################
echo "[12] -list-backups 는 시점과 파일 목록을 보여주고 아무것도 바꾸지 않아야 한다"
###############################################################################

cp -a "$WORK/rbd" "$WORK/rbl_before"
out="$(ROOT="$WORK/rbd" bash "$WORK/rb_list.sh" 2>&1)"
stamp="$(printf '%s\n' "$out" | sed -n 's/^BACKUP|\([0-9]\{14\}\)|.*/\1/p' | head -n1)"
if [ -n "$stamp" ] && printf '%s\n' "$out" | grep -q 'LISTED' &&
   diff -r "$WORK/rbl_before" "$WORK/rbd" >/dev/null 2>&1; then
    ok "백업 시점 조회 ($stamp), 파일 변경 없음"
else
    ng "-list-backups 오류" "$out"
fi

###############################################################################
echo "[13] 두 번 적용한 뒤 '첫 적용 이전' 시점으로 정확히 되돌아가야 한다"
###############################################################################

make_fixture "$WORK/rb2" 8
cp -a "$WORK/rb2" "$WORK/rb2_orig"

apply "$WORK/rb2" "$WORK/ap_a1.sh"
first_stamp="$(ROOT="$WORK/rb2" bash "$WORK/rb_list.sh" 2>&1 \
    | sed -n 's/^BACKUP|\([0-9]\{14\}\)|.*/\1/p' | head -n1)"

sleep 1                       # 타임스탬프가 겹치지 않도록
apply "$WORK/rb2" "$WORK/ap_a3.sh"

nstamps="$(ROOT="$WORK/rb2" bash "$WORK/rb_list.sh" 2>&1 | grep -c '^BACKUP|')"
if [ "$nstamps" -ge 2 ]; then
    ok "적용 2회 → 백업 시점 2개 이상 ($nstamps)"
else
    ng "백업 시점이 쌓이지 않음 ($nstamps)"
fi

"$ENGINE" -rollback-to "$first_stamp" -print-script > "$WORK/rb_first.sh" 2>/dev/null
out="$(ROOT="$WORK/rb2" bash "$WORK/rb_first.sh" 2>&1)"; rc=$?
if [ "$rc" = "0" ] &&
   diff -r --exclude='*.bak.*' --exclude='autofs_ldap_auth.conf' --exclude='auto.appl_back' --exclude='auto.appl.bak' --exclude='root' \
        "$WORK/rb2_orig" "$WORK/rb2" >/dev/null 2>&1; then
    ok "-rollback-to $first_stamp 로 최초 상태 복원"
else
    ng "지정 시점 복원 실패 (rc=$rc)" \
       "$(diff -r --exclude='*.bak.*' --exclude='autofs_ldap_auth.conf' --exclude='auto.appl_back' --exclude='auto.appl.bak' --exclude='root' "$WORK/rb2_orig" "$WORK/rb2" 2>&1 | head -20)"
fi

###############################################################################
echo "[14] 백업이 하나도 없으면 NOBACKUP 을 보고해야 한다"
###############################################################################

make_fixture "$WORK/rbn" 8
out="$(ROOT="$WORK/rbn" bash "$WORK/rb_latest.sh" 2>&1)"; rc=$?
if [ "$rc" = "0" ] && printf '%s\n' "$out" | grep -q 'NOBACKUP'; then
    ok "백업 없음 → NOBACKUP, exit 0"
else
    ng "NOBACKUP 처리 오류 (rc=$rc)" "$out"
fi

###############################################################################
echo "[15] auto.appl 은 .bak 으로 대기하고, 서비스는 재시작하지 않고, /root 스크립트로 원복돼야 한다"
###############################################################################

make_fixture "$WORK/aa" 8
out="$(ROOT="$WORK/aa" bash "$WORK/ap_a1.sh" 2>&1)"
if [ ! -f "$WORK/aa/etc/auto.appl" ] && grep -q "^/appl" "$WORK/aa/etc/auto.appl.bak" 2>/dev/null &&
   ! grep -q "oldstore" "$WORK/aa/etc/auto.appl.bak" 2>/dev/null &&
   [ -x "$WORK/aa/root/auto_appl_restore.sh" ] &&
   grep -q "oldstore" "$WORK"/aa/etc/auto.appl.bak.* 2>/dev/null; then
    ok "auto.appl → .bak 대기(새 내용), 기존은 .bak.STAMP, /root 원복 스크립트 생성"
else
    ng "auto.appl 대기 처리 오류" "$out"
fi
if ! printf '%s\n' "$out" | grep -Eq 'RESTARTED|WOULD-RESTART|SKIP-RESTART'; then
    ok "서비스 재시작 없음"
else
    ng "apply 가 서비스 재시작을 시도함" "$out"
fi
out="$(ROOT="$WORK/aa" bash "$WORK/ap_a1.sh" 2>&1)"
if printf '%s' "$out" | grep -q "NOCHANGE"; then
    ok "대기 상태에서 재실행해도 NOCHANGE"
else
    ng "대기 상태 재실행이 멱등하지 않음" "$out"
fi
activate "$WORK/aa"
if [ -f "$WORK/aa/etc/auto.appl" ] && [ ! -f "$WORK/aa/etc/auto.appl.bak" ] &&
   [ "$(check "$WORK/aa")" = "$(printf 'INFO\tLDAP\tzxcv\ta1')" ]; then
    ok "원복 스크립트 실행 후 auto.appl 복원, 검증 OK"
else
    ng "원복 스크립트 동작 오류"
fi

###############################################################################
echo "[16] -no-restart 롤백 : 복원 결과는 같고, 서비스는 SKIP-RESTART (NO_RESTART) 로만 남아야 한다"
###############################################################################

"$ENGINE" -rollback -no-restart -print-script > "$WORK/rb_nr.sh" 2>/dev/null

make_fixture "$WORK/rbnr" 8
cp -a "$WORK/rbnr" "$WORK/rbnr_orig"
apply "$WORK/rbnr" "$WORK/ap_a1.sh"
out="$(ROOT="$WORK/rbnr" bash "$WORK/rb_nr.sh" 2>&1)"; rc=$?

if [ "$rc" = "0" ] && grep -qx 'NO_RESTART=1' "$WORK/rb_nr.sh" &&
   diff -r --exclude='*.bak.*' --exclude='autofs_ldap_auth.conf' --exclude='auto.appl_back' --exclude='auto.appl.bak' --exclude='root' \
        "$WORK/rbnr_orig" "$WORK/rbnr" >/dev/null 2>&1; then
    ok "-no-restart 롤백 후 원본과 완전히 일치"
else
    ng "-no-restart 롤백 결과가 원본과 다름 (rc=$rc)" "$out"
fi

# ROOT 테스트 모드 문구가 아니라 NO_RESTART 문구여야 덮어쓰기 경로를 탄 것입니다.
if ! printf '%s\n' "$out" | grep -q 'RESTARTED' &&
   ! printf '%s\n' "$out" | grep -q 'SKIP-RESTART|.*(ROOT=' &&
   printf '%s\n' "$out" | grep -qx 'APPLY|SKIP-RESTART|sssd (NO_RESTART)' &&
   printf '%s\n' "$out" | grep -qx 'APPLY|SKIP-RESTART|autofs (NO_RESTART)' &&
   printf '%s\n' "$out" | grep -qx 'APPLY|SKIP-RESTART|chronyd (NO_RESTART)'; then
    ok "-no-restart 롤백: RESTARTED 없음, sssd/autofs/chronyd 는 SKIP-RESTART (NO_RESTART)"
else
    ng "-no-restart 롤백이 재시작을 시도했거나 기록이 다름" "$out"
fi

###############################################################################
echo "[17] C-01 sudo-ldap.conf : 적용·체크·롤백 어디서도 건드리지 않아야 한다"
###############################################################################

# 내용(cksum), 권한, 수정 시각을 한 줄로 요약
sig() { printf '%s ' "$(stat -c '%a %Y' "$1")"; cksum < "$1"; }

make_fixture "$WORK/c1" 8
touch -d '2020-01-01 00:00:00' "$WORK/c1/etc/sudo-ldap.conf"
chmod 640 "$WORK/c1/etc/sudo-ldap.conf"
SIG0="$(sig "$WORK/c1/etc/sudo-ldap.conf")"

out="$(ROOT="$WORK/c1" bash "$WORK/ap_a1.sh" 2>&1)"
activate "$WORK/c1"
chk="$(check "$WORK/c1")"
if [ "$(sig "$WORK/c1/etc/sudo-ldap.conf")" = "$SIG0" ] &&
   ! printf '%s\n' "$out" | grep -q 'sudo-ldap' &&
   ! ls "$WORK"/c1/etc/sudo-ldap.conf.bak.* >/dev/null 2>&1; then
    ok "C-01 적용: sudo-ldap.conf 의 내용·권한·수정 시각 그대로, 백업도 안 만듦"
else
    ng "C-01 적용이 sudo-ldap.conf 를 건드림" "$out"
fi
if [ "$chk" = "$(printf 'INFO\tLDAP\tzxcv\ta1')" ] && [ "$(sig "$WORK/c1/etc/sudo-ldap.conf")" = "$SIG0" ]; then
    ok "C-01 체크: sudo-ldap.conf 의 URI 가 달라도 INFO, 파일은 그대로"
else
    ng "C-01 체크 오류" "$chk"
fi

# 이전 버전이 남긴 백업이 있어도 롤백은 복원하지 않고 알리기만 한다.
stamp="$(ls "$WORK/c1/etc/openldap/" | sed -n 's/^ldap\.conf\.bak\.//p' | head -n1)"
printf '# old\nuri ldap://older/\n' > "$WORK/c1/etc/sudo-ldap.conf.bak.$stamp"
out="$(ROOT="$WORK/c1" bash "$WORK/rb_latest.sh" 2>&1)"; rc=$?
if [ "$rc" = "0" ] && [ -n "$stamp" ] && [ "$(sig "$WORK/c1/etc/sudo-ldap.conf")" = "$SIG0" ] &&
   printf '%s\n' "$out" | grep -q 'APPLY|NOTE|/etc/sudo-ldap.conf .*복원하지 않습니다' &&
   ! printf '%s\n' "$out" | grep -q 'RESTORED.*sudo-ldap'; then
    ok "C-01 롤백: 이전 버전 sudo-ldap 백업은 복원하지 않고 알리기만 함"
else
    ng "C-01 롤백 오류 (rc=$rc)" "$out"
fi

###############################################################################
echo "[18] 공통 URI 순서·기본 사이트 시험용 설정 만들기"
###############################################################################

# 주소·계정·비밀번호는 모두 시험용 값입니다.
CC="$WORK/cc.conf"
cat > "$CC" <<'CCEOF'
binddn_suffix = ou=user,ou=system,dc=example,dc=com

# 사이트별 공통 URI 순서
site.MR.uri_order    = uri2,uri1,uri3
site.DSR-B.uri_order = uri3,uri2,uri1
site.DSR-C.uri_order = uri1,uri3,uri2
site.HPC.uri_order   = uri3,uri1,uri2

s4.enabled  = true
s4.prefix   = s4
s4.services = nslcd,ntp

# n3 : uri3 있음, 순서는 공통 순서만 쓴다. 인프라별 기본 사이트 HPC
infra.n3.dns    = 10.30.1.1, 10.30.1.2
infra.n3.ntp    = 10.30.2.1, 10.30.2.2
infra.n3.uri1   = ldap://10.30.0.1/
infra.n3.uri2   = ldap://10.30.0.2/
infra.n3.uri3   = ldap://10.30.0.3/
infra.n3.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.n3.bindpw = CHANGE_ME_n3
infra.n3.default_site = HPC
infra.n3.site.MR.storage       = n3-mr
infra.n3.site.MR.mountpoint    = /appl_mr
infra.n3.site.MR.wappl_mount   = /wappl_mr
infra.n3.site.DSR-B.storage    = n3-dsrb
infra.n3.site.DSR-B.mountpoint = /appl_dsrb
infra.n3.site.DSR-C.storage    = n3-dsrc
infra.n3.site.DSR-C.mountpoint = /appl_dsrc
infra.n3.site.HPC.storage      = n3-hpc
infra.n3.site.HPC.mountpoint   = /appl_hpc

# n2 : uri3 = NONE, 공통 순서만. 기본 사이트 없음
infra.n2.dns    = 10.20.1.1
infra.n2.ntp    = 10.20.2.1
infra.n2.uri1   = ldap://10.20.0.1/
infra.n2.uri2   = ldap://10.20.0.2/
infra.n2.uri3   = NONE
infra.n2.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.n2.bindpw = CHANGE_ME_n2
infra.n2.site.MR.storage       = n2-mr
infra.n2.site.MR.mountpoint    = /appl_mr
infra.n2.site.DSR-B.storage    = n2-dsrb
infra.n2.site.DSR-B.mountpoint = /appl_dsrb

# np : MR 는 전용 순서(일부만), DSR-B 는 공통 순서
infra.np.dns    = 10.40.1.1
infra.np.ntp    = 10.40.2.1
infra.np.uri1   = ldap://10.40.0.1/
infra.np.uri2   = ldap://10.40.0.2/
infra.np.uri3   = ldap://10.40.0.3/
infra.np.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.np.bindpw = CHANGE_ME_np
infra.np.site.MR.uri_order     = uri1,uri3
infra.np.site.MR.storage       = np-mr
infra.np.site.MR.mountpoint    = /appl_mr
infra.np.site.DSR-B.storage    = np-dsrb
infra.np.site.DSR-B.mountpoint = /appl_dsrb

# n0 : 사이트 ZZ 는 전용 순서도 공통 순서도 없다 (이 인프라를 고르면 멈춰야 한다)
infra.n0.dns    = 10.50.1.1
infra.n0.ntp    = 10.50.2.1
infra.n0.uri1   = ldap://10.50.0.1/
infra.n0.uri2   = ldap://10.50.0.2/
infra.n0.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.n0.bindpw = CHANGE_ME_n0
infra.n0.site.ZZ.storage    = n0-zz
infra.n0.site.ZZ.mountpoint = /appl_zz
CCEOF

# C-06 : 비밀번호에 특수문자가 든 인프라 (& < > " ' \ $ # = {dns1})
PW='a&b<c>d"e'"'"'f\g$h#i=j{dns1}k'
{
    echo
    echo "infra.sp.dns    = 10.60.1.1"
    echo "infra.sp.ntp    = 10.60.2.1"
    echo "infra.sp.uri1   = ldap://10.60.0.1/"
    echo "infra.sp.uri2   = ldap://10.60.0.2/"
    echo "infra.sp.uri3   = ldap://10.60.0.3/"
    echo "infra.sp.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com"
    printf 'infra.sp.bindpw = %s\n' "$PW"
    echo "infra.sp.site.MR.storage    = sp-mr"
    echo "infra.sp.site.MR.mountpoint = /appl_mr"
} >> "$CC"

check_cc() { LDAP_CONFIG="$CC" ROOT="$1" bash "$CHECK" 2>&1; }

# uris <앞부분> <번호...> : ldap://<앞부분>.<번호>/ 를 공백으로 이은 URI 줄
uris() { local pre="$1" o="" i; shift; for i in "$@"; do o="$o${o:+ }ldap://$pre.$i/"; done; printf '%s' "$o"; }
# fx_uri <fixture> : ldap.conf 의 URI 줄
fx_uri() { awk '$1=="URI"{$1="";sub(/^ +/,"");print}' "$1/etc/openldap/ldap.conf"; }
# apply_cc <인프라> <사이트> <fixture> [os] : 설정 → print-script → fixture 에 적용 → auto.appl 원복
apply_cc()
{
    "$ENGINE" -config "$CC" -infra "$1" -site "$2" -print-script > "$WORK/cc_$1_$2.sh" 2>"$WORK/cc_$1_$2.err" || return 1
    make_fixture "$3" "${4:-8}"
    apply "$3" "$WORK/cc_$1_$2.sh"
    activate "$3"
}

###############################################################################
echo "[19] C-02 ldap.conf : binddn/bindpw 는 소문자 한 줄씩, URI 는 대문자"
###############################################################################

c02()
{
    local name="$1" body="$2" d="$WORK/c02_$1" n
    apply_cc n3 MR "$d" 8 || return 1
    printf '%b' "$body" > "$d/etc/openldap/ldap.conf"
    ROOT="$d" bash "$WORK/cc_n3_MR.sh" >/dev/null 2>&1
    n="$d/etc/openldap/ldap.conf"
    [ "$(grep -c '^binddn ' "$n")" = "1" ] && [ "$(grep -c '^bindpw ' "$n")" = "1" ] &&
    ! grep -q '^BINDDN\|^BINDPW\|^Binddn' "$n" && [ "$(grep -ci '^bind' "$n")" = "2" ] &&
    [ "$(grep -c '^URI ' "$n")" = "1" ] && grep -q '^binddn uid=svc,' "$n" && grep -q '^bindpw CHANGE_ME_n3$' "$n"
}

if c02 upper '# ldap.conf\nBASE dc=e,dc=c\nBINDDN olddn\nURI ldap://old/\nBINDPW oldpw\nTLS_CACERTDIR /x\nBINDDN dup\n'; then
    n="$WORK/c02_upper/etc/openldap/ldap.conf"
    if [ "$(grep -n '^binddn ' "$n" | cut -d: -f1)" = "3" ] && [ "$(grep -n '^bindpw ' "$n" | cut -d: -f1)" = "5" ]; then
        ok "C-02 대문자 BINDDN/BINDPW(중복 포함) → 그 자리에서 소문자 한 줄씩"
    else
        ng "C-02 대문자 줄이 제자리에서 바뀌지 않음" "$(cat "$n")"
    fi
else
    ng "C-02 대문자 키 처리 오류" "$(cat "$WORK/c02_upper/etc/openldap/ldap.conf" 2>&1)"
fi
if c02 lower '# ldap.conf\nbinddn olddn\nURI ldap://old/\nbindpw oldpw\n'; then
    ok "C-02 이미 소문자 → 한 줄씩 유지"
else
    ng "C-02 소문자 키 처리 오류" "$(cat "$WORK/c02_lower/etc/openldap/ldap.conf" 2>&1)"
fi
if c02 none '# ldap.conf\nBASE dc=e,dc=c\nURI ldap://old/\n'; then
    ok "C-02 키 없음 → 소문자 binddn/bindpw 추가"
else
    ng "C-02 키 없는 경우 오류" "$(cat "$WORK/c02_none/etc/openldap/ldap.conf" 2>&1)"
fi
if [ "$(check_cc "$WORK/c02_upper")" = "$(printf 'INFO\tLDAP\tn3\tMR')" ]; then
    ok "C-02 적용 결과를 체크가 통과시킴"
else
    ng "C-02 체크 불일치" "$(check_cc "$WORK/c02_upper")"
fi

###############################################################################
echo "[20] C-03 uri3 있음 / NONE : 사이트 순서대로 3개 / 2개만 적용"
###############################################################################

apply_cc n3 MR "$WORK/c03_3" 8
apply_cc n2 MR "$WORK/c03_2" 8
if [ "$(fx_uri "$WORK/c03_3")" = "$(uris 10.30.0 2 1 3)" ]; then
    ok "C-03 uri3 있음: MR 순서로 URI 3개"
else
    ng "C-03 uri3 있음 오류" "$(fx_uri "$WORK/c03_3")"
fi
if [ "$(fx_uri "$WORK/c03_2")" = "$(uris 10.20.0 2 1)" ]; then
    ok "C-03 uri3=NONE: URI 2개만"
else
    ng "C-03 uri3=NONE 오류" "$(fx_uri "$WORK/c03_2")"
fi
if grep -q 'ldap_uri = ldap://10.20.0.2/ ldap://10.20.0.1/$' "$WORK/c03_2/etc/sssd/sssd.conf" &&
   [ "$(check_cc "$WORK/c03_2")" = "$(printf 'INFO\tLDAP\tn2\tMR')" ] &&
   [ "$(check_cc "$WORK/c03_3")" = "$(printf 'INFO\tLDAP\tn3\tMR')" ]; then
    ok "C-03 sssd.conf 도 같은 개수, 체크 통과"
else
    ng "C-03 sssd/체크 오류" "$(check_cc "$WORK/c03_2")"
fi

###############################################################################
echo "[21] C-04 사이트 4개에 공통 순서와 서로 다른 appl 값"
###############################################################################

SITES=(MR DSR-B DSR-C HPC)
ORDERS=("2 1 3" "3 2 1" "1 3 2" "3 1 2")
STORES=(n3-mr n3-dsrb n3-dsrc n3-hpc)
MOUNTS=(/appl_mr /appl_dsrb /appl_dsrc /appl_hpc)
for idx in 0 1 2 3; do
    S="${SITES[$idx]}"; d="$WORK/c04_$S"
    apply_cc n3 "$S" "$d" 8
    # shellcheck disable=SC2086
    want="$(uris 10.30.0 ${ORDERS[$idx]})"
    got="$(fx_uri "$d")"
    chk="$(check_cc "$d")"
    if [ "$got" = "$want" ] &&
       grep -q "^/appl	.*	${STORES[$idx]}:${MOUNTS[$idx]}$" "$d/etc/auto.appl" &&
       [ "$chk" = "$(printf 'INFO\tLDAP\tn3\t%s' "$S")" ]; then
        ok "C-04 n3/$S: URI 순서 [${ORDERS[$idx]}], appl ${STORES[$idx]}:${MOUNTS[$idx]}"
    else
        ng "C-04 n3/$S 오류" "uri=[$got] 기대=[$want] check=[$chk]"
    fi
done
if grep -q '^/wappl	.*	n3-mr:/wappl_mr$' "$WORK/c04_MR/etc/auto.appl" && ! grep -q '^/wappl' "$WORK/c04_HPC/etc/auto.appl"; then
    ok "C-04 wappl_mount 는 지정한 사이트(MR)에만"
else
    ng "C-04 wappl 처리 오류"
fi

###############################################################################
echo "[22] C-05 전용 순서 / 공통 순서 / 둘 다 없음"
###############################################################################

apply_cc np MR "$WORK/c05_own" 8
apply_cc np DSR-B "$WORK/c05_common" 8
if [ "$(fx_uri "$WORK/c05_own")" = "$(uris 10.40.0 1 3)" ]; then
    ok "C-05 전용 순서가 공통 순서보다 먼저 (일부만 적어도 허용)"
else
    ng "C-05 전용 순서 오류" "$(fx_uri "$WORK/c05_own")"
fi
if [ "$(fx_uri "$WORK/c05_common")" = "$(uris 10.40.0 3 2 1)" ]; then
    ok "C-05 전용 순서가 없으면 공통 순서"
else
    ng "C-05 공통 순서 오류" "$(fx_uri "$WORK/c05_common")"
fi

# 둘 다 없는 인프라(n0)는 그 인프라를 고를 때만 멈추고, 같은 파일의 다른 인프라는 그대로 쓸 수 있다.
FAKEGOSSH="$WORK/fakegossh"
cat > "$FAKEGOSSH" <<'GOSSHEOF'
#!/bin/bash
# 호출 기록만 남기고 노드마다 NOCHANGE 를 돌려주는 가짜 gossh
echo "called $*" >> "$FAKE_LOG"
hf=""
while [ $# -gt 0 ]; do
    case "$1" in -w) hf="$2"; shift ;; esac
    shift
done
while read -r h; do echo "$h: RESULT|$h|NOCHANGE|x|y"; done < "$hf"
GOSSHEOF
chmod +x "$FAKEGOSSH"
printf 'svr001\tMR\nsvr002\tDSR-B\n' > "$WORK/assets_c.txt"

rm -f "$WORK/fl_n0"
out="$(FAKE_LOG="$WORK/fl_n0" "$ENGINE" -config "$CC" -infra n0 -assets "$WORK/assets_c.txt" -gossh "$FAKEGOSSH" 2>&1)"; rc=$?
if [ "$rc" != "0" ] && [ ! -e "$WORK/fl_n0" ] &&
   printf '%s\n' "$out" | grep -q 'infra.n0.site.ZZ.uri_order' && printf '%s\n' "$out" | grep -q 'site.ZZ.uri_order'; then
    ok "C-05 순서가 없으면 노드 변경 없이(gossh 호출 없이) 중단하고 입력할 항목을 알림"
else
    ng "C-05 순서 없음 처리 오류 (rc=$rc)" "$out"
fi
if "$ENGINE" -config "$CC" -infra n0 -site ZZ -print-script >/dev/null 2>&1; then
    ng "C-05 -print-script 도 순서 없는 인프라에서 실패해야 함"
else
    ok "C-05 -print-script 도 순서 없는 인프라에서는 실패"
fi
rm -f "$WORK/fl_n3"
out="$(FAKE_LOG="$WORK/fl_n3" "$ENGINE" -config "$CC" -infra n3 -assets "$WORK/assets_c.txt" -gossh "$FAKEGOSSH" 2>&1)"; rc=$?
if [ "$rc" = "0" ] && [ -e "$WORK/fl_n3" ]; then
    ok "C-05 같은 설정 파일의 다른 인프라(n3)는 정상 실행"
else
    ng "C-05 n3 이 실행되지 않음 (rc=$rc)" "$out"
fi

###############################################################################
echo "[23] C-06 bindpw 에 & < > \" ' \\ \$ # = {dns1} 가 들어 있어도 모든 파일에 같은 값"
###############################################################################

EXP_XML='a&amp;b&lt;c&gt;d&quot;e'"'"'f\g$h#i=j{dns1}k'
pwget() { awk -v k="$2" '$1==k{sub(/^[ \t]*[^ \t]+[ \t]+/,""); print}' "$1"; }

apply_cc sp MR "$WORK/c06_8" 8
apply_cc sp MR "$WORK/c06_7" 7
f8="$WORK/c06_8/etc"; f7="$WORK/c06_7/etc"
secret="$(sed -n 's/^    secret="\(.*\)"$/\1/p' "$f8/autofs_ldap_auth.conf")"
if [ "$(pwget "$f8/openldap/ldap.conf" bindpw)" = "$PW" ] &&
   [ "$(sed -n 's/^ldap_default_authtok = //p' "$f8/sssd/sssd.conf")" = "$PW" ] &&
   [ "$secret" = "$EXP_XML" ] &&
   [ "$(pwget "$f7/nslcd.conf" bindpw)" = "$PW" ] &&
   [ "$(pwget "$f7/openldap/ldap.conf" bindpw)" = "$PW" ]; then
    ok "C-06 ldap.conf, sssd.conf, nslcd.conf 은 원문 그대로, autofs_ldap_auth.conf 는 XML 형식으로"
else
    ng "C-06 비밀번호가 파일에 다르게 들어감" "autofs secret=[$secret]"
fi
if [ "$(check_cc "$WORK/c06_8")" = "$(printf 'INFO\tLDAP\tsp\tMR')" ] &&
   [ "$(check_cc "$WORK/c06_7")" = "$(printf 'INFO\tLDAP\tsp\tMR')" ]; then
    ok "C-06 체크 통과 (XML 값은 원래 값으로 되돌려 비교)"
else
    ng "C-06 체크 실패" "$(check_cc "$WORK/c06_8")"
fi
# 재적용은 NOCHANGE (XML 변환이 매번 같은 결과)
out="$(ROOT="$WORK/c06_8" bash "$WORK/cc_sp_MR.sh" 2>&1)"
if printf '%s' "$out" | grep -q NOCHANGE; then
    ok "C-06 같은 값으로 재적용하면 NOCHANGE"
else
    ng "C-06 재적용이 멱등하지 않음" "$out"
fi

###############################################################################
echo "[24] C-07 자산현황에 없는 노드 : 기본 사이트 적용(우선순위) / 없으면 노드 변경 없이 중단"
###############################################################################

printf 'svr001\nsvr009\n' > "$WORK/hosts_x.txt"   # svr009 는 자산현황에 없다
run_x()   # run_x <로그이름> <설정> <인프라> [추가 옵션...]
{
    local tag="$1" conf="$2" infra="$3"; shift 3
    rm -f "$WORK/fl_$tag"
    FAKE_LOG="$WORK/fl_$tag" "$ENGINE" -config "$conf" -infra "$infra" -assets "$WORK/assets_c.txt" \
        -host-file "$WORK/hosts_x.txt" -gossh "$FAKEGOSSH" "$@" 2>&1
}

out="$(run_x a "$CC" n2)"; rc=$?
if [ "$rc" != "0" ] && [ ! -e "$WORK/fl_a" ] && printf '%s\n' "$out" | grep -q 'svr009'; then
    ok "C-07 기본 사이트가 없으면 노드 변경 없이 중단하고 노드 이름을 알림"
else
    ng "C-07 기본 사이트 없음 처리 오류 (rc=$rc)" "$out"
fi

out="$(run_x b "$CC" n3)"; rc=$?
if [ "$rc" = "0" ] && [ -e "$WORK/fl_b" ] && printf '%s\n' "$out" | grep -qF 'default_site("HPC")'; then
    ok "C-07 인프라별 default_site(HPC) 적용"
else
    ng "C-07 인프라별 기본 사이트 오류 (rc=$rc)" "$out"
fi

{ cat "$CC"; printf '\ndefault_site = DSR-B\n'; } > "$WORK/cc2.conf"
out="$(run_x c "$WORK/cc2.conf" n2)"; rc=$?
if [ "$rc" = "0" ] && printf '%s\n' "$out" | grep -qF 'default_site("DSR-B")'; then
    ok "C-07 인프라별 값이 없으면 공통 default_site(DSR-B) 적용"
else
    ng "C-07 공통 기본 사이트 오류 (rc=$rc)" "$out"
fi
out="$(run_x d "$WORK/cc2.conf" n3)"; rc=$?
if [ "$rc" = "0" ] && printf '%s\n' "$out" | grep -qF 'default_site("HPC")'; then
    ok "C-07 인프라별(HPC)이 공통(DSR-B)보다 먼저"
else
    ng "C-07 인프라별/공통 우선순위 오류 (rc=$rc)" "$out"
fi
out="$(run_x e "$WORK/cc2.conf" n3 -default-site MR)"; rc=$?
if [ "$rc" = "0" ] && printf '%s\n' "$out" | grep -qF 'default_site("MR")'; then
    ok "C-07 -default-site 가 가장 먼저"
else
    ng "C-07 -default-site 우선순위 오류 (rc=$rc)" "$out"
fi
out="$(run_x f "$CC" n2 -default-site ZZZ)"; rc=$?
if [ "$rc" != "0" ] && [ ! -e "$WORK/fl_f" ] && printf '%s\n' "$out" | grep -q '정의되어 있지 않습니다'; then
    ok "C-07 그 인프라에 없는 기본 사이트는 노드 변경 없이 중단"
else
    ng "C-07 잘못된 기본 사이트 처리 오류 (rc=$rc)" "$out"
fi

# 자산현황의 사이트가 인프라에 없으면(예: SDS) 기본 사이트를 따르고 경고만 낸다. 기본 사이트가 없으면 예전처럼 중단.
{ cat "$WORK/assets_c.txt"; echo 'svr007 SDS'; } > "$WORK/assets_sds.txt"
printf 'svr001\nsvr007\n' > "$WORK/hosts_sds.txt"
rm -f "$WORK/fl_sds1" "$WORK/fl_sds2"
out="$(FAKE_LOG="$WORK/fl_sds1" "$ENGINE" -config "$CC" -infra n3 -assets "$WORK/assets_sds.txt" -host-file "$WORK/hosts_sds.txt" -gossh "$FAKEGOSSH" 2>&1)"; rc=$?
out2="$(FAKE_LOG="$WORK/fl_sds2" "$ENGINE" -config "$CC" -infra n2 -assets "$WORK/assets_sds.txt" -host-file "$WORK/hosts_sds.txt" -gossh "$FAKEGOSSH" 2>&1)"; rc2=$?
if [ "$rc" = "0" ] && [ -e "$WORK/fl_sds1" ] && printf '%s\n' "$out" | grep -qF '경고: 자산현황의 사이트 "SDS" 가 인프라 "n3" 에 정의되어 있지 않아 기본 사이트("HPC") 적용 (1대): svr007' &&
   [ "$rc2" != "0" ] && [ ! -e "$WORK/fl_sds2" ] && printf '%s\n' "$out2" | grep -qF '자산현황의 사이트 "SDS" 가 인프라 "n2" 에 정의되어 있지 않고 쓸 수 있는 기본 사이트(default_site)도 없습니다'; then
    ok "C-07 자산현황의 사이트가 인프라에 없으면(SDS) 기본 사이트로 경고 후 실행, 기본 사이트가 없으면 노드 변경 없이 중단"
else
    ng "C-07 정의되지 않은 자산현황 사이트 처리 오류 (rc=$rc, rc2=$rc2)" "$out
$out2"
fi


# 잘못된 기본 사이트는 실제로 필요한 노드가 있을 때만 멈춘다.
printf 'svr001\nsvr002\n' > "$WORK/hosts_known.txt"
rm -f "$WORK/fl_f2"
out="$(FAKE_LOG="$WORK/fl_f2" "$ENGINE" -config "$CC" -infra n2 -assets "$WORK/assets_c.txt" \
    -host-file "$WORK/hosts_known.txt" -gossh "$FAKEGOSSH" -default-site ZZZ 2>&1)"; rc=$?
if [ "$rc" = "0" ] && [ -e "$WORK/fl_f2" ] && ! printf '%s\n' "$out" | grep -q ZZZ; then
    ok "C-07 기본 사이트가 필요한 노드가 없으면 잘못된 기본 사이트가 있어도 실행됨"
else
    ng "C-07 필요 없는 기본 사이트 때문에 멈춤 (rc=$rc)" "$out"
fi

# 롤백은 사이트가 필요 없다 : 기본 사이트가 없어도 자산현황에 없는 노드까지 대상이 된다.
rm -f "$WORK/fl_g"
out="$(FAKE_LOG="$WORK/fl_g" "$ENGINE" -rollback -assets "$WORK/assets_c.txt" -host-file "$WORK/hosts_x.txt" -gossh "$FAKEGOSSH" 2>&1)"; rc=$?
if [ "$rc" = "0" ] && grep -q 'called' "$WORK/fl_g" 2>/dev/null; then
    ok "C-07 롤백은 기본 사이트 없이도 실행됨"
else
    ng "C-07 롤백이 기본 사이트를 요구함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[25] T-01 양식 없음 : 기본 방식과 결과가 같아야 한다"
###############################################################################

# fsig <fixture> : 백업을 뺀 모든 파일의 경로·권한·내용
fsig() { (cd "$1" && find . -type f ! -name '*.bak.[0-9]*' | sort | while IFS= read -r f; do printf '%s %s ' "$f" "$(stat -c %a "$f")"; cksum < "$f"; done); }

# 켜지 않은 양식(주석)만 있는 설정과, 다른 인프라 전용 양식만 있는 설정은 양식이 없는 것과 같다.
{ cat "$CC"; printf '\n# @template /etc/resolv.conf\n# nameserver 9.9.9.9\n# @end\n'; } > "$WORK/t1a.conf"
{ cat "$CC"; printf '\n@template /etc/resolv.conf infra=n2\nnameserver 9.9.9.9\n@end\n'; } > "$WORK/t1b.conf"
t01=1
for os in 7 8; do
    for c in "$CC" "$WORK/t1a.conf" "$WORK/t1b.conf"; do
        "$ENGINE" -config "$c" -infra n3 -site MR -print-script > "$WORK/t1.sh" 2>/dev/null || t01=0
        make_fixture "$WORK/t1_$(basename "$c")_$os" "$os"
        apply "$WORK/t1_$(basename "$c")_$os" "$WORK/t1.sh"
        cp "$WORK/t1.sh" "$WORK/t1_$(basename "$c").sh"
    done
    base="$(fsig "$WORK/t1_$(basename "$CC")_$os")"
    [ "$base" = "$(fsig "$WORK/t1_t1a.conf_$os")" ] && [ "$base" = "$(fsig "$WORK/t1_t1b.conf_$os")" ] || t01=0
done
cmp -s "$WORK/t1_$(basename "$CC").sh" "$WORK/t1_t1a.conf.sh" && cmp -s "$WORK/t1_$(basename "$CC").sh" "$WORK/t1_t1b.conf.sh" || t01=0
# 기본 방식 : 양식에 없는 기존 설정을 유지하고 해당 키만 바꾼다.
d="$WORK/t1_$(basename "$CC")_8"
grep -q '^nameserver' "$d/etc/resolv.conf" && grep -q '^options timeout:2$' "$d/etc/resolv.conf" &&
    grep -q '^TLS_CACERTDIR' "$d/etc/openldap/ldap.conf" && grep -q '^cache_credentials' "$d/etc/sssd/sssd.conf" || t01=0
if [ "$t01" = "1" ]; then
    ok "T-01 양식이 없거나 주석이거나 다른 인프라 전용이면 스크립트와 결과가 같고, 기존 설정이 유지됨 (OS 7, 8)"
else
    ng "T-01 양식이 없을 때의 결과가 다름" "$(diff <(fsig "$d") <(fsig "$WORK/t1_t1b.conf_8"))"
fi

###############################################################################
echo "[26] T-02 공통 양식 / 인프라 전용 양식"
###############################################################################

# tapply <설정> <인프라> <사이트> <fixture> [os] : 출력은 $TOUT, 스크립트는 $WORK/t.sh
tapply()
{
    "$ENGINE" -config "$1" -infra "$2" -site "$3" -print-script > "$WORK/t.sh" 2>"$WORK/t.err" || { TOUT="$(cat "$WORK/t.err")"; return 1; }
    [ -d "$4" ] || make_fixture "$4" "${5:-8}"
    TOUT="$(ROOT="$4" bash "$WORK/t.sh" 2>&1)"
}

{ cat "$CC"; printf '\n@template /etc/resolv.conf\n# common\n\nnameserver {dns1}\n@end\n'; } > "$WORK/t2a.conf"
{ cat "$WORK/t2a.conf"; printf '@template /etc/resolv.conf infra=n3\n# only n3\nnameserver {dns1}\n@end\n'; } > "$WORK/t2b.conf"
D1n3="$("$ENGINE" -config "$CC" -infra n3 -site MR -print-script | sed -n "s/^DNS_LIST='\([^']*\).*/\1/p")"
D1n2="$("$ENGINE" -config "$CC" -infra n2 -site MR -print-script | sed -n "s/^DNS_LIST='\([^']*\).*/\1/p")"
tapply "$WORK/t2a.conf" n3 MR "$WORK/t2_1"; tapply "$WORK/t2b.conf" n3 MR "$WORK/t2_2"; tapply "$WORK/t2b.conf" n2 MR "$WORK/t2_3"
if [ "$(cat "$WORK/t2_1/etc/resolv.conf")" = "$(printf '# common\n\nnameserver %s' "$D1n3")" ] &&
   [ "$(cat "$WORK/t2_2/etc/resolv.conf")" = "$(printf '# only n3\nnameserver %s' "$D1n3")" ] &&
   [ "$(cat "$WORK/t2_3/etc/resolv.conf")" = "$(printf '# common\n\nnameserver %s' "$D1n2")" ]; then
    ok "T-02 공통만 있으면 공통, 전용이 있으면 전용, 다른 인프라는 공통"
else
    ng "T-02 양식 범위 오류" "$(cat "$WORK"/t2_[123]/etc/resolv.conf)"
fi

# 블록 안의 설정 모양 줄은 엔진도 ldap_check.sh 도 실행 메뉴도 설정으로 읽지 않는다.
# ldap_check.sh 는 첫 번째 값을 읽으므로 양식을 파일 맨 앞에 둔다.
{
    printf '  @template\t/etc/ntp.conf\ninfra.ghost.dns = 1.1.1.1\ninfra.n3.bindpw = WRONG\ninfra.n3.site.GHOST.storage = n3-mr\nsite.MR.uri_order = uri3\n@end\n'
    cat "$CC"
} > "$WORK/t2c.conf"
out="$("$ENGINE" -config "$WORK/t2c.conf" -infra none 2>&1)"
chk="$(LDAP_CONFIG="$WORK/t2c.conf" ROOT="$WORK/c03_3" bash "$CHECK" 2>&1)"
sed 's/$/\r/' "$WORK/t2c.conf" > "$WORK/t2crlf.conf"
chk2="$(LDAP_CONFIG="$WORK/t2crlf.conf" ROOT="$WORK/c03_3" bash "$CHECK" 2>&1)"
if ! printf '%s\n' "$out" | grep -q ghost && [ "$chk" = "$(printf 'INFO\tLDAP\tn3\tMR')" ] && [ "$chk2" = "$chk" ]; then
    ok "T-02 블록 안의 설정 모양 줄은 엔진과 ldap_check.sh 가 설정으로 읽지 않음 (CRLF 포함)"
else
    ng "T-02 블록 안의 줄을 설정으로 읽음" "$out / $chk / $chk2"
fi
printf '#!/bin/sh\nexit 0\n' > "$WORK/nogossh"; chmod +x "$WORK/nogossh"
mkdir -p "$WORK/rs/bin" "$WORK/rs/conf" "$WORK/ldap_check"
cp ldap_change.sh "$WORK/rs/"; cp "$ENGINE" "$WORK/rs/bin/ldap-config-engine"; cp "$CHECK" "$WORK/ldap_check/ldap_check.sh"
cp "$WORK/t2c.conf" "$WORK/rs/conf/ldap_config.conf"; cp "$WORK/assets_c.txt" "$WORK/rs/conf/assets.txt"
echo svr001 > "$WORK/rs/tester.txt"
# 터미널이 없으면 질문을 표준입력에서 읽는다. 인프라 메뉴가 나온 뒤 재시작 질문에서 입력이 끝나 멈춘다.
out="$(printf '1\n' | LDAPC_USER=tester GOSSH="$WORK/nogossh" bash "$WORK/rs/ldap_change.sh" 2>&1)"
cp "$WORK/t2c.conf" "$WORK/t2add.conf"
add="$(bash scripts/add_infra_from_ldapconf.sh ghost "$WORK/c03_3/etc/openldap/ldap.conf" "$WORK/t2add.conf" 2>&1)"; rc=$?
if printf '%s\n' "$out" | grep -q ') n3$' && ! printf '%s\n' "$out" | grep -q ghost && [ "$rc" = "0" ]; then
    ok "T-02 ldap_change.sh 인프라 메뉴와 add_infra_from_ldapconf.sh 도 블록 안을 읽지 않음"
else
    ng "T-02 셸 스크립트가 블록 안을 설정으로 읽음 (rc=$rc)" "$out / $add"
fi

###############################################################################
echo "[27] T-03 uri3·dns3·ntp3 있음 / 없음, 쉼표로 구분한 URI"
###############################################################################

cat > "$WORK/t3.tpl" <<'T3EOF'

@template /etc/openldap/ldap.conf
URI {uri1} {uri2} {uri3}
binddn {binddn}
bindpw {bindpw}
@end
@template /etc/sssd/sssd.conf
[domain/example.com]
ldap_uri = {uri1}, {uri2}, {uri3}
x_uri = {uri1},{uri2},{uri3}
@end
@template /etc/resolv.conf
nameserver {dns1}
nameserver {dns2}
nameserver {dns3}
@end
@template /etc/chrony.conf
server {ntp1} iburst
server {ntp2} iburst
server {ntp3} iburst
@end
T3EOF
mk3()   # mk3 <이름> <개수> : 값이 <개수>개인 인프라
{
    local u3="NONE" d="10.70.1.1, 10.70.1.2" n="10.70.2.1, 10.70.2.2"
    [ "$2" = "3" ] && { u3="ldap://10.70.0.3/"; d="$d, 10.70.1.3"; n="$n, 10.70.2.3"; }
    printf 'site.MR.uri_order = uri3,uri1,uri2\ninfra.t.dns = %s\ninfra.t.ntp = %s\n' "$d" "$n"
    printf 'infra.t.uri1 = ldap://10.70.0.1/\ninfra.t.uri2 = ldap://10.70.0.2/\ninfra.t.uri3 = %s\n' "$u3"
    printf 'infra.t.binddn = uid=svc,dc=e\ninfra.t.bindpw = CHANGE_ME_t\n'
    printf 'infra.t.site.MR.storage = t-mr\ninfra.t.site.MR.mountpoint = /appl_mr\n'
    cat "$WORK/t3.tpl"
}
t03=1
for n in 3 2; do
    mk3 t "$n" > "$WORK/t3_$n.conf"
    tapply "$WORK/t3_$n.conf" t MR "$WORK/t3_$n" || t03=0
    if [ "$n" = "3" ]; then l="$(uris 10.70.0 3 1 2)"; nums="1 2 3"; else l="$(uris 10.70.0 1 2)"; nums="1 2"; fi
    printf 'URI %s\nbinddn uid=svc,dc=e\nbindpw CHANGE_ME_t\n' "$l" | cmp -s - "$WORK/t3_$n/etc/openldap/ldap.conf" || t03=0
    { echo "[domain/example.com]"; echo "ldap_uri = $(echo "$l" | sed 's/ /, /g')"; echo "x_uri = $(echo "$l" | tr ' ' ',')"; } |
        cmp -s - "$WORK/t3_$n/etc/sssd/sssd.conf" || t03=0
    for i in $nums; do echo "nameserver 10.70.1.$i"; done | cmp -s - "$WORK/t3_$n/etc/resolv.conf" || t03=0
    for i in $nums; do echo "server 10.70.2.$i iburst"; done | cmp -s - "$WORK/t3_$n/etc/chrony.conf" || t03=0
done
if [ "$t03" = "1" ]; then
    ok "T-03 값이 3개면 3개(사이트 순서대로), 2개면 2개만. 빈 줄·남는 쉼표·공백 없음"
else
    ng "T-03 빈 값 처리 오류" "$TOUT
$(cat "$WORK"/t3_2/etc/openldap/ldap.conf "$WORK"/t3_2/etc/sssd/sssd.conf "$WORK"/t3_2/etc/resolv.conf)"
fi

###############################################################################
echo "[28] T-04 wappl_mount 없음 : wappl 줄만 빠진다"
###############################################################################

{ cat "$CC"; printf '\n@template /etc/auto.appl\n/appl\t-ro\t{storage}:{mountpoint}\n/wappl\t-rw\t{storage}:{wappl_mount}\n@end\n'; } > "$WORK/t4.conf"
tapply "$WORK/t4.conf" n3 MR "$WORK/t4_mr"; tapply "$WORK/t4.conf" n3 HPC "$WORK/t4_hpc"
if printf '/appl\t-ro\tn3-mr:/appl_mr\n/wappl\t-rw\tn3-mr:/wappl_mr\n' | cmp -s - "$WORK/t4_mr/etc/auto.appl.bak" &&
   printf '/appl\t-ro\tn3-hpc:/appl_hpc\n' | cmp -s - "$WORK/t4_hpc/etc/auto.appl.bak" && [ ! -e "$WORK/t4_hpc/etc/auto.appl" ]; then
    ok "T-04 wappl 줄만 빠지고 appl 줄은 유지 (auto.appl 은 기존 대기 방식)"
else
    ng "T-04 wappl 처리 오류" "$(cat "$WORK"/t4_*/etc/auto.appl.bak)"
fi

###############################################################################
echo "[29] T-05 양식 오류 : 줄 번호를 표시하고 노드 변경 없이 중단"
###############################################################################

BASEN="$(wc -l < "$CC")"
t05()   # t05 <이름> <블록 안의 줄 번호> <오류에 있어야 할 글자> <양식 내용(printf 형식)>
{
    local out rc
    { cat "$CC"; printf "$4"; } > "$WORK/t5.conf"
    rm -f "$WORK/fl_t5"
    out="$(FAKE_LOG="$WORK/fl_t5" "$ENGINE" -config "$WORK/t5.conf" -infra n3 -assets "$WORK/assets_c.txt" -gossh "$FAKEGOSSH" 2>&1)"; rc=$?
    if [ "$rc" != "0" ] && [ ! -e "$WORK/fl_t5" ] && printf '%s\n' "$out" | grep -F "$WORK/t5.conf:$((BASEN+$2)): " | grep -qF -- "$3"; then
        ok "T-05 $1"
    else
        ng "T-05 $1 (rc=$rc)" "$out"
    fi
}
t05 "모르는 변수"             3 '{uri4}'        '@template /etc/ntp.conf\n# c\nserver {uri4}\n@end\n'
t05 "닫지 않은 블록"          2 '닫히지'        '\n@template /etc/ntp.conf\nx\n'
t05 "같은 범위의 중복"        4 '중복'          '@template /etc/ntp.conf\nx\n@end\n@template /etc/ntp.conf\ny\n@end\n'
t05 "sudo-ldap.conf"          1 'sudo-ldap.conf' '@template /etc/sudo-ldap.conf\nx\n@end\n'
t05 "ldap.conf 의 대문자 BINDDN" 3 'BINDDN'     '@template /etc/openldap/ldap.conf\nURI {uri1}\nBINDDN {binddn}\n@end\n'
t05 "ldap.conf 의 대문자 BINDPW" 2 'BINDPW'     '@template /etc/openldap/ldap.conf\nBINDPW {bindpw}\n@end\n'
t05 "없는 인프라"             1 'nope'          '@template /etc/ntp.conf infra=nope\nx\n@end\n'
t05 "완성하면 빈 파일"        1 '비게'          '@template /etc/resolv.conf\nnameserver {dns3}\n@end\n'

###############################################################################
echo "[30] T-06 9개 파일 모두 양식 : OS·s4 조합마다 그 노드가 쓰는 파일만 내용·권한이 일치"
###############################################################################

# 인프라 sp 는 비밀번호에 특수문자가 들어 있습니다(C-06 과 같은 값).
T6="$WORK/t6.conf"
{
    cat "$CC"
    cat <<'T6EOF'

@template /etc/openldap/ldap.conf
# ldap {bindpw}

URI {uri1} {uri2} {uri3}
binddn {binddn}
bindpw {bindpw}
@end
@template /etc/autofs.conf
[ autofs ]
ldap_uri = "{uri1} {uri2} {uri3}"
@end
@template /etc/autofs_ldap_auth.conf
<?xml version="1.0" ?>
<autofs_ldap_sasl_conf
    user="{binddn}"
    secret="{bindpw}"
/>
@end
@template /etc/sssd/sssd.conf
[domain/example.com]
ldap_default_authtok = {bindpw}
@end
@template /etc/nslcd.conf
uri {uri1}
bindpw {bindpw}
@end
@template /etc/resolv.conf
nameserver {dns1}
@end
@template /etc/chrony.conf
server {ntp1} iburst
@end
@template /etc/ntp.conf
server {ntp1} iburst
@end
@template /etc/auto.appl
/appl	-ro	{storage}:{mountpoint}
@end
T6EOF
} > "$T6"
W6="$WORK/want6"; mkdir -p "$W6/etc/openldap" "$W6/etc/sssd"
U6="$(sed -n "s/^URI_LINE='\(.*\)'$/\1/p" "$WORK/cc_sp_MR.sh")"
printf '# ldap {bindpw}\n\nURI %s\nbinddn uid=svc,ou=user,ou=system,dc=example,dc=com\nbindpw %s\n' "$U6" "$PW" > "$W6/etc/openldap/ldap.conf"
printf '[ autofs ]\nldap_uri = "%s"\n' "$U6" > "$W6/etc/autofs.conf"
printf '<?xml version="1.0" ?>\n<autofs_ldap_sasl_conf\n    user="uid=svc,ou=user,ou=system,dc=example,dc=com"\n    secret="%s"\n/>\n' "$EXP_XML" > "$W6/etc/autofs_ldap_auth.conf"
printf '[domain/example.com]\nldap_default_authtok = %s\n' "$PW" > "$W6/etc/sssd/sssd.conf"
printf 'uri %s\nbindpw %s\n' "${U6%% *}" "$PW" > "$W6/etc/nslcd.conf"
printf 'nameserver 10.60.1.1\n' > "$W6/etc/resolv.conf"
printf 'server 10.60.2.1 iburst\n' > "$W6/etc/chrony.conf"
cp "$W6/etc/chrony.conf" "$W6/etc/ntp.conf"
printf '/appl\t-ro\tsp-mr:/appl_mr\n' > "$W6/etc/auto.appl"

# s4.services 조합마다 설정을 만든다.
for svc in nslcd,ntp nslcd ntp; do
    sed "s/^s4.services.*/s4.services = $svc/" "$T6" > "$WORK/t6_$svc.conf"
done
t06()   # t06 <이름> <OS 버전> <가짜 hostname 쓰기 0|1> <s4.services> <쓰는 인증 파일> <쓰는 시각 파일>
{
    local name="$1" ver="$2" s4="$3" svc="$4" auth="$5" time="$6" mode d f bad="" p="$PATH" want
    [ "$s4" = "1" ] && p="$FAKEBIN:$PATH"
    "$ENGINE" -config "$WORK/t6_$svc.conf" -infra sp -site MR -print-script > "$WORK/t6.sh" 2>&1 || bad="$bad script"
    for mode in new old; do
        d="$WORK/t6_$ver.$s4.$svc.$mode"
        rm -rf "$d"; mkdir -p "$d/etc"
        echo "Test Linux release $ver" > "$d/etc/redhat-release"
        if [ "$mode" = "old" ]; then
            # 기존 파일이 있는 노드 : 일반 파일은 권한(640) 유지, 비밀번호 파일은 600
            for f in openldap/ldap.conf autofs.conf autofs_ldap_auth.conf "${auth#/etc/}" resolv.conf "${time#/etc/}" auto.appl; do
                mkdir -p "$(dirname "$d/etc/$f")"; echo old > "$d/etc/$f"; chmod 640 "$d/etc/$f"
            done
        fi
        ( umask 022; PATH="$p" ROOT="$d" bash "$WORK/t6.sh" ) > "$WORK/t6.out" 2>&1 || bad="$bad $mode:rc"
        sed "s#/etc/#$d/etc/#g" "$d/root/auto_appl_restore.sh" | bash >/dev/null 2>&1
        for f in /etc/openldap/ldap.conf /etc/autofs.conf /etc/autofs_ldap_auth.conf /etc/sssd/sssd.conf \
                 /etc/nslcd.conf /etc/resolv.conf /etc/chrony.conf /etc/ntp.conf /etc/auto.appl; do
            case "$f" in
                /etc/sssd/sssd.conf|/etc/nslcd.conf) [ "$f" = "$auth" ] || { [ ! -e "$d$f" ] || bad="$bad $mode:$f(생김)"; continue; } ;;
                /etc/chrony.conf|/etc/ntp.conf)      [ "$f" = "$time" ] || { [ ! -e "$d$f" ] || bad="$bad $mode:$f(생김)"; continue; } ;;
            esac
            case "$f" in
                /etc/autofs_ldap_auth.conf|/etc/sssd/sssd.conf|/etc/nslcd.conf) want=600 ;;
                *) if [ "$mode" = "old" ]; then want=640; else want=644; fi ;;
            esac
            cmp -s "$W6$f" "$d$f" || bad="$bad $mode:$f(내용)"
            [ "$(stat -c %a "$d$f" 2>/dev/null)" = "$want" ] || bad="$bad $mode:$f(권한)"
        done
        [ ! -e "$d/etc/sudo-ldap.conf" ] || bad="$bad sudo-ldap"
    done
    if [ -z "$bad" ]; then
        ok "T-06 $name → ${auth##*/}, ${time##*/} (새 파일·기존 파일 모두 일치)"
    else
        ng "T-06 $name:$bad" "$(cat "$WORK/t6.out")"
    fi
}
t06 "OS 6"                        6.10 0 nslcd,ntp /etc/nslcd.conf     /etc/ntp.conf
t06 "OS 7"                        7.9  0 nslcd,ntp /etc/nslcd.conf     /etc/ntp.conf
t06 "OS 8"                        8.10 0 nslcd,ntp /etc/sssd/sssd.conf /etc/chrony.conf
t06 "OS 9"                        9.6  0 nslcd,ntp /etc/sssd/sssd.conf /etc/chrony.conf
t06 "OS 8 + s4 (nslcd,ntp)"       8.10 1 nslcd,ntp /etc/nslcd.conf     /etc/ntp.conf
t06 "OS 8 + s4 (nslcd)"           8.10 1 nslcd     /etc/nslcd.conf     /etc/chrony.conf
t06 "OS 9 + s4 (ntp)"             9.6  1 ntp       /etc/sssd/sssd.conf /etc/ntp.conf

###############################################################################
echo "[31] T-07 양식 적용 → 재적용 → 롤백"
###############################################################################

for os in 7 8; do
    d="$WORK/t7_$os"
    make_fixture "$d" "$os"
    rm -f "$d/etc/auto.appl"                   # 원래 없던 파일도 하나 둔다
    printf 'user="u" secret="OLD"\n' > "$d/etc/autofs_ldap_auth.conf"
    i=0
    for f in $(cd "$d" && find etc -type f ! -name redhat-release | sort); do
        i=$((i+1)); chmod "6$((i%3*2))$((i%2*4))" "$d/$f"
    done
    before="$(fsig "$d")"
    "$ENGINE" -config "$T6" -infra sp -site MR -print-script > "$WORK/t7.sh" 2>/dev/null
    out1="$(ROOT="$d" bash "$WORK/t7.sh" 2>&1)"; after1="$(fsig "$d")"
    sleep 1
    out2="$(ROOT="$d" bash "$WORK/t7.sh" 2>&1)"; after2="$(fsig "$d")"
    out3="$(ROOT="$d" bash "$WORK/rb_latest.sh" 2>&1)"
    # 새로 만든 파일(auto.appl 대기 파일, 원복 스크립트)은 롤백이 지우지 않는다.
    rolled="$(fsig "$d" | grep -v '^\./etc/auto\.appl\|^\./root/')"
    if printf '%s' "$out1" | grep -q '|OK|' && printf '%s' "$out2" | grep -q NOCHANGE && [ "$after1" = "$after2" ] &&
       [ "$before" != "$after1" ] && [ "$rolled" = "$before" ] && printf '%s' "$out3" | grep -q '|OK|'; then
        ok "T-07 OS $os: 재적용은 NOCHANGE, 롤백하면 내용과 권한이 모두 원래대로"
    else
        ng "T-07 OS $os 오류" "$(diff <(echo "$before") <(echo "$rolled"))
$out2
$out3"
    fi
done

# 내용은 같고 권한만 다른 비밀번호 파일 : 600 으로 바꾸고, 롤백하면 원래 권한으로
d="$WORK/t7_mode"
make_fixture "$d" 8
ROOT="$d" bash "$WORK/t7.sh" >/dev/null 2>&1
rm -f "$d"/etc/*.bak.* "$d"/etc/*/*.bak.*
chmod 644 "$d/etc/sssd/sssd.conf"
dry="$(ROOT="$d" DRYRUN=1 bash "$WORK/t7.sh" 2>&1)"; m0="$(stat -c %a "$d/etc/sssd/sssd.conf")"
ROOT="$d" bash "$WORK/t7.sh" >/dev/null 2>&1; m1="$(stat -c %a "$d/etc/sssd/sssd.conf")"
rdry="$(ROOT="$d" DRYRUN=1 bash "$WORK/rb_latest.sh" 2>&1)"
ROOT="$d" bash "$WORK/rb_latest.sh" >/dev/null 2>&1; m2="$(stat -c %a "$d/etc/sssd/sssd.conf")"
if [ "$m0/$m1/$m2" = "644/600/644" ] && printf '%s' "$dry" | grep -q 'WOULD-CHANGE|/etc/sssd/sssd.conf (권한 600)' &&
   printf '%s' "$rdry" | grep -q 'WOULD-RESTORE|/etc/sssd/sssd.conf'; then
    ok "T-07 권한만 다른 비밀번호 파일도 600 으로 바꾸고 롤백이 되돌림 (dry-run 은 변경 없음)"
else
    ng "T-07 권한 처리 오류 ($m0/$m1/$m2)" "$dry"
fi

###############################################################################
echo "[32] T-08 긴 양식은 적용되고, 120KB 를 넘으면 노드 변경 없이 중단 (실제 전송 명령으로 실행)"
###############################################################################

# 엔진이 넘긴 명령을 노드 대신 FAKE_SHELL 로 실행하고 gossh 처럼 "호스트: 내용" 으로 출력하는 가짜 gossh.
# 사이트별 gossh 가 동시에 불리므로 출력이 섞이지 않게 한 번에 하나씩 실행한다.
RUNGOSSH="$WORK/rungossh"
cat > "$RUNGOSSH" <<'GOSSHEOF'
#!/bin/bash
echo called >> "$FAKE_LOG"
hf=""; cmdline=""
while [ $# -gt 0 ]; do
    case "$1" in -w) hf="$2"; shift ;; esac
    cmdline="$1"; shift
done
# 묶음마다 gossh 가 동시에 돌므로 원격 파일(node_apply.sh)은 gossh 호출마다 따로 둔다. 엔진과 같은 형식으로 다시 감싼다
case "$cmdline" in
    "echo "*" | tr -d ' ' | base64 -d | bash")
        inner="$(printf '%s' "$cmdline" | sed -e 's/^echo //' -e 's/ | tr -d .*$//' | tr -d ' ' | base64 -d | sed "s#node_apply\.sh#node_apply.sh.$$#g")"
        cmdline="echo $(printf '%s\n' "$inner" | base64 -w0 | sed 's/../& /g') | tr -d ' ' | base64 -d | bash" ;;
esac
until mkdir "$FAKE_LOG.lock" 2>/dev/null; do sleep 0.1; done
while read -r h; do "$FAKE_SHELL" -c "$cmdline" 2>&1 </dev/null | sed "s/^/$h: /"; done < "$hf"
rmdir "$FAKE_LOG.lock"
GOSSHEOF
chmod +x "$RUNGOSSH"
run_t()   # run_t <셸> <설정> <인프라> <fixture> [추가 옵션...]
{
    local sh="$1" conf="$2" infra="$3" root="$4"; shift 4
    rm -f "$WORK/fl_t8"
    FAKE_SHELL="$sh" FAKE_LOG="$WORK/fl_t8" "$ENGINE" -config "$conf" -infra "$infra" -assets "$WORK/assets_c.txt" \
        -gossh "$RUNGOSSH" -root "$root" -remote-path "$WORK/node_apply.sh" "$@" 2>&1
}

{
    cat "$CC"
    printf '\n@template /etc/ntp.conf infra=n2\nx\n@end\n@template /etc/resolv.conf\nnameserver {dns1}\n'
    i=0
    while [ "$i" -lt 2000 ]; do i=$((i+1)); echo "# 긴 양식 시험용 줄 $i : 특수문자 \" ' \\ \$HOME & < > | ; 끝"; done
    echo '@end'
} > "$WORK/t8.conf"
SHELLS=bash
for s in tcsh csh; do
    if command -v "$s" >/dev/null 2>&1; then SHELLS="$SHELLS $s"; else echo "  참고  $s 이(가) 없어 이 셸로는 전송을 시험하지 않았습니다"; fi
done
for s in $SHELLS; do
    make_fixture "$WORK/t8_$s" 8
    out="$(run_t "$s" "$WORK/t8.conf" n3 "$WORK/t8_$s" -site MR)"; rc=$?
    { echo "nameserver $D1n3"; sed -n '/^# 긴 양식/p' "$WORK/t8.conf"; } > "$WORK/t8_want"
    if [ "$rc" = "0" ] && cmp -s "$WORK/t8_want" "$WORK/t8_$s/etc/resolv.conf" && ! ls "$WORK"/node_apply.sh* >/dev/null 2>&1 &&
       printf '%s\n' "$out" | grep -q '^  svr001 .* OK$' && printf '%s\n' "$out" | grep -q '/etc/resolv.conf (공통 양식)'; then
        ok "T-08 긴 양식($(wc -c < "$WORK/t8_want")바이트)이 로그인 셸 $s 로 그대로 적용되고, 요약에 양식 파일이 나옴"
    else
        ng "T-08 긴 양식 적용 오류 ($s, rc=$rc)" "$(printf '%s\n' "$out" | tail -15)"
    fi
done

# 초과 : t8big 은 모든 묶음이, t8one 은 나중에 만드는 MR 묶음만 넘는다. 먼저 만든 DSR-B 묶음도 실행하면 안 된다.
BIG="$(head -c 70000 /dev/urandom | base64 | tr -d '\n')"
{ cat "$CC"; printf '\n@template /etc/ntp.conf\n%s\n@end\n' "$BIG"; } > "$WORK/t8big.conf"
{ grep -v '^infra\.n3\.site\.MR\.mountpoint' "$CC"; echo "infra.n3.site.MR.mountpoint = /$BIG"
  printf '\n@template /etc/auto.appl\n/appl {storage}:{mountpoint}\n@end\n'; } > "$WORK/t8one.conf"
make_fixture "$WORK/t8_big" 8
b0="$(fsig "$WORK/t8_big")"
t08=1
for c in t8big t8one; do
    for opt in "" -dry-run; do
        # shellcheck disable=SC2086
        out="$(run_t bash "$WORK/$c.conf" n3 "$WORK/t8_big" $opt)"; rc=$?
        if [ "$rc" = "0" ] || [ -e "$WORK/fl_t8" ] || [ "$(fsig "$WORK/t8_big")" != "$b0" ] ||
           ! printf '%s\n' "$out" | grep -q '120KB.*한 대도 바꾸지 않고'; then
            t08=0; ng "T-08 $c $opt (rc=$rc)" "$(printf '%s\n' "$out" | cut -c1-200)"
        fi
    done
done
[ "$t08" = "1" ] && ok "T-08 모든 묶음 또는 한 묶음만 120KB 를 넘어도 gossh 호출 없이 중단 (적용, dry-run)"

###############################################################################
echo "[33] dry-run diff : 묶음마다 대표 1대만 보이고 비밀번호는 어디에도 나오지 않아야 한다"
###############################################################################

# 노드의 기존 파일에 넣어 둘 예전 비밀번호와, 이번에 적용할 비밀번호(원문, XML 형식)
leaks() { printf '%s\n' "$1" | grep -F -e 'OLDSECRET' -e "$PW" -e "$EXP_XML"; }
old_secrets()   # 기존 파일에 여러 형식의 예전 비밀번호를 넣는다
{
    local d="$1"
    printf 'BINDPW OLDSECRET1\n#bindpw OLDSECRET2\n' >> "$d/etc/openldap/ldap.conf"
    printf '  bindpw\tOLDSECRET3\nrootpwmodpw OLDSECRET4\n' >> "$d/etc/nslcd.conf"
    printf '<c user="u" SECRET="OLDSECRET5"\n  encoded_secret=\n"OLDSECRET6\nOLDSECRET7"/>\n' > "$d/etc/autofs_ldap_auth.conf"
    printf '/x -fstype=cifs,password=OLDSECRET8 ://s/x\n' >> "$d/etc/auto.appl"
    printf 'crypto pw OLDSECRET9\n' >> "$d/etc/ntp.conf"
    [ ! -f "$d/etc/sssd/sssd.conf" ] ||
        printf 'ldap_default_authtok = OLDSECRET10\n  OLDSECRET11\n;ldap_default_authtok=OLDSECRET12\n' >> "$d/etc/sssd/sssd.conf"
}
t33=1
for os in 7 8; do
    for c in "$CC" "$T6"; do
        d="$WORK/t33_$os"
        make_fixture "$d" "$os"; old_secrets "$d"
        s0="$(fsig "$d")"
        "$ENGINE" -config "$c" -infra sp -site MR -print-script > "$WORK/t33.sh" 2>/dev/null
        dry="$(ROOT="$d" DRYRUN=1 bash -x "$WORK/t33.sh" 2>/dev/null)"
        [ "$(fsig "$d")" = "$s0" ] || { t33=0; ng "dry-run 이 파일을 바꿈 (OS $os)"; }
        ROOT="$d" bash "$WORK/t33.sh" > "$WORK/t33.out" 2>&1
        rdry="$(ROOT="$d" DRYRUN=1 bash "$WORK/rb_latest.sh" 2>&1)"
        l="$(leaks "$dry
$(cat "$WORK/t33.out")
$rdry")"
        if [ -n "$l" ] || ! printf '%s\n' "$dry" | grep -q 'DIFF|.*bindpw \*\*\*\*' ||
           ! printf '%s\n' "$rdry" | grep -q 'DIFF|.*\*\*\*\*'; then
            t33=0; ng "비밀번호가 보이거나 diff 가 없음 (OS $os, $(basename "$c"))" "$l"
        fi
    done
done
[ "$t33" = "1" ] && ok "적용 dry-run, 적용, 롤백 dry-run 출력에 기존·새 비밀번호 0건 (기본 방식과 양식, OS 7, 8)"

printf 'svr001\tMR\nsvr003\tMR\nsvr002\tDSR-B\nsvr004\tDSR-B\n' > "$WORK/assets_d.txt"
{ cat "$T6"; printf 'infra.sp.site.DSR-B.storage = sp-dsrb\ninfra.sp.site.DSR-B.mountpoint = /appl_dsrb\n'; } > "$WORK/t33.conf"
make_fixture "$WORK/t33_e" 8; old_secrets "$WORK/t33_e"
s0="$(fsig "$WORK/t33_e")"
rm -f "$WORK/fl_t33"
out="$(FAKE_SHELL=bash FAKE_LOG="$WORK/fl_t33" "$ENGINE" -config "$WORK/t33.conf" -infra sp -assets "$WORK/assets_d.txt" \
    -gossh "$RUNGOSSH" -root "$WORK/t33_e" -remote-path "$WORK/node_apply.sh" -dry-run 2>&1)"; rc=$?
if [ "$rc" = "0" ] && [ -z "$(leaks "$out")" ] && [ "$(fsig "$WORK/t33_e")" = "$s0" ] &&
   [ "$(printf '%s\n' "$out" | grep -c '대표 노드')" = "2" ] &&
   printf '%s\n' "$out" | grep -q '^\[MR\].*대표 노드 svr001' && printf '%s\n' "$out" | grep -q '^\[DSR-B\].*대표 노드 svr002' &&
   [ "$(printf '%s\n' "$out" | grep -c '^    --- /etc/resolv.conf (현재)')" = "2" ] &&
   printf '%s\n' "$out" | grep -q '^    +/appl.*sp-dsrb:/appl_dsrb'; then
    ok "엔진 dry-run: 묶음(MR, DSR-B)마다 대표 1대의 양식 diff 만 표시, 비밀번호 0건, 변경 없음"
else
    ng "엔진 dry-run 표시 오류 (rc=$rc)" "$out"
fi

###############################################################################
echo "[34] T-05 {bindpw} 자리 : 가려지지 않는 자리는 노드 변경 없이 중단, 가려지는 자리와 샘플의 양식은 허용"
###############################################################################

t05 "{bindpw} 가 키 없는 줄에"        2 '{bindpw}' '@template /etc/nslcd.conf\nx {bindpw}\n@end\n'
t05 "{bindpw} 만 있는 줄"             2 '{bindpw}' '@template /etc/resolv.conf\n{bindpw}\n@end\n'
t05 "{binddn} 와 {bindpw}"           2 '{bindpw}' '@template /etc/nslcd.conf\n{binddn} {bindpw}\n@end\n'
t05 "{bindpw} 가 키보다 앞에"         2 '{bindpw}' '@template /etc/nslcd.conf\n{bindpw} bindpw\n@end\n'
t05 "키 이름에 붙은 {bindpw}"         2 '{bindpw}' '@template /etc/nslcd.conf\nbindpw{bindpw}\n@end\n'
t05 "비밀번호 키가 아닌 줄"           3 '{bindpw}' '@template /etc/sssd/sssd.conf\n[domain/x]\nldap_default_bind_dn = {bindpw}\n@end\n'
t05 "autofs_ldap_auth 따옴표 밖"      2 '따옴표'   '@template /etc/autofs_ldap_auth.conf\n<c secret={bindpw}/>\n@end\n'
t05 "autofs_ldap_auth 다른 속성"      2 '따옴표'   '@template /etc/autofs_ldap_auth.conf\n<c user="{bindpw}" secret="x"/>\n@end\n'
t05 "여러 개 중 하나가 밖에"          2 '{bindpw}' '@template /etc/nslcd.conf\n{bindpw} bindpw {bindpw}\n@end\n'

t05ok()   # t05ok <이름> <양식 내용(printf 형식)> : 설정을 읽고 스크립트까지 만들어져야 한다
{
    { cat "$CC"; printf "$2"; } > "$WORK/t5ok.conf"
    if "$ENGINE" -config "$WORK/t5ok.conf" -infra n3 -site MR -print-script >/dev/null 2>"$WORK/t5ok.err"; then
        ok "T-05 허용: $1"
    else
        ng "T-05 허용해야 하는 {bindpw} 자리가 거부됨: $1" "$(cat "$WORK/t5ok.err")"
    fi
}
t05ok "키 뒤의 {bindpw}"      '@template /etc/nslcd.conf\nbindpw {bindpw}\nrootpwmodpw {bindpw}\nbindpw {binddn} {bindpw}\n@end\n'
t05ok "sssd 의 authtok"       '@template /etc/sssd/sssd.conf\nldap_default_authtok = {bindpw}\n@end\n'
t05ok "autofs_ldap_auth 따옴표 안" '@template /etc/autofs_ldap_auth.conf\n<c user="{binddn}" secret="{bindpw}"/>\n@end\n'
t05ok "주석 안의 {bindpw}"    '@template /etc/resolv.conf\n# {bindpw}\nnameserver {dns1}\n@end\n'

# 샘플의 양식 예를 모두 켜도(맨 앞 '# ' 제거) 설정을 읽고 노드 스크립트까지 만들어진다.
for s in conf/ldap_config.conf.sample ../ldap_check/ldap_config.conf.sample; do
    awk '/^# @template/{on=1} on{sub(/^# ?/,"")} /^@end/{on=0} {print}' "$s" > "$WORK/sample_on.conf"
    if [ "$(grep -c '^@template' "$WORK/sample_on.conf")" -ge 9 ] &&
       "$ENGINE" -config "$WORK/sample_on.conf" -infra zxcv -site a1 -print-script >/dev/null 2>"$WORK/sample_on.err"; then
        ok "T-05 샘플($(basename "$(dirname "$s")"))의 양식 예를 모두 켜도 읽힘"
    else
        ng "T-05 샘플의 양식 예가 거부됨 ($s)" "$(cat "$WORK/sample_on.err")"
    fi
done

###############################################################################
echo "[35] V-01~V-08 VIP 대역 : 노드 IP 로 대역을 고르고, IP 를 모르면 바꾸지 않는다 (가짜 gossh)"
###############################################################################

VC="$WORK/vip.conf"
{ cat "$CC"; cat <<'VCEOF'

# nv : VIP 대역 2개. 기본 DNS/NTP 2개, vip1 은 3개, vip2 는 1개
infra.nv.dns    = 10.70.1.1, 10.70.1.2
infra.nv.ntp    = 10.70.2.1, 10.70.2.2
infra.nv.uri1   = ldap://10.70.0.1/
infra.nv.uri2   = ldap://10.70.0.2/
infra.nv.uri3   = NONE
infra.nv.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.nv.bindpw = CHANGE_ME_nv
infra.nv.site.MR.storage       = nv-mr
infra.nv.site.MR.mountpoint    = /appl_mr
infra.nv.site.DSR-B.storage    = nv-dsrb
infra.nv.site.DSR-B.mountpoint = /appl_dsrb
infra.nv.vip.vip1.net = 10.1.10.0/24
infra.nv.vip.vip1.dns = 10.71.1.1, 10.71.1.2, 10.71.1.3
infra.nv.vip.vip1.ntp = 10.71.2.1, 10.71.2.2, 10.71.2.3
infra.nv.vip.vip2.net = 10.1.20.0/24
infra.nv.vip.vip2.dns = 10.72.1.1
infra.nv.vip.vip2.ntp = 10.72.2.1
VCEOF
} > "$VC"

# 가짜 gossh : 호출 종류(probe/apply)와 접속 옵션, 호스트를 FAKE_LOG 에 한 줄로 남긴다.
#   probe : FAKE_IPS(호스트 IP 줄)에 있는 호스트만 SSH_CONNECTION 처럼 응답하고, 앞에 로그인 안내 줄을 섞는다
#   apply : 엔진이 보낸 명령을 풀어 호스트별 fixture($FAKE_BASE/호스트)에 실행한다 (ROOT 가 없는 명령은 실행하지 않는다)
VIPGOSSH="$WORK/vipgossh"
cat > "$VIPGOSSH" <<'GOSSHEOF'
#!/bin/bash
hf=""; args=("$@"); n=$((${#args[@]}-1)); cmdline="${args[$n]}"; opts=""
i=0; while [ $i -lt $n ]; do
    case "${args[$i]}" in -w) hf="${args[$((i+1))]}"; i=$((i+1)) ;; -u|-p|-i|-P|-c|-t) opts="$opts ${args[$i]} ${args[$((i+1))]}"; i=$((i+1)) ;; esac
    i=$((i+1))
done
inner="$(printf '%s' "$cmdline" | sed -e 's/^echo //' -e 's/ | tr -d .*$//' | tr -d ' ' | base64 -d)"
case "$inner" in *IPPROBE*) kind=probe ;; *) kind=apply ;; esac
echo "$kind$opts | $(tr '\n' ' ' < "$hf")" >> "$FAKE_LOG"
until mkdir "$FAKE_LOG.lock" 2>/dev/null; do sleep 0.1; done
while read -r h; do
    if [ "$kind" = probe ]; then
        echo "$h: Welcome to node $h"
        ip="$(awk -v h="$h" '$1==h{print $2}' "$FAKE_IPS")"
        [ -n "$ip" ] && echo "$h: IPPROBE|10.9.9.9 51000 $ip 22"
    else
        case "$inner" in
            # 묶음마다 gossh 가 동시에 돌므로 원격 파일(node_apply.sh, .check)도 실제 노드처럼 호스트마다 따로 둔다
            *"ROOT="*) m="$(printf '%s' "$inner" | sed -e "s#ROOT=[^ ]*#ROOT=$FAKE_BASE/$h#" -e "s#node_apply\.sh#node_apply.sh.$h#g")"; bash -c "$m" 2>&1 </dev/null | sed "s/^/$h: /" ;;
            *) echo "$h: APPLY|FAIL|ROOT 없는 명령은 시험에서 실행하지 않습니다" ;;
        esac
    fi
done < "$hf"
rmdir "$FAKE_LOG.lock"
GOSSHEOF
chmod +x "$VIPGOSSH"

VB="$WORK/vb"
printf 'svr001\tMR\nsvr002\tMR\nsvr003\tDSR-B\nsvr004\tMR\nsvr005\tDSR-B\nh1\tMR\nh2\tMR\nh3\tMR\nh4\tMR\nh5\tMR\nh6\tMR\nh7\tMR\n' > "$WORK/assets_v.txt"
: > "$WORK/v_ips.txt"
vfix() { local h; for h in "$@"; do make_fixture "$VB/$h" 8; done; }
# vrun <로그> <설정> <인프라> <host-file 또는 -> [추가 옵션...] : 출력은 표준출력, 호출 기록은 $WORK/fl_<로그>
vrun()
{
    local tag="$1" conf="$2" infra="$3" hf="$4"; shift 4
    local hfopt=()
    [ "$hf" = "-" ] || hfopt=(-host-file "$hf")
    rm -f "$WORK/fl_$tag"
    FAKE_LOG="$WORK/fl_$tag" FAKE_IPS="$WORK/v_ips.txt" FAKE_BASE="$VB" "$ENGINE" -config "$conf" -infra "$infra" \
        -assets "$WORK/assets_v.txt" "${hfopt[@]}" -gossh "$VIPGOSSH" -u admin -P 2200 -i /nonexistent/key \
        -root "$VB/root" -remote-path "$WORK/node_apply.sh" "$@" 2>&1
}
dnsof() { awk '$1=="nameserver"{print $2}' "$1/etc/resolv.conf" | tr '\n' ' ' | sed 's/ $//'; }
ntpof() { awk '$1=="server"||$1=="pool"{print $2}' "$1/etc/chrony.conf" | tr '\n' ' ' | sed 's/ $//'; }
nodeline() { printf '%s\n' "$1" | grep "^NODE|$2|"; }
D_DEF="10.70.1.1 10.70.1.2"; N_DEF="10.70.2.1 10.70.2.2"
D_V1="10.71.1.1 10.71.1.2 10.71.1.3"; N_V1="10.71.2.1 10.71.2.2 10.71.2.3"
D_V2="10.72.1.1"; N_V2="10.72.2.1"

# V-01 : 일반 / vip1 / vip2 노드를 한 번에 적용 (IP 는 -host-file 의 두 번째 열)
rm -rf "$VB"; vfix svr001 svr002 svr003
printf 'svr001 10.0.0.5\nsvr002\t10.1.10.5\nsvr003 10.1.20.9\n' > "$WORK/v01_hosts.txt"
printf 'svr001 10.9.0.1\nsvr002 10.9.0.2\nsvr003 10.9.0.3\n' > "$WORK/v_ips.txt"   # 접속 IP 는 다르지만 파일의 IP 가 먼저
out="$(vrun v01 "$VC" nv "$WORK/v01_hosts.txt")"; rc=$?
v01=1
[ "$rc" = "0" ] && ! grep -q '^probe' "$WORK/fl_v01" || v01=0
[ "$(dnsof "$VB/svr001")" = "$D_DEF" ] && [ "$(ntpof "$VB/svr001")" = "$N_DEF" ] || v01=0
[ "$(dnsof "$VB/svr002")" = "$D_V1" ] && [ "$(ntpof "$VB/svr002")" = "$N_V1" ] || v01=0
[ "$(dnsof "$VB/svr003")" = "$D_V2" ] && [ "$(ntpof "$VB/svr003")" = "$N_V2" ] || v01=0
[ "$(nodeline "$out" svr001)" = "NODE|svr001|site=MR|site_src=asset|ip=10.0.0.5|ip_src=file|vip=default" ] &&
[ "$(nodeline "$out" svr002)" = "NODE|svr002|site=MR|site_src=asset|ip=10.1.10.5|ip_src=file|vip=vip1" ] &&
[ "$(nodeline "$out" svr003)" = "NODE|svr003|site=DSR-B|site_src=asset|ip=10.1.20.9|ip_src=file|vip=vip2" ] || v01=0
for g in '\[MR\] 1대' '\[MR/vip1\] 1대' '\[DSR-B/vip2\] 1대'; do printf '%s\n' "$out" | grep -q "^$g → gossh" || v01=0; done
printf '%s\n' "$out" | grep -q '^OK  *3대' || v01=0
if [ "$v01" = "1" ]; then
    ok "V-01 일반/vip1/vip2 노드가 각각 기본/vip1/vip2 의 DNS·NTP(2/3/1개)로 적용되고 묶음이 (사이트, 대역)으로 나뉨"
else
    ng "V-01 VIP 대역별 적용 오류 (rc=$rc)" "$out
$(dnsof "$VB/svr001") | $(dnsof "$VB/svr002") | $(dnsof "$VB/svr003")"
fi
# 적용 결과는 ldap_check.sh 로도 정상이고(auto.appl 원복 뒤), DNS 와 NTP 가 서로 다른 묶음이면 비정상이다.
for h in svr001 svr002 svr003; do activate "$VB/$h"; done
ck="$(for h in svr001 svr002 svr003; do LDAP_CONFIG="$VC" ROOT="$VB/$h" bash "$CHECK" 2>&1; done)"
if [ "$ck" = "$(printf 'INFO\tLDAP\tnv\tMR\nINFO\tLDAP\tnv\tMR\nINFO\tLDAP\tnv\tDSR-B')" ]; then
    ok "V-01 ldap_check.sh 가 기본/vip1/vip2 노드를 모두 같은 인프라(nv)로 정상 판정"
else
    ng "V-01 ldap_check.sh 가 VIP 노드를 정상으로 보지 않음" "$ck"
fi
cp -a "$VB/svr002" "$VB/mix1"; cp -a "$VB/svr002" "$VB/mix2"
sed -i '/^server /d; /^pool /d' "$VB/mix1/etc/chrony.conf"; printf 'server %s iburst\nserver %s iburst\n' 10.70.2.1 10.70.2.2 >> "$VB/mix1/etc/chrony.conf"   # DNS 는 vip1, NTP 는 기본값
sed -i '/^server /d; /^pool /d' "$VB/mix2/etc/chrony.conf"; printf 'server %s iburst\n' 10.72.2.1 >> "$VB/mix2/etc/chrony.conf"                                 # DNS 는 vip1, NTP 는 vip2
ck1="$(LDAP_CONFIG="$VC" ROOT="$VB/mix1" bash "$CHECK" 2>&1)"; ck2="$(LDAP_CONFIG="$VC" ROOT="$VB/mix2" bash "$CHECK" 2>&1)"
if [ "$ck1" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ] && [ "$ck2" = "$ck1" ]; then
    ok "V-01 DNS 와 NTP 가 서로 다른 묶음(기본+vip1, vip1+vip2)이면 ldap_check.sh 가 FAIL"
else
    ng "V-01 DNS/NTP 가 다른 묶음인데 정상으로 봄" "$ck1 / $ck2"
fi

# V-02 : 대역의 첫 주소·마지막 주소·바로 밖 (-dry-run 은 파일을 바꾸지 않는다)
rm -rf "$VB"; vfix h1 h2 h3 h4 h5 h6 h7
printf 'h1 10.1.10.0\nh2 10.1.10.255\nh3 10.1.9.255\nh4 10.1.11.0\nh5 10.1.20.0\nh6 10.1.20.255\nh7 10.1.21.0\n' > "$WORK/v02_hosts.txt"
out="$(vrun v02 "$VC" nv "$WORK/v02_hosts.txt" -dry-run)"; rc=$?
got="$(printf '%s\n' "$out" | grep '^NODE|' | sed 's/^NODE|\([^|]*\)|.*|vip=/\1=/' | tr '\n' ' ')"
if [ "$rc" = "0" ] && [ "$got" = "h1=vip1 h2=vip1 h3=default h4=default h5=vip2 h6=vip2 h7=default " ]; then
    ok "V-02 대역의 첫/마지막 주소는 그 대역, 바로 밖은 기본값 (CIDR 범위대로)"
else
    ng "V-02 CIDR 범위 판단 오류 (rc=$rc)" "$got"
fi

# V-03 (엔진) : 새 IP(-host-file)가 접속 IP 와 달라도 새 IP 로 판단하고, 그 노드는 접속해 확인하지 않는다
rm -rf "$VB"; vfix svr002 svr003
printf 'svr002 10.0.0.5\nsvr003 10.1.20.9\n' > "$WORK/v_ips.txt"                # 현재 접속 IP: 002 는 일반, 003 은 vip2
printf 'svr002 10.1.10.5\nsvr003 10.0.0.9\n' > "$WORK/v03_hosts.txt"            # 새 IP : 002 는 vip1, 003 은 일반
out="$(vrun v03 "$VC" nv "$WORK/v03_hosts.txt")"; rc=$?
if [ "$rc" = "0" ] && ! grep -q '^probe' "$WORK/fl_v03" &&
   [ "$(dnsof "$VB/svr002")" = "$D_V1" ] && [ "$(dnsof "$VB/svr003")" = "$D_DEF" ] &&
   [ "$(ntpof "$VB/svr002")" = "$N_V1" ] && [ "$(ntpof "$VB/svr003")" = "$N_DEF" ]; then
    ok "V-03 엔진: 기존 IP 와 새 IP 의 대역이 달라도(일반→vip1, vip2→일반) 새 IP 로 판단"
else
    ng "V-03 새 IP 우선 판단 오류 (rc=$rc)" "$out"
fi

# V-04 (가짜 gossh) : 단독 실행. IP 가 없는 노드만 접속에 쓰인 IP 로 판단하고, 접속 옵션은 적용 때와 같다. 실제 SSH/NIC/csh 는 test_vip_ssh.sh
rm -rf "$VB"; vfix svr001 svr002 svr003 svr004
printf 'svr001 10.0.0.5\nsvr002 10.1.10.77\nsvr003 10.1.20.1\nsvr004 10.1.10.1\n' > "$WORK/v_ips.txt"
printf 'svr001\nsvr002\nsvr003\nsvr004 10.1.20.200\n' > "$WORK/v04_hosts.txt"    # svr004 는 새 IP 가 있어 접속하지 않는다
out="$(vrun v04 "$VC" nv "$WORK/v04_hosts.txt")"; rc=$?
v04=1
[ "$rc" = "0" ] || v04=0
[ "$(grep -c '^probe' "$WORK/fl_v04")" = "1" ] && grep '^probe' "$WORK/fl_v04" | grep -q '^probe -u admin -i /nonexistent/key -P 2200 | svr001 svr002 svr003 $' || v04=0
grep '^apply' "$WORK/fl_v04" | grep -q -- '-u admin -i /nonexistent/key -P 2200' || v04=0
[ "$(nodeline "$out" svr001)" = "NODE|svr001|site=MR|site_src=asset|ip=10.0.0.5|ip_src=probe|vip=default" ] &&
[ "$(nodeline "$out" svr002)" = "NODE|svr002|site=MR|site_src=asset|ip=10.1.10.77|ip_src=probe|vip=vip1" ] &&
[ "$(nodeline "$out" svr003)" = "NODE|svr003|site=DSR-B|site_src=asset|ip=10.1.20.1|ip_src=probe|vip=vip2" ] &&
[ "$(nodeline "$out" svr004)" = "NODE|svr004|site=MR|site_src=asset|ip=10.1.20.200|ip_src=file|vip=vip2" ] || v04=0
[ "$(dnsof "$VB/svr001")" = "$D_DEF" ] && [ "$(dnsof "$VB/svr002")" = "$D_V1" ] && [ "$(dnsof "$VB/svr003")" = "$D_V2" ] && [ "$(dnsof "$VB/svr004")" = "$D_V2" ] || v04=0
if [ "$v04" = "1" ]; then
    ok "V-04 IP 없는 노드만 접속해 확인(로그인 안내 줄이 섞여도 됨), 같은 접속 옵션, 확인한 IP 로 대역 선택"
else
    ng "V-04 IP 확인 후 대역 선택 오류 (rc=$rc)" "$out
$(cat "$WORK/fl_v04")"
fi

# V-05 : IP 를 확인하지 못한 노드는 바꾸지 않고 FAIL (기본값으로 대신 적용하지 않음). 다른 노드는 진행하고 종료 코드는 0 이 아님
rm -rf "$VB"; vfix svr001 svr004 svr005
printf 'svr001 10.1.10.5\nsvr005 fe80::1\n' > "$WORK/v_ips.txt"       # svr004 는 응답 없음, svr005 는 IPv6
s4="$(fsig "$VB/svr004")"; s5="$(fsig "$VB/svr005")"
printf 'svr001\nsvr004\nsvr005\n' > "$WORK/v05_hosts.txt"
out="$(vrun v05 "$VC" nv "$WORK/v05_hosts.txt")"; rc=$?
if [ "$rc" = "2" ] && [ "$(dnsof "$VB/svr001")" = "$D_V1" ] && [ "$(fsig "$VB/svr004")" = "$s4" ] && [ "$(fsig "$VB/svr005")" = "$s5" ] &&
   [ "$(grep -c '^apply' "$WORK/fl_v05")" = "1" ] && ! grep '^apply' "$WORK/fl_v05" | grep -q 'svr00[45]' &&
   printf '%s\n' "$out" | grep -q '^  svr004  *FAIL$' && printf '%s\n' "$out" | grep -q '^  svr005  *FAIL$' &&
   printf '%s\n' "$out" | grep -q '^FAIL  *2대' && printf '%s\n' "$out" | grep -q '^OK  *1대' &&
   [ "$(nodeline "$out" svr004)" = "NODE|svr004|site=MR|site_src=asset|ip=-|ip_src=none|vip=none" ]; then
    ok "V-05 IP 를 확인하지 못한 노드(응답 없음, IPv6)는 변경 없이 FAIL, 나머지는 적용, 종료 코드 2"
else
    ng "V-05 IP 를 확인하지 못한 노드 처리 오류 (rc=$rc)" "$out"
fi
# 모든 노드가 확인에 실패하면 적용 호출이 없고 FAIL 로 끝난다.
out="$(vrun v05b "$VC" nv "$WORK/v05_hosts.txt" -dry-run -host svr004)"; rc=$?
if [ "$rc" = "2" ] && ! grep -q '^apply' "$WORK/fl_v05b" && printf '%s\n' "$out" | grep -q '^FAIL  *1대'; then
    ok "V-05 확인에 모두 실패하면 gossh 적용 호출 없이 FAIL"
else
    ng "V-05 모두 실패한 경우 오류 (rc=$rc)" "$out"
fi

# V-06 : 설정 오류는 이유를 모두 표시하고 gossh 호출 없이 중단
v06=1
chk06()   # chk06 <이름> <추가 설정 내용> <오류에 있어야 할 글자...>
{
    local name="$1" extra="$2" w out rc; shift 2
    { cat "$VC"; printf '%s\n' "$extra"; } > "$WORK/v06.conf"
    out="$(vrun v06 "$WORK/v06.conf" nv "$WORK/v01_hosts.txt")"; rc=$?
    if [ "$rc" = "0" ] || [ -e "$WORK/fl_v06" ]; then v06=0; ng "V-06 $name: 중단하지 않음 (rc=$rc)" "$out"; return; fi
    for w in "$@"; do
        printf '%s\n' "$out" | grep -qF -- "$w" || { v06=0; ng "V-06 $name: 오류에 '$w' 가 없음" "$out"; }
    done
}
chk06 "대역 겹침"   'infra.nv.vip.vip3.net = 10.1.10.128/25
infra.nv.vip.vip3.dns = 1.1.1.1
infra.nv.vip.vip3.ntp = 2.2.2.2' 'infra.nv.vip.vip1.net' 'vip3.net 이 겹칩니다'
chk06 "잘못된 CIDR"  'infra.nv.vip.vip3.net = 10.1.30.0/33
infra.nv.vip.vip3.dns = 1.1.1.1
infra.nv.vip.vip3.ntp = 2.2.2.2' 'vip3.net' 'CIDR'
chk06 "호스트 비트"  'infra.nv.vip.vip3.net = 10.1.30.5/24
infra.nv.vip.vip3.dns = 1.1.1.1
infra.nv.vip.vip3.ntp = 2.2.2.2' '호스트 비트' '10.1.30.0/24'
chk06 "DNS 4개"      'infra.nv.vip.vip3.net = 10.1.30.0/24
infra.nv.vip.vip3.dns = 1.1.1.1, 1.1.1.2, 1.1.1.3, 1.1.1.4
infra.nv.vip.vip3.ntp = 2.2.2.2' 'vip3.dns' '4개'
chk06 "NTP 없음"     'infra.nv.vip.vip3.net = 10.1.30.0/24
infra.nv.vip.vip3.dns = 1.1.1.1' 'vip3.ntp'
chk06 "모르는 키(오타)" 'infra.nv.vip.vip3.net = 10.1.30.0/24
infra.nv.vip.vip3.dns = 1.1.1.1
infra.nv.vip.vip3.ntp = 2.2.2.2
infra.nv.vip.vip3.dsn = 3.3.3.3' 'vip3.dsn' '알 수 없는'
chk06 "여러 오류를 한꺼번에" 'infra.nv.vip.a.net = 10.1.40.5/24
infra.nv.vip.a.dns = 1,2,3,4
infra.nv.vip.b.net = nope
infra.nv.vip.b.dns = 1' 'vip.a.net' 'vip.a.dns' 'vip.a.ntp' 'vip.b.net' 'vip.b.ntp'
[ "$v06" = "1" ] && ok "V-06 대역 겹침, 잘못된 CIDR, 호스트 비트, DNS 4개, NTP 없음, 오타, 여러 오류를 이유와 함께 한꺼번에 알리고 gossh 호출 없이 중단"
# -host-file 의 형식 오류도 줄 번호와 함께 중단
v06=1
for bad in 'svr001 10.1.10.999' 'svr001 vip1' 'svr001 10.1.10.5 extra' 'svr001 10.1.10.5\nsvr002\nsvr001 10.1.10.6'; do
    printf "$bad\n" > "$WORK/v06_hosts.txt"
    out="$(vrun v06h "$VC" nv "$WORK/v06_hosts.txt")"; rc=$?
    if [ "$rc" = "0" ] || [ -e "$WORK/fl_v06h" ] || ! printf '%s\n' "$out" | grep -q "v06_hosts.txt:[0-9]*: "; then
        v06=0; ng "V-06 -host-file 오류 ($bad)" "$out"
    fi
done
[ "$v06" = "1" ] && ok "V-06 -host-file 의 잘못된 IP, 열 3개, 같은 호스트의 다른 IP 는 줄 번호와 함께 중단 (접속 없음)"

# V-07 (엔진) : 새 IP 가 적힌 파일(targets.txt)로 다시 적용하고, 롤백과 백업 조회는 IP 확인 없이 같은 파일을 쓴다
: > "$WORK/v_ips.txt"
rm -rf "$VB"; vfix svr002 svr003
printf 'svr002 10.1.10.5\nsvr003 10.1.20.9\n' > "$WORK/v07_hosts.txt"
out="$(vrun v07a "$VC" nv "$WORK/v07_hosts.txt")"; rca=$?
out2="$(vrun v07b "$VC" nv "$WORK/v07_hosts.txt")"; rcb=$?
rb="$(vrun v07c "$VC" nv "$WORK/v07_hosts.txt" -rollback -dry-run)"; rcc=$?
lb="$(vrun v07d "$VC" nv "$WORK/v07_hosts.txt" -list-backups)"; rcd=$?
if [ "$rca" = "0" ] && [ "$rcb" = "0" ] && [ "$rcc" = "0" ] && [ "$rcd" = "0" ] &&
   printf '%s\n' "$out2" | grep -q '^NOCHANGE  *2대' &&
   [ "$(dnsof "$VB/svr002")" = "$D_V1" ] && [ "$(dnsof "$VB/svr003")" = "$D_V2" ] &&
   ! grep -q '^probe' "$WORK/fl_v07a" "$WORK/fl_v07b" "$WORK/fl_v07c" "$WORK/fl_v07d" &&
   [ -s "$WORK/fl_v07c" ] && [ -s "$WORK/fl_v07d" ] && ! printf '%s\n%s\n' "$rb" "$lb" | grep -q '^NODE|'; then
    ok "V-07 엔진: 새 IP 파일로 재적용은 NOCHANGE, 롤백과 -list-backups 는 같은 파일을 읽되 IP 확인과 NODE 출력 없음"
else
    ng "V-07 새 IP 파일 재사용 오류 ($rca $rcb $rcc $rcd)" "$out
$out2
$rb
$lb"
fi
# 롤백은 IP 없는 파일에서도 접속 확인을 하지 않는다
printf 'svr002\nsvr003\n' > "$WORK/v07_plain.txt"
FAKE_LOG="$WORK/fl_v07e" FAKE_IPS="$WORK/v_ips.txt" FAKE_BASE="$VB" "$ENGINE" -rollback -dry-run -assets "$WORK/assets_v.txt" -host-file "$WORK/v07_plain.txt" \
    -gossh "$VIPGOSSH" -root "$VB/root" -remote-path "$WORK/node_apply.sh" >/dev/null 2>&1
if ! grep -q '^probe' "$WORK/fl_v07e" && grep -q '^apply' "$WORK/fl_v07e"; then
    ok "V-07 롤백은 IP 없는 파일이어도 IP 확인(probe) 없이 실행"
else
    ng "V-07 롤백이 IP 확인을 함" "$(cat "$WORK/fl_v07e" 2>&1)"
fi

# V-08 : VIP 설정이 없는 인프라는 IP 확인 없이 기본 DNS/NTP, 출력은 예전과 같고 -show-nodes 를 줄 때만 NODE 줄
rm -rf "$VB"; vfix svr001 svr002 svr003
printf 'svr001\nsvr002 10.1.10.5\n' > "$WORK/v08_hosts.txt"
printf 'svr001 10.9.0.1\n' > "$WORK/v_ips.txt"
out="$(vrun v08a "$CC" n3 "$WORK/v08_hosts.txt")"; rca=$?
out2="$(vrun v08b "$CC" n3 "$WORK/v08_hosts.txt" -show-nodes -dry-run)"; rcb=$?
if [ "$rca" = "0" ] && [ "$rcb" = "0" ] && ! grep -q '^probe' "$WORK/fl_v08a" "$WORK/fl_v08b" &&
   ! printf '%s\n' "$out" | grep -q '^NODE|' && printf '%s\n' "$out" | grep -q '^\[MR\] 2대 → gossh 전송' &&
   [ "$(nodeline "$out2" svr001)" = "NODE|svr001|site=MR|site_src=asset|ip=-|ip_src=none|vip=default" ] &&
   [ "$(nodeline "$out2" svr002)" = "NODE|svr002|site=MR|site_src=asset|ip=10.1.10.5|ip_src=file|vip=default" ]; then
    ok "V-08 VIP 가 없는 인프라는 IP 확인 없이 기본값, NODE 줄은 -show-nodes 일 때만, 묶음 표시는 사이트 그대로"
else
    ng "V-08 VIP 없는 인프라 처리 오류 ($rca $rcb)" "$out
$out2"
fi
# -print-script : VIP 인프라는 기본값 스크립트를 찍고 stderr 에 알린다
"$ENGINE" -config "$VC" -infra nv -site MR -print-script > "$WORK/v_ps.sh" 2> "$WORK/v_ps.err"; rc=$?
if [ "$rc" = "0" ] && grep -q "^DNS_LIST='10.70.1.1$" "$WORK/v_ps.sh" && grep -q 'VIP 대역이 있습니다' "$WORK/v_ps.err" &&
   ! "$ENGINE" -config "$CC" -infra n3 -site MR -print-script 2>&1 >/dev/null | grep -q 'VIP'; then
    ok "-print-script : VIP 인프라는 기본 DNS/NTP 스크립트 + 안내(stderr), VIP 없는 인프라는 안내 없음"
else
    ng "-print-script 의 VIP 처리 오류 (rc=$rc)" "$(cat "$WORK/v_ps.err")"
fi

###############################################################################
echo "[36] 옵션 조합 : 같이 쓸 수 없는 옵션은 노드에 접속하기 전에 막는다"
###############################################################################

t36=1
for c in "-appl-mode etc" "-restart" "-restart -appl-mode legacy" "-restart -appl-mode move" "-restart -appl-mode inplace -no-restart" \
         "-rollback -appl-mode inplace" "-rollback -restart" "-rollback -check" \
         "-appl-file etc" "-applied-no-restart" "-check-script $CHECK" \
         "-check -appl-file etc" "-check -check-script $CHECK" "-check -check-script $CHECK -appl-file bak" \
         "-check -check-script $CHECK -appl-file root -applied-no-restart" "-check -check-script $CHECK -appl-file etc -dry-run" \
         "-check -check-script $CHECK -appl-file etc -restart" "-check -check-script $CHECK -appl-file etc -appl-mode move" \
         "-check -check-script $CHECK -appl-file etc -print-script -site MR" "-check -check-script /nonexistent -appl-file etc"; do
    # shellcheck disable=SC2086
    out="$(vrun t36 "$CC" n3 - -site MR $c)"; rc=$?
    if [ "$rc" = "0" ] || [ -e "$WORK/fl_t36" ] || ! printf '%s\n' "$out" | grep -q '^오류: '; then
        t36=0; ng "막지 않은 옵션 조합: $c (rc=$rc)" "$out"
    fi
done
echo '# old' > "$WORK/old_check.sh"
out="$(vrun t36 "$CC" n3 - -site MR -check -check-script "$WORK/old_check.sh" -appl-file etc)"
[ ! -e "$WORK/fl_t36" ] && printf '%s\n' "$out" | grep -q '예전 ldap_check.sh' || { t36=0; ng "예전 ldap_check.sh 를 거르지 못함" "$out"; }
[ "$t36" = "1" ] && ok "잘못된 옵션 조합 20개와 예전 ldap_check.sh 를 gossh 호출 없이 거부"

###############################################################################
echo "[37] A-01, A-02, R-01 auto.appl 처리 방식과 파일 위치"
###############################################################################

# 방식별 스크립트. n3/MR 은 새 값, n3/DSR-B 는 또 다른 새 값으로 쓴다.
for m in inplace move; do
    "$ENGINE" -config "$CC" -infra n3 -site MR -appl-mode $m -print-script > "$WORK/n3_$m.sh"
    "$ENGINE" -config "$CC" -infra n3 -site DSR-B -appl-mode $m -print-script > "$WORK/n3b_$m.sh"
done
"$ENGINE" -config "$CC" -infra n3 -site MR -appl-mode inplace -restart -print-script > "$WORK/n3_restart.sh"
"$ENGINE" -config "$CC" -infra n3 -site MR -print-script > "$WORK/n3_legacy.sh"
"$ENGINE" -config "$CC" -infra n3 -site DSR-B -print-script > "$WORK/n3b_legacy.sh"
"$ENGINE" -config "$CC" -infra n3 -site MR -appl-mode legacy -print-script > "$WORK/n3_legacy2.sh"
node() { ROOT="$1" bash "$2" 2>&1; }              # node <fixture> <스크립트>
nodedry() { ROOT="$1" DRYRUN=1 bash "$2" 2>&1; }
fresh() { make_fixture "$1" 8; rm -rf "$1.orig"; cp -a "$1" "$1.orig"; }
has_line() { printf '%s\n' "$1" | grep -qxF -- "$2"; }
NEWA="$(printf '/appl\t-ro,hard,tcp,vers=3\tn3-mr:/appl_mr\n/wappl\t-rw,hard,tcp,vers=3\tn3-mr:/wappl_mr')"
NEWB="$(printf '/appl\t-ro,hard,tcp,vers=3\tn3-dsrb:/appl_dsrb')"
OLDA="$(printf '/appl\t-rw,soft,intr\toldstore:/applX')"

d="$WORK/a01_r"; fresh "$d"; chmod 640 "$d/etc/auto.appl"
out="$(node "$d" "$WORK/n3_restart.sh")"; rc=$?
out2="$(node "$d" "$WORK/n3_restart.sh")"
if [ "$rc" = "0" ] && [ "$(cat "$d/etc/auto.appl")" = "$NEWA" ] && [ "$(stat -c %a "$d/etc/auto.appl")" = "640" ] &&
   [ ! -e "$d/root" ] && [ ! -e "$d/etc/auto.appl.bak" ] &&
   [ "$(printf '%s\n' "$out" | sed -n 's/^APPLY|SKIP-RESTART|\([a-z]*\) (ROOT=.*/\1/p' | tr '\n' ' ')" = "autofs sssd chronyd " ] &&
   printf '%s\n' "$out2" | grep -q '^RESULT|.*|NOCHANGE|' && [ "$(printf '%s\n' "$out2" | grep -c 'SKIP-RESTART.*ROOT=')" = "3" ]; then
    ok "A-01 재시작 Y: /etc/auto.appl 에 바로 적용(권한 유지), 대기 파일 없음, 바뀐 파일이 없어도 재시작 대상은 같음(ROOT 라 실제 재시작은 안 함)"
else
    ng "A-01 재시작 Y 오류 (rc=$rc)" "$out
$out2"
fi

d="$WORK/a01_m"; fresh "$d"
b0="$(fsig "$d")"
dry="$(nodedry "$d" "$WORK/n3_move.sh")"
b1="$(fsig "$d")"
out="$(node "$d" "$WORK/n3_move.sh")"; rc=$?
if [ "$b0" = "$b1" ] && printf '%s\n' "$dry" | grep -q 'WOULD-CHANGE|/etc/auto.appl .*이동' &&
   [ "$rc" = "0" ] && [ ! -e "$d/etc/auto.appl" ] && [ "$(cat "$d/root/auto.appl")" = "$NEWA" ] &&
   [ "$(cat "$d"/etc/auto.appl.bak.*)" = "$OLDA" ] && [ ! -e "$d/etc/auto.appl.bak" ] && [ ! -e "$d/root/auto_appl_restore.sh" ] &&
   [ "$(stat -c %a "$d/root/mv_appl.sh")" = "700" ] && bash -n "$d/root/mv_appl.sh" &&
   ! printf '%s\n' "$out" | grep -Eq 'RESTART\|' &&
   grep -qx "APPL_SHA256='$(sha256sum < "$d/root/auto.appl" | cut -d' ' -f1)'" "$d/root/mv_appl.sh" &&
   [ "$(ls "$d/root" | tr '\n' ' ')" = "auto.appl mv_appl.sh " ]; then
    ok "A-01 이동 Y: 새 설정은 /root/auto.appl, 기존은 .bak.<시점>, /etc/auto.appl 없음, mv_appl.sh(700)에 SHA-256 기록, 재시작 없음 (dry-run 은 변경 없음)"
else
    ng "A-01 이동 Y 오류 (rc=$rc)" "$out"
fi
out="$(MADE=1 bash "$d/root/mv_appl.sh" 2>&1)"; rc=$?
if [ "$rc" = "1" ] && printf '%s\n' "$out" | grep -q '테스트(ROOT=' && [ -e "$d/root/mv_appl.sh" ]; then
    ok "ROOT 로 만든 mv_appl.sh 는 실행해도 실제 장비를 건드리지 않고 멈춤"
else
    ng "ROOT 로 만든 mv_appl.sh 가 실행됨 (rc=$rc)" "$out"
fi

d="$WORK/a01_n"; fresh "$d"
out="$(node "$d" "$WORK/n3_inplace.sh")"; rc=$?
if [ "$rc" = "0" ] && [ "$(cat "$d/etc/auto.appl")" = "$NEWA" ] && [ ! -e "$d/root" ] && ! printf '%s\n' "$out" | grep -q 'RESTART|'; then
    ok "A-01 재시작 N + 이동 N: /etc/auto.appl 에 적용, 재시작 없음"
else
    ng "A-01 재시작 N + 이동 N 오류 (rc=$rc)" "$out"
fi
d="$WORK/a01_new"; fresh "$d"; rm -f "$d/etc/auto.appl"
node "$d" "$WORK/n3_inplace.sh" >/dev/null; m1="$(stat -c %a "$d/etc/auto.appl")"
d="$WORK/a01_new2"; fresh "$d"; rm -f "$d/etc/auto.appl"
node "$d" "$WORK/n3_move.sh" >/dev/null; m2="$(stat -c %a "$d/root/auto.appl")"
[ "$m1/$m2" = "644/644" ] && ok "기존 파일이 없던 노드의 새 auto.appl 은 권한 644 (바로 적용, 이동)" || ng "새 auto.appl 의 권한이 다름 ($m1/$m2)"

d="$WORK/a02"; fresh "$d"
node "$d" "$WORK/n3_inplace.sh" >/dev/null; sleep 1
out="$(node "$d" "$WORK/n3_move.sh")"; rc=$?
if [ "$rc" = "0" ] && [ ! -e "$d/etc/auto.appl" ] && [ "$(cat "$d/root/auto.appl")" = "$NEWA" ] && printf '%s\n' "$out" | grep -q '|OK|n3|MR|changed:/etc/auto.appl$'; then
    ok "A-02 내용이 같아도 이동: /etc/auto.appl 이 없어지고 /root/auto.appl 이 생김"
else
    ng "A-02 내용이 같을 때 이동 오류 (rc=$rc)" "$out"
fi

# 다른 파일 적용에 실패하면 재시작하지 않고, 이동도 하지 않는다.
d="$WORK/a01_f"; fresh "$d"; printf '[sssd]\n' > "$d/etc/sssd/sssd.conf"
out="$(node "$d" "$WORK/n3_restart.sh")"; rc=$?
d2="$WORK/a01_f2"; fresh "$d2"; printf '[sssd]\n' > "$d2/etc/sssd/sssd.conf"
out2="$(node "$d2" "$WORK/n3_move.sh")"; rc2=$?
if [ "$rc/$rc2" = "1/1" ] && printf '%s\n' "$out" | grep -q 'SKIP-RESTART|autofs sssd chronyd (파일 적용에 실패' && ! printf '%s\n' "$out" | grep -q 'ROOT=' &&
   [ "$(cat "$d2/etc/auto.appl")" = "$OLDA" ] && [ ! -e "$d2/root/auto.appl" ] && [ ! -e "$d2/root/mv_appl.sh" ]; then
    ok "파일 적용 실패: 재시작하지 않고 FAIL. 이동도 하지 않아 기존 /etc/auto.appl 유지"
else
    ng "파일 적용 실패 처리 오류 ($rc/$rc2)" "$out
$out2"
fi

# R-01 : -appl-mode 를 안 준 것과 legacy 는 같은 스크립트이고 기존 방식 그대로다 ([15] 참고). 양식도 새 방식으로 처리된다.
cmp -s "$WORK/n3_legacy.sh" "$WORK/n3_legacy2.sh" && ok "R-01 옵션 없음과 -appl-mode legacy 는 같은 스크립트" || ng "R-01 legacy 스크립트가 다름"
d="$WORK/a01_t"; fresh "$d"; chmod 600 "$d/etc/auto.appl"
"$ENGINE" -config "$T6" -infra sp -site MR -appl-mode move -print-script > "$WORK/t6_move.sh"
"$ENGINE" -config "$T6" -infra sp -site MR -appl-mode inplace -restart -print-script > "$WORK/t6_in.sh"
dry="$(nodedry "$d" "$WORK/t6_move.sh")"
node "$d" "$WORK/t6_move.sh" >/dev/null; rc=$?
d2="$WORK/a01_t2"; fresh "$d2"
node "$d2" "$WORK/t6_in.sh" > "$WORK/t6_in.out"; rc2=$?
if [ "$rc/$rc2" = "0/0" ] && cmp -s "$W6/etc/auto.appl" "$d/root/auto.appl" && [ "$(stat -c %a "$d/root/auto.appl")" = "600" ] && [ ! -e "$d/etc/auto.appl" ] &&
   cmp -s "$W6/etc/auto.appl" "$d2/etc/auto.appl" && grep -q 'SKIP-RESTART|autofs (ROOT=' "$WORK/t6_in.out" &&
   printf '%s\n' "$dry" | grep -q '^TDIFF|+/appl.*sp-mr:/appl_mr$'; then
    ok "auto.appl 양식도 이동과 바로 적용+재시작에서 내용·권한이 맞고 dry-run 은 양식 diff 를 냄"
else
    ng "auto.appl 양식의 이동/재시작 오류 ($rc/$rc2)" "$dry"
fi

###############################################################################
echo "[38] A-06 이 툴이 만들지 않은 /root/mv_appl.sh 가 있으면 아무것도 바꾸지 않고, 이 툴이 만들지 않은 /root/auto.appl 은 무시하고 진행한다"
###############################################################################

t38=1
foreign()   # foreign <이름> <만드는 명령($d 사용)> [스크립트들]
{
    local s out rc
    for s in ${3:-n3_move n3_inplace n3_restart}; do
        for dry in 0 1; do
            d="$WORK/a06"; fresh "$d"; mkdir -p "$d/root"; eval "$2"
            b0="$(fsig "$d")"
            out="$(ROOT="$d" DRYRUN=$dry bash "$WORK/$s.sh" 2>&1)"; rc=$?
            if [ "$rc" != "1" ] || [ "$(fsig "$d")" != "$b0" ] || ! printf '%s\n' "$out" | grep -q '^RESULT|.*|FAIL|foreign$' ||
               ! printf '%s\n' "$out" | grep -q '이 툴이 만든 파일이 아닙니다\|이 툴이 만든 파일이 아니고'; then
                t38=0; ng "A-06 $1 ($s, dry=$dry, rc=$rc)" "$out"
            fi
        done
    done
}
foreign "mv_appl.sh" 'echo "echo mine" > "$d/root/mv_appl.sh"'
foreign "표시만 있고 기록이 없는 mv_appl.sh" 'printf "#!/bin/bash\n# LDAP-CHANGE-MV-APPL-V1\n" > "$d/root/mv_appl.sh"'
foreign "mv_appl.sh 심볼릭 링크" 'printf "x\n" > "$d/root/x.sh"; ln -s x.sh "$d/root/mv_appl.sh"'
# 이동 방식은 그 자리에 새 파일을 둬야 하므로, 복사해 둘 수 없는 것(디렉터리, 심볼릭 링크)이면 멈춘다
foreign "이동 방식, auto.appl 디렉터리" 'mkdir "$d/root/auto.appl"' n3_move
foreign "이동 방식, 깨진 심볼릭 링크 auto.appl" 'ln -s /nonexistent "$d/root/auto.appl"' n3_move

ignored()   # ignored <이름> <만드는 명령($d 사용)> <스크립트들>
{
    local s out rc bad
    for s in $3; do
        for dry in 0 1; do
            d="$WORK/a06"; fresh "$d"; mkdir -p "$d/root"; eval "$2"
            b0="$(fsig "$d")"
            out="$(ROOT="$d" DRYRUN=$dry bash "$WORK/$s.sh" 2>&1)"; rc=$?
            bad=""
            [ "$rc" = "0" ] || bad="rc"
            printf '%s\n' "$out" | grep -q '^RESULT|.*|FAIL' && bad="$bad FAIL"
            printf '%s\n' "$out" | grep -q '이 툴이 만든 파일이 아니라 무시' || bad="$bad 안내없음"
            if [ "$dry" = "1" ]; then
                [ "$(fsig "$d")" = "$b0" ] || bad="$bad dry-run에서바뀜"
            elif [ "$s" = "n3_move" ]; then
                grep -qx mine "$d"/root/auto.appl.old.* 2>/dev/null || bad="$bad 복사본없음"
                [ "$(cat "$d/root/auto.appl" 2>/dev/null)" != "mine" ] && [ -f "$d/root/mv_appl.sh" ] || bad="$bad 새대기파일없음"
            else
                [ -e "$d/root/auto.appl" ] || [ -L "$d/root/auto.appl" ] || bad="$bad 사라짐"
                if [ -f "$d/root/auto.appl" ] && [ ! -L "$d/root/auto.appl" ]; then
                    [ "$(cat "$d/root/auto.appl")" = "mine" ] || bad="$bad 내용바뀜"
                fi
                [ -e "$d/root/mv_appl.sh" ] && bad="$bad mv_appl.sh남음"
            fi
            [ -z "$bad" ] || { t38=0; ng "A-06 무시 $1 ($s, dry=$dry:$bad)" "$out"; }
        done
    done
}
ignored "auto.appl" 'echo mine > "$d/root/auto.appl"' "n3_move n3_inplace n3_restart"
# mv_appl.sh 가 이미 옮긴 뒤(재시작 실패로 스크립트만 남음) 다른 사람이 만든 /root/auto.appl : 우리 mv_appl.sh 는 치우고 그 파일은 둔다
# (같은 스크립트를 두 번 돌리면 STAMP 가 같으므로, 첫 실행의 백업은 다른 시각 이름으로 바꿔 둔다. 실제 배포는 실행마다 STAMP 가 다름)
ignored "옮긴 뒤에 생긴 auto.appl" 'ROOT="$d" bash "$WORK/n3_move.sh" >/dev/null 2>&1; for f in "$d"/etc/auto.appl.bak.*; do mv "$f" "$d/etc/auto.appl.bak.20000101000000"; done; mv "$d/root/auto.appl" "$d/etc/auto.appl"; echo mine > "$d/root/auto.appl"' "n3_move n3_inplace n3_restart"
ignored "auto.appl 디렉터리" 'mkdir "$d/root/auto.appl"' "n3_inplace n3_restart"
ignored "깨진 심볼릭 링크 auto.appl" 'ln -s /nonexistent "$d/root/auto.appl"' "n3_inplace n3_restart"
[ "$t38" = "1" ] && ok "A-06 다른 사람의 mv_appl.sh 는 변경 없이 FAIL, 다른 사람의 /root/auto.appl 은 무시하고 진행 (이동은 .old 로 복사, 일반 파일 아니면 이동만 FAIL)"

d="$WORK/a06r"; fresh "$d"; node "$d" "$WORK/n3_inplace.sh" >/dev/null
mkdir -p "$d/root"; echo mine > "$d/root/auto.appl"; echo 'echo mine' > "$d/root/mv_appl.sh"; echo other > "$d/root/auto_appl_restore.sh"; echo x > "$d/etc/auto.appl.bak"
out="$(node "$d" "$WORK/rb_latest.sh")"; rc=$?
if [ "$rc" = "0" ] && [ "$(cat "$d/root/auto.appl")" = "mine" ] && [ "$(cat "$d/root/mv_appl.sh")" = "echo mine" ] &&
   [ "$(cat "$d/root/auto_appl_restore.sh")" = "other" ] && [ "$(cat "$d/etc/auto.appl.bak")" = "x" ] &&
   [ "$(cat "$d/etc/auto.appl")" = "$OLDA" ] && printf '%s\n' "$out" | grep -q 'NOTE|/root/mv_appl.sh .*그대로 둡니다'; then
    ok "A-06 롤백: 다른 사람의 파일(기존 방식 이름 포함)은 그대로 두고 설정만 되돌림"
else
    ng "A-06 롤백이 다른 사람의 파일을 건드림 (rc=$rc)" "$out"
fi

###############################################################################
echo "[39] A-07 이동 → 재적용, 이동 → 롤백 : 예전 대기 파일로 돌아가지 않고 롤백할 시점이 이어진다"
###############################################################################

no_pending() { [ ! -e "$1/root/auto.appl" ] && [ ! -e "$1/root/mv_appl.sh" ] && [ ! -e "$1/root/auto_appl_restore.sh" ] && [ ! -e "$1/etc/auto.appl.bak" ]; }
stamps() { node "$1" "$WORK/rb_list.sh" | sed -n 's/^BACKUP|\([0-9]*\)|.*/\1/p'; }
same_orig()   # 설정 파일이 처음과 같은가 (백업, 새로 만든 비밀번호 파일, /root 는 뺌)
{
    diff -r --exclude='*.bak.*' --exclude='autofs_ldap_auth.conf' --exclude='auto.appl_back' --exclude='root' "$1.orig" "$1" 2>&1
}
rb_to() { "$ENGINE" -rollback-to "$2" -print-script > "$WORK/rb_to.sh" && node "$1" "$WORK/rb_to.sh"; }

# 같은 이동을 다시 실행 : NOCHANGE, 새 시점 없음, 그대로 롤백 가능
d="$WORK/a07a"; fresh "$d"; node "$d" "$WORK/n3_move.sh" >/dev/null; s1="$(stamps "$d")"; b0="$(fsig "$d")"
sleep 1
out="$(node "$d" "$WORK/n3_move.sh")"; b1="$(fsig "$d")"
b2="$(nodedry "$d" "$WORK/rb_latest.sh" | grep -c 'WOULD-RE')"; b3="$(fsig "$d")"
out2="$(node "$d" "$WORK/rb_latest.sh")"; out3="$(node "$d" "$WORK/rb_latest.sh")"
if printf '%s\n' "$out" | grep -q '^RESULT|.*|NOCHANGE|' && [ "$b0" = "$b1" ] && [ "$(printf '%s\n' "$s1" | wc -l)" = "1" ] &&
   [ "$b2" -gt 5 ] && [ "$b3" = "$b0" ] && [ -z "$(same_orig "$d")" ] && no_pending "$d" &&
   [ "$(cat "$d"/root/auto.appl.old.*)" = "$NEWA" ] && [ "$(ls "$d"/root/mv_appl.sh.old.* | wc -l)" = "1" ] &&
   printf '%s\n' "$out2" | grep -q '|retired:/root/auto.appl,/root/mv_appl.sh$' && printf '%s\n' "$out3" | grep -q '^RESULT|.*|NOCHANGE|'; then
    ok "A-07 같은 이동 재실행은 NOCHANGE(시점 1개), 롤백 dry-run 은 변경 없음, 롤백하면 처음 상태이고 대기 파일은 이름만 바꿔 치움, 다시 롤백하면 NOCHANGE"
else
    ng "A-07 이동 재실행/롤백 오류" "$out
$out2
$out3
$(same_orig "$d")"
fi

# 다른 값으로 다시 이동 → 최근 시점 롤백은 첫 번째 값, 첫 시점 롤백은 처음 상태
d="$WORK/a07b"; fresh "$d"; node "$d" "$WORK/n3_move.sh" >/dev/null; s1="$(stamps "$d")"
sleep 1
out="$(node "$d" "$WORK/n3b_move.sh")"
c1="$(cat "$d/root/auto.appl")"; c2="$(cat "$d"/root/auto.appl.old.*)"; n="$(ls "$d"/root/mv_appl.sh.old.* | wc -l)"
out2="$(node "$d" "$WORK/rb_latest.sh")"; c3="$(cat "$d/etc/auto.appl")"; u3="$(fx_uri "$d")"; no_pending "$d" && np=1 || np=0
out3="$(rb_to "$d" "$s1")"
if [ "$c1" = "$NEWB" ] && [ "$c2" = "$NEWA" ] && [ "$n" = "1" ] && [ "$c3" = "$NEWA" ] && [ "$u3" = "$(uris 10.30.0 2 1 3)" ] && [ "$np" = "1" ] &&
   [ -z "$(same_orig "$d")" ]; then
    ok "A-07 다른 값으로 다시 이동하면 예전 대기 파일을 남겨 두고 교체, 롤백은 직전 값 → 첫 시점 롤백은 처음 상태"
else
    ng "A-07 연속 이동의 롤백 오류 ($c1 / $c2 / $n / $c3 / $u3 / $np)" "$out
$out2
$out3
$(same_orig "$d")"
fi

# 이동한 상태에서 다른 파일만 다시 적용된 뒤의 롤백 : auto.appl 이 사라지면 안 된다
d="$WORK/a07c"; fresh "$d"; node "$d" "$WORK/n3_move.sh" >/dev/null; s1="$(stamps "$d")"
sleep 1
echo 'server 9.9.9.9' >> "$d/etc/chrony.conf"; node "$d" "$WORK/n3_move.sh" >/dev/null
out="$(node "$d" "$WORK/rb_latest.sh")"; rc=$?
c1="$(cat "$d/etc/auto.appl" 2>&1)"; g="$(grep -c '9.9.9.9' "$d/etc/chrony.conf")"; no_pending "$d" && np=1 || np=0
rb_to "$d" "$s1" >/dev/null
if [ "$rc" = "0" ] && [ "$c1" = "$NEWA" ] && [ "$g" = "1" ] && [ "$np" = "1" ] && [ -z "$(same_orig "$d")" ]; then
    ok "A-07 이동한 상태에서 다른 파일만 바뀐 적용을 롤백해도 그때의 auto.appl 이 /etc 에 있음"
else
    ng "A-07 부분 적용 롤백 오류 (rc=$rc $g $np)" "$c1
$out
$(same_orig "$d")"
fi

# 이동 → mv_appl.sh 로 옮긴 뒤(파일 위치만 흉내) → 롤백. 실제 실행은 test_service.sh
d="$WORK/a07d"; fresh "$d"; node "$d" "$WORK/n3_move.sh" >/dev/null
mv "$d/root/auto.appl" "$d/etc/auto.appl"; out="$(node "$d" "$WORK/rb_latest.sh")"
if [ -z "$(same_orig "$d")" ] && no_pending "$d" && [ "$(ls "$d"/root/mv_appl.sh.old.* | wc -l)" = "1" ]; then
    ok "A-07 이동 → 원복한 뒤 롤백해도 처음 auto.appl 로 돌아가고 남은 mv_appl.sh 도 치움"
else
    ng "A-07 원복 뒤 롤백 오류" "$out
$(same_orig "$d")"
fi

# 사람이 고친 대기 파일은 백업 이름으로 남긴다 (재적용, 롤백)
d="$WORK/a07e"; fresh "$d"; node "$d" "$WORK/n3_move.sh" >/dev/null
echo '# edited' >> "$d/root/auto.appl"; echo '# edited' >> "$d/root/mv_appl.sh"; sleep 1
out="$(node "$d" "$WORK/n3_move.sh")"; rc=$?
if [ "$rc" = "0" ] && [ "$(cat "$d/root/auto.appl")" = "$NEWA" ] && grep -q '^# edited' "$d"/root/auto.appl.old.* && grep -q '^# edited' "$d"/root/mv_appl.sh.old.* &&
   ! grep -q '^# edited' "$d/root/mv_appl.sh"; then
    ok "A-07 사람이 고친 대기 파일과 스크립트는 .old.<시각> 으로 남기고 새로 만듦"
else
    ng "A-07 고친 대기 파일 처리 오류 (rc=$rc)" "$out"
fi

# 바로 적용 : 내용이 같아도 새 방식, 기존 방식의 대기 파일을 모두 치운다
d="$WORK/a07f"; fresh "$d"; node "$d" "$WORK/n3_legacy.sh" >/dev/null; cp "$d/etc/auto.appl.bak" "$d/etc/auto.appl"
out="$(node "$d" "$WORK/n3_inplace.sh")"
d2="$WORK/a07g"; fresh "$d2"; node "$d2" "$WORK/n3_move.sh" >/dev/null; cp "$d2/root/auto.appl" "$d2/etc/auto.appl"
echo '# edited' >> "$d2/root/auto.appl"; sed -i '$d' "$d2/etc/auto.appl"; echo "$NEWA" > "$d2/etc/auto.appl"
rm -f "$d2/root/auto.appl"
out2="$(node "$d2" "$WORK/n3_inplace.sh")"
if no_pending "$d" && no_pending "$d2" && has_line "$out" 'APPLY|SAME|/etc/auto.appl' && has_line "$out2" 'APPLY|SAME|/etc/auto.appl' &&
   printf '%s\n' "$out" | grep -q '|OK|.*changed:/etc/auto.appl.bak,/root/auto_appl_restore.sh$' && [ "$(cat "$d"/root/auto.appl.bak.old.*)" = "$NEWA" ] &&
   [ ! -x "$(ls "$d"/root/auto_appl_restore.sh.old.*)" ] && printf '%s\n' "$out2" | grep -q '|OK|.*changed:/root/mv_appl.sh$' &&
   [ "$(stamps "$d" | grep -vc '^[0-9]\{14\}$')" = "0" ]; then
    ok "A-07 바로 적용할 내용이 같아도 기존 방식·새 방식의 대기 파일과 스크립트를 치움 (백업 시점 목록은 그대로)"
else
    ng "A-07 바로 적용의 대기 파일 정리 오류" "$out
$out2
$(ls -la "$d/root" "$d2/root")"
fi

# 기존 방식 대기 → 이동 → 롤백, 이동 → 기존 방식 → 롤백, 기존 방식끼리 → 롤백
d="$WORK/a07h"; fresh "$d"; node "$d" "$WORK/n3_legacy.sh" >/dev/null; s1="$(stamps "$d")"; sleep 1
node "$d" "$WORK/n3b_move.sh" >/dev/null
a=0; [ ! -e "$d/etc/auto.appl.bak" ] && [ ! -e "$d/root/auto_appl_restore.sh" ] && [ "$(cat "$d/root/auto.appl")" = "$NEWB" ] && a=1
node "$d" "$WORK/rb_latest.sh" >/dev/null; c1="$(cat "$d/etc/auto.appl")"; rb_to "$d" "$s1" >/dev/null; e1="$(same_orig "$d")"
d="$WORK/a07i"; fresh "$d"; node "$d" "$WORK/n3_move.sh" >/dev/null; s1="$(stamps "$d")"; sleep 1
node "$d" "$WORK/n3b_legacy.sh" >/dev/null
b=0; [ ! -e "$d/root/auto.appl" ] && [ ! -e "$d/root/mv_appl.sh" ] && [ "$(cat "$d/etc/auto.appl.bak")" = "$NEWB" ] && b=1
node "$d" "$WORK/rb_latest.sh" >/dev/null; c2="$(cat "$d/etc/auto.appl")"; no_pending "$d" && b="$b$b"; rb_to "$d" "$s1" >/dev/null; e2="$(same_orig "$d")"
d="$WORK/a07j"; fresh "$d"; node "$d" "$WORK/n3_legacy.sh" >/dev/null; s1="$(stamps "$d")"; sleep 1
node "$d" "$WORK/n3b_legacy.sh" >/dev/null
node "$d" "$WORK/rb_latest.sh" >/dev/null; c3="$(cat "$d/etc/auto.appl")"; no_pending "$d" && c=1 || c=0; rb_to "$d" "$s1" >/dev/null; e3="$(same_orig "$d")"
if [ "$a/$b/$c" = "1/11/1" ] && [ "$c1" = "$NEWA" ] && [ "$c2" = "$NEWA" ] && [ "$c3" = "$NEWA" ] && [ -z "$e1$e2$e3" ]; then
    ok "A-07 기존 방식→이동, 이동→기존 방식, 기존 방식→기존 방식: 예전 대기 파일이 교체되고 롤백은 직전 값 → 처음 상태"
else
    ng "A-07 방식을 섞은 롤백 오류 ($a/$b/$c)" "$c1 | $c2 | $c3
$e1
$e2
$e3"
fi

# 예전 엔진이 남긴 시점(auto.appl 백업 없음)으로 롤백해도 auto.appl 이 없어지지 않는다 : 그 시점보다 먼저 만든 대기 파일을 쓴다
d="$WORK/a07k"; fresh "$d"; node "$d" "$WORK/n3_legacy.sh" >/dev/null; s1="$(stamps "$d")"; sleep 1
s2="$(date +%Y%m%d%H%M%S)"; cp -p "$d/etc/chrony.conf" "$d/etc/chrony.conf.bak.$s2"; echo 'server 9.9.9.9' >> "$d/etc/chrony.conf"
out="$(node "$d" "$WORK/rb_latest.sh")"; c1="$(cat "$d/etc/auto.appl" 2>&1)"
# 반대로 그 시점 이후(같은 시각 포함)에 만든 대기 파일은 새 설정이므로 쓰지 않는다
d2="$WORK/a07l"; fresh "$d2"; rm -f "$d2/etc/auto.appl"; node "$d2" "$WORK/n3_move.sh" >/dev/null
out2="$(node "$d2" "$WORK/rb_latest.sh")"
# 백업이 하나도 없고 대기 파일만 있어도 치운다
d3="$WORK/a07m"; fresh "$d3"; rm -f "$d3/etc/auto.appl"; node "$d3" "$WORK/n3_move.sh" >/dev/null; find "$d3" -name '*.bak.*' -exec rm -f {} +
out3="$(node "$d3" "$WORK/rb_latest.sh")"
if [ "$c1" = "$NEWA" ] && no_pending "$d" && [ ! -e "$d2/etc/auto.appl" ] && no_pending "$d2" && printf '%s\n' "$out2" | grep -q 'NOTE|/etc/auto.appl 은 이 시점에 백업이 없어' &&
   [ ! -e "$d3/etc/auto.appl" ] && no_pending "$d3" && printf '%s\n' "$out3" | grep -q '^RESULT|.*|OK||retired:'; then
    ok "A-07 백업이 없는 시점의 롤백: 그 시점보다 먼저 만든 대기 파일만 되돌리고, 새 설정은 되돌리지 않고 치움"
else
    ng "A-07 백업이 없는 시점의 롤백 오류" "$c1
$out
$out2
$out3"
fi

###############################################################################
echo "[40] A-08~A-10 엔진 체크(-check) : 고른 인프라의 값과 비교 (가짜 gossh, df, getent)"
###############################################################################

# 가짜 df, getent, ls : 호출을 FAKE_DF_LOG 에 남기고, 노드 fixture 의 df.sh / getent.sh / ls.sh 를 실행한다
DFBIN="$WORK/dfbin"; mkdir -p "$DFBIN"
for c in df getent ls; do
    printf '#!/bin/bash\necho "%s $* | $ROOT" >> "$FAKE_DF_LOG"\n[ -f "$ROOT/%s.sh" ] || exit 2\n. "$ROOT/%s.sh"\n' $c $c $c > "$DFBIN/$c"
    chmod +x "$DFBIN/$c"
done
# dfset <노드> <Filesystem> [Mounted on] : 그 노드의 df -P 출력
dfset()
{
    printf 'echo "Filesystem Size Used Avail Use%%%% Mounted on"\necho "%s 10T 1T 9T 10%%%% %s"\n' "$2" "${3:-/appl}" | sed 's/%%/%/g' > "$VB/$1/df.sh"
}
# eck <설정> <인프라> <host-file 또는 -> <etc|root> [추가 옵션...] : 엔진 체크. 출력은 EOUT, 종료 코드는 ERC, df/getent 호출은 $WORK/dflog
eck()
{
    local conf="$1" infra="$2" hf="$3" af="$4"; shift 4
    rm -f "$WORK/dflog"; : > "$WORK/dflog"
    EOUT="$(PATH="$DFBIN:$PATH" FAKE_DF_LOG="$WORK/dflog" vrun eck "$conf" "$infra" "$hf" -check -check-script "$CHECK" -appl-file "$af" "$@")"; ERC=$?
}
cline() { printf '%s\n' "$EOUT" | grep "^CHECK|$1|"; }
# fld <CHECK 줄> <이름>
fld() { printf '%s\n' "$1" | tr '|' '\n' | sed -n "s/^$2=//p"; }
# 노드 fixture 에 바로 적용한 상태를 만든다 : napply <노드> <설정> <인프라> <사이트> [방식]
napply() { "$ENGINE" -config "$2" -infra "$3" -site "$4" -appl-mode "${5:-inplace}" -print-script > "$WORK/napply.sh" 2>/dev/null; ROOT="$VB/$1" bash "$WORK/napply.sh" >/dev/null 2>&1; }

rm -rf "$VB"; vfix svr001
printf 'svr001\n' > "$WORK/h1.txt"
dfset svr001 n3-mr:/appl_mr
eck "$CC" n3 "$WORK/h1.txt" etc; before="$(cline svr001)"; brc=$ERC
napply svr001 "$CC" n3 MR
s0="$(fsig "$VB/svr001")"
eck "$CC" n3 "$WORK/h1.txt" etc; after="$(cline svr001)"; arc=$ERC; aout="$EOUT"
want='CHECK|svr001|status=OK|files=OK|diff=-|infra=n3|site=MR|site_src=asset|node_site=-|vip=default|appl=/etc/auto.appl|mount=OK|mount_reason=same|mount_cur=n3-mr:/appl_mr|mount_want=n3-mr:/appl_mr'
if [ "$brc" = "2" ] && [ "$(fld "$before" files)" = "FAIL" ] && [ "$(fld "$before" diff | tr ',' '\n' | wc -l)" = "7" ] &&
   [ "$arc" = "0" ] && [ "$after" = "$want" ] && has_line "$aout" '모두 OK' &&
   has_line "$aout" 'svr001           OK    infra=n3 site=MR  dns/ntp=기본  auto.appl: /etc/auto.appl 기준' &&
   has_line "$aout" 'svr001           마운트 OK    /appl = n3-mr:/appl_mr' &&
   has_line "$aout" 'CHECKSUM|nodes=1|files_ok=1|files_fail=0|mount_ok=1|mount_warn=0|mount_hold=0|mount_fail=0|ok=1|warn=0|hold=0|fail=0|default_site=0|restart_pending=no' &&
   [ "$(fsig "$VB/svr001")" = "$s0" ] && ! ls "$WORK"/node_apply.sh* >/dev/null 2>&1; then
    ok "A-08 적용 전은 7개 파일 모두 다름(FAIL, 2), 적용 후는 OK(0). 체크는 노드의 파일을 바꾸지 않음"
else
    ng "A-08 적용 전/후 체크 오류 ($brc/$arc)" "$before
$aout"
fi

cp -a "$VB/svr001" "$WORK/good8"
t08c=1
one()   # one <파일> <고치는 명령($f 사용)> : 그 파일만 다르다고 나와야 한다
{
    rm -rf "$VB/svr001"; cp -a "$WORK/good8" "$VB/svr001"; f="$VB/svr001$1"; eval "$2"
    eck "$CC" n3 "$WORK/h1.txt" etc
    if [ "$ERC" != "2" ] || [ "$(fld "$(cline svr001)" diff)" != "$1" ] || ! printf '%s\n' "$EOUT" | grep -q "^svr001  *FAIL  다른 파일: $1 "; then
        t08c=0; ng "A-08 $1 ($2) 를 잡지 못함 (rc=$ERC)" "$EOUT"
    fi
}
one /etc/chrony.conf 'sed -i "s/10.30.2.1/10.30.2.9/" "$f"'
one /etc/resolv.conf 'echo "nameserver 9.9.9.9" >> "$f"'
one /etc/openldap/ldap.conf 'sed -i "s/^bindpw .*/bindpw WRONGSECRET/" "$f"'
one /etc/openldap/ldap.conf 'sed -i "s/^binddn /BINDDN /" "$f"'
one /etc/openldap/ldap.conf 'echo "BINDPW CHANGE_ME_n3" >> "$f"'
one /etc/openldap/ldap.conf 'sed -i "s#^URI .*#URI ldap://10.30.0.1/ ldap://10.30.0.2/ ldap://10.30.0.3/#" "$f"'
one /etc/autofs.conf 'echo "ldap_uri = \"ldap://x/\"" >> "$f"'
one /etc/autofs_ldap_auth.conf 'sed -i "s/secret=\"[^\"]*\"/secret=\"WRONGSECRET\"/" "$f"'
one /etc/sssd/sssd.conf 'sed -i "s/^ldap_default_authtok.*/ldap_default_authtok = WRONGSECRET/" "$f"'
one /etc/sssd/sssd.conf 'rm -f "$f"'
one /etc/auto.appl 'sed -i "s#:/wappl_mr#:/wapplX#" "$f"'
[ "$t08c" = "1" ] && ok "A-08 파일 1개만 바꾼 경우 11가지 모두 FAIL 이고 그 파일만 표시"

rm -rf "$VB/svr001"; cp -a "$WORK/good8" "$VB/svr001"; printf '%s\n' "$NEWB" > "$VB/svr001/etc/auto.appl"; dfset svr001 n3-dsrb:/appl_dsrb
eck "$CC" n3 "$WORK/h1.txt" etc
if [ "$ERC" = "2" ] && [ "$(fld "$(cline svr001)" node_site)" = "DSR-B" ] && [ "$(fld "$(cline svr001)" mount)" = "OK" ] &&
   printf '%s\n' "$EOUT" | grep -q '다른 사이트: auto.appl 은 DSR-B 의 값 (기대 MR)' && ! printf '%s\n' "$EOUT" | grep -q '모두 OK'; then
    ok "A-08 잘못된 사이트(auto.appl 이 DSR-B 값)를 사이트 이름으로 표시하고 FAIL"
else
    ng "A-08 잘못된 사이트 표시 오류 (rc=$ERC)" "$EOUT"
fi

# 이동한 노드 : root 기준이면 파일 OK + 보류, etc 기준이면 FAIL
rm -rf "$VB"; vfix svr001; napply svr001 "$CC" n3 MR move; dfset svr001 n3-mr:/appl_mr
eck "$CC" n3 "$WORK/h1.txt" root; r1="$(cline svr001)"; rc1=$ERC; o1="$EOUT"; l1="$(cat "$WORK/dflog")"
eck "$CC" n3 "$WORK/h1.txt" etc; r2="$(cline svr001)"; rc2=$ERC
if [ "$rc1" = "0" ] && [ "$(fld "$r1" files)/$(fld "$r1" mount)/$(fld "$r1" status)/$(fld "$r1" appl)" = "OK/HOLD/HOLD//root/auto.appl" ] && [ -z "$l1" ] &&
   ! printf '%s\n' "$o1" | grep -q '모두 OK' && printf '%s\n' "$o1" | grep -q '^보류 1대: mv_appl.sh' && has_line "$o1" '서비스에 아직 반영되지 않음: 재시작하지 않은 상태입니다.' &&
   printf '%s\n' "$o1" | grep -q '마운트 보류  /etc/auto.appl 이 /root 로 이동됨 → mv_appl.sh 실행 후 다시 체크' &&
   printf '%s\n' "$o1" | grep -q 'auto.appl: /root/auto.appl 기준으로 체크 (/etc 로 원복 전)' &&
   [ "$rc2" = "2" ] && [ "$(fld "$r2" diff)" = "/etc/auto.appl" ] && [ "$(fld "$r2" mount_reason)" = "noappl" ] && [ ! -s "$WORK/dflog" ]; then
    ok "A-01, M-05 이동 후: /root 기준은 파일 OK + 보류(0)이고 df 를 실행하지 않음, /etc 기준은 FAIL"
else
    ng "A-01/M-05 이동한 노드 체크 오류 ($rc1/$rc2)" "$o1
$r2
$l1"
fi

# A-09 : DNS 와 storage 가 같고 LDAP 값이 다른 두 인프라
{ cat "$CC"; sed -n 's/^infra\.n3\./infra.n9./p' "$CC" | sed 's#10\.30\.0\.#10.39.0.#; s/CHANGE_ME_n3/CHANGE_ME_n9/'; } > "$WORK/a09.conf"
rm -rf "$VB"; vfix svr001; napply svr001 "$WORK/a09.conf" n3 MR; dfset svr001 n3-mr:/appl_mr
eck "$WORK/a09.conf" n3 "$WORK/h1.txt" etc; r1="$ERC"
eck "$WORK/a09.conf" n9 "$WORK/h1.txt" etc; r2="$ERC"; d2="$(fld "$(cline svr001)" diff)"
c1="$(LDAP_CONFIG="$WORK/a09.conf" ROOT="$VB/svr001" bash "$CHECK" 2>&1)"
napply svr001 "$WORK/a09.conf" n9 MR
c2="$(LDAP_CONFIG="$WORK/a09.conf" ROOT="$VB/svr001" bash "$CHECK" 2>&1)"
eck "$WORK/a09.conf" n9 "$WORK/h1.txt" etc; r3="$ERC"
if [ "$r1/$r2/$r3" = "0/2/0" ] && [ "$d2" = "/etc/openldap/ldap.conf,/etc/autofs.conf,/etc/autofs_ldap_auth.conf,/etc/sssd/sssd.conf" ] &&
   [ "$c1" = "$(printf 'INFO\tLDAP\tn3\tMR')" ] && [ "$c2" = "$(printf 'INFO\tLDAP\tn9\tMR')" ]; then
    ok "A-09 DNS·storage 가 같은 두 인프라를 엔진 체크와 ldap_check.sh 단독 실행이 모두 구분"
else
    ng "A-09 인프라 구분 오류 ($r1/$r2/$r3)" "$d2
$c1 / $c2"
fi

# A-10 : 양식 파일의 글자 1개 변경 (9개 파일 모두 양식인 설정, OS 8 과 OS 7)
t10=1
for os in 8 7; do
    rm -rf "$VB"; make_fixture "$VB/svr001" $os; napply svr001 "$T6" sp MR; dfset svr001 sp-mr:/appl_mr
    rm -rf "$WORK/good10"; cp -a "$VB/svr001" "$WORK/good10"
    eck "$T6" sp "$WORK/h1.txt" etc
    [ "$ERC" = "0" ] && has_line "$EOUT" '모두 OK' || { t10=0; ng "A-10 양식 노드가 OK 가 아님 (OS $os)" "$EOUT"; }
    fs="/etc/openldap/ldap.conf /etc/autofs.conf /etc/autofs_ldap_auth.conf /etc/resolv.conf /etc/auto.appl"
    [ "$os" = "8" ] && fs="$fs /etc/sssd/sssd.conf /etc/chrony.conf" || fs="$fs /etc/nslcd.conf /etc/ntp.conf"
    for f in $fs; do
        rm -rf "$VB/svr001"; cp -a "$WORK/good10" "$VB/svr001"
        printf ' ' >> "$VB/svr001$f"
        eck "$T6" sp "$WORK/h1.txt" etc
        [ "$ERC" = "2" ] && [ "$(fld "$(cline svr001)" diff)" = "$f" ] && printf '%s\n' "$EOUT" | grep -q "다른 파일: $f " ||
            { t10=0; ng "A-10 $f 의 글자 1개 변경을 잡지 못함 (OS $os)" "$EOUT"; }
        [ -z "$(leaks "$EOUT")" ] || { t10=0; ng "A-10 체크 출력에 비밀번호가 보임" ""; }
    done
done
rm -rf "$VB"; vfix svr001; napply svr001 "$T6" sp MR move
eck "$T6" sp "$WORK/h1.txt" root; r1=$ERC
printf ' ' >> "$VB/svr001/root/auto.appl"; eck "$T6" sp "$WORK/h1.txt" root
[ "$r1/$ERC" = "0/2" ] && [ "$(fld "$(cline svr001)" diff)" = "/root/auto.appl" ] || { t10=0; ng "A-10 /root/auto.appl 양식 비교 오류 ($r1/$ERC)" "$EOUT"; }
[ "$t10" = "1" ] && ok "A-10 양식 파일에 글자 1개(빈칸)만 더해도 FAIL 이고 파일명 표시 (OS 7, 8 의 사용 파일 7개씩, /root/auto.appl 포함)"

# C-06, 보안 : 특수문자 비밀번호도 키별 비교로 통과하고, 출력·엔진 인자·체크 내용에 다른 인프라 값이 없다
rm -rf "$VB"; vfix svr001; napply svr001 "$CC" sp MR; dfset svr001 sp-mr:/appl_mr
eck "$CC" sp "$WORK/h1.txt" etc; r1=$ERC; o1="$EOUT"
sed -i 's/^bindpw .*/bindpw OLDSECRET20/' "$VB/svr001/etc/openldap/ldap.conf"
eck "$CC" sp "$WORK/h1.txt" etc; r2=$ERC
cat > "$WORK/capgossh" <<'CAPEOF'
#!/bin/bash
for a in "$@"; do c="$a"; done
printf '%s' "$c" | sed -e 's/^echo //' -e 's/ | tr -d .*$//' | tr -d ' ' | base64 -d | sed -n 's/.*if echo \([A-Za-z0-9+/=]*\) |.*/\1/p' | base64 -d | gzip -dc > "$CAP_OUT"
tr '\0' '\n' < "/proc/$PPID/cmdline" > "$CAP_OUT.argv"
CAPEOF
chmod +x "$WORK/capgossh"
CAP_OUT="$WORK/cap" "$ENGINE" -config "$CC" -infra sp -assets "$WORK/assets_v.txt" -host svr001 -gossh "$WORK/capgossh" -check -check-script "$CHECK" -appl-file etc > "$WORK/cap.txt" 2>&1; r3=$?
if [ "$r1/$r2/$r3" = "0/2/2" ] && [ -z "$(leaks "$o1
$EOUT
$(cat "$WORK/cap.txt" "$WORK/cap.argv")")" ] && grep -q '^LDAP_CHECK_EXPECT=.1.$' "$WORK/cap" && grep -qF "EX_BINDPW='a&b" "$WORK/cap" &&
   ! grep -q 'CHANGE_ME\|10\.30\.0\|n3-mr' "$WORK/cap"; then
    ok "C-06, 보안: 특수문자 비밀번호 체크 통과, 출력과 엔진 인자에 비밀번호 0건, 보낸 내용에 다른 인프라 값 0건 (결과 없는 노드는 FAIL)"
else
    ng "체크의 비밀번호/전송 내용 오류 ($r1/$r2/$r3)" "$o1
$(leaks "$EOUT $(cat "$WORK/cap.txt" "$WORK/cap.argv")")"
fi

# 결과를 받지 못하면 OK 가 아니라 FAIL : 응답 없음, 중간에 끊김, 앞뒤가 안 맞는 결과, 중복
t40=1
for body in '' 'echo "svr001: hi"' 'echo "svr001: NCHK|FILES|OK|-"; echo "svr001: RESULT|x|OK"' \
            'echo "svr001: NCHK|FILES|OK|-"; echo "svr001: NCHK|MOUNT|OK|same|a|b|"' \
            'echo "svr001: NCHK|FILES|FAIL|/etc/x"; echo "svr001: NCHK|MOUNT|OK|same|a|b|"; echo "svr001: RESULT|x|OK"' \
            'echo "svr001: NCHK|FILES|OK|-"; echo "svr001: NCHK|FILES|OK|-"; echo "svr001: NCHK|MOUNT|OK|same|a|b|"; echo "svr001: RESULT|x|OK"' \
            'echo "svr001: RESULT|x|OK"' 'echo "svr001: FAIL	LDAP	UNDEFINED"; exit 1'; do
    printf '#!/bin/bash\n%s\n' "$body" > "$WORK/badgossh"; chmod +x "$WORK/badgossh"
    EOUT="$("$ENGINE" -config "$CC" -infra n3 -assets "$WORK/assets_v.txt" -host svr001 -gossh "$WORK/badgossh" -check -check-script "$CHECK" -appl-file etc 2>&1)"; ERC=$?
    l="$(cline svr001)"
    [ "$ERC" = "2" ] && [ "$(fld "$l" status)/$(fld "$l" files)/$(fld "$l" mount)/$(fld "$l" mount_reason)" = "FAIL/FAIL/FAIL/noresult" ] ||
        { t40=0; ng "결과가 없거나 이상한데 FAIL 이 아님: $body (rc=$ERC)" "$EOUT"; }
done
[ "$t40" = "1" ] && ok "체크가 실행되지 않았거나 결과가 빠짐·중복·모순이면 모두 FAIL(2)"

# VIP, 기본 사이트 : 적용과 같은 묶음으로 체크. IP 를 모르는 노드는 FAIL, 기본 사이트는 표시
{ cat "$VC"; echo 'infra.nv.default_site = MR'; } > "$WORK/vd.conf"
rm -rf "$VB"; vfix svr001 svr002 zz1 svr004
printf 'svr001 10.0.0.5\nsvr002 10.1.10.5\nzz1 10.1.20.5\nsvr004\n' > "$WORK/h_v.txt"; : > "$WORK/v_ips.txt"
vrun va "$WORK/vd.conf" nv "$WORK/h_v.txt" -appl-mode inplace > "$WORK/va.out" 2>&1
for h in svr001 svr002 zz1 svr004; do dfset $h nv-mr:/appl_mr; done
eck "$WORK/vd.conf" nv "$WORK/h_v.txt" etc
size=1; grep '^apply' "$WORK/fl_eck" | wc -l | grep -qx 3 || size=0
if [ "$ERC" = "2" ] && [ "$size" = "1" ] && [ "$(fld "$(cline svr001)" vip)/$(fld "$(cline svr001)" status)" = "default/OK" ] &&
   [ "$(fld "$(cline svr002)" vip)/$(fld "$(cline svr002)" status)" = "vip1/OK" ] &&
   [ "$(fld "$(cline zz1)" vip)/$(fld "$(cline zz1)" site_src)/$(fld "$(cline zz1)" status)" = "vip2/default/OK" ] &&
   [ "$(fld "$(cline svr004)" vip)/$(fld "$(cline svr004)" status)" = "none/FAIL" ] &&
   printf '%s\n' "$EOUT" | grep -q '^zz1  *OK .*assets.txt 에 없음 → 기본 사이트 MR 적용$' && printf '%s\n' "$EOUT" | grep -q '|default_site=1|' &&
   grep -qx 'NODERESULT|svr002|status=OK|appl_mode=inplace|restart=no|dry_run=no' "$WORK/va.out" &&
   grep -qx 'NODERESULT|svr004|status=FAIL|appl_mode=inplace|restart=no|dry_run=no' "$WORK/va.out"; then
    ok "VIP·기본 사이트 노드도 적용과 같은 묶음으로 체크, IP 를 모르는 노드는 FAIL, NODERESULT 줄"
else
    ng "VIP/기본 사이트 체크 오류 (rc=$ERC)" "$EOUT
$(cat "$WORK/va.out")"
fi
# 새 IP 가 다른 대역이면 체크도 그 대역의 값으로 비교한다 (V-07 엔진)
printf 'svr001 10.1.10.9\n' > "$WORK/h_v2.txt"
eck "$WORK/vd.conf" nv "$WORK/h_v2.txt" etc
[ "$ERC" = "2" ] && [ "$(fld "$(cline svr001)" diff)" = "/etc/resolv.conf,/etc/chrony.conf" ] &&
    ok "V-07 엔진 체크: targets 의 새 IP 대역(vip1) 값과 비교" || ng "V-07 엔진 체크 오류" "$EOUT"

# 체크 명령도 모든 묶음의 크기를 먼저 확인한다
{ cat "$CHECK"; printf '# %s\n' "$BIG"; } > "$WORK/big_check.sh"
rm -f "$WORK/fl_big"
EOUT="$(FAKE_LOG="$WORK/fl_big" "$ENGINE" -config "$CC" -infra n3 -assets "$WORK/assets_v.txt" -host svr001 -gossh "$VIPGOSSH" -check -check-script "$WORK/big_check.sh" -appl-file etc 2>&1)"; ERC=$?
[ "$ERC" = "1" ] && [ ! -e "$WORK/fl_big" ] && printf '%s\n' "$EOUT" | grep -q '120KB.*체크를 시작하지 않고' &&
    ok "체크 명령이 120KB 를 넘으면 gossh 호출 없이 중단" || ng "체크 명령 크기 확인 오류 (rc=$ERC)" "$(printf '%s\n' "$EOUT" | cut -c1-200)"

###############################################################################
echo "[41] M-01~M-12 /appl 마운트 확인 (가짜 df, getent)"
###############################################################################

# M-01 : 사이트 4개
rm -rf "$VB"; vfix h1 h2 h3 h4
printf 'h1\tMR\nh2\tDSR-B\nh3\tDSR-C\nh4\tHPC\n' > "$WORK/assets_m.txt"; cp "$WORK/assets_v.txt" "$WORK/assets_v.keep"; cp "$WORK/assets_m.txt" "$WORK/assets_v.txt"
m01=1; i=0
for h in h1 h2 h3 h4; do napply $h "$CC" n3 "${SITES[$i]}"; dfset $h "${STORES[$i]}:${MOUNTS[$i]}"; i=$((i+1)); done
eck "$CC" n3 - etc; i=0
for h in h1 h2 h3 h4; do
    has_line "$EOUT" "$(printf '%-16s 마운트 OK    /appl = %s:%s' $h "${STORES[$i]}" "${MOUNTS[$i]}")" && [ "$(fld "$(cline $h)" status)" = "OK" ] || m01=0
    i=$((i+1))
done
[ "$ERC" = "0" ] && [ "$m01" = "1" ] && [ "$(grep -c '^df -hP /appl | ' "$WORK/dflog")" = "4" ] && ! grep -q getent "$WORK/dflog" &&
    ok "M-01 사이트 4개 모두 OK 이고 사이트별 서버:경로를 표시 (df -hP /appl 한 번씩)" || ng "M-01 오류 (rc=$ERC)" "$EOUT
$(cat "$WORK/dflog")"
cp "$WORK/assets_v.keep" "$WORK/assets_v.txt"

rm -rf "$VB"; vfix svr001; napply svr001 "$CC" n3 MR; cp "$VB/svr001/etc/auto.appl" "$WORK/m_appl"
# mt <ID> <기대 상태> <기대 이유> <설명> [추가 옵션...] : 지금 fixture 로 체크하고 마운트 결과를 확인한다
mt()
{
    local id="$1" st="$2" rs="$3" what="$4" l rc=0; shift 4
    eck "$CC" n3 "$WORK/h1.txt" etc "$@"
    l="$(cline svr001)"
    [ "$(fld "$l" status)" = "FAIL" ] && rc=2
    if [ "$ERC" = "$rc" ] && [ "$(fld "$l" mount)/$(fld "$l" mount_reason)" = "$st/$rs" ] && { [ "$st" = "OK" ] || ! printf '%s\n' "$EOUT" | grep -q '모두 OK'; }; then
        ok "$id $what → $st"
    else
        ng "$id $what: 기대 $st/$rs (rc=$ERC)" "$EOUT"
    fi
}
echo 'exit 2' > "$VB/svr001/getent.sh"
dfset svr001 oldstor:/appl_mr; mt M-02 FAIL mismatch "서버만 다름"
[ "$(fld "$(cline svr001)" files)/$(fld "$(cline svr001)" mount_cur)/$(fld "$(cline svr001)" mount_want)" = "OK/oldstor:/appl_mr/n3-mr:/appl_mr" ] &&
    printf '%s\n' "$EOUT" | grep -q '마운트 FAIL .*현재 oldstor:/appl_mr, 설정 n3-mr:/appl_mr' && printf '%s\n' "$EOUT" | grep -q '이전 마운트가 남았을 수 있습니다' &&
    ok "M-02, M-03 파일은 OK, 마운트와 최종은 FAIL. 현재/설정 값과 안내를 표시하고 df, getent 말고는 실행하지 않음" || ng "M-02/M-03 표시 오류" "$EOUT"
dfset svr001 n3-mr:/applX;             mt M-02 FAIL mismatch "경로만 다름"
dfset svr001 n3-mr:/appl_mr /data;     mt M-02 FAIL mismatch "Mounted on 이 /appl 이 아님"
dfset svr001 n3-mr:/appl_mr '/x /appl'; mt M-02 FAIL mismatch "Mounted on 이 '/x /appl'"
dfset svr001 n3-mr:/appl_mr/sub;       mt M-02 FAIL mismatch "경로가 하위 폴더"

dfset svr001 oldstor:/applX;           mt M-04 WARN mismatch "재시작 N + 이동 N, 이전 마운트가 남음" -applied-no-restart
[ "$(fld "$(cline svr001)" files)" = "OK" ] && printf '%s\n' "$EOUT" | grep -q '마운트 WARN  재시작 전: .*현재 oldstor:/applX, 설정 n3-mr:/appl_mr' &&
    printf '%s\n' "$EOUT" | grep -q '^WARN 1대: 서비스를 재시작한 뒤 -check' && has_line "$EOUT" '서비스에 아직 반영되지 않음: 재시작하지 않은 상태입니다.' &&
    printf '%s\n' "$EOUT" | grep -q '|ok=0|warn=1|hold=0|fail=0|.*|restart_pending=yes$' &&
    ok "M-04 파일은 OK, 종료 코드 0, 재시작 후 -check 안내와 '서비스에 아직 반영되지 않음' 표시" || ng "M-04 표시 오류" "$EOUT"
dfset svr001 /dev/mapper/rl-root /;    mt M-04 WARN unmounted "재시작 N + 이동 N, 미마운트" -applied-no-restart
printf '%s\n' 'trap "" TERM; while :; do sleep 1; done' > "$VB/svr001/df.sh"
t0=$(date +%s);                        mt M-04 WARN timeout "재시작 N + 이동 N, 응답 없음" -applied-no-restart
printf '%s\n' "$EOUT" | grep -q '커널에서 대기 중이면' && ok "M-04 응답 없는 노드가 있으면 커널 대기 안내" || ng "M-04 안내 없음" "$EOUT"
dfset svr001 n3-mr:/appl_mr;           mt M-04 OK same "재시작 N + 이동 N 이지만 이미 같음" -applied-no-restart

# M-07 : 이름과 IP (경로는 같음)
ge() { printf 'case "$2" in\n%s\n*) exit 2 ;;\nesac\n' "$1" > "$VB/svr001/getent.sh"; }
ge 'n3-mr) printf "10.5.0.1 STREAM n3-mr\n10.5.0.2 STREAM\n" ;;'
dfset svr001 10.5.0.2:/appl_mr;        mt M-07 OK same "IP 로 마운트(이름 조회 결과에 있음)"
grep -q '^getent ahosts n3-mr ' "$WORK/dflog" && ! grep -q 'getent.*10\.5' "$WORK/dflog" && ok "M-07 IP 는 조회하지 않고 이름만 getent 로 조회" || ng "M-07 getent 호출 오류" "$(cat "$WORK/dflog")"
dfset svr001 10.5.0.20:/appl_mr;       mt M-07 FAIL mismatch "IP 가 다름(앞부분만 같은 IP)"
ge 'n3-mr) echo "10.5.0.1 STREAM n3-mr" ;; alias) echo "::ffff:10.5.0.1 STREAM alias" ;;'
dfset svr001 alias:/appl_mr;           mt M-07 OK same "다른 이름, 같은 IP(::ffff: 포함)"
ge 'n3-mr) echo "10.5.0.1 STREAM n3-mr" ;; other) echo "10.5.0.9 STREAM other" ;;'
dfset svr001 other:/appl_mr;           mt M-07 FAIL mismatch "다른 이름, 다른 IP"
ge 'n3-mr) echo "10.5.0.1 STREAM n3-mr" ;;'
dfset svr001 unknown:/appl_mr;         mt M-07 FAIL mismatch "조회되지 않는 이름"
dfset svr001 10.5.0.1:/appl_other;     mt M-07 FAIL mismatch "IP 는 같지만 경로가 다름"
ge 'n3-mr) echo "fe80::1 STREAM n3-mr" ;;'
dfset svr001 '[FE80::1]:/appl_mr';     mt M-07 OK same "IPv6 로 마운트"

# M-08 : 미마운트
dfset svr001 /dev/mapper/rl-root /;    mt M-08 FAIL unmounted "로컬 디스크만 보임"
dfset svr001 /etc/auto.appl;           mt M-08 FAIL unmounted "autofs(/etc/auto.appl)만 보임"
dfset svr001 ldap:automountMapName=auto.appl; mt M-08 FAIL unmounted "autofs(ldap:맵)만 보임"
dfset svr001 ldap://10.30.0.1/auto.appl; mt M-08 FAIL unmounted "autofs(ldap://)만 보임"
echo 'echo "df: /appl: No such file or directory" >&2; exit 1' > "$VB/svr001/df.sh"; mt M-08 FAIL unmounted "df 가 /appl 을 찾지 못함"
echo 'exit 127' > "$VB/svr001/df.sh";  mt M-08 FAIL error "df 를 실행할 수 없음(재시작 N + 이동 N 이어도 FAIL)" -applied-no-restart
echo 'echo x; echo "n3-mr:/appl_mr 1 1 1 1% /appl"; exit 1' > "$VB/svr001/df.sh"; mt M-08 FAIL unmounted "df 가 실패하면 출력이 맞아도 OK 가 아님"

# M-13 : autofs 는 /appl 안으로 처음 들어갈 때 마운트한다(direct map). df 만으로는 autofs 자리만 보이므로
#        df 전에 /appl/. 에 한 번 들어가야 한다. 들어가기 전이면 autofs, 들어간 뒤면 NFS 를 보여 주는 가짜 df 로 확인
echo 'touch "$ROOT/appl_accessed"' > "$VB/svr001/ls.sh"
printf '%s\n' 'echo "Filesystem Size Used Avail Use% Mounted on"' \
    'if [ -f "$ROOT/appl_accessed" ]; then echo "n3-mr:/appl_mr 10T 1T 9T 10% /appl"; else echo "/etc/auto.appl 0 0 0 - /appl"; fi' > "$VB/svr001/df.sh"
rm -f "$VB/svr001/appl_accessed"; mt M-13 OK same "처음 접근 전엔 autofs 자리만 보이는 /appl"
[ "$(sed 's/ |.*//' "$WORK/dflog")" = "$(printf 'ls -d /appl/.\ndf -hP /appl')" ] &&
    ok "M-13 df 전에 ls -d /appl/. 로 한 번 접근해 마운트시키고 df 는 한 번만 실행" || ng "M-13 접근/df 순서 오류" "$(cat "$WORK/dflog")"
rm -f "$VB/svr001/ls.sh" "$VB/svr001/appl_accessed"

# M-09 : 응답 없음. 다른 노드의 결과는 나오고 gossh 출력이 남지 않는다 (실제 SSH 는 test_service.sh)
vfix svr002; napply svr002 "$CC" n3 MR; dfset svr002 n3-mr:/appl_mr
printf 'svr001\nsvr002\n' > "$WORK/h2.txt"
for kind in df getent; do
    if [ $kind = df ]; then
        printf '%s\n' 'echo $$ > "$ROOT/hang.pid"; trap "" TERM HUP INT; echo part; while :; do sleep 1; done' > "$VB/svr001/df.sh"
    else
        printf '%s\n' 'echo $$ > "$ROOT/hang.pid"; trap "" TERM HUP INT; while :; do sleep 1; done' > "$VB/svr001/getent.sh"; dfset svr001 10.9.9.9:/appl_mr
    fi
    n0="$(ls -d /tmp/ldap_mount.* 2>/dev/null | wc -l)"
    t0=$(date +%s); eck "$CC" n3 "$WORK/h2.txt" etc; el=$(( $(date +%s) - t0 ))
    sleep 0.5; pid="$(cat "$VB/svr001/hang.pid")"
    if [ "$ERC" = "2" ] && [ "$el" -ge 14 ] && [ "$el" -le 20 ] && [ "$(fld "$(cline svr001)" mount_reason)/$(fld "$(cline svr001)" mount)" = "timeout/FAIL" ] &&
       [ "$(fld "$(cline svr002)" status)" = "OK" ] && ! kill -0 "$pid" 2>/dev/null && [ "$(ls -d /tmp/ldap_mount.* 2>/dev/null | wc -l)" = "$n0" ]; then
        ok "M-09 $kind 가 SIGTERM 을 무시하고 끝나지 않음: 15초 뒤 FAIL(${el}초), 다른 노드는 OK, 프로세스와 임시파일이 남지 않음"
    else
        ng "M-09 $kind 응답 없음 처리 오류 (rc=$ERC, ${el}초)" "$EOUT"
    fi
done
# 신호를 받아도 죽지 않는 프로세스(D 상태 흉내: kill 을 아무 일도 하지 않게 바꿈)여도 기다리지 않는다
printf 'kill() { echo "kill $*" >> "%s/killlog"; }\n' "$WORK" > "$WORK/nokill.sh"; rm -f "$WORK/killlog"
printf '%s\n' 'echo $$ > "$ROOT/hang.pid"; trap "" TERM HUP INT; i=0; while [ $i -lt 40 ]; do i=$((i+1)); sleep 1; done' > "$VB/svr001/df.sh"
t0=$(date +%s); BASH_ENV="$WORK/nokill.sh" eck "$CC" n3 "$WORK/h1.txt" etc; el=$(( $(date +%s) - t0 )); pid="$(cat "$VB/svr001/hang.pid")"
kill -0 "$pid" 2>/dev/null && alive=1 || alive=0
if [ "$ERC" = "2" ] && [ "$el" -ge 14 ] && [ "$el" -le 20 ] && [ "$alive" = "1" ] && grep -q '^kill -KILL -- -[0-9]*$' "$WORK/killlog" &&
   [ "$(fld "$(cline svr001)" mount_reason)" = "timeout" ] && [ "$(ls -d /tmp/ldap_mount.* 2>/dev/null | wc -l)" = "$n0" ]; then
    ok "M-09 종료되지 않는 프로세스(D 상태 흉내)가 살아 있어도 ${el}초에 끝나고 임시파일을 지움"
else
    ng "M-09 종료되지 않는 프로세스를 기다림 (rc=$ERC, ${el}초, alive=$alive)" "$EOUT"
fi
kill -KILL "$pid" 2>/dev/null
echo 'exit 2' > "$VB/svr001/getent.sh"
# df 와 getent 의 시간은 합쳐서 15초다
printf '%s\n' 'sleep 8; echo h; echo "10.9.9.9:/appl_mr 1 1 1 1% /appl"' > "$VB/svr001/df.sh"; echo 'sleep 12' > "$VB/svr001/getent.sh"
t0=$(date +%s); eck "$CC" n3 "$WORK/h1.txt" etc; el=$(( $(date +%s) - t0 ))
[ "$el" -le 18 ] && [ "$(fld "$(cline svr001)" mount_reason)" = "timeout" ] && ok "M-09 df(8초)와 getent(12초)를 합쳐 15초까지만 기다림(${el}초)" || ng "M-09 공유 제한 시간 오류 (${el}초)" "$EOUT"
echo 'exit 2' > "$VB/svr001/getent.sh"

# M-10 : 긴 이름, 끝의 /, 서버/경로 형식. auto.appl 을 바꾸므로 파일 결과는 따로 보고 마운트만 확인한다
LONG="very-long-storage-server-name-0123456789.subdomain-abcdefghij.example.com"
appl() { printf "$1" > "$VB/svr001/etc/auto.appl"; }
appl "/appl\t-ro,hard\t$LONG:/vol/very/long/path/appl_mr\n"; dfset svr001 "$LONG:/vol/very/long/path/appl_mr"; mt M-10 OK same "긴 서버 이름과 경로"
appl '/appl\t-ro\tn3-mr:/appl_mr///\n';  dfset svr001 n3-mr:/appl_mr;   mt M-10 OK same "설정 경로 끝의 /"
appl '/appl\t-ro\tn3-mr:/appl_mr\n';     dfset svr001 n3-mr:/appl_mr/;  mt M-10 OK same "현재 경로 끝의 /"
appl '/appl n3-mr:/appl_mr\r\n';         dfset svr001 n3-mr:/appl_mr;   mt M-10 OK same "옵션 없는 줄과 CRLF"
appl '# /appl x:/y\n/appl2 -ro a:/b\n/applx a:/b\n/wappl -rw n3-mr:/wappl_mr\n/appl -ro n3-mr/appl_mr\n'; dfset svr001 n3-mr:/appl_mr; mt M-10 OK same "서버/경로 형식, 비슷한 이름의 줄과 주석"
[ "$(fld "$(cline svr001)" files)" = "OK" ] && ok "M-10 서버/경로 형식은 파일 비교도 OK" || ng "M-10 서버/경로 형식의 파일 비교 오류" "$EOUT"

# M-11 : 읽을 수 없는 형식. 재시작하지 않은 직후여도 FAIL 이고 df 를 실행하지 않는다
dfset svr001 n3-mr:/appl_mr
m11() { mt M-11 FAIL "$1" "$2" -applied-no-restart; [ ! -s "$WORK/dflog" ] || ng "M-11 $2: df 를 실행함" ""; }
rm -f "$VB/svr001/etc/auto.appl";                       m11 noappl "파일 없음"
appl '/wappl -rw n3-mr:/wappl_mr\n# /appl n3-mr:/x\n';   m11 noappl "/appl 줄 없음"
appl '/appl n3-mr:/appl_mr\n/appl n3-mr:/appl_mr\n';     m11 badappl "/appl 줄이 여러 개"
printf '%s\n' "$EOUT" | grep -q '줄이 여러 개' || ng "M-11 이유가 표시되지 않음" "$EOUT"
appl '/appl -ro n3-mr,n3-b:/appl_mr\n';                  m11 badappl "서버가 여러 대(쉼표)"
appl '/appl -ro n3-b:/appl_mr n3-mr:/appl_mr\n';         m11 badappl "서버가 여러 대(빈칸)"
appl '/appl -ro n3-mr(1):/appl_mr\n';                    m11 badappl "가중치 형식"
appl '/appl -ro n3-mr:/appl_$ARCH\n';                    m11 badappl "변수가 든 경로"
appl '/appl -ro\n';                                      m11 badappl "서버와 경로가 없음"
appl '/appl -ro n3-mr\n';                                m11 badappl "경로가 없음"
cp "$WORK/m_appl" "$VB/svr001/etc/auto.appl"

# M-12 : ldap_check.sh 단독 실행, 적용 dry-run, 적용, 롤백(dry-run 포함)은 df 를 실행하지 않는다
: > "$WORK/dflog"
export FAKE_DF_LOG="$WORK/dflog"
o1="$(PATH="$DFBIN:$PATH" LDAP_CONFIG="$CC" ROOT="$VB/svr001" bash "$CHECK" 2>&1)"
PATH="$DFBIN:$PATH" vrun m12a "$CC" n3 "$WORK/h1.txt" -appl-mode move -dry-run >/dev/null
PATH="$DFBIN:$PATH" vrun m12b "$CC" n3 "$WORK/h1.txt" -appl-mode inplace -restart >/dev/null
PATH="$DFBIN:$PATH" vrun m12c "$CC" n3 "$WORK/h1.txt" -rollback -dry-run >/dev/null
PATH="$DFBIN:$PATH" vrun m12d "$CC" n3 "$WORK/h1.txt" -rollback -no-restart >/dev/null
unset FAKE_DF_LOG
[ ! -s "$WORK/dflog" ] && [ "$o1" = "$(printf 'INFO\tLDAP\tn3\tMR')" ] &&
    ok "M-12 ldap_check.sh 단독 실행(한 줄 출력 유지), 적용·dry-run, 롤백은 df 를 실행하지 않음" || ng "M-12 df 를 실행함" "$o1
$(cat "$WORK/dflog")"

# 색 : 터미널에서만 쓰고 NO_COLOR 를 지킨다
if command -v script >/dev/null 2>&1; then
    rm -rf "$VB"; vfix svr001 zz1; napply svr001 "$CC" n3 MR; napply zz1 "$CC" n3 HPC; dfset svr001 old:/x; dfset zz1 n3-hpc:/appl_hpc
    printf 'svr001\nzz1\n' > "$WORK/h3.txt"; : > "$WORK/dflog"
    export FAKE_LOG="$WORK/fl_c" FAKE_IPS="$WORK/v_ips.txt" FAKE_BASE="$VB" FAKE_DF_LOG="$WORK/dflog"
    ccmd="PATH=$DFBIN:\$PATH $ENGINE -config $CC -infra n3 -assets $WORK/assets_v.txt -host-file $WORK/h3.txt -gossh $VIPGOSSH -root $VB/root -remote-path $WORK/node_apply.sh -check -check-script $CHECK -appl-file etc"
    c1="$(script -qec "$ccmd" /dev/null </dev/null)"; c2="$(script -qec "$ccmd -applied-no-restart" /dev/null </dev/null)"
    c3="$(NO_COLOR=1 script -qec "$ccmd" /dev/null </dev/null)"; c4="$(bash -c "$ccmd" 2>&1)"
    unset FAKE_LOG FAKE_IPS FAKE_BASE FAKE_DF_LOG
    E="$(printf '\033')"
    if printf '%s\n' "$c1" | grep -q "^$E\[31msvr001  *마운트 FAIL" && printf '%s\n' "$c1" | grep -q "^$E\[33mzz1  *OK .*기본 사이트 HPC 적용" &&
       printf '%s\n' "$c2" | grep -q "^$E\[33msvr001  *마운트 WARN" && ! printf '%s' "$c3$c4" | grep -q "$E" && printf '%s\n' "$c4" | grep -q '마운트 FAIL'; then
        ok "색: FAIL 빨간색, WARN·기본 사이트 노란색. 터미널이 아니거나 NO_COLOR 면 색 없음"
    else
        ng "색 표시 오류" "$(printf '%s\n' "$c1" "$c2" "$c3" | cat -v | head -40)"
    fi
else
    echo "  참고  script 명령이 없어 터미널 색은 시험하지 않았습니다"
fi

###############################################################################
echo
echo "=============================="
echo " PASS: $PASS   FAIL: $FAIL"
echo "=============================="
###############################################################################

[ "$FAIL" -gt 0 ] && exit 1
exit 0
