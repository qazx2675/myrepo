#!/bin/bash
###############################################################################
# ldap_change.sh — ldap-config-engine 을 감싸는 대화형 실행 스크립트 (ip_change.sh 와 같은 방식)
#
# 흐름
#   1. 작업 계정(user) 선택      : 메뉴 또는 환경변수 LDAPC_USER
#   2. 대상 목록 ${user}.txt       : hostname 한 줄에 하나 (없으면 양식을 만들어 주고 종료)
#                                  "hostname 인프라" 로 쓰면 그 줄은 그 인프라로 설정 (인프라가 여럿이면 인프라별로 차례로 실행)
#                                  -hosts <파일> 이면 그 파일(hostname 또는 "hostname 새IP")을 씀
#   3. 저장된 인프라 선택 또는 수동 입력 -> 서비스 재시작 Y/N -> (N 이면) auto.appl 이동 Y/N
#   4. dry-run -> 요약 -> "적용할까요? (y/N)" -> 적용 -> 적용에 성공한 노드만 체크 -> 안내
#      (-check : 체크만, -rollback : 되돌리기)
#
# 이 스크립트는 IP 변경 툴(ip_change.sh)을 호출하지 않습니다. 반대로 ip_change.sh 가 이 스크립트를
# 이어서 실행할 수 있습니다(환경변수 LDAPC_FROM_IP 등, ./ldap_change.sh -h link).
#
# 자세한 사용법: ./ldap_change.sh -h
###############################################################################

self=$(readlink -f "${BASH_SOURCE[0]}")
orig_pwd=$PWD
cd "$(dirname "$self")" || exit 1
script_dir=$PWD
umask 077

# 계정 선택 메뉴 스크립트(info_mn.sh / info.sh)가 있는 폴더. 사용 환경에 맞게 채우십시오.
# 비워 두면 메뉴를 쓸 수 없으므로 환경변수 LDAPC_USER 로 계정을 지정해야 합니다.
user_route=""

# ldap_check.sh 가 있는 폴더. 비워 두면 이 폴더의 ../ldap_check 입니다.
ldap_check_dir=""

CONF_FILE="$script_dir/conf/ldap_config.conf"
ASSETS_FILE="$script_dir/conf/assets.txt"

if [[ -z ${NO_COLOR:-} && ( -t 1 || -n ${LDAPC_COLOR:-} ) ]]; then
	C_CYAN=$'\033[36m'; C_RED=$'\033[31m'; C_YEL=$'\033[33m'; C_GRN=$'\033[32m'; C_RST=$'\033[0m'
else
	C_CYAN=""; C_RED=""; C_YEL=""; C_GRN=""; C_RST=""
fi
log()  { printf '%s[%s] %s%s\n' "$C_CYAN" "$(date '+%F %T')" "$*" "$C_RST"; }
err()  { printf '%s%s%s\n' "$C_RED" "$*" "$C_RST" >&2; }
warn() { printf '%s%s%s\n' "$C_YEL" "$*" "$C_RST"; }
# 경로가 복사해서 그대로 실행되도록 따옴표 처리해서 보여 줌
q() { printf '%q' "$1"; }

###############################################################################
# 인자 훑기: -h 는 어디에 있든 도움말만 보여 주고 끝낸다 (user·엔진·설정 파일 없이도 동작)
###############################################################################
ARGS=("$@")
for ((i = 0; i < ${#ARGS[@]}; i++)); do
	case "${ARGS[$i]}" in
		-h|-help|--help) show_help_and_exit=1; help_topic=${ARGS[$((i + 1))]:-}; break ;;
	esac
done

###############################################################################
# 도움말 (-h): user·엔진·설정 파일 없이도 볼 수 있다. 예시 출력은 시험 환경에서 실제로 나온 것이다 (값은 모두 시험용).
###############################################################################
help_topics_line() {
	echo "  옵션  : check  rollback  hosts  p  import-base  preview  h"
	echo "  주제  : run  manual  site  vip  template  mv_appl  link"
}

help_general() {
	cat <<'EOF'
사용법: ./ldap_change.sh [옵션]

LDAP 인증, DNS, NTP, auto.appl 설정을 여러 노드에 적용하고 체크하는 ldap-config-engine 을
묻는 대로 답하면서 실행할 수 있게 감싼 스크립트입니다. (ip_change.sh 와 같은 방식)

옵션
  (옵션 없음)      기본 실행: 대상 확인 -> 인프라 선택 -> 재시작 질문 -> dry-run -> 요약 -> 적용 -> 체크   (-h run)
  -check           적용하지 않고 지금 노드의 설정과 /appl 마운트가 선택한 인프라와 같은지 체크만 함      (-h check)
  -rollback        가장 최근 백업으로 되돌림 (재시작 여부만 묻고 확인 후 실행)                          (-h rollback)
  -hosts <파일>    대상 목록을 파일로 지정. "hostname" 또는 "hostname 새IP" 한 줄에 하나               (-h hosts)
  -p               SSH 비밀번호를 가려서 입력받아 gossh 에 사용 (키 인증이면 필요 없음)                  (-h p)
  --import-base <RHEL 8·9 노드> <RHEL 6·7 노드>
                   운영 노드의 설정 파일을 읽어 conf/base/ 에 표준본으로 저장 (한쪽만 하려면 - )    (-h import-base)
  --preview <인프라>  저장된 인프라의 설정 파일 미리보기 화면 (e 로 공통 양식 편집)                (-h preview)
  -h [옵션|주제]   이 도움말. 어느 위치에 있든 도움말만 보여 주고 아무것도 실행하지 않음              (-h h)

도움말 주제 (./ldap_change.sh -h <주제>, 앞의 - 는 생략 가능: -h check 와 -h -check 는 같음)
EOF
	help_topics_line
	cat <<'EOF'
    run       기본 실행의 진행 순서와 질문       manual    수동 입력 화면(설정 추가/일회성/CCC)
    site      사이트, URI 순서, appl 값          vip       VIP 대역별 DNS/NTP
    template  설정 파일 양식(@template)         mv_appl   재시작 없이 auto.appl 을 /root 로 옮기기
    link      IP 변경 툴(ip_change.sh)과 연계
    import-base  표준본 불러오기              preview   설정 파일 미리보기

환경변수
  LDAPC_USER     작업 계정(영문/숫자/. _ -). 주면 계정 메뉴를 건너뜀. 값이 잘못되면 경고 후 메뉴로 진행
  LDAPC_ENGINE   엔진 실행 파일 경로 (기본: 이 OS 에 맞는 bin/ldap-config-engine_os6 또는 _os8, 없으면 bin/ldap-config-engine)
  GOSSH          gossh 실행 파일 경로 (기본 gossh)
  NO_COLOR       비어 있지 않으면 화면에 색을 쓰지 않음 (색은 화면에만 쓰고 LOG 에는 넣지 않음)
  LDAPC_FROM_IP, LDAPC_LINK_OUT, LDAPC_COLOR   ip_change.sh 가 연계할 때 정해 주는 값 (-h link)

종료 코드   0 정상 / 1 준비 또는 입력 오류(노드를 바꾸기 전에 멈춤 포함) / 2 잘못된 옵션 / 3 일부 노드의 적용·체크 실패
            Ctrl+C 130, kill(TERM) 143. 사용자가 y/N 에서 N 으로 취소하면 0 입니다.

파일 (모두 이 스크립트가 있는 폴더 기준, 다른 곳에서 실행해도 같음)
  ./<계정>.txt                   대상 목록. 한 줄에 "hostname" 또는 "hostname 인프라" (-h run). 없으면 양식을 만들고 끝냄
  conf/ldap_config.conf          인프라 설정 (bindpw 가 있으므로 권한 600, git 제외)
  conf/assets.txt                자산현황 "hostname 사이트" (탭 또는 공백)
  work/<계정>_<시각>.<무작위>/   -hosts 로 실행할 때마다 만드는 폴더 (<계정>.txt, targets.txt)
                                 <계정>.txt 에 인프라를 적어 적용할 때도 만듦 (인프라별 hostname 목록, gossh -w 용)
  LOG/<계정>.log                 화면에 나온 내용(색 제거, 권한 600). bindpw 와 비밀번호는 남기지 않음
  ../ldap_check/ldap_check.sh    체크에 쓰는 스크립트 (위쪽 ldap_check_dir 로 위치를 바꿀 수 있음)
EOF
}

help_run() {
	cat <<'EOF'
[run] 기본 실행

설명
  대상 노드에 선택한 인프라의 LDAP, DNS, NTP, auto.appl 설정을 적용하고, 적용에 성공한 노드만 체크합니다.
  적용 전에 반드시 dry-run 으로 무엇이 바뀔지 보여 주고, 요약을 확인한 뒤 y 를 눌러야 노드가 바뀝니다.

실행 명령
  $ ./ldap_change.sh
  $ LDAPC_USER=kim ./ldap_change.sh

진행 순서
  1) 계정 선택(메뉴 또는 LDAPC_USER) 과 ./<계정>.txt 확인. 없으면 양식을 만들고 끝냄
     한 줄에 "hostname 인프라" 로 쓰면 그 줄은 적은 인프라로 설정합니다 (아래 '줄마다 인프라 지정')
  2) 저장된 인프라 중에서 번호로 선택하거나, 수동 입력(설정 추가/일회성 적용/CCC 설정 추가)을 고름 (-h manual)
     모든 줄에 인프라를 적었으면 이 선택은 건너뜁니다. 인프라를 적지 않은 줄에만 여기서 고른 인프라를 씁니다
     CCC 인프라는 1~3자리 번호를 입력하고, 자산현황에 없는 서버가 있으면 이번 실행용 사이트를 고름(일회성 제외, -h site)
  3) "서비스를 재시작할까요? (Y/N)"   기본값이 없어 Enter 만 누르면 다시 묻습니다
       Y -> 적용 후 autofs, sssd 또는 nslcd, chronyd 또는 ntpd 를 재시작
       N -> 일반 인프라는 "auto.appl 을 /root 로 옮겨 둘까요? (Y/N)" (CCC 인프라는 묻지 않음) (-h mv_appl)
  4) dry-run: 노드의 파일은 바꾸지 않고 사이트, VIP 대역, 양식, 바뀔 내용(비밀번호는 가림)을 보여 줌
  5) 요약(대상, 인프라, 사이트별 URI 순서, 노드별 IP·VIP, 양식, 재시작, auto.appl) 과 "적용할까요? (y/N)"
  6) 적용 -> 적용에 성공한(OK, 이미 같은 값) 노드만 체크 -> 실패한 노드는 따로 표시 -> 다음 할 일 안내

출력 예시
  =============================== 적용 요약 ===============================
   계정          : tester
   대상          : /opt/ldap_setting/tester.txt  (3대)
   인프라        : n3  (설정: /opt/ldap_setting/conf/ldap_config.conf)
   서비스 재시작 : 함 (적용이 성공한 노드)
   auto.appl     : /etc/auto.appl 에 바로 적용
   사이트별 (노드 수, URI 순서와 최종 URI, appl 값)
    DSR-B    1대
             URI 순서 : uri3,uri2,uri1  ->  ldap://10.30.0.3/ ldap://10.30.0.2/ ldap://10.30.0.1/
             appl     : storage=n3-dsrb  /appl=/appl_dsrb  /wappl=-
    HPC      1대 (기본 사이트 적용 1대)
             URI 순서 : uri3,uri1,uri2  ->  ldap://10.30.0.3/ ldap://10.30.0.1/ ldap://10.30.0.2/
             appl     : storage=n3-hpc  /appl=/appl_hpc  /wappl=-
    MR       1대
             URI 순서 : uri2,uri1,uri3  ->  ldap://10.30.0.2/ ldap://10.30.0.1/ ldap://10.30.0.3/
             appl     : storage=n3-mr  /appl=/appl_mr  /wappl=/wappl_mr
   노드별 사이트와 IP (VIP 대역 판단)
    svr001                 MR       IP -                                  기본 DNS/NTP
    svr002                 DSR-B    IP -                                  기본 DNS/NTP
    zz1                    HPC      IP -                                  기본 DNS/NTP  <- 자산현황에 없어 기본 사이트 적용
   양식          : 사용 안 함 (기본 방식)
   dry-run 결과  : OK 3대, 이미 같은 값 0대, 실패 0대
  =========================================================================
  위 내용으로 실제 적용할까요? (y/N): y
  (입력: y)
     ...
  =============================== 적용 결과 ===============================
   적용 성공 3대 (OK 3, 이미 같은 값 0), 실패 0대
     ...
  설정 파일  OK 3대, FAIL 0대
  마운트     OK 3대, WARN 0대, 보류 0대, FAIL 0대
  최종 결과  OK 3대, WARN 0대, 보류 0대, FAIL 0대

주의할 점
  - dry-run 에서 실패한 노드가 있으면 빨갛게 보여 주고 계속할지 묻습니다. 계속하면 그 노드는 바뀌지 않거나 다시 실패합니다.
  - 일부 노드가 실패하면 종료 코드는 3 입니다. 성공한 노드는 되돌리지 않습니다 (-rollback 으로 직접 되돌림).
  - Ctrl+C 나 kill 로 멈추면, 적용 도중이었는지에 따라 "노드는 그대로" 또는 "일부 노드가 이미 바뀌었을 수 있음" 이라고 알립니다.
  - 임시 설정 복사본은 권한 700 폴더에만 만들고 끝나면(신호로 멈춰도) 지웁니다. SIGKILL 은 정리할 수 없습니다.
  - 엔진은 SSH 비밀번호를 명령행 인자로 받아 gossh 에 넘기므로 실행 중에는 관리 서버의 프로세스 목록에서 보일 수 있습니다.
    키 인증을 쓰고, 믿을 수 있는 관리 서버에서만 실행하십시오.
  - 실제 LDAP 로그인, id 조회는 확인하지 않습니다. 설정 파일과 /appl 마운트만 확인합니다.

줄마다 인프라 지정 (./<계정>.txt)
  - 한 줄에 "hostname 인프라" 로 쓰면 그 줄은 그 인프라로 설정합니다. 인프라를 적지 않은 줄은 인프라 선택 메뉴에서 고른 인프라를 씁니다.
      node01             <- 메뉴에서 고른 인프라
      node02 nv          <- 인프라 nv
      node03 ccc12       <- CCC 인프라 ccc, 번호 12 (binddn 의 {N} -> 12)
      node04 7           <- 숫자만: 설정에 CCC 인프라가 하나뿐이면 그 인프라, 번호 7
      node05 ccc         <- CCC 인프라 ccc, 번호는 실행할 때 물음
  - 인프라 이름은 설정의 이름과 대소문자까지 같아야 합니다. 같은 이름의 인프라가 있으면 그 인프라가 먼저입니다(예: 인프라 n3 가 있으면 n3 은 n3).
    없는 이름이면 실행을 멈추고 줄 번호와 쓸 수 있는 인프라를 보여 줍니다. 노드는 바꾸지 않습니다.
  - 인프라(와 CCC 번호)가 여럿이면 인프라별로 차례로 실행합니다. 인프라마다 사이트 선택, 재시작 질문, dry-run, 요약, "적용할까요?" 를
    따로 묻고, 마지막에 인프라별 결과를 보여 줍니다. -check 도 인프라별로 체크합니다. -rollback 은 인프라와 상관없이 되돌립니다.
  - 둘째 칸에 IP 를 쓰면 오류입니다. 새 IP 는 -hosts 파일에만 씁니다 (-hosts 파일에는 인프라를 쓰지 않습니다).
EOF
}

help_check() {
	cat <<'EOF'
[-check] 체크만 하기

설명
  노드를 바꾸지 않고, 노드의 설정 파일과 /appl 마운트가 선택한 인프라, 사이트, VIP 대역의 값과 같은지 확인합니다.
  인프라를 추측하지 않고 고른 인프라의 값과만 비교하므로, DNS 나 storage 가 같은 인프라가 있어도 헷갈리지 않습니다.

실행 명령
  $ ./ldap_change.sh -check
  $ LDAPC_USER=kim ./ldap_change.sh -check -hosts hosts.txt

진행 순서
  1) 계정, 대상 확인 -> 인프라 선택(수동 입력도 가능, CCC 는 번호 입력) -> (자산현황에 없는 서버가 있으면 사이트 선택)
     -> 일반 인프라는 auto.appl 위치 선택 (CCC 인프라는 묻지 않고 auto.appl 없음·auto.master 정리를 확인)
       1) /etc/auto.appl   재시작했거나 mv_appl.sh 로 원복한 뒤. /appl 마운트(df)까지 확인
       2) /root/auto.appl  이동만 하고 mv_appl.sh 를 실행하기 전. 파일만 확인하고 마운트는 보류
  2) 노드마다 설정 파일 결과와 마운트 결과를 따로 보여 주고 집계

출력 예시
  [2026-11-30 14:13:05] 체크 실행: 인프라 n3, auto.appl etc
  경고: 자산현황에서 못 찾아 default_site("HPC") 적용 (1대): zz1
  인프라=n3  대상=3대  사이트=DSR-B,HPC,MR  모드=체크 (변경 없음)  auto.appl=/etc/auto.appl
  ----------------------------------------------------------------------
  [DSR-B] 1대 → gossh 전송
  [HPC] 1대 → gossh 전송
  [MR] 1대 → gossh 전송
  svr001           OK    infra=n3 site=MR  dns/ntp=기본  auto.appl: /etc/auto.appl 기준
  svr002           FAIL  다른 파일: /etc/chrony.conf  (infra=n3 site=DSR-B  dns/ntp=기본  auto.appl: /etc/auto.appl 기준)
        /etc/chrony.conf: server(NTP)
  zz1              OK    infra=n3 site=HPC  dns/ntp=기본  auto.appl: /etc/auto.appl 기준  assets.txt 에 없음 → 기본 사이트 HPC 적용

  svr001           마운트 OK    /appl = n3-mr:/appl_mr
  svr002           마운트 OK    /appl = n3-dsrb:/appl_dsrb
  zz1              마운트 OK    /appl = n3-hpc:/appl_hpc
  ----------------------------------------------------------------------
  설정 파일  OK 2대, FAIL 1대
  마운트     OK 3대, WARN 0대, 보류 0대, FAIL 0대
  최종 결과  OK 2대, WARN 0대, 보류 0대, FAIL 1대

주의할 점
  - 종료 코드는 FAIL 이 있으면 3, WARN 과 보류만 있으면 0 입니다 (설정 파일 FAIL 이든 마운트 FAIL 이든 그 노드는 FAIL).
  - 색: 기본 사이트나 이번에 고른 사이트를 적용한 노드, WARN, 보류는 노란색, FAIL 은 빨간색 (화면에만).
  - 마운트가 달라도 /appl 을 강제로 해제하거나 서비스를 재시작하지 않습니다. 노드마다 15초까지만 기다립니다.
  - -check 에서도 수동 입력(설정 추가/일회성 적용/CCC 설정 추가)을 고를 수 있습니다. 저장하지 않고(일회성 적용 또는 '이번만 사용')
    체크한 값은 다음에 체크하려면 같은 값을 다시 입력해야 합니다. '저장'을 고르면 그 인프라가 설정 파일에 추가됩니다.
  - 새 IP 로 재부팅하기 전에 VIP 노드를 체크하려면 -hosts 로 targets.txt 를 주십시오 (-h vip, -h hosts).
  - 양식(@template)을 쓰는 노드는 완성된 내용의 SHA-256 으로 전체를 비교합니다. ldap_check.sh 단독 실행은 양식을 비교하지 않으므로
    양식을 쓰는 노드는 이 -check 로 확인하십시오.
EOF
}

help_rollback() {
	cat <<'EOF'
[-rollback] 가장 최근 백업으로 되돌리기

설명
  적용 때 노드에 남긴 백업 중 가장 최근 시점으로 설정 파일(auto.appl, auto.master 포함)을 되돌립니다. 대기 중이던 auto.appl 이동 파일(/root/auto.appl)과
  mv_appl.sh 도 치웁니다. 인프라는 묻지 않고, 서비스 재시작 여부만 묻습니다.

실행 명령
  $ ./ldap_change.sh -rollback
  $ LDAPC_USER=kim ./ldap_change.sh -rollback -hosts hosts.txt

진행 순서
  1) 계정, 대상 확인
  2) "서비스를 재시작할까요? (Y/N)"  기본값 없음. N 이면 엔진에 -no-restart 를 줍니다 (되돌린 파일은 다음 재시작 때 반영)
  3) 되돌리기 dry-run -> "되돌릴까요? (y/N)" -> 되돌리기 실행

출력 예시
  [2026-11-30 14:13:10] 되돌리기 dry-run (파일은 바꾸지 않음)
  되돌리기(가장 최근 시점)  대상=2대  모드=DRY-RUN (실제 변경 없음)
  ----------------------------------------------------------------------
    svr001                   OK
    svr002                   OK
  ----------------------------------------------------------------------
  OK           2대

  되돌릴까요? (y/N): y
  (입력: y)
  [2026-11-30 14:13:11] 되돌리기 실행
  되돌리기(가장 최근 시점)  대상=2대  모드=적용
  ----------------------------------------------------------------------
    svr001                   OK
    svr002                   OK
  ----------------------------------------------------------------------
  OK           2대

  ★ 되돌리기가 끝났습니다. 대상 서버 중 무작위로 몇 대에 직접 접속해
    설정이 실제로 복원됐는지 반드시 눈으로 확인하십시오.
  [2026-11-30 14:13:11] 되돌리기 종료: 모두 성공

주의할 점
  - -rollback -h 는 되돌리지 않고 도움말만 보여 줍니다 (-h 가 어디에 있든 도움말만 보여 주며, 전체 도움말이 나옵니다).
  - -hosts 파일에 새 IP 가 있어도 되돌리기에는 쓰지 않습니다 (IP 는 VIP 대역 판단에만 쓰이고 되돌리기에는 필요 없음).
  - 되돌린 뒤에는 이전 인프라의 값이 노드에 있으므로, 확인하려면 -check 에서 그 인프라를 고르십시오.
  - 노드에 백업이 없으면 그 노드는 FAIL 이 되고 종료 코드는 3 입니다.
EOF
}

help_hosts() {
	cat <<'EOF'
[-hosts <파일>] 대상 목록을 파일로 지정

설명
  기본 대상 ./<계정>.txt 대신 지정한 파일을 씁니다. 한 줄에 "hostname" 또는 "hostname 새IP" (# 주석, 빈 줄 가능).
  새 IP 는 VIP 대역을 정하는 데 쓰입니다 (재부팅 전이라 노드의 현재 IP 가 아직 옛 IP 일 때). IP 변경 툴이 연계할 때 이 옵션을 씁니다.

실행 명령
  $ ./ldap_change.sh -hosts hosts.txt
  $ ./ldap_change.sh -check -hosts hosts.txt

진행 순서
  1) 파일을 읽어 모두 검사합니다 (형식, hostname, IPv4, 중복). 오류가 있으면 줄 번호와 이유를 보여 주고 노드와 폴더를 건드리지 않고 종료 코드 1
  2) 적용(기본 실행)이면 work/<계정>_<시각>.<무작위>/ 폴더(권한 700)를 만들고 두 파일을 저장합니다 (연계 실행은 <계정>_ip_<시각>.<무작위>)
       <계정>.txt   hostname 만 (gossh -w 용)
       targets.txt  hostname 과 새 IP (다시 실행, 체크용. 새 IP 가 없으면 hostname 만)
  3) 이후는 기본 실행과 같음. 원래 ./<계정>.txt 는 바꾸지 않습니다.

출력 예시
   대상          : /opt/ldap_setting/work/tester_20261130_141248.EkhwpI/targets.txt (원본: /home/admin/hosts.txt)  (3대, 새 IP 포함)
     ...
  $ ls tester_20261130_141248.EkhwpI/
  targets.txt  tester.txt
  $ cat tester_20261130_141248.EkhwpI/targets.txt
  svr001 10.1.10.5
  svr002 10.9.9.9
  svr003
  (권한: 폴더 700, 파일 600)

주의할 점
  - 상대 경로는 이 스크립트를 부른 곳(현재 폴더) 기준입니다. 이전 실행의 targets.txt 를 그대로 -hosts 로 줄 수 있습니다 (새 폴더에 복사).
  - ./<계정>.txt 에 둘째 칸(IP)을 쓰면 오류입니다. 새 IP 는 -hosts 파일에만 씁니다.
  - 가능한 조합: -hosts 와 -check, -rollback, -p 모두 가능. -check 와 -rollback 에 -hosts 를 주면 work 폴더를 만들지 않고 그 파일을 읽기만 합니다.
    -check 와 -rollback 은 함께 쓸 수 없고(종료 코드 2), -hosts 는 한 번만 쓸 수 있습니다.
  - 같은 초에 두 번 실행해도 폴더 이름의 무작위 부분 때문에 겹치지 않습니다. 취소(N)해도 폴더는 남습니다.
EOF
}

help_p() {
	cat <<'EOF'
[-p] SSH 비밀번호 입력

설명
  키 인증이 안 되는 노드에 접속할 때 SSH 비밀번호를 입력받아 gossh 에 씁니다. 모든 엔진 호출(dry-run, 적용, 체크, 되돌리기)에 같은 비밀번호를 씁니다.

실행 명령
  $ ./ldap_change.sh -p
  $ ./ldap_change.sh -check -p

진행 순서
  1) 시작하자마자 "SSH 비밀번호" 를 물음 (/dev/tty, 입력해도 화면에 나오지 않음). 터미널이 없으면 오류로 종료
  2) 이후는 평소와 같음

출력 예시
  SSH 비밀번호 (입력해도 보이지 않습니다): 
  -p : 비밀번호를 입력받았습니다 (어디에도 기록하지 않음)

주의할 점
  - 비밀번호는 LOG, 화면, 파일, 이 스크립트의 인자와 환경변수에 남기지 않습니다. 셸 변수로만 들고 있다가 엔진의 -p 인자로 넘깁니다.
  - 엔진이 gossh 를 실행할 때 비밀번호가 프로세스 목록에 보일 수 있습니다 (엔진의 기존 한계). 되도록 키 인증을 쓰십시오.
  - IP 변경 툴에서 -p 로 시작해 LDAP 로 이어지면 LDAP 툴이 비밀번호를 다시 묻습니다 (둘 사이에 넘기지 않음).
  - 이동 후 안내에 나오는 gossh 명령에는 비밀번호가 없습니다. 비밀번호로 접속하는 노드는 직접 -p 를 붙이십시오.
EOF
}

help_h() {
	cat <<'EOF'
[-h] 도움말

설명
  옵션 목록과 주제별 설명을 보여 줍니다. user 선택, 엔진, 설정 파일 없이도 동작하고 아무것도 실행하지 않습니다.

실행 명령
  $ ./ldap_change.sh -h
  $ ./ldap_change.sh -h check
  $ ./ldap_change.sh -h -check
  $ ./ldap_change.sh -rollback -h

진행 순서
  -h 만 주면 전체 도움말, -h 다음에 옵션 이름(- 는 생략 가능)이나 주제를 주면 그 설명을 보여 줍니다.
  -h 는 명령줄 어디에 있어도 도움말만 보여 줍니다. -h 바로 다음 인자가 주제입니다.

출력 예시 (모르는 주제)
  $ ./ldap_change.sh -h zzz
  [X] 알 수 없는 도움말 주제입니다: zzz
      사용할 수 있는 주제 (./ldap_change.sh -h <주제>, 앞의 - 는 생략 가능):
    옵션  : check  rollback  hosts  p  import-base  preview  h
    주제  : run  manual  site  vip  template  mv_appl  link
  (종료 코드 2)

주의할 점
  - -rollback -h 처럼 다른 옵션 뒤에 -h 를 써도 되돌리지 않고 전체 도움말을 보여 줍니다 (-rollback 설명은 -h rollback).
  - 모르는 주제는 오류와 목록을 보여 주고 종료 코드 2, 도움말을 정상으로 보여 주면 0 입니다.
  - 모르는 옵션(예: -x)은 도움말이 아니라 오류입니다 (종료 코드 2).
EOF
}

help_manual() {
	cat <<'EOF'
[manual] 수동 입력 (설정 추가 / 일회성 적용 / CCC 설정 추가)

설명
  인프라 선택 화면의 저장된 인프라 번호 뒤에 수동 입력 세 항목이 있습니다.
    N+1) 수동 입력 / 설정 추가     : 7단계 화면에서 LDAP, DNS/NTP, VIP, 사이트별 URI 순서와 appl 값을 입력해 저장하거나 이번만 사용
    N+2) 수동 입력 / 일회성 적용   : DNS/NTP(등록된 DNS/NTP 참고 힌트), binddn, bindpw, uri1~3, appl 하나만 입력해 저장 없이 이번만 사용.
                                     모든 노드에 같은 URI 순서(NONE 제외)·같은 appl 을 적용하며 미등록 서버 사이트도 묻지 않음
    N+3) 수동 입력 / CCC 설정 추가 : CCC 전용 인프라(infra.<이름>.kind = ccc, binddn/bindpw 의 {N} 양식, 사이트별 키 없음)를 설정 파일에 저장
  처음 쓰는 사람도 입력할 수 있게 단계, 예시, [필수]/[선택], 빈칸 안내(uri1=MR, uri2=DSR, uri3=HPC·없으면 비움), 미리보기를 보여 줍니다.

실행 명령
  $ ./ldap_change.sh
  (인프라 목록 뒤의 수동 입력 세 항목 중 하나를 고릅니다. -check 에서도 같습니다)

진행 순서
  설정 추가(N+1)      1/7 시작 방법  2/7 LDAP  3/7 기본 DNS/NTP  4/7 VIP  5/7 사이트  6/7 기본 사이트  7/7 최종 확인(y 저장 / n 이번만 사용)
  일회성 적용(N+2)    1/4 LDAP  2/4 DNS/NTP(등록된 DNS/NTP 참고 표시)  3/4 appl  4/4 최종 확인(y 이번만 사용)
  CCC 설정 추가(N+3)  인프라 이름 -> LDAP(binddn 에 {N} 필수) -> 기본 DNS/NTP -> VIP -> (비어 있는 공통 URI 순서) -> 최종 확인(y 저장)
  키: Enter 또는 Tab 다음, Shift-Tab 이전, Esc 이전 단계(첫 단계에서는 취소 확인), Ctrl+C 취소 확인

출력 예시
  [2026-11-30 14:13:16] 수동 입력 화면을 시작합니다 (설정 추가, 화면은 터미널에만 나오며 LOG 에는 남지 않습니다)
     (입력 화면: 입력 내용은 /dev/tty 에만 나오고 LOG 에는 남지 않음)
  수동 입력한 인프라 'man1' 를 설정 파일에 저장했습니다.

주의할 점
  - 화면은 /dev/tty 에만 나오므로 LOG 에 남지 않습니다. bindpw 는 요약, diff, LOG, 엔진의 인자에 나오지 않습니다.
  - 저장하면 설정 파일을 고치지 않고 바로 선택해 적용할 수 있습니다. 공통 URI 순서가 비어 있으면 입력한 순서를 공통 순서로 저장합니다.
  - 일회성 적용(또는 설정 추가의 '이번만 사용')은 권한 600 임시 설정으로 이번 작업만 하고, 끝나면 지웁니다. 나중에 -check 하려면 같은 값을 다시 입력해야 합니다.
  - 설정 추가(N+1)에서 두 번째 사이트부터 mountpoint, wappl_mount 를 비우면 첫 사이트 값을 따라가고, wappl_mount 에 delete 를 입력하면 그 사이트는 /wappl 없음으로 처리합니다.
  - 저장된 CCC 인프라는 목록에 "(CCC)" 로 표시되며, 실행할 때 1~3자리 번호를 입력한 그대로 {N} 에 넣습니다 (1 -> ccc1_search, 123 -> ccc123_search).
  - 종료 코드와 결과 파일의 status/kind 가 서로 맞지 않으면(엔진 오류 등) 노드를 건드리지 않고 중단합니다. 취소하면 인프라 선택으로 돌아갑니다.
  - 화면은 80x24 이상이어야 합니다. NO_COLOR 를 지정하면 색을 쓰지 않습니다.
EOF
}

help_site() {
	cat <<'EOF'
[site] 사이트, URI 순서, appl 값

설명
  사이트는 MR, DSR-B, DSR-C, HPC 4개이고 URI(uri1~uri3)와는 별개입니다. 노드의 사이트는 conf/assets.txt 에서 찾고,
  사이트마다 URI 순서와 storage, /appl, /wappl 값을 따로 적용합니다.

실행 명령
  $ ./ldap_change.sh
  $ ./ldap_change.sh -check

진행 순서
  노드의 사이트를 찾는 순서: 1) assets.txt  2) ev01~ev03 을 뗀 물리 서버 이름
  위 두 곳에 없는 서버가 있으면 인프라 선택 뒤 '모두 같은 사이트 / 서버마다 고르기' 로 이번 실행용 사이트를 고릅니다
  (default_site 가 있으면 Enter=기본값, assets.txt 는 그대로, 일회성 적용은 묻지 않음). 요약과 체크에서 노란색 '이번에 고른 사이트' 로 표시합니다.
  엔진을 직접 실행할 때는 -site-file -> assets.txt(BM 포함) -> 인프라별 default_site -> 공통 default_site 순서입니다.
  URI 순서는 infra.<이름>.site.<사이트>.uri_order -> site.<사이트>.uri_order 순서로 찾습니다(CCC 인프라는 공통 site.<사이트>.uri_order 만 사용).

출력 예시
   사이트별 (노드 수, URI 순서와 최종 URI, appl 값)
    DSR-B    1대
             URI 순서 : uri3,uri2,uri1  ->  ldap://10.30.0.3/ ldap://10.30.0.2/ ldap://10.30.0.1/
             appl     : storage=n3-dsrb  /appl=/appl_dsrb  /wappl=-
    HPC      1대 (기본 사이트 적용 1대)
             URI 순서 : uri3,uri1,uri2  ->  ldap://10.30.0.3/ ldap://10.30.0.1/ ldap://10.30.0.2/
             appl     : storage=n3-hpc  /appl=/appl_hpc  /wappl=-
    MR       1대
             URI 순서 : uri2,uri1,uri3  ->  ldap://10.30.0.2/ ldap://10.30.0.1/ ldap://10.30.0.3/
             appl     : storage=n3-mr  /appl=/appl_mr  /wappl=/wappl_mr

주의할 점
  - 사이트 이름은 대소문자까지 정확히 비교합니다. assets.txt 와 다르면 적용 전에 멈춥니다.
  - 사이트끼리 storage 가 같아도 되며, 체크는 mountpoint 와 URI 순서로 사이트를 구분합니다.
  - 일반 인프라는 노드에 /etc/auto.master 가 있고 /etc/auto.appl 줄이 없으면 "/- /etc/auto.appl" 을 추가합니다(파일이 없으면 만들지 않음).
  - CCC 인프라(infra.<이름>.kind = ccc)는 사이트별 키 없이 공통 URI 순서만 쓰고, 노드의 /etc/auto.appl 을 .bak.<시각> 으로 옮기며 /etc/auto.master 의 /etc/auto.appl 줄을 지웁니다.
  - uri3 이 NONE 이면 URI 순서에서 빼고 2개만 적용합니다.
  - 요약의 URI 순서는 엔진이 실제로 적용할 최종 순서입니다 (설정 파일 양식의 {uri1}~{uri3} 도 이 순서).
EOF
}

help_vip() {
	cat <<'EOF'
[vip] VIP 대역별 DNS/NTP

설명
  노드의 IP 가 인프라에 설정된 VIP 대역(IPv4 CIDR)에 속하면 그 대역의 DNS/NTP 를 기본값 대신 씁니다. URI 와 appl 은 바뀌지 않습니다.
  VIP 설정이 없는 인프라는 IP 를 확인하지 않고 기본 DNS/NTP 를 씁니다.

실행 명령
  $ ./ldap_change.sh -hosts hosts.txt
  $ ./ldap_change.sh -check -hosts hosts.txt

진행 순서
  노드 IP 를 정하는 순서: 1) -hosts 파일의 새 IP  2) 없으면 gossh 로 접속해 접속에 쓰인 노드 쪽 IP 를 읽음 (csh 로그인 셸도 동작)
  3) (사이트, VIP 대역)별로 노드를 묶어 적용  4) IP 를 확인하지 못한 노드는 바꾸지 않고 FAIL
  요약의 노드별 줄에 IP 와 그 출처(대상 파일의 새 IP / 접속에 쓴 노드 IP), 선택된 대역(기본 DNS/NTP, VIP vip1 ...)이 나옵니다.

출력 예시
   노드별 사이트와 IP (VIP 대역 판단)
    svr001                 MR       IP 10.1.10.5 (대상 파일의 새 IP)            VIP vip1
    svr002                 DSR-B    IP 10.9.9.9 (대상 파일의 새 IP)             기본 DNS/NTP
    svr003                 DSR-C    IP 10.1.10.9 (접속에 쓴 노드 IP)            VIP vip1

주의할 점
  - IP 변경 직후에는 노드가 아직 옛 IP 로 동작하므로, 재부팅 전에 단독으로 실행하면 옛 IP 로 대역을 잘못 고를 수 있습니다.
    그래서 연계 실행은 hostname 과 새 IP 를 targets.txt 에 저장하고, 다시 실행하거나 체크할 때 -hosts <targets.txt> 를 쓰도록 안내합니다.
  - IP 를 확인하지 못한 노드가 있으면 그 노드만 FAIL(빨간색)이고 종료 코드는 3 입니다.
  - 대역이 겹치거나 CIDR 이 틀리거나 DNS/NTP 가 없으면 적용 전에 이유를 보여 주고 한 대도 바꾸지 않고 멈춥니다.
EOF
}

help_template() {
	cat <<'EOF'
[template] 설정 파일 양식

설명
  conf/ldap_config.conf 에 @template <파일 경로> [infra=<이름>] ... @end 블록을 쓰면 그 파일 전체를 양식대로 만들어 적용합니다.
  양식이 없으면 기본 방식(필요한 항목만 바꿈)입니다. 적용 순서: 인프라 전용 양식 -> 공통 양식 -> 기본 방식.
  변수: {uri1}~{uri3} {binddn} {bindpw} {dns1}~{dns3} {ntp1}~{ntp3} {storage} {mountpoint} {wappl_mount}

실행 명령
  $ ./ldap_change.sh
  $ ./ldap_change.sh -check

진행 순서
  요약의 "양식으로 전체를 바꾸는 파일" 에 양식을 쓰는 파일이 나옵니다. dry-run 은 같은 값을 쓰는 노드 묶음마다 대표 1대의 diff 를
  보여 주며 기존 파일을 포함해 비밀번호를 모두 가립니다. 체크는 완성된 내용의 SHA-256 으로 전체를 비교하고 다른 파일 이름을 보여 줍니다.

출력 예시
   양식으로 전체를 바꾸는 파일
    /etc/openldap/ldap.conf (n3 전용 양식)
    /etc/resolv.conf (공통 양식)
   dry-run 결과  : OK 2대, 이미 같은 값 0대, 실패 0대
     ...
  [MR] 양식 파일 변경 내용 (대표 노드 svr001, 비밀번호는 **** 로 가림):
      --- /etc/openldap/ldap.conf (현재)
      +++ /etc/openldap/ldap.conf (변경 후)
      @@ -1,3 +1,4 @@
      -# ldap.conf
       BASE dc=example,dc=com
      -URI ldap://old/
      +URI ldap://10.30.0.2/ ldap://10.30.0.1/ ldap://10.30.0.3/
      +binddn uid=svc,ou=user,ou=system,dc=example,dc=com
      +bindpw ****
      --- /etc/resolv.conf (현재)
      +++ /etc/resolv.conf (변경 후)
      @@ -1,2 +1,3 @@
       search example.com
      -nameserver 8.8.8.8
      +nameserver 10.30.1.1
      +nameserver 10.30.1.2

주의할 점
  - 양식을 쓸 수 있는 파일은 9개입니다: /etc/openldap/ldap.conf, /etc/autofs.conf, /etc/autofs_ldap_auth.conf, /etc/sssd/sssd.conf, /etc/nslcd.conf,
    /etc/resolv.conf, /etc/chrony.conf, /etc/ntp.conf, /etc/auto.appl. sudo-ldap.conf 는 쓸 수 없습니다.
  - 양식이 있는 파일은 백업한 뒤 전체를 바꾸므로 양식에 없는 기존 설정은 사라집니다. sssd.conf 등은 노드별 설정을 확인한 뒤 쓰십시오.
  - 모르는 변수, 닫지 않은 블록, 없는 인프라, 같은 범위의 중복 양식은 파일명과 줄 번호를 보여 주고 적용 전에 멈춥니다.
  - 변수가 비면 그 줄의 앞 공백이나 쉼표도 지우고, 줄의 변수가 모두 비면 줄을 뺍니다. {wappl_mount} 가 비면 그 줄을 뺍니다.
  - 완성된 명령이 120KB 를 넘으면 적용 전에 멈춥니다. 예전 엔진은 양식을 읽지 못하므로 새 설정 파일을 예전 엔진과 공유하지 마십시오.
EOF
}

help_mv_appl() {
	cat <<'EOF'
[mv_appl] 재시작 없이 auto.appl 을 /root 로 옮기기

설명
  재시작 질문에 N 을 답하면 "auto.appl 을 /root 로 옮겨 둘까요?" 를 묻습니다. Y 이면 새 auto.appl 은 /root/auto.appl 에 두고
  /etc/auto.appl 은 치우며(기존 파일은 롤백용으로 백업), 나중에 /root/mv_appl.sh 를 실행할 때 원복과 서비스 재시작을 합니다.

실행 명령
  $ ./ldap_change.sh
  (재시작 N, 이동 Y 를 답합니다)

진행 순서
  재시작 Y             /etc/auto.appl 에 바로 적용 + 서비스 재시작.           체크 기준 /etc/auto.appl
  재시작 N + 이동 Y    /root/auto.appl 에 두고 mv_appl.sh 때 재시작.          체크 기준 /root/auto.appl (마운트는 보류)
  재시작 N + 이동 N    /etc/auto.appl 에 적용, 재시작 안 함.                  체크 기준 /etc/auto.appl (마운트가 다르면 WARN)
  이동했다면 끝에 아래 안내를 절대경로와 복사해서 실행할 수 있는 따옴표로 보여 줍니다. 안내된 gossh 명령을 그대로 실행하면
  /root/auto.appl 이 /etc/auto.appl 로 옮겨지고 서비스가 재시작되며 /root/mv_appl.sh 만 지워집니다.

출력 예시
  [2026-11-30 14:12:38] auto.appl 이동 후 할 일
  /etc/auto.appl 이 /root 로 이동되었습니다.
  네트워크 작업이 끝난 뒤 실행하십시오:
    gossh -w /opt/ldap_setting/tester.txt "bash /root/mv_appl.sh"
  원복이 끝나면 /appl 마운트까지 확인하십시오. auto.appl 위치는 /etc/auto.appl 을 선택합니다:
    LDAPC_USER=tester /opt/ldap_setting/ldap_change.sh -check
  적용에 실패한 노드에는 /root/mv_appl.sh 가 없을 수 있습니다 (위 gossh 가 그 노드에서 오류를 냄).
  새 IP 로 재부팅한 뒤에는 대상 파일의 hostname 이 새 IP 로 연결되는지(/etc/hosts 또는 DNS)를 먼저 확인하십시오.

주의할 점
  - 네트워크 작업(IP 변경과 재부팅)이 끝난 뒤에 실행하십시오. 새 IP 로 재부팅한 뒤에는 대상 파일의 hostname 이 새 IP 로 연결되는지 먼저 확인하십시오.
  - 적용에 실패한 노드에는 mv_appl.sh 가 없을 수 있습니다. 원복 후에는 안내된 -check (auto.appl 위치는 /etc/auto.appl)로 /appl 마운트까지 확인하십시오.
  - 이 툴이 만들지 않은 /root/mv_appl.sh 가 있으면 그 노드는 아무것도 바꾸지 않고 FAIL 입니다.
  - 이 툴이 만들지 않은 /root/auto.appl 은 무시하고 진행합니다(바로 적용은 그대로 둠, 이동 방식은 /root/auto.appl.old.<시각> 으로 복사해 둔 뒤 새 파일을 둠).
    이동 방식에서 그 자리가 디렉터리나 심볼릭 링크면 FAIL 입니다.
  - 이동 후 체크에서 /appl 마운트는 보류(노란색)이고 종료 코드는 0 입니다. mv_appl.sh 를 실행한 뒤 다시 체크해야 마운트까지 확인됩니다.
  - scripts/deploy_ldap.sh 는 새 양식, VIP, 이 이동 방식을 지원하지 않습니다. 적용과 체크에는 이 스크립트를 쓰십시오.
EOF
}

help_link() {
	cat <<'EOF'
[link] IP 변경 툴(ip_change.sh)과 연계

설명
  ip_change.sh 위쪽의 ldap_change_tool 에 이 스크립트의 절대경로를 적으면, IP 적용이 끝난 뒤 결과가 OK 인 노드(OK (already) 포함)만
  "LDAP 변경도 이어서 진행할까요? (y/N)" 로 이어서 진행합니다. 이 스크립트는 IP 툴을 부르지 않습니다.

실행 명령
  $ ./ldap_change.sh -hosts hosts.txt
  (ip_change.sh 가 하는 호출과 같은 형태입니다. 사람이 직접 쓸 때도 같습니다)

진행 순서
  1) ip_change.sh 가 OK 노드의 "hostname 새IP" 를 임시 파일에 저장하고 LDAPC_USER=<계정> LDAPC_FROM_IP=1 로 이 스크립트를 -hosts <임시 파일> 로 실행
  2) 이 스크립트는 work/<계정>_ip_<시각>.<무작위>/ 에 <계정>.txt(hostname 만), targets.txt(새 IP 포함)를 저장 (원래 ./<계정>.txt 는 그대로)
  3) 재시작 질문 앞에 "재부팅 전에 재시작하면 인증과 autofs 가 멈출 수 있다" 는 경고를 보여 줌. 노드는 기존 IP 로 접속해 적용하고 VIP 대역은 새 IP 로 판단
  4) 끝나면 ip_change.sh 가 종료 코드를 정리: IP 가 실패했으면 IP 종료 코드, 아니면 LDAP 종료 코드. LDAP 이 실패하면 IP 는 되돌리지 않고
     targets.txt 로 다시 실행하는 명령을 보여 줌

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
  [!] IP 변경 연계 실행입니다. 노드는 아직 기존 IP 로 동작 중이고 새 IP 는 재부팅 때 적용됩니다.
      지금 서비스를 재시작하면 기존 네트워크에서 새 LDAP/DNS/NTP 서버에 연결하지 못해
      인증과 autofs 가 멈출 수 있습니다. 재부팅 전에는 보통 N(재시작 안 함)을 고르십시오.
     ...
  [2026-11-30 14:13:51] LDAP 변경 종료 (종료 코드 0)

주의할 점
  - 연계용 환경변수: LDAPC_USER(계정), LDAPC_FROM_IP(연계 실행임: 경고 표시와 폴더 이름 <계정>_ip_...), LDAPC_LINK_OUT(만든 targets.txt 경로를 적을 파일),
    LDAPC_COLOR(IP 툴 화면이 터미널일 때 색 유지). 직접 실행할 때는 쓰지 마십시오.
  - IP 툴에 -p 를 줬다면 이 스크립트에도 -p 가 가고 비밀번호는 다시 입력합니다 (둘 사이에 넘기지 않음).
  - 재부팅 전에 이 스크립트를 다시 실행하거나 체크할 때는 -hosts <targets.txt> 를 쓰십시오 (옛 IP 로 VIP 대역을 잘못 고르지 않게).
  - 같은 폴더 안에서 ip_change.sh 와 이 스크립트를 따로 설치해도 됩니다. ldap_change_tool 에는 절대경로를 적으십시오.
EOF
}

help_import_base() {
	cat <<'EOF'
[--import-base] 표준본 불러오기

설명
  운영 노드에서 실제로 쓰는 설정 파일을 읽어 conf/base/ 아래에 '표준본' 으로 저장합니다. 노드는 읽기만 하고 바꾸지 않습니다.
  표준본은 설정 파일 미리보기(-h preview)가 RHEL 버전별로 노드에 써질 전체 파일을 보여 주는 바탕입니다.
    RHEL 8·9 노드 : 공통 파일 5개(/etc/openldap/ldap.conf, /etc/autofs.conf, /etc/autofs_ldap_auth.conf, /etc/resolv.conf, /etc/auto.appl)
                    와 /etc/sssd/sssd.conf, /etc/chrony.conf    -> conf/base/common/, conf/base/el8/
    RHEL 6·7 노드 : /etc/nslcd.conf, /etc/ntp.conf              -> conf/base/el7/  (RHEL 8·9 노드를 주지 않으면 공통 파일도 이 노드에서 읽음)
  도구가 관리하는 값(URI, binddn, bindpw, DNS, NTP, storage, mountpoint)은 {uri1}, {binddn}, {bindpw} 같은 변수로 바꿔 저장하므로
  옛 bindpw 가 파일에 남지 않습니다. 같은 묶음의 이전 표준본은 conf/base/<묶음>.bak.<시각> 으로 옮겨 둡니다.

실행 명령
  $ ./ldap_change.sh --import-base svr001 -
  $ ./ldap_change.sh --import-base svr001 - -p
  (인프라 선택 화면의 '표준본 불러오기' 항목으로도 같은 일을 묻는 대로 답하며 할 수 있습니다)

진행 순서
  1) 노드 이름을 RHEL 8·9, RHEL 6·7 순서로 줍니다. 한쪽만 하려면 그쪽에 - 를 쓰고, 둘 다 - 이거나 같은 노드일 수는 없습니다.
     --import-base 는 계정 선택과 대상 목록(<계정>.txt) 없이 바로 실행하고 LOG 를 남기지 않습니다. 접속 방식은 gossh 설정(키 또는 -p)을 따릅니다.
  2) 노드마다 OS 버전(RHEL 8·9 / 6·7)이 맞는지 확인합니다. 하나라도 틀리거나 접속하지 못하면 아무것도 저장하지 않습니다.
  3) 파일마다 저장(초록), 없음(노란색: 노드에 없어 건너뜀), 오류(빨간색)를 보여 주고, 묶음마다 개수를 요약합니다.
  4) 인프라 선택 화면의 항목은 RHEL 8·9 노드, RHEL 6·7 노드 이름을 묻고(Enter=건너뜀, 둘 다 비우면 취소) "y/N" 으로 확인한 뒤 실행합니다.

출력 예시
  $ ./ldap_change.sh --import-base svr001 -
  [2026-11-30 14:13:01] 표준본 불러오기: RHEL 8·9 노드=svr001, RHEL 6·7 노드=-
  표준본 불러오기: 저장 위치=/opt/ldap_setting/conf/base
    노드 RHEL 8·9 svr001                   확인됨 (RHEL 8)
    공통    /etc/openldap/ldap.conf            저장 (변수 5개)
    공통    /etc/autofs.conf                   저장 (변수 3개)
    공통    /etc/autofs_ldap_auth.conf         없음 — 노드에 없어 건너뜀
    공통    /etc/resolv.conf                   저장 (변수 3개)
    공통    /etc/auto.appl                     저장 (변수 2개)
    묶음 공통    저장 4, 없음 1, 오류 0
    RHEL 8·9 /etc/sssd/sssd.conf                저장 (변수 5개)
    RHEL 8·9 /etc/chrony.conf                   저장 (변수 3개)
    묶음 RHEL 8·9 저장 2, 없음 0, 오류 0
  결과: 완료
  (종료 코드 0)

주의할 점
  - 종료 코드: 0 전부 성공(없는 파일은 성공으로 봄), 1 노드 확인 실패 또는 그 밖의 오류, 2 잘못된 옵션이나 설정 파일 폴더 없음(엔진도 2),
    3 일부 파일만 저장 실패(저장 못 한 파일은 이전 표준본이 있으면 그대로 둡니다).
  - 표준본에는 노드의 bindpw, URI, binddn 같은 원래 값이 남지 않습니다(변수로 바뀜). 그래도 conf/base/ 는 권한 700/600 으로 두십시오.
  - 표준본이 없어도 수동 입력과 미리보기는 쓸 수 있지만, 미리보기에 도구가 바꾸는 줄만 보이고 '표준본 없음 — 불러오기 필요' 로 안내합니다.
  - 엔진은 SSH 비밀번호를 명령행 인자로 받아 gossh 에 넘기므로 실행 중에는 프로세스 목록에서 보일 수 있습니다. 키 인증을 권장합니다.
EOF
}

help_preview() {
	cat <<'EOF'
[--preview] 설정 파일 미리보기

설명
  저장된 인프라 하나에 대해 사이트마다 노드에 써질 설정 파일 9개를 한 화면에서 미리 봅니다(노드에 접속하지 않음).
    공통: /etc/openldap/ldap.conf, /etc/autofs.conf, /etc/autofs_ldap_auth.conf, /etc/resolv.conf, /etc/auto.appl
    RHEL 8·9: /etc/sssd/sssd.conf, /etc/chrony.conf     RHEL 6·7: /etc/nslcd.conf, /etc/ntp.conf
  파일 하나의 내용은 이 순서로 정합니다: 인프라 전용 @template(infra=이름) > 공통 @template > 표준본(참고용: 실제 적용은 '정해진 줄만 바뀜' 이라고 표시)
  > 표준본 없음(도구가 바꾸는 줄만 보여 주고 '표준본 없음 — 불러오기 필요' 로 안내). 표준본은 --import-base 로 불러옵니다(-h import-base).
  CCC 인프라는 binddn, bindpw 의 {N} 을 그대로 보여 주고 auto.appl 은 쓰지 않습니다(백업 후 제거). bindpw 는 이 화면에서는 그대로 보입니다.
  화면에서 e 로 파일의 공통 @template 을 vim 으로 고칠 수 있습니다. 공통 양식이 바뀌어 모든 인프라에 영향을 주므로 경고를 보여 주고,
  저장하면 설정 파일을 바로 고치고 .bak 으로 백업합니다. 인프라 전용 양식이 있는 인프라는 계속 그 양식이 우선합니다.
  화면에서 i 는 고른 파일 하나, I 는 9개 모두를 운영 노드에서 읽어 표준본으로 저장합니다(--import-base 와 같은 규칙).
  RHEL 8·9 파일은 RHEL 8·9 노드를, RHEL 6·7 파일은 RHEL 6·7 노드를 묻고, 공통 파일 하나는 어느 쪽 노드에서 읽을지 먼저 고릅니다.
  I 는 두 노드를 묻고 한쪽은 비워 건너뛸 수 있습니다. 기존 표준본과 다르면 저장하기 전에 바뀐 줄(예전 → 새)을 보여 주고 y 로 저장합니다.

화면 키
  위/아래(↓/↑) 또는 Tab/Shift+Tab  파일 고르기      Enter  펼침/접기 (한 번에 한 파일. 펼친 채로 위/아래로 옮기면 옮겨 간 파일이 펼쳐짐)
  PgUp/PgDn, Home/End  펼친 내용 보기            좌/우  사이트 바꾸기      e  양식 편집
  i  이 파일 불러오기      I  모두 불러오기      Esc  나가기

실행 명령
  $ ./ldap_change.sh --preview n3
  (인프라 선택 화면의 '설정 파일 미리보기' 항목은 인프라를 고른 뒤 같은 화면을 띄우고, Esc 로 닫으면 인프라 선택으로 돌아갑니다.
   수동 입력 화면에서도 미리보기 단계에서 같은 화면을 볼 수 있습니다)

진행 순서
  1) 인프라 이름을 줍니다. 설정에 없으면 정의된 인프라를 알려 주고 종료 코드 1 로 끝납니다(노드에 접속하지 않음).
  2) 터미널(/dev/tty)에 미리보기 화면이 뜹니다. 화면은 LOG 에 남지 않습니다. 80x24 이상이어야 합니다.
  3) 표준본(conf/base/)이 없으면 화면에 들어가기 전에 노란색 한 줄로 알립니다.

출력 예시
  $ ./ldap_change.sh --preview nosuch
  표준본이 없습니다 — --import-base 로 불러오면 미리보기에 전체 파일이 보입니다
  오류: 인프라 "nosuch" 가 설정에 없습니다. 정의된 인프라: n3, nv
  (종료 코드 1)
  (표준본이 없으면 위 노란색 한 줄을 먼저 보여 줍니다. 인프라가 있으면 이어서 미리보기 화면이 터미널에 뜹니다)

주의할 점
  - --preview 는 -p, -check, -rollback, -hosts 와 함께 쓸 수 없고 계정 선택, 대상 목록, 자산현황이 필요 없습니다.
  - e 로 고친 공통 양식은 설정 파일(conf/ldap_config.conf)에 바로 저장됩니다(.bak 백업). 저장 전에 바뀐 줄과 적용 범위를 보여 줍니다.
  - i/I 는 gossh 로 노드에 접속해 읽기만 합니다. --preview 는 -p 를 받지 않으므로 키 인증 노드에 쓰십시오
    (-p 로 시작한 실행의 인프라 선택 화면 미리보기에서는 그 비밀번호를 씁니다). 노드 OS 가 맞지 않거나 읽지 못하면 저장하지 않습니다.
  - ssh 로 실행할 때는 ssh -t 를 쓰십시오(터미널이 없으면 종료 코드 1).
EOF
}

show_help() {
	local t=${1:-}
	t=${t#-}; t=${t#-}
	case "$t" in
		"") help_general ;;
		h|help) help_h ;;
		check) help_check ;;
		rollback) help_rollback ;;
		hosts) help_hosts ;;
		p) help_p ;;
		import-base) help_import_base ;;
		preview) help_preview ;;
		run) help_run ;;
		manual) help_manual ;;
		site) help_site ;;
		vip) help_vip ;;
		template) help_template ;;
		mv_appl) help_mv_appl ;;
		link) help_link ;;
		*)
			printf '%s\n' "[X] 알 수 없는 도움말 주제입니다: $1"
			echo "    사용할 수 있는 주제 (./ldap_change.sh -h <주제>, 앞의 - 는 생략 가능):"
			help_topics_line
			return 2 ;;
	esac
	return 0
}

if [[ -n ${show_help_and_exit:-} ]]; then
	show_help "$help_topic"
	exit $?
fi

###############################################################################
# 옵션 해석 (모르는 옵션과 맞지 않는 조합은 종료 코드 2)
###############################################################################
MODE=apply          # apply | check | rollback
HOSTS_ARG=""
USE_P=0
BASE_OP=""; BASE_EL8=""; BASE_EL7=""; BASE_INFRA=""   # --import-base / --preview
bad_usage() {
	err "[X] $1"
	err "    사용할 수 있는 옵션: -check  -rollback  -hosts <파일>  -p  --import-base <노드> <노드>  --preview <인프라>  -h [옵션 또는 주제]"
	err "    자세한 설명: ./ldap_change.sh -h"
	exit 2
}
set -- "${ARGS[@]}"
while [[ $# -gt 0 ]]; do
	case "$1" in
		-check|--check)
			[[ $MODE == rollback ]] && bad_usage "-check 와 -rollback 은 함께 쓸 수 없습니다."
			MODE=check ;;
		-rollback|--rollback)
			[[ $MODE == check ]] && bad_usage "-check 와 -rollback 은 함께 쓸 수 없습니다."
			MODE=rollback ;;
		-hosts|--hosts)
			[[ $# -lt 2 || -z $2 ]] && bad_usage "-hosts 에는 파일 경로가 필요합니다."
			[[ -n $HOSTS_ARG ]] && bad_usage "-hosts 는 한 번만 쓸 수 있습니다."
			HOSTS_ARG=$2; shift ;;
		-p|--p) USE_P=1 ;;
		-import-base|--import-base)
			[[ -n $BASE_OP ]] && bad_usage "--import-base 와 --preview 는 함께 쓸 수 없고 한 번만 쓸 수 있습니다."
			[[ $# -lt 3 || -z $2 || -z $3 ]] && bad_usage "--import-base 에는 RHEL 8·9 노드와 RHEL 6·7 노드가 필요합니다 (한쪽만 하려면 그쪽에 - 를 쓰십시오)."
			for nm in "$2" "$3"; do
				[[ $nm == -* && $nm != "-" ]] && bad_usage "--import-base 의 노드 이름은 - 로 시작할 수 없습니다 (옵션이 빠진 것은 아닌지 확인하십시오): $nm"
			done
			BASE_OP=import; BASE_EL8=$2; BASE_EL7=$3; shift 2 ;;
		-preview|--preview)
			[[ -n $BASE_OP ]] && bad_usage "--import-base 와 --preview 는 함께 쓸 수 없고 한 번만 쓸 수 있습니다."
			[[ $# -lt 2 || -z $2 ]] && bad_usage "--preview 에는 인프라 이름이 필요합니다."
			[[ $2 == -* ]] && bad_usage "--preview 의 인프라 이름은 - 로 시작할 수 없습니다 (옵션이 빠진 것은 아닌지 확인하십시오): $2"
			BASE_OP=preview; BASE_INFRA=$2; shift ;;
		*) bad_usage "알 수 없는 옵션 또는 인자입니다: $1" ;;
	esac
	shift
done
if [[ -n $BASE_OP ]]; then
	[[ $MODE != apply || -n $HOSTS_ARG ]] && bad_usage "--import-base, --preview 는 -check, -rollback, -hosts 와 함께 쓸 수 없습니다."
	if [[ $BASE_OP == import ]]; then
		[[ $BASE_EL8 == "-" ]] && BASE_EL8=""
		[[ $BASE_EL7 == "-" ]] && BASE_EL7=""
		[[ -z $BASE_EL8 && -z $BASE_EL7 ]] && bad_usage "--import-base 에는 노드가 하나 이상 필요합니다 (둘 다 - 일 수 없음)."
		for nm in "$BASE_EL8" "$BASE_EL7"; do
			[[ -z $nm || $nm =~ ^[A-Za-z0-9._-]+$ ]] || bad_usage "노드 이름은 영문, 숫자, . _ - 만 쓸 수 있습니다: $nm"
		done
		[[ $BASE_EL8 == "$BASE_EL7" ]] && bad_usage "RHEL 8·9 노드와 RHEL 6·7 노드에 같은 노드를 줄 수 없습니다: $BASE_EL8"
	else
		[[ $USE_P -eq 1 ]] && bad_usage "--preview 는 노드에 접속하지 않으므로 -p 와 함께 쓸 수 없습니다."
		[[ $BASE_INFRA =~ ^[A-Za-z0-9_-]+$ ]] || bad_usage "인프라 이름이 올바르지 않습니다: $BASE_INFRA"
	fi
fi
# -hosts 의 상대 경로는 이 스크립트를 부른 곳(실행 위치) 기준이다. 위에서 스크립트 폴더로 옮겼으므로 되돌려 해석한다.
if [[ -n $HOSTS_ARG && $HOSTS_ARG != /* ]]; then
	HOSTS_ARG="$orig_pwd/$HOSTS_ARG"
fi

###############################################################################
# 필요한 파일을 모두 확인 (질문을 하기 전에)
###############################################################################
find_engine() {
	local os_major="" want c
	if [[ -n ${LDAPC_ENGINE:-} ]]; then
		ENGINE=$LDAPC_ENGINE
		return 0
	fi
	if [[ -r /etc/os-release ]]; then
		os_major=$(sed -n 's/^VERSION_ID="\{0,1\}\([0-9][0-9]*\).*/\1/p' /etc/os-release | head -1)
	fi
	if [[ -z $os_major && -r /etc/redhat-release ]]; then
		os_major=$(sed -n 's/.*release \([0-9][0-9]*\).*/\1/p' /etc/redhat-release | head -1)
	fi
	want=os8
	[[ -n $os_major && $os_major -le 6 ]] && want=os6
	for c in "$script_dir/bin/ldap-config-engine_$want" "$script_dir/bin/ldap-config-engine"; do
		if [[ -f $c ]]; then ENGINE=$c; return 0; fi
	done
	ENGINE="$script_dir/bin/ldap-config-engine_$want"
	return 1
}

PRE_ERR=0
pre_fail() { err "[X] $*"; PRE_ERR=1; }
find_engine || pre_fail "엔진을 찾을 수 없습니다: $ENGINE (bin/ldap-config-engine_os6, _os8 또는 setup.sh 로 만든 bin/ldap-config-engine). LDAPC_ENGINE=<경로> 로 지정할 수도 있습니다."
if [[ -f $ENGINE && ! -x $ENGINE ]]; then
	pre_fail "엔진에 실행 권한이 없습니다: $ENGINE  (chmod +x 하십시오)"
elif [[ -x $ENGINE ]]; then
	ENGINE_HELP=$("$ENGINE" -h 2>&1)
	for flag in -show-sites -appl-mode -check-script -manual-input -manual-kind -ccc-num -list-unknown-hosts -site-file -import-base -preview-infra -mask-secret; do
		[[ $ENGINE_HELP == *"$flag"* ]] || { pre_fail "엔진이 $flag 를 지원하지 않는 예전 버전입니다: $ENGINE  (setup.sh 로 다시 빌드하십시오)"; break; }
	done
fi
GOSSH="${GOSSH:-gossh}"
[[ $BASE_OP == preview ]] || command -v "$GOSSH" >/dev/null 2>&1 || pre_fail "gossh 를 찾을 수 없습니다 ($GOSSH). PATH 에 없으면 GOSSH=/usr/local/bin/gossh 처럼 절대경로로 지정하십시오."
[[ -f $CONF_FILE ]] || pre_fail "설정 파일이 없습니다: $CONF_FILE  (conf/ldap_config.conf.sample 을 복사해 채우십시오)"
# 자산현황은 되돌리기만 시작 전에 확인한다. 실행·체크는 인프라를 고른 뒤 확인해, 수동 입력의 최종 확인(설정 파일 미리보기, i/I)까지는 자산현황과 상관없이 갈 수 있게 한다.
[[ -n $BASE_OP || $MODE != rollback || -f $ASSETS_FILE ]] || pre_fail "자산현황 파일이 없습니다: $ASSETS_FILE  (\"hostname site\" 형식, 탭 또는 공백 구분, conf/assets.txt.sample 참고)"
CHECK_SCRIPT=""
if [[ $MODE != rollback && -z $BASE_OP ]]; then
	[[ -n $ldap_check_dir ]] && CHECK_SCRIPT="$ldap_check_dir/ldap_check.sh" || CHECK_SCRIPT="$script_dir/../ldap_check/ldap_check.sh"
	[[ -f $CHECK_SCRIPT ]] || pre_fail "체크 스크립트를 찾을 수 없습니다: $CHECK_SCRIPT  (ldap_check 폴더를 함께 설치하거나 위쪽의 ldap_check_dir 를 채우십시오)"
	[[ -f $CHECK_SCRIPT ]] && CHECK_SCRIPT=$(cd "$(dirname "$CHECK_SCRIPT")" && printf '%s/%s' "$PWD" "$(basename "$CHECK_SCRIPT")")
fi
if [[ -n $HOSTS_ARG && ! -f $HOSTS_ARG ]]; then
	pre_fail "-hosts 파일을 찾을 수 없습니다: $HOSTS_ARG"
elif [[ -n $HOSTS_ARG && ! -r $HOSTS_ARG ]]; then
	pre_fail "-hosts 파일을 읽을 수 없습니다: $HOSTS_ARG"
fi
[[ $PRE_ERR -eq 0 ]] || exit 1
if [[ $USE_P -eq 1 ]] && ! ( : </dev/tty ) 2>/dev/null; then
	err "[X] -p 는 비밀번호를 입력받을 터미널이 필요합니다."
	exit 1
fi

###############################################################################
# 작업 계정 선택
###############################################################################
# 질문은 /dev/tty 에서 읽는다 (stdout 이 tee 로 가도 동작). 터미널이 없으면 stdin.
# 입력이 끝났으면(EOF) 1 을 돌려준다. 답은 ANSWER 에 담고 화면(로그)에 "(입력: ...)" 으로 남긴다.
ask_line() {
	ANSWER=""
	printf '%s' "$1"
	if ( : </dev/tty ) 2>/dev/null; then
		IFS= read -r ANSWER </dev/tty || { echo; return 1; }
	else
		IFS= read -r ANSWER || { echo; return 1; }
	fi
	echo "(입력: ${ANSWER})"
	return 0
}
die_eof() {
	err "[X] 입력이 끝났습니다(터미널 없음 또는 EOF). 아무것도 바꾸지 않고 멈춥니다."
	exit 1
}

# 표준본(conf/base/{common,el8,el7})에 파일이 하나도 없으면 노란색 한 줄로 알린다. BASE_MENU_NO 는 인프라 선택 화면의 '표준본 불러오기' 번호
BASE_MENU_NO=""
base_notice() {
	local d
	d=$(dirname "$CONF_FILE")/base
	[[ -n $(find "$d/common" "$d/el8" "$d/el7" -type f -print -quit 2>/dev/null) ]] && return 0
	if [[ -n $BASE_MENU_NO ]]; then
		warn "표준본이 없습니다 — 메뉴 ${BASE_MENU_NO} 또는 --import-base 로 불러오면 미리보기에 전체 파일이 보입니다"
	else
		warn "표준본이 없습니다 — --import-base 로 불러오면 미리보기에 전체 파일이 보입니다"
	fi
}

# 표준본 묶음 이름(엔진의 common, el8, el7)을 화면용 이름으로
base_group_label() {
	case $1 in common) echo "공통" ;; el8) echo "RHEL 8·9" ;; el7) echo "RHEL 6·7" ;; *) echo "$1" ;; esac
}

# 표준본 불러오기(엔진 -import-base): $1=RHEL 8·9 노드, $2=RHEL 6·7 노드(없으면 빈 문자열).
# 엔진 종료 코드는 IMP_RC, 파일 결과 줄(BASE|)이 있었으면 IMP_LINES=1. 결과 줄은 사람이 읽기 좋게 바꿔 보인다(저장=초록, 없음=노란색, 오류=빨간색).
IMP_RC=0; IMP_LINES=0
import_base_run() {
	local out line tag a b c d e f
	local -a args=(-import-base -config "$CONF_FILE" -gossh "$GOSSH")
	[[ -n ${PW:-} ]] && args+=(-p "$PW")
	[[ -n $1 ]] && args+=(-base-el8 "$1")
	[[ -n $2 ]] && args+=(-base-el7 "$2")
	IMP_LINES=0
	out=$("$ENGINE" "${args[@]}" 2>&1)
	IMP_RC=$?
	while IFS= read -r line; do
		line=${line%$'\r'}
		case $line in
			BASENODE\|*)
				IFS='|' read -r tag a b c d <<<"$line"
				if [[ $c == OK ]]; then
					printf '  노드 %-9s %-24s %s확인됨 (%s)%s\n' "$(base_group_label "$a")" "$b" "$C_GRN" "$d" "$C_RST"
				else
					printf '  노드 %-9s %-24s %s오류 — %s%s\n' "$(base_group_label "$a")" "$b" "$C_RED" "$d" "$C_RST"
				fi ;;
			BASE\|*)
				IFS='|' read -r tag a b c d <<<"$line"
				IMP_LINES=1
				case $c in
					SAVED) e=$C_GRN ;;
					MISSING) e=$C_YEL ;;
					*) e=$C_RED ;;
				esac
				printf '  %s%-9s %-34s %s%s\n' "$e" "$(base_group_label "$a")" "$b" "$d" "$C_RST" ;;
			BASEGROUP\|*)
				IFS='|' read -r tag a b c d e f <<<"$line"
				printf '  묶음 %-9s 저장 %s, 없음 %s, 오류 %s' "$(base_group_label "$a")" "${c#saved=}" "${d#missing=}" "${e#fail=}"
				[[ ${f#backup=} != "-" ]] && printf '  (이전 표준본: %s)' "${f#backup=}"
				echo ;;
			오류:*|경고:*) printf '%s%s%s\n' "$C_RED" "$line" "$C_RST" ;;
			결과:\ 완료*) printf '%s%s%s\n' "$C_GRN" "$line" "$C_RST" ;;
			결과:*) printf '%s%s%s\n' "$C_RED" "$line" "$C_RST" ;;
			*) [[ -n $line ]] && printf '%s\n' "$line" ;;
		esac
	done <<<"$out"
	return 0
}

# 설정 파일 미리보기(엔진 -preview-infra): $1=인프라. 엔진 종료 코드는 PV_RC. 화면은 엔진이 /dev/tty 에 직접 띄운다.
# 미리보기에서 e 로 공통 양식을 고치면 설정 파일(CONF_FILE)이 바뀐다(엔진이 경고, 확인, 백업을 한다).
# i/I 로 표준본을 불러오면 conf/base/ 가 바뀐다(엔진이 gossh 로 노드에 접속해 읽기만 한다).
PV_RC=0
preview_run() {
	local pid
	local -a args=(-preview-infra "$1" -config "$CONF_FILE" -gossh "$GOSSH")
	[[ -n ${PW:-} ]] && args+=(-p "$PW")
	base_notice
	"$ENGINE" "${args[@]}" &
	pid=$!
	wait "$pid"
	PV_RC=$?
}

# SSH 비밀번호를 가려서 입력받아 PW 에 둔다 (-p)
read_ssh_pw() {
	printf '%s' "SSH 비밀번호 (입력해도 보이지 않습니다): " >/dev/tty
	IFS= read -r -s PW </dev/tty
	echo >/dev/tty
	if [[ -z $PW ]]; then err "[X] 비밀번호가 비어 있습니다."; exit 1; fi
	echo "-p : 비밀번호를 입력받았습니다 (어디에도 기록하지 않음)"
}

###############################################################################
# --import-base, --preview: 계정, 대상 목록 없이 바로 실행하고 끝낸다 (LOG 는 남기지 않음)
###############################################################################
if [[ -n $BASE_OP ]]; then
	PW=""
	[[ $USE_P -eq 1 ]] && read_ssh_pw
	if [[ $BASE_OP == import ]]; then
		echo
		log "표준본 불러오기: RHEL 8·9 노드=${BASE_EL8:--}, RHEL 6·7 노드=${BASE_EL7:--}"
		import_base_run "$BASE_EL8" "$BASE_EL7"
		case $IMP_RC in
			0) exit 0 ;;
			1) [[ $IMP_LINES -eq 1 ]] && exit 3; exit 1 ;;
			2) exit 2 ;;
			*) exit 1 ;;
		esac
	fi
	preview_run "$BASE_INFRA"
	[[ $PV_RC -eq 0 ]] && exit 0
	exit 1
fi

user() {
	user=""
	if [[ -n ${LDAPC_USER:-} && $LDAPC_USER =~ ^[A-Za-z0-9._-]+$ ]]; then
		user=$LDAPC_USER
		echo "user : ${user} (LDAPC_USER)"
		return 0
	fi
	[[ -n ${LDAPC_USER:-} ]] && warn "[!] LDAPC_USER 가 올바르지 않아 메뉴로 진행합니다"
	if [[ -z $user_route || ! -f $user_route/info_mn.sh || ! -f $user_route/info.sh ]]; then
		err "[X] 계정 선택 메뉴를 쓸 수 없습니다. (user_route='${user_route}')"
		err "    LDAPC_USER=<계정> ./ldap_change.sh 로 지정하거나, 스크립트 위쪽의 user_route 를 채우십시오."
		return 1
	fi
	bash "$user_route/info_mn.sh"
	ask_line "Input Number: " || die_eof
	user=$(bash "$user_route/info.sh" "$ANSWER")
}
user
[[ -z $user ]] && { err "[X] user 값이 없습니다 (user 함수 확인)"; exit 1; }
if [[ ! $user =~ ^[A-Za-z0-9._-]+$ ]]; then
	err "[X] user 값이 올바르지 않습니다: '${user}' (영문/숫자/. _ - 만 허용)"
	exit 1
fi

###############################################################################
# 화면 출력을 LOG/${user}.log 에도 남김 (파일에는 색상 코드 제거, 권한 600)
###############################################################################
mkdir -p LOG || { err "[X] LOG 폴더를 만들 수 없습니다"; exit 1; }
LOGFILE="LOG/${user}.log"
: >>"$LOGFILE" && chmod 600 "$LOGFILE" || { err "[X] $LOGFILE 을 쓸 수 없습니다"; exit 1; }
# tee 와 sed 는 Ctrl+C 를 무시하게 띄운다. 그래야 Ctrl+C 로 중단할 때 마지막 안내(노드가 바뀌었을 수 있음)가 화면과 LOG 에 남는다.
trap '' INT QUIT
exec > >(tee >(sed -u -E 's/\x1b\[[0-9;?]*[A-Za-z]//g' >>"$LOGFILE")) 2>&1

# 비밀이 들어갈 수 있는 임시 파일(설정 복사본 등)은 모두 이 폴더 안에만 만들고 끝날 때 지운다 (권한 700)
TMPD=$(mktemp -d) || { err "[X] 임시 폴더를 만들 수 없습니다"; exit 1; }
chmod 700 "$TMPD"
STAGE=prepare   # prepare -> dryrun -> apply -> check (apply 부터는 노드가 이미 바뀌었을 수 있음)
PW=""
ONCE=0
MANUAL_SAVED=0   # 수동 입력으로 설정 파일에 새 인프라를 저장했으면 1 (자산현황 오류로 멈출 때 안내)
ONCE_FLAT=0
IS_CCC=0
CCC_NUM=""
CCC_ACCT=""
SITE_FILE=""
PICKED_SITES_SUMMARY=""
cleanup() {
	rm -rf "$TMPD"
	sleep 0.5   # tee 가 남은 출력을 다 내보낼 시간을 조금 줌
}
kill_jobs() {
	local p
	for p in $(jobs -p 2>/dev/null); do
		kill -TERM -- "-$p" 2>/dev/null
		kill -TERM "$p" 2>/dev/null
	done
}
on_signal() {
	trap - INT TERM HUP QUIT
	exec 2>/dev/null   # 중단된 작업을 bash 가 "Terminated" 로 알리는 줄을 화면과 LOG 에 남기지 않음
	kill_jobs
	echo
	case $STAGE in
	groups)
		if [[ -n $(groups_applied) ]]; then
			printf '%s%s%s\n' "$C_RED" "[!] $1 로 인프라별 실행을 중단했습니다. 적용을 시작한 인프라:$(groups_applied). 그 노드들은 이미 바뀌었을 수 있습니다." "$C_RST"
			printf '%s%s%s\n' "$C_RED" "    상태 확인: LDAPC_USER=${user} $(q "$self") -check" "$C_RST"
		fi ;;
	apply|check)
		printf '%s%s%s\n' "$C_RED" "[!] $1 로 중단했습니다. 적용 도중이었으므로 일부 노드가 이미 바뀌었을 수 있습니다." "$C_RST"
		printf '%s%s%s\n' "$C_RED" "    상태 확인: LDAPC_USER=${user} $(q "$self") -check ${TARGETS_SHOW:+-hosts $(q "$TARGETS_SHOW")}" "$C_RST"
		printf '%s%s%s\n' "$C_RED" "    되돌리려면: LDAPC_USER=${user} $(q "$self") -rollback ${TARGETS_SHOW:+-hosts $(q "$TARGETS_SHOW")}" "$C_RST" ;;
	*)
		log "$1 로 중단했습니다. 노드를 바꾸기 전이었으므로 노드는 그대로입니다." ;;
	esac
	exit "$2"
}
trap cleanup EXIT
trap 'on_signal INT 130' INT
trap 'on_signal TERM 143' TERM
trap 'on_signal HUP 129' HUP
trap 'on_signal QUIT 131' QUIT

# 화면에만 색을 입히고 다른 프로그램이 읽는 줄(NODE|, CHECK| 등)은 화면에서 뺀다 (원본은 임시 폴더에 남겨 읽음)
AWKF="$TMPD/screen.awk"
cat >"$AWKF" <<'AWKEOF'
{
	l = $0
	c = ""
	if (l ~ /^(NODE|NODERESULT|CHECK|CHECKSUM|SITE)[|]/) next
	if (l ~ /^경고:/) c = yl
	else if (l ~ /^(FAIL|NORESULT|UNREACHABLE) +[0-9]+대/) c = rd
	else if (l ~ /^ +[^ ]+ +(FAIL|NORESULT|UNREACHABLE)$/) c = rd
	else if (l ~ /^[^ ]+ +(마운트 )?FAIL( |$)/) c = rd
	else if (l ~ /assets\.txt 에 없|이번에 고른 사이트/) c = yl
	else if (l ~ /^[^ ]+ +(마운트 )?(WARN|HOLD|보류)( |$)/) c = yl
	else if (l ~ /^(WARN|보류) [0-9]+대:/) c = yl
	else if (l ~ /^(설정 파일|마운트|최종 결과) / && l ~ /FAIL [1-9][0-9]*대/) c = rd
	else if (l ~ /^(마운트|최종 결과) / && (l ~ /WARN [1-9][0-9]*대/ || l ~ /보류 [1-9][0-9]*대/)) c = yl
	if (l ~ /^-+$/) { if (dash) next; dash = 1 } else dash = 0
	if (c != "") print c l rs; else print l
	fflush()
}
AWKEOF

# run_engine <원본 출력 파일> <엔진 인자...>
#   출력은 색을 입혀 화면과 LOG 에 보내고, 원본은 첫 인자 파일에 둔다. 종료 코드는 ERC.
#   엔진은 별도 프로세스 그룹에서 돌려, 신호를 받으면 바로 멈출 수 있게 한다.
run_engine() {
	local out=$1 pid; shift
	rm -f "$out" "$out.rc"
	set -m
	{ TMPDIR="$TMPD" "$ENGINE" "$@" 2>&1; echo $? >"$out.rc"; } | tee "$out" | awk -v cy="$C_CYAN" -v rd="$C_RED" -v yl="$C_YEL" -v rs="$C_RST" -f "$AWKF" &
	pid=$!
	set +m
	wait "$pid"
	ERC=$(cat "$out.rc" 2>/dev/null)
	[[ $ERC =~ ^[0-9]+$ ]] || ERC=1
	return 0
}

# 엔진 인자(공통). 비밀번호는 -p 를 썼을 때만, 셸 변수에만 있다가 엔진 인자로 넘어간다.
engine_common() {
	ENGC=(-config "$CONF_RUN" -assets "$ASSETS_FILE" -gossh "$GOSSH")
	[[ -n $PW ]] && ENGC+=(-p "$PW")
	[[ -n ${CCC_NUM:-} ]] && ENGC+=(-ccc-num "$CCC_NUM")
	[[ -n ${SITE_FILE:-} ]] && ENGC+=(-site-file "$SITE_FILE")
	return 0
}

if [[ $USE_P -eq 1 ]]; then
	read_ssh_pw
fi

echo
log "ldap_change.sh 시작  user=${user}  모드=${MODE}  엔진=${ENGINE}"

###############################################################################
# 대상 목록
###############################################################################
TARGET="$script_dir/${user}.txt"

make_template() {
	cat >"$TARGET" <<EOF
# ${user} 작업 대상 목록  (ldap_change.sh 가 읽는 파일)
#
# 형식: 한 줄에 "hostname" 또는 "hostname 인프라"
#   - hostname 은 conf/assets.txt(자산현황)의 hostname 과 같게 씁니다. 사이트는 거기서 찾습니다.
#   - 인프라를 적으면 그 줄은 그 인프라로 설정합니다. 적지 않은 줄은 실행할 때 메뉴에서 고른 인프라를 씁니다.
#     CCC 인프라는 이름 뒤에 번호를 붙이거나(ccc12) 숫자만(12) 쓰면 {N} 에 그 번호가 들어갑니다.
#   - '#' 로 시작하는 줄과 빈 줄은 무시합니다.
#   - 같은 hostname 을 두 번 쓰면 안 됩니다.
#   - 새 IP 를 함께 쓰려면(VIP 대역 판단) 이 파일이 아니라 ./ldap_change.sh -hosts <파일> 을 쓰십시오.
#
# 예)
# node01
# node02 n3
# node03 ccc12

EOF
}

T_HOST=(); T_IP=(); T_ISPEC=(); T_LINENO=()
# parse_targets <파일> <새 IP 허용 0|1> : 0=정상, 1=유효한 줄 없음, 2=형식 오류(오류 줄을 화면에 보임)
#   새 IP 를 허용하지 않는 파일(${user}.txt)의 둘째 칸은 인프라다. 적은 그대로 T_ISPEC 에 두고(없으면 빈 값),
#   설정 파일을 읽은 뒤 resolve_line_infras 가 인프라 이름과 CCC 번호로 바꾼다.
parse_targets() {
	local file=$1 allow_ip=$2
	T_HOST=(); T_IP=(); T_ISPEC=(); T_LINENO=()
	local -A seen=()
	local line lineno=0 nbad=0 n ip ok o h0 spec
	local -a flds
	while IFS= read -r line || [[ -n $line ]]; do
		lineno=$((lineno + 1))
		line=${line%$'\r'}
		line="${line#"${line%%[![:space:]]*}"}"
		line="${line%"${line##*[![:space:]]}"}"
		[[ -z $line || $line == \#* ]] && continue
		read -r -a flds <<<"$line"
		n=${#flds[@]}
		h0=${flds[0]}
		spec=""
		if [[ $n -ge 2 && $allow_ip -eq 0 ]]; then
			if [[ ${flds[1]} =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]]; then
				err "  ${lineno}행: '${line}'  -> 둘째 칸에 IP 가 있습니다. ${user}.txt 의 둘째 칸에는 인프라만 씁니다."
				err "          새 IP 를 함께 쓰려면 -hosts <파일> 을 쓰십시오 (./ldap_change.sh -h hosts)"
				nbad=$((nbad + 1)); continue
			fi
			if [[ $n -gt 2 ]]; then
				err "  ${lineno}행: '${line}'  -> \"hostname\" 또는 \"hostname 인프라\" 형식이 아닙니다 (칸 ${n}개)"
				nbad=$((nbad + 1)); continue
			fi
			if [[ ! ${flds[1]} =~ ^[A-Za-z0-9_-]+$ ]]; then
				err "  ${lineno}행: '${line}'  -> 인프라 이름이 올바르지 않습니다 (영문, 숫자, _ - 만): ${flds[1]}"
				nbad=$((nbad + 1)); continue
			fi
			spec=${flds[1]}
			n=1   # 둘째 칸은 인프라이므로 아래 IP 검사에서 뺀다
		fi
		if [[ $n -gt 2 ]]; then
			err "  ${lineno}행: '${line}'  -> \"hostname\" 또는 \"hostname 새IP\" 형식이 아닙니다 (칸 ${n}개)"
			nbad=$((nbad + 1)); continue
		fi
		if [[ ! $h0 =~ ^[A-Za-z0-9._-]+$ ]]; then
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
		if [[ -n ${seen[$h0]:-} ]]; then
			err "  ${lineno}행: '${line}'  -> hostname '${h0}' 이 중복됩니다 (${seen[$h0]}행과 같음)"
			nbad=$((nbad + 1)); continue
		fi
		seen[$h0]=$lineno
		T_HOST+=("$h0"); T_IP+=("$ip"); T_ISPEC+=("$spec"); T_LINENO+=("$lineno")
	done <"$file"
	[[ $nbad -gt 0 ]] && return 2
	[[ ${#T_HOST[@]} -eq 0 ]] && return 1
	return 0
}

# write_hostfile <경로> <새 IP 포함 0|1> : T_HOST/T_IP 를 한 줄에 하나로 쓴다 (권한 600)
write_hostfile() {
	local f=$1 withip=$2 i
	: >"$f" && chmod 600 "$f" || return 1
	for i in "${!T_HOST[@]}"; do
		if [[ $withip -eq 1 && ${T_IP[$i]} != "-" ]]; then
			printf '%s %s\n' "${T_HOST[$i]}" "${T_IP[$i]}" >>"$f"
		else
			printf '%s\n' "${T_HOST[$i]}" >>"$f"
		fi
	done
}

HOSTS_NEWIP=0   # 대상에 새 IP 가 하나라도 있으면 1
SRC_LABEL=""    # 요약에 보일 대상 파일
HOSTS_NAMES=""  # gossh -w 에 쓸 hostname 만 있는 파일(절대경로)
TARGETS_SHOW="" # -check 때 -hosts 로 다시 쓸 파일(절대경로). -hosts 로 실행했을 때만
RUN_DIR=""
if [[ -n $HOSTS_ARG ]]; then
	parse_targets "$HOSTS_ARG" 1
	rc=$?
	if [[ $rc -eq 2 ]]; then
		err "[X] -hosts 파일에 형식 오류가 있습니다: $HOSTS_ARG  (한 줄에 \"hostname\" 또는 \"hostname 새IP\")"
		err "    위 줄을 고친 뒤 다시 실행하십시오. 노드는 바꾸지 않았습니다."
		exit 1
	elif [[ $rc -eq 1 ]]; then
		err "[X] -hosts 파일에 유효한 대상 줄이 없습니다: $HOSTS_ARG"
		exit 1
	fi
	for ip in "${T_IP[@]}"; do [[ $ip != "-" ]] && HOSTS_NEWIP=1; done
	SRC_LABEL="$HOSTS_ARG"
	if [[ $MODE == apply ]]; then
		# 실행마다 따로 폴더를 만든다 (같은 초에 두 번 실행해도 이름이 겹치지 않음). 기존 ${user}.txt 는 건드리지 않는다.
		mkdir -p "$script_dir/work" && chmod 700 "$script_dir/work" || { err "[X] work 폴더를 만들 수 없습니다"; exit 1; }
		tag=""; [[ -n ${LDAPC_FROM_IP:-} ]] && tag="_ip"
		RUN_DIR=$(mktemp -d "$script_dir/work/${user}${tag}_$(date +%Y%m%d_%H%M%S).XXXXXX") || { err "[X] 실행 폴더를 만들 수 없습니다"; exit 1; }
		chmod 700 "$RUN_DIR"
		write_hostfile "$RUN_DIR/${user}.txt" 0 && write_hostfile "$RUN_DIR/targets.txt" 1 || { err "[X] 실행 폴더에 대상 파일을 쓸 수 없습니다"; exit 1; }
		HOSTS_NAMES="$RUN_DIR/${user}.txt"
		TARGETS_SHOW="$RUN_DIR/targets.txt"
		if [[ -n ${LDAPC_FROM_IP:-} ]]; then SRC_LABEL="$TARGETS_SHOW (IP 변경 툴이 넘긴 OK 노드)"; else SRC_LABEL="$TARGETS_SHOW (원본: $HOSTS_ARG)"; fi
		[[ -n ${LDAPC_LINK_OUT:-} ]] && printf 'targets=%s\n' "$TARGETS_SHOW" >"$LDAPC_LINK_OUT" 2>/dev/null
	else
		TARGETS_SHOW="$HOSTS_ARG"
	fi
else
	if [[ ! -f $TARGET ]]; then
		make_template
		warn "[!] ${user}.txt 가 없어 양식을 만들었습니다: $TARGET"
		warn "    파일을 열어 hostname 을 한 줄에 하나씩 작성한 뒤 다시 실행하십시오. (작성 후 다시 실행)"
		exit 1
	fi
	parse_targets "$TARGET" 0
	rc=$?
	if [[ $rc -eq 2 ]]; then
		err "[X] ${user}.txt 에 형식 오류가 있습니다. 위 줄을 고친 뒤 다시 실행하십시오. 노드는 바꾸지 않았습니다."
		exit 1
	elif [[ $rc -eq 1 ]]; then
		warn "[!] ${user}.txt 에 유효한 대상 줄이 없습니다. hostname 을 작성한 뒤 다시 실행하십시오. (작성 후 다시 실행)"
		exit 1
	fi
	SRC_LABEL="$TARGET"
	HOSTS_NAMES="$TARGET"
fi
# 엔진에 넘길 대상 파일은 실행 중에 바뀌지 않도록 임시 폴더에 복사해 쓴다
HF_RUN="$TMPD/hosts.txt"
write_hostfile "$HF_RUN" 1 || { err "[X] 임시 대상 파일을 쓸 수 없습니다"; exit 1; }

echo
log "대상 목록: ${SRC_LABEL}  (${#T_HOST[@]}대)"
if [[ -n $(printf '%s' "${T_ISPEC[@]}") ]]; then
	printf '  %-6s %-28s %s\n' "번호" "hostname" "인프라"
	for i in "${!T_HOST[@]}"; do
		printf '  %-6s %-28s %s\n' "$((i + 1))" "${T_HOST[$i]}" "${T_ISPEC[$i]:-(인프라 선택에서 고름)}"
	done
else
	printf '  %-6s %-28s %s\n' "번호" "hostname" "새 IP"
	for i in "${!T_HOST[@]}"; do
		printf '  %-6s %-28s %s\n' "$((i + 1))" "${T_HOST[$i]}" "${T_IP[$i]}"
	done
fi
echo

###############################################################################
# 설정 파일 복사본, 인프라 선택, 수동 입력
###############################################################################
# 이번 실행의 모든 단계(dry-run, 적용, 체크)는 같은 내용의 설정을 써야 하므로, 설정 파일을 권한 600 으로 복사해
# 두고 그 복사본만 쓴다 (다른 실행이 수동 입력으로 설정 파일을 바꿔도 이번 실행은 영향받지 않음).
CONF_RUN="$TMPD/ldap_config.conf"
cp "$CONF_FILE" "$CONF_RUN" && chmod 600 "$CONF_RUN" || { err "[X] 설정 파일을 읽을 수 없습니다: $CONF_FILE"; exit 1; }

# 양식 블록(@template ~ @end) 안의 내용은 설정으로 읽지 않는다.
list_infras() {
	awk '
		{ t = $0; sub(/^[ \t]+/, "", t); sub(/[ \t\r]+$/, "", t) }
		t ~ /^@template([ \t]|$)/ { inside = 1; next }
		inside { if (t == "@end") inside = 0; next }
		{ print }
	' "$CONF_RUN" | sed -n 's/^[[:space:]]*infra\.\([^.]*\)\..*$/\1/p' | sort -u
}

is_ccc_infra() {
	local target=$1
	awk -v target="$target" '
		{ t = $0; sub(/^[ \t]+/, "", t); sub(/[ \t\r]+$/, "", t) }
		t ~ /^@template([ \t]|$)/ { inside = 1; next }
		inside { if (t == "@end") inside = 0; next }
		t == "" || t ~ /^#/ { next }
		{
			i = index(t, "=")
			if (i == 0) next
			k = substr(t, 1, i - 1); v = substr(t, i + 1)
			sub(/[ \t]+$/, "", k); sub(/^[ \t]+/, "", v)
			if (k == "infra." target ".kind") kind = v
		}
		END { exit (kind == "ccc" ? 0 : 1) }
	' "$CONF_RUN"
}

# CCC 인프라의 binddn 에서 {N} 을 번호로 바꾼 뒤 계정(첫 RDN 의 값, 예: ccc12_search)을 구한다.
ccc_binddn_acct() {
	local target=$1 num=$2
	awk -v target="$target" -v num="$num" '
		{ t = $0; sub(/^[ \t]+/, "", t); sub(/[ \t\r]+$/, "", t) }
		t ~ /^@template([ \t]|$)/ { inside = 1; next }
		inside { if (t == "@end") inside = 0; next }
		t == "" || t ~ /^#/ { next }
		{
			i = index(t, "=")
			if (i == 0) next
			k = substr(t, 1, i - 1); v = substr(t, i + 1)
			sub(/[ \t]+$/, "", k); sub(/^[ \t]+/, "", v)
			if (k == "infra." target ".binddn") val = v
		}
		END {
			while ((p = index(val, "{N}")) > 0) {
				val = substr(val, 1, p - 1) num substr(val, p + 3)
			}
			sub(/,.*$/, "", val)
			if (index(val, "=") > 0) sub(/^[^=]*=/, "", val)
			print val
		}
	' "$CONF_RUN"
}

ask_ccc_num() {
	while true; do
		ask_line "CCC 번호(1~3자리 숫자)를 입력하십시오 (예: 12 -> ccc12_search): " || die_eof
		if [[ $ANSWER =~ ^[0-9]{1,3}$ ]]; then
			CCC_NUM=$ANSWER
			break
		fi
		warn "[!] 1~3자리 숫자만 입력하십시오 (예: 1, 12, 007)."
	done
	CCC_ACCT=$(ccc_binddn_acct "$INFRA" "$CCC_NUM")
}

# ${user}.txt 둘째 칸(T_ISPEC)을 인프라 이름(T_INFRA)과 CCC 번호(T_CCCN)로 바꾼다. 둘째 칸이 없는 줄은 둘 다 빈 값.
#   1) 설정에 같은 이름의 인프라가 있으면 그 인프라 (CCC 인프라면 번호는 실행할 때 물음)
#   2) 1~3자리 숫자만: 설정의 CCC 인프라가 하나뿐이면 그 인프라와 번호
#   3) CCC 인프라 이름 + 1~3자리 숫자(예: ccc12): 그 인프라와 번호
# 바꾸지 못한 줄이 있으면 모두 보여 주고 1 을 돌려준다.
T_INFRA=(); T_CCCN=()
resolve_line_infras() {
	local -a names=() cccs=() cand=()
	local -A isinfra=() isccc=()
	local name i spec k pre num msg nbad=0 avail=""
	while IFS= read -r name; do
		[[ -n $name ]] || continue
		names+=("$name"); isinfra[$name]=1
		if is_ccc_infra "$name"; then
			isccc[$name]=1; cccs+=("$name")
			avail+=" ${name}(CCC)"
		else
			avail+=" ${name}"
		fi
	done < <(list_infras)
	T_INFRA=(); T_CCCN=()
	for i in "${!T_HOST[@]}"; do
		T_INFRA+=(""); T_CCCN+=("")
		spec=${T_ISPEC[$i]:-}
		[[ -z $spec ]] && continue
		msg=""
		if [[ -n ${isinfra[$spec]:-} ]]; then
			T_INFRA[$i]=$spec
		elif [[ $spec =~ ^[0-9]+$ ]]; then
			if [[ ! $spec =~ ^[0-9]{1,3}$ ]]; then
				msg="CCC 번호는 1~3자리 숫자입니다"
			elif [[ ${#cccs[@]} -eq 1 ]]; then
				T_INFRA[$i]=${cccs[0]}; T_CCCN[$i]=$spec
			elif [[ ${#cccs[@]} -eq 0 ]]; then
				msg="숫자만 쓰려면 설정에 CCC 인프라(kind = ccc)가 있어야 합니다"
			else
				msg="CCC 인프라가 여러 개(${cccs[*]})라 숫자만으로는 고를 수 없습니다. 이름과 번호를 함께 쓰십시오 (예: ${cccs[0]}${spec})"
			fi
		else
			cand=()
			for k in 1 2 3; do
				[[ ${#spec} -gt $k ]] || continue
				num=${spec: -k}; pre=${spec:0:${#spec}-k}
				[[ $num =~ ^[0-9]+$ && -n ${isccc[$pre]:-} ]] && cand+=("$pre $num")
			done
			if [[ ${#cand[@]} -eq 1 ]]; then
				T_INFRA[$i]=${cand[0]% *}; T_CCCN[$i]=${cand[0]#* }
			elif [[ ${#cand[@]} -gt 1 ]]; then
				msg="CCC 인프라와 번호를 하나로 정할 수 없습니다 (가능한 해석: $(printf '%s, ' "${cand[@]}" | sed 's/, $//')). 같은 이름의 인프라를 만들지 마십시오"
			else
				# 끝의 숫자를 떼어 보면 설정의 인프라인지 (번호 자리 수 오류, CCC 가 아닌 인프라에 번호)
				msg="설정에 없는 인프라입니다"
				for ((k = 1; k < ${#spec}; k++)); do
					num=${spec: -k}; pre=${spec:0:${#spec}-k}
					[[ $num =~ ^[0-9]+$ ]] || break
					if [[ -n ${isccc[$pre]:-} ]]; then
						msg="CCC 번호는 1~3자리 숫자입니다"; break
					elif [[ -n ${isinfra[$pre]:-} ]]; then
						msg="'${pre}' 은 CCC 인프라가 아니라 번호를 붙일 수 없습니다"; break
					fi
				done
			fi
		fi
		if [[ -n $msg ]]; then
			err "  ${T_LINENO[$i]}행: '${T_HOST[$i]} ${spec}'  -> ${msg}"
			nbad=$((nbad + 1))
		fi
	done
	if [[ $nbad -gt 0 ]]; then
		err "    설정에 있는 인프라:${avail:- (없음)}"
		return 1
	fi
	return 0
}

# 자산현황(assets.txt)에 없는 대상 서버가 있으면 실행 초반에 이번 실행용 사이트를 고르게 한다.
# assets.txt 는 바꾸지 않고 임시 파일($TMPD/picked_sites.txt)로만 엔진에 넘긴다.
PICKED_SITE=""
print_site_choices() {
	local i s
	for ((i = 0; i < ${#avail_sites[@]}; i++)); do
		s=${avail_sites[$i]}
		if [[ -n $def_site && $s == "$def_site" ]]; then
			echo "  $((i + 1))) ${s} (기본값)"
		else
			echo "  $((i + 1))) ${s}"
		fi
	done
}
ask_site_choice() {
	local label=$1 prompt ns=${#avail_sites[@]}
	if [[ -n $def_site ]]; then
		prompt="${label} (번호, Enter=${def_site}): "
	else
		prompt="${label} (번호): "
	fi
	while true; do
		ask_line "$prompt" || die_eof
		if [[ -z $ANSWER ]]; then
			if [[ -n $def_site ]]; then
				PICKED_SITE=$def_site
				return 0
			fi
			warn "[!] 기본 사이트가 없습니다. 1~${ns} 사이의 번호를 입력하십시오."
			continue
		fi
		if [[ $ANSWER =~ ^[0-9]+$ ]] && ((10#$ANSWER >= 1 && 10#$ANSWER <= ns)); then
			PICKED_SITE=${avail_sites[$((10#$ANSWER - 1))]}
			return 0
		fi
		warn "[!] 1~${ns} 사이의 번호를 입력하십시오."
	done
}
# 자산현황 문제로 멈출 때 수동 입력한 값이 어떻게 됐는지 알린다.
assets_stop_note() {
	if [[ $MANUAL_SAVED -eq 1 ]]; then
		echo "  수동 입력한 인프라 '${INFRA}' 는 설정 파일에 저장되어 있습니다. assets.txt 를 고친 뒤 다음 실행에서 인프라 목록의 번호로 고르십시오."
	elif [[ $ONCE -eq 1 ]]; then
		echo "  이번만 쓰는 수동 입력은 설정 파일에 저장하지 않았습니다. assets.txt 를 고친 뒤 다음 실행에서 같은 값을 다시 입력하십시오."
	fi
}
ask_unknown_sites() {
	SITE_FILE=""
	PICKED_SITES_SUMMARY=""
	local out="$TMPD/unknown.out" line rc
	local -a unk_hosts=() avail_sites=() picked_sites=()
	local def_site="" sites_csv=""
	engine_common
	TMPDIR="$TMPD" "$ENGINE" "${ENGC[@]}" -infra "$INFRA" -host-file "$HF_RUN" -list-unknown-hosts >"$out" 2>"$out.err"
	rc=$?
	if [[ $rc -ne 0 ]]; then
		[[ -s $out.err ]] && cat "$out.err" >&2
		err "[X] 자산현황에 없는 서버를 확인하지 못했습니다 (종료 코드 ${rc}). 노드는 바꾸지 않았습니다."
		assets_stop_note
		exit 1
	fi
	while IFS= read -r line || [[ -n $line ]]; do
		line=${line%$'\r'}
		case "$line" in
			UNKNOWN\|*) unk_hosts+=("${line#UNKNOWN|}") ;;
			SITES\|*) sites_csv=${line#SITES|} ;;
			DEFAULT_SITE\|*) def_site=${line#DEFAULT_SITE|} ;;
		esac
	done <"$out"
	[[ ${#unk_hosts[@]} -eq 0 ]] && return 0

	IFS=',' read -r -a avail_sites <<<"$sites_csv"
	if [[ ${#avail_sites[@]} -eq 0 ]]; then
		err "[X] 인프라 '${INFRA}' 에서 선택할 수 있는 사이트가 없습니다."
		exit 1
	fi

	local n=${#unk_hosts[@]} preview="" limit=5 i pick_mode=1
	for ((i = 0; i < n && i < limit; i++)); do
		[[ -n $preview ]] && preview+=", "
		preview+="${unk_hosts[$i]}"
	done
	if ((n > limit)); then
		preview+=" 외 $((n - limit))대"
	fi
	echo
	warn "자산현황에 없는 서버 ${n}대: ${preview}"
	if ((n > 1)); then
		echo "  1) 모두 같은 사이트"
		echo "  2) 서버마다 고르기"
		while true; do
			ask_line "선택 (1 또는 2): " || die_eof
			case $ANSWER in
				1) pick_mode=1; break ;;
				2) pick_mode=2; break ;;
			esac
			warn "[!] 1 또는 2 를 입력하십시오."
		done
	fi

	echo "쓸 수 있는 사이트 (이번 실행에만 적용, assets.txt 는 바꾸지 않습니다):"
	print_site_choices
	if ((n == 1)); then
		ask_site_choice "${unk_hosts[0]} 사이트 선택"
		picked_sites=("$PICKED_SITE")
	elif [[ $pick_mode -eq 1 ]]; then
		ask_site_choice "모두 적용할 사이트 선택"
		for ((i = 0; i < n; i++)); do
			picked_sites+=("$PICKED_SITE")
		done
	else
		for ((i = 0; i < n; i++)); do
			ask_site_choice "[$((i + 1))/${n}] ${unk_hosts[$i]} 사이트 선택"
			picked_sites+=("$PICKED_SITE")
		done
	fi

	SITE_FILE="$TMPD/picked_sites.txt"
	: >"$SITE_FILE" && chmod 600 "$SITE_FILE" || { err "[X] 임시 사이트 파일을 만들 수 없습니다"; exit 1; }
	for ((i = 0; i < n; i++)); do
		printf '%s %s\n' "${unk_hosts[$i]}" "${picked_sites[$i]}" >>"$SITE_FILE"
		[[ -n $PICKED_SITES_SUMMARY ]] && PICKED_SITES_SUMMARY+=", "
		PICKED_SITES_SUMMARY+="${unk_hosts[$i]}=${picked_sites[$i]}"
	done
	log "자산현황에 없어 이번에 고른 사이트: ${PICKED_SITES_SUMMARY}"
}

# 수동 입력(엔진 -manual-input): 종료 코드와 결과 파일의 status/kind 가 서로 맞을 때만 이어서 진행한다.
manual_input() {
	local want_kind=${1:-full} kind_label
	local d res rc line st="" inf="" cfg="" kd="" n=0 bad=0 mpid
	case $want_kind in
		full) kind_label="설정 추가" ;;
		once) kind_label="일회성 적용" ;;
		ccc)  kind_label="CCC 설정 추가" ;;
		*)    err "[X] 알 수 없는 수동 입력 종류입니다: $want_kind"; exit 1 ;;
	esac
	d=$(mktemp -d "$TMPD/manual.XXXXXX") && chmod 700 "$d" || { err "[X] 수동 입력용 임시 폴더를 만들 수 없습니다"; exit 1; }
	res="$d/result"
	echo
	log "수동 입력 화면을 시작합니다 (${kind_label}, 화면은 터미널에만 나오며 LOG 에는 남지 않습니다)"
	if [[ $MODE == check ]]; then
		case $want_kind in
			once)
				echo "  참고: 일회성 적용은 설정 파일에 저장하지 않습니다. 다음 -check 때 같은 값을 다시 입력해야 합니다." ;;
			ccc)
				echo "  참고: CCC 설정을 저장하면 설정 파일에 새 CCC 인프라가 추가됩니다." ;;
			*)
				echo "  참고: 마지막 확인 화면에서 '저장' 을 고르면 설정 파일에 새 인프라가 추가됩니다."
				echo "        저장하지 않고(이번만 사용) 체크한 값은 다음 -check 때 같은 값을 다시 입력해야 합니다." ;;
		esac
	fi
	base_notice
	local -a margs=(-manual-input -manual-kind "$want_kind" -config "$CONF_FILE" -manual-out "$res" -gossh "$GOSSH")
	[[ -n ${PW:-} ]] && margs+=(-p "$PW")  # 최종 확인 미리보기의 i/I(표준본 불러오기)가 쓴다
	"$ENGINE" "${margs[@]}" &
	mpid=$!
	wait "$mpid"
	rc=$?
	if [[ -f $res && ! -L $res ]]; then
		while IFS= read -r line; do
			n=$((n + 1))
			case $line in
				status=*) st=${line#status=} ;;
				infra=*) inf=${line#infra=} ;;
				config=*) cfg=${line#config=} ;;
				kind=*) kd=${line#kind=} ;;
				*) bad=1 ;;
			esac
		done <"$res"
		[[ $n -eq 4 && ( $kd == full || $kd == once || $kd == ccc ) && $kd == "$want_kind" ]] || bad=1
	else
		bad=1
	fi
	if [[ $rc -eq 11 && $st == cancelled && $bad -eq 0 ]]; then
		rm -rf "$d"
		# 화면에서 공통 양식을 저장했을 수 있으므로(취소해도 설정 파일은 이미 바뀜) 실행용 복사본을 다시 만든다
		cp "$CONF_FILE" "$CONF_RUN" && chmod 600 "$CONF_RUN" || { err "[X] 설정 파일을 읽을 수 없습니다: $CONF_FILE"; exit 1; }
		warn "[!] 수동 입력을 취소했습니다 (종류: ${kd}). 인프라 선택으로 돌아갑니다."
		return 1
	fi
	if [[ $bad -eq 0 && $rc -eq 0 && $st == saved && ( $kd == full || $kd == ccc ) && $inf =~ ^[A-Za-z0-9_-]+$ && $(readlink -f "$cfg") == "$(readlink -f "$CONF_FILE")" ]]; then
		cp "$CONF_FILE" "$CONF_RUN" && chmod 600 "$CONF_RUN" || { err "[X] 저장된 설정 파일을 읽을 수 없습니다"; exit 1; }
		INFRA=$inf
		MANUAL_SAVED=1
		if [[ $kd == ccc ]]; then
			echo "수동 입력한 인프라 '${INFRA}' (CCC) 를 설정 파일에 저장했습니다."
		else
			echo "수동 입력한 인프라 '${INFRA}' 를 설정 파일에 저장했습니다."
		fi
		log "수동 입력 결과: 종류=${kd}, 상태=${st}, 인프라=${INFRA}"
	elif [[ $bad -eq 0 && $rc -eq 10 && $st == once && ( $kd == full || $kd == once ) && $inf =~ ^[A-Za-z0-9_-]+$ && $(readlink -f "$cfg") == "$(readlink -f "$d/ldap_config.once.conf")" ]]; then
		cp "$cfg" "$CONF_RUN" && chmod 600 "$CONF_RUN" || { err "[X] 이번만 쓰는 설정을 읽을 수 없습니다"; exit 1; }
		INFRA=$inf
		ONCE=1
		[[ $kd == once ]] && ONCE_FLAT=1
		echo "수동 입력한 인프라 '${INFRA}' 를 이번만 사용합니다 (설정 파일에는 저장하지 않았습니다)."
		log "수동 입력 결과: 종류=${kd}, 상태=${st}, 인프라=${INFRA}"
	else
		err "[X] 수동 입력 결과를 믿을 수 없어 중단합니다: 종료 코드 ${rc}, status='${st}', kind='${kd}', infra='${inf}'. 노드는 바꾸지 않았습니다."
		exit 1
	fi
	rm -rf "$d"
	if ! list_infras | grep -qx -- "$INFRA"; then
		err "[X] 수동 입력한 인프라 '${INFRA}' 를 설정에서 찾을 수 없어 중단합니다. 노드는 바꾸지 않았습니다."
		exit 1
	fi
	return 0
}

# 인프라 선택 화면의 '설정 파일 미리보기': 인프라를 고르면 엔진의 미리보기 화면을 띄우고, 끝나면 인프라 선택으로 돌아간다.
menu_preview() {
	local -a names=()
	local name n=0
	while IFS= read -r name; do [[ -n $name ]] && names+=("$name"); done < <(list_infras)
	echo
	echo "=== 설정 파일 미리보기: 인프라 선택 ==="
	for name in "${names[@]}"; do
		n=$((n + 1))
		if is_ccc_infra "$name"; then
			echo "  ${n}) ${name} (CCC)"
		else
			echo "  ${n}) ${name}"
		fi
	done
	if [[ $n -eq 0 ]]; then
		warn "[!] 저장된 인프라가 없습니다."
		return 0
	fi
	while true; do
		ask_line "미리볼 인프라 (번호, Enter=취소): " || die_eof
		[[ -z $ANSWER ]] && return 0
		if [[ $ANSWER =~ ^[0-9]+$ ]] && ((10#$ANSWER >= 1 && 10#$ANSWER <= n)); then break; fi
		warn "[!] 1~${n} 사이의 번호를 입력하십시오."
	done
	name=${names[$((10#$ANSWER - 1))]}
	echo
	log "설정 파일 미리보기를 시작합니다 (${name}, 화면은 터미널에만 나오며 LOG 에는 남지 않습니다)"
	preview_run "$name"
	[[ $PV_RC -ne 0 ]] && warn "[!] 미리보기에서 오류가 있었습니다 (종료 코드 ${PV_RC})."
	# 미리보기에서 공통 양식을 고쳤을 수 있으므로 이번 실행의 설정 복사본을 새로 만든다
	cp "$CONF_FILE" "$CONF_RUN" && chmod 600 "$CONF_RUN" || { err "[X] 설정 파일을 읽을 수 없습니다: $CONF_FILE"; exit 1; }
	return 0
}

# 표준본 불러오기에서 노드 이름 하나를 묻는다. 답(빈 값 허용)은 ANSWER 에 둔다.
ask_base_node() {
	while true; do
		ask_line "$1" || die_eof
		[[ -z $ANSWER || $ANSWER =~ ^[A-Za-z0-9._-]+$ ]] && return 0
		warn "[!] 노드 이름은 영문, 숫자, . _ - 만 쓸 수 있습니다."
	done
}

# 인프라 선택 화면의 '표준본 불러오기': 노드 이름을 묻고 확인한 뒤 엔진 -import-base 를 실행하고, 끝나면 인프라 선택으로 돌아간다.
menu_import_base() {
	local el8 el7
	echo
	echo "=== 표준본 불러오기 ==="
	echo "운영 노드의 설정 파일을 읽어 $(dirname "$CONF_FILE")/base/ 에 표준본으로 저장합니다 (읽기만 하고 노드는 바꾸지 않습니다)."
	echo "RHEL 8·9 노드에서는 공통 파일과 sssd.conf, chrony.conf 를, RHEL 6·7 노드에서는 nslcd.conf, ntp.conf 를 읽습니다. 건너뛰려면 Enter."
	ask_base_node "RHEL 8·9 노드 이름 (Enter=건너뜀): "
	el8=$ANSWER
	ask_base_node "RHEL 6·7 노드 이름 (Enter=건너뜀): "
	el7=$ANSWER
	if [[ -z $el8 && -z $el7 ]]; then
		warn "[!] 노드를 하나도 입력하지 않아 취소했습니다. 인프라 선택으로 돌아갑니다."
		return 0
	fi
	if [[ $el8 == "$el7" ]]; then
		warn "[!] RHEL 8·9 노드와 RHEL 6·7 노드가 같을 수 없습니다. 인프라 선택으로 돌아갑니다."
		return 0
	fi
	echo "  RHEL 8·9 노드 : ${el8:-(건너뜀)}"
	echo "  RHEL 6·7 노드 : ${el7:-(건너뜀)}"
	echo "  같은 묶음의 이전 표준본은 base/<묶음>.bak.<시각> 으로 옮겨 둡니다."
	ask_yn "표준본을 불러올까요? (y/N): " || { echo "취소"; return 0; }
	import_base_run "$el8" "$el7"
	if [[ $IMP_RC -eq 0 ]]; then
		log "표준본 불러오기를 마쳤습니다."
	else
		warn "[!] 표준본 불러오기에 오류가 있었습니다 (종료 코드 ${IMP_RC}). 위 내용을 확인하십시오."
	fi
	return 0
}

INFRA=""
choose_infra() {
	local -a names=()
	local name n m_full m_once m_ccc m_prev m_imp sel
	while true; do
		names=()
		while IFS= read -r name; do [[ -n $name ]] && names+=("$name"); done < <(list_infras)
		echo "=== 대상 인프라 선택 ==="
		n=0
		for name in "${names[@]}"; do
			n=$((n + 1))
			if is_ccc_infra "$name"; then
				echo "  ${n}) ${name} (CCC)"
			else
				echo "  ${n}) ${name}"
			fi
		done
		m_full=$((n + 1))
		m_once=$((n + 2))
		m_ccc=$((n + 3))
		m_prev=$((n + 4))
		m_imp=$((n + 5))
		BASE_MENU_NO=$m_imp
		echo "  ${m_full}) 수동 입력 / 설정 추가"
		echo "  ${m_once}) 수동 입력 / 일회성 적용 (저장하지 않음)"
		echo "  ${m_ccc}) 수동 입력 / CCC 설정 추가 (설정 파일에 저장)"
		echo "  ${m_prev}) 설정 파일 미리보기 (저장된 인프라)"
		echo "  ${m_imp}) 표준본 불러오기 (운영 노드에서 읽어 저장)"
		ask_line "선택 (번호): " || die_eof
		if [[ ! $ANSWER =~ ^[0-9]+$ ]] || ((10#$ANSWER < 1 || 10#$ANSWER > m_imp)); then
			warn "[!] 1~${m_imp} 사이의 번호를 입력하십시오."
			continue
		fi
		sel=$((10#$ANSWER))
		if [[ $sel -eq $m_full ]]; then
			manual_input full && return 0
			continue
		elif [[ $sel -eq $m_once ]]; then
			manual_input once && return 0
			continue
		elif [[ $sel -eq $m_ccc ]]; then
			manual_input ccc && return 0
			continue
		elif [[ $sel -eq $m_prev ]]; then
			menu_preview
			continue
		elif [[ $sel -eq $m_imp ]]; then
			menu_import_base
			continue
		fi
		INFRA=${names[$((sel - 1))]}
		return 0
	done
}

# Y/N 질문: 기본값이 없어 Enter 만 누르거나 잘못 답하면 다시 묻는다. Y 면 0, N 이면 1.
ask_yn_strict() {
	while true; do
		ask_line "$1" || die_eof
		case $ANSWER in
			y|Y|yes|YES|Yes) return 0 ;;
			n|N|no|NO|No) return 1 ;;
		esac
		warn "[!] Y 또는 N 으로 답하십시오 (Enter 만으로는 진행하지 않습니다)."
	done
}
# y/N 확인: Enter 는 N
ask_yn() {
	ask_line "$1" || die_eof
	[[ $ANSWER == y || $ANSWER == Y || $ANSWER == yes || $ANSWER == YES ]]
}

# 재시작 질문 (apply 와 rollback). IP 연계 실행이면 먼저 경고한다.
RESTART=N
ask_restart() {
	if [[ -n ${LDAPC_FROM_IP:-} ]]; then
		warn "[!] IP 변경 연계 실행입니다. 노드는 아직 기존 IP 로 동작 중이고 새 IP 는 재부팅 때 적용됩니다."
		warn "    지금 서비스를 재시작하면 기존 네트워크에서 새 LDAP/DNS/NTP 서버에 연결하지 못해"
		warn "    인증과 autofs 가 멈출 수 있습니다. 재부팅 전에는 보통 N(재시작 안 함)을 고르십시오."
	fi
	if ask_yn_strict "서비스(autofs, sssd 또는 nslcd, chronyd 또는 ntpd)를 재시작할까요? (Y/N): "; then RESTART=Y; else RESTART=N; fi
}

# 엔진 원본 출력에서 필요한 부분을 뽑는 함수들 (NODE|, SITE|, NODERESULT| 줄)
nodes_table() {   # $1=원본 출력
	awk -F'|' -v yl="$C_YEL" -v rd="$C_RED" -v rs="$C_RST" '
	function val(x) { sub(/^[a-z_]+=/, "", x); return x }
	/^NODE[|]/ {
		h = $2; site = val($3); src = val($4); ip = val($5); ips = val($6); vip = val($7)
		note = ""; c = ""
		if (src == "default") { note = "  <- 자산현황에 없어 기본 사이트 적용"; c = yl }
		else if (src == "site_file") { note = "  <- 자산현황에 없어 이번에 고른 사이트 적용"; c = yl }
		else if (src == "bm") note = "  (ev 를 뗀 물리 서버 이름으로 찾음)"
		if (vip == "none") { note = "  <- IP 를 확인하지 못해 바꾸지 않음"; c = rd }
		ipinfo = ip
		if (ips == "file") ipinfo = ip " (대상 파일의 새 IP)"
		else if (ips == "probe") ipinfo = ip " (접속에 쓴 노드 IP)"
		else if (ips == "none") ipinfo = "-"
		vtxt = (vip == "default") ? "기본 DNS/NTP" : (vip == "none" ? "-" : "VIP " vip)
		printf "%s  %-22s %-8s IP %-34s %s%s%s\n", c, h, site, ipinfo, vtxt, note, (c != "" ? rs : "")
	}' "$1"
}
sites_table() {   # $1=원본 출력
	awk -F'|' '
	function val(x) { sub(/^[a-z_]+=/, "", x); return x }
	/^NODE[|]/ {
		s = val($3); cnt[s]++
		if (val($4) == "default") dflt[s]++
		else if (val($4) == "site_file") picked[s]++
	}
	/^SITE[|]/ { n++; name[n] = $2; ord[n] = val($3); uris[n] = val($4); stor[n] = val($5); mp[n] = val($6); wa[n] = val($7) }
	END {
		for (i = 1; i <= n; i++) {
			s = name[i]
			extra = ""
			if (dflt[s] > 0) extra = extra (extra != "" ? ", " : "") "기본 사이트 적용 " dflt[s] "대"
			if (picked[s] > 0) extra = extra (extra != "" ? ", " : "") "이번에 고른 사이트 " picked[s] "대"
			printf "  %-8s %d대%s\n", s, cnt[s], (extra != "" ? " (" extra ")" : "")
			printf "           URI 순서 : %s  ->  %s\n", ord[i], uris[i]
			if (stor[i] != "" || mp[i] != "") {
				printf "           appl     : storage=%s  /appl=%s  /wappl=%s\n", stor[i], mp[i], wa[i]
			}
		}
	}' "$1"
}
template_lines() {   # $1=원본 출력
	awk '/^양식으로 전체를 바꾸는 파일/ { on = 1; next } on && /^  \// { print; next } { on = 0 }' "$1"
}
status_hosts() {   # $1=원본 출력, $2=정규식(상태): 그 상태인 호스트를 한 줄에 하나로
	awk -F'|' -v re="$2" '/^NODERESULT[|]/ { st = $3; sub(/^status=/, "", st); if (st ~ re) print $2 }' "$1"
}
status_count() {   # $1=원본 출력, $2=상태
	awk -F'|' -v want="$2" '/^NODERESULT[|]/ { st = $3; sub(/^status=/, "", st); if (st == want) n++ } END { print n + 0 }' "$1"
}

# 옛 호스트에 새 IP 가 있으면 유지한 채, 이름이 $1 파일에 있는 호스트만 남긴 대상 파일을 $2 에 만든다
subset_hostfile() {
	awk 'NR == FNR { ok[$1] = 1; next } ($1 in ok)' "$1" "$HF_RUN" >"$2" && chmod 600 "$2"
}

###############################################################################
# 결과 안내 (공통 함수)
###############################################################################
# 이동 후 안내: 절대경로와 복사해서 그대로 실행되는 따옴표로 보여 준다
print_move_notes() {
	local gs=$GOSSH names
	[[ $gs == */* ]] && gs=$(readlink -f "$gs")
	names=$HOSTS_NAMES
	echo
	log "auto.appl 이동 후 할 일"
	echo "/etc/auto.appl 이 /root 로 이동되었습니다."
	echo "네트워크 작업이 끝난 뒤 실행하십시오:"
	echo "  $(q "$gs") -w $(q "$names") \"bash /root/mv_appl.sh\""
	[[ $USE_P -eq 1 ]] && echo "  (비밀번호로 접속하는 노드는 gossh 에 -p 를 붙이십시오. 이 스크립트는 비밀번호를 기록하지 않았습니다.)"
	echo "원복이 끝나면 /appl 마운트까지 확인하십시오. auto.appl 위치는 /etc/auto.appl 을 선택합니다:"
	echo "  $(check_cmd)"
	echo "적용에 실패한 노드에는 /root/mv_appl.sh 가 없을 수 있습니다 (위 gossh 가 그 노드에서 오류를 냄)."
	echo "새 IP 로 재부팅한 뒤에는 대상 파일의 hostname 이 새 IP 로 연결되는지(/etc/hosts 또는 DNS)를 먼저 확인하십시오."
}
check_cmd() {
	local c="LDAPC_USER=${user} $(q "$self") -check"
	[[ -n $TARGETS_SHOW ]] && c+=" -hosts $(q "$TARGETS_SHOW")"
	[[ $USE_P -eq 1 ]] && c+=" -p"
	printf '%s' "$c"
}
print_once_note() {
	[[ $ONCE -eq 1 ]] || return 0
	echo
	warn "[!] 인프라 '${INFRA}' 는 저장하지 않고 이번만 사용했습니다. 나중에 -check 로 확인하려면 수동 입력으로 같은 값을 다시 입력해야 합니다."
}
print_hostlist() { local h; for h in "$@"; do echo "    $h"; done; }

###############################################################################
# 모드별 실행
###############################################################################
FINAL=0
NEWIP_TXT=""; [[ $HOSTS_NEWIP -eq 1 ]] && NEWIP_TXT=", 새 IP 포함"

if [[ $MODE == rollback ]]; then
	warn "[!] 위 ${#T_HOST[@]}대를 각 노드의 가장 최근 백업으로 되돌립니다 (설정 파일만 복원, 대기 중인 auto.appl 이동 파일도 치웁니다)."
	ask_restart
	RB_OPT=()
	[[ $RESTART == N ]] && RB_OPT=(-no-restart)
	engine_common
	STAGE=dryrun
	log "되돌리기 dry-run (파일은 바꾸지 않음)"
	run_engine "$TMPD/rb_dry.out" "${ENGC[@]}" -host-file "$HF_RUN" -rollback "${RB_OPT[@]}" -dry-run
	if [[ $ERC -eq 1 ]]; then err "[X] 되돌리기를 시작하지 못했습니다. 노드는 바꾸지 않았습니다."; exit 1; fi
	echo
	ask_yn "되돌릴까요? (y/N): " || { echo "취소"; log "취소했으므로 노드에 아무것도 바꾸지 않았습니다."; exit 0; }
	STAGE=apply
	log "되돌리기 실행"
	run_engine "$TMPD/rb.out" "${ENGC[@]}" -host-file "$HF_RUN" -rollback "${RB_OPT[@]}"
	STAGE=prepare
	if [[ $ERC -eq 0 ]]; then
		log "되돌리기 종료: 모두 성공"
	elif [[ $ERC -eq 2 ]]; then
		err "[!] 일부 노드의 되돌리기가 실패했습니다 (위 FAIL 노드 확인)."; FINAL=3
	else
		err "[X] 되돌리기 중 오류 (종료 코드 ${ERC})."; FINAL=1
	fi
	if [[ $RESTART == N ]]; then echo "서비스는 재시작하지 않았습니다. 되돌린 설정은 서비스를 재시작해야 반영됩니다."; fi
	echo "되돌린 뒤 확인하려면 $(check_cmd) 를 쓰십시오 (되돌린 값은 이전 인프라의 값이므로 그 인프라를 고르십시오)."
	exit "$FINAL"
fi

###############################################################################
# 줄마다 적은 인프라 확인 -> (인프라를 적지 않은 줄이 있으면) 인프라 선택 -> 인프라별 묶음
###############################################################################
HAS_SPEC=0; [[ -n $(printf '%s' "${T_ISPEC[@]}") ]] && HAS_SPEC=1
if [[ $HAS_SPEC -eq 1 ]] && ! resolve_line_infras; then
	err "[X] ${user}.txt 의 인프라를 설정에서 찾지 못했습니다. 위 줄을 고친 뒤 다시 실행하십시오. 노드는 바꾸지 않았습니다."
	exit 1
fi
DEF_INFRA=""
# 인프라 선택에서 "이번만 사용" 을 고르면 CONF_RUN 이 바뀌므로, 다른 인프라 줄에 쓸 원래 설정을 남겨 둔다
[[ $HAS_SPEC -eq 1 ]] && { cp "$CONF_RUN" "$TMPD/conf_base.conf" && chmod 600 "$TMPD/conf_base.conf" || { err "[X] 임시 설정 파일을 쓸 수 없습니다"; exit 1; }; }
if [[ $HAS_SPEC -eq 0 || -n $(for i in "${!T_HOST[@]}"; do [[ -z ${T_INFRA[$i]} ]] && echo x; done) ]]; then
	[[ $HAS_SPEC -eq 1 ]] && echo "인프라를 적지 않은 줄이 있습니다. 그 줄에 쓸 인프라를 고르십시오."
	choose_infra
	DEF_INFRA=$INFRA
else
	log "모든 줄에 인프라를 적었으므로 인프라 선택을 건너뜁니다."
fi

# 묶음: (인프라, CCC 번호) 가 같은 줄끼리. 처음 나온 순서대로 실행한다.
G_INFRA=(); G_NUM=(); G_IDX=()
declare -A G_KEY=()
for i in "${!T_HOST[@]}"; do
	g_inf=${T_INFRA[$i]:-$DEF_INFRA}; g_num=${T_CCCN[$i]:-}
	if [[ -z ${G_KEY["$g_inf|$g_num"]:-} ]]; then
		G_KEY["$g_inf|$g_num"]=${#G_INFRA[@]}
		G_INFRA+=("$g_inf"); G_NUM+=("$g_num"); G_IDX+=("")
	fi
	g=${G_KEY["$g_inf|$g_num"]}
	G_IDX[$g]+="$i "
done

# 인프라를 적은 ${user}.txt 는 gossh -w 에 그대로 쓸 수 없으므로(둘째 칸), 적용할 때는 묶음별 hostname 목록을 work/ 에 만든다
if [[ $HAS_SPEC -eq 1 && $MODE == apply ]]; then
	mkdir -p "$script_dir/work" && chmod 700 "$script_dir/work" || { err "[X] work 폴더를 만들 수 없습니다"; exit 1; }
	RUN_DIR=$(mktemp -d "$script_dir/work/${user}_$(date +%Y%m%d_%H%M%S).XXXXXX") || { err "[X] 실행 폴더를 만들 수 없습니다"; exit 1; }
	chmod 700 "$RUN_DIR"
fi

# 묶음 g 의 대상으로 T_HOST, HF_RUN, SRC_LABEL, HOSTS_NAMES 를 바꾸고 인프라와 CCC 번호를 정한다
use_group() {
	local g=$1 i label
	local -a hs=()
	for i in ${G_IDX[$g]}; do hs+=("${T_HOST[$i]}"); done
	INFRA=${G_INFRA[$g]}; CCC_NUM=${G_NUM[$g]}
	if [[ $INFRA != "$DEF_INFRA" ]]; then
		[[ $ONCE -eq 1 ]] && CONF_RUN="$TMPD/conf_base.conf"
		ONCE=0; ONCE_FLAT=0; MANUAL_SAVED=0
	fi
	printf '%s\n' "${hs[@]}" >"$TMPD/group.list"
	HF_RUN_ALL=${HF_RUN_ALL:-$HF_RUN}
	HF_RUN="$TMPD/group_${g}.txt"
	awk 'NR == FNR { ok[$1] = 1; next } ($1 in ok)' "$TMPD/group.list" "$HF_RUN_ALL" >"$HF_RUN" && chmod 600 "$HF_RUN" || { err "[X] 묶음 대상 파일을 만들 수 없습니다"; exit 1; }
	label=$INFRA; [[ -n $CCC_NUM ]] && label+="_${CCC_NUM}"
	if [[ -n $RUN_DIR ]]; then
		HOSTS_NAMES="$RUN_DIR/${user}_${label}.txt"
		printf '%s\n' "${hs[@]}" >"$HOSTS_NAMES" && chmod 600 "$HOSTS_NAMES" || { err "[X] 실행 폴더에 대상 파일을 쓸 수 없습니다"; exit 1; }
	fi
	if [[ $HAS_SPEC -eq 1 ]]; then
		if [[ -n $DEF_INFRA && $INFRA == "$DEF_INFRA" && -z $CCC_NUM ]]; then
			SRC_LABEL="$TARGET 중 인프라 ${INFRA} 줄과 인프라를 적지 않은 줄"
		else
			SRC_LABEL="$TARGET 중 인프라 ${label} 줄"
		fi
	fi
	T_HOST=("${hs[@]}")
}

run_flow() {
echo
log "선택한 인프라: ${INFRA}"
if is_ccc_infra "$INFRA"; then
	IS_CCC=1
	if [[ -n $CCC_NUM ]]; then
		CCC_ACCT=$(ccc_binddn_acct "$INFRA" "$CCC_NUM")
		log "CCC 번호: ${CCC_NUM} (${user}.txt 에 적은 번호, binddn 계정: ${CCC_ACCT})"
	else
		ask_ccc_num
		log "CCC 번호: ${CCC_NUM} (binddn 계정: ${CCC_ACCT})"
	fi
fi
if [[ ! -f $ASSETS_FILE ]]; then
	err "[X] 자산현황 파일이 없습니다: $ASSETS_FILE  (\"hostname site\" 형식, 탭 또는 공백 구분, conf/assets.txt.sample 참고). 노드는 바꾸지 않았습니다."
	assets_stop_note
	exit 1
fi
if [[ $ONCE_FLAT -eq 0 ]]; then
	ask_unknown_sites
fi

if [[ $MODE == check ]]; then
	if [[ $IS_CCC -eq 1 ]]; then
		CHECK_APPL=etc
	else
		echo
		echo "=== 체크할 auto.appl 위치 ==="
		echo "  1) /etc/auto.appl   (재시작했거나 mv_appl.sh 로 원복한 뒤: /appl 마운트까지 확인)"
		echo "  2) /root/auto.appl  (이동만 하고 mv_appl.sh 실행 전: 파일만 확인하고 마운트는 보류)"
		while true; do
			ask_line "선택 (1 또는 2): " || die_eof
			case $ANSWER in 1) CHECK_APPL=etc; break ;; 2) CHECK_APPL=root; break ;; esac
			warn "[!] 1 또는 2 를 입력하십시오."
		done
	fi
	engine_common
	STAGE=check
	if [[ $IS_CCC -eq 1 ]]; then
		log "체크 실행: 인프라 ${INFRA} (CCC 번호 ${CCC_NUM})"
	else
		log "체크 실행: 인프라 ${INFRA}, auto.appl ${CHECK_APPL}"
	fi
	run_engine "$TMPD/check.out" "${ENGC[@]}" -infra "$INFRA" -host-file "$HF_RUN" -check -check-script "$CHECK_SCRIPT" -appl-file "$CHECK_APPL" -show-nodes
	STAGE=prepare
	case $ERC in
		0) log "체크 종료: FAIL 없음 (WARN 이나 보류가 있으면 위 안내를 확인하십시오)" ;;
		2) err "[!] 체크에서 FAIL 이 있습니다 (위 노드 확인)."; FINAL=3 ;;
		*) err "[X] 체크를 하지 못했습니다 (종료 코드 ${ERC})."; FINAL=1 ;;
	esac
	print_once_note
	exit "$FINAL"
fi

# ---- apply ----
ask_restart
if [[ $IS_CCC -eq 1 ]]; then
	APPL_MODE=inplace; CHECK_APPL=etc
	APPL_TXT="사용 안 함 (CCC: /etc/auto.appl 백업 이동, /etc/auto.master 정리)"
	if [[ $RESTART == Y ]]; then
		ENG_RESTART=(-restart); NO_RESTART_CHECK=0
		RESTART_TXT="함 (적용이 성공한 노드)"
	else
		ENG_RESTART=(); NO_RESTART_CHECK=1
		RESTART_TXT="안 함"
	fi
elif [[ $RESTART == Y ]]; then
	APPL_MODE=inplace; ENG_RESTART=(-restart); CHECK_APPL=etc; NO_RESTART_CHECK=0
	APPL_TXT="/etc/auto.appl 에 바로 적용"
	RESTART_TXT="함 (적용이 성공한 노드)"
elif ask_yn_strict "재시작하지 않으므로 새 auto.appl 을 /root/auto.appl 로 옮겨 두고 나중에 mv_appl.sh 로 적용할까요? (Y/N): "; then
	APPL_MODE=move; ENG_RESTART=(); CHECK_APPL=root; NO_RESTART_CHECK=0
	APPL_TXT="/root/auto.appl 로 이동 (원복과 재시작은 나중에 /root/mv_appl.sh)"
	RESTART_TXT="안 함 (mv_appl.sh 를 실행할 때 재시작)"
else
	APPL_MODE=inplace; ENG_RESTART=(); CHECK_APPL=etc; NO_RESTART_CHECK=1
	APPL_TXT="/etc/auto.appl 에 바로 적용 (서비스에는 재시작 전까지 반영되지 않음)"
	RESTART_TXT="안 함"
fi

engine_common
STAGE=dryrun
echo
log "dry-run: 무엇이 바뀔지 먼저 확인합니다 (노드의 파일은 바꾸지 않습니다)"
run_engine "$TMPD/dry.out" "${ENGC[@]}" -infra "$INFRA" -host-file "$HF_RUN" -appl-mode "$APPL_MODE" "${ENG_RESTART[@]}" -dry-run -show-nodes -show-sites
DRY_RC=$ERC
if [[ $DRY_RC -ne 0 && $DRY_RC -ne 2 ]]; then
	err "[X] dry-run 이 설정 또는 옵션 오류로 중단됐습니다 (종료 코드 ${DRY_RC}). 위 메시지를 확인하십시오. 노드는 바꾸지 않았습니다."
	exit 1
fi

D_OK=$(status_count "$TMPD/dry.out" OK); D_NC=$(status_count "$TMPD/dry.out" NOCHANGE)
mapfile -t D_BAD < <(status_hosts "$TMPD/dry.out" 'FAIL|NORESULT|UNREACHABLE')
echo
echo "=============================== 적용 요약 ==============================="
echo " 계정          : ${user}"
echo " 대상          : ${SRC_LABEL}  (${#T_HOST[@]}대${NEWIP_TXT})"
if [[ $ONCE -eq 1 ]]; then
	echo " 인프라        : ${INFRA}  (수동 입력, 이번만 사용 - 설정 파일에 저장하지 않음)"
elif [[ $IS_CCC -eq 1 ]]; then
	echo " 인프라        : ${INFRA} (CCC)  (설정: ${CONF_FILE})"
	echo " CCC 번호      : ${CCC_NUM} (binddn 계정: ${CCC_ACCT})"
else
	echo " 인프라        : ${INFRA}  (설정: ${CONF_FILE})"
fi
if [[ -n $PICKED_SITES_SUMMARY ]]; then
	echo " 자산현황에 없어 이번에 고른 사이트: ${PICKED_SITES_SUMMARY}"
fi
echo " 서비스 재시작 : ${RESTART_TXT}"
echo " auto.appl     : ${APPL_TXT}"
if [[ $IS_CCC -eq 1 ]]; then
	echo " 사이트별 (노드 수, URI 순서와 최종 URI)"
else
	echo " 사이트별 (노드 수, URI 순서와 최종 URI, appl 값)"
fi
sites_table "$TMPD/dry.out"
echo " 노드별 사이트와 IP (VIP 대역 판단)"
nodes_table "$TMPD/dry.out"
tl=$(template_lines "$TMPD/dry.out")
if [[ -n $tl ]]; then
	echo " 양식으로 전체를 바꾸는 파일"
	printf '%s\n' "$tl"
else
	echo " 양식          : 사용 안 함 (기본 방식)"
fi
echo " dry-run 결과  : OK ${D_OK}대, 이미 같은 값 ${D_NC}대, 실패 ${#D_BAD[@]}대"
echo "========================================================================="
if [[ ${#D_BAD[@]} -gt 0 ]]; then
	err "[!] dry-run 에서 실패한 노드가 있습니다 (자세한 이유는 위 dry-run 출력):"
	for h in "${D_BAD[@]}"; do err "    $h"; done
	warn "    계속 적용하면 이 노드들은 바뀌지 않거나 다시 실패할 수 있습니다. 진행 여부를 선택하십시오."
fi
if ! ask_yn "위 내용으로 실제 적용할까요? (y/N): "; then
	[[ -n ${GROUP_RES:-} ]] && echo cancelled >"$GROUP_RES"
	echo "취소"
	log "취소했으므로 노드에 아무것도 바꾸지 않았습니다."
	print_once_note
	exit 0
fi

STAGE=apply
[[ -n ${GROUP_RES:-} ]] && echo applied >"$GROUP_RES"
echo
log "적용 실행"
run_engine "$TMPD/apply.out" "${ENGC[@]}" -infra "$INFRA" -host-file "$HF_RUN" -appl-mode "$APPL_MODE" "${ENG_RESTART[@]}" -show-nodes
APPLY_RC=$ERC
if [[ $APPLY_RC -ne 0 && $APPLY_RC -ne 2 ]]; then
	STAGE=prepare
	err "[X] 적용이 설정 또는 옵션 오류로 중단됐습니다 (종료 코드 ${APPLY_RC}). 위 메시지를 확인하십시오."
	err "    엔진이 한 대도 바꾸지 않고 멈췄다면 노드는 그대로입니다. 확실하지 않으면 -check 로 확인하십시오."
	exit 1
fi
status_hosts "$TMPD/apply.out" '^(OK|NOCHANGE)$' >"$TMPD/ok.list"
mapfile -t A_BAD < <(status_hosts "$TMPD/apply.out" 'FAIL|NORESULT|UNREACHABLE')
A_OKN=$(wc -l <"$TMPD/ok.list" | tr -d ' ')
# 결과 줄(NODERESULT)이 없는 대상도 실패로 본다. 엔진이 실패로 끝났거나 성공이 확인되지 않은 대상이 있으면 성공으로 끝내지 않는다.
while IFS= read -r h; do
	A_BAD+=("$h (결과 없음)")
done < <(printf '%s\n' "${T_HOST[@]}" | awk -F'|' 'FILENAME != "-" { if ($1 == "NODERESULT") seen[$2] = 1; next } !($1 in seen)' "$TMPD/apply.out" -)
[[ ${#A_BAD[@]} -gt 0 || $APPLY_RC -ne 0 || $A_OKN -ne ${#T_HOST[@]} ]] && FINAL=3

echo
echo "=============================== 적용 결과 ==============================="
echo " 적용 성공 ${A_OKN}대 (OK $(status_count "$TMPD/apply.out" OK), 이미 같은 값 $(status_count "$TMPD/apply.out" NOCHANGE)), 실패 ${#A_BAD[@]}대"
# 이미 같은 값인 노드는 파일을 바꾸지 않았습니다. 실패가 아니라는 것을 이름으로도 보여 줍니다(10대까지).
mapfile -t A_NC < <(status_hosts "$TMPD/apply.out" '^NOCHANGE$')
if [[ ${#A_NC[@]} -gt 0 ]]; then
	nc_more=""; [[ ${#A_NC[@]} -gt 10 ]] && nc_more=" 외 $(( ${#A_NC[@]} - 10 ))대"
	echo " 이미 같은 값이라 바꾸지 않은 노드: ${A_NC[*]:0:10}${nc_more}"
fi
if [[ ${#A_BAD[@]} -gt 0 ]]; then
	err " 적용에 실패한 노드 (체크하지 않음, 이 노드들은 설정이 바뀌지 않았거나 일부만 바뀌었을 수 있습니다):"
	for h in "${A_BAD[@]}"; do err "    $h"; done
fi
echo "========================================================================="

if [[ $A_OKN -gt 0 ]]; then
	subset_hostfile "$TMPD/ok.list" "$TMPD/chk_hosts.txt" || { err "[X] 체크용 대상 파일을 만들 수 없습니다"; FINAL=1; }
	STAGE=check
	echo
	if [[ $IS_CCC -eq 1 ]]; then
		log "적용에 성공한 ${A_OKN}대만 체크합니다 (CCC 번호: ${CCC_NUM})"
	else
		log "적용에 성공한 ${A_OKN}대만 체크합니다 (auto.appl 기준: ${CHECK_APPL})"
	fi
	CHK_OPT=()
	[[ $NO_RESTART_CHECK -eq 1 ]] && CHK_OPT=(-applied-no-restart)
	run_engine "$TMPD/check.out" "${ENGC[@]}" -infra "$INFRA" -host-file "$TMPD/chk_hosts.txt" -check -check-script "$CHECK_SCRIPT" -appl-file "$CHECK_APPL" "${CHK_OPT[@]}" -show-nodes
	case $ERC in
		0) ;;
		2) err "[!] 체크에서 FAIL 이 있습니다 (위 노드 확인)."; FINAL=3 ;;
		*) err "[X] 체크를 하지 못했습니다 (종료 코드 ${ERC}). 적용은 이미 끝났으므로 -check 로 다시 확인하십시오."; FINAL=3 ;;
	esac
else
	err "[!] 적용에 성공한 노드가 없어 체크하지 않았습니다."
	FINAL=3
fi
STAGE=prepare

###############################################################################
# 다음 할 일
###############################################################################
if [[ $APPL_MODE == move ]]; then
	[[ $A_OKN -gt 0 ]] && print_move_notes
elif [[ $IS_CCC -eq 1 && $RESTART == N && $A_OKN -gt 0 ]]; then
	echo
	warn "[!] 서비스를 재시작하지 않았습니다. 설정은 재시작(또는 재부팅) 뒤에 반영됩니다."
elif [[ $NO_RESTART_CHECK -eq 1 && $A_OKN -gt 0 ]]; then
	echo
	warn "[!] 서비스를 재시작하지 않았습니다. 설정은 재시작(또는 재부팅) 뒤에 반영됩니다."
	echo "    재시작한 뒤 /appl 마운트까지 확인하십시오: $(check_cmd)   (auto.appl 위치는 /etc/auto.appl)"
fi
if [[ $FINAL -ne 0 && $A_OKN -gt 0 ]]; then
	echo
	echo "되돌리려면: LDAPC_USER=${user} $(q "$self") -rollback${TARGETS_SHOW:+ -hosts $(q "$TARGETS_SHOW")}"
fi
print_once_note
if [[ $FINAL -ne 0 ]]; then
	err "[!] 일부 노드가 실패했습니다. 종료 코드 ${FINAL}"
else
	log "모두 끝났습니다. 대상 서버 중 몇 대에 직접 접속해 설정이 반영됐는지 눈으로 확인하십시오 (실제 LDAP 로그인은 확인하지 않았습니다)."
fi
exit "$FINAL"
}

###############################################################################
# 묶음이 하나면 지금까지처럼 한 번 실행하고, 여럿이면 묶음마다 차례로 실행한 뒤 인프라별 결과를 보여 준다
###############################################################################
if [[ ${#G_INFRA[@]} -eq 1 ]]; then
	if [[ $HAS_SPEC -eq 1 ]]; then
		use_group 0
	fi
	run_flow
fi

# 묶음마다 하위 셸에서 실행한다 (한 묶음의 exit, 취소, 변수는 다음 묶음에 영향 없음). 결과는 종료 코드와 $TMPD/group_<번호>.res 로 받는다.
G_N=${#G_INFRA[@]}
groups_applied() {   # 적용을 시작한 묶음의 인프라 이름들
	local g out=""
	for ((g = 0; g < G_N; g++)); do
		[[ -f $TMPD/group_${g}.res ]] && grep -qx applied "$TMPD/group_${g}.res" && out+=" ${G_INFRA[$g]}${G_NUM[$g]:+ (CCC 번호 ${G_NUM[$g]})}"
	done
	printf '%s' "$out"
}
group_hosts_txt() {
	local g=$1 i out="" n=0
	for i in ${G_IDX[$g]}; do
		n=$((n + 1))
		if [[ $n -le 5 ]]; then out+="${out:+, }${T_HOST[$i]}"; fi
	done
	[[ $n -gt 5 ]] && out+=" 외 $((n - 5))대"
	printf '%s' "$out"
}
echo
log "${user}.txt 에 인프라가 ${G_N}가지라 인프라별로 차례로 실행합니다."
for ((g = 0; g < G_N; g++)); do
	set -- ${G_IDX[$g]}
	printf '  [%d/%d] 인프라 %-12s %s%3d대  (%s)\n' "$((g + 1))" "$G_N" "${G_INFRA[$g]}" "${G_NUM[$g]:+CCC 번호 ${G_NUM[$g]}  }" "$#" "$(group_hosts_txt "$g")"
done
set --
STAGE=groups
G_RC=()
for ((g = 0; g < G_N; g++)); do
	echo
	log "===== [$((g + 1))/${G_N}] 인프라 ${G_INFRA[$g]}${G_NUM[$g]:+ (CCC 번호 ${G_NUM[$g]})} : $(group_hosts_txt "$g") ====="
	(
		trap 'on_signal INT 130' INT
		trap 'on_signal TERM 143' TERM
		trap 'on_signal HUP 129' HUP
		trap 'on_signal QUIT 131' QUIT
		STAGE=prepare
		GROUP_RES="$TMPD/group_${g}.res"
		use_group "$g"
		run_flow
	)
	G_RC[$g]=$?
	[[ ${G_RC[$g]} -ge 128 ]] && break
done
STAGE=prepare

echo
echo "============================== 인프라별 결과 =============================="
FINAL=0
for ((g = 0; g < G_N; g++)); do
	rc=${G_RC[$g]:-}
	res=""; [[ -f $TMPD/group_${g}.res ]] && res=$(cat "$TMPD/group_${g}.res")
	set -- ${G_IDX[$g]}
	if [[ -z $rc ]]; then
		txt="실행하지 않음 (앞에서 중단)"
	elif [[ $res == cancelled ]]; then
		txt="취소 (노드는 그대로)"
	elif [[ $rc -eq 0 ]]; then
		[[ $MODE == check ]] && txt="체크 끝 (FAIL 없음)" || txt="적용과 체크 끝 (실패 없음)"
	elif [[ $rc -eq 3 ]]; then
		txt="${C_RED}일부 실패 (위 결과 확인)${C_RST}"
	elif [[ $res == applied ]]; then
		txt="${C_RED}오류로 멈춤 (종료 코드 ${rc}, 적용을 시작했으므로 일부 노드가 바뀌었을 수 있음)${C_RST}"
	else
		txt="${C_RED}오류로 멈춤 (종료 코드 ${rc}, 노드는 그대로)${C_RST}"
	fi
	printf ' [%d/%d] %-12s %s%3d대  %s\n' "$((g + 1))" "$G_N" "${G_INFRA[$g]}" "${G_NUM[$g]:+CCC 번호 ${G_NUM[$g]}  }" "$#" "$txt"
	if [[ -z $rc || ( $rc -ne 0 && $rc -ne 3 ) ]]; then
		FINAL=1
	elif [[ $rc -eq 3 && $FINAL -eq 0 ]]; then
		FINAL=3
	fi
done
set --
echo "========================================================================="
if [[ -n $(groups_applied) && $FINAL -ne 0 ]]; then
	echo "되돌리기(-rollback)는 ${user}.txt 의 모든 줄(모든 인프라)을 되돌립니다. 한 인프라만 되돌리려면 그 인프라의 목록 파일을 -hosts 로 주십시오:"
	for ((g = 0; g < G_N; g++)); do
		label=${G_INFRA[$g]}; [[ -n ${G_NUM[$g]} ]] && label+="_${G_NUM[$g]}"
		[[ -f $RUN_DIR/${user}_${label}.txt ]] && echo "  LDAPC_USER=${user} $(q "$self") -rollback -hosts $(q "$RUN_DIR/${user}_${label}.txt")"
	done
fi
if [[ $FINAL -ne 0 ]]; then
	err "[!] 실패하거나 멈춘 인프라가 있습니다. 종료 코드 ${FINAL}"
fi
exit "$FINAL"
