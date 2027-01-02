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
go build -mod=vendor -trimpath -ldflags "-s -w -X main.Version=$VER" -o "$OUT/bin/kspart" ./cmd/kspart

# 설정 파일·래퍼 (share/ 가 원본)
cp share/etc/gosh.csh share/etc/vimrc share/etc/help.txt share/etc/dir.conf.sample share/etc/autostart.conf.sample share/etc/complete.conf.sample share/etc/srv_handover.conf.sample share/etc/servers.txt.sample "$OUT/etc/"
cp share/cshrc "$OUT/.cshrc"
cp share/autostart.csh "$OUT/autostart.csh"
cp share/bin/mn "$OUT/bin/mn"
cp install.sh "$OUT/install.sh"
cp VERSION "$OUT/VERSION"
chmod 755 "$OUT/bin/gosh" "$OUT/bin/kspart" "$OUT/bin/mn" "$OUT/install.sh"
for b in gossh goscp toolhub cmdpick srv_handover rgrep; do [ -f "$OUT/bin/$b" ] && chmod 755 "$OUT/bin/$b"; done
# 링크(hl ipinfo unzi → gosh, mnc → mn)는 저장소에 넣지 않는다 (Windows 에서 받으면 글자 파일로 바뀜).
# install.sh 가 설치할 때 만들고, 아래 묶음(tar.gz)에는 링크로 들어간다.
rm -f "$OUT/bin/mnc" "$OUT/bin/ipinfo" "$OUT/bin/unzi" "$OUT/bin/hl"
touch "$OUT/var/.keep"

# 바이너리 무결성 확인 파일 (install.sh 가 설치 전에 확인)
( cd "$OUT" && sha256sum bin/gosh bin/kspart $(for b in gossh goscp toolhub cmdpick srv_handover rgrep; do [ -f "bin/$b" ] && echo "bin/$b"; done) > SHA256SUMS )

# 한 파일 설치본: Windows 를 거쳐 옮겨도 권한·링크·줄바꿈이 그대로 남는다
#   서버에서:  tar xzf gosh-linux-amd64.tar.gz && bash gosh/install.sh
TMPD=$(mktemp -d)
trap 'rm -rf "$TMPD"' EXIT
cp -a "$OUT" "$TMPD/gosh"
rm -rf "$TMPD/gosh/var/history"* "$TMPD/gosh/var/recent."* "$TMPD/gosh/var/hl."* "$TMPD/gosh/bin/data" 2>/dev/null || true
ln -sfn mn "$TMPD/gosh/bin/mnc"
for n in ipinfo unzi hl; do ln -sfn gosh "$TMPD/gosh/bin/$n"; done
mkdir -p "$TMPD/gosh/lnk"
for n in grep egrep; do ln -sfn ../bin/rgrep "$TMPD/gosh/lnk/$n"; done
EPOCH=$(git log -1 --format=%ct 2>/dev/null || date +%s)
tar -C "$TMPD" --owner=0 --group=0 --numeric-owner --sort=name --mtime="@$EPOCH" -cf - gosh | gzip -n -9 > dist/gosh-linux-amd64.tar.gz

echo
echo "빌드 완료: $OUT/bin/gosh ($("$OUT/bin/gosh" -version | head -n 1))"
echo "빌드 완료: $OUT/bin/kspart ($("$OUT/bin/kspart" -version))"
for b in gosh kspart; do [ -x "$OUT/bin/$b" ] || { echo "오류: $OUT/bin/$b 가 없습니다" >&2; exit 1; }; done
for b in gossh goscp toolhub cmdpick srv_handover rgrep; do
  [ -x "$OUT/bin/$b" ] || echo "참고: 번들 $b 가 없습니다 ($OUT/bin/$b). BUNDLE.md 참고"
done
echo
echo "한 파일 설치본: dist/gosh-linux-amd64.tar.gz"
echo
echo '완료. 다음으로 진행하십시오:'
echo '  1) 설치:         bash install.sh                (설치 경로를 물어봄, NFS 경로 권장)'
echo '     다른 서버로:  dist/gosh-linux-amd64.tar.gz 를 옮겨  tar xzf gosh-linux-amd64.tar.gz && bash gosh/install.sh'
echo '  2) csh 에서:     source <설치경로>/.cshrc  →  gosh'
echo '  3) 점검:         <설치경로>/bin/gosh -doctor'
