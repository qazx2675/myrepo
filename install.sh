#!/usr/bin/env bash
# 저장소 루트 원클릭 오프라인 설치·점검 진입점
# 폴더 구조를 바꾸지 않고 laya-go/install.sh 를 찾아 실행합니다.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET_INSTALL="${ROOT_DIR}/laya-go/install.sh"

if [[ ! -f "$TARGET_INSTALL" ]]; then
  printf '[ERROR] 설치 스크립트를 찾을 수 없습니다: %s\n' "$TARGET_INSTALL" >&2
  exit 1
fi

exec bash "$TARGET_INSTALL" "$@"
