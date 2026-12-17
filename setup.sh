#!/usr/bin/env bash
# setup.sh — RHEL/Rocky 8+ 정적 바이너리(rhel-health-check) 빌드 스크립트
# 폐쇄망 운영 서버에는 이미 사전 빌드된 rhel-health-check 바이너리가 커밋되어 있어 빌드 없이 바로 실행 가능합니다.
set -euo pipefail

cd "$(dirname "$0")"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o rhel-health-check .
chmod +x rhel-health-check health_check.sh
echo "빌드 완료: $(pwd)/rhel-health-check"
