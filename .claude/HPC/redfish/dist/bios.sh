#!/usr/bin/env bash
# bios.sh — 계정 기능을 부르는 짧은 이름 (계정 전용 배포판, BIOS 기능 없음).
#   이 도구의 안내문과 auth_info 의 m → 5 가 `bash bios.sh fix` 처럼 부르므로 같은 이름을 쓴다.
set -euo pipefail
script_dir="$(cd "$(dirname "$0")" && pwd)"

case "${1:-}" in
  account) shift; exec bash "$script_dir/account_create.sh" "$@" ;;
  access) shift; exec bash "$script_dir/account_verify.sh" "$@" ;;
  fix) shift; exec bash "$script_dir/account_fix_crontab.sh" "$@" ;;
  encrypt) shift; exec bash "$script_dir/encrypt.sh" "$@" ;;
  passwd)
    shift
    cd "$script_dir"
    . ./lib.sh
    select_bin || exit 2
    echo "※ 이 도구는 참고용(보조 도구)입니다. 비밀번호를 바꾼 뒤에는 랜덤한 서버 몇 대를 직접 골라 실제로 로그인되는지 확인하십시오."
    exec "$BIN" account change "$@"
    ;;
esac

usage() {
  cat <<'USAGE'
사용법: bash bios.sh <명령> [옵션...]   (옵션은 각 명령의 -h 참고)
  account   user1(+ user2) 계정 생성          = bash account_create.sh
  access    로그인 확인                       = bash account_verify.sh
  fix       cron 점검에서 남은 서버 조치       = bash account_fix_crontab.sh
  passwd    user1 비밀번호 변경
  encrypt   비밀번호 암호화 저장               = bash encrypt.sh
USAGE
}
case "${1:-}" in
  -h | --help | help) usage ;;
  *)
    [ $# -eq 0 ] || echo "오류: 알 수 없는 명령 $1" >&2
    usage >&2
    exit 1
    ;;
esac
