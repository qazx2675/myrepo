###############################################################################
# mv_appl.sh 본체. 노드의 apply 가 앞에 값(APPL_SHA256 등)과 restart_lib.sh 를 붙입니다.
#
#   1. /root/auto.appl 을 /etc/auto.appl 로 옮깁니다(기존 파일은 먼저 백업).
#   2. 이 노드의 서비스를 재시작합니다.
#   3. 모두 성공하면 /root/mv_appl.sh 하나만 지웁니다. 다른 파일은 지우지 않습니다.
#
# 여러 번 실행해도 되고, 중간에 끊겨도 다시 실행하면 이어서 처리합니다.
###############################################################################

sha_of()
{
    sha256sum < "$1" 2>/dev/null | awk '{ print $1 }'
}

stop()
{
    echo "MVAPPL|FAIL|$1"
    echo "RESULT|$(uname -n)|FAIL|mv_appl"
    exit 1
}

mv_appl_main()
{
    local keep n svc

    [ -z "$MADE_IN" ] || stop "테스트(ROOT=$MADE_IN)로 만든 스크립트라 실행하지 않습니다"

    # 새 작업으로 교체됐거나 치워진 예전 스크립트는 아무것도 바꾸지 않습니다.
    if ! grep -qxF "APPL_SHA256='$APPL_SHA256'" /root/mv_appl.sh 2>/dev/null ||
       ! grep -qxF "APPL_STAMP='$APPL_STAMP'" /root/mv_appl.sh 2>/dev/null; then
        stop "/root/mv_appl.sh 와 다른(이전 작업의) 스크립트라 실행하지 않습니다"
    fi

    if [ -e /root/auto.appl ] || [ -L /root/auto.appl ]; then
        if [ ! -f /root/auto.appl ] || [ -L /root/auto.appl ] || [ "$(sha_of /root/auto.appl)" != "$APPL_SHA256" ]; then
            stop "/root/auto.appl 이 적용할 때 기록한 파일과 달라 아무것도 바꾸지 않았습니다"
        fi
        if [ -e /etc/auto.appl ] || [ -L /etc/auto.appl ]; then
            [ -f /etc/auto.appl ] || stop "/etc/auto.appl 이 일반 파일이 아니라 아무것도 바꾸지 않았습니다"
            # 롤백용 백업(.bak.<시점>)과 섞이지 않는 이름을 씁니다.
            keep="/etc/auto.appl.before_mv_appl.$(date +%Y%m%d%H%M%S)"
            n=0
            while [ -e "$keep" ] || [ -L "$keep" ]; do
                n=$((n+1)); keep="/etc/auto.appl.before_mv_appl.$(date +%Y%m%d%H%M%S).$n"
            done
            if ! cp -p /etc/auto.appl "$keep" || ! cmp -s /etc/auto.appl "$keep"; then
                stop "기존 /etc/auto.appl 을 백업하지 못해 옮기지 않았습니다"
            fi
            log BACKUP "기존 /etc/auto.appl → $keep"
        fi
        mv -f /root/auto.appl /etc/auto.appl || stop "/root/auto.appl 을 /etc/auto.appl 로 옮기지 못했습니다. 서비스는 재시작하지 않았습니다"
        [ "$(sha_of /etc/auto.appl)" = "$APPL_SHA256" ] || stop "옮긴 /etc/auto.appl 의 내용이 다릅니다. 서비스는 재시작하지 않았습니다"
        # SELinux 를 쓰는 노드에서 /root 의 라벨이 남아 autofs 가 못 읽는 일을 막습니다.
        restorecon /etc/auto.appl </dev/null >/dev/null 2>&1
        log MOVED "/root/auto.appl → /etc/auto.appl"
    else
        if [ ! -f /etc/auto.appl ] || [ "$(sha_of /etc/auto.appl)" != "$APPL_SHA256" ]; then
            stop "/root/auto.appl 이 없고 /etc/auto.appl 도 적용할 때 기록한 파일과 달라 아무것도 바꾸지 않았습니다"
        fi
        log SAME "/etc/auto.appl (이미 옮겨져 있어 서비스만 재시작합니다)"
    fi

    for svc in $SERVICES; do
        restart_svc "$svc"
    done
    [ "$FAILED" = "0" ] || stop "재시작하지 못한 서비스가 있어 /root/mv_appl.sh 를 남겨 둡니다. 원인을 고친 뒤 다시 실행하면 재시작만 합니다"

    rm -f /root/mv_appl.sh || stop "작업은 끝났지만 /root/mv_appl.sh 를 지우지 못했습니다"
    echo "RESULT|$(uname -n)|OK|mv_appl"
    exit 0
}

# bash 는 실행하면서 파일을 읽습니다. 여기까지 모두 읽은 뒤에 시작하고 exit 로 끝내므로 자신을 지워도 안전합니다.
mv_appl_main
