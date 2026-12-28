#!/usr/bin/env bash
# script.sh 실행 호환 래퍼 (기존 run_worklog_ai.sh 호출 유지용)
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec bash "${SCRIPT_DIR}/script.sh" "$@"
