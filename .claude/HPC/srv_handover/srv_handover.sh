#!/bin/bash
# srv_handover.sh - srv_handover 실행 래퍼
# 이 파일과 같은 폴더의 srv_handover_os8 을 실행한다 (심볼릭 링크로 불러도 된다).
# 설정·목록·data 폴더는 바이너리가 있는 폴더를 기준으로 하므로 두 파일은 같은 폴더에 둔다.
VERSION="1.0.0"

self=$(readlink -f -- "${BASH_SOURCE[0]}") || exit 1
dir=${self%/*}
bin="$dir/srv_handover_os8"

if [ ! -x "$bin" ]; then
    echo "srv_handover: 실행 파일이 없습니다: $bin (build.sh 로 만드세요)" >&2
    exit 1
fi
exec "$bin" "$@"
