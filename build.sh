#!/usr/bin/env bash
# 폐쇄망 빌드: vendor/ 안의 의존성만 사용한다 (인터넷 접속 없음).  bash build.sh
set -euo pipefail
cd "$(dirname "$0")"
command -v cargo >/dev/null || { echo "cargo 가 없습니다. 빌드 없이 쓰려면 이 폴더의 rgrep 파일을 그대로 복사하세요." >&2; exit 2; }
T=x86_64-unknown-linux-musl
# musl 표준 라이브러리와 musl-gcc 가 있으면 정적 바이너리, 없으면 서버 glibc 용
export PCRE2_SYS_STATIC=1
if [ -d "$(rustc --print sysroot)/lib/rustlib/$T" ] && command -v musl-gcc >/dev/null; then
  cargo build --release --offline --locked --target $T
  cp target/$T/release/rgrep rgrep
else
  cargo build --release --offline --locked
  cp target/release/rgrep rgrep
fi
./rgrep --version
