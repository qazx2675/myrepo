#!/usr/bin/env bash
# install.sh — auth_info(계정 결과 화면 + 계정 생성·확인) 설치·업그레이드. root 로 실행.
#
# 사용법: bash install.sh [--prefix <폴더>]      (기본 /opt/auth_info)
#
#   - 바이너리·스크립트·문서만 복사한다. 이미 있는 설정·비밀번호 파일
#     (bios.conf user.txt pass.enc pass2.enc rf.enc key.bin rf.conf)은 절대 덮어쓰지 않는다.
#   - 비밀번호는 encrypt.sh 에 사용자가 직접 입력한다. 이 스크립트는 화면에 비밀번호를 내지 않는다.
#   - bios.sh 폴더를 정하면 두 툴이 그 폴더의 bios.conf 와 비밀번호 파일을 함께 쓴다 (auth_info.conf 의 bios_dir).
#   - 옛 판의 파일(bin/biostool, bios.sh)은 지우지 않고 old 폴더로 옮긴다.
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
    -h | --help) sed -n '2,13p' "$0"; exit 0 ;;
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
programs="bin/auth_info bin/auth_info_os6 bin/auth_info_core bin/auth_info_core_os6
auth_info.sh account_create.sh account_verify.sh account_fix_crontab.sh encrypt.sh lib.sh"
docs="LINK_VERSION bios.conf.example user.txt.example rf.conf.example README.md 사용법.txt fonts/NanumGothicCoding-Regular.ttf fonts/OFL.txt
help/create.txt help/verify.txt help/cron.txt help/fix.txt help/passwd.txt help/encrypt.txt"
for f in $programs $docs; do
  [ -f "$src/$f" ] || die "$src/$f 이(가) 없습니다 (폴더째 내려받았는지 확인하십시오)"
done
# 다른 용도의 폴더(전체 BIOS 도구 폴더, /usr 등)에 덮어쓰지 않는다.
if [ -d "$prefix" ] && [ -n "$(ls -A "$prefix")" ] && [ ! -f "$prefix/auth_info.sh" ]; then
  die "$prefix 는 비어 있지 않고 auth_info 설치 폴더도 아닙니다. 다른 --prefix 를 주십시오"
fi

umask 022
mkdir -p "$prefix/bin" "$prefix/fonts" "$prefix/help"
prefix="$(cd "$prefix" && pwd -P)"

# ---- 1. 프로그램 (업그레이드도 여기만 바뀐다) ----
echo "[1/7] 프로그램 복사: $prefix"
if [ "$src" != "$prefix" ]; then
  # 실행 중인 파일이 있어도 되도록 옆에 쓴 뒤 이름을 바꾼다.
  for f in $programs $docs; do
    cp "$src/$f" "$prefix/$f.new"
    mv -f "$prefix/$f.new" "$prefix/$f"
  done
fi
for f in $programs; do chmod 755 "$prefix/$f"; done
for f in $docs; do chmod 644 "$prefix/$f"; done

# 옛 판(biostool 이름의 계정 바이너리, 계정용 bios.sh)은 old 폴더로 옮긴다.
moved=""
for f in bin/biostool bin/biostool_os6 bios.sh; do
  [ -f "$prefix/$f" ] || continue
  mkdir -p "$prefix/old"
  mv -f "$prefix/$f" "$prefix/old/$(basename "$f")"
  moved="$moved $(basename "$f")"
done
[ -z "$moved" ] || echo "      옛 판의 파일은 $prefix/old 로 옮겼습니다:$moved"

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

# ---- 2. bios.sh 와 함께 쓰기 ----
echo
echo "[2/7] bios.sh 와 설정·비밀번호 함께 쓰기"
stamp="$(date +%Y%m%d)"
is_bios_dir() { [ -f "$1/bios.sh" ] && [ -f "$1/bios_check.sh" ] && [ -f "$1/lib.sh" ]; }
keep_name() { # <파일> -> 날짜를 붙인, 아직 없는 이름
  local n="$1.$stamp" i=2
  while [ -e "$n" ]; do n="$1.$stamp-$i"; i=$((i + 1)); done
  echo "$n"
}
put_away() { # <설명> <파일...> : 있는 파일만 이름을 바꿔 보관
  local what="$1" f n list=""
  shift
  for f in "$@"; do
    [ -f "$f" ] || continue
    n="$(keep_name "$f")"
    mv "$f" "$n"
    list="$list $(basename "$n")"
  done
  [ -z "$list" ] || echo "      $what:$list"
}
# secret_files <conf>: 그 conf 가 쓰는 비밀번호 파일 네 개
secret_files() {
  conf_path "$1" pass_file pass.enc
  conf_path "$1" pass2_file pass2.enc
  conf_path "$1" rf_enc_file rf.enc
  conf_path "$1" key_file key.bin
}
share_with() { # <bios.sh 폴더>
  set_conf_val auth_info.conf bios_dir "$1"
  set_conf_val auth_info.conf share done
  # 기본 위치가 아니면 bios.sh 가 찾을 수 있게 적어 둔다
  [ "$prefix" = /opt/auth_info ] || set_conf_val "$1/bios.conf" auth_info_dir "$prefix"
  echo "      이제 두 툴이 $1 의 설정과 비밀번호 파일을 함께 씁니다"
}
bios_dir="$(conf_val auth_info.conf bios_dir "")"
if [ -n "$bios_dir" ] && [ ! -f "$bios_dir/bios.conf" ]; then
  echo "주의: 적혀 있던 bios.sh 폴더에 bios.conf 가 없습니다: $bios_dir" >&2
  bad_dir=1
else
  bad_dir=0
fi
if [ -n "$bios_dir" ] && [ "$bad_dir" = 0 ]; then
  echo "      함께 쓰는 중: $bios_dir"
elif [ "$interactive" = 0 ]; then
  echo "      건너뜀 (터미널에서 bash install.sh 로 정합니다)"
else
  guess=""
  for d in "$src/.." "$src/../redfish" /root/redfish /root/server_vm_python/redhfish/V2; do
    if is_bios_dir "$d"; then guess="$(cd "$d" && pwd -P)"; break; fi
  done
  while :; do
    if [ -n "$guess" ]; then
      ask "  bios.sh 폴더 [$guess] (Enter=이 폴더, n=따로 쓰기): "
      case "$ans" in "") ans="$guess" ;; n | N) ans="" ;; esac
    else
      ask "  bios.sh 폴더 (Enter=없음, 따로 쓰기): "
    fi
    [ -n "$ans" ] || break
    if is_bios_dir "$ans"; then ans="$(cd "$ans" && pwd -P)"; break; fi
    echo "  $ans 은(는) bios.sh 폴더가 아닙니다 (bios.sh, bios_check.sh, lib.sh 가 있어야 합니다)."
  done
  pick="$ans"
  if [ -z "$pick" ]; then
    [ "$bad_dir" = 0 ] || echo "      적혀 있던 위치를 그대로 두었습니다. 위치를 정하기 전에는 계정 명령이 멈춥니다."
    [ "$bad_dir" = 1 ] || echo "      따로 씁니다: $prefix 의 파일"
  elif [ ! -f "$pick/bios.conf" ]; then
    if [ -f bios.conf ] && yes_no "  $pick 에 bios.conf 가 없습니다. 이 폴더의 설정과 비밀번호 파일을 복사해 함께 쓸까요?"; then
      bad=0
      for f in $(secret_files bios.conf); do
        [ ! -e "$pick/$(basename "$f")" ] || { echo "  $pick/$(basename "$f") 가 이미 있어 복사하지 않습니다."; bad=1; }
      done
      if [ "$bad" = 0 ]; then
        for f in bios.conf $(secret_files bios.conf); do [ ! -f "$f" ] || cp -p "$f" "$pick/$(basename "$f")"; done
        for k in pass_file:pass.enc pass2_file:pass2.enc rf_enc_file:rf.enc key_file:key.bin; do
          v="$(conf_val bios.conf "${k%%:*}" "")"
          case "$v" in */*) set_conf_val "$pick/bios.conf" "${k%%:*}" "$(basename "$v")" ;; esac
        done
        share_with "$pick"
        put_away "이 폴더에서 쓰지 않는 파일은 이름을 바꿔 보관했습니다" bios.conf $(secret_files bios.conf)
      else
        echo "      따로 씁니다. 그 폴더의 파일을 확인한 뒤 bash install.sh 를 다시 실행하십시오"
      fi
    else
      echo "      따로 씁니다. $pick 에 bios.conf 를 만든 뒤 bash install.sh 를 다시 실행하면 함께 쓸 수 있습니다"
    fi
  elif [ ! -f bios.conf ]; then
    share_with "$pick"
  else
    cmp="$("$BIN" secret-compare "$pick/bios.conf" bios.conf)" || die "두 폴더의 설정을 비교하지 못했습니다"
    differ=0
    echo "      설정과 비밀번호 파일이 두 개씩 있습니다 (비밀번호는 보여 주지 않습니다)"
    tab="$(printf '\t')"
    while IFS="$tab" read -r name st; do
      [ -n "$name" ] || continue
      case "$st" in
        same) t="같음" ;;
        only_a) t="bios.sh 폴더에만 있음" ;;
        only_b) t="auth_info 폴더에만 있음"; differ=1 ;;
        unreadable) t="풀 수 없는 파일이 있어 비교하지 못함"; differ=1 ;;
        *) t="다름"; differ=1 ;;
      esac
      echo "        $name: $t"
    done <<EOF_CMP
$cmp
EOF_CMP
    if [ "$differ" = 0 ]; then
      ask "  내용이 같습니다. bios.sh 폴더의 파일을 함께 쓸까요? [Y/n] " # 함께 쓰는 것이 기본
      case "$ans" in [nN]*) ans=3 ;; *) ans=1 ;; esac
      [ "$interactive" = 1 ] || ans=3
    else
      echo "  어느 쪽을 함께 쓸까요?"
      echo "  1) bios.sh 폴더의 파일"
      echo "  2) auth_info 폴더의 파일 (bios.sh 폴더로 옮겨 함께 씀)"
      echo "  3) 나중에 정하기"
      while :; do
        ask "선택 [1-3]: "
        case "$ans" in 1 | 2 | 3) break ;; "") ans=3; break ;; esac
        echo "  1, 2, 3 중에서 고르십시오."
      done
    fi
    case "$ans" in
      1)
        put_away "쓰지 않는 파일은 이름을 바꿔 보관했습니다" $(secret_files bios.conf) bios.conf
        share_with "$pick"
        ;;
      2)
        n="$(keep_name "$pick/bios.conf")"
        cp -p "$pick/bios.conf" "$n"
        put_away "$pick 의 파일은 이름을 바꿔 보관했습니다 ($(basename "$n") 포함)" $(secret_files "$pick/bios.conf")
        for k in pass_file:pass.enc pass2_file:pass2.enc rf_enc_file:rf.enc key_file:key.bin; do
          f="$(conf_path bios.conf "${k%%:*}" "${k#*:}")"
          [ ! -f "$f" ] || cp -p "$f" "$(conf_path "$pick/bios.conf" "${k%%:*}" "${k#*:}")"
        done
        # 비밀번호는 계정 이름과 짝이므로 이름도 함께 맞춘다
        for k in user user2; do
          v="$(conf_val bios.conf "$k" "")"
          [ "$v" = "$(conf_val "$pick/bios.conf" "$k" "")" ] || set_conf_val "$pick/bios.conf" "$k" "$v"
        done
        put_away "이 폴더의 파일도 이름을 바꿔 보관했습니다" $(secret_files bios.conf) bios.conf
        share_with "$pick"
        ;;
      3)
        set_conf_val auth_info.conf share later
        echo "      지금까지처럼 각자 폴더의 파일을 씁니다"
        echo "      주의: 비밀번호가 서로 다르면 로그인 거부가 쌓일 수 있습니다"
        echo "      다시 정하려면: bash $prefix/install.sh"
        ;;
    esac
  fi
fi
conf="$(main_conf 2>/dev/null || true)"
if [ -z "$conf" ]; then
  echo "주의: bios.sh 폴더 위치가 맞지 않아 나머지 설정을 건너뜁니다. bash $prefix/install.sh 로 다시 정하십시오" >&2
  exit 1
fi
if [ "$conf" != bios.conf ]; then
  # 계정 점검 기록(30일 주기, 조치 목록): 한쪽에만 있으면 복사, 양쪽에 있으면 묻는다
  bdir="$(dirname "$conf")"
  has_state() { [ -f "$1/state/account_check.tsv" ] || [ -f "$1/mgmt_account_todo.txt" ] || [ -f "$1/mgmt_account_hold.txt" ]; }
  if [ "$(conf_val auth_info.conf state "")" != own ] && has_state "$bdir"; then
    if ! has_state .; then
      if copy_state "$bdir"; then set_conf_val auth_info.conf state own; fi
    elif [ "$interactive" = 1 ]; then
      echo "  계정 점검 기록이 두 폴더에 다 있습니다. 어느 쪽을 이어서 쓸까요?"
      echo "  1) bios.sh 폴더의 기록 (지금 있는 것은 날짜를 붙여 보관)"
      echo "  2) auth_info 폴더의 기록"
      echo "  3) 나중에 정하기"
      ask "선택 [1-3]: "
      case "$ans" in
        1) if copy_state "$bdir"; then set_conf_val auth_info.conf state own; fi ;;
        2) set_conf_val auth_info.conf state own; echo "      auth_info 폴더의 기록을 씁니다" ;;
        *) echo "      지금까지 쓰던 기록을 그대로 씁니다" ;;
      esac
    fi
  fi
fi

# ---- 3. bios.conf (user1 / user2) ----
echo
echo "[3/7] 공용 계정 (bios.conf)"
if [ -e "$conf" ]; then
  echo "      이미 있어 그대로 둡니다: $(cd "$(dirname "$conf")" && pwd -P)/bios.conf"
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

# ---- 4. user1 / user2 비밀번호 ----
echo
echo "[4/7] 공용 계정 비밀번호 (encrypt.sh 에 직접 입력)"
if [ ! -e "$conf" ]; then
  echo "      bios.conf 가 없어 건너뜁니다"
else
  f="$(conf_path "$conf" pass_file pass.enc)"
  if [ -e "$f" ]; then
    echo "      user1: 이미 있어 그대로 둡니다 ($f)"
  else
    save_pass "user1($(conf_val "$conf" user '-'))" || echo "      user1: 건너뜀 (나중에: auth_info encrypt)"
  fi
  if [ -n "$(conf_val "$conf" user2 '')" ]; then
    f="$(conf_path "$conf" pass2_file pass2.enc)"
    if [ -e "$f" ]; then
      echo "      user2: 이미 있어 그대로 둡니다 ($f)"
    else
      save_pass "user2($(conf_val "$conf" user2 '-'))" 2 || echo "      user2: 건너뜀 (나중에: auth_info encrypt 2)"
    fi
  fi
fi

# ---- 5. rf.conf (벤더 관리자) ----
echo
echo "[5/7] 벤더 관리자 계정 (rf.conf)"
rfskip=0
# RF_TOOL_CONF 로 정한 파일이 아직 없으면 고를 것이 없다: 아래에서 그 위치에 새로 만든다.
if [ -f "$conf" ] && { [ -z "${RF_TOOL_CONF:-}" ] || [ -e "$rfconf" ]; }; then
  # 다른 명령과 같은 순서로 찾는다. 여러 개라 정하지 못하면 여기서 고르지 않고 메뉴를 알려 준다.
  if found="$("$BIN" rf-conf -path -conf "$conf" 2>&1)"; then
    [ -z "$found" ] || rfconf="$found"
  else
    printf '%s\n' "$found" | sed 's/^/      /'
    if [ "$interactive" = 1 ] && "$BIN" rf-conf -conf "$conf"; then
      found="$("$BIN" rf-conf -path -conf "$conf" 2>/dev/null || true)"
      if [ -n "$found" ]; then rfconf="$found"; else rfskip=1; fi
    else
      echo "      먼저 고르십시오: auth_info rf-conf"
      rfskip=1
    fi
  fi
fi
echo "      파일: $rfconf"
rfenc="$(conf_path "$conf" rf_enc_file rf.enc)"
vendors="dell hpe lenovo supermicro cisco cray"
has_enc() { [ -f "$rfenc" ] && grep -q "^[[:space:]]*$1[[:space:]]*=" "$rfenc"; }
rf_val() { sed -n "s/^[[:space:]]*$1[[:space:]]*=[[:space:]]*//Ip" "$rfconf" | tail -n 1 | tr -d '\r' | sed 's/[[:space:]]*$//'; }
if [ "$rfskip" = 1 ]; then
  :
elif [ -e "$rfconf" ]; then
  echo "      이미 있어 그대로 둡니다"
  for v in $vendors; do
    id="$(rf_val "${v}_user")"
    if [ -z "$id" ] || has_enc "$v" || [ -n "$(rf_val "${v}_pass")" ]; then continue; fi
    echo "      ${v}_user=$id 의 비밀번호가 이 설치 폴더에 없습니다."
    save_pass "$v 관리자($id)" rf "$v" ||
      echo "주의: 저장하기 전까지 모든 명령이 오류로 멈춥니다. (auth_info encrypt rf $v)" >&2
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

# ---- 6. user.txt ----
echo
echo "[6/7] 대상 서버 목록 (user.txt)"
if [ -e user.txt ]; then
  echo "      이미 있어 그대로 둡니다: $prefix/user.txt"
else
  cp user.txt.example user.txt
  echo "      빈 양식을 만들었습니다: $prefix/user.txt"
fi

# ---- 7. 경유 서버 (REDFISH_SSH_JUMP) ----
echo
echo "[7/7] 경유 서버 (선택)"
setup_jump

cat <<DONE

설치를 마쳤습니다.
  1) vi $prefix/user.txt              # 대상 서버를 한 줄에 하나씩
  2) auth_info create                 # 계정 확인·생성 (만들기 전에 묻습니다)
  3) auth_info                        # 결과 보기 (어느 폴더에서든)
※ 참고용 도구입니다. 설정을 바꾼 뒤에는 랜덤한 서버 몇 대에 직접 로그인해 확인하십시오.
DONE
[ -z "${RF_TOOL_CONF:-}" ] || echo "주의: rf.conf 가 기본 위치가 아닙니다. 실행할 때마다 export RF_TOOL_CONF=$rfconf 가 필요합니다."
