#!/bin/bash
# fake_gossh.sh - 변경 메뉴(m)·엔진 시험용 가짜 gossh. test/demo_change.sh, test/run_change_os.sh, Go 테스트(change_s6_test.go)가 쓴다.
#
# 진짜 gossh 와 같은 호출 규약을 흉내 낸다:  gossh [-pm] [-script] -w <호스트목록> [-u U] [-i K] [-P N] [-c N] [-t N] <원격 명령>
# 엔진(ip-change-engine, ldap-config-engine)과 auto_setup(auto.appl 원복)이 보내는 "base64 로 감싼 스크립트"(새 ip-change-engine 은 gzip 압축 후 base64) 를 풀어,
# 호스트마다 fixture 루트(FAKE_ROOTS/<호스트>) 아래에서 **실제 스크립트를 로컬로 실행**하고 "<호스트>: <줄>" 로 출력한다.
#   - 호스트별 hostname -s / hostname / hostname -I 와 ip(-4 addr/route, link 조회) 는 PATH 앞에 둔 shim 으로 돌려준다 (이 shim 은 스크립트 실행 때만 PATH 에 들어간다)
#   - systemctl · sss_cache · service · nmcli · ifup · ifdown 도 shim — 실제 서비스는 절대 건드리지 않고 호출만 기록한다
#     (nmcli 의 "RUNNING" 조회와 ip 조회는 읽기 전용이라 기록하지 않고, 그 밖의 호출만 기록)
#   - 스크립트의 /etc 경로는 호스트 루트 아래로 옮겨 실행한다 (ROOT=<호스트 루트>. 새 IP 엔진 스크립트는 모든 경로 앞에 ROOT 를 붙이므로 스크립트를 고치지 않는다).
#     IP 스크립트에 ROOT 접두 표식(BACKUP_BASE="$ROOT/var/lib/ip_change/backup" 줄)이 없으면 fixture 밖을 건드릴 수 있어 실행을 거부한다.
#   - 엔진 스크립트가 아닌 명령(데몬의 hostname/uptime 확인 등)은 같은 디렉터리의 gossh_e2e(있으면)로 넘긴다.
#
# 호스트별 상태: $FAKE_ROOTS/<호스트>/.fake/
#   hostname  이 노드의 hostname (FQDN 가능, 없으면 호스트 이름)    ips   hostname -I 가 돌려줄 값
#   os8_down  있으면 os8_mgmt 에서 접속 불가 (os6 경유로만 응답)      down  있으면 어디서도 접속 불가
#
# 환경변수 (모두 선택. 기본값은 이 파일의 부모 디렉터리 기준: <부모>/nodes, <부모>/fake)
#   FAKE_ROOTS         호스트별 fixture 루트들의 부모
#   FAKE_LOGDIR        기록 디렉터리: gossh.log(호출 1줄) node.log(노드 스크립트 출력) systemctl.log(shim 호출) shim/
#   FAKE_VIA           os8 | os6 (비면 이 파일 경로에 /os6/ 가 있으면 os6)
#   FAKE_UNGUARD=1     lib_common.sh 의 "ROOT 가 있으면 서비스 재시작 건너뜀" 보호를 끄고 shim systemctl 로 재시작을 기록하게 한다.
#                      -no-restart 가 정말 재시작을 막는지(또는 막지 않을 때 RESTARTED 가 나오는지) 보려는 시험 전용.
#   FAKE_FALLBACK      엔진 스크립트가 아닌 명령을 넘길 실행 파일 (기본 <이 디렉터리>/gossh_e2e)
set -u

SELF=$0
HERE=$(cd "$(dirname "$0")" && pwd -P)
BASE=$(cd "$HERE/.." && pwd -P)
FAKE_ROOTS=${FAKE_ROOTS:-$BASE/nodes}
FAKE_LOGDIR=${FAKE_LOGDIR:-$BASE/fake}
VIA=${FAKE_VIA:-}
if [[ -z $VIA ]]; then
	if [[ $SELF == */os6/* || $HERE == */os6 ]]; then VIA=os6; else VIA=os8; fi
fi
mkdir -p "$FAKE_LOGDIR" 2> /dev/null
GLOG=$FAKE_LOGDIR/gossh.log
NLOG=$FAKE_LOGDIR/node.log
SLOG=$FAKE_LOGDIR/systemctl.log
SHIM=$FAKE_LOGDIR/shim

ORIG=("$@")
hf=""
cmd=""
flags=()
while [[ $# -gt 0 ]]; do
	case $1 in
		-pm | -script) flags+=("$1"); shift ;;
		-w) hf=${2:-}; flags+=("-w" "$hf"); shift 2 ;;
		-p) flags+=("-p" "***"); shift 2 ;;
		-u | -i | -P | -c | -t) flags+=("$1" "${2:-}"); shift 2 ;;
		-*) flags+=("$1"); shift ;;
		*) cmd=$1; shift ;;
	esac
done
[[ -n $hf && -f $hf ]] || { echo "fake_gossh: -w 호스트 목록 파일 없음" >&2; exit 1; }

# ---- 원격 명령 풀기: echo <base64 (2글자마다 ' ' 또는 '.')> | tr -d <' '|.> | base64 -d | bash ----
inner="" sb64="" envpre="" script="" gz=0
if [[ $cmd == "echo "* && $cmd == *"| base64 -d | bash" ]]; then
	b=${cmd#echo }
	b=${b%% | tr -d *}
	inner=$(printf '%s' "$b" | tr -d ' .' | base64 -d 2> /dev/null)
	sb64=$(printf '%s\n' "$inner" | sed -n 's/.*echo \([A-Za-z0-9+/=]\{16,\}\) | base64 -d \(| gzip -dc \)\{0,1\}> .*/\1/p' | head -n1)
	[[ $inner == *"| base64 -d | gzip -dc > "* ]] && gz=1
	envpre=$(printf '%s\n' "$inner" | sed -n 's/.*chmod [0-9]* [^ ]* && \(.*\)bash [^ ]*; rc=.*/\1/p' | head -n1)
	if [[ -n $sb64 ]]; then
		if [[ $gz == 1 ]]; then script=$(printf '%s' "$sb64" | base64 -d 2> /dev/null | gzip -dc 2> /dev/null); else script=$(printf '%s' "$sb64" | base64 -d 2> /dev/null); fi
	fi
fi

kind=""
if [[ -n $script ]]; then
	case $script in
		*HOSTMAPEOF*) kind=ip ;;
		*"ROLLBACK_TO="*) kind=ipRb ;;
		*GWMAPEOF*) kind=ipGw ;;
		*"APPL|NOSCRIPT"*) kind=appl ;;
		*"restart_for_changed"* | *"APPLY|"*)
			kind=ldap
			case " $envpre " in *" DRYRUN=1 "*) kind=ldapDry ;; esac
			[[ $script == *"restore_one()"* ]] && kind=ldapRb
			;;
	esac
fi
hosts=$(grep . "$hf" | paste -sd, -)
printf '%s via=%s kind=%s flags=[%s] hosts=%s\n' "$(date +%H:%M:%S)" "$VIA" "${kind:-other}" "${flags[*]}" "$hosts" >> "$GLOG"

if [[ -z $kind ]]; then
	FB=${FAKE_FALLBACK:-$HERE/gossh_e2e}
	if [[ -x $FB ]]; then exec "$FB" "${ORIG[@]}"; fi
	exit 0
fi

# ---- shim (이 실행 동안만 PATH 앞) ----
mkdir -p "$SHIM"
cat > "$SHIM/hostname" << 'SH'
#!/bin/sh
case "${1:-}" in
	-s | --short) echo "${FAKE_HOST%%.*}" ;;
	-I | --all-ip-addresses) echo "$FAKE_IPS" ;;
	*) echo "$FAKE_HOST" ;;
esac
SH
for n in systemctl sss_cache service ifup ifdown; do
	cat > "$SHIM/$n" << SH
#!/bin/sh
echo "\${FAKE_HOST%%.*} $n \$*" >> "\$FAKE_SYSTEMCTL_LOG"
exit 0
SH
done
# ip: 조회 전용 (IP 스크립트가 쓰는 -4 addr / route / link). 장치는 fixture 의 ifcfg-* (lo 제외) 첫 번째, 없으면 eth0, 게이트웨이는 <IP 앞 3옥텟>.1
cat > "$SHIM/ip" << 'SH'
#!/bin/sh
dev=$(ls "$FAKE_ROOT"/etc/sysconfig/network-scripts/ifcfg-* 2>/dev/null | grep -v 'ifcfg-lo$' | head -n1 | sed 's/.*ifcfg-//')
[ -n "$dev" ] || dev=eth0
ip4=${FAKE_IPS%% *}
case "$*" in
	"-4 -o addr show") [ -n "$ip4" ] && printf '2: %s    inet %s/24 brd %s.255 scope global %s\\       valid_lft forever preferred_lft forever\n' "$dev" "$ip4" "${ip4%.*}" "$dev" ;;
	"-4 route show default") [ -n "$ip4" ] && printf 'default via %s.1 dev %s proto static metric 100\n' "${ip4%.*}" "$dev" ;;
	"-o link show dev "* | "-o -d link show dev "*) printf '2: %s: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc mq state UP mode DEFAULT group default qlen 1000\\    link/ether 52:54:00:00:00:01 brd ff:ff:ff:ff:ff:ff\n' "$dev" ;;
	*) echo "${FAKE_HOST%%.*} ip $*" >> "$FAKE_SYSTEMCTL_LOG" ;;
esac
exit 0
SH
# nmcli: RUNNING 조회는 읽기 전용이라 기록 없이 "not running" (ifcfg 경로로 가게 함). 그 밖의 호출은 기록
cat > "$SHIM/nmcli" << 'SH'
#!/bin/sh
case "$*" in
	"-t -f RUNNING general" | "-t -f RUNNING nm") echo "not running" ;;
	*) echo "${FAKE_HOST%%.*} nmcli $*" >> "$FAKE_SYSTEMCTL_LOG" ;;
esac
exit 0
SH
chmod +x "$SHIM"/*
[[ $(PATH=$SHIM:$PATH command -v systemctl) == "$SHIM/systemctl" ]] || { echo "fake_gossh: shim 이 PATH 앞이 아님 — 중단" >&2; exit 1; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

while IFS= read -r h; do
	h=${h//[[:space:]]/}
	[[ -n $h ]] || continue
	R=$FAKE_ROOTS/$h
	case $R in "$FAKE_ROOTS"/?*) ;; *) echo "$h: ERROR: 잘못된 호스트 이름" >&2; continue ;; esac
	if [[ ! -d $R ]]; then echo "$h: ERROR: 접속 실패 (fixture 없음)" >&2; continue; fi
	if [[ -e $R/.fake/down || ( $VIA == os8 && -e $R/.fake/os8_down ) ]]; then
		echo "$h: ERROR: 접속 실패 ($VIA)" >&2
		continue
	fi
	fhost=$h
	[[ -f $R/.fake/hostname ]] && fhost=$(head -n1 "$R/.fake/hostname")
	fips=""
	[[ -f $R/.fake/ips ]] && fips=$(head -n1 "$R/.fake/ips")

	s=$work/script.sh
	case $kind in
		ip | ipRb | ipGw)
			# 새 엔진 스크립트는 ROOT 를 모든 경로(백업 /var/lib/ip_change/backup, 강제 경로 포함) 앞에 붙이므로 그대로 둔다
			# fixture 탈출 방지: 새 엔진(적용·롤백·게이트웨이 고침)이 보내는 스크립트의 ROOT 접두 표식이 없으면 실행하지 않는다
			if ! grep -qxF 'BACKUP_BASE="$ROOT/var/lib/ip_change/backup"' <<< "$script"; then
				echo "$h: ERROR: fake_gossh: ROOT 접두 표식(BACKUP_BASE=\"\$ROOT/var/lib/ip_change/backup\")이 없는 IP 스크립트라 실행하지 않음 (fixture 밖)" >&2
				continue
			fi
			printf '%s\n' "$script" > "$s"
			;;
		appl)
			# /root/auto_appl_restore.sh 는 fixture 루트 아래 사본(/etc → 루트/etc 로 바꾼 것)을 실행
			if [[ -f $R/root/auto_appl_restore.sh ]]; then
				sed "s#/etc/#$R/etc/#g" "$R/root/auto_appl_restore.sh" > "$work/restore_run.sh"
			else
				: > "$work/restore_run.sh"
			fi
			sed -e "s#bash /root/auto_appl_restore\.sh#bash $work/restore_run.sh#" \
				-e "s#/root/auto_appl_restore\.sh#$R/root/auto_appl_restore.sh#g" <<< "$script" > "$s"
			;;
		*)
			if [[ ${FAKE_UNGUARD:-} == 1 ]]; then
				sed -e 's/\[ -n "\$ROOT" \]/[ -n "" ]/g' -e 's/\[ -z "\$ROOT" \]/[ -z "" ]/g' <<< "$script" > "$s"
			else
				printf '%s\n' "$script" > "$s"
			fi
			;;
	esac

	envs=()
	for tok in $envpre; do
		[[ $tok == ROOT=* ]] && continue   # 노드 루트는 이 가짜가 정한다
		[[ $tok == *=* ]] && envs+=("$tok")
	done
	(
		cd "$R" || exit 1
		env ${envs[@]+"${envs[@]}"} ROOT="$R" PATH="$SHIM:$PATH" FAKE_HOST="$fhost" FAKE_IPS="$fips" FAKE_ROOT="$R" FAKE_SYSTEMCTL_LOG="$SLOG" \
			bash "$s" < /dev/null 2>&1
	) | sed -e 's/[[:space:]]*$//' | grep -v '^$' | sed "s/^/$h: /" | tee -a "$NLOG"
done < "$hf"
exit 0
