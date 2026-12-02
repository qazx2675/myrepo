#!/usr/bin/env bash
# build_os6.sh — RHEL 6(커널 2.6.32)용 정적 바이너리 빌드 (Go 1.20.x 필수)
set -euo pipefail
cd "$(dirname "$0")"

if [ -d /opt/go1.20/bin ]; then
    export PATH="/opt/go1.20/bin:${PATH}"
fi

if ! command -v go >/dev/null 2>&1; then
    echo "[ERROR] go 를 찾을 수 없습니다 (/opt/go1.20/bin 확인)." >&2
    exit 2
fi

gover=$(go version)
echo "빌드 툴체인: ${gover}"
case "$gover" in
    *" go1.20."*) ;;
    *)
        echo "[경고] Go 1.20.x가 아닙니다. RHEL 6(커널 2.6.32)에서 실행되지 않을 수 있습니다." >&2
        ;;
esac

mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/iloraid_os6 ./cmd/iloraid
chmod +x bin/iloraid_os6
echo "-> bin/iloraid_os6 빌드 완료"
