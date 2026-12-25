#!/bin/bash
# setup.sh — 빌드. 의존성은 go.mod/go.sum 기준으로 내려받는다 (처음 빌드는 인터넷 필요).
# cmd/ 아래의 단계별 하위 명령마다 독립된 awxkit-<단계명> 바이너리를 만든다.

echo "AWX 조작 툴 빌드를 시작합니다..."

FAILED=0
for dir in cmd/*/; do
    name=$(basename "$dir")
    echo "  - awxkit-${name} 빌드 중..."
    go build -o "awxkit-${name}" "./cmd/${name}"
    if [ $? -ne 0 ]; then
        echo "빌드 실패: awxkit-${name}"
        FAILED=1
    fi
done

if [ $FAILED -eq 0 ]; then
    echo "빌드 완료: awxkit-* 실행 파일들이 생성되었습니다."
else
    exit 1
fi
