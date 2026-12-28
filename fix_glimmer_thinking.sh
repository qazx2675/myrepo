#!/usr/bin/env bash
# 기존에 등록된 Hugging Face GGUF 기반 Muse Glimmer 1.5 모델에
# Ollama 내장 RENDERER glimmer-1.5 / PARSER glimmer 및 Meta 권장 샘플링 파라미터를
# 새 태그로 적용해 thinking(--think=low) 기능을 활성화하고 동작을 테스트합니다.
# (원본 16GB 모델/GGUF는 건드리지 않으며 추가 디스크 용량도 거의 쓰지 않습니다.)
set -euo pipefail

DEFAULT_SOURCE_MODEL="muse-glimmer-1.5:local-6c"
DEFAULT_TARGET_MODEL="muse-glimmer-1.5:local-6c-r"
DEFAULT_THREADS=6
DEFAULT_NUM_CTX=8192
DEFAULT_THINK_LEVEL="low"
DEFAULT_PROMPT="테스트입니다. 정상동작 만 출력해줘."

TEMP_MODELFILE=""

cleanup_temp() {
  if [[ -n "${TEMP_MODELFILE:-}" && -f "${TEMP_MODELFILE:-}" ]]; then
    rm -f "${TEMP_MODELFILE}"
  fi
}

render_glimmer_modelfile() {
  local source_model="$1"
  local threads="$2"
  local num_ctx="$3"
  local add_cap_thinking="${4:-0}"

  cat <<EOF
FROM ${source_model}
RENDERER glimmer-1.5
PARSER glimmer
PARAMETER num_thread ${threads}
PARAMETER num_ctx ${num_ctx}
PARAMETER temperature 1
PARAMETER top_k 64
PARAMETER top_p 0.95
EOF

  if [[ "$add_cap_thinking" -eq 1 ]]; then
    printf 'CAPABILITY thinking\n'
  fi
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
사용법: bash fix_glimmer_thinking.sh [옵션]

기존 Muse Glimmer 1.5 모델에 RENDERER glimmer-1.5 / PARSER glimmer 와
Meta 권장 샘플링 파라미터(temperature=1, top_k=64, top_p=0.95)를 적용한 새 태그를 만들고,
--think=low --verbose 로 기본 테스트 프롬프트를 실행합니다.

옵션:
  --source-model NAME         원본 모델 태그 (기본: muse-glimmer-1.5:local-6c)
  --target-model NAME         생성할 새 태그 (기본: muse-glimmer-1.5:local-6c-r)
  --threads N                 num_thread (기본: 6)
  --num-ctx N                 num_ctx (기본: 8192)
  --think LEVEL               thinking 강도: low|medium|high|xhigh (기본: low)
  --prompt TEXT               테스트 프롬프트 (기본: "테스트입니다. 정상동작 만 출력해줘.")
  --add-capability-thinking   Modelfile에 CAPABILITY thinking 줄도 추가
  --skip-test                 태그 생성 및 ollama show 확인만 수행
  --dry-run                   실제 변경 없이 생성할 Modelfile과 실행 명령만 출력
  -h, --help                  도움말 출력
EOF
}

main() {
  local source_model="$DEFAULT_SOURCE_MODEL"
  local target_model="$DEFAULT_TARGET_MODEL"
  local threads="$DEFAULT_THREADS"
  local num_ctx="$DEFAULT_NUM_CTX"
  local think_level="$DEFAULT_THINK_LEVEL"
  local prompt="$DEFAULT_PROMPT"
  local add_cap_thinking=0
  local skip_test=0
  local dry_run=0

  while (( $# > 0 )); do
    case "$1" in
      --source-model)            require_opt_arg "$1" "$#"; source_model="$2"; shift 2 ;;
      --target-model)            require_opt_arg "$1" "$#"; target_model="$2"; shift 2 ;;
      --threads)                 require_opt_arg "$1" "$#"; threads="$2"; shift 2 ;;
      --num-ctx)                 require_opt_arg "$1" "$#"; num_ctx="$2"; shift 2 ;;
      --think)                   require_opt_arg "$1" "$#"; think_level="$2"; shift 2 ;;
      --prompt)                  require_opt_arg "$1" "$#"; prompt="$2"; shift 2 ;;
      --add-capability-thinking) add_cap_thinking=1; shift ;;
      --skip-test)               skip_test=1; shift ;;
      --dry-run)                 dry_run=1; shift ;;
      -h|--help)                 usage; exit 0 ;;
      *) printf '[ERROR] 알 수 없는 옵션: %s\n' "$1" >&2; usage >&2; exit 1 ;;
    esac
  done

  if ! [[ "$threads" =~ ^[0-9]+$ ]] || (( threads < 1 )); then
    printf '[ERROR] --threads 는 1 이상의 정수여야 합니다: %s\n' "$threads" >&2
    exit 1
  fi
  if ! [[ "$num_ctx" =~ ^[0-9]+$ ]] || (( num_ctx < 256 )); then
    printf '[ERROR] --num-ctx 는 256 이상의 정수여야 합니다: %s\n' "$num_ctx" >&2
    exit 1
  fi
  case "$think_level" in
    low|medium|high|xhigh) ;;
    *)
      printf '[ERROR] --think 값은 low, medium, high, xhigh 중 하나여야 합니다: %s\n' "$think_level" >&2
      printf '[INFO] Muse Glimmer 1.5는 none/false를 거부하며 최소 단계는 low 입니다.\n' >&2
      exit 1
      ;;
  esac

  if [[ "$dry_run" -eq 1 ]]; then
    printf '[INFO] === DRY-RUN 미리보기 (실제 변경 없음) ===\n'
    printf '[INFO] 원본 모델: %s\n' "$source_model"
    printf '[INFO] 새 태그  : %s\n' "$target_model"
    printf '\n--- Modelfile ---\n'
    render_glimmer_modelfile "$source_model" "$threads" "$num_ctx" "$add_cap_thinking"
    printf '\n--- 실행 예정 명령 ---\n'
    printf 'ollama create %s -f <TEMP_MODELFILE>\n' "$target_model"
    printf 'ollama show %s\n' "$target_model"
    if [[ "$skip_test" -eq 0 ]]; then
      printf 'ollama run %s --think=%s --verbose "%s"\n' "$target_model" "$think_level" "$prompt"
    fi
    exit 0
  fi

  if ! command -v ollama >/dev/null 2>&1; then
    printf '[ERROR] ollama 명령을 찾을 수 없습니다.\n' >&2
    exit 1
  fi

  printf '[INFO] Ollama 버전 확인\n'
  ollama -v

  printf '\n[INFO] 기존 모델 상태 확인: %s\n' "$source_model"
  if ! ollama show "$source_model"; then
    printf '[ERROR] 원본 모델(%s)을 찾지 못했습니다. ollama list 로 정확한 태그명을 확인하세요.\n' "$source_model" >&2
    exit 1
  fi

  trap cleanup_temp EXIT
  TEMP_MODELFILE="$(mktemp /var/tmp/Modelfile.glimmer.XXXXXX)"
  render_glimmer_modelfile "$source_model" "$threads" "$num_ctx" "$add_cap_thinking" > "$TEMP_MODELFILE"

  printf '\n[INFO] 새 태그 생성 중: %s\n' "$target_model"
  ollama create "$target_model" -f "$TEMP_MODELFILE"

  printf '\n[INFO] 새 모델 상태 확인: %s\n' "$target_model"
  local show_out
  show_out="$(ollama show "$target_model" 2>&1)"
  printf '%s\n' "$show_out"

  if ! printf '%s\n' "$show_out" | grep -qi 'thinking'; then
    printf '\n[WARN] Capabilities에 thinking이 아직 보이지 않습니다.\n' >&2
    printf '[WARN] 다음을 확인하세요:\n' >&2
    printf '  1) ollama -v 가 0.40.25 이상인지 확인\n' >&2
    printf '  2) CAPABILITY 명시 추가 재시도: bash %s --add-capability-thinking\n' "$(basename "$0")" >&2
  fi

  if [[ "$skip_test" -eq 1 ]]; then
    printf '\n[INFO] --skip-test 지정으로 추론 테스트를 건너뛰었습니다.\n'
    exit 0
  fi

  printf '\n[INFO] --think=%s --verbose 테스트 실행: %s\n' "$think_level" "$prompt"
  printf '[INFO] (다른 터미널에서 ./check_ollama_temp.sh --watch 5 로 온도를 함께 확인하세요)\n\n'
  ollama run "$target_model" --think="$think_level" --verbose "$prompt"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
