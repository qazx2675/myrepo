#!/usr/bin/env bash
# auth_info.sh — 어느 폴더에서든 `auth_info` 로 부르는 실행 래퍼 (install.sh 가 명령 링크를 만든다).
#
# 사용법:
#   auth_info                     결과 화면 (지금까지와 같음)
#   auth_info create  [옵션]      계정 생성                (각 명령의 옵션은 -h)
#   auth_info verify  [옵션]      로그인 확인, -cron 이면 묻지 않는 점검
#   auth_info fix     [옵션]      cron 점검에서 남은 서버 조치
#   auth_info passwd  [옵션]      user1 비밀번호 변경 (BMC 쪽만. 저장된 비밀번호는 auth_info encrypt)
#   auth_info encrypt [2 | rf [벤더] | rf-host [호스트]]   비밀번호를 암호화해 저장
#   auth_info rf-conf             관리자 계정 파일(rf.conf) 보기·바꾸기
#   auth_info hw      [옵션]      하드웨어 상태 (hw_info 가 실행)
#   -J <경유서버>                 BMC 에 직접 닿지 않을 때 이 서버의 SSH 통로로 접속 (모든 명령) · 이름을 빼면 REDFISH_SSH_JUMP 의 서버
#   auth_info korean              한글 화면을 직접 고르기 (보통은 저절로 맞춰짐. 깨질 때만)
#
# 하는 일: 설치 폴더로 이동 → OS 에 맞는 바이너리 선택 → auth_info 실행.
#   설치 폴더로 이동하므로 지금 폴더에 있는 같은 이름의 스크립트를 잘못 실행하지 않고,
#   결과(results/, auth_info_out/)는 늘 설치 폴더에 모인다.
#   -w, -hosts 의 상대경로는 부른 폴더에 그 파일이 있으면 그 기준, 없으면 설치 폴더 기준이다.
set -euo pipefail
caller="$PWD"
cd "$(dirname "$(readlink -f "$0")")"

# 계정 명령: 이 폴더의 스크립트로 넘긴다. 스크립트가 부른 폴더 기준의 상대경로도 찾게 부른 폴더에서 실행한다.
# bios.sh 는 어떤 경우에도 부르지 않는다.
home="$PWD"
. ./lib.sh
take_jump "$@"; set -- ${REST[@]+"${REST[@]}"} # -J <경유서버>
screen_wrap "$caller" "$home/auth_info.sh" "$@" # 한글이 안 되는 터미널이면 화면을 바꿔 다시 실행
core() { # <명령> [인자...]: 스크립트 없이 바이너리를 바로 쓰는 명령 (전역 배열 args 에 인자)
  select_bin || exit 2
  local cmd="$1" a conf=""
  fix_path_args "$caller"
  for a in ${args[@]+"${args[@]}"}; do
    case "$a" in -conf | --conf | -conf=* | --conf=*) conf=given ;; esac
  done
  if [ -z "$conf" ]; then
    conf="$(main_conf)" || exit 1
    args=(-conf "$conf" ${args[@]+"${args[@]}"})
  else
    conf=bios.conf
    local i
    for ((i = 0; i < ${#args[@]}; i++)); do
      case "${args[$i]}" in
        -conf | --conf) conf="${args[$((i + 1))]:-}" ;;
        -conf=* | --conf=*) conf="${args[$i]#*=}" ;;
      esac
    done
  fi
  [ "$cmd" = rf-conf ] || account_home "$conf"
  if [ "$cmd" = passwd ]; then
    for a in ${args[@]+"${args[@]}"}; do
      case "$a" in
        -h | --help | -help)
          "$BIN" account change -h || true
          help_example passwd
          exit 0
          ;;
      esac
    done
    echo "※ 이 도구는 참고용(보조 도구)입니다. 비밀번호를 바꾼 뒤에는 랜덤한 서버 몇 대를 직접 골라 실제로 로그인되는지 확인하십시오."
    exec "$BIN" account change ${args[@]+"${args[@]}"}
  fi
  exec "$BIN" "$cmd" ${args[@]+"${args[@]}"}
}
case "${1:-}" in
  create | verify | fix)
    case "$1" in create) f=account_create.sh ;; verify) f=account_verify.sh ;; *) f=account_fix_crontab.sh ;; esac
    shift
    cd "$caller" 2>/dev/null || true
    exec bash "$home/$f" "$@"
    ;;
  encrypt) shift; exec bash "$home/encrypt.sh" "$@" ;;
  passwd | handoff | rf-conf)
    c="$1"
    shift
    args=("$@")
    core "$c"
    ;;
  hw) # 하드웨어 상태는 hw_info 가 맡는다
    shift
    args=("$@")
    conf="$(main_conf)" || exit 1
    run_hw_info "$conf" "$caller"
    ;;
  korean)
    select_bin || exit 2
    exec "$BIN" screen -setup
    ;;
  -h | --help)
    # auth_info -h create 처럼 명령을 붙이면 그 명령의 도움말과 실행 결과 예시
    case "${2:-}" in
      create | verify | fix | passwd | encrypt) exec bash "$home/auth_info.sh" "$2" -h ;;
      cron) exec bash "$home/auth_info.sh" verify -h ;;
    esac
    sed -n '4,15p' "$home/auth_info.sh" | sed 's/^# \{0,1\}//'
    echo
    echo "실행 중에 동시 실행 수 바꾸기: + 늘리기, - 줄이기, 숫자+Enter 지정 (1~300, 이번 실행만. 늘 100 으로 시작)"
    echo "  열린 파일 수 한도(ulimit -n)가 낮으면 그만큼만 올라가고 올리는 방법이 나옵니다"
    echo
    echo "명령의 옵션과 실행 결과 예시: auth_info -h create | verify | fix | passwd | encrypt"
    echo
    echo "결과 화면의 옵션:"
    ;;
esac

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
