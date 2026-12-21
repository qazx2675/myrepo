#!/bin/bash
# cmdpick 실행 래퍼: 이 스크립트의 실제 위치 옆에 있는 cmdpick_os8 을 실행합니다.
# 심볼릭 링크(/usr/local/bin/cmdpick)로 불러도 됩니다.

# readlink is looked up in the standard directories too, because a caller can have a short PATH.
SELF="$(PATH="$PATH:/usr/bin:/bin" readlink -f "${BASH_SOURCE[0]}" 2>/dev/null)"
[ -n "$SELF" ] || SELF="${BASH_SOURCE[0]}"
case "$SELF" in */*) DIR="${SELF%/*}" ;; *) DIR="." ;; esac
[ -n "$DIR" ] || DIR="/"
BIN="$DIR/cmdpick_os8"

if [ ! -f "$BIN" ] || [ ! -x "$BIN" ]; then
    echo "오류: cmdpick 실행 파일을 찾을 수 없습니다: $BIN" >&2
    echo "      install.sh 로 다시 설치하거나, 이 스크립트와 같은 폴더에 cmdpick_os8 을 두십시오." >&2
    exit 1
fi

exec "$BIN" "$@"
