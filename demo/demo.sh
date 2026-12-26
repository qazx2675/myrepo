#!/bin/bash
# demo.sh - srv_handover 데모를 만들거나 처음 상태로 되돌린다.
# 다시 실행하면 가장 최근에 빌드한 바이너리를 다시 설치하고 자료를 새로 만든다.
# cron 은 등록하지 않는다. 가짜 gossh 만 쓰므로 실제 서버에 접속하지 않는다.
VERSION="1.0.0"
set -e -u

DEMO=/root/srv_handover-demo
DEV=/root/srv_handover-dev
SRC=$DEV/demo-build          # 래퍼·데모 스크립트 원본
export TZ=Asia/Seoul         # 도구는 한국 시간으로 날짜를 센다

die() { echo "demo.sh: $*" >&2; exit 1; }

[ -d "$SRC/demo" ] || die "원본 폴더가 없습니다: $SRC/demo"

# 가장 최근에 빌드한 바이너리
bin=
for f in "$SRC/srv_handover_os8" "$DEV/srv_handover_os8"; do
    [ -x "$f" ] || continue
    if [ -z "$bin" ] || [ "$f" -nt "$bin" ]; then bin=$f; fi
done
[ -n "$bin" ] || die "빌드된 바이너리가 없습니다. $SRC/build.sh 를 먼저 실행하세요"

if pgrep -f "^$DEMO/srv_handover_os8" >/dev/null; then
    die "데모 화면이 열려 있습니다. 모두 q 로 닫은 뒤 다시 실행하세요"
fi

mkdir -p "$DEMO"
# 파일 설치: 임시 이름으로 복사한 뒤 바꾼다 (자기 자신을 덮어써도 안전)
put() { cp "$1" "$DEMO/.new.$$" && chmod "$3" "$DEMO/.new.$$" && mv -f "$DEMO/.new.$$" "$DEMO/$2"; }
put "$bin" srv_handover_os8 755
put "$SRC/srv_handover.sh" srv_handover.sh 755
put "$SRC/demo/demo_gossh.sh" demo_gossh.sh 755
put "$SRC/demo/demo_seed.py" demo_seed.py 644
put "$SRC/demo/README_DEMO.txt" README_DEMO.txt 644
put "$SRC/demo/demo.sh" demo.sh 755

# 지난 데모 자료 삭제 (data/locks 는 남긴다)
rm -f "$DEMO/data/state.json" "$DEMO/data/state.json.bak" "$DEMO/data/check.log"
rm -rf "$DEMO/out"

cat > "$DEMO/srv_handover.conf" <<CONF
GOSSH=./demo_gossh.sh
LIST=servers.txt
DATA=data
CHECK_TIMEOUT=1m
# 데모용 가짜 값 (가짜 gossh 는 쓰지 않는다). 비워 두면 환경변수의 실제 점프 서버가 저장된다.
JUMP=demo-jump
CONF

PYTHONIOENCODING=utf-8 python3 "$DEMO/demo_seed.py" "$DEMO"

echo
echo "데모 준비 완료 ($("$DEMO/srv_handover.sh" -v), demo.sh $VERSION)"
echo "  시작      : $DEMO/srv_handover.sh"
echo "  다시 만들기: $DEMO/demo.sh"
echo "  설명      : $DEMO/README_DEMO.txt"
echo "  삭제      : rm -rf $DEMO"
