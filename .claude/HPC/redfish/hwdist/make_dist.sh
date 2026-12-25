#!/usr/bin/env bash
# make_dist.sh — hw_info 배포 폴더를 소스에서 새로 만든다 (배포판에는 넣지 않음).
#
# 사용법: bash hwdist/make_dist.sh [출력 폴더]     (기본 results/hw_dist_stage, 있으면 지우고 다시 만듦)
#   환경변수: GO8 (RHEL8 용 go, 기본 /opt/go1.26.5/bin/go), GO6 (RHEL6 용 Go 1.20, 기본 /opt/go1.20/bin/go)
# bin/hw_info_core 는 cmd/biostool 을 -tags hwonly 로 빌드한 것 (읽기만, BIOS 설정·계정 코드 없음).
set -euo pipefail
cd "$(dirname "$0")/.."
out="${1:-results/hw_dist_stage}"
GO8="${GO8:-/opt/go1.26.5/bin/go}"
GO6="${GO6:-/opt/go1.20/bin/go}"
export GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOFLAGS="-buildvcs=false -mod=vendor"
case "$("$GO6" version)" in
  *" go1.20"*) ;;
  *) echo "오류: GO6($GO6) 은 Go 1.20 이어야 합니다 (RHEL6 커널 2.6.32)" >&2; exit 1 ;;
esac
if [ -e "$out" ] && [ -n "$(ls -A "$out")" ] && [ ! -f "$out/hw_info.sh" ]; then
  echo "오류: $out 은 배포 폴더가 아닙니다 (지우지 않음)" >&2
  exit 1
fi
rm -rf "$out"
mkdir -p "$out/bin"
put() { sed 's/\r$//' "$1" >"$out/$2"; }
put hwdist/hw_info.sh hw_info.sh

# 쓰기 명령이 빠졌는지 심볼로 확인
chk="$(mktemp)"
trap 'rm -f "$chk"' EXIT
"$GO8" build -tags hwonly -o "$chk" ./cmd/biostool
syms="$("$GO8" tool nm "$chk")"
if printf '%s\n' "$syms" | grep -E ' main\.(cmdCheck|cmdBios|cmdAccount|doCheck|\(\*Client\)\.(Patch|PatchIfMatch|PostJob|AccountPost|AccountPatch|AccountDelete))$'; then
  echo "오류: 읽기 전용 바이너리에 쓰기 코드가 남아 있습니다" >&2
  exit 1
fi
printf '%s\n' "$syms" | grep ' main\.cmdHW$' >/dev/null || { echo "오류: 심볼을 읽지 못했습니다" >&2; exit 1; }

"$GO8" build -trimpath -tags hwonly -ldflags "-s -w" -o "$out/bin/hw_info_core" ./cmd/biostool
"$GO6" build -trimpath -tags hwonly -ldflags "-s -w" -o "$out/bin/hw_info_core_os6" ./cmd/biostool
for f in encrypt.sh lib.sh bios.conf.example; do put "$f" "$f"; done
for f in install.sh VERSION README.md 사용법.txt user.txt.example; do put "hwdist/$f" "$f"; done
put hwdist/gitignore .gitignore
put dist/gitattributes .gitattributes
chmod 755 "$out"/*.sh "$out"/bin/*
(cd "$out" && find . -type f | sort && sha256sum bin/*)
