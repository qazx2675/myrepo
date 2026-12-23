#!/bin/bash
# chkscan.sh - chkscan 실행 래퍼 (표준 체크 스크립트 분석 TUI)
# 사용법: chkscan.sh                  TUI 열기
#         chkscan.sh -list            전체 요약을 한 줄씩 출력
#         chkscan.sh -result out.txt  서버 한 대의 실행 결과를 OK/FAIL 표(탭 구분)로 출력
#         chkscan.sh -version         버전 출력
# 같은 폴더의 chkscan_os8 을 실행한다. 체크 스크립트는 읽기만 하고 실행하지 않는다.
#
# 처음 한 번, 아래 빈 변수 3개를 채운다. 파일에 적지 않고 환경변수로 줘도 된다
# (예: RUN_SH=/경로/run.sh RUN_TXT=/경로/run.txt SCRIPT_DIR=/경로/scripts chkscan.sh -list).
ENV_RUN_SH=${RUN_SH-}
ENV_RUN_TXT=${RUN_TXT-}
ENV_SCRIPT_DIR=${SCRIPT_DIR-}

RUN_SH=""       # run.sh 경로
RUN_TXT=""      # 실행 목록(run.txt) 경로
SCRIPT_DIR=""   # 실제 체크 스크립트가 있는 폴더

# 파일의 변수가 비어 있으면 환경변수 값을 쓴다
[ -n "$RUN_SH" ] || RUN_SH=$ENV_RUN_SH
[ -n "$RUN_TXT" ] || RUN_TXT=$ENV_RUN_TXT
[ -n "$SCRIPT_DIR" ] || SCRIPT_DIR=$ENV_SCRIPT_DIR

# 심볼릭 링크를 따라 실제 폴더를 찾는다
SELF=$0
while [ -h "$SELF" ]; do
	LINK=$(readlink "$SELF")
	case $LINK in
		/*) SELF=$LINK ;;
		*) SELF=$(dirname "$SELF")/$LINK ;;
	esac
done
DIR=$(cd "$(dirname "$SELF")" && pwd -P)
BIN=$DIR/chkscan_os8

if [ ! -f "$BIN" ] || [ ! -x "$BIN" ]; then
	echo "오류: 실행 파일이 없거나 실행 권한이 없습니다: $BIN" >&2
	echo "  -> 저장소에서 chkscan_os8 을 다시 받고 'chmod +x chkscan_os8' 하세요." >&2
	exit 1
fi

# 로케일이 없거나 C/POSIX 면 한글이 깨지므로 UTF-8 로 맞춘다
LOC=${LC_ALL:-${LC_CTYPE:-${LANG:-}}}
case $LOC in
	''|C|POSIX) export LC_ALL=C.UTF-8 ;;
esac

# -version 은 경로 없이도 된다
for a in "$@"; do
	if [ "$a" = "-version" ] || [ "$a" = "--version" ]; then
		exec "$BIN" -version
	fi
done

# 빈 변수가 있으면 어느 변수인지 알려주고 끝낸다
fail=0
if [ -z "$RUN_SH" ]; then
	echo "오류: RUN_SH 가 비어 있습니다. chkscan.sh 위쪽의 RUN_SH 변수에 run.sh 파일 경로를 적으세요." >&2
	fail=1
fi
if [ -z "$RUN_TXT" ]; then
	echo "오류: RUN_TXT 가 비어 있습니다. chkscan.sh 위쪽의 RUN_TXT 변수에 실행 목록(run.txt) 파일 경로를 적으세요." >&2
	fail=1
fi
if [ -z "$SCRIPT_DIR" ]; then
	echo "오류: SCRIPT_DIR 가 비어 있습니다. chkscan.sh 위쪽의 SCRIPT_DIR 변수에 체크 스크립트가 있는 폴더 경로를 적으세요." >&2
	fail=1
fi
[ "$fail" -eq 0 ] || exit 2

exec "$BIN" -run-sh "$RUN_SH" -run-txt "$RUN_TXT" -dir "$SCRIPT_DIR" "$@"
