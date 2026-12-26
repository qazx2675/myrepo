#!/usr/bin/env bash
# bios_check.sh — BIOS 표준값 점검 실행 래퍼.
#
# 사용법:
#   bash bios_check.sh                         # profiles/*.tsv 를 번호 메뉴로 선택
#   bash bios_check.sh --profile VM            # 메뉴 생략
#   bash bios_check.sh --profile VM -no-prompt # 나머지 인자는 그대로 biostool check 에 전달
#   bash bios_check.sh -conf my.conf -user list.txt
#
# 새 진입점은 bios.sh 입니다. 옛 방식 전용 옵션(-retry-from, -dry-run, -no-prompt, -stdin-ok, -list-max, -fail-max)이 없고
# 프로파일을 줬거나 터미널이면 bios.sh 로 넘기고, 그 밖에는 아래 옛 방식(biostool check)으로 동작합니다.
#
# 하는 일(옛 방식): 스크립트 위치로 이동 → OS 에 맞는 바이너리 선택(없으면 빌드 시도) →
#          필요한 파일 확인 → 프로파일 선택 → bin/biostool check -profile <선택> 실행.
# 재부팅은 하지 않으며, 설정은 BMC 의 Pending 까지만 합니다.
set -euo pipefail
caller_pwd="$PWD"
cd "$(dirname "$0")"
script_dir="$PWD"
. ./lib.sh
take_jump "$@"; set -- ${REST[@]+"${REST[@]}"} # -J <경유서버>
screen_wrap "$OLDPWD" "$PWD/$(basename "$0")" "$@"

usage() {
  cat <<'EOF'
사용법:
  bash bios_check.sh [--profile <이름>] [biostool check 옵션...]

  --profile <이름>   profiles/<이름>.tsv 를 바로 사용 (생략하면 터미널에서는 bios.sh 의 TUI, 아니면 번호 메뉴)
  그 외 인자           그대로 전달 (-from-dump <디렉터리>, -retry-from <폴더>, -dry-run,
                      -no-prompt, -stdin-ok, -list-max <N>, -fail-max <N>, -conf <파일>, -user <파일>, -hosts <파일>,
                      -user-xml <파일>)
  Cisco 장비는 XML API 로 점검만 합니다(설정 제외): hostname 이 bios.conf xml_host_prefix(기본 c)로 시작하면 자동,
  IP 로 적은 Cisco 장비는 -user-xml 파일에 (bios.sh 와 같은 분류)

동작 경로:
  새 진입점은 `bash bios.sh` 입니다 (TUI, -plain, -auto-check/-auto, 전체비교 -ref/-ref-json/-diff 까지 한 곳에서).
  -retry-from, -dry-run, -no-prompt, -stdin-ok, -list-max, -fail-max 중 하나라도 주면 옛 방식(biostool check)으로 실행하고,
  그 외 (--profile, -from-dump, -conf, -user, -hosts 만, 또는 터미널에서 인자 없이) 는 bios.sh 로 넘깁니다.

1순위 계정이 없는 BMC (2순위 rf.conf 계정으로만 접속된 호스트):
  점검 끝에 "계정을 만들까요? [Y/n]" 을 묻습니다 (빈 입력 = Y). 터미널이 아니거나 -no-prompt 이면 묻지 않고
  `bash account_create.sh` 안내만 합니다. 비밀번호 변경은 `bash bios.sh passwd` (auth_info 가 실행).

설정(Y/N) 입력:
  Y 는 터미널에서 직접 입력할 때만 받습니다. 표준입력이 파이프·파일이면(`yes |`, `< 답.txt` 등) 묻지 않고 N 으로 처리합니다.
  -stdin-ok          자동화용 예외: 비대화형 입력의 Y 로도 실제 설정합니다 (실행 시 경고 한 줄 출력). 필요할 때만 쓰십시오.

처음 한 번 준비할 것:
  cp bios.conf.example bios.conf      # user= 에 BMC 계정 ID 입력
  cp user.txt.example  user.txt       # 점검할 대상 (hostname / hostname-m / IP) 한 줄씩
  bash encrypt.sh                     # BMC 비밀번호 입력 -> pass.enc + key.bin 생성

재시도 (단계 7):
  bash bios_check.sh --profile VM -retry-from results/<일시>/        # 이전 retry.txt 에서 읽기
  bash bios_check.sh --profile VM -retry-from results/<일시>/retry.txt # 파일 경로도 가능
EOF
}

profile=""
args=()
while [ $# -gt 0 ]; do
  case "$1" in
    -h | --help)
      usage
      help_example check
      exit 0
      ;;
    -profile | --profile)
      if [ $# -lt 2 ]; then
        echo "오류: --profile 에는 프로파일 이름이 필요합니다." >&2
        exit 1
      fi
      profile="$2"
      shift 2
      ;;
    -profile=* | --profile=*)
      profile="${1#*=}"
      shift
      ;;
    *)
      args+=("$1")
      shift
      ;;
  esac
done

# 파일·폴더 옵션의 상대경로는 호출한 폴더 기준으로 (lib.sh fix_path_args)
fix_path_args "$caller_pwd"

# 새 진입점 bios.sh 로 위임: 옛 방식 전용 옵션(-retry-from, -dry-run, -no-prompt, -stdin-ok, -list-max, -fail-max)이 없고,
# 프로파일을 줬거나 터미널일 때만 (프로파일 없이 터미널이 아니면 아래 번호 메뉴를 stdin 으로 받던 옛 동작 유지).
legacy=0
for a in ${args[@]+"${args[@]}"}; do
  case "$a" in
    -retry-from | --retry-from | -retry-from=* | --retry-from=* | -dry-run | --dry-run | -dry-run=* | --dry-run=* | \
      -no-prompt | --no-prompt | -no-prompt=* | --no-prompt=* | -stdin-ok | --stdin-ok | -stdin-ok=* | --stdin-ok=* | \
      -list-max | --list-max | -list-max=* | --list-max=* | -fail-max | --fail-max | -fail-max=* | --fail-max=*)
      legacy=1
      ;;
  esac
done
if [ "$legacy" = "0" ] && { [ -n "$profile" ] || [ -t 1 ]; }; then
  cd "$caller_pwd"
  if [ -n "$profile" ]; then
    exec bash "$script_dir/bios.sh" -profile "$profile" ${args[@]+"${args[@]}"}
  fi
  exec bash "$script_dir/bios.sh" ${args[@]+"${args[@]}"}
fi

select_bin || exit 2

# 인자로 -conf/-user 를 바꿨으면 그 값을, 아니면 기본 파일명을 점검 대상으로 삼는다.
opt_val() { # <옵션이름> <기본값> : args 에서 -name X / --name X / -name=X 를 찾는다.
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

conf="$(opt_val conf bios.conf)"
userfile="$(opt_val user user.txt)"
fromdump="$(opt_val from-dump "")"
retryfrom="$(opt_val retry-from "")"
userxml="$(opt_val user-xml "")"
passfile="$(conf_path "$conf" pass_file pass.enc)"
keyfile="$(conf_path "$conf" key_file key.bin)"
pdir="$(conf_val "$conf" profile_dir profiles)"

missing=0
if [ ! -f "$conf" ]; then
  echo "[없음] $conf  -> cp bios.conf.example $conf  후 user= 에 BMC 계정 ID 입력" >&2
  missing=1
fi
# -retry-from 이면 대상은 이전 결과의 retry.txt, -user 없이 -user-xml 만 주면 그 파일만 읽으므로 user.txt 가 필요 없다
if [ -z "$retryfrom" ] && { [ -z "$userxml" ] || [ -n "$(opt_val user "")" ]; } && [ ! -f "$userfile" ]; then
  echo "[없음] $userfile  -> cp user.txt.example $userfile  후 점검할 대상을 한 줄에 하나씩 입력" >&2
  missing=1
fi
if [ -n "$userxml" ] && [ ! -f "$userxml" ]; then
  echo "[없음] $userxml  -> -user-xml 의 Cisco(XML) 대상 목록 (한 줄에 하나)" >&2
  missing=1
fi
if [ -z "$fromdump" ]; then
  if [ ! -f "$passfile" ] || [ ! -f "$keyfile" ]; then
    echo "[없음] $passfile / $keyfile  -> bash encrypt.sh  (BMC 비밀번호를 암호화해 생성)" >&2
    missing=1
  fi
fi
if [ "$missing" = "1" ]; then
  echo "위 파일을 만든 뒤 다시 실행하십시오." >&2
  exit 1
fi

if [ -z "$profile" ]; then
  shopt -s nullglob
  files=("$pdir"/*.tsv)
  shopt -u nullglob
  if [ ${#files[@]} -eq 0 ]; then
    echo "오류: 프로파일이 없습니다 ($pdir/*.tsv)." >&2
    exit 1
  fi
  echo "프로파일을 선택하십시오:"
  i=1
  for f in "${files[@]}"; do
    n="$(basename "$f" .tsv)"
    echo "  $i) $n"
    i=$((i + 1))
  done
  tries=0
  while :; do
    printf '번호 (1-%d): ' "${#files[@]}"
    if ! read -r sel; then
      echo >&2
      echo "오류: 입력이 없어 종료합니다." >&2
      exit 1
    fi
    case "$sel" in
      '' | *[!0-9]*) ;;
      *)
        if [ "$sel" -ge 1 ] && [ "$sel" -le "${#files[@]}" ]; then
          profile="$(basename "${files[$((sel - 1))]}" .tsv)"
          break
        fi
        ;;
    esac
    tries=$((tries + 1))
    if [ "$tries" -ge 3 ]; then
      echo "오류: 올바른 번호가 아닙니다." >&2
      exit 1
    fi
    echo "올바른 번호가 아닙니다." >&2
  done
else
  case "$profile" in
    */* | *\\*)
      echo "오류: 프로파일 이름에는 경로를 쓸 수 없습니다: $profile" >&2
      exit 1
      ;;
  esac
  if [ ! -f "$pdir/$profile.tsv" ]; then
    echo "오류: 프로파일 $pdir/$profile.tsv 이(가) 없습니다. 사용 가능:" >&2
    for f in "$pdir"/*.tsv; do
      [ -e "$f" ] && echo "  $(basename "$f" .tsv)" >&2
    done
    exit 1
  fi
fi

echo "프로파일: $profile"
exec "$BIN" check -profile "$profile" ${args[@]+"${args[@]}"}
