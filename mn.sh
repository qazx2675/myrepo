#!/bin/bash
# toolhub 래퍼 - mn(TUI) / mnc(목록) 공용. toolhub_os8 바이너리를 시작한다.
# 사용법: bash mn.sh <tui|list> [사용자 인자...]
#   csh 에서도 `bash /usr/local/lib/toolhub/mn.sh tui ...` 로 호출된다 (profile.d/mn.csh).
#
# 설정 파일(dir.conf) 경로:  MN_CONF_FILE(아래) -> $MN_CONF -> 이 폴더의 dir.conf -> /etc/dir/dir.conf
#   (이 폴더 = toolhub_os8 이 있는 폴더. NFS 공유 폴더에 두면 그 폴더의 dir.conf 를 먼저 쓴다)
# 어디에도 없으면 빈 목록과 안내로 열린다(추천 작업은 바이너리에 내장).
# recommend.conf 는 dir.conf 와 같은 폴더에서 찾는다.
MN_CONF_FILE=""       # 비어 있으면 위 순서로 찾는다. 고정하려면 경로를 적는다.
#
# 검색창 한/영 전환 키:  HANGUL_KEY(아래, 비어 있으면) -> $MN_HANGUL_KEY -> f2
# 허용: f2~f9, ctrl-space, ctrl-영문자(c h i j m 제외). Shift+Space 는 터미널이 Space 와 구분해 보내지 않아 쓸 수 없다.
# 사용자별 변경: csh 는 `setenv MN_HANGUL_KEY f3`, bash 는 `export MN_HANGUL_KEY=f3`
HANGUL_KEY=""         # 비어 있으면 ${MN_HANGUL_KEY:-f2} 를 쓴다. 모든 사용자를 고정하려면 값을 적는다.
#
# 사용 횟수 기록 파일:  STATS_FILE(아래, 비어 있으면) -> $MN_STATS -> <dir.conf 폴더>/mn_stats.log
# 파일은 install.sh 가 만들고(쓸 수 있을 때), 모든 사용자가 쓸 수 있어야 기록된다.
# 없거나 쓸 수 없으면(NFS 권한 등) 조용히 기록 없이 이동만 된다.
STATS_FILE=""         # 비어 있으면 ${MN_STATS:-<dir.conf 폴더>/mn_stats.log} 를 쓴다.

# ---- 이 스크립트가 있는 폴더 (심볼릭 링크는 실제 위치로 따라간다) ----
SRC="${BASH_SOURCE[0]}"
if REAL=$(readlink -f -- "$SRC" 2>/dev/null) && [ -n "$REAL" ]; then
    SRC="$REAL"
fi
HERE="$(cd "$(dirname -- "$SRC")" && pwd)"
BIN="$HERE/toolhub_os8"

# ---- 설정 파일 경로: MN_CONF_FILE 을 적었을 때만 넘긴다. 나머지 순서는 바이너리가 찾는다 ----
CONF_ARGS=()
[ -n "$MN_CONF_FILE" ] && CONF_ARGS=(--conf "$MN_CONF_FILE")

# ---- 지금 셸에서 mn 을 쓰는 방법 (이 폴더에 install.sh --dir 로 만든 훅이 있으면 그것) ----
hook_hint() {
    if [ -r "$HERE/mn.csh" ]; then
        echo "source $HERE/mn.csh (bash 는 $HERE/mn.bash), ~/.cshrc 에 넣으면 로그인할 때마다"
    else
        echo "sudo ./install.sh 후 다시 로그인, 또는 source /etc/profile.d/mn.csh"
    fi
}

# ---- 점검: bash mn.sh check  (mn 으로 폴더 이동이 안 될 때 원인 찾기) ----
check() {
    local f ok=1
    echo "== toolhub 점검 =="
    echo "이 스크립트: $HERE/mn.sh"
    echo "바이너리   : $BIN $( [ -x "$BIN" ] && echo '(실행 가능)' || echo '(없음 또는 실행 권한 없음)')"
    echo "HOME       : ${HOME:-(비어 있음)}"
    if [ -n "${HOME:-}" ] && ( umask 077; : >> "$HOME/.mn_cd" ) 2>/dev/null; then
        echo "~/.mn_cd   : 쓰기 가능 ($HOME/.mn_cd)"
    else
        echo "~/.mn_cd   : 쓸 수 없음 -> 이동 줄을 기록하지 못합니다"; ok=0
    fi
    local hooks="/etc/profile.d/mn.csh /etc/profile.d/mn.sh"
    local files="/usr/local/lib/toolhub/mn.sh /usr/local/lib/toolhub/toolhub_os8 $hooks"
    if [ "$HERE" != /usr/local/lib/toolhub ] && [ -e "$HERE/mn.csh" ]; then
        hooks="$HERE/mn.csh $HERE/mn.bash"   # install.sh --dir 로 만든 폴더 설치 (NFS 등)
        files="$HERE/mn.sh $BIN $hooks"
        echo "설치 방식 : 폴더 설치 $HERE (각 사용자 ~/.cshrc 에서 source)"
    fi
    for f in $files; do
        if [ -e "$f" ]; then echo "설치 파일  : 있음 $f"; else echo "설치 파일  : 없음 $f"; ok=0; fi
    done
    echo "설정 파일  : $("$BIN" "${CONF_ARGS[@]}" -h 2>/dev/null | sed -n 's/^설정 파일: //p')"
    for f in $hooks; do
        [ -f "$f" ] || continue
        if grep -q 'MN_HOOK=1' "$f"; then
            echo "훅         : 새 훅 $f"
        elif grep -q 'toolhub-hook' "$f"; then
            echo "훅         : 예전 toolhub 훅 $f (이동은 됨. 새 profile.d 파일로 install.sh 다시 실행 권장)"
        else
            echo "훅         : toolhub 훅이 아님 $f"; ok=0
        fi
    done
    case "$hooks" in /etc/profile.d/*)
        grep -qs 'profile.d' /etc/csh.cshrc /etc/csh.login || { echo "csh        : /etc/csh.cshrc·csh.login 이 /etc/profile.d 를 읽지 않습니다"; ok=0; } ;;
    *)
        grep -qs "$HERE/mn.csh" "${HOME:-/nonexistent}/.cshrc" "${HOME:-/nonexistent}/.tcshrc" \
            && echo "~/.cshrc   : $HERE/mn.csh 를 source 함" \
            || { echo "~/.cshrc   : $HERE/mn.csh 를 source 하지 않음 -> 끝에 한 줄: if ( -r $HERE/mn.csh ) source $HERE/mn.csh"; ok=0; } ;;
    esac
    echo "-- mn 을 다시 정의할 수 있는 줄 (있으면 그 줄이 toolhub 훅을 덮어씁니다) --"
    local hits
    hits="$(grep -Hn -E "alias[[:space:]]+mnc?([[:space:]=]|\$)|^[[:space:]]*mnc?[[:space:]]*\(\)" \
        /etc/csh.cshrc /etc/csh.login /etc/bashrc /etc/profile \
        "${HOME:-/nonexistent}/.cshrc" "${HOME:-/nonexistent}/.tcshrc" "${HOME:-/nonexistent}/.login" \
        "${HOME:-/nonexistent}/.bashrc" "${HOME:-/nonexistent}/.bash_profile" \
        $(ls /etc/profile.d/*.csh /etc/profile.d/*.sh 2>/dev/null | grep -v -x -e /etc/profile.d/mn.csh -e /etc/profile.d/mn.sh) \
        2>/dev/null)"
    if [ -n "$hits" ]; then echo "$hits"; ok=0; else echo "(없음)"; fi
    if command -v csh >/dev/null 2>&1; then
        if printf 'alias mn\n' | csh -l 2>/dev/null | grep -qE 'mn\.sh"? tui'; then
            echo "csh 로그인 : 새 csh 로그인 셸에서 mn 이 정의됨"
        else
            echo "csh 로그인 : 새 csh 로그인 셸에서 mn 이 정의되지 않음"; ok=0
        fi
    fi
    if [ "${MN_HOOK:-}" = 1 ]; then echo "호출       : mn/mnc 훅으로 호출됨"; fi
    echo "-- 지금 셸의 mn 정의는 직접 확인하세요: csh 는 'alias mn', bash 는 'type mn' --"
    echo "   'env MN_HOOK=1 bash $HERE/mn.sh tui ... ; source \$HOME/.mn_cd' 이어야 이동됩니다."
    echo "   다르거나 비어 있으면: $(hook_hint)"
    [ "$ok" = 1 ] && echo "결과: 설치 파일 이상 없음" || echo "결과: 위 표시된 항목을 확인하세요"
}

MODE="${1:-}"
case "$MODE" in
    tui|list) shift ;;
    check) check; exit 0 ;;
    *)
        echo "사용법: bash mn.sh <tui|list|check> [인자...]   (보통은 mn / mnc 명령으로 실행)" >&2
        exit 2
        ;;
esac

if [ ! -x "$BIN" ]; then
    echo "오류: toolhub_os8 실행 파일을 찾을 수 없습니다: $BIN" >&2
    echo "      install.sh 로 다시 설치하거나, mn.sh 와 같은 폴더에 toolhub_os8 을 두세요." >&2
    exit 2
fi

# ---- 이동 파일: 실행할 때마다 먼저 비운다 (이전 cd 가 다시 실행되는 것을 막음) ----
if [ -z "${HOME:-}" ]; then
    echo "오류: HOME 환경변수가 비어 있습니다." >&2
    exit 2
fi
CDF="$HOME/.mn_cd"
( umask 077; : > "$CDF" ) 2>/dev/null

# ---- 사용 횟수 기록 파일 (값이 있을 때만 바이너리에 알린다) ----
[ -n "$STATS_FILE" ] && export MN_STATS="$STATS_FILE"

"$BIN" "${CONF_ARGS[@]}" --cd-file "$CDF" --mode "$MODE" --hangul-key "${HANGUL_KEY:-${MN_HANGUL_KEY:-f2}}" "$@"
RC=$?

# ---- 셸 훅 없이 실행했을 때의 이동 ----
# 스크립트는 부르는 셸의 폴더를 바꿀 수 없다. 그래서 mn / mnc (profile.d 훅, MN_HOOK=1)가
# 끝난 뒤 ~/.mn_cd 를 source 해서 이동한다. `bash mn.sh tui`, `./mn.sh tui` 처럼 훅 없이
# 압축을 푼 폴더에서 직접 실행하면 이동이 안 되므로, 터미널에서 실행했을 때는 고른 폴더에서
# 새 셸을 연다(exit 하면 원래 셸·폴더로 돌아간다). 설치된 /usr/local/lib/toolhub/mn.sh 는
# 훅(MN_HOOK 이 없는 예전 훅 포함)이 source 하므로 건드리지 않는다. 끄려면 MN_NO_SUBSHELL=1.
if [ "${MN_HOOK:-}" != 1 ] && [ "$HERE" != "/usr/local/lib/toolhub" ] && [ -z "${MN_NO_SUBSHELL:-}" ] \
    && [ -t 0 ] && [ -t 1 ] && [ -s "$CDF" ]; then
    DEST="$(sed -n 's/^cd "\(.*\)"$/\1/p' "$CDF" | head -n 1)"
    if [ -n "$DEST" ] && [ -d "$DEST" ]; then
        : > "$CDF"
        echo "※ mn 명령(셸 훅)으로 실행하지 않아 지금 셸은 이동할 수 없습니다." >&2
        echo "  $DEST 에서 새 셸을 엽니다. exit 하면 원래 셸과 폴더로 돌아갑니다." >&2
        echo "  (mn 명령으로 쓰려면: $(hook_hint))" >&2
        cd "$DEST" && exec "${SHELL:-/bin/bash}"
    fi
fi
exit $RC
