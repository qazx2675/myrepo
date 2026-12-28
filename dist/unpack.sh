#!/usr/bin/env bash
# 분할 업로드된 laya-multilingual-go-rhel8-fp32.tar.gz.part.00~08 병합·검증·압축 해제 스크립트
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ARCHIVE_NAME="laya-multilingual-go-rhel8-fp32.tar.gz"
PART_PREFIX="${SCRIPT_DIR}/${ARCHIVE_NAME}.part."
CHECKSUM_FILE="${SCRIPT_DIR}/SHA256SUMS.txt"
PARTS=(00 01 02 03 04 05 06 07 08)

assemble_only=0
clean_archive=0
out_dir="."

usage() {
  cat <<'EOF'
사용법:
  bash dist/unpack.sh [옵션]

옵션:
  --assemble-only   분할 파일을 병합해 .tar.gz 생성 및 SHA-256 검증만 수행 (압축 해제 안 함)
  --out-dir DIR     병합/압축 해제 출력 경로 (기본: 현재 디렉터리)
  --clean-archive   압축 해제 성공 후 병합된 .tar.gz 파일 삭제
  -h, --help        도움말 표시

예시:
  # 외부 PC에서 단일 .tar.gz로 합쳐 폐쇄망 반입 준비
  bash dist/unpack.sh --assemble-only

  # 폐쇄망 RHEL 8.10 서버에 폴더째 반입한 경우 즉시 병합 + 검증 + 해제
  bash dist/unpack.sh --clean-archive
EOF
}

while (( $# > 0 )); do
  case "$1" in
    --assemble-only)
      assemble_only=1
      shift
      ;;
    --clean-archive)
      clean_archive=1
      shift
      ;;
    --out-dir)
      if (( $# < 2 )); then
        printf '[ERROR] --out-dir 뒤에 경로가 필요합니다.\n' >&2
        exit 2
      fi
      out_dir="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      printf '[ERROR] 알 수 없는 옵션: %s\n' "$1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

mkdir -p "$out_dir"
out_dir="$(cd "$out_dir" && pwd)"
out_archive="${out_dir}/${ARCHIVE_NAME}"

# 1) 모든 분할 파일 존재 확인
part_files=()
for idx in "${PARTS[@]}"; do
  p="${PART_PREFIX}${idx}"
  if [[ ! -f "$p" ]]; then
    printf '[ERROR] 분할 파일 누락: %s\n' "$p" >&2
    exit 1
  fi
  part_files+=("$p")
done

if [[ ! -f "$CHECKSUM_FILE" ]]; then
  printf '[ERROR] 체크섬 파일 누락: %s\n' "$CHECKSUM_FILE" >&2
  exit 1
fi

# 2) 병합
printf '[1/3] 분할 파일 %d개 병합 중 -> %s\n' "${#part_files[@]}" "$out_archive"
LC_ALL=C cat "${part_files[@]}" > "$out_archive"

# 3) SHA-256 무결성 검증
printf '[2/3] SHA-256 무결성 검증 중...\n'
if command -v sha256sum >/dev/null 2>&1; then
  (cd "$out_dir" && sha256sum -c "$CHECKSUM_FILE")
elif command -v shasum >/dev/null 2>&1; then
  (cd "$out_dir" && shasum -a 256 -c "$CHECKSUM_FILE")
else
  printf '[ERROR] sha256sum 또는 shasum 명령을 찾을 수 없습니다.\n' >&2
  exit 1
fi

if [[ "$assemble_only" -eq 1 ]]; then
  printf '\n[완료] 단일 압축 파일 생성 및 검증 성공: %s\n' "$out_archive"
  printf '폐쇄망 RHEL 8.10 서버 반입 후 실행:\n'
  printf '  tar -xzf %s && cd laya-multilingual-go-rhel8-fp32 && bash install.sh && ./laya-runner\n' "$ARCHIVE_NAME"
  exit 0
fi

# 4) 압축 해제
printf '[3/3] 압축 해제 중 -> %s\n' "$out_dir"
tar -xzf "$out_archive" -C "$out_dir"

if [[ "$clean_archive" -eq 1 ]]; then
  rm -f "$out_archive"
  printf '  - 병합된 임시 압축 파일 정리 완료: %s\n' "$out_archive"
fi

printf '\n=== 병합·검증·압축 해제 완료 — 다음 2단계로 즉시 실행하세요 ===\n'
printf '  cd "%s/laya-multilingual-go-rhel8-fp32"\n' "$out_dir"
printf '  bash install.sh && ./laya-runner\n'
