#!/bin/bash
# gpu_install.sh - list 의 GPU 서버에 NVIDIA 드라이버(.run)와 DCGM 4 를 설치한다.
# 실제 작업은 같은 폴더의 gpu_install_os8(Go 바이너리)가 하고, 이 스크립트는 user 를 고르고 인자를 넘긴다.
# 사용법: bash gpu_install.sh [list(기본 {user}.txt)] [autofs경로(기본 AUTOFS_PATH)] [-p 동시대수(기본 100)] [--skip-dcgm]

USER_ROUTE=""    # user 메뉴(info_mn.sh, info.sh)가 있는 디렉토리 (01.AWX_nodeinfo 의 user_route 와 같은 값)
AUTOFS_PATH=""   # GPU 설치파일(.run)이 있는 autofs 디렉토리 (인자를 안 주면 이 값을 씀)
MOUNT_USER=""    # 마운트 판정용 계정: 대상 서버에서 /user/${MOUNT_USER} 가 붙는지 확인 (비우면 전부 scp)
GOSSH=""         # gossh 경로 (비우면 PATH 에서 찾음)
GOSCP=""         # goscp 경로 (비우면 이 스크립트와 같은 폴더, 없으면 PATH 에서 찾음)
# NVIDIA 보안 공지의 "Updated Version" (Linux, Tesla). 새 공지가 나오면 여기만 고친다. (비우면 판정하지 않음)
# 2026-12 공지: https://github.com/NVIDIA/product-security/blob/main/2026/5950/5950.md
SECURITY_FIXED="580.196.11 595.112.13 620.70.10"
SECURITY_NOTE="2026-12 NVIDIA 보안 공지 (CVE-2026-65152)"

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN="$DIR/gpu_install_os8"

usage() {
    echo "사용법: bash gpu_install.sh [list파일] [autofs경로] [-p 동시대수] [--skip-dcgm]"
    echo "  list파일    기본값은 고른 user 의 {user}.txt (스크립트와 같은 폴더, 줄마다 '호스트 [드라이버버전]')"
    echo "  autofs경로  기본값은 스크립트 맨 위의 AUTOFS_PATH"
    echo "  -p N        동시 처리 대수 (기본 100, 최대 450)"
    echo "  --skip-dcgm DCGM 을 설치하지 않음 (설치된 DCGM 은 삭제할지 물어봄)"
}

# 위치 인자(list, autofs경로)와 옵션(-p N, --skip-dcgm)을 나눈다. 옵션은 어느 위치에나 올 수 있다.
POS=()
OPTS=()
while [ $# -gt 0 ]; do
    case "$1" in
        -h|--help)   # 자세한 사용법은 바이너리가 출력한다
            if [ -f "$BIN" ]; then [ -x "$BIN" ] || chmod +x "$BIN" 2>/dev/null; exec "$BIN" -h; fi
            usage; exit 0 ;;
        -p)
            if [ $# -lt 2 ]; then echo "-p 옵션에 값이 필요합니다" >&2; exit 2; fi
            OPTS+=("-p" "$2"); shift 2 ;;
        --skip-dcgm) OPTS+=("$1"); shift ;;
        -?*) usage; echo "알 수 없는 옵션: $1" >&2; exit 2 ;;
        *) POS+=("$1"); shift ;;
    esac
done

# 두 번째 위치 인자가 없거나 비어 있으면 AUTOFS_PATH 를 쓴다.
AUTOFS="${POS[1]:-$AUTOFS_PATH}"
if [ -z "$AUTOFS" ]; then
    usage
    echo "autofs 경로가 없습니다. 인자로 주거나 스크립트 맨 위 AUTOFS_PATH 를 채우세요." >&2
    exit 2
fi

if [ ! -f "$BIN" ]; then
    echo "실행 파일이 없습니다: $BIN" >&2
    exit 2
fi
# zip·Windows 복사로 실행 권한이 빠진 경우
if [ ! -x "$BIN" ] && ! chmod +x "$BIN" 2>/dev/null; then
    echo "실행 권한이 없습니다: $BIN (chmod +x 로 권한을 주세요)" >&2
    exit 2
fi

# 01.AWX_nodeinfo 처럼 info_mn.sh 메뉴에서 번호를 받아 info.sh 로 user 이름을 얻는다.
# 화면에 보일 것은 stderr 로, user 이름만 stdout 으로 내보낸다.
select_user() {
    local f n u
    cd "$DIR" || exit 2
    for f in info_mn.sh info.sh; do
        if [ ! -f "$USER_ROUTE/$f" ]; then
            echo "user 메뉴 스크립트가 없습니다: $USER_ROUTE/$f (스크립트 맨 위 USER_ROUTE 를 확인하세요)" >&2
            exit 2
        fi
    done
    bash "$USER_ROUTE/info_mn.sh" >&2
    read -r -p "Input Number: " n
    if [[ ! $n =~ ^[0-9]+$ ]]; then
        echo "번호를 숫자로 입력하세요: '$n'" >&2
        exit 2
    fi
    u=$(bash "$USER_ROUTE/info.sh" "$n")
    if [[ ! $u =~ ^[A-Za-z0-9._-]+$ ]]; then
        echo "번호 $n 에 맞는 user 를 찾지 못했습니다: '$u'" >&2
        exit 2
    fi
    echo "$u"
}
GI_USER=$(select_user) || exit 2

# list 를 인자로 주지 않으면 그 user 의 {user}.txt 를 쓴다.
LIST="${POS[0]:-$DIR/$GI_USER.txt}"
echo "user: $GI_USER, 대상 목록: $LIST"
if [ ! -f "$LIST" ]; then
    echo "대상 목록 파일이 없습니다: $LIST (줄마다 '호스트 [드라이버버전]' 을 적어 만드세요)" >&2
    exit 2
fi

ARGS=("$AUTOFS" "$LIST")   # 바이너리는 autofs경로, list 순서로 받는다
ARGS+=("${POS[@]:2}")   # 남는 위치 인자는 Go 가 오류로 처리한다
ARGS+=("${OPTS[@]}" "-user" "$GI_USER" "-history" "$DIR/LOG/history.log")
[ -n "$MOUNT_USER" ] && ARGS+=("-mount-user" "$MOUNT_USER")
[ -n "$GOSSH" ] && ARGS+=("-gossh" "$GOSSH")
[ -n "$GOSCP" ] && ARGS+=("-goscp" "$GOSCP")
[ -n "$SECURITY_FIXED" ] && ARGS+=("-security-fixed" "$SECURITY_FIXED" "-security-note" "$SECURITY_NOTE")

# fail_list, logs/ 는 실행한 곳(현재 디렉토리)에, 이력(LOG/history.log)은 이 스크립트와 같은 폴더에 생긴다. 종료코드는 Go 의 것을 그대로 쓴다.
exec "$BIN" "${ARGS[@]}"
