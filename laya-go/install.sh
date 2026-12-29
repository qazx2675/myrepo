#!/usr/bin/env bash
# 오프라인 설치 및 CPU 호환성 검증 스크립트 (RHEL 8.10 x86_64, 폐쇄망, pip/PyTorch/외부 Python 패키지 불필요)
# - 브랜치 통째로 반입한 경우: dist/ 분할 압축 자동 검증·모델 해제 + 최신 script.sh/worklog_ai_tsv.py 동기화 + 루트 ./laya-runner 연결
# - 압축 해제된 단독 번들 폴더인 경우: 기존 파일 그대로 점검·스모크 테스트
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PARENT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
BIN="${SCRIPT_DIR}/laya-runner"
LIB_DIR="${SCRIPT_DIR}/lib"
LIB_SO="${LIB_DIR}/libonnxruntime.so.1.32.0"
MODEL_DIR="${SCRIPT_DIR}/models/multilingual"
MODEL_FILE="${MODEL_DIR}/laya_multilingual_fp32.onnx"
DATA_FILE="${MODEL_DIR}/laya_multilingual_fp32.onnx.data"
TOK_FILE="${MODEL_DIR}/tokenizer/tokenizer.json"

printf '=== Laya FP32 ONNX (Go 단일 실행 파일) 오프라인 자동 설치·점검 ===\n'
printf '※ 외부 Python 패키지(pip/venv/torch/numpy/tokenizers)는 필요하지 않습니다.\n\n'

# 0) 브랜치 통째 반입 시 자동 준비 (분할 압축 모델 해제 + 최신 스크립트 동기화 + 루트 심볼릭 링크)
DIST_DIR=""
if [[ -d "${SCRIPT_DIR}/dist" && -f "${SCRIPT_DIR}/dist/SHA256SUMS.txt" ]]; then
  DIST_DIR="${SCRIPT_DIR}/dist"
elif [[ -d "${PARENT_DIR}/dist" && -f "${PARENT_DIR}/dist/SHA256SUMS.txt" ]]; then
  DIST_DIR="${PARENT_DIR}/dist"
fi

# 상위(브랜치 루트)에 최신 script.sh / worklog_ai_tsv.py 가 있으면 자동 동기화
REPO_ROOT=""
if [[ -f "${PARENT_DIR}/script.sh" && -f "${PARENT_DIR}/worklog_ai_tsv.py" && "${PARENT_DIR}" != "${SCRIPT_DIR}" ]]; then
  REPO_ROOT="${PARENT_DIR}"
  printf '[0/4] 브랜치 루트 최신 스크립트 동기화 (%s -> %s)\n' "$REPO_ROOT" "$SCRIPT_DIR"
  cp -f "${REPO_ROOT}/script.sh" "${SCRIPT_DIR}/script.sh"
  cp -f "${REPO_ROOT}/worklog_ai_tsv.py" "${SCRIPT_DIR}/worklog_ai_tsv.py"
fi

# 모델 파일이 아직 없으면 dist/ 분할 압축에서 SHA-256 검증 후 모델 폴더만 자동 추출 (임시 .tar.gz 미생성)
if [[ ! -f "$MODEL_FILE" || ! -f "$DATA_FILE" || ! -f "$TOK_FILE" ]]; then
  if [[ -z "$DIST_DIR" ]]; then
    printf '[ERROR] 모델 파일(%s)이 없고 dist/ 분할 압축 폴더도 찾을 수 없습니다.\n' "$MODEL_DIR" >&2
    exit 1
  fi
  PARTS=(00 01 02 03 04 05 06 07 08)
  PART_FILES=()
  for idx in "${PARTS[@]}"; do
    pf="${DIST_DIR}/laya-multilingual-go-rhel8-fp32.tar.gz.part.${idx}"
    if [[ ! -f "$pf" ]]; then
      printf '[ERROR] 분할 압축 파일 누락: %s\n' "$pf" >&2
      exit 1
    fi
    PART_FILES+=("$pf")
  done
  EXPECTED_SHA="$(awk '{print $1; exit}' "${DIST_DIR}/SHA256SUMS.txt")"
  printf '[0/4] dist/ 분할 파일(%d개) 무결성 검증 및 FP32 모델 자동 해제 중...\n' "${#PART_FILES[@]}"
  if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL_SHA="$(LC_ALL=C cat "${PART_FILES[@]}" | sha256sum | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    ACTUAL_SHA="$(LC_ALL=C cat "${PART_FILES[@]}" | shasum -a 256 | awk '{print $1}')"
  else
    printf '[ERROR] sha256sum 또는 shasum 명령을 찾을 수 없습니다.\n' >&2
    exit 1
  fi
  if [[ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]]; then
    printf '[ERROR] SHA-256 불일치! expected=%s actual=%s\n' "$EXPECTED_SHA" "$ACTUAL_SHA" >&2
    exit 1
  fi
  printf '  - SHA-256 검증 OK (%s)\n' "$ACTUAL_SHA"
  LC_ALL=C cat "${PART_FILES[@]}" | tar -xzf - --strip-components=1 -C "$SCRIPT_DIR" laya-multilingual-go-rhel8-fp32/models
  printf '  - FP32 모델 해제 완료 -> %s\n' "$MODEL_DIR"
fi

# 1) 필수 파일 확인 (실행에 필요한 파일 모두 검사)
for f in "$BIN" "$LIB_SO" "$MODEL_FILE" "$DATA_FILE" "$TOK_FILE" \
         "${SCRIPT_DIR}/script.sh" "${SCRIPT_DIR}/worklog_ai_tsv.py"; do
  if [[ ! -e "$f" ]]; then
    printf '[ERROR] 필수 파일 누락: %s\n' "$f" >&2
    exit 1
  fi
done
[[ -x "$BIN" ]] || chmod +x "$BIN"
[[ -x "$LIB_SO" ]] || chmod +x "$LIB_SO"
[[ -x "${SCRIPT_DIR}/script.sh" ]] || chmod +x "${SCRIPT_DIR}/script.sh"
[[ -x "${SCRIPT_DIR}/worklog_ai_tsv.py" ]] || chmod +x "${SCRIPT_DIR}/worklog_ai_tsv.py"
ln -sf "$(basename "$LIB_SO")" "${LIB_DIR}/libonnxruntime.so"

# 브랜치 루트에서도 바로 ./laya-runner 실행할 수 있도록 심볼릭 링크 생성
if [[ -n "$REPO_ROOT" ]]; then
  ln -sfn "laya-go/laya-runner" "${REPO_ROOT}/laya-runner"
fi

# 2) OS / GLIBC / Python3 / CPU 플래그 출력
printf '\n[1/4] 시스템 환경 점검\n'
if command -v ldd >/dev/null 2>&1; then
  GLIBC_VER="$(ldd --version 2>&1 | head -n 1 || true)"
  printf '  - GLIBC    : %s\n' "$GLIBC_VER"
fi
if command -v python3 >/dev/null 2>&1; then
  PY_VER="$(python3 --version 2>&1 || true)"
  printf '  - Python3  : %s (표준 라이브러리만 사용)\n' "$PY_VER"
else
  printf '[ERROR] python3 명령을 찾을 수 없습니다. RHEL 8 기본 패키지 설치: sudo dnf install -y python3\n' >&2
  exit 1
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
    printf '  - [INFO] AVX2 미지원 CPU 감지 — 스모크 테스트로 SIGILL 여부를 확인합니다.\n'
  fi
fi

# 3) ldd 링크 확인
printf '\n[2/4] 바이너리·라이브러리 링크 점검\n'
if command -v ldd >/dev/null 2>&1; then
  if ldd "$BIN" "$LIB_SO" 2>&1 | grep -q "not found"; then
    printf '[ERROR] 누락된 공유 라이브러리가 있습니다:\n' >&2
    ldd "$BIN" "$LIB_SO" >&2
    exit 1
  fi
  printf '  - 모든 공유 라이브러리 정상 연결됨\n'
fi

# 4) script.sh / worklog_ai_tsv.py 문법 확인
printf '\n[3/4] 동봉 스크립트 문법 확인\n'
bash -n "${SCRIPT_DIR}/script.sh"
python3 -m py_compile "${SCRIPT_DIR}/worklog_ai_tsv.py"
printf '  - script.sh / worklog_ai_tsv.py 정상\n'

# 5) 1건 스모크 테스트 (Illegal instruction / SIGILL 즉시 감지)
printf '\n[4/4] 1건 스모크 추론 테스트 (workers=1, threads=2)\n'
set +e
"$BIN" bench --model-dir "$MODEL_DIR" --ort-lib "$LIB_SO" --workers 1 --threads 2 --count 1
RC=$?
set -e
if [[ "$RC" -eq 132 ]]; then
  printf '[ERROR] Illegal instruction (SIGILL, exit 132) 발생!\n' >&2
  printf '  이 서버 CPU에서 %s 의 일부 명령어가 호환되지 않습니다.\n' "$(basename "$LIB_SO")" >&2
  printf '  대안: lib/libonnxruntime.so 를 AVX1 호환 빌드(-march=sandybridge 또는 기본 x86-64)로 교체하세요.\n' >&2
  exit 132
elif [[ "$RC" -ne 0 ]]; then
  printf '[ERROR] 스모크 테스트 실패 (exit %d)\n' "$RC" >&2
  exit "$RC"
fi

printf '\n=== 설치/점검 완료 — 바로 아래 명령으로 즉시 실행하세요 ===\n'
printf '  1) 대화형 실행 (기존 script.sh 와 동일한 질문 순서, 4워커 × 2스레드 병렬):\n'
printf '     ./laya-runner\n'
printf '  2) CLI 직접 실행:\n'
printf '     ./laya-runner --ref 기준표.xlsx --incident 인시던트1.xlsx 인시던트2.xlsx --targets targets.txt --output result.tsv\n'
printf '  3) 10건 속도·메모리 벤치마크:\n'
printf '     ./laya-runner bench --workers 4 --threads 2 --count 10\n'
