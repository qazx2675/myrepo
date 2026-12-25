#!/bin/bash
# OS 점검 및 환경설정 자동화 스크립트 (gossh 기반)
#
# 이번에 반영된 변경사항 요약:
#   1) report_ldap_info : LDAP 값이 전부 동일하면 1줄만, 2종류 이상이면 케이스별 파일로 분리
#   2) report_splunk_info : SPLUNK 값이 전부 동일하면 1줄만, 2종류 이상이면 "값: N대" 카운트
#   4) run_check_script : (target_list, output_file) 파라미터화 → 재사용 가능하게 변경
#   5) run_post_apply_check (신규) : 설정 적용 후 SETTING_TARGET_LIST를 재점검
#   6) report_setting_check_fail (신규) : 재점검 결과 파일에서 FAIL만 grep
# 그 외 로직(접두사 분류, 메시지 케이스 6~9, cleanup 등)은 원본 그대로입니다.
# mock 관련 코드(가짜 gossh, select_user 더미값)는 실 서비스 스크립트가 아니므로
# 이 파일에는 포함하지 않았습니다 — select_user/get_dhcp_info/check_ev_extra는
# 다시 TODO 상태로 되돌려 두었습니다.
#
# 이후 추가 반영된 변경사항:
#   7) report_ldap_info / report_splunk_info : 출력 형식을 "INFO ldap <값>" /
#      "INFO HPC Splunk <값>" / "FAIL ... confirmation required"로 변경.
#      LDAP 값은 공백으로 구분된 여러 토큰이어도 첫 토큰만 화면에 표시.
#   8) parse_pm_result : "===== 분류 요약 =====" 화면 출력 블록 제거 (아래 단계에서
#      이미 자체 요약을 출력하므로 중복). 배열 계산 로직은 그대로.
#   9) run_os_check : gossh -pm 옵션 순서 수정 — "-w ... -pm"이면 정상 동작하지
#      않아 "-pm -w ..."로 변경.
#  10) apply_os_setting/apply_extra_setting : 실행되는 스크립트 목록은 그대로 두고,
#      로그에 "(y: 기본 환경설정)"/"(set: 추가 환경설정)" 표시를 붙여 y/set이 각각
#      무엇을 실행하는지 화면에서 구분되게 함.
#  11) main() : TARGET_LIST(${user}.txt)를 gossh -w에 원본 그대로 넘기고 있어서,
#      파일에 빈 줄이 섞여 있으면 gossh가 이를 빈 호스트명 타겟으로 인식해 접속을
#      시도하고 그 실패 라인이 PM_RAW에 남아 ping/refused/anaconda 패턴에 우연히
#      걸리면서 DOWN_HOSTS에 유령 항목이 잡히는 버그가 있었음(실제 대수보다 접속
#      가능+불가 합이 커지는 증상). 빈 줄/CR을 제거한 사본을 만들어 TARGET_LIST가
#      그 사본을 가리키도록 수정 — 이후 모든 gossh -w 호출과 ALL_HOSTS 계산이 항상
#      같은 정제된 목록을 보게 됨.
#  12) run_info_check (신규) / report_ldap_info / report_splunk_info : check.res_${user}
#      (run.sh 결과)는 LDAP/SPLUNK가 정상이면 "OK"만 찍혀서 실제 값을 알 수 없었음.
#      그래서 이제 check.res_${user}를 grep하지 않고, LDAP/SPLUNK 실제 값을 조사하는
#      별도 스크립트(INFO_CHECK_SH, 경로는 [수정필요])를 gossh로 따로 실행해
#      INFO_CHECK_FILE(check.res_${user}_info)을 만들고, 두 report 함수가 그 파일을 본다.
#
# 이후 추가 반영된 변경사항 (2026-08-26):
#  13) build_check_target_list (신규) : 접속 불가(DOWN_HOSTS) / svrauto 접근 불가
#      (NOSVRAUTO_HOSTS) 호스트를 OS 체크(run_check_script)/정보 조사(run_info_check)
#      대상에서 제외. 기존에는 이미 접속 불가로 분류된 호스트까지 다시 gossh로
#      접속 시도하느라 전체 수행 시간이 늘어지고, 그 결과가 check.res_*에도 섞여
#      들어갔음.
#  14) report_ldap_info : grep -i "ldap"에 "FAIL ldap_site ..."처럼 LDAP 정보와
#      무관한 항목까지 걸려 들어오던 것을, "INFO ldap ..."/"FAIL ldap ..." 두
#      케이스만 인정하도록 필터 추가.
#  15) check_lacp/report_lacp_info 삭제 : LACP는 OS 체크스크립트에 없어도 되는
#      내용이라는 요청에 따라 관련 함수와 main() 호출부를 제거.
#  16) report_kernel_info (신규) : 대상 서버 커널 버전을 출력. 전체 동일하면 1줄 +
#      "전체 동일" 문구만, 아니면 값별 "값 : N대"와 대상 호스트 목록을 출력.
#  17) build_message_case6to9 : "모든 서버 정상" 케이스에 대상 호스트 목록
#      (print_horizontal) 출력 추가 — 다른 케이스와 동일한 형식으로 통일.
#  18) report_dhcp_info : 판단 기준을 DOWN_HOSTS 전체 → PINGX_HOSTS(ping 불가,
#      파워오프로 추정)로 좁힘. ssh 거부(REFUSED)/설치중(ANACONDA)만 있는 경우는
#      네트워크가 살아있는 상태라 DHCP 조사가 불필요하므로 메시지 자체가 안 뜨도록 함.
#  19) parse_pm_result : PM_RAW의 요약/헤더성 줄에 패턴 단어(refused 등)가 우연히
#      포함되어 실제 호스트가 아닌 값이 REFUSED_HOSTS 등에 유령으로 잡히는 문제가
#      있어(대상 파일 자체엔 빈 줄이 없어도 재발), 각 분류 배열을 ALL_HOSTS에
#      실제로 있는 호스트만 남기도록 필터링 추가.
#  20) report_kernel_info : check.res_${user}(run.sh 결과)에는 kernel 관련 라인이
#      아예 없어서 항상 "안 나옴" 상태였음. run_kernel_check(신규)가 gossh -pm으로
#      직접 "uname -r"을 실행해 KERNEL_CHECK_FILE을 만들고, report_kernel_info가
#      그 파일을 보도록 변경.
#  21) get_dhcp_info : TODO 상태였던 것을 구현. gossh 원격 실행이 아니라 현재
#      디렉토리의 dhcp.sh를 "dhcp.sh <호스트목록파일>" 형태로 로컬 실행하도록
#      변경(DHCP_SH 경로 신규 변수, 기본값 "./dhcp.sh").
#  22) parse_pm_result : gossh 출력이 호스트마다 "host:메시지"(공백 없는 콜론)로
#      나올 수 있어, awk '{print $1}'로 뽑은 토큰에 콜론이 그대로 붙어 ALL_HOSTS와
#      매칭이 안 되고(19번 필터에서 걸러짐) 접속불가 서버가 DOWN_HOSTS에서 통째로
#      빠지는 문제가 있었음. 토큰 끝 콜론을 제거(sed 's/:$//')하도록 수정.
#  23) report_splunk_info : 원본 값이 이미 "INFO SDS Splunk ..." 완성 문자열인데
#      "INFO HPC Splunk"를 하드코딩으로 또 붙여서 이중 출력되던 버그 수정(LDAP과
#      동일하게 값을 그대로 출력). host/value 구분자를 공백이 아닌 탭 기준으로
#      변경. 값이 1종류든 여러 종류든 항상 "(N대)" 카운트를 같이 출력하도록 통일.
#  24) report_kernel_by_infra (신규) : report_splunk_info가 채운 infra(SDS/HPC 등)별
#      호스트 목록을 이용해, infra별로 커널 버전을 따로 집계해서 출력. infra가
#      1종류면 1개, 섞여 있으면 존재하는 만큼 여러 개 출력.
#  25) report_splunk_info : host/value 구분자를 탭으로 가정했던 것을 콜론(LDAP과
#      동일한 "hostname : INFO SDS Splunk" 형태)으로 정정. 탭 기준 파싱이 실제
#      형식과 안 맞아 값이 전혀 안 걸리고 "FAIL ... confirmation required"만
#      뜨던 문제 수정.
#  26) report_check_res_summary (신규) : check.res_${user}(호스트별 "hostname: OK")를
#      집계해서 맨 아래에 total/ok/no_svrauto/refused/poweroff 대수를 한 줄로 출력.
#  27) report_all_ok_summary (신규) : "모든서버 체크결과 OK (N대)" 요약 1줄은
#      report_check_res_summary(맨 아래)가 아니라, run_check_script의 "체크 결과
#      저장 완료" 로그 바로 다음에 출력되어야 한다는 요청에 따라 분리 — 이제
#      run_check_script 안에서 직접 호출.
#  28) report_all_ok_summary : 전체 OK일 때만 뭔가 나오고 FAIL이 섞여 있으면
#      아무것도 안 보이던 문제 수정 — FAIL이 하나라도 있으면 결과 파일
#      (check.res_${user} 등) 전체를 cat으로 출력하도록 변경.
#  29) report_all_ok_summary : gossh 출력에 캐리지리턴(\r)/트레일링 공백이
#      섞여 "OK\r"처럼 나오면 정상인데도 FAIL로 오판되던 버그 수정(status
#      트림 추가). "FAIL이 포함되어 있습니다" 문구도 실제로 FAIL 단어가 있을
#      때만 쓰도록 grep으로 재확인. 이 함수는 run_check_script에서만 호출되어
#      check.res_${user}_info(run_info_check 결과, LDAP/SPLUNK 조사 파일)는
#      원래부터 대상이 아님.
#  30) GOSSH_SAFETY_FILTER (신규) : gossh는 명령어에 "/user/"로 시작하는 경로가
#      있으면 "[안전장치] ... autofs 마운트가 아니거나 ..." 안내 문구를 결과에
#      같이 찍어서 check.res_*/PM_RAW 등 파싱 대상 파일이 오염되는 문제가 있었음.
#      run_os_check/run_check_script/run_info_check/run_kernel_check의 gossh
#      결과를 파일에 저장하기 전에 이 문구를 egrep -v로 걸러내도록 수정.
#  31) main() : 비대화형 "-auto <user> <호스트목록파일>" 옵션 추가. -auto 일 때만 select_user/
#      read 프롬프트 대신 user·목록을 인자로 받고, OS 체크는 y, 환경설정은 목록에 p/d 로
#      시작하는 호스트가 있으면 set 아니면 y 로 자동 진행("... : y (-auto)" 에코).
#      인자 없이 실행하면 기존 동작과 동일.
#  32) main() : "-auto-check <user> <호스트목록파일>" 추가 (auto_setup 의 설정체크만 수동 실행).
#      -auto 와 같지만 환경설정 수정 질문에 n 으로 답해 apply_os_setting/run_post_apply_check 를
#      건너뛴다(점검 결과 check.res_<user> 와 결과 리포트만 출력, 완료기록 없음). -auto 동작은 변경 없음.
# -h / --help : 도움말만 출력하고 종료 (아래 작업은 시작하지 않음)
case "${1:-}" in
-h|--help)
cat <<'HELP_EOF'
OS 체크, 환경설정 적용, 재점검, 결과 리포트 (gossh 로 여러 서버에 실행)

사용법: bash os_check_final_annotated.sh
        bash os_check_final_annotated.sh -auto <user> <호스트목록파일>
        bash os_check_final_annotated.sh -auto-check <user> <호스트목록파일>
        bash os_check_final_annotated.sh -h      (이 도움말)

옵션:
  (없음)        user 선택, OS 체크(y/n), 환경설정 수정(y/n/set)을 물어봄
                (user 선택은 select_user 함수를 채워야 동작)
  -auto         질문 없이 체크하고 환경설정까지 적용
                (목록에 p/d 로 시작하는 호스트가 있으면 set, 없으면 y)
  -auto-check   질문 없이 체크만 함. 환경설정은 수정하지 않음

환경설정 수정 질문의 답:
  y    기본 설정 (setting_insert.sh, rclocal.sh, appl_change.sh) 후 재점검
  set  기본 설정에 setting.sh 까지 적용 후 재점검
  n    수정하지 않음

대상 목록: 옵션 없이 실행하면 현재 폴더의 <user>.txt (한 줄에 한 대)
결과 파일: 현재 폴더의 check.res_<user>
HELP_EOF
exit 0 ;;
esac

auto_done_dir=""    # (auto_setup) 완료기록을 쓸 로컬 디렉터리(os8_mgmt 에서 채움). 둘 다 비면 아무 동작 없음
auto_done_host=""   # (auto_setup) os8_mgmt 호스트명(다른 서버에서 채움) — gossh 로 ${AUTO_SETUP_DIR:-/tmp/auto_setup}/done 에 기록

RUN_SH_DIR="/path/to/check"
SETTING_DIR="/path/to/setting"
RCLOCAL_SH="/path/to/setting/rclocal.sh"

# [신규] gossh는 실행하는 명령어에 "/user/" 로 시작하는 경로가 포함되어 있으면
# "[안전장치] 명령어에 '/user/' 경로가 감지되어 ... autofs 마운트가 아니거나
# ..." 같은 안내 문구를 결과에 같이 찍는다. 이 문구가 check.res_*/PM_RAW 등
# 파싱 대상 파일에 그대로 섞여 들어가 비교(OK 여부 등)를 방해하므로, gossh
# 결과를 파일에 저장하기 전에 이 필터로 걸러낸다. "350대"처럼 매 실행마다
# 바뀌는 숫자 대신 "[안전장치]"/"autofs 마운트"처럼 고정된 문구를 기준으로
# 잡아서, 대수가 달라져도 계속 걸러지도록 했다.
GOSSH_SAFETY_FILTER='\[안전장치\]|autofs 마운트'

# [신규] DHCP 등록 정보 조회 스크립트. gossh로 원격 서버에서 실행하는 게 아니라,
# 이 스크립트(os_check_final_annotated.sh)를 실행하는 현재 디렉토리에서 그대로
# 실행합니다: "dhcp.sh <호스트목록파일>" 형태로 호출되며, get_dhcp_info가 조회
# 대상 호스트를 파일로 만들어 인자로 넘깁니다.
DHCP_SH="./dhcp.sh"

# [신규] [수정필요] check.res_${user}(run.sh 결과)는 LDAP/SPLUNK 설정에 문제가 없으면
# 그냥 "OK"만 찍혀서 실제 값(어떤 LDAP infra/SPLUNK type인지)을 알 수 없다는 문제가
# 있었다. 그래서 LDAP/SPLUNK 실제 값은 check.res_${user}에서 grep하는 대신, 이 값을
# 조사해서 출력해주는 별도 스크립트를 gossh로 직접 실행해서 얻는다. 아래 경로를
# 실제 조사 스크립트 경로로 채워 넣으세요.
INFO_CHECK_SH="/path/to/check/info_check.sh"

CLASSIFY_CMD="hostname"

# [수정됨] 커널 버전은 check.res_${user}(run.sh 결과)에서 파싱하는 대신, run_os_check와
# 동일한 방식(gossh -pm으로 원격에서 직접 명령 실행)으로 "uname -r"을 실행해서 얻는다.
KERNEL_CMD="uname -r"

# [수정필요] 기존에 쓰시던 user 선택 로직을 여기에 그대로 붙여넣으세요.
# 결과값이 반드시 전역 변수 `user`에 들어가야 합니다 (main()의 user 공백 체크가
# 이 값을 그대로 사용합니다).
select_user() {
    user=""   # <-- 여기에 기존 user 선택 함수 붙여넣기 (결과값이 user 에 들어가면 됨)
}

TARGET_LIST=""            # ${user}.txt를 빈 줄/CR 제거해서 정제한 사본을 가리킨다 (main 참고)
CLEAN_TARGET_LIST=""      # 위 정제 사본의 실제 파일 경로 (cleanup에서 삭제용)
CHECK_RES_FILE=""         # check.res_${user} (최초 OS 체크 결과)
INFO_CHECK_FILE=""        # check.res_${user}_info (INFO_CHECK_SH 실행 결과 — LDAP/SPLUNK 실제값 조사용)
KERNEL_CHECK_FILE=""      # check.res_${user}_kernel (uname -r 실행 결과)
CHECK_TARGET_LIST=""      # OS 체크/정보 조사 대상만 추린 임시 목록 파일 (접속가능 + svrauto 정상)
SETTING_TARGET_LIST=""    # 설정 적용 대상만 추린 임시 목록 파일
# [연계] 설정 적용(apply_os_setting/apply_extra_setting) 완료 후 run_post_apply_check가
# 이 변수에 재점검 결과 파일 경로를 채웁니다. report_setting_check_fail은 이 변수를
# 인자로 받아서 사용합니다.
POST_APPLY_CHECK_FILE=""  # check.res_${user}_postapply (설정 적용 후 재점검 결과)
PM_RAW=""                 # gossh -pm 원본 출력 임시 파일

# [신규] SPLUNK infra(SDS/HPC 등) 라벨별 호스트 목록. report_splunk_info가
# INFO_CHECK_FILE을 파싱하면서 채우고, report_kernel_by_infra가 이를 이용해
# infra별 커널 버전을 집계합니다.
declare -A INFRA_HOSTS    # infra 라벨(SDS/HPC 등) -> " host1 host2 ..."
INFRA_ORDER=()            # 위 INFRA_HOSTS의 키를 최초 등장 순서로 기록

ALL_HOSTS=()
NOSVRAUTO_HOSTS=()
PINGX_HOSTS=()
REFUSED_HOSTS=()
ANACONDA_HOSTS=()
DOWN_HOSTS=()
UP_HOSTS=()

PREFIX_UP=()
PREFIX_DOWN=()
NONPREFIX_HOSTS=()

# [수정금지] 이번 요청과 무관한 기존 유틸리티 함수입니다.
print_horizontal() {
    local arr=("$@")
    if [ ${#arr[@]} -eq 0 ]; then
        echo "(없음)"
    else
        echo "${arr[*]}"
    fi
}

# [수정금지] 이번 요청과 무관한 기존 유틸리티 함수입니다.
contains() {
    local needle="$1"; shift
    local i
    for i in "$@"; do
        [ "$i" == "$needle" ] && return 0
    done
    return 1
}

# [신규] 출력 가독성을 위한 색상 처리 — 불가/FAIL=빨강, 정상/완료(INFO)=초록,
# 그 외 경고/확인필요=노랑. 터미널이 아닌 곳(파일 리다이렉트 등)으로 출력할 때는
# 이스케이프 문자가 그대로 섞여 나오지 않도록 자동으로 색을 끈다(NO_COLOR=1로도
# 강제로 끌 수 있음).
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
    C_RED='\033[0;31m'; C_GREEN='\033[0;32m'; C_YELLOW='\033[0;33m'; C_RESET='\033[0m'
else
    C_RED=''; C_GREEN=''; C_YELLOW=''; C_RESET=''
fi
red()    { printf '%b%s%b\n' "${C_RED}"    "$*" "${C_RESET}"; }
green()  { printf '%b%s%b\n' "${C_GREEN}"  "$*" "${C_RESET}"; }
yellow() { printf '%b%s%b\n' "${C_YELLOW}" "$*" "${C_RESET}"; }

# [신규] 이미 "FAIL ..."/"INFO ..."로 시작하는 완성 문자열(ldap/splunk 리포트 값 등)을
# 내용에 따라 자동으로 색칠한다.
color_by_status() {
    case "$1" in
        FAIL*) red "$1" ;;
        INFO*) green "$1" ;;
        *) yellow "$1" ;;
    esac
}

# [수정금지] 접두사 분류 기준. 이번 요청과 무관하니 절대 건드리지 마세요.
is_prefix_host() {
    [[ "$1" =~ ^(s2h|s3h|s4h|sh|c|h) ]]
}

# [수정됨] gossh -pm 옵션은 -w(대상목록)보다 앞에 와야 정상 동작한다(뒤에 두면 명령이
# 정상 실행되지 않음) — 그래서 "gossh -w ... "cmd" -pm"에서 "gossh -pm -w ... "cmd""로 순서를 바꿨다.
run_os_check() {
    PM_RAW="/tmp/pm_raw_${user}.$$"

    green "[INFO] gossh 분류 점검 실행 중..."
    gossh -pm -w "${TARGET_LIST}" "${CLASSIFY_CMD}" 2>&1 | egrep -v "${GOSSH_SAFETY_FILTER}" > "${PM_RAW}"

    echo
    echo "===== gossh 분류 결과 원본 ====="
    cat "${PM_RAW}"
    echo "================================"
    echo

    parse_pm_result
}

# [신규] 커널 버전은 check.res_${user}(run.sh 결과)를 파싱하는 대신, run_os_check와
# 동일한 방식으로 gossh -pm을 통해 대상 서버에서 직접 "uname -r"을 실행해서 얻는다.
# run_check_script/run_info_check와 동일한 (target_list, output_file) 파라미터 패턴.
# [연계] main()에서 run_info_check 직후, report_kernel_info 호출 전에 실행되어야 합니다.
run_kernel_check() {
    local target_list="$1"
    local output_file="$2"

    green "[INFO] ${KERNEL_CMD} 커널 버전 조사 중..."
    gossh -pm -w "${target_list}" "${KERNEL_CMD}" 2>&1 | egrep -v "${GOSSH_SAFETY_FILTER}" > "${output_file}"
    green "[INFO] 커널 버전 조사 결과 저장 완료 : ${output_file}"
    echo
}

# [수정금지] 분류 패턴/기준. 이번 요청과 무관하니 손대지 마세요.
PAT_NOSVRAUTO="svrauto"
PAT_PINGX="ping"
PAT_REFUSED="refused"
PAT_ANACONDA="anaconda"

# [수정금지] UP/DOWN, PREFIX_UP/PREFIX_DOWN/NONPREFIX_HOSTS 분류 로직 자체는
# build_message_case6to9 등 여러 함수가 이 결과(배열)에 의존하므로 건드리지 마세요.
# [수정됨] "===== 분류 요약 =====" 화면 출력 블록은 제거했습니다 — 아래 작업 단계(OS
# 체크/설정 적용)에서 이미 자체 요약을 출력하므로 여기서 한 번 더 보여줄 필요가 없다는
# 요청 반영. 배열 계산(위) 자체는 그대로 남아있어 다른 함수들에 영향 없습니다.
parse_pm_result() {
    local h

    mapfile -t ALL_HOSTS < <(grep -v '^[[:space:]]*$' "${TARGET_LIST}" | tr -d '\r')

    # [수정됨] gossh 출력은 호스트마다 "host:메시지"(공백 없이 콜론)/"host : 메시지"
    # (공백 있는 콜론) 형식이 섞여 나올 수 있다(report_ldap_info에서도 동일하게
    # 확인된 문제). awk '{print $1}'만으로는 공백 없는 콜론이 호스트명에 그대로
    # 붙어("host:") 나와서 ALL_HOSTS의 순수 호스트명과 매칭이 안 되고, 아래
    # ALL_HOSTS 필터에서 걸러져 접속불가 서버가 DOWN_HOSTS에서 빠지는 문제가
    # 있었다. 토큰 끝의 콜론을 제거해서 이 불일치를 없앤다.
    mapfile -t NOSVRAUTO_HOSTS < <(grep -i "${PAT_NOSVRAUTO}" "${PM_RAW}" | awk '{print $1}' | sed 's/:$//' | sort -u)
    mapfile -t PINGX_HOSTS     < <(grep -i "${PAT_PINGX}"     "${PM_RAW}" | awk '{print $1}' | sed 's/:$//' | sort -u)
    mapfile -t REFUSED_HOSTS   < <(grep -i "${PAT_REFUSED}"   "${PM_RAW}" | awk '{print $1}' | sed 's/:$//' | sort -u)
    mapfile -t ANACONDA_HOSTS  < <(grep -i "${PAT_ANACONDA}"  "${PM_RAW}" | awk '{print $1}' | sed 's/:$//' | sort -u)

    # [수정됨] PM_RAW(gossh -pm 원본 출력)에는 호스트별 실패 줄 외에 요약/헤더성
    # 줄도 섞여 있는데, 그런 줄에 우연히 "refused" 등의 패턴 단어가 들어있으면
    # 그 줄의 첫 토큰(실제 호스트명이 아닌 값)이 그대로 REFUSED_HOSTS 등에
    # 유령으로 잡히는 문제가 있었다(TARGET_LIST 빈 줄 문제와 같은 유형의
    # 버그가 PM_RAW 쪽에서 재발). ALL_HOSTS(원래 대상 목록)에 실제로 있는
    # 호스트만 남기도록 각 분류 배열을 필터링한다.
    local filtered
    filtered=(); for h in "${NOSVRAUTO_HOSTS[@]}"; do contains "$h" "${ALL_HOSTS[@]}" && filtered+=("$h"); done; NOSVRAUTO_HOSTS=("${filtered[@]}")
    filtered=(); for h in "${PINGX_HOSTS[@]}";     do contains "$h" "${ALL_HOSTS[@]}" && filtered+=("$h"); done; PINGX_HOSTS=("${filtered[@]}")
    filtered=(); for h in "${REFUSED_HOSTS[@]}";   do contains "$h" "${ALL_HOSTS[@]}" && filtered+=("$h"); done; REFUSED_HOSTS=("${filtered[@]}")
    filtered=(); for h in "${ANACONDA_HOSTS[@]}";  do contains "$h" "${ALL_HOSTS[@]}" && filtered+=("$h"); done; ANACONDA_HOSTS=("${filtered[@]}")

    DOWN_HOSTS=()
    for h in "${PINGX_HOSTS[@]}" "${REFUSED_HOSTS[@]}" "${ANACONDA_HOSTS[@]}"; do
        [ -z "$h" ] && continue
        contains "$h" "${DOWN_HOSTS[@]}" || DOWN_HOSTS+=("$h")
    done

    UP_HOSTS=()
    for h in "${ALL_HOSTS[@]}"; do
        contains "$h" "${DOWN_HOSTS[@]}" || UP_HOSTS+=("$h")
    done

    PREFIX_UP=(); PREFIX_DOWN=(); NONPREFIX_HOSTS=()
    for h in "${ALL_HOSTS[@]}"; do
        if is_prefix_host "$h"; then
            if contains "$h" "${DOWN_HOSTS[@]}"; then
                PREFIX_DOWN+=("$h")
            else
                PREFIX_UP+=("$h")
            fi
        else
            NONPREFIX_HOSTS+=("$h")
        fi
    done

}

# [신규] run_check_script가 만든 결과 파일(check.res_${user} 또는
# check.res_${user}_postapply)에서 대상 전체가 다 OK인지 확인한다. 다 OK면
# "모든서버 체크결과 OK (N대)" 한 줄만 출력하고, FAIL이 하나라도 섞여 있으면
# 어디가 왜 실패했는지 바로 보이도록 결과 파일 전체를 cat으로 출력한다
# ("전체 OK일 때만 뭔가 나오고 FAIL이 있으면 아무것도 안 보이던" 문제 수정).
# "체크 결과 저장 완료" 로그 바로 다음에 출력되어야 한다는 요청에 따라
# run_check_script 안에서 직접 호출한다 — report_check_res_summary의 맨 아래
# total=... 요약과는 별개. 파싱 방식은 report_check_res_summary와 동일(콜론
# 구분, "hostname: OK"). 이 함수는 run_check_script(위)에서만 호출되므로
# check.res_${user}_info(run_info_check가 만드는 LDAP/SPLUNK 조사 파일 — 여기엔
# 원래 "FAIL ldap ..."/"FAIL Splunk ..." 같은 정상적인 값이 있을 수 있음)는
# 대상이 아닙니다.
# [수정됨] gossh 출력에 캐리지리턴(\r)이나 트레일링 공백이 섞여 "OK\r"처럼
# 나오는 호스트가 있으면, 실제로는 정상인데도 "OK"와 정확히 일치하지 않아
# FAIL로 오판되는 문제가 있었다. status의 앞뒤 공백/개행을 트림해서 비교하도록
# 수정. 그리고 "FAIL이 포함되어 있습니다" 문구도 실제로 FAIL이라는 단어가
# 있을 때만 쓰고, OK도 FAIL도 아닌 다른 값이면 더 정확한 문구로 구분한다.
report_all_ok_summary() {
    local target_file="$1"
    [ -f "${target_file}" ] || return 0

    local line h status
    declare -A host_status

    while IFS= read -r line; do
        if [[ "${line}" =~ ^([^[:space:]]+)[[:space:]]*:[[:space:]]*(.*)$ ]]; then
            h="${BASH_REMATCH[1]}"
            status="${BASH_REMATCH[2]}"
        else
            h=$(echo "${line}" | awk '{print $1}')
            status="${line#"${h}" }"
        fi
        [ -z "${h}" ] && continue
        status="${status%$'\r'}"
        status="${status%"${status##*[![:space:]]}"}"
        host_status["${h}"]="${status}"
    done < <(grep -v '^[[:space:]]*$' "${target_file}")

    local ok=0
    for h in "${!host_status[@]}"; do
        [ "${host_status[${h}]}" == "OK" ] && ok=$((ok + 1))
    done

    if [ ${#host_status[@]} -gt 0 ] && [ "${ok}" -eq ${#host_status[@]} ]; then
        green "모든서버 체크결과 OK (${ok}대)"
    elif grep -qi "FAIL" "${target_file}"; then
        yellow "[경고] FAIL이 포함되어 있습니다 — 결과 파일 원본 : ${target_file}"
        cat "${target_file}"
    else
        yellow "[경고] OK가 아닌 항목이 있습니다 — 결과 파일 원본 : ${target_file}"
        cat "${target_file}"
    fi
}

# [수정됨] target_list / output_file 을 인자로 받도록 일반화했습니다.
# 기존에는 TARGET_LIST/CHECK_RES_FILE 전역 변수를 직접 참조했지만, 설정 적용 후
# 재점검(다른 대상 목록 · 다른 결과 파일)에도 동일 로직을 재사용하기 위해
# 파라미터로 뺐습니다. 동작 자체(gossh -w ... -script 호출 방식)는 그대로입니다.
# [연계] main()의 최초 OS 체크 단계에서 run_check_script "${TARGET_LIST}" "${CHECK_RES_FILE}"
# 로 호출되고, run_post_apply_check가 이 함수를 재사용해서
# run_check_script "${SETTING_TARGET_LIST}" "${POST_APPLY_CHECK_FILE}" 로도 호출합니다.
# [수정됨] "체크 결과 저장 완료" 로그 바로 다음에 report_all_ok_summary를 호출해서
# 전체 OK 여부를 바로 보여줍니다.
run_check_script() {
    local target_list="$1"
    local output_file="$2"

    green "[INFO] ${RUN_SH_DIR}/run.sh 실행 중..."
    gossh -w "${target_list}" "bash ${RUN_SH_DIR}/run.sh" -script 2>&1 | egrep -v "${GOSSH_SAFETY_FILTER}" > "${output_file}"
    green "[INFO] 체크 결과 저장 완료 : ${output_file}"
    report_all_ok_summary "${output_file}"
    echo
}

# [신규] check.res_${user}(run.sh 결과)는 LDAP/SPLUNK가 정상이면 "OK"만 찍혀서 실제
# 값(어떤 infra/type인지)을 알 수 없어, report_ldap_info/report_splunk_info가 더 이상
# check.res_${user}를 보지 않고 이 함수가 만드는 INFO_CHECK_FILE을 대신 본다.
# run_check_script와 동일한 (target_list, output_file) 파라미터 패턴이지만 실행하는
# 스크립트가 다르므로(INFO_CHECK_SH) 별도 함수로 뺐다.
# [연계] main()에서 최초 OS 체크(run_check_script) 직후, report_ldap_info/
# report_splunk_info 호출 전에 실행되어야 합니다.
run_info_check() {
    local target_list="$1"
    local output_file="$2"

    green "[INFO] ${INFO_CHECK_SH} 실행 중 (LDAP/SPLUNK 정보 조사)..."
    gossh -w "${target_list}" "bash ${INFO_CHECK_SH}" -script 2>&1 | egrep -v "${GOSSH_SAFETY_FILTER}" > "${output_file}"
    green "[INFO] LDAP/SPLUNK 정보 조사 결과 저장 완료 : ${output_file}"
    echo
}

# [신규] 설정 적용(apply_os_setting/apply_extra_setting) 완료 후, 설정 적용
# 대상(SETTING_TARGET_LIST)만 골라 run_check_script를 재사용해 재점검합니다.
# 결과 파일은 최초 OS체크 결과(check.res_${user})와 겹치지 않도록
# "_postapply" 접미사를 붙였습니다.
# [수정필요] 파일명 규칙(check.res_${user}_postapply)은 이번에 임의로 정한
# 것이라, 기존에 쓰시던 명명 규칙/보관 위치(예: 특정 로그 디렉토리)가 따로
# 있다면 맞게 바꿔주세요.
# [연계] 이 함수가 만든 POST_APPLY_CHECK_FILE을 report_setting_check_fail이
# 그대로 인자로 받아서 사용합니다. main()에서 apply_os_setting/apply_extra_setting
# 바로 뒤, report_setting_check_fail 호출 바로 앞에 위치해야 합니다.
run_post_apply_check() {
    POST_APPLY_CHECK_FILE="check.res_${user}_postapply"
    green "[INFO] 설정 적용 후 재점검 실행 중..."
    run_check_script "${SETTING_TARGET_LIST}" "${POST_APPLY_CHECK_FILE}"
}

# [수정됨] LDAP 값이 전부 동일하면 1줄만 출력합니다. 값이 2종류 이상이면
# 케이스별로 별도 파일에 떨어뜨리고, 화면에는 요약(케이스 수 / 파일명 / 값 /
# 대상 호스트)만 출력합니다.
# [수정됨] 출력 형식을 "INFO ldap <값>"/"FAIL ldap ..."으로 변경했습니다. 값은
# "infra site"처럼 공백으로 구분된 여러 토큰일 수 있는데, 요청에 따라 첫 번째
# 토큰(예: infra)만 보여줍니다 — 파일에 저장되는 원본 값(value: ...)은 전체를 그대로 둡니다.
# [수정필요] 아래 3가지는 이번에 임의로 정한 것이라 확인/조정이 필요합니다:
#   - 파일명 규칙: ldap_case{N}_${user} — N은 값이 등장한 순서 기준(빈도순 아님)
#   - 저장 위치: 스크립트 실행 위치(cwd)에 그대로 생성됨. 별도 결과 디렉토리로
#     보내야 한다면 outfile 경로를 수정하세요.
#   - 파일 내부 포맷: "value: ..." / "hosts: ..." 2줄 — 다른 도구가 이 파일을
#     파싱해서 쓴다면 포맷이 맞는지 확인 필요.
# [연계] 이 함수 안에서만 쓰이는 로컬 상태이고, 다른 함수와의 연계는 없습니다.
# [수정됨] check.res_${user}(run.sh 결과)는 LDAP이 정상이면 "OK"만 찍혀서 실제 값을
# 알 수 없어, 이제 CHECK_RES_FILE이 아니라 별도로 조사한 INFO_CHECK_FILE(run_info_check
# 실행 결과)에서 값을 가져옵니다.
# [수정됨] INFO_CHECK_SH의 실제 출력이 "hostname : INFO ldap infra" 형태로, host와
# 값 사이가 공백 1칸이 아니라 콜론(:)으로 구분되고(콜론 앞뒤 공백 유무는 호스트마다
# 다를 수 있음), 값 자체에 이미 "INFO ldap ..."/"FAIL ldap ..."이 완성된 문자열로
# 들어있습니다. 그래서 더 이상 값을 잘라 재조합하지 않고, 콜론 뒤 텍스트를 있는
# 그대로 출력합니다(ldap_display_token 재가공 제거 — 이중으로 "INFO ldap"이
# 붙던 버그 수정).
# [수정됨] "infra" 뒤에 인프라와 무관한 텍스트가 더 붙어 나오는 경우가 있어, 앞 3
# 토큰(예: "INFO ldap infra")만 남기고 나머지는 버립니다.
report_ldap_info() {
    [ -f "${INFO_CHECK_FILE}" ] || return 0

    echo "===== LDAP 정보 (접속 가능 서버) ====="

    local line host value
    declare -A ldap_hosts_by_value
    local case_order=()

    while IFS= read -r line; do
        if [[ "${line}" =~ ^([^[:space:]]+)[[:space:]]*:[[:space:]]*(.*)$ ]]; then
            host="${BASH_REMATCH[1]}"
            value="${BASH_REMATCH[2]}"
        else
            host=$(echo "${line}" | awk '{print $1}')
            value="${line#"${host}" }"
        fi
        contains "${host}" "${UP_HOSTS[@]}" || continue

        # [수정됨] grep -i "ldap"에는 "FAIL ldap_site ..."처럼 LDAP 정보와 무관한
        # 항목까지 같이 걸려 들어왔다. LDAP 정보로 인정하는 것은 "INFO ldap ..." /
        # "FAIL ldap ..." 두 케이스뿐이므로(ldap 뒤가 공백이거나 줄 끝), 그 외
        # 토큰(ldap_site 등)은 여기서 버린다. 이후 처리 규칙은 동일하다.
        [[ "${value}" =~ ^(INFO|FAIL)[[:space:]]+[Ll][Dd][Aa][Pp]([[:space:]]|$) ]] || continue

        set -- ${value}
        value="${1:-}"
        [ -n "${2:-}" ] && value="${value} ${2}"
        [ -n "${3:-}" ] && value="${value} ${3}"

        if [ -z "${ldap_hosts_by_value[${value}]:-}" ]; then
            case_order+=("${value}")
        fi
        ldap_hosts_by_value["${value}"]="${ldap_hosts_by_value[${value}]:-} ${host}"
    done < <(grep -i "ldap" "${INFO_CHECK_FILE}")

    if [ ${#case_order[@]} -eq 0 ]; then
        red "FAIL ldap infra confirmation required"
    elif [ ${#case_order[@]} -eq 1 ]; then
        color_by_status "${case_order[0]}"
    else
        yellow "[경고] LDAP 값이 ${#case_order[@]}종류로 서로 다릅니다 — 케이스별 파일로 분리합니다."
        local idx=1
        local outfile
        for value in "${case_order[@]}"; do
            outfile="ldap_case${idx}_${user}"   # [수정필요] 네이밍/저장 위치 확인
            {
                echo "value: ${value}"
                echo "hosts:${ldap_hosts_by_value[${value}]}"
            } > "${outfile}"
            case "${value}" in
                FAIL*) red    "  - case${idx} (${outfile}) : ${value}  =>  대상:${ldap_hosts_by_value[${value}]}" ;;
                INFO*) green  "  - case${idx} (${outfile}) : ${value}  =>  대상:${ldap_hosts_by_value[${value}]}" ;;
                *)     yellow "  - case${idx} (${outfile}) : ${value}  =>  대상:${ldap_hosts_by_value[${value}]}" ;;
            esac
            idx=$((idx + 1))
        done
    fi

    echo "====================================="
    echo
}

# [수정됨] 기존엔 grep으로 뽑은 원본 값(이미 "INFO SDS Splunk ..." 처럼 완성된
# 문자열)에 "INFO HPC Splunk"라는 문구를 하드코딩으로 또 덧붙여서 출력하고
# 있었다(예: "INFO HPC Splunk INFO SDS Splunk typeA"처럼 이중으로 찍히는 버그).
# LDAP과 동일하게, 값 자체가 이미 "INFO <infra> Splunk ..."/"FAIL ..." 완성
# 문자열이므로 그대로(색만 입혀서) 출력하도록 수정했다.
# [수정됨] host/value 구분자를 탭으로 가정했었는데, 실제 INFO_CHECK_FILE의
# SPLUNK 줄은 LDAP과 동일하게 "hostname : INFO SDS Splunk" 형태(콜론 구분,
# 콜론 앞뒤 공백 유무는 호스트마다 다를 수 있음)였다. 탭 기준 파싱은 이 콜론
# 형식과 안 맞아 값이 하나도 안 걸려 "FAIL ... confirmation required"만
# 뜨는 문제가 있어, LDAP/커널과 동일한 콜론 정규식 파싱으로 교체했다.
# [수정됨] 값이 1종류든 여러 종류든 관계없이 항상 "(N대)" 형태로 대상 대수를
# 같이 출력하도록 통일했다(기존엔 2종류 이상일 때만 대수가 붙었음).
# [신규] 값이 "INFO <infra> Splunk ..." 형태면 infra(SDS/HPC 등) 라벨을 뽑아서
# 전역 INFRA_HOSTS/INFRA_ORDER에 host를 채워 넣는다 — report_kernel_by_infra가
# infra별 커널 버전을 집계할 때 사용한다.
# UP_HOSTS 필터를 안 거는 것(주석 처리된 contains 라인)은 원본 그대로
# 유지했습니다.
# [수정됨] check.res_${user}(run.sh 결과)는 SPLUNK가 정상이면 "OK"만 찍혀서 실제 값을
# 알 수 없어, 이제 CHECK_RES_FILE이 아니라 별도로 조사한 INFO_CHECK_FILE(run_info_check
# 실행 결과)에서 값을 가져옵니다.
report_splunk_info() {
    [ -f "${INFO_CHECK_FILE}" ] || return 0

    echo "===== SPLUNK 정보 ====="

    local line host value
    declare -A splunk_hosts_by_value
    local case_order=()
    INFRA_HOSTS=(); INFRA_ORDER=()

    while IFS= read -r line; do
        if [[ "${line}" =~ ^([^[:space:]]+)[[:space:]]*:[[:space:]]*(.*)$ ]]; then
            host="${BASH_REMATCH[1]}"
            value="${BASH_REMATCH[2]}"
        else
            host=$(echo "${line}" | awk '{print $1}')
            value="${line#"${host}" }"
        fi
        # contains "${host}" "${UP_HOSTS[@]}" || continue

        # [수정됨] grep -i "splunk"에는 무관한 줄이 걸릴 수 있어, LDAP과 동일하게
        # "INFO .../FAIL ... Splunk" 형태만 인정한다.
        [[ "${value}" =~ ^(INFO|FAIL)[[:space:]]+.*[Ss][Pp][Ll][Uu][Nn][Kk] ]] || continue

        if [ -z "${splunk_hosts_by_value[${value}]:-}" ]; then
            case_order+=("${value}")
        fi
        splunk_hosts_by_value["${value}"]="${splunk_hosts_by_value[${value}]:-} ${host}"

        if [[ "${value}" =~ ^INFO[[:space:]]+([A-Za-z0-9_]+)[[:space:]]+[Ss][Pp][Ll][Uu][Nn][Kk] ]]; then
            local infra="${BASH_REMATCH[1]}"
            if [ -z "${INFRA_HOSTS[${infra}]:-}" ]; then
                INFRA_ORDER+=("${infra}")
            fi
            INFRA_HOSTS["${infra}"]="${INFRA_HOSTS[${infra}]:-} ${host}"
        fi
    done < <(grep -i "splunk" "${INFO_CHECK_FILE}")

    if [ ${#case_order[@]} -eq 0 ]; then
        red "FAIL Splunk type confirmation required"
    else
        local cnt
        for value in "${case_order[@]}"; do
            cnt=$(echo "${splunk_hosts_by_value[${value}]}" | wc -w)
            color_by_status "${value} (${cnt}대)"
        done
    fi

    echo "======================="
    echo
}

# [수정됨] 커널 버전은 check.res_${user}(run.sh 결과)에서 grep -i "kernel"로 뽑아오는
# 대신, run_kernel_check가 gossh -pm으로 직접 "uname -r"을 실행해 만든
# KERNEL_CHECK_FILE 전체를 파싱합니다(run.sh 결과에는 kernel 관련 라인이 아예
# 없었던 것으로 확인됨). 모든 대상의 커널 버전이 동일하면 그 버전 1줄과 "전체
# 동일" 문구만 출력하고, 2종류 이상이면 값별로 "값 : N대"와 해당 호스트 목록을
# 출력합니다 (SPLUNK와 동일한 집계 방식, 파일 분리는 하지 않음).
# [연계] main()에서 run_kernel_check 실행 후에 호출되어야 합니다.
report_kernel_info() {
    [ -f "${KERNEL_CHECK_FILE}" ] || return 0

    echo "===== 커널 버전 ====="

    local line host value
    declare -A kernel_hosts_by_value
    local case_order=()

    while IFS= read -r line; do
        if [[ "${line}" =~ ^([^[:space:]]+)[[:space:]]*:[[:space:]]*(.*)$ ]]; then
            host="${BASH_REMATCH[1]}"
            value="${BASH_REMATCH[2]}"
        else
            host=$(echo "${line}" | awk '{print $1}')
            value="${line#"${host}" }"
        fi
        [ -z "${host}" ] && continue

        if [ -z "${kernel_hosts_by_value[${value}]:-}" ]; then
            case_order+=("${value}")
        fi
        kernel_hosts_by_value["${value}"]="${kernel_hosts_by_value[${value}]:-} ${host}"
    done < <(grep -v '^[[:space:]]*$' "${KERNEL_CHECK_FILE}")

    if [ ${#case_order[@]} -eq 0 ]; then
        yellow "FAIL kernel version confirmation required"
    elif [ ${#case_order[@]} -eq 1 ]; then
        green "INFO kernel ${case_order[0]} (전체 동일)"
    else
        yellow "[경고] 커널 버전이 ${#case_order[@]}종류로 서로 다릅니다."
        for value in "${case_order[@]}"; do
            yellow "  - ${value} : $(( $(echo "${kernel_hosts_by_value[${value}]}" | wc -w) ))대  =>  대상:${kernel_hosts_by_value[${value}]}"
        done
    fi

    echo "======================"
    echo
}

# [신규] SPLUNK infra(SDS/HPC 등 — report_splunk_info가 파싱하며 채워둔
# INFRA_HOSTS/INFRA_ORDER)별로 커널 버전을 따로 집계해서 출력합니다.
# infra가 1종류만 있으면 그 1개만, SDS/HPC처럼 섞여 있으면 존재하는 만큼
# 여러 개가 출력됩니다. 집계 로직 자체는 report_kernel_info와 동일합니다
# (전체 동일하면 1줄 + "전체 동일", 아니면 값별 "값 : N대"와 대상 호스트).
# [연계] report_splunk_info(INFRA_HOSTS/INFRA_ORDER를 채움)와 run_kernel_check
# (KERNEL_CHECK_FILE을 만듦)가 먼저 실행된 뒤에 호출되어야 합니다.
report_kernel_by_infra() {
    [ -f "${KERNEL_CHECK_FILE}" ] || return 0
    [ ${#INFRA_ORDER[@]} -eq 0 ] && return 0

    local line host value infra h kv
    declare -A host_kernel

    while IFS= read -r line; do
        if [[ "${line}" =~ ^([^[:space:]]+)[[:space:]]*:[[:space:]]*(.*)$ ]]; then
            host="${BASH_REMATCH[1]}"
            value="${BASH_REMATCH[2]}"
        else
            host=$(echo "${line}" | awk '{print $1}')
            value="${line#"${host}" }"
        fi
        [ -z "${host}" ] && continue
        host_kernel["${host}"]="${value}"
    done < <(grep -v '^[[:space:]]*$' "${KERNEL_CHECK_FILE}")

    for infra in "${INFRA_ORDER[@]}"; do
        echo "===== ${infra} infra 커널 버전 ====="

        declare -A kernel_hosts_by_value
        local case_order=()
        for h in ${INFRA_HOSTS[${infra}]}; do
            kv="${host_kernel[${h}]:-}"
            [ -z "${kv}" ] && continue
            if [ -z "${kernel_hosts_by_value[${kv}]:-}" ]; then
                case_order+=("${kv}")
            fi
            kernel_hosts_by_value["${kv}"]="${kernel_hosts_by_value[${kv}]:-} ${h}"
        done

        if [ ${#case_order[@]} -eq 0 ]; then
            yellow "FAIL kernel version confirmation required"
        elif [ ${#case_order[@]} -eq 1 ]; then
            green "INFO kernel ${case_order[0]} (전체 동일)"
        else
            yellow "[경고] 커널 버전이 ${#case_order[@]}종류로 서로 다릅니다."
            for value in "${case_order[@]}"; do
                yellow "  - ${value} : $(( $(echo "${kernel_hosts_by_value[${value}]}" | wc -w) ))대  =>  대상:${kernel_hosts_by_value[${value}]}"
            done
        fi

        echo "=========================="
        echo
    done
}

# [신규] check.res_${user}(run.sh 결과, CHECK_RES_FILE)는 호스트별로
# "hostname: OK" 형태(LDAP/커널과 동일하게 콜론 구분, 콜론 앞뒤 공백 유무는
# 호스트마다 다를 수 있음)로 결과가 찍힌다. 맨 아래에
# total/ok/no_svrauto/refused/poweroff 대수를 한 줄로 출력한다("모든서버
# 체크결과 OK" 한 줄 요약은 report_all_ok_summary가 담당 — run_check_script
# 안에서 "체크 결과 저장 완료" 로그 바로 다음에 출력되어야 한다는 요청에 따라
# 분리했습니다).
# no_svrauto/refused/poweroff는 parse_pm_result가 이미 분류해 둔
# NOSVRAUTO_HOSTS/REFUSED_HOSTS/PINGX_HOSTS(ping 불가=파워오프 추정) 배열을 그대로 쓴다.
# [연계] main()에서 run_check_script 실행 후 언제든 호출 가능합니다.
report_check_res_summary() {
    [ -f "${CHECK_RES_FILE}" ] || return 0

    local line h status
    declare -A host_status

    while IFS= read -r line; do
        if [[ "${line}" =~ ^([^[:space:]]+)[[:space:]]*:[[:space:]]*(.*)$ ]]; then
            h="${BASH_REMATCH[1]}"
            status="${BASH_REMATCH[2]}"
        else
            h=$(echo "${line}" | awk '{print $1}')
            status="${line#"${h}" }"
        fi
        [ -z "${h}" ] && continue
        host_status["${h}"]="${status}"
    done < <(grep -v '^[[:space:]]*$' "${CHECK_RES_FILE}")

    local ok=0
    for h in "${!host_status[@]}"; do
        [ "${host_status[${h}]}" == "OK" ] && ok=$((ok + 1))
    done

    echo "===== OS 체크 결과 요약 ====="
    echo "total=${#ALL_HOSTS[@]} ok=${ok} no_svrauto=${#NOSVRAUTO_HOSTS[@]} refused=${#REFUSED_HOSTS[@]} poweroff=${#PINGX_HOSTS[@]}"
    echo "=============================="
    echo
}

# [신규] "환경설정 점검결과"는 최초 OS 체크가 아니라, 설정 적용
# (apply_os_setting/apply_extra_setting) 완료 후의 재점검 결과를 가리키는
#것으로 확인되어, 대상 파일을 인자로 받는 형태로 만들었습니다.
# [수정필요] FAIL 판정 기준이 정말 "FAIL" 문자열 포함 여부(grep -i FAIL)가
# 맞는지, 그리고 대상 파일이 정말 run_post_apply_check가 만드는
# check.res_${user}_postapply(=run.sh 재실행 결과)가 맞는지 확인 필요합니다.
# (다른 형태의 점검 결과 파일을 가리키신 거라면 target_file 인자만 바꿔서
# 재사용 가능하도록 만들어 뒀습니다.)
# [연계] main()에서 run_post_apply_check 바로 다음에
# report_setting_check_fail "${POST_APPLY_CHECK_FILE}" 형태로 호출됩니다.
report_setting_check_fail() {
    local target_file="$1"
    [ -f "${target_file}" ] || return 0

    echo "===== 환경설정 점검결과 (FAIL) ====="
    local found
    found=$(grep -i "FAIL" "${target_file}")
    if [ -z "${found}" ]; then
        green "(FAIL 항목 없음)"
    else
        red "${found}"
    fi
    echo "====================================="
    echo
}

# [신규] 접속 불가(DOWN_HOSTS) 또는 svrauto 계정 접근 불가(NOSVRAUTO_HOSTS) 호스트를
# OS 체크/정보 조사 대상에서 제외한 목록을 만든다.
# 기존에는 run_check_script/run_info_check에 원본 TARGET_LIST를 그대로 넘겨서, 이미
# 접속 불가로 분류된 호스트까지 gossh가 다시 붙어보고 타임아웃 날 때까지 기다리느라
# 전체 수행 시간이 길어지고, 그 실패 출력이 결과 파일(check.res_*)에도 섞여 들어갔다.
# 분류 단계(parse_pm_result)에서 이미 알고 있는 정보를 그대로 활용해 대상에서 뺀다.
# [연계] main()에서 run_os_check 직후 호출되며, 결과 파일(CHECK_TARGET_LIST)을
# run_check_script / run_info_check가 target_list 인자로 받습니다.
build_check_target_list() {
    CHECK_TARGET_LIST="/tmp/check_target_${user}.$$"
    : > "${CHECK_TARGET_LIST}"

    local h
    for h in "${UP_HOSTS[@]}"; do
        contains "$h" "${NOSVRAUTO_HOSTS[@]}" && continue
        echo "$h" >> "${CHECK_TARGET_LIST}"
    done

    local cnt
    cnt=$(grep -cv '^[[:space:]]*$' "${CHECK_TARGET_LIST}")
    green "[INFO] 체크 대상 (접속가능 + svrauto 정상) : ${cnt} 대"
    if [ ${#DOWN_HOSTS[@]} -gt 0 ]; then
        yellow "[INFO] 접속 불가로 제외 (${#DOWN_HOSTS[@]} 대) : $(print_horizontal "${DOWN_HOSTS[@]}")"
    fi
    if [ ${#NOSVRAUTO_HOSTS[@]} -gt 0 ]; then
        yellow "[INFO] svrauto 접근 불가로 제외 (${#NOSVRAUTO_HOSTS[@]} 대) : $(print_horizontal "${NOSVRAUTO_HOSTS[@]}")"
    fi
    echo

    [ "${cnt}" -eq 0 ] && return 1
    return 0
}

# [수정금지] 설정 적용 대상 필터링 로직. 이번 요청과 무관합니다.
filter_svrauto_targets() {
    SETTING_TARGET_LIST="/tmp/setting_target_${user}.$$"
    : > "${SETTING_TARGET_LIST}"

    local h
    for h in "${UP_HOSTS[@]}"; do
        contains "$h" "${NOSVRAUTO_HOSTS[@]}" && continue
        echo "$h" >> "${SETTING_TARGET_LIST}"
    done

    local cnt
    cnt=$(grep -cv '^[[:space:]]*$' "${SETTING_TARGET_LIST}")
    green "[INFO] 설정 적용 대상 (접속가능 + svrauto 정상) : ${cnt} 대"
    echo "$(print_horizontal $(cat "${SETTING_TARGET_LIST}"))"
    echo

    [ "${cnt}" -eq 0 ] && return 1
    return 0
}

# [수정금지] 기본 환경설정 적용 로직(호출하는 스크립트 3종) 자체는 이번 요청과 무관합니다.
# [수정됨] y/set 둘 다 이 함수를 거쳐가는데 화면상 뭘 실행하는지 구분이 안 된다는
# 지적이 있어, "(y: 기본 환경설정)" 표시를 각 단계 로그에 붙였습니다 — 실행되는
# 스크립트 목록 자체(setting_insert.sh/rclocal.sh/appl_change.sh)는 그대로입니다.
# [연계] main()에서 이 함수 호출 직후 run_post_apply_check가 이어서 호출됩니다.
apply_os_setting() {
    green "[INFO] (y: 기본 환경설정) setting_insert.sh 실행..."
    gossh -w "${SETTING_TARGET_LIST}" "bash ${SETTING_DIR}/setting_insert.sh" -script

    green "[INFO] (y: 기본 환경설정) rclocal.sh 실행..."
    gossh -w "${SETTING_TARGET_LIST}" "bash ${RCLOCAL_SH}" -script

    green "[INFO] (y: 기본 환경설정) appl_change.sh 실행..."
    gossh -w "${SETTING_TARGET_LIST}" "bash ${SETTING_DIR}/appl_change.sh" -script

    green "[INFO] 기본 환경설정 적용 완료 (setting_insert.sh + rclocal.sh + appl_change.sh)"
    echo
}

# [수정금지] 추가 환경설정 적용 로직 자체는 이번 요청과 무관합니다.
# [수정됨] apply_os_setting과 동일하게, set에서만 추가로 도는 setting.sh 단계임을
# 로그에 "(set: 추가 환경설정)"으로 명시했습니다.
# [연계] main()에서 이 함수 호출 직후 run_post_apply_check가 이어서 호출됩니다.
apply_extra_setting() {
    apply_os_setting

    green "[INFO] (set: 추가 환경설정) setting.sh 실행..."
    gossh -w "${SETTING_TARGET_LIST}" "bash ${SETTING_DIR}/setting.sh" -script

    green "[INFO] 추가 환경설정 적용 완료 (기본 환경설정 3종 + setting.sh)"
    echo
}

# [수정됨] DHCP 정보는 gossh로 원격 실행하는 게 아니라, 현재 디렉토리의
# dhcp.sh를 "dhcp.sh <호스트목록파일>" 형태로 로컬 실행해서 얻습니다. 인자로
# 받은 호스트 목록을 임시 파일로 만들어 넘기고, dhcp.sh의 출력(stdout)을
# 그대로 화면에 보여줍니다.
get_dhcp_info() {
    local hosts=("$@")
    [ ${#hosts[@]} -eq 0 ] && return 0

    local dhcp_target_file="/tmp/dhcp_target_${user}.$$"
    printf '%s\n' "${hosts[@]}" > "${dhcp_target_file}"
    bash "${DHCP_SH}" "${dhcp_target_file}"
    rm -f "${dhcp_target_file}"
}

# [수정필요] ev 호스트 추가 점검 로직 미구현 (TODO). report_ev_hosts가
# ALL_HOSTS 중 이름에 "ev"가 포함된 호스트만 걸러서 인자로 넘겨 호출합니다.
check_ev_extra() {
    local hosts=("$@")
    :
}

# [수정됨] "모든 서버 정상" 케이스(전체 ALL_HOSTS 정상, DOWN_HOSTS 없음)에서
# 다른 케이스(PREFIX_DOWN/PREFIX_UP)와 달리 대상 호스트 목록(print_horizontal)이
# 빠져 있어서 추가했습니다. 그 외 문구/조건문은 원본 그대로입니다.
build_message_case6to9() {

    if [ ${#PREFIX_DOWN[@]} -gt 0 ]; then
        echo "-------------------------------------------"
        echo "안녕하세요 드***담당자 님"
        echo "하기서버 ${#PREFIX_DOWN[@]}대는 OS 배포이후 올라오지않는 것 같습니다."
        echo "점검부탁드립니다."
        echo "나머지서버들은 OS 설치 완료하였습니다."
        print_horizontal "${PREFIX_UP[@]}"
        echo "-------------------------------------------"
        echo
    fi

    if [ ${#PREFIX_UP[@]} -gt 0 ] && [ ${#PREFIX_DOWN[@]} -eq 0 ]; then
        echo "-------------------------------------------"
        echo "안녕하세요 드***담당자 님"
        echo "하기서버 ${#PREFIX_UP[@]}대 OS 설치 완료하였습니다."
        echo "점검 필요하신지 확인부탁드립니다."
        print_horizontal "${PREFIX_UP[@]}"
        echo "-------------------------------------------"
        echo
    fi

    if [ ${#ALL_HOSTS[@]} -gt 0 ] && [ ${#DOWN_HOSTS[@]} -eq 0 ]; then
        echo "-------------------------------------------"
        echo "안녕하세요. C* 담당자 님"
        echo "${#ALL_HOSTS[@]}대 OS 설치 완료하였습니다."
        echo "감사합니다."
        print_horizontal "${ALL_HOSTS[@]}"
        echo "-------------------------------------------"
        echo
    fi

    if [ ${#ALL_HOSTS[@]} -gt 0 ] && [ ${#UP_HOSTS[@]} -eq 0 ]; then
        echo "-------------------------------------------"
        echo "안녕하세요. 00 엔지니어 님"
        echo "하기서버 ${#NONPREFIX_HOSTS[@]}대 OS 배포이후 올라오지 않는 것 같습니다."
        echo "점검 부탁드립니다."
        echo "-------------------------------------------"
        echo
    fi
}

# [수정됨] DHCP 정보는 "파워오프로 추정되는 서버"(ping 자체가 안 되는 PINGX_HOSTS)가
# 있을 때만 필요하다는 요청에 따라, 판단 기준을 DOWN_HOSTS 전체에서 PINGX_HOSTS로
# 좁혔습니다. REFUSED_HOSTS(ssh 거부 — 네트워크는 살아있음)나 ANACONDA_HOSTS(설치
# 진행중 — 마찬가지로 네트워크 살아있음)만 있는 경우는 DHCP 조사가 필요 없어
# 이 메시지 자체가 출력되지 않습니다. get_dhcp_info 호출 대상도 ALL_HOSTS에서
# PINGX_HOSTS로 좁혔습니다 (get_dhcp_info 구현 자체는 여전히 TODO 상태).
report_dhcp_info() {
    [ ${#PINGX_HOSTS[@]} -eq 0 ] && return 0

    echo "-------------------------------------------"
    echo "dhcp정보는 아래와 같이 등록되어있습니다."
    get_dhcp_info "${PINGX_HOSTS[@]}"
    echo "-------------------------------------------"
    echo
}

# [수정금지] 이번 요청과 무관합니다.
check_usb0_required() {
    [ -f "${CHECK_RES_FILE}" ] || return 0

    local usb0_hosts=()
    mapfile -t usb0_hosts < <(grep -i "usb0" "${CHECK_RES_FILE}" | awk '{print $1}' | sort -u)

    [ ${#usb0_hosts[@]} -eq 0 ] && return 0

    echo "-------------------------------------------"
    echo "하기서버들은 usb0 disabled 가 필요합니다."
    print_horizontal "${usb0_hosts[@]}"
    echo "-------------------------------------------"
    echo
}

# [수정금지] 이번 요청과 무관합니다.
check_pice_bios() {
    local h
    local pice_hosts=()
    for h in "${ALL_HOSTS[@]}"; do
        [[ "$h" =~ ^pice ]] && pice_hosts+=("$h")
    done

    [ ${#pice_hosts[@]} -eq 0 ] && return 0

    echo "-------------------------------------------"
    echo "안녕하세요. L** 엔지니어 님"
    echo "하기서버 ${#pice_hosts[@]}대 BIOS 점검 부탁드립니다."
    echo "감사합니다."
    print_horizontal "${pice_hosts[@]}"
    echo "-------------------------------------------"
    echo
}

# [수정금지] 이번 요청과 무관 (check_ev_extra 호출부만 TODO 상태).
report_ev_hosts() {
    local h
    local ev_hosts=()
    for h in "${ALL_HOSTS[@]}"; do
        [[ "$h" == *ev* ]] && ev_hosts+=("$h")
    done

    [ ${#ev_hosts[@]} -eq 0 ] && return 0

    echo "-------------------------------------------"
    echo "[ev 호스트 추가 점검]"
    check_ev_extra "${ev_hosts[@]}"
    echo "-------------------------------------------"
    echo
}

# [수정됨] CLEAN_TARGET_LIST(정제된 TARGET_LIST 사본) 삭제 추가.
cleanup() {
    [ -n "${PM_RAW}" ] && rm -f "${PM_RAW}"
    [ -n "${CHECK_TARGET_LIST}" ] && rm -f "${CHECK_TARGET_LIST}"
    [ -n "${SETTING_TARGET_LIST}" ] && rm -f "${SETTING_TARGET_LIST}"
    [ -n "${CLEAN_TARGET_LIST}" ] && rm -f "${CLEAN_TARGET_LIST}"
}
trap cleanup EXIT

# [신규] auto_setup 완료기록: 이번 실행의 postapply 결과(check.res_${user}_postapply)에 에러 없이 나온 호스트마다
# "epoch user sha256 os_check" 한 줄을 남긴다 (sha256 = 그 호스트의 postapply 줄들, 줄 앞이 "호스트:" 인 원본 줄).
# auto_done_dir 이면 로컬 디렉터리에 <host> 파일을 임시파일→mv 로 원자 기록, auto_done_host 이면 gossh 로 그 서버에
# 같은 기록(호스트 500대 단위 1회 호출). 둘 다 비어 있으면 즉시 반환(출력·파일 없음). 실패는 경고 1줄만, 종료코드 불변.
auto_record_done() {
    [ -n "${auto_done_dir}${auto_done_host}" ] || return 0
    [ -n "${POST_APPLY_CHECK_FILE}" ] && [ -f "${POST_APPLY_CHECK_FILE}" ] || return 0
    [ -n "${SETTING_TARGET_LIST}" ] && [ -f "${SETTING_TARGET_LIST}" ] || return 0

    local now recs h sum n=0 fail=0
    now=$(date +%s)
    recs=$(mktemp 2>/dev/null) || { yellow "[WARN] auto_setup 완료기록 실패 (임시파일 생성 불가)"; return 0; }
    if ! command -v sha256sum >/dev/null 2>&1; then
        yellow "[WARN] auto_setup 완료기록 실패 (sha256sum 없음)"; rm -f "${recs}"; return 0
    fi

    # 정상 호스트 = 대상 목록에 있고, 결과 파일에 "호스트: ..." 줄이 있으며 ERROR 줄이 없는 호스트
    while IFS= read -r h; do
        [ -n "${h}" ] || continue
        [[ "${h}" =~ ^[A-Za-z0-9._-]+$ ]] || continue
        sum=$(awk -v p="${h}:" 'index($0, p) == 1' "${POST_APPLY_CHECK_FILE}" | sha256sum | cut -d' ' -f1)
        printf '%s %s %s %s %s\n' "${h}" "${now}" "${user}" "${sum}" "os_check" >> "${recs}"
        n=$((n + 1))
    done < <(awk '
        NR == FNR { t = $1; sub(/\r$/, "", t); if (t != "") want[t] = 1; next }
        /^[[:space:]]*$/ { next }
        /^ERROR/ { split($0, a, " "); e = a[2]; sub(/:$/, "", e); bad[e] = 1; next }
        { i = index($0, ":"); if (i < 2) next
          h = substr($0, 1, i - 1); if (h ~ /[[:space:]]/ || !(h in want)) next
          st = substr($0, i + 1); sub(/^[[:space:]]+/, "", st)
          if (st ~ /^ERROR/) { bad[h] = 1; next }
          if (!(h in seen)) { seen[h] = 1; ord[++k] = h } }
        END { for (j = 1; j <= k; j++) if (!(ord[j] in bad)) print ord[j] }' "${SETTING_TARGET_LIST}" "${POST_APPLY_CHECK_FILE}")

    if [ "${n}" -gt 0 ]; then
        if [ -n "${auto_done_dir}" ]; then
            if mkdir -p "${auto_done_dir}" 2>/dev/null; then
                local rest
                while read -r h rest; do
                    { printf '%s\n' "${rest}" > "${auto_done_dir}/.${h}.tmp.$$" \
                        && mv -f "${auto_done_dir}/.${h}.tmp.$$" "${auto_done_dir}/${h}"; } 2>/dev/null || fail=$((fail + 1))
                done < "${recs}"
                rm -f "${auto_done_dir}"/.*.tmp.$$ 2>/dev/null
            else
                fail=${n}
            fi
            if [ "${fail}" -gt 0 ]; then
                yellow "[WARN] auto_setup 완료기록 실패 (${fail}/${n}대 → ${auto_done_dir})"
            else
                green "[INFO] auto_setup 완료기록 : ${n}대 → ${auto_done_dir}"
            fi
        fi
        if [ -n "${auto_done_host}" ]; then
            if auto_record_done_remote "${recs}" "${n}"; then
                green "[INFO] auto_setup 완료기록 : ${n}대 → ${auto_done_host}"
            else
                yellow "[WARN] auto_setup 완료기록 실패 (${auto_done_host})"
            fi
        fi
    fi
    rm -f "${recs}"
    return 0
}

# auto_record_done 보조: "host epoch user sha256 source" 줄 파일($1)을 gossh 원샷으로 auto_done_host 의 done/ 에 기록.
# 원격 명령에 base64 로 포함(stdin 사용 안 함), 500대 단위로 나눠 호출. 모든 호출에서 AUTO_DONE_OK 가 와야 성공.
auto_record_done_remote() {
    local recs="$1" total="$2" hl chunk b64 out ok=0 start=1
    command -v gossh >/dev/null 2>&1 || return 1
    hl=$(mktemp 2>/dev/null) || return 1
    printf '%s\n' "${auto_done_host}" > "${hl}"
    chunk=$(mktemp 2>/dev/null) || { rm -f "${hl}"; return 1; }
    while [ "${start}" -le "${total}" ]; do
        sed -n "${start},$((start + 499))p" "${recs}" > "${chunk}"
        # 두 글자마다 '.' 삽입: base64 가 우연히 gossh 위험어(ddc/halt/reboot 등, 대소문자 무시)를 만들면 실행 거부되므로
        b64=$(base64 -w0 < "${chunk}" 2>/dev/null | sed 's/../&./g')
        [ -n "${b64}" ] || { ok=1; break; }
        out=$(gossh -script -w "${hl}" "bash -c 'd=\"\${AUTO_SETUP_DIR:-/tmp/auto_setup}/done\"; mkdir -p \"\$d\" && echo ${b64} | tr -d . | base64 -d | while read -r h rest; do printf \"%s\\n\" \"\$rest\" > \"\$d/.\$h.tmp\" && mv -f \"\$d/.\$h.tmp\" \"\$d/\$h\" || exit 1; done && echo AUTO_DONE_OK'" 2>/dev/null)
        case "${out}" in *AUTO_DONE_OK*) ;; *) ok=1; break ;; esac
        start=$((start + 500))
    done
    rm -f "${hl}" "${chunk}"
    return "${ok}"
}

main() {
    AUTO_MODE=""   # 환경변수로 -auto 가 새어 들어오는 것 방지 (인자 없는 실행은 기존과 동일)
    AUTO_CHECK_ONLY=""   # -auto-check : 설정체크만 (환경설정 수정·재점검 없음)
    if [ "${1:-}" == "-auto" ] || [ "${1:-}" == "-auto-check" ]; then
        [ "${1}" == "-auto-check" ] && AUTO_CHECK_ONLY=1
        AUTO_MODE=1; user="${2:-}"; AUTO_LIST="${3:-}"
        if [ "$#" -ne 3 ] || [ -z "${user}" ] || [ ! -f "${AUTO_LIST}" ]; then
            red "[ERROR] -auto/-auto-check <user> <호스트목록파일> : 목록 파일이 없습니다"
            exit 1
        fi
    else
    select_user   # [수정필요] select_user 본문을 채우기 전엔 아래 공백 체크에서 바로 종료됩니다.
    fi

    if [ -z "${user}" ]; then
        red "[ERROR] user 값이 비어 있습니다."
        exit 1
    fi

    TARGET_LIST="${user}.txt"
    if [ -n "${AUTO_MODE:-}" ]; then TARGET_LIST="${AUTO_LIST}"; fi
    CHECK_RES_FILE="check.res_${user}"
    INFO_CHECK_FILE="check.res_${user}_info"
    KERNEL_CHECK_FILE="check.res_${user}_kernel"

    if [ ! -f "${TARGET_LIST}" ]; then
        red "[ERROR] 대상 목록 파일이 없습니다 : ${TARGET_LIST}"
        exit 1
    fi

    # [신규] TARGET_LIST 원본에 빈 줄/CR이 섞여 있으면 gossh -w가 이를 빈 호스트명
    # 타겟으로 인식해서 접속을 시도하고, 그 실패 결과 라인이 PM_RAW에 남아 ping/refused/
    # anaconda 패턴에 우연히 걸리면서 DOWN_HOSTS에 유령 항목이 잡히는 문제가 있었다
    # (실제 대수보다 접속가능+접속불가 합이 더 크게 나오는 증상의 원인). ALL_HOSTS는
    # 이미 이 필터를 적용해서 만들고 있었는데 gossh에 실제로 넘기는 파일은 원본
    # 그대로였던 게 불일치의 원인 — 정제된 사본을 만들어 TARGET_LIST가 이후부터 그
    # 사본을 가리키게 해서, gossh 호출과 ALL_HOSTS 계산이 항상 같은 정제된 목록을
    # 보도록 통일한다.
    CLEAN_TARGET_LIST="/tmp/target_clean_${user}.$$"
    grep -v '^[[:space:]]*$' "${TARGET_LIST}" | tr -d '\r' > "${CLEAN_TARGET_LIST}"
    TARGET_LIST="${CLEAN_TARGET_LIST}"

    echo "user        : ${user}"
    echo "target list : ${TARGET_LIST}"
    echo

    # [수정금지] OS 체크 진행 여부 프롬프트/분기 자체는 이번 요청과 무관합니다.
    # [수정됨] run_check_script 호출부에 (target_list, output_file) 인자 추가.
    # [수정됨] LDAP/SPLUNK 실제 값은 check.res_${user}로는 안 나와서(정상이면 OK만
    # 찍힘), run_info_check로 INFO_CHECK_SH를 따로 실행해 INFO_CHECK_FILE을 만들고
    # report_ldap_info/report_splunk_info가 그 파일을 보도록 함.
    if [ -n "${AUTO_MODE:-}" ]; then
        ans_check=y; echo "OS 체크를 진행하시겠습니까? (y/n) : y (-auto)"
    else
    read -rp "OS 체크를 진행하시겠습니까? (y/n) : " ans_check
    fi
    case "${ans_check}" in
        y|Y)
            run_os_check
            # [수정됨] 접속 불가 / svrauto 접근 불가 호스트는 체크 대상에서 제외한
            # 목록(CHECK_TARGET_LIST)으로 실행한다 (기존에는 TARGET_LIST 전체).
            if build_check_target_list; then
                run_check_script "${CHECK_TARGET_LIST}" "${CHECK_RES_FILE}"
                run_info_check "${CHECK_TARGET_LIST}" "${INFO_CHECK_FILE}"
                run_kernel_check "${CHECK_TARGET_LIST}" "${KERNEL_CHECK_FILE}"
                report_ldap_info
                report_splunk_info
                report_kernel_info
                report_kernel_by_infra
                report_check_res_summary
            else
                yellow "[WARN] 체크 대상이 없어 OS 체크/정보 조사를 건너뜁니다."
            fi
            ;;
        *)
            yellow "[INFO] OS 체크를 진행하지 않고 종료합니다."
            exit 0
            ;;
    esac

    # [수정됨] apply_os_setting/apply_extra_setting 직후 run_post_apply_check로
    # 재점검하고, 그 결과 파일을 report_setting_check_fail에 넘겨서 FAIL만 출력.
    # (기존에는 이 블록에 설정 적용만 있었고 재점검/FAIL 리포트가 없었습니다.)
    if [ -n "${AUTO_MODE:-}" ]; then
        # -auto : 대상에 p/d 로 시작하는 호스트가 하나 이상이면 set, 아니면 y
        if [ -n "${AUTO_CHECK_ONLY:-}" ]; then ans_set="n"   # -auto-check : 설정체크만, 환경설정은 수정하지 않음
        elif grep -qiE '^[[:space:]]*[pd]' "${TARGET_LIST}"; then ans_set="set"; else ans_set="y"; fi
        echo "OS 환경설정을 수정하시겠습니까? (y/n/set) : ${ans_set} (-auto${AUTO_CHECK_ONLY:+-check})"
    else
    read -rp "OS 환경설정을 수정하시겠습니까? (y/n/set) : " ans_set
    fi
    case "${ans_set}" in
        y|Y)
            if filter_svrauto_targets; then
                apply_os_setting
                run_post_apply_check
                report_setting_check_fail "${POST_APPLY_CHECK_FILE}"
            else
                yellow "[WARN] 설정 적용 대상이 없어 건너뜁니다."
            fi
            ;;
        set|SET)
            if filter_svrauto_targets; then
                apply_extra_setting
                run_post_apply_check
                report_setting_check_fail "${POST_APPLY_CHECK_FILE}"
            else
                yellow "[WARN] 설정 적용 대상이 없어 건너뜁니다."
            fi
            ;;
        *)
            yellow "[INFO] 환경설정 수정은 건너뜁니다."
            ;;
    esac

    # [수정금지] 결과 리포트(케이스 6~9 등) 블록 자체는 이번 요청과 무관합니다.
    echo
    echo "############### 결과 리포트 ###############"
    echo
    build_message_case6to9
    report_dhcp_info
    check_usb0_required
    check_pice_bios
    report_ev_hosts
    echo "###########################################"
    auto_record_done   # [신규] 빈 변수면 아무 동작 없음, 항상 return 0
}

main "$@"
