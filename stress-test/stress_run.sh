#!/bin/bash
# 부하테스트 자동화 래퍼 (stress-test)
# 사용법: bash stress_run.sh user.txt [-retry N] [-er 파일] [-conf 파일] [-ignore-offline]
#   user 선택(USER_ROUTE) → 단계 선택(a=cpu, b=stress) → ./stress-test 실행

# -h / --help : 도움말만 출력하고 종료 (아래 작업은 시작하지 않음)
case "${1:-}" in
-h|--help)
cat <<'HELP_EOF'
stress_run.sh - 부하테스트 실행 (user, 단계를 고른 뒤 stress-test 실행)

사용법: bash stress_run.sh <입력파일> [옵션]
        bash stress_run.sh -h    이 도움말

입력파일 (꼭 필요, 맨 앞에): 서버 이름을 한 줄에 하나씩 또는 설치 양식
  없이 실행하면 사용법만 출력하고 끝납니다.

옵션 (입력파일 뒤에. stress-test 에 그대로 전달)
  -retry N          비대화형에서 미실행 서버 자동 재실행 횟수 (기본 0)
  -er 파일          장애 목록 파일 (서버이름<TAB>장애사유)
  -conf 파일        설정 파일 (기본: conf 폴더의 <user>_setting.conf)
  -ignore-offline   접속이 안 되는 서버도 실행 (부하 감시는 제외)

실행하면 묻는 것
  단계: a = cpu, b = stress  (a, b, ab, ba 중 입력)
  user 번호: 스크립트 위쪽 USER_ROUTE 를 채운 경우만

환경변수: STRESS_USER   USER_ROUTE 가 비었을 때 쓸 user (없으면 $USER)
참고: stress-test 실행 파일이 없으면 build.sh 로 먼저 빌드합니다.
HELP_EOF
exit 0 ;;
esac

# ==== 사용자 설정 ====
GOSSH=""        # gossh 경로 (폴더 또는 파일). 비우면 설정 파일 gossh 키 → PATH 순
USER_ROUTE=""   # user 선택 스크립트 폴더 (info_mn.sh, info.sh). 비우면 STRESS_USER → $USER
# =====================

export GOSSH
sd=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

if [[ -z $1 || ! -f $1 ]]; then
	echo "사용법: bash $(basename "$0") <입력파일> [-retry N] [-er 파일] [-conf 파일]" >&2
	[[ -n $1 ]] && echo "오류: 입력 파일이 없습니다: $1" >&2
	exit 2
fi

# ==== user 선택 (AWX 01 스크립트와 같은 방식) ====
user=""
if [[ -n $USER_ROUTE ]]; then
	bash "$USER_ROUTE/info_mn.sh"
	read -p "Input Number: " user_choice
	user=$(bash "$USER_ROUTE/info.sh" "$user_choice")
	[[ -z $user ]] && { echo "오류: user 값이 없습니다 (USER_ROUTE 스크립트 확인)" >&2; exit 2; }
fi

# ==== 단계 선택 ====
while true; do
	echo "a) cpu"
	echo "b) stress"
	read -p '어떤 부하테스트를 실행할지 고르세요: ' steps || [[ -n $steps ]] || { echo "오류: 입력이 없습니다 (비대화형은 stress-test -batch 를 직접 실행)" >&2; exit 2; }
	steps=${steps// /}
	# a/b 만, 같은 글자 중복 없이 (a, b, ab, ba)
	if [[ $steps =~ ^[ab]+$ && ${#steps} -le 2 && $steps != aa && $steps != bb ]]; then
		break
	fi
	echo "a, b, ab, ba 중에서 입력하세요."
done

# ==== 바이너리 없으면 빌드 ====
if [[ ! -x $sd/stress-test ]]; then
	echo "[i] stress-test 바이너리가 없어 빌드합니다."
	bash "$sd/build.sh" || { echo "오류: 빌드 실패" >&2; exit 2; }
fi

args=()
[[ -n $user ]] && args+=(-user "$user")
"$sd/stress-test" "${args[@]}" -hosts "$1" -steps "$steps" "${@:2}"
