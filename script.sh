#!/usr/bin/env bash
# RHEL 8.10용 3단계 파이프라인 실행 스크립트: bash script.sh
# [1/3] .xlsx (기준표, 인시던트목록 2개 이상 가능 / 과거업무량 제외 기본) -> .tsv 변환
# [2/3] worklog-autofill 규칙 기반 Glimmer 1.5(Ollama) 프롬프트 호출
# [3/3] 검증·중복정리·요약 후 최종 결과 TSV / 확인필요 TSV / 요약 리포트 생성
set -euo pipefail

# ============================================================================
# 사용자 기본 설정 (이곳에서 직접 수정 가능)
# ============================================================================
# 실행 모드: hybrid (기본, 점수 확실=규칙 즉시 확정 / 애매=AI 호출) | ai (전체 AI) | rule-only (규칙만)
RUN_MODE="${RUN_MODE:-hybrid}"
# 추론 강도: low | medium | high | xhigh | default
# (default 지정 시 API 요청에서 think 필드를 빼고 모델 기본값 사용)
THINK_LEVEL="${THINK_LEVEL:-low}"
# 어드바이저 모드: 1이면 1차 전체 low 실행 후 애매한 건만 설정 깊이(ADV_THINK 또는 THINK_LEVEL, 기본 medium)로 재판단
ADV_MODE="${ADV_MODE:-0}"
# 어드바이저 재판단 강도: 비워두면 THINK_LEVEL(medium/high/xhigh) 사용, 아니면 medium
ADV_THINK="${ADV_THINK:-}"
# 프롬프트 모드: id-only (기본, AI는 ID+confidence만 출력·문장은 파이썬 치환)
#               | compact (초단축+work 출력) | full (상세 규칙+reason 출력)
PROMPT_MODE="${PROMPT_MODE:-id-only}"
# AI 프롬프트에 넣을 기준표 후보 수 (규칙 채점은 기준표 전체 사용)
TOP_K="${TOP_K:-6}"
# AI 프롬프트에 넣을 상세 본문 최대 글자 수 (규칙 채점·슬롯 추출은 원문 전체 사용)
MAX_DETAIL_CHARS="${MAX_DETAIL_CHARS:-1500}"
# 컨텍스트 길이 (비워두면 글 길이에 따라 2048/4096/8192 자동 조정, 고정 시 숫자 입력 예: 4096)
NUM_CTX="${NUM_CTX:-}"
# 기본 Ollama 모델명 (fix_glimmer_thinking.sh / 신규 setup_ollama_glimmer.sh 생성 태그)
DEFAULT_MODEL="${DEFAULT_MODEL:-muse-glimmer-1.5:local-6c-r}"
# 단계별 산출물 폴더 저장 여부 (1=01_converted_tsv / 02_ai_calls / 03_final_summary 저장, 0=미저장)
SAVE_STAGE_FILES="${SAVE_STAGE_FILES:-1}"
# 기준표 캐시 JSON 경로 (최초 1회 로드 후 자동 저장·재사용, 비워두면 캐시 미사용)
REF_CACHE="${REF_CACHE-__DEFAULT__}"
# ============================================================================

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [[ "$REF_CACHE" == "__DEFAULT__" ]]; then
  REF_CACHE="${SCRIPT_DIR}/.worklog_ref_cache.json"
fi
PY_SCRIPT="${SCRIPT_DIR}/worklog_ai_tsv.py"
TEMP_TARGETS_FILE=""

cleanup_temp() {
  if [[ -n "${TEMP_TARGETS_FILE:-}" && -f "${TEMP_TARGETS_FILE:-}" ]]; then
    rm -f "${TEMP_TARGETS_FILE}"
  fi
}
trap cleanup_temp EXIT

# 앞뒤 공백, 감싼 따옴표('...' / "..."), 선두 ~/ 정리
clean_path() {
  local p="$1"
  # 앞뒤 공백/CR 제거
  p="${p//$'\r'/}"
  p="${p#"${p%%[![:space:]]*}"}"
  p="${p%"${p##*[![:space:]]}"}"
  # 양쪽 같은 따옴표 한 쌍 제거
  if (( ${#p} >= 2 )); then
    if [[ ( "${p:0:1}" == "'" && "${p: -1}" == "'" ) || ( "${p:0:1}" == '"' && "${p: -1}" == '"' ) ]]; then
      p="${p:1:${#p}-2}"
    fi
  fi
  # 선두 ~/ 확장
  if [[ "$p" == "~/"* ]]; then
    p="${HOME}/${p:2}"
  elif [[ "$p" == "~" ]]; then
    p="$HOME"
  fi
  printf '%s' "$p"
}

require_opt_arg() {
  local opt="$1" count="$2"
  if (( count < 2 )); then
    printf '[ERROR] 옵션 %s 에 값이 필요합니다.\n' "$opt" >&2
    exit 1
  fi
}

usage() {
  cat <<'EOF'
사용법:
  bash script.sh                 # 대화형(read) 3단계 실행 (권장, 기본 hybrid + id-only)
  bash script.sh [옵션]          # 인자 지정 3단계 실행

파이프라인 단계:
  [1/3] 입력 .xlsx -> .tsv 변환  (targets 지정 시 일치 행만 유지, 무관 행 즉시 제외)
  [2/3] 하이브리드/AI 호출·로그  (<work_dir>/02_ai_calls/ai_log.jsonl)
  [3/3] 정리·최종 결과 생성      (최종 TSV + <work_dir>/03_final_summary/)

옵션:
  --ref PATH                     기준표 파일 경로 (sabu1.txt 탭구분 텍스트 또는 .xlsx, 최초 1회 로드 후 캐시 재사용)
  --ref-cache PATH               기준표 캐시 JSON 경로 (기본: <스크립트폴더>/.worklog_ref_cache.json)
  --refresh-ref                  저장된 기준표 캐시를 무시하고 --ref 파일을 다시 읽어 캐시 갱신
  --no-ref-cache                 기준표 캐시를 읽거나 저장하지 않음
  --incident PATH [PATH ...]     인시던트목록.xlsx 경로 (필수, 2개 이상 가능)
  --history PATH                 (선택) 과거업무량.xlsx 경로 (기본 제외)
  --targets PATH                 날짜 인시던트번호 목록 (날짜 한 줄=빈 행 유지, C열 정확 일치 행만 유지)
  --settings PATH                worklog-autofill 설정 JSON (업무량_설정.json)
  --output PATH                  최종 결과 TSV 경로 (기본: worklog_result_YYYYMMDD_HHMMSS.tsv)
  --work-dir DIR                 단계별 산출물 폴더 경로 (기본: <output>_work)
  --no-work-dir                  단계별 산출물 폴더를 저장하지 않음
  --host ADDR                    Ollama 주소 (기본: 127.0.0.1:11434)
  --laya-url URL                 Laya Go 서버 /v1/systemone URL (지정 시 Ollama 대신 Laya FP32 ONNX 병렬 호출)
  --laya-workers N               Laya 병렬 요청 수 (기본: 4)
  --laya-sure-threshold F        Laya sure 판정 top 확률 임계값 (기본: 0.60)
  --model NAME                   Ollama 모델명 (기본: muse-glimmer-1.5:local-6c-r)
  --think LEVEL                  추론 강도 low|medium|high|xhigh|default (기본: low)
  --adv                          어드바이저 모드 (1차 전체 low -> 애매한 건만 설정 깊이로 재판단, ai·hybrid 모두 지원)
  --adv-think LEVEL              --adv 재판단 깊이 medium|high|xhigh|default (기본: --think가 medium 이상이면 해당 값, 아니면 medium)
  --prompt-mode MODE             프롬프트 모드 id-only|compact|full (기본: id-only)
  --top-k N                      AI 프롬프트 기준표 후보 수 (기본: 6)
  --max-detail-chars N           AI 프롬프트용 상세 내용 최대 글자 수 (기본: 1500)
  --threads N                    num_thread (기본: 6)
  --num-ctx N                    num_ctx (비워두면 기본 8192 유지)
  --timeout N                    건당 Ollama 응답 대기 초 (기본: 3600, 60분)
  --max-items N                  처리 건수 상한 (기본: 0=제한없음)
  --mode hybrid|ai|rule-only     실행 모드 (기본: hybrid)
  --no-status-col                10~11번째 상태·참고 열 제외 (A~I 9열만 출력)
  --no-prompt                    누락값이 있어도 대화형 질문 없이 즉시 실패
  --dry-run                      Ollama를 호출하지 않고 첫 건 프롬프트 미리보기만 출력
  -h, --help                     도움말 출력

※ 추가 옵션(--temperature, --sample-top-k, --sample-top-p, --hist-m, --start-row, --default-date 등)은 worklog_ai_tsv.py로 전달됩니다.
EOF
}

# 현재 폴더 또는 스크립트 폴더(SCRIPT_DIR) 기준으로 파일명만 입력해도 자동 탐색
resolve_input_file() {
  local p
  p="$(clean_path "$1")"
  if [[ -z "$p" ]]; then
    printf ''
    return 0
  fi
  if [[ -f "$p" ]]; then
    printf '%s' "$p"
    return 0
  fi
  if [[ "$p" != */* && -f "${SCRIPT_DIR}/${p}" ]]; then
    printf '%s' "${SCRIPT_DIR}/${p}"
    return 0
  fi
  printf '%s' "$p"
}

read_required_file() {
  local label="$1"
  local input=""
  while true; do
    if ! read -r -p "${label}: " input; then
      printf '\n[ERROR] 입력이 종료되었습니다(%s).\n' "$label" >&2
      return 1
    fi
    input="$(resolve_input_file "$input")"
    if [[ -z "$input" ]]; then
      printf '[WARN] 필수 파일입니다. 파일명 또는 경로를 입력하세요.\n' >&2
      continue
    fi
    if [[ ! -f "$input" ]]; then
      printf '[WARN] 파일을 찾을 수 없습니다: %s\n' "$input" >&2
      continue
    fi
    printf '%s' "$input"
    return 0
  done
}

main() {
  local ref_file=""
  local ref_cache="$REF_CACHE"
  local refresh_ref=0
  local hist_file=""
  local -a inc_files=()
  local targets_file=""
  local settings_file=""
  local output_file=""
  local output_explicit=0
  local work_dir=""
  local no_work_dir=0
  local host="127.0.0.1:11434"
  local laya_url=""
  local laya_workers="${WORKERS:-4}"
  local laya_sure_threshold="${SURE_THRESHOLD:-0.60}"
  local model="$DEFAULT_MODEL"
  local think_level="$THINK_LEVEL"
  local adv_mode="$ADV_MODE"
  local adv_think="$ADV_THINK"
  local prompt_mode="$PROMPT_MODE"
  local top_k="$TOP_K"
  local max_detail_chars="$MAX_DETAIL_CHARS"
  local num_ctx="$NUM_CTX"
  local mode="$RUN_MODE"
  local dry_run=0
  local no_prompt=0
  local cli_specified=0
  local -a extra_args=()

  while (( $# > 0 )); do
    case "$1" in
      --ref)
        require_opt_arg "$1" "$#"; ref_file="$(resolve_input_file "$2")"; cli_specified=1; shift 2 ;;
      --ref-cache)
        require_opt_arg "$1" "$#"; ref_cache="$(clean_path "$2")"; shift 2 ;;
      --refresh-ref)
        refresh_ref=1; shift ;;
      --no-ref-cache)
        ref_cache=""; shift ;;
      --history)
        require_opt_arg "$1" "$#"; hist_file="$(resolve_input_file "$2")"; cli_specified=1; shift 2 ;;
      --incident)
        require_opt_arg "$1" "$#"; cli_specified=1; shift
        local got_inc=0
        while (( $# > 0 )) && [[ "$1" != --* && "$1" != "-h" ]]; do
          inc_files+=("$(resolve_input_file "$1")")
          got_inc=1
          shift
        done
        if (( got_inc == 0 )); then
          printf '[ERROR] --incident 뒤에 파일 경로가 필요합니다.\n' >&2
          exit 1
        fi
        ;;
      --targets)
        require_opt_arg "$1" "$#"; targets_file="$(resolve_input_file "$2")"; shift 2 ;;
      --settings)
        require_opt_arg "$1" "$#"; settings_file="$(resolve_input_file "$2")"; shift 2 ;;
      --output)
        require_opt_arg "$1" "$#"; output_file="$(clean_path "$2")"; output_explicit=1; shift 2 ;;
      --work-dir)
        require_opt_arg "$1" "$#"; work_dir="$(clean_path "$2")"; shift 2 ;;
      --no-work-dir)
        no_work_dir=1; shift ;;
      --host)
        require_opt_arg "$1" "$#"; host="$2"; shift 2 ;;
      --laya-url)
        require_opt_arg "$1" "$#"; laya_url="$2"; shift 2 ;;
      --laya-workers)
        require_opt_arg "$1" "$#"; laya_workers="$2"; shift 2 ;;
      --laya-sure-threshold)
        require_opt_arg "$1" "$#"; laya_sure_threshold="$2"; shift 2 ;;
      --model)
        require_opt_arg "$1" "$#"; model="$2"; shift 2 ;;
      --think)
        require_opt_arg "$1" "$#"; think_level="$2"; shift 2 ;;
      --adv)
        adv_mode=1; shift ;;
      --adv-think)
        require_opt_arg "$1" "$#"; adv_think="$2"; shift 2 ;;
      --prompt-mode)
        require_opt_arg "$1" "$#"; prompt_mode="$2"; shift 2 ;;
      --top-k)
        require_opt_arg "$1" "$#"; top_k="$2"; shift 2 ;;
      --max-detail-chars)
        require_opt_arg "$1" "$#"; max_detail_chars="$2"; shift 2 ;;
      --num-ctx)
        require_opt_arg "$1" "$#"; num_ctx="$2"; shift 2 ;;
      --mode)
        require_opt_arg "$1" "$#"; mode="$2"; shift 2 ;;
      --dry-run)
        dry_run=1; shift ;;
      --no-prompt)
        no_prompt=1; shift ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        extra_args+=("$1"); shift ;;
    esac
  done

  case "$mode" in
    hybrid|ai|rule-only) ;;
    *)
      printf '[ERROR] --mode(RUN_MODE) 값은 hybrid, ai, rule-only 중 하나여야 합니다: %s\n' "$mode" >&2
      exit 1
      ;;
  esac
  case "$think_level" in
    low|medium|high|xhigh|default) ;;
    *)
      printf '[ERROR] --think(THINK_LEVEL) 값은 low, medium, high, xhigh, default 중 하나여야 합니다: %s\n' "$think_level" >&2
      exit 1
      ;;
  esac
  case "$adv_think" in
    ""|medium|high|xhigh|default) ;;
    *)
      printf '[ERROR] --adv-think(ADV_THINK) 값은 비워두거나 medium, high, xhigh, default 중 하나여야 합니다: %s\n' "$adv_think" >&2
      exit 1
      ;;
  esac
  case "$prompt_mode" in
    id-only|compact|full) ;;
    *)
      printf '[ERROR] --prompt-mode(PROMPT_MODE) 값은 id-only, compact, full 중 하나여야 합니다: %s\n' "$prompt_mode" >&2
      exit 1
      ;;
  esac
  if ! [[ "$top_k" =~ ^[0-9]+$ ]] || (( 10#$top_k < 1 )); then
    printf '[ERROR] --top-k(TOP_K) 값은 1 이상의 정수여야 합니다: %s\n' "$top_k" >&2
    exit 1
  fi
  if ! [[ "$max_detail_chars" =~ ^[0-9]+$ ]]; then
    printf '[ERROR] --max-detail-chars(MAX_DETAIL_CHARS) 값은 0 이상의 정수여야 합니다: %s\n' "$max_detail_chars" >&2
    exit 1
  fi
  if [[ -n "$num_ctx" ]]; then
    if ! [[ "$num_ctx" =~ ^[0-9]+$ ]] || (( 10#$num_ctx < 256 )); then
      printf '[ERROR] --num-ctx(NUM_CTX) 값은 비워두거나 256 이상의 정수여야 합니다: %s\n' "$num_ctx" >&2
      exit 1
    fi
  fi
  if ! [[ "$laya_workers" =~ ^[0-9]+$ ]] || (( 10#$laya_workers < 1 )); then
    printf '[ERROR] --laya-workers(WORKERS) 값은 1 이상의 정수여야 합니다: %s\n' "$laya_workers" >&2
    exit 1
  fi
  if ! [[ "$laya_sure_threshold" =~ ^([0-9]+(\.[0-9]+)?|\.[0-9]+)$ ]]; then
    printf '[ERROR] --laya-sure-threshold(SURE_THRESHOLD) 값은 0.0~1.0 숫자여야 합니다: %s\n' "$laya_sure_threshold" >&2
    exit 1
  fi

  if ! command -v python3 >/dev/null 2>&1; then
    printf '[ERROR] python3 명령을 찾을 수 없습니다. (RHEL 8 표준: sudo dnf install -y python3)\n' >&2
    exit 1
  fi

  if [[ ! -f "$PY_SCRIPT" ]]; then
    printf '[ERROR] 실행 스크립트를 찾을 수 없습니다: %s\n' "$PY_SCRIPT" >&2
    exit 1
  fi

  # 대화형(read) 입력: 인자가 빠졌고 --no-prompt가 아닌 경우 실행 (과거업무량은 제외)
  if [[ "$no_prompt" -eq 0 ]]; then
    if [[ -z "$ref_file" || ${#inc_files[@]} -eq 0 ]]; then
      printf '=== [1/3] .xlsx->.tsv 변환 -> [2/3] 하이브리드/AI 프롬프트 호출 -> [3/3] 정리·최종 결과 ===\n'
      printf '※ 같은 폴더(현재/스크립트 경로)의 파일은 경로 없이 파일명만 입력해도 됩니다. (과거업무량 제외)\n\n'
    fi

    # 1) 기준표: sabu1.txt(우선) / sabu1.xlsx 또는 저장된 캐시 자동 선택, 없으면 직접 입력 (서브셸 없이 read)
    if [[ -z "$ref_file" ]]; then
      local auto_ref=""
      auto_ref="$(resolve_input_file "sabu1.txt")"
      if [[ ! -f "$auto_ref" ]]; then
        auto_ref="$(resolve_input_file "sabu1.xlsx")"
      fi
      if [[ "$refresh_ref" -eq 0 && -n "$ref_cache" && -f "$ref_cache" ]]; then
        if [[ -f "$auto_ref" ]]; then
          ref_file="$auto_ref"
          printf '1) 기준표 자동 선택됨: %s (변경 없으면 저장된 캐시 재사용)\n' "$ref_file"
        else
          printf '1) 저장된 기준표 캐시 재사용: %s (교체 시 --refresh-ref 또는 --ref sabu1.txt)\n' "$ref_cache"
        fi
      elif [[ "$refresh_ref" -eq 0 && -f "$auto_ref" ]]; then
        ref_file="$auto_ref"
        printf '1) 기준표 자동 선택됨: %s (최초 1회 로드 후 캐시 저장)\n' "$ref_file"
      else
        local ref_in=""
        while true; do
          if ! read -r -p "1) 기준표(sabu1.txt 또는 .xlsx) 파일명 또는 경로: " ref_in; then
            printf '\n[ERROR] 입력이 종료되었습니다(기준표).\n' >&2
            exit 1
          fi
          ref_in="$(resolve_input_file "$ref_in")"
          if [[ -z "$ref_in" ]]; then
            printf '[WARN] 필수 파일입니다. 파일명 또는 경로를 입력하세요.\n' >&2
            continue
          fi
          if [[ ! -f "$ref_in" ]]; then
            printf '[WARN] 파일을 찾을 수 없습니다: %s\n' "$ref_in" >&2
            continue
          fi
          ref_file="$ref_in"
          break
        done
        printf '   -> 선택됨: %s\n' "$ref_file"
      fi
    fi

    # 2) 인시던트목록: 현재(또는 스크립트) 경로의 ICDT_*.xlsx 전부 자동 선택, 없으면 직접 입력
    if (( ${#inc_files[@]} == 0 )); then
      local -a auto_incs=()
      local icdt_f=""
      shopt -s nullglob
      for icdt_f in ICDT_*.xlsx; do
        [[ -f "$icdt_f" ]] && auto_incs+=("$icdt_f")
      done
      if (( ${#auto_incs[@]} == 0 )) && [[ "$SCRIPT_DIR" != "$PWD" ]]; then
        for icdt_f in "${SCRIPT_DIR}"/ICDT_*.xlsx; do
          [[ -f "$icdt_f" ]] && auto_incs+=("$icdt_f")
        done
      fi
      shopt -u nullglob

      if (( ${#auto_incs[@]} > 0 )); then
        inc_files=("${auto_incs[@]}")
        printf '2) 인시던트목록 자동 선택됨 (%d개):\n' "${#inc_files[@]}"
        local aidx=1
        for icdt_f in "${inc_files[@]}"; do
          printf '   -> #%d: %s\n' "$aidx" "$icdt_f"
          aidx=$((aidx + 1))
        done
      else
        printf '2) 인시던트목록.xlsx 파일명 또는 경로 입력 (2개 이상 가능, 추가할 파일이 없으면 빈 Enter)\n'
        local idx=1 line=""
        while true; do
          if (( idx == 1 )); then
            if ! read -r -p "   인시던트목록 #${idx} (필수): " line; then
              break
            fi
          else
            if ! read -r -p "   인시던트목록 #${idx} (끝내려면 Enter): " line; then
              break
            fi
          fi
          line="$(resolve_input_file "$line")"
          if [[ -z "$line" ]]; then
            if (( ${#inc_files[@]} == 0 )); then
              printf '[WARN] 최소 1개 이상의 인시던트목록 파일이 필요합니다.\n' >&2
              continue
            fi
            break
          fi
          if [[ ! -f "$line" ]]; then
            printf '[WARN] 파일을 찾을 수 없습니다: %s\n' "$line" >&2
            continue
          fi
          # 중복 입력 방지 안내
          local dup=0 existing=""
          for existing in "${inc_files[@]}"; do
            if [[ "$existing" == "$line" ]]; then
              dup=1
              break
            fi
          done
          if [[ "$dup" -eq 1 ]]; then
            printf '[WARN] 이미 추가된 파일입니다: %s\n' "$line" >&2
            continue
          fi
          inc_files+=("$line")
          printf '   -> 추가됨 (#%d): %s\n' "${#inc_files[@]}" "$line"
          idx=$((idx + 1))
        done
      fi
    fi

    # 대화형 모드로 진입했을 때(CLI 필수 인자를 안 넘긴 경우) 선택 항목도 read로 받는다.
    if [[ "$cli_specified" -eq 0 ]]; then
      if [[ -z "$targets_file" ]]; then
        printf '\n3) 처리 대상(날짜 인시던트번호) 입력 방식 선택\n'
        printf '   [Enter / 1] targets.txt 파일 사용 (기본값=targets.txt — 일치 행만 유지, 무관 행 전부 제외)\n'
        printf '   [2] 날짜 인시던트번호 직접 여러 줄 붙여넣기 (일치 행만 유지, 빈 줄 입력 시 종료)\n'
        printf '   [3] 인시던트 파일 전체 처리 (대상 필터 없음, 대량 파일 주의)\n'
        local t_choice=""
        if read -r -p "   선택 [Enter=targets.txt / 1 / 2 / 3]: " t_choice; then
          t_choice="$(clean_path "$t_choice")"
          case "$t_choice" in
            "")
              local default_tp=""
              default_tp="$(resolve_input_file "targets.txt")"
              if [[ -f "$default_tp" ]]; then
                targets_file="$default_tp"
                printf '   -> 기본 대상 파일 선택됨: %s\n' "$targets_file"
              else
                printf '[WARN] 기본 파일 targets.txt 를 찾을 수 없습니다. (다른 파일명 입력 또는 Enter=전체 처리)\n' >&2
                local tp=""
                while true; do
                  if ! read -r -p "   대상 파일명 또는 경로 (전체 처리 Enter): " tp; then
                    break
                  fi
                  tp="$(resolve_input_file "$tp")"
                  if [[ -z "$tp" ]]; then
                    break
                  fi
                  if [[ -f "$tp" ]]; then
                    targets_file="$tp"
                    printf '   -> 선택됨: %s\n' "$targets_file"
                    break
                  fi
                  printf '[WARN] 파일을 찾을 수 없습니다: %s\n' "$tp" >&2
                done
              fi
              ;;
            1)
              local tp=""
              while true; do
                if ! read -r -p "   대상 파일명 또는 경로 (Enter = targets.txt): " tp; then
                  break
                fi
                if [[ -z "$(clean_path "$tp")" ]]; then
                  tp="$(resolve_input_file "targets.txt")"
                  if [[ -f "$tp" ]]; then
                    targets_file="$tp"
                    printf '   -> 기본 대상 파일 선택됨: %s\n' "$targets_file"
                    break
                  fi
                  printf '[WARN] 기본 파일 targets.txt 를 찾을 수 없습니다. 파일명을 입력하거나 건너뛰려면 - 입력\n' >&2
                  continue
                fi
                if [[ "$(clean_path "$tp")" == "-" ]]; then
                  break
                fi
                tp="$(resolve_input_file "$tp")"
                if [[ -f "$tp" ]]; then
                  targets_file="$tp"
                  printf '   -> 선택됨: %s\n' "$targets_file"
                  break
                fi
                printf '[WARN] 파일을 찾을 수 없습니다: %s\n' "$tp" >&2
              done
              ;;
            2)
              TEMP_TARGETS_FILE="$(mktemp /var/tmp/worklog-targets-XXXXXX.txt)"
              printf '   예시: 2026-12-28 REQ1112222  (입력 종료: 빈 줄 Enter)\n'
              local tline="" tcount=0
              while IFS= read -r -p "   > " tline; do
                tline="${tline//$'\r'/}"
                if [[ -z "${tline//[[:space:]]/}" ]]; then
                  break
                fi
                printf '%s\n' "$tline" >> "$TEMP_TARGETS_FILE"
                tcount=$((tcount + 1))
              done
              if (( tcount > 0 )); then
                targets_file="$TEMP_TARGETS_FILE"
                printf '   -> 직접 입력 %d줄 저장 완료\n' "$tcount"
              else
                rm -f "$TEMP_TARGETS_FILE"
                TEMP_TARGETS_FILE=""
              fi
              ;;
            3)
              ;;
            *)
              printf '   [WARN] 알 수 없는 선택(%s) — 대상 필터 없이 전체 처리합니다.\n' "$t_choice" >&2
              ;;
          esac
        fi
      fi

      if [[ "$dry_run" -eq 0 ]]; then
        printf '\n4) 실행 모드 선택\n'
        if [[ -n "$laya_url" ]]; then
          printf '   [1] 하이브리드 (확실=규칙 즉시 확정 / 애매=Laya ONNX 병렬 호출, workers=%s)\n' "$laya_workers"
          printf '   [2] 전체 Laya 실행 (모든 대상 Laya FP32 ONNX 병렬 호출, workers=%s)\n' "$laya_workers"
        else
          printf '   [1] 하이브리드 (확실=규칙 즉시 확정 / 애매=AI 호출, prompt=%s)\n' "$prompt_mode"
          printf '   [2] 전체 AI 실행 (모든 대상 Glimmer 1.5 AI 호출)\n'
        fi
        printf '   [3] 규칙 기반만 즉시 실행 (rule-only, 대량 파일 빠른 확인용)\n'
        printf '   [4] 프롬프트/요청 미리보기만 (dry-run, AI 호출 없음)\n'
        local m_choice=""
        if read -r -p "   선택 [1/2/3/4, Enter=기본(${mode})]: " m_choice; then
          m_choice="$(clean_path "$m_choice")"
          case "$m_choice" in
            1) mode="hybrid" ;;
            2) mode="ai" ;;
            3) mode="rule-only" ;;
            4) dry_run=1 ;;
            "") ;;
            *) printf '   [WARN] 알 수 없는 선택(%s) — 기존 모드(%s) 유지\n' "$m_choice" "$mode" >&2 ;;
          esac
        fi
      fi

      if [[ "$dry_run" -eq 0 && -z "$laya_url" && ( "$mode" == "hybrid" || "$mode" == "ai" ) ]]; then
        printf '\n5) 추론 강도 선택 (Enter = low)\n'
        printf '   [1 / Enter] low        (기본, 가장 빠름)\n'
        printf '   [2]         medium     (전체 중간 깊이)\n'
        printf '   [3]         high       (전체 높은 깊이)\n'
        printf '   [4]         adv-medium (어드바이저: 전체 low -> 애매한 건만 medium 재판단)\n'
        printf '   [5]         adv-high   (어드바이저: 전체 low -> 애매한 건만 high 재판단)\n'
        local th_choice=""
        if read -r -p "   선택 [Enter=low / 1 / 2 / 3 / 4 / 5]: " th_choice; then
          th_choice="$(clean_path "$th_choice")"
          case "$th_choice" in
            ""|1|low)
              think_level="low"; adv_mode=0; adv_think="" ;;
            2|medium)
              think_level="medium"; adv_mode=0; adv_think="" ;;
            3|high)
              think_level="high"; adv_mode=0; adv_think="" ;;
            4|adv-medium|adv)
              think_level="low"; adv_mode=1; adv_think="medium" ;;
            5|adv-high)
              think_level="low"; adv_mode=1; adv_think="high" ;;
            *)
              printf '   [WARN] 알 수 없는 선택(%s) — 기본값(low)으로 진행합니다.\n' "$th_choice" >&2
              think_level="low"; adv_mode=0; adv_think="" ;;
          esac
        fi
      fi
    fi
  fi

  if [[ -z "$output_file" ]]; then
    output_file="worklog_result_$(date '+%Y%m%d_%H%M%S').tsv"
  fi

  if [[ "$SAVE_STAGE_FILES" -eq 1 && "$no_work_dir" -eq 0 && -z "$work_dir" && "$output_file" != "-" ]]; then
    if [[ "$dry_run" -eq 0 || "$output_explicit" -eq 1 ]]; then
      local out_dir out_name out_stem
      out_dir="$(dirname "$output_file")"
      out_name="$(basename "$output_file")"
      if [[ "$out_name" == *.* ]]; then
        out_stem="${out_name%.*}"
      else
        out_stem="$out_name"
      fi
      if [[ "$out_dir" == "." ]]; then
        work_dir="${out_stem}_work"
      else
        work_dir="${out_dir%/}/${out_stem}_work"
      fi
    fi
  fi

  if [[ "$refresh_ref" -eq 1 && -z "$ref_file" ]]; then
    printf '[ERROR] --refresh-ref 사용 시 --ref 기준표.xlsx 경로가 필요합니다.\n' >&2
    usage >&2
    exit 1
  fi

  if [[ ( -z "$ref_file" && ( -z "$ref_cache" || ! -f "$ref_cache" ) ) || ${#inc_files[@]} -eq 0 ]]; then
    printf '[ERROR] --ref(또는 저장된 기준표 캐시) 와 --incident 파일 경로가 필요합니다.\n' >&2
    usage >&2
    exit 1
  fi

  local f
  if [[ -n "$ref_file" && ! -f "$ref_file" ]]; then
    printf '[ERROR] 파일을 찾을 수 없습니다: %s\n' "$ref_file" >&2
    exit 1
  fi
  for f in "${inc_files[@]}"; do
    if [[ ! -f "$f" ]]; then
      printf '[ERROR] 파일을 찾을 수 없습니다: %s\n' "$f" >&2
      exit 1
    fi
  done

  if [[ -n "$hist_file" && ! -f "$hist_file" ]]; then
    printf '[ERROR] 과거업무량 파일을 찾을 수 없습니다: %s\n' "$hist_file" >&2
    exit 1
  fi

  if [[ -n "$targets_file" && ! -f "$targets_file" ]]; then
    printf '[ERROR] 대상 목록 파일을 찾을 수 없습니다: %s\n' "$targets_file" >&2
    exit 1
  fi

  # AI/하이브리드 모드일 때 엔진 응답 사전 확인 (Laya 모드 시 Ollama 검사 생략)
  if [[ "$dry_run" -eq 0 && ( "$mode" == "ai" || "$mode" == "hybrid" ) ]]; then
    if [[ -n "$laya_url" ]]; then
      local laya_health="${laya_url%/v1/systemone}/health"
      if command -v curl >/dev/null 2>&1; then
        if ! curl -fsS --max-time 3 "$laya_health" >/dev/null 2>&1; then
          printf '[WARN] Laya 서버(%s)에 아직 연결되지 않습니다. (백그라운드 로딩 중이면 자동 대기합니다)\n' "$laya_health" >&2
        fi
      fi
    else
      local ipv6_any='[::]'
      local api_host="$host"
      api_host="${api_host/"0.0.0.0"/127.0.0.1}"
      api_host="${api_host/"$ipv6_any"/127.0.0.1}"
      if command -v curl >/dev/null 2>&1; then
        if ! curl -fsS --max-time 3 "http://${api_host}/api/tags" >/dev/null 2>&1; then
          printf '[WARN] Ollama API(http://%s)에 연결되지 않습니다.\n' "$api_host" >&2
          printf '[WARN] 서비스 확인: systemctl status ollama  또는  --mode rule-only / --dry-run 사용\n' >&2
        fi
      fi
      if command -v ollama >/dev/null 2>&1; then
        local installed_models=""
        installed_models="$(ollama list 2>/dev/null | awk 'NR>1 {print $1}' || true)"
        if [[ -n "$installed_models" ]]; then
          if ! grep -Fxq "$model" <<< "$installed_models"; then
            if grep -Fxq "muse-glimmer-1.5:local-6c" <<< "$installed_models"; then
              printf '[WARN] 모델 %s 이(가) 아직 없습니다 (기존 muse-glimmer-1.5:local-6c 감지).\n' "$model" >&2
              printf '[WARN] 먼저 bash fix_glimmer_thinking.sh 를 실행하거나 --model muse-glimmer-1.5:local-6c --think default 옵션을 쓰세요.\n' >&2
            fi
          fi
        fi
      fi
    fi
  fi

  local ref_label=""
  if [[ -n "$ref_file" ]]; then
    ref_label="$(basename "$ref_file")"
  else
    ref_label="캐시($(basename "$ref_cache"))"
  fi
  local hist_label="제외"
  if [[ -n "$hist_file" ]]; then
    hist_label="$(basename "$hist_file")"
  fi
  local ctx_label="자동(2048~8192)"
  if [[ -n "$num_ctx" ]]; then
    ctx_label="$num_ctx"
  fi
  local think_label="$think_level"
  if [[ "$adv_mode" == "1" ]]; then
    local eff_adv="$adv_think"
    if [[ -z "$eff_adv" ]]; then
      case "$think_level" in
        medium|high|xhigh) eff_adv="$think_level" ;;
        *) eff_adv="medium" ;;
      esac
    fi
    think_label="low->${eff_adv}(ADV)"
  fi
  if [[ -n "$laya_url" ]]; then
    printf '\n[INFO] 실행 요약: 기준표=%s / 과거=%s / 인시던트=%d개 / 모드=%s / 엔진=Laya-FP32-ONNX / workers=%s / top_k=%s / detail=%s자 / 단계폴더=%s\n' \
      "$ref_label" "$hist_label" "${#inc_files[@]}" \
      "$( [[ "$dry_run" -eq 1 ]] && echo "dry-run" || echo "$mode" )" \
      "$laya_workers" "$top_k" "$max_detail_chars" "${work_dir:-미저장}" >&2
  else
    printf '\n[INFO] 실행 요약: 기준표=%s / 과거=%s / 인시던트=%d개 / 모드=%s / 모델=%s / think=%s / prompt=%s / top_k=%s / detail=%s자 / ctx=%s / 단계폴더=%s\n' \
      "$ref_label" "$hist_label" "${#inc_files[@]}" \
      "$( [[ "$dry_run" -eq 1 ]] && echo "dry-run" || echo "$mode" )" \
      "$model" "$think_label" "$prompt_mode" "$top_k" "$max_detail_chars" "$ctx_label" "${work_dir:-미저장}" >&2
  fi

  local -a cmd=(
    python3 "$PY_SCRIPT"
    --incident "${inc_files[@]}"
    --output "$output_file"
    --host "$host"
    --model "$model"
    --think "$think_level"
    --prompt-mode "$prompt_mode"
    --top-k "$top_k"
    --max-detail-chars "$max_detail_chars"
    --mode "$mode"
  )
  if [[ -n "$ref_file" ]]; then
    cmd+=(--ref "$ref_file")
  fi
  if [[ -n "$ref_cache" ]]; then
    cmd+=(--ref-cache "$ref_cache")
  fi
  if [[ "$refresh_ref" -eq 1 ]]; then
    cmd+=(--refresh-ref)
  fi
  if [[ "$adv_mode" == "1" ]]; then
    cmd+=(--adv)
  fi
  if [[ -n "$adv_think" ]]; then
    cmd+=(--adv-think "$adv_think")
  fi
  if [[ -n "$laya_url" ]]; then
    cmd+=(--laya-url "$laya_url" --laya-workers "$laya_workers" --laya-sure-threshold "$laya_sure_threshold")
  fi
  if [[ -n "$num_ctx" ]]; then
    cmd+=(--num-ctx "$num_ctx")
  fi
  if [[ -n "$hist_file" ]]; then
    cmd+=(--history "$hist_file")
  fi
  if [[ -n "$work_dir" ]]; then
    cmd+=(--work-dir "$work_dir")
  fi
  if [[ -n "$targets_file" ]]; then
    cmd+=(--targets "$targets_file")
  fi
  if [[ -n "$settings_file" ]]; then
    cmd+=(--settings "$settings_file")
  fi
  if [[ "$dry_run" -eq 1 ]]; then
    cmd+=(--dry-run)
  fi
  if (( ${#extra_args[@]} > 0 )); then
    cmd+=("${extra_args[@]}")
  fi

  # TEMP_TARGETS_FILE 정리가 필요하면 exec 대신 호출 후 반환코드 전달
  if [[ -n "$TEMP_TARGETS_FILE" ]]; then
    "${cmd[@]}"
    return $?
  fi
  exec "${cmd[@]}"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
