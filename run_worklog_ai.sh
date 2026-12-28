#!/usr/bin/env bash
# RHEL 8.10용 worklog-autofill 규칙 기반 3개 .xlsx -> Glimmer 1.5(Ollama) -> TSV 실행 래퍼
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PY_SCRIPT="${SCRIPT_DIR}/worklog_ai_tsv.py"

usage() {
  cat <<'EOF'
사용법: run_worklog_ai.sh [옵션]

3개의 .xlsx 파일(기준표, 과거 업무량, 인시던트 목록)을 읽어
worklog-autofill 규칙에 따라 Glimmer 1.5(Ollama)를 실행하고 TSV 결과를 생성합니다.

필수 옵션 (생략 시 대화형 입력):
  --ref PATH          기준표.xlsx 경로 (A 구분, B 세부내용, C 작업내용, D 처리시간)
  --history PATH      과거업무량.xlsx 경로 (A~I열)
  --incident PATH     인시던트목록.xlsx 경로 (3행부터 C/H/K열)

주요 선택 옵션:
  --targets PATH      날짜 인시던트번호 목록 텍스트 파일 (생략 시 인시던트 전체 처리)
  --settings PATH     worklog-autofill 설정 JSON (업무량_설정.json)
  --output PATH       결과 TSV 경로 (기본: worklog_result.tsv)
  --model NAME        Ollama 모델명 (기본: muse-glimmer-1.5:local-6c)
  --host ADDR         Ollama 주소 (기본: 127.0.0.1:11434)
  --threads N         num_thread (기본: 6)
  --num-ctx N         num_ctx (기본: 8192)
  --mode ai|rule-only 실행 모드 (기본: ai)
  --no-status-col     10번째 상태(참고) 열 제외 (A~I 9열만 출력)
  --dry-run           Ollama를 호출하지 않고 첫 건 프롬프트 미리보기만 출력
  -h, --help          도움말 출력

※ 추가 옵션(--top-k, --hist-m, --start-row, --default-date 등)은 worklog_ai_tsv.py로 그대로 전달됩니다.
EOF
}

require_opt_arg() {
  local opt="$1" count="$2"
  if (( count < 2 )); then
    printf '[ERROR] 옵션 %s 에 값이 필요합니다.\n' "$opt" >&2
    exit 1
  fi
}

main() {
  local ref_file=""
  local hist_file=""
  local inc_file=""
  local targets_file=""
  local output_file="worklog_result.tsv"
  local host="127.0.0.1:11434"
  local model="muse-glimmer-1.5:local-6c"
  local mode="ai"
  local dry_run=0
  local -a extra_args=()

  while (( $# > 0 )); do
    case "$1" in
      --ref)       require_opt_arg "$1" "$#"; ref_file="$2"; shift 2 ;;
      --history)   require_opt_arg "$1" "$#"; hist_file="$2"; shift 2 ;;
      --incident)  require_opt_arg "$1" "$#"; inc_file="$2"; shift 2 ;;
      --targets)   require_opt_arg "$1" "$#"; targets_file="$2"; shift 2 ;;
      --output)    require_opt_arg "$1" "$#"; output_file="$2"; shift 2 ;;
      --host)      require_opt_arg "$1" "$#"; host="$2"; shift 2 ;;
      --model)     require_opt_arg "$1" "$#"; model="$2"; shift 2 ;;
      --mode)      require_opt_arg "$1" "$#"; mode="$2"; shift 2 ;;
      --dry-run)   dry_run=1; shift ;;
      -h|--help)   usage; exit 0 ;;
      *)           extra_args+=("$1"); shift ;;
    esac
  done

  if ! command -v python3 >/dev/null 2>&1; then
    printf '[ERROR] python3 명령을 찾을 수 없습니다. (RHEL 8 표준: sudo dnf install -y python3)\n' >&2
    exit 1
  fi

  if [[ ! -f "$PY_SCRIPT" ]]; then
    printf '[ERROR] 실행 스크립트를 찾을 수 없습니다: %s\n' "$PY_SCRIPT" >&2
    exit 1
  fi

  # 대화형 입력 (미지정 + TTY일 때)
  if [[ -t 0 ]]; then
    if [[ -z "$ref_file" ]]; then
      read -r -p "1) 기준표.xlsx 경로: " ref_file || ref_file=""
    fi
    if [[ -z "$hist_file" ]]; then
      read -r -p "2) 과거업무량.xlsx 경로: " hist_file || hist_file=""
    fi
    if [[ -z "$inc_file" ]]; then
      read -r -p "3) 인시던트목록.xlsx 경로: " inc_file || inc_file=""
    fi
    if [[ -z "$targets_file" ]]; then
      read -r -p "(선택) 날짜/번호 목록 targets.txt 경로 (전체 처리 시 Enter): " targets_file || targets_file=""
    fi
  fi

  if [[ -z "$ref_file" || -z "$hist_file" || -z "$inc_file" ]]; then
    printf '[ERROR] --ref, --history, --incident 3개 .xlsx 파일 경로가 모두 필요합니다.\n' >&2
    usage >&2
    exit 1
  fi

  local f
  for f in "$ref_file" "$hist_file" "$inc_file"; do
    if [[ ! -f "$f" ]]; then
      printf '[ERROR] 파일을 찾을 수 없습니다: %s\n' "$f" >&2
      exit 1
    fi
  done

  if [[ -n "$targets_file" && ! -f "$targets_file" ]]; then
    printf '[ERROR] 대상 목록 파일을 찾을 수 없습니다: %s\n' "$targets_file" >&2
    exit 1
  fi

  # AI 모드일 때 Ollama 응답 사전 확인 (미기동 시 명확히 안내)
  if [[ "$dry_run" -eq 0 && "$mode" == "ai" ]]; then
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
  fi

  local -a cmd=(
    python3 "$PY_SCRIPT"
    --ref "$ref_file"
    --history "$hist_file"
    --incident "$inc_file"
    --output "$output_file"
    --host "$host"
    --model "$model"
    --mode "$mode"
  )
  if [[ -n "$targets_file" ]]; then
    cmd+=(--targets "$targets_file")
  fi
  if [[ "$dry_run" -eq 1 ]]; then
    cmd+=(--dry-run)
  fi
  if (( ${#extra_args[@]} > 0 )); then
    cmd+=("${extra_args[@]}")
  fi

  exec "${cmd[@]}"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
