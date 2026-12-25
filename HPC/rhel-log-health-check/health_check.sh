#!/usr/bin/env bash
# health_check.sh — RHEL/Rocky 크리티컬 로그·OS설치일·사용량 점검 오케스트레이션 스크립트

# 스크립트 전체를 ( ... ) 서브셸로 감싼다. 내용을 실수로 터미널에 붙여넣어도 셸이 괄호가 닫힐 때까지
# 다 읽은 뒤 서브셸에서만 실행하므로 set -e·exit·exec가 현재 셸을 닫지 않고, 아래 확인으로 아무것도 실행하지 않는다.
(
case $- in
	*i*) printf '# health_check.sh: 터미널에 붙여넣은 내용으로 보여 실행하지 않습니다. ./health_check.sh 로 실행하세요.\n'; exit 0 ;;
esac
set -euo pipefail

# ==== [0] 환경 변수 설정 (운영 환경에 맞게 상단 변수를 채워 사용하세요) ====
GOSSH_BIN="${GOSSH_BIN:-}"                   # gossh 경로가 /usr/local/bin 등에 없을 때 직접 지정 (예: /opt/bin/gossh)
USER_ROUTE="${USER_ROUTE:-}"                 # awx_node_info.sh user 선택 스크립트(또는 info_mn.sh/info.sh 디렉터리) 경로. 비우면 생략
HOSTS_DIR="${HOSTS_DIR:-}"                   # user 선택 시 ${HOSTS_DIR}/${user}.txt 사용 (비우면 스크립트 디렉터리/현재 경로)
DEFAULT_HOSTS="${DEFAULT_HOSTS:-hosts.txt}"  # USER_ROUTE 미사용 시 기본 호스트 목록 파일
CONFIG_FILE="${CONFIG_FILE:-}"               # 설정 JSON 경로 (비우면 내장 기본값 사용)
REPORT_DIR="${REPORT_DIR:-LOG}"              # 리포트 저장 디렉터리
HW_INFO="${HW_INFO:-}"                       # hw_info(하드웨어 상태) 경로. 비우면 PATH의 hw_info, /opt/hw_info/hw_info.sh 순으로 찾음

SCRIPT_DIR="$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" && pwd)"
BIN_PATH="${SCRIPT_DIR}/rhel-health-check"

# ==== 색상 출력 ====
if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
	ESC=$'\033'
	CYAN="${ESC}[1;36m"; GREEN="${ESC}[1;32m"; YELLOW="${ESC}[1;33m"; RED="${ESC}[1;31m"; RST="${ESC}[0m"
else
	CYAN=""; GREEN=""; YELLOW=""; RED=""; RST=""
fi

# 안내 줄은 "# "로 시작해, 화면 출력을 복사해 터미널에 붙여넣어도 주석으로 처리된다.
info() { printf '# %s[INFO]%s %s\n' "$CYAN" "$RST" "$*"; }
warn() { printf '# %s[WARN]%s %s\n' "$YELLOW" "$RST" "$*"; }
err()  { printf '# %s[ERR]%s %s\n' "$RED" "$RST" "$*" >&2; }

usage() {
	cat <<'EOF'
사용법: ./health_check.sh [옵션] [-- <rhel-health-check 추가 플래그>]
       ./health_check.sh hw [hw_info 옵션]     하드웨어 상태만 보기 (hw_info 가 실행)

옵션:
  -y, --non-interactive   대화형 질문 없이 기본값/환경변수/인자로 즉시 실행
  --hosts <파일>          점검 대상 호스트 목록 파일 지정
  --gossh <경로>          gossh 실행 파일 경로 지정 (GOSSH_BIN 오버라이드)
  --config <파일>         설정 JSON 경로 지정
  --from <YYYY-MM-DD>    sar 시작일 지정
  --to <YYYY-MM-DD>      sar 종료일 지정
  --threshold <퍼센트>    사용률 경보 임계값(%) 지정 (기본 90)
  --no-sar                sar CPU/MEM 사용량 점검 생략
  --color <모드>          색상 출력 모드 (auto|always|never)
  --out <파일>            리포트 저장 경로 지정
  --no-compare            지난 점검과 비교하지 않음 (비교 기록도 바꾸지 않음)
  --hw                    로그 점검이 끝나면 같은 서버들의 하드웨어 상태(BMC)를 hw_info 로 이어서 점검
  -J [경유서버]           (--hw 와 함께) BMC에 직접 닿지 않을 때 이 서버를 거쳐 접속. 이름을 빼면 REDFISH_SSH_JUMP의 서버. 로그 점검에는 쓰지 않음
  -h, --help              도움말 출력

환경변수:
  GOSSH_BIN               gossh 실행 파일 경로
  HW_INFO                 hw_info 실행 파일 경로
  HEALTH_USER             USER_ROUTE 사용 시 사용자 메뉴 생략 후 해당 user 적용
EOF
}

# 하드웨어 상태(부품 고장, BMC 장애 기록)는 이 툴이 아니라 hw_info가 맡는다. 찾은 경로를 HW_BIN에 둔다.
find_hw_info() {
	HW_BIN="$HW_INFO"
	[[ -n "$HW_BIN" ]] || HW_BIN="$(command -v hw_info 2>/dev/null || true)"
	[[ -n "$HW_BIN" ]] || HW_BIN=/opt/hw_info/hw_info.sh
	if [[ ! -f "$HW_BIN" ]]; then
		err "hw_info를 찾을 수 없습니다: ${HW_BIN} (hw_info 폴더에서 bash install.sh 로 설치하거나 HW_INFO에 경로를 적으세요)"
		exit 1
	fi
}

if [[ "${1:-}" == "hw" ]]; then
	shift
	find_hw_info
	info "하드웨어 상태는 hw_info가 맡습니다: ${HW_BIN}"
	exec bash "$HW_BIN" "$@"
fi

NO_SAR=0
WITH_HW=0
CLI_JUMP=""
NON_INTERACTIVE=0
CLI_HOSTS=""
CLI_GOSSH=""
CLI_CONFIG=""
CLI_FROM=""
CLI_TO=""
CLI_THRESHOLD=""
CLI_COLOR=""
CLI_OUT=""
EXTRA_ARGS=()

while [[ $# -gt 0 ]]; do
	case "$1" in
		-y|--non-interactive) NON_INTERACTIVE=1; shift ;;
		--hosts)     CLI_HOSTS="${2:-}"; shift 2 ;;
		--gossh)     CLI_GOSSH="${2:-}"; shift 2 ;;
		--config)    CLI_CONFIG="${2:-}"; shift 2 ;;
		--from)      CLI_FROM="${2:-}"; shift 2 ;;
		--to)        CLI_TO="${2:-}"; shift 2 ;;
		--threshold) CLI_THRESHOLD="${2:-}"; shift 2 ;;
		--no-sar)    NO_SAR=1; shift ;;
		--color)     CLI_COLOR="${2:-}"; shift 2 ;;
		--out)       CLI_OUT="${2:-}"; shift 2 ;;
		--no-compare) EXTRA_ARGS+=(-no-compare); shift ;;
		--hw)        WITH_HW=1; shift ;;
		-J|--J)
			if [[ $# -ge 2 && "$2" != -* ]]; then
				CLI_JUMP="$2"; shift 2
				[[ -n "$CLI_JUMP" ]] || { err "-J 에는 경유 서버 이름이 필요합니다"; exit 1; }
			else # 이름을 빼면 환경변수 REDFISH_SSH_JUMP에 정한 서버
				CLI_JUMP="${REDFISH_SSH_JUMP:-}"; shift
				case "$(printf '%s' "$CLI_JUMP" | tr '[:upper:]' '[:lower:]')" in
					""|off|0|no|none|false) err "-J 에 경유 서버 이름이 없고 REDFISH_SSH_JUMP도 정해져 있지 않습니다"; exit 1 ;;
				esac
			fi ;;
		-h|--help) usage; exit 0 ;;
		--) shift; EXTRA_ARGS+=("$@"); break ;;
		*) EXTRA_ARGS+=("$1"); shift ;;
	esac
done

if [[ -n "$CLI_JUMP" && "$WITH_HW" -eq 0 ]]; then
	err "-J 는 --hw 와 함께만 씁니다 (로그 점검의 경유는 설정 JSON의 gossh_args에 적습니다)"
	exit 1
fi
[[ "$WITH_HW" -eq 0 ]] || find_hw_info # 긴 로그 점검을 하기 전에 있는지 확인

# ==== [1] user 선택 (awx_node_info.sh 방식, USER_ROUTE 지정 시 {user}.txt 자동 연결) ====
selected_user=""
select_user() {
	local env_user="${HEALTH_USER:-${AWX_USER:-}}"
	if [[ -n "$env_user" && "$env_user" =~ ^[A-Za-z0-9._-]+$ ]]; then
		selected_user="$env_user"
		info "user : ${selected_user}"
		return 0
	fi
	if [[ -z "$USER_ROUTE" ]]; then
		return 0
	fi
	if [[ -d "$USER_ROUTE" ]]; then
		if [[ ! -f "${USER_ROUTE}/info_mn.sh" || ! -f "${USER_ROUTE}/info.sh" ]]; then
			err "USER_ROUTE 디렉터리에 info_mn.sh 또는 info.sh가 없습니다: ${USER_ROUTE}"
			exit 1
		fi
		bash "${USER_ROUTE}/info_mn.sh"
		local user_choice=""
		read -r -p "Input Number: " user_choice
		selected_user="$(bash "${USER_ROUTE}/info.sh" "$user_choice")"
	elif [[ -f "$USER_ROUTE" ]]; then
		selected_user="$(bash "$USER_ROUTE")"
	else
		err "USER_ROUTE 경로를 찾을 수 없습니다: ${USER_ROUTE}"
		exit 1
	fi
	if [[ -z "$selected_user" ]]; then
		err "user 값이 비어 있습니다 (USER_ROUTE 확인)"
		exit 1
	fi
	info "선택된 user: ${selected_user}"
}

select_user

# ==== [2] 호스트 파일 · 설정 · gossh 경로 해석 ====
HOSTS_FILE="$DEFAULT_HOSTS"
if [[ -n "$selected_user" ]]; then
	if [[ -n "$HOSTS_DIR" ]]; then
		HOSTS_FILE="${HOSTS_DIR}/${selected_user}.txt"
	elif [[ -f "${SCRIPT_DIR}/${selected_user}.txt" ]]; then
		HOSTS_FILE="${SCRIPT_DIR}/${selected_user}.txt"
	elif [[ -f "${selected_user}.txt" ]]; then
		HOSTS_FILE="${selected_user}.txt"
	else
		HOSTS_FILE="${SCRIPT_DIR}/${selected_user}.txt"
	fi
fi
[[ -n "$CLI_HOSTS" ]] && HOSTS_FILE="$CLI_HOSTS"
info "대상 호스트 파일: ${HOSTS_FILE}"

EFF_CONFIG="${CLI_CONFIG:-$CONFIG_FILE}"
EFF_GOSSH="${CLI_GOSSH:-${GOSSH_BIN:-}}"
if [[ -z "$EFF_GOSSH" ]]; then
	if command -v gossh >/dev/null 2>&1; then
		EFF_GOSSH="$(command -v gossh)"
	elif [[ -x /usr/local/bin/gossh ]]; then
		EFF_GOSSH="/usr/local/bin/gossh"
	fi
fi

# ==== [3] 실행 바이너리 확인 (저장소에 함께 든 사전 빌드 바이너리 사용) ====
if [[ ! -x "$BIN_PATH" ]]; then
	err "실행 바이너리를 찾을 수 없거나 실행 권한이 없습니다: ${BIN_PATH} (chmod +x rhel-health-check)"
	exit 1
fi

# ==== [4] 추가 옵션 설정 (보관 로그·재부팅 전체·전후 1000줄·sar 90% 기본 적용, 대화형은 user 미선택 시에만 호스트 질의) ====
# 로테이션 기본값은 전체: 최근 1개만 보면 그 이전 재부팅이 리포트에서 빠진다.
ROTATED_CNT="all"
ALL_LOGS=1
CHECK_DATE=""
ALL_REBOOTS=1
REBOOT_DEPTH="1000"
SAR_FROM="${CLI_FROM}"
SAR_TO="${CLI_TO}"
SAR_THRESHOLD="${CLI_THRESHOLD:-90}"
COLOR_MODE="${CLI_COLOR}"

if [[ "$NON_INTERACTIVE" -eq 0 ]]; then
	echo ""
	info "=== RHEL/Rocky 크리티컬 로그 점검 옵션 설정 (Enter=기본값) ==="

	if [[ -z "$selected_user" && -z "$CLI_HOSTS" ]]; then
		read -r -p "0) 호스트 목록 파일 [${HOSTS_FILE}]: " _ans
		[[ -n "$_ans" ]] && HOSTS_FILE="$_ans"
	fi

	read -r -p "1) 로테이션 로그(messages-*, messages.N) 검사 개수 (0=현재만, 1=최근1개, all=전체) [all]: " _ans
	case "${_ans,,}" in
		all|"") ALL_LOGS=1 ;;
		*)      ALL_LOGS=0; ROTATED_CNT="$_ans" ;;
	esac

	read -r -p "2) 특정일 추가 검사 (YYYY-MM-DD, Enter=생략): " _ans
	[[ -n "$_ans" ]] && CHECK_DATE="$_ans"

	read -r -p "3) 사용량(sar) 특정 기간 지정 조사 여부 (y/N) [N]: " _ans
	if [[ "${_ans,,}" == "y" || "${_ans,,}" == "yes" ]]; then
		read -r -p "   - sar 시작일 (YYYY-MM-DD, Enter=30일 전): " _ans
		[[ -n "$_ans" ]] && SAR_FROM="$_ans"
		read -r -p "   - sar 종료일 (YYYY-MM-DD, Enter=오늘): " _ans
		[[ -n "$_ans" ]] && SAR_TO="$_ans"
	fi
	echo ""
fi

if [[ ! -f "$HOSTS_FILE" ]]; then
	err "호스트 목록 파일이 없습니다: ${HOSTS_FILE}"
	exit 1
fi

mkdir -p "$REPORT_DIR"
if [[ -n "$CLI_OUT" ]]; then
	OUT_FILE="$CLI_OUT"
else
	ts="$(date '+%Y%m%d-%H%M%S')"
	pfx=""
	[[ -n "$selected_user" ]] && pfx="${selected_user}-"
	OUT_FILE="${REPORT_DIR}/health-report-${pfx}${ts}.txt"
fi

CMD_ARGS=(-hosts "$HOSTS_FILE" -out "$OUT_FILE" -reboot-depth "$REBOOT_DEPTH" -threshold "$SAR_THRESHOLD")
[[ -n "$EFF_CONFIG" ]] && CMD_ARGS+=(-config "$EFF_CONFIG")
[[ -n "$EFF_GOSSH" ]]  && CMD_ARGS+=(-gossh-bin "$EFF_GOSSH")
[[ -n "$COLOR_MODE" ]] && CMD_ARGS+=(-color "$COLOR_MODE")
if [[ "$ALL_LOGS" -eq 1 ]]; then
	CMD_ARGS+=(-all-logs)
else
	CMD_ARGS+=(-rotated "$ROTATED_CNT")
fi
[[ -n "$CHECK_DATE" ]]    && CMD_ARGS+=(-date "$CHECK_DATE")
[[ "$ALL_REBOOTS" -eq 1 ]] && CMD_ARGS+=(-all-reboots)
if [[ "$NO_SAR" -eq 1 ]]; then
	CMD_ARGS+=(-no-sar)
else
	[[ -n "$SAR_FROM" ]] && CMD_ARGS+=(-from "$SAR_FROM")
	[[ -n "$SAR_TO" ]]   && CMD_ARGS+=(-to "$SAR_TO")
fi
if [[ ${#EXTRA_ARGS[@]} -gt 0 ]]; then
	CMD_ARGS+=("${EXTRA_ARGS[@]}")
fi

info "실행: ${BIN_PATH} ${CMD_ARGS[*]}"
[[ "$WITH_HW" -eq 1 ]] || exec "$BIN_PATH" "${CMD_ARGS[@]}"

rc=0
"$BIN_PATH" "${CMD_ARGS[@]}" || rc=$?
HW_ARGS=(-user "$HOSTS_FILE")
[[ -n "$CLI_JUMP" ]] && HW_ARGS+=(-J "$CLI_JUMP")
info "하드웨어 상태 점검으로 넘어갑니다: ${HW_BIN} ${HW_ARGS[*]}"
bash "$HW_BIN" "${HW_ARGS[@]}" || rc=$?
exit "$rc"
)
