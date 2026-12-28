#!/usr/bin/env bash
# Laya FP32 ONNX (Go 병렬 러너) + 기존 script.sh 동일 사용법 래퍼
# Dual Intel Xeon E5-2637 v2 (물리 8코어/16스레드, RAM 200GB) 기본값: 4 워커 × 2 스레드
set -euo pipefail

# ============================================================================
# 사용자 기본 설정 (이곳에서 직접 수정 가능)
# ============================================================================
WORKERS="${WORKERS:-4}"                 # 병렬 ORT 세션 수 (권장: 4)
INTRA_OP_THREADS="${INTRA_OP_THREADS:-2}" # 세션당 스레드 수 (4 × 2 = 물리 8코어)
INTER_OP_THREADS="${INTER_OP_THREADS:-1}"
SURE_THRESHOLD="${SURE_THRESHOLD:-0.60}"  # top 확률이 이 값 이상이면 sure 판정
LAYA_LISTEN="${LAYA_LISTEN:-127.0.0.1:11435}"
RUN_MODE="${RUN_MODE:-hybrid}"          # hybrid | ai | rule-only
MAX_DETAIL_CHARS="${MAX_DETAIL_CHARS:-1500}"
TOP_K="${TOP_K:-6}"
# ============================================================================

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RUNNER="${SCRIPT_DIR}/laya-runner"
MODEL_DIR="${MODEL_DIR:-${SCRIPT_DIR}/models/multilingual}"
ORT_LIB="${ORT_LIB:-${SCRIPT_DIR}/lib/libonnxruntime.so.1.32.0}"
WORKLOG_SCRIPT="${WORKLOG_SCRIPT:-${SCRIPT_DIR}/script.sh}"

usage() {
  cat <<'EOF'
사용법:
  bash run_laya_parallel.sh [기존 script.sh 옵션...]
  WORKERS=4 INTRA_OP_THREADS=2 bash run_laya_parallel.sh

동작:
  1) Go 단일 실행 파일(laya-runner serve)을 로컬 127.0.0.1:11435 로 백그라운드 기동
     (기본 4 워커 × 2 스레드 = 물리 8코어, 외부 Python 패키지 불필요)
  2) 기존 script.sh 와 동일한 대화형/CLI 흐름으로 업무량 3단계 파이프라인 실행
     (worklog_laya_adapter.patch 가 적용된 worklog_ai_tsv.py 가 필요합니다)
  3) 종료 또는 Ctrl+C 시 백그라운드 laya-runner 자동 정리

추가 환경변수:
  WORKERS=4  INTRA_OP_THREADS=2  SURE_THRESHOLD=0.60  LAYA_LISTEN=127.0.0.1:11435
  WORKLOG_SCRIPT=/경로/script.sh  (다른 폴더의 script.sh 지정 시)
EOF
}

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  usage
  exit 0
fi

if [[ ! -x "$RUNNER" ]]; then
  printf '[ERROR] laya-runner 실행 파일이 없습니다: %s\n' "$RUNNER" >&2
  exit 1
fi
if [[ ! -f "$WORKLOG_SCRIPT" ]]; then
  printf '[ERROR] script.sh 를 찾을 수 없습니다: %s\n' "$WORKLOG_SCRIPT" >&2
  printf '  WORKLOG_SCRIPT=/경로/script.sh 로 지정해 주세요.\n' >&2
  exit 1
fi

LAYA_PID=""
cleanup() {
  if [[ -n "$LAYA_PID" ]] && kill -0 "$LAYA_PID" 2>/dev/null; then
    kill "$LAYA_PID" 2>/dev/null || true
    wait "$LAYA_PID" 2>/dev/null || true
  fi
}
trap cleanup EXIT INT TERM

printf '[INFO] Laya Go 병렬 서버 시작 중 (%s, workers=%s, threads=%s)...\n' \
  "$LAYA_LISTEN" "$WORKERS" "$INTRA_OP_THREADS" >&2
"$RUNNER" serve \
  --model-dir "$MODEL_DIR" \
  --ort-lib "$ORT_LIB" \
  --listen "$LAYA_LISTEN" \
  --workers "$WORKERS" \
  --threads "$INTRA_OP_THREADS" \
  --inter-op "$INTER_OP_THREADS" \
  --sure-threshold "$SURE_THRESHOLD" &
LAYA_PID="$!"

# /health 대기 (최대 60초)
READY=0
for _ in $(seq 1 120); do
  if ! kill -0 "$LAYA_PID" 2>/dev/null; then
    printf '[ERROR] laya-runner 서버가 시작 중 종료되었습니다.\n' >&2
    exit 1
  fi
  if python3 -c "import urllib.request; urllib.request.urlopen('http://${LAYA_LISTEN}/health', timeout=1).read()" >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 0.5
done
if [[ "$READY" -ne 1 ]]; then
  printf '[ERROR] laya-runner /health 응답 시간 초과 (http://%s/health)\n' "$LAYA_LISTEN" >&2
  exit 1
fi

printf '[INFO] Laya Go 서버 준비 완료 — 기존 script.sh 흐름으로 실행합니다.\n' >&2
RUN_MODE="$RUN_MODE" \
PROMPT_MODE="id-only" \
TOP_K="$TOP_K" \
MAX_DETAIL_CHARS="$MAX_DETAIL_CHARS" \
bash "$WORKLOG_SCRIPT" --laya-url "http://${LAYA_LISTEN}/v1/systemone" "$@"
