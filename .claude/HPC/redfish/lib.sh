#!/usr/bin/env bash
# lib.sh — bios.sh 와 auth_info 의 래퍼 스크립트가 source 하는 공용 함수 (두 배포판에 같은 파일이 들어감).
# 직접 실행하지 않습니다. 호출하는 쪽이 먼저 스크립트 디렉터리로 cd 해야 합니다.
# (RHEL6 의 bash 4.1 에서도 동작하도록 4.4 이상 전용 문법은 쓰지 않습니다.)

# select_bin: 실행할 바이너리를 BIN 에 설정한다.
#   커널 메이저 버전 < 3 (RHEL6) → bin/biostool_os6, 그 외 → bin/biostool (auth_info 폴더에서는 auth_info_core)
#   바이너리가 없으면 go 가 있을 때 빌드 스크립트로 빌드를 시도하고, 없으면 안내 후 실패(return 1).
select_bin() {
  local kmajor build name=biostool
  [ -f auth_info.sh ] && name=auth_info_core # auth_info 설치 폴더 (계정 기능만 있는 바이너리)
  [ -f hw_info.sh ] && name=hw_info_core     # hw_info 설치 폴더 (하드웨어 상태만 읽는 바이너리)
  kmajor="$(uname -r | cut -d. -f1)"
  case "$kmajor" in
    '' | *[!0-9]*) kmajor=99 ;;
  esac
  if [ "$kmajor" -lt 3 ]; then
    BIN="bin/${name}_os6"
    build="build_os6.sh"
  else
    BIN="bin/$name"
    build="build.sh"
  fi

  if [ -f "$BIN" ] && [ ! -x "$BIN" ]; then
    chmod +x "$BIN" 2>/dev/null || true
  fi
  if [ ! -x "$BIN" ]; then
    if [ "$name" = biostool ] && command -v go >/dev/null 2>&1; then
      echo "바이너리 $BIN 이(가) 없어 go 로 빌드합니다 (bash $build) ..." >&2
      bash "./$build" >&2 || return 1
    else
      echo "오류: 바이너리 $BIN 이(가) 없고 go 도 없습니다." >&2
      echo "      저장소의 bin/ 디렉터리째 내려받았는지 확인하십시오 (빌드 완료 바이너리가 커밋돼 있습니다)." >&2
      return 1
    fi
  fi
  [ -x "$BIN" ]
}

# jump_env: -J 뒤에 이름을 적지 않았을 때 쓸 경유 서버. 환경변수 REDFISH_SSH_JUMP (~/.cshrc 의 setenv) 를 읽고, 없거나 꺼져 있으면(off 등) 멈춘다.
jump_env() {
  case "$(printf '%s' "${REDFISH_SSH_JUMP:-}" | tr '[:upper:]' '[:lower:]')" in
    "" | off | 0 | no | none | false)
      echo "오류: -J 에 경유 서버 이름이 없고 REDFISH_SSH_JUMP 도 정해져 있지 않습니다. -J <서버> 로 적거나 ~/.cshrc 에 setenv REDFISH_SSH_JUMP <서버> 를 넣으십시오" >&2
      exit 1
      ;;
  esac
  export BIOS_JUMP="$REDFISH_SSH_JUMP"
}

# take_jump [인자...]: -J [경유서버] 를 떼어 내 환경변수 BIOS_JUMP 로 넘기고, 나머지 인자를 전역 배열 REST 에 둔다.
#   바이너리와 이어서 실행하는 툴(auth_info, hw_info)이 BIOS_JUMP 를 읽어 같은 서버를 거친다. -J 가 없으면 아무것도 바꾸지 않는다.
#   쓰는 법: take_jump "$@"; set -- ${REST[@]+"${REST[@]}"}
take_jump() {
  REST=()
  # -J 바로 뒤가 없거나, 옵션이거나, 명령 이름이면 이름을 적지 않은 것이다 (jump_env)
  local cmds=" profile trs trs-cisco dump export ucsm check allcheck encrypt rf-conf korean update hw bios log account access create verify fix passwd "
  while [ $# -gt 0 ]; do
    case "$1" in
      -J | --J)
        if [ $# -ge 2 ] && [ -z "$2" ]; then
          echo "오류: -J 에는 경유 서버 이름이 필요합니다" >&2
          exit 1
        fi
        case "${2:--}" in -*) jump_env; shift; continue ;; esac
        case "$cmds" in *" $2 "*) jump_env; shift; continue ;; esac
        export BIOS_JUMP="$2"
        shift 2
        ;;
      -J=* | --J=*) export BIOS_JUMP="${1#*=}"; shift ;;
      *) REST+=("$1"); shift ;;
    esac
  done
}

# setup_jump: 설치할 때 경유 서버를 한 번 묻고, 실행한 계정의 ~/.cshrc 끝에 setenv REDFISH_SSH_JUMP 한 줄을 더한다 (install.sh 가 부름).
#   ~/.tcshrc 가 있으면 tcsh 가 그것만 읽으므로 그쪽에 넣는다. 기존 내용은 그대로 두고 백업을 남긴다.
#   이미 줄이 있거나, 터미널이 아니거나, 쓸 수 없으면 고치지 않고 알려만 준다. 실패해도 설치는 계속한다.
setup_jump() {
  local rc f j="" now line bak
  if [ -z "${HOME:-}" ] || [ ! -d "$HOME" ]; then return 0; fi
  rc="$HOME/.cshrc"
  if [ -e "$HOME/.tcshrc" ] || [ -L "$HOME/.tcshrc" ]; then rc="$HOME/.tcshrc"; fi
  for f in "$HOME/.cshrc" "$HOME/.tcshrc"; do
    [ -f "$f" ] || continue
    now="$(sed -n 's/^[[:space:]]*setenv[[:space:]][[:space:]]*REDFISH_SSH_JUMP[[:space:]][[:space:]]*//p' "$f" 2>/dev/null | tail -n 1)" || now=""
    if [ -n "$now" ]; then
      echo "경유 서버: 이미 $now (으)로 정해져 있어 그대로 둡니다. 바꾸려면 $f 의 REDFISH_SSH_JUMP 줄을 고치십시오"
      return 0
    fi
  done
  if [ ! -t 0 ]; then
    echo "경유 서버(선택): BMC 에 다른 서버를 거쳐 접속하려면 $rc 끝에 한 줄: setenv REDFISH_SSH_JUMP <서버>"
    return 0
  fi
  echo "경유 서버: BMC 에 직접 닿지 않을 때 거쳐 갈 서버입니다. 정해 두면 명령에 -J 만 붙여도 그 서버를 거칩니다 (-J 가 없으면 직접 접속)."
  while :; do
    printf '  경유 서버 이름 (Enter=넣지 않음): '
    IFS= read -r j || { echo; j=""; }
    j="$(printf '%s' "$j" | tr -d ' \t\r')"
    case "$j" in
      "" | n | N | no | NO)
        echo "  넣지 않았습니다. 나중에 쓰려면 $rc 끝에: setenv REDFISH_SSH_JUMP <서버>"
        return 0
        ;;
      -* | off | none | false | 0 | *[!A-Za-z0-9_.-]*) echo "  서버 이름만 적으십시오 (계정과 포트는 적지 않습니다)." ;;
      *) break ;;
    esac
  done
  line="setenv REDFISH_SSH_JUMP $j"
  if [ -L "$rc" ] || { [ -e "$rc" ] && { [ ! -f "$rc" ] || [ ! -w "$rc" ]; }; }; then
    echo "  주의: $rc 이(가) 링크이거나 쓸 수 없어 고치지 않았습니다. 직접 넣으십시오: $line" >&2
    return 0
  fi
  if [ -s "$rc" ]; then
    bak="$rc.redfish-bak.$(date +%Y%m%d%H%M%S)"
    cp -p "$rc" "$bak" 2>/dev/null || { echo "  주의: 백업을 만들지 못해 고치지 않았습니다. 직접 넣으십시오: $line" >&2; return 0; }
    [ -z "$(tail -c 1 "$rc")" ] || echo >>"$rc" || true # 마지막 줄에 줄바꿈이 없던 파일
    echo "  백업: $bak"
  fi
  if printf '%s\n' "$line" >>"$rc"; then
    echo "  넣었습니다: $rc 에 $line"
    echo "  새로 여는 터미널부터 쓰입니다. 지금 이 터미널에서도 쓰려면 csh 에서: $line"
  else
    echo "  주의: $rc 에 쓰지 못했습니다. 직접 넣으십시오: $line" >&2
  fi
}

# need_jump <폴더> <툴 이름>: -J 를 줬는데 넘겨받을 툴이 -J 를 모르는 예전 판이면 멈춘다 (말없이 직접 접속하지 않게).
need_jump() {
  if [ -n "${BIOS_JUMP:-}" ] && ! grep -q '^take_jump()' "$1/lib.sh" 2>/dev/null; then
    echo "오류: 이 $2 은(는) 경유 접속(-J)을 모르는 예전 판입니다: $1 (새 판으로 설치하십시오)" >&2
    exit 1
  fi
}

# screen_saved: 이 터미널의 화면 글자 방식을 사용자가 정해 두었으면 출력한다 (utf8 / euckr / ascii).
#   BIOS_SCREEN 환경변수 → `korean` 명령으로 저장한 선택 (사용자 홈, TERM 마다) 순서. 없으면 아무것도 출력하지 않는다.
screen_saved() {
  local m="${BIOS_SCREEN:-}" f="${XDG_CONFIG_HOME:-${HOME:-}/.config}/biostool/screen"
  case "$m" in utf8 | euckr | ascii) echo "$m"; return 0 ;; esac
  if [ -r "$f" ]; then
    m="$(awk -F= -v t="${TERM:-dumb}" '$1 == t { v = $2 } END { print v }' "$f" 2>/dev/null)"
    case "$m" in utf8 | euckr | ascii) echo "$m" ;; esac
  fi
  return 0
}

# screen_guess: 터미널을 재지 못할 때의 판단. 글꼴이 없는 리눅스 콘솔(TERM=linux)은 ascii, 로케일이 EUC-KR 이면 euckr, 나머지는 utf8.
screen_guess() {
  case "${TERM:-}:${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in
    linux:*) echo ascii ;;
    *[eE][uU][cC][kK][rR] | *[eE][uU][cC]-[kK][rR] | *[cC][pP]949 | *[uU][hH][cC]) echo euckr ;;
    *) echo utf8 ;;
  esac
}

# screen_wrap <호출한 폴더> <스크립트 절대경로> [인자...]: 터미널에 맞는 화면 방식을 정하고, UTF-8 이 아니면 화면을 바꿔 주는
#   바이너리(screen -mode) 안에서 같은 명령을 다시 실행한다 (exec, 돌아오지 않음).
#   사용자가 정한 것 → 터미널을 직접 잰 것(screen -probe) → screen_guess 순서. 파이프·cron·-auto 에서는 재지 않는다.
screen_wrap() {
  if [ -n "${BIOS_SCREEN_ON:-}" ] || [ ! -t 0 ] || [ ! -t 1 ]; then return 0; fi
  local mode a probe=1 from="$1" me="$2" b d name=biostool
  shift 2
  [ "${1:-}" = korean ] && return 0 # 방식을 고르는 화면은 그대로
  for a in "$@"; do
    case "$a" in -auto | --auto | -auto-check | --auto-check | -cron | --cron) probe="" ;; esac
  done
  d="$(dirname "$me")"
  [ -f "$d/auth_info.sh" ] && name=auth_info_core
  [ -f "$d/hw_info.sh" ] && name=hw_info_core
  b="$d/bin/$name"
  case "$(uname -r)" in 0.* | 1.* | 2.*) b="${b}_os6" ;; esac
  mode="$(screen_saved)"
  if [ -z "$mode" ] && [ -n "$probe" ] && [ -x "$b" ]; then mode="$("$b" screen -probe 2>/dev/null)" || mode=""; fi
  case "$mode" in utf8 | euckr | ascii | switch) ;; *) mode="$(screen_guess)" ;; esac
  if [ "$mode" = utf8 ] || [ ! -x "$b" ]; then
    export BIOS_SCREEN_ON=1 # 이어서 부르는 스크립트가 다시 재지 않게
    return 0
  fi
  if [ "$mode" = ascii ]; then
    echo "* Korean cannot be drawn on this terminal: English codes and romanized Korean. To change: $([ "$name" = auth_info_core ] && echo auth_info || echo "bash bios.sh") korean" >&2
  fi
  cd "$from" 2>/dev/null || true
  a="$mode"
  [ "$mode" = switch ] && a=utf8
  BIOS_SCREEN_ON=1 BIOS_SCREEN="$a" exec "$b" screen -mode "$mode" -- bash "$me" "$@"
}

# fix_path_args <호출한 폴더>: 전역 배열 args 의 파일·폴더 옵션(-conf -user -user-xml -hosts -ref-json -diff -ignore
#   -from-dump -retry-from -rf-conf -from, `-옵션 값` / `-옵션=값`) 상대경로를 호출한 폴더 기준 절대경로로 바꾼다
#   (래퍼는 스크립트 폴더로 cd 하므로). 호출한 폴더에 없어도 바꾼다: 스크립트 폴더의 같은 이름 파일을 대신 읽으면
#   지정한 것과 다른 대상이 된다 (바이너리가 그 전체 경로로 "없다" 고 알린다).
#   예외: -ref-json 은 파일 이름만 주고 호출한 폴더에 없으면 그대로 둔다 (bios.conf refs_dir 에서 찾음).
caller_path() { # <호출한 폴더> <옵션> <값>: 바꾼 값을 출력
  case "$3" in "" | /*) printf '%s' "$3"; return 0 ;; esac
  case "$2" in
    -ref-json* | --ref-json*)
      if [ ! -e "$1/$3" ]; then case "$3" in */*) ;; *) printf '%s' "$3"; return 0 ;; esac; fi
      ;;
  esac
  printf '%s' "$1/$3"
}

fix_path_args() {
  local cpwd="$1" i n v
  [ "$cpwd" = "$PWD" ] && return 0
  n=${#args[@]}
  for ((i = 0; i < n; i++)); do
    case "${args[$i]}" in
      -conf | --conf | -user | --user | -user-xml | --user-xml | -hosts | --hosts | -ref-json | --ref-json | \
        -diff | --diff | -ignore | --ignore | -from-dump | --from-dump | -retry-from | --retry-from | -rf-conf | --rf-conf | -from | --from)
        if [ $((i + 1)) -lt "$n" ]; then
          v="${args[$((i + 1))]}"
          case "$v" in
            -*) ;;
            *) args[$((i + 1))]="$(caller_path "$cpwd" "${args[$i]}" "$v")" ;;
          esac
        fi
        ;;
      -conf=* | --conf=* | -user=* | --user=* | -user-xml=* | --user-xml=* | -hosts=* | --hosts=* | -ref-json=* | --ref-json=* | \
        -diff=* | --diff=* | -ignore=* | --ignore=* | -from-dump=* | --from-dump=* | -retry-from=* | --retry-from=* | -rf-conf=* | --rf-conf=* | -from=* | --from=*)
        v="${args[$i]#*=}"
        args[$i]="${args[$i]%%=*}=$(caller_path "$cpwd" "${args[$i]%%=*}" "$v")"
        ;;
    esac
  done
  return 0
}

# conf_val <conf파일> <키> <기본값>: bios.conf 에서 key=value 의 값을 읽는다 (없으면 기본값).
# Go 쪽과 같이 마지막으로 나온 줄이 우선이고, 빈 값이면 기본값을 쓴다.
conf_val() {
  local v=""
  if [ -f "$1" ]; then
    v="$(sed -n "s/^[[:space:]]*$2[[:space:]]*=[[:space:]]*//p" "$1" | tail -n 1 | tr -d '\r' | sed 's/[[:space:]]*$//')"
  fi
  if [ -n "$v" ]; then
    echo "$v"
  else
    echo "$3"
  fi
}

# conf_path <conf파일> <키> <기본값>: 비밀번호 파일 경로. 상대 경로는 그 conf 파일이 있는 폴더 기준이다 (biostool 과 같음).
conf_path() {
  local v d
  v="$(conf_val "$1" "$2" "$3")"
  d="$(dirname "$1")"
  case "$v" in
    /*) ;;
    *) [ "$d" = . ] || v="$d/$v" ;;
  esac
  echo "$v"
}

# main_conf: 이 폴더의 스크립트가 쓸 bios.conf 경로를 출력한다.
#   auth_info 폴더에 auth_info.conf 의 bios_dir 이 적혀 있으면 그 bios.sh 폴더의 것 (비밀번호 파일도 함께 씀), 아니면 이 폴더의 것.
#   적힌 폴더에 bios.conf 가 없으면 다른 파일로 대신하지 않고 실패한다.
main_conf() {
  local d f=auth_info.conf
  [ -f hw_info.sh ] && f=hw_info.conf
  d="$(conf_val $f bios_dir "")"
  if [ -z "$d" ]; then
    echo bios.conf
    return 0
  fi
  if [ ! -f "$d/bios.conf" ]; then
    echo "오류: 함께 쓰기로 한 bios.sh 폴더에 bios.conf 가 없습니다: $d (폴더를 옮겼으면 bash install.sh 로 위치를 다시 정하십시오)" >&2
    return 1
  fi
  echo "$d/bios.conf"
}

# set_conf_val <파일> <키> <값>: key=value 줄을 바꾸거나 더한다 (임시 파일에 쓴 뒤 이름을 바꿈).
set_conf_val() {
  local tmp mode=644
  [ ! -f "$1" ] || mode="$(stat -c '%a' "$1")"
  tmp="$(mktemp "$1.XXXXXX")" || return 1
  { [ ! -f "$1" ] || cat "$1"; } | awk -v k="$2" -v v="$3" '
    { t = $0; sub(/^[ \t]*/, "", t); sub(/[ \t]*=.*/, "", t) }
    index($0, "=") && t == k { if (!done) print k "=" v; done = 1; next }
    { print }
    END { if (!done) print k "=" v }' >"$tmp"
  chmod "$mode" "$tmp"
  mv -f "$tmp" "$1"
}

# abs_path_args <호출한 폴더>: fix_path_args 뒤에 남은 상대경로(호출한 폴더가 지금 폴더일 때)를 절대경로로 바꾼다.
#   다른 폴더에서 도는 auth_info 로 넘기기 전에 쓴다.
abs_path_args() {
  local i n v
  fix_path_args "$1"
  n=${#args[@]}
  for ((i = 0; i < n; i++)); do
    case "${args[$i]}" in
      -conf | --conf | -user | --user | -user-xml | --user-xml | -hosts | --hosts | -rf-conf | --rf-conf | -from | --from)
        if [ $((i + 1)) -lt "$n" ]; then
          v="${args[$((i + 1))]}"
          case "$v" in "" | /* | -*) ;; *) args[$((i + 1))]="$PWD/$v" ;; esac
        fi
        ;;
      -conf=* | --conf=* | -user=* | --user=* | -hosts=* | --hosts=* | -rf-conf=* | --rf-conf=* | -from=* | --from=*)
        v="${args[$i]#*=}"
        case "$v" in "" | /*) ;; *) args[$i]="${args[$i]%%=*}=$PWD/$v" ;; esac
        ;;
    esac
  done
}

# run_auth_info <create|verify|fix|passwd> <호출한 폴더>: 전역 배열 args 를 넘겨 auth_info 를 실행한다 (돌아오지 않음).
#   계정 기능은 auth_info 만 한다. 찾지 못하면 biostool 로 대신하지 않고, 터미널이면 메뉴로 묻고 cron 이면 mgmt_account.log 에 이유를 남긴다.
#   설정(bios.conf)과 대상 목록(user.txt)은 이 폴더의 것을 넘긴다.
run_auth_info() {
  local cmd="$1" cpwd="$2" dir a cron=0 has_conf=0 has_list=0
  if [ -n "${BIOS_AUTH_LINK:-}" ]; then
    echo "오류: auth_info 에서 온 실행이라 다시 연결하지 않습니다 (두 툴이 서로를 계속 부르지 않게 멈춤)" >&2
    exit 2
  fi
  for a in ${args[@]+"${args[@]}"}; do
    case "$a" in
      -cron | --cron) cron=1 ;;
      -conf | --conf | -conf=* | --conf=*) has_conf=1 ;;
      -user | --user | -user=* | --user=* | -from | --from | -from=* | --from=*) has_list=1 ;;
    esac
  done
  dir="$(conf_val bios.conf auth_info_dir /opt/auth_info)"
  if [ ! -f "$dir/auth_info.sh" ] || [ "$(cat "$dir/LINK_VERSION" 2>/dev/null)" != 1 ] || [ "$dir" -ef "$PWD" ]; then
    select_bin || exit 2
    if [ "$cron" = 1 ]; then
      a="$("$BIN" auth-dir -conf bios.conf -no-ask 2>&1)" || true
      (umask 077; printf '=== %s  실행 안 함: %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$a" >>mgmt_account.log)
      echo "$a" >&2
      exit 1
    fi
    dir="$("$BIN" auth-dir -conf bios.conf)" || exit 1
    [ -n "$dir" ] || exit 1
  fi
  need_jump "$dir" auth_info
  abs_path_args "$cpwd"
  [ "$has_conf" = 1 ] || args=(-conf "$PWD/bios.conf" ${args[@]+"${args[@]}"})
  if [ "$has_list" = 0 ] && [ "$cmd" != fix ]; then args+=(-user "$PWD/user.txt"); fi
  echo "→ 계정 기능은 auth_info 로 옮겼습니다. auth_info $cmd 를 실행합니다 ($dir)" >&2
  BIOS_AUTH_LINK=1 exec bash "$dir/auth_info.sh" "$cmd" "${args[@]}"
}

# run_hw_info <conf> <호출한 폴더>: 전역 배열 args 를 넘겨 hw_info(하드웨어 상태)를 실행한다 (돌아오지 않음).
#   설정과 비밀번호 파일은 부른 툴의 것을 쓴다. -user 를 주지 않으면 이 폴더의 user.txt 를 넘긴다.
run_hw_info() {
  local dir a has_conf=0 has_user=0
  dir="$(conf_val "$1" hw_info_dir /opt/hw_info)"
  if [ ! -f "$dir/hw_info.sh" ]; then
    echo "오류: hw_info 가 $dir 에 없습니다. hw_info 폴더에서 root 로 bash install.sh 를 실행하거나, bios.conf 에 hw_info_dir=<폴더> 를 적으십시오" >&2
    exit 1
  fi
  need_jump "$dir" hw_info
  abs_path_args "$2"
  for a in ${args[@]+"${args[@]}"}; do
    case "$a" in
      -conf | --conf | -conf=* | --conf=*) has_conf=1 ;;
      -user | --user | -user=* | --user=* | -user-xml | --user-xml | -user-xml=* | --user-xml=* | -h | --help) has_user=1 ;;
    esac
  done
  case "$1" in /*) a="$1" ;; *) a="$PWD/$1" ;; esac
  [ "$has_conf" = 1 ] || args=(-conf "$a" ${args[@]+"${args[@]}"})
  if [ "$has_user" = 0 ] && [ -f user.txt ]; then args+=(-user "$PWD/user.txt"); fi
  echo "→ 하드웨어 상태는 hw_info 가 맡습니다 ($dir)" >&2
  exec bash "$dir/hw_info.sh" "${args[@]}"
}

# account_home <conf>: 계정 기록(state·조치 목록·cron 로그) 폴더를 AUTH_INFO_HOME 에 정한다 (auth_info 폴더의 스크립트만 씀).
#   기록이 예전처럼 bios.sh 폴더에만 있으면 이 폴더로 한 번 복사한다 (원본은 그대로). 양쪽에 다 있으면 install.sh 에서 정할 때까지
#   지금까지 쓰던 쪽을 쓴다: bios.sh 에서 부르면 bios.sh 폴더, 직접 실행하면 이 폴더.
account_home() {
  local d f own=0 old=0
  export AUTH_INFO_HOME="$PWD"
  d="$(cd "$(dirname "$1")" 2>/dev/null && pwd -P)" || return 0
  [ "$d" != "$(pwd -P)" ] || return 0
  [ "$(conf_val auth_info.conf state "")" != own ] || return 0
  for f in state/account_check.tsv mgmt_account_todo.txt mgmt_account_hold.txt; do
    [ ! -f "$f" ] || own=1
    [ ! -f "$d/$f" ] || old=1
  done
  if [ "$old" = 0 ]; then return 0; fi
  if [ "$own" = 1 ]; then
    [ -z "${BIOS_AUTH_LINK:-}" ] || AUTH_INFO_HOME="$d"
    echo "알림: 계정 점검 기록이 $d 와 $PWD 두 곳에 있습니다. 지금은 $AUTH_INFO_HOME 것을 씁니다 (한 곳으로 정하려면 bash $PWD/install.sh)" >&2
    return 0
  fi
  copy_state "$d" && set_conf_val auth_info.conf state own
}

# copy_state <bios.sh 폴더>: 계정 점검 기록을 이 폴더로 복사한다 (이미 있는 파일은 .날짜 를 붙여 남김).
copy_state() {
  local f stamp
  stamp="$(date +%Y%m%d%H%M%S)"
  (
    umask 077
    mkdir -p state
    for f in state/account_check.tsv mgmt_account_todo.txt mgmt_account_hold.txt; do
      [ ! -f "$f" ] || mv "$f" "$f.$stamp" || exit 1
      [ ! -f "$1/$f" ] || { cp "$1/$f" "$f.new" && mv "$f.new" "$f"; } || exit 1
    done
  ) || return 1
  echo "계정 점검 기록을 $1 에서 $PWD 로 복사했습니다 (원본은 그대로)" >&2
}

# help_example <이름>: 도움말 뒤에 모의 서버로 실행한 결과 예시(help/<이름>.txt)를 붙인다. 서버에 접속하지 않는다.
#   예시는 testcase/help_examples.py 가 실제 출력에서 만들고, 출력이 바뀌었는지도 그 스크립트로 확인한다.
help_example() {
  [ -f "help/$1.txt" ] || return 0
  echo
  cat "help/$1.txt"
}
