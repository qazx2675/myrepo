#!/usr/bin/env bash
# setup.sh — 폐쇄망(오프라인) 빌드. vendor/ 안의 의존성만 사용, 인터넷 접속 시도 안 함.
# 결과: dist/gosh/  (그대로 /opt/gosh 또는 NFS 폴더에 복사해서 쓰는 <GOSH_HOME>)
set -euo pipefail
cd "$(dirname "$0")"

if ! command -v go >/dev/null 2>&1; then
  echo "오류: go 를 찾을 수 없습니다. Go 툴체인(1.20 이상)을 먼저 설치하십시오." >&2
  echo "      (빌드 없이 쓰려면 dist/gosh 를 그대로 복사하면 됩니다. 미리 빌드된 바이너리가 들어 있습니다)" >&2
  exit 2
fi

export GOPROXY=off
export GOFLAGS=-mod=vendor
export GOTOOLCHAIN=local
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64

VER=$(cat VERSION 2>/dev/null || echo dev)
OUT=dist/gosh
mkdir -p "$OUT/bin" "$OUT/etc" "$OUT/var"

go build -mod=vendor -trimpath -ldflags "-s -w -X main.Version=$VER" -o "$OUT/bin/gosh" .

# 설정 파일·래퍼 (share/ 가 원본)
cp share/etc/gosh.csh share/etc/vimrc share/etc/help.txt share/etc/dir.conf.sample "$OUT/etc/"
cp share/cshrc "$OUT/.cshrc"
cp share/bin/mn "$OUT/bin/mn"
chmod 755 "$OUT/bin/gosh" "$OUT/bin/mn"
ln -sfn mn "$OUT/bin/mnc"
for n in ipinfo unzi hl; do ln -sfn gosh "$OUT/bin/$n"; done
touch "$OUT/var/.keep"

echo
echo "빌드 완료: $OUT/bin/gosh ($("$OUT/bin/gosh" -version | head -n 1))"
for b in gossh goscp toolhub; do
  [ -x "$OUT/bin/$b" ] || echo "참고: 번들 $b 가 없습니다 ($OUT/bin/$b). BUNDLE.md 참고"
done
echo
echo '완료. 다음으로 진행하십시오:'
echo '  1) 우리 서버:    sudo ./install.sh            (/opt/gosh 에 설치)'
echo '     공용 NFS:     ./install.sh /NFS/경로/gosh   (본인 폴더에 설치)'
echo '  2) csh 에서:     source <설치경로>/.cshrc  →  gosh'
echo '  3) 점검:         <설치경로>/bin/gosh -doctor'
