#!/usr/bin/env bash
# setup.sh — 폐쇄망(오프라인) 정적 빌드 스크립트.
# 내장 vendor/ (govmomi v0.55.1)를 사용해 외부 네트워크 없이 빌드합니다.
set -euo pipefail
cd "$(dirname "$0")"

if ! command -v go >/dev/null 2>&1; then
  if [ -x /usr/local/go/bin/go ]; then
    export PATH="$PATH:/usr/local/go/bin"
  elif [ -x /opt/go1.20/bin/go ]; then
    export PATH="/opt/go1.20/bin:$PATH"
  else
    echo "오류: go 를 찾을 수 없습니다. Go 툴체인을 설치하거나 내장된 bin/esxi-vm-delete 바이너리를 그대로 사용하십시오." >&2
    exit 2
  fi
fi

export GOPROXY=off
if [ -d vendor ]; then
  export GOFLAGS=-mod=vendor
fi

mkdir -p bin
printf '  빌드: esxi-vm-delete ... '
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/esxi-vm-delete ./cmd/esxi-vm-delete
echo '-> bin/esxi-vm-delete'

chmod +x bin/esxi-vm-delete setup.sh 2>/dev/null || true
