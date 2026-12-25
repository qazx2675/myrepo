#!/bin/bash
###############################################################################
# test_link_ssh.sh — 실제 gossh/SSH 로 하는 IP 연계 전체 흐름 시험 (podman, gossh 가 있는 장비에서 직접 실행)
#
# 흐름: ip_change.sh(가짜 IP 엔진) -> OK 노드만 ldap_change.sh -> 재시작 N + 이동 Y 로 적용 -> 안내된 gossh mv_appl.sh 명령을
#       그대로 실행 -> 안내된 -check 명령을 그대로 실행. 두 툴은 서로 다른 폴더(하나는 공백 포함)에 설치한다.
#
# 실제인 것 : 두 스크립트, LDAP 엔진, gossh/SSH, OS 8 systemd 컨테이너 노드(컨테이너의 /etc, /root 에 적용)
# 시험용인 것 : IP 엔진(결과 표만 흉내), 노드의 서비스(sleep 만 하는 unit), 노드의 df(/etc/auto.appl 의 /appl 줄을 보여 줌)
#
# 만드는 것은 ipldap- 로 시작하는 컨테이너 3개와 네트워크 1개뿐이고 끝나면 모두 지운다. 호스트와 다른 컨테이너는 건드리지 않는다.
# 사용: (ldap_setting 에서) CGO_ENABLED=0 go build -o bin/ldap-config-engine ./cmd/ldap-config-engine 후 bash test_link_ssh.sh
# 환경변수: IMAGE (기본 localhost/ldapdemo-node:8, systemd 와 sshd 가 있는 이미지), GOSSH (기본 gossh)
###############################################################################

set -u
cd "$(dirname "$0")" || exit 2
HERE="$(pwd)"
TOP="$(cd .. && pwd)"
IMAGE="${IMAGE:-localhost/ldapdemo-node:8}"
GOSSH="$(command -v "${GOSSH:-gossh}")"
NET=ipldap-lnet
ALL="ipldap-l1 ipldap-l2 ipldap-lmgr"

for need in podman ssh-keygen python3; do
    command -v "$need" >/dev/null 2>&1 || { echo "오류: $need 가 없습니다."; exit 2; }
done
[ -x bin/ldap-config-engine ] || { echo "오류: bin/ldap-config-engine 이 없습니다. 먼저 빌드하십시오."; exit 2; }
[ -n "$GOSSH" ] && [ -x "$GOSSH" ] || { echo "오류: gossh 를 찾을 수 없습니다 (GOSSH=경로)."; exit 2; }
podman image exists "$IMAGE" || { echo "오류: 이미지 $IMAGE 가 없습니다 (IMAGE=이미지)."; exit 2; }
for n in $ALL; do
    podman container exists "$n" && { echo "오류: 컨테이너 $n 이(가) 이미 있습니다. 이전 시험이 남은 것이면 직접 지우십시오."; exit 2; }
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

echo "[준비] 컨테이너: 노드 2대(systemd, sshd)와 관리 노드"
ssh-keygen -q -t rsa -N '' -f "$WORK/key"; chmod 600 "$WORK/key"
podman network create --subnet 172.29.94.0/24 $NET >/dev/null || exit 2
for n in 1 2; do
    podman run -d --name ipldap-l$n --hostname lnode$n --network $NET --systemd=always --cap-add SYS_CHROOT --cap-add AUDIT_WRITE \
        --entrypoint /usr/lib/systemd/systemd "$IMAGE" >/dev/null || exit 2
done
podman run -d --name ipldap-lmgr --network $NET --entrypoint sleep --security-opt label=disable \
    -v "$GOSSH:/usr/local/bin/gossh:ro" "$IMAGE" 3600 >/dev/null || exit 2

cat > "$WORK/svc-log" <<'EOF'
#!/bin/bash
echo "$1" >> /var/log/svc.log
EOF
cat > "$WORK/sss_cache" <<'EOF'
#!/bin/bash
echo "sss_cache $*" >> /var/log/svc.log
EOF
# 노드의 df: /etc/auto.appl 의 /appl 줄(서버:경로)을 마운트된 것처럼 보여 준다 (실제 NFS 는 없음)
cat > "$WORK/df" <<'EOF'
#!/bin/bash
fs="$(awk '$1=="/appl"{print $NF}' /etc/auto.appl 2>/dev/null | head -1)"
[ -n "$fs" ] || exit 1
echo "Filesystem Size Used Avail Use% Mounted on"
echo "$fs 10T 1T 9T 10% /appl"
EOF
for n in 1 2; do
    c=ipldap-l$n
    podman cp "$WORK/svc-log" $c:/usr/local/bin/svc-log; podman cp "$WORK/sss_cache" $c:/usr/sbin/sss_cache
    podman exec -i $c bash -c '
        mkdir -p /root/.ssh /run/sshd; chmod 700 /root/.ssh; cat > /root/.ssh/authorized_keys; chmod 600 /root/.ssh/authorized_keys
        i=0; until systemctl list-units >/dev/null 2>&1 || [ $i -ge 60 ]; do i=$((i+1)); sleep 0.5; done
        systemctl stop sshd 2>/dev/null; rm -f /run/nologin /var/run/nologin; ssh-keygen -A >/dev/null 2>&1; /usr/sbin/sshd
        chmod 755 /usr/local/bin/svc-log /usr/sbin/sss_cache
        for s in autofs sssd chronyd; do
            printf "[Unit]\nDescription=test %s\nStartLimitIntervalSec=0\n[Service]\nExecStartPre=/usr/local/bin/svc-log %s\nExecStart=/usr/bin/sleep infinity\n[Install]\nWantedBy=multi-user.target\n" $s $s > /etc/systemd/system/$s.service
        done
        systemctl daemon-reload; systemctl enable autofs sssd chronyd >/dev/null 2>&1
        cp /usr/bin/df /usr/bin/df.real' < "$WORK/key.pub"
    podman cp "$WORK/df" $c:/usr/bin/df; podman exec $c chmod 755 /usr/bin/df
    # 처음 상태의 설정 파일 (OS 8, sssd 와 chronyd), /root 에 이 툴이 만들지 않은 파일 하나
    podman exec $c bash -c '
        mkdir -p /etc/openldap /etc/sssd
        printf "URI ldap://old/\n" > /etc/openldap/ldap.conf
        printf "[domain/x]\nldap_uri = ldap://old/\n" > /etc/sssd/sssd.conf; chmod 600 /etc/sssd/sssd.conf
        printf "[ autofs ]\nldap_uri = \"ldap://old/\"\n" > /etc/autofs.conf
        printf "server old iburst\n" > /etc/chrony.conf
        printf "search example.com\nnameserver 8.8.8.8\n" > /etc/resolv.conf
        printf "/appl\t-ro\toldstore:/applX\n" > /etc/auto.appl; chmod 640 /etc/auto.appl
        echo keep > /root/keep.txt; : > /var/log/svc.log'
done
N1="$(podman inspect ipldap-l1 --format '{{(index .NetworkSettings.Networks "'$NET'").IPAddress}}')"
N2="$(podman inspect ipldap-l2 --format '{{(index .NetworkSettings.Networks "'$NET'").IPAddress}}')"
[ -n "$N1" ] && [ -n "$N2" ] || { echo "노드 IP 를 알 수 없습니다"; exit 2; }
echo "  노드: ipl-n1=$N1 ipl-n2=$N2"

# 관리 노드: 키(gossh 가 기본 키로 씀), 이름 풀이, 두 툴을 서로 다른 폴더에 설치 (LDAP 툴 폴더는 공백 포함)
podman cp "$WORK/key" ipldap-lmgr:/tmp/key
podman exec ipldap-lmgr bash -c "mkdir -p /root/.ssh && cp /tmp/key /root/.ssh/id_rsa && chmod 600 /root/.ssh/id_rsa && rm /tmp/key
    printf '$N1 ipl-n1\n$N2 ipl-n2\n' >> /etc/hosts
    mkdir -p '/opt/ldap tool/bin' '/opt/ldap tool/conf' /opt/ldap_check '/opt/ip change' /opt/fake"
podman cp bin/ldap-config-engine "ipldap-lmgr:/opt/ldap tool/bin/ldap-config-engine_os8"
podman cp ldap_change.sh "ipldap-lmgr:/opt/ldap tool/ldap_change.sh"
podman cp ../ldap_check/ldap_check.sh ipldap-lmgr:/opt/ldap_check/ldap_check.sh
podman cp testdata/fakeip.sh ipldap-lmgr:/opt/fake/ip
sed 's#^ldap_change_tool=""#ldap_change_tool="/opt/ldap tool/ldap_change.sh"#' ../ip_change/ip_change.sh > "$WORK/ip_change.sh"
podman cp "$WORK/ip_change.sh" "ipldap-lmgr:/opt/ip change/ip_change.sh"
podman exec ipldap-lmgr chmod -R a+rx /opt

export L_NET_N1="$N1" L_NET_N2="$N2" L_WORK="$WORK"
PYTHONIOENCODING=utf-8 python3 -B test_link_ssh.py
rc=$?
exit $rc
