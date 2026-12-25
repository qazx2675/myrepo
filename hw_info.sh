#!/usr/bin/env bash
# hw_info.sh — 하드웨어 상태 모으기(hw_info) 실행 래퍼. install.sh 가 `hw_info` 명령 링크를 만든다.
#
# 사용법:
#   hw_info [옵션]          BMC 에서 부품 상태와 장애 기록을 읽음 (옵션은 hw_info -h). 읽기만 함
#   hw_info -J <경유서버>   BMC 에 직접 닿지 않을 때 이 서버의 SSH 통로로 접속 (이름을 빼면 REDFISH_SSH_JUMP 의 서버)
#
# 맡지 않는 일은 맡은 툴로 넘긴다 (-J 도 함께):
#   hw_info bios [...]      BIOS 값 점검·수정 = bash bios.sh [...]
#   hw_info account|create|verify|fix|passwd [...]   계정 = auth_info [...]
#   hw_info log [...]       OS 로그 점검 = rhel-log-health-check 의 health_check.sh [...]
#
# 설정(hw_info.conf): bios_dir=<bios.sh 폴더> health_dir=<health_check.sh 폴더>   (install.sh 가 묻고 적는다)
#   bios_dir 이 있으면 그 폴더의 bios.conf, 비밀번호 파일, user.txt 를 함께 쓴다. 결과는 늘 이 폴더의 results/ 에 둔다.
# (RHEL6 의 bash 4.1 에서도 동작해야 한다.)
set -euo pipefail
caller="$PWD"
cd "$(dirname "$(readlink -f "$0")")"
home="$PWD"
. ./lib.sh
take_jump "$@"; set -- ${REST[@]+"${REST[@]}"} # -J <경유서버>
screen_wrap "$caller" "$home/hw_info.sh" "$@"

missing() { # <무엇> <설정 키>
  echo "오류: $1 위치를 모릅니다. $home/hw_info.conf 에 $2=<폴더> 를 적거나 bash $home/install.sh 를 다시 실행하십시오" >&2
  exit 1
}
bios_dir="$(conf_val hw_info.conf bios_dir "")"
case "${1:-}" in
  bios)
    shift
    if [ -z "$bios_dir" ] || [ ! -f "$bios_dir/bios.sh" ]; then missing "bios.sh" bios_dir; fi
    need_jump "$bios_dir" bios.sh
    echo "→ BIOS 값은 bios.sh 가 맡습니다 ($bios_dir)" >&2
    cd "$caller" 2>/dev/null || true
    exec bash "$bios_dir/bios.sh" "$@"
    ;;
  account | create | verify | fix | passwd)
    cmd="$1"
    shift
    [ "$cmd" != account ] || cmd=create
    conf="$(main_conf)" || exit 1
    dir="$(conf_val "$conf" auth_info_dir /opt/auth_info)"
    if [ ! -f "$dir/auth_info.sh" ]; then
      echo "오류: auth_info 가 $dir 에 없습니다 (bios.conf 의 auth_info_dir)" >&2
      exit 1
    fi
    need_jump "$dir" auth_info
    echo "→ 계정은 auth_info 가 맡습니다 ($dir)" >&2
    cd "$caller" 2>/dev/null || true
    exec bash "$dir/auth_info.sh" "$cmd" "$@"
    ;;
  log)
    shift
    dir="$(conf_val hw_info.conf health_dir "")"
    if [ -z "$dir" ] || [ ! -f "$dir/health_check.sh" ]; then missing "health_check.sh" health_dir; fi
    [ -z "${BIOS_JUMP:-}" ] || echo "주의: OS 로그 점검은 gossh 로 접속하므로 -J 는 쓰지 않습니다" >&2
    echo "→ OS 로그는 rhel-log-health-check 가 맡습니다 ($dir)" >&2
    cd "$caller" 2>/dev/null || true
    unset BIOS_JUMP
    exec bash "$dir/health_check.sh" "$@"
    ;;
esac

args=("$@")
has_conf=0
has_user=0
help=0
for a in ${args[@]+"${args[@]}"}; do
  case "$a" in
    -conf | --conf | -conf=* | --conf=*) has_conf=1 ;;
    -user | --user | -user=* | --user=* | -user-xml | --user-xml | -user-xml=* | --user-xml=*) has_user=1 ;;
    -h | --help) help=1 ;;
  esac
done
select_bin || exit 2
[ "$help" = 0 ] || exec "$BIN" hw -h
fix_path_args "$caller"
if [ "$has_conf" = 0 ]; then
  conf="$(main_conf)" || exit 1
  if [ ! -f "$conf" ]; then
    echo "[없음] $home/$conf  -> bash $home/install.sh 로 bios.sh 폴더를 정하거나, bios.conf.example 을 bios.conf 로 복사해 user= 를 적고 bash encrypt.sh 로 비밀번호를 저장하십시오" >&2
    exit 1
  fi
  args=(-conf "$conf" ${args[@]+"${args[@]}"})
fi
if [ "$has_user" = 0 ]; then
  u=user.txt
  if [ ! -f "$u" ] && [ -n "$bios_dir" ]; then u="$bios_dir/user.txt"; fi
  if [ ! -f "$u" ]; then
    echo "[없음] $home/user.txt  -> 점검할 서버를 한 줄에 하나씩 적거나 -user <파일> 로 주십시오" >&2
    exit 1
  fi
  args+=(-user "$u")
fi
exec "$BIN" hw "${args[@]}"
