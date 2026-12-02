#!/bin/bash
###############################################################################
# ip_change.sh — ip_change 엔진(bin/ip-change-engine_os8)을 감싸는 대화형 실행 스크립트
#
# 흐름
#   1. 작업 계정(user) 선택  : 메뉴 또는 환경변수 IPC_USER
#   2. 대상 목록 ${user}.txt  : "hostname 새IP" (없으면 양식을 만들어 주고 종료)
#   3. 점검(-check) -> "적용할까요? (y/N)" -> 적용 -> 결과 -> 이력(history) 기록
#      (-rollback 이면 점검 없이 대상 확인 -> y/N -> 되돌리기 -> 이력 기록)
#
# 이 스크립트도, 엔진도 노드의 설정 파일만 고칩니다. 네트워크/데몬을 재시작하거나
# 재부팅하지 않습니다.
#
# 자세한 사용법: ./ip_change.sh -h
###############################################################################

cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" || exit 1
script_dir=$PWD

# 계정 선택 메뉴 스크립트(info_mn.sh / info.sh)가 있는 폴더. 사용 환경에 맞게 채우십시오.
# 비워 두면 메뉴를 쓸 수 없으므로 환경변수 IPC_USER 로 계정을 지정해야 합니다.
user_route=""

# LDAP 변경 툴(ldap_change.sh)의 절대경로. 비워 두면 LDAP 연계를 하지 않습니다.
# 채우면 IP 적용이 끝난 뒤 OK 인 노드만 LDAP 변경을 이어서 진행할지 묻습니다 (./ip_change.sh -h link).
ldap_change_tool=""

HISTORY_FILE="LOG/ip_change_history.log"

if [[ -t 1 ]]; then
	C_CYAN=$'\033[36m'; C_RED=$'\033[31m'; C_YEL=$'\033[33m'; C_RST=$'\033[0m'
else
	C_CYAN=""; C_RED=""; C_YEL=""; C_RST=""
fi
log()  { printf '%s[%s] %s%s\n' "$C_CYAN" "$(date '+%F %T')" "$*" "$C_RST"; }
err()  { printf '%s%s%s\n' "$C_RED" "$*" "$C_RST" >&2; }
warn() { printf '%s%s%s\n' "$C_YEL" "$*" "$C_RST"; }

usage() {
	cat <<'EOF'
사용법: ./ip_change.sh [엔진 옵션...]

노드의 IP 설정 파일을 바꾸는 ip_change 엔진을 대화형으로 실행합니다.
(설정 파일만 고칩니다. 네트워크/데몬 재시작, 재부팅은 하지 않습니다.)

흐름
  1. 작업 계정 선택   메뉴(번호 입력) 또는 환경변수 IPC_USER
  2. ${user}.txt 읽기 스크립트와 같은 폴더의 대상 목록 ("hostname 새IP", 한 줄에 하나,
                      # 주석·빈 줄 가능). 없으면 양식을 만들고 "작성 후 다시 실행" 안내 후 종료
  3. 점검(-check) 결과를 보여 주고 "적용할까요? (y/N)" 를 물음
  4. y 이면 적용 -> 결과 표 -> 이력 기록 -> 원복 방법 안내,  N 이면 "취소" 후 종료(이력 없음)
  -rollback 을 주면 점검 없이 대상을 보여 주고 y/N 확인 후 되돌립니다.

파일
  ./${user}.txt                  대상 목록 (스크립트 폴더)
  LOG/${user}.log                화면에 나온 내용 전체(색상 코드 제거, 계속 이어 씀)
  LOG/ip_change_history.log      모든 계정이 같이 쓰는 이력. 적용/되돌리기 때마다 호스트당 한 줄
                                 (-check 는 기록하지 않음)
  ip_change_result_*.txt         엔진이 만드는 결과 파일(스크립트 폴더)

원복 방법 안내
  작업이 끝나면 항상 "원복 방법" 을 화면 끝에 출력합니다.
  - 적용 후: ./ip_change.sh -rollback (또는 IPC_USER=<계정> ./ip_change.sh -rollback), 호스트별 백업 STAMP,
    복원 대상(노드의 /var/lib/ip_change/backup/<STAMP>/ 설정 파일; 재부팅 때 적용, 지금 떠 있는 IP 는 안 바뀜).
    이미 새 IP 로 재부팅한 노드는 대상 목록의 hostname 이 지금 접속 가능한 새 IP 를 가리켜야 합니다.
  - 되돌리기 후: 다시 적용하려면 ./ip_change.sh 를 다시 실행
  - 취소(N)/점검만: 바뀐 것이 없어 원복할 내용 없음

이력 줄 형식
  2026-11-30 16:02:11 | user=kim | host=node01 | 10.0.0.5 -> 10.0.0.15 | OK
  - 마지막 칸은 엔진의 호스트별 결과(OK / OK (already) / WARN / FAIL).
    WARN, FAIL 은 엔진 비고가 "| note=..." 로 뒤에 붙습니다.
  - 접속 실패 등으로 실행되지 못한 호스트도 FAIL 로 한 줄 남깁니다(기존 IP 는 "-").
  - 되돌리기는 "| - -> - | ROLLBACK OK | STAMP=<복원한 백업>" 형태입니다(IP 방향은 엔진이 알려 주지 않아 "-").

엔진 옵션 (그대로 엔진에 넘깁니다)
  -p              키 인증이 안 되는 노드의 SSH 패스워드를 물음
                  주의: 점검과 적용을 각각 실행하므로 패스워드를 두 번 물을 수 있습니다.
  -fix-gateway    예전 게이트웨이가 남은 파일도 묻지 않고 고침
  -bond-mode X    새로 만드는 bond 모드 (active-backup 또는 lacp)
  -gossh <경로>   gossh 실행 파일 경로
  -rollback       변경을 되돌림
  -rollback-to X  -rollback 과 함께: 가장 최근이 아니라 지정한 백업 STAMP 로 되돌림
  -check          점검만 하고 끝냄 (적용 질문·이력 없음)
  엔진 옵션 상세: bin/ip-change-engine_os8 -h
  (대상 목록 파일은 스크립트가 알아서 넘기므로 따로 쓰지 마십시오.)

환경변수
  IPC_USER     작업 계정(영문/숫자/. _ -). 주면 메뉴를 건너뜀. 값이 잘못되면 경고 후 메뉴로 진행
  IPC_ENGINE   엔진 실행 파일 경로 (기본 bin/ip-change-engine_os8, 없으면 ./ip-change-engine_os8)

예
  ./ip_change.sh                       메뉴로 계정 선택 -> 점검 -> y/N -> 적용
  IPC_USER=kim ./ip_change.sh          kim.txt 로 바로 진행
  IPC_USER=kim ./ip_change.sh -p       패스워드가 필요한 노드가 있을 때
  IPC_USER=kim ./ip_change.sh -check   점검만
  IPC_USER=kim ./ip_change.sh -rollback

도움말 주제 (./ip_change.sh -h <주제>, 앞의 - 는 생략 가능: -h check 와 -h -check 는 같음)
  옵션  : check  rollback  rollback-to  p  fix-gateway  bond-mode  gossh  h
  주제  : run  link
  -h 는 명령줄 어디에 있어도 도움말만 보여 줍니다 (-rollback -h 는 되돌리지 않고 이 전체 도움말).

LDAP 변경 연계 (선택)
  위쪽의 ldap_change_tool="" 에 ldap_change.sh 의 절대경로를 적으면, IP 적용이 끝난 뒤 결과가 OK 인 노드(OK (already) 포함)만
  LDAP 변경을 이어서 진행할지 묻습니다. 비워 두면 연계하지 않습니다.        (./ip_change.sh -h link)
EOF
}

###############################################################################
# 도움말 (-h): 계정 선택, 엔진 없이도 볼 수 있다. 예시 출력은 시험 환경에서 실제로 나온 것이다 (값은 모두 시험용).
###############################################################################
help_topics_line() {
	echo "  옵션  : check  rollback  rollback-to  p  fix-gateway  bond-mode  gossh  h"
	echo "  주제  : run  link"
}

help_check() {
	cat <<'EOF'
[-check] 점검만 하기

설명
  노드를 바꾸지 않고 엔진의 점검(-check)만 실행해 결과 표를 보여 줍니다. 적용 질문도, 이력 기록도 없습니다.

실행 명령
  $ ./ip_change.sh -check
  $ IPC_USER=kim ./ip_change.sh -check

진행 순서
  1) 계정 선택 -> 대상 목록 ${user}.txt 읽기 (형식 오류가 있으면 줄 번호와 함께 멈춤)
  2) 엔진을 -check 로 실행해 결과 표를 보여 주고 종료 (종료 코드는 엔진의 것)

출력 예시
  [2026-11-30 14:15:44] 점검 실행: engine -check tester.txt
  IP 변경  대상 4대
  hostname  | 결과 | 기존IP -> 새IP | 장치 | 방식 | OS | 설정파일 | 비고
  -----------------------------------------------------------------------
  svr001    | OK   | 10.0.0.1 -> 10.1.10.5 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010
  svr002    | OK   | 10.0.0.1 -> 10.1.20.7 | eth0 | already | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | 
  svr003    | WARN | 10.0.0.1 -> 10.5.5.5 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | 시험용 경고
  svr004    | FAIL | 10.0.0.1 -> 10.5.5.6 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | 시험용 실패

  총 대상  OK 2   WARN 1   FAIL 1
  [2026-11-30 14:15:44] 점검 종료 (종료 코드 2) — 점검만 했으므로 이력은 남기지 않습니다.

주의할 점
  - -check 는 LDAP 변경(연계)을 부르지 않습니다. 이력(LOG/ip_change_history.log)에도 남기지 않습니다.
  - 엔진의 점검에서 WARN 이나 FAIL 이 나오면 종료 코드가 0 이 아닙니다. 적용 전에는 표를 꼭 확인하십시오.
EOF
}

help_rollback() {
	cat <<'EOF'
[-rollback] 되돌리기

설명
  각 노드의 가장 최근 백업(-rollback-to 를 주면 그 STAMP)으로 IP 설정 파일을 되돌립니다. 점검 없이 대상을 보여 주고 y/N 으로 확인합니다.

실행 명령
  $ ./ip_change.sh -rollback
  $ IPC_USER=kim ./ip_change.sh -rollback

진행 순서
  1) 대상 목록 확인 -> "되돌릴까요? (y/N)"  N 이면 취소하고 이력도 남기지 않음
  2) y 이면 엔진을 -rollback 으로 실행 -> 결과 표 -> 이력 기록 -> 안내

출력 예시
  [!] 위 4대를 각 노드의 가장 최근 백업(-rollback-to 지정 시 그 STAMP)으로 되돌립니다.
  되돌릴까요? (y/N) y
  (입력: y)
  [2026-11-30 14:15:44] 되돌리기 실행: engine -rollback tester.txt
  IP 변경  대상 4대
  hostname  | 결과 | STAMP          | 복원 | 제거 | 비고
  -----------------------------------------------------------------------
  svr001    | OK   | 20261130101010 | 1    | 0    | BACKUP=20261130101010
  svr002    | OK   | 20261130101010 | 1    | 0    | 
  svr003    | WARN | 20261130101010 | 1    | 0    | 시험용 경고
  svr004    | FAIL | 20261130101010 | 1    | 0    | 시험용 실패

  총 대상  OK 2   WARN 1   FAIL 1

  [2026-11-30 14:15:44] 이력 기록 (LOG/ip_change_history.log)
  2026-11-30 14:15:44 | user=tester | host=svr001 | - -> - | ROLLBACK OK | STAMP=20261130101010
  2026-11-30 14:15:44 | user=tester | host=svr002 | - -> - | ROLLBACK OK | STAMP=20261130101010
  2026-11-30 14:15:44 | user=tester | host=svr003 | - -> - | ROLLBACK WARN | STAMP=20261130101010 | note=시험용 경고
  2026-11-30 14:15:44 | user=tester | host=svr004 | - -> - | ROLLBACK FAIL | STAMP=20261130101010 | note=시험용 실패
  [2026-11-30 14:15:44] 되돌리기 종료 (종료 코드 2)

주의할 점
  - 복원해도 설정 파일만 돌아갑니다. 지금 떠 있는 IP 는 바뀌지 않고 재부팅(또는 네트워크 재시작) 때 적용됩니다.
  - 이미 새 IP 로 재부팅한 노드는 옛 IP 로 접속되지 않으므로 대상 목록의 hostname 이 접속 가능한 IP 를 가리켜야 합니다.
  - -rollback -h 는 되돌리지 않고 도움말만 보여 줍니다 (전체 도움말).
  - 되돌리기는 LDAP 변경을 부르지 않습니다.
EOF
}

help_rollback_to() {
	cat <<'EOF'
[-rollback-to <STAMP>] 특정 백업으로 되돌리기

설명
  -rollback 과 함께 써서 가장 최근 백업이 아니라 지정한 백업 STAMP(숫자 14자리)로 되돌립니다. STAMP 는 적용 후 화면의 "호스트별 백업 STAMP"
  이나 이력 파일, 노드의 /var/lib/ip_change/backup/<STAMP>/ 에서 알 수 있습니다.

실행 명령
  $ ./ip_change.sh -rollback -rollback-to 20261130101010

진행 순서
  -rollback 과 같고, 대상 확인 화면에서 "(-rollback-to 지정 시 그 STAMP)" 로 되돌린다고 알립니다. 엔진에 그대로 넘깁니다.

출력 예시
  [!] 위 2대를 각 노드의 가장 최근 백업(-rollback-to 지정 시 그 STAMP)으로 되돌립니다.
  되돌릴까요? (y/N) y
  (입력: y)
  [2026-11-30 14:15:50] 되돌리기 실행: engine -rollback -rollback-to 20261130101010 tester.txt
  IP 변경  대상 2대
  hostname  | 결과 | STAMP          | 복원 | 제거 | 비고
  -----------------------------------------------------------------------
  svr001    | OK   | 20261130101010 | 1    | 0    | BACKUP=20261130101010
  svr002    | OK   | 20261130101010 | 1    | 0    | BACKUP=20261130101010

  총 대상  OK 2   WARN 0   FAIL 0

  [2026-11-30 14:15:50] 이력 기록 (LOG/ip_change_history.log)
  2026-11-30 14:15:50 | user=tester | host=svr001 | - -> - | ROLLBACK OK | STAMP=20261130101010
  2026-11-30 14:15:50 | user=tester | host=svr002 | - -> - | ROLLBACK OK | STAMP=20261130101010
  [2026-11-30 14:15:50] 되돌리기 종료 (종료 코드 0)

주의할 점
  - 이 스크립트는 값을 검사하지 않고 엔진에 넘깁니다. 모르는 STAMP 는 엔진이 그 노드를 FAIL 로 표시합니다.
  - -rollback-to 만 쓰고 -rollback 을 빼면 엔진 옵션 그대로 동작하므로 반드시 -rollback 과 함께 쓰십시오.
EOF
}

help_p() {
	cat <<'EOF'
[-p] SSH 비밀번호 사용

설명
  키 인증이 안 되는 노드의 SSH 패스워드를 엔진이 물어 접속에 쓰게 합니다. 엔진 옵션을 그대로 넘깁니다.

실행 명령
  $ ./ip_change.sh -p
  $ IPC_USER=kim ./ip_change.sh -p

진행 순서
  점검(-check)과 적용을 각각 실행하므로 패스워드를 두 번 물을 수 있습니다. LDAP 연계로 이어지면 LDAP 툴(ldap_change.sh -p)이 한 번 더 묻습니다.

출력 예시
  [2026-11-30 14:15:48] 1/2 점검 실행: engine -check -p tester.txt
  IP 변경  대상 2대
  hostname  | 결과 | 기존IP -> 새IP | 장치 | 방식 | OS | 설정파일 | 비고
  -----------------------------------------------------------------------
  svr001    | OK   | 10.0.0.1 -> 10.1.10.5 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010
  svr002    | OK   | 10.0.0.1 -> 10.1.20.7 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010

  총 대상  OK 2   WARN 0   FAIL 0
  적용할까요? (y/N) n
  (입력: n)

주의할 점
  - 비밀번호는 이 스크립트의 LOG 에 남지 않습니다 (엔진이 /dev/tty 로 묻습니다). 두 툴 사이에 비밀번호를 넘기지 않습니다.
  - 엔진이 gossh 를 실행할 때 비밀번호가 프로세스 목록에 보일 수 있습니다 (엔진의 기존 한계). 되도록 키 인증을 쓰십시오.
EOF
}

help_fix_gateway() {
	cat <<'EOF'
[-fix-gateway] 예전 게이트웨이도 묻지 않고 고치기

설명
  새 IP 로 바꿀 때 /etc/sysconfig/network 등에 예전 게이트웨이가 남은 파일이 있으면, 엔진이 평소에는 "이 파일들의 옛 게이트웨이도 함께 바꿀까요?"
  라고 묻습니다. -fix-gateway 를 주면 묻지 않고 바로 고칩니다. 엔진 옵션을 그대로 넘깁니다.

실행 명령
  $ ./ip_change.sh -fix-gateway
  $ IPC_USER=kim ./ip_change.sh -fix-gateway

진행 순서
  점검과 적용 모두에 옵션이 붙어 엔진에 전달됩니다 (화면의 "engine -check -fix-gateway ..." 줄).

출력 예시
  [2026-11-30 14:15:48] 1/2 점검 실행: engine -check -fix-gateway tester.txt
  IP 변경  대상 2대
  hostname  | 결과 | 기존IP -> 새IP | 장치 | 방식 | OS | 설정파일 | 비고
  -----------------------------------------------------------------------
  svr001    | OK   | 10.0.0.1 -> 10.1.10.5 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010
  svr002    | OK   | 10.0.0.1 -> 10.1.20.7 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010

  총 대상  OK 2   WARN 0   FAIL 0
  적용할까요? (y/N) n
  (입력: n)

주의할 점
  - 표준입력이 터미널이 아니면 엔진은 묻지 않고 WARN 으로만 남깁니다.
  - 고친 게이트웨이도 백업되므로 -rollback 으로 되돌릴 수 있습니다.
EOF
}

help_bond_mode() {
	cat <<'EOF'
[-bond-mode <모드>] 새로 만드는 bond 모드

설명
  새로 bond 를 만들 때의 모드를 정합니다. active-backup 또는 lacp. 엔진 옵션을 그대로 넘깁니다.

실행 명령
  $ ./ip_change.sh -bond-mode lacp
  $ IPC_USER=kim ./ip_change.sh -bond-mode active-backup

진행 순서
  점검과 적용 모두에 옵션이 붙어 엔진에 전달됩니다.

출력 예시
  [2026-11-30 14:15:49] 1/2 점검 실행: engine -check -bond-mode lacp tester.txt
  IP 변경  대상 2대
  hostname  | 결과 | 기존IP -> 새IP | 장치 | 방식 | OS | 설정파일 | 비고
  -----------------------------------------------------------------------
  svr001    | OK   | 10.0.0.1 -> 10.1.10.5 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010
  svr002    | OK   | 10.0.0.1 -> 10.1.20.7 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010

  총 대상  OK 2   WARN 0   FAIL 0
  적용할까요? (y/N) n
  (입력: n)

주의할 점
  - 값은 엔진이 검사합니다. 틀린 값이면 엔진이 오류를 내고 점검 단계에서 멈춥니다.
  - 이미 bond 가 있는 노드에는 영향이 없습니다 (엔진 -h 참고).
EOF
}

help_gossh() {
	cat <<'EOF'
[-gossh <경로>] gossh 실행 파일 경로

설명
  엔진이 노드에 접속할 때 쓰는 gossh 의 경로를 지정합니다. PATH 에 gossh 가 없을 때 씁니다. 엔진 옵션을 그대로 넘깁니다.

실행 명령
  $ ./ip_change.sh -gossh /usr/local/bin/gossh
  $ IPC_USER=kim ./ip_change.sh -gossh /usr/local/bin/gossh -check

진행 순서
  점검과 적용 모두에 옵션이 붙어 엔진에 전달됩니다.

출력 예시
  [2026-11-30 14:15:50] 1/2 점검 실행: engine -check -gossh /usr/local/bin/gossh tester.txt
  IP 변경  대상 2대
  hostname  | 결과 | 기존IP -> 새IP | 장치 | 방식 | OS | 설정파일 | 비고
  -----------------------------------------------------------------------
  svr001    | OK   | 10.0.0.1 -> 10.1.10.5 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010
  svr002    | OK   | 10.0.0.1 -> 10.1.20.7 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010

  총 대상  OK 2   WARN 0   FAIL 0
  적용할까요? (y/N) n
  (입력: n)

주의할 점
  - LDAP 연계로 이어질 때 LDAP 툴의 gossh 는 환경변수 GOSSH 로 따로 지정합니다 (ldap_change.sh -h).
  - 대상 목록 파일은 스크립트가 알아서 넘기므로 엔진 옵션으로 따로 쓰지 마십시오.
EOF
}

help_h() {
	cat <<'EOF'
[-h] 도움말

설명
  옵션 목록과 주제별 설명을 보여 줍니다. 계정 선택, 엔진 없이도 동작하고 아무것도 실행하지 않습니다.

실행 명령
  $ ./ip_change.sh -h
  $ ./ip_change.sh -h check
  $ ./ip_change.sh -h -check
  $ ./ip_change.sh -rollback -h

진행 순서
  -h 만 주면 전체 도움말, -h 바로 다음 인자(- 는 생략 가능)를 주면 그 옵션이나 주제의 설명을 보여 줍니다. -h 는 명령줄 어디에 있어도 도움말만 보여 줍니다.

출력 예시 (모르는 주제)
  $ ./ip_change.sh -h zzz
  [X] 알 수 없는 도움말 주제입니다: zzz
      사용할 수 있는 주제 (./ip_change.sh -h <주제>, 앞의 - 는 생략 가능):
    옵션  : check  rollback  rollback-to  p  fix-gateway  bond-mode  gossh  h
    주제  : run  link
  (종료 코드 2)

주의할 점
  - -rollback -h 는 되돌리지 않고 전체 도움말을 보여 줍니다 (-rollback 설명은 -h rollback).
  - 모르는 주제는 오류와 목록을 보여 주고 종료 코드 2, 정상이면 0 입니다.
  - IP 엔진 자신의 -h (bin/ip-change-engine_os8 -h)는 바뀌지 않았고 엔진 옵션의 상세 설명은 거기서 봅니다.
EOF
}

help_run() {
	cat <<'EOF'
[run] 기본 실행

설명
  ${user}.txt 의 "hostname 새IP" 대로 노드의 IP 설정 파일을 바꿉니다 (설정 파일만 고치며 네트워크, 데몬 재시작이나 재부팅은 하지 않습니다).
  적용 전에 점검 결과를 보여 주고 y 를 눌러야 적용합니다.

실행 명령
  $ ./ip_change.sh
  $ IPC_USER=kim ./ip_change.sh

진행 순서
  1) 계정 선택(메뉴 또는 IPC_USER) -> ${user}.txt 읽기. 없으면 양식을 만들고 "작성 후 다시 실행" 안내 후 종료
  2) 점검(-check) 결과 -> "적용할까요? (y/N)"   N 이면 취소(이력 없음)
  3) y 이면 적용 -> 결과 표 -> 이력(LOG/ip_change_history.log) 기록 -> 원복 방법 안내
  4) ldap_change_tool 이 채워져 있으면 OK 노드만 LDAP 변경을 이어서 진행할지 묻습니다 (-h link). 비어 있으면 짧은 안내만 합니다.

출력 예시
  [2026-11-30 14:13:50] 대상 목록: /opt/ip_change/tester.txt  (4대)
    번호 hostname                     새 IP
    1      svr001                       10.1.10.5
    2      svr002                       10.1.20.7
    3      svr003                       10.5.5.5
    4      svr004                       10.5.5.6
     ...
  [2026-11-30 14:13:50] 2/2 적용 실행: engine tester.txt
  IP 변경  대상 4대
  hostname  | 결과 | 기존IP -> 새IP | 장치 | 방식 | OS | 설정파일 | 비고
  -----------------------------------------------------------------------
  svr001    | OK   | 10.0.0.1 -> 10.1.10.5 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | BACKUP=20261130101010
  svr002    | OK   | 10.0.0.1 -> 10.1.20.7 | eth0 | already | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | 
  svr003    | WARN | 10.0.0.1 -> 10.5.5.5 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | 시험용 경고
  svr004    | FAIL | 10.0.0.1 -> 10.5.5.6 | eth0 | static | Rocky 8.10 | /etc/sysconfig/network-scripts/ifcfg-eth0 | 시험용 실패

  총 대상  OK 2   WARN 1   FAIL 1
     ...
  [2026-11-30 14:13:50] 이력 기록 (LOG/ip_change_history.log)
  2026-11-30 14:13:50 | user=tester | host=svr001 | 10.0.0.1 -> 10.1.10.5 | OK
  2026-11-30 14:13:50 | user=tester | host=svr002 | 10.0.0.1 -> 10.1.20.7 | OK (already)
  2026-11-30 14:13:50 | user=tester | host=svr003 | 10.0.0.1 -> 10.5.5.5 | WARN | note=시험용 경고
  2026-11-30 14:13:50 | user=tester | host=svr004 | 10.0.0.1 -> 10.5.5.6 | FAIL | note=시험용 실패
  [2026-11-30 14:13:50] 적용 종료 (종료 코드 2)
     ...
  [2026-11-30 14:13:50] 원복 방법
    이번 적용을 되돌리려면 (각 노드의 가장 최근 백업을 복원합니다):
        ./ip_change.sh -rollback
        IPC_USER=tester ./ip_change.sh -rollback

주의할 점
  - 종료 코드는 엔진의 것입니다. 연계 실행에서는 IP 가 실패했으면 IP 종료 코드, 아니면 LDAP 종료 코드입니다.
  - 새 IP 는 재부팅이나 네트워크 재시작 때 적용됩니다. 지금 떠 있는 IP 는 바뀌지 않습니다.
  - 화면에 나온 내용은 LOG/${user}.log 에 색상 코드를 뺀 채 이어서 기록됩니다.
EOF
}

help_link() {
	cat <<'EOF'
[link] LDAP 변경 툴(ldap_change.sh)과 연계

설명
  스크립트 위쪽의 ldap_change_tool="" 에 ldap_change.sh 의 절대경로를 적으면, IP 적용과 이력 기록이 끝난 뒤 결과가 OK 인 노드
  (OK (already) 포함)의 hostname 과 새 IP 를 LDAP 변경 툴에 넘겨 이어서 진행할 수 있습니다. 비워 두면 연계하지 않습니다.

실행 명령
  $ ./ip_change.sh
  $ IPC_USER=kim ./ip_change.sh -p

진행 순서
  1) IP 적용과 이력 기록 -> 결과가 OK 인 노드를 임시 파일("hostname 새IP", 권한 600)에 저장
  2) 제외한 WARN/FAIL 노드를 보여 주고 "LDAP 변경도 이어서 진행할까요? (y/N)"
  3) y 이면 LDAPC_USER=<계정> LDAPC_FROM_IP=1 로 ldap_change.sh -hosts <임시 파일> [-p] 를 실행. 질문은 터미널(/dev/tty)로 하므로 화면 출력이
     LOG 로 나가도 동작합니다. 끝나면 임시 파일을 지웁니다.
  4) LDAP 툴은 work/<계정>_ip_<시각>.<무작위>/ 에 <계정>.txt(hostname 만), targets.txt(새 IP 포함)를 만듭니다. 원래 ${user}.txt 는 그대로입니다.

출력 예시
  [2026-11-30 14:13:50] LDAP 변경 연계
    LDAP 변경 대상 (IP 결과가 OK 또는 OK (already)): 2대
      svr001                       10.1.10.5
      svr002                       10.1.20.7
    제외한 노드 (WARN/FAIL 이거나 결과표에 없음): 2대
      svr003 (WARN)
      svr004 (FAIL)
  LDAP 변경도 이어서 진행할까요? (y/N) y
  (입력: y)
     ...
  [2026-11-30 14:13:51] LDAP 변경 종료 (종료 코드 0)
     ...
  [!] LDAP 변경이 끝까지 성공하지 못했습니다. IP 변경은 자동으로 되돌리지 않았습니다 (IP 종료 코드 0, LDAP 종료 코드 3).
    LDAP 변경만 다시 실행하려면 (대상 파일에 새 IP 가 들어 있음):
        LDAPC_USER=tester /opt/ldap_setting/ldap_change.sh -hosts /opt/ldap_setting/work/tester_ip_20261130_141403.QE4FM4/targets.txt
    재부팅 전에 상태만 확인하려면:
        LDAPC_USER=tester /opt/ldap_setting/ldap_change.sh -check -hosts /opt/ldap_setting/work/tester_ip_20261130_141403.QE4FM4/targets.txt

주의할 점
  - 경로 변수가 비어 있으면 안내만 하고 IP 변경을 정상으로 끝냅니다. 경로가 잘못됐거나 실행할 수 없으면 경고하고 IP 변경 결과는 그대로 둡니다.
  - N 을 고르거나 성공한 노드가 없으면 LDAP 툴을 부르지 않습니다. -check, -rollback, 적용 취소(N)에서도 부르지 않습니다.
  - LDAP 변경이 실패해도 IP 는 자동으로 되돌리지 않습니다. 두 종료 코드와 targets.txt 로 다시 실행하는 명령(-hosts <targets.txt>)을 보여 줍니다.
    LDAP 툴이 targets.txt 를 만들기 전에 멈추면 hostname 과 새 IP 를 담은 대체 안내를 보여 줍니다.
  - IP 툴에 -p 를 썼다면 LDAP 툴에도 -p 를 줍니다. 비밀번호는 두 툴 사이에 넘기지 않고 LDAP 툴이 다시 묻습니다.
  - 노드는 재부팅 전이라 옛 IP 로 접속해 적용하고 VIP 대역은 새 IP 로 판단합니다. 이때 서비스를 재시작하면 기존 네트워크에서 새 서버에 연결하지 못해
    인증과 autofs 가 멈출 수 있어 LDAP 툴이 재시작 질문 앞에 경고합니다. 재부팅 전에는 보통 N 을 고르십시오.
  - LDAP 툴은 IP 툴을 호출하지 않습니다.
EOF
}

show_help() {
	local t=${1:-}
	t=${t#-}; t=${t#-}
	case "$t" in
		"") usage ;;
		h|help) help_h ;;
		check) help_check ;;
		rollback) help_rollback ;;
		rollback-to) help_rollback_to ;;
		p) help_p ;;
		fix-gateway) help_fix_gateway ;;
		bond-mode) help_bond_mode ;;
		gossh) help_gossh ;;
		run) help_run ;;
		link) help_link ;;
		*)
			printf '%s\n' "[X] 알 수 없는 도움말 주제입니다: $1"
			echo "    사용할 수 있는 주제 (./ip_change.sh -h <주제>, 앞의 - 는 생략 가능):"
			help_topics_line
			return 2 ;;
	esac
	return 0
}

###############################################################################
# 인자 훑기 (엔진 옵션은 그대로 보관)
###############################################################################
ARGS=("$@")
ARGSTR=""; [[ $# -gt 0 ]] && ARGSTR=" $*"
ROLLBACK=0
CHECK_ONLY=0
for ((i = 0; i < ${#ARGS[@]}; i++)); do
	case "${ARGS[$i]}" in
		-h|-help|--help) show_help "${ARGS[$((i + 1))]:-}"; exit $? ;;
	esac
done
for a in "$@"; do
	case "$a" in
		-rollback|--rollback) ROLLBACK=1 ;;
		-check|--check) CHECK_ONLY=1 ;;
	esac
done

###############################################################################
# 엔진 찾기
###############################################################################
if [[ -n ${IPC_ENGINE:-} ]]; then
	ENGINE=$IPC_ENGINE
elif [[ -f "$script_dir/bin/ip-change-engine_os8" ]]; then
	ENGINE="$script_dir/bin/ip-change-engine_os8"
else
	ENGINE="$script_dir/ip-change-engine_os8"
fi
if [[ ! -f $ENGINE ]]; then
	err "[X] 엔진을 찾을 수 없습니다: $ENGINE"
	err "    bin/ip-change-engine_os8 를 두거나 IPC_ENGINE=<경로> 로 지정하십시오."
	exit 1
fi
if [[ ! -x $ENGINE ]]; then
	err "[X] 엔진에 실행 권한이 없습니다: $ENGINE  (chmod +x 하십시오)"
	exit 1
fi

###############################################################################
# 작업 계정 선택
###############################################################################
user() {
	user=""
	if [[ -n ${IPC_USER:-} && $IPC_USER =~ ^[A-Za-z0-9._-]+$ ]]; then
		user=$IPC_USER
		echo "user : ${user} (IPC_USER)"
		return 0
	fi
	[[ -n ${IPC_USER:-} ]] && warn "[!] IPC_USER 가 올바르지 않아 메뉴로 진행합니다"
	if [[ -z $user_route || ! -f $user_route/info_mn.sh || ! -f $user_route/info.sh ]]; then
		err "[X] 계정 선택 메뉴를 쓸 수 없습니다. (user_route='${user_route}')"
		err "    IPC_USER=<계정> ./ip_change.sh 로 지정하거나, 스크립트 위쪽의 user_route 를 채우십시오."
		return 1
	fi
	bash "$user_route/info_mn.sh"
	read -r -p "Input Number: " user_choice
	user=$(bash "$user_route/info.sh" "$user_choice")
}
user
[[ -z $user ]] && { err "[X] user 값이 없습니다 (user 함수 확인)"; exit 1; }
if [[ ! $user =~ ^[A-Za-z0-9._-]+$ ]]; then
	err "[X] user 값이 올바르지 않습니다: '${user}' (영문/숫자/. _ - 만 허용)"
	exit 1
fi

###############################################################################
# 화면 출력을 LOG/${user}.log 에도 남김 (파일에는 색상 코드 제거)
###############################################################################
mkdir -p LOG || { err "[X] LOG 폴더를 만들 수 없습니다"; exit 1; }
LOGFILE="LOG/${user}.log"
exec > >(tee >(sed -u -E 's/\x1b\[[0-9;?]*[A-Za-z]//g' >>"$LOGFILE")) 2>&1
# tee 가 남은 출력을 다 내보낼 시간을 조금 줌 (exit 직전에 실행)
trap 'sleep 0.5' EXIT

echo
log "ip_change.sh 시작  user=${user}  엔진=${ENGINE}"
[[ $ROLLBACK -eq 1 ]] && log "모드: 되돌리기(-rollback)"
[[ $CHECK_ONLY -eq 1 ]] && log "모드: 점검만(-check)"

###############################################################################
# 대상 목록 ${user}.txt
###############################################################################
TARGET="${user}.txt"

make_template() {
	cat > "$TARGET" <<EOF
# ${user} 작업 대상 목록  (ip_change.sh 가 읽는 파일)
#
# 형식: <hostname> <새 IP>      공백으로 구분, 한 줄에 하나
#   - hostname 은 노드에서 hostname 명령으로 나오는 이름과 같아야 합니다.
#   - 새 IP 는 IPv4 (예: 10.0.0.15). 게이트웨이는 새 IP 의 마지막 자리를 1 로 바꾼 값입니다.
#   - '#' 로 시작하는 줄과 빈 줄은 무시합니다.
#   - 같은 hostname 을 두 번 쓰면 안 됩니다.
#   - -rollback(되돌리기) 때는 hostname 만 써도 됩니다.
#
# 예)
# node01 10.0.0.15
# node02 10.0.0.16

EOF
}

T_HOST=(); T_IP=(); UNDO_INFO=()
# load_targets: 0=정상, 1=유효한 줄 없음, 2=형식 오류(오류 줄을 화면에 보임)
load_targets() {
	T_HOST=(); T_IP=()
	local -A seen=()
	local line lineno=0 nbad=0 n ip ok o
	local -a flds
	while IFS= read -r line || [[ -n $line ]]; do
		lineno=$((lineno + 1))
		line=${line%$'\r'}
		line="${line#"${line%%[![:space:]]*}"}"
		line="${line%"${line##*[![:space:]]}"}"
		[[ -z $line || $line == \#* ]] && continue
		read -r -a flds <<<"$line"
		n=${#flds[@]}
		if [[ $n -ne 2 && ( $ROLLBACK -ne 1 || $n -ne 1 ) ]]; then
			err "  ${lineno}행: '${line}'  -> \"hostname 새IP\" 형식이 아닙니다 (칸 ${n}개)"
			nbad=$((nbad + 1)); continue
		fi
		if [[ ! ${flds[0]} =~ ^[A-Za-z0-9._-]+$ ]]; then
			err "  ${lineno}행: '${line}'  -> hostname 이 올바르지 않습니다"
			nbad=$((nbad + 1)); continue
		fi
		ip="-"
		if [[ $n -eq 2 ]]; then
			ip=${flds[1]}; ok=1
			if [[ $ip =~ ^([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})$ ]]; then
				for o in "${BASH_REMATCH[@]:1}"; do ((10#$o > 255)) && ok=0; done
			else
				ok=0
			fi
			if [[ $ok -ne 1 ]]; then
				err "  ${lineno}행: '${line}'  -> 유효한 IPv4 가 아닙니다: ${ip}"
				nbad=$((nbad + 1)); continue
			fi
		fi
		if [[ -n ${seen[${flds[0]}]:-} ]]; then
			err "  ${lineno}행: '${line}'  -> hostname '${flds[0]}' 이 중복됩니다 (${seen[${flds[0]}]}행과 같음)"
			nbad=$((nbad + 1)); continue
		fi
		seen[${flds[0]}]=$lineno
		T_HOST+=("${flds[0]}"); T_IP+=("$ip")
	done < "$TARGET"
	[[ $nbad -gt 0 ]] && return 2
	[[ ${#T_HOST[@]} -eq 0 ]] && return 1
	return 0
}

if [[ ! -f $TARGET ]]; then
	make_template
	warn "[!] ${TARGET} 가 없어 양식을 만들었습니다: ${script_dir}/${TARGET}"
	warn "    파일을 열어 \"hostname 새IP\" 를 한 줄에 하나씩 작성한 뒤 다시 실행하십시오. (작성 후 다시 실행)"
	exit 1
fi
load_targets
rc=$?
if [[ $rc -eq 2 ]]; then
	err "[X] ${TARGET} 에 형식 오류가 있습니다. 위 줄을 고친 뒤 다시 실행하십시오."
	exit 1
elif [[ $rc -eq 1 ]]; then
	warn "[!] ${TARGET} 에 유효한 대상 줄이 없습니다. \"hostname 새IP\" 를 작성한 뒤 다시 실행하십시오. (작성 후 다시 실행)"
	exit 1
fi

echo
log "대상 목록: ${script_dir}/${TARGET}  (${#T_HOST[@]}대)"
printf '  %-6s %-28s %s\n' "번호" "hostname" "새 IP"
for i in "${!T_HOST[@]}"; do
	printf '  %-6s %-28s %s\n' "$((i + 1))" "${T_HOST[$i]}" "${T_IP[$i]}"
done
echo

###############################################################################
# 공통 함수
###############################################################################
# 질문은 /dev/tty 에서 읽는다 (stdout 이 tee 로 가도 동작). 터미널이 없으면 stdin.
ask_yn() {
	local ans=""
	printf '%s ' "$1"
	if ( : </dev/tty ) 2>/dev/null; then
		read -r ans </dev/tty || ans=""
	else
		read -r ans || ans=""
	fi
	echo "(입력: ${ans:-N})"
	[[ $ans == y || $ans == Y || $ans == yes || $ans == YES ]]
}

# 엔진 실행: 출력은 화면과 파일($1)에 같이 보냄. 표준입력은 그대로 터미널
# (엔진의 게이트웨이 y/N 질문, -p 패스워드 입력이 동작하도록).
# 엔진 종료 코드를 돌려줌.
run_engine() {
	local out=$1; shift
	"$ENGINE" "$@" 2>&1 | tee "$out"
	return "${PIPESTATUS[0]}"
}

# 엔진 출력에서 첫 번째 결과 표만 뽑아 한 줄에 한 행, 칸은 \037 로 이어 출력
table_rows() {
	awk '
	function trim(s) { gsub(/^[ \t]+|[ \t]+$/, "", s); return s }
	/^hostname +\|/ { hdr = 1; next }
	hdr && !body && /^-+$/ { body = 1; next }
	body && /^[ \t]*$/ { exit }
	body {
		n = split($0, a, / \| /)
		line = ""
		for (i = 1; i <= n; i++) line = line (i > 1 ? "\037" : "") trim(a[i])
		print line
	}' "$1"
}

# 이력 기록: $1=엔진 출력 파일, $2=apply|rollback
record_history() {
	local outfile=$1 mode=$2 now h st c3 c5 c6 c8 i host line tmp
	local newip stt note dir
	local -A R_ST=() R_C3=() R_C5=() R_NOTE=()
	now=$(date '+%F %T')
	while IFS=$'\037' read -r h st c3 _ c5 c6 _ c8; do
		[[ -z $h ]] && continue
		R_ST[$h]=$st
		R_C3[$h]=$c3
		if [[ $mode == apply ]]; then
			R_C5[$h]=$c5; R_NOTE[$h]=$c8
		else
			R_NOTE[$h]=$c6
		fi
	done < <(table_rows "$outfile")

	tmp=$(mktemp) || return 1
	for i in "${!T_HOST[@]}"; do
		host=${T_HOST[$i]}
		newip=${T_IP[$i]}
		if [[ -z ${R_ST[$host]:-} ]]; then
			note="결과표에 없음(엔진 오류 또는 중단)"
			if [[ $mode == apply ]]; then
				line="${now} | user=${user} | host=${host} | - -> ${newip} | FAIL | note=${note}"
			else
				line="${now} | user=${user} | host=${host} | - -> - | ROLLBACK FAIL | note=${note}"
			fi
		elif [[ $mode == apply ]]; then
			stt=${R_ST[$host]}; note=${R_NOTE[$host]}
			dir=${R_C3[$host]}
			[[ $dir == "-" || -z $dir ]] && dir="- -> ${newip}"
			[[ $stt == OK && ${R_C5[$host]} == already ]] && stt="OK (already)"
			[[ $note =~ BACKUP=([0-9]+) ]] && UNDO_INFO+=("${host}: ${BASH_REMATCH[1]}")
			line="${now} | user=${user} | host=${host} | ${dir} | ${stt}"
			[[ $stt != OK* && -n $note ]] && line+=" | note=${note}"
		else
			stt=${R_ST[$host]}; note=${R_NOTE[$host]}
			line="${now} | user=${user} | host=${host} | - -> - | ROLLBACK ${stt} | STAMP=${R_C3[$host]:--}"
			[[ $stt != OK && -n $note ]] && line+=" | note=${note}"
		fi
		printf '%s\n' "$line" >>"$tmp"
	done

	if command -v flock >/dev/null 2>&1; then
		( flock -x 9; cat "$tmp" >&9 ) 9>>"$HISTORY_FILE"
	else
		cat "$tmp" >>"$HISTORY_FILE"
	fi
	echo
	log "이력 기록 (${HISTORY_FILE})"
	cat "$tmp"
	rm -f "$tmp"
}

# 원복 방법 안내: $1 = apply | rollback | cancel
print_undo() {
	local u
	echo
	log "원복 방법"
	case $1 in
	apply)
		echo "  이번 적용을 되돌리려면 (각 노드의 가장 최근 백업을 복원합니다):"
		echo "      ./ip_change.sh -rollback"
		echo "      IPC_USER=${user} ./ip_change.sh -rollback"
		echo "  특정 백업을 지정하려면: IPC_USER=${user} ./ip_change.sh -rollback -rollback-to <STAMP>"
		echo "  - 복원 대상: 노드의 /var/lib/ip_change/backup/<STAMP>/ 에 있는 설정 파일입니다."
		echo "  - 복원해도 설정 파일만 돌아갑니다. 지금 떠 있는 IP 는 바뀌지 않고, 재부팅(또는 네트워크 재시작) 때 적용됩니다."
		echo "  - 이미 새 IP 로 재부팅한 노드는 옛 IP 로 접속되지 않으므로, ${TARGET} 의 hostname 이"
		echo "    지금 접속 가능한 새 IP 를 가리켜야 합니다(/etc/hosts 또는 DNS 확인). 그 뒤 위 명령을 실행하십시오."
		if [[ ${#UNDO_INFO[@]} -gt 0 ]]; then
			echo "  이번 실행의 호스트별 백업 STAMP:"
			for u in "${UNDO_INFO[@]}"; do echo "      ${u}"; done
		else
			echo "  이번 실행에서 백업 STAMP 가 기록된 호스트가 없습니다(변경된 노드 없음)."
		fi
		;;
	rollback)
		echo "  되돌리기를 취소하고 다시 적용하려면 ./ip_change.sh 를 다시 실행하십시오"
		echo "  (IPC_USER=${user} ./ip_change.sh, 점검 후 y). 노드의 백업 디렉토리는 복원 뒤에도 남아 있습니다."
		echo "  복원된 설정 파일도 재부팅 때 적용되며, 지금 떠 있는 IP 는 바뀌지 않았습니다."
		;;
	cancel)
		echo "  취소했으므로 노드에 아무것도 바꾸지 않았습니다. 원복할 내용이 없습니다."
		;;
	esac
}

###############################################################################
# LDAP 변경 연계 (IP 적용이 끝난 뒤에만 부름)
###############################################################################
# IP 결과가 OK 인 노드(OK, OK (already))의 "hostname 새IP" 를 임시 파일에 저장해 ldap_change.sh 에 -hosts 로 넘긴다.
# 계정은 LDAPC_USER, 연계 실행임은 LDAPC_FROM_IP=1 로 알리고, -p 를 썼으면 LDAP 툴에도 -p 를 준다
# (비밀번호는 넘기지 않으므로 LDAP 툴이 다시 묻는다). $1 = IP 적용의 종료 코드.
# 종료 코드를 return 으로 돌려준다: IP 가 실패했으면 IP 종료 코드, 아니면 LDAP 종료 코드(실행하지 않았으면 IP 종료 코드).
LDAP_TMP=""; LDAP_LINKOUT=""
ldap_link() {
	local iprc=$1 lrc=0 i h s targets="" a line
	local -a oks=() okips=() skipped=() popt=()
	local -A st=()
	echo
	log "LDAP 변경 연계"
	if [[ -z $ldap_change_tool ]]; then
		echo "  LDAP 변경은 연계하지 않았습니다 (ldap_change_tool 이 비어 있음)."
		echo "  이어서 진행하려면 ip_change.sh 위쪽의 ldap_change_tool=\"\" 에 ldap_change.sh 의 절대경로를 적으십시오. (./ip_change.sh -h link)"
		return "$iprc"
	fi
	if [[ ! -f $ldap_change_tool || ! -x $ldap_change_tool ]]; then
		warn "[!] LDAP 변경 툴을 실행할 수 없어 연계를 건너뜁니다: ${ldap_change_tool}"
		warn "    (파일이 없거나 실행 권한이 없습니다. ip_change.sh 위쪽의 ldap_change_tool 을 확인하십시오.) IP 변경 결과는 그대로입니다."
		return "$iprc"
	fi
	while IFS=$'\037' read -r h s _; do
		[[ -n $h ]] && st[$h]=$s
	done < <(table_rows "$OUT")
	for i in "${!T_HOST[@]}"; do
		h=${T_HOST[$i]}; s=${st[$h]:-}
		if [[ $s == OK ]]; then
			oks+=("$h"); okips+=("${T_IP[$i]}")
		else
			skipped+=("$h (${s:-결과표에 없음})")
		fi
	done
	if [[ ${#oks[@]} -eq 0 ]]; then
		echo "  IP 변경에 성공한(OK) 노드가 없어 LDAP 툴을 호출하지 않습니다."
		return "$iprc"
	fi
	echo "  LDAP 변경 대상 (IP 결과가 OK 또는 OK (already)): ${#oks[@]}대"
	for i in "${!oks[@]}"; do printf '    %-28s %s\n' "${oks[$i]}" "${okips[$i]}"; done
	if [[ ${#skipped[@]} -gt 0 ]]; then
		warn "  제외한 노드 (WARN/FAIL 이거나 결과표에 없음): ${#skipped[@]}대"
		for line in "${skipped[@]}"; do warn "    $line"; done
	fi
	if ! ask_yn "LDAP 변경도 이어서 진행할까요? (y/N)"; then
		echo "LDAP 변경은 하지 않았습니다. 나중에 하려면 아래 내용을 파일(예: ldap_hosts.txt)로 저장한 뒤 실행하십시오:"
		for i in "${!oks[@]}"; do echo "    ${oks[$i]} ${okips[$i]}"; done
		echo "    LDAPC_USER=$user $(printf '%q' "$ldap_change_tool") -hosts ldap_hosts.txt"
		return "$iprc"
	fi
	LDAP_TMP=$(mktemp) || { err "[X] 임시 파일을 만들 수 없어 LDAP 연계를 건너뜁니다"; return "$iprc"; }
	LDAP_LINKOUT=$(mktemp) || { err "[X] 임시 파일을 만들 수 없어 LDAP 연계를 건너뜁니다"; return "$iprc"; }
	chmod 600 "$LDAP_TMP" "$LDAP_LINKOUT"
	: >"$LDAP_TMP"
	for i in "${!oks[@]}"; do printf '%s %s\n' "${oks[$i]}" "${okips[$i]}" >>"$LDAP_TMP"; done
	for a in "${ARGS[@]}"; do [[ $a == -p ]] && popt=(-p); done
	log "LDAP 변경 툴 실행: $ldap_change_tool -hosts <임시 파일> ${popt[*]}"
	LDAPC_USER="$user" LDAPC_FROM_IP=1 LDAPC_LINK_OUT="$LDAP_LINKOUT" LDAPC_COLOR="${C_CYAN:+1}" "$ldap_change_tool" -hosts "$LDAP_TMP" "${popt[@]}"
	lrc=$?
	targets=$(sed -n 's/^targets=//p' "$LDAP_LINKOUT" 2>/dev/null | head -1)
	rm -f "$LDAP_TMP" "$LDAP_LINKOUT"
	log "LDAP 변경 종료 (종료 코드 ${lrc})"
	if [[ $lrc -ne 0 ]]; then
		warn "[!] LDAP 변경이 끝까지 성공하지 못했습니다. IP 변경은 자동으로 되돌리지 않았습니다 (IP 종료 코드 ${iprc}, LDAP 종료 코드 ${lrc})."
		if [[ -n $targets && -f $targets ]]; then
			echo "  LDAP 변경만 다시 실행하려면 (대상 파일에 새 IP 가 들어 있음):"
			echo "      LDAPC_USER=$user $(printf '%q' "$ldap_change_tool") -hosts $(printf '%q' "$targets")${popt[*]:+ -p}"
			echo "  재부팅 전에 상태만 확인하려면:"
			echo "      LDAPC_USER=$user $(printf '%q' "$ldap_change_tool") -check -hosts $(printf '%q' "$targets")${popt[*]:+ -p}"
		else
			echo "  LDAP 툴이 대상 파일(targets.txt)을 만들기 전에 멈췄습니다. 아래 내용을 파일(예: ldap_hosts.txt)로 저장한 뒤 실행하십시오:"
			for i in "${!oks[@]}"; do echo "      ${oks[$i]} ${okips[$i]}"; done
			echo "      LDAPC_USER=$user $(printf '%q' "$ldap_change_tool") -hosts ldap_hosts.txt${popt[*]:+ -p}"
		fi
	fi
	[[ $iprc -ne 0 ]] && return "$iprc"
	return "$lrc"
}

###############################################################################
# 실행
###############################################################################
OUT=$(mktemp) || { err "[X] 임시 파일을 만들 수 없습니다"; exit 1; }
trap 'rm -f "$OUT" "$LDAP_TMP" "$LDAP_LINKOUT"; sleep 0.5' EXIT

if [[ $CHECK_ONLY -eq 1 ]]; then
	log "점검 실행: engine${ARGSTR} ${TARGET}"
	run_engine "$OUT" "${ARGS[@]}" "$TARGET"
	rc=$?
	log "점검 종료 (종료 코드 ${rc}) — 점검만 했으므로 이력은 남기지 않습니다."
	print_undo cancel
	exit "$rc"
fi

if [[ $ROLLBACK -eq 1 ]]; then
	warn "[!] 위 ${#T_HOST[@]}대를 각 노드의 가장 최근 백업(-rollback-to 지정 시 그 STAMP)으로 되돌립니다."
	if ! ask_yn "되돌릴까요? (y/N)"; then
		echo "취소"
		print_undo cancel
		exit 0
	fi
	log "되돌리기 실행: engine${ARGSTR} ${TARGET}"
	run_engine "$OUT" "${ARGS[@]}" "$TARGET"
	rc=$?
	record_history "$OUT" rollback
	log "되돌리기 종료 (종료 코드 ${rc})"
	print_undo rollback
	exit "$rc"
fi

log "1/2 점검 실행: engine -check${ARGSTR} ${TARGET}"
run_engine "$OUT" -check "${ARGS[@]}" "$TARGET"
rc=$?
if [[ $rc -ne 0 ]]; then
	warn "[!] 점검에서 문제가 있었습니다 (종료 코드 ${rc}). 위 표의 FAIL/WARN 을 확인하십시오."
fi
echo
if ! ask_yn "적용할까요? (y/N)"; then
	echo "취소"
	print_undo cancel
	exit 0
fi

log "2/2 적용 실행: engine${ARGSTR} ${TARGET}"
run_engine "$OUT" "${ARGS[@]}" "$TARGET"
rc=$?
record_history "$OUT" apply
log "적용 종료 (종료 코드 ${rc})"
print_undo apply
ldap_link "$rc"
exit "$?"
