#!/bin/bash
# cmdpick_os8 빌드 (빌드 호스트: 랩 Rocky 8, Go 표준 라이브러리만, 정적 바이너리)
# 사용법: bash build.sh [--test]     --test 를 주면 go test 도 먼저 실행합니다.
export PATH=/usr/local/go/bin:$PATH
cd "$(dirname "$(readlink -f "$0")")" || exit 1

case "${1:-}" in
    ""|--test) ;;
    *) echo "사용법: bash build.sh [--test]" >&2; exit 2 ;;
esac

if ! command -v go >/dev/null 2>&1; then
    echo "오류: go 를 찾을 수 없습니다. (/usr/local/go/bin 확인)" >&2
    exit 1
fi

export CGO_ENABLED=0
go vet ./... || { echo "빌드 실패: go vet 가 경고를 냈습니다" >&2; exit 1; }
if [ "${1:-}" = "--test" ]; then
    go test ./... || { echo "빌드 실패: go test 가 실패했습니다" >&2; exit 1; }
fi
go build -trimpath -ldflags "-s -w" -o cmdpick_os8 . || { echo "빌드 실패" >&2; exit 1; }
echo "빌드 완료: $(pwd)/cmdpick_os8"
sha256sum cmdpick_os8
