#!/usr/bin/env bash
# 오프라인 설치 및 CPU 호환성 검증 스크립트 (RHEL 8.10 x86_64, 폐쇄망, pip/PyTorch/외부 Python 패키지 불필요)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN="${SCRIPT_DIR}/laya-runner"
LIB_DIR="${SCRIPT_DIR}/lib"
LIB_SO="${LIB_DIR}/libonnxruntime.so.1.32.0"
MODEL_DIR="${SCRIPT_DIR}/models/multilingual"
MODEL_FILE="${MODEL_DIR}/laya_multilingual_fp32.onnx"
DATA_FILE="${MODEL_DIR}/laya_multilingual_fp32.onnx.data"
TOK_FILE="${MODEL_DIR}/tokenizer/tokenizer.json"

printf '=== Laya FP32 ONNX (Go 단일 실행 파일) 오프라인 점검 ===\n'
printf '※ 외부 Python 패키지(pip/venv/torch/numpy/tokenizers)는 필요하지 않습니다.\n\n'

# 1) 필수 파일 확인
for f in "$BIN" "$LIB_SO" "$MODEL_FILE" "$DATA_FILE" "$TOK_FILE"; do
  if [[ ! -e "$f" ]]; then
    printf '[ERROR] 필수 파일 누락: %s\n' "$f" >&2
    exit 1
  fi
done
[[ -x "$BIN" ]] || chmod +x "$BIN"
[[ -x "$LIB_SO" ]] || chmod +x "$LIB_SO"
ln -sf "libonnxruntime.so.1.32.0" "${LIB_DIR}/libonnxruntime.so"

# 2) OS / GLIBC / CPU 플래그 출력
printf '[1/3] 시스템 환경 점검\n'
if command -v ldd >/dev/null 2>&1; then
  GLIBC_VER="$(ldd --version 2>&1 | head -n 1 || true)"
  printf '  - GLIBC    : %s\n' "$GLIBC_VER"
fi
if [[ -r /proc/cpuinfo ]]; then
  CPU_MODEL="$(grep -m1 'model name' /proc/cpuinfo | cut -d: -f2- | sed 's/^ *//' || true)"
  CPU_CORES="$(grep -c '^processor' /proc/cpuinfo || echo '?')"
  FLAGS="$(grep -m1 '^flags' /proc/cpuinfo || true)"
  HAS_AVX="no";  [[ "$FLAGS" == *" avx "* ]]  && HAS_AVX="yes"
  HAS_AVX2="no"; [[ "$FLAGS" == *" avx2 "* ]] && HAS_AVX2="yes"
  HAS_FMA="no";  [[ "$FLAGS" == *" fma "* ]]  && HAS_FMA="yes"
  HAS_F16C="no"; [[ "$FLAGS" == *" f16c "* ]] && HAS_F16C="yes"
  printf '  - CPU      : %s (논리 %s스레드)\n' "$CPU_MODEL" "$CPU_CORES"
  printf '  - ISA      : avx=%s avx2=%s fma=%s f16c=%s\n' "$HAS_AVX" "$HAS_AVX2" "$HAS_FMA" "$HAS_F16C"
  if [[ "$HAS_AVX2" == "no" ]]; then
    printf '  - [INFO] AVX2 미지원 CPU 감지 — ONNX Runtime 런타임 CPUID 디스패치(SSE2/AVX1) 동작 여부를 스모크 테스트로 확인합니다.\n'
  fi
fi

# 3) ldd 링크 확인
printf '\n[2/3] 바이너리·라이브러리 링크 점검\n'
if command -v ldd >/dev/null 2>&1; then
  if ldd "$BIN" "$LIB_SO" 2>&1 | grep -q "not found"; then
    printf '[ERROR] 누락된 공유 라이브러리가 있습니다:\n' >&2
    ldd "$BIN" "$LIB_SO" >&2
    exit 1
  fi
  printf '  - 모든 공유 라이브러리 정상 연결됨\n'
fi

# 4) 1건 스모크 테스트 (Illegal instruction / SIGILL 즉시 감지)
printf '\n[3/3] 1건 스모크 추론 테스트 (workers=1, threads=2)\n'
set +e
"$BIN" bench --model-dir "$MODEL_DIR" --ort-lib "$LIB_SO" --workers 1 --threads 2 --count 1
RC=$?
set -e
if [[ "$RC" -eq 132 ]]; then
  printf '[ERROR] Illegal instruction (SIGILL, exit 132) 발생!\n' >&2
  printf '  이 서버 CPU에서 libonnxruntime.so.1.32.0의 일부 명령어가 호환되지 않습니다.\n' >&2
  printf '  대안: 외부 인터넷 PC에서 onnxruntime 1.17.3을 시험하거나 소스 빌드(-march=sandybridge 또는 기본 x86-64)로 교체하세요.\n' >&2
  exit 132
elif [[ "$RC" -ne 0 ]]; then
  printf '[ERROR] 스모크 테스트 실패 (exit %d)\n' "$RC" >&2
  exit "$RC"
fi

printf '\n=== 점검 완료: 바로 아래 명령으로 10건 벤치마크 또는 병렬 실행을 시작할 수 있습니다 ===\n'
printf '  1) 10건 벤치마크 (권장 4워커 × 2스레드):\n'
printf '     ./laya-runner bench --workers 4 --threads 2 --count 10\n'
printf '  2) 업무량 병렬 분류 실행 (기존 script.sh와 동일 사용법):\n'
printf '     bash run_laya_parallel.sh\n'
