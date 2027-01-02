#!/usr/bin/env bash
# install.sh — gosh 를 원하는 폴더(<GOSH_HOME>)에 설치한다. 시스템 설정 파일은 건드리지 않는다.
#   (물어서 답하면 실행한 계정의 ~/.cshrc 끝에 줄만 더한다: setenv GOSH_SSH_JUMP·GOSH_PXE_SERVERS)
#   (/usr/local/bin 에 gossh·goscp 가 이미 있고 번들과 다르면 바꿀지 묻는다. 예일 때만 백업 후 바꾼다)
#
#   bash install.sh                  설치할 경로를 물어본 뒤 설치 (NFS 공유 경로 권장)
#   bash install.sh /NFS/경로/gosh    그 경로에 설치 (경로는 묻지 않음)
#   bash install.sh -y /NFS/경로/gosh 확인 질문도 없이 설치 (스크립트용)
#   bash install.sh --link 경로       설치 + /usr/local/bin/gosh 링크 (sudo 필요, 선택)
#
# Windows 에서 내려받아 옮긴 사본도 그대로 설치된다:
#   줄바꿈(CRLF)·실행 권한·심볼릭 링크가 망가져 있어도 설치하면서 바로잡는다.
#   (install.sh 자체가 CRLF 로 바뀌어 실행되지 않으면:  sed -i 's/\r$//' install.sh )
# NFS 에 설치할 때:
#   - root squash 때문에 sudo 로는 못 쓸 수 있다. 그 폴더 주인 계정으로 sudo 없이 실행한다.
#   - 다른 서버에서 gosh 를 쓰는 중에도 업그레이드할 수 있다 (실행 중인 파일은 지우지 않고 옆으로 옮김).
#   - 명령 기록은 서버마다 따로 남긴다 (여러 서버가 한 파일에 동시에 쓰지 않음).
# 다시 실행하면 업그레이드: 바뀐 파일 목록(이전 버전 → 새 버전)을 먼저 보여 주고, 확인하면 바뀐 파일만 바꾼다.
#   같은 파일은 건드리지 않고, 명령 기록·lk 목록(var/)과 고친 etc/help.txt, etc/dir.conf, etc/vimrc 는 그대로 둔다.
set -eu
here=$(cd "$(dirname "$0")" && pwd)

DEST=""
LINK=0
YES=0
for a in "$@"; do
  case "$a" in
    --link) LINK=1 ;;
    -y|--yes) YES=1 ;;
    -h|--help) sed -n '2,19p' "$0"; exit 0 ;;
    -*) echo "모르는 옵션: $a (도움말: bash install.sh -h)" >&2; exit 2 ;;
    *) DEST="$a" ;;
  esac
done

# 설치 원본: 저장소에서 실행하면 dist/gosh, 설치본 묶음(tar.gz)을 풀어 실행하면 이 폴더
if [ -f "$here/dist/gosh/bin/gosh" ]; then
  SRC="$here/dist/gosh"
elif [ -f "$here/bin/gosh" ]; then
  SRC="$here"
else
  echo "오류: gosh 실행 파일을 찾지 못했습니다 ($here/dist/gosh/bin/gosh). 저장소 최상위나 묶음을 푼 폴더에서 실행하십시오." >&2
  exit 2
fi

# mn "자주 검색됨" 기록 파일: mn(toolhub)·gosh(lk Esc 이동)가 etc/dir.conf 옆의 mn_stats.log 에 이동 한 줄씩 붙인다.
# 둘 다 파일을 만들지 않으므로 여기서 없을 때만 빈 파일(모든 사용자 쓰기 666)로 만든다. 있으면 내용·권한 그대로.
make_stats() {
  STATS="$DEST/etc/mn_stats.log"
  if [ -e "$STATS" ] || [ -L "$STATS" ] || [ ! -d "$DEST/etc" ]; then
    return 0
  fi
  if ( umask 000; : > "$STATS" ) 2>/dev/null && chmod 666 "$STATS" 2>/dev/null; then
    echo "생성: $STATS (mn 자주 검색됨 횟수 기록, 모든 사용자 쓰기 가능)"
  else
    rm -f "$STATS" 2>/dev/null
    echo "알림: $STATS 를 만들 수 없어 자주 검색됨 횟수 없이 동작합니다 (이동은 정상)" >&2
  fi
}

ask() { # ask "질문" → 답 (터미널에서 읽음)
  ans=""
  if [ -r /dev/tty ] && { : < /dev/tty; } 2>/dev/null; then
    printf '%s' "$1" > /dev/tty
    IFS= read -r ans < /dev/tty || ans=""
  fi
  printf '%s' "$ans" | tr -d '\r'
}
has_tty() { [ -r /dev/tty ] && { : < /dev/tty; } 2>/dev/null; }

# 경유 서버 줄: gosh 안에서 직접 닿지 않는 서버는 ssh·scp 가 이 서버를 거친다 (GOSH_SSH_JUMP, gosh 밖 csh 엔 환경변수 하나뿐).
# 실행한 계정의 ~/.cshrc(~/.tcshrc 가 있으면 tcsh 가 그것만 읽으므로 그쪽) 끝에 한 줄만 더한다. 기존 내용은 그대로, 먼저 백업.
# 이미 GOSH_SSH_JUMP 줄이 있으면(주석 포함) 묻지 않는다. 물을 수 없거나(-y·터미널 없음) 넣을 수 없으면 넣을 줄만 안내. 실패해도 설치는 계속.
RC_BAK="" # 이번 설치에서 만든 rc 백업
add_jump() {
  JLINE_HINT="setenv GOSH_SSH_JUMP 경유서버이름"
  if [ -z "${HOME:-}" ] || [ ! -d "$HOME" ]; then
    return 0
  fi
  rc="$HOME/.cshrc"
  if [ -e "$HOME/.tcshrc" ] || [ -L "$HOME/.tcshrc" ]; then
    rc="$HOME/.tcshrc"
  fi
  for f in "$HOME/.cshrc" "$HOME/.tcshrc"; do
    if [ -f "$f" ] && grep -q 'GOSH_SSH_JUMP' "$f" 2>/dev/null; then
      echo "경유 서버: $f 에 GOSH_SSH_JUMP 줄이 이미 있어 그대로 둡니다."
      return 0
    fi
  done
  if [ "$YES" = 1 ] || ! has_tty; then
    echo "경유 서버(선택): gosh 에서 직접 닿지 않는 서버를 경유로 접속하려면 $rc 끝에 한 줄:  $JLINE_HINT"
    return 0
  fi
  echo
  echo "경유 서버: gosh 안에서 직접 닿지 않는 서버는 ssh·scp 가 이 서버를 거쳐 접속합니다 (gosh 안에서 F3 으로 켜고 끄기)."
  echo "  이름을 적으면 $rc 끝에 한 줄을 더합니다 (기존 내용은 그대로, 백업을 남김). 쓰지 않거나 공용 계정이면 그냥 Enter."
  j=$(ask "  경유 서버 이름 (Enter=넣지 않음): ")
  j=$(printf '%s' "$j" | tr -d ' \t')
  case "$j" in
    ""|n|N|no|NO|-|아니오|아니요|건너뛰기)
      echo "  넣지 않았습니다. 나중에 쓰려면 $rc 끝에:  $JLINE_HINT"
      return 0 ;;
  esac
  bad_j=0
  case "$j" in off|OFF|0|none|false) bad_j=1 ;; esac
  if [ "$bad_j" = 1 ] || ! printf '%s' "$j" | grep -Eq '^[][A-Za-z0-9_.@:,-]+$' || [ "${j#-}" != "$j" ]; then
    echo "  알림: '$j' 는 서버 이름으로 쓸 수 없어 넣지 않았습니다. 직접 넣으려면 $rc 끝에:  $JLINE_HINT" >&2
    return 0
  fi
  append_rc "setenv GOSH_SSH_JUMP $j"
  return 0
}

# append_rc 줄 — $rc 끝에 한 줄을 더한다 (링크·읽기 전용은 안 고침, 먼저 백업). add_jump·add_pxe 가 함께 쓴다
append_rc() {
  line=$1
  if [ -L "$rc" ]; then
    echo "  알림: $rc 가 링크라 (다른 파일·다른 사람과 같이 쓸 수 있어) 고치지 않았습니다. 직접 넣으려면:  $line" >&2
    return 0
  fi
  if [ -e "$rc" ] && { [ ! -f "$rc" ] || [ ! -w "$rc" ]; }; then
    echo "  알림: $rc 에 쓸 수 없어 고치지 않았습니다. 직접 넣으려면:  $line" >&2
    return 0
  fi
  if [ -f "$rc" ]; then
    # 백업은 한 번 설치에 하나 (두 줄을 더해도 처음 내용이 남게). 같은 이름이 있으면 덮어쓰지 않는다
    if [ -z "$RC_BAK" ]; then
      bak="$rc.gosh-bak.$(date +%Y%m%d%H%M%S)"
      [ ! -e "$bak" ] || bak="$bak.$$"
      if ! cp -p "$rc" "$bak" 2>/dev/null; then
        rm -f "$bak" 2>/dev/null
        echo "  알림: 백업($bak)을 만들 수 없어 $rc 를 고치지 않았습니다. 직접 넣으려면:  $line" >&2
        return 0
      fi
      RC_BAK=$bak
    fi
    bak=$RC_BAK
    # 끝에 줄바꿈이 없으면 줄바꿈부터 (마지막 줄과 붙지 않게)
    if [ -s "$rc" ] && [ -n "$(tail -c 1 "$rc")" ]; then
      nl='\n'
    else
      nl=''
    fi
    if printf "$nl%s\n" "$line" >> "$rc" 2>/dev/null; then
      if [ "$bak" = - ]; then
        echo "  추가: $rc 끝에  $line"
      else
        echo "  추가: $rc 끝에  $line   (백업: $bak)"
        echo "  되돌리려면:  cp -p '$bak' '$rc'"
      fi
      echo "  지금 열린 창에는 새 창부터 적용됩니다 (바로 쓰려면 gosh 안에서  $line )."
    else
      echo "  알림: $rc 에 쓰지 못했습니다. 직접 넣으려면:  $line" >&2
    fi
  else
    if ( umask 022; printf '%s\n' "$line" > "$rc" ) 2>/dev/null; then
      RC_BAK=- # 방금 만든 파일이라 되돌릴 옛 내용이 없다
      echo "  추가: $rc 를 새로 만들어  $line"
    else
      echo "  알림: $rc 를 만들지 못했습니다. 직접 넣으려면:  $line" >&2
    fi
  fi
  return 0
}

# PXE 서버 줄: kspart 가 고르는 목록 (GOSH_PXE_SERVERS, 쉼표 구분). 묻는 규칙은 add_jump 와 같다.
add_pxe() {
  PLINE_HINT="setenv GOSH_PXE_SERVERS pxe01,pxe02"
  if [ -z "${HOME:-}" ] || [ ! -d "$HOME" ]; then
    return 0
  fi
  rc="$HOME/.cshrc"
  if [ -e "$HOME/.tcshrc" ] || [ -L "$HOME/.tcshrc" ]; then
    rc="$HOME/.tcshrc"
  fi
  for f in "$HOME/.cshrc" "$HOME/.tcshrc"; do
    if [ -f "$f" ] && grep -q 'GOSH_PXE_SERVERS' "$f" 2>/dev/null; then
      echo "PXE 서버: $f 에 GOSH_PXE_SERVERS 줄이 이미 있어 그대로 둡니다."
      return 0
    fi
  done
  if [ "$YES" = 1 ] || ! has_tty; then
    echo "PXE 서버(선택): kspart 에서 고를 PXE 서버를 적어 두려면 $rc 끝에 한 줄:  $PLINE_HINT"
    return 0
  fi
  echo
  echo "PXE 서버: kspart(PXE 설치 파티션 변경)에서 고를 서버 이름입니다. 여러 대는 쉼표로 구분합니다."
  echo "  이름을 적으면 $rc 끝에 한 줄을 더합니다 (기존 내용은 그대로, 백업을 남김). kspart 를 쓰지 않으면 그냥 Enter."
  j=$(ask "  PXE 서버 이름 (Enter=넣지 않음): ")
  j=$(printf '%s' "$j" | tr -d ' \t')
  case "$j" in
    ""|n|N|no|NO|-|아니오|아니요|건너뛰기)
      echo "  넣지 않았습니다. 나중에 쓰려면 $rc 끝에:  $PLINE_HINT"
      return 0 ;;
  esac
  # kspart 의 이름 규칙(internal/kspart hostNameRe)과 같게. 어긋난 값이 들어가면 kspart 가 시작하지 않는다
  h='[A-Za-z0-9._][A-Za-z0-9._-]*'
  if ! printf '%s' "$j" | grep -Eq "^$h(,$h)*\$"; then
    echo "  알림: '$j' 는 서버 이름으로 쓸 수 없어 넣지 않았습니다. 직접 넣으려면 $rc 끝에:  $PLINE_HINT" >&2
    return 0
  fi
  append_rc "setenv GOSH_PXE_SERVERS $j"
  return 0
}

if [ -z "$DEST" ]; then
  if ! has_tty; then
    echo "오류: 설치 경로를 적어 주십시오.  예) bash install.sh /NFS/경로/gosh" >&2
    exit 2
  fi
  echo "gosh 설치"
  echo "  설치할 폴더를 입력하세요. 여러 서버에서 같이 쓰려면 NFS 공유 경로를 적으세요."
  echo "  (없는 폴더면 새로 만듭니다. 예: /NFS/tools/gosh)"
  DEST=$(ask "설치 경로: ")
  [ -n "$DEST" ] || { echo "취소했습니다 (경로를 입력하지 않음)." >&2; exit 1; }
fi
case "$DEST" in
  "~"|"~/"*) DEST="$HOME${DEST#\~}" ;;
esac
case "$DEST" in
  /*) ;;
  *) DEST="$(pwd)/$DEST" ;;
esac
while [ "${DEST%/}" != "$DEST" ]; do DEST=${DEST%/}; done
[ -n "$DEST" ] || { echo "오류: / 에는 설치할 수 없습니다." >&2; exit 2; }

# 쓰기 확인 (NFS root squash 안내)
mkdir -p "$DEST" 2>/dev/null || true
probe="$DEST/.gosh_write_test.$$"
if ! ( : > "$probe" ) 2>/dev/null; then
  echo "오류: $DEST 에 쓸 수 없습니다." >&2
  if [ "$(id -u)" = 0 ]; then
    echo "  NFS 경로라면 root squash 때문에 root(sudo)는 쓸 수 없는 경우가 많습니다." >&2
    echo "  그 폴더 주인 계정으로 sudo 없이 다시 실행하십시오:  bash install.sh $DEST" >&2
  else
    echo "  폴더 권한을 확인하거나, 쓸 수 있는 경로를 적으십시오." >&2
  fi
  exit 1
fi
rm -f "$probe"
DEST=$(cd "$DEST" && pwd)
if [ "$(cd "$SRC" && pwd)" = "$DEST" ]; then
  echo "오류: 설치 원본과 같은 폴더에는 설치할 수 없습니다: $DEST" >&2
  exit 2
fi
fstype=$(stat -f -c %T "$DEST" 2>/dev/null || echo "?")
ver=$(tr -d '\r\n' < "$SRC/VERSION" 2>/dev/null || echo "?")

echo
echo "  설치 원본 : $SRC (gosh $ver)"
echo "  설치 경로 : $DEST  (파일시스템: $fstype)"
UPGRADE=0
if [ -f "$DEST/bin/gosh" ]; then
  UPGRADE=1
  oldver=$(tr -d '\r\n' < "$DEST/VERSION" 2>/dev/null || echo "?")
  echo "  이미 설치되어 있습니다 (gosh $oldver) → 바뀐 파일만 바꿉니다. 명령 기록·lk 목록·고친 설정은 그대로."
elif [ "$YES" = 0 ] && has_tty; then
  a=$(ask "설치할까요? [Y/n] ")
  case "$a" in ""|y|Y|yes|YES|예|네) ;; *) echo "취소했습니다."; exit 1 ;; esac
fi

# ---------------------------------------------------------------- 원본 점검 (Windows 경유로 망가졌는지)
BINS="gosh kspart gossh goscp toolhub cmdpick srv_handover rgrep"
bad=0
if [ -f "$SRC/SHA256SUMS" ] && command -v sha256sum >/dev/null 2>&1; then
  while read -r sum name; do
    name=$(printf '%s' "${name#\*}" | tr -d '\r')
    [ -n "$name" ] && [ -f "$SRC/$name" ] || continue
    got=$(sha256sum "$SRC/$name" | cut -d' ' -f1)
    if [ "$got" != "$sum" ]; then
      echo "오류: $name 의 내용이 빌드 때와 다릅니다 (전송 중 변형). 다시 받아 주십시오." >&2
      bad=1
    fi
  done < "$SRC/SHA256SUMS"
fi
for b in $BINS; do
  f="$SRC/bin/$b"
  [ -f "$f" ] || continue
  if [ "$(head -c 4 "$f" | od -An -c | tr -d ' \n')" != "177ELF" ]; then
    echo "오류: $f 가 리눅스 실행 파일이 아닙니다 (줄바꿈 변환 등으로 망가졌을 수 있음)." >&2
    bad=1
  fi
done
[ "$bad" = 0 ] || exit 1

# ---------------------------------------------------------------- 복사 (바뀐 파일만)
mkdir -p "$DEST/bin" "$DEST/etc" "$DEST/var"
stamp=$(date +%Y%m%d%H%M%S)
LINKS="hl ipinfo unzi mnc"

is_link_name() { case " $LINKS " in *" $1 "*) return 0 ;; esac; return 1; }

# 현장에서 고쳐 쓰는 설정 파일: 고친 적이 있으면 덮어쓰지 않고 새 기본본을 <이름>.new 로 옆에 둔다
KEEP_FILES="help.txt dir.conf vimrc"
# 예전 버전 기본본의 sha256 (이것과 같으면 고치지 않은 것 → 새 기본본으로 바꿈)
OLD_HELP_SUMS="a682df781657235e93057546809cec2b7750cd5c03724a458ca7bf7d393ab275 019f2989e2d1b59c970657cc7782524bdbd688593d854c370530134d55be6ba8 6853c6d11b0a4da0c637132eba703317154e278f73b60e768de5010eec57e05c 84d518b372eae7a5b65da3f6d09ca9e7f3a6f0950e3f0378b202a270927623ff 90767b80a660c6df28ce5e69d5cb34e8e0565abce5bdf44959233282babe30a0 4ee9061996d392b4e66c576222026d218b1618ffdd0849baf3268c3838851b92 3476d7712b7e6f5f7b7b8ad2c81e73ea59b1d45d949087bd6351184e461b2c32 9319c51803b9a096bfc4ac3005867ca4342f6c83f987bed1d9e4ecf894136dab e9efff28cb7d806986b1eeb052cb6d6ca18faeac92a68479018bdbfde1df84c4 62e26a3805cd730f266fe34424bbf4a2c5f1867c312c4b13f6d93d67e6c56db7 4c56a1812c1ae55b14a3c62b299e68432dec1e08bc948fc3b90675204aebbb18 28eeb13d5a207cbbdce5556bf3bfcda6c7f2efac0e158bb0dbb24ccd1d6ce1a3
064d7d53b8bf0e6fff02e546c25a853c7880d745c25d9203a82af7edaf919e4c
4a6d549ae133857334bc4aa0f618216673c3645824cf21f202246808711b480e
53a2d35a97475e2c8a484a8e5b8f6b87e1ee0b9513d76df5de88f468845e4be9
4591169e7d5cb48cfbc00faa6be8b3c490afdf64eb0a1003a6b0214c613da486
501baafb62e8575e61d6742baaa3607e4d2a1280ab20d4337b9e78beadbe1b4d
a985b25abaf4fa9cd06747168baf6d49c6f67ecd61ea36169f81af53a1acb088
f53259b66b0557c4f86ff3b3c64179f5e002b9d47c2401c0cbcc070198049ded
dda2aa1223926f106af76ad916953400b94a18b152db61dae88b423a49f688ff a218419d847d5e59dc851de1070f6dafbfb8dc10481625d7533714f55b8a3e1c fc1e09eea141ce411252aef871d5f57dda3f7b2920025577bc2bd7fa3e66941a ce6ead42a842a5d0bc6aa410f2a77a71fcd3b701fa550babfcf59cdf17afcf82 0e4ab40e730949c345030e6a8c6ca8e14bfb5d114e82a0a996976f958543171f ad6e959fcf6d218c8dfecc8f910b10422ef2391ab172985cb29dff43dca16f07 8d4daccde4185e79c845992ed0c6acc2f2e89b00f859581e3a458a9b2a532662 c7a8038b95961147b5a30b21f1d2e96ccacf069301af574506d34138ff5725ff ee34a479e797c2bf80247c998c3e8bf93c2f943ef57c623dcb5d34c1e2b60287 b02f8fb878ed65d631b1d984c72179361a1fad4f0117aa60ac84caedb15c1e62 bb8e671466ed2f2e53c52f7de055277914b2cf7f332f0dd92117547edfc3e1c2 390300dda79f989038c5b1791d97a58ef5305b9351ec4a24cbd8b8e1183c7a5f
556432da8e406d3a642fffe76f0af754b377adab1c87e6f3d00537bf7578772a
32582d09cc2500c87211ba6d89904584d120df4970db8b81f7e7db249fc9b752
c7c4c57f1a9b307576a6d71caed6ad1c392605c54b9b929fa1274156b8595dd9
4c19da4e161493ba0a643b2eac259e11732b4298361d4416092be62db4ddcd66 aca0d217ba21990ff5ea620873ff604f65ce1f47b30fe0e9856b6c2e6c15337a d85fd6fc5ec555781dfff3964b98dd3dc6c9a5ddbd0c2115c0320c3c1081b4aa 05da014359b3af748e06501e646072c9653b9a0e8a32c6d23eb387478d969e16 9799cfe41c658b02255a186ecb01c4cb3e58a40b038e13f6c8a88e37e39e55fb af7e1ef7661fecab8506a8871064f7734d379aa56de4879e3a0f5c77b3a1eda8 6beae7999195005a71d93fb759ef9799ba59c47d959e823bffead655b96b7e42 54d4dcf1c8bef9d596e2fdb6e694d0386f3eb0a679a1c152af4cb9847b7c3b0d fa9a5ed74223bc34f56511885ed375b93292490b5d13b92e106c67bb279e3575 b51f1193a12aa8dbedfe1465a221eebddd64a719f4662dd0333a13b58b5348a8"
OLD_VIMRC_SUMS="070a65cb160893a24da02d437be3d459bbb2077f922b826dbf4ecedbf78e6799 3520ba1d0a5cf31ba9db87681e032ed9f76dc9f942bce3a43fa552d9cd7f46b1 89a4e79820173b365cae8a847da0b882e48132da0b4f4a19e77f2aca45030120 8e440a2639d736125637ccb401e2b37a60d798695ffe5c6db686cb4314324b15 9dbec64ac452f892d48ebeeb7e2da5b83df7bb887865cf560e9212a687ea72c8 af7a043ed96fb1c6870f800db80786467f38266aeff334627eb9eb9d76f34051 b555097e7ccccbc36df62c66574f4324428087dc4c9ff7de2b055ab047065123 b67296e5785c423af33ceacb247ea7a4e5df5b14584f6b6e23b1e46032b954bb c2dfeec28df307da0be4a5ff46d578ee945c5cc9855d4e129be01d8aa5288c53 f53521ec8b5f788368fd152b6acf6e954857888d6f17c40e240b6e491bd00017 714820559ec20c83db099459bc878d96e39eece841b427936cb92732fda2b3c6 0581fa16e8ee19495a6c97f473779227855c7cdca9834a943541ef509c954cb9"

is_keep() { case " $KEEP_FILES " in *" $1 "*) return 0 ;; esac; return 1; }
old_sums_of() { case "$1" in help.txt) printf '%s\n' $OLD_HELP_SUMS ;; vimrc) printf '%s\n' $OLD_VIMRC_SUMS ;; esac; }
nocr_sum() { tr -d '\r' < "$1" | sha256sum | cut -c1-64; }

# 텍스트 파일의 CRLF → LF
fix_crlf() { if grep -q "$(printf '\r')" "$1" 2>/dev/null; then sed -i 's/\r$//' "$1"; fi; }

# 같은지 비교 (텍스트는 CRLF 를 뺀 내용으로)
same_file() { # same_file 원본 대상 text(0|1)
  [ -f "$2" ] && ! [ -L "$2" ] || return 1
  if [ "$3" = 1 ]; then [ "$(nocr_sum "$1")" = "$(nocr_sum "$2")" ]; else cmp -s "$1" "$2"; fi
}

# 설치 경로가 들어가는 파일(.cshrc, autostart.csh)은 미리 만들어 두고 다른 파일처럼 비교한다
GEN=$(mktemp -d "${TMPDIR:-/tmp}/gosh-install.XXXXXX")
trap 'rm -rf "$GEN"' EXIT
for g in .cshrc autostart.csh; do
  [ -f "$SRC/$g" ] || continue
  tr -d '\r' < "$SRC/$g" | sed "s|__GOSH_HOME__|$DEST|g" > "$GEN/$g"
done

# 설치할 파일 목록: "종류 원본 대상이름"  (종류: bin | text | keep)
plan_list() {
  for g in .cshrc autostart.csh; do
    [ -f "$GEN/$g" ] && echo "text $GEN/$g $g"
  done
  for f in "$SRC/bin"/*; do
    [ -e "$f" ] || [ -L "$f" ] || continue
    n=$(basename "$f")
    is_link_name "$n" && continue
    case "$n" in *.old.*|*.new.*) continue ;; esac
    if [ "$n" = mn ]; then echo "text $f bin/$n"; else echo "bin $f bin/$n"; fi
  done
  for f in "$SRC/etc"/*; do
    [ -f "$f" ] || continue
    n=$(basename "$f")
    if is_keep "$n"; then echo "keep $f etc/$n"; else echo "text $f etc/$n"; fi
  done
}

# 파일 하나의 상태: same | new | change | keep(고친 내용 보존) | refresh(고친 적 없는 예전 기본본 → 새 기본본)
file_state() { # file_state 종류 원본 대상
  kind=$1; src=$2; dst=$3
  [ -e "$dst" ] || { echo new; return; }
  t=1; [ "$kind" = bin ] && t=0
  if same_file "$src" "$dst" "$t"; then echo same; return; fi
  if [ "$kind" = keep ]; then
    if old_sums_of "$(basename "$dst")" | grep -qx "$(nocr_sum "$dst")"; then echo refresh; else echo keep; fi
    return
  fi
  echo change
}

# ---------------------------------------------------------------- 바뀌는 파일 미리 보기
changes=0; same=0; report=""
while read -r kind src rel; do
  st=$(file_state "$kind" "$src" "$DEST/$rel")
  case "$st" in
    same) same=$((same + 1)) ;;
    new) changes=$((changes + 1)); report="$report  새 파일   $rel\n" ;;
    change) changes=$((changes + 1)); report="$report  바뀜      $rel\n" ;;
    refresh) changes=$((changes + 1)); report="$report  바뀜      $rel  (고친 적 없는 예전 기본본 → 새 기본본)\n" ;;
    keep)
      if [ -f "$DEST/$rel.new" ] && same_file "$src" "$DEST/$rel.new" 1; then
        report="$report  유지      $rel  (고친 내용 보존, 새 기본본 $rel.new 는 이미 있음)\n"
      else
        changes=$((changes + 1)); report="$report  유지      $rel  (고친 내용 보존, 새 기본본은 $rel.new 로 옆에)\n"
      fi ;;
  esac
done <<PLAN
$(plan_list)
PLAN

# 서버에 따로 설치된 gossh·goscp: /usr/local/bin 이 PATH 에서 gosh 번들(<GOSH_HOME>/bin)보다 앞이라 그쪽이 실행된다.
# 이미 있고 번들과 내용이 다를 때만 어떤 파일인지 보여 주고 한 번 묻는다. 예면 백업(실행 권한 뺀 숨은 파일)을 남기고
# 권한·소유자를 그대로 둔 채 바꾼다(새 파일로 바꿔 넣어 실행 중이어도 됨). Enter 는 바꾸지 않고, 같은 두 파일은 다음에 묻지 않는다.
# 없는 파일은 만들지 않고, 링크는 고치지 않는다. -y·터미널 없음은 바꾸는 명령만 안내. 실패해도 설치는 계속.
SYSBIN_DIR=${GOSH_SYSBIN_DIR:-/usr/local/bin}
sysbin_hint() { # sysbin_hint 새파일 서버파일
  b="$(dirname "$2")/.$(basename "$2").gosh-bak"
  echo "    바꾸려면 root 로:  cp -p '$2' '$b' && chmod a-x '$b'"
  echo "                       cp -p '$2' '$2.gosh-new' && cat '$1' > '$2.gosh-new' && mv -f '$2.gosh-new' '$2'"
}
sysbin_info() { # sysbin_info 이름표 파일
  printf '    %s %s  (%s, %s 바이트)\n' "$1" "$2" "$(date -r "$2" '+%Y-%m-%d %H:%M' 2>/dev/null)" "$(wc -c < "$2" | tr -d ' ')"
}
update_sysbin() {
  shown=0
  skipf="$DEST/var/sysbin_skip"
  host=$(hostname 2>/dev/null || uname -n)
  for t in gossh goscp; do
    new="$DEST/bin/$t"; old="$SYSBIN_DIR/$t"
    [ -f "$new" ] || continue
    { [ -e "$old" ] || [ -L "$old" ]; } || continue
    if [ -L "$old" ]; then
      real=$(readlink -f "$old" 2>/dev/null || true)
      if [ -n "$real" ] && cmp -s "$real" "$new"; then continue; fi
      [ "$shown" = 1 ] || { echo; echo "서버에 따로 설치된 gossh·goscp ($SYSBIN_DIR 가 PATH 에서 gosh 번들보다 먼저 실행됩니다):"; shown=1; }
      echo "  $old 는 링크(→ ${real:-?})라 고치지 않았습니다. 번들 판: $new"
      continue
    fi
    [ -f "$old" ] || continue
    cmp -s "$old" "$new" && continue
    osum=$(sha256sum < "$old" | cut -c1-64); nsum=$(sha256sum < "$new" | cut -c1-64)
    [ "$shown" = 1 ] || { echo; echo "서버에 따로 설치된 gossh·goscp ($SYSBIN_DIR 가 PATH 에서 gosh 번들보다 먼저 실행됩니다):"; shown=1; }
    if [ -f "$skipf" ] && grep -qxF "$host $old $osum $nsum" "$skipf" 2>/dev/null; then
      echo "  $old: 번들 판과 다르지만 지난번에 바꾸지 않기로 해 그대로 둡니다."
      sysbin_hint "$new" "$old"
      continue
    fi
    echo "  $t 이 번들 판과 다릅니다:"
    sysbin_info "지금:" "$old"
    bsrc="$new"; [ -f "$SRC/bin/$t" ] && bsrc="$SRC/bin/$t"   # 설치본 날짜는 설치한 때라, 받은 꾸러미의 날짜를 보인다
    sysbin_info "번들:" "$bsrc"
    if [ "$old" -nt "$bsrc" ]; then
      echo "    (지금 파일이 번들보다 나중 날짜입니다. 더 새 판일 수 있으니 확인하고 고르십시오.)"
    fi
    if [ "$YES" = 1 ] || ! has_tty; then
      echo "    이번 설치에서는 바꾸지 않았습니다."
      sysbin_hint "$new" "$old"
      continue
    fi
    a=$(ask "    $old 를 번들 판으로 바꿀까요? (예전 파일은 백업) [y/N] ")
    case "$a" in
      y|Y|yes|YES|예|네) ;;
      *)
        echo "    바꾸지 않았습니다. 다음 설치에서는 이 두 파일로 다시 묻지 않습니다."
        sysbin_hint "$new" "$old"
        if [ -d "$DEST/var" ] && { [ ! -e "$skipf" ] || [ -w "$skipf" ]; }; then
          printf '%s %s %s %s\n' "$host" "$old" "$osum" "$nsum" >> "$skipf" 2>/dev/null || true
        fi
        continue ;;
    esac
    if [ ! -w "$SYSBIN_DIR" ]; then
      echo "    $SYSBIN_DIR 에 쓸 권한이 없어 바꾸지 못했습니다."
      sysbin_hint "$new" "$old"
      continue
    fi
    bak="$SYSBIN_DIR/.$t.gosh-bak.$(date +%Y%m%d%H%M%S)"
    tmp="$SYSBIN_DIR/.$t.gosh-new.$$"
    if ! cp -p "$old" "$bak" 2>/dev/null || ! chmod a-x "$bak" 2>/dev/null; then
      rm -f "$bak" 2>/dev/null || true
      echo "    백업을 만들 수 없어 바꾸지 않았습니다."
      sysbin_hint "$new" "$old"
      continue
    fi
    omode=$(stat -c %a "$old" 2>/dev/null || echo 755)
    if cp "$new" "$tmp" 2>/dev/null && chmod --reference="$old" "$tmp" 2>/dev/null \
       && { [ "$(stat -c %u:%g "$old")" = "$(stat -c %u:%g "$tmp")" ] || chown --reference="$old" "$tmp" 2>/dev/null; } \
       && mv -f "$tmp" "$old" 2>/dev/null && cmp -s "$old" "$new"; then
      echo "    바꿨습니다: $old  (백업: $bak, 실행 권한 뺌)"
      echo "    되돌리려면:  mv -f '$bak' '$old' && chmod $omode '$old'"
    else
      rm -f "$tmp" 2>/dev/null || true
      if cmp -s "$old" "$bak"; then rm -f "$bak" 2>/dev/null || true; fi
      echo "    바꾸지 못했습니다 (권한·소유자를 그대로 둘 수 없거나 쓰기 실패). $old 는 그대로입니다."
      sysbin_hint "$new" "$old"
    fi
  done
  return 0
}

if [ "$UPGRADE" = 1 ]; then
  echo
  echo "  gosh $oldver → $ver 에서 바뀌는 파일:"
  if [ "$changes" = 0 ]; then
    echo "  (없음 — 모든 파일이 같습니다)"
  else
    printf "$report"
  fi
  echo "  같은 파일 ${same}개는 건드리지 않습니다. var/(명령 기록·lk 목록)는 그대로입니다."
  if [ "$changes" = 0 ] && [ "$oldver" = "$ver" ]; then
    echo "바꿀 것이 없어 끝냅니다."
    make_stats
    add_jump || true
    add_pxe || true
    update_sysbin || true
    exit 0
  fi
  if [ "$YES" = 0 ] && has_tty; then
    a=$(ask "이대로 적용할까요? [Y/n] ")
    case "$a" in ""|y|Y|yes|YES|예|네) ;; *) echo "취소했습니다 (아무것도 바꾸지 않음)."; exit 1 ;; esac
  fi
fi

# 다른 서버에서 실행 중일 수 있는 실행 파일은 지우지 않고 옆으로 옮긴 뒤 새 파일을 넣는다
# (NFS 에서는 지워진 실행 파일을 다른 서버가 계속 읽다가 멈출 수 있음)
put() { # put 원본 대상 모드 text(0|1)
  if same_file "$1" "$2" "$4"; then chmod "$3" "$2" 2>/dev/null || true; return 0; fi
  tmp="$2.new.$$"
  cp "$1" "$tmp"
  [ "$4" = 1 ] && fix_crlf "$tmp"
  chmod "$3" "$tmp"
  if [ -e "$2" ] && ! [ -L "$2" ]; then
    if [ "$3" = 755 ]; then mv -f "$2" "$(dirname "$2")/.$(basename "$2").old.$stamp"; fi
  else
    rm -f "$2"
  fi
  mv -f "$tmp" "$2"
}

while read -r kind src rel; do
  dst="$DEST/$rel"
  case "$kind" in
    bin) put "$src" "$dst" 755 0 ;;
    text)
      mode=644; [ "${rel%%/*}" = bin ] && mode=755
      put "$src" "$dst" "$mode" 1 ;;
    keep)
      st=$(file_state "$kind" "$src" "$dst")
      case "$st" in
        same) chmod 644 "$dst" 2>/dev/null || true ;;
        new|refresh)
          put "$src" "$dst" 644 1
          [ "$st" = refresh ] && echo "갱신: $dst (고친 적 없는 예전 기본본 → 새 기본본)" ;;
        keep)
          if ! { [ -f "$dst.new" ] && same_file "$src" "$dst.new" 1; }; then
            cp "$src" "$dst.new"; fix_crlf "$dst.new"; chmod 644 "$dst.new"
          fi
          echo "유지: $dst (고친 내용 보존, 새 기본본은 $(basename "$dst").new)" ;;
      esac ;;
  esac
done <<PLAN
$(plan_list)
PLAN

# 링크: Windows 를 거치면 링크가 글자 파일로 바뀌므로 항상 새로 만든다
mklink() { # mklink 대상이름 링크이름  (이미 맞게 있으면 건드리지 않음)
  if [ -L "$DEST/bin/$2" ] && [ "$(readlink "$DEST/bin/$2")" = "$1" ]; then return 0; fi
  rm -f "$DEST/bin/$2"
  if ! ln -s "$1" "$DEST/bin/$2" 2>/dev/null; then
    # 링크를 못 만드는 파일시스템이면 작은 실행 스크립트로 대신한다
    if [ "$2" = mnc ]; then
      printf '#!/bin/sh\nMN_MODE=list exec "$(dirname "$0")/mn" "$@"\n' > "$DEST/bin/$2"
    else
      printf '#!/bin/sh\nexec "$(dirname "$0")/gosh" %s "$@"\n' "$2" > "$DEST/bin/$2"
    fi
    chmod 755 "$DEST/bin/$2"
  fi
}
for n in hl ipinfo unzi; do mklink gosh "$n"; done
mklink mn mnc
# grep·egrep 이름의 rgrep 링크. PATH 에는 넣지 않고 자동으로 뜬 gosh 의 alias 만 쓴다 (etc/gosh.csh)
if [ -x "$DEST/bin/rgrep" ]; then
  mkdir -p "$DEST/lnk"
  for n in grep egrep; do
    if [ -L "$DEST/lnk/$n" ] && [ "$(readlink "$DEST/lnk/$n")" = "../bin/rgrep" ]; then continue; fi
    rm -f "$DEST/lnk/$n"
    ln -s ../bin/rgrep "$DEST/lnk/$n" 2>/dev/null || echo "알림: 링크를 만들 수 없어 grep·egrep 자동 전환 없이 설치합니다 ($DEST/lnk/$n)" >&2
  done
fi

# gosh -doctor 가 설치 때와 같은지 비교하는 기준
if [ -f "$SRC/SHA256SUMS" ]; then
  tr -d '\r' < "$SRC/SHA256SUMS" > "$DEST/SHA256SUMS.new.$$"; chmod 644 "$DEST/SHA256SUMS.new.$$"
  if cmp -s "$DEST/SHA256SUMS.new.$$" "$DEST/SHA256SUMS" 2>/dev/null; then rm -f "$DEST/SHA256SUMS.new.$$"; else mv -f "$DEST/SHA256SUMS.new.$$" "$DEST/SHA256SUMS"; fi
fi

if [ -f "$SRC/VERSION" ]; then
  tr -d '\r' < "$SRC/VERSION" > "$DEST/VERSION.new.$$"; chmod 644 "$DEST/VERSION.new.$$"
  if cmp -s "$DEST/VERSION.new.$$" "$DEST/VERSION" 2>/dev/null; then rm -f "$DEST/VERSION.new.$$"; else mv -f "$DEST/VERSION.new.$$" "$DEST/VERSION"; fi
fi

# 다른 사용자·다른 서버도 읽고 실행할 수 있게 (기록 폴더는 주인만)
chmod 755 "$DEST" "$DEST/bin" "$DEST/etc" 2>/dev/null || true
chmod 700 "$DEST/var" 2>/dev/null || true
# 실행 중 파일 자리: <설치>/run/<서버이름> (1777). 링크는 건드리지 않는다
for d in "$DEST/run" "$DEST/run/$(uname -n)"; do
  [ -L "$d" ] && break
  mkdir -p "$d" 2>/dev/null && chmod 1777 "$d" 2>/dev/null || true
done

make_stats

# 예전 실행 파일 정리: 7일 넘은 것만 (그 사이 다른 서버의 gosh 는 다시 시작했을 것)
find "$DEST/bin" -maxdepth 1 -name '.*.old.*' -mtime +7 -exec rm -f {} + 2>/dev/null || true

if [ "$LINK" = 1 ]; then
  if [ -w /usr/local/bin ]; then
    ln -sfn "$DEST/bin/gosh" /usr/local/bin/gosh
    echo "링크: /usr/local/bin/gosh -> $DEST/bin/gosh"
  else
    echo "참고: /usr/local/bin 에 쓸 권한이 없어 링크를 만들지 않았습니다 (sudo 필요)" >&2
  fi
fi

# 설치 확인
if ! "$DEST/bin/gosh" -version >/dev/null 2>&1; then
  echo "오류: 설치한 gosh 가 실행되지 않습니다: $DEST/bin/gosh" >&2
  exit 1
fi

add_jump || true
add_pxe || true
update_sysbin || true

echo
echo "설치 완료: $DEST  ($("$DEST/bin/gosh" -version | head -n 1))"
if [ ! -f "$DEST/etc/dir.conf" ] && [ ! -f /etc/dir/dir.conf ]; then
  echo "  참고: mn·mnc 경로 목록이 비어 있습니다. 쓰려면:  cp $DEST/etc/dir.conf.sample $DEST/etc/dir.conf  후 고치기"
fi
echo
echo '다음으로 진행하십시오 (각 서버, 각 사용자):'
echo "  1) csh 에서:  source $DEST/.cshrc   그다음  gosh"
echo "     (매번 쓰려면 본인 ~/.cshrc 끝에 직접 한 줄 추가 — 공용 계정이면 넣지 마십시오)"
echo "  2) 점검:      $DEST/bin/gosh -doctor"
echo "  3) 나가기:    gosh 안에서 exit"
echo
echo '(선택) 다른 서버로 gosh 이어 가기 — gosh 안에서 ssh 로 들어가는 서버(공용 서버 등, 그 서버엔 설정 없음):'
echo "  a) 호스트 지정:  cp $DEST/etc/autostart.conf.sample $DEST/etc/autostart.conf  후 패턴(예 pub*) 고치기"
echo "  b) gosh 안에서 평소처럼  ssh 호스트"
echo "  (우리 서버에 처음 로그인할 때도 띄우려면 그 서버 ~/.login 끝에 한 줄:"
echo "     if ( { /usr/bin/timeout 5 /usr/bin/test -r $DEST/autostart.csh } ) source $DEST/autostart.csh )"
