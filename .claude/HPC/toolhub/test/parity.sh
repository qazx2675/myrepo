#!/bin/bash
# parity.sh <old_mn> <binary> <conf...>
# Compare the old bash `mn` with `toolhub --mode list|tui` (no user terminal) for each conf:
# stdout, stderr, exit code, and the written cd file.
# The only allowed difference: the hint line `번호로 이동: mn <번호>` -> `번호로 이동: mnc <번호>`.
#
# Color: the old mn prints color only when stdout is a tty AND NO_COLOR is empty
# (`[ -t 1 ] && [ -z "${NO_COLOR:-}" ]`). Plain cases run with NO_COLOR=1 and stdout in a file.
# Color cases run both programs on a pty (util-linux `script`) with NO_COLOR unset and
# compare the raw bytes (ANSI escapes included). They are skipped if `script` is missing.
#
# Exit code: 0 when every case passes, 1 when one case fails, 2 on usage error.

if [ $# -lt 3 ]; then
    echo "usage: $0 <old_mn> <binary> <conf...>" >&2
    exit 2
fi
OLD=$(readlink -f "$1"); BIN=$(readlink -f "$2"); shift 2
[ -f "$OLD" ] || { echo "no old mn: $OLD" >&2; exit 2; }
[ -x "$BIN" ] || { echo "no binary: $BIN" >&2; exit 2; }

T=$(mktemp -d /tmp/parity.XXXXXX) || exit 2
trap 'rm -rf "$T"' EXIT
H=$T/home; mkdir -p "$H"
PASS=0; FAIL=0; SKIP=0
HINT_OLD='^번호로 이동: mn <번호>$'
HINT_NEW='번호로 이동: mnc <번호>'

report() { # status label
    printf '%s  %s\n' "$1" "$2"
}

run_case() { # conf args...
    local conf=$1; shift
    local label mode ok=1 pair f1 f2 what
    local args=("$@")
    label="$(basename "$conf") ::$([ $# -gt 0 ] && printf ' %q' "$@" || echo ' (no args)')"
    # old mn
    rm -f "$H/.mn_cd"
    ( cd "$T" && HOME=$H MN_CONF=$conf NO_COLOR=1 bash "$OLD" "$@" >"$T/o.old" 2>"$T/e.old" </dev/null )
    echo $? >"$T/rc.old"
    cp "$H/.mn_cd" "$T/cd.old" 2>/dev/null || : >"$T/cd.old"
    sed "s/$HINT_OLD/$HINT_NEW/" "$T/o.old" >"$T/o.old.n"
    for mode in list tui; do
        : >"$T/cd.new"
        ( cd "$T" && HOME=$H NO_COLOR=1 "$BIN" --conf "$conf" --rec "$T/no-recommend.conf" \
            --cd-file "$T/cd.new" --mode "$mode" "${args[@]}" >"$T/o.new" 2>"$T/e.new" </dev/null )
        echo $? >"$T/rc.new"
        for pair in "o.old.n o.new stdout" "e.old e.new stderr" "rc.old rc.new exit-code" "cd.old cd.new cd-file"; do
            read -r f1 f2 what <<<"$pair"
            if ! cmp -s "$T/$f1" "$T/$f2"; then
                ok=0
                echo "  [$mode] $what differs:"
                diff -u "$T/$f1" "$T/$f2" | sed 's/^/    /' | head -20
            fi
        done
    done
    if [ $ok = 1 ]; then PASS=$((PASS + 1)); report PASS "$label"; else FAIL=$((FAIL + 1)); report FAIL "$label"; fi
}

run_color_case() { # conf args...
    local conf=$1; shift
    local label ok=1 q=""
    label="$(basename "$conf") ::$(printf ' %q' "$@") (tty, color)"
    q=$(printf ' %q' "$@")
    rm -f "$H/.mn_cd"
    script -qec "env -u NO_COLOR HOME=$H MN_CONF=$(printf %q "$conf") bash $(printf %q "$OLD")$q" /dev/null >"$T/o.old" 2>/dev/null </dev/null
    sed "s/번호로 이동: mn <번호>/$HINT_NEW/" "$T/o.old" >"$T/o.old.n"
    : >"$T/cd.new"
    script -qec "env -u NO_COLOR HOME=$H $(printf %q "$BIN") --conf $(printf %q "$conf") --rec $T/no-recommend.conf --cd-file $T/cd.new --mode list$q" /dev/null >"$T/o.new" 2>/dev/null </dev/null
    if ! cmp -s "$T/o.old.n" "$T/o.new"; then
        ok=0
        echo "  tty output differs:"
        diff <(cat -v "$T/o.old.n") <(cat -v "$T/o.new") | head -20 | sed 's/^/    /'
    fi
    if ! cmp -s "$H/.mn_cd" "$T/cd.new"; then
        ok=0; echo "  cd file differs:"; diff "$H/.mn_cd" "$T/cd.new" | sed 's/^/    /' | head
    fi
    if [ $ok = 1 ]; then PASS=$((PASS + 1)); report PASS "$label"; else FAIL=$((FAIL + 1)); report FAIL "$label"; fi
}

HAVE_SCRIPT=0
command -v script >/dev/null 2>&1 && HAVE_SCRIPT=1

for conf in "$@"; do
    conf=$(readlink -f "$conf")
    [ -f "$conf" ] || { report FAIL "missing conf $conf"; FAIL=$((FAIL + 1)); continue; }

    # list forms and numbers
    run_case "$conf"
    run_case "$conf" ls
    run_case "$conf" -l
    run_case "$conf" ""
    run_case "$conf" -l extra
    run_case "$conf" "" foo
    for n in 1 2 3 4 007 0 000 99 999999999 1234567890 12abc; do
        run_case "$conf" "$n"
    done
    run_case "$conf" 1 2
    # fixed keywords: multi match, no match, case, glob chars, spaces, flags
    for kw in a path vm gossh zzzznone os OS 소 tmp . '|' '[' '*' '?' ' ' -x help-me; do
        run_case "$conf" "$kw"
    done
    run_case "$conf" vm host
    run_case "$conf" OS 점검
    # keywords taken from the real path names of this conf (mostly single match)
    names=$(NO_COLOR=1 HOME=$H MN_CONF=$conf bash "$OLD" -l 2>/dev/null </dev/null \
        | grep -oE '\[[0-9]+\] [^ ]+' | sed -E 's/^\[[0-9]+\] //; s|/+$||; s|.*/||' | awk 'NF && !s[$0]++' | head -8)
    for kw in $names; do
        run_case "$conf" "$kw"
        run_case "$conf" "$(printf '%s' "$kw" | tr 'a-z' 'A-Z')"
    done

    # color on a pty
    if [ $HAVE_SCRIPT = 1 ]; then
        run_color_case "$conf" -l
        run_color_case "$conf" 1
        run_color_case "$conf" a
        for kw in $(echo "$names" | head -2); do run_color_case "$conf" "$kw"; done
    else
        SKIP=$((SKIP + 1)); report SKIP "$(basename "$conf") tty color cases (no 'script' command)"
    fi
done

echo "---- parity: $PASS pass, $FAIL fail, $SKIP skip"
[ $FAIL -eq 0 ]
