#!/usr/bin/env bash
# setup.sh — 빌드. 의존성은 go.mod/go.sum 기준으로 내려받는다 (처음 빌드는 인터넷 필요).
set -euo pipefail
cd "$(dirname "$0")"


if ! command -v go >/dev/null 2>&1; then
  echo "오류: go 를 찾을 수 없습니다. Go 툴체인을 먼저 설치하세요." >&2
  exit 2
fi

mkdir -p bin

# 단계별로 독립된 바이너리를 만듭니다. run.sh 는 bin/ 아래에서 이들을 찾습니다.
BINS="backup pgcreate disconnect connect verify rollback inventory"


for b in $BINS; do
  printf '  빌드: nm-%-12s' "$b"
  go build -o "bin/nm-$b" "./cmd/$b"
  echo "-> bin/nm-$b"
done

echo
echo "빌드 완료: $(pwd)/bin"
ls -1 bin
