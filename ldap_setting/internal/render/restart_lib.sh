###############################################################################
# 서비스 재시작 (apply, rollback, /root/mv_appl.sh 가 같이 씁니다)
#
#   mv_appl.sh 에는 이 파일이 그대로 들어갑니다. 재시작 방법은 여기 한 곳에만 둡니다.
#   먼저 있어야 하는 것: ROOT, DRYRUN, OS_MAJOR, log, fail
###############################################################################

# SSH 로 바로 실행하면 PATH 에 /sbin 이 없어 OS 6 의 service, chkconfig 를 못 찾습니다.
PATH="$PATH:/usr/sbin:/sbin:/usr/bin:/bin"
export PATH

# restart_svc <서비스> : OS 6 이하는 service, 그 밖에는 systemctl 로 재시작합니다.
#   설치되지 않았거나, 꺼져 있고 자동 시작도 아닌 서비스는 건너뛰고 표시합니다.
#   재시작한 데몬이 출력을 붙잡으면 gossh 접속이 끝나지 않으므로 입출력을 모두 끊습니다.
restart_svc()
{
    local svc="$1" how=systemctl loaded=""
    if [ "$DRYRUN" = "1" ]; then
        log WOULD-RESTART "$svc"
        return 0
    fi
    # ROOT 가 지정된 테스트 모드에서는 실제 서비스를 절대 건드리지 않습니다.
    # (fixture 디렉터리에 쓰면서 이 노드의 진짜 sssd 를 재시작하면 안 됩니다)
    if [ -n "$ROOT" ]; then
        log SKIP-RESTART "$svc (ROOT=$ROOT 테스트 모드)"
        return 0
    fi
    case "$OS_MAJOR" in
        [1-6]) how=service ;;
    esac
    if ! command -v "$how" >/dev/null 2>&1; then
        fail "서비스 재시작 실패: $svc ($how 명령이 없습니다)"
        return 1
    fi

    if [ "$how" = "service" ]; then
        if [ ! -f "/etc/init.d/$svc" ]; then
            log SKIP-RESTART "$svc (설치되지 않음)"
            return 0
        fi
        # LC_ALL=C : 한글 환경에서는 chkconfig 가 "3:on" 을 번역해서 보여줍니다.
        if ! LC_ALL=C chkconfig --list "$svc" 2>/dev/null </dev/null | grep -q '[345]:on' &&
           ! service "$svc" status </dev/null >/dev/null 2>&1; then
            log SKIP-RESTART "$svc (꺼져 있고 자동 시작도 아님)"
            return 0
        fi
    else
        # systemd 에 연결하지 못한 것을 '꺼져 있음' 으로 잘못 보고 건너뛰지 않게 먼저 확인합니다.
        if ! loaded="$(systemctl show -p LoadState "$svc" 2>/dev/null </dev/null)"; then
            fail "서비스 재시작 실패: $svc (systemctl 로 서비스 상태를 읽지 못했습니다)"
            return 1
        fi
        if [ "$loaded" = "LoadState=not-found" ]; then
            log SKIP-RESTART "$svc (설치되지 않음)"
            return 0
        fi
        if ! systemctl is-enabled "$svc" </dev/null >/dev/null 2>&1 &&
           ! systemctl is-active "$svc" </dev/null >/dev/null 2>&1; then
            log SKIP-RESTART "$svc (꺼져 있고 자동 시작도 아님)"
            return 0
        fi
    fi

    if [ "$svc" = "sssd" ]; then
        sss_cache -E </dev/null >/dev/null 2>&1
    fi
    if [ "$how" = "service" ]; then
        service "$svc" restart </dev/null >/dev/null 2>&1
    else
        systemctl restart "$svc" </dev/null >/dev/null 2>&1
    fi
    if [ $? -eq 0 ]; then
        log RESTARTED "$svc"
    else
        fail "서비스 재시작 실패: $svc"
    fi
}
