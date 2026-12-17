#!/bin/bash
# toolhub(mn, mnc) 설치 / 제거 스크립트
# 사용법: ./install.sh [--uninstall]   (root 로 실행)
#         bash install.sh --dir <폴더>    (root 없이 폴더 설치: NFS 공유 계정 폴더 등, 아래 참고)
#
# 설치 위치: /usr/local/lib/toolhub/{mn.sh,toolhub_os8}, /etc/profile.d/{mn.sh,mn.csh}
# 처음 설치할 때만 예전 mn 파일을 /usr/local/lib/toolhub/backup-orig/ 로 옮겨 둔다.
#   (/usr/local/bin/mn, /usr/local/bin/mn-restore, /etc/profile.d/mn.csh, /etc/profile.d/mn.sh)
# dir.conf 는 만들거나 바꾸지 않는다. 추천 작업은 바이너리에 내장되어 있고,
# recommend.conf(현장 추가용, 선택)는 없을 때만 형식 안내 샘플을 복사한다.
# --uninstall: 설치한 파일을 지우고 backup-orig 의 예전 파일을 제자리로 되돌린다. 설정 파일과 mn_stats.log 는 그대로 둔다.
#
# 테스트용 환경변수 (기본값은 실제 시스템 경로):
#   INSTALL_LIB       (기본 /usr/local/lib/toolhub)
#   INSTALL_BIN       (기본 /usr/local/bin)       예전 mn, mn-restore 가 있던 곳
#   INSTALL_PROFILED  (기본 /etc/profile.d)
#   INSTALL_CONF_DIR  (기본 /etc/dir)
# 이 변수를 하나라도 지정하면 root 확인을 건너뛴다(시험용).
#
# --dir <폴더>: root 없이 한 폴더에 설치한다 (예: NFS 에 있는 특정 계정의 폴더를 여러 서버가 공유).
#   폴더에 toolhub_os8, mn.sh 를 복사하고(이미 그 폴더면 그대로), 그 폴더 경로를 넣은 훅
#   mn.csh(csh/tcsh), mn.bash(bash)를 만든다. /etc, /usr/local 은 건드리지 않는다.
#   각 사용자는 ~/.cshrc 끝에 한 줄만 넣으면 된다:  if ( -r <폴더>/mn.csh ) source <폴더>/mn.csh
#   dir.conf 는 <폴더>/dir.conf -> /etc/dir/dir.conf 순서로 찾고, 없으면 빈 목록과 안내로 열린다.

set -u

SCRIPT_DIR="$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" && pwd)"
LIB_DIR="${INSTALL_LIB:-/usr/local/lib/toolhub}"
BIN_DIR="${INSTALL_BIN:-/usr/local/bin}"
PROFILED_DIR="${INSTALL_PROFILED:-/etc/profile.d}"
CONF_DIR="${INSTALL_CONF_DIR:-/etc/dir}"
BACKUP="$LIB_DIR/backup-orig"
MARKER="# toolhub-hook"

# ---- 폴더 설치 (root 불필요) ----
install_dir() {   # $1 = 설치할 폴더
    local d="$1" f
    case "$d" in *\'*|*\"*|*'!'*|*'$'*|*'`'*|*'\'*)
        echo "오류: 폴더 경로에 ' \" ! \$ \` \\ 문자는 쓸 수 없습니다: $d" >&2; return 1 ;;
    esac
    for f in mn.sh toolhub_os8; do
        [ -f "$SCRIPT_DIR/$f" ] || { echo "오류: 설치 파일이 없습니다: $SCRIPT_DIR/$f" >&2; return 1; }
    done
    mkdir -p -- "$d" || return 1
    d="$(cd -- "$d" && pwd)" || return 1   # 자동 마운트 경로가 바뀌지 않게 논리 경로를 쓴다
    echo "== toolhub 폴더 설치: $d =="
    for f in mn.sh toolhub_os8; do
        if [ "$SCRIPT_DIR/$f" -ef "$d/$f" ]; then
            chmod 755 "$d/$f" 2>/dev/null
            echo "그대로 사용: $d/$f"
        else
            install -m 755 "$SCRIPT_DIR/$f" "$d/$f" || return 1
            echo "설치: $d/$f"
        fi
    done
    if [ -e "$d/recommend.conf" ]; then
        echo "recommend.conf 이미 존재: 유지"
    elif [ -f "$SCRIPT_DIR/recommend.conf.sample" ]; then
        install -m 644 "$SCRIPT_DIR/recommend.conf.sample" "$d/recommend.conf" || return 1
        echo "생성: $d/recommend.conf (형식 안내 샘플, 추천 작업은 바이너리에 내장)"
    fi
    cat > "$d/mn.csh" <<EOT || return 1
$MARKER
# toolhub(mn, mnc) 훅 - csh/tcsh. install.sh --dir 가 만든 파일 (폴더: $d)
# 각 사용자 ~/.cshrc 끝에 한 줄:  if ( -r $d/mn.csh ) source $d/mn.csh
# toolhub 가 \$HOME/.mn_cd 에 쓴 cd 한 줄을 실행 직후 source 해서 폴더를 옮긴다.
alias mn 'env MN_HOOK=1 bash "$d/mn.sh" tui \!* ; source \$HOME/.mn_cd'
alias mnc 'env MN_HOOK=1 bash "$d/mn.sh" list \!* ; source \$HOME/.mn_cd'
EOT
    chmod 644 "$d/mn.csh"
    echo "생성: $d/mn.csh"
    cat > "$d/mn.bash" <<EOT || return 1
$MARKER
# toolhub(mn, mnc) 훅 - bash. install.sh --dir 가 만든 파일 (폴더: $d)
# 각 사용자 ~/.bashrc 끝에 한 줄:  [ -r '$d/mn.bash' ] && . '$d/mn.bash'
if [ -n "\$BASH_VERSION" ]; then
    mn() { MN_HOOK=1 bash '$d/mn.sh' tui "\$@"; . "\$HOME/.mn_cd"; }
    mnc() { MN_HOOK=1 bash '$d/mn.sh' list "\$@"; . "\$HOME/.mn_cd"; }
fi
EOT
    chmod 644 "$d/mn.bash"
    echo "생성: $d/mn.bash"
    if [ -e "$d/dir.conf" ]; then
        echo "dir.conf: $d/dir.conf 를 씁니다."
    elif [ -e /etc/dir/dir.conf ]; then
        echo "알림: $d/dir.conf 가 없어 이 서버의 /etc/dir/dir.conf 를 씁니다. 모든 서버에 같은 목록을 쓰려면 $d/dir.conf 를 만드세요."
    else
        echo "알림: dir.conf 가 없습니다($d/dir.conf, /etc/dir/dir.conf). mn 은 빈 목록과 안내로 열립니다."
        echo "      목록을 쓰려면 $d/dir.conf 에 '경로 | 설명' 줄을 적으세요."
    fi
    if [ -e "$d/mn_stats.log" ]; then
        echo "mn_stats.log 이미 존재: 유지"
    elif ( : > "$d/mn_stats.log" ) 2>/dev/null && chmod 666 "$d/mn_stats.log" 2>/dev/null; then
        echo "생성: $d/mn_stats.log (자주 검색됨 순위용, 모든 사용자 쓰기 가능)"
    else
        rm -f "$d/mn_stats.log" 2>/dev/null
        echo "알림: $d/mn_stats.log 를 만들 수 없어 순위 기록 없이 동작합니다(이동은 정상)."
    fi
    if [ "$(( 0$(stat -c %a "$d" 2>/dev/null || echo 755) & 05 ))" -ne 5 ]; then
        echo "주의: 다른 계정이 $d 를 읽거나 들어갈 수 없습니다. 공유하려면 chmod o+rx $d (상위 폴더도 같아야 함)"
    fi
    if command -v csh >/dev/null 2>&1; then
        if printf 'source %s/mn.csh\nalias mn\n' "$d" | csh -f 2>/dev/null | grep -q 'mn.sh" tui'; then
            echo "확인: csh 에서 source 하면 mn 이 정의됩니다."
        else
            echo "주의: csh 에서 source 했는데 mn 이 정의되지 않았습니다. $d/mn.csh 를 확인하세요."
        fi
    fi
    echo
    echo "== 완료 =="
    echo "각 사용자가 ~/.cshrc 끝에 넣을 한 줄 (csh/tcsh):"
    echo "    if ( -r $d/mn.csh ) source $d/mn.csh"
    echo "bash 사용자는 ~/.bashrc 끝에:"
    echo "    [ -r '$d/mn.bash' ] && . '$d/mn.bash'"
    echo "넣은 뒤 다시 로그인하거나 지금 셸에서 바로: source $d/mn.csh"
    echo "폴더 이동이 안 되면: bash $d/mn.sh check"
}

case "${1:-}" in
    --dir|--dir=*)
        if [ "$1" = "--dir" ]; then DIR_ARG="${2:-}"; else DIR_ARG="${1#--dir=}"; fi
        [ -n "$DIR_ARG" ] || { echo "사용법: bash $0 --dir <폴더>" >&2; exit 1; }
        install_dir "$DIR_ARG"
        exit $?
        ;;
esac

if [ -z "${INSTALL_LIB:-}${INSTALL_BIN:-}${INSTALL_PROFILED:-}${INSTALL_CONF_DIR:-}" ] && [ "$(id -u)" -ne 0 ]; then
    echo "오류: root 권한으로 실행해야 합니다. (sudo ./install.sh)" >&2
    exit 1
fi

# 이름 -> 예전 파일 위치 (백업 폴더 안에서는 bin/, profile.d/ 하위에 같은 이름으로 보관)
old_path() {   # $1 = bin/mn | bin/mn-restore | profile.d/mn.csh | profile.d/mn.sh
    case "$1" in
        bin/*)       echo "$BIN_DIR/${1#bin/}" ;;
        profile.d/*) echo "$PROFILED_DIR/${1#profile.d/}" ;;
    esac
}
OLD_FILES="bin/mn bin/mn-restore profile.d/mn.csh profile.d/mn.sh"

is_toolhub_hook() { [ -f "$1" ] && grep -q -- "$MARKER" "$1" 2>/dev/null; }

case "${1:-}" in
    --uninstall)
        echo "== toolhub 제거 =="
        for f in "$LIB_DIR/mn.sh" "$LIB_DIR/toolhub_os8"; do
            if [ -e "$f" ]; then rm -f "$f" && echo "제거: $f"; else echo "없음: $f"; fi
        done
        for f in "$PROFILED_DIR/mn.sh" "$PROFILED_DIR/mn.csh"; do
            if [ ! -e "$f" ]; then
                echo "없음: $f"
            elif is_toolhub_hook "$f"; then
                rm -f "$f" && echo "제거: $f"
            else
                echo "유지: $f (toolhub 훅이 아님)"
            fi
        done
        if [ -d "$BACKUP" ]; then
            for n in $OLD_FILES; do
                src="$BACKUP/$n"; dst="$(old_path "$n")"
                [ -e "$src" ] || continue
                if [ -e "$dst" ]; then
                    echo "건너뜀: $dst 가 이미 있어 $src 를 되돌리지 않았습니다."
                    continue
                fi
                mkdir -p "$(dirname "$dst")" && mv -- "$src" "$dst" && echo "복원: $dst"
            done
            rmdir "$BACKUP/bin" "$BACKUP/profile.d" 2>/dev/null
            if rmdir "$BACKUP" 2>/dev/null; then
                echo "백업 폴더 정리: $BACKUP"
            else
                echo "남은 백업 파일이 있어 $BACKUP 를 지우지 않았습니다."
            fi
        else
            echo "백업 폴더가 없어 복원할 예전 파일이 없습니다: $BACKUP"
        fi
        rmdir "$LIB_DIR" 2>/dev/null
        echo "$CONF_DIR/dir.conf, $CONF_DIR/recommend.conf 는 건드리지 않았습니다."
        echo "열려 있는 쉘은 로그아웃 후 다시 로그인하면 예전 mn 으로 돌아갑니다."
        exit 0
        ;;
    "")
        ;;
    *)
        echo "사용법: $0 [--uninstall]   또는   bash $0 --dir <폴더>" >&2
        exit 1
        ;;
esac

for f in mn.sh toolhub_os8 profile.d/mn.sh profile.d/mn.csh; do
    if [ ! -f "$SCRIPT_DIR/$f" ]; then
        echo "오류: 설치 파일이 없습니다: $SCRIPT_DIR/$f" >&2
        exit 1
    fi
done

mkdir -p "$LIB_DIR" "$PROFILED_DIR" || exit 1
chmod 755 "$LIB_DIR" 2>/dev/null

# ---- 처음 설치할 때만: 예전 mn 파일 백업 ----
if [ ! -d "$BACKUP" ]; then
    mkdir -p "$BACKUP/bin" "$BACKUP/profile.d" || exit 1
    echo "== 예전 mn 파일 백업 (처음 설치) -> $BACKUP =="
    moved=0
    for n in $OLD_FILES; do
        src="$(old_path "$n")"
        [ -e "$src" ] || continue
        case "$n" in profile.d/*) is_toolhub_hook "$src" && continue ;; esac
        mv -- "$src" "$BACKUP/$n" || { echo "오류: 백업 실패: $src" >&2; exit 1; }
        echo "백업: $src -> $BACKUP/$n"
        moved=1
    done
    [ "$moved" -eq 0 ] && echo "백업할 예전 mn 파일이 없습니다."
else
    echo "백업 폴더가 이미 있어 예전 파일은 건드리지 않습니다: $BACKUP"
fi

# ---- 파일 복사 (toolhub 파일만 교체) ----
install -m 755 "$SCRIPT_DIR/mn.sh" "$LIB_DIR/mn.sh" || exit 1
echo "설치: $LIB_DIR/mn.sh"
install -m 755 "$SCRIPT_DIR/toolhub_os8" "$LIB_DIR/toolhub_os8" || exit 1
echo "설치: $LIB_DIR/toolhub_os8"
install -m 644 "$SCRIPT_DIR/profile.d/mn.sh" "$PROFILED_DIR/mn.sh" || exit 1
echo "설치: $PROFILED_DIR/mn.sh"
install -m 644 "$SCRIPT_DIR/profile.d/mn.csh" "$PROFILED_DIR/mn.csh" || exit 1
echo "설치: $PROFILED_DIR/mn.csh"

# ---- 설정 파일: dir.conf 는 건드리지 않음, recommend.conf 는 없을 때만 복사 ----
if [ -e "$CONF_DIR/dir.conf" ]; then
    echo "dir.conf 이미 존재: 유지 ($CONF_DIR/dir.conf)"
else
    echo "알림: $CONF_DIR/dir.conf 가 없습니다. toolhub 는 dir.conf 를 만들지 않습니다."
fi
if [ -e "$CONF_DIR/recommend.conf" ]; then
    echo "recommend.conf 이미 존재: 유지"
elif [ -f "$SCRIPT_DIR/recommend.conf.sample" ]; then
    mkdir -p "$CONF_DIR" && chmod 755 "$CONF_DIR" 2>/dev/null
    install -m 644 "$SCRIPT_DIR/recommend.conf.sample" "$CONF_DIR/recommend.conf" || exit 1
    echo "생성: $CONF_DIR/recommend.conf (형식 안내 샘플, 추천 작업은 바이너리에 내장)"
else
    echo "알림: recommend.conf.sample 이 없어 recommend.conf 를 만들지 않았습니다. (추천 작업은 내장되어 있어 없어도 됩니다)"
fi

# ---- 사용 횟수 기록 파일: 없을 때만 만들고 모든 사용자가 쓸 수 있게 한다 (내용은 팀 기록이라 지우지 않음) ----
if [ -e "$CONF_DIR/mn_stats.log" ]; then
    echo "mn_stats.log 이미 존재: 유지"
else
    mkdir -p "$CONF_DIR" && chmod 755 "$CONF_DIR" 2>/dev/null
    : > "$CONF_DIR/mn_stats.log" && chmod 666 "$CONF_DIR/mn_stats.log" || exit 1
    echo "생성: $CONF_DIR/mn_stats.log (자주 검색됨 순위용, 모든 사용자 쓰기 가능)"
fi

# ---- csh 로그인 셸에서 mn 이 정의되는지 확인 (바꾸지 않고 알리기만 한다) ----
if [ -z "${INSTALL_PROFILED:-}" ]; then
    if command -v csh >/dev/null 2>&1; then
        if printf 'alias mn\n' | csh -l 2>/dev/null | grep -qE 'mn\.sh"? tui'; then
            echo "확인: csh 로그인 셸에서 mn 이 정의됩니다 (/etc/profile.d/mn.csh)."
        else
            echo "주의: csh 로그인 셸에서 mn 이 정의되지 않았습니다. /etc/csh.login·/etc/csh.cshrc 가 /etc/profile.d/*.csh 를 읽는지,"
            echo "      또는 ~/.cshrc 가 mn 을 다시 정의하는지 확인하세요. 사용자별로 바로 쓰려면 ~/.cshrc 끝에 한 줄:"
            echo "      if ( -r /etc/profile.d/mn.csh ) source /etc/profile.d/mn.csh"
        fi
    fi
    if grep -Hn -E "alias[[:space:]]+mnc?([[:space:]=]|\$)|^[[:space:]]*mnc?[[:space:]]*\(\)" \
        /etc/csh.cshrc /etc/csh.login /etc/bashrc /etc/profile 2>/dev/null; then
        echo "주의: 위 줄이 mn/mnc 를 다시 정의해 toolhub 훅을 덮어쓸 수 있습니다."
    fi
    for f in "$PROFILED_DIR"/*.csh "$PROFILED_DIR"/*.sh; do
        case "$f" in "$PROFILED_DIR/mn.csh"|"$PROFILED_DIR/mn.sh") continue ;; esac
        grep -Hn -E "alias[[:space:]]+mnc?([[:space:]=]|\$)|^[[:space:]]*mnc?[[:space:]]*\(\)" "$f" 2>/dev/null \
            && echo "주의: 위 profile.d 파일이 mn/mnc 를 다시 정의합니다."
    done
fi

echo
echo "== 완료 =="
echo "예전 mn 되돌리기: $0 --uninstall   (예전 파일 보관 위치: $BACKUP)"
echo "이미 열려 있는 셸에는 mn 이 없습니다(또는 예전 별칭). 다시 로그인하거나 지금 셸에서 바로:"
echo "    csh/tcsh: source /etc/profile.d/mn.csh"
echo "    bash    : source /etc/profile.d/mn.sh"
echo "폴더 이동이 안 되면: bash $LIB_DIR/mn.sh check  (csh 는 'alias mn', bash 는 'type mn' 도 확인)"
echo "mn 대신 ./toolhub_os8 이나 ./mn.sh 를 직접 실행하면 지금 셸은 이동하지 않습니다(그때는 고른 폴더에서 새 셸을 엽니다)."
