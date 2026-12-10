#!/usr/bin/env bash
# 01.vm_setting_check_insert.sh — 폴더명 기반 스펙 자동매칭(-specRoot)으로 체크를 실행하는
# 보조 스크립트. README.md "빠른 시작" 4~7번을 한 번에 실행하는 셸이다.
#
# 대상 목록과 출력 CSV 는 이 폴더 안의 고정 이름을 쓴다:
#   -f "vm_list.txt"   →  같은 폴더에 "vm_list.txt"(한 줄에 VM hostname 하나씩)가 있어야 함
#   -out "result.csv"
# 단독으로 쓸 때는 VMsetup 의 run/ 기록을 보지 않는다(이전에 vm_setup.sh 로 만든 서버가 대상이 되지 않게).
# vm_setup.sh 로 만든 직후 그 결과를 그대로 체크하려면 -fromSetup 을 붙인다(../../VMsetup/run/check_specs.txt 의 스펙 폴더·대상 목록 사용).
# vCenter 는 ../../vcenter.txt (없으면 이 폴더의 vcenter.txt) 에서 읽는다(vm_setup.sh 와 같은 목록).
# 비밀번호: 실행할 때 한 번 입력받아 환경변수(VC_PASS)로 vm-param-check 에 넘긴다. 셸에 미리 VC_PASS/VC_PASSWORD 가 있으면 그 값을 쓴다.
set -euo pipefail
cd "$(dirname "$0")"

# ======================== 설정 (비워 두면 실행할 때 묻는다) ========================
# vCenter 로그인 계정. 예: VC_ID="administrator@vsphere.local"  (-id 옵션으로 바꿔 줄 수도 있다)
VC_ID=""
# =================================================================

want_fix=0; from_setup=0; spec_arg=""; exp_lpage=0; exp_aff=0
while [ $# -gt 0 ]; do
  case "$1" in
    -id) shift; VC_ID="${1:-}" ;;
    -id=*) VC_ID="${1#-id=}" ;;
    -fix) want_fix=1 ;;
    -fromSetup) from_setup=1 ;;
    -expectNoLpage) exp_lpage=1 ;;
    -expectNoAffinity) exp_aff=1 ;;
    -specFolder) shift; spec_arg="${1:-}" ;;
    -specFolder=*) spec_arg="${1#-specFolder=}" ;;
    *) echo "알 수 없는 옵션: $1 (사용법: $0 [-id <계정>] [-specFolder <스펙 폴더명>] [-expectNoLpage] [-expectNoAffinity] [-fromSetup] [-fix])" >&2; exit 2 ;;
  esac
  shift
done

# 계정이 비어 있으면(맨 위 설정·-id 둘 다 없음) 대화형으로 묻는다(빈 값이면 다시 묻는다)
while [ -z "$VC_ID" ]; do
  printf 'vCenter 로그인 계정 (예: administrator@vsphere.local): ' >&2
  IFS= read -r VC_ID || { echo "입력이 끝났습니다." >&2; exit 1; }
  VC_ID="$(printf '%s' "$VC_ID" | tr -d '[:space:]')"
done

if [ ! -x ./vm-param-check ]; then
  echo "vm-param-check 실행파일이 없거나 실행 권한이 없습니다: $(pwd)/vm-param-check (저장소의 같은 경로에서 복사하거나 chmod +x)" >&2
  exit 1
fi

# vCenter 목록: 상위 폴더(../../vcenter.txt)를 먼저 보고, 없으면 이 폴더의 vcenter.txt.
VCENTER_LIST=""
for f in ../../vcenter.txt ./vcenter.txt; do
  [ -f "$f" ] && { VCENTER_LIST="$f"; break; }
done
SPEC_ROOT='./SPEC_DIR'
# V2 배치(/home/SPEC_DIR, /home/vm-param-check-usability-improvement/vm-param-check): 이 폴더 안에 SPEC_DIR 이
# 없고 나란히 있는 공유 SPEC_DIR 이 있으면 그쪽을 쓴다 (VMsetup/vm_setup.sh 와 같은 스펙 폴더를 공유).
[ -d "$SPEC_ROOT" ] || { [ -d ../../SPEC_DIR ] && SPEC_ROOT='../../SPEC_DIR'; }

# ===== 비밀번호: 한 번만 입력 =====
# 셸에 미리 VC_PASS/VC_PASSWORD 가 있으면 그 값을 쓴다. 없으면 한 번 입력받는다.
VC_PASSWORD="${VC_PASS:-${VC_PASSWORD:-}}"
if [ -z "$VC_PASSWORD" ]; then
  printf '%s 비밀번호: ' "$VC_ID" >&2; IFS= read -r -s VC_PASSWORD || { echo "입력이 끝났습니다." >&2; exit 1; }; echo >&2
fi
[ -n "$VC_PASSWORD" ] || { echo "vCenter 비밀번호가 비어 있습니다." >&2; exit 1; }
# vm-param-check 바이너리는 VC_USER/VC_PASS 환경변수를 읽는다.
export VC_USER="$VC_ID" VC_PASS="$VC_PASSWORD"

# vm_setup.sh 와 같은 로그인 실패 판정·안내 문구. 같은 비밀번호로 다시 시도하지 않는다 — 계정이 잠길 수 있다.
AUTH_FAIL_RE='incorrect user name or password|Cannot complete login|InvalidLogin|NotAuthenticated|401 Unauthorized|account is locked|password has expired|password expired'
VC_AUTH_MSG="vCenter 비밀번호가 맞지 않습니다. 계정 비밀번호가 만료되었거나 잠기지 않았는지 vSphere Client 로 직접 로그인해 확인한 뒤 다시 실행하세요. (잘못된 비밀번호로 반복 실행하면 계정이 잠길 수 있습니다)"

# run_check <vm-param-check 인자...> — 실행하면서 출력을 로그에 남기고, 로그인 실패 문구가 있으면 안내를 찍는다.
run_check() {
  local log rc=0
  log="$(mktemp)"
  ./vm-param-check "$@" 2>&1 | tee "$log" || rc=$?
  if grep -q -i -E "$AUTH_FAIL_RE" "$log"; then echo "$VC_AUTH_MSG" >&2; [ "$rc" -ne 0 ] || rc=1; fi
  rm -f "$log"
  return "$rc"
}

# ===== vm_setup.sh 로 만든 직후: 그때 쓴 스펙 폴더를 물어보지 않고 그대로 쓴다 =====
# vm_setup.sh 가 ../../VMsetup/run/check_specs.txt 에 "스펙 폴더<TAB>대상 VM 목록" 을 남긴다. -fromSetup 일 때만 그 기록으로 스펙마다
# -specFolder + -yes 로 체크한다(스펙 폴더·대상 목록·vCenter 모두 그 실행 기준이라 추가 입력이 없다).
# 설정 변경(-fix)은 하지 않고 체크만 한다. 고치려면 이 스크립트에 -fix 를 붙인다(변경 직전 확인은 vm-param-check 가 한다).
RUN_DIR="../../VMsetup/run"
RUN_SPECS="$RUN_DIR/check_specs.txt"
# vm_setup.sh 의 -del_lpage / -del_affinity 기록이 있으면 그 항목은 "값이 정말 없는지"를 체크한다(단독 실행은 -expectNoLpage / -expectNoAffinity).
if [ "$from_setup" = 1 ] && [ -z "$spec_arg" ]; then
  [ -e "$RUN_DIR/check_del_lpage" ] && exp_lpage=1
  [ -e "$RUN_DIR/check_del_affinity" ] && exp_aff=1
fi
exp_args=()
[ "$exp_lpage" = 1 ] && { exp_args+=(-expectNoLpage); echo "HugePage(lpage): 삭제돼 있어야 정상으로 체크합니다."; }
[ "$exp_aff" = 1 ] && { exp_args+=(-expectNoAffinity); echo "affinity: 삭제돼 있어야 정상으로 체크합니다."; }
if [ "$from_setup" = 1 ] && [ -z "$spec_arg" ]; then
  [ -s "$RUN_SPECS" ] || { echo "-fromSetup: $RUN_SPECS 가 없습니다. vm_setup.sh 를 먼저 실행하세요." >&2; exit 1; }
  auto_fix=(); [ "$want_fix" = 1 ] && auto_fix=(-fix)
  echo "=== vm_setup.sh 실행(run)의 스펙 폴더로 자동 체크합니다 — 추가 입력 없음 ==="
  n=0; bad=0
  while IFS=$'\t' read -r sf tf; do
    [ -n "$sf" ] && [ -f "$tf" ] || continue
    n=$((n + 1))
    echo "--- 스펙 ${n}: ${sf} (대상 ${tf}) ---"
    run_check -vcenterList="$RUN_DIR/vcenter_check.txt" -f="$tf" -specRoot="$SPEC_ROOT" \
      -specFolder="$sf" -yes ${exp_args[@]+"${exp_args[@]}"} -out="result_${n}.csv" ${auto_fix[@]+"${auto_fix[@]}"} || bad=1
  done < "$RUN_SPECS"
  [ "$n" -gt 0 ] || { echo "run/check_specs.txt 에 쓸 수 있는 스펙이 없습니다." >&2; exit 1; }
  exit "$bad"
fi

# ===== 단독 실행: vcenter.txt + vm_list.txt =====
[ -n "$VCENTER_LIST" ] || { echo "vCenter 목록 파일이 없습니다: ../../vcenter.txt 또는 $(pwd)/vcenter.txt (한 줄에 vCenter 하나씩)" >&2; exit 1; }
target_file="vm_list.txt"
out_file="result.csv"

if [ ! -f "$target_file" ]; then
  echo "대상 목록 파일이 없습니다: $target_file (한 줄에 VM hostname 하나씩 적어두세요)" >&2
  exit 1
fi

# 스펙 폴더명을 한 번만 물어 모든 대상 VM 에 적용한다. VM 이 CAE 규칙에 안 맞는 vCenter 폴더(예: Task)에 있고
# 포트그룹명으로도 스펙을 못 정하면 vm-param-check 가 VM 마다 폴더명을 물어 무인으로는 진행이 안 되기 때문이다.
# 비워 두면 예전처럼 vCenter 폴더/포트그룹으로 자동매칭하고 확인 질문(y/N)을 받는다.
# -specFolder <이름> 을 주면 질문 없이 그 스펙을 쓴다.
spec_args=()
spec_folder="$spec_arg"
[ -n "$spec_folder" ] || read -r -p "스펙 폴더명 (모든 VM 에 이 스펙 적용, Enter = 자동매칭): " spec_folder
if [ -n "$spec_folder" ]; then
  spec_args=(-specFolder="$spec_folder" -yes)
fi

fix_args=()
if [ -n "$spec_arg" ]; then
  # -specFolder 로 지정했으면 추가 질문 없이 진행한다: 체크만 하고, 고치려면 -fix 를 붙인다.
  if [ "$want_fix" = 1 ]; then fix_args=(-fix); echo "-fix를 포함해서 실행합니다. (변경 직전 확인은 vm-param-check 가 한다)"; else echo "체크만 수행합니다 (-fix 없음)."; fi
else
read -r -p "체크 후 실제로 설정을 변경(-fix)하시겠습니까? (y/N): " do_fix
if [[ "$do_fix" == "y" || "$do_fix" == "Y" ]]; then
  echo "-fix를 포함해서 실행합니다. (실제 변경 여부는 vm-param-check 자체에서 다시 한 번 확인받습니다 — 이중 확인)"
  fix_args=(-fix)
else
  echo "체크만 수행합니다 (-fix 없음)."
fi
fi

echo
echo "=== 체크 실행: 대상=${target_file}, 출력=${out_file} ==="
run_check \
  -vcenterList="$VCENTER_LIST" \
  -f="$target_file" \
  -specRoot="$SPEC_ROOT" \
  -out="$out_file" \
  ${spec_args[@]+"${spec_args[@]}"} \
  ${exp_args[@]+"${exp_args[@]}"} \
  ${fix_args[@]+"${fix_args[@]}"}
