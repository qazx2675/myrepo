#!/usr/bin/env bash
# install.sh — hw_info(하드웨어 상태 모으기) 설치·업그레이드. root 로 실행.
#
# 사용법: bash install.sh [--prefix <폴더>]      (기본 /opt/hw_info)
#   바이너리·스크립트·문서만 바꾼다. 이미 있는 설정(hw_info.conf bios.conf user.txt)과 비밀번호 파일, results/ 는 그대로 둔다.
#   질문은 Enter 로 건너뛸 수 있고, 터미널이 아니면 묻지 않는다.
#   환경변수: HW_INFO_LINK_DIR (명령 링크 폴더, 기본 /usr/local/bin)
# (RHEL6 의 bash 4.1 에서도 동작해야 한다.)
set -euo pipefail
die() { echo "오류: $*" >&2; exit 1; }

prefix=/opt/hw_info
while [ $# -gt 0 ]; do
  case "$1" in
    --prefix) [ $# -ge 2 ] || die "--prefix 에는 폴더가 필요합니다"; prefix="$2"; shift 2 ;;
    --prefix=*) prefix="${1#*=}"; shift ;;
    -h | --help) sed -n '2,8p' "$0"; exit 0 ;;
    *) die "알 수 없는 옵션 $1 (bash install.sh -h)" ;;
  esac
done
while [ "${prefix%/}" != "$prefix" ]; do prefix="${prefix%/}"; done
case "$prefix" in /*) ;; *) die "--prefix 는 / 로 시작하는 전체 경로여야 합니다" ;; esac
[ "$(id -u)" = 0 ] || die "root 로 실행하십시오"
linkdir="${HW_INFO_LINK_DIR:-/usr/local/bin}"
src="$(cd "$(dirname "$0")" && pwd -P)"
programs="bin/hw_info_core bin/hw_info_core_os6 hw_info.sh encrypt.sh lib.sh install.sh"
docs="VERSION README.md 사용법.txt bios.conf.example user.txt.example"
for f in $programs $docs; do [ -f "$src/$f" ] || die "$src/$f 이(가) 없습니다 (폴더째 내려받았는지 확인하십시오)"; done
if [ -d "$prefix" ] && [ -n "$(ls -A "$prefix")" ] && [ ! -f "$prefix/hw_info.sh" ]; then
  die "$prefix 은(는) 다른 용도의 폴더입니다. --prefix 로 다른 폴더를 주십시오"
fi

mkdir -p "$prefix/bin"
if [ "$src" != "$prefix" ]; then
  for f in $programs $docs; do
    cp "$src/$f" "$prefix/$f.new"
    mv -f "$prefix/$f.new" "$prefix/$f"
  done
fi
for f in $programs; do chmod 755 "$prefix/$f"; done
cd "$prefix"
. ./lib.sh
select_bin || exit 2
"$BIN" -h >/dev/null || die "$prefix/$BIN 을 실행할 수 없습니다"
echo "설치: $prefix"

cmd="$linkdir/hw_info"
if [ -L "$cmd" ] || [ ! -e "$cmd" ]; then
  mkdir -p "$linkdir"
  ln -sfn "$prefix/hw_info.sh" "$cmd"
  echo "명령: $cmd"
else
  echo "주의: $cmd 가 이미 있는 다른 파일이라 바꾸지 않았습니다. bash $prefix/hw_info.sh 로 실행하십시오" >&2
fi

[ -t 0 ] || { echo "터미널이 아니어서 묻지 않습니다. hw_info.conf 에 bios_dir=, health_dir= 를 적을 수 있습니다"; setup_jump; exit 0; }

ask_dir() { # <설정 키> <그 폴더에 있어야 할 파일> <이름> <후보 폴더...>
  local key="$1" need="$2" what="$3" now guess="" d ans
  shift 3
  now="$(conf_val hw_info.conf "$key" "")"
  for d in "$now" "$@"; do
    if [ -n "$d" ] && [ -f "$d/$need" ]; then guess="$(cd "$d" && pwd -P)"; break; fi
  done
  while :; do
    printf '%s 폴더%s: ' "$what" "$([ -n "$guess" ] && echo " [$guess]" || echo " (Enter=건너뜀)")"
    IFS= read -r ans || { echo; return 0; }
    [ -n "$ans" ] || ans="$guess"
    [ -n "$ans" ] || return 0
    if [ -f "$ans/$need" ]; then
      set_conf_val hw_info.conf "$key" "$(cd "$ans" && pwd -P)"
      return 0
    fi
    echo "  $ans 에 $need 이(가) 없습니다."
  done
}
ask_dir bios_dir bios.sh "bios.sh" "$(conf_val /opt/auth_info/auth_info.conf bios_dir "")" /root/server_vm_python/redhfish/V2 /root/redfish
ask_dir health_dir health_check.sh "health_check.sh(OS 로그 점검)" /opt/rhel-log-health-check /root/rhel-log-health-check
b="$(conf_val hw_info.conf bios_dir "")"
if [ -n "$b" ]; then
  echo "BMC 계정과 비밀번호는 $b 의 파일을 함께 씁니다"
  # 기본 위치가 아니면 bios.sh 가 찾을 수 있게 적어 둔다
  if [ "$prefix" != /opt/hw_info ] && [ -f "$b/bios.conf" ]; then set_conf_val "$b/bios.conf" hw_info_dir "$prefix"; fi
elif [ ! -f bios.conf ]; then
  echo "bios.sh 없이 쓰려면: cp bios.conf.example bios.conf (user= 입력), bash encrypt.sh, 그리고 user.txt 에 서버 적기"
fi
setup_jump
