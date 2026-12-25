#!/bin/bash
###############################################################################
# test_vip_ssh.sh — V-04 실제 SSH 시험 (podman 과 gossh 가 있는 장비에서 직접 실행)
#
# 실제 gossh 로 SSH 접속해 VIP 대역 판단에 쓰는 '접속에 쓰인 노드 IP' 를 확인한다.
#   - 로그인 셸이 bash 인 노드와 tcsh(csh 계열)인 노드
#   - 네트워크 두 개에 걸친 노드: 어느 주소로 접속했느냐에 따라 vip1 / vip2 가 되어야 한다
#   - 로그인 때 다른 출력(SSH_CONNECTION 처럼 생긴 줄 포함)이 섞여도 표시(IPPROBE|)가 붙은 줄만 읽는다
#   - 응답하지 않는 노드는 바꾸지 않고 FAIL
#
# 만드는 것은 ipldap- 로 시작하는 컨테이너 2개와 네트워크 2개뿐이고 끝나면 모두 지운다.
# 다른 컨테이너, 호스트의 /etc, 실행 중인 서비스는 건드리지 않는다. 노드 쪽 기록은 컨테이너 안의 /tmp/fx 로만 한다.
#
# 사용: (ldap_setting 에서) CGO_ENABLED=0 go build -o bin/ldap-config-engine ./cmd/ldap-config-engine 후 bash test_vip_ssh.sh
# 환경변수: IMAGE (기본 localhost/ldapdemo-node:8, sshd 와 gzip 이 있는 이미지), GOSSH (기본 gossh),
#           TCSH (기본 /usr/bin/tcsh, 컨테이너로 복사해 로그인 셸로 씀)
###############################################################################

set -u
cd "$(dirname "$0")" || exit 2
HERE="$(pwd)"
IMAGE="${IMAGE:-localhost/ldapdemo-node:8}"
GOSSH="$(command -v "${GOSSH:-gossh}")"
TCSH="${TCSH:-/usr/bin/tcsh}"
N1=ipldap-net1; N2=ipldap-net2
S1=172.29.91.0/24; S2=172.29.92.0/24      # 다른 시험 네트워크와 겹치지 않는 대역

for need in podman ssh-keygen; do
    command -v "$need" >/dev/null 2>&1 || { echo "오류: $need 가 없습니다."; exit 2; }
done
[ -x bin/ldap-config-engine ] || { echo "오류: bin/ldap-config-engine 이 없습니다. 먼저 빌드하십시오."; exit 2; }
[ -n "$GOSSH" ] && [ -x "$GOSSH" ] || { echo "오류: gossh 를 찾을 수 없습니다 (GOSSH=경로)."; exit 2; }
[ -x "$TCSH" ] || { echo "오류: $TCSH 가 없습니다 (TCSH=경로)."; exit 2; }
podman image exists "$IMAGE" || { echo "오류: 이미지 $IMAGE 가 없습니다 (IMAGE=이미지)."; exit 2; }
for n in ipldap-mgr ipldap-node; do
    podman container exists "$n" && { echo "오류: 컨테이너 $n 이(가) 이미 있습니다. 이전 시험이 남은 것이면 직접 지우십시오."; exit 2; }
done
for n in $N1 $N2; do
    podman network exists "$n" && { echo "오류: 네트워크 $n 이(가) 이미 있습니다. 이전 시험이 남은 것이면 직접 지우십시오."; exit 2; }
done

WORK="$(mktemp -d)"
cleanup()
{
    podman rm -f ipldap-mgr ipldap-node >/dev/null 2>&1
    podman network rm -f $N1 $N2 >/dev/null 2>&1
    rm -rf "$WORK"
}
trap cleanup EXIT

PASS=0; FAIL=0
ok() { PASS=$((PASS+1)); echo "  PASS  $1"; }
ng() { FAIL=$((FAIL+1)); echo "  FAIL  $1"; [ -n "${2:-}" ] && printf '%s\n' "$2" | sed 's/^/        /'; }

###############################################################################
echo "[V-04] 컨테이너 준비 : 노드(네트워크 2개, sshd)와 관리 노드"
###############################################################################

ssh-keygen -q -t rsa -N '' -f "$WORK/key"
podman network create --subnet $S1 $N1 >/dev/null && podman network create --subnet $S2 $N2 >/dev/null || { echo "네트워크를 만들지 못했습니다"; exit 2; }
podman run -d --name ipldap-node --network $N1 --network $N2 --cap-add SYS_CHROOT --cap-add AUDIT_WRITE \
    --entrypoint bash "$IMAGE" -c 'sleep 1200' >/dev/null || exit 2
podman run -d --name ipldap-mgr --network $N1 --network $N2 --entrypoint bash --security-opt label=disable \
    -v "$HERE:/w:ro" -v "$WORK:/t" -v "$GOSSH:/usr/local/bin/gossh:ro" "$IMAGE" -c 'sleep 1200' >/dev/null || exit 2
podman cp "$TCSH" ipldap-node:/usr/bin/tcsh
podman exec -i ipldap-node bash -c 'mkdir -p /root/.ssh /run/sshd; chmod 700 /root/.ssh; cat > /root/.ssh/authorized_keys; chmod 600 /root/.ssh/authorized_keys; rm -f /run/nologin; ssh-keygen -A >/dev/null 2>&1; /usr/sbin/sshd; echo /usr/bin/tcsh >> /etc/shells' < "$WORK/key.pub"
chmod 600 "$WORK/key"

ipof() { podman inspect ipldap-node --format "{{(index .NetworkSettings.Networks \"$1\").IPAddress}}"; }
A="$(ipof $N1)"; B="$(ipof $N2)"
echo "  노드 IP: $N1=$A  $N2=$B"
[ -n "$A" ] && [ -n "$B" ] || { echo "노드 IP 를 알 수 없습니다"; exit 2; }
# 같은 노드를 두 이름으로 가리킨다: svr-a 는 $N1 의 주소로, svr-b 는 $N2 의 주소로 접속한다. svr-x 는 응답하지 않는 주소다.
podman exec ipldap-mgr bash -c "printf '$A svr-a\n$B svr-b\n172.29.91.99 svr-x\n' >> /etc/hosts"

# 설정: 샘플의 zxcv 에 VIP 대역 두 개(각 네트워크의 대역)
{
    cat "$HERE/conf/ldap_config.conf.sample"
    echo "infra.zxcv.vip.vip1.net = $S1"
    echo "infra.zxcv.vip.vip1.dns = 10.91.1.1, 10.91.1.2, 10.91.1.3"
    echo "infra.zxcv.vip.vip1.ntp = 10.91.2.1, 10.91.2.2, 10.91.2.3"
    echo "infra.zxcv.vip.vip2.net = $S2"
    echo "infra.zxcv.vip.vip2.dns = 10.92.1.1"
    echo "infra.zxcv.vip.vip2.ntp = 10.92.2.1"
} > "$WORK/conf"
printf 'svr-a\ta1\nsvr-b\ta1\nsvr-x\ta1\n' > "$WORK/as"
D1="10.91.1.1 10.91.1.2 10.91.1.3"; D2="10.92.1.1"

eng() { podman exec ipldap-mgr /w/bin/ldap-config-engine -config /t/conf -infra zxcv -assets /t/as -gossh /usr/local/bin/gossh \
        -i /t/key -t 8 -root /tmp/fx "$@" 2>&1; }
# 노드 안의 fixture 를 새로 만든다 (실제 /etc 는 건드리지 않는다)
mkfx()
{
    podman exec ipldap-node bash -c 'rm -rf /tmp/fx; mkdir -p /tmp/fx/etc/sssd /tmp/fx/etc/openldap; echo "Rocky Linux release 8.10 (Green Obsidian)" > /tmp/fx/etc/redhat-release
        echo "[domain/x]" > /tmp/fx/etc/sssd/sssd.conf; echo "[ autofs ]" > /tmp/fx/etc/autofs.conf; echo "nameserver 8.8.8.8" > /tmp/fx/etc/resolv.conf'
}
dns_in_node() { podman exec ipldap-node awk '$1=="nameserver"{print $2}' /tmp/fx/etc/resolv.conf | tr '\n' ' ' | sed 's/ $//'; }

for SHELL_PATH in /bin/bash /usr/bin/tcsh; do
    ###########################################################################
    echo "[V-04] 로그인 셸 $SHELL_PATH"
    ###########################################################################
    podman exec ipldap-node bash -c "usermod -s $SHELL_PATH root
        printf 'echo \"NOISE: SSH_CONNECTION 10.0.0.1 1 10.0.0.2 22\"\n' > /root/.bashrc; cp /root/.bashrc /root/.tcshrc"
    echo "  실제 로그인 셸: $(podman exec ipldap-node getent passwd root | cut -d: -f7)"

    mkfx
    printf 'svr-a\nsvr-b\nsvr-x\n' > "$WORK/hosts"
    out="$(eng -host-file /t/hosts -dry-run)"; rc=$?
    la="$(printf '%s\n' "$out" | grep '^NODE|svr-a|')"; lb="$(printf '%s\n' "$out" | grep '^NODE|svr-b|')"; lx="$(printf '%s\n' "$out" | grep '^NODE|svr-x|')"
    if [ "$la" = "NODE|svr-a|site=a1|site_src=asset|ip=$A|ip_src=probe|vip=vip1" ] &&
       [ "$lb" = "NODE|svr-b|site=a1|site_src=asset|ip=$B|ip_src=probe|vip=vip2" ] &&
       [ "$lx" = "NODE|svr-x|site=a1|site_src=asset|ip=-|ip_src=none|vip=none" ] && [ "$rc" = "2" ] &&
       printf '%s\n' "$out" | grep -q '^  svr-x  *FAIL$'; then
        ok "$SHELL_PATH: 접속에 쓴 주소($A / $B)로 vip1 / vip2 를 고르고, 응답 없는 노드(svr-x)는 FAIL, 종료 코드 2"
    else
        ng "$SHELL_PATH: IP 확인 결과가 다름 (rc=$rc)" "$out"
    fi

    # 같은 노드(NIC 2개)에 접속 주소별로 적용 : 접속한 주소의 대역 DNS 가 들어가야 한다.
    mkfx
    out="$(eng -host svr-a)"; rc=$?
    got1="$(dns_in_node)"
    mkfx
    out2="$(eng -host svr-b)"; rc2=$?
    got2="$(dns_in_node)"
    if [ "$rc" = "0" ] && [ "$rc2" = "0" ] && [ "$got1" = "$D1" ] && [ "$got2" = "$D2" ] &&
       printf '%s\n' "$out" | grep -q '^\[a1/vip1\] ' && printf '%s\n' "$out2" | grep -q '^\[a1/vip2\] '; then
        ok "$SHELL_PATH: 실제 적용 : svr-a(접속 주소 $A)는 vip1 DNS, svr-b(접속 주소 $B)는 vip2 DNS"
    else
        ng "$SHELL_PATH: 적용 결과가 다름 (rc=$rc/$rc2, svr-a=[$got1] svr-b=[$got2])" "$out
$out2"
    fi
    # 새 IP 를 주면 접속하지 않고 그 IP 로 판단한다 (접속 주소는 vip1 이지만 새 IP 는 vip2 대역)
    printf 'svr-a 172.29.92.77\n' > "$WORK/hosts"
    mkfx
    out="$(eng -host-file /t/hosts -dry-run -show-nodes)"; rc=$?
    if [ "$rc" = "0" ] && printf '%s\n' "$out" | grep -q '^NODE|svr-a|site=a1|site_src=asset|ip=172.29.92.77|ip_src=file|vip=vip2$'; then
        ok "$SHELL_PATH: -host-file 의 새 IP 는 접속 주소와 상관없이 우선"
    else
        ng "$SHELL_PATH: 새 IP 처리 오류 (rc=$rc)" "$out"
    fi
done

echo
echo "=============================="
echo " PASS: $PASS   FAIL: $FAIL"
echo "=============================="
[ "$FAIL" -gt 0 ] && exit 1
exit 0
