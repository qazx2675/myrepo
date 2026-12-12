#!/usr/bin/env bash
# health_check.sh — RHEL/Rocky 크리티컬 로그·OS설치일·사용량 점검 오케스트레이션 스크립트
set -euo pipefail

# ==== [0] 환경 변수 설정 (운영 환경에 맞게 상단 변수를 채워 사용하세요) ====
GOSSH_BIN="${GOSSH_BIN:-}"                   # gossh 경로가 /usr/local/bin 등에 없을 때 직접 지정 (예: /opt/bin/gossh)
USER_ROUTE="${USER_ROUTE:-}"                 # AWX 스타일 사용자 선택 스크립트 경로 (info_mn.sh, info.sh 위치). 비우면 생략
HOSTS_DIR="${HOSTS_DIR:-}"                   # USER_ROUTE 사용 시 ${HOSTS_DIR}/${user}.txt 사용 (비우면 스크립트 디렉터리)
DEFAULT_HOSTS="${DEFAULT_HOSTS:-hosts.txt}"  # USER_ROUTE 미사용 시 기본 호스트 목록 파일
CONFIG_FILE="${CONFIG_FILE:-}"               # 설정 JSON 경로 (비우면 내장 기본값 사용)
REPORT_DIR="${REPORT_DIR:-LOG}"              # 리포트 저장 디렉터리

SCRIPT_DIR="$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" && pwd)"
BIN_PATH="${SCRIPT_DIR}/rhel-health-check"

# ==== 색상 출력 ====
if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
	ESC=$'\033'
	CYAN="${ESC}[1;36m"; GREEN="${ESC}[1;32m"; YELLOW="${ESC}[1;33m"; RED="${ESC}[1;31m"; RST="${ESC}[0m"
else
	CYAN=""; GREEN=""; YELLOW=""; RED=""; RST=""
fi

info() { printf '%s[INFO]%s %s\n' "$CYAN" "$RST" "$*"; }
warn() { printf '%s[WARN]%s %s\n' "$YELLOW" "$RST" "$*"; }
err()  { printf '%s[ERR]%s %s\n' "$RED" "$RST" "$*" >&2; }

usage() {
	cat <<'EOF'
사용법: ./health_check.sh [옵션] [-- <rhel-health-check 추가 플래그>]

옵션:
  -y, --non-interactive   대화형 질문 없이 기본값/환경변수/인자로 즉시 실행
  --hosts <파일>          점검 대상 호스트 목록 파일 지정
  --gossh <경로>          gossh 실행 파일 경로 지정 (GOSSH_BIN 오버라이드)
  --config <파일>         설정 JSON 경로 지정
  --from <YYYY-MM-DD>    sar 시작일 지정
  --to <YYYY-MM-DD>      sar 종료일 지정
  --threshold <퍼센트>    사용률 경보 임계값(%) 지정 (기본 90)
  --color <모드>          색상 출력 모드 (auto|always|never)
  --out <파일>            리포트 저장 경로 지정
  -h, --help              도움말 출력

환경변수:
  GOSSH_BIN               gossh 실행 파일 경로
  HEALTH_USER             USER_ROUTE 사용 시 사용자 메뉴 생략 후 해당 user 적용
EOF
}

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
		--color)     CLI_COLOR="${2:-}"; shift 2 ;;
		--out)       CLI_OUT="${2:-}"; shift 2 ;;
		-h|--help) usage; exit 0 ;;
		--) shift; EXTRA_ARGS+=("$@"); break ;;
		*) EXTRA_ARGS+=("$1"); shift ;;
	esac
done

# ==== [1] user 선택 (AWX 스타일, USER_ROUTE 지정 시에만 활성화) ====
selected_user=""
select_user() {
	if [[ -n "${HEALTH_USER:-}" && "$HEALTH_USER" =~ ^[A-Za-z0-9._-]+$ ]]; then
		selected_user="$HEALTH_USER"
		info "user : ${selected_user} (HEALTH_USER)"
		return 0
	fi
	if [[ -z "$USER_ROUTE" ]]; then
		return 0
	fi
	if [[ ! -f "${USER_ROUTE}/info_mn.sh" || ! -f "${USER_ROUTE}/info.sh" ]]; then
		err "USER_ROUTE 경로에 info_mn.sh 또는 info.sh가 없습니다: ${USER_ROUTE}"
		exit 1
	fi
	bash "${USER_ROUTE}/info_mn.sh"
	local user_choice=""
	read -r -p "Input Number: " user_choice
	selected_user="$(bash "${USER_ROUTE}/info.sh" "$user_choice")"
	if [[ -z "$selected_user" ]]; then
		err "user 값이 비어 있습니다 (info.sh 확인)"
		exit 1
	fi
	info "선택된 user: ${selected_user}"
}

select_user

# ==== [2] 호스트 파일 · 설정 · gossh 경로 해석 ====
HOSTS_FILE="$DEFAULT_HOSTS"
if [[ -n "$selected_user" ]]; then
	base_dir="${HOSTS_DIR:-$SCRIPT_DIR}"
	HOSTS_FILE="${base_dir}/${selected_user}.txt"
fi
[[ -n "$CLI_HOSTS" ]] && HOSTS_FILE="$CLI_HOSTS"

EFF_CONFIG="${CLI_CONFIG:-$CONFIG_FILE}"
EFF_GOSSH="${CLI_GOSSH:-${GOSSH_BIN:-${GOSSH_BIN_ENV:-}}}"
if [[ -z "$EFF_GOSSH" && -n "${GOSSH_BIN:-}" ]]; then
	EFF_GOSSH="$GOSSH_BIN"
fi
if [[ -z "$EFF_GOSSH" ]]; then
	if command -v gossh >/dev/null 2>&1; then
		EFF_GOSSH="$(command -v gossh)"
	elif [[ -x /usr/local/bin/gossh ]]; then
		EFF_GOSSH="/usr/local/bin/gossh"
	fi
fi

# ==== [3] 실행 바이너리 확인 (폐쇄망 사전 빌드 우선, 없으면 go build) ====
if [[ ! -x "$BIN_PATH" ]]; then
	if command -v go >/dev/null 2>&1 && [[ -f "${SCRIPT_DIR}/go.mod" ]]; then
		warn "사전 빌드 바이너리가 없어 소스로 빌드합니다..."
		(cd "$SCRIPT_DIR" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$BIN_PATH" .)
	else
		err "실행 바이너리를 찾을 수 없습니다: ${BIN_PATH}"
		exit 1
	fi
fi

# ==== [4] 추가 옵션 대화형 선택 (Enter = 기본값) ====
ROTATED_CNT="1"
ALL_LOGS=0
CHECK_DATE=""
ALL_REBOOTS=0
REBOOT_DEPTH="300"
NO_SAR=0
SAR_FROM="${CLI_FROM}"
SAR_TO="${CLI_TO}"
SAR_THRESHOLD="${CLI_THRESHOLD:-90}"
COLOR_MODE="${CLI_COLOR}"

if [[ "$NON_INTERACTIVE" -eq 0 ]]; then
	echo ""
	info "=== RHEL/Rocky 크리티컬 로그 점검 옵션 설정 (Enter=기본값) ==="

	read -r -p "1) 호스트 목록 파일 [${HOSTS_FILE}]: " _ans
	[[ -n "$_ans" ]] && HOSTS_FILE="$_ans"

	if [[ -z "$EFF_GOSSH" ]]; then
		read -r -p "2) gossh 실행 파일 경로 (미입력 시 config.json 러너 사용): " _ans
		[[ -n "$_ans" ]] && EFF_GOSSH="$_ans"
	else
		read -r -p "2) gossh 경로 [${EFF_GOSSH}]: " _ans
		[[ -n "$_ans" ]] && EFF_GOSSH="$_ans"
	fi

	read -r -p "3) 로테이션 로그(messages-*) 검사 개수 (0=현재만, 1=최근1개, all=전체) [1]: " _ans
	case "${_ans,,}" in
		all) ALL_LOGS=1 ;;
		"")  ROTATED_CNT="1" ;;
		*)   ROTATED_CNT="$_ans" ;;
	esac

	read -r -p "4) 특정일 추가 검사 (YYYY-MM-DD, Enter=생략): " _ans
	[[ -n "$_ans" ]] && CHECK_DATE="$_ans"

	read -r -p "5) 보관 로그 내 모든 재부팅 확인 여부 (y/N) [N]: " _ans
	[[ "${_ans,,}" == "y" || "${_ans,,}" == "yes" ]] && ALL_REBOOTS=1

	read -r -p "6) 재부팅 전후 확인 줄 수 [300]: " _ans
	[[ -n "$_ans" ]] && REBOOT_DEPTH="$_ans"

	read -r -p "7) sar CPU/MEM 사용량 점검 포함 여부 (Y/n) [Y]: " _ans
	if [[ "${_ans,,}" == "n" || "${_ans,,}" == "no" ]]; then
		NO_SAR=1
	else
		read -r -p "   - sar 시작일 (YYYY-MM-DD, Enter=30일 전): " _ans
		[[ -n "$_ans" ]] && SAR_FROM="$_ans"
		read -r -p "   - sar 종료일 (YYYY-MM-DD, Enter=오늘): " _ans
		[[ -n "$_ans" ]] && SAR_TO="$_ans"
		read -r -p "   - sar 경보 임계값(%) [90]: " _ans
		[[ -n "$_ans" ]] && SAR_THRESHOLD="$_ans"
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
exec "$BIN_PATH" "${CMD_ARGS[@]}"
