#!/bin/bash
# toolhub_os8 빌드 (빌드 호스트 .58, Go 1.26.5 정적 빌드)
# 사용법: bash build.sh
export PATH=/usr/local/go/bin:$PATH
cd "$(dirname "$(readlink -f "$0")")" || exit 1

if ! command -v go >/dev/null 2>&1; then
    echo "오류: go 를 찾을 수 없습니다. (/usr/local/go/bin 확인)" >&2
    exit 1
fi
GOV="$(go version)"
case "$GOV" in
    *go1.26.5*) ;;
    *)
        echo "오류: Go 1.26.5 가 필요합니다. 현재: $GOV" >&2
        echo "      /usr/local/go/bin 의 Go 가 PATH 앞에 오는지 확인하세요." >&2
        exit 1
        ;;
esac

export CGO_ENABLED=0
go vet ./... && go test ./... && go build -trimpath -ldflags "-s -w" -o toolhub_os8 . || {
    echo "빌드 실패" >&2
    exit 1
}
echo "빌드 완료: $(pwd)/toolhub_os8"
