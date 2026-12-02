#!/usr/bin/env bash
# raid0.sh — HPE iLO 관리망 다중 서버 RAID 일괄 구성 래퍼
# RHEL 6(커널 2.6.32, bash 4.1) 및 최신 Linux 호환

set -u

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
cd "$SCRIPT_DIR" || exit 1

kmajor=$(uname -r 2>/dev/null | cut -d. -f1)
case "$kmajor" in
    ''|*[!0-9]*) kmajor=99 ;;
esac

if [ "$kmajor" -lt 3 ]; then
    BIN="bin/iloraid_os6"
    BUILD_SCRIPT="build_os6.sh"
else
    BIN="bin/iloraid"
    BUILD_SCRIPT="build.sh"
fi

if [ -f "$BIN" ] && [ ! -x "$BIN" ]; then
    chmod +x "$BIN" 2>/dev/null || true
fi

if [ ! -x "$BIN" ]; then
    if command -v go >/dev/null 2>&1; then
        echo "바이너리 ${BIN} 이(가) 없어 Go로 빌드합니다 (bash ${BUILD_SCRIPT}) ..." >&2
        bash "./${BUILD_SCRIPT}" >&2 || exit 1
    else
        echo "[ERROR] 바이너리(${BIN})를 찾을 수 없고 'go'도 설치되어 있지 않습니다." >&2
        echo "        bin/ 폴더를 포함해 저장소 전체를 복사했는지 확인하세요." >&2
        exit 1
    fi
fi

exec "./${BIN}" "$@"
