#!/bin/bash
###############################################################################
# test_service.sh — 재시작, mv_appl.sh, 마운트 확인을 컨테이너에서 시험 (podman 과 gossh 필요)
#
# 실제인 것 : OS 8, 9 의 systemd 와 systemctl, CentOS 6 의 bash 4.1·chkconfig, gossh/SSH, tcsh 로그인 셸
# 시험용인 것 : 서비스(autofs 등)는 sleep 만 하는 시험용 unit / init 스크립트, OS 6 의 service 명령, sss_cache, df, getent
#              OS 7 은 OS 8 컨테이너의 redhat-release 만 바꾼 것(systemctl 은 실제)
#
# ROOT 를 쓰지 않고 컨테이너의 /etc, /root 에 적용하므로 반드시 컨테이너 안에서만 실행한다.
# 만드는 것은 ipldap- 로 시작하는 컨테이너와 네트워크뿐이고 끝나면 모두 지운다.
# 호스트와 다른 컨테이너의 /etc, 서비스는 건드리지 않는다.
#
# 사용: (ldap_setting 에서) CGO_ENABLED=0 go build -o bin/ldap-config-engine ./cmd/ldap-config-engine 후 bash test_service.sh
# 환경변수: IMAGE6, IMAGE8, IMAGE9, GOSSH, TCSH (기본값은 아래)
###############################################################################

set -u
cd "$(dirname "$0")" || exit 2
HERE="$(pwd)"
TOP="$(cd .. && pwd)"
IMAGE6="${IMAGE6:-docker.io/library/centos:6}"
IMAGE8="${IMAGE8:-localhost/ldapdemo-node:8}"
IMAGE9="${IMAGE9:-localhost/ldapdemo-node:9}"
GOSSH="$(command -v "${GOSSH:-gossh}")"
TCSH="${TCSH:-/usr/bin/tcsh}"
ENGINE="$HERE/bin/ldap-config-engine"
NET=ipldap-snet
ALL="ipldap-s6 ipldap-s8 ipldap-s9 ipldap-smgr"

for need in podman ssh-keygen; do
    command -v "$need" >/dev/null 2>&1 || { echo "오류: $need 가 없습니다."; exit 2; }
done
[ -x "$ENGINE" ] || { echo "오류: $ENGINE 이 없습니다. 먼저 빌드하십시오."; exit 2; }
[ -x "$GOSSH" ] && [ -x "$TCSH" ] || { echo "오류: gossh 또는 tcsh 가 없습니다."; exit 2; }
for i in "$IMAGE6" "$IMAGE8" "$IMAGE9"; do
    podman image exists "$i" || { echo "오류: 이미지 $i 가 없습니다."; exit 2; }
done
for n in $ALL; do
    podman container exists "$n" && { echo "오류: 컨테이너 $n 이(가) 이미 있습니다. 직접 확인하고 지우십시오."; exit 2; }
done
podman network exists $NET && { echo "오류: 네트워크 $NET 이(가) 이미 있습니다."; exit 2; }

WORK="$(mktemp -d)"
cleanup()
{
    # shellcheck disable=SC2086
    podman rm -f -t 1 $ALL >/dev/null 2>&1
    podman network rm -f $NET >/dev/null 2>&1
    rm -rf "$WORK"
}
trap cleanup EXIT

PASS=0; FAIL=0
ok() { PASS=$((PASS+1)); echo "  PASS  $1"; }
ng() { FAIL=$((FAIL+1)); echo "  FAIL  $1"; [ -n "${2:-}" ] && printf '%s\n' "$2" | sed 's/^/        /'; }

###############################################################################
echo "[준비] 컨테이너"
###############################################################################

ssh-keygen -q -t rsa -N '' -f "$WORK/key"; chmod 600 "$WORK/key"
podman network create --subnet 172.29.93.0/24 $NET >/dev/null || exit 2
for v in 8 9; do
    eval "img=\$IMAGE$v"
    podman run -d --name ipldap-s$v --hostname s4n$v --network $NET --systemd=always --cap-add SYS_CHROOT --cap-add AUDIT_WRITE \
        --entrypoint /usr/lib/systemd/systemd "$img" >/dev/null || exit 2
done
podman run -d --name ipldap-s6 --hostname s4n6 --network $NET "$IMAGE6" sleep 3600 >/dev/null || exit 2
podman run -d --name ipldap-smgr --network $NET --entrypoint sleep --security-opt label=disable \
    -v "$TOP:/w:ro" -v "$WORK:/t" -v "$GOSSH:/usr/local/bin/gossh:ro" "$IMAGE8" 3600 >/dev/null || exit 2

cat > "$WORK/svc-log" <<'EOF'
#!/bin/bash
echo "$1" >> /var/log/svc.log
[ ! -e "/run/slow.$1" ] || sleep 8
[ ! -e "/run/fail.$1" ]
EOF
cat > "$WORK/sss_cache" <<'EOF'
#!/bin/bash
echo "sss_cache $*" >> /var/log/svc.log
EOF
# OS 6 의 service 흉내. 재시작한 데몬이 출력을 물고 계속 실행되는 것까지 흉내 낸다.
cat > "$WORK/service" <<'EOF'
#!/bin/bash
case "$2" in
    status) [ -e "/var/run/$1.up" ] ;;
    restart)
        echo "service $1 restart" >> /var/log/svc.log
        echo "Starting $1: some output"
        [ ! -e "/var/run/fail.$1" ] || exit 1
        sleep 45 &
        ;;
    *) exit 3 ;;
esac
EOF
chmod 755 "$WORK/svc-log" "$WORK/sss_cache" "$WORK/service"

for v in 8 9; do
    c=ipldap-s$v
    for f in svc-log:/usr/local/bin/svc-log sss_cache:/usr/sbin/sss_cache service:/usr/sbin/service; do podman cp "$WORK/${f%%:*}" "$c:${f#*:}"; done
    podman cp "$TCSH" $c:/usr/bin/tcsh
    # 호스트의 tcsh 가 쓰는 libcrypt 가 OS 9 이미지에 없으면 함께 넣는다
    podman exec $c test -e /usr/lib64/libcrypt.so.1 || podman cp "$(readlink -f /usr/lib64/libcrypt.so.1)" $c:/usr/lib64/libcrypt.so.1
    podman exec $c tcsh -c 'exit 0' || { echo "오류: $c 에서 tcsh 를 실행할 수 없습니다."; exit 2; }
    podman exec -i $c bash -c '
        mkdir -p /root/.ssh /run/sshd; chmod 700 /root/.ssh; cat > /root/.ssh/authorized_keys; chmod 600 /root/.ssh/authorized_keys
        i=0; until systemctl list-units >/dev/null 2>&1 || [ $i -ge 60 ]; do i=$((i+1)); sleep 0.5; done
        systemctl stop sshd 2>/dev/null; rm -f /run/nologin /var/run/nologin; ssh-keygen -A >/dev/null 2>&1; /usr/sbin/sshd; echo /usr/bin/tcsh >> /etc/shells
        mkdir -p /etc/init.d
        for s in autofs sssd nslcd ntpd chronyd; do
            printf "[Unit]\nDescription=test %s\nStartLimitIntervalSec=0\n[Service]\nExecStartPre=/usr/local/bin/svc-log %s\nExecStart=/usr/bin/sleep infinity\n[Install]\nWantedBy=multi-user.target\n" $s $s > /etc/systemd/system/$s.service
        done
        systemctl daemon-reload; systemctl enable autofs sssd nslcd ntpd chronyd >/dev/null 2>&1' < "$WORK/key.pub"
    echo "  ipldap-s$v: $(podman exec $c bash -c 'cat /etc/rocky-release; systemctl is-system-running; bash --version | head -1' | tr '\n' ' ')"
done
podman cp "$WORK/service" ipldap-s6:/sbin/service
podman exec ipldap-s6 bash -c '
    for s in autofs nslcd ntpd sssd chronyd; do
        printf "#!/bin/bash\n# chkconfig: 345 26 74\n# description: test\n" > /etc/init.d/$s; chmod 755 /etc/init.d/$s
        /sbin/chkconfig --add $s; /sbin/chkconfig $s on
    done'
echo "  ipldap-s6: $(podman exec ipldap-s6 bash -c 'cat /etc/redhat-release; bash --version | head -1; PATH=/usr/bin:/bin command -v service || echo "(기본 PATH 에는 service 없음)"' | tr '\n' ' ')"

# setup <컨테이너> <OS 버전> : 설정 파일을 처음 상태로 만들고 백업, 대기 파일, 기록을 지운다
setup()
{
    podman exec "$1" bash -c '
        rm -rf /etc/*.bak.* /etc/openldap /etc/sssd/* /etc/auto.appl* /root/*appl* /root/keep* /etc/autofs_ldap_auth.conf /run/fail.* /run/slow.* /var/run/fail.*
        mkdir -p /etc/openldap /etc/sssd
        rm -f /etc/redhat-release; echo "Test Linux release '"$2"'.9 (Test)" > /etc/redhat-release
        printf "URI ldap://old/\n" > /etc/openldap/ldap.conf
        printf "[domain/x]\nldap_uri = ldap://old/\n" > /etc/sssd/sssd.conf
        printf "uri ldap://old/\n" > /etc/nslcd.conf
        printf "[ autofs ]\nldap_uri = \"ldap://old/\"\n" > /etc/autofs.conf
        printf "server old iburst\n" | tee /etc/chrony.conf > /etc/ntp.conf
        printf "/appl\t-ro\toldstore:/applX\n" > /etc/auto.appl; chmod 640 /etc/auto.appl
        : > /var/log/svc.log'
}
# pcount <컨테이너> <문자열> : 명령행에 그 문자열이 있는 프로세스 수 (이미지에 pgrep 이 없어 /proc 을 읽음. 좀비는 명령행이 비어 세지 않음)
pcount() { podman exec -e PAT="$2" "$1" bash -c 'n=0; for f in /proc/[0-9]*/cmdline; do [ "$f" = "/proc/$$/cmdline" ] && continue; c="$(tr "\0" " " < "$f" 2>/dev/null)"; case "$c" in *"$PAT"*) n=$((n+1)) ;; esac; done; echo $n'; }
calls() { podman exec "$1" bash -c 'tr "\n" "," < /var/log/svc.log; : > /var/log/svc.log'; }
incont() { local c="$1"; shift; podman exec "$c" env PATH=/usr/local/bin:/usr/bin:/bin bash -c "$*" 2>&1; }
# gen <출력 파일> <s4 접두사> <s4.services> <엔진 옵션...>
gen()
{
    local out="$1" pre="$2" svcs="$3"; shift 3
    sed -e '/^s4\./d' conf/ldap_config.conf.sample > "$WORK/gconf"
    printf 's4.enabled = true\ns4.prefix = %s\ns4.services = %s\n' "$pre" "$svcs" >> "$WORK/gconf"
    "$ENGINE" -config "$WORK/gconf" -infra zxcv -site a1 -print-script "$@" > "$out"
}
# push_run <컨테이너> <스크립트> : sbin 이 없는 기본 PATH 로 실행한다
push_run() { podman exec -i "$1" env PATH=/usr/local/bin:/usr/bin:/bin bash -c 'cat > /tmp/node.sh; bash /tmp/node.sh; rc=$?; rm -f /tmp/node.sh; exit $rc' < "$2" 2>&1; }
gen "$WORK/ap_r" zz nslcd,ntp -appl-mode inplace -restart
gen "$WORK/ap_m" zz nslcd,ntp -appl-mode move
gen "$WORK/ap_n" zz nslcd,ntp -appl-mode inplace
"$ENGINE" -rollback -print-script > "$WORK/rb"
"$ENGINE" -rollback -no-restart -print-script > "$WORK/rb_nr"

###############################################################################
echo "[A-03] OS 6/7/8/9 와 s4.services 조합 : 정해진 서비스만 정해진 명령으로 재시작"
###############################################################################

MODERN="autofs,sss_cache -E,sssd,chronyd,"
a03()   # a03 <컨테이너> <OS> <스크립트> <기대 호출> <이름>
{
    local out rc got out2 got2
    setup "$1" "$2"
    out="$(push_run "$1" "$3")"; rc=$?; got="$(calls "$1")"
    out2="$(push_run "$1" "$3")"; got2="$(calls "$1")"      # 바뀐 파일이 없어도 재시작한다
    if [ "$rc" = "0" ] && [ "$got" = "$4" ] && [ "$got2" = "$4" ] && printf '%s\n' "$out2" | grep -q '^RESULT|.*|NOCHANGE|' &&
       [ "$(printf '%s\n' "$out" | grep -c '^APPLY|RESTARTED|')" = "3" ]; then
        ok "A-03 $5: $got (바뀐 파일이 없어도 같음)"
    else
        ng "A-03 $5: 기대 $4, 실제 $got / $got2 (rc=$rc)" "$out"
    fi
}
a03 ipldap-s8 8 "$WORK/ap_r" "$MODERN" "OS 8 (실제 systemctl)"
a03 ipldap-s9 9 "$WORK/ap_r" "$MODERN" "OS 9 (실제 systemctl)"
a03 ipldap-s8 7 "$WORK/ap_r" "autofs,nslcd,ntpd," "OS 7 흉내 (실제 systemctl)"
a03 ipldap-s6 6 "$WORK/ap_r" "service autofs restart,service nslcd restart,service ntpd restart," "CentOS 6 (실제 chkconfig, 흉내 service)"
for combo in "nslcd,ntp|autofs,nslcd,ntpd," "nslcd|autofs,nslcd,chronyd," "ntp|autofs,sss_cache -E,sssd,ntpd," "|$MODERN"; do
    gen "$WORK/ap_s4" s4 "${combo%%|*}" -appl-mode inplace -restart
    a03 ipldap-s8 8 "$WORK/ap_s4" "${combo#*|}" "OS 8 + s4 (s4.services=${combo%%|*})"
done
gen "$WORK/ap_s4" s4 "nslcd,ntp" -appl-mode inplace -restart
a03 ipldap-s9 9 "$WORK/ap_s4" "autofs,nslcd,ntpd," "OS 9 + s4 (s4.services=nslcd,ntp)"

# 건너뛰기 : 없는 서비스, 꺼져 있고 자동 시작도 아닌 서비스. 꺼져 있어도 자동 시작이거나, 켜져 있으면 재시작
setup ipldap-s8 8
podman exec ipldap-s8 bash -c 'mv /etc/systemd/system/chronyd.service /root/keep.unit; systemctl disable -q sssd; systemctl stop sssd chronyd autofs 2>/dev/null; systemctl daemon-reload; : > /var/log/svc.log'
out="$(push_run ipldap-s8 "$WORK/ap_r")"; rc=$?; g1="$(calls ipldap-s8)"
podman exec ipldap-s8 bash -c 'systemctl start sssd; : > /var/log/svc.log'
push_run ipldap-s8 "$WORK/ap_r" >/dev/null; g2="$(calls ipldap-s8)"
podman exec ipldap-s8 bash -c 'mv /root/keep.unit /etc/systemd/system/chronyd.service; systemctl daemon-reload; systemctl enable -q sssd chronyd'
if [ "$rc" = "0" ] && [ "$g1" = "autofs," ] && [ "$g2" = "autofs,sss_cache -E,sssd," ] &&
   printf '%s\n' "$out" | grep -qxF 'APPLY|SKIP-RESTART|chronyd (설치되지 않음)' && printf '%s\n' "$out" | grep -qxF 'APPLY|SKIP-RESTART|sssd (꺼져 있고 자동 시작도 아님)'; then
    ok "A-03 OS 8: 없는 서비스와 꺼져 있고 자동 시작도 아닌 서비스(sss_cache 포함)는 건너뛰고 표시, 꺼진 자동 시작·켜진 수동 서비스는 재시작"
else
    ng "A-03 OS 8 건너뛰기 오류 (rc=$rc, $g1 / $g2)" "$out"
fi
setup ipldap-s6 6
podman exec ipldap-s6 bash -c 'mv /etc/init.d/ntpd /root/keep.init; /sbin/chkconfig nslcd off'
out="$(push_run ipldap-s6 "$WORK/ap_r")"; rc=$?; g1="$(calls ipldap-s6)"
podman exec ipldap-s6 touch /var/run/nslcd.up
push_run ipldap-s6 "$WORK/ap_r" >/dev/null; g2="$(calls ipldap-s6)"
podman exec ipldap-s6 bash -c 'rm -f /var/run/nslcd.up; mv /root/keep.init /etc/init.d/ntpd; /sbin/chkconfig nslcd on'
if [ "$rc" = "0" ] && [ "$g1" = "service autofs restart," ] && [ "$g2" = "service autofs restart,service nslcd restart," ] &&
   printf '%s\n' "$out" | grep -qxF 'APPLY|SKIP-RESTART|ntpd (설치되지 않음)' && printf '%s\n' "$out" | grep -qxF 'APPLY|SKIP-RESTART|nslcd (꺼져 있고 자동 시작도 아님)'; then
    ok "A-03 CentOS 6: 실제 chkconfig 로 건너뛰기 판단, 켜져 있으면 재시작"
else
    ng "A-03 CentOS 6 건너뛰기 오류 (rc=$rc, $g1 / $g2)" "$out"
fi

# 재시작 실패는 나머지를 재시작한 뒤 FAIL. 파일 적용 실패는 아무것도 재시작하지 않음. 재시작 N 은 호출 없음
setup ipldap-s8 8; podman exec ipldap-s8 touch /run/fail.autofs
out="$(push_run ipldap-s8 "$WORK/ap_r")"; rc=$?; g1="$(calls ipldap-s8)"
setup ipldap-s8 8; podman exec ipldap-s8 rm -f /etc/autofs.conf
push_run ipldap-s8 "$WORK/ap_r" > "$WORK/o2"; rc2=$?; g2="$(calls ipldap-s8)"
setup ipldap-s8 8
push_run ipldap-s8 "$WORK/ap_n" >/dev/null; rc3=$?; push_run ipldap-s8 "$WORK/rb_nr" >/dev/null; g3="$(calls ipldap-s8)"
if [ "$rc/$rc2/$rc3" = "1/1/0" ] && [ "$g1" = "$MODERN" ] && [ -z "$g2$g3" ] && printf '%s\n' "$out" | grep -q '^APPLY|FAIL|서비스 재시작 실패: autofs$' &&
   printf '%s\n' "$out" | grep -q '^RESULT|.*|FAIL|' && grep -q 'SKIP-RESTART|autofs sssd chronyd (파일 적용에 실패' "$WORK/o2"; then
    ok "재시작 실패는 FAIL, 파일 적용 실패는 재시작 0회 + FAIL, 재시작 N 과 -no-restart 롤백은 호출 0회"
else
    ng "재시작 실패/파일 실패 처리 오류 ($rc/$rc2/$rc3, [$g1] [$g2] [$g3])" "$out"
fi
# ROOT 가 있으면 systemctl 이 있어도 재시작하지 않는다
podman exec ipldap-s8 bash -c 'rm -rf /tmp/rt; mkdir -p /tmp/rt; cp -a --parents /etc/redhat-release /etc/openldap /etc/sssd /etc/autofs.conf /etc/chrony.conf /etc/resolv.conf /etc/auto.appl /tmp/rt'
podman exec -i -e ROOT=/tmp/rt ipldap-s8 bash -c 'cat > /tmp/n.sh; bash /tmp/n.sh' < "$WORK/ap_r" > "$WORK/o3" 2>&1; rc=$?; g1="$(calls ipldap-s8)"
[ "$rc" = "0" ] && [ -z "$g1" ] && [ "$(grep -c 'SKIP-RESTART.*ROOT=/tmp/rt' "$WORK/o3")" = "3" ] &&
    ok "ROOT 를 쓰면 실제 systemctl 이 있는 노드에서도 호출 0회" || ng "ROOT 인데 재시작함 (rc=$rc, $g1)" "$(cat "$WORK/o3")"

# 롤백 : 되돌린 파일의 서비스만, OS 에 맞는 명령으로
setup ipldap-s6 6; push_run ipldap-s6 "$WORK/ap_n" >/dev/null
out="$(push_run ipldap-s6 "$WORK/rb")"; rc=$?; g1="$(calls ipldap-s6)"
push_run ipldap-s6 "$WORK/rb" >/dev/null; g2="$(calls ipldap-s6)"
setup ipldap-s8 8; push_run ipldap-s8 "$WORK/ap_n" >/dev/null; push_run ipldap-s8 "$WORK/rb" >/dev/null; g3="$(calls ipldap-s8)"
if [ "$rc" = "0" ] && [ "$g1" = "service nslcd restart,service autofs restart,service ntpd restart," ] && [ -z "$g2" ] && [ "$g3" = "sss_cache -E,sssd,autofs,chronyd," ]; then
    ok "롤백: OS 6 은 service, OS 8 은 systemctl 로 되돌린 파일의 서비스만 재시작(다시 롤백하면 0회)"
else
    ng "롤백 재시작 오류 (rc=$rc, [$g1] [$g2] [$g3])" "$out"
fi

###############################################################################
echo "[A-04, A-05] mv_appl.sh : 원복과 재시작, 실패 후 다시 실행, 중간에 끊김"
###############################################################################

NEWA="$(printf '/appl\t-ro,hard,tcp,vers=3\tasdf1:/appl1')"
for t in "ipldap-s8 8 $MODERN" "ipldap-s9 9 $MODERN" "ipldap-s8 7 autofs,nslcd,ntpd," "ipldap-s6 6 service autofs restart,service nslcd restart,service ntpd restart,"; do
    c="${t%% *}"; rest="${t#* }"; os="${rest%% *}"; want="${rest#* }"
    n="OS $os ($(podman exec "$c" bash -c 'echo bash ${BASH_VERSION%%(*}'))"

    # 정상 : /root 의 다른 파일은 그대로, mv_appl.sh 만 삭제
    setup "$c" "$os"
    incont "$c" 'mkdir "/root/keep d" /root/mv_appl.sh.d; for f in mv_appl.sh.bak mv_appl.shx xmv_appl.sh auto.appl2 "keep d/mv_appl.sh" "keep *" .keep_appl; do echo "$f" > "/root/$f"; done'
    push_run "$c" "$WORK/ap_m" >/dev/null; g0="$(calls "$c")"
    L1="$(incont "$c" 'cd /root; find . -not -path "./.ssh*" | LC_ALL=C sort; find . -type f -not -name auto.appl -not -path "./mv_appl.sh" -not -path "./.ssh*" -exec cksum {} + | LC_ALL=C sort')"
    out="$(incont "$c" 'cp /root/mv_appl.sh /tmp/old_mv.sh; bash /root/mv_appl.sh')"; rc=$?; g1="$(calls "$c")"
    L2="$(incont "$c" 'cd /root; find . -not -path "./.ssh*" | LC_ALL=C sort; find . -type f -not -path "./.ssh*" -exec cksum {} + | LC_ALL=C sort')"
    st="$(incont "$c" 'stat -c %a /etc/auto.appl; cat /etc/auto.appl | head -1')"
    incont "$c" 'bash /root/mv_appl.sh' >/dev/null; rc2=$?
    out3="$(incont "$c" 'bash /tmp/old_mv.sh')"; rc3=$?; g3="$(calls "$c")"
    if [ "$rc" = "0" ] && [ "$rc2" = "127" ] && [ "$rc3" = "1" ] && [ -z "$g0$g3" ] && [ "$g1" = "$want" ] && [ "$st" = "640
$NEWA" ] && [ "$(printf '%s\n' "$L1" | grep -vxF -e ./auto.appl -e ./mv_appl.sh)" = "$L2" ] && printf '%s\n' "$out" | grep -q '^RESULT|.*|OK|mv_appl$'; then
        ok "A-04 $n: 원복 + 재시작($g1), /root 에서 auto.appl(이동)과 mv_appl.sh(삭제)만 없어짐. 다시 실행하거나 사본을 실행해도 변경·재시작 없음"
    else
        ng "A-04 $n 오류 ($rc/$rc2/$rc3, [$g0] [$g1] [$g3], $st)" "$out
$out3
$(diff <(printf '%s\n' "$L1") <(printf '%s\n' "$L2"))"
    fi
    incont "$c" 'rm -rf "/root/keep d" /root/mv_appl.sh.* /root/mv_appl.shx /root/xmv_appl.sh "/root/keep *" /root/.keep_appl /root/auto.appl2' >/dev/null
    out="$(push_run "$c" "$WORK/rb_nr")"
    [ "$(incont "$c" 'cat /etc/auto.appl; stat -c %a /etc/auto.appl; ls /root/mv_appl.sh /root/auto.appl 2>/dev/null')" = "$(printf '/appl\t-ro\toldstore:/applX\n640')" ] &&
        ok "A-07 $n: 이동 → mv_appl.sh → 롤백하면 처음 auto.appl(내용, 권한)" || ng "A-07 $n: 원복 뒤 롤백 오류" "$out"

    # 이동 실패 : 재시작하지 않고, 파일은 그대로. 고친 뒤 다시 실행하면 성공. 기존 /etc/auto.appl 은 백업
    setup "$c" "$os"; push_run "$c" "$WORK/ap_m" >/dev/null
    incont "$c" 'echo other > /etc/auto.appl; printf "#!/bin/bash\nexit 1\n" > /usr/local/bin/mv; chmod 755 /usr/local/bin/mv'
    out="$(incont "$c" 'bash /root/mv_appl.sh')"; rc=$?; g1="$(calls "$c")"
    s1="$(incont "$c" 'cat /etc/auto.appl; ls /root/auto.appl /root/mv_appl.sh; rm -f /usr/local/bin/mv')"
    out2="$(incont "$c" 'bash /root/mv_appl.sh')"; rc2=$?; g2="$(calls "$c")"
    s2="$(incont "$c" 'head -1 /etc/auto.appl; sort -u /etc/auto.appl.before_mv_appl.*; ls /root/mv_appl.sh /root/auto.appl 2>/dev/null')"
    if [ "$rc/$rc2" = "1/0" ] && [ -z "$g1" ] && [ "$g2" = "$want" ] && [ "$s1" = "other
/root/auto.appl
/root/mv_appl.sh" ] && [ "$s2" = "$NEWA
other" ]; then
        ok "A-05 $n: 이동 실패 때 재시작 없이 멈추고 파일 유지, 다시 실행하면 성공(기존 파일은 백업)"
    else
        ng "A-05 $n 이동 실패 처리 오류 ($rc/$rc2, [$g1] [$g2])" "$out
$s1
$out2
$s2"
    fi

    # 재시작 실패 : 스크립트를 남기고, 다시 실행하면 재시작만. /etc/auto.appl 이 바뀌었으면 중단
    setup "$c" "$os"; push_run "$c" "$WORK/ap_m" >/dev/null
    incont "$c" 'touch /run/fail.autofs /var/run/fail.autofs'
    out="$(incont "$c" 'bash /root/mv_appl.sh')"; rc=$?; g1="$(calls "$c")"
    s1="$(incont "$c" 'stat -c "%i %Y" /etc/auto.appl; ls /etc/auto.appl*; ls /root/*appl*')"
    incont "$c" 'rm -f /run/fail.autofs /var/run/fail.autofs; cp -p /etc/auto.appl /tmp/a; echo x >> /etc/auto.appl'
    out2="$(incont "$c" 'bash /root/mv_appl.sh')"; rc2=$?; g2="$(calls "$c")"
    incont "$c" 'cat /tmp/a > /etc/auto.appl; touch -r /tmp/a /etc/auto.appl; echo mine > /root/auto.appl'
    out3="$(incont "$c" 'bash /root/mv_appl.sh')"; rc3=$?; g3="$(calls "$c")"; m="$(incont "$c" 'cat /root/auto.appl; rm -f /root/auto.appl')"
    out4="$(incont "$c" 'cat /dev/null; bash /root/mv_appl.sh')"; rc4=$?; g4="$(calls "$c")"
    s4="$(incont "$c" 'stat -c "%i %Y" /etc/auto.appl; ls /etc/auto.appl*; ls /root/*appl* 2>/dev/null')"
    if [ "$rc/$rc2/$rc3/$rc4" = "1/1/1/0" ] && [ "$g1" = "$want" ] && [ -z "$g2$g3" ] && [ "$g4" = "$want" ] && [ "$m" = "mine" ] &&
       [ "$s1" = "$s4
/root/mv_appl.sh" ] && printf '%s\n' "$out4" | grep -q 'MVAPPL|SAME|'; then
        ok "A-05 $n: 재시작 실패 때 스크립트를 남기고 다음 실행은 재시작만. /etc 파일이 바뀌었거나 /root 에 다른 파일이 있으면 변경 없이 중단"
    else
        ng "A-05 $n 재시작 실패 처리 오류 ($rc/$rc2/$rc3/$rc4, [$g1] [$g2] [$g3] [$g4] $m)" "$out
$s1
$out2
$out3
$out4
$s4"
    fi

    # 중간에 끊김(SIGKILL) : 옮기기 직전, 옮긴 직후. 다시 실행하면 이어서 끝난다
    t5=1
    for when in before after; do
        setup "$c" "$os"; push_run "$c" "$WORK/ap_m" >/dev/null
        incont "$c" "echo other > /etc/auto.appl; printf '#!/bin/bash\n[ $when = after ] && /bin/mv \"\$@\"\nkill -KILL \$PPID\n' > /usr/local/bin/mv; chmod 755 /usr/local/bin/mv"
        out="$(incont "$c" 'bash /root/mv_appl.sh; echo rc=$?; rm -f /usr/local/bin/mv; ls /root/mv_appl.sh')"; g1="$(calls "$c")"
        out2="$(incont "$c" 'bash /root/mv_appl.sh')"; rc2=$?; g2="$(calls "$c")"
        s2="$(incont "$c" 'head -1 /etc/auto.appl; sort -u /etc/auto.appl.before_mv_appl.*; ls /root/mv_appl.sh /root/auto.appl 2>/dev/null')"
        if ! printf '%s\n' "$out" | grep -q '^rc=137$' || ! printf '%s\n' "$out" | grep -q '^/root/mv_appl.sh$' || [ -n "$g1" ] || [ "$rc2" != "0" ] || [ "$g2" != "$want" ] || [ "$s2" != "$NEWA
other" ]; then
            t5=0; ng "A-05 $n 옮기기 $when 에 끊긴 경우 (rc=$rc2, [$g1] [$g2])" "$out
$out2
$s2"
        fi
    done
    [ "$t5" = "1" ] && ok "A-05 $n: 옮기기 직전·직후에 SIGKILL 로 끊겨도 스크립트가 남고 다시 실행하면 성공"

    # 적용(이동) 중에 끊김 : mv 를 n 번째 호출할 때마다(실행 전/후) 끊어도 auto.appl 이 사라지지 않고, 다시 적용·롤백된다
    t6=1
    for k in 1 2; do for when in before after; do
        setup "$c" "$os"
        incont "$c" "rm -f /tmp/n; printf '#!/bin/bash\necho x >> /tmp/n; if [ \$(wc -l < /tmp/n) = $k ]; then [ $when = after ] && /bin/mv \"\$@\"; kill -KILL \$PPID; else /bin/mv \"\$@\"; fi\n' > /tmp/mvstub; chmod 755 /tmp/mvstub"
        # 이동 단계의 mv 만 세도록, 새로 만드는 autofs_ldap_auth.conf 는 먼저 만들어 둔다
        incont "$c" 'echo x > /etc/autofs_ldap_auth.conf; cp /tmp/mvstub /usr/local/bin/mv'
        push_run "$c" "$WORK/ap_m" > "$WORK/o6"
        s1="$(incont "$c" 'rm -f /usr/local/bin/mv; cat /etc/auto.appl')"
        sleep 1
        out2="$(push_run "$c" "$WORK/ap_m")"; rc2=$?
        s2="$(incont "$c" 'head -1 /root/auto.appl; ls /etc/auto.appl 2>/dev/null; bash -n /root/mv_appl.sh && echo good')"
        push_run "$c" "$WORK/rb_nr" >/dev/null
        s3="$(incont "$c" 'cat /etc/auto.appl; ls /root/auto.appl /root/mv_appl.sh 2>/dev/null')"
        old="$(printf '/appl\t-ro\toldstore:/applX')"
        if grep -q '^RESULT' "$WORK/o6" || [ "$s1" != "$old" ] || [ "$rc2" != "0" ] || [ "$s2" != "$NEWA
good" ] || [ "$s3" != "$old" ]; then
            t6=0; ng "$n 적용 중 $k 번째 mv $when 에 끊긴 경우 (rc=$rc2)" "$(cat "$WORK/o6")
[$s1]
$out2
[$s2]
[$s3]"
        fi
    done; done
    [ "$t6" = "1" ] && ok "$n: 이동 적용 중 4곳에서 SIGKILL 로 끊겨도 기존 auto.appl 이 남고, 다시 적용하고 롤백할 수 있음"
done

# 재시작 도중(systemctl 실행 중)에 끊김
setup ipldap-s8 8; push_run ipldap-s8 "$WORK/ap_m" >/dev/null
podman exec ipldap-s8 touch /run/slow.autofs
incont ipldap-s8 'bash /root/mv_appl.sh & p=$!; sleep 3; kill -KILL $p; wait $p' >/dev/null
s1="$(incont ipldap-s8 'ls /root/mv_appl.sh; head -1 /etc/auto.appl; rm -f /run/slow.autofs; sleep 6; : > /var/log/svc.log')"
out="$(incont ipldap-s8 'bash /root/mv_appl.sh')"; rc=$?; g1="$(calls ipldap-s8)"
[ "$s1" = "/root/mv_appl.sh
$NEWA" ] && [ "$rc" = "0" ] && [ "$g1" = "$MODERN" ] && printf '%s\n' "$out" | grep -q 'MVAPPL|SAME|' &&
    ok "A-05 재시작 도중에 SIGKILL 로 끊겨도 다시 실행하면 재시작만 하고 끝남" || ng "A-05 재시작 중 끊김 오류 (rc=$rc, [$g1])" "$s1
$out"

###############################################################################
echo "[gossh] 실제 gossh/SSH : 이동, 안내된 원복 명령, 체크, 접속이 남지 않음 (bash, tcsh)"
###############################################################################

ipof() { podman inspect "$1" --format "{{(index .NetworkSettings.Networks \"$NET\").IPAddress}}"; }
podman exec ipldap-smgr bash -c "printf '$(ipof ipldap-s8) svr8\n$(ipof ipldap-s9) svr9\n' >> /etc/hosts; mkdir -p /root/.ssh; cp /t/key /root/.ssh/id_rsa; chmod 600 /root/.ssh/id_rsa"
cp conf/ldap_config.conf.sample "$WORK/conf"; echo 's4.enabled = false' >> "$WORK/conf"
sed -i '/^s4\.enabled *= *true/d' "$WORK/conf"
printf 'svr8\ta1\nsvr9\ta1\n' > "$WORK/as"; printf 'svr8\nsvr9\n' > "$WORK/hosts"
eng() { podman exec ipldap-smgr timeout 90 /w/ldap_setting/bin/ldap-config-engine -config /t/conf -infra zxcv -assets /t/as -host-file /t/hosts \
        -gossh /usr/local/bin/gossh -i /t/key -t 8 "$@" 2>&1; }
chk() { eng -check -check-script /w/ldap_check/ldap_check.sh "$@"; }
fld() { printf '%s\n' "$1" | grep "^CHECK|$2|" | tr '|' '\n' | sed -n "s/^$3=//p"; }
# 시험용 df : /run/df.out 을 출력하고, /run/df.hang 이 있으면 SIGTERM 을 무시하고 끝나지 않는다
cat > "$WORK/df" <<'EOF'
#!/bin/bash
echo "df $*" >> /var/log/df.log
if [ -e /run/df.hang ]; then echo $$ > /run/df.pid; trap "" TERM HUP INT; while :; do sleep 1; done; fi
# /run/df.first 가 있으면 한 번만 그 내용을 보여 주고 지운다 (autofs 재시작 직후 첫 df 흉내)
if [ -e /run/df.first ]; then echo "Filesystem Size Used Avail Use% Mounted on"; cat /run/df.first; rm -f /run/df.first; exit 0; fi
echo "Filesystem Size Used Avail Use% Mounted on"; cat /run/df.out
EOF
chmod 755 "$WORK/df"
for c in ipldap-s8 ipldap-s9; do podman cp "$WORK/df" $c:/usr/local/bin/df; done
dfout() { podman exec "$1" bash -c "echo '$2 10T 1T 9T 10% /appl' > /run/df.out; rm -f /run/df.hang /run/df.first; : > /var/log/df.log"; }

for SH in /bin/bash /usr/bin/tcsh; do
    for c in ipldap-s8 ipldap-s9; do podman exec $c usermod -s $SH root; done
    echo "  로그인 셸: $(podman exec ipldap-s8 getent passwd root | cut -d: -f7), PATH: $(podman exec ipldap-smgr gossh -script -w /t/hosts -u root -i /t/key 'printenv PATH' 2>/dev/null | head -1)"
    for c in "ipldap-s8 8" "ipldap-s9 9"; do setup ${c% *} ${c#* }; dfout ${c% *} asdf1:/appl1; done
    out="$(eng -appl-mode move)"; rc=$?
    o2="$(chk -appl-file root)"; rc2=$?
    d0="$(for c in ipldap-s8 ipldap-s9; do podman exec $c cat /var/log/df.log; done)"
    o3="$(podman exec ipldap-smgr gossh -w /t/hosts "bash /root/mv_appl.sh" 2>&1)"
    g8="$(calls ipldap-s8)"; g9="$(calls ipldap-s9)"
    o4="$(chk -appl-file etc)"; rc4=$?
    left="$(podman exec ipldap-s8 bash -c 'ls /root/mv_appl.sh /root/auto.appl /root/ldap_apply.sh* 2>/dev/null')"
    if [ "$rc/$rc2/$rc4" = "0/0/0" ] && [ "$(fld "$o2" svr8 status)/$(fld "$o2" svr9 files)/$(fld "$o2" svr9 mount)" = "HOLD/OK/HOLD" ] && [ -z "$d0" ] &&
       [ "$g8" = "$MODERN" ] && [ "$g9" = "$MODERN" ] && [ "$(fld "$o4" svr8 status)/$(fld "$o4" svr9 status)" = "OK/OK" ] && [ -z "$left" ] &&
       printf '%s\n' "$out" | grep -qx 'NODERESULT|svr8|status=OK|appl_mode=move|restart=no|dry_run=no'; then
        ok "$SH: 이동 → -check root(보류, df 0회) → gossh -w 파일 \"bash /root/mv_appl.sh\" → -check etc 모두 OK (A-04, M-05, M-06)"
    else
        ng "$SH: 이동부터 원복 체크까지 오류 ($rc/$rc2/$rc4, [$g8] [$g9] [$d0] [$left])" "$out
$o2
$o3
$o4"
    fi
    dfout ipldap-s9 oldstor:/applX
    o5="$(chk -appl-file etc)"; rc5=$?; o6="$(chk -appl-file etc -applied-no-restart)"; rc6=$?
    [ "$rc5/$rc6" = "2/0" ] && [ "$(fld "$o5" svr9 mount)/$(fld "$o5" svr8 status)/$(fld "$o6" svr9 status)" = "FAIL/OK/WARN" ] &&
        ok "$SH: 원복 뒤 마운트가 다르면 FAIL(2), 재시작하지 않은 직후라고 알리면 WARN(0) (M-04, M-06)" || ng "$SH: 마운트 불일치 처리 오류 ($rc5/$rc6)" "$o5
$o6"

    # M-10 : autofs 를 재시작한 직후 첫 df 는 autofs 자리("-")를 보여 주고 그 df 가 마운트시킨다 -> 다시 본 df 로 OK. 계속 "-" 면 5번 보고 FAIL
    dfout ipldap-s9 asdf1:/appl1; podman exec ipldap-s9 bash -c "echo '- 10T 1T 9T 10% /appl' > /run/df.first"
    o9="$(chk -appl-file etc)"; rc9b=$?; n9="$(podman exec ipldap-s9 grep -c '^df' /var/log/df.log)"
    dfout ipldap-s9 '-'
    o10="$(chk -appl-file etc)"; rc10=$?; n10="$(podman exec ipldap-s9 grep -c '^df' /var/log/df.log)"
    if [ "$rc9b/$n9" = "0/2" ] && [ "$(fld "$o9" svr9 mount)" = "OK" ] && [ "$rc10/$n10" = "2/5" ] &&
       [ "$(fld "$o10" svr9 mount)/$(fld "$o10" svr9 mount_reason)" = "FAIL/unmounted" ]; then
        ok "$SH: M-10 autofs 재시작 직후 첫 df 가 autofs 자리여도 df 를 다시 봐서 OK, 5번 모두 autofs 자리면 FAIL(마운트되지 않음)"
    else
        ng "$SH: M-10 autofs 직후 df 재확인 오류 ($rc9b/$n9, $rc10/$n10)" "$o9
$o10"
    fi
    dfout ipldap-s9 asdf1:/appl1

    # M-09 : svr8 의 df 가 SIGTERM 을 무시하고 끝나지 않음. svr9 는 정상, gossh 와 엔진이 끝나고 접속이 남지 않는다
    dfout ipldap-s9 asdf1:/appl1; podman exec ipldap-s8 touch /run/df.hang
    n0="$(pcount ipldap-s8 'sshd: root')"
    { sleep 7; pcount ipldap-s8 'sshd: root' > "$WORK/during"; pcount ipldap-s8 /usr/local/bin/df >> "$WORK/during"; pcount ipldap-smgr 'gossh -script' >> "$WORK/during"; } &
    t0=$(date +%s); o7="$(chk -appl-file etc)"; rc7=$?; el=$(( $(date +%s) - t0 ))
    sleep 1
    st="$(podman exec ipldap-s8 bash -c 'ls -d /tmp/ldap_mount.* /root/ldap_apply.sh* 2>/dev/null; rm -f /run/df.hang')"
    [ "$(pcount ipldap-s8 /usr/local/bin/df)/$(pcount ipldap-smgr 'gossh -script')" = "0/0" ] || st="$st df 또는 gossh 가 남음"
    # 확인하는 동안에는 접속, df, gossh 가 모두 1개 이상 보여야 이 방법으로 셀 수 있다는 뜻이다
    [ "$(awk '$1 >= 1' "$WORK/during" | wc -l)" = "3" ] || st="$st 실행 중에 세지 못함($(tr '\n' ' ' < "$WORK/during"))"
    n1="$(pcount ipldap-s8 'sshd: root')"
    if [ "$rc7" = "2" ] && [ "$el" -ge 14 ] && [ "$el" -le 25 ] && [ "$(fld "$o7" svr8 mount)/$(fld "$o7" svr8 mount_reason)/$(fld "$o7" svr8 files)/$(fld "$o7" svr9 status)" = "FAIL/timeout/OK/OK" ] &&
       [ -z "$st" ] && [ "$n0/$n1" = "0/0" ]; then
        ok "$SH: M-09 svr8 은 ${el}초 뒤 FAIL(응답 없음), svr9 는 OK. 남은 프로세스·임시파일·SSH 접속($n1)·gossh 없음"
    else
        ng "$SH: M-09 오류 (rc=$rc7, ${el}초, 접속 $n0→$n1, 남은 것 [$st])" "$o7"
    fi
done

# 종료되지 않는 프로세스(D 상태 흉내)가 실제로 남아 있어도 SSH 접속은 끝난다
podman exec ipldap-s8 bash -c 'touch /run/df.hang; printf "kill() { :; }\n" > /run/nokill.sh; usermod -s /bin/bash root'
{ echo '. /run/nokill.sh'; cat "$TOP/ldap_check/ldap_check.sh"; } > "$WORK/nokill_check.sh"
printf 'svr8\n' > "$WORK/hosts"
t0=$(date +%s); o8="$(eng -check -check-script /t/nokill_check.sh -appl-file etc)"; rc8=$?; el=$(( $(date +%s) - t0 ))
sleep 1
st="$(pcount ipldap-s8 /usr/local/bin/df)/$(pcount ipldap-s8 'sshd: root')"
podman exec ipldap-s8 bash -c 'kill -KILL $(cat /run/df.pid); rm -f /run/df.hang'
[ "$rc8" = "2" ] && [ "$el" -le 25 ] && [ "$st" = "1/0" ] && [ "$(fld "$o8" svr8 mount_reason)" = "timeout" ] &&
    ok "M-09 df 가 종료되지 않고 남아 있어도(D 상태 흉내) ${el}초에 끝나고 SSH 접속은 0개" || ng "M-09 D 상태 흉내 오류 (rc=$rc8, ${el}초, [$st])" "$o8"

# 재시작한 데몬이 출력을 물고 있어도 gossh 접속이 끝난다 (service 방식: OS 6 흉내, 시험용 service 가 45초짜리 프로세스를 남김)
setup ipldap-s8 6
podman exec ipldap-s8 bash -c 'for s in autofs nslcd ntpd; do touch /etc/init.d/$s /var/run/$s.up; done; echo x > /etc/autofs_ldap_auth.conf'
t0=$(date +%s); o9="$(eng -appl-mode inplace -restart)"; rc9=$?; el=$(( $(date +%s) - t0 )); g1="$(calls ipldap-s8)"
k="$(pcount ipldap-s8 'sleep 45')"
[ "$rc9" = "0" ] && [ "$el" -le 15 ] && [ "$k" -ge 3 ] && [ "$g1" = "service autofs restart,service nslcd restart,service ntpd restart," ] &&
   printf '%s\n' "$o9" | grep -q 'APPLY|RESTARTED|ntpd' &&
    ok "재시작한 데몬 $k 개가 계속 실행 중이어도 gossh 는 ${el}초에 끝남" || ng "재시작 뒤 gossh 가 끝나지 않음 (rc=$rc9, ${el}초, $k, [$g1])" "$o9"

###############################################################################
echo "[kill] 종료 신호가 자기 작업에만 가는지 (CentOS 6 bash 4.1, OS 8, OS 9)"
###############################################################################

for c in ipldap-s6 ipldap-s8 ipldap-s9; do
    podman exec $c mkdir -p /tmp/kt
    podman cp "$TOP/ldap_check/ldap_check.sh" $c:/tmp/kt/ldap_check.sh; podman cp "$TOP/ldap_check/test_mount_kill.sh" $c:/tmp/kt/test_mount_kill.sh
    out="$(podman exec $c bash /tmp/kt/test_mount_kill.sh 2>&1)"; rc=$?
    [ "$rc" = "0" ] && ok "$c ($(printf '%s\n' "$out" | sed -n 's/^  \(bash [0-9.]*\).*/\1/p')): test_mount_kill.sh$(printf '%s\n' "$out" | tail -1)" || ng "$c: test_mount_kill.sh 실패" "$out"
done

echo
echo "=============================="
echo " PASS: $PASS   FAIL: $FAIL"
echo "=============================="
[ "$FAIL" -gt 0 ] && exit 1
exit 0
