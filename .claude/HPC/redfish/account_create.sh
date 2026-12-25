#!/usr/bin/env bash
# account_create.sh — 계정 생성. auth_info 로 이어 주는 연결입니다 (예전 명령과 crontab 줄이 그대로 되게).
#
# 사용법: bash account_create.sh [옵션...]      = auth_info create [옵션...]     (옵션은 -h)
# 계정 기능은 auth_info 가 실행합니다. 이 폴더의 bios.conf·비밀번호 파일·user.txt 를 넘깁니다.
set -euo pipefail
caller_pwd="$PWD"
cd "$(dirname "$0")"
. ./lib.sh
take_jump "$@"; set -- ${REST[@]+"${REST[@]}"} # -J <경유서버>
screen_wrap "$OLDPWD" "$PWD/$(basename "$0")" "$@"
args=("$@")
run_auth_info create "$caller_pwd"
