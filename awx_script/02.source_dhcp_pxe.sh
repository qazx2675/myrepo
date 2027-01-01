#!/bin/bash
# AWX 인벤토리 소스 등록 / DHCP / PXE - yml 별 자동 반복 (인자: <yml>=<infra>,<os>,<boot>,<splunk> ...)
# -h / --help : 도움말만 출력하고 종료 (아래 작업은 시작하지 않음)
case "${1:-}" in
-h|--help)
cat <<'HELP_EOF'
AWX 서버 등록 2단계: 인벤토리 소스 등록(invsync), DHCP, PXE (보통 01 이 실행)

사용법: bash 02.source_dhcp_pxe.sh [user] [yml 인자 ...]
        bash 02.source_dhcp_pxe.sh -h       (이 도움말)

인자:
  user           user 이름 (.txt 제외). 없으면 물어봄
  yml 인자       <yml>=<infra>,<os>,<boot>,<splunk> 형식, yml 마다 하나씩
                 끝에 ,<분류> 를 붙일 수 있음
                 os 는 여기 값 대신 실행 중 고른 OS 버전을 사용
  --all=<yml>    전체 호스트 yml. yml 이 2개 이상이고 모두 성공하면
                 마지막에 invsync 만 실행

그냥 실행하면: user 와 yml 파일명을 물은 뒤 invsync, dhcp, pxe 를 차례로
  실제 실행합니다. yml 인자를 주면 OS 버전과 옵션 확인(Y/N)을 묻습니다.
  dhcp 와 pxe 는 한쪽이 실패해도 다른 쪽은 끝까지 실행합니다.

dhcp 데몬 재시작만 실패한 경우: DHCP 서버에 접속해 데몬과 등록을 확인하고,
  정상이면 그대로 진행, 아니면 조치를 기다렸다가 Y 를 입력하면 진행합니다.

준비: 이 스크립트와 같은 폴더의 awxkit/ (invsync.sh, dhcp.sh, pxe.sh)

환경변수 (선택, yml 인자를 준 경우에만 적용. NO_COLOR 는 항상):
  AWX_AUTO=1     AWX_AUTO_OS 값으로 질문 없이 진행
  AWX_AUTO_OS    2024, 2025, 2026, 2026-OPC_MDP, 2026-ECAD_TCAD, default
  AWX_CHECK      y 또는 n. 파티션 확인 (AWX_AUTO=1 이면 기본 n)
  NO_COLOR=1     색 없이 출력
HELP_EOF
exit 0 ;;
esac
# dhcp / pxe 가 서로 다른 infra 이름을 쓰는 경우의 치환: "표시infra:넘길값" (공백/쉼표 구분, 표시infra 는 대소문자 무시). 비우면 치환 없음
dhcp_infra_alias=""          # 예: "infra1:asdf"   → dhcp -infra asdf
pxe_infra_alias=""           # 예: "infra1:asdfl"  → pxe  -infra asdfl
# dhcp 가 "데몬 재시작" 에서만 실패했을 때 상태를 직접 확인할 DHCP 서버. 비우면 AWX 출력의 실패 줄(fatal: [서버])에 나온 이름으로 접속 (ssh 키)
dhcp_server=""               # 예: "dhcp01"  또는 infra 별로 "infra1:dhcp01 infra2:dhcp02"
dhcp_service="dhcpd"         # DHCP 서버의 systemd 서비스 이름
dhcp_wait=30                 # 데몬이 정상이 되기를 기다리며 다시 확인하는 시간(초). 동시에 쓰던 다른 작업의 재시작이 끝나기를 기다림
# (os6 재조사) 01 이 export 한 값을 쓴다. 02 단독 실행 때만 직접 채움. 하나라도 비면 재조사 생략 (파티션 확인에서 os8_mgmt 접속 불가 호스트를 os6_mgmt 에서 다시 확인)
os6_host=${os6_host:-}; os6_user=${os6_user:-}; os6_dir=${os6_dir:-}; os6_gossh=${os6_gossh:-}
# 파티션 확인에서 응답 없는 서버를 기다리는 시간(초): 새 결과가 이 시간 동안 없으면 남은 서버를 넘어간다. 남은 서버 50대마다 15초씩 더 기다림(접속 재시도 시간). 0 = 끝날 때까지 기다림
part_wait=30
# 치환 목록에서 infra 에 해당하는 값을 찾는다 (없으면 infra 그대로): map_infra "<목록>" "<infra>"
map_infra() {
	local p k v=${2,,}
	for p in ${1//,/ }; do
		k=${p%%:*}
		if [[ ${k,,} == "$v" && $p == *:* ]]; then echo "${p#*:}"; return; fi
	done
	echo "$2"
}

# pxe -os 값 변환: awxkit 은 숫자만으로 된 값(2024 등)을 "선택지 번호"로 해석하므로,
# conf 의 s4_osver_choices 에서 해당 값의 순번을 찾아 번호로 넘긴다 (숫자가 아니거나 conf/선택지가 없으면 그대로)
os_arg() {
	local v=$1 conf="" cand line item idx=0
	[[ $v =~ ^[0-9]+$ ]] || { echo "$v"; return; }
	for cand in "$awxdir/conf/${user}_setting.conf" "$HOME/.awxkit/${user}_setting.conf"; do
		[[ -f $cand ]] && { conf=$cand; break; }
	done
	[[ -n $conf ]] || { echo "$v"; return; }
	line=$(awk -F= '$1 ~ /^[[:space:]]*s4_osver_choices[[:space:]]*$/ { sub(/^[^=]*=/, ""); sub(/#.*/, ""); print; exit }' "$conf")
	for item in ${line//,/ }; do
		idx=$((idx + 1))
		if [[ $item == "$v" ]]; then echo "$idx"; return; fi
	done
	echo "$v"
}

# 색상: 터미널이거나 01 이 AWX_COLOR=1 로 넘겼을 때만 사용 (NO_COLOR 가 있으면 끔)
if [[ ( -t 1 && -z $NO_COLOR ) || $AWX_COLOR == 1 ]]; then
	ESC=$'\033'
	RED=$ESC'[31m'; GREEN=$ESC'[32m'; YELLOW=$ESC'[33m'; CYAN=$ESC'[36m'; BOLD=$ESC'[1m'; RST=$ESC'[0m'
else
	RED=""; GREEN=""; YELLOW=""; CYAN=""; BOLD=""; RST=""
fi
err() { echo "${RED}$*${RST}"; }
warn() { echo "${YELLOW}$*${RST}"; }

user=$1
[[ $# -gt 0 ]] && shift
if [[ -z $user ]]; then
	read -r -p ".txt를 제외한 user 입력 : " user
fi

awxdir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/awxkit"

# --all=<yml> : 전체 호스트 yml. 그룹 yml 이 2개 이상이고 모두 성공했을 때 마지막에 invsync 만 수행
all_yml=""; specs=()
for a in "$@"; do
	if [[ $a == --all=* ]]; then all_yml=${a#--all=}; else specs+=("$a"); fi
done
set -- "${specs[@]}"

# ---- dhcp 데몬 재시작 실패 확인 ----
# 여러 명이 동시에 등록하면 등록은 끝났는데 데몬 재시작만 실패로 나올 때가 있다. 그 경우에만 DHCP 서버의 실제 상태를 읽어(아무것도 바꾸지 않음)
# 정상이면 다음 단계로 넘어가고, 아니면 조치가 끝날 때까지 기다린다. 그 밖의 dhcp 실패는 종전처럼 실패로 둔다

# dhcp_fail_scan <dhcp 출력> : 재시작 실패면 첫 줄 "only"(실패가 그것뿐) 또는 "mixed"(다른 실패도 있음), 다음 줄부터 실패한 서버 이름. 아니면 출력 없음
dhcp_fail_scan() {
	sed $'s/\033\\[[0-9;]*m//g; s/\r$//' "$1" | awk -v svc="${dhcp_service%.service}" '
	function flush() { if (inb && !ign) { if (hit) { nhit++; if (host != "") hosts[host] = 1 } else other++ } inb = hit = ign = 0; host = "" }
	BEGIN {
		gsub(/[^A-Za-z0-9_-]/, ".", svc); e = "([^A-Za-z0-9_-]|$)"
		re = "Job for " svc "(.service)? (failed|cancell?ed)|Unable to (re)?start service " svc e "|systemctl status " svc e "|journalctl .*-[a-z]*u " svc e
	}
	{ line = $0; sub(/^[ \t]+/, "", line) }
	line ~ /^\.\.\.ignoring/ { ign = 1; flush(); next }
	line == "" || line ~ /^(TASK|PLAY|RUNNING HANDLER|NO MORE HOSTS|ok:|changed:|skipping:|included:|---)/ { flush() }
	line ~ /^(fatal|failed): \[/ {
		flush(); inb = 1; host = line
		sub(/^[a-z]+: \[/, "", host); sub(/\].*/, "", host); sub(/^.* -> /, "", host); sub(/\(.*/, "", host)   # [대상 -> 위임서버(IP)] 이면 위임서버
	}
	line ~ re { if (inb) hit = 1; else loose = 1 }
	line ~ /ok=[0-9]+.*unreachable=[0-9]+.*failed=[0-9]+/ {
		v = line; sub(/.*unreachable=/, "", v); sum += v + 0
		v = line; sub(/.*failed=/, "", v); sum += v + 0
	}
	END {
		flush()
		if (!nhit && !loose) exit
		# 출력은 마지막 30줄뿐이라, 요약(PLAY RECAP)의 실패 수가 더 많으면 화면에 안 보이는 다른 실패가 있는 것
		print ((other || sum > (nhit ? nhit : 1)) ? "mixed" : "only")
		for (h in hosts) print h
	}'
}

# dhcp_probe <서버> <등록돼 있어야 할 대수> : "<상태> <설명>" 한 줄
#  ok = 데몬 실행 중 + 이번 대상의 MAC 이 설정에 있음 + 데몬이 그 설정이 바뀐 뒤에 시작됨(새 등록을 읽음)
#  dead = 데몬이 실행 중이 아님 / noreg = 등록이 모자람 / stale = 등록 뒤 재시작이 안 됨 / unknown = 확인하지 못함
dhcp_probe() {
	local host=$1 need=$2 macs nmac out rc k v load="" state="" sub="" conf=0 found=0 late="" end=""
	[[ $host =~ ^[A-Za-z0-9_][A-Za-z0-9._@-]*$ ]] || { echo "unknown 접속할 DHCP 서버 이름을 알 수 없음 (02 맨 위 dhcp_server 에 지정)"; return; }
	macs=$(awk '{ m = tolower($6); gsub(/-/, ":", m); if (m ~ /^[0-9a-f:]+$/ && split(m, x, ":") == 6) print m }' "${user}.txt" 2>/dev/null | LC_ALL=C sort -u | paste -sd' ' -)
	nmac=$(wc -w <<< "$macs"); (( need <= nmac )) || need=$nmac
	out=$({ printf 'svc=%q\nmacs=%q\n' "$dhcp_service" "$macs"; cat <<'REMOTE'
p() { echo "DHCPCHK|$1|$2"; }
v() { systemctl show -p "$1" "$svc" 2>/dev/null | sed 's/^[^=]*=//'; }
p load "$(v LoadState)"; p state "$(v ActiveState)"; p sub "$(v SubState)"
t0=$(awk -v up="$(cut -d' ' -f1 /proc/uptime)" -v now="$(date +%s.%N)" -v m="$(v ExecMainStartTimestampMonotonic)" 'BEGIN { printf "%.2f", now - up + m / 1000000 }')
pid=$(v MainPID); main=""
[ "${pid:-0}" = 0 ] || main=$(tr '\0' '\n' < "/proc/$pid/cmdline" 2>/dev/null | awk 'f { print; exit } $0 == "-cf" { f = 1 }')
todo=("${main:-/etc/dhcp/dhcpd.conf}"); files=(); declare -A seen      # dhcpd.conf 와 그 안의 include 파일들
while [ "${#todo[@]}" -gt 0 ]; do
	f=${todo[0]}; todo=("${todo[@]:1}")
	[ -z "${seen[$f]}" ] || continue
	seen[$f]=1; [ -f "$f" ] && [ -r "$f" ] || continue
	files+=("$f")
	while IFS= read -r i; do todo+=("$i"); done < <(sed -n 's/^[[:space:]]*include[[:space:]]*"\([^"]*\)".*/\1/p' "$f")
done
p conf "${#files[@]}"
if [ "${#files[@]}" -gt 0 ]; then
	hits=$(awk -v macs="$macs" '
		function norm(m,   a, n, i, o) { n = split(m, a, ":"); o = ""; for (i = 1; i <= n; i++) o = o ":" (length(a[i]) < 2 ? "0" a[i] : a[i]); return o }
		BEGIN { n = split(macs, a, " "); for (i = 1; i <= n; i++) want[norm(a[i])] = 1 }
		{ sub(/#.*/, ""); l = tolower($0)
			while (match(l, /hardware[ \t]+ethernet[ \t]+[0-9a-f:]+/)) {
				m = substr(l, RSTART, RLENGTH); l = substr(l, RSTART + RLENGTH); sub(/.*[ \t]/, "", m); m = norm(m)
				if (!(m in want)) continue
				if (!(m in got)) { got[m] = 1; c++ }
				if (!(FILENAME in hf)) { hf[FILENAME] = 1; print "F" FILENAME }
			} }
		END { print "N" c + 0 }' "${files[@]}")
	p found "$(sed -n 's/^N//p' <<< "$hits")"
	while IFS= read -r f; do
		[ "$(stat -c %.2Y "$f" | awk -v t="$t0" '{ print ($1 > t + 0.5) }')" = 1 ] && p late "$f"
	done < <(sed -n 's/^F//p' <<< "$hits")
fi
p end 1
REMOTE
	} | timeout --foreground 40 ssh -o BatchMode=yes -o ConnectTimeout=10 "$host" bash -s 2>&1); rc=$?
	while IFS='|' read -r _ k v; do
		case $k in load) load=$v ;; state) state=$v ;; sub) sub=$v ;; conf) conf=$v ;; found) found=$v ;; late) late=$v ;; end) end=1 ;; esac
	done < <(grep '^DHCPCHK|' <<< "$out")
	if [[ -z $end ]]; then
		out=$(grep -v '^DHCPCHK|' <<< "$out" | grep . | tail -1)
		[[ $rc -eq 124 ]] && out="40초 안에 응답 없음"
		echo "unknown 서버에 접속해 확인하지 못함 (${out:-ssh rc=$rc})"
	elif [[ $load != loaded ]]; then echo "unknown 이 서버에 ${dhcp_service} 서비스가 없음 (02 맨 위 dhcp_server, dhcp_service 확인)"
	elif [[ $state != active || $sub != running ]]; then echo "dead 데몬이 실행 중이 아님 (${state}/${sub})"
	elif (( conf == 0 )); then echo "unknown 데몬은 실행 중이지만 설정 파일을 읽지 못해 등록은 확인 못 함"
	elif (( need == 0 )); then echo "unknown 데몬은 실행 중이지만 ${user}.txt 에 MAC 이 없어 등록은 확인 못 함"
	elif (( found < need )); then echo "noreg 데몬은 실행 중이지만 설정에 있는 대상 MAC 이 ${found}개뿐 (${need}개 이상이어야 함)"
	elif [[ -n $late ]]; then echo "stale 데몬은 실행 중이지만 등록된 뒤에 재시작되지 않음 (${late})"
	else echo "ok 데몬 실행 중, 등록 확인됨, 등록 뒤에 시작됨"
	fi
}

# dhcp_state <대수> <서버...> : 모든 서버를 확인해 dhcp_st(가장 나쁜 상태)와 dhcp_msg(서버별 설명)를 채운다
dhcp_state() {
	local need=$1 h r s; shift
	dhcp_st=ok; dhcp_msg=""
	for h in "$@"; do
		r=$(dhcp_probe "$h" "$need"); s=${r%% *}
		dhcp_msg+="${dhcp_msg:+$'\n'}${h:-DHCP 서버} : ${r#* }"
		case $s in
			dead) dhcp_st=dead ;;
			ok) ;;
			*) [[ $dhcp_st == dead ]] || dhcp_st=$s ;;
		esac
	done
}

# dhcp_recheck <dhcp 출력> <infra> <대수> : 0 = 다음 단계로 진행해도 됨, 1 = 실패로 둠
dhcp_recheck() {
	local scan kind p k a t0 shown tty=${AWX_TTY:-/dev/tty}; local -a hosts=()
	scan=$(dhcp_fail_scan "$1"); [[ -n $scan ]] || return 1
	kind=${scan%%$'\n'*}
	if [[ $kind == mixed ]]; then
		warn "[!] dhcp: ${dhcp_service} 재시작 실패 말고 다른 실패도 있어 실패로 둡니다 (위 출력 확인)"; return 1
	fi
	for p in ${dhcp_server//,/ }; do
		if [[ $p == *:* ]]; then k=${p%%:*}; [[ ${k,,} == "${2,,}" ]] && hosts+=("${p#*:}"); else hosts+=("$p"); fi
	done
	(( ${#hosts[@]} )) || mapfile -t hosts < <(tail -n +2 <<< "$scan" | LC_ALL=C sort)
	(( ${#hosts[@]} )) || hosts=("")
	warn "[!] dhcp: 실패한 것은 ${dhcp_service} 재시작뿐입니다. DHCP 서버의 실제 상태를 확인합니다 : ${hosts[*]:-이름 모름}"
	t0=$SECONDS
	while true; do
		dhcp_state "$3" "${hosts[@]}"
		[[ $dhcp_st == dead || $dhcp_st == stale ]] && (( SECONDS - t0 < dhcp_wait )) || break
		echo "  아직 정상이 아니라 5초 뒤 다시 확인합니다 ($((SECONDS - t0))/${dhcp_wait}초)"
		sleep 5
	done
	while true; do
		if [[ $dhcp_st == ok ]]; then echo "${GREEN}${dhcp_msg}${RST}"; echo "${GREEN}DHCP 가 정상이라 다음 단계로 진행합니다${RST}"; return 0; fi
		err "$dhcp_msg"; shown=$dhcp_st
		while true; do
			printf '%s' "${YELLOW}DHCP 서버 조치가 끝났습니까? (Y = 다시 확인하고 진행 | N = 실패로 두기) : ${RST}"
			# 입력이 없는 실행(stdin 이 닫힘)이면 터미널에서 직접 받는다
			if ! IFS= read -r a && ! { IFS= read -r a < "$tty"; } 2>/dev/null; then echo; err "[X] 답을 받을 수 없어 실패로 둡니다"; return 1; fi
			[[ $a == [YyNn] ]] && break
		done
		[[ $a == [Yy] ]] || return 1
		dhcp_state "$3" "${hosts[@]}"
		# 데몬이 꺼져 있으면 계속 기다린다. 그 밖에는 같은 내용을 보고도 Y 라고 했으면 사용자의 확인을 따른다
		if [[ $dhcp_st != ok && $dhcp_st != dead && $dhcp_st == "$shown" ]]; then
			warn "$dhcp_msg"; warn "[!] 직접 확인하셨으므로 다음 단계로 진행합니다"; return 0
		fi
	done
}
# yml 이름의 <N>ea 에서 대수 (없으면 1)
yml_cnt() { if [[ $1 =~ _([0-9]+)ea(\.|$) ]]; then echo "$((10#${BASH_REMATCH[1]}))"; else echo 1; fi; }

# 인자가 없으면 기존 방식(대화형 1개)으로 단독 실행
if [[ $# -eq 0 ]]; then
	ls -1 *.yml 2>/dev/null
	read -r -p "인벤토리 등록할 source yaml 파일 등록 : " yaml
	bash "$awxdir/invsync.sh" -user "${user}" -file "$yaml" || exit 1
	# dhcp 가 실패해도 pxe 는 실행하고, 종료코드만 1 로 남긴다
	dhcp_out=$(mktemp) || exit 1
	trap 'rm -f "$dhcp_out"' EXIT
	trap 'exit 130' INT
	trap 'exit 143' TERM
	rc=0
	bash "$awxdir/dhcp.sh" -user "${user}" 2>&1 | tee "$dhcp_out"
	if [[ ${PIPESTATUS[0]} -ne 0 ]] && ! dhcp_recheck "$dhcp_out" "" "$(yml_cnt "$yaml")"; then
		rc=1; err "[X] dhcp 실패 — pxe 는 그대로 실행합니다"
	fi
	bash "$awxdir/pxe.sh" -user "${user}" || rc=1
	exit "$rc"
fi

# 인자 파싱: <yml>=<infra>,<os>,<boot>,<splunk>
ymls=(); infras=(); oss=(); boots=(); splunks=(); tags=()
for spec in "$@"; do
	if [[ $spec != *=* ]]; then
		err "[X] 인자 형식 오류(<yml>=<infra>,<os>,<boot>,<splunk>): $spec"
		exit 1
	fi
	ymls+=("${spec%%=*}")
	IFS=, read -r f_infra f_os f_boot f_splunk f_tag <<< "${spec#*=}"
	infras+=("${f_infra,,}"); oss+=("$f_os"); boots+=("$f_boot"); splunks+=("$f_splunk"); tags+=("$f_tag")
done
total=${#ymls[@]}

# 옵션 확인표 (호스트 수는 yml 이름의 <N>ea 에서 추출)
print_table(){
	local i cnt
	echo "${BOLD}번호 | yml | infra | os | boot | splunk | 호스트 수 | 13번째${RST}"
	for ((i=0; i<total; i++)); do
		cnt="-"
		[[ ${ymls[i]} =~ _([0-9]+)ea(\.|$) ]] && cnt=${BASH_REMATCH[1]}
		echo "$((i+1)) | ${CYAN}${ymls[i]}${RST} | ${infras[i]} | ${oss[i]} | ${boots[i]} | ${splunks[i]} | $cnt | ${tags[i]:--}"
	done
}

# OS 버전 선택: 01 이 넘긴 os 값은 쓰지 않고 아래 선택지로 정한다 (옵션 확인표 출력 전에 질문)
os_choices=(2024 2025 2026 2026-OPC_MDP 2026-ECAD_TCAD)
default_os="2026-ECAD_TCAD"
# auto 모드(AWX_AUTO=1): AWX_AUTO_OS(선택지 중 하나 또는 default) 를 모든 yml 에 적용하고 옵션 확인도 Y 로 답한다. 선택지에 없으면 auto 를 끄고 직접 입력
auto_on=0
if [[ $AWX_AUTO == 1 ]]; then
	auto_os=$AWX_AUTO_OS
	[[ $auto_os == default ]] && auto_os=$default_os
	for c in "${os_choices[@]}"; do [[ $c == "$auto_os" ]] && auto_on=1; done
	if [[ $auto_on == 1 ]]; then default_os=$auto_os
	else warn "[!] AWX_AUTO_OS 값(${AWX_AUTO_OS})이 선택지(${os_choices[*]} default)에 없어 auto 를 끄고 직접 입력합니다"
	fi
fi
while true; do
	if [[ $auto_on == 1 ]]; then os_mode=1; echo "${BOLD}OS 버전 선택${RST} : ${default_os} (auto)"; break; fi
	echo "${BOLD}OS 버전 선택${RST}"
	echo "  ${CYAN}1${RST}) 기본값 (${default_os}) — 모든 yml 동일"
	echo "  ${CYAN}2${RST}) yml 별로 직접 선택"
	read -r -p "${YELLOW}번호 : ${RST}" os_mode || { err "[X] 입력이 끝났습니다"; exit 1; }
	[[ $os_mode == [12] ]] && break
done
if [[ $os_mode == 1 ]]; then
	for ((i=0; i<total; i++)); do oss[i]=$default_os; done
else
	for ((j=0; j<${#os_choices[@]}; j++)); do echo "  ${CYAN}$((j+1))${RST}) ${os_choices[j]}"; done
	for ((i=0; i<total; i++)); do
		while true; do
			read -r -p "${YELLOW}${ymls[i]}에 사용할 버전 : ${RST}" n || { err "[X] 입력이 끝났습니다"; exit 1; }
			[[ $n =~ ^[1-5]$ ]] && break
			warn "[!] 1~${#os_choices[@]} 중에서 선택하세요"
		done
		oss[i]=${os_choices[n-1]}
	done
fi

print_table
while true; do
	if [[ $auto_on == 1 ]]; then ok=Y; echo "${YELLOW}옵션이 맞습니까 (Y|N) : ${RST}${ok} (auto)"; break; fi
	read -r -p "${YELLOW}옵션이 맞습니까 (Y|N) : ${RST}" ok || { err "[X] 입력이 끝났습니다"; exit 1; }
	[[ $ok == [YyNn] ]] && break
done

# N 이면 yml 별로 값 재입력 (Enter = 현재값 유지) 후 확정
if [[ $ok == [Nn] ]]; then
	for ((i=0; i<total; i++)); do
		echo "[$((i+1))/$total] ${ymls[i]}"
		read -r -p "  infra [${infras[i]}] : " v; [[ -n $v ]] && infras[i]=${v,,}
		read -r -p "  os [${oss[i]}] : " v; [[ -n $v ]] && oss[i]=$v
		read -r -p "  boot [${boots[i]}] : " v; [[ -n $v ]] && boots[i]=$v
		read -r -p "  splunk [${splunks[i]}] : " v; [[ -n $v ]] && splunks[i]=$v
	done
	echo "${GREEN}옵션 확정${RST}"
	print_table
fi

# yml 별 순차 실행: invsync 후 dhcp 와 pxe 는 동시 실행하고, 둘 다 끝나야 다음 yml 로 진행
# (한 단계 실패 시 해당 yml 의 나머지는 건너뛰고 다음 yml 진행)
results=(); fail_cnt=0; ok=()
dhcp_done=0                  # 앞 yml 까지 dhcp 에 등록된 대수 (등록 확인에 사용)
# 임시 파일은 /tmp 바로 아래가 아니라 auto_setup 데이터 디렉터리의 tmp 에 (01 과 같음). 못 쓰면 /tmp
if [[ -z $TMPDIR ]]; then
	_t=${AUTO_SETUP_DIR:-/tmp/auto_setup}/tmp
	mkdir -p "$_t" 2>/dev/null; chmod 1777 "$_t" 2>/dev/null
	[[ -d $_t && -w $_t ]] && export TMPDIR=$_t
	unset _t
fi
outdir=$(mktemp -d)
part_pid=""                  # 파티션 확인에서 뒤로 돌린 gossh(또는 os6 재조사)
part_kill() { [[ -z $part_pid ]] || { pkill "-$1" -P "$part_pid"; kill "-$1" "$part_pid"; } 2>/dev/null; }   # <시그널> : 자식(ssh) 먼저, 그다음 본체
os6_tmp=()                   # os6 재조사용으로 공유 디렉터리에 만든 임시 파일 (종료 시 삭제)
trap 'part_kill TERM; rm -rf "$outdir"; for p in "${os6_tmp[@]}"; do [[ -n $p ]] && rm -f "$p" "$p"_*; done' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
for ((i=0; i<total; i++)); do
	yml=${ymls[i]}; infra=${infras[i]}; os=${oss[i]}; boot=${boots[i]}; splunk=${splunks[i]}
	echo "${BOLD}${CYAN}===== [$((i+1))/$total] $yml =====${RST}"
	if ! bash "$awxdir/invsync.sh" -user "${user}" -file "$yml"; then
		results+=("실패 (invsync) : $yml"); ((fail_cnt++)); continue
	fi
	dhcp_infra=$(map_infra "$dhcp_infra_alias" "$infra"); pxe_infra=$(map_infra "$pxe_infra_alias" "$infra")
	[[ $dhcp_infra == "$infra" ]] || echo "${YELLOW}[infra 치환] dhcp -infra $infra -> $dhcp_infra${RST}"
	[[ $pxe_infra == "$infra" ]] || echo "${YELLOW}[infra 치환] pxe -infra $infra -> $pxe_infra${RST}"
	pxe_os=$(os_arg "$os")
	[[ $pxe_os == "$os" ]] || echo "${YELLOW}[os 번호 변환] pxe -os $os -> $pxe_os (conf s4_osver_choices 순번)${RST}"
	# 동시 실행이라 프롬프트를 받을 수 없으므로 stdin 을 닫고, 출력은 끝난 뒤 순서대로 보여 줌
	bash "$awxdir/dhcp.sh" -user "${user}" -infra "$dhcp_infra" < /dev/null > "$outdir/dhcp.out" 2>&1 &
	dhcp_pid=$!
	bash "$awxdir/pxe.sh" -user "${user}" -infra "$pxe_infra" -os "$pxe_os" -boot "$boot" -splunk "$splunk" < /dev/null > "$outdir/pxe.out" 2>&1 &
	pxe_pid=$!
	dhcp_rc=0; pxe_rc=0
	wait "$dhcp_pid" || dhcp_rc=$?
	wait "$pxe_pid" || pxe_rc=$?
	echo "${CYAN}--- dhcp ---${RST}"; cat "$outdir/dhcp.out"
	echo "${CYAN}--- pxe ---${RST}"; cat "$outdir/pxe.out"
	# 데몬 재시작만 실패한 것이면 실제 상태를 확인하고, 정상이면(또는 조치가 끝나면) 성공으로 본다
	dhcp_note=""
	if [[ $dhcp_rc -ne 0 ]] && dhcp_recheck "$outdir/dhcp.out" "$infra" $((dhcp_done + $(yml_cnt "$yml"))); then
		dhcp_rc=0; dhcp_note=" (dhcp 재시작 실패 → 확인 후 진행)"
	fi
	[[ $dhcp_rc -ne 0 ]] || dhcp_done=$((dhcp_done + $(yml_cnt "$yml")))
	if [[ $dhcp_rc -ne 0 && $pxe_rc -ne 0 ]]; then
		results+=("실패 (dhcp, pxe) : $yml"); ((fail_cnt++)); continue
	elif [[ $dhcp_rc -ne 0 ]]; then
		results+=("실패 (dhcp) : $yml"); ((fail_cnt++)); continue
	elif [[ $pxe_rc -ne 0 ]]; then
		results+=("실패 (pxe) : $yml"); ((fail_cnt++)); continue
	fi
	results+=("성공 : $yml$dhcp_note"); ok[i]=1
done

# 그룹 yml 이 여러 개면, 모두 등록된 뒤 전체 yml 을 AWX 인벤토리 소스(1단계, invsync)까지만 적용해
# 인벤토리 호스트를 전체 대상으로 갱신한다 (그룹 yml 이 1개면 생략)
all_fail=0
if [[ -n $all_yml && $total -gt 1 ]]; then
	if [[ $fail_cnt -eq 0 ]]; then
		echo "${BOLD}${CYAN}===== 전체 호스트 인벤토리 소스 갱신 (invsync) : $all_yml =====${RST}"
		if bash "$awxdir/invsync.sh" -user "${user}" -file "$all_yml"; then
			results+=("성공 (전체 invsync) : $all_yml")
		else
			results+=("실패 (전체 invsync) : $all_yml"); all_fail=1
		fi
	else
		warn "[!] 실패한 yml 이 있어 전체 yml($all_yml) 인벤토리 소스 갱신은 건너뜁니다"
	fi
fi

echo "${BOLD}===== 요약 : 전체 $total / 성공 $((total - fail_cnt)) / 실패 $fail_cnt =====${RST}"
for r in "${results[@]}"; do
	if [[ $r == 성공* ]]; then echo "${GREEN}${r}${RST}"; else echo "${RED}${r}${RST}"; fi
done

# 최종 수량: On-premise=HPC, Cloud=SDS 로 표시하고 "구분 infra OS버전" 별로 합산 (성공한 yml 기준, 대수는 yml 이름의 <N>ea)
declare -A qty
sum=0
for ((i=0; i<total; i++)); do
	[[ -n ${ok[i]} ]] || continue
	[[ ${ymls[i]} =~ _([0-9]+)ea(\.|$) ]] || continue
	cnt=${BASH_REMATCH[1]}
	case ${splunks[i]} in
		On-premise) kind=HPC ;;
		Cloud) kind=SDS ;;
		*) kind=${splunks[i]} ;;
	esac
	key="$kind ${infras[i]} ${oss[i]}"
	qty[$key]=$(( ${qty[$key]:-0} + cnt )); sum=$((sum + cnt))
done
if [[ ${#qty[@]} -gt 0 ]]; then
	echo "${BOLD}===== 최종 수량 =====${RST}"
	while IFS= read -r key; do echo "$key : ${qty[$key]}대"; done < <(printf '%s\n' "${!qty[@]}" | LC_ALL=C sort)
	echo "합계 : ${sum}대"
fi


# 파티션 표준 확인: ${user}.txt 의 호스트에서 lsblk 를 읽어 표준 여부를 판정한다 (정보 출력만, 종료코드에 영향 없음)
#  표준 = 물리 파티션(LVM 아님), OS 디스크는 sda 또는 nvme0n1, /boot 또는 /boot/efi 500~512M, / 30G, /var 20G, swap 존재, /tmp(나머지)
#  이외의 마운트·파티션이 있으면 표준과 다른 파티션으로 보고한다 (용량은 lsblk 표시값 기준)
# os6_mgmt 재조사 공통 (01 의 같은 이름 함수와 동일 — 수정 시 01 도 함께 수정)
os6_enabled() { [[ -n $os6_host && -n $os6_user && -n $os6_dir && -n $os6_gossh ]]; }
os6_run() {   # <호스트목록파일> <gossh 명령> <stdout 저장파일> <stderr 저장파일>
	local hf=$1 cmd=$2 so=$3 se=$4 rh rr
	[[ -d $os6_dir ]] || { warn "[!] os6_dir 경로가 없습니다: $os6_dir"; return 1; }
	rh=$(mktemp "$os6_dir/.os6_hosts.XXXXXX") || return 1
	rr=$(mktemp "$os6_dir/.os6_run.XXXXXX") || { rm -f "$rh"; return 1; }
	os6_tmp+=("$rh" "$rr")
	cp "$hf" "$rh"
	printf '%q -script -w %q %q\n' "$os6_gossh" "$rh" "$cmd" > "$rr"
	chmod 644 "$rh" "$rr"
	ssh -o BatchMode=yes -o ConnectTimeout=10 "${os6_user}@${os6_host}" "bash $(printf '%q' "$rr")" < /dev/null > "$so" 2> "$se"
}
os6_failed() {   # <호스트목록파일> <stdout파일> <stderr파일> : stderr 에 나온 호스트 중 stdout 에 한 줄도 없는 호스트
	LC_ALL=C comm -23 \
		<(sed $'s/\033\\[[0-9;]*m//g' "$3" | sed -n 's/^\([^ :]*\): .*/\1/p' | LC_ALL=C sort -u | LC_ALL=C comm -12 - <(LC_ALL=C sort -u "$1")) \
		<(sed -n 's/^\([^ :]*\): .*/\1/p' "$2" | LC_ALL=C sort -u)
}

part_left() {   # <호스트목록파일> <stdout파일> : 아직 결과가 한 줄도 없는 호스트
	LC_ALL=C comm -23 <(LC_ALL=C sort -u "$1") <(sed -n 's/^\([^ :]*\): .*/\1/p' "$2" | LC_ALL=C sort -u)
}
# part_watch <호스트목록파일> <stdout파일> <INT|TERM> : part_pid 가 끝날 때까지 기다리고 그 종료코드를 돌려준다. 넘어간 서버가 있으면 124
#  5초가 넘으면 진행 상황을 10초마다 한 줄씩 보여 준다. 넘어갈 때 INT = gossh 에 SIGINT 2번(걸린 서버만 취소, 접속불가 재검증은 마침), TERM = 바로 종료
part_watch() {
	local hf=$1 so=$2 sig=$3 total left n last=0 t0=$SECONDS tnew=$SECONDS show=5 limit names stage=0 rc
	total=$(grep -c . "$hf")
	while kill -0 "$part_pid" 2>/dev/null; do
		if (( SECONDS - t0 < 5 )); then sleep 0.2; continue; fi
		part_left "$hf" "$so" > "$outdir/left"
		left=$(grep -c . "$outdir/left"); n=$((total - left))
		(( n == last )) || { last=$n; tnew=$SECONDS; }
		if (( SECONDS - t0 >= show )); then
			names=""; (( left >= 1 && left <= 5 )) && names=", 남은 서버: $(paste -sd' ' "$outdir/left")"
			echo "파티션 확인 중 : ${n}/${total}대 완료, $((SECONDS - t0))초 지남${names}"
			show=$((SECONDS - t0 + 10))
		fi
		limit=$((part_wait + (left + 49) / 50 * 15))
		if (( part_wait > 0 && SECONDS - tnew >= limit )); then
			if (( stage == 0 )); then
				warn "[!] ${limit}초 동안 새 결과가 없어 남은 ${left}대는 더 기다리지 않습니다"
				part_kill "$sig"; [[ $sig != INT ]] || { sleep 0.3; part_kill INT; }
			else
				part_kill KILL
			fi
			stage=1; tnew=$SECONDS
		fi
		sleep 1
	done
	wait "$part_pid" 2>/dev/null; rc=$?
	part_pid=""
	(( stage == 0 )) || return 124
	return "$rc"
}

check_partitions() {
	echo "${BOLD}===== 파티션 표준 확인 =====${RST}"
	if [[ ! -f ${user}.txt ]]; then warn "[!] ${user}.txt 가 없어 파티션 확인을 건너뜁니다"; return 0; fi
	if ! command -v gossh >/dev/null 2>&1; then warn "[!] gossh 가 없어 파티션 확인을 건너뜁니다"; return 0; fi
	# 느린 확인(전 호스트 lsblk + os6 재조사)을 건너뛸 수 있게 묻는다. AWX_CHECK(Y/n) > auto 모드(건너뜀) > 직접 입력(EOF/그 외 입력은 실행)
	local chk
	if [[ ${AWX_CHECK:-} == [YyNn] ]]; then
		chk=$AWX_CHECK
		echo "${YELLOW}파티션 확인 실행할까요? [Y/n] : ${RST}${chk} (AWX_CHECK)"
	elif [[ ${AWX_AUTO:-} == 1 ]]; then
		echo "${YELLOW}파티션 확인 건너뜀 (auto 모드)${RST}"
		return 0
	else
		read -r -p "${YELLOW}파티션 확인 실행할까요? [Y/n] : ${RST}" chk || chk=y
	fi
	if [[ $chk == [Nn] ]]; then echo "${YELLOW}파티션 확인 건너뜀${RST}"; return 0; fi
	awk '{print $4}' "${user}.txt" | grep . | LC_ALL=C sort -u > "$outdir/hosts"
	local cmd="lsblk -nl -o NAME,TYPE,SIZE,MOUNTPOINT" retry n6 rc noresp_label="lsblk 응답 없음(확인 불가)"
	: > "$outdir/skipped"        # 응답을 기다리다 넘어간 호스트
	gossh -script -w "$outdir/hosts" "$cmd" < /dev/null > "$outdir/lsblk" 2> "$outdir/lsblk.err" &
	part_pid=$!
	part_watch "$outdir/hosts" "$outdir/lsblk" INT
	if [[ $? -eq 124 ]]; then
		# gossh 의 취소 안내 줄은 빼고 접속 오류 줄만 남긴다. 넘어간 서버 = 결과도 접속 오류도 없는 서버
		grep -vE '\[Ctrl\+C|^ +1초 내 한 번 더|: 사용자 취소|^$' "$outdir/lsblk.err" > "$outdir/err.new"; mv "$outdir/err.new" "$outdir/lsblk.err"
		part_left "$outdir/hosts" "$outdir/lsblk" | LC_ALL=C comm -23 - <(os6_failed "$outdir/hosts" "$outdir/lsblk" "$outdir/lsblk.err") > "$outdir/skipped"
	fi
	cat "$outdir/lsblk.err" >&2
	# os8_mgmt 에서 접속 불가인 호스트는 os6_mgmt 에서 다시 확인하고 그 호스트의 결과를 os6 값으로 교체
	retry=$(os6_failed "$outdir/hosts" "$outdir/lsblk" "$outdir/lsblk.err")
	if [[ -n $retry ]] && os6_enabled; then
		echo "os8_mgmt 접속 불가 $(printf '%s\n' "$retry" | grep -c .)대 → os6_mgmt(${os6_host}) 재조사"
		printf '%s\n' "$retry" > "$outdir/retry"
		: > "$outdir/lsblk6"; : > "$outdir/lsblk6.err"
		(	# 뒤에서 돌리므로 공유 디렉터리의 임시 파일은 여기서 지운다
			trap 'for p in "${os6_tmp[@]}"; do rm -f "$p" "$p"_*; done' EXIT; trap 'exit 143' TERM
			os6_run "$outdir/retry" "$cmd" "$outdir/lsblk6" "$outdir/lsblk6.err"
		) &
		part_pid=$!
		part_watch "$outdir/retry" "$outdir/lsblk6" TERM; rc=$?
		(( rc != 124 )) || part_left "$outdir/retry" "$outdir/lsblk6" >> "$outdir/skipped"
		if (( rc == 0 || rc == 124 )); then
			cat "$outdir/lsblk6.err" >&2
			awk 'NR == FNR { h[$1] = 1; next } { i = index($0, ": "); if (i < 2 || !(substr($0, 1, i-1) in h)) print }' "$outdir/retry" "$outdir/lsblk" > "$outdir/lsblk.new" \
				&& cat "$outdir/lsblk6" >> "$outdir/lsblk.new" && mv "$outdir/lsblk.new" "$outdir/lsblk"
			n6=$(printf '%s\n' "$retry" | LC_ALL=C comm -12 - <(sed -n 's/^\([^ :]*\): .*/\1/p' "$outdir/lsblk6" | LC_ALL=C sort -u) | grep -c .)
			(( n6 > 0 )) && echo "${GREEN}os6_mgmt 재조사 결과 반영 : ${n6}대${RST}"
		else
			warn "[!] os6_mgmt 재조사 실행 실패 (ssh/gossh 확인) — os8_mgmt 결과만 사용"
		fi
		noresp_label="os8/os6 모두 접속 불가(확인 불가)"
	fi
	awk -v red="$RED" -v grn="$GREEN" -v rst="$RST" '
	function mib(s,   n, u) { n = s + 0; u = substr(s, length(s), 1); if (u == "K") return n / 1024; if (u == "M") return n; if (u == "G") return n * 1024; if (u == "T") return n * 1048576; return n / 1048576 }
	function diskof(nm) { if (nm ~ /^nvme/) sub(/p[0-9]+$/, "", nm); else sub(/[0-9]+$/, "", nm); return nm }
	{
		i = index($0, ": "); if (i < 2) next
		h = substr($0, 1, i - 1); n = split(substr($0, i + 2), f, /[ \t]+/)
		if (n < 3) next
		if (!(h in seen)) { seen[h] = 1; ord[++nh] = h }
		k = ++cnt[h]; nm[h, k] = f[1]; ty[h, k] = f[2]; sz[h, k] = f[3]; mp[h, k] = (n >= 4 ? f[4] : "")
	}
	END {
		for (x = 1; x <= nh; x++) {
			h = ord[x]; p = ""; rootdisk = ""; boot = 0; rootok = 0; varok = 0; swap = 0; tmp = 0
			for (k = 1; k <= cnt[h]; k++) {
				if (ty[h, k] !~ /^(disk|part|rom|loop)$/) p = p "; LVM/논리 볼륨 " nm[h, k]
				if (mp[h, k] == "/" && ty[h, k] == "part") rootdisk = diskof(nm[h, k])
			}
			if (rootdisk == "") p = p "; / 가 물리 파티션이 아님"
			else if (rootdisk !~ /^(sda|nvme0n1)$/) p = p "; OS 설치 디스크가 sda/nvme0n1 이 아님(" rootdisk ")"
			if (rootdisk != "") for (k = 1; k <= cnt[h]; k++) {
				if (ty[h, k] != "part" || diskof(nm[h, k]) != rootdisk) continue
				m = mp[h, k]; s = sz[h, k]
				if (m == "") { if (mib(s) > 2) p = p "; 마운트 없는 파티션 " nm[h, k] "(" s ")" }
				else if (m == "/boot" || m == "/boot/efi") { boot = 1; if (mib(s) < 500 || mib(s) > 512) p = p "; " m " " s "(500~512M 아님)" }
				else if (m == "/") { rootok = 1; if (s != "30G") p = p "; / " s "(30G 아님)" }
				else if (m == "/var") { varok = 1; if (s != "20G") p = p "; /var " s "(20G 아님)" }
				else if (m == "[SWAP]") swap = 1
				else if (m == "/tmp") tmp = 1
				else p = p "; 표준 외 " m "(" s ")"
			}
			if (rootdisk != "") {
				if (!boot) p = p "; /boot 또는 /boot/efi 없음"
				if (!varok) p = p "; /var 없음"
				if (!swap) p = p "; swap 없음"
				if (!tmp) p = p "; /tmp 없음"
			}
			if (p == "") std++; else { bad++; badline[bad] = h " : " substr(p, 3) }
		}
		if (nh == 0) { print "[!] lsblk 결과가 없어 확인하지 못했습니다"; exit }
		if (bad == 0) print grn "모든 호스트(" nh "대)가 표준 파티션입니다" rst
		else {
			print red "표준과 다른 파티션이 있습니다 (" bad "대 / 전체 " nh "대)" rst
			for (y = 1; y <= bad; y++) print red badline[y] rst
		}
	}' "$outdir/lsblk"
	local noresp
	noresp=$(part_left "$outdir/hosts" "$outdir/lsblk" | LC_ALL=C comm -23 - <(LC_ALL=C sort -u "$outdir/skipped"))
	[[ ! -s $outdir/skipped ]] || warn "[!] 응답이 없어 넘어간 서버(직접 확인 필요) : $(paste -sd' ' "$outdir/skipped")"
	[[ -z $noresp ]] || warn "[!] ${noresp_label} : $(printf '%s\n' "$noresp" | paste -sd' ' -)"
}
check_partitions

[[ $fail_cnt -eq 0 && $all_fail -eq 0 ]] || exit 1
exit 0
