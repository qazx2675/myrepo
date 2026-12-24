#!/usr/bin/env bash
# make_dist.sh — auth_info 배포 폴더를 소스에서 새로 만든다 (리눅스에서 실행, 배포판에는 넣지 않음).
#
# 사용법: bash dist/make_dist.sh [출력 폴더]     (기본 results/dist_stage, 있으면 지우고 다시 만듦)
#   환경변수: GO8 (RHEL8 용 go, 기본 /opt/go1.26.5/bin/go), GO6 (RHEL6 용 Go 1.20, 기본 /opt/go1.20/bin/go)
# bin/auth_info_core 는 cmd/biostool 을 -tags acctonly 로 빌드한 것 (계정 기능만, BIOS 코드 없음).
set -euo pipefail
cd "$(dirname "$0")/.."
out="${1:-results/dist_stage}"
GO8="${GO8:-/opt/go1.26.5/bin/go}"
GO6="${GO6:-/opt/go1.20/bin/go}"
export GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOFLAGS=-buildvcs=false

case "$("$GO6" version)" in
  *" go1.20"*) ;;
  *) echo "오류: GO6($GO6) 은 Go 1.20 이어야 합니다 (RHEL6 커널 2.6.32)" >&2; exit 1 ;;
esac
if [ -e "$out" ] && [ -n "$(ls -A "$out")" ] && [ ! -f "$out/auth_info.sh" ]; then
  echo "오류: $out 은 배포 폴더가 아닙니다 (지우지 않음)" >&2
  exit 1
fi
rm -rf "$out"
mkdir -p "$out/bin"
put() { sed 's/\r$//' "$1" >"$out/$2"; } # 배포 텍스트는 모두 LF
put dist/auth_info.sh auth_info.sh # 먼저 넣어 두면 도중에 실패해도 다음에 지우고 다시 만들 수 있다

# BIOS 명령이 실제로 빠졌는지 심볼로 확인 (배포 바이너리는 -s 라 따로 빌드해 본다)
chk="$(mktemp)"
trap 'rm -f "$chk"' EXIT
"$GO8" build -tags acctonly -o "$chk" ./cmd/biostool
syms="$("$GO8" tool nm "$chk")"
if printf '%s\n' "$syms" | grep -E ' main\.(cmdCheck|cmdAllCheck|cmdBios|cmdDump|cmdUcsm|cmdProfile|cmdTrs|cmdTrsCisco|doCheck)$'; then
  echo "오류: 계정 전용 바이너리에 BIOS 명령이 남아 있습니다" >&2
  exit 1
fi
printf '%s\n' "$syms" | grep ' main\.cmdAccount$' >/dev/null || { echo "오류: 심볼을 읽지 못했습니다" >&2; exit 1; }

build() { # <go> <접미사>
  "$1" version
  "$1" build -trimpath -tags acctonly -ldflags "-s -w" -o "$out/bin/auth_info_core$2" ./cmd/biostool
  "$1" build -trimpath -ldflags "-s -w" -o "$out/bin/auth_info$2" ./cmd/auth_info
}
build "$GO8" ""
build "$GO6" _os6

for f in encrypt.sh lib.sh; do put "$f" "$f"; done
for f in install.sh auth_info.sh account_create.sh account_verify.sh account_fix_crontab.sh LINK_VERSION bios.conf.example user.txt.example rf.conf.example README.md 사용법.txt; do put "dist/$f" "$f"; done
mkdir -p "$out/help" # 도움말의 실행 결과 예시
for f in create verify cron fix passwd encrypt; do put "help/$f.txt" "help/$f.txt"; done
mkdir -p "$out/fonts" # 한글 글꼴이 없는 서버용 (auth_info korean, OFL)
cp fonts/NanumGothicCoding-Regular.ttf fonts/OFL.txt "$out/fonts/"
chmod 644 "$out"/fonts/*
put dist/gitignore .gitignore
put dist/gitattributes .gitattributes
chmod 755 "$out"/*.sh "$out"/bin/*
(cd "$out" && find . -type f | sort && sha256sum bin/*)
