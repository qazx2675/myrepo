#!/usr/bin/env bash
# Dual Xeon E5-2637 v2 (Tcase 최대 76°C)용 선택 실행형 온도 점검 스크립트
# 상시 데몬 없이 필요할 때만 ipmitool sensor / sensors 결과를 점검한다.
set -euo pipefail

DEFAULT_WARN_C=70
DEFAULT_CRIT_C=75

evaluate_temp_status() {
  local temp_c="$1"
  local warn_c="$2"
  local crit_c="$3"
  awk -v t="$temp_c" -v w="$warn_c" -v c="$crit_c" 'BEGIN {
    if (t + 0 >= c + 0) print "CRIT";
    else if (t + 0 >= w + 0) print "WARN";
    else print "OK";
  }'
}

# ipmitool sensor / lm_sensors 출력에서 실제 측정 섭씨 온도 숫자만 추출한다.
# (RPM, na, power W, voltage V, (high = ... / crit = ...) 상한 값은 제외)
parse_sensor_temps() {
  local text="$1"
  LC_ALL=C printf '%s\n' "$text" | LC_ALL=C awk '
    # ipmitool sensor: NAME | 62.000 | degrees C | ok
    /\|/ && tolower($0) ~ /degrees[[:space:]]+c/ {
      n = split($0, parts, "|")
      if (n >= 2) {
        val = parts[2]
        gsub(/^[[:space:]]+|[[:space:]]+$/, "", val)
        if (val ~ /^[+-]?[0-9]+(\.[0-9]+)?$/) {
          sub(/^\+/, "", val)
          print val
        }
      }
      next
    }
    # lm_sensors: Core 0:  +68.0°C  (high = +80.0°C, crit = +90.0°C)
    # 1) 괄호 이후를 먼저 제거해 (high/crit/cap) 값과 부가 문구를 제외한다.
    # 2) 숫자 바로 뒤에 온도 단위(°C / deg C / C)가 오는 경우만 추출한다.
    /:/ {
      line = $0
      sub(/\(.*/, "", line)
      if (match(line, /:[[:space:]]*[+-]?[0-9]+(\.[0-9]+)?[[:space:]]*([^0-9[:space:]a-zA-Z]+|deg[[:space:]]+)?C([[:space:]]|$)/)) {
        seg = substr(line, RSTART, RLENGTH)
        sub(/^:[[:space:]]*\+?/, "", seg)
        if (match(seg, /^-?[0-9]+(\.[0-9]+)?/)) {
          print substr(seg, RSTART, RLENGTH)
        }
      }
    }
  '
}

usage() {
  cat <<'EOF'
사용법: check_ollama_temp.sh [옵션]

ipmitool sensor 및 sensors(lm_sensors)로 CPU 온도를 점검합니다.
(Dual Xeon E5-2637 v2 Tcase 76°C 기준: 주의 70°C / 경고 75°C)

옵션:
  --warn C      주의 임계 온도 (°C, 기본: 70)
  --crit C      경고 임계 온도 (°C, 기본: 75)
  --watch SEC   지정한 초 간격으로 반복 확인 (Ctrl+C로 종료)
  -h, --help    도움말 출력

종료 코드:
  0 = OK, 1 = WARN, 2 = CRIT, 3 = 센서 도구 없음
EOF
}

is_number() {
  [[ "$1" =~ ^[0-9]+(\.[0-9]+)?$ ]]
}

require_opt_arg() {
  local opt="$1" count="$2"
  if (( count < 2 )); then
    printf '[ERROR] 옵션 %s 에 값이 필요합니다.\n' "$opt" >&2
    exit 1
  fi
}

run_once() {
  local warn_c="$1"
  local crit_c="$2"
  local combined=""
  local has_tool=0

  printf '=== 온도 점검 (%s) | 주의 >= %s°C / 경고 >= %s°C ===\n' "$(date '+%F %T')" "$warn_c" "$crit_c"

  if command -v ipmitool >/dev/null 2>&1; then
    has_tool=1
    local ipmi_out
    ipmi_out="$(LC_ALL=C ipmitool sensor 2>/dev/null | grep -iE 'temp|degrees[[:space:]]+c|deg[[:space:]]+c' || true)"
    if [[ -n "$ipmi_out" ]]; then
      printf '\n[ipmitool sensor]\n%s\n' "$ipmi_out"
      combined+="${ipmi_out}"$'\n'
    fi
  fi

  if command -v sensors >/dev/null 2>&1; then
    has_tool=1
    local lm_out
    lm_out="$(LC_ALL=C sensors 2>/dev/null || true)"
    if [[ -n "$lm_out" ]]; then
      printf '\n[sensors]\n%s\n' "$lm_out"
      combined+="${lm_out}"$'\n'
    fi
  fi

  if [[ "$has_tool" -eq 0 ]]; then
    printf '[ERROR] ipmitool 및 sensors 명령을 찾을 수 없습니다.\n' >&2
    printf '설치(RHEL 8.10 표준): sudo dnf install -y lm_sensors ipmitool\n' >&2
    return 3
  fi

  local temps
  temps="$(parse_sensor_temps "$combined")"
  if [[ -z "$temps" ]]; then
    printf '\n[WARN] 온도 수치를 파싱하지 못했습니다. (sensors-detect 또는 IPMI 권한 확인)\n'
    return 0
  fi

  local max_temp
  max_temp="$(printf '%s\n' "$temps" | LC_ALL=C awk 'NR==1 || ($1+0 > m+0) { m=$1 } END { print m }')"
  local status
  status="$(evaluate_temp_status "$max_temp" "$warn_c" "$crit_c")"

  printf '\n[요약] 최고 온도: %s°C -> 상태: %s\n' "$max_temp" "$status"
  case "$status" in
    OK)   return 0 ;;
    WARN) return 1 ;;
    CRIT)
      printf '[주의] E5-2637 v2 Tcase(76°C)에 근접/초과했습니다. 통풍·팬 RPM·--threads 조정을 확인하세요.\n' >&2
      return 2
      ;;
  esac
}

main() {
  local warn_c="$DEFAULT_WARN_C"
  local crit_c="$DEFAULT_CRIT_C"
  local watch_sec=""

  while (( $# > 0 )); do
    case "$1" in
      --warn)  require_opt_arg "$1" "$#"; warn_c="$2"; shift 2 ;;
      --crit)  require_opt_arg "$1" "$#"; crit_c="$2"; shift 2 ;;
      --watch) require_opt_arg "$1" "$#"; watch_sec="$2"; shift 2 ;;
      -h|--help) usage; exit 0 ;;
      *) printf '[ERROR] 알 수 없는 옵션: %s\n' "$1" >&2; usage >&2; exit 1 ;;
    esac
  done

  if ! is_number "$warn_c"; then
    printf '[ERROR] --warn 값은 숫자여야 합니다: %s\n' "$warn_c" >&2
    exit 1
  fi
  if ! is_number "$crit_c"; then
    printf '[ERROR] --crit 값은 숫자여야 합니다: %s\n' "$crit_c" >&2
    exit 1
  fi

  if [[ -n "$watch_sec" ]]; then
    if ! [[ "$watch_sec" =~ ^[0-9]+$ ]] || (( watch_sec < 1 )); then
      printf '[ERROR] --watch 값은 1 이상의 정수여야 합니다: %s\n' "$watch_sec" >&2
      exit 1
    fi
    while true; do
      clear 2>/dev/null || true
      run_once "$warn_c" "$crit_c" || true
      sleep "$watch_sec"
    done
  else
    run_once "$warn_c" "$crit_c"
  fi
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
