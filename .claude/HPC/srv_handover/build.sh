#!/bin/bash
# build.sh - srv_handover_os8 빌드 (랩 서버에서 실행, 인터넷 불필요)
# 사용: ./build.sh          결과: 이 폴더의 srv_handover_os8
VERSION="1.1.2"
set -e
here=$(cd "$(dirname "$(readlink -f "$0")")" && pwd)
src="$here/src"
[ -f "$src/go.mod" ] || src="$here"   # 소스가 루트에 있는 배치

go=${GO:-/usr/local/go/bin/go}
[ -x "$go" ] || go=go

cd "$src"
CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=readonly "$go" build -trimpath -ldflags "-s -w" -o "$here/srv_handover_os8" .
echo "빌드 완료 (build.sh $VERSION): $here/srv_handover_os8"
"$here/srv_handover_os8" -v
