#!/usr/bin/env bash
# vm_setup.sh — SPEC_DIR 스펙으로 VM을 만들고 설정하는 실행 편의 스크립트.
#
# 흐름:
#   1) ${HERE}/worklist.txt(BM 목록) + ${HERE}/vswitch.txt(BM 포트그룹 VLAN) 읽기
#   2) BM별 스펙 자동 할당(포트그룹 이름의 <폴더명>-cae-a-b-c-d 에서 폴더명 추출, CAE 번호는 무시하고 매칭)
#      → 못 정한 BM 만 SPEC_DIR 목록에서 선택, 목록에 맞는 스펙이 없으면 SPEC_DIR 경로와 예시 스펙을 보여주고 멈춤
#   3) VM(evNN)별 포트그룹(네트워크 어댑터 1) 자동 할당 → VM 표 확인(y/n) → 목록에서 번호로 수동 선택
#   4) vCenter 선택 (-v 가 없으면 vcenter.txt 번호) → 실행 계획 → 비밀번호 입력(vCenter·ESXi 한 번씩) → vCenter 로그인 확인
#   5) main_conn(BM 등록) → vswitch_setting(BM에 포트그룹 생성, 호스트 병렬) → vm_create → mac_info → power_setting
#      → affinity_setting → lpage_setting → pci_passthrough (스펙별로, 도구 안에서 병렬. pci_passthrough 는 스펙에 pci-* 가 있을 때만)
#   6) license_assign(평가판 호스트에 라이선스 — 선택 입력) → tag_setting → vm-param-check 로 만든 VM 이 스펙과 같은지 체크
#      → MAC 목록 출력(run/mac_list.txt, 형식: VM이름 MAC IP)
#
# 5)~6) 실행 단계는 터미널이면 단계별 진행 모니터(↑↓ 이동, Enter 실행 결과 보기, 끝나면 Enter 두 번 종료)로 보여준다.
# 파이프 입력·nohup·cron 이거나 VMSETUP_MONITOR=0 이면 줄줄이 출력한다. 로그는 run/logs/, run/run.log.
#
# 실제 vCenter를 변경하는 단계(5) 직전에 요약을 보여주고 한 번 더 확인받는다. -n 이면 여기서 멈춘다.
# 도구가 실패하면(종료코드 0 이 아니면) 그 자리에서 멈춘다. 이미 있는 포트그룹/VM 은 실패가 아니다.
# 스펙 해석은 vm-param-check -specExport 가 맡는다(체크와 같은 파서 — 파서를 두 벌 만들지 않음).
# 비밀번호: 실행할 때 vCenter·ESXi 비밀번호를 한 번씩 입력받아 환경변수(VC_PASSWORD/ESXI_PASSWORD)로 각 도구에 넘긴다.
# 셸에 남아 있는 예전 값을 쓰지 않도록 시작할 때 지운다.

# ======================== 설정 (비워 두면 실행할 때 묻는다) ========================
# vCenter 로그인 계정. 예: VC_ID="administrator@vsphere.local"  (-id 옵션으로 바꿔 줄 수도 있다)
VC_ID=""
# ESXi(BM) 계정. BM 을 vCenter 에 등록할 때 쓴다. 보통 root. 예: ESXI_ID="root"
ESXI_ID=""
# BM 을 등록할 vCenter 폴더/클러스터 이름 (호스트 및 클러스터 화면의 이름). 예: ESXI_FOLDER="Cluster01"
ESXI_FOLDER=""
# (선택) BM 이름 뒤에 붙일 도메인. worklist 의 짧은 이름을 FQDN 으로 못 찾으면 "<BM>.<이 도메인>" 으로 등록한다.
# 비우면 붙이지 않는다(worklist 에 BM 을 FQDN 으로 적는 경우). 예: ESXI_DOMAIN="example.com"
ESXI_DOMAIN=""
# (선택) MAC 목록의 IP 칸을 DNS 로 채울 때, VM 이름으로 못 찾으면 "<VM이름>.<이 도메인>" 으로 한 번 더 찾는다.
# 비우면 VM 이름 그대로만 조회한다. 예: MAC_DOMAIN="example.com"
MAC_DOMAIN=""
# =================================================================

set -o pipefail

unset VC_PASSWORD VC_PASS VCENTER_PASS ESXI_PASSWORD

HERE="$(cd "$(dirname "$0")" && pwd)"
VC_IP="${VC_IP:-}"
SPEC_DIR=""; CONC=""; TARGET_VSWITCH=""; DRY_RUN=0
CHECK_DIR="$HERE/../vm-param-check-usability-improvement/vm-param-check"
CHECK_BIN="$CHECK_DIR/vm-param-check"
# mac_info 출력 줄 (VM VM <arg1> <VM이름> <IP> <MAC> eth0 sda sda5 <argInt> <argStr> uefi) 중 VM이름·MAC·IP 만 쓴다.
# arg1/argInt/argStr 는 mac_info 가 필수로 받지만 버리는 칸이라 고정값을 넘긴다.
MAC_FIXED_ARGS=(-arg1=VM -argInt=0 -argStr=0)

usage() {
  cat <<EOF
사용법: $0 [-v <vCenter>] [옵션]

  BM 목록은 ${HERE}/worklist.txt, 포트그룹은 ${HERE}/vswitch.txt (BM 포트그룹 VLAN) 를 읽는다.
  vCenter 계정·ESXi 계정·등록 폴더는 실행할 때 묻는다(맨 위 설정 블록에 적어 두면 묻지 않는다).

  -v <vCenter>  vCenter 주소 (환경변수 VC_IP 도 가능). 없으면 vcenter.txt 목록에서 번호로 고른다
                (VMsetup 의 상위 폴더의 vcenter.txt, 없으면 vm-param-check 폴더의 것. 한 줄뿐이면 그것을 쓴다)
  -id <계정>    vCenter 계정 (맨 위 VC_ID 대신 사용, -i 도 같음)
                비밀번호: vCenter·ESXi 비밀번호를 실행할 때 한 번씩 입력받는다 (셸의 VC_PASSWORD/VC_PASS 는
                지우고 시작하므로 남아 있는 값을 쓰지 않는다)
  -s <dir>      SPEC_DIR 경로 (기본: vm-param-check 폴더에 SPEC_DIR 이 있으면 그것, 없으면 ${HERE}/../SPEC_DIR)
  -w <vswitch>  포트그룹을 만들 가상 스위치 (기본: vswitch_setting 기본값 vSwitch0)
  -c <n>        vswitch/affinity/lpage/pci 동시 처리 수 (기본: 각 도구 기본값)
  -del_affinity affinity 단계를 "설정" 대신 "삭제"로 실행 (VM 의 affinity 설정값을 모두 지움 — affinity 파일과 무관)
  -del_lpage    lpage 단계를 "설정" 대신 "삭제"로 실행 (HugePage 설정값 5개만 빼고(numa.vcpu.maxPerVirtualNode 는 유지) 지움 — CPU 토폴로지는 평소처럼 적용)
  -n            확인만: 스펙·포트그룹 할당까지 정하고 실행 계획을 보여준 뒤 vCenter는 변경하지 않고 종료
  -h            도움말

색상: 터미널이면 자동으로 켜진다. NO_COLOR=1 또는 VMSETUP_COLOR=never 로 끄고, VMSETUP_COLOR=always 로 강제.
결과: 실행 폴더 ${HERE}/run/ (MAC 목록 run/mac_list.txt — 형식: VM이름 MAC IP, IP 를 못 찾으면 -).
실행 단계는 터미널이면 진행 모니터로 보여준다(↑↓ 이동, Enter 실행 결과 보기/목록, 끝나면 Enter 두 번 종료,
Ctrl+C 는 5초 안에 3번). VMSETUP_MONITOR=0 이면 끄고 예전처럼 줄줄이 출력한다.
EOF
}

# ---------- 색상 (터미널로 출력할 때만. 파일로 돌리거나 NO_COLOR 면 끈다) ----------
case "${VMSETUP_COLOR:-auto}" in
  always) USE_COLOR=1 ;;
  never)  USE_COLOR=0 ;;
  *)      USE_COLOR=0; [ -t 2 ] && [ -z "${NO_COLOR:-}" ] && USE_COLOR=1 ;;
esac
if [ "$USE_COLOR" -eq 1 ]; then
  C_RED=$'\033[1;31m'; C_GRN=$'\033[32m'; C_YEL=$'\033[33m'; C_CYN=$'\033[1;36m'; C_BLD=$'\033[1m'; C_DIM=$'\033[2m'; C_RST=$'\033[0m'
else
  C_RED=""; C_GRN=""; C_YEL=""; C_CYN=""; C_BLD=""; C_DIM=""; C_RST=""
fi

say()  { printf '%s\n' "$*"; }
info() { printf '%s[INFO]%s %s\n' "$C_GRN" "$C_RST" "$*"; }
warn() { printf '%s[경고]%s %s\n' "$C_YEL" "$C_RST" "$*" >&2; }
die()  { printf '%s[오류] %s%s\n' "$C_RED" "$*" "$C_RST" >&2; exit 1; }
hdr()  { printf '\n%s=== %s ===%s\n' "$C_CYN" "$*" "$C_RST" >&2; }

# prompt <변수명> <안내문> — 표준입력에서 한 줄 읽는다(EOF면 중단: 무인 실행으로 엉뚱한 기본값이 선택되지 않게).
prompt() {
  local __name="$1"
  printf '%s%s%s' "$C_BLD" "$2" "$C_RST" >&2
  IFS= read -r "$__name" || die "입력이 끝났습니다(stdin EOF) — 대화형으로 실행하세요."
}
ask_yn() {
  local __a
  while :; do
    prompt __a "$1 (y/n): "
    case "${__a,,}" in y|yes) return 0 ;; n|no) return 1 ;; esac
  done
}

# -id <계정> / -id=<계정> 은 getopts 가 못 읽으므로 -i 로 바꿔 넘긴다
ARGS=(); DEL_AFFINITY=0; DEL_LPAGE=0
while [ $# -gt 0 ]; do
  case "$1" in -id) ARGS+=(-i) ;; -id=*) ARGS+=(-i "${1#-id=}") ;; -del_affinity) DEL_AFFINITY=1 ;; -del_lpage) DEL_LPAGE=1 ;; *) ARGS+=("$1") ;; esac
  shift
done
set -- "${ARGS[@]}"
while getopts "v:i:s:w:c:nh" opt; do
  case "$opt" in
    v) VC_IP="$OPTARG" ;;
    i) VC_ID="$OPTARG" ;;
    s) SPEC_DIR="$OPTARG" ;;
    w) TARGET_VSWITCH="$OPTARG" ;;
    c) CONC="$OPTARG" ;;
    n) DRY_RUN=1 ;;
    h) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
done
# 계정·폴더: 맨 위 블록(또는 -id)에 값이 없으면 실행할 때 대화형으로 묻는다(빈 값이면 다시 묻는다)
ask_required() { # ask_required <변수명> <안내문>
  local __v=""
  while [ -z "$__v" ]; do prompt __v "$2"; __v="${__v#"${__v%%[![:space:]]*}"}"; __v="${__v%"${__v##*[![:space:]]}"}"; done
  printf -v "$1" '%s' "$__v"
}
if [ -z "$VC_ID" ] || [ -z "$ESXI_ID" ] || [ -z "$ESXI_FOLDER" ]; then
  hdr "계정·등록 위치 입력"
  [ -n "$VC_ID" ]       || ask_required VC_ID       "vCenter 로그인 계정 (예: administrator@vsphere.local): "
  [ -n "$ESXI_ID" ]     || ask_required ESXI_ID     "ESXi(BM) 계정 (보통 root): "
  [ -n "$ESXI_FOLDER" ] || ask_required ESXI_FOLDER "BM 을 등록할 vCenter 클러스터/폴더 이름 (예: Cluster01): "
fi
# SPEC_DIR: 기존 vm-param-check 폴더에 SPEC_DIR 을 복원해 두었으면 그것을 먼저 쓴다
# (vm-param-check 의 01.vm_setting_check_insert.sh 와 같은 순서 — 두 도구가 같은 스펙을 본다)
if [ -z "$SPEC_DIR" ]; then
  if [ -d "$CHECK_DIR/SPEC_DIR" ]; then SPEC_DIR="$CHECK_DIR/SPEC_DIR"; else SPEC_DIR="$HERE/../SPEC_DIR"; fi
fi
[ -d "$SPEC_DIR" ] || die "SPEC_DIR 를 찾을 수 없습니다: $SPEC_DIR"
SPEC_DIR="$(cd "$SPEC_DIR" && pwd)"

read_list() { sed -e 's/\r$//' -e '1s/^\xef\xbb\xbf//' -e 's/#.*$//' -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' "$1" | awk 'NF'; }

BM_FILE="$HERE/worklist.txt"
VSW_FILE="$HERE/vswitch.txt"
[ -f "$BM_FILE" ]  || die "BM 목록 파일이 없습니다: $BM_FILE (한 줄에 BM 하나)"
[ -f "$VSW_FILE" ] || die "포트그룹 파일이 없습니다: $VSW_FILE (BM 포트그룹 VLAN)"

# ---------- 필요한 실행파일 (저장소에 빌드돼 들어 있다) ----------
ensure_bin() {
  local bin="$1" name="$2"
  [ -x "$bin" ] && return 0
  [ -f "$bin" ] && die "$name 에 실행 권한이 없습니다: chmod +x $bin"
  die "$name 실행파일이 없습니다: $bin — 저장소의 같은 경로에서 복사하세요"
}
ensure_bin "$CHECK_BIN" vm-param-check
for t in main_conn vm_create vswitch_setting affinity_setting lpage_setting pci_passthrough nic_assign mac_info power_setting license_assign; do
  ensure_bin "$HERE/${t}-source/$t" "$t"
done

# ---------- 입력 읽기 ----------
mapfile -t BMS < <(read_list "$BM_FILE" | awk '{print $1}')
[ "${#BMS[@]}" -gt 0 ] || die "$BM_FILE 에 BM 이 없습니다."

declare -A BM_PGS=()      # BM -> "pg1 pg2 ..."
declare -A PG_VLAN=()     # "BM|pg" -> vlan
while read -r bm pg vlan _; do
  [ -n "${vlan:-}" ] || { warn "vswitch 파일 형식 오류(줄 무시): $bm $pg"; continue; }
  BM_PGS[$bm]+="${BM_PGS[$bm]:+ }$pg"
  PG_VLAN["$bm|$pg"]="$vlan"
done < <(read_list "$VSW_FILE")
for bm in "${BMS[@]}"; do
  [ -n "${BM_PGS[$bm]:-}" ] || warn "$bm 는 vswitch 파일에 포트그룹이 없습니다 — 스펙은 수동 선택, 어댑터 없이 생성될 수 있습니다."
done

# ---------- vCenter: vcenter.txt 에서 번호로 선택 ----------
# vcenter.txt 는 VMsetup 의 상위 폴더를 먼저 보고, 없으면 vm-param-check 폴더의 것을 쓴다(한 줄에 하나, # 주석).
VC_LIST_FILE=""
for f in "$HERE/../vcenter.txt" "$CHECK_DIR/vcenter.txt"; do
  [ -f "$f" ] && { VC_LIST_FILE="$(cd "$(dirname "$f")" && pwd)/vcenter.txt"; break; }
done

# select_vcenter — VC_IP 를 채운다. vcenter.txt 에 한 줄뿐이면 그것을 쓴다.
select_vcenter() {
  local -a vcs=(); local i ans
  [ -n "$VC_LIST_FILE" ] && mapfile -t vcs < <(read_list "$VC_LIST_FILE" | awk '{print $1}')
  if [ "${#vcs[@]}" -eq 1 ]; then
    VC_IP="${vcs[0]}"; info "vCenter: $VC_IP ($VC_LIST_FILE 에 하나뿐이라 자동 선택)"; return 0
  fi
  while :; do
    if [ "${#vcs[@]}" -gt 0 ]; then
      hdr "vCenter 선택 ($VC_LIST_FILE)"
      for i in "${!vcs[@]}"; do printf '  %d) %s\n' "$((i + 1))" "${vcs[$i]}" >&2; done
      printf '  0) 목록에 없음 — 직접 입력\n' >&2
      prompt ans "번호: "
    else
      prompt ans "vCenter 접속 IP: "
      [ -n "$ans" ] && { VC_IP="$ans"; return 0; }
      continue
    fi
    [[ "$ans" =~ ^[0-9]+$ ]] || continue
    if [ "$ans" -eq 0 ]; then
      prompt ans "vCenter 접속 IP: "; [ -n "$ans" ] && { VC_IP="$ans"; return 0; }; continue
    fi
    [ "$ans" -le "${#vcs[@]}" ] && { VC_IP="${vcs[$((ans - 1))]}"; return 0; }
  done
}

# ---------- 스펙 조회 (vm-param-check -specExport) ----------
declare -A EXPORT_TEXT=()   # 스펙 폴더 절대경로 -> 내보낸 값 전체
LOOKUP_DIR=""; LOOKUP_ERR=""

# spec_lookup <폴더명> — 성공하면 LOOKUP_DIR 에 스펙 폴더 절대경로. (명령 치환을 쓰면 EXPORT_TEXT 가 사라져서 전역변수로 돌려준다)
spec_lookup() {
  local out err_file rc
  LOOKUP_DIR=""; LOOKUP_ERR=""
  err_file="$(mktemp)"
  out="$("$CHECK_BIN" -specRoot="$SPEC_DIR" -specExport="$1" 2>"$err_file")"; rc=$?
  LOOKUP_ERR="$(sed 's/^[0-9/: ]\{19,\} //' "$err_file")"; rm -f "$err_file"
  [ "$rc" -eq 0 ] || return 1
  LOOKUP_DIR="$(printf '%s\n' "$out" | sed -n 's/^specdir=//p' | head -1)"
  [ -n "$LOOKUP_DIR" ] || return 1
  EXPORT_TEXT[$LOOKUP_DIR]="$out"
}
exp_get() { printf '%s\n' "${EXPORT_TEXT[$1]:-}" | sed -n "s/^$2=//p" | head -1; }

folder_of_pg() { printf '%s' "$1" | sed -nE 's/^(.+)-[cC][aA][eE]-[0-9]{1,3}-[0-9]{1,3}-[0-9]{1,3}-[0-9]{1,3}$/\1/p'; }
is_uint() { [[ "$1" =~ ^[0-9]+$ ]] && [ "$1" -gt 0 ]; }
vm_name() { printf '%sev%02d' "${1%%.*}" "$2"; }

# build_flags <스펙 폴더> — 스펙 값을 각 도구 옵션으로 바꿔 CREATE_ARGS/AFF_ARGS/LP_ARGS/PCI_ARGS 에 담는다. 잘못된 값이면 FLAG_ERR 를 채우고 실패.
# affinity 는 ev 마다 파일이 있어야 한다(자동 계산은 삭제). 여러 ev 가 같은 파일을 가리켜도 된다.
# 제외: 스펙의 del_affinity/del_lpage 키(all_*·evNN_*)는 -specExport 의 del_affinity-evNN=y / del_lpage-evNN=y 로 온다.
# 제외된 ev 는 affinity-evNN 파일이 없어도 된다(CLI -del_affinity 면 전체). DEL_AFF_EVS/DEL_LP_EVS = 스펙으로 제외된 ev 목록(ev01,ev03 형식).
CREATE_ARGS=(); AFF_ARGS=(); LP_ARGS=(); PCI_ARGS=(); TAG_ARGS=(); FLAG_ERR=""; DEL_AFF_EVS=""; DEL_LP_EVS=""
build_flags() {
  local d="$1" g n nn cpu mem disk sh aff cps numa v t flag list any affx
  CREATE_ARGS=(); AFF_ARGS=(); LP_ARGS=(); PCI_ARGS=(); TAG_ARGS=(); FLAG_ERR=""; DEL_AFF_EVS=""; DEL_LP_EVS=""
  g="$(exp_get "$d" groups)"; is_uint "$g" || { FLAG_ERR="스펙에서 ev 개수를 읽지 못했습니다"; return 1; }
  CREATE_ARGS+=("-vmCount=$g"); AFF_ARGS+=("-vm_cnt=$g")
  for n in $(seq 1 "$g"); do
    nn="$(printf '%02d' "$n")"
    cpu="$(exp_get "$d" "cpu-ev$nn")"; mem="$(exp_get "$d" "mem-ev$nn")"
    disk="$(exp_get "$d" "disk-ev$nn")"; disk="${disk%%,*}"      # 여러 허용값(1024,1026)이면 첫 값으로 만든다
    sh="$(exp_get "$d" "shares-ev$nn")"; sh="${sh%%,*}"
    for v in "cpu-ev$nn:$cpu" "mem-ev$nn:$mem" "disk-ev$nn:$disk"; do
      is_uint "${v#*:}" || { FLAG_ERR="${v%%:*} 값이 양의 정수가 아닙니다: '${v#*:}'"; return 1; }
    done
    case "${sh,,}" in normal|nomal) sh="nomal" ;; *) is_uint "$sh" || { FLAG_ERR="shares-ev$nn 값은 숫자 또는 normal 이어야 합니다: '$sh'"; return 1; } ;; esac
    CREATE_ARGS+=("-ev${nn}Cpu=$cpu" "-ev${nn}Mem=$mem" "-ev${nn}Disk=$disk" "-ev${nn}Share=$sh")

    affx=0
    [ "$(exp_get "$d" "del_affinity-ev$nn")" = y ] && { DEL_AFF_EVS+="${DEL_AFF_EVS:+,}ev$nn"; affx=1; }
    [ "$(exp_get "$d" "del_lpage-ev$nn")" = y ] && DEL_LP_EVS+="${DEL_LP_EVS:+,}ev$nn"
    [ "$DEL_AFFINITY" = 1 ] && affx=1
    aff="$(exp_get "$d" "affinity-ev$nn")"
    if [ "$affx" = 1 ]; then
      [ -n "$aff" ] && [ -f "$aff" ] && AFF_ARGS+=("-affinityFile$nn=$aff")    # 제외된 ev: 파일이 있을 때만 넘김(없어도 통과)
    elif [ -n "$aff" ]; then
      [ -f "$aff" ] || { FLAG_ERR="affinity-ev$nn 파일이 없습니다: $aff"; return 1; }
      AFF_ARGS+=("-affinityFile$nn=$aff")
    else
      FLAG_ERR="affinity-ev$nn 이 스펙에 없습니다 (자동 계산은 삭제됨 — 스펙에 affinity-ev$nn=<파일> 을 적어주세요. 여러 ev 가 같은 파일을 써도 됩니다)"; return 1
    fi

    # 스펙의 cores = 소켓당 코어 수, numa = NUMA 노드당 vCPU 수. lpage 는 총 코어/소켓 수/NUMA 노드 수를 받는다.
    cps="$(exp_get "$d" "cores-ev$nn")"; numa="$(exp_get "$d" "numa-ev$nn")"
    if [ -n "$cps" ]; then
      is_uint "$cps" || { FLAG_ERR="cores-ev$nn 값이 양의 정수가 아닙니다: '$cps'"; return 1; }
      [ $((cpu % cps)) -eq 0 ] || { FLAG_ERR="ev$nn: cpu($cpu)가 cores($cps)로 나누어떨어지지 않습니다"; return 1; }
      LP_ARGS+=("-ev${nn}Cores=$cpu" "-ev${nn}Sockets=$((cpu / cps))")
      if [ -n "$numa" ]; then
        is_uint "$numa" || { FLAG_ERR="numa-ev$nn 값이 양의 정수가 아닙니다: '$numa'"; return 1; }
        [ $((cpu % numa)) -eq 0 ] || { FLAG_ERR="ev$nn: cpu($cpu)가 numa($numa)로 나누어떨어지지 않습니다"; return 1; }
        LP_ARGS+=("-ev${nn}Numa=$((cpu / numa))")
      fi
    fi

    # PCI 패스스루: 스펙의 pci-evNN=<vendor> → pci_passthrough 의 -evNNPci. 값 검증은 도구가 한다.
    v="$(exp_get "$d" "pci-ev$nn")"
    [ -n "$v" ] && PCI_ARGS+=("-ev${nn}Pci=$v")
  done
  # 스펙으로 제외된 ev 목록 — 전역 -del_affinity/-del_lpage(CLI)가 있으면 그쪽이 이기므로 목록은 넘기지 않는다
  [ -n "$DEL_AFF_EVS" ] && [ "$DEL_AFFINITY" != 1 ] && AFF_ARGS+=("-del_affinity_evs=$DEL_AFF_EVS")
  [ -n "$DEL_LP_EVS" ] && [ "$DEL_LPAGE" != 1 ] && LP_ARGS+=("-del_lpage_evs=$DEL_LP_EVS")
  # 태그(사용자 지정 특성): 스펙의 tag-<이름> 줄을 vm-param-check 가 ev 별로 펼쳐 준다 → tag_setting 의 ev01,ev02.. 콤마 목록으로.
  # 값이 없는 ev 는 빈 칸으로 두면 tag_setting 이 그 ev 만 건너뛴다. 체크(vm-param-check)는 태그를 보지 않는다.
  for t in DEPT_NAME:deptNames PURPOSE:purposes VM_TYPE:vmTypes; do
    flag="${t#*:}"; list=""; any=0
    for n in $(seq 1 "$g"); do
      v="$(exp_get "$d" "tag-${t%%:*}-ev$(printf '%02d' "$n")")"
      [ -n "$v" ] && any=1
      list+="${list:+,}$v"
    done
    [ "$any" = 1 ] && TAG_ARGS+=("-$flag=$list")
  done
  return 0
}

# ---------- 1) BM별 스펙 결정 ----------
declare -A SPEC_OF=()   # BM -> 스펙 폴더 절대경로
list_specs() {
  local d n
  for d in "$SPEC_DIR"/*/; do
    d="${d%/}"; n="$(basename "$d")"
    [ -f "$d/${n}_spec.txt" ] && echo "$d"
  done
}

auto_assign_specs() {
  local bm pg f d
  for bm in "${BMS[@]}"; do
    local -a cands=()
    for pg in ${BM_PGS[$bm]:-}; do
      f="$(folder_of_pg "$pg")"; [ -n "$f" ] || continue
      spec_lookup "$f" || continue
      for d in "${cands[@]}"; do [ "$d" = "$LOOKUP_DIR" ] && continue 2; done
      cands+=("$LOOKUP_DIR")
    done
    [ "${#cands[@]}" -eq 1 ] || continue
    # VM 생성에 못 쓰는 스펙(예: affinity 파일 없음)은 자동 할당하지 않고 이유를 알린다.
    if build_flags "${cands[0]}"; then SPEC_OF[$bm]="${cands[0]}"
    else warn "$bm: 자동 매칭된 스펙 $(basename "${cands[0]}") 을(를) 쓸 수 없습니다 — $FLAG_ERR"; fi
  done
}

# spec_missing_die <BM> — 맞는 스펙이 없을 때: SPEC_DIR 실제 경로와 기존 스펙 하나를 예시로 보여주고 멈춘다.
spec_missing_die() {
  local ex
  ex="$(find "$SPEC_DIR" -mindepth 2 -maxdepth 2 -type f -name '*_spec.txt' 2>/dev/null | sort | head -1)"
  {
    printf '\n%s[오류] %s 에 맞는 스펙이 SPEC_DIR 에 없습니다.%s\n' "$C_RED" "$1" "$C_RST"
    printf '  SPEC_DIR: %s\n' "$SPEC_DIR"
    if [ -n "$ex" ]; then
      printf '  예시 스펙 (%s):\n' "$ex"
      sed -e 's/\r$//' -e 's/^/    /' "$ex"
    else
      printf '  SPEC_DIR 이 비어 있습니다 (<폴더명>/<폴더명>_spec.txt 형식의 스펙이 하나도 없습니다).\n'
    fi
    printf '  SPEC_DIR 아래에 비슷한 스펙 폴더를 복사해 이름과 값을 바꾸거나(폴더 이름과 <폴더명>_spec.txt 파일 이름을 함께 바꿈),\n'
    printf '  옵션 종류는 전달받은 HTML 문서를 참고하세요. 스펙을 추가한 뒤 다시 실행하세요.\n'
  } >&2
  exit 1
}

# pick_spec <BM> — SPEC_DIR 목록에서 고른다. SPEC_OF[BM] 를 채운다(유효한 선택이 나올 때까지 반복).
# 목록이 비었거나 "목록에 없음"을 고르면 spec_missing_die 로 멈춘다.
pick_spec() {
  local bm="$1" ans i
  local -a specs
  while :; do
    mapfile -t specs < <(list_specs)
    [ "${#specs[@]}" -gt 0 ] || spec_missing_die "$bm"
    printf '\n[%s] 적용할 스펙을 고르세요\n  0) 목록에 없음 — 멈추고 스펙 추가 방법 보기\n' "$bm" >&2
    for i in "${!specs[@]}"; do printf '  %d) %s\n' "$((i + 1))" "$(basename "${specs[$i]}")" >&2; done
    prompt ans "번호: "
    [[ "$ans" =~ ^[0-9]+$ ]] || continue
    [ "$ans" -eq 0 ] && spec_missing_die "$bm"
    [ "$ans" -le "${#specs[@]}" ] || continue
    if spec_lookup "$(basename "${specs[$((ans - 1))]}")" && build_flags "$LOOKUP_DIR"; then
      SPEC_OF[$bm]="$LOOKUP_DIR"; return 0
    fi
    die "스펙 $(basename "${specs[$((ans - 1))]}") 은(는) VM 생성에 쓸 수 없습니다: ${LOOKUP_ERR:-$FLAG_ERR} — 스펙 파일을 고친 뒤 다시 실행하세요."
  done
}

info "BM ${#BMS[@]}대, SPEC_DIR=$SPEC_DIR"
auto_assign_specs
# BM→스펙 확인 표는 따로 묻지 않는다 — VM 표에 스펙 열이 있어 거기서 함께 확인한다.
# 자동으로 정하지 못한 BM 만 직접 고른다.
spec_hdr=0
for bm in "${BMS[@]}"; do
  [ -n "${SPEC_OF[$bm]:-}" ] && continue
  if [ "$spec_hdr" -eq 0 ]; then info "스펙을 자동으로 정하지 못한 BM 은 직접 선택합니다." >&2; spec_hdr=1; fi
  pick_spec "$bm"
done
# 선택한 스펙이 VM 생성에 쓸 수 있는지 마지막으로 확인
for bm in "${BMS[@]}"; do
  spec_lookup "$(basename "${SPEC_OF[$bm]}")" || die "스펙을 읽지 못했습니다: ${SPEC_OF[$bm]} — $LOOKUP_ERR"
  build_flags "$LOOKUP_DIR" || die "$(basename "${SPEC_OF[$bm]}"): $FLAG_ERR"
done

# ---------- 2) VM별 포트그룹(네트워크 어댑터 1) ----------
declare -A NIC_OF=(); declare -A VM_BM=(); VMS=()
for bm in "${BMS[@]}"; do
  g="$(exp_get "${SPEC_OF[$bm]}" groups)"
  for n in $(seq 1 "$g"); do vm="$(vm_name "$bm" "$n")"; VMS+=("$vm"); VM_BM[$vm]="$bm"; done
done

auto_assign_nics() {
  local vm bm pg f cnt pick
  for vm in "${VMS[@]}"; do
    bm="${VM_BM[$vm]}"; cnt=0; pick=""
    for pg in ${BM_PGS[$bm]:-}; do cnt=$((cnt + 1)); pick="$pg"; done
    if [ "$cnt" -eq 1 ]; then NIC_OF[$vm]="$pick"; continue; fi
    [ "$cnt" -gt 1 ] || continue
    # 포트그룹이 여러 개면, 이 BM 의 스펙과 같은 스펙으로 이어지는 포트그룹이 하나뿐일 때만 자동 선택
    local matched=0; pick=""
    for pg in ${BM_PGS[$bm]}; do
      f="$(folder_of_pg "$pg")"; [ -n "$f" ] || continue
      spec_lookup "$f" && [ "$LOOKUP_DIR" = "${SPEC_OF[$bm]}" ] && { matched=$((matched + 1)); pick="$pg"; }
    done
    [ "$matched" -eq 1 ] && NIC_OF[$vm]="$pick"
  done
}

print_nic_table() {
  local vm pg
  hdr "VM → 스펙 / 포트그룹 (네트워크 어댑터 1)"
  printf '%s%-26s %-24s %-28s %s%s\n' "$C_BLD" "VM" "BM" "스펙" "포트그룹" "$C_RST" >&2
  for vm in "${VMS[@]}"; do
    pg="${NIC_OF[$vm]:-${C_YEL}(어댑터 없음)${C_RST}}"
    printf '%-26s %-24s %-28s %s\n' "$vm" "${VM_BM[$vm]}" "$(basename "${SPEC_OF[${VM_BM[$vm]}]}")" "$pg" >&2
  done
}

# pick_nic <VM> — 이 BM 의 포트그룹 목록(vswitch 파일)에서 번호로 고른다(Enter=현재값 유지).
pick_nic() {
  local vm="$1" bm ans i cur hint
  local -a pgs
  bm="${VM_BM[$vm]}"; read -ra pgs <<< "${BM_PGS[$bm]:-}"
  while :; do
    cur="${NIC_OF[$vm]:-}"
    printf '\n[%s] (BM %s) 네트워크 어댑터 1 의 포트그룹\n' "$vm" "$bm" >&2
    for i in "${!pgs[@]}"; do printf '  %d) %s (VLAN %s)\n' "$((i + 1))" "${pgs[$i]}" "${PG_VLAN["$bm|${pgs[$i]}"]}" >&2; done
    printf '  a<번호>) 이 BM(%s)의 VM 전체에 그 포트그룹 적용 (예: a1)\n' "$bm" >&2
    if [ -n "$cur" ]; then hint=" (Enter = 현재값 유지: $cur)"; else hint=" (Enter = 어댑터 없이 생성)"; fi
    prompt ans "번호$hint: "
    [ -z "$ans" ] && return 0
    if [[ "$ans" =~ ^[aA]([0-9]+)$ ]]; then
      local pn="${BASH_REMATCH[1]}" v
      [ "$pn" -ge 1 ] && [ "$pn" -le "${#pgs[@]}" ] || continue
      for v in "${VMS[@]}"; do [ "${VM_BM[$v]}" = "$bm" ] && NIC_OF[$v]="${pgs[$((pn - 1))]}"; done
      return 0
    fi
    [[ "$ans" =~ ^[0-9]+$ ]] || continue
    [ "$ans" -ge 1 ] && [ "$ans" -le "${#pgs[@]}" ] || continue
    NIC_OF[$vm]="${pgs[$((ans - 1))]}"; return 0
  done
}

auto_assign_nics
nic_hdr=0
for vm in "${VMS[@]}"; do
  [ -z "${NIC_OF[$vm]:-}" ] || continue                     # 자동으로 정해졌다
  [ -n "${BM_PGS[${VM_BM[$vm]}]:-}" ] || continue           # BM 에 포트그룹이 없으면 고를 게 없다
  if [ "$nic_hdr" -eq 0 ]; then print_nic_table; info "포트그룹을 자동으로 정하지 못한 VM 은 직접 선택합니다." >&2; nic_hdr=1; fi
  pick_nic "$vm"
done
while :; do
  print_nic_table
  ask_yn "위 스펙·포트그룹 할당이 맞습니까?" && break
  for vm in "${VMS[@]}"; do pick_nic "$vm"; done
done
for vm in "${VMS[@]}"; do
  [ -n "${NIC_OF[$vm]:-}" ] || warn "$vm 는 네트워크 어댑터 없이 만들어집니다."
done

# ---------- 3) 실행 계획 ----------
RUN_DIR="$HERE/run"; mkdir -p "$RUN_DIR"
declare -A SPEC_BMS=(); SPEC_ORDER=()
for bm in "${BMS[@]}"; do
  d="${SPEC_OF[$bm]}"
  [ -n "${SPEC_BMS[$d]:-}" ] || SPEC_ORDER+=("$d")
  SPEC_BMS[$d]+="$bm"$'\n'
done
: > "$RUN_DIR/hostgroup.txt"
for vm in "${VMS[@]}"; do [ -n "${NIC_OF[$vm]:-}" ] && echo "$vm ${NIC_OF[$vm]}" >> "$RUN_DIR/hostgroup.txt"; done
# 이 실행의 BM 만 골라 vswitch 입력 파일을 만든다(도구가 실행 폴더 기준 상대경로로 읽는다)
: > "$RUN_DIR/vswitch.txt"
for bm in "${BMS[@]}"; do
  for pg in ${BM_PGS[$bm]:-}; do echo "$bm $pg ${PG_VLAN["$bm|$pg"]}" >> "$RUN_DIR/vswitch.txt"; done
done
# license_assign 은 스펙과 상관없이 이 실행의 BM 전체를 한 번에 본다
printf '%s\n' "${BMS[@]}" > "$RUN_DIR/license_worklist.txt"

# vCenter 는 실행 계획에 보이도록 계획 출력 전에 고른다(-n 은 vCenter 에 접속하지 않으므로 묻지 않음)
[ "$DRY_RUN" -eq 1 ] || [ -n "$VC_IP" ] || select_vcenter

# ev_ranges "01 02 03 05" -> "ev01~ev03,ev05"
ev_ranges() {
  local out="" s="" p="" n
  for n in $1; do
    n=$((10#$n))
    if [ -n "$p" ] && [ "$n" -eq $((p + 1)) ]; then p=$n; continue; fi
    [ -n "$s" ] && out+="${out:+,}$(printf 'ev%02d' "$s")$([ "$p" -ne "$s" ] && printf '~ev%02d' "$p")"
    s=$n; p=$n
  done
  [ -n "$s" ] && out+="${out:+,}$(printf 'ev%02d' "$s")$([ "$p" -ne "$s" ] && printf '~ev%02d' "$p")"
  printf '%s' "$out"
}

# print_affinity — AFF_ARGS 의 affinity 파일을 내용별로 묶어 한 번씩만 보여준다
# (파일 이름이 달라도 내용이 같으면 하나로, ev 가 20개라도 같은 파일이면 한 번)
print_affinity() {
  local a nn f key i
  local -A evs_of=() names_of=() file_of=(); local -a order=()
  for a in "${AFF_ARGS[@]}"; do
    [[ "$a" =~ ^-affinityFile([0-9]+)=(.+)$ ]] || continue
    nn="${BASH_REMATCH[1]}"; f="${BASH_REMATCH[2]}"
    [[ ",$DEL_AFF_EVS," == *",ev$nn,"* ]] && continue # 스펙으로 affinity 제외된 ev 는 설정하지 않으니 보여주지 않는다
    key="$(sed -e 's/\r$//' -e 's/#.*$//' -e 's/[[:space:]]//g' "$f" | awk 'NF' | cksum)"
    if [ -z "${evs_of[$key]:-}" ]; then order+=("$key"); file_of[$key]="$f"; fi
    evs_of[$key]+=" $nn"
    [[ " ${names_of[$key]:-} " == *" $(basename "$f") "* ]] || names_of[$key]+="${names_of[$key]:+ }$(basename "$f")"
  done
  say "   affinity 설정값 (내용이 같은 파일은 한 번만):"
  for key in ${order[@]+"${order[@]}"}; do
    printf '     %s[%s]%s %s\n' "$C_BLD" "$(ev_ranges "${evs_of[$key]}")" "$C_RST" "${names_of[$key]// /, }"
    sed -e 's/\r$//' -e 's/#.*$//' "${file_of[$key]}" | awk 'NF' | sed 's/^/        /'
  done
}

# print_ev_kv <머리말> <-evNNKey=Val ...> — vm_create/lpage_setting 처럼 ev별로 여러 키=값을 갖는
# 인자 배열을, 값이 같은 ev 는 ev_ranges 로 묶어서 "ev01: Key=Val Key=Val" 식으로 보여준다
# (affinity 설정값을 파일 내용으로 묶어 보여주는 것과 같은 목적 — ev 가 많을 때 한눈에 비교하려고).
print_ev_kv() {
  local label="$1"; shift
  local a nn key
  local -A kv_of=() evs_of=(); local -a nns=() order=()
  for a in "$@"; do
    [[ "$a" =~ ^-ev([0-9]+)([A-Za-z]+)=(.*)$ ]] || continue
    nn="${BASH_REMATCH[1]}"
    [ -n "${kv_of[$nn]:-}" ] || nns+=("$nn")
    kv_of[$nn]+="${kv_of[$nn]:+ }${BASH_REMATCH[2]}=${BASH_REMATCH[3]}"
  done
  IFS=$'\n' nns=($(printf '%s\n' "${nns[@]}" | sort -n)); unset IFS
  for nn in "${nns[@]}"; do
    key="${kv_of[$nn]}"
    [ -n "${evs_of[$key]:-}" ] || order+=("$key")
    evs_of[$key]+=" $nn"
  done
  say "   $label"
  for key in "${order[@]}"; do
    printf '     %s: %s\n' "$(ev_ranges "${evs_of[$key]}")" "$key"
  done
}

# 실행 계획 — 화면에 보여주면서 run/plan.txt 에도 남긴다(모니터의 "작업 시작" 줄에서 Enter 로 다시 본다).
# 파이프(서브셸) 안에서 돌므로 여기서 정한 변수는 밖으로 안 나온다 — 실행 단계에서 스펙마다 다시 계산한다.
print_plan() {
hdr "실행 계획 (실행 폴더: $RUN_DIR)" 2>&1
say "vCenter        : ${VC_IP:-(미지정)} / 계정 $VC_ID"
say "호스트 등록     : main_conn -folderName=$ESXI_FOLDER (BM ${#BMS[@]}대 → vCenter '$ESXI_FOLDER' 위치, 이미 등록된 호스트는 통과, 도메인 없는 이름은 FQDN 조회${ESXI_DOMAIN:+ → 안 되면 .$ESXI_DOMAIN 붙임})"
say "포트그룹 생성   : $(wc -l < "$RUN_DIR/vswitch.txt")건 (vswitch_setting${TARGET_VSWITCH:+, 스위치 $TARGET_VSWITCH})"
k=0
for d in "${SPEC_ORDER[@]}"; do
  k=$((k + 1)); printf '%s' "${SPEC_BMS[$d]}" > "$RUN_DIR/worklist_$k.txt"
  # affinity_setting/lpage_setting 은 worklist 문자열을 그대로 VM 이름 접두어로 쓴다(vm_create 는 BM 이름의 . 앞부분만 씀).
  # BM 이 esxi-node-001.domain 형태면 VM 이름은 esxi-node-001ev01 이므로 이 두 도구에는 짧은 이름 목록을 따로 넘긴다.
  awk -F. '{print $1}' "$RUN_DIR/worklist_$k.txt" > "$RUN_DIR/vmbase_$k.txt"
  spec_lookup "$(basename "$d")" && build_flags "$LOOKUP_DIR" || die "${LOOKUP_ERR:-$FLAG_ERR}"
  say "${C_BLD}스펙 $k        : $(basename "$d") — BM $(grep -c . "$RUN_DIR/worklist_$k.txt")대 × VM ${CREATE_ARGS[0]#-vmCount=}대${C_RST}"
  print_ev_kv "vm_create" "${CREATE_ARGS[@]}"
  say "   power_setting    BM $(grep -c . "$RUN_DIR/worklist_$k.txt")대 → 고성능 전원 정책(이미 고성능이면 스킵)"
  say "   affinity_setting ${AFF_ARGS[*]}"
  if [ -n "$DEL_AFF_EVS$DEL_LP_EVS" ]; then
    say "   제외(스펙): affinity=${DEL_AFF_EVS:-(없음)} / lpage=${DEL_LP_EVS:-(없음)}"
  fi
  [ "${#LP_ARGS[@]}" -gt 0 ] && print_ev_kv "lpage_setting" "${LP_ARGS[@]}" || say "   lpage_setting: 스펙에 cores 가 없어 건너뜀"
  if [ "${#PCI_ARGS[@]}" -gt 0 ]; then
    print_ev_kv "pci_passthrough (패스스루 활성화·VM 연결·전원 ON — VM 은 켜 둠, lpage 다음)" "${PCI_ARGS[@]}"
  else
    say "   PCI 패스스루: 스펙에 pci-* 없음 — 건너뜀"
  fi
  # vm-param-check 는 ev01 의 cores/numa 가 필수라, 없으면 생성 뒤 스펙 체크(6단계)를 할 수 없다
  [ -n "$(exp_get "$LOOKUP_DIR" cores-ev01)" ] && [ -n "$(exp_get "$LOOKUP_DIR" numa-ev01)" ] \
    || warn "스펙 $(basename "$d") 에 ev01 cores/numa 가 없어 생성 뒤 vm-param-check 스펙 체크는 건너뜁니다 (VM 생성은 진행)."
  if [ "${#TAG_ARGS[@]}" -gt 0 ]; then say "   태그 설정(라이선스 다음): ${TAG_ARGS[*]}"; else say "   태그 설정: 스펙에 tag-* 없음 — 건너뜀"; fi
  print_affinity
done
say "어댑터 매핑     : $RUN_DIR/hostgroup.txt ($(wc -l < "$RUN_DIR/hostgroup.txt")건)"
say "MAC 수집       : mac_info → $RUN_DIR/mac_list.txt (VM이름 MAC IP. IP 는 VM 이름을 DNS 로 조회${MAC_DOMAIN:+ — 안 되면 .$MAC_DOMAIN 붙여 재조회}, 못 찾으면 -)"
say "라이선스 할당   : license_assign (BM ${#BMS[@]}대, 평가판 호스트만 — 선택이 필요하면 입력)"
}
print_plan 2>&1 | tee "$RUN_DIR/plan.txt" || exit 1

if [ "$DRY_RUN" -eq 1 ]; then say; info "-n 지정 — vCenter 를 변경하지 않고 여기서 종료합니다."; exit 0; fi

# 비밀번호: vCenter·ESXi 비밀번호를 한 번씩 입력받아 환경변수로 각 도구에 넘긴다(위에서 셸의 예전 값은 지웠다).
# 로그인 실패를 알아보는 문구(govmomi/vCenter 인증 오류). 같은 비밀번호로 다시 시도하지 않는다 — 계정이 잠길 수 있다.
AUTH_FAIL_RE='incorrect user name or password|Cannot complete login|InvalidLogin|NotAuthenticated|401 Unauthorized|account is locked|password has expired|password expired'
VC_AUTH_MSG="vCenter 비밀번호가 맞지 않습니다. 계정 비밀번호가 만료되었거나 잠기지 않았는지 vSphere Client 로 직접 로그인해 확인한 뒤 다시 실행하세요. (잘못된 비밀번호로 반복 실행하면 계정이 잠길 수 있습니다)"
ESXI_AUTH_MSG="ESXi 비밀번호가 맞지 않습니다. ESXi root 계정이 잠기지 않았는지(Host Client 로그인 또는 ESXi 셸에서 pam_tally2/faillock 확인) 확인한 뒤 다시 실행하세요."

# vc_login_check — vCenter 를 바꾸기 전에 읽기 전용으로 로그인만 확인한다.
# vm-param-check 를 빈 대상 목록(-f)으로 돌리면 로그인 → VM 이름 목록 조회만 하고 "체크 대상 VM이 없어 종료" 한다
# (-fix 없이는 아무것도 바꾸지 않는다). 로그인에 실패하면 "[<vCenter>] 접속 실패: ..." 줄을 찍고 종료코드 0 으로 끝나므로
# 종료코드가 아니라 그 줄로 판정한다. -specRoot 를 주는 것은 기대값 옵션 필수 검사를 건너뛰기 위해서다.
vc_login_check() {
  local log="$RUN_DIR/login_check.log" line
  printf '%s\n' "$VC_IP" > "$RUN_DIR/login_check_vcenter.txt"
  : > "$RUN_DIR/login_check_targets.txt"
  info "vCenter($VC_IP) 로그인 확인 중 (읽기 전용)..."
  VC_USER="$VC_ID" VC_PASS="$VC_PASSWORD" "$CHECK_BIN" -noColor -vcenterList="$RUN_DIR/login_check_vcenter.txt" \
    -f="$RUN_DIR/login_check_targets.txt" -specRoot="$SPEC_DIR" -yes -out="$RUN_DIR/login_check.csv" > "$log" 2>&1 < /dev/null
  line="$(grep -F "[$VC_IP] 접속 실패" "$log" | head -1)"
  if [ -n "$line" ]; then
    printf '%s\n' "$line" | grep -q -i -E "$AUTH_FAIL_RE" && die "$VC_AUTH_MSG"
    die "vCenter($VC_IP)에 접속하지 못했습니다(비밀번호 문제는 아닌 것으로 보입니다 — 주소·네트워크·인증서를 확인하세요): ${line#*접속 실패: } (자세한 내용: $log)"
  fi
  if grep -q -i -E "$AUTH_FAIL_RE" "$log"; then die "$VC_AUTH_MSG"; fi
  grep -q -F '체크 대상 VM이 없어 종료합니다' "$log" \
    || die "vCenter 로그인 확인이 끝나지 않았습니다 — $log 를 확인하세요: $(tail -1 "$log")"
  info "vCenter 로그인 확인 완료"
}

# auth_hint <로그> <단계 함수> — 실패한 단계의 로그에 로그인 실패 문구가 있으면 안내 메시지를 찍는다.
# 호스트 등록(main_conn)은 "등록 실패" 줄이면 ESXi, "vCenter 접속 실패" 줄이면 vCenter 비밀번호 문제로 본다.
auth_hint() {
  local log="$1" fn="$2"
  [ -f "$log" ] || return 0
  if [ "$fn" = step_bm_register ]; then
    if grep -F '등록 실패' "$log" | grep -q -i -E "$AUTH_FAIL_RE"; then printf '%s%s%s\n' "$C_RED" "$ESXI_AUTH_MSG" "$C_RST"; return 0; fi
    grep -F 'vCenter 접속 실패' "$log" | grep -q -i -E "$AUTH_FAIL_RE" && printf '%s%s%s\n' "$C_RED" "$VC_AUTH_MSG" "$C_RST"
    return 0
  fi
  strip_ansi "$log" | grep -q -i -E "$AUTH_FAIL_RE" && printf '%s%s%s\n' "$C_RED" "$VC_AUTH_MSG" "$C_RST"
  return 0
}

printf '%s 비밀번호: ' "$VC_ID" >&2; IFS= read -r -s VC_PASSWORD || die "입력이 끝났습니다."; echo >&2
[ -n "$VC_PASSWORD" ] || die "vCenter 비밀번호가 비어 있습니다."
export VC_PASSWORD
vc_login_check
printf 'ESXi %s 비밀번호 (BM 을 vCenter 에 등록할 때 사용): ' "$ESXI_ID" >&2; IFS= read -r -s ESXI_PASSWORD || die "입력이 끝났습니다."; echo >&2
[ -n "$ESXI_PASSWORD" ] || die "ESXi 비밀번호가 비어 있습니다."
export ESXI_PASSWORD
printf '\n'
ask_yn "실제 vCenter($VC_IP)에 BM 등록/포트그룹/VM 을 생성·변경합니다. 진행할까요?" || { say "취소했습니다. vCenter 는 변경하지 않았습니다."; exit 0; }

# ---------- 4) 실행 ----------
# 실행할 단계를 목록(STEP_*)으로 먼저 만들고, 모니터 모드와 기존(줄줄이) 모드가 같은 목록·같은 단계 함수를 쓴다.
# 단계 함수는 서브셸(백그라운드 또는 tee 파이프)에서 돌아 부모로 변수를 못 돌려주므로 파일로 넘긴다:
#   $STEP_NOTE — 그 단계의 요약 한 줄(없으면 로그 마지막 줄을 쓴다). "skip:<이유>" 면 [건너뜀].
#   check_fail / check_summary.txt — 스펙 체크 결과.
# 단계 출력은 run/logs/NN_<단계>.log, 전체는 run/run.log 에 순서대로 이어붙인다.
run() {
  local rc
  say; say "${C_DIM}\$ $*${C_RST}"
  "$@"; rc=$?
  [ "$rc" -eq 0 ] && return 0
  printf '%s[오류] 실패: %s (종료코드 %s) — 원인을 고친 뒤 다시 실행하면 이미 만든 포트그룹/VM 은 건너뜁니다.%s\n' "$C_RED" "$(basename "$1")" "$rc" "$C_RST" >&2
  return 1
}
cd "$RUN_DIR" || die "실행 폴더로 이동하지 못했습니다: $RUN_DIR"
CONC_ARG=(); [ -n "$CONC" ] && CONC_ARG=("-concurrency=$CONC")
DEL_AFF_ARG=(); [ "$DEL_AFFINITY" = 1 ] && DEL_AFF_ARG=(-del_affinity)
DEL_LP_ARG=(); [ "$DEL_LPAGE" = 1 ] && DEL_LP_ARG=(-del_lpage)
VSW_ARG=(); [ -n "$TARGET_VSWITCH" ] && VSW_ARG=("-targetVSwitch=$TARGET_VSWITCH")
MAC_ALL="mac_all.txt"; : > "$MAC_ALL"
rm -rf logs; mkdir -p logs; : > run.log; rm -f check_fail check_summary.txt mac_list.txt
STEP_NOTE="/dev/null"

note() { printf '%s\n' "$1" > "$STEP_NOTE"; }
# spec_flags <k> — k번째 스펙으로 CREATE_ARGS/AFF_ARGS/LP_ARGS/PCI_ARGS 를 채운다
spec_flags() {
  local d="${SPEC_ORDER[$(($1 - 1))]}"
  spec_lookup "$(basename "$d")" && build_flags "$LOOKUP_DIR" && return 0
  printf '%s[오류] %s%s\n' "$C_RED" "${LOOKUP_ERR:-$FLAG_ERR}" "$C_RST" >&2; return 1
}

# ---------- 단계 함수 ----------
# main_conn 은 일부 호스트 등록이 실패해도 종료코드 0 으로 끝나므로, ESXi 로그인 실패("등록 실패" 줄의 인증 오류)는
# 출력에서 찾아 실패로 멈춘다(같은 비밀번호로 다음 단계를 진행하지 않는다). 안내 메시지는 최종 요약(auth_hint)에서 낸다.
step_bm_register() {
  local rc
  printf '%s\n' "${BMS[@]}" > bm_all.txt
  run "$HERE/main_conn-source/main_conn" -vcTargetIP="$VC_IP" -id="$VC_ID" -folderName="$ESXI_FOLDER" -domain="$ESXI_DOMAIN" -worklistFile=bm_all.txt "${CONC_ARG[@]}" 2>&1 | tee main_conn_out.txt
  rc=${PIPESTATUS[0]}
  if grep -F '등록 실패' main_conn_out.txt | grep -q -i -E "$AUTH_FAIL_RE"; then
    printf '%s[오류] ESXi 로그인에 실패한 호스트가 있어 멈춥니다.%s\n' "$C_RED" "$C_RST" >&2
    note "ESXi 비밀번호가 맞지 않습니다 — 최종 요약의 안내 참고"
    return 1
  fi
  return "$rc"
}
step_vswitch() {
  [ -s vswitch.txt ] || { say "만들 포트그룹이 없어 건너뜁니다."; note "skip:만들 포트그룹 없음"; return 0; }
  run "$HERE/vswitch_setting-source/vswitch_setting" -vcTargetIP="$VC_IP" -id="$VC_ID" -worklistFile=vswitch.txt "${VSW_ARG[@]}" "${CONC_ARG[@]}"
}
step_vm_create() {
  spec_flags "$1" || return 1
  run "$HERE/vm_create-source/vm_create" -vcTargetIP="$VC_IP" -id="$VC_ID" -worklistFile="worklist_$1.txt" -mapFile=hostgroup.txt "${CREATE_ARGS[@]}"
}
# step_mac_info — mac_info 가 실행 폴더에 쓴 목록 파일(아래 raw — 바이너리가 정한 이름)을
# MAC_ALL 에 이어붙이고 지운다. 마지막 "MAC 목록 출력" 단계가 MAC_ALL 에서 VM이름·MAC·IP 만 잘라 낸다.
step_mac_info() {
  local raw="Provisioning_List_${VC_IP//./_}.txt"
  run "$HERE/mac_info-source/mac_info" -vcTargetIP="$VC_IP" -id="$VC_ID" -worklistFile="worklist_$1.txt" "${MAC_FIXED_ARGS[@]}" || return 1
  [ -f "$raw" ] || { warn "MAC 목록 파일을 찾지 못했습니다: $RUN_DIR/$raw"; return 0; }
  cat "$raw" >> "$MAC_ALL"
  rm -f "$raw"
}
step_power() {
  run "$HERE/power_setting-source/power_setting" -vcTargetIP="$VC_IP" -id="$VC_ID" -worklistFile="worklist_$1.txt" "${CONC_ARG[@]}"
}
step_affinity() {
  spec_flags "$1" || return 1
  run "$HERE/affinity_setting-source/affinity_setting" -vcTargetIP="$VC_IP" -id="$VC_ID" -worklistFile="vmbase_$1.txt" "${AFF_ARGS[@]}" "${DEL_AFF_ARG[@]}" "${CONC_ARG[@]}"
}
step_tag() { # 라이선스 할당 다음에 스펙마다 실행 — VM 사용자 지정 특성(DEPT_NAME/PURPOSE/VM_TYPE)
  spec_flags "$1" || return 1
  [ "${#TAG_ARGS[@]}" -gt 0 ] || { say "스펙에 tag-* 가 없어 태그 설정을 건너뜁니다."; note "skip:스펙에 tag-* 가 없음"; return 0; }
  [ -x "$HERE/tag_setting-source/tag_setting" ] || ensure_bin "$HERE/tag_setting-source/tag_setting" tag_setting
  run "$HERE/tag_setting-source/tag_setting" -vcTargetIP="$VC_IP" -id="$VC_ID" -hostListFile="vmbase_$1.txt" "${CREATE_ARGS[0]}" "${TAG_ARGS[@]}" && return 0
  # VM 은 이미 만들어졌으므로 태그 실패(대개 vCenter 에 사용자 지정 특성이 정의돼 있지 않음)는 경고만 하고 다음 단계로 간다.
  warn "태그 설정 일부 실패 — vCenter 에 사용자 지정 특성(DEPT_NAME/PURPOSE/VM_TYPE)이 정의돼 있는지 확인하세요 (로그 참고). 이후 단계는 계속합니다."
  note "일부 실패(경고) — 사용자 지정 특성 정의 확인, 로그 참고"
  return 0
}
step_lpage() {
  spec_flags "$1" || return 1
  [ "${#LP_ARGS[@]}" -gt 0 ] || { say "스펙에 cores 가 없어 lpage_setting 을 건너뜁니다."; note "skip:스펙에 cores 가 없음"; return 0; }
  run "$HERE/lpage_setting-source/lpage_setting" -vcTargetIP="$VC_IP" -id="$VC_ID" -worklistFile="vmbase_$1.txt" "${LP_ARGS[@]}" "${DEL_LP_ARG[@]}" "${CONC_ARG[@]}"
}
# step_pci — 스펙에 pci-evNN 이 있을 때만. 패스스루 활성화 + VM 에 장치 연결 + 전원 ON(켜 둠).
# 종료코드 3 = "호스트 재부팅 필요"만 있는 경우: 실패가 아니므로 전체 실행은 계속하고, 재부팅 뒤 이어하는 스크립트를 남긴다.
# (전체 vm_setup 을 다시 돌리면 이미 켜진 VM 을 affinity/lpage 단계가 다시 설정하므로 이어하기 경로가 아니다.)
step_pci() {
  spec_flags "$1" || return 1
  [ "${#PCI_ARGS[@]}" -gt 0 ] || { say "스펙에 pci-* 가 없어 PCI 패스스루를 건너뜁니다."; note "skip:스펙에 pci-* 가 없음"; return 0; }
  local cmd=("$HERE/pci_passthrough-source/pci_passthrough" -vcTargetIP="$VC_IP" -id="$VC_ID" -worklistFile="worklist_$1.txt" "${PCI_ARGS[@]}" "${CONC_ARG[@]}")
  local rc bms resume="$RUN_DIR/pci_resume_$1.sh"
  say; say "${C_DIM}\$ ${cmd[*]}${C_RST}"
  "${cmd[@]}" 2>&1 | tee "pci_out_$1.txt"; rc=${PIPESTATUS[0]}
  [ "$rc" -eq 0 ] && return 0
  if [ "$rc" -ne 3 ]; then
    printf '%s[오류] 실패: %s (종료코드 %s) — 원인을 고친 뒤 다시 실행하면 이미 연결·켜진 VM 은 건너뜁니다.%s\n' "$C_RED" "$(basename "${cmd[0]}")" "$rc" "$C_RST" >&2
    return 1
  fi
  bms="$(sed -n 's/^\[경고\] 호스트 재부팅 필요: \([^ ]*\).*/\1/p' "pci_out_$1.txt" | sort -u | paste -sd, -)"
  # 이어하기 스크립트 — 명령줄만 담고 비밀번호는 담지 않는다(VC_PASSWORD 가 비어 있으면 실행할 때 입력받는다).
  {
    printf '#!/usr/bin/env bash\n# vm_setup 이 만든 PCI 패스스루 이어하기 (스펙 %s). 재부팅이 필요했던 호스트를 재부팅한 뒤 실행한다.\n' "$1"
    printf '# 이미 연결·켜진 VM 은 건너뛰고 남은 것만 이어서 한다. 비밀번호는 저장하지 않는다.\n'
    printf 'cd %q || exit 1\n' "$RUN_DIR"
    printf 'if [ -z "${VC_PASSWORD:-}" ]; then printf "%%s 비밀번호: " %q >&2; IFS= read -r -s VC_PASSWORD; echo >&2; fi\n' "$VC_ID"
    printf 'export VC_PASSWORD\nexec'
    printf ' %q' "${cmd[@]}"; printf '\n'
  } > "$resume"
  chmod +x "$resume"
  warn "호스트 재부팅이 필요한 BM: ${bms:-(위 출력 참고)} — 그 호스트의 VM 은 아직 장치 연결·전원 ON 이 끝나지 않았습니다. 이후 단계는 계속합니다."
  warn "호스트 재부팅 후 bash $resume 로 이어서 진행하세요 (그때까지 스펙 체크의 PCI 항목은 FAIL 로 나올 수 있습니다)."
  note "재부팅 필요: ${bms:-BM} — 재부팅 후 bash $resume"
  return 0
}
# step_license — 모든 BM 대상 1회. 평가판 호스트가 있으면 license_assign 이 라이선스 번호를 표준입력으로 묻는다
# (라이선스가 1개여도 묻는다. q = 취소, 종료코드 0). 평가판 호스트가 없으면 묻지 않고 끝난다.
step_license() {
  local lic="$HERE/license_assign-source/license_assign"
  if [ -t 0 ]; then
    run "$lic" -vcTargetIP="$VC_IP" -id="$VC_ID" -worklistFile=license_worklist.txt
  else
    # 파이프·nohup 처럼 표준입력이 터미널이 아니면, 입력이 끝났을 때 license_assign 이 빈 입력을 "잘못된 번호"로
    # 보고 끝없이 다시 묻는다. 남은 입력 뒤에 q 를 붙여 취소로 끝나게 한다.
    { cat; printf 'q\n'; } | run "$lic" -vcTargetIP="$VC_IP" -id="$VC_ID" -worklistFile=license_worklist.txt
  fi
}
# ---------- 스펙 체크 (vm-param-check) ----------
# 방금 만든 VM 만, 이번에 쓴 스펙(-specFolder)으로 체크한다. 결과가 달라도 VM 은 이미 만들어졌으므로 실패로 치지 않는다.
chk() { # <색> <태그> <내용> — 화면(로그)과 check_summary.txt 에 한 줄
  printf '  %s[%s]%s %s\n' "$1" "$2" "$C_RST" "$3"
  printf '[%s] %s\n' "$2" "$3" >> check_summary.txt
}
step_check() {
  local k=0 d g bm n rc total fail=0 sumvm=0 sumfail=0 unfinished=0 skipped=0
  hdr "스펙 체크 — vm-param-check (실행한 스펙과 같은지)" 2>&1
  printf '%s\n' "$VC_IP" > vcenter_check.txt
  : > check_summary.txt; : > check_specs.txt
  # -del_lpage / -del_affinity 로 일부러 지웠으면 체크는 "그 값이 정말 없는지"를 본다(단독 체크 스크립트도 이 표시를 읽는다).
  local exp_args=(); rm -f check_del_lpage check_del_affinity
  if [ "$DEL_LPAGE" = 1 ]; then exp_args+=(-expectNoLpage); : > check_del_lpage; fi
  if [ "$DEL_AFFINITY" = 1 ]; then exp_args+=(-expectNoAffinity); : > check_del_affinity; fi
  for d in "${SPEC_ORDER[@]}"; do
    k=$((k + 1))
    spec_lookup "$(basename "$d")" || { printf '%s[오류] %s%s\n' "$C_RED" "$LOOKUP_ERR" "$C_RST" >&2; return 1; }
    if [ -z "$(exp_get "$LOOKUP_DIR" cores-ev01)" ] || [ -z "$(exp_get "$LOOKUP_DIR" numa-ev01)" ]; then
      chk "$C_YEL" 건너뜀 "스펙 $k $(basename "$d") — ev01 cores/numa 가 없어 vm-param-check 로 체크할 수 없습니다"
      skipped=$((skipped + 1))
      continue
    fi
    g="$(exp_get "$LOOKUP_DIR" groups)"
    : > "check_targets_$k.txt"
    while read -r bm; do
      [ -n "$bm" ] || continue
      for n in $(seq 1 "$g"); do vm_name "$bm" "$n" >> "check_targets_$k.txt"; echo >> "check_targets_$k.txt"; done
    done < "worklist_$k.txt"
    # 이번에 쓴 스펙 폴더와 그 대상 VM 목록을 남긴다 — 01.vm_setting_check_insert.sh 가 물어보지 않고 그대로 가져다 쓴다.
    printf '%s\t%s\n' "$(basename "$d")" "$RUN_DIR/check_targets_$k.txt" >> check_specs.txt
    VC_USER="$VC_ID" VC_PASS="$VC_PASSWORD" "$CHECK_BIN" -noColor -vcenterList=vcenter_check.txt -f="check_targets_$k.txt" \
      -specRoot="$SPEC_DIR" -specFolder="$(basename "$d")" -yes -onlyFail ${exp_args[@]+"${exp_args[@]}"} -out="check_$k.csv" > "check_$k.log" 2>&1 < /dev/null
    rc=$?
    total="$(sed -n 's/^총 \([0-9]*\)대 중 PASS \([0-9]*\)대, FAIL \([0-9]*\)대.*/\1 \2 \3/p' "check_$k.log" | tail -1)"
    if [ "$rc" -ne 0 ] || [ -z "$total" ]; then
      fail=1; unfinished=$((unfinished + 1)); warn "스펙 $k $(basename "$d"): 체크를 끝내지 못했습니다 (종료코드 $rc) — $RUN_DIR/check_$k.log"
      tail -3 "check_$k.log" | sed 's/^/     /' >&2
      printf '[미완료] 스펙 %s %s — 체크를 끝내지 못했습니다 (check_%s.log)\n' "$k" "$(basename "$d")" "$k" >> check_summary.txt
      continue
    fi
    set -- $total
    sumvm=$((sumvm + $1)); sumfail=$((sumfail + $3))
    if [ "$3" -eq 0 ]; then
      chk "$C_GRN" OK "스펙 $k $(basename "$d") — VM $1대 모두 설정값이 스펙과 동일"
    else
      fail=1
      chk "$C_YEL" FAIL "스펙 $k $(basename "$d") — 설정값이 스펙과 다른 VM $3대 (VM $1대 중 PASS $2 / FAIL $3)"
      grep -h '\[FAIL\]\|\[설정없음\]' "check_$k.log" | sed 's/: 기대값.*//' | sort | uniq -c | sort -rn | head -8 | sed 's/^/      /'
    fi
  done
  echo "$fail" > check_fail
  # 모니터 요약: FAIL 이 있으면 설정값에 FAIL 이 있다고, 전부 같으면 OK 로 보여준다.
  if [ "$unfinished" -gt 0 ]; then
    note "체크 미완료 ${unfinished}건 — check_<번호>.log 확인"
  elif [ "$sumfail" -gt 0 ]; then
    note "FAIL 있음 — 설정값이 스펙과 다른 VM ${sumfail}대 / 전체 ${sumvm}대 (check_<번호>.log)"
  elif [ "$sumvm" -gt 0 ]; then
    note "OK — 모든 VM ${sumvm}대의 설정값이 스펙과 동일"
  else
    note "skip:체크할 스펙 없음(${skipped}건 건너뜀)"
  fi
}
# ---------- MAC 목록 출력 → run/mac_list.txt (VM이름 MAC IP) ----------
# mac_info 는 스펙마다(MAC 조사 단계에서) 실행했고, step_mac_info 가 그 출력을 MAC_ALL 에 이어붙였다.
# resolve_mac_ips <파일> [도메인] — mac_info 목록의 IP 칸 "<VM이름>_DNS_AND_TOOLS_NOT_FOUND" 를 DNS·/etc/hosts(IPv4)로
# 조회한 IP 로 바꾼다. 이름 그대로 못 찾으면 "<VM이름>.<도메인>" 으로 한 번 더 찾고, 그래도 없으면 그 줄은 그대로 둔다.
# 결과는 전역 RESOLVED / UNRESOLVED 에 담는다.
resolve_mac_ips() {
  local f="$1" dom="${2-}" tmp line vm ip n=0 miss=0
  tmp="$(mktemp)"
  while IFS= read -r line || [ -n "$line" ]; do
    vm="$(awk '{print $4}' <<< "$line")"
    if [ -n "$vm" ] && [ "$(awk '{print $5}' <<< "$line")" = "${vm}_DNS_AND_TOOLS_NOT_FOUND" ]; then
      ip="$(getent ahostsv4 "$vm" 2>/dev/null | awk 'NR==1{print $1}')"
      [ -z "$ip" ] && [ -n "$dom" ] && ip="$(getent ahostsv4 "$vm.${dom#.}" 2>/dev/null | awk 'NR==1{print $1}')"
      if [ -n "$ip" ]; then line="$(awk -v ip="$ip" '{$5=ip}1' <<< "$line")"; n=$((n + 1)); else miss=$((miss + 1)); fi
    fi
    printf '%s\n' "$line" >> "$tmp"
  done < "$f"
  cat "$tmp" > "$f"; rm -f "$tmp"
  RESOLVED=$n; UNRESOLVED=$miss
}
# step_mac_list — MAC_ALL(mac_info 의 12칸 줄: 4번째 VM이름, 5번째 IP, 6번째 MAC)에서 3칸만 잘라 run/mac_list.txt 에 쓰고
# 화면에 보여준다. 파일에는 머리줄 없이 "VM이름 MAC IP" 만 적는다. IP 를 못 찾은 VM 은 IP 칸이 - 이다.
step_mac_list() {
  [ -s "$MAC_ALL" ] || { say "모은 MAC 목록이 없어 건너뜁니다."; note "skip:모은 MAC 목록 없음"; return 0; }
  hdr "MAC 목록" 2>&1
  resolve_mac_ips "$MAC_ALL" "$MAC_DOMAIN"
  awk '{ ip = $5; if (ip == "" || ip ~ /_DNS_AND_TOOLS_NOT_FOUND$/) ip = "-"; print $4, $6, ip }' "$MAC_ALL" > mac_list.txt
  info "IP 조회: 찾음 ${RESOLVED}줄 / 못 찾음 ${UNRESOLVED}줄 (못 찾은 VM 은 IP 칸이 -)"
  [ "$UNRESOLVED" -gt 0 ] && warn "IP 를 못 찾은 VM ${UNRESOLVED}대 — DNS/hosts 에 VM 이름을 등록하거나 맨 위 MAC_DOMAIN 을 확인하세요."
  print_mac_list
  info "MAC 목록 파일: $RUN_DIR/mac_list.txt (형식: VM이름 MAC IP)"
  note "$RUN_DIR/mac_list.txt ($(grep -c . mac_list.txt)줄)"
}
# print_mac_list — run/mac_list.txt 를 머리줄과 함께 칸을 맞춰 보여준다
print_mac_list() {
  awk 'BEGIN { printf "  %-30s %-19s %s\n", "VM이름", "MAC", "IP" } { printf "  %-30s %-19s %s\n", $1, $2, $3 }' "$RUN_DIR/mac_list.txt"
}

# ---------- 단계 목록 ----------
# STEP_KIND: start(작업 시작 — 실행 계획) / sep(구분선) / run(단계 함수 실행)
# STEP_TTY=1: 사용자 입력이 필요한 단계 — 모니터를 잠시 닫고 전경에서 실행한다.
# STEP_STATE: wait 대기 / run 진행 / done 완료 / fail 실패 / skip 건너뜀 / abort 중단 / cancel 취소
STEP_KIND=(); STEP_LABEL=(); STEP_FN=(); STEP_ARG=(); STEP_TTY=(); STEP_LOG=()
STEP_STATE=(); STEP_T0=(); STEP_DUR=(); STEP_SUM=()
add_step() { # <종류> <이름> [함수] [인자] [입력 필요=1]
  local i=${#STEP_KIND[@]}
  STEP_KIND[$i]="$1"; STEP_LABEL[$i]="$2"; STEP_FN[$i]="${3:-}"; STEP_ARG[$i]="${4:-}"; STEP_TTY[$i]="${5:-0}"
  STEP_STATE[$i]=wait; STEP_T0[$i]=0; STEP_DUR[$i]=0; STEP_SUM[$i]=""; STEP_LOG[$i]=""
  [ "$1" = run ] && STEP_LOG[$i]="logs/$(printf '%02d' "$i")_${3#step_}${4:+_$4}.log"
}
add_step start "작업 시작"
add_step run "호스트 등록" step_bm_register
add_step run "포트그룹 생성" step_vswitch
k=0
for d in "${SPEC_ORDER[@]}"; do
  k=$((k + 1))
  add_step sep "스펙 $k/${#SPEC_ORDER[@]}: $(basename "$d")"
  add_step run "VM 생성" step_vm_create "$k"
  add_step run "MAC 조사" step_mac_info "$k"
  add_step run "전원 고성능" step_power "$k"
  add_step run "affinity" step_affinity "$k"
  add_step run "lpage" step_lpage "$k"
  add_step run "PCI 패스스루" step_pci "$k"
done
add_step sep ""
add_step run "라이선스 할당" step_license "" 1
k=0
for d in "${SPEC_ORDER[@]}"; do
  k=$((k + 1))
  add_step run "태그 설정 (스펙 $k)" step_tag "$k"
done
add_step run "스펙 체크" step_check
add_step run "MAC 목록 출력" step_mac_list
STEP_LOG[0]="plan.txt"; STEP_STATE[0]=done
STEP_SUM[0]="(계획: 스펙 ${#SPEC_ORDER[@]}개, BM ${#BMS[@]}대, VM ${#VMS[@]}대)"
RUN_T0=$SECONDS; END_T=""; RESULT=""; FAIL_IDX=""; LIC_INT=0

fmt_dur() { # <초> — mm:ss (1시간 이상이면 h:mm:ss)
  if [ "$1" -ge 3600 ]; then printf '%d:%02d:%02d' $(($1 / 3600)) $(($1 % 3600 / 60)) $(($1 % 60))
  else printf '%02d:%02d' $(($1 / 60)) $(($1 % 60)); fi
}
strip_ansi() { sed -e 's/\x1b\[[0-9;?]*[A-Za-z]//g' -e 's/\r//g' "$@"; }
# last_line <로그> — 요약으로 쓸 마지막 의미 있는 줄(빈 줄, "$ 명령" 줄, 도구가 끝에 찍는 인사말·구분선 제외)
last_line() {
  [ -f "$1" ] || return 0
  tail -n 40 "$1" | strip_ansi | grep -v -e '^\$ ' -e '세션을 안전하게 종료' -e '완벽하게 주입되었습니다' -e '^[=-]*$' \
    | awk 'NF' | tail -1 | sed 's/^[[:space:]]*//'
}
# step_summary <번호> — 단계 요약. 포트그룹 생성은 호스트별 줄을 세어 "성공 / 스킵 / 실패" 로(접속 실패면 그 줄).
step_summary() {
  local log="${STEP_LOG[$1]}" s k f
  if [ "${STEP_FN[$1]}" = step_vswitch ] && [ -f "$log" ]; then
    # 호스트별 줄 "  -> [호스트] 성공:/스킵:", 실패 수는 도구가 끝에 찍는 "[에러] 실패 N건"(없는 호스트 등 포함)
    s=$(grep -c '^ *-> \[.*\] 성공:' "$log"); k=$(grep -c '^ *-> \[.*\] 스킵:' "$log")
    f=$(sed -n 's/^\[에러\] 실패 \([0-9]*\)건.*/\1/p' "$log" | tail -1)
    [ $((s + k + ${f:-0})) -gt 0 ] && { printf '성공 %s / 스킵 %s / 실패 %s' "$s" "$k" "${f:-0}"; return; }
  fi
  last_line "$log"
}
step_begin() {
  STEP_STATE[$1]=run; STEP_T0[$1]=$SECONDS
  STEP_NOTE="$RUN_DIR/${STEP_LOG[$1]%.log}.note"; rm -f "$STEP_NOTE"
}
step_end() { # <번호> <종료코드> — 상태·걸린 시간·요약을 정하고 로그를 run.log 에 이어붙인다
  local i=$1 rc=$2 v=""
  STEP_DUR[$i]=$((SECONDS - STEP_T0[$i]))
  [ -f "$STEP_NOTE" ] && v="$(head -1 "$STEP_NOTE")"
  if [ "${STEP_FN[$i]}" = step_license ] && { [ "$LIC_INT" = 1 ] || { [ "$rc" -eq 0 ] && grep -q '라이선스 할당 작업을 중단합니다' "${STEP_LOG[$i]}"; }; }; then
    STEP_STATE[$i]=cancel; v="취소 — 라이선스를 할당하지 않고 다음 단계로 넘어감"
  elif [ "$rc" -ne 0 ]; then STEP_STATE[$i]=fail; FAIL_IDX=$i
  elif [ "${v#skip:}" != "$v" ]; then STEP_STATE[$i]=skip; v="${v#skip:}"
  else STEP_STATE[$i]=done; fi
  [ -n "$v" ] || v="$(step_summary "$i")"
  STEP_SUM[$i]="${v#\[오류\] }"
  cat "${STEP_LOG[$i]}" >> run.log 2>/dev/null
}

# ---------- 기존(줄줄이) 모드 — 파이프 입력·nohup·cron 또는 VMSETUP_MONITOR=0 ----------
run_steps_plain() {
  local i rc
  for i in "${!STEP_KIND[@]}"; do
    case "${STEP_KIND[$i]}" in
      sep) [ -n "${STEP_LABEL[$i]}" ] && hdr "${STEP_LABEL[$i]}" 2>&1; continue ;;
      run) ;;
      *) continue ;;
    esac
    [ "${STEP_TTY[$i]}" = 1 ] && hdr "${STEP_LABEL[$i]}" 2>&1
    step_begin "$i"
    "${STEP_FN[$i]}" "${STEP_ARG[$i]}" 2>&1 | tee "${STEP_LOG[$i]}"; rc=${PIPESTATUS[0]}
    step_end "$i" "$rc"
    [ "${STEP_STATE[$i]}" = fail ] && return 1
  done
  return 0
}

# ---------- 모니터 모드 ----------
# /dev/tty(fd 5)에 대체 화면으로 그리고, 끝나면 원래 화면으로
# 돌아간다(스크롤백 오염 없음). Ctrl+C 는 0x03 키로도, 시그널(SIGINT)로도 올 수 있다 — bash 의 read -n 은 키를 기다리는
# 동안 터미널의 ISIG 를 다시 켜기 때문. 그래서 INT 를 trap 해서 키와 똑같이 센다. 백그라운드 단계는 set -m 으로 자기
# 프로세스 그룹에서 돌려 터미널의 SIGINT 가 도구에 가지 않게 한다(trap 때문에 서브셸의 SIGINT 가 기본 동작으로
# 돌아가서, 그냥 & 로 띄우면 한 번에 도구가 죽는 것을 시험에서 확인) → 5초 안에 3번 눌러야
# 실행 중인 도구(프로세스 그룹)를 끝내고 종료(종료코드 130).
E=$'\033'
MON_ON=0; BG_PID=""; MON_STTY=""; MON_CUR=0; MON_TOP=0; MON_VIEW=-1; MON_VTOP=0; MON_VFOLLOW=1; MON_H=10
MON_FOLLOW=1; MON_DONE=0; MON_CONFIRM=0; MON_MSG=""; MON_MSG_T=0; MON_CC=(); MON_LAST=""; MON_SIGINT=0

mon_enter() {
  stty -echo -icanon -isig min 1 time 0 <&5
  tput smcup >&5; tput civis >&5; printf '%s[?7l%s[H%s[2J' "$E" "$E" "$E" >&5   # 줄 자동 넘김 끔 → 긴 줄은 잘림
  MON_ON=1; MON_LAST=""
}
mon_leave() {
  [ "$MON_ON" = 1 ] || return 0
  printf '%s[?7h' "$E" >&5; tput cnorm >&5; tput rmcup >&5
  stty "$MON_STTY" <&5
  MON_ON=0
}
bg_kill() { [ -n "$BG_PID" ] && kill -TERM -- "-$BG_PID" 2>/dev/null; }   # 백그라운드 단계의 프로세스 그룹 전체
mon_cleanup() {
  bg_kill
  mon_leave
}

# mon_row <번호> — 홈 화면 한 줄을 MON_LINE 에. 고정폭(상태·시간) 칸을 앞에 두고 한글 이름·요약은 열 이동(CSI n G)으로 맞춘다.
mon_row() {
  local i=$1 mark=" " tag col t="" sum
  [ "$i" = "$MON_CUR" ] && mark="${C_BLD}>${C_RST}"
  if [ "$i" -ge "${#STEP_KIND[@]}" ]; then
    if [ "$MON_CONFIRM" = 1 ]; then sum="한 번 더 Enter 하면 종료합니다"; else sum="Enter 두 번 누르면 종료"; fi
    MON_LINE="$mark ${C_BLD}[종료]${C_RST}${E}[12G$sum"; return
  fi
  if [ "${STEP_KIND[$i]}" = sep ]; then
    MON_LINE="   ${C_DIM}──${STEP_LABEL[$i]:+ ${STEP_LABEL[$i]} ──}${C_RST}"; return
  fi
  case "${STEP_STATE[$i]}" in
    wait) tag=대기; col="$C_DIM" ;;  run) tag=진행; col="$C_CYN" ;;   done) tag=완료; col="$C_GRN" ;;
    fail) tag=실패; col="$C_RED" ;;  skip) tag=건너뜀; col="$C_YEL" ;; abort) tag=중단; col="$C_DIM" ;;
    cancel) tag=취소; col="$C_YEL" ;;
  esac
  sum="${STEP_SUM[$i]}"
  case "${STEP_STATE[$i]}" in
    run) t="$(fmt_dur $((SECONDS - STEP_T0[$i])))"; sum="$(step_summary "$i")" ;;
    wait) [ "${STEP_TTY[$i]}" = 1 ] && sum="(선택이 필요하면 모니터가 잠시 꺼집니다)" ;;
    abort) ;;
    *) t="$(fmt_dur "${STEP_DUR[$i]}")" ;;
  esac
  MON_LINE="$mark ${col}[$tag]${C_RST}${E}[12G$t${E}[19G${STEP_LABEL[$i]}${E}[37G$sum"
}

mon_draw_home() { # <줄 수> — 목록(커서를 따라 스크롤)
  local h=$1 n i out=""
  n=${#STEP_KIND[@]}; [ "$MON_DONE" = 1 ] && n=$((n + 1))
  [ "$MON_CUR" -lt "$MON_TOP" ] && MON_TOP=$MON_CUR
  [ "$MON_CUR" -ge $((MON_TOP + h)) ] && MON_TOP=$((MON_CUR - h + 1))
  for ((i = MON_TOP; i < MON_TOP + h; i++)); do
    [ "$i" -lt "$n" ] && { mon_row "$i"; out+="${E}[2K$MON_LINE"; }
    out+="${E}[K"$'\n'
  done
  MON_BODY="$out"
  MON_FOOT="↑↓ 이동   Enter 실행 결과 보기   Ctrl+C 3번(5초 안) 강제 종료"
}

mon_draw_view() { # <줄 수> — 선택한 단계의 로그(처음엔 맨 끝, 진행 중이면 계속 따라감)
  local h=$(($1 - 1)) i=$MON_VIEW log="${STEP_LOG[$MON_VIEW]}" total=0 maxtop out j
  local -a lines=()
  [ "$h" -lt 1 ] && h=1
  MON_H=$h
  mon_row "$i"; out="${E}[2K$MON_LINE${E}[K"$'\n'
  if [ -n "$log" ] && [ -f "$log" ]; then
    total=$(wc -l < "$log")
    maxtop=$((total - h)); [ "$maxtop" -lt 0 ] && maxtop=0
    if [ "$MON_VFOLLOW" = 1 ] || [ "$MON_VTOP" -ge "$maxtop" ]; then MON_VTOP=$maxtop; MON_VFOLLOW=1; fi
    [ "$MON_VTOP" -lt 0 ] && MON_VTOP=0
    mapfile -t lines < <(sed -n "$((MON_VTOP + 1)),$((MON_VTOP + h))p" "$log" | strip_ansi)
  else
    lines=("  (아직 실행하지 않았습니다)")
  fi
  for ((j = 0; j < h; j++)); do out+="${lines[$j]:-}${E}[K"$'\n'; done
  MON_BODY="$out"
  MON_FOOT="↑↓ PgUp/PgDn 스크롤   Enter 목록으로   ${log:-로그 없음} ($((total == 0 ? 0 : MON_VTOP + 1))-$((MON_VTOP + ${#lines[@]} < total ? MON_VTOP + ${#lines[@]} : total))/${total}줄)"
}

mon_draw() {
  local size rows cols bar el frame
  size="$(stty size <&5 2>/dev/null)"; rows=${size% *}; cols=${size#* }
  [[ "$rows" =~ ^[0-9]+$ ]] && [ "$rows" -ge 8 ] || rows=24
  [[ "$cols" =~ ^[0-9]+$ ]] && [ "$cols" -ge 40 ] || cols=80
  printf -v bar '%*s' $((cols - 2)) ''; bar=" ${bar// /─}"
  [ -n "$MON_MSG" ] && [ $((SECONDS - MON_MSG_T)) -ge 5 ] && MON_MSG=""
  if [ "$MON_VIEW" -ge 0 ]; then mon_draw_view $((rows - 5)); else mon_draw_home $((rows - 5)); fi
  el="$(fmt_dur $((${END_T:-$SECONDS} - RUN_T0)))"
  frame="${E}[H${E}[2K ${C_BLD}vm_setup — $VC_IP${C_RST}${E}[$((cols - 12))G경과 $el${E}[K"$'\n'
  frame+="$bar${E}[K"$'\n'"$MON_BODY$bar${E}[K"$'\n'" $MON_FOOT${E}[K"$'\n'" ${C_YEL}$MON_MSG${C_RST}${E}[K"
  [ "$frame" = "$MON_LAST" ] && return 0   # 바뀐 게 없으면 다시 그리지 않는다
  printf '%s' "$frame" >&5; MON_LAST="$frame"
}

# mon_key <대기 초> — 키 하나를 MON_KEY 에(up/down/pgup/pgdn/enter/ctrlc/other). 시간이 지나면 빈 값.
# 방향키는 ESC [ A/B (또는 ESC O A/B), PgUp/PgDn 은 ESC [ 5~ / 6~ 를 짧은 타임아웃으로 조립한다(bash 4.1 호환).
mon_key() {
  local c="" c2="" c3="" c4=""
  MON_KEY=""
  [ "$MON_SIGINT" = 1 ] && { MON_SIGINT=0; MON_KEY=ctrlc; return 0; }
  if ! IFS= read -rsn1 -d '' -t "$1" c <&5; then
    [ "$MON_SIGINT" = 1 ] && { MON_SIGINT=0; MON_KEY=ctrlc; }
    return 0
  fi
  case "$c" in
    $'\n'|$'\r') MON_KEY=enter ;;
    $'\x03') MON_KEY=ctrlc ;;
    k) MON_KEY=up ;;
    j) MON_KEY=down ;;
    $'\x1b')
      IFS= read -rsn1 -d '' -t 0.05 c2 <&5; IFS= read -rsn1 -d '' -t 0.05 c3 <&5
      case "$c2$c3" in
        '[A'|OA) MON_KEY=up ;;
        '[B'|OB) MON_KEY=down ;;
        '[5') IFS= read -rsn1 -d '' -t 0.05 c4 <&5; MON_KEY=pgup ;;
        '[6') IFS= read -rsn1 -d '' -t 0.05 c4 <&5; MON_KEY=pgdn ;;
        *) MON_KEY=other ;;
      esac ;;
    *) MON_KEY=other ;;
  esac
}

mon_move() { # <+1|-1> — 구분선 줄은 건너뛴다
  local i=$MON_CUR n=${#STEP_KIND[@]}
  [ "$MON_DONE" = 1 ] && n=$((n + 1))
  while :; do
    i=$((i + $1))
    { [ "$i" -lt 0 ] || [ "$i" -ge "$n" ]; } && return
    [ "${STEP_KIND[$i]:-end}" != sep ] && { MON_CUR=$i; return; }
  done
}

mon_ctrlc() {
  local t; local -a keep=()
  for t in "${MON_CC[@]}"; do [ $((SECONDS - t)) -lt 5 ] && keep+=("$t"); done
  keep+=("$SECONDS"); MON_CC=("${keep[@]}")
  [ "${#MON_CC[@]}" -ge 3 ] && mon_abort
  MON_MSG="Ctrl+C ${#MON_CC[@]}번 — 5초 안에 $((3 - ${#MON_CC[@]}))번 더 누르면 실행 중인 작업을 끝내고 종료합니다"; MON_MSG_T=$SECONDS
}

# mon_abort — Ctrl+C 3번: 실행 중인 도구를 끝내고 터미널을 복원한 뒤 요약을 남기고 종료코드 130.
mon_abort() {
  local i
  if [ -n "$BG_PID" ]; then bg_kill; wait "$BG_PID" 2>/dev/null; BG_PID=""; fi
  for i in "${!STEP_KIND[@]}"; do
    [ "${STEP_KIND[$i]}" = run ] || continue
    case "${STEP_STATE[$i]}" in
      run) STEP_STATE[$i]=abort; STEP_DUR[$i]=$((SECONDS - STEP_T0[$i])); STEP_SUM[$i]="Ctrl+C 로 중단"
           cat "${STEP_LOG[$i]}" >> run.log 2>/dev/null ;;
      wait) STEP_STATE[$i]=abort ;;
    esac
  done
  END_T=$SECONDS; RESULT=abort
  mon_leave
  print_final
  exit 130
}

# mon_handle — 방금 받은 키 처리. 반환 1 = [종료] 줄에서 Enter 두 번(모니터 끝)
mon_handle() {
  case "$MON_KEY" in
    "") return 0 ;;
    ctrlc) mon_ctrlc; return 0 ;;
  esac
  if [ "$MON_VIEW" -ge 0 ]; then
    case "$MON_KEY" in
      up)    MON_VFOLLOW=0; MON_VTOP=$((MON_VTOP - 1)) ;;
      down)  MON_VTOP=$((MON_VTOP + 1)) ;;
      pgup)  MON_VFOLLOW=0; MON_VTOP=$((MON_VTOP - MON_H)) ;;
      pgdn)  MON_VTOP=$((MON_VTOP + MON_H)) ;;
      enter) MON_VIEW=-1 ;;
    esac
    [ "$MON_VTOP" -lt 0 ] && MON_VTOP=0
    return 0
  fi
  case "$MON_KEY" in
    up|pgup)     MON_FOLLOW=0; MON_CONFIRM=0; mon_move -1 ;;
    down|pgdn)   MON_FOLLOW=0; MON_CONFIRM=0; mon_move 1 ;;
    enter)
      if [ "$MON_CUR" -ge "${#STEP_KIND[@]}" ]; then
        [ "$MON_CONFIRM" = 1 ] && return 1
        MON_CONFIRM=1
      else
        MON_VIEW=$MON_CUR; MON_VTOP=0; MON_VFOLLOW=1
      fi ;;
  esac
  return 0
}
mon_tick() { mon_draw; mon_key 0.5; mon_handle; }

run_steps_monitor() {
  local i j rc
  exec 5<>/dev/tty
  MON_STTY="$(stty -g <&5)"
  trap mon_cleanup EXIT
  trap 'exit 143' TERM HUP
  trap 'MON_SIGINT=1' INT
  mon_enter
  for i in "${!STEP_KIND[@]}"; do
    [ "${STEP_KIND[$i]}" = run ] || continue
    [ "$MON_FOLLOW" = 1 ] && MON_CUR=$i
    if [ "${STEP_TTY[$i]}" = 1 ]; then
      # 입력이 필요한 단계(라이선스): 모니터를 닫고 평소처럼 전경에서 실행 → 끝나면 모니터로 돌아간다.
      # 여기서는 터미널이 원래 모드라 Ctrl+C 가 시그널로 온다 — 도구만 끝내고 [취소]로 표시한 뒤 다음 단계로.
      mon_leave
      hdr "${STEP_LABEL[$i]} (모니터를 잠시 끕니다 — 끝나면 돌아갑니다)"
      step_begin "$i"
      LIC_INT=0; trap 'LIC_INT=1' INT
      "${STEP_FN[$i]}" "${STEP_ARG[$i]}" 2>&1 | tee "${STEP_LOG[$i]}"; rc=${PIPESTATUS[0]}
      trap 'MON_SIGINT=1' INT
      step_end "$i" "$rc"
      mon_enter
    else
      step_begin "$i"
      # 자기 프로세스 그룹으로 띄운다(위 설명) — 비대화형이라 작업 알림은 찍히지 않는다.
      # 안에서는 바로 set +m: 도구가 또 다른 그룹으로 갈라지지 않아야 bg_kill 한 번에 같이 끝난다.
      set -m
      { set +m; "${STEP_FN[$i]}" "${STEP_ARG[$i]}"; } > "${STEP_LOG[$i]}" 2>&1 < /dev/null &
      BG_PID=$!
      set +m
      while kill -0 "$BG_PID" 2>/dev/null; do mon_tick; done
      wait "$BG_PID"; rc=$?; BG_PID=""
      step_end "$i" "$rc"
    fi
    if [ "${STEP_STATE[$i]}" = fail ]; then
      for ((j = i + 1; j < ${#STEP_KIND[@]}; j++)); do [ "${STEP_KIND[$j]}" = run ] && STEP_STATE[$j]=abort; done
      MON_CUR=$i
      break
    fi
  done
  END_T=$SECONDS; MON_DONE=1
  if [ -n "$FAIL_IDX" ]; then RESULT=fail; else RESULT=done; MON_CUR=${#STEP_KIND[@]}; fi
  while mon_tick; do :; done
  mon_leave
}

# ---------- 최종 요약 (원래 화면 / 스크롤백에 남는 것) ----------
print_final() {
  local i lbl parts="" mac=""
  for i in "${!STEP_KIND[@]}"; do
    [ "${STEP_KIND[$i]}" = run ] || continue
    lbl="${STEP_LABEL[$i]}"; [ "${#SPEC_ORDER[@]}" -gt 1 ] && [ -n "${STEP_ARG[$i]}" ] && lbl+="[${STEP_ARG[$i]}]"
    case "${STEP_STATE[$i]}" in
      done)   parts+="${parts:+ / }$lbl $(fmt_dur "${STEP_DUR[$i]}")" ;;
      skip)   parts+="${parts:+ / }$lbl 건너뜀" ;;
      cancel) parts+="${parts:+ / }$lbl 취소" ;;
      fail)   parts+="${parts:+ / }$lbl 실패" ;;
      abort)  [ "$RESULT" = abort ] && [ "${STEP_DUR[$i]}" -gt 0 ] && parts+="${parts:+ / }$lbl 중단" ;;
    esac
    [ "${STEP_FN[$i]}" = step_mac_list ] &&[ "${STEP_STATE[$i]}" = done ] && mac="${STEP_SUM[$i]}"
  done
  case "$RESULT" in
    done)
      printf '\n%s[완료]%s VM 생성·설정을 마쳤습니다. (총 %s)\n' "$C_GRN$C_BLD" "$C_RST" "$(fmt_dur $((END_T - RUN_T0)))" ;;
    fail)
      i=$FAIL_IDX
      if [ "${MON_MODE:-0}" = 1 ]; then   # 기존 모드는 실패 메시지가 이미 화면에 있다
        printf '\n%s[오류] 실패: %s — 원인을 고친 뒤 다시 실행하면 이미 만든 포트그룹/VM 은 건너뜁니다.%s\n' "$C_RED" "${STEP_LABEL[$i]}" "$C_RST"
        strip_ansi "${STEP_LOG[$i]}" | awk 'NF' | tail -5 | sed 's/^/     /'
      fi
      auth_hint "${STEP_LOG[$i]}" "${STEP_FN[$i]}" ;;
    abort)
      printf '\n%s[중단]%s Ctrl+C 로 강제 종료했습니다 — 실행 중이던 도구를 끝냈습니다. (총 %s)\n' "$C_YEL$C_BLD" "$C_RST" "$(fmt_dur $((END_T - RUN_T0)))" ;;
  esac
  [ -n "$parts" ] && printf '  %s\n' "$parts"
  [ -s check_summary.txt ] && sed 's/^/  스펙 체크: /' check_summary.txt
  [ -n "$mac" ] && printf '  MAC 목록: %s\n' "$mac"
  # 모니터 모드에서는 MAC 목록이 단계 로그 안에만 있으므로 여기서 한 번 더 보여준다(기존 모드는 이미 화면에 있음)
  [ -n "$mac" ] && [ "${MON_MODE:-0}" = 1 ] && [ -s "$RUN_DIR/mac_list.txt" ] && print_mac_list
  printf '  단계별 로그: %s/logs/   전체 로그: %s/run.log\n' "$RUN_DIR" "$RUN_DIR"
  [ "$RESULT" = done ] || return 0
  if [ "$(cat check_fail 2>/dev/null)" = 1 ]; then
    cat <<EOF
  - 스펙과 다른 항목이 있습니다. 자세한 내용: $RUN_DIR/check_<번호>.log, check_<번호>.csv
    교정: (비밀번호를 먼저 넣는다: read -rs VC_PASS; export VC_PASS)
          cd $CHECK_DIR && VC_USER=$VC_ID ./vm-param-check -vcenterList=$RUN_DIR/vcenter_check.txt \\
          -f=$RUN_DIR/check_targets_<번호>.txt -specRoot=$SPEC_DIR -specFolder=<스펙 폴더> -yes -fix
    (lpage_setting 은 numa.vcpu.maxPerVirtualNode 를 기존 동작대로 쓰고, 스펙의 preferHT 는 vm_setup 이 설정하지 않으므로 -fix 로 맞춘다.)
EOF
  fi
  cat <<EOF
  - 만든 VM 의 포트그룹만 바꾸려면 nic_assign (비밀번호를 먼저 넣는다: read -rs VC_PASSWORD; export VC_PASSWORD):
    $HERE/nic_assign-source/nic_assign -vcTargetIP=$VC_IP -id=$VC_ID -mapFile=<VM 이름 포트그룹 목록>
EOF
}

# 모니터: 표준입력·표준에러가 둘 다 터미널이고 VMSETUP_MONITOR=0 이 아닐 때만. 아니면 지금처럼 줄줄이 출력한다.
MON_MODE=0
if [ -t 0 ] && [ -t 2 ] && [ "${VMSETUP_MONITOR:-1}" != 0 ] && command -v tput >/dev/null 2>&1 && { : <>/dev/tty; } 2>/dev/null; then
  MON_MODE=1
  run_steps_monitor
else
  if run_steps_plain; then RESULT=done; else RESULT=fail; fi
  END_T=$SECONDS
fi
print_final
[ "$RESULT" = done ] || exit 1
