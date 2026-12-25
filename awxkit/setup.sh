#!/bin/bash
# AWX 조작 툴 빌드 스크립트 (외부 모듈 없음)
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
