#!/usr/bin/env bash
# bios_wrapper_case.sh — bios.sh 래퍼 회귀 시험 (BMC 접속 없음, Go 불필요). bash testcase/bios_wrapper_case.sh
#   1) -auto-check / -auto 가 준비 파일이 없어 시작하지 못해도 이전 check.res_<user> 를 남기지 않는다 (auto_setup 이 옛 OK 를 읽지 않게)
#   2) ucsm·export 도 다른 명령처럼 파일 옵션의 상대경로를 호출한 폴더 기준으로 찾는다
#   3) update -h 는 사용법을 보여 준다
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
T="$(mktemp -d)"
trap 'rm -rf "$T"' EXIT
fail=0
ok() { echo "PASS  $1"; }
ng() { echo "FAIL  $1"; fail=1; }

cd "$T" || exit 2
printf 'user=x\npass_file=%s/p\nkey_file=%s/k\nresult_dir=%s/r\nprofile_dir=%s/profiles\n' "$T" "$T" "$T" "$T" >my.conf
printf '127.0.0.1:1\n' >list.txt
: >h

for opt in -auto-check -auto; do
  echo "srv1: OK" >check.res_me
  echo "srv1: OK" >check.res_me_postapply
  echo "srv1: OK" >check.res_other
  bash "$ROOT/bios.sh" $opt me none.txt -conf my.conf >/dev/null 2>&1 </dev/null && ng "$opt 대상 파일이 없는데 종료코드 0"
  if [ -e check.res_me ] || [ -e check.res_me_postapply ]; then ng "$opt 실패 뒤 옛 결과가 남음"; else ok "$opt 실패 뒤 옛 결과가 없음"; fi
  [ -e check.res_other ] || ng "$opt 가 다른 사용자의 결과를 지움"
done
mkdir -p sub; echo keep >sub/check.res_a
bash "$ROOT/bios.sh" -auto-check ../sub/check.res_a none.txt -conf my.conf >/dev/null 2>&1 </dev/null
[ -e sub/check.res_a ] && ok "경로가 든 user 로 다른 파일을 지우지 않음" || ng "경로가 든 user 로 다른 파일을 지움"

mkdir -p profiles; printf 'vendor\tmodel\tstd_name\tattribute\tvalue\tverified\n' >profiles/VM.tsv
for c in "ucsm -conf my.conf -hosts h -user list.txt" "export 127.0.0.1:1 -conf my.conf -hosts h -user list.txt"; do
  # shellcheck disable=SC2086
  out="$(bash "$ROOT/bios.sh" $c 2>&1 </dev/null)"
  if printf '%s' "$out" | grep -q '\[없음\] \(my.conf\|list.txt\)'; then ng "${c%% *}: 호출한 폴더의 파일을 못 찾음"; else ok "${c%% *}: 호출한 폴더의 파일을 찾음"; fi
done

out="$(bash "$ROOT/bios.sh" update -h 2>&1 </dev/null)" && printf '%s' "$out" | grep -q '사용법' && ok "update -h 사용법" || ng "update -h 가 사용법을 보이지 않음"

# -J 만 적으면 REDFISH_SSH_JUMP, 이름을 적으면 그 이름, -J 가 없으면 직접 접속
tj() { # <REDFISH_SSH_JUMP 값> <기대 "BIOS_JUMP|나머지"> <인자...>
  local v="$1" want="$2" got; shift 2
  got="$(unset BIOS_JUMP; REDFISH_SSH_JUMP="$v" bash -c '. "$0/lib.sh"; take_jump "$@"; echo "${BIOS_JUMP:-}|${REST[*]-}"' "$ROOT" "$@" 2>/dev/null)" || got=오류
  [ "$got" = "$want" ] && ok "-J [$v] $*" || ng "-J [$v] $* → $got (기대 $want)"
}
tj gw "gw|" -J
tj gw "gw|-plain -user u" -J -plain -user u
tj gw "gw|access -user2" -J access -user2
tj gw "gw|create" create -J
tj gw "jumphost|access" -J jumphost access
tj gw "jumphost|-plain" -J=jumphost -plain
tj gw "|-plain" -plain
tj "" 오류 -J
tj off 오류 -J -plain
tj gw 오류 -J ""
exit $fail
