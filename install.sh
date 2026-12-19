#!/bin/bash
# cmdpick 설치 / 제거 스크립트
# 사용법: ./install.sh [--uninstall]      (기본 위치에 설치하려면 root 로 실행)
#
# 설치 위치 (PREFIX 기본값 /usr/local):
#   $PREFIX/lib/cmdpick/cmdpick.sh            bash 래퍼
#   $PREFIX/lib/cmdpick/cmdpick_os8           실행 파일
#   $PREFIX/lib/cmdpick/cmdpick_history.tsv   공용 기록 파일 (없을 때만 만들고 모든 사용자가 쓸 수 있게 0666)
#   $PREFIX/bin/cmdpick                       래퍼를 가리키는 링크
# 같은 이름의 파일이 이미 있으면 $PREFIX/lib/cmdpick/backup/<날짜-시각>/ 으로 복사해 둔 뒤 바꿉니다.
# 다른 도구(toolhub, gossh 등)의 파일은 만들거나 바꾸지 않습니다. 셸 설정 파일도 건드리지 않습니다.
# --uninstall: 설치한 파일만 지웁니다. 기록 파일과 백업은 그대로 둡니다.
#
# 시험용: PREFIX=/임시/폴더 ./install.sh  (이 경우 root 가 아니어도 됩니다)
# 종료 코드: 0 성공, 1 실패(아무것도 반쯤 설치하지 않음), 2 잘못된 옵션

set -u

SCRIPT_DIR="$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" && pwd)"
SELF="$SCRIPT_DIR/$(basename "${BASH_SOURCE[0]}")"
PREFIX_GIVEN=0
[ -n "${PREFIX:-}" ] && PREFIX_GIVEN=1
PREFIX="${PREFIX:-/usr/local}"
PREFIX="${PREFIX%/}"
[ -n "$PREFIX" ] || PREFIX="/"

usage() {
    echo "사용법: $0 [--uninstall]" >&2
    echo "  (옵션 없음)   cmdpick 을 설치합니다 (기본 $PREFIX 아래, root 필요)" >&2
    echo "  --uninstall   설치한 파일을 지웁니다. 기록 파일은 남깁니다" >&2
    echo "  환경 변수 PREFIX 로 설치 위치를 바꿀 수 있습니다. 예: PREFIX=/tmp/x $0" >&2
}

MODE=install
case "$#:${1:-}" in
    0:)            ;;
    1:--uninstall) MODE=uninstall ;;
    1:-h|1:--help) usage; exit 0 ;;
    *)             usage; exit 2 ;;
esac

case "$PREFIX" in
    /*) ;;
    *) echo "오류: PREFIX 는 / 로 시작하는 전체 경로여야 합니다: $PREFIX" >&2; exit 1 ;;
esac
case "$PREFIX" in
    *[\"\$\`\\]*|*$'\n'*)
        echo "오류: PREFIX 에 큰따옴표, 달러, 백틱, 역슬래시, 줄바꿈을 쓸 수 없습니다." >&2
        exit 1 ;;
esac

LIB_DIR="$PREFIX/lib/cmdpick"
BIN_DIR="$PREFIX/bin"
LINK="$BIN_DIR/cmdpick"
WRAP="$LIB_DIR/cmdpick.sh"
BINARY="$LIB_DIR/cmdpick_os8"
HIST="$LIB_DIR/cmdpick_history.tsv"
BACKUP_ROOT="$LIB_DIR/backup"

q() { printf '%q' "$1"; }   # shell-quoted path for the commands that the report prints

# ---- 보고: 어떤 경로로 끝나든 마지막에 한 번 출력한다 ----
CHANGED=()      # 바뀐 것
KEPT=()         # 건드리지 않고 둔 것
RESTORE=()      # 되돌리는 명령
STAGED=()       # 임시 파일 (끝에 지운다)
BACKUP_DIR=""
REPORT=0
OK=0

report() {
    local f
    for f in "${STAGED[@]+"${STAGED[@]}"}"; do rm -f -- "$f" 2>/dev/null; done
    [ "$REPORT" -eq 1 ] || return 0
    echo
    if [ "$MODE" = install ]; then
        if [ "$OK" -eq 1 ]; then echo "== 설치 결과 =="; else echo "== 설치를 끝내지 못했습니다. 지금까지 바뀐 것 =="; fi
    else
        if [ "$OK" -eq 1 ]; then echo "== 제거 결과 =="; else echo "== 제거를 끝내지 못했습니다. 지금까지 바뀐 것 =="; fi
    fi
    if [ "${#CHANGED[@]}" -eq 0 ]; then
        echo "바뀐 것: 없음"
    else
        echo "바뀐 것:"
        for f in "${CHANGED[@]}"; do echo "  - $f"; done
    fi
    if [ "${#KEPT[@]}" -gt 0 ]; then
        echo "그대로 둔 것:"
        for f in "${KEPT[@]}"; do echo "  - $f"; done
    fi
    if [ "$MODE" = install ]; then
        if [ -n "$BACKUP_DIR" ]; then
            echo "백업 위치: $BACKUP_DIR"
        else
            echo "백업 위치: 없음 (바꾼 기존 파일이 없습니다)"
        fi
    fi
    local pfx=""
    [ "$PREFIX_GIVEN" -eq 1 ] && pfx="PREFIX=$(q "$PREFIX") "
    if [ "$MODE" = install ]; then
        if [ "${#RESTORE[@]}" -gt 0 ]; then
            echo "예전 파일로 되돌리는 명령 (제거 뒤에 실행):"
            for f in "${RESTORE[@]}"; do echo "  $f"; done
        fi
        echo "제거하는 명령 (기록 파일은 남습니다):"
        echo "  ${pfx}bash $(q "$SELF") --uninstall"
    else
        echo "다시 설치하는 명령:"
        echo "  ${pfx}bash $(q "$SELF")"
    fi
    echo "공용 기록 파일 (제거해도 지우지 않습니다): $HIST"
    return 0
}
trap report EXIT
REPORT=1   # the report prints at the end, also after an error

fail() { echo "오류: $*" >&2; exit 1; }

# 가장 가까운 기존 상위 폴더에 쓸 수 있는지 본다 (새 폴더를 만들 수 있는지)
can_write() {
    local d="$1"
    while [ ! -e "$d" ] && [ "$d" != "/" ]; do d="$(dirname "$d")"; done
    [ -d "$d" ] && [ -w "$d" ] && [ -x "$d" ]
}

need_write() {   # $1 = 폴더
    if ! can_write "$1"; then
        echo "오류: $1 에 쓸 권한이 없습니다. 아무것도 바꾸지 않았습니다." >&2
        if [ "$PREFIX_GIVEN" -eq 0 ]; then
            echo "      root 로 실행하십시오 (sudo bash $(q "$SELF"))." >&2
            echo "      또는 쓸 수 있는 곳에 설치하십시오. 예: PREFIX=\$HOME/cmdpick bash $(q "$SELF")" >&2
        else
            echo "      PREFIX=$PREFIX 를 쓸 수 있는 사용자로 실행하거나 다른 PREFIX 를 지정하십시오." >&2
        fi
        exit 1
    fi
}

# =====================================================================
if [ "$MODE" = uninstall ]; then
    echo "== cmdpick 제거 =="
    [ -d "$LIB_DIR" ] && need_write "$LIB_DIR"
    [ -d "$BIN_DIR" ] && need_write "$BIN_DIR"

    if [ -L "$LINK" ] && [ "$(readlink -f "$LINK")" = "$(readlink -f "$WRAP" 2>/dev/null || echo "$WRAP")" ]; then
        rm -f -- "$LINK" || fail "링크를 지우지 못했습니다: $LINK"
        CHANGED+=("제거: $LINK")
    elif [ -e "$LINK" ] || [ -L "$LINK" ]; then
        KEPT+=("$LINK (cmdpick 이 만든 링크가 아니라서 건드리지 않음)")
    else
        KEPT+=("$LINK (없음)")
    fi
    for f in "$WRAP" "$BINARY"; do
        if [ -e "$f" ] || [ -L "$f" ]; then
            rm -f -- "$f" || fail "지우지 못했습니다: $f"
            CHANGED+=("제거: $f")
        else
            KEPT+=("$f (없음)")
        fi
    done
    if [ -e "$HIST" ]; then
        n="$(grep -c '' "$HIST" 2>/dev/null)"; n="${n:-0}"
        KEPT+=("$HIST (기록 ${n}줄, 지우지 않음)")
    fi
    if [ -d "$BACKUP_ROOT" ]; then
        for d in "$BACKUP_ROOT"/*/; do
            [ -d "$d" ] && KEPT+=("백업 ${d%/} (지우지 않음)")
        done
    fi
    rmdir "$LIB_DIR" 2>/dev/null && CHANGED+=("빈 폴더 제거: $LIB_DIR")
    OK=1
    exit 0
fi

# =====================================================================
# 설치
[ -f "$SCRIPT_DIR/cmdpick.sh" ]   || fail "설치 파일이 없습니다: $SCRIPT_DIR/cmdpick.sh"
[ -f "$SCRIPT_DIR/cmdpick_os8" ]  || fail "설치 파일이 없습니다: $SCRIPT_DIR/cmdpick_os8 (build.sh 로 만들거나 저장소의 파일을 사용하십시오)"
if [ "$(readlink -f "$SCRIPT_DIR")" = "$(readlink -f "$LIB_DIR" 2>/dev/null || echo "$LIB_DIR")" ]; then
    fail "설치 폴더($LIB_DIR)가 이 파일이 있는 폴더와 같습니다. 다른 곳에서 실행하십시오."
fi
[ -d "$HIST" ] && fail "기록 파일 위치가 폴더입니다: $HIST"
[ -e "$LINK" ] && [ ! -L "$LINK" ] && [ -d "$LINK" ] && fail "링크 위치가 폴더입니다: $LINK"

# 아무것도 바꾸기 전에 권한을 모두 확인한다
need_write "$LIB_DIR"
need_write "$BIN_DIR"

echo "== cmdpick 설치 (PREFIX=$PREFIX) =="

LIB_NEW=0
if [ ! -d "$LIB_DIR" ]; then LIB_NEW=1; fi
mkdir -p "$LIB_DIR" "$BIN_DIR" || fail "폴더를 만들지 못했습니다"
[ "$LIB_NEW" -eq 1 ] && { chmod 755 "$LIB_DIR" 2>/dev/null; CHANGED+=("폴더 생성: $LIB_DIR"); }

# 1) 새 파일을 임시 이름으로 먼저 놓는다 (여기서 실패하면 기존 설치는 그대로)
TMP_W="$LIB_DIR/.cmdpick.sh.new.$$"
TMP_B="$LIB_DIR/.cmdpick_os8.new.$$"
TMP_L="$BIN_DIR/.cmdpick.link.new.$$"
STAGED=("$TMP_W" "$TMP_B" "$TMP_L")
install -m 755 "$SCRIPT_DIR/cmdpick.sh" "$TMP_W"  || fail "복사하지 못했습니다: cmdpick.sh"
install -m 755 "$SCRIPT_DIR/cmdpick_os8" "$TMP_B" || fail "복사하지 못했습니다: cmdpick_os8"
ln -s "$WRAP" "$TMP_L"                              || fail "링크를 만들지 못했습니다: $LINK"

# 2) 바꿀 기존 파일을 백업한다
TS="$(date +%Y%m%d-%H%M%S)"
backup() {   # $1 = 기존 파일, $2 = 백업 안의 이름
    [ -e "$1" ] || [ -L "$1" ] || return 0
    if [ -z "$BACKUP_DIR" ]; then
        local d="$BACKUP_ROOT/$TS" i=1
        mkdir -p "$BACKUP_ROOT" || fail "백업 폴더를 만들지 못했습니다: $BACKUP_ROOT"
        while ! mkdir "$d" 2>/dev/null; do i=$((i + 1)); d="$BACKUP_ROOT/$TS-$i"; [ "$i" -gt 99 ] && fail "백업 폴더를 만들지 못했습니다"; done
        BACKUP_DIR="$d"
    fi
    cp -a -- "$1" "$BACKUP_DIR/$2" || fail "백업하지 못했습니다: $1"
    CHANGED+=("백업: $1 -> $BACKUP_DIR/$2")
    RESTORE+=("cp -a --remove-destination -- $(q "$BACKUP_DIR/$2") $(q "$1")")
}
backup "$WRAP"   cmdpick.sh
backup "$BINARY" cmdpick_os8
backup "$LINK"   bin-cmdpick

# 3) 제자리로 옮긴다
mv -f -- "$TMP_W" "$WRAP"     || fail "설치하지 못했습니다: $WRAP"
CHANGED+=("설치: $WRAP")
mv -f -- "$TMP_B" "$BINARY"   || fail "설치하지 못했습니다: $BINARY"
CHANGED+=("설치: $BINARY")
mv -T -f -- "$TMP_L" "$LINK"  || fail "링크를 놓지 못했습니다: $LINK"
CHANGED+=("링크: $LINK -> $WRAP")
STAGED=()

# 4) 공용 기록 파일: 없을 때만 만든다. 있으면 내용은 건드리지 않는다
if [ -e "$HIST" ]; then
    n="$(grep -c '' "$HIST" 2>/dev/null)"; n="${n:-0}"
    KEPT+=("$HIST (이미 있음, 기록 ${n}줄, 내용 그대로)")
    perm="$(stat -c %a "$HIST" 2>/dev/null || echo 0)"
    if [ ! -w "$HIST" ] || [ $((8#$perm & 2)) -eq 0 ]; then
        echo "알림: 기록 파일의 권한이 0666 이 아닙니다. 다른 사용자가 저장하지 못할 수 있습니다. 필요하면: chmod 666 $(q "$HIST")" >&2
    fi
else
    ( umask 000; set -C; : > "$HIST" ) 2>/dev/null || fail "기록 파일을 만들지 못했습니다: $HIST"
    chmod 666 "$HIST" 2>/dev/null
    CHANGED+=("생성: $HIST (비어 있음, 모든 사용자가 쓸 수 있음 0666)")
fi

OK=1
exit 0
