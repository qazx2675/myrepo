#!/usr/bin/env bash
###############################################################################
# test_check.sh — ldap_check.sh 단독 회귀 테스트
#
# 실제 장비도, 설정 엔진(ldap_setting)도 필요하지 않습니다.
# 손으로 만든 fixture /etc 트리를 ROOT 로 넘겨 판별·검사 결과를 확인합니다.
#
# 기준값은 ldap_config.conf.sample 의 zxcv 인프라입니다.
###############################################################################

set -u
cd "$(dirname "$0")" || exit 2

CHECK="./ldap_check.sh"
CONF="$(mktemp)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK" "$CONF"' EXIT

cp ldap_config.conf.sample "$CONF"

PASS=0
FAIL=0
ok() { PASS=$((PASS+1)); echo "  PASS  $1"; }
ng() { FAIL=$((FAIL+1)); echo "  FAIL  $1"; [ -n "${2:-}" ] && printf '%s\n' "$2" | sed 's/^/        /'; }

check() { LDAP_CONFIG="$CONF" ROOT="$1" bash "$CHECK" 2>&1; }

###############################################################################
# zxcv / a1 에 완전히 부합하는 정상 fixture
###############################################################################

URIS='ldap://10.10.1.20/ ldap://10.10.1.21/ ldap://10.10.1.22/'
DN='uid=svcaccount,ou=user,ou=system,dc=example,dc=com'
PW='CHANGE_ME_zxcv'

make_good()
{
    local d="$1"
    rm -rf "$d"; mkdir -p "$d/etc/openldap" "$d/etc/sssd"

    echo "Rocky Linux release 8.10 (Green Obsidian)" > "$d/etc/redhat-release"

    printf '# ldap.conf\nBASE dc=example,dc=com\nURI %s\nbinddn %s\nbindpw %s\n' \
        "$URIS" "$DN" "$PW" > "$d/etc/openldap/ldap.conf"

    printf '[ autofs ]\ntimeout = 300\nldap_uri = "%s"\n' "$URIS" > "$d/etc/autofs.conf"

    printf '<?xml version="1.0" ?>\n<autofs_ldap_sasl_conf\n    usetls="no"\n    tlsrequired="no"\n    authrequired="simple"\n    user="%s"\n    secret="%s"\n/>\n' \
        "$DN" "$PW" > "$d/etc/autofs_ldap_auth.conf"

    printf '[sssd]\ndomains = example.com\n\n[domain/example.com]\nid_provider = ldap\nldap_uri = %s\nldap_default_bind_dn = %s\nldap_default_authtok = %s\n' \
        "$URIS" "$DN" "$PW" > "$d/etc/sssd/sssd.conf"

    printf 'search example.com\nnameserver 10.10.1.10\nnameserver 10.10.1.11\n' > "$d/etc/resolv.conf"
    printf '# chrony\nserver 10.20.1.10 iburst\nserver 10.20.1.11 iburst\ndriftfile /var/lib/chrony/drift\n' > "$d/etc/chrony.conf"
    printf '/appl\t-ro,hard,tcp,vers=3\tasdf1:/appl1\n/wappl\t-rw,hard,tcp,vers=3\tasdf1:/wappl1\n' > "$d/etc/auto.appl"
    printf '# sudo-ldap\nuri %s\nsudoers_base ou=SUDOers,dc=example,dc=com\n' "$URIS" > "$d/etc/sudo-ldap.conf"
}

###############################################################################
echo "[1] 정상 노드는 INFO 한 줄만 나와야 한다"
###############################################################################

make_good "$WORK/good"
out="$(check "$WORK/good")"; rc=$?
if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tzxcv\ta1')" ]; then
    ok "정상 노드 → INFO 한 줄, exit 0"
else
    ng "정상 노드 판정 실패 (rc=$rc)" "$out"
fi

###############################################################################
echo "[2] DNS 만 다른 인프라 값이면 교차 검증에서 걸려야 한다"
###############################################################################

cp -a "$WORK/good" "$WORK/dns"
printf 'nameserver 10.10.2.10\nnameserver 10.10.2.11\n' > "$WORK/dns/etc/resolv.conf"
out="$(check "$WORK/dns")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "DNS 불일치 → FAIL 한 줄"
else
    ng "DNS 불일치를 잡지 못함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[3] auto.appl 만 다른 인프라 값이면 걸려야 한다"
###############################################################################

cp -a "$WORK/good" "$WORK/appl"
printf '/appl\t-rw,soft,intr\tqwer3:/appl3\n' > "$WORK/appl/etc/auto.appl"
out="$(check "$WORK/appl")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "auto.appl 혼재 → FAIL 한 줄"
else
    ng "auto.appl 혼재를 잡지 못함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[4] bindpw 만 틀리면 LDAP 축 판별이 실패해야 한다"
###############################################################################

cp -a "$WORK/good" "$WORK/pw"
sed -i 's|^bindpw .*|bindpw WRONG|' "$WORK/pw/etc/openldap/ldap.conf"
out="$(check "$WORK/pw")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "bindpw 불일치 → FAIL 한 줄"
else
    ng "bindpw 불일치를 잡지 못함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[5] URI 순서만 틀리면 ldap.conf 한 건만 FAIL 이어야 한다"
###############################################################################

cp -a "$WORK/good" "$WORK/ord"
sed -i 's|^URI .*|URI ldap://10.10.1.21/ ldap://10.10.1.20/ ldap://10.10.1.22/|' \
    "$WORK/ord/etc/openldap/ldap.conf"
out="$(check "$WORK/ord")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "URI 순서 오류 → FAIL 한 줄"
else
    ng "URI 순서 검사 오류 (rc=$rc)" "$out"
fi

###############################################################################
echo "[6] chrony 에 pool 줄이 남아 있으면 NTP 집합이 달라져 걸려야 한다"
###############################################################################

cp -a "$WORK/good" "$WORK/pool"
printf '# chrony\npool 2.pool.ntp.org iburst\nserver 10.20.1.10 iburst\nserver 10.20.1.11 iburst\n' \
    > "$WORK/pool/etc/chrony.conf"
out="$(check "$WORK/pool")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "잔존 pool 줄 감지"
else
    ng "잔존 pool 줄을 잡지 못함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[7] uri3=NONE 인프라(qwer)에서 a1/a4 를 storage 로 구분해야 한다"
###############################################################################

QURIS='ldap://10.10.2.20/ ldap://10.10.2.21/'
QPW='CHANGE_ME_qwer'
for S in a1:qwer1:/appl1 a4:qwer4:/appl4; do
    site="${S%%:*}"; rest="${S#*:}"; store="${rest%%:*}"; mnt="${rest#*:}"
    d="$WORK/q_$site"
    make_good "$d"
    printf '# ldap.conf\nURI %s\nbinddn %s\nbindpw %s\n' "$QURIS" "$DN" "$QPW" > "$d/etc/openldap/ldap.conf"
    printf '[ autofs ]\nldap_uri = "%s"\n' "$QURIS" > "$d/etc/autofs.conf"
    printf '<?xml version="1.0" ?>\n<autofs_ldap_sasl_conf user="%s" secret="%s" />\n' "$DN" "$QPW" \
        > "$d/etc/autofs_ldap_auth.conf"
    printf '[sssd]\n\n[domain/example.com]\nldap_uri = %s\nldap_default_bind_dn = %s\nldap_default_authtok = %s\n' \
        "$QURIS" "$DN" "$QPW" > "$d/etc/sssd/sssd.conf"
    printf 'nameserver 10.10.2.10\nnameserver 10.10.2.11\n' > "$d/etc/resolv.conf"
    printf 'server 10.20.2.10 iburst\nserver 10.20.2.11 iburst\n' > "$d/etc/chrony.conf"
    printf '/appl\t-rw,soft,intr\t%s:%s\n' "$store" "$mnt" > "$d/etc/auto.appl"
    printf 'uri %s\n' "$QURIS" > "$d/etc/sudo-ldap.conf"

    out="$(check "$d")"; rc=$?
    if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tqwer\t%s' "$site")" ]; then
        ok "qwer/$site (URI 순서가 a1·a4 동일) 판별"
    else
        ng "qwer/$site 판별 실패 (rc=$rc)" "$out"
    fi
done

###############################################################################
echo "[8] 설정 파일이 없으면 exit 2 여야 한다"
###############################################################################

out="$(LDAP_CONFIG=/nonexistent/x.conf bash "$CHECK" 2>&1)"; rc=$?
if [ "$rc" = "2" ]; then
    ok "설정 파일 부재 시 exit 2"
else
    ng "설정 파일 부재 처리 오류 (rc=$rc)" "$out"
fi

###############################################################################
echo "[9] sudo-ldap.conf 는 검사하지 않는다 (URI 가 어긋나도, 파일이 없어도 INFO)"
###############################################################################

cp -a "$WORK/good" "$WORK/sudo_bad"
printf 'uri ldap://10.10.1.21/ ldap://10.10.1.20/ ldap://10.10.1.22/\n' > "$WORK/sudo_bad/etc/sudo-ldap.conf"
out="$(check "$WORK/sudo_bad")"; rc=$?
if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tzxcv\ta1')" ]; then
    ok "sudo-ldap.conf URI 불일치여도 검사하지 않으므로 INFO"
else
    ng "sudo-ldap.conf 를 검사하고 있음 (rc=$rc)" "$out"
fi

cp -a "$WORK/good" "$WORK/sudo_none"
rm -f "$WORK/sudo_none/etc/sudo-ldap.conf"
out="$(check "$WORK/sudo_none")"; rc=$?
if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tzxcv\ta1')" ]; then
    ok "sudo-ldap.conf 없는 노드도 INFO"
else
    ng "sudo-ldap.conf 부재 처리 오류 (rc=$rc)" "$out"
fi

###############################################################################
echo "[10] ldap.conf 의 binddn/bindpw 는 소문자 키여야 한다 (대문자 키는 FAIL)"
###############################################################################

cp -a "$WORK/good" "$WORK/upkeys"
sed -i 's/^binddn /BINDDN /; s/^bindpw /BINDPW /' "$WORK/upkeys/etc/openldap/ldap.conf"
out="$(check "$WORK/upkeys")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "대문자 BINDDN/BINDPW → FAIL 한 줄"
else
    ng "대문자 키를 거르지 못함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[11] autofs_ldap_auth.conf 의 XML 값은 원래 값으로 되돌려 비교한다"
###############################################################################

# make_fx <디렉터리> <URI 줄> <binddn> <bindpw 원문> <autofs 용(XML) bindpw> <DNS들> <NTP들> <storage> <마운트>
make_fx()
{
    local d="$1" uris="$2" dn="$3" pw="$4" xpw="$5" dns="$6" ntp="$7" store="$8" mnt="$9" x
    rm -rf "$d"; mkdir -p "$d/etc/openldap" "$d/etc/sssd"
    echo "Rocky Linux release 8.10 (Green Obsidian)" > "$d/etc/redhat-release"
    printf '# ldap.conf\nURI %s\nbinddn %s\nbindpw %s\n' "$uris" "$dn" "$pw" > "$d/etc/openldap/ldap.conf"
    printf '[ autofs ]\nldap_uri = "%s"\n' "$uris" > "$d/etc/autofs.conf"
    printf '<?xml version="1.0" ?>\n<autofs_ldap_sasl_conf\n    user="%s"\n    secret="%s"\n/>\n' "$dn" "$xpw" > "$d/etc/autofs_ldap_auth.conf"
    printf '[sssd]\n\n[domain/example.com]\nldap_uri = %s\nldap_default_bind_dn = %s\nldap_default_authtok = %s\n' "$uris" "$dn" "$pw" > "$d/etc/sssd/sssd.conf"
    : > "$d/etc/resolv.conf"; for x in $dns; do echo "nameserver $x" >> "$d/etc/resolv.conf"; done
    : > "$d/etc/chrony.conf"; for x in $ntp; do echo "server $x iburst" >> "$d/etc/chrony.conf"; done
    printf '/appl\t-ro,hard,tcp,vers=3\t%s:%s\n' "$store" "$mnt" > "$d/etc/auto.appl"
}

XPW='a&b<c>d"e'"'"'f\g$h#i=j{dns1}k'
XPW_XML='a&amp;b&lt;c&gt;d&quot;e'"'"'f\g$h#i=j{dns1}k'
XCONF="$WORK/xm.conf"
cp ldap_config.conf.sample "$XCONF"
{
    echo
    echo "infra.xm.dns    = 10.80.1.1"
    echo "infra.xm.ntp    = 10.80.2.1"
    echo "infra.xm.uri1   = ldap://10.80.0.1/"
    echo "infra.xm.uri2   = ldap://10.80.0.2/"
    echo "infra.xm.binddn = $DN"
    printf 'infra.xm.bindpw = %s\n' "$XPW"
    echo "infra.xm.site.s1.uri_order  = uri1,uri2"
    echo "infra.xm.site.s1.storage    = xmstore"
    echo "infra.xm.site.s1.mountpoint = /applx"
} >> "$XCONF"
xcheck() { LDAP_CONFIG="$XCONF" ROOT="$1" bash "$CHECK" 2>&1; }

make_fx "$WORK/xm" 'ldap://10.80.0.1/ ldap://10.80.0.2/' "$DN" "$XPW" "$XPW_XML" "10.80.1.1" "10.80.2.1" xmstore /applx
out="$(xcheck "$WORK/xm")"; rc=$?
if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\txm\ts1')" ]; then
    ok "& < > \" ' \\ \$ # = {dns1} 가 든 bindpw 를 XML 로 바꿔 넣은 노드 → INFO"
else
    ng "XML 비밀번호 비교 실패 (rc=$rc)" "$out"
fi
make_fx "$WORK/xm_bad" 'ldap://10.80.0.1/ ldap://10.80.0.2/' "$DN" "$XPW" "${XPW_XML}2" "10.80.1.1" "10.80.2.1" xmstore /applx
out="$(xcheck "$WORK/xm_bad")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "autofs_ldap_auth.conf 의 비밀번호만 다르면 FAIL"
else
    ng "autofs 비밀번호 불일치를 잡지 못함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[12] 인프라에 순서가 없으면 공통 site.<사이트>.uri_order 를 쓴다"
###############################################################################

CCONF="$WORK/cm.conf"
sed 's/^site\.MR\.uri_order .*/site.MR.uri_order    = uri2,uri1,uri3/' ldap_config.conf.sample > "$CCONF"
{
    echo
    echo "infra.cm.dns    = 10.90.1.1"
    echo "infra.cm.ntp    = 10.90.2.1"
    echo "infra.cm.uri1   = ldap://10.90.0.1/"
    echo "infra.cm.uri2   = ldap://10.90.0.2/"
    echo "infra.cm.uri3   = ldap://10.90.0.3/"
    echo "infra.cm.binddn = $DN"
    echo "infra.cm.bindpw = CHANGE_ME_cm"
    echo "infra.cm.site.MR.storage    = cmstore"
    echo "infra.cm.site.MR.mountpoint = /applc"
} >> "$CCONF"
ccheck() { LDAP_CONFIG="$CCONF" ROOT="$1" bash "$CHECK" 2>&1; }

make_fx "$WORK/cm" 'ldap://10.90.0.2/ ldap://10.90.0.1/ ldap://10.90.0.3/' "$DN" CHANGE_ME_cm CHANGE_ME_cm "10.90.1.1" "10.90.2.1" cmstore /applc
out="$(ccheck "$WORK/cm")"; rc=$?
if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tcm\tMR')" ]; then
    ok "공통 순서(uri2,uri1,uri3)대로 설정된 노드 → INFO"
else
    ng "공통 순서 판정 실패 (rc=$rc)" "$out"
fi
make_fx "$WORK/cm_bad" 'ldap://10.90.0.1/ ldap://10.90.0.2/ ldap://10.90.0.3/' "$DN" CHANGE_ME_cm CHANGE_ME_cm "10.90.1.1" "10.90.2.1" cmstore /applc
out="$(ccheck "$WORK/cm_bad")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "공통 순서와 다른 URI 순서 → FAIL"
else
    ng "공통 순서 불일치를 잡지 못함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[13] DNS/NTP 가 같은 인프라가 둘이어도 DNS/NTP·LDAP·storage 가 모두 맞는 쪽을 고른다"
###############################################################################

DCONF="$WORK/dup.conf"
cp ldap_config.conf.sample "$DCONF"
{
    echo
    echo "infra.dup.dns    = 10.10.1.10, 10.10.1.11"
    echo "infra.dup.ntp    = 10.20.1.10, 10.20.1.11"
    echo "infra.dup.uri1   = ldap://10.70.0.1/"
    echo "infra.dup.uri2   = ldap://10.70.0.2/"
    echo "infra.dup.uri3   = NONE"
    echo "infra.dup.binddn = $DN"
    echo "infra.dup.bindpw = CHANGE_ME_dup"
    echo "infra.dup.site.a1.uri_order  = uri1,uri2"
    echo "infra.dup.site.a1.storage    = dupstore"
    echo "infra.dup.site.a1.mountpoint = /applx1"
} >> "$DCONF"
dcheck() { LDAP_CONFIG="$DCONF" ROOT="$1" bash "$CHECK" 2>&1; }

# dup 은 이름순으로 zxcv 보다 앞이라, DNS/NTP 만 보고 고르면 zxcv 노드가 틀리게 판정된다.
out="$(dcheck "$WORK/good")"; rc=$?
if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tzxcv\ta1')" ]; then
    ok "DNS/NTP 가 dup 과 같아도 zxcv 노드는 zxcv 로 판별"
else
    ng "zxcv 노드를 잘못 판정 (rc=$rc)" "$out"
fi
make_fx "$WORK/dupn" 'ldap://10.70.0.1/ ldap://10.70.0.2/' "$DN" CHANGE_ME_dup CHANGE_ME_dup "10.10.1.10 10.10.1.11" "10.20.1.10 10.20.1.11" dupstore /applx1
out="$(dcheck "$WORK/dupn")"; rc=$?
if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tdup\ta1')" ]; then
    ok "같은 DNS/NTP 의 dup 노드는 dup 으로 판별"
else
    ng "dup 노드를 잘못 판정 (rc=$rc)" "$out"
fi
make_fx "$WORK/dupmix" 'ldap://10.70.0.1/ ldap://10.70.0.2/' "$DN" CHANGE_ME_dup CHANGE_ME_dup "10.10.1.10 10.10.1.11" "10.20.1.10 10.20.1.11" asdf1 /appl1
out="$(dcheck "$WORK/dupmix")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$(printf 'FAIL\tLDAP\tUNDEFINED')" ]; then
    ok "DNS/NTP 는 같지만 LDAP 은 dup, storage 는 zxcv → FAIL"
else
    ng "섞인 노드를 잡지 못함 (rc=$rc)" "$out"
fi

###############################################################################
echo "[14] VIP 대역 : DNS 와 NTP 가 같은 묶음(기본값 또는 VIP 대역 하나)이면 정상, 섞이면 FAIL"
###############################################################################

# 샘플의 VIP 예(주석)를 켠 설정
VCONF="$WORK/vip.conf"
sed 's/^# \(infra\.zxcv\.vip\.\)/\1/' ldap_config.conf.sample > "$VCONF"
vcheck() { LDAP_CONFIG="$VCONF" ROOT="$1" bash "$CHECK" 2>&1; }
set_dnsntp()   # set_dnsntp <fixture> <DNS 들> <NTP 들>
{
    local d="$1" x
    { echo "search example.com"; for x in $2; do echo "nameserver $x"; done; } > "$d/etc/resolv.conf"
    { echo "# chrony"; for x in $3; do echo "server $x iburst"; done; echo "driftfile /var/lib/chrony/drift"; } > "$d/etc/chrony.conf"
}
DEF_D="10.10.1.10 10.10.1.11"; DEF_N="10.20.1.10 10.20.1.11"
V1_D="10.1.1.1 10.1.1.2 10.1.1.3"; V1_N="10.1.2.1 10.1.2.2 10.1.2.3"
V2_D="10.2.1.1 10.2.1.2 10.2.1.3"; V2_N="10.2.2.1 10.2.2.2 10.2.2.3"
want_ok="$(printf 'INFO\tLDAP\tzxcv\ta1')"; want_fail="$(printf 'FAIL\tLDAP\tUNDEFINED')"

v14=1
i=0
for tc in "$DEF_D|$DEF_N|0" "$V1_D|$V1_N|0" "$V2_D|$V2_N|0" \
          "$V1_D|$DEF_N|1" "$DEF_D|$V1_N|1" "$V1_D|$V2_N|1" "$V2_D|$V1_N|1" \
          "10.1.1.1 10.1.1.2|$V1_N|1" "$V1_D|10.1.2.1 10.1.2.2 10.1.2.3 10.1.2.4|1" "$V1_D $DEF_D|$V1_N|1"; do
    i=$((i+1)); IFS='|' read -r d n bad <<EOF
$tc
EOF
    make_good "$WORK/v14_$i"; set_dnsntp "$WORK/v14_$i" "$d" "$n"
    out="$(vcheck "$WORK/v14_$i")"; rc=$?
    if [ "$bad" = "0" ]; then [ "$rc" = "0" ] && [ "$out" = "$want_ok" ] || { v14=0; ng "V-14 정상이어야 함 ($d / $n)" "$out"; }
    else [ "$rc" = "1" ] && [ "$out" = "$want_fail" ] || { v14=0; ng "V-14 FAIL 이어야 함 ($d / $n)" "$out"; }
    fi
done
[ "$v14" = "1" ] && ok "DNS+NTP 가 기본값, vip1, vip2 중 같은 묶음이면 INFO 한 줄(exit 0), 섞이거나 일부만 맞거나 값이 더 있으면 FAIL(exit 1)"

# VIP 를 설정하지 않은 설정에서는 vip1 의 값은 어느 인프라에도 맞지 않는다.
make_good "$WORK/v14_n"; set_dnsntp "$WORK/v14_n" "$V1_D" "$V1_N"
out="$(check "$WORK/v14_n")"; rc=$?
if [ "$rc" = "1" ] && [ "$out" = "$want_fail" ]; then
    ok "VIP 가 설정되지 않은 설정(주석 예시)에서는 vip1 값이 FAIL"
else
    ng "VIP 를 설정하지 않았는데 vip1 값을 정상으로 봄 (rc=$rc)" "$out"
fi

# 다른 인프라가 같은 VIP 값을 써도 DNS/NTP·LDAP·storage 가 모두 맞는 인프라를 고른다. (vip 이름은 _ - 숫자도 가능)
cp "$VCONF" "$WORK/v14b.conf"
{
    echo
    echo "infra.dup.dns = 10.10.9.1"; echo "infra.dup.ntp = 10.20.9.1"
    echo "infra.dup.uri1 = ldap://10.70.0.1/"; echo "infra.dup.uri2 = ldap://10.70.0.2/"; echo "infra.dup.uri3 = NONE"
    echo "infra.dup.binddn = $DN"; echo "infra.dup.bindpw = CHANGE_ME_dup"
    echo "infra.dup.site.a1.uri_order = uri1,uri2"; echo "infra.dup.site.a1.storage = dupstore"; echo "infra.dup.site.a1.mountpoint = /applx1"
    echo "infra.dup.vip.v_2-b.net = 10.1.0.0/16"
    echo "infra.dup.vip.v_2-b.dns = 10.1.1.1, 10.1.1.2, 10.1.1.3"; echo "infra.dup.vip.v_2-b.ntp = 10.1.2.1, 10.1.2.2, 10.1.2.3"
} >> "$WORK/v14b.conf"
make_good "$WORK/v14_d"; set_dnsntp "$WORK/v14_d" "$V1_D" "$V1_N"
out="$(LDAP_CONFIG="$WORK/v14b.conf" ROOT="$WORK/v14_d" bash "$CHECK" 2>&1)"
make_fx "$WORK/v14_e" 'ldap://10.70.0.1/ ldap://10.70.0.2/' "$DN" CHANGE_ME_dup CHANGE_ME_dup "$V1_D" "$V1_N" dupstore /applx1
out2="$(LDAP_CONFIG="$WORK/v14b.conf" ROOT="$WORK/v14_e" bash "$CHECK" 2>&1)"
if [ "$out" = "$want_ok" ] && [ "$out2" = "$(printf 'INFO\tLDAP\tdup\ta1')" ]; then
    ok "다른 인프라가 같은 VIP DNS/NTP 를 써도 LDAP·storage 가 맞는 인프라로 판별 (zxcv, dup)"
else
    ng "같은 VIP 값을 쓰는 두 인프라의 판별 오류" "$out / $out2"
fi

###############################################################################
###############################################################################
echo "[15] storage 가 같은 사이트가 둘이면 mountpoint 와 URI 순서로 사이트를 고른다"
###############################################################################

SCONF="$WORK/ss.conf"
cp ldap_config.conf.sample "$SCONF"
{
    echo
    echo "infra.ss.dns    = 10.60.1.1"
    echo "infra.ss.ntp    = 10.60.1.1"
    echo "infra.ss.uri1   = ldap://10.60.0.1/"
    echo "infra.ss.uri2   = ldap://10.60.0.2/"
    echo "infra.ss.binddn = $DN"
    echo "infra.ss.bindpw = CHANGE_ME_ss"
    echo "infra.ss.site.s1.uri_order  = uri1,uri2"
    echo "infra.ss.site.s1.storage    = shst"
    echo "infra.ss.site.s1.mountpoint = /appl_a"
    echo "infra.ss.site.s2.uri_order  = uri2,uri1"
    echo "infra.ss.site.s2.storage    = shst"
    echo "infra.ss.site.s2.mountpoint = /appl_b"
} >> "$SCONF"
scheck() { LDAP_CONFIG="$SCONF" ROOT="$1" bash "$CHECK" 2>&1; }

make_fx "$WORK/ss1" 'ldap://10.60.0.1/ ldap://10.60.0.2/' "$DN" CHANGE_ME_ss CHANGE_ME_ss "10.60.1.1" "10.60.1.1" shst /appl_a
out="$(scheck "$WORK/ss1")"; rc=$?
if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tss\ts1')" ]; then
    ok "같은 storage, /appl_a 와 uri1,uri2 → s1"
else
    ng "같은 storage 사이트 판별 실패 (s1, rc=$rc)" "$out"
fi
make_fx "$WORK/ss2" 'ldap://10.60.0.2/ ldap://10.60.0.1/' "$DN" CHANGE_ME_ss CHANGE_ME_ss "10.60.1.1" "10.60.1.1" shst /appl_b
out="$(scheck "$WORK/ss2")"; rc=$?
if [ "$rc" = "0" ] && [ "$out" = "$(printf 'INFO\tLDAP\tss\ts2')" ]; then
    ok "같은 storage, /appl_b 와 uri2,uri1 → s2 (첫 사이트로 잘못 고르지 않음)"
else
    ng "같은 storage 사이트 판별 실패 (s2, rc=$rc)" "$out"
fi

echo
echo "=============================="
echo " PASS: $PASS   FAIL: $FAIL"
echo "=============================="
###############################################################################

[ "$FAIL" -gt 0 ] && exit 1
exit 0
