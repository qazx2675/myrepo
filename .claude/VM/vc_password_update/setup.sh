#!/usr/bin/env bash
# setup.sh — 빌드. 의존성은 go.mod/go.sum 기준으로 내려받는다 (처음 빌드는 인터넷 필요).
set -euo pipefail
cd "$(dirname "$0")"


if ! command -v go >/dev/null 2>&1; then
  echo "오류: go 를 찾을 수 없습니다. Go 툴체인을 먼저 설치하세요." >&2
  exit 2
fi

if ! command -v openssl >/dev/null 2>&1; then
  echo "오류: openssl 을 찾을 수 없습니다 (비밀번호 복호화에 필요)." >&2
  exit 2
fi


go build -o vc_password_update .

echo
echo "빌드 완료: $(pwd)/vc_password_update"
echo "다음으로 진행하십시오: README.md 의 '사용 방법' 참고 (run.sh 로 실행 권장)"
