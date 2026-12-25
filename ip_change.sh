#!/bin/bash
###############################################################################
# ip_change.sh — ip_change 엔진(bin/ip-change-engine_os8)을 감싸는 대화형 실행 스크립트
#
# 흐름
#   1. 작업 계정(user) 선택  : 메뉴 또는 환경변수 IPC_USER
#   2. 대상 목록 ${user}.txt  : "hostname 새IP" (없으면 양식을 만들어 주고 종료)
#   3. 점검(-check) -> "적용할까요? (y/N)" -> 적용 -> 결과 -> 이력(history) 기록
#      (-rollback 이면 점검 없이 대상 확인 -> y/N -> 되돌리기 -> 이력 기록)
#
# 이 스크립트도, 엔진도 노드의 설정 파일만 고칩니다. 네트워크/데몬을 재시작하거나
# 재부팅하지 않습니다.
#
# 자세한 사용법: ./ip_change.sh -h
###############################################################################

cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" || exit 1
script_dir=$PWD

# 계정 선택 메뉴 스크립트(info_mn.sh / info.sh)가 있는 폴더. 사용 환경에 맞게 채우십시오.
# 비워 두면 메뉴를 쓸 수 없으므로 환경변수 IPC_USER 로 계정을 지정해야 합니다.
user_route=""

HISTORY_FILE="LOG/ip_change_history.log"

if [[ -t 1 ]]; then
	C_CYAN=$'\033[36m'; C_RED=$'\033[31m'; C_YEL=$'\033[33m'; C_RST=$'\033[0m'
else
	C_CYAN=""; C_RED=""; C_YEL=""; C_RST=""
fi
log()  { printf '%s[%s] %s%s\n' "$C_CYAN" "$(date '+%F %T')" "$*" "$C_RST"; }
err()  { printf '%s%s%s\n' "$C_RED" "$*" "$C_RST" >&2; }
warn() { printf '%s%s%s\n' "$C_YEL" "$*" "$C_RST"; }

usage() {
	cat <<'EOF'
사용법: ./ip_change.sh [엔진 옵션...]

노드의 IP 설정 파일을 바꾸는 ip_change 엔진을 대화형으로 실행합니다.
(설정 파일만 고칩니다. 네트워크/데몬 재시작, 재부팅은 하지 않습니다.)

흐름
  1. 작업 계정 선택   메뉴(번호 입력) 또는 환경변수 IPC_USER
  2. ${user}.txt 읽기 스크립트와 같은 폴더의 대상 목록 ("hostname 새IP", 한 줄에 하나,
                      # 주석·빈 줄 가능). 없으면 양식을 만들고 "작성 후 다시 실행" 안내 후 종료
  3. 점검(-check) 결과를 보여 주고 "적용할까요? (y/N)" 를 물음
     (엔진이 먼저 새 IP 의 DNS 역방향 조회(PTR)를 수행해 이미 등록되었거나 확인 불가인 IP 를 알림)
  4. y 이면 적용 -> 결과 표 -> 이력 기록 -> 원복 방법 안내,  N 이면 "취소" 후 종료(이력 없음)
     (적용 단계에서 DNS 경고로 "계속할까요? [y/N]" 가 나오면 N 선택 시 아무것도 바꾸지 않고 중단, 이력 없음)
  -rollback 을 주면 점검·DNS 조회 없이 대상을 보여 주고 y/N 확인 후 되돌립니다.

파일
  ./${user}.txt                  대상 목록 (스크립트 폴더)
  LOG/${user}.log                화면에 나온 내용 전체(색상 코드 제거, 계속 이어 씀)
  LOG/ip_change_history.log      모든 계정이 같이 쓰는 이력. 적용/되돌리기 때마다 호스트당 한 줄
                                 (-check 는 기록하지 않음)
  ip_change_result_*.txt         엔진이 만드는 결과 파일(스크립트 폴더)

원복 방법 안내
  작업이 끝나면 항상 "원복 방법" 을 화면 끝에 출력합니다.
  - 적용 후: ./ip_change.sh -rollback (또는 IPC_USER=<계정> ./ip_change.sh -rollback), 호스트별 백업 STAMP,
    복원 대상(노드의 /var/lib/ip_change/backup/<STAMP>/ 설정 파일; 재부팅 때 적용, 지금 떠 있는 IP 는 안 바뀜).
    이미 새 IP 로 재부팅한 노드는 대상 목록의 hostname 이 지금 접속 가능한 새 IP 를 가리켜야 합니다.
  - 되돌리기 후: 다시 적용하려면 ./ip_change.sh 를 다시 실행
  - 취소(N)/점검만: 바뀐 것이 없어 원복할 내용 없음

이력 줄 형식
  2026-11-30 16:02:11 | user=kim | host=node01 | 10.0.0.5 -> 10.0.0.15 | OK
  - 마지막 칸은 엔진의 호스트별 결과(OK / OK (already) / WARN / FAIL).
    WARN, FAIL 은 엔진 비고가 "| note=..." 로 뒤에 붙습니다.
  - 접속 실패 등으로 실행되지 못한 호스트도 FAIL 로 한 줄 남깁니다(기존 IP 는 "-").
  - 되돌리기는 "| - -> - | ROLLBACK OK | STAMP=<복원한 백업>" 형태입니다(IP 방향은 엔진이 알려 주지 않아 "-").

엔진 옵션 (그대로 엔진에 넘깁니다)
  -p              키 인증이 안 되는 노드의 SSH 패스워드를 물음
                  주의: 점검과 적용을 각각 실행하므로 패스워드를 두 번 물을 수 있습니다.
  -ignore-dns     DNS 사전 조회에서 등록됨/확인 불가 IP 가 있어도 경고만 보이고 묻지 않고 진행
  -fix-gateway    예전 게이트웨이가 남은 파일도 묻지 않고 고침
  -bond-mode X    새로 만드는 bond 모드 (active-backup 또는 lacp)
  -gossh <경로>   gossh 실행 파일 경로
  -rollback       변경을 되돌림
  -check          점검만 하고 끝냄 (적용 질문·이력 없음)
  엔진 옵션 상세: bin/ip-change-engine_os8 -h
  (대상 목록 파일은 스크립트가 알아서 넘기므로 따로 쓰지 마십시오.)

환경변수
  IPC_USER     작업 계정(영문/숫자/. _ -). 주면 메뉴를 건너뜀. 값이 잘못되면 경고 후 메뉴로 진행
  IPC_ENGINE   엔진 실행 파일 경로 (기본 bin/ip-change-engine_os8, 없으면 ./ip-change-engine_os8)

예
  ./ip_change.sh                       메뉴로 계정 선택 -> 점검 -> y/N -> 적용
  IPC_USER=kim ./ip_change.sh          kim.txt 로 바로 진행
  IPC_USER=kim ./ip_change.sh -p       패스워드가 필요한 노드가 있을 때
  IPC_USER=kim ./ip_change.sh -check   점검만
  IPC_USER=kim ./ip_change.sh -rollback
EOF
}

###############################################################################
# 인자 훑기 (엔진 옵션은 그대로 보관)
###############################################################################
ARGS=("$@")
ARGSTR=""; [[ $# -gt 0 ]] && ARGSTR=" $*"
ROLLBACK=0
CHECK_ONLY=0
for a in "$@"; do
	case "$a" in
		-h|-help|--help) usage; exit 0 ;;
		-rollback|--rollback) ROLLBACK=1 ;;
		-check|--check) CHECK_ONLY=1 ;;
	esac
done

###############################################################################
# 엔진 찾기
###############################################################################
if [[ -n ${IPC_ENGINE:-} ]]; then
	ENGINE=$IPC_ENGINE
elif [[ -f "$script_dir/bin/ip-change-engine_os8" ]]; then
	ENGINE="$script_dir/bin/ip-change-engine_os8"
else
	ENGINE="$script_dir/ip-change-engine_os8"
fi
if [[ ! -f $ENGINE ]]; then
	err "[X] 엔진을 찾을 수 없습니다: $ENGINE"
	err "    bin/ip-change-engine_os8 를 두거나 IPC_ENGINE=<경로> 로 지정하십시오."
	exit 1
fi
if [[ ! -x $ENGINE ]]; then
	err "[X] 엔진에 실행 권한이 없습니다: $ENGINE  (chmod +x 하십시오)"
	exit 1
fi

###############################################################################
# 작업 계정 선택
###############################################################################
user() {
	user=""
	if [[ -n ${IPC_USER:-} && $IPC_USER =~ ^[A-Za-z0-9._-]+$ ]]; then
		user=$IPC_USER
		echo "user : ${user} (IPC_USER)"
		return 0
	fi
	[[ -n ${IPC_USER:-} ]] && warn "[!] IPC_USER 가 올바르지 않아 메뉴로 진행합니다"
	if [[ -z $user_route || ! -f $user_route/info_mn.sh || ! -f $user_route/info.sh ]]; then
		err "[X] 계정 선택 메뉴를 쓸 수 없습니다. (user_route='${user_route}')"
		err "    IPC_USER=<계정> ./ip_change.sh 로 지정하거나, 스크립트 위쪽의 user_route 를 채우십시오."
		return 1
	fi
	bash "$user_route/info_mn.sh"
	read -r -p "Input Number: " user_choice
	user=$(bash "$user_route/info.sh" "$user_choice")
}
user
[[ -z $user ]] && { err "[X] user 값이 없습니다 (user 함수 확인)"; exit 1; }
if [[ ! $user =~ ^[A-Za-z0-9._-]+$ ]]; then
	err "[X] user 값이 올바르지 않습니다: '${user}' (영문/숫자/. _ - 만 허용)"
	exit 1
fi

###############################################################################
# 화면 출력을 LOG/${user}.log 에도 남김 (파일에는 색상 코드 제거)
###############################################################################
mkdir -p LOG || { err "[X] LOG 폴더를 만들 수 없습니다"; exit 1; }
LOGFILE="LOG/${user}.log"
exec > >(tee >(sed -u -E 's/\x1b\[[0-9;?]*[A-Za-z]//g' >>"$LOGFILE")) 2>&1
# tee 가 남은 출력을 다 내보낼 시간을 조금 줌 (exit 직전에 실행)
trap 'sleep 0.5' EXIT

echo
log "ip_change.sh 시작  user=${user}  엔진=${ENGINE}"
[[ $ROLLBACK -eq 1 ]] && log "모드: 되돌리기(-rollback)"
[[ $CHECK_ONLY -eq 1 ]] && log "모드: 점검만(-check)"

###############################################################################
# 대상 목록 ${user}.txt
###############################################################################
TARGET="${user}.txt"

make_template() {
	cat > "$TARGET" <<EOF
# ${user} 작업 대상 목록  (ip_change.sh 가 읽는 파일)
#
# 형식: <hostname> <새 IP>      공백으로 구분, 한 줄에 하나
#   - hostname 은 노드에서 hostname 명령으로 나오는 이름과 같아야 합니다.
#   - 새 IP 는 IPv4 (예: 10.0.0.15). 게이트웨이는 새 IP 의 마지막 자리를 1 로 바꾼 값입니다.
#   - '#' 로 시작하는 줄과 빈 줄은 무시합니다.
#   - 같은 hostname 을 두 번 쓰면 안 됩니다.
#   - -rollback(되돌리기) 때는 hostname 만 써도 됩니다.
#
# 예)
# node01 10.0.0.15
# node02 10.0.0.16

EOF
}

T_HOST=(); T_IP=(); UNDO_INFO=()
# load_targets: 0=정상, 1=유효한 줄 없음, 2=형식 오류(오류 줄을 화면에 보임)
load_targets() {
	T_HOST=(); T_IP=()
	local -A seen=()
	local line lineno=0 nbad=0 n ip ok o
	local -a flds
	while IFS= read -r line || [[ -n $line ]]; do
		lineno=$((lineno + 1))
		line=${line%$'\r'}
		line="${line#"${line%%[![:space:]]*}"}"
		line="${line%"${line##*[![:space:]]}"}"
		[[ -z $line || $line == \#* ]] && continue
		read -r -a flds <<<"$line"
		n=${#flds[@]}
		if [[ $n -ne 2 && ( $ROLLBACK -ne 1 || $n -ne 1 ) ]]; then
			err "  ${lineno}행: '${line}'  -> \"hostname 새IP\" 형식이 아닙니다 (칸 ${n}개)"
			nbad=$((nbad + 1)); continue
		fi
		if [[ ! ${flds[0]} =~ ^[A-Za-z0-9._-]+$ ]]; then
			err "  ${lineno}행: '${line}'  -> hostname 이 올바르지 않습니다"
			nbad=$((nbad + 1)); continue
		fi
		ip="-"
		if [[ $n -eq 2 ]]; then
			ip=${flds[1]}; ok=1
			if [[ $ip =~ ^([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})$ ]]; then
				for o in "${BASH_REMATCH[@]:1}"; do ((10#$o > 255)) && ok=0; done
			else
				ok=0
			fi
			if [[ $ok -ne 1 ]]; then
				err "  ${lineno}행: '${line}'  -> 유효한 IPv4 가 아닙니다: ${ip}"
				nbad=$((nbad + 1)); continue
			fi
		fi
		if [[ -n ${seen[${flds[0]}]:-} ]]; then
			err "  ${lineno}행: '${line}'  -> hostname '${flds[0]}' 이 중복됩니다 (${seen[${flds[0]}]}행과 같음)"
			nbad=$((nbad + 1)); continue
		fi
		seen[${flds[0]}]=$lineno
		T_HOST+=("${flds[0]}"); T_IP+=("$ip")
	done < "$TARGET"
	[[ $nbad -gt 0 ]] && return 2
	[[ ${#T_HOST[@]} -eq 0 ]] && return 1
	return 0
}

if [[ ! -f $TARGET ]]; then
	make_template
	warn "[!] ${TARGET} 가 없어 양식을 만들었습니다: ${script_dir}/${TARGET}"
	warn "    파일을 열어 \"hostname 새IP\" 를 한 줄에 하나씩 작성한 뒤 다시 실행하십시오. (작성 후 다시 실행)"
	exit 1
fi
load_targets
rc=$?
if [[ $rc -eq 2 ]]; then
	err "[X] ${TARGET} 에 형식 오류가 있습니다. 위 줄을 고친 뒤 다시 실행하십시오."
	exit 1
elif [[ $rc -eq 1 ]]; then
	warn "[!] ${TARGET} 에 유효한 대상 줄이 없습니다. \"hostname 새IP\" 를 작성한 뒤 다시 실행하십시오. (작성 후 다시 실행)"
	exit 1
fi

echo
log "대상 목록: ${script_dir}/${TARGET}  (${#T_HOST[@]}대)"
printf '  %-6s %-28s %s\n' "번호" "hostname" "새 IP"
for i in "${!T_HOST[@]}"; do
	printf '  %-6s %-28s %s\n' "$((i + 1))" "${T_HOST[$i]}" "${T_IP[$i]}"
done
echo

###############################################################################
# 공통 함수
###############################################################################
# 질문은 /dev/tty 에서 읽는다 (stdout 이 tee 로 가도 동작). 터미널이 없으면 stdin.
ask_yn() {
	local ans=""
	printf '%s ' "$1"
	if ( : </dev/tty ) 2>/dev/null; then
		read -r ans </dev/tty || ans=""
	else
		read -r ans || ans=""
	fi
	echo "(입력: ${ans:-N})"
	[[ $ans == y || $ans == Y || $ans == yes || $ans == YES ]]
}

# 엔진 실행: 출력은 화면과 파일($1)에 같이 보냄. 표준입력은 그대로 터미널
# (엔진의 게이트웨이 y/N 질문, -p 패스워드 입력이 동작하도록).
# 엔진 종료 코드를 돌려줌.
run_engine() {
	local out=$1; shift
	"$ENGINE" "$@" 2>&1 | tee "$out"
	return "${PIPESTATUS[0]}"
}

# 엔진 출력에서 첫 번째 결과 표만 뽑아 한 줄에 한 행, 칸은 \037 로 이어 출력
table_rows() {
	awk '
	function trim(s) { gsub(/^[ \t]+|[ \t]+$/, "", s); return s }
	/^hostname +\|/ { hdr = 1; next }
	hdr && !body && /^-+$/ { body = 1; next }
	body && /^[ \t]*$/ { exit }
	body {
		n = split($0, a, / \| /)
		line = ""
		for (i = 1; i <= n; i++) line = line (i > 1 ? "\037" : "") trim(a[i])
		print line
	}' "$1"
}

# 이력 기록: $1=엔진 출력 파일, $2=apply|rollback
record_history() {
	local outfile=$1 mode=$2 now h st c3 c5 c6 c8 i host line tmp
	local newip stt note dir
	local -A R_ST=() R_C3=() R_C5=() R_NOTE=()
	now=$(date '+%F %T')
	while IFS=$'\037' read -r h st c3 _ c5 c6 _ c8; do
		[[ -z $h ]] && continue
		R_ST[$h]=$st
		R_C3[$h]=$c3
		if [[ $mode == apply ]]; then
			R_C5[$h]=$c5; R_NOTE[$h]=$c8
		else
			R_NOTE[$h]=$c6
		fi
	done < <(table_rows "$outfile")

	tmp=$(mktemp) || return 1
	for i in "${!T_HOST[@]}"; do
		host=${T_HOST[$i]}
		newip=${T_IP[$i]}
		if [[ -z ${R_ST[$host]:-} ]]; then
			note="결과표에 없음(엔진 오류 또는 중단)"
			if [[ $mode == apply ]]; then
				line="${now} | user=${user} | host=${host} | - -> ${newip} | FAIL | note=${note}"
			else
				line="${now} | user=${user} | host=${host} | - -> - | ROLLBACK FAIL | note=${note}"
			fi
		elif [[ $mode == apply ]]; then
			stt=${R_ST[$host]}; note=${R_NOTE[$host]}
			dir=${R_C3[$host]}
			[[ $dir == "-" || -z $dir ]] && dir="- -> ${newip}"
			[[ $stt == OK && ${R_C5[$host]} == already ]] && stt="OK (already)"
			[[ $note =~ BACKUP=([0-9]+) ]] && UNDO_INFO+=("${host}: ${BASH_REMATCH[1]}")
			line="${now} | user=${user} | host=${host} | ${dir} | ${stt}"
			[[ $stt != OK* && -n $note ]] && line+=" | note=${note}"
		else
			stt=${R_ST[$host]}; note=${R_NOTE[$host]}
			line="${now} | user=${user} | host=${host} | - -> - | ROLLBACK ${stt} | STAMP=${R_C3[$host]:--}"
			[[ $stt != OK && -n $note ]] && line+=" | note=${note}"
		fi
		printf '%s\n' "$line" >>"$tmp"
	done

	if command -v flock >/dev/null 2>&1; then
		( flock -x 9; cat "$tmp" >&9 ) 9>>"$HISTORY_FILE"
	else
		cat "$tmp" >>"$HISTORY_FILE"
	fi
	echo
	log "이력 기록 (${HISTORY_FILE})"
	cat "$tmp"
	rm -f "$tmp"
}

# 원복 방법 안내: $1 = apply | rollback | cancel
print_undo() {
	local u
	echo
	log "원복 방법"
	case $1 in
	apply)
		echo "  이번 적용을 되돌리려면 (각 노드의 가장 최근 백업을 복원합니다):"
		echo "      ./ip_change.sh -rollback"
		echo "      IPC_USER=${user} ./ip_change.sh -rollback"
		echo "  특정 백업을 지정하려면: IPC_USER=${user} ./ip_change.sh -rollback -rollback-to <STAMP>"
		echo "  - 복원 대상: 노드의 /var/lib/ip_change/backup/<STAMP>/ 에 있는 설정 파일입니다."
		echo "  - 복원해도 설정 파일만 돌아갑니다. 지금 떠 있는 IP 는 바뀌지 않고, 재부팅(또는 네트워크 재시작) 때 적용됩니다."
		echo "  - 이미 새 IP 로 재부팅한 노드는 옛 IP 로 접속되지 않으므로, ${TARGET} 의 hostname 이"
		echo "    지금 접속 가능한 새 IP 를 가리켜야 합니다(/etc/hosts 또는 DNS 확인). 그 뒤 위 명령을 실행하십시오."
		if [[ ${#UNDO_INFO[@]} -gt 0 ]]; then
			echo "  이번 실행의 호스트별 백업 STAMP:"
			for u in "${UNDO_INFO[@]}"; do echo "      ${u}"; done
		else
			echo "  이번 실행에서 백업 STAMP 가 기록된 호스트가 없습니다(변경된 노드 없음)."
		fi
		;;
	rollback)
		echo "  되돌리기를 취소하고 다시 적용하려면 ./ip_change.sh 를 다시 실행하십시오"
		echo "  (IPC_USER=${user} ./ip_change.sh, 점검 후 y). 노드의 백업 디렉토리는 복원 뒤에도 남아 있습니다."
		echo "  복원된 설정 파일도 재부팅 때 적용되며, 지금 떠 있는 IP 는 바뀌지 않았습니다."
		;;
	cancel)
		echo "  취소했으므로 노드에 아무것도 바꾸지 않았습니다. 원복할 내용이 없습니다."
		;;
	esac
}

###############################################################################
# 실행
###############################################################################
OUT=$(mktemp) || { err "[X] 임시 파일을 만들 수 없습니다"; exit 1; }
trap 'rm -f "$OUT"; sleep 0.5' EXIT

if [[ $CHECK_ONLY -eq 1 ]]; then
	log "점검 실행: engine${ARGSTR} ${TARGET}"
	run_engine "$OUT" "${ARGS[@]}" "$TARGET"
	rc=$?
	log "점검 종료 (종료 코드 ${rc}) — 점검만 했으므로 이력은 남기지 않습니다."
	print_undo cancel
	exit "$rc"
fi

if [[ $ROLLBACK -eq 1 ]]; then
	warn "[!] 위 ${#T_HOST[@]}대를 각 노드의 가장 최근 백업(-rollback-to 지정 시 그 STAMP)으로 되돌립니다."
	if ! ask_yn "되돌릴까요? (y/N)"; then
		echo "취소"
		print_undo cancel
		exit 0
	fi
	log "되돌리기 실행: engine${ARGSTR} ${TARGET}"
	run_engine "$OUT" "${ARGS[@]}" "$TARGET"
	rc=$?
	record_history "$OUT" rollback
	log "되돌리기 종료 (종료 코드 ${rc})"
	print_undo rollback
	exit "$rc"
fi

log "1/2 점검 실행: engine -check${ARGSTR} ${TARGET}"
run_engine "$OUT" -check "${ARGS[@]}" "$TARGET"
rc=$?
if [[ $rc -ne 0 ]]; then
	warn "[!] 점검에서 문제가 있었습니다 (종료 코드 ${rc}). 위 표의 FAIL/WARN 을 확인하십시오."
fi
if grep -qE '^\[(경고|확인 불가)\] DNS ' "$OUT" 2>/dev/null; then
	warn "[!] DNS 사전 조회에서 이미 등록되었거나 확인 불가인 새 IP 가 있습니다. 위 DNS 경고를 확인하십시오."
fi
echo
if ! ask_yn "적용할까요? (y/N)"; then
	echo "취소"
	print_undo cancel
	exit 0
fi

log "2/2 적용 실행: engine${ARGSTR} ${TARGET}"
run_engine "$OUT" "${ARGS[@]}" "$TARGET"
rc=$?
if [[ $rc -eq 3 ]]; then
	log "적용 중단 (종료 코드 ${rc}) — DNS 사전 조회 확인에서 중단되어 노드에 아무것도 변경하지 않았습니다."
	print_undo cancel
	exit "$rc"
fi
record_history "$OUT" apply
log "적용 종료 (종료 코드 ${rc})"
print_undo apply
exit "$rc"
