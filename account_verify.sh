#!/usr/bin/env bash
# account_verify.sh — 공용 계정 접근 확인(auth_info verify) 실행 래퍼. 기본 user1 만, -user2 면 user2 도.
#
# 사용법:
#   bash account_verify.sh                 # user1 로 실제 로그인 확인 → 안 되는 서버 목록 → [y/N](기본 N) 생성
#   bash account_verify.sh -user2          # user2 도 확인 (user2 생성·비밀번호 재설정 포함, user2=·pass2.enc 필요)
#   bash account_verify.sh -role           # 권한도 비교 (user1 은 Administrator 인지, -user2 와 함께면 user2 권한도)
#   bash account_verify.sh -dry-run        # 보낼 계획만 출력 (BMC 에 쓰지 않음)
#   bash account_verify.sh -no-prompt      # 묻지 않고 확인 결과만 출력
#   bash account_verify.sh -user list.txt -j 50
#   bash account_verify.sh -from mgmt_account_todo.txt   # todo·보류 파일의 호스트만 확인 (user.txt 불필요)
#   bash account_verify.sh -cron           # crontab 용: 점검 예정 호스트만 읽기 전용 확인, 질문·쓰기 없음 → mgmt_account.log
#   bash account_verify.sh -cron-line      # crontab 에 넣을 줄만 출력 (사람이 crontab -e 로 넣음, -user2·-role 과 함께면 그 줄에도)
#
# 하는 일: 스크립트 위치로 이동 → OS 에 맞는 바이너리 선택 → 필요한 파일 확인 →
#          auth_info_core account verify 실행 (나머지 인자는 그대로 전달).
# 호스트마다 1순위 계정(bios.conf user + pass.enc)으로, -user2 를 주면 두 번째 계정(user2 + pass2.enc)으로도
# 실제 로그인을 1번씩 시도합니다 (잠금 방지로 재시도 없음). 계정이 없는 곳은 만들고,
# (-user2) user2 가 있는데 로그인이 안 되는 곳은 1순위 계정으로 비밀번호를 pass2.enc 값으로 재설정합니다 (묻고 나서, 기본 N).
# 1순위 계정이 안 되면 rf.conf 의 벤더 admin(2순위) 계정을 쓰며, rf.conf 가 없으면 그런 호스트는 보고만 합니다.
# 재부팅·BIOS 변경은 하지 않습니다.
set -euo pipefail
caller_pwd="$PWD" # -conf -user -from 등의 상대경로를 호출한 폴더 기준으로도 찾게 (lib.sh fix_path_args)
cd "$(dirname "$0")"
. ./lib.sh
take_jump "$@"; set -- ${REST[@]+"${REST[@]}"} # -J <경유서버>
screen_wrap "$OLDPWD" "$PWD/$(basename "$0")" "$@"

usage() {
  cat <<'USAGE'
사용법:
  bash account_verify.sh [auth_info verify 옵션...]

  -dry-run         전송 없이 만들·재설정할 계획만 출력
  -no-prompt       묻지 않고 확인 결과만 출력
  -stdin-ok        터미널이 아닌 입력의 y/n 도 읽음 (자동화용)
  -j <N>           동시 처리 수 (기본 100, 최대 300)
  -list-max <N>    상태별로 나열할 호스트 수 (기본 20)
  -conf <파일>     설정 파일 (기본 bios.conf)
  -user <파일>     대상 목록 (기본 user.txt)
  -hosts <파일>    이름 해석용 hosts (기본 /etc/hosts)
  -J <경유서버>    BMC 에 직접 닿지 않을 때 이 서버의 SSH 통로로 접속 (root, SSH 키) · 이름을 빼면 REDFISH_SSH_JUMP 의 서버
  -rf-conf <파일>  2순위(admin) 계정 파일 (기본 환경변수 RF_TOOL_CONF, 없으면 /etc/rf_tool/rf.conf, 없어도 됨)
  -from <파일>     user.txt 대신 mgmt_account_todo.txt·mgmt_account_hold.txt 의 첫 열 (# 줄·빈 줄 무시)
  -cron            crontab 모드: 상태 파일(state/account_check.tsv) 기준 30일 주기 점검 예정 호스트만 읽기 전용 확인.
                   질문·BMC 쓰기 없음, 동시 5~30 자동, 07:55 이후 새 시작 없음, 중복 실행은 잠금으로 건너뜀.
                   결과: mgmt_account.log(이어 쓰기)·mgmt_account_todo.txt(조치 필요, auth_info fix)
  -window HH:MM    (-cron) 시간창 끝 (기본 08:00)
  -cron-line       crontab 에 넣을 줄만 출력 (-user2·-role 과 함께 주면 그 줄에도 들어감)
  -user2           user2 도 확인 (없으면 user1 만 — user2 로그인 시도·user2 생성·재설정 없음).
  -role            권한도 비교 (없으면 권한 조사 없음). user1 은 Administrator 가 아니면 권한다름으로
                   보고만 하고(자동 변경 없음), -user2 와 함께면 user2 권한이 user2_role 과 다를 때 권한다름·권한 변경.
                   bios.conf 의 user2= 와 pass2.enc 가 필요합니다 (없으면 user1 만 확인할 때는 필요 없음)

처음 한 번 준비할 것:
  cp bios.conf.example bios.conf      # user= (1순위), user2= (두 번째 계정, -user2 로 확인할 때만) 입력
  cp user.txt.example  user.txt       # 대상 (hostname / hostname-m / IP) 한 줄씩
  bash encrypt.sh                     # 1순위 계정 비밀번호 -> pass.enc + key.bin
  bash encrypt.sh 2                   # (-user2 일 때) 두 번째 계정 비밀번호 -> pass2.enc (같은 key.bin)
  /etc/rf_tool/rf.conf                # (선택) 1순위 계정이 안 되는 호스트에 계정을 만들 벤더 admin 계정명
  bash encrypt.sh rf [벤더]           # (선택) 그 admin 비밀번호 -> rf.enc
USAGE
}

args=()
cron=0
cron_line=0
has_from=0
with_user2=0
while [ $# -gt 0 ]; do
  case "$1" in
    -h | --help)
      usage
      help_example verify
      help_example cron
      exit 0
      ;;
    -cron | --cron) cron=1 ;;
    -cron-line | --cron-line) cron_line=1 ;;
    -from | --from | -from=* | --from=*) has_from=1 ;;
    -user2 | --user2) with_user2=1 ;;
  esac
  args+=("$1")
  shift
done
fix_path_args "$caller_pwd"

# cron 모드는 출력을 버리므로(>/dev/null 2>&1) 실행 전 실패도 mgmt_account.log 에 한 줄 남긴다.
cron_log() { # <메시지>
  local old
  old="$(umask)"
  umask 077
  printf '=== %s  %s: %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "${2:-실행 안 함}" "$1" >>"${AUTH_INFO_HOME:-$PWD}/mgmt_account.log"
  umask "$old"
}

if [ "$cron_line" = "1" ]; then
  select_bin || exit 2
  export AUTH_INFO_HOME="$PWD" # crontab 줄은 이 폴더의 account_verify.sh 를 부른다
  exec "$BIN" account verify ${args[@]+"${args[@]}"}
fi

if ! select_bin; then
  [ "$cron" = "1" ] && cron_log "바이너리 없음 ($BIN)"
  exit 2
fi

# 인자로 -conf/-user/-rf-conf 를 바꿨으면 그 값을, 아니면 기본값을 점검 대상으로 삼는다.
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
if [ "$cron" = 1 ] && [ "$(conf_val auth_info.conf share "")" = later ]; then
  cron_log "비밀번호 파일이 bios.sh 폴더와 이 폴더에 따로 있습니다. 지금은 $(cd "$(dirname "$conf")" && pwd -P) 것을 씁니다 (정하기: bash install.sh)" 알림
fi
userfile="$(opt_val user user.txt)"
passfile="$(conf_path "$conf" pass_file pass.enc)"
pass2file="$(conf_path "$conf" pass2_file pass2.enc)"
keyfile="$(conf_path "$conf" key_file key.bin)"
user2="$(conf_val "$conf" user2 "")"

missing=0
reasons=()
if [ ! -f "$conf" ]; then
  echo "[없음] $conf  -> cp bios.conf.example $conf  후 user= 과 user2= 입력" >&2
  missing=1
  reasons+=("$conf 없음")
elif [ "$with_user2" = "1" ] && [ -z "$user2" ]; then
  echo "[없음] $conf 의 user2=  -> 두 번째 계정 ID 를 user2= 에 적으십시오 (-user2 는 user2 계정이 필요합니다, user1 만 확인하려면 -user2 없이)" >&2
  missing=1
  reasons+=("$conf 의 user2= 없음")
fi
if [ "$has_from" = "0" ] && [ ! -f "$userfile" ]; then
  echo "[없음] $userfile  -> cp user.txt.example $userfile  후 대상을 한 줄에 하나씩 입력" >&2
  missing=1
  reasons+=("$userfile 없음")
fi
if [ ! -f "$passfile" ] || [ ! -f "$keyfile" ]; then
  echo "[없음] $passfile / $keyfile  -> bash encrypt.sh  (1순위 계정의 비밀번호를 암호화해 생성)" >&2
  missing=1
  reasons+=("$passfile/$keyfile 없음")
fi
if [ "$with_user2" = "1" ] && [ ! -f "$pass2file" ]; then
  echo "[없음] $pass2file  -> bash encrypt.sh 2  (두 번째 계정 user2 의 비밀번호를 암호화해 생성)" >&2
  missing=1
  reasons+=("$pass2file 없음")
fi
if [ "$missing" = "1" ]; then
  echo "위 파일을 만든 뒤 다시 실행하십시오." >&2
  if [ "$cron" = "1" ]; then
    msg="설정 확인 실패 —"
    for r in "${reasons[@]}"; do msg="$msg $r;"; done
    cron_log "${msg%;}"
  fi
  exit 1
fi
if [ "$cron" = "1" ]; then
  # 확인만 하므로 rf.conf 안내·참고용 문구는 생략 (출력은 어차피 버려짐)
  exec "$BIN" account verify ${args[@]+"${args[@]}"}
fi

echo "※ 이 도구는 참고용(보조 도구)입니다. 확인·생성·재설정한 뒤에는 랜덤한 서버 몇 대를 직접 골라 실제로 로그인되는지 확인하십시오."
exec "$BIN" account verify ${args[@]+"${args[@]}"}
