#!/bin/bash
# build.sh - chkscan 빌드 (os8 = RHEL8, linux/amd64 정적 바이너리 → chkscan_os8)
#   bash build.sh       go vet + go test 를 먼저 돌리고 빌드
#   bash build.sh -n    vet·test 없이 빌드만
# vendor/ 는 쓰지 않는다. 처음 빌드할 때만 인터넷(또는 Go 모듈 캐시)이 필요하다.
# 소스를 바꿨다면 chkscan_os8 을 재빌드해 함께 커밋한다(회사에는 Go 가 없다).
set -eu
cd "$(dirname "$0")"
# go 가 PATH 에 없으면 흔한 설치 위치를 찾는다
if ! command -v go >/dev/null 2>&1; then
	for d in /usr/local/go/bin /opt/go/bin; do
		if [ -x "$d/go" ]; then
			PATH="$d:$PATH"
			export PATH
			break
		fi
	done
fi
if ! command -v go >/dev/null 2>&1; then
	echo "[X] go 를 찾을 수 없습니다. (예: export PATH=/usr/local/go/bin:\$PATH)" >&2
	exit 1
fi
echo "[i] $(go version)"
if [ "${1:-}" != "-n" ]; then
	echo "[i] go vet"
	go vet ./...
	echo "[i] go test"
	go test ./...
fi
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o chkscan_os8 .
chmod +x chkscan_os8
echo "[O] 빌드 완료: $(pwd)/chkscan_os8"
ls -l chkscan_os8
