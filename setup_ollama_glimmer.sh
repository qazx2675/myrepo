#!/usr/bin/env bash
# RHEL 8.10 (root, 폐쇄망 + 표준 dnf 리포지토리)용
# Ollama + Muse Glimmer 1.5 (4-bit GGUF) 압축해제·설치·물리 6코어 고정·저발열 튜닝 스크립트
set -euo pipefail

MIN_OLLAMA_VERSION="0.40.25"
DEFAULT_THREADS=6
DEFAULT_NUM_CTX=8192
DEFAULT_HOST="127.0.0.1:11434"
DEFAULT_KEEP_ALIVE="5m"
DEFAULT_MODEL_NAME="muse-glimmer-1.5:local-6c-r"
# 신규 설치 시 Modelfile에 기본 적용되는 Glimmer 1.5 권장 샘플링 및 안내용 추론 강도
DEFAULT_THINK_LEVEL="low"
DEFAULT_SAMPLE_TEMP="1"
DEFAULT_SAMPLE_TOP_K="64"
DEFAULT_SAMPLE_TOP_P="0.95"
DEFAULT_WORK_DIR="/var/tmp"
OLLAMA_BIN="/usr/bin/ollama"
OLLAMA_LIB="/usr/lib/ollama"
OLLAMA_HOME="/usr/share/ollama"
SYSTEMD_UNIT="/etc/systemd/system/ollama.service"
SYSTEMD_OVERRIDE_DIR="/etc/systemd/system/ollama.service.d"
SYSTEMD_OVERRIDE="${SYSTEMD_OVERRIDE_DIR}/override.conf"
STAGING_ROOT=""
KEEP_EXTRACTED=0

# ---------------------------------------------------------------------------
# Logging helpers
# ---------------------------------------------------------------------------
log_info() { printf '[INFO] %s\n' "$*"; }
log_warn() { printf '[WARN] %s\n' "$*" >&2; }
log_err()  { printf '[ERROR] %s\n' "$*" >&2; }

# ---------------------------------------------------------------------------
# Pure helper functions (sourceable for unit testing)
# ---------------------------------------------------------------------------
detect_archive_type() {
  local path="$1"
  local lower
  lower="$(printf '%s' "$path" | tr '[:upper:]' '[:lower:]')"
  case "$lower" in
    *.tar.zst|*.tzst) echo "tar.zst" ;;
    *.tar.gz|*.tgz)   echo "tar.gz" ;;
    *.tar.xz|*.txz)   echo "tar.xz" ;;
    *.tar)            echo "tar" ;;
    *.zip)            echo "zip" ;;
    *.7z)             echo "7z" ;;
    *.gz)             echo "gz" ;;
    *.gguf)           echo "gguf" ;;
    *)                echo "unknown" ;;
  esac
}

extract_ollama_version() {
  local raw="$1"
  printf '%s\n' "$raw" | grep -oE '[0-9]+\.[0-9]+(\.[0-9]+)?' | head -n1 || true
}

version_ge() {
  local v1="$1" v2="$2"
  local a1=0 a2=0 a3=0 b1=0 b2=0 b3=0
  IFS='.' read -r a1 a2 a3 <<< "$v1"
  IFS='.' read -r b1 b2 b3 <<< "$v2"
  a1="${a1:-0}"; a2="${a2:-0}"; a3="${a3:-0}"
  b1="${b1:-0}"; b2="${b2:-0}"; b3="${b3:-0}"

  if (( 10#$a1 != 10#$b1 )); then
    (( 10#$a1 > 10#$b1 ))
    return
  fi
  if (( 10#$a2 != 10#$b2 )); then
    (( 10#$a2 > 10#$b2 ))
    return
  fi
  (( 10#$a3 >= 10#$b3 ))
}

# lscpu -p=CPU,CORE,SOCKET 출력을 파싱하여
# HT 형제 스레드를 제외한 고유 물리 코어를 소켓 간 라운드 로빈으로 target_count개 선택한다.
select_physical_cpus() {
  local lscpu_out="$1"
  local target_count="$2"

  local -A seen_pair=()
  local -A socket_cpus=()
  local -A socket_seen=()
  local -a sockets=()

  local line cpu core socket pair
  while IFS= read -r line; do
    [[ -z "$line" || "$line" == \#* ]] && continue
    IFS=',' read -r cpu core socket _ <<< "$line"
    [[ -z "$cpu" || -z "$core" ]] && continue
    socket="${socket:-0}"
    # 숫자가 아닌 행은 건너뜀
    [[ "$cpu" =~ ^[0-9]+$ && "$core" =~ ^[0-9]+$ && "$socket" =~ ^[0-9]+$ ]] || continue

    pair="${socket}:${core}"
    if [[ -n "${seen_pair[$pair]:-}" ]]; then
      continue
    fi
    seen_pair["$pair"]=1

    if [[ -z "${socket_seen[$socket]:-}" ]]; then
      socket_seen["$socket"]=1
      sockets+=("$socket")
      socket_cpus["$socket"]="$cpu"
    else
      socket_cpus["$socket"]+=" $cpu"
    fi
  done <<< "$lscpu_out"

  local -a picked=()
  local round=0
  local progress=1
  local -a list=()
  while (( ${#picked[@]} < target_count && progress == 1 )); do
    progress=0
    for socket in "${sockets[@]}"; do
      read -r -a list <<< "${socket_cpus[$socket]}"
      if (( round < ${#list[@]} )); then
        picked+=("${list[$round]}")
        progress=1
        if (( ${#picked[@]} >= target_count )); then
          break
        fi
      fi
    done
    round=$((round + 1))
  done

  printf '%s' "${picked[*]}"
}

# 디렉터리에서 본체 .gguf 파일을 고르고, 보조 파일(mmproj/projector/dflash/draft)은 경고로 알린다.
select_main_gguf() {
  local search_dir="$1"
  local -a all_files=()
  local -a main_candidates=()
  local -a companion_files=()

  local f base lower sz
  while IFS= read -r -d '' f; do
    all_files+=("$f")
  done < <(find "$search_dir" -type f -iname '*.gguf' -print0)

  if (( ${#all_files[@]} == 0 )); then
    log_err "디렉터리에서 .gguf 파일을 찾지 못했습니다: $search_dir"
    return 1
  fi

  for f in "${all_files[@]}"; do
    base="$(basename "$f")"
    lower="$(printf '%s' "$base" | tr '[:upper:]' '[:lower:]')"
    if [[ "$lower" == *mmproj* || "$lower" == *projector* || "$lower" == *dflash* || "$lower" == *draft* ]]; then
      companion_files+=("$f")
    else
      main_candidates+=("$f")
    fi
  done

  if (( ${#companion_files[@]} > 0 )); then
    log_warn "보조 GGUF 파일이 감지되었습니다(단일 Modelfile 본체 등록 시 제외됨):"
    for f in "${companion_files[@]}"; do
      log_warn "  - $(basename "$f")"
    done
  fi

  # 본체 후보가 하나도 없으면 전체 파일 중에서 가장 큰 파일 사용
  local -a pool=()
  if (( ${#main_candidates[@]} > 0 )); then
    pool=("${main_candidates[@]}")
  else
    pool=("${all_files[@]}")
  fi

  local best_file=""
  local best_size=-1
  for f in "${pool[@]}"; do
    sz="$(stat -c%s "$f" 2>/dev/null || echo 0)"
    if (( sz > best_size )); then
      best_size="$sz"
      best_file="$f"
    fi
  done

  if (( ${#pool[@]} > 1 )); then
    log_warn "본체 후보 .gguf가 ${#pool[@]}개 발견되어 가장 큰 파일을 선택했습니다: $(basename "$best_file")"
  fi

  printf '%s' "$best_file"
}

render_systemd_unit() {
  local ollama_bin="${1:-$OLLAMA_BIN}"
  cat <<EOF
[Unit]
Description=Ollama Service
After=network-online.target

[Service]
ExecStart=${ollama_bin} serve
User=ollama
Group=ollama
Restart=always
RestartSec=3
Environment="PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

[Install]
WantedBy=multi-user.target
EOF
}

# 최신 Ollama(envconfig/config.go)가 무시하는 OLLAMA_NUM_THREAD 대신
# CPUAffinity + Modelfile의 PARAMETER num_thread로 물리 6코어를 제한한다.
render_systemd_override() {
  local threads="$1"
  local cpu_affinity="$2"
  local num_ctx="$3"
  local host="$4"
  local keep_alive="$5"
  local cpu_quota="$6"

  cat <<EOF
[Service]
# 저발열·저부하·폐쇄망 최적화 (Dual Xeon E5-2637 v2, CPU-only, DDR3)
# 스레드 수 제한은 환경변수가 아니라 Modelfile의 PARAMETER num_thread(${threads})와 CPUAffinity로 적용됩니다.
Environment="OLLAMA_HOST=${host}"
Environment="OLLAMA_NUM_PARALLEL=1"
Environment="OLLAMA_MAX_LOADED_MODELS=1"
Environment="OLLAMA_KV_CACHE_TYPE=q8_0"
Environment="OLLAMA_KEEP_ALIVE=${keep_alive}"
Environment="OLLAMA_CONTEXT_LENGTH=${num_ctx}"
Environment="OLLAMA_NO_CLOUD=1"
Nice=10
EOF

  if [[ -n "$cpu_affinity" ]]; then
    printf 'CPUAffinity=%s\n' "$cpu_affinity"
  fi
  if [[ -n "$cpu_quota" ]]; then
    printf 'CPUQuota=%s\n' "$cpu_quota"
  fi
}

render_modelfile() {
  local gguf_path="$1"
  local threads="$2"
  local num_ctx="$3"
  local add_cap_thinking="${4:-0}"
  cat <<EOF
FROM "${gguf_path}"
RENDERER glimmer-1.5
PARSER glimmer
PARAMETER num_thread ${threads}
PARAMETER num_ctx ${num_ctx}
PARAMETER temperature ${DEFAULT_SAMPLE_TEMP}
PARAMETER top_k ${DEFAULT_SAMPLE_TOP_K}
PARAMETER top_p ${DEFAULT_SAMPLE_TOP_P}
EOF
  if [[ "$add_cap_thinking" -eq 1 ]]; then
    printf 'CAPABILITY thinking\n'
  fi
}

# ---------------------------------------------------------------------------
# Runtime / RHEL 8.10 functions
# ---------------------------------------------------------------------------
usage() {
  cat <<'EOF'
사용법: setup_ollama_glimmer.sh [옵션]

RHEL 8.10(root) 환경에서 압축된 Ollama와 Muse Glimmer 1.5(.gguf 또는 압축파일)를
해제·설치·물리 6코어 고정·저발열 튜닝·모델 등록합니다.

옵션:
  --ollama-file PATH          Ollama 압축 파일 경로 (예: ollama-linux-amd64.tar.zst)
  --model-file PATH           Glimmer 1.5 압축 파일 또는 .gguf 파일 경로
  --model-name NAME           Ollama에 등록할 모델 이름 (기본: muse-glimmer-1.5:local-6c-r)
  --threads N                 물리 코어 및 num_thread 수 (기본: 6)
  --num-ctx N                 컨텍스트 길이 (기본: 8192)
  --host ADDR                 OLLAMA_HOST 바인드 주소 (기본: 127.0.0.1:11434)
  --keep-alive DUR            모델 메모리 유지 시간 (기본: 5m)
  --work-dir DIR              압축 해제용 임시 디렉터리 상위 경로 (기본: /var/tmp)
  --cpu-quota PCT             선택 사항: systemd CPUQuota 추가 (예: 600%, 기본: 비활성)
  --add-capability-thinking   Modelfile에 CAPABILITY thinking 줄도 명시적으로 추가
  --no-affinity               systemd CPUAffinity 고정 비활성화 (num_thread만 적용)
  --keep-extracted            등록 후에도 압축 해제 임시 폴더를 삭제하지 않음
  --skip-dnf                  누락 패키지 자동 dnf install 비활성화
  --yes                       확인 프롬프트 자동 승인
  --skip-ollama               Ollama 설치/업그레이드를 건너뛰고 튜닝·모델 등록만 수행
  --force-ollama              기존 버전이 0.40.25 이상이어도 Ollama 강제 재설치
  --dry-run                   실제 변경 없이 설정 내용과 실행 계획만 출력
  -h, --help                  도움말 출력

예시:
  sudo ./setup_ollama_glimmer.sh \
    --ollama-file /data/ollama-linux-amd64.tar.zst \
    --model-file  /data/Muse-Glimmer-1.5-30B-Q4_K_M.tar.gz

  sudo ./setup_ollama_glimmer.sh --dry-run \
    --ollama-file /data/ollama-linux-amd64.tar.zst \
    --model-file  /data/Muse-Glimmer-1.5-30B-Q4_K_M.gguf
EOF
}

confirm_prompt() {
  local prompt="$1"
  local auto_yes="$2"
  if [[ "$auto_yes" -eq 1 ]]; then
    return 0
  fi
  local ans
  read -r -p "${prompt} [y/N]: " ans
  [[ "$ans" =~ ^[Yy]([Ee][Ss])?$ ]]
}

ensure_archive_tool() {
  local archive_type="$1"
  local skip_dnf="$2"
  local auto_yes="$3"
  local dry_run="$4"

  local -a missing_pkgs=()
  case "$archive_type" in
    tar.zst)
      command -v zstd >/dev/null 2>&1 || missing_pkgs+=("zstd")
      command -v tar  >/dev/null 2>&1 || missing_pkgs+=("tar")
      ;;
    tar.gz)
      command -v gzip >/dev/null 2>&1 || missing_pkgs+=("gzip")
      command -v tar  >/dev/null 2>&1 || missing_pkgs+=("tar")
      ;;
    tar.xz)
      command -v xz  >/dev/null 2>&1 || missing_pkgs+=("xz")
      command -v tar >/dev/null 2>&1 || missing_pkgs+=("tar")
      ;;
    tar)
      command -v tar >/dev/null 2>&1 || missing_pkgs+=("tar")
      ;;
    zip)
      command -v unzip >/dev/null 2>&1 || missing_pkgs+=("unzip")
      ;;
    gz)
      command -v gzip >/dev/null 2>&1 || missing_pkgs+=("gzip")
      ;;
    7z)
      if ! command -v 7z >/dev/null 2>&1 && ! command -v 7za >/dev/null 2>&1; then
        log_err ".7z 압축 해제 도구(7z/7za)가 없습니다."
        log_err "RHEL 8 표준 리포지토리에는 p7zip이 없을 수 있으며(EPEL 패키지), 자동 설치하지 않습니다."
        log_err "해결: 다른 PC에서 .tar.gz / .tar.zst / .zip / 원본 .gguf로 다시 옮기거나, EPEL p7zip을 수동 설치하세요."
        if [[ "$dry_run" -eq 1 ]]; then
          return 0
        fi
        return 1
      fi
      ;;
    gguf)
      return 0
      ;;
    *)
      log_err "지원하지 않는 파일 형식입니다: $archive_type"
      return 1
      ;;
  esac

  if (( ${#missing_pkgs[@]} == 0 )); then
    return 0
  fi

  if [[ "$dry_run" -eq 1 ]]; then
    log_warn "[dry-run] 누락된 표준 패키지: ${missing_pkgs[*]} (실제 실행 시 dnf install 제안)"
    return 0
  fi

  if [[ "$skip_dnf" -eq 1 ]]; then
    log_err "필수 도구가 없습니다. 표준 패키지 설치가 필요합니다: sudo dnf install -y ${missing_pkgs[*]}"
    return 1
  fi

  if ! command -v dnf >/dev/null 2>&1; then
    log_err "dnf 명령을 찾을 수 없습니다. 수동으로 설치하세요: ${missing_pkgs[*]}"
    return 1
  fi

  if confirm_prompt "누락된 Red Hat 표준 패키지(${missing_pkgs[*]})를 dnf install -y 로 설치할까요?" "$auto_yes"; then
    dnf install -y "${missing_pkgs[@]}"
  else
    log_err "필수 패키지(${missing_pkgs[*]})가 없어 중단합니다."
    return 1
  fi
}

extract_archive() {
  local archive_path="$1"
  local archive_type="$2"
  local dest_dir="$3"

  mkdir -p "$dest_dir"
  log_info "압축 해제 중 (${archive_type}): $archive_path -> $dest_dir"
  case "$archive_type" in
    tar.zst) zstd -dc -- "$archive_path" | tar -xf - -C "$dest_dir" ;;
    tar.gz)  tar -xzf "$archive_path" -C "$dest_dir" ;;
    tar.xz)  tar -xJf "$archive_path" -C "$dest_dir" ;;
    tar)     tar -xf "$archive_path" -C "$dest_dir" ;;
    zip)     unzip -q -o "$archive_path" -d "$dest_dir" ;;
    gz)
      local out_name
      out_name="$(basename "$archive_path")"
      out_name="${out_name%.gz}"
      gzip -dc -- "$archive_path" > "${dest_dir}/${out_name}"
      ;;
    7z)
      if command -v 7z >/dev/null 2>&1; then
        7z x -y -o"$dest_dir" "$archive_path" >/dev/null
      else
        7za x -y -o"$dest_dir" "$archive_path" >/dev/null
      fi
      ;;
    *)
      log_err "해제할 수 없는 형식입니다: $archive_type"
      return 1
      ;;
  esac
}

check_dir_space_bytes() {
  local target_dir="$1"
  local req_bytes="$2"
  local probe_dir="$target_dir"
  while [[ ! -d "$probe_dir" && "$probe_dir" != "/" ]]; do
    probe_dir="$(dirname "$probe_dir")"
  done
  local avail_bytes
  avail_bytes="$(df -PB1 "$probe_dir" | awk 'NR==2 {print $4}')"
  if (( avail_bytes < req_bytes )); then
    log_warn "경로($probe_dir)의 여유 공간이 부족할 수 있습니다."
    log_warn "  여유: $((avail_bytes / 1024 / 1024 / 1024)) GiB / 권장 최소: $((req_bytes / 1024 / 1024 / 1024)) GiB"
    return 1
  fi
  return 0
}

check_disk_space() {
  local file_path="$1"
  local work_dir="$2"
  local multiplier_tenths="${3:-22}" # 기본 2.2배

  local file_bytes req_bytes
  file_bytes="$(stat -c%s "$file_path" 2>/dev/null || echo 0)"
  req_bytes=$(( file_bytes * multiplier_tenths / 10 ))
  check_dir_space_bytes "$work_dir" "$req_bytes"
}

# 0.0.0.0 또는 [::] 바인드 주소를 로컬 헬스체크/CLI 접속용 127.0.0.1로 변환한다.
# 주의: bash에서 ${var/[::]/...}는 glob 문자 클래스로 해석되므로 패턴을 반드시 따옴표로 감싼다.
normalize_api_host() {
  local host="$1"
  local ipv6_any='[::]'
  host="${host/"0.0.0.0"/127.0.0.1}"
  host="${host/"$ipv6_any"/127.0.0.1}"
  printf '%s' "$host"
}

cleanup_staging() {
  if [[ -n "${STAGING_ROOT:-}" && -d "${STAGING_ROOT:-}" ]]; then
    if [[ "${KEEP_EXTRACTED:-0}" -eq 1 ]]; then
      log_info "--keep-extracted 지정으로 임시 폴더를 유지합니다: ${STAGING_ROOT}"
    else
      rm -rf "${STAGING_ROOT}"
    fi
  fi
}

detect_shadowing_ollama() {
  local local_bin="${1:-/usr/local/bin/ollama}"
  local target_bin="${2:-$OLLAMA_BIN}"
  if [[ -f "$local_bin" && "$local_bin" != "$target_bin" ]]; then
    log_warn "기존 ${local_bin} 파일이 감지되었습니다. PATH 우선순위상 ${target_bin} 대신 구버전이 실행될 수 있습니다."
    log_warn "  확인: which -a ollama && ollama -v"
    log_warn "  정리 예시: rm -rf ${local_bin} /usr/local/lib/ollama"
    return 0
  fi
  return 1
}

fix_lib_permissions() {
  local lib_dir="$1"
  local skip_chown="${2:-0}"
  if [[ "$skip_chown" -eq 0 && "$EUID" -eq 0 ]]; then
    chown -R root:root "$lib_dir"
  fi
  chmod -R a+rX "$lib_dir"
}

missing_selinux_pkg() {
  local restorecon_path="${1:-}"
  if [[ -n "$restorecon_path" ]]; then
    if [[ -x "$restorecon_path" ]]; then
      return 0
    fi
    printf 'policycoreutils'
    return 0
  fi
  if ! command -v restorecon >/dev/null 2>&1; then
    printf 'policycoreutils'
  fi
}

require_opt_arg() {
  local opt="$1" count="$2"
  if (( count < 2 )); then
    log_err "옵션 ${opt} 에 값이 필요합니다."
    exit 1
  fi
}

wait_for_ollama_api() {
  local host="$1"
  local check_host
  check_host="$(normalize_api_host "$host")"
  local url="http://${check_host}/api/tags"

  local i
  for i in $(seq 1 30); do
    if command -v curl >/dev/null 2>&1; then
      if curl -fsS --max-time 2 "$url" >/dev/null 2>&1; then
        return 0
      fi
    else
      if OLLAMA_HOST="$check_host" "$OLLAMA_BIN" list >/dev/null 2>&1; then
        return 0
      fi
    fi
    sleep 1
  done
  return 1
}

install_ollama_from_staging() {
  local staging_dir="$1"
  local found_bin
  found_bin="$(find "$staging_dir" -type f -path '*/bin/ollama' | head -n1 || true)"
  if [[ -z "$found_bin" ]]; then
    found_bin="$(find "$staging_dir" -type f -name 'ollama' | head -n1 || true)"
  fi
  if [[ -z "$found_bin" ]]; then
    log_err "압축 파일에서 ollama 실행 파일을 찾지 못했습니다: $staging_dir"
    return 1
  fi

  local base_root
  base_root="$(dirname "$(dirname "$found_bin")")"
  local found_lib=""
  if [[ -d "${base_root}/lib/ollama" ]]; then
    found_lib="${base_root}/lib/ollama"
  fi

  if systemctl is-active --quiet ollama 2>/dev/null; then
    log_info "기존 ollama 서비스 중지 중..."
    systemctl stop ollama
  fi

  if [[ -d "$OLLAMA_LIB" ]]; then
    log_info "공식 업그레이드 절차에 따라 기존 ${OLLAMA_LIB} 정리 중..."
    rm -rf "$OLLAMA_LIB"
  fi

  install -m 0755 -D "$found_bin" "$OLLAMA_BIN"
  if [[ -n "$found_lib" ]]; then
    mkdir -p /usr/lib
    cp -a "$found_lib" "$OLLAMA_LIB"
    fix_lib_permissions "$OLLAMA_LIB"
  fi
  detect_shadowing_ollama "/usr/local/bin/ollama" "$OLLAMA_BIN" || true
  log_info "Ollama 바이너리 설치 완료: $OLLAMA_BIN"
}

ensure_ollama_user() {
  if ! id -u ollama >/dev/null 2>&1; then
    log_info "ollama 시스템 계정 생성 중..."
    useradd -r -s /sbin/nologin -U -m -d "$OLLAMA_HOME" ollama
  fi
  mkdir -p "$OLLAMA_HOME"
  chown -R ollama:ollama "$OLLAMA_HOME"
}

apply_selinux_restorecon() {
  if command -v restorecon >/dev/null 2>&1; then
    log_info "SELinux 컨텍스트 복구(restorecon) 중..."
    restorecon -RF "$OLLAMA_BIN" "$OLLAMA_LIB" "$SYSTEMD_UNIT" "$SYSTEMD_OVERRIDE_DIR" "$OLLAMA_HOME" 2>/dev/null || true
  else
    log_warn "restorecon 명령이 없어 SELinux 컨텍스트 복구를 건너뛰었습니다. (표준 패키지: policycoreutils)"
  fi
}

offer_standard_pkg() {
  local pkg_list="$1"
  local label="$2"
  local skip_dnf="$3"
  local auto_yes="$4"
  if [[ -z "$pkg_list" || "$skip_dnf" -eq 1 ]]; then
    return 0
  fi
  if command -v dnf >/dev/null 2>&1; then
    local -a pkgs=()
    read -r -a pkgs <<< "$pkg_list"
    if confirm_prompt "${label}(${pkgs[*]})를 dnf install -y 로 설치할까요?" "$auto_yes"; then
      dnf install -y "${pkgs[@]}"
    fi
  fi
}

offer_sensor_packages() {
  local skip_dnf="$1"
  local auto_yes="$2"
  local -a missing_sensors=()
  command -v sensors  >/dev/null 2>&1 || missing_sensors+=("lm_sensors")
  command -v ipmitool >/dev/null 2>&1 || missing_sensors+=("ipmitool")
  if (( ${#missing_sensors[@]} > 0 )); then
    offer_standard_pkg "${missing_sensors[*]}" "온도 점검용 표준 패키지" "$skip_dnf" "$auto_yes"
  fi
}

main() {
  local ollama_file=""
  local model_file=""
  local model_name="$DEFAULT_MODEL_NAME"
  local threads="$DEFAULT_THREADS"
  local num_ctx="$DEFAULT_NUM_CTX"
  local host="$DEFAULT_HOST"
  local keep_alive="$DEFAULT_KEEP_ALIVE"
  local work_dir="$DEFAULT_WORK_DIR"
  local cpu_quota=""
  local add_cap_thinking=0
  local no_affinity=0
  local skip_dnf=0
  local auto_yes=0
  local skip_ollama=0
  local force_ollama=0
  local dry_run=0

  KEEP_EXTRACTED=0
  STAGING_ROOT=""

  while (( $# > 0 )); do
    case "$1" in
      --ollama-file)              require_opt_arg "$1" "$#"; ollama_file="$2"; shift 2 ;;
      --model-file)               require_opt_arg "$1" "$#"; model_file="$2"; shift 2 ;;
      --model-name)               require_opt_arg "$1" "$#"; model_name="$2"; shift 2 ;;
      --threads)                  require_opt_arg "$1" "$#"; threads="$2"; shift 2 ;;
      --num-ctx)                  require_opt_arg "$1" "$#"; num_ctx="$2"; shift 2 ;;
      --host)                     require_opt_arg "$1" "$#"; host="$2"; shift 2 ;;
      --keep-alive)               require_opt_arg "$1" "$#"; keep_alive="$2"; shift 2 ;;
      --work-dir)                 require_opt_arg "$1" "$#"; work_dir="$2"; shift 2 ;;
      --cpu-quota)                require_opt_arg "$1" "$#"; cpu_quota="$2"; shift 2 ;;
      --add-capability-thinking)  add_cap_thinking=1; shift ;;
      --no-affinity)              no_affinity=1; shift ;;
      --keep-extracted) KEEP_EXTRACTED=1; shift ;;
      --skip-dnf)       skip_dnf=1; shift ;;
      --yes)            auto_yes=1; shift ;;
      --skip-ollama)    skip_ollama=1; shift ;;
      --force-ollama)   force_ollama=1; shift ;;
      --dry-run)        dry_run=1; shift ;;
      -h|--help)        usage; exit 0 ;;
      *) log_err "알 수 없는 옵션: $1"; usage >&2; exit 1 ;;
    esac
  done

  if ! [[ "$threads" =~ ^[0-9]+$ ]] || (( threads < 1 )); then
    log_err "--threads 는 1 이상의 정수여야 합니다: $threads"
    exit 1
  fi
  if ! [[ "$num_ctx" =~ ^[0-9]+$ ]] || (( num_ctx < 256 )); then
    log_err "--num-ctx 는 256 이상의 정수여야 합니다: $num_ctx"
    exit 1
  fi

  # 대화형 입력 (미지정 + 비-dry-run + TTY일 때)
  if [[ "$dry_run" -eq 0 && -t 0 ]]; then
    if [[ "$skip_ollama" -eq 0 && -z "$ollama_file" ]]; then
      read -r -p "Ollama 압축 파일 경로 (기존 설치 유지 시 Enter): " ollama_file || ollama_file=""
    fi
    if [[ -z "$model_file" ]]; then
      read -r -p "Glimmer 1.5 압축 파일 또는 .gguf 경로 (건너뛰기 시 Enter): " model_file || model_file=""
    fi
  fi

  # 1. 입력 파일 및 압축 해제 도구 사전 검증 (읽기 전용, root 이전 수행)
  local ollama_type="" model_type=""
  if [[ "$skip_ollama" -eq 0 && -n "$ollama_file" ]]; then
    if [[ ! -f "$ollama_file" ]]; then
      log_err "Ollama 파일을 찾을 수 없습니다: $ollama_file"
      exit 1
    fi
    ollama_type="$(detect_archive_type "$ollama_file")"
    ensure_archive_tool "$ollama_type" "$skip_dnf" "$auto_yes" "$dry_run"
  fi

  if [[ -n "$model_file" ]]; then
    if [[ ! -f "$model_file" ]]; then
      log_err "모델 파일을 찾을 수 없습니다: $model_file"
      exit 1
    fi
    model_type="$(detect_archive_type "$model_file")"
    ensure_archive_tool "$model_type" "$skip_dnf" "$auto_yes" "$dry_run"
  fi

  # 2. 물리 코어 자동 선택 (소켓 균형 분산, HT 형제 제외)
  local cpu_affinity=""
  if [[ "$no_affinity" -eq 0 ]] && command -v lscpu >/dev/null 2>&1; then
    cpu_affinity="$(select_physical_cpus "$(lscpu -p=CPU,CORE,SOCKET)" "$threads")"
    local picked_count
    picked_count="$(wc -w <<< "$cpu_affinity")"
    if (( picked_count < threads )); then
      log_warn "감지된 물리 코어(${picked_count}개)가 요청 코어(${threads}개)보다 적어 ${picked_count}개만 고정합니다."
    fi
  fi

  # 3. dry-run 출력
  if [[ "$dry_run" -eq 1 ]]; then
    log_info "=== DRY-RUN 미리보기 (실제 시스템 변경 없음) ==="
    log_info "Ollama 파일 : ${ollama_file:-<지정 안 됨>} (${ollama_type:-skip})"
    log_info "모델 파일   : ${model_file:-<지정 안 됨>} (${model_type:-skip})"
    log_info "모델 이름   : $model_name"
    log_info "물리 코어   : threads=$threads, CPUAffinity='${cpu_affinity:-disabled}', CPUQuota='${cpu_quota:-disabled}'"
    log_info "작업 경로   : $work_dir"
    printf '\n--- %s ---\n' "$SYSTEMD_UNIT"
    render_systemd_unit "$OLLAMA_BIN"
    printf '\n--- %s ---\n' "$SYSTEMD_OVERRIDE"
    render_systemd_override "$threads" "$cpu_affinity" "$num_ctx" "$host" "$keep_alive" "$cpu_quota"
    printf '\n--- Modelfile 예시 ---\n'
    render_modelfile "${model_file:-/var/tmp/extracted/Muse-Glimmer-1.5-30B-Q4_K_M.gguf}" "$threads" "$num_ctx" "$add_cap_thinking"
    exit 0
  fi

  # 4. root 권한 확인
  if [[ "$EUID" -ne 0 ]]; then
    log_err "RHEL 8.10 시스템 설치 및 systemd 설정을 위해 root 권한으로 실행하세요."
    exit 1
  fi

  if [[ ! -d "$work_dir" ]]; then
    log_err "작업 경로가 존재하지 않습니다: $work_dir"
    exit 1
  fi

  trap cleanup_staging EXIT
  STAGING_ROOT="$(mktemp -d "${work_dir%/}/ollama-glimmer-XXXXXX")"
  chmod a+rx "$STAGING_ROOT"

  # 5. 기존 Ollama 버전 확인 및 설치/업그레이드
  local existing_ver=""
  if command -v ollama >/dev/null 2>&1; then
    existing_ver="$(extract_ollama_version "$(ollama -v 2>&1 || true)")"
    log_info "기존 Ollama 감지됨: 버전 ${existing_ver:-알 수 없음}"
  fi

  local need_install_ollama=0
  if [[ "$skip_ollama" -eq 0 && -n "$ollama_file" ]]; then
    if [[ -z "$existing_ver" || "$force_ollama" -eq 1 ]]; then
      need_install_ollama=1
    elif ! version_ge "$existing_ver" "$MIN_OLLAMA_VERSION"; then
      log_warn "현재 Ollama(${existing_ver})는 Muse Glimmer 1.5 최소 요구 버전(${MIN_OLLAMA_VERSION}) 미만입니다. 업그레이드를 진행합니다."
      need_install_ollama=1
    else
      if confirm_prompt "이미 Ollama ${existing_ver}(>= ${MIN_OLLAMA_VERSION})가 설치되어 있습니다. 재설치할까요?" "$auto_yes"; then
        need_install_ollama=1
      else
        log_info "기존 Ollama 설치를 유지합니다."
      fi
    fi
  fi

  if [[ "$need_install_ollama" -eq 1 ]]; then
    if ! check_disk_space "$ollama_file" "$work_dir" 25; then
      confirm_prompt "공간 경고를 무시하고 Ollama 압축 해제를 계속할까요?" "$auto_yes" || exit 1
    fi
    local ollama_stage="${STAGING_ROOT}/ollama"
    extract_archive "$ollama_file" "$ollama_type" "$ollama_stage"
    install_ollama_from_staging "$ollama_stage"
  fi

  if [[ ! -x "$OLLAMA_BIN" ]]; then
    if command -v ollama >/dev/null 2>&1; then
      OLLAMA_BIN="$(command -v ollama)"
    else
      log_err "Ollama 실행 파일(${OLLAMA_BIN})을 찾을 수 없습니다. --ollama-file을 지정하세요."
      exit 1
    fi
  fi

  local active_ver
  active_ver="$(extract_ollama_version "$("$OLLAMA_BIN" -v 2>&1 || true)")"
  if [[ -n "$active_ver" ]] && ! version_ge "$active_ver" "$MIN_OLLAMA_VERSION"; then
    log_warn "설치된 Ollama 버전(${active_ver})이 Muse Glimmer 1.5 권장 최소 버전(${MIN_OLLAMA_VERSION})보다 낮습니다."
    log_warn "모델 로드에 실패하면 0.40.25 이상 압축 파일로 --force-ollama 재실행하세요."
  fi

  # 6. SELinux 도구 확인 + systemd 서비스 + 저발열/6코어 override 적용
  local selinux_pkg
  selinux_pkg="$(missing_selinux_pkg)"
  if [[ -n "$selinux_pkg" ]]; then
    offer_standard_pkg "$selinux_pkg" "SELinux restorecon 표준 패키지" "$skip_dnf" "$auto_yes"
  fi

  ensure_ollama_user
  log_info "systemd 유닛 및 override 설정 적용 중..."
  render_systemd_unit "$OLLAMA_BIN" > "$SYSTEMD_UNIT"
  mkdir -p "$SYSTEMD_OVERRIDE_DIR"
  render_systemd_override "$threads" "$cpu_affinity" "$num_ctx" "$host" "$keep_alive" "$cpu_quota" > "$SYSTEMD_OVERRIDE"
  chmod 0644 "$SYSTEMD_UNIT" "$SYSTEMD_OVERRIDE"
  apply_selinux_restorecon

  systemctl daemon-reload
  systemctl enable ollama >/dev/null
  systemctl restart ollama

  log_info "Ollama 서비스 기동 확인 중..."
  if ! wait_for_ollama_api "$host"; then
    log_err "Ollama API 응답 대기 시간 초과 (${host}). 로그를 확인하세요:"
    log_err "  journalctl -u ollama -n 30 --no-pager"
    exit 1
  fi

  # 7. Glimmer 1.5 압축 해제 및 Modelfile 등록
  if [[ -n "$model_file" ]]; then
    local gguf_path=""
    if [[ "$model_type" == "gguf" ]]; then
      gguf_path="$(readlink -f "$model_file")"
      log_info "원본 .gguf 파일을 직접 사용합니다(압축 해제 생략): $gguf_path"
    else
      if ! check_disk_space "$model_file" "$work_dir" 22; then
        confirm_prompt "공간 경고를 무시하고 모델 압축 해제를 계속할까요?" "$auto_yes" || exit 1
      fi
      local model_stage="${STAGING_ROOT}/model"
      extract_archive "$model_file" "$model_type" "$model_stage"
      chmod -R a+rX "$model_stage"
      gguf_path="$(select_main_gguf "$model_stage")"
    fi

    # ollama create는 전체 모델 본체를 $OLLAMA_HOME/.ollama/models/blobs에 복사하므로 저장 공간 확인
    local gguf_bytes model_req_bytes
    gguf_bytes="$(stat -c%s "$gguf_path" 2>/dev/null || echo 0)"
    model_req_bytes=$(( gguf_bytes * 11 / 10 ))
    if ! check_dir_space_bytes "$OLLAMA_HOME" "$model_req_bytes"; then
      confirm_prompt "Ollama 모델 저장소(${OLLAMA_HOME}) 공간 경고를 무시하고 등록을 계속할까요?" "$auto_yes" || exit 1
    fi

    local modelfile_path="${STAGING_ROOT}/Modelfile"
    render_modelfile "$gguf_path" "$threads" "$num_ctx" "$add_cap_thinking" > "$modelfile_path"
    chmod a+r "$modelfile_path"

    log_info "Ollama 모델 등록 중: ${model_name} (RENDERER glimmer-1.5, PARSER glimmer, num_thread=${threads}, num_ctx=${num_ctx}, temp=${DEFAULT_SAMPLE_TEMP}, top_k=${DEFAULT_SAMPLE_TOP_K}, top_p=${DEFAULT_SAMPLE_TOP_P})"
    local api_host
    api_host="$(normalize_api_host "$host")"
    OLLAMA_HOST="$api_host" "$OLLAMA_BIN" create "$model_name" -f "$modelfile_path"

    local show_out=""
    show_out="$(OLLAMA_HOST="$api_host" "$OLLAMA_BIN" show "$model_name" 2>&1 || true)"
    if [[ -n "$show_out" ]] && ! printf '%s\n' "$show_out" | grep -qi 'thinking'; then
      log_warn "Capabilities에 thinking이 아직 보이지 않습니다."
      log_warn "필요 시 --add-capability-thinking 옵션으로 다시 등록하거나 bash fix_glimmer_thinking.sh --add-capability-thinking 을 실행하세요."
    fi
  fi

  # 8. 온도 점검 도구 설치 안내 (선택)
  offer_sensor_packages "$skip_dnf" "$auto_yes"

  # 9. 결과 요약
  printf '\n=== 설정 완료 요약 ===\n'
  printf 'Ollama 버전    : %s\n' "${active_ver:-확인 불가}"
  printf '바인드 주소    : %s\n' "$host"
  printf '물리 코어 고정 : %s (num_thread=%s)\n' "${cpu_affinity:-미적용}" "$threads"
  printf '컨텍스트 길이  : %s\n' "$num_ctx"
  printf '폐쇄망 설정    : OLLAMA_NO_CLOUD=1, OLLAMA_KV_CACHE_TYPE=q8_0, Nice=10\n'
  if [[ -n "$model_file" ]]; then
    printf '등록된 모델    : %s (RENDERER glimmer-1.5, PARSER glimmer, temp=%s, top_k=%s, top_p=%s)\n' \
      "$model_name" "$DEFAULT_SAMPLE_TEMP" "$DEFAULT_SAMPLE_TOP_K" "$DEFAULT_SAMPLE_TOP_P"
    printf '실행 예시      : ollama run %s --think=%s --verbose "테스트입니다. 정상동작 만 출력해줘."\n' \
      "$model_name" "$DEFAULT_THINK_LEVEL"
  fi
  printf '온도 확인      : ./check_ollama_temp.sh --watch 5\n'
  printf '코어 확인      : systemctl show ollama -p CPUAffinity -p Nice\n'
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
