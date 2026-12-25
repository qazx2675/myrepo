#!/usr/bin/env bash
# setup.sh — 빌드. 의존성은 go.mod/go.sum 기준으로 내려받는다 (처음 빌드는 인터넷 필요).
set -euo pipefail
cd "$(dirname "$0")"

if ! command -v go >/dev/null 2>&1; then
  echo "오류: go 를 찾을 수 없습니다. Go 툴체인을 먼저 설치하십시오." >&2
  exit 2
fi


mkdir -p bin
for b in vm-ip-change fake-vcenter; do
  printf '  빌드: %-13s ... ' "$b"
  go build -o "bin/$b" "./cmd/$b"
  echo "-> bin/$b"
done

echo
echo '완료. 다음으로 진행하십시오:'
echo '  1) vcenter.txt.example 을 vcenter.txt 로 복사해 대상 vCenter 주소 채우기'
echo '  2) list.txt.example 을 list.txt 로 복사해 "호스트네임 새IP" 목록 채우기'
echo '  3) 환경변수 VC_USER / VC_PASSWORD / GUEST_USER / GUEST_PASSWORD 설정'
echo '  4) ./bin/vm-ip-change'
echo
echo '실제 vCenter 없이 시험하려면: ./fake-vcenter.sh -h  (사용법.txt 참고)'
