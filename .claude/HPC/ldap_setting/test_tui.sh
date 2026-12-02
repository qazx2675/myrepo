#!/bin/bash
###############################################################################
# test_tui.sh — 수동 입력 화면(-manual-input)을 실제 터미널(PTY)에서 시험 (U-01~U-09, U-11)
#
# 빌드한 엔진을 PTY 에서 실행하고 화면에 나온 글자를 보면서 키를 보낸다. 저장한 설정은 고치지 않고
# 시험용 gossh 와 fixture 로 적용·체크까지 한다. 모든 파일은 임시 폴더에만 만들고 끝나면 지운다.
#   - 저장 중 SIGKILL : strace 로 정해진 시스템 호출에서 종료 (root 필요)
#   - 디스크 부족, 쓰기 금지 : ipldap-tui 컨테이너의 작은 tmpfs 와 읽기 전용 마운트 (끝나면 삭제)
#
# 사용: (ldap_setting 에서) CGO_ENABLED=0 go build -o bin/ldap-config-engine ./cmd/ldap-config-engine 후
#       bash test_tui.sh [시험 이름...]     예: bash test_tui.sh u02_direct u06_kill
# 필요한 것: python3(3.6 이상), go, strace, podman 과 IMAGE (기본 localhost/ldapdemo-node:8, platform-python 이 있는 이미지)
###############################################################################

set -u
cd "$(dirname "$0")" || exit 2
for need in python3 go strace podman; do
    command -v "$need" >/dev/null 2>&1 || { echo "오류: $need 가 없습니다."; exit 2; }
done
[ -x bin/ldap-config-engine ] || { echo "오류: bin/ldap-config-engine 이 없습니다. 먼저 빌드하십시오."; exit 2; }

TB="$(mktemp -d)"
trap 'rm -rf "$TB"' EXIT
GOFLAGS=-mod=mod GOPROXY=off CGO_ENABLED=0 go test -c -o "$TB/tui.test" ./internal/tui || exit 2
TUI_TEST_BIN="$TB/tui.test" PYTHONIOENCODING=utf-8 python3 -B test_tui.py "$@"
