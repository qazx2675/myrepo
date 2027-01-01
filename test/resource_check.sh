#!/usr/bin/env bash
# resource_check.sh — PLAN.md 5장 커널·리소스 기준을 실제 서버에서 점검한다.
#
#   bash test/resource_check.sh [gosh 경로]     (기본: dist/gosh/bin/gosh)
#   LOOPS=100 STREAM_MB=500 bash test/resource_check.sh
#
# 필요: script(util-linux), ps, awk. strace 가 있으면 flock 호출 수도 센다.
# 점검 결과는 참고용이다. 실패 항목은 같은 조건으로 한 번 더 돌려 확인하십시오.
set -u
GOSH=${1:-$(cd "$(dirname "$0")/.." && pwd)/dist/gosh/bin/gosh}
LOOPS=${LOOPS:-100}
STREAM_MB=${STREAM_MB:-500}
WORK=$(mktemp -d /tmp/gosh-res.XXXXXX)
trap 'exec 3>&- 2>/dev/null; kill $SPID 2>/dev/null; rm -rf "$WORK"' EXIT
PASS=0; FAIL=0
ok()   { echo "  [PASS] $*"; PASS=$((PASS+1)); }
bad()  { echo "  [FAIL] $*"; FAIL=$((FAIL+1)); }
info() { echo "  [정보] $*"; }

[ -x "$GOSH" ] || { echo "gosh 실행 파일이 없습니다: $GOSH"; exit 2; }
command -v script >/dev/null || { echo "script 명령(util-linux)이 필요합니다"; exit 2; }
echo "gosh 리소스 점검: $GOSH"

# gosh 를 가상 터미널(script)로 띄운다. 입력은 FIFO 로 보낸다.
start_gosh() {
  mkfifo "$WORK/in.$1"
  ( stty rows 40 cols 120 2>/dev/null; true )
  script -qfec "stty rows 40 cols 120; exec $GOSH" /dev/null < "$WORK/in.$1" > /dev/null 2>&1 &
  SPID=$!
  exec 3> "$WORK/in.$1"
  GPID=""
  for _ in $(seq 1 50); do
    GPID=$(ps -eo pid=,ppid=,comm= | awk -v p="$SPID" '$3=="gosh" { pids[$1]=$2 } END { for (k in pids) print k }' | while read -r c; do
      a=$c; while [ -n "$a" ] && [ "$a" != 1 ]; do [ "$a" = "$SPID" ] && { echo "$c"; break; }; a=$(ps -o ppid= -p "$a" | tr -d ' '); done
    done | head -n 1)
    [ -n "$GPID" ] && break
    sleep 0.1
  done
  sleep 1.5
}
stop_gosh() { printf 'exit\r' >&3; sleep 0.5; exec 3>&-; wait "$SPID" 2>/dev/null; }

field() { awk -v k="$2:" '$1==k {print $2}' "/proc/$1/status"; }
ticks() { awk '{print $14+$15}' "/proc/$1/stat"; }

start_gosh 1
if [ -z "$GPID" ]; then echo "gosh 프로세스를 찾지 못했습니다"; exit 1; fi
info "gosh pid=$GPID"

echo "1) 유휴 CPU (5초)"
t0=$(ticks "$GPID"); sleep 5; t1=$(ticks "$GPID")
d=$((t1 - t0))
if [ "$d" -le 1 ]; then ok "유휴 5초 동안 CPU tick $d (busy-poll 없음)"; else bad "유휴 CPU tick $d (5초)"; fi
ps -o pid,pcpu,rss,nlwp,comm -p "$GPID" | sed 's/^/        /'

echo "2) 메모리 RSS"
rss=$(field "$GPID" VmRSS)
if [ "$rss" -le 25600 ]; then ok "VmRSS ${rss}kB (기준 25MB 이하)"; else bad "VmRSS ${rss}kB > 25MB"; fi

echo "3) 스레드 수"
th=$(field "$GPID" Threads)
if [ "$th" -le 8 ]; then ok "NLWP $th (기준 8 이하)"; else bad "NLWP $th > 8"; fi

echo "4) ${STREAM_MB}MB 출력 스트림 (hl 강조 켬)"
printf 'hl node01\r' >&3; sleep 0.5
r0=$(field "$GPID" VmRSS)
printf "yes 'node01 2026-12-19 kernel: sample log line for gosh stream check' | head -c ${STREAM_MB}000000\r" >&3
# 끝날 때까지 기다림 (출력은 script 가 파일로 받는다)
for _ in $(seq 1 600); do
  sleep 1
  pgrep -f "head -c ${STREAM_MB}000000" >/dev/null || break
done
sleep 1
r1=$(field "$GPID" VmRSS)
grow=$((r1 - r0))
info "RSS ${r0}kB → ${r1}kB"
# save 용 화면 기록(최근 2MB 까지)이 차면 5MB 쯤 늘고 더 늘지 않는다 (v1.33)
if [ "$grow" -lt 8192 ]; then ok "스트림 후 RSS 증가 ${grow}kB (기준 8MB 미만)"; else bad "스트림 후 RSS 증가 ${grow}kB"; fi
th=$(field "$GPID" Threads)
if [ "$th" -le 8 ]; then ok "스트림 후 NLWP $th"; else bad "스트림 후 NLWP $th"; fi

echo "5) flock/fcntl 잠금 호출 (키 입력·명령 실행 중)"
if command -v strace >/dev/null; then
  strace -f -c -e trace=flock -p "$GPID" -o "$WORK/strace.txt" & STPID=$!
  sleep 0.5
  printf 'echo lock-check-1\r' >&3; sleep 0.3
  printf 'echo abcdefghijklmnopqrstuvwxyz' >&3; sleep 0.5; printf '\003' >&3; sleep 0.3
  kill -INT $STPID 2>/dev/null; wait $STPID 2>/dev/null
  n=$(awk '$NF=="flock"{print $4}' "$WORK/strace.txt" 2>/dev/null)
  if [ -z "$n" ] || [ "$n" = 0 ]; then ok "flock 호출 0회"; else bad "flock 호출 ${n}회"; fi
else
  info "strace 없음 — 건너뜀"
fi
stop_gosh

echo "6) gosh→exit ${LOOPS}회 반복 후 PTY/FD 누수"
pty0=$(cat /proc/sys/kernel/pty/nr)
fd0=$(ls /proc/$$/fd | wc -l)
for i in $(seq 1 "$LOOPS"); do
  script -qfec "$GOSH" /dev/null < <(sleep 0.8; printf 'exit\r'; sleep 0.3) > /dev/null 2>&1
done
sleep 1
pty1=$(cat /proc/sys/kernel/pty/nr)
fd1=$(ls /proc/$$/fd | wc -l)
if [ "$pty1" -le "$pty0" ]; then ok "PTY 수 $pty0 → $pty1"; else bad "PTY 수 $pty0 → $pty1 (누수 의심)"; fi
if [ "$fd1" -le "$fd0" ]; then ok "FD 수 $fd0 → $fd1"; else bad "FD 수 $fd0 → $fd1"; fi

echo "7) SIGHUP 종료 후 좀비"
start_gosh 2
SH=$(ps -o pid= --ppid "$GPID" | head -n 1 | tr -d ' ')
kill -HUP "$GPID"; sleep 2.5
z=$(ps -eo stat=,pid=,ppid= | awk -v a="$GPID" -v b="$SH" '$1 ~ /^Z/ && ($3==a || $3==b || $2==b) ' | wc -l)
if [ "$z" = 0 ]; then ok "defunct 0"; else bad "defunct $z"; fi
if [ -n "$SH" ] && kill -0 "$SH" 2>/dev/null; then bad "하위 셸($SH)이 살아 있음"; else ok "하위 셸 종료됨"; fi
exec 3>&- 2>/dev/null

echo "8) 커널 로그"
if dmesg >/dev/null 2>&1; then
  e=$(dmesg -T 2>/dev/null | tail -n 200 | grep -ci -E 'gosh|pty.*(error|leak)' )
  if [ "$e" = 0 ]; then ok "dmesg 에 gosh/pty 오류 없음"; else bad "dmesg 관련 줄 $e 개"; fi
else
  info "dmesg 읽기 권한 없음 — 건너뜀 (root 로 다시 실행)"
fi

echo
echo "결과: 통과 $PASS, 실패 $FAIL"
[ "$FAIL" = 0 ]
