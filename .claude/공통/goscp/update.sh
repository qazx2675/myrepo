#!/bin/bash
# goscp 배포(업데이트) 스크립트.
# 이 스크립트가 놓인 서버(대상서버) 위에서 직접 실행해서, 저장소에 포함된
# 사전 빌드 바이너리(goscp)를 시스템 경로로 배포한다. (빌드는 하지 않는다)
#
# 아래 값만 채운 뒤 실행하세요.

# 대상서버: 이 스크립트를 실행해도 되는 서버의 호스트명 또는 IP (여기 외 서버에서 실행하면 거부됨)
TARGET_SERVER=""
# 복사될위치1: goscp 바이너리가 복사될 기본 경로
DEST1="/usr/local/bin"
# 복사될위치2: 선택적 추가 경로 (예: "/usr/bin", 필요 없으면 비워둠)
DEST2=""

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

for name in TARGET_SERVER DEST1; do
    if [ -z "${!name}" ]; then
        echo "변수 ${name} 값이 비어 있습니다. update.sh 상단에서 먼저 채워주세요." >&2
        exit 1
    fi
done

current_host="$(hostname -f 2>/dev/null || hostname)"
current_short_host="$(hostname)"
current_ips="$(hostname -I 2>/dev/null || true)"
if [ "$current_host" != "$TARGET_SERVER" ] && [ "$current_short_host" != "$TARGET_SERVER" ] \
    && ! echo " $current_ips " | grep -qw "$TARGET_SERVER"; then
    echo "이 스크립트는 대상서버(${TARGET_SERVER})에서만 실행할 수 있습니다." >&2
    echo "  현재 호스트: ${current_host} / IP: ${current_ips}" >&2
    exit 1
fi

if [ ! -f "goscp" ]; then
    echo "goscp(사전 빌드 바이너리)를 찾을 수 없습니다: ${SCRIPT_DIR}/goscp" >&2
    exit 1
fi

force_copy() {
    local src="$1" dst="$2"
    mkdir -p "$(dirname "$dst")"
    rm -f "$dst"
    cp -f "$src" "$dst"
    chmod 755 "$dst"
    echo "  -> $dst"
}

echo "[1] 복사될위치1 -> goscp: ${DEST1}"
force_copy "${SCRIPT_DIR}/goscp" "${DEST1%/}/goscp"

if [ -n "$DEST2" ]; then
    echo "[2] 복사될위치2 -> goscp: ${DEST2}"
    force_copy "${SCRIPT_DIR}/goscp" "${DEST2%/}/goscp"
fi

echo "완료."
