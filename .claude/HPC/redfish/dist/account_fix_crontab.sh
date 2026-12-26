#!/usr/bin/env bash
# account_fix_crontab.sh — cron 점검(account verify -cron)이 남긴 조치 필요 호스트를 케이스별로 조치하는 래퍼.
#
# 사용법:
#   bash account_fix_crontab.sh            # mgmt_account_todo.txt + mgmt_account_hold.txt → 케이스별 목록 → [y/N] 조치
#   auth_info fix                       # 같은 동작
#   bash account_fix_crontab.sh -y         # 묻지 않고 조치 (실패 대상은 한 번만 자동 재조치, 제안 중지 질문은 -y 로 답하지 않음)
#   bash account_fix_crontab.sh -dry-run   # 조치 계획만 출력
#   bash account_fix_crontab.sh -no-prompt # 케이스별 목록만 출력
#   bash account_fix_crontab.sh -user2     # user2 케이스도 조치 (기본은 user1 만, user2=·pass2.enc 필요)
#   bash account_fix_crontab.sh -role      # 권한다름도 다시 확인 (기본은 권한 비교 없음, -user2 와 함께면 user2 권한 변경)
#
# 하는 일: 스크립트 위치로 이동 → OS 에 맞는 바이너리 선택 → 필요한 파일 확인 →
#          todo·보류 파일에 조치할 호스트가 있으면 auth_info_core account fix 실행 (나머지 인자는 그대로 전달).
# 케이스(기본, user1 만): user1 없음 → user1 생성 / user1 로그인 실패 → rf.conf 벤더 관리자로 pass.enc 재설정 (따로 묻고, N 이면
#         mgmt_account_hold.txt 에 보류). user2 관련 todo 행은 user1 만 다시 확인해 정상이면 todo 에서 뺌.
# -user2: user1 없음 → user1+user2 생성 / user2 없음 → user2 생성 (-role 이면 권한 다름 → 권한 변경) / user2 로그인 실패 → pass2.enc 로 재설정 /
#         user1 로그인 실패 → rf.conf 벤더 관리자로 pass.enc 재설정 (따로 묻고, N 이면 mgmt_account_hold.txt 에 보류).
# 재부팅·BIOS 변경은 하지 않습니다. cron 점검이 실행 중이면 끝난 뒤 다시 실행하라는 안내와 함께 종료합니다.
set -euo pipefail
caller_pwd="$PWD" # -conf -rf-conf 등의 상대경로를 호출한 폴더 기준으로 (lib.sh fix_path_args)
cd "$(dirname "$0")"
. ./lib.sh
take_jump "$@"; set -- ${REST[@]+"${REST[@]}"} # -J <경유서버>
screen_wrap "$OLDPWD" "$PWD/$(basename "$0")" "$@"

usage() {
  cat <<'USAGE'
사용법:
  bash account_fix_crontab.sh [auth_info fix 옵션...]      (= auth_info fix)

  -y               묻지 않고 조치 (user1 비밀번호 재설정 포함). 실패 대상만 한 번 자동 재조치.
                   2번 이상 실패한 호스트의 "더 이상 묻지 않을까요?" 는 -y 로 답하지 않음
  -dry-run         전송 없이 조치 계획만 출력
  -no-prompt       묻지 않고 케이스별 목록만 출력
  -stdin-ok        터미널이 아닌 입력의 y/n 도 읽음 (자동화용)
  -j <N>           동시 처리 수 (기본 100, 최대 300)
  -list-max <N>    케이스별로 나열할 호스트 수 (기본 20)
  -conf <파일>     설정 파일 (기본 bios.conf) — todo·보류 파일은 이 파일이 있는 폴더에서 찾음
  -hosts <파일>    이름 해석용 hosts (기본 /etc/hosts)
  -J <경유서버>    BMC 에 직접 닿지 않을 때 이 서버의 SSH 통로로 접속 (root, SSH 키) · 이름을 빼면 REDFISH_SSH_JUMP 의 서버
  -rf-conf <파일>  2순위(admin) 계정 파일 (기본 환경변수 RF_TOOL_CONF, 없으면 /etc/rf_tool/rf.conf, 없어도 됨)
  -user2           user2 케이스(user2 없음·로그인 실패, -role 과 함께면 권한 다름)도 다시 확인·조치 (없으면 user1 만).
  -role            권한도 비교 (없으면 권한다름 케이스 없음). user1 권한다름은 수동 조치 안내만.
                   bios.conf 의 user2= 와 pass2.enc 가 필요합니다

대상: mgmt_account_todo.txt (cron 점검 결과) + mgmt_account_hold.txt (보류한 user1 비밀번호 조치).
      손으로 고쳐도 됩니다 (# 줄·빈 줄·읽을 수 없는 줄은 건너뜀).

처음 한 번 준비할 것:
  bash account_verify.sh -cron-line   # crontab 에 넣을 줄 (사람이 crontab -e 로 넣음)
  bash encrypt.sh / bash encrypt.sh 2 # pass.enc / pass2.enc (pass2.enc 는 -user2 일 때만)
  /etc/rf_tool/rf.conf                # (선택) user1 없음·user1 비밀번호 재설정에 쓰는 벤더 admin 계정
USAGE
}

args=()
with_user2=0
while [ $# -gt 0 ]; do
  case "$1" in
    -h | --help)
      usage
      help_example fix
      exit 0
      ;;
    -user2 | --user2)
      with_user2=1
      args+=("$1")
      shift
      ;;
    *)
      args+=("$1")
      shift
      ;;
  esac
done
fix_path_args "$caller_pwd"

select_bin || exit 2

# 인자로 -conf/-rf-conf 를 바꿨으면 그 값을, 아니면 기본값을 점검 대상으로 삼는다.
opt_val() { # <옵션이름> <기본값>
  local name="$1" def="$2" i n=${#args[@]}
  for ((i = 0; i < n; i++)); do
    case "${args[$i]}" in
      "-$name" | "--$name")
        if [ $((i + 1)) -lt "$n" ]; then
          echo "${args[$((i + 1))]}"
          return
        fi
        ;;
      "-$name="* | "--$name="*)
        echo "${args[$i]#*=}"
        return
        ;;
    esac
  done
  echo "$def"
}

conf="$(opt_val conf "")"
if [ -z "$conf" ]; then
  conf="$(main_conf)" || exit 1
  args=(-conf "$conf" ${args[@]+"${args[@]}"})
fi
account_home "$conf"
passfile="$(conf_path "$conf" pass_file pass.enc)"
pass2file="$(conf_path "$conf" pass2_file pass2.enc)"
keyfile="$(conf_path "$conf" key_file key.bin)"
user2="$(conf_val "$conf" user2 "")"

missing=0
if [ ! -f "$conf" ]; then
  echo "[없음] $conf  -> cp bios.conf.example $conf  후 user= 과 user2= 입력" >&2
  missing=1
elif [ "$with_user2" = "1" ] && [ -z "$user2" ]; then
  echo "[없음] $conf 의 user2=  -> 두 번째 계정 ID 를 user2= 에 적으십시오 (user1 만 조치하려면 -user2 없이)" >&2
  missing=1
fi
if [ ! -f "$passfile" ] || [ ! -f "$keyfile" ]; then
  echo "[없음] $passfile / $keyfile  -> bash encrypt.sh  (1순위 계정의 비밀번호를 암호화해 생성)" >&2
  missing=1
fi
if [ "$with_user2" = "1" ] && [ ! -f "$pass2file" ]; then
  echo "[없음] $pass2file  -> bash encrypt.sh 2  (두 번째 계정 user2 의 비밀번호를 암호화해 생성)" >&2
  missing=1
fi
if [ "$missing" = "1" ]; then
  echo "위 파일을 만든 뒤 다시 실행하십시오." >&2
  exit 1
fi

# 조치할 호스트 수: # 줄·빈 줄을 뺀 줄 (todo·보류 파일은 계정 기록 폴더, lib.sh account_home)
tooldir="$AUTH_INFO_HOME"
count_lines() { # <파일> → 주석·빈 줄 제외 줄 수 (파일 없으면 0)
  [ -f "$1" ] || { echo 0; return; }
  awk '{ sub(/^[ \t\r]+/, "") } $0 != "" && substr($0, 1, 1) != "#" { n++ } END { print n + 0 }' "$1"
}
n_todo="$(count_lines "$tooldir/mgmt_account_todo.txt")"
n_hold="$(count_lines "$tooldir/mgmt_account_hold.txt")"
if [ "$n_todo" = "0" ] && [ "$n_hold" = "0" ]; then
  echo "조치할 호스트가 없습니다 (mgmt_account.log 확인)"
  exit 0
fi
if [ "$n_hold" != "0" ]; then
  echo "보류된 user1 비밀번호 조치 ${n_hold}대가 있습니다 (mgmt_account_hold.txt) — 이번 실행에서 다시 제안합니다."
fi

echo "※ 이 도구는 참고용(보조 도구)입니다. 조치한 뒤에는 랜덤한 서버 몇 대를 직접 골라 실제로 로그인되는지 확인하십시오."
exec "$BIN" account fix ${args[@]+"${args[@]}"}
