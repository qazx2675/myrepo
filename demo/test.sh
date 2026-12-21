#!/bin/bash
# cmdpick 체험 스크립트. 시스템을 바꾸지 않습니다.
#   - 예제 파일, nslookup 흉내(스텁), 빈 기록 파일을 임시 폴더(mktemp)에 만듭니다.
#   - 진짜 nslookup, 네트워크, /etc, 설치된 cmdpick 기록 파일은 쓰지 않습니다.
#   - 끝나면 임시 폴더를 지웁니다.
# 사용법:
#   bash demo/test.sh            터미널에서 실행하면 예제 폴더에서 새 셸이 열립니다. exit 로 끝냅니다.
#   bash demo/test.sh --print    예제만 만들고 복사해 쓸 명령을 출력한 뒤 바로 지웁니다.
#   bash demo/test.sh --check    예제 데이터와 래퍼가 동작하는지 스스로 확인합니다 (화면 없음).
set -u

HERE="$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" && pwd)"
ROOT="$(dirname "$HERE")"
WRAP="$ROOT/cmdpick.sh"

MODE=shell
case "${1:-}" in
    "") ;;
    --print) MODE=print ;;
    --check) MODE=check ;;
    *) echo "사용법: bash $0 [--print|--check]" >&2; exit 2 ;;
esac
if [ ! -x "$WRAP" ] || [ ! -x "$ROOT/cmdpick_os8" ]; then
    echo "오류: $ROOT 에 cmdpick.sh 와 cmdpick_os8 이 있어야 합니다. (실행 권한도 확인하십시오)" >&2
    exit 1
fi

DEMO="$(mktemp -d "${TMPDIR:-/tmp}/cmdpick-demo.XXXXXX")" || exit 1
trap 'rm -rf -- "$DEMO"' EXIT
mkdir -p "$DEMO/bin" "$DEMO/files"

# ---- 예제 데이터 ----
cat > "$DEMO/df.txt" <<'EOF'
Filesystem      Size  Used Avail Use% Mounted on
/dev/sda1        50G   20G   30G  40% /
/dev/sdb1       100G   90G   10G  90% /data
tmpfs           7.8G     0  7.8G   0% /dev/shm
EOF
cat > "$DEMO/hosts.txt" <<'EOF'
# 예제 서버 목록 (# 줄과 빈 줄은 무시됩니다)
node01
node02

node03
EOF
printf 'start\nERROR disk full\nend\n' > "$DEMO/files/app1.log"
printf 'start\nend\n'                  > "$DEMO/files/app2.log"
printf 'start\nERROR timeout\nERROR retry\nend\n' > "$DEMO/files/app3.log"

# nslookup 흉내: 사내 DNS 서버(10.0.0.1)의 주소 줄이 함께 나오는 진짜 출력과 같은 모양이다.
cat > "$DEMO/bin/nslookup" <<'EOF'
#!/bin/bash
printf 'Server:\t\t10.0.0.1\nAddress:\t10.0.0.1#53\n\n'
case "${1:-}" in
    node01) printf 'Name:\tnode01\nAddress: 10.0.0.11\n' ;;
    node02) printf 'Name:\tnode02\nAddress: 10.0.0.12\nName:\tnode02\nAddress: 10.0.1.12\n' ;;
    *)      printf "** server can't find %s: NXDOMAIN\n\n" "${1:-}"; exit 1 ;;
esac
EOF
chmod 755 "$DEMO/bin/nslookup"
ln -s "$WRAP" "$DEMO/bin/cmdpick"

export PATH="$DEMO/bin:$PATH"
cd "$DEMO" || exit 1

if [ "$MODE" = check ]; then
    fail=0
    ok()  { echo "PASS: $1"; }
    bad() { echo "FAIL: $1"; fail=1; }
    r="$(nslookup node01 | awk '/^Name:/{f=1} f&&/^Address/{print $2; exit}')"
    [ "$r" = "10.0.0.11" ] && ok "nslookup 스텁: node01 -> 10.0.0.11" || bad "nslookup 스텁 node01: '$r'"
    if nslookup node03 >/dev/null 2>&1; then bad "node03 이 실패해야 합니다"; else ok "nslookup 스텁: node03 은 실패"; fi
    [ "$(grep -vc '^#\|^$' hosts.txt)" = 3 ] && ok "hosts.txt 서버 3개" || bad "hosts.txt"
    out="$(cmdpick -h 2>&1)"; rc=$?
    [ "$rc" = 0 ] && printf '%s' "$out" | grep -q "cmdpick" && ok "래퍼 도움말 (종료 코드 0)" || bad "래퍼 도움말 rc=$rc"
    out="$(cmdpick a b 2>&1)"; rc=$?
    [ "$rc" = 2 ] && ok "잘못된 인자는 종료 코드 2" || bad "잘못된 인자 rc=$rc"
    # wrapper: environment, arguments, exit status, missing binary (with a fake binary, never the real one)
    mkdir "$DEMO/wrap" && cp "$WRAP" "$DEMO/wrap/cmdpick.sh"
    printf '#!/bin/bash\necho "ARGS=$#:$1|$2"\nexit 7\n' > "$DEMO/wrap/cmdpick_os8"; chmod 755 "$DEMO/wrap/cmdpick_os8"
    out="$("$DEMO/wrap/cmdpick.sh" x "a b")"; rc=$?
    [ "$rc" = 7 ] && [ "$out" = "ARGS=2:x|a b" ] && ok "래퍼: 인자, 종료 코드 전달" || bad "래퍼 전달: rc=$rc out=$out"
    rm -f "$DEMO/wrap/cmdpick_os8"; out="$("$DEMO/wrap/cmdpick.sh" 2>&1)"; rc=$?
    [ "$rc" = 1 ] && printf "%s" "$out" | grep -q "찾을 수 없습니다" && ok "래퍼: 실행 파일이 없으면 한글 오류, 종료 코드 1" || bad "래퍼 오류 안내: rc=$rc"
    exit "$fail"
fi

cat <<EOF

== cmdpick 체험 ==
예제 폴더: $DEMO
(이 폴더와 이 데모용 nslookup 흉내는 끝나면 지워집니다)

복사해서 실행해 보십시오:

  # 1. df 결과에서 사용률(40%)만 뽑기: 40% 를 마우스로 끌고 후보를 고른 뒤 Enter → 셸 입력줄에 명령이 들어옵니다
  cmdpick 'cat df.txt'

  # 2. nslookup 결과에서 IP 만 뽑기. Ctrl 누른 채 이름도 끌면 두 열을 함께 뽑습니다
  cmdpick 'nslookup node01'

  # 3. 빈 화면에서 시작해 결과 칸에 글을 붙여 넣고(Ctrl+Shift+V) 끌기 → Enter 하면 필터만 들어오고 커서는 맨 앞
  cmdpick

  # 4. 위험한 명령의 확인창 보기: reboot 라는 낱말이 있어 확인창이 뜹니다 (실행되는 것은 echo 뿐이라 안전합니다)
  cmdpick 'echo reboot'

마우스로 끌어지지 않으면: 결과 영역에서 방향키로 옮기고 Space 로 시작, 방향키로 넓힌 뒤 Space 또는 Enter.
종료: Q 또는 Ctrl+C.
EOF

if [ "$MODE" = print ] || [ ! -t 0 ] || [ ! -t 1 ]; then
    echo
    echo "(--print 또는 터미널이 아니라서 새 셸을 열지 않고 예제를 지웁니다)"
    exit 0
fi

echo
echo "지금부터 예제 폴더에서 새 셸이 열립니다. 위 명령을 붙여 넣으십시오. 끝내려면 exit."
PS1='[cmdpick 체험] \w\$ ' bash --noprofile --norc -i
echo "체험을 끝냈습니다. 예제 폴더를 지웁니다: $DEMO"
