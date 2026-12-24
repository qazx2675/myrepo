#!/usr/bin/env bash
# auth_info.sh — 어느 폴더에서든 `auth_info` 로 부르는 실행 래퍼 (install.sh 가 명령 링크를 만든다).
#
# 하는 일: 설치 폴더로 이동 → OS 에 맞는 바이너리 선택 → auth_info 실행.
#   설치 폴더로 이동하므로 지금 폴더에 있는 같은 이름의 스크립트를 잘못 실행하지 않고,
#   결과(results/, auth_info_out/)는 늘 설치 폴더에 모인다.
#   -w, -hosts 의 상대경로는 부른 폴더에 그 파일이 있으면 그 기준, 없으면 설치 폴더 기준이다.
set -euo pipefail
caller="$PWD"
cd "$(dirname "$(readlink -f "$0")")"

# 커널 메이저 < 3 (RHEL6) 이면 os6 바이너리 (lib.sh select_bin 과 같은 규칙)
kmajor="$(uname -r | cut -d. -f1)"
case "$kmajor" in '' | *[!0-9]*) kmajor=99 ;; esac
bin="$PWD/bin/auth_info"
[ "$kmajor" -ge 3 ] || bin="$PWD/bin/auth_info_os6"
if [ ! -x "$bin" ]; then
  echo "오류: $bin 이(가) 없거나 실행할 수 없습니다 (bash install.sh 로 다시 설치하십시오)" >&2
  exit 2
fi

from_caller() { # <경로>
  case "$1" in
    "" | /*) printf '%s' "$1" ;;
    *) if [ -e "$caller/$1" ]; then printf '%s' "$caller/$1"; else printf '%s' "$1"; fi ;;
  esac
}

args=()
while [ $# -gt 0 ]; do
  case "$1" in
    -w | --w | -hosts | --hosts)
      args+=("$1")
      if [ $# -gt 1 ]; then
        shift
        args+=("$(from_caller "$1")")
      fi
      ;;
    -w=* | --w=* | -hosts=* | --hosts=*) args+=("${1%%=*}=$(from_caller "${1#*=}")") ;;
    *) args+=("$1") ;;
  esac
  shift
done
exec "$bin" ${args[@]+"${args[@]}"}
