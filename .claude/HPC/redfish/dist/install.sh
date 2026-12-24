#!/usr/bin/env bash
# install.sh — auth_info(계정 결과 화면 + 계정 생성·확인) 설치·업그레이드. root 로 실행.
#
# 사용법: bash install.sh [--prefix <폴더>]      (기본 /opt/auth_info)
#
#   - 바이너리·스크립트·문서만 복사한다. 이미 있는 설정·비밀번호 파일
#     (bios.conf user.txt pass.enc pass2.enc rf.enc key.bin rf.conf)은 절대 덮어쓰지 않는다.
#   - 비밀번호는 이 스크립트가 읽지 않는다. encrypt.sh 에 사용자가 직접 입력한다.
#   - 모든 질문은 Enter 로 건너뛸 수 있다. 터미널이 아니면 묻지 않는다.
#   환경변수: RF_TOOL_CONF (rf.conf 위치, 기본 /etc/rf_tool/rf.conf), AUTH_INFO_LINK_DIR (명령 링크 폴더, 기본 /usr/local/bin)
# (RHEL6 의 bash 4.1 에서도 동작해야 한다.)
set -euo pipefail

die() { echo "오류: $*" >&2; exit 1; }

prefix=/opt/auth_info
while [ $# -gt 0 ]; do
  case "$1" in
    --prefix) [ $# -ge 2 ] || die "--prefix 에는 폴더가 필요합니다"; prefix="$2"; shift 2 ;;
    --prefix=*) prefix="${1#*=}"; shift ;;
    -h | --help) sed -n '2,11p' "$0"; exit 0 ;;
    *) die "알 수 없는 옵션 $1 (bash install.sh -h)" ;;
  esac
done
rfconf="${RF_TOOL_CONF:-/etc/rf_tool/rf.conf}"
linkdir="${AUTH_INFO_LINK_DIR:-/usr/local/bin}"
while [ "${prefix%/}" != "$prefix" ]; do prefix="${prefix%/}"; done
case "$prefix" in /*) ;; *) die "--prefix 는 / 로 시작하는 전체 경로여야 합니다 (/ 자체는 불가)" ;; esac
case "$rfconf" in /*) ;; *) die "RF_TOOL_CONF 는 전체 경로여야 합니다" ;; esac
[ "$(id -u)" = "0" ] || die "root 로 실행하십시오"

src="$(cd "$(dirname "$0")" && pwd -P)"
programs="bin/auth_info bin/auth_info_os6 bin/biostool bin/biostool_os6
auth_info.sh account_create.sh account_verify.sh account_fix_crontab.sh bios.sh encrypt.sh lib.sh"
docs="bios.conf.example user.txt.example rf.conf.example README.md 사용법.txt"
for f in $programs $docs; do
  [ -f "$src/$f" ] || die "$src/$f 이(가) 없습니다 (폴더째 내려받았는지 확인하십시오)"
done
# 다른 용도의 폴더(전체 BIOS 도구 폴더, /usr 등)에 덮어쓰지 않는다.
if [ -d "$prefix" ] && [ -n "$(ls -A "$prefix")" ] && [ ! -f "$prefix/auth_info.sh" ]; then
  die "$prefix 는 비어 있지 않고 auth_info 설치 폴더도 아닙니다. 다른 --prefix 를 주십시오"
fi

umask 022
mkdir -p "$prefix/bin"
prefix="$(cd "$prefix" && pwd -P)"

# ---- 1. 프로그램 (업그레이드도 여기만 바뀐다) ----
echo "[1/5] 프로그램 복사: $prefix"
if [ "$src" != "$prefix" ]; then
  # 실행 중인 파일이 있어도 되도록 옆에 쓴 뒤 이름을 바꾼다.
  for f in $programs $docs; do
    cp "$src/$f" "$prefix/$f.new"
    mv -f "$prefix/$f.new" "$prefix/$f"
  done
fi
for f in $programs; do chmod 755 "$prefix/$f"; done
for f in $docs; do chmod 644 "$prefix/$f"; done

cmd="$linkdir/auth_info"
if [ -L "$cmd" ] || [ ! -e "$cmd" ]; then
  old="$(readlink "$cmd" 2>/dev/null || true)"
  case "$old" in
    "" | */auth_info.sh)
      mkdir -p "$linkdir"
      ln -sfn "$prefix/auth_info.sh" "$cmd"
      echo "      명령: $cmd -> $prefix/auth_info.sh"
      ;;
    *) echo "주의: $cmd 가 다른 곳($old)을 가리켜 바꾸지 않았습니다. bash $prefix/auth_info.sh 로 실행하십시오" >&2 ;;
  esac
else
  echo "주의: $cmd 가 이미 있는 다른 파일이라 바꾸지 않았습니다. bash $prefix/auth_info.sh 로 실행하십시오" >&2
fi
case ":$PATH:" in
  *":$linkdir:"*) ;;
  *) echo "주의: $linkdir 이(가) PATH 에 없습니다. 전체 경로 $cmd 로 실행하십시오" >&2 ;;
esac

cd "$prefix"
. ./lib.sh
select_bin || exit 2
"$BIN" -h >/dev/null || die "$prefix/$BIN 을 실행할 수 없습니다"

interactive=1
if [ ! -t 0 ]; then
  interactive=0
  echo "터미널이 아니어서 묻지 않습니다 (설정은 나중에 터미널에서 bash install.sh 로)."
fi

ans=""
ask() { # <질문>  -> ans (앞뒤 공백 제거, 건너뛰면 빈 값)
  ans=""
  [ "$interactive" = "1" ] || return 0
  printf '%s' "$1"
  IFS= read -r ans || { ans=""; echo; }
  ans="${ans#"${ans%%[![:space:]]*}"}"
  ans="${ans%"${ans##*[![:space:]]}"}"
}
yes_no() { # <질문>  (기본 N)
  ask "$1 [y/N] "
  case "$ans" in y | Y | yes | YES | Yes) return 0 ;; esac
  return 1
}
ask_id() { # <질문>  -> ans (설정 파일에 쓸 수 있는 ID 또는 빈 값)
  while :; do
    ask "$1"
    case "$ans" in
      *[=\#]* | *[[:cntrl:]]*) echo "  쓸 수 없는 ID 입니다 ('=', '#', 제어문자 불가). 다시 입력하거나 Enter 로 건너뛰십시오." ;;
      *) return 0 ;;
    esac
  done
}
# save_pass <안내> <encrypt.sh 인자...>: 저장될 때까지 묻는다. 건너뛰면 1.
save_pass() {
  local what="$1"
  shift
  while yes_no "  $what 비밀번호를 지금 저장할까요?"; do
    if bash ./encrypt.sh "$@"; then return 0; fi
    echo "  저장하지 못했습니다."
  done
  return 1
}

# ---- 2. bios.conf (user1 / user2) ----
echo
echo "[2/5] 공용 계정 (bios.conf)"
if [ -e bios.conf ]; then
  echo "      이미 있어 그대로 둡니다: $prefix/bios.conf"
else
  ask_id "  user1 ID (모든 서버에 둘 계정, Enter=건너뜀): "
  user1="$ans" user2="" role=""
  if [ -n "$user1" ]; then
    while :; do
      ask_id "  user2 ID (두 번째 계정, Enter=없음): "
      user2="$ans"
      [ "$user2" = "$user1" ] || break
      echo "  user2 는 user1 과 달라야 합니다."
    done
    while [ -n "$user2" ]; do
      ask "  user2 권한 1) Administrator 2) Operator 3) ReadOnly (Enter=나중에 생성할 때 물음): "
      case "$ans" in
        "") break ;;
        1) role=Administrator; break ;;
        2) role=Operator; break ;;
        3) role=ReadOnly; break ;;
        *) echo "  1, 2, 3 중에서 고르십시오." ;;
      esac
    done
    tmp="$(mktemp ./.bios.conf.XXXXXX)"
    while IFS= read -r line; do
      case "$line" in
        user=*) line="user=$user1" ;;
        "#user2="*) [ -z "$user2" ] || line="user2=$user2" ;;
        "#user2_role="*) [ -z "$role" ] || line="user2_role=$role" ;;
      esac
      printf '%s\n' "$line"
    done <bios.conf.example >"$tmp"
    chmod 644 "$tmp"
    mv -n "$tmp" bios.conf
    rm -f "$tmp"
    echo "      만들었습니다: $prefix/bios.conf"
  else
    echo "      건너뜀 (나중에: cp bios.conf.example bios.conf 후 user= 를 고침)"
  fi
fi

# ---- 3. user1 / user2 비밀번호 ----
echo
echo "[3/5] 공용 계정 비밀번호 (encrypt.sh 에 직접 입력)"
if [ ! -e bios.conf ]; then
  echo "      bios.conf 가 없어 건너뜁니다"
else
  f="$(conf_val bios.conf pass_file pass.enc)"
  if [ -e "$f" ]; then
    echo "      user1: 이미 있어 그대로 둡니다 ($f)"
  else
    save_pass "user1($(conf_val bios.conf user '-'))" || echo "      user1: 건너뜀 (나중에: cd $prefix; bash encrypt.sh)"
  fi
  if [ -n "$(conf_val bios.conf user2 '')" ]; then
    f="$(conf_val bios.conf pass2_file pass2.enc)"
    if [ -e "$f" ]; then
      echo "      user2: 이미 있어 그대로 둡니다 ($f)"
    else
      save_pass "user2($(conf_val bios.conf user2 '-'))" 2 || echo "      user2: 건너뜀 (나중에: cd $prefix; bash encrypt.sh 2)"
    fi
  fi
fi

# ---- 4. rf.conf (벤더 관리자) ----
echo
echo "[4/5] 벤더 관리자 계정 ($rfconf)"
rfenc="$(conf_val bios.conf rf_enc_file rf.enc)"
vendors="dell hpe lenovo supermicro cisco cray"
has_enc() { [ -f "$rfenc" ] && grep -q "^[[:space:]]*$1[[:space:]]*=" "$rfenc"; }
rf_val() { sed -n "s/^[[:space:]]*$1[[:space:]]*=[[:space:]]*//Ip" "$rfconf" | tail -n 1 | tr -d '\r' | sed 's/[[:space:]]*$//'; }
if [ -e "$rfconf" ]; then
  echo "      이미 있어 그대로 둡니다"
  for v in $vendors; do
    id="$(rf_val "${v}_user")"
    if [ -z "$id" ] || has_enc "$v" || [ -n "$(rf_val "${v}_pass")" ]; then continue; fi
    echo "      ${v}_user=$id 의 비밀번호가 이 설치 폴더에 없습니다."
    save_pass "$v 관리자($id)" rf "$v" ||
      echo "주의: 저장하기 전까지 모든 명령이 오류로 멈춥니다. (cd $prefix; bash encrypt.sh rf $v)" >&2
  done
else
  d="$(dirname "$rfconf")"
  [ -d "$d" ] || mkdir -p -m 700 "$d"
  # 비밀번호 없는 <벤더>_user 가 있으면 모든 명령이 멈추므로, 비밀번호를 저장한 벤더만 적는다.
  tmp="$(mktemp "$d/.rf.conf.XXXXXX")" # 권한 600
  trap 'rm -f "$tmp"' EXIT
  cat rf.conf.example >"$tmp"
  for v in $vendors; do
    ask_id "  $v 관리자 ID (Enter=건너뜀): "
    id="$ans"
    [ -n "$id" ] || continue
    keep="$(cat "$tmp")"
    printf '%s_user=%s\n' "$v" "$id" >>"$tmp"
    if has_enc "$v"; then
      echo "      $v: 저장된 비밀번호가 있어 그대로 씁니다 ($rfenc)"
    elif ! RF_TOOL_CONF="$tmp" save_pass "$v 관리자($id)" rf "$v"; then
      printf '%s\n' "$keep" >"$tmp"
      echo "      $v: 건너뜀 (비밀번호가 없어 ID 도 적지 않았습니다. 나중에 auth_info 의 m → 1)"
    fi
  done
  mv -n "$tmp" "$rfconf"
  rm -f "$tmp"
  trap - EXIT
  echo "      만들었습니다: $rfconf (권한 600)"
fi

# ---- 5. user.txt ----
echo
echo "[5/5] 대상 서버 목록 (user.txt)"
if [ -e user.txt ]; then
  echo "      이미 있어 그대로 둡니다: $prefix/user.txt"
else
  cp user.txt.example user.txt
  echo "      빈 양식을 만들었습니다: $prefix/user.txt"
fi

cat <<DONE

설치를 마쳤습니다.
  1) vi $prefix/user.txt              # 대상 서버를 한 줄에 하나씩
  2) bash $prefix/account_create.sh   # 계정 확인·생성 (만들기 전에 묻습니다)
  3) auth_info                        # 결과 보기 (어느 폴더에서든)
※ 참고용 도구입니다. 설정을 바꾼 뒤에는 랜덤한 서버 몇 대에 직접 로그인해 확인하십시오.
DONE
[ "$rfconf" = /etc/rf_tool/rf.conf ] || echo "주의: rf.conf 가 기본 위치가 아닙니다. 실행할 때마다 export RF_TOOL_CONF=$rfconf 가 필요합니다."
