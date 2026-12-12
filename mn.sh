#!/bin/bash
# toolhub 래퍼 - mn(TUI) / mnc(목록) 공용. toolhub_os8 바이너리를 시작한다.
# 사용법: bash mn.sh <tui|list> [사용자 인자...]
#   csh 에서도 `bash /usr/local/lib/toolhub/mn.sh tui ...` 로 호출된다 (profile.d/mn.csh).
#
# 설정 파일(dir.conf) 경로:  MN_CONF_FILE(아래, 비어 있으면) -> $MN_CONF -> /etc/dir/dir.conf
# recommend.conf 는 dir.conf 와 같은 폴더에서 찾는다.
MN_CONF_FILE=""       # 비어 있으면 ${MN_CONF:-/etc/dir/dir.conf} 를 쓴다. 고정하려면 경로를 적는다.

# ---- 이 스크립트가 있는 폴더 (심볼릭 링크는 실제 위치로 따라간다) ----
SRC="${BASH_SOURCE[0]}"
if REAL=$(readlink -f -- "$SRC" 2>/dev/null) && [ -n "$REAL" ]; then
    SRC="$REAL"
fi
HERE="$(cd "$(dirname -- "$SRC")" && pwd)"
BIN="$HERE/toolhub_os8"

MODE="${1:-}"
case "$MODE" in
    tui|list) shift ;;
    *)
        echo "사용법: bash mn.sh <tui|list> [인자...]   (보통은 mn / mnc 명령으로 실행)" >&2
        exit 2
        ;;
esac

if [ ! -x "$BIN" ]; then
    echo "오류: toolhub_os8 실행 파일을 찾을 수 없습니다: $BIN" >&2
    echo "      install.sh 로 다시 설치하거나, mn.sh 와 같은 폴더에 toolhub_os8 을 두세요." >&2
    exit 2
fi

# ---- 설정 파일 경로 ----
CONF="$MN_CONF_FILE"
[ -z "$CONF" ] && CONF="${MN_CONF:-}"
[ -z "$CONF" ] && CONF="/etc/dir/dir.conf"
REC="$(dirname -- "$CONF")/recommend.conf"

# ---- 이동 파일: 실행할 때마다 먼저 비운다 (이전 cd 가 다시 실행되는 것을 막음) ----
if [ -z "${HOME:-}" ]; then
    echo "오류: HOME 환경변수가 비어 있습니다." >&2
    exit 2
fi
CDF="$HOME/.mn_cd"
( umask 077; : > "$CDF" ) 2>/dev/null

"$BIN" --conf "$CONF" --rec "$REC" --cd-file "$CDF" --mode "$MODE" "$@"
exit $?
