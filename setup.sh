#!/usr/bin/env bash
# setup.sh — 소스 빌드(인터넷이 되는 곳 전용).
# 폐쇄망에는 빌드 도구가 없으므로 저장소의 사전 빌드 바이너리(goscp = Rocky/RHEL 8+)를 쓴다.
set -euo pipefail
cd "$(dirname "$0")"
go mod download
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o goscp .
echo "빌드 완료: $(pwd)/goscp"
