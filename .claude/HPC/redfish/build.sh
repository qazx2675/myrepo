#!/usr/bin/env bash
# build.sh — os8(RHEL8) 용 정적 바이너리 빌드: bin/biostool
#
# 사용법: bash build.sh        (RHEL6 용은 build_os6.sh)
set -euo pipefail
cd "$(dirname "$0")"

if ! command -v go >/dev/null 2>&1; then
  echo "오류: go 를 찾을 수 없습니다. 빌드 완료 바이너리(bin/biostool)를 사용하십시오." >&2
  exit 2
fi

mkdir -p bin
echo "빌드: $(go version)"
# 계정 생성·변경 코드가 섞이지 않았는지 심볼로 확인한다 (배포 바이너리는 -s 라 따로 빌드해 본다). 계정 기능은 auth_info 에만 있다.
chk="$(mktemp)"
trap 'rm -f "$chk"' EXIT
CGO_ENABLED=0 go build -o "$chk" ./cmd/biostool
syms="$(go tool nm "$chk")"
if printf '%s\n' "$syms" | grep -E ' main\.(cmdAccount|cmdHandoff|\(\*acctEnv\)\.)'; then
  echo "오류: biostool 에 계정 코드가 남아 있어 빌드를 멈춥니다" >&2
  exit 1
fi
printf '%s\n' "$syms" | grep ' main\.cmdBios$' >/dev/null || { echo "오류: 심볼을 읽지 못했습니다" >&2; exit 1; }
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/biostool ./cmd/biostool
echo "-> bin/biostool"
