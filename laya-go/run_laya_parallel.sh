#!/usr/bin/env bash
# run_laya_parallel.sh — ./laya-runner run 호환 래퍼 (기존 script.sh 동일 사용법)
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec "${SCRIPT_DIR}/laya-runner" run "$@"
