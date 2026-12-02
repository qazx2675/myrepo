#!/usr/bin/env bash
# build.sh — 일반 Linux(RHEL 7/8/9+, 커널 3.x 이상)용 정적 바이너리 빌드
set -euo pipefail
cd "$(dirname "$0")"

if ! command -v go >/dev/null 2>&1; then
    echo "[ERROR] go 를 찾을 수 없습니다." >&2
    exit 2
fi

mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/iloraid ./cmd/iloraid
chmod +x bin/iloraid
echo "-> bin/iloraid 빌드 완료 ($(go version))"
