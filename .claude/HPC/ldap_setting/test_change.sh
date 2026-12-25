#!/bin/bash
###############################################################################
# test_change.sh — ldap_change.sh, ip_change.sh 를 실제 터미널(PTY)에서 돌려 보는 시험 (I-*, H-*, M-04~M-06, M-12, U-02, U-03, U-11, V-03, V-07, R-01, R-02)
#
# 진짜 엔진 + 가짜 gossh(testdata/fakegossh.sh) + 가짜 IP 엔진(testdata/fakeip.sh) 로 두 스크립트의 질문과 답, 화면, LOG,
# 종료 코드, 만들어지는 파일을 확인한다. 노드는 임시 폴더의 fixture 이고 실제 /etc 와 서비스는 건드리지 않는다.
# 두 툴은 서로 다른 임시 폴더에 설치하며 하나는 경로에 공백이 있다. 끝나면 모두 지운다.
#
# 사용: (ldap_setting 에서) CGO_ENABLED=0 go build -o bin/ldap-config-engine ./cmd/ldap-config-engine 후
#       bash test_change.sh [시험 이름...]      예: bash test_change.sh flow_move link_basic
# 환경변수: ENGINE (기본 bin/ldap-config-engine), KEEP_OUT=<폴더> (시험별 화면 출력 저장), KEEP_WORK=1 (임시 폴더를 지우지 않음)
# 필요한 것: python3(3.6 이상), 이 폴더와 ../ldap_check, ../ip_change
###############################################################################

set -u
cd "$(dirname "$0")" || exit 2
command -v python3 >/dev/null 2>&1 || { echo "오류: python3 가 없습니다."; exit 2; }
[ -x "${ENGINE:-bin/ldap-config-engine}" ] || { echo "오류: 엔진이 없습니다. 먼저 빌드하십시오: CGO_ENABLED=0 go build -o bin/ldap-config-engine ./cmd/ldap-config-engine"; exit 2; }
[ -f ldap_change.sh ] && [ -f ../ip_change/ip_change.sh ] && [ -f ../ldap_check/ldap_check.sh ] || { echo "오류: ldap_change.sh, ../ip_change/ip_change.sh, ../ldap_check/ldap_check.sh 가 모두 필요합니다."; exit 2; }
export ENGINE="${ENGINE:-$PWD/bin/ldap-config-engine}"
PYTHONIOENCODING=utf-8 exec python3 -B test_change.py "$@"
