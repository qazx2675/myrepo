#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SETUP_SCRIPT="${ROOT_DIR}/setup_ollama_glimmer.sh"
TEMP_SCRIPT="${ROOT_DIR}/check_ollama_temp.sh"

PASS=0
FAIL=0

pass() {
  PASS=$((PASS + 1))
  printf 'PASS: %s\n' "$1"
}

fail() {
  FAIL=$((FAIL + 1))
  printf 'FAIL: %s\n' "$1" >&2
}

assert_eq() {
  local name="$1" expected="$2" actual="$3"
  if [[ "$expected" == "$actual" ]]; then
    pass "$name"
  else
    fail "$name (expected: [$expected], actual: [$actual])"
  fi
}

assert_contains() {
  local name="$1" needle="$2" haystack="$3"
  if [[ "$haystack" == *"$needle"* ]]; then
    pass "$name"
  else
    fail "$name (missing [$needle])"
  fi
}

assert_not_contains() {
  local name="$1" needle="$2" haystack="$3"
  if [[ "$haystack" != *"$needle"* ]]; then
    pass "$name"
  else
    fail "$name (unexpectedly contained [$needle])"
  fi
}

if [[ ! -f "$SETUP_SCRIPT" ]]; then
  echo "FAIL: missing ${SETUP_SCRIPT}" >&2
  exit 1
fi

# shellcheck disable=SC1090
source "$SETUP_SCRIPT"

# --- detect_archive_type ---
assert_eq "archive tar.zst" "tar.zst" "$(detect_archive_type "/data/ollama-linux-amd64.tar.zst")"
assert_eq "archive tgz" "tar.gz" "$(detect_archive_type "/data/ollama.tgz")"
assert_eq "archive tar.gz" "tar.gz" "$(detect_archive_type "/data/model.tar.gz")"
assert_eq "archive tar.xz" "tar.xz" "$(detect_archive_type "/data/model.tar.xz")"
assert_eq "archive zip" "zip" "$(detect_archive_type "/data/Muse Glimmer (4bit).zip")"
assert_eq "archive 7z" "7z" "$(detect_archive_type "/data/model.7z")"
assert_eq "archive gz" "gz" "$(detect_archive_type "/data/model.gguf.gz")"
assert_eq "archive gguf" "gguf" "$(detect_archive_type "/data/Muse-Glimmer-1.5-30B-Q4_K_M.gguf")"
assert_eq "archive unknown" "unknown" "$(detect_archive_type "/data/model.bin")"

# --- extract_ollama_version & version_ge ---
assert_eq "version simple" "0.40.25" "$(extract_ollama_version "ollama version is 0.40.25")"
assert_eq "version with warning" "0.41.0" "$(extract_ollama_version $'Warning: could not connect to a running Ollama instance\nollama version is 0.41.0')"
assert_eq "version old" "0.40.21" "$(extract_ollama_version "ollama version is 0.40.21")"

if version_ge "0.40.25" "0.40.25"; then pass "version_ge equal"; else fail "version_ge equal"; fi
if version_ge "0.41.0" "0.40.25"; then pass "version_ge newer minor"; else fail "version_ge newer minor"; fi
if version_ge "1.0.0" "0.40.25"; then pass "version_ge newer major"; else fail "version_ge newer major"; fi
if ! version_ge "0.40.21" "0.40.25"; then pass "version_ge older patch rejected"; else fail "version_ge older patch rejected"; fi
if ! version_ge "0.5.7" "0.40.25"; then pass "version_ge older minor rejected"; else fail "version_ge older minor rejected"; fi

# --- select_physical_cpus ---
LSCPU_DUAL_XEON=$(cat <<'EOF'
# CPU,Core,Socket
0,0,0
1,1,0
2,2,0
3,3,0
4,0,1
5,1,1
6,2,1
7,3,1
8,0,0
9,1,0
10,2,0
11,3,0
12,0,1
13,1,1
14,2,1
15,3,1
EOF
)
PICKED_6="$(select_physical_cpus "$LSCPU_DUAL_XEON" 6)"
assert_eq "dual xeon 6 cores balanced 3+3 no HT" "0 4 1 5 2 6" "$PICKED_6"

LSCPU_SINGLE_4=$(cat <<'EOF'
# CPU,Core,Socket
0,0,0
1,1,0
2,2,0
3,3,0
4,0,0
5,1,0
6,2,0
7,3,0
EOF
)
PICKED_FALLBACK="$(select_physical_cpus "$LSCPU_SINGLE_4" 6)"
assert_eq "single socket 4 core fallback" "0 1 2 3" "$PICKED_FALLBACK"

# --- select_main_gguf (spaces + companion files) ---
TMP_TEST_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_TEST_DIR"' EXIT
MODEL_SUBDIR="${TMP_TEST_DIR}/Muse Glimmer (1.5)"
mkdir -p "$MODEL_SUBDIR"
dd if=/dev/zero of="${MODEL_SUBDIR}/mmproj-vision.gguf" bs=1K count=40 >/dev/null 2>&1
dd if=/dev/zero of="${MODEL_SUBDIR}/dflash2-drafter.gguf" bs=1K count=50 >/dev/null 2>&1
dd if=/dev/zero of="${MODEL_SUBDIR}/Muse-Glimmer-1.5-30B-Q4_K_S.gguf" bs=1K count=20 >/dev/null 2>&1
dd if=/dev/zero of="${MODEL_SUBDIR}/small-other.gguf" bs=1K count=5 >/dev/null 2>&1

MAIN_STDERR="${TMP_TEST_DIR}/gguf_stderr.txt"
CHOSEN_GGUF="$(select_main_gguf "$TMP_TEST_DIR" 2>"$MAIN_STDERR")"
assert_eq "select_main_gguf picks main over larger companion files" "${MODEL_SUBDIR}/Muse-Glimmer-1.5-30B-Q4_K_S.gguf" "$CHOSEN_GGUF"
STDERR_CONTENT="$(cat "$MAIN_STDERR")"
assert_contains "select_main_gguf warns about mmproj" "mmproj-vision.gguf" "$STDERR_CONTENT"
assert_contains "select_main_gguf warns about dflash" "dflash2-drafter.gguf" "$STDERR_CONTENT"

# --- render_systemd_override ---
OVERRIDE_DEFAULT="$(render_systemd_override 6 "0 4 1 5 2 6" 8192 "127.0.0.1:11434" "5m" "")"
assert_contains "override OLLAMA_NUM_PARALLEL=1" 'Environment="OLLAMA_NUM_PARALLEL=1"' "$OVERRIDE_DEFAULT"
assert_contains "override OLLAMA_MAX_LOADED_MODELS=1" 'Environment="OLLAMA_MAX_LOADED_MODELS=1"' "$OVERRIDE_DEFAULT"
assert_contains "override OLLAMA_KV_CACHE_TYPE=q8_0" 'Environment="OLLAMA_KV_CACHE_TYPE=q8_0"' "$OVERRIDE_DEFAULT"
assert_contains "override OLLAMA_KEEP_ALIVE=5m" 'Environment="OLLAMA_KEEP_ALIVE=5m"' "$OVERRIDE_DEFAULT"
assert_contains "override OLLAMA_CONTEXT_LENGTH=8192" 'Environment="OLLAMA_CONTEXT_LENGTH=8192"' "$OVERRIDE_DEFAULT"
assert_contains "override OLLAMA_NO_CLOUD=1" 'Environment="OLLAMA_NO_CLOUD=1"' "$OVERRIDE_DEFAULT"
assert_contains "override OLLAMA_HOST=127.0.0.1:11434" 'Environment="OLLAMA_HOST=127.0.0.1:11434"' "$OVERRIDE_DEFAULT"
assert_contains "override Nice=10" 'Nice=10' "$OVERRIDE_DEFAULT"
assert_contains "override CPUAffinity" 'CPUAffinity=0 4 1 5 2 6' "$OVERRIDE_DEFAULT"
assert_not_contains "override omits OLLAMA_NUM_THREAD" 'OLLAMA_NUM_THREAD' "$OVERRIDE_DEFAULT"
assert_not_contains "override omits CPUQuota by default" 'CPUQuota=' "$OVERRIDE_DEFAULT"

OVERRIDE_QUOTA="$(render_systemd_override 6 "" 8192 "127.0.0.1:11434" "5m" "600%")"
assert_contains "override includes CPUQuota when specified" 'CPUQuota=600%' "$OVERRIDE_QUOTA"
assert_not_contains "override omits CPUAffinity when empty" 'CPUAffinity=' "$OVERRIDE_QUOTA"

# --- render_modelfile ---
MODELFILE_OUT="$(render_modelfile "${MODEL_SUBDIR}/Muse-Glimmer-1.5-30B-Q4_K_S.gguf" 6 8192)"
assert_contains "modelfile quotes path" "FROM \"${MODEL_SUBDIR}/Muse-Glimmer-1.5-30B-Q4_K_S.gguf\"" "$MODELFILE_OUT"
assert_contains "modelfile RENDERER glimmer-1.5" "RENDERER glimmer-1.5" "$MODELFILE_OUT"
assert_contains "modelfile PARSER glimmer" "PARSER glimmer" "$MODELFILE_OUT"
assert_contains "modelfile num_thread 6" "PARAMETER num_thread 6" "$MODELFILE_OUT"
assert_contains "modelfile num_ctx 8192" "PARAMETER num_ctx 8192" "$MODELFILE_OUT"
assert_contains "modelfile temperature 1" "PARAMETER temperature 1" "$MODELFILE_OUT"
assert_contains "modelfile top_k 64" "PARAMETER top_k 64" "$MODELFILE_OUT"
assert_contains "modelfile top_p 0.95" "PARAMETER top_p 0.95" "$MODELFILE_OUT"
assert_not_contains "modelfile omits CAPABILITY by default" "CAPABILITY thinking" "$MODELFILE_OUT"

MODELFILE_CAP_OUT="$(render_modelfile "${MODEL_SUBDIR}/Muse-Glimmer-1.5-30B-Q4_K_S.gguf" 6 8192 1)"
assert_contains "modelfile includes CAPABILITY when enabled" "CAPABILITY thinking" "$MODELFILE_CAP_OUT"

# --- --dry-run end-to-end ---
DUMMY_OLLAMA="${TMP_TEST_DIR}/ollama-linux-amd64.tar.zst"
DUMMY_MODEL="${TMP_TEST_DIR}/Muse Glimmer 1.5.gguf"
touch "$DUMMY_OLLAMA" "$DUMMY_MODEL"
set +e
DRY_OUT="$(bash "$SETUP_SCRIPT" --dry-run --skip-dnf --ollama-file "$DUMMY_OLLAMA" --model-file "$DUMMY_MODEL" --work-dir "$TMP_TEST_DIR" 2>&1)"
DRY_RC=$?
set -e
assert_eq "dry-run exits 0" "0" "$DRY_RC"
assert_contains "dry-run mentions RENDERER glimmer-1.5" "RENDERER glimmer-1.5" "$DRY_OUT"
assert_contains "dry-run mentions PARSER glimmer" "PARSER glimmer" "$DRY_OUT"
assert_contains "dry-run mentions muse-glimmer-1.5:local-6c-r" "muse-glimmer-1.5:local-6c-r" "$DRY_OUT"
assert_contains "dry-run mentions PARAMETER num_thread 6" "PARAMETER num_thread 6" "$DRY_OUT"
assert_contains "dry-run mentions OLLAMA_NO_CLOUD=1" "OLLAMA_NO_CLOUD=1" "$DRY_OUT"

# --- --skip-dnf with .7z fails cleanly ---
DUMMY_7Z="${TMP_TEST_DIR}/model.7z"
touch "$DUMMY_7Z"
if ! command -v 7z >/dev/null 2>&1 && ! command -v 7za >/dev/null 2>&1; then
  set +e
  SEVENZ_OUT="$(bash "$SETUP_SCRIPT" --skip-dnf --skip-ollama --model-file "$DUMMY_7Z" --work-dir "$TMP_TEST_DIR" 2>&1)"
  SEVENZ_RC=$?
  set -e
  if [[ "$SEVENZ_RC" -ne 0 ]]; then
    pass "7z with --skip-dnf fails non-zero"
  else
    fail "7z with --skip-dnf should fail when 7z is missing"
  fi
  assert_contains "7z error mentions EPEL/p7zip" "p7zip" "$SEVENZ_OUT"
fi

# --- Regression: normalize_api_host (Critical #1: [::] glob bug) ---
assert_eq "normalize_api_host default loopback" "127.0.0.1:11434" "$(normalize_api_host "127.0.0.1:11434")"
assert_eq "normalize_api_host 0.0.0.0" "127.0.0.1:11434" "$(normalize_api_host "0.0.0.0:11434")"
assert_eq "normalize_api_host [::]" "127.0.0.1:11434" "$(normalize_api_host "[::]:11434")"
assert_eq "normalize_api_host LAN IP" "192.168.1.10:11434" "$(normalize_api_host "192.168.1.10:11434")"

# --- Regression: global cleanup_staging under set -u (Critical #2) ---
STAGE_RM="${TMP_TEST_DIR}/stage_rm"
mkdir -p "$STAGE_RM"
STAGING_ROOT="$STAGE_RM"
KEEP_EXTRACTED=0
cleanup_staging
if [[ ! -d "$STAGE_RM" ]]; then
  pass "cleanup_staging removes staging dir when KEEP_EXTRACTED=0"
else
  fail "cleanup_staging should remove staging dir when KEEP_EXTRACTED=0"
fi
STAGE_KEEP="${TMP_TEST_DIR}/stage_keep"
mkdir -p "$STAGE_KEEP"
STAGING_ROOT="$STAGE_KEEP"
KEEP_EXTRACTED=1
cleanup_staging >/dev/null
if [[ -d "$STAGE_KEEP" ]]; then
  pass "cleanup_staging preserves staging dir when KEEP_EXTRACTED=1"
else
  fail "cleanup_staging should preserve staging dir when KEEP_EXTRACTED=1"
fi
STAGING_ROOT=""
KEEP_EXTRACTED=0

# --- Regression: shadowing ollama detection (Important #3) ---
FAKE_LOCAL_BIN="${TMP_TEST_DIR}/usr_local_bin_ollama"
touch "$FAKE_LOCAL_BIN"
SHADOW_WARN="$(detect_shadowing_ollama "$FAKE_LOCAL_BIN" "/usr/bin/ollama" 2>&1 || true)"
assert_contains "detect_shadowing_ollama warns on /usr/local/bin/ollama" "$FAKE_LOCAL_BIN" "$SHADOW_WARN"

# --- Regression: lib directory permissions a+rX (Important #4) ---
FAKE_LIB="${TMP_TEST_DIR}/fake_ollama_lib"
mkdir -p "${FAKE_LIB}/sub"
touch "${FAKE_LIB}/sub/libggml.so"
chmod 0700 "${FAKE_LIB}/sub"
chmod 0600 "${FAKE_LIB}/sub/libggml.so"
fix_lib_permissions "$FAKE_LIB" 1
SUB_MODE="$(stat -c%a "${FAKE_LIB}/sub")"
SO_MODE="$(stat -c%a "${FAKE_LIB}/sub/libggml.so")"
assert_eq "fix_lib_permissions makes subdir traversable" "755" "$SUB_MODE"
assert_eq "fix_lib_permissions makes lib readable" "644" "$SO_MODE"

# --- Regression: required bytes disk space check (Important #5) ---
if check_dir_space_bytes "$TMP_TEST_DIR" 1024; then
  pass "check_dir_space_bytes passes for 1 KiB"
else
  fail "check_dir_space_bytes should pass for 1 KiB"
fi
if ! check_dir_space_bytes "$TMP_TEST_DIR" 999999999999999 2>/dev/null; then
  pass "check_dir_space_bytes fails for impossibly large size"
else
  fail "check_dir_space_bytes should fail for impossibly large size"
fi

# --- Regression: option bounds (Important #7) ---
set +e
MISS_ARG_OUT="$(bash "$SETUP_SCRIPT" --ollama-file 2>&1)"
MISS_ARG_RC=$?
set -e
if [[ "$MISS_ARG_RC" -ne 0 ]]; then pass "setup missing arg fails non-zero"; else fail "setup missing arg should fail"; fi
assert_not_contains "setup missing arg no unbound variable" "unbound variable" "$MISS_ARG_OUT"

# --- Regression: missing policycoreutils detection (Important #8) ---
MISSING_SELINUX="$(missing_selinux_pkg "/nonexistent/restorecon")"
assert_eq "missing_selinux_pkg returns policycoreutils" "policycoreutils" "$MISSING_SELINUX"

# --- check_ollama_temp.sh tests ---
if [[ ! -f "$TEMP_SCRIPT" ]]; then
  echo "FAIL: missing ${TEMP_SCRIPT}" >&2
  exit 1
fi
# shellcheck disable=SC1090
source "$TEMP_SCRIPT"
assert_eq "temp 65 OK" "OK" "$(evaluate_temp_status 65 70 75)"
assert_eq "temp 70 WARN" "WARN" "$(evaluate_temp_status 70 70 75)"
assert_eq "temp 74.5 WARN" "WARN" "$(evaluate_temp_status 74.5 70 75)"
assert_eq "temp 75 CRIT" "CRIT" "$(evaluate_temp_status 75 70 75)"
assert_eq "temp 78 CRIT" "CRIT" "$(evaluate_temp_status 78 70 75)"

SAMPLE_IPMI="CPU1 Temp        | 62.000     | degrees C  | ok
FAN1             | 4800.000   | RPM        | ok
Inlet Temp       | na         | degrees C  | na"
SAMPLE_SENSORS="Core 0:        +68.0°C  (high = +80.0°C, crit = +90.0°C)"
assert_eq "parse ipmitool temp" "62.000" "$(parse_sensor_temps "$SAMPLE_IPMI" | head -n1)"
assert_eq "parse ipmitool skips RPM and na" "1" "$(parse_sensor_temps "$SAMPLE_IPMI" | wc -l | tr -d ' ')"
assert_eq "parse lm_sensors temp" "68.0" "$(parse_sensor_temps "$SAMPLE_SENSORS" | head -n1)"

# --- Regression: parse_sensor_temps false positives & formats (Important #6) ---
SAMPLE_BAD_POWER="power1: +130.00 W (cap = +150.00 W) CAP"
SAMPLE_BAD_VOLT="in0: +1.05 V (crit = +1.50 V) CRIT"
SAMPLE_NO_SIGN="Core 0: 68.0 C"
SAMPLE_MULTI_COLON="ACPI:1: +68.0 C"
assert_eq "parse ignores power line with CAP" "" "$(parse_sensor_temps "$SAMPLE_BAD_POWER")"
assert_eq "parse ignores voltage line with CRIT" "" "$(parse_sensor_temps "$SAMPLE_BAD_VOLT")"
assert_eq "parse accepts signless Core temp" "68.0" "$(parse_sensor_temps "$SAMPLE_NO_SIGN")"
assert_eq "parse handles multiple colons" "68.0" "$(parse_sensor_temps "$SAMPLE_MULTI_COLON")"
assert_eq "parse works under LC_ALL=C" "68.0" "$(LC_ALL=C parse_sensor_temps "$SAMPLE_SENSORS")"

# --- Regression: check_ollama_temp.sh arg bounds & numeric validation (Important #7) ---
set +e
TEMP_MISS_OUT="$(bash "$TEMP_SCRIPT" --warn 2>&1)"
TEMP_MISS_RC=$?
TEMP_BAD_WARN_OUT="$(bash "$TEMP_SCRIPT" --warn abc 2>&1)"
TEMP_BAD_WARN_RC=$?
TEMP_BAD_CRIT_OUT="$(bash "$TEMP_SCRIPT" --crit xyz 2>&1)"
TEMP_BAD_CRIT_RC=$?
set -e
if [[ "$TEMP_MISS_RC" -ne 0 ]]; then pass "temp missing --warn arg fails"; else fail "temp missing --warn arg should fail"; fi
assert_not_contains "temp missing --warn no unbound variable" "unbound variable" "$TEMP_MISS_OUT"
if [[ "$TEMP_BAD_WARN_RC" -ne 0 ]]; then pass "temp non-numeric --warn fails"; else fail "temp non-numeric --warn should fail"; fi
if [[ "$TEMP_BAD_CRIT_RC" -ne 0 ]]; then pass "temp non-numeric --crit fails"; else fail "temp non-numeric --crit should fail"; fi

# --- fix_glimmer_thinking.sh tests ---
FIX_SCRIPT="${ROOT_DIR}/fix_glimmer_thinking.sh"
if [[ ! -f "$FIX_SCRIPT" ]]; then
  echo "FAIL: missing ${FIX_SCRIPT}" >&2
  exit 1
fi
# shellcheck disable=SC1090
source "$FIX_SCRIPT"
GLIMMER_MF="$(render_glimmer_modelfile "muse-glimmer-1.5:local-6c" 6 8192 0)"
assert_contains "glimmer mf FROM source" "FROM muse-glimmer-1.5:local-6c" "$GLIMMER_MF"
assert_contains "glimmer mf RENDERER glimmer-1.5" "RENDERER glimmer-1.5" "$GLIMMER_MF"
assert_contains "glimmer mf PARSER glimmer" "PARSER glimmer" "$GLIMMER_MF"
assert_contains "glimmer mf num_thread 6" "PARAMETER num_thread 6" "$GLIMMER_MF"
assert_contains "glimmer mf num_ctx 8192" "PARAMETER num_ctx 8192" "$GLIMMER_MF"
assert_contains "glimmer mf temperature 1" "PARAMETER temperature 1" "$GLIMMER_MF"
assert_contains "glimmer mf top_k 64" "PARAMETER top_k 64" "$GLIMMER_MF"
assert_contains "glimmer mf top_p 0.95" "PARAMETER top_p 0.95" "$GLIMMER_MF"
assert_not_contains "glimmer mf omits CAPABILITY by default" "CAPABILITY thinking" "$GLIMMER_MF"

GLIMMER_MF_CAP="$(render_glimmer_modelfile "muse-glimmer-1.5:local-6c" 6 8192 1)"
assert_contains "glimmer mf includes CAPABILITY when enabled" "CAPABILITY thinking" "$GLIMMER_MF_CAP"

set +e
FIX_DRY_OUT="$(bash "$FIX_SCRIPT" --dry-run 2>&1)"
FIX_DRY_RC=$?
FIX_BAD_THINK_OUT="$(bash "$FIX_SCRIPT" --dry-run --think none 2>&1)"
FIX_BAD_THINK_RC=$?
FIX_MISS_OUT="$(bash "$FIX_SCRIPT" --source-model 2>&1)"
FIX_MISS_RC=$?
set -e
assert_eq "fix_glimmer_thinking dry-run exits 0" "0" "$FIX_DRY_RC"
assert_contains "fix_glimmer_thinking dry-run target tag" "muse-glimmer-1.5:local-6c-r" "$FIX_DRY_OUT"
assert_contains "fix_glimmer_thinking dry-run --think=low" "--think=low --verbose" "$FIX_DRY_OUT"
assert_contains "fix_glimmer_thinking dry-run default prompt" "테스트입니다. 정상동작 만 출력해줘." "$FIX_DRY_OUT"
if [[ "$FIX_BAD_THINK_RC" -ne 0 ]]; then pass "fix_glimmer_thinking rejects --think none"; else fail "fix_glimmer_thinking should reject --think none"; fi
if [[ "$FIX_MISS_RC" -ne 0 ]]; then pass "fix_glimmer_thinking missing arg fails"; else fail "fix_glimmer_thinking missing arg should fail"; fi
assert_not_contains "fix_glimmer_thinking missing arg no unbound variable" "unbound variable" "$FIX_MISS_OUT"

printf '\nSummary: %d passed, %d failed\n' "$PASS" "$FAIL"
[[ "$FAIL" -eq 0 ]]
