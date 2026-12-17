#!/bin/bash
# toolhub 데모 / 자동 점검 (계획서 11, 12장).  lab .60 에서 실행한다.
#
#   bash /tmp/test.sh          데모 폴더·설정을 만들고 데모용 tcsh 를 시작한다 (mn, mnc 직접 사용)
#   bash /tmp/test.sh auto     자동 점검(통합 점검 1~6 + 성능 시험)을 돌리고 PASS/FAIL 과 측정값을 출력한다
#   bash /tmp/test.sh big      큰 데이터(1000 항목, 50 툴 x 20 작업)로 데모 tcsh 를 시작한다
#   bash /tmp/test.sh clean    /tmp/toolhub_demo 를 지운다
#
# 데모는 /tmp 밖을 바꾸지 않는다. 설치된 mn(/usr/local/lib/toolhub, /etc/profile.d)은 건드리지 않는다.
# 데모 tcsh 는 HOME=/tmp/toolhub_demo/home 이고, 그 .tcshrc 의 mn/mnc 별칭은 /tmp/toolhub_demo/mn.sh 를 쓴다.
# 원복: bash /tmp/test.sh clean; rm -f /tmp/test.sh
D=/tmp/toolhub_demo
HOMED=$D/home
CONF=$D/conf/dir.conf
BIG=$D/big

# 한글 출력·python3 용 UTF-8 로캘 (ssh 비로그인 세션 대비)
case "$(locale -a 2>/dev/null | tr 'A-Z' 'a-z')" in
    *en_us.utf8*) export LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 ;;
    *c.utf8*)     export LANG=C.UTF-8 LC_ALL=C.UTF-8 ;;
esac
export PYTHONIOENCODING=utf-8

need_bundle() {
    if [ ! -x "$D/toolhub_os8" ] || [ ! -f "$D/mn.sh" ]; then
        echo "오류: $D/toolhub_os8 또는 mn.sh 가 없습니다. 번들(toolhub_demo.tar.gz)을 먼저 풀어 주세요:" >&2
        echo "      tar -C / -xf toolhub_demo.tar.gz" >&2
        exit 2
    fi
}

# HPC / 공통 툴 이름 (실제 저장소 폴더 이름)
HPC_TOOLS=("GPU 체크스크립트" "OS 환경설정 체크" auto_setup awx_script awxkit config_check copy gpu_install
           ip_change ldap_check ldap_setting pm_monitor redfish setup_check stress-test 조사)
COM_TOOLS=(dirmap gossh govendor)

desc_of() {
    case "$1" in
        "GPU 체크스크립트") echo "GPU 상태·드라이버 점검 스크립트" ;;
        "OS 환경설정 체크") echo "OS 환경설정 값 점검" ;;
        auto_setup)   echo "OS 설치 후 자동 설정 (os8_mgmt / os6_mgmt)" ;;
        awx_script)   echo "AWX 노드 정보 스크립트" ;;
        awxkit)       echo "AWX 명령줄 도구 모음" ;;
        config_check) echo "설정 점검 (os-check-script)" ;;
        copy)         echo "파일 일괄 복사" ;;
        gpu_install)  echo "GPU 드라이버 설치" ;;
        ip_change)    echo "IP 변경 (DHCP·keyfile)" ;;
        ldap_check)   echo "LDAP 연결 점검" ;;
        ldap_setting) echo "LDAP 클라이언트 설정" ;;
        pm_monitor)   echo "OS 설치 모니터링" ;;
        redfish)      echo "Redfish BIOS 설정 도구" ;;
        setup_check)  echo "new_setup 설치 상태 판정" ;;
        stress-test)  echo "부하 테스트 자동화" ;;
        조사)         echo "HPC 자산 조사 도구" ;;
        dirmap)       echo "디렉토리 지도 (mn 목록 관리)" ;;
        gossh)        echo "여러 서버에 같은 명령 동시 실행 (ssh)" ;;
        govendor)     echo "Go vendor 묶음 (폐쇄망 빌드용)" ;;
        *)            echo "$1" ;;
    esac
}

setup_demo() {
    need_bundle
    mkdir -p "$D/tools" "$D/conf" "$HOMED" || exit 1
    local t
    for t in "${HPC_TOOLS[@]}" "${COM_TOOLS[@]}"; do mkdir -p "$D/tools/$t"; done
    {
        echo "# toolhub 데모 dir.conf (mn 형식) - bash /tmp/test.sh 가 만든다"
        echo
        echo "[HPC]"
        for t in "${HPC_TOOLS[@]}"; do echo "$D/tools/$t | $(desc_of "$t")"; done
        echo "    (데모) 실제 서버에서는 /etc/dir/dir.conf 의 경로를 쓴다"
        echo
        echo "[공통]"
        for t in "${COM_TOOLS[@]}"; do echo "$D/tools/$t | $(desc_of "$t")"; done
        echo 'gossh | gossh -w a "uptime" 처럼 사용'
    } > "$CONF"
    cp "$D/recommend.conf.sample" "$D/conf/recommend.conf"
    : > "$HOMED/.mn_cd"
}

setup_big() {
    need_bundle
    if [ ! -f "$BIG/dir.conf" ] || [ ! -f "$BIG/recommend.conf" ]; then
        bash "$D/test/gen_big.sh" "$BIG" >/dev/null || { echo "오류: 큰 데이터 생성 실패" >&2; exit 1; }
    fi
}

start_shell() { # conf  label
    local conf=$1 label=$2
    mkdir -p "$HOMED"
    [ -f "$HOMED/mn_stats.log" ] || : > "$HOMED/mn_stats.log"   # 자주 검색됨 순위 시험용
    cat > "$HOMED/.tcshrc" <<EOF
# toolhub 데모 전용 (bash /tmp/test.sh 가 만든다). 설치된 mn 대신 데모 mn.sh 를 쓴다.
setenv MN_CONF "$conf"
setenv MN_STATS "$HOMED/mn_stats.log"
alias mn 'env MN_HOOK=1 bash $D/mn.sh tui \\!* ; source \$HOME/.mn_cd'
alias mnc 'env MN_HOOK=1 bash $D/mn.sh list \\!* ; source \$HOME/.mn_cd'
set prompt = "[toolhub-demo %c]%# "
EOF
    : > "$HOMED/.mn_cd"
    cat <<EOF

==================== toolhub 데모 ($label) ====================
  mn        TUI 를 연다. 마우스로 탭·줄을 클릭하거나 키보드를 쓴다.
            (↑↓ 이동, Enter 실행, Tab 추천작업, ←/→ 툴 탭, / 검색, ? 도움말, q 종료)
  mnc       목록만 출력한다.   mnc 2  → 2번 폴더로 이동
  mnc -r gossh      gossh 추천 작업 보기
  글자 복사: Shift+드래그
  끝내려면 exit  (원래 쉘로 돌아온다)
  설정 파일: $conf
==============================================================

EOF
    cd "$HOMED" || exit 1
    env HOME="$HOMED" tcsh
    echo "데모 쉘을 끝냈습니다. 지우려면: bash /tmp/test.sh clean; rm -f /tmp/test.sh"
}

case "${1:-}" in
    "")
        setup_demo
        start_shell "$CONF" "데모 데이터"
        ;;
    big)
        setup_demo
        setup_big
        start_shell "$BIG/dir.conf" "큰 데이터: 1000 항목, 50 툴 x 20 작업"
        ;;
    auto)
        setup_demo
        setup_big
        cd "$D" || exit 1
        echo "==== toolhub 자동 점검 ($(hostname), $(date '+%F %T')) ===="
        rc=0
        echo
        echo "---- 통합 점검 (계획서 12장 1~6) ----"
        python3 "$D/test/integ_check.py" || rc=1
        echo
        echo "---- 성능 시험 (계획서 9장 목표, 12장 1~7) ----"
        python3 "$D/test/perf_check.py" || rc=1
        echo
        if [ $rc -eq 0 ]; then echo "==== 결과: 전부 PASS ===="; else echo "==== 결과: FAIL 있음 (위 FAIL 줄 확인) ===="; fi
        exit $rc
        ;;
    clean)
        rm -rf "$D"
        echo "지웠습니다: $D   (스크립트도 지우려면: rm -f /tmp/test.sh)"
        ;;
    -h|--help|help)
        sed -n '2,12p' "$0"
        ;;
    *)
        echo "사용법: bash /tmp/test.sh [auto|big|clean]" >&2
        exit 2
        ;;
esac
