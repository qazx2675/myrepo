#!/usr/bin/env bash
# setup.sh — 빌드. 의존성은 go.mod/go.sum 기준으로 내려받는다 (처음 빌드는 인터넷 필요).
set -euo pipefail
cd "$(dirname "$0")"

go build -o numa_preferht_setting main.go
echo "빌드 완료: $(pwd)/numa_preferht_setting"
