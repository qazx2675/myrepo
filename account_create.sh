#!/usr/bin/env bash
# account_create.sh — 1순위 계정 생성(auth_info create) 실행 래퍼.
#
# 사용법:
#   bash account_create.sh                 # 점검 → 대상 목록 → Y/n(기본 Y) → 생성·검증·롤백
#   bash account_create.sh -verify        # 있는 계정도 실제 로그인까지 확인 (안 되면 물어본 뒤 비밀번호 덮어쓰기)
#   bash account_create.sh -y              # 묻지 않고 생성 (자동 실행용, 기존 계정은 덮어쓰지 않음)
#   bash account_create.sh -y -overwrite   # 기존 계정 비밀번호 덮어쓰기까지 묻지 않고
#   bash account_create.sh -dry-run        # 보낼 계획만 출력 (BMC 에 쓰지 않음)
#   bash account_create.sh -ucsm           # 대상이 Cisco UCSM(XML API) 일 때
#   bash account_create.sh -user list.txt -j 50
#   bash account_create.sh -from mgmt_account_todo.txt   # 점검 결과(todo 또는 mgmt_account.log)의 호스트만 (user.txt 불필요)
#
# 하는 일: 스크립트 위치로 이동 → OS 에 맞는 바이너리 선택 → 필요한 파일 확인 →
#          auth_info_core account create 실행 (나머지 인자는 그대로 전달).
# 1순위 계정(bios.conf user + pass.enc)이 BMC 에 없으면 rf.conf 의 벤더 admin(2순위) 계정으로
# 로그인해 같은 id/pw 의 관리자 계정을 만듭니다. 재부팅·BIOS 변경은 하지 않습니다.
# 계정이 있으면 완료로 봅니다. user1·user2 중 하나라도 없으면 있는 쪽 비밀번호도 설정값으로 덮어써 둘 다 맞춥니다
# (덮어쓰기 전에 한 번 더 묻습니다, 기본 N). 차단·접속불가 서버는 results/…/account_retry.txt 로 따로 다시 실행합니다.
# 벤더 admin 이 안 되는 서버(공장 기본값 등)는 rf.conf 에 host:<호스트>_user=<ID> 를 적고
# bash encrypt.sh rf-host <호스트> 로 비밀번호를 저장하면 그 서버만 그 계정으로 만듭니다.
# 비밀번호 변경(change)은 바이너리를 직접 쓰십시오: bin/auth_info_core account change (사용법.txt 참고).
set -euo pipefail
caller_pwd="$PWD" # -conf -user -from 등의 상대경로를 호출한 폴더 기준으로도 찾게 (lib.sh fix_path_args)
cd "$(dirname "$0")"
. ./lib.sh
take_jump "$@"; set -- ${REST[@]+"${REST[@]}"} # -J <경유서버>
screen_wrap "$OLDPWD" "$PWD/$(basename "$0")" "$@"

usage() {
  cat <<'EOF'
사용법:
  bash account_create.sh [auth_info create 옵션...]

  -dry-run         전송 없이 만들 계획만 출력
  -no-prompt       묻지 않고 대상 목록만 출력
  -y               묻지 않고 생성 (터미널이 아니어도 됨). 기존 계정 비밀번호는 덮어쓰지 않음
  -overwrite       -y 와 함께만: 기존 계정 비밀번호 덮어쓰기도 묻지 않고 함 (이전 비밀번호는 되돌릴 수 없음)
  -verify          이미 있는 계정도 실제로 로그인해 보고, 안 되면 설정 비밀번호로 덮어쓸 대상에 넣음
  -stdin-ok        터미널이 아닌 입력의 y/n 도 읽음 (자동화용)
  -ucsm            대상이 Cisco UCSM (XML API, 로컬 사용자)
  -j <N>           동시 처리 수 (기본 100, 최대 300)
  -list-max <N>    상태별로 나열할 호스트 수 (기본 20)
  -conf <파일>     설정 파일 (기본 bios.conf)
  -user <파일>     대상 목록 (기본 user.txt)
  -from <파일>     user.txt 대신 점검 결과의 호스트: mgmt_account_todo.txt·mgmt_account_hold.txt(첫 열)
                   또는 mgmt_account.log(날짜·시각 다음 열). 계정이 이미 있는 호스트는 건너뜀
  -hosts <파일>    이름 해석용 hosts (기본 /etc/hosts)
  -J <경유서버>    BMC 에 직접 닿지 않을 때 이 서버의 SSH 통로로 접속 (root, SSH 키) · 이름을 빼면 REDFISH_SSH_JUMP 의 서버
  -rf-conf <파일>  2순위(admin) 계정 파일 (기본 환경변수 RF_TOOL_CONF, 없으면 /etc/rf_tool/rf.conf)

처음 한 번 준비할 것:
  cp bios.conf.example bios.conf      # user= 에 만들 1순위 계정 ID 입력
  cp user.txt.example  user.txt       # 대상 (hostname / hostname-m / IP) 한 줄씩
  bash encrypt.sh                     # 만들 계정의 비밀번호 입력 -> pass.enc + key.bin 생성
  /etc/rf_tool/rf.conf                # <vendor>_user (chmod 600) — 계정을 만들 admin 계정명
  bash encrypt.sh rf [벤더]           # 그 admin 비밀번호 입력 -> rf.enc (벤더별, 같은 key.bin)

특정 서버만 다른 admin 을 쓸 때 (나중에 손으로 설정):
  rf.conf 에 한 줄:  host:<호스트>_user=<그 서버 admin ID>   (호스트는 user.txt·todo 에 적힌 그대로, 또는 hostname·IP)
  bash encrypt.sh rf-host <호스트>    # 그 서버 admin 비밀번호 -> rf.enc 의 host:<호스트> 항목
  그 서버는 벤더 계정 대신 이 계정으로 로그인해 만듭니다. 줄을 지우면 다시 벤더 계정을 씁니다.
EOF
}

args=()
while [ $# -gt 0 ]; do
  case "$1" in
    -h | --help)
      usage
      help_example create
      exit 0
      ;;
    *)
      args+=("$1")
      shift
      ;;
  esac
done
fix_path_args "$caller_pwd"

select_bin || exit 2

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
userfile="$(opt_val user user.txt)"
passfile="$(conf_path "$conf" pass_file pass.enc)"
keyfile="$(conf_path "$conf" key_file key.bin)"
fromfile="$(opt_val from '')"

missing=0
if [ ! -f "$conf" ]; then
  echo "[없음] $conf  -> cp bios.conf.example $conf  후 user= 에 만들 계정 ID 입력" >&2
  missing=1
fi
if [ -n "$fromfile" ]; then
  if [ ! -f "$fromfile" ]; then
    echo "[없음] $fromfile  -> auth_info verify -cron 결과(mgmt_account_todo.txt 또는 mgmt_account.log)를 주십시오" >&2
    missing=1
  fi
elif [ ! -f "$userfile" ]; then
  echo "[없음] $userfile  -> cp user.txt.example $userfile  후 대상을 한 줄에 하나씩 입력" >&2
  missing=1
fi
if [ ! -f "$passfile" ] || [ ! -f "$keyfile" ]; then
  echo "[없음] $passfile / $keyfile  -> bash encrypt.sh  (만들 계정의 비밀번호를 암호화해 생성)" >&2
  missing=1
fi
if [ "$missing" = "1" ]; then
  echo "위 파일을 만든 뒤 다시 실행하십시오." >&2
  exit 1
fi

echo "※ 이 도구는 참고용(보조 도구)입니다. 계정을 만든 뒤에는 랜덤한 서버 몇 대를 직접 골라 실제로 로그인되는지 확인하십시오."
exec "$BIN" account create ${args[@]+"${args[@]}"}
