#!/bin/bash
# 데모용 run.sh (가상). run.txt 의 각 줄을 bash 로 실행한다.
export BASE_DIR=/opt/demo
export RUN_TXT="$(dirname "$0")/run.txt"
SCRIPT_DIR="$(dirname "$0")/scripts"
while read -r line; do
  case "$line" in ''|'#'*) continue ;; esac
  (cd "$SCRIPT_DIR" && bash $line)
done < "$RUN_TXT"
