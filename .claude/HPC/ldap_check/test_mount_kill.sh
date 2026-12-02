#!/usr/bin/env bash
###############################################################################
# test_mount_kill.sh — 마운트 확인의 종료 신호가 자기 작업에만 가는지 시험
#
# ldap_check.sh 의 기대값 지정 모드를 끝나지 않는 가짜 df 로 실행하고, 상관없는 프로세스
# (같은 프로세스 그룹, 다른 프로세스 그룹)가 살아 있는지 확인합니다.
# 새 프로세스 그룹을 만들지 못하는 경우도 시험합니다. bash 4.1(CentOS 6)에서도 실행합니다.
# 파일은 임시 폴더(ROOT)에만 씁니다. 약 35초 걸립니다.
###############################################################################

set -u
cd "$(dirname "$0")" || exit 2
CHECK="$(pwd)/ldap_check.sh"
T="$(mktemp -d)"
CLEAN=""
trap 'exec 2>/dev/null; for p in $CLEAN; do kill -KILL "$p" 2>/dev/null; done; rm -rf "$T"' EXIT

PASS=0; FAIL=0
ok() { PASS=$((PASS+1)); echo "  PASS  $1"; }
ng() { FAIL=$((FAIL+1)); echo "  FAIL  $1"; [ -n "${2:-}" ] && printf '%s\n' "$2" | sed 's/^/        /'; }
# 좀비(이미 끝났지만 PID 1 이 거두지 않은 프로세스)는 살아 있는 것이 아니다. kill -0 은 좀비에도 성공하므로 상태를 본다.
alive() { local s=""; s="$(sed 's/.*) //; s/ .*//' "/proc/$1/stat" 2>/dev/null)"; [ -n "$s" ] && [ "$s" != "Z" ]; }
echo "  bash $BASH_VERSION"

###############################################################################
echo "[1] kill_job : 확인하지 못한 대상에는 신호를 보내지 않는다"
###############################################################################

# 실제 함수를 꺼내고 kill 만 기록으로 바꿔 실행한다.
{
    sed -n '/^proc_stat()/,/^}/p; /^kill_job()/,/^}/p' "$CHECK"
    cat <<'UEOF'
kill() { echo "kill $*" >> "$LOG"; }
: > "$LOG"
sleep 30 & c=$!; proc_stat "$c"; cs="$PS_START"                # 자식, 같은 그룹
set -m; sleep 30 & g=$!; set +m; proc_stat "$g"; gs="$PS_START"  # 자식, 새 그룹
proc_stat "$PPID"; pps="$PS_START"; proc_stat "$$"; ss="$PS_START"; proc_stat 1; one="$PS_START"
proc_stat "$OTHER"; os="$PS_START"
echo "ids $c $g $cs $gs"
kill_job "" "$cs"; kill_job "$c" ""; kill_job abc "$cs"; kill_job "-1" "$cs"; kill_job "-$g" "$gs"; kill_job "$c" "x"
kill_job 0 "$ss"; kill_job 1 "$one"; kill_job "$$" "$ss"; kill_job "$PPID" "$pps"; kill_job 99999999 1
kill_job "$OTHER" "$os"                                         # 다른 부모의 프로세스(시작 시각은 맞음)
kill_job "$c" "$((cs - 1))"; kill_job "$g" "$((gs + 1))"        # 번호가 다시 쓰인 경우(시작 시각이 다름)
echo "none $(wc -l < "$LOG")"
kill_job "$c" "$cs"; kill_job "$g" "$gs"
# 이미 끝난 작업
sleep 0 & d=$!; proc_stat "$d"; ds="$PS_START"; wait "$d"; kill_job "$d" "${ds:-1}"
cat "$LOG"
builtin kill -KILL "$c" "$g"
UEOF
} > "$T/unit.sh"
sleep 60 & OTHER=$!; CLEAN="$CLEAN $OTHER"
out="$(LOG="$T/log" OTHER="$OTHER" bash "$T/unit.sh" 2>/dev/null)"
read -r _ c g cs gs <<EOF
$(printf '%s\n' "$out" | grep '^ids ')
EOF
if [ -n "$cs" ] && [ -n "$gs" ] && [ "$(printf '%s\n' "$out" | sed 1d)" = "none 0
kill -KILL $c
kill -KILL -- -$g" ]; then
    ok "빈 값·숫자 아님·음수·0·1·자신·부모·다른 부모·없는 번호·시작 시각이 다름·끝난 작업에는 신호 없음. 새 그룹은 그룹에, 아니면 자식 하나에만"
else
    ng "kill_job 의 대상 확인 오류" "$out"
fi

###############################################################################
echo "[2] 끝나지 않는 df : 상관없는 프로세스는 살아 있고 15초 안팎에 끝난다"
###############################################################################

mkdir -p "$T/root/etc" "$T/bin"
echo "Rocky Linux release 8.10" > "$T/root/etc/redhat-release"
printf '/appl\t-ro\tstor:/appl\n' > "$T/root/etc/auto.appl"
printf '#!/bin/bash\necho $$ > "$HANG"\ntrap "" TERM HUP INT\ni=0; while [ $i -lt 60 ]; do i=$((i+1)); sleep 1; done\n' > "$T/bin/df"
chmod +x "$T/bin/df"
{
    echo "LDAP_CHECK_EXPECT=1"
    for v in URI_LINE BINDDN BINDPW DNS NTP STORAGE MOUNT WAPPL SHA S4_ENABLED S4_PREFIX S4_SERVICES; do echo "EX_$v=x"; done
    echo "EX_APPL=/etc/auto.appl; EX_MOUNT_MODE=strict"
    cat "$CHECK"
} > "$T/check.sh"
# set -m 이 아무 일도 하지 않게 해서, 새 프로세스 그룹을 만들지 못하는 경우를 만든다
echo 'set() { [ "${1:-}" = "-m" ] || builtin set "$@"; }' > "$T/nogroup.sh"

# 같은 프로세스 그룹의 다른 프로세스를 먼저 띄우고 체크를 실행한다. gossh 처럼 출력은 파이프로 받는다.
cat > "$T/run.sh" <<'REOF'
sleep 60 </dev/null >/dev/null 2>&1 &
echo "$!" > "$T/$1.same"
BASH_ENV="$2" HANG="$T/$1.hang" ROOT="$T/root" PATH="$T/bin:$PATH" bash "$T/check.sh"
echo "harness-alive"
REOF

run_case()   # run_case <이름> <BASH_ENV>
{
    local t0 el
    t0=$(date +%s)
    T="$T" bash "$T/run.sh" "$1" "$2" 2>&1 | cat > "$T/$1.out"
    el=$(( $(date +%s) - t0 ))
    echo "$el" > "$T/$1.el"
}
set -m
sleep 60 & OUT1=$!; CLEAN="$CLEAN $OUT1"      # 다른 프로세스 그룹
set +m
n0="$(ls -d /tmp/ldap_mount.* 2>/dev/null | wc -l)"
run_case group ""
run_case nogroup "$T/nogroup.sh"
sleep 1

for c in group nogroup; do
    same="$(cat "$T/$c.same")"; hang="$(cat "$T/$c.hang")"; el="$(cat "$T/$c.el")"
    CLEAN="$CLEAN $same $hang"
    alive "$hang" && h=alive || h=dead
    [ "$c" = "group" ] && want=dead || want=alive
    if alive "$same" && alive "$OUT1" && alive "$OTHER" && grep -qx 'harness-alive' "$T/$c.out" && [ "$h" = "$want" ] &&
       grep -q '^NCHK|MOUNT|FAIL|timeout|' "$T/$c.out" && grep -q '^RESULT|.*|FAIL$' "$T/$c.out" && [ "$el" -ge 14 ] && [ "$el" -le 20 ]; then
        ok "$c: 같은 그룹·다른 그룹의 프로세스와 부모가 살아 있고 ${el}초에 끝남 (멈춘 df: $h)"
    else
        ng "$c: 상관없는 프로세스가 종료됐거나 시간이 다름 (${el}초, 멈춘 df: $h)" "$(cat "$T/$c.out")"
    fi
done
[ "$(ls -d /tmp/ldap_mount.* 2>/dev/null | wc -l)" = "$n0" ] && ok "두 경우 모두 임시파일이 남지 않음" || ng "임시파일이 남음" "$(ls -d /tmp/ldap_mount.*)"

echo " PASS: $PASS   FAIL: $FAIL"
[ "$FAIL" = "0" ]
