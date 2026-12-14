// gpuproc.go - GPU 를 쓰는 프로세스(job) 조사, 강제 종료 질문과 실행
package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// gpuPidsFunc 는 GPU 장치(/dev/nvidia*, nvidia 의 /dev/dri/*)를 열거나 메모리에 매핑한 PID 를 찍는 bash 함수다.
// 이 도구가 따로 멈추는 DCGM·persistenced·fabricmanager 는 뺀다(인자가 all 이면 포함). systemd-logind 처럼
// 화면 장치를 대신 열어 두는 시스템 프로세스는 항상 뺀다. maps 는 멈춘 프로세스 때문에 읽기가 끝나지 않을 수
// 있어 백그라운드로 읽고 최대 20초만 기다린다.
const gpuPidsFunc = `gpu_pids() {
  local f g d n p c
  local -a q=(-lname '*/dev/nvidia*')
  for d in /sys/class/drm/card[0-9]* /sys/class/drm/renderD[0-9]*; do
    n=$(readlink "$d/device/driver" 2>/dev/null) || continue
    [ "${n##*/}" = nvidia ] && q+=(-o -lname "*/dev/dri/${d##*/}*")
  done
  f=$(mktemp /tmp/gpu_install_pids.XXXXXX) || return 1
  grep -ls --line-buffered ' /dev/nvidia' /proc/[0-9]*/maps >"$f" 2>/dev/null </dev/null &
  g=$!
  for n in $(seq 200); do kill -0 $g 2>/dev/null || break; sleep 0.1; done
  kill -9 $g 2>/dev/null
  for p in $({ cat "$f"; timeout 60 find /proc/[0-9]*/fd /proc/[0-9]*/map_files \( "${q[@]}" \) 2>/dev/null; } | cut -d/ -f3 | sort -un); do
    c=$(cat "/proc/$p/comm" 2>/dev/null) || continue
    case "$c" in
      systemd|systemd-*|sshd|sshd-*|dbus-*) continue ;;
      nv-hostengine|nvidia-persiste*|nv-fabricmanage*|dcgm-exporter) [ "$1" = all ] || continue ;;
    esac
    echo "$p"
  done
  rm -f "$f"
}
`

// stopStateFile 에는 이 도구가 멈춘 서비스·컨테이너를 적어 두었다가 설치가 끝나면 다시 켠다(/run 은 root 만 쓴다).
const stopStateFile = "/run/gpu_install.stopped"

// gpuFreeFunc 는 서비스 중지·모듈 언로드·점유 원인 출력에 쓰는 bash 함수 모음이다.
const gpuFreeFunc = gpuPidsFunc + `state=${GI_STOP_STATE:-` + stopStateFile + `}
modprobe_dir=${GI_MODPROBED:-/run/modprobe.d}
modprobe_helper=${GI_MODPROBE_HELPER:-/run/gpu_install.modprobe}
blocked_log=${GI_BLOCKED_LOG:-/run/gpu_install.blocked}
systemd_run_dir=${GI_SYSTEMD_RUN:-/run/systemd/system}
udev_paused=0
record() {
  [ -d "${state%/*}" ] || return 0
  grep -qxF "$1" $state 2>/dev/null || echo "$1" >>$state
}
# modprobe 가 install 규칙을 실행할 때 호출하는 훅(/bin/sh 로 실행해 /run noexec 여도 동작한다).
# allow_installer 모드일 때만 부모 프로세스에 nvidia-installe* 가 있는 경우에 한해 nvidia/drm/modeset/vgpu_vfio 를 허용한다.
write_modprobe_helper() {
  [ -d "${modprobe_helper%/*}" ] || return 0
  {
    printf '#!/bin/sh\n'
    printf 'd=${GI_MODPROBED:-%s}\n' "$modprobe_dir"
    printf 'log=${GI_BLOCKED_LOG:-%s}\n' "$blocked_log"
    cat <<'EOH'
mode=$1
mod=$2
shift 2 2>/dev/null || true
chain() {
  _p=$$ _i=0 _out=
  while [ "$_i" -lt 16 ] && [ -n "$_p" ] && [ "$_p" -gt 1 ] 2>/dev/null; do
    _c=$(tr -d '\0\n' </proc/$_p/comm 2>/dev/null)
    [ -z "$_c" ] && _c=$(tr '\0' '\n' </proc/$_p/cmdline 2>/dev/null | sed -n '1{s|.*/||;p;q;}')
    [ -n "$_c" ] && _out=${_out:+$_out<-}$_c"($_p)"
    _pp=$(sed -n 's/^.*)[[:space:]]*[^[:space:]]*[[:space:]]*\([0-9]*\).*/\1/p' /proc/$_p/stat 2>/dev/null)
    [ -z "$_pp" ] && _pp=$(tr -d '\0\n' </proc/$_p/ppid 2>/dev/null)
    _p=$_pp
    _i=$((_i + 1))
  done
  printf '%s' "${_out:-pid=$$}"
}
from_installer() {
  _p=$$ _i=0
  while [ "$_i" -lt 24 ] && [ -n "$_p" ] && [ "$_p" -gt 1 ] 2>/dev/null; do
    if [ -r "/proc/$_p/comm" ]; then
      _c=$(tr -d '\0\n' </proc/$_p/comm 2>/dev/null)
      case "$_c" in nvidia-installe*) return 0 ;; esac
    elif [ -r "/proc/$_p/cmdline" ]; then
      case "$(tr '\0' ' ' </proc/$_p/cmdline 2>/dev/null)" in *nvidia-installe*) return 0 ;; esac
    fi
    _pp=$(sed -n 's/^.*)[[:space:]]*[^[:space:]]*[[:space:]]*\([0-9]*\).*/\1/p' /proc/$_p/stat 2>/dev/null)
    [ -z "$_pp" ] && _pp=$(tr -d '\0\n' </proc/$_p/ppid 2>/dev/null)
    _p=$_pp
    _i=$((_i + 1))
  done
  return 1
}
if [ "$mode" = allow_installer ] && from_installer; then
  for _f in "$d/00-gpu_install.conf" "$d/zz-gpu_install.conf"; do
    [ -f "$_f" ] || continue
    grep -q '^blacklist nvidia_uvm$' "$_f" 2>/dev/null || continue
    {
      for _m in nvidia_uvm nvidia_peermem nv_peer_mem nvidia_fs gdrdrv; do
        printf "softdep %s pre:\nblacklist %s\ninstall %s /bin/sh '%s' block %s\n" "$_m" "$_m" "$_m" "$0" "$_m"
      done
    } >"$_f"
  done
  if [ -n "${GI_REAL_MODPROBE:-}" ]; then
    exec "$GI_REAL_MODPROBE" "$mod" "$@"
  fi
  for _b in /usr/sbin/modprobe /sbin/modprobe /usr/bin/modprobe /bin/modprobe; do
    [ -x "$_b" ] && exec "$_b" "$mod" "$@"
  done
  exit 1
fi
[ -d "${log%/*}" ] && printf '%s %s\n' "$mod" "$(chain)" >>"$log" 2>/dev/null
exit 1
EOH
  } >"$modprobe_helper"
  chmod 755 "$modprobe_helper" 2>/dev/null || true
}
# 언로드·설치 동안 외부 모니터링(nvidia-smi·cuInit·nvidia-modprobe -u)·udev 규칙이 모듈을 다시 올리지 못하게 막는다.
# RHEL8/kmod-25 는 nvidia.ko 의 내장 MODULE_SOFTDEP(pre:) 때문에 softdep <m> pre: 를 먼저 비워야 install 규칙이 무시되지 않는다.
# all: 언로드 중에는 nvidia 전체와 char-major-195 자동 로드를 모두 차단한다.
# installer: 언로드 직후 .run 설치 중에도 외부 프로세스의 modprobe nvidia/char-major-195 를 계속 막고,
#            nvidia-installer 가 마지막에 호출하는 modprobe nvidia-drm 만 helper 로 통과시킨다.
block_mods() {
  local f m act
  [ -d "${modprobe_dir%/*}" ] || return 0
  mkdir -p "$modprobe_dir" || return 0
  write_modprobe_helper
  record "modprobe gpu_install"
  act=block
  [ "$1" = installer ] && act=allow_installer
  for f in "$modprobe_dir/00-gpu_install.conf" "$modprobe_dir/zz-gpu_install.conf"; do
    {
      echo "alias char-major-195* off"
      for m in nvidia nvidia_drm nvidia_modeset nvidia_vgpu_vfio; do
        printf 'softdep %s pre:\nblacklist %s\n' "$m" "$m"
        if [ -d "${modprobe_helper%/*}" ]; then
          if [ "$act" = allow_installer ]; then
            printf "install %s /bin/sh '%s' allow_installer %s \$CMDLINE_OPTS\n" "$m" "$modprobe_helper" "$m"
          else
            printf "install %s /bin/sh '%s' block %s\n" "$m" "$modprobe_helper" "$m"
          fi
        else
          printf 'install %s /bin/false\n' "$m"
        fi
      done
      for m in nvidia_uvm nvidia_peermem nv_peer_mem nvidia_fs gdrdrv; do
        printf 'softdep %s pre:\nblacklist %s\n' "$m" "$m"
        if [ -d "${modprobe_helper%/*}" ]; then
          printf "install %s /bin/sh '%s' block %s\n" "$m" "$modprobe_helper" "$m"
        else
          printf 'install %s /bin/false\n' "$m"
        fi
      done
    } >"$f"
  done
}
udev_pause() {
  command -v udevadm >/dev/null 2>&1 || return 0
  udev_paused=1
  udevadm control --stop-exec-queue 2>/dev/null || true
}
udev_resume() {
  [ "${udev_paused:-0}" = 1 ] || return 0
  udev_paused=0
  udevadm control --start-exec-queue --timeout=0 2>/dev/null || true
}
stop_unit() {
  local id
  case "$(systemctl is-active "$1" 2>/dev/null)" in active|activating|reloading) ;; *) return ;; esac
  id=$(systemctl show -p Id "$1" | cut -d= -f2)
  record "unit ${id:-$1}"
  echo "--- 서비스 중지: ${id:-$1}"
  timeout 60 systemctl stop "$1"
}
# NVIDIA 관리 데몬. systemd 밖에서(rc.local 등) 띄운 것도 끝낸다.
# DCGM 은 모니터링이나 의존 서비스가 다시 켜면 nvidia_uvm 을 잡으므로 설치하는 동안 시작·자동 재시작을 막는다.
# 유닛 파일이 /etc 에 있으면 mask --runtime 이 안 먹고, Restart=on-abort 면 KILL 뒤에 다시 뜬다.
# 그래서 유닛 파일은 그대로 두고 /run 에 drop-in 만 둔다(상태 파일이 있는 동안만 효과, 재부팅하면 사라짐).
lock_unit() {
  local s=${1%.service} d
  d=$systemd_run_dir/$s.service.d
  [ -f $d/gpu_install.conf ] && return 1
  [ "$(systemctl show -p LoadState $s.service 2>/dev/null | cut -d= -f2)" = loaded ] || return 1
  record "lock $s"
  echo "--- 서비스 잠금: $s"
  mkdir -p $d && printf '[Unit]\nConditionPathExists=!%s\n[Service]\nRestart=no\n' $state >$d/gpu_install.conf
}
stop_daemons() {
  local s n=0 l=0 svcs extra_units=""
  svcs="nvidia-cdi-refresh nvidia-powerd nvidia-persistenced nvidia-fabricmanager nvidia-vgpud nvidia-vgpu-mgr nvidia-gridd nvidia-dcgm-exporter dcgm-exporter dcgm_exporter prometheus-dcgm-exporter nvidia_gpu_exporter nvidia-gpu-exporter gpu-exporter gpu_exporter nvidia-dcgm dcgm nv-hostengine"
  for s in $(systemctl list-units --all --no-legend --plain '*.service' 2>/dev/null | awk '{print $1}' | grep -E '^((prometheus-)?dcgm([-_].*)?|nv-hostengine.*|nvidia-(dcgm|persiste|fabricmanage|powerd|cdi|vgpu|grid).*|(nvidia[-_])?gpu[-_]exporter.*)\.service$'); do
    case " $svcs " in *" ${s%.service} "*) ;; *) svcs="$svcs ${s%.service}" ;; esac
  done
  for s in $svcs; do lock_unit $s && l=1; done
  [ $l = 1 ] && systemctl daemon-reload
  extra_units=$(systemctl list-units --all --no-legend --plain '*.path' '*.timer' '*.socket' 2>/dev/null | awk '{print $1}' | grep -E '^((prometheus-)?dcgm([-_].*)?|nv-hostengine.*|nvidia-(dcgm|persiste|fabricmanage|powerd|cdi|vgpu|grid).*|(nvidia[-_])?gpu[-_]exporter.*)\.(path|timer|socket)$')
  for s in nvidia-cdi-refresh.path $extra_units $svcs; do stop_unit $s; done
  # 안 멈추면 KILL 한다(위 drop-in 의 Restart=no 로 다시 뜨지 않는다).
  for s in $svcs; do
    case "$(systemctl is-active $s 2>/dev/null)" in active|activating|reloading|deactivating) systemctl kill -s KILL $s; timeout 30 systemctl stop $s ;; esac
  done
  if pgrep -x 'nvidia-cuda-mps' >/dev/null 2>&1; then
    echo quit | timeout 5 nvidia-cuda-mps-control >/dev/null 2>&1 || true
  fi
  pkill -TERM -x 'nv-hostengine|nvidia-persiste|nv-fabricmanage|dcgm-exporter|nvidia-cuda-mps' || return 0
  while [ $n -lt 25 ] && pgrep -x 'nv-hostengine|nvidia-persiste|nv-fabricmanage|dcgm-exporter|nvidia-cuda-mps' >/dev/null; do sleep 0.2; n=$((n+1)); done
  pkill -KILL -x 'nv-hostengine|nvidia-persiste|nv-fabricmanage|dcgm-exporter|nvidia-cuda-mps'
  n=0
  while [ $n -lt 25 ] && pgrep -x 'nv-hostengine|nvidia-persiste|nv-fabricmanage|dcgm-exporter|nvidia-cuda-mps' >/dev/null; do sleep 0.2; n=$((n+1)); done
}
loaded() { lsmod | grep -qE '^nvidia(_(uvm|modeset|drm|peermem|vgpu_vfio|fs))?[[:space:]]'; }
# 이 모듈을 쓰는 모듈부터 내린다.
rm_mod() {
  local h
  for h in /sys/module/$1/holders/*; do [ -e "$h" ] && rm_mod "${h##*/}"; done
  rmmod "$1"
}
rm_mods() {
  local pass m mods
  for pass in 1 2; do
    mods=$'\n'$(lsmod)
    for m in nvidia_peermem nv_peer_mem nvidia_fs gdrdrv nvidia_vgpu_vfio nvidia_drm nvidia_modeset nvidia_uvm nvidia nouveau; do
      case "$mods" in *$'\n'"$m "*) rm_mod "$m" ;; esac
    done
    loaded || return 0
  done
}
# 콘솔 화면이 nvidia-drm 을 쓰면 프로세스가 없어도 모듈이 안 내려가므로 잠시 떼었다가 다시 붙인다.
unload() {
  local v v2 b= u_start
  if grep -qi nvidia /proc/fb 2>/dev/null; then
    for v in /sys/class/vtconsole/vtcon*; do
      if grep -qi frame "$v/name" && [ "$(cat "$v/bind")" = 1 ]; then echo 0 >"$v/bind"; b="$b $v"; fi
    done
  fi
  udev_pause
  [ -d /run ] && rm -f /dev/nvidia-uvm /dev/nvidia-uvm-tools 2>/dev/null
  [ -n "${before_rmmod:-}" ] && "$before_rmmod"
  rm_mods
  if loaded; then
    timeout -k 5 30 nvidia-smi -pm 0
    # 프로세스가 끝난 직후에는 nvidia_uvm 의 사용 수가 늦게 줄고(큰 GPU 메모리 정리) 데몬이 다시 붙기도 해서
    # 간격을 두고 최대 30초 동안 다시 내린다.
    u_start=$SECONDS
    for v2 in $(seq 15); do
      stop_daemons
      [ -d /run ] && rm -f /dev/nvidia-uvm /dev/nvidia-uvm-tools 2>/dev/null
      [ -n "${before_rmmod:-}" ] && "$before_rmmod"
      rm_mods
      loaded || break
      [ "${kill_respawn:-0}" = 1 ] && [ -n "$(gpu_pids all)" ] && break
      [ $((SECONDS - u_start)) -ge 30 ] && break
      sleep 2
    done
  fi
  if [ -d /run ] && ! loaded; then
    rm -f /dev/nvidiactl /dev/nvidia-modeset /dev/nvidia-uvm /dev/nvidia-uvm-tools /dev/nvidia[0-9]* 2>/dev/null
  fi
  udev_resume
  for v in $b; do echo 1 >"$v/bind"; done 2>/dev/null
}
# 매 반복마다 호스트 로그에 남길 점유 증거(GI_WHY= 는 최종 실패 때만 why() 가 찍는다).
log_busy() {
  local h uvm_ref nv_ref uvm_h="" dcgm p c cg any=0
  uvm_ref=$(cat /sys/module/nvidia_uvm/refcnt 2>/dev/null)
  for h in /sys/module/nvidia_uvm/holders/*; do [ -e "$h" ] && uvm_h="${uvm_h:+$uvm_h,}${h##*/}"; done
  nv_ref=$(cat /sys/module/nvidia/refcnt 2>/dev/null)
  dcgm=$(timeout 10 systemctl is-active nvidia-dcgm 2>/dev/null)
  echo "--- 점유 증거 (${1}회차, 경과 ${2}초): nvidia_uvm.refcnt=${uvm_ref:--} nvidia_uvm.holders=${uvm_h:-없음} nvidia.refcnt=${nv_ref:--} nvidia-dcgm=${dcgm:-unknown}"
  for p in $(timeout 60 find /proc/[0-9]*/fd /proc/[0-9]*/map_files \( -lname '*/dev/nvidia-uvm*' -o -lname '*/dev/nvidia-caps/*' \) 2>/dev/null | cut -d/ -f3 | sort -un); do
    any=1
    c=$(cat "/proc/$p/comm" 2>/dev/null)
    cg=$(tail -n 1 "/proc/$p/cgroup" 2>/dev/null)
    echo "  uvm/caps pid=$p comm=${c:-?} cgroup=${cg:-?}"
  done
  if [ $any = 0 ]; then echo "  uvm/caps fd: 없음"; fi
}
# 화면에 보여 줄 점유 원인(GI_WHY= 줄)
why() {
  local p s b
  for p in $(gpu_pids all); do
    s=$(ps -o pid=,user:32=,stat=,comm= -p "$p" | tr -s ' ' | sed 's/^ //')
    [ -n "$s" ] || continue
    echo "GI_WHY=프로세스 $s $(tail -n 1 "/proc/$p/cgroup" 2>/dev/null | cut -d: -f3-)"
    case "$(ps -o stat= -p "$p")" in D*) echo "GI_WHY=PID $p 는 D 상태라 kill 로 끝낼 수 없습니다. 재부팅이 필요합니다" ;; esac
  done
  lsmod | awk '$1 ~ /^(nvidia($|_)|nv_peer_mem|gdrdrv)/ && $3 > 0 {print "GI_WHY=모듈 " $1 " 사용 수 " $3 ", 사용 모듈: " ($4 ? $4 : "없음")}'
  # nvidia_uvm·nvidia-caps 는 CUDA 프로세스가 열면 잡힌다. 위 목록에서 빼는 프로세스(systemd·sshd 등)도 모두 찍는다.
  for p in $(timeout 60 find /proc/[0-9]*/fd /proc/[0-9]*/map_files \( -lname '*/dev/nvidia-uvm*' -o -lname '*/dev/nvidia-caps/*' \) 2>/dev/null | cut -d/ -f3 | sort -un); do
    s=$(ps -o pid=,user:32=,stat=,comm= -p "$p" | tr -s ' ' | sed 's/^ //')
    [ -n "$s" ] && echo "GI_WHY=nvidia-uvm/caps 사용 프로세스 $s $(tail -n 1 "/proc/$p/cgroup" 2>/dev/null)"
  done
  if loaded && [ -z "$(gpu_pids all)" ] && [ -z "$(timeout 60 find /proc/[0-9]*/fd /proc/[0-9]*/map_files -lname '*/dev/nvidia*' 2>/dev/null)" ]; then
    if lsmod | awk '$1 ~ /^(nvidia($|_)|nv_peer_mem|gdrdrv)/ && $3 > 0 && ($4 == "" || $4 == "-") {f=1} END {exit !f}'; then
      echo "GI_WHY=GPU 를 연 프로세스가 없는데 모듈이 내려가지 않습니다(커널 GPU 메모리 정리 지연 등). 잠시 뒤 다시 실행하거나 재부팅하세요"
    else
      echo "GI_WHY=GPU 를 연 프로세스는 없으나 설치 중 외부 모니터링·데몬이 NVIDIA 모듈을 다시 로드했습니다"
    fi
  fi
  if [ -s "$blocked_log" ]; then
    b=$(awk '!seen[$0]++ {print; if (++n == 3) exit}' "$blocked_log" 2>/dev/null | paste -sd '; ' -)
    [ -n "$b" ] && echo "GI_WHY=설치 중 차단한 외부 모듈 로드: $b"
  fi
}
`

// gpuProcScript 는 GPU 를 쓰는 프로세스를 "GI_GPUPROC=PID 사용자 실행시간 이름" 줄로 찍는다(현황 수집에 넣는다).
const gpuProcScript = gpuPidsFunc + `for p in $(gpu_pids); do
  i=$(ps -o pid=,user:32=,etime=,comm= -p "$p" | tr -s ' ' | sed 's/^ //')
  [ -n "$i" ] && echo "GI_GPUPROC=$i"
done
`

// gpuKillFunc 는 GPU 를 쓰는 프로세스를 되살리는 서비스·컨테이너를 멈추는 bash 함수다(y 로 답한 서버에서만 쓴다).
// 다른 작업까지 끊지 않게 서비스는 그 프로세스가 본체(MainPID)일 때만 멈추고, 다시 살아났을 때($2=1)는
// 본체가 바로 아래에 띄운 경우와 재시작 정책이 있는 docker·podman 컨테이너도 멈춘다.
// 접속·스케줄러·컨테이너 엔진처럼 여러 작업이 함께 쓰는 서비스는 멈추지 않는다.
const gpuKillFunc = `stop_owner() {
  local cg u m e id pol
  case "$(cat "/proc/$1/comm" 2>/dev/null)" in
    X|Xorg|Xwayland|gnome-shell|kwin_*) lock_unit display-manager && systemctl daemon-reload; stop_unit display-manager.service ;;
    nvidia-cuda-mps)
      echo quit | timeout 5 nvidia-cuda-mps-control >/dev/null 2>&1 || true
      pkill -TERM -x nvidia-cuda-mps 2>/dev/null || true
      sleep 0.2
      pkill -KILL -x nvidia-cuda-mps 2>/dev/null || true ;;
  esac
  cg=$(cat "/proc/$1/cgroup" 2>/dev/null) || return
  u=$(printf '%s\n' "$cg" | sed -nE 's#^[0-9]+:[^:]*:/(.*/)?([^/]+\.service)(/.*)?$#\2#p' | head -n 1)
  case "$u" in
    ''|user@*|session-*|init.scope|systemd-*|dbus*|ssh*|cron*|atd*|rc-local*|NetworkManager*|autofs*|docker*|containerd*|podman*|crio*|kube*|k3s*|rke2*|slurm*|pbs*|lsf*|sge*|gridengine*|supervisor*) ;;
    *)
      m=$(systemctl show -p MainPID "$u" | cut -d= -f2)
      if [ "$m" = "$1" ] || { [ "${m:-0}" != 0 ] && [ "$(ps -o ppid= -p "$1" | tr -d ' ')" = "$m" ]; }; then
        lock_unit "${u%.service}" && systemctl daemon-reload
        stop_unit "$u"
      fi ;;
  esac
  id=$(printf '%s\n' "$cg" | grep -oE '[0-9a-f]{64}' | head -n 1)
  [ -n "$id" ] || return
  for e in docker podman; do
    command -v $e >/dev/null || continue
    pol=$(timeout 20 $e inspect -f '{{.HostConfig.RestartPolicy.Name}}' "$id" 2>/dev/null) || continue
    case "$pol" in
      ''|no) ;;
      *) record "$e $id"; echo "--- 컨테이너 중지: $e $id"; timeout 60 $e stop -t 10 "$id" ;;
    esac
    return
  done
}
# GPU 를 쓰는 프로세스를 다시 띄우는 부모(torchrun·mpirun·작업 스크립트의 재시작 루프 등)를 찍는다.
# 부모는 GPU 를 열지 않아 gpu_pids 에 안 나오고, 워커만 죽이면 새 워커를 띄워 모듈을 다시 잡는다.
# 접속·스케줄러·컨테이너 런타임·systemd 와 사용자의 대화형 셸에서 멈춘다.
job_parents() {
  local p q c a f r
  for p in "$@"; do
    q=$(ps -o ppid= -p "$p" 2>/dev/null | tr -d ' ')
    while [ "${q:-1}" -gt 1 ] && [ "$q" != $$ ]; do
      c=$(cat "/proc/$q/comm" 2>/dev/null) || break
      case "$c" in
        systemd*|init|sshd*|login|su|sudo|tmux*|screen|SCREEN|containerd*|conmon|runc|crun|docker*|podman|slurm*|sge_*|pbs_*|sbatchd|res|kubelet|k3s*|cron*|crond|atd|gossh*) break ;;
      esac
      # 사용자가 접속한 대화형 셸(스크립트 인자 없는 bash, -bash, bash -l 등)은 끄지 않는다.
      a=$(ps -o args= -p "$q" 2>/dev/null); f=${a%% *}; r=${a#"$f"}
      case "${f##*/}" in -*|bash|sh|zsh|ksh|tcsh|csh|fish) case "$r" in ''|' -'[il]*|' --login'*) break ;; esac ;; esac
      echo "$q"
      q=$(ps -o ppid= -p "$q" 2>/dev/null | tr -d ' ')
    done
  done | sort -un
}
# 프로세스는 장치를 닫은 뒤에도 끝나는 동안(GPU 메모리 정리) 모듈 사용 수를 잡고 있으므로,
# 종료한 프로세스가 완전히 끝날 때까지(좀비 포함, 최대 60초) 기다린 뒤 모듈을 내린다.
# 대표 스레드가 먼저 좀비가 되고 다른 스레드가 장치를 닫는 중일 수 있어 스레드(task)마다 본다.
wait_gone() {
  local p s n f
  for n in $(seq 300); do
    s=
    for p in "$@"; do
      for f in /proc/$p/status /proc/$p/task/*/status; do
        case "$(sed -n 's/^State:[[:space:]]*//p' "$f" 2>/dev/null)" in ''|Z*|X*) ;; *) s=1 ;; esac
      done
    done
    [ -z "$s" ] && return 0
    sleep 0.2
  done
  return 1
}
# rm_mods 직전 /dev/nvidia* 를 연 짧은 외부 프로브(nvidia-smi 등)를 즉시 끊어 refcnt>0 상태를 없앤다.
kill_holders_now() {
  local l p c killed=
  for l in $(timeout 15 find /proc/[0-9]*/fd /proc/[0-9]*/map_files -lname '*/dev/nvidia*' 2>/dev/null); do
    p=${l#/proc/}; p=${p%%/*}
    [ -n "$p" ] && [ "$p" -gt 1 ] 2>/dev/null || continue
    [ "$p" = "$$" ] && continue
    c=$(tr -d '\0\n' </proc/$p/comm 2>/dev/null)
    case "$c" in ''|systemd|systemd-*|sshd|sshd-*|dbus-*) continue ;; esac
    case " $killed " in *" $p "*) continue ;; esac
    killed="$killed $p"
  done
  [ -n "$killed" ] || return 0
  for p in $killed; do kill -TERM "$p" 2>/dev/null || true; done
  sleep 0.2
  for p in $killed; do kill -0 "$p" 2>/dev/null && kill -KILL "$p" 2>/dev/null || true; done
  wait_gone $killed || true
}
`

// gpuKillScript 는 실행하는 시점에 GPU 를 쓰는 프로세스를 다시 찾아 TERM, 10초 뒤에도 남으면 KILL 하고
// 다시 살아나기 전에 바로 모듈을 내린다. 현황 때의 PID 는 다른 프로세스가 다시 쓸 수 있어 쓰지 않는다.
// stop_daemons 가 멈추지 못한 nv-hostengine 등(컨테이너·스크립트로 띄운 것)도 여기서 되살리는 쪽까지 멈추고 종료한다.
// 모듈이 남아 있으면 매 반복 점유 증거를 로그에 남기고 30초 간격으로 최대 약 5분 동안 다시 비운다.
// again=1 은 설치가 한 번 실패한 뒤라 프로세스가 다시 살아난 것으로 본다. 끝까지 모듈이 남아 있으면 GI_WHY= 를 찍고 1 이다.
func gpuKillScript(again int) string {
	return "(\n" + gpuFreeFunc + gpuKillFunc + fmt.Sprintf("again=%d\n", again) + `
trap 'udev_resume' EXIT
trap 'udev_resume; exit 130' INT TERM HUP PIPE
block_mods all
before_rmmod=kill_holders_now
kill_respawn=1
start=$SECONDS
max_wait=300
wait_step=30
max_rounds=20
for round in $(seq $max_rounds); do
  echo "--- GPU 비우기 ${round}회차 (경과 $((SECONDS - start))초/최대 ${max_wait}초)"
  stop_daemons
  pids=$(gpu_pids all)
  if [ -n "$pids" ]; then
    ps -o pid,user:32,etime,args -p "$(echo $pids | tr ' ' ',')"
    for p in $pids; do stop_owner $p $again; done
    # 워커를 다시 띄우지 못하게 부모부터 끝낸다(부모는 GPU 를 쓰지 않으므로 바로 KILL).
    pp=$(job_parents $pids)
    if [ -n "$pp" ]; then
      echo "--- 다시 띄우는 부모 프로세스 종료(kill -KILL)"
      ps -o pid,user:32,etime,args -p "$(echo $pp | tr ' ' ',')"
      kill -KILL $pp 2>/dev/null
    fi
    killed=
    for sig in TERM KILL; do
      pids=$(gpu_pids all)
      [ -z "$pids" ] && break
      killed="$killed $pids"
      echo "--- kill -$sig" $pids
      kill -$sig $pids 2>/dev/null
      for i in $(seq 25); do
        sleep 0.4
        pids=$(gpu_pids all)
        [ -z "$pids" ] && break 2
      done
    done
    [ -n "$killed" ] && { wait_gone $killed || echo "--- 60초 안에 끝나지 않은 프로세스가 있습니다"; }
  fi
  unload
  loaded || { block_mods installer; exit 0; }
  log_busy $round $((SECONDS - start))
  again=1
  [ $round -ge $max_rounds ] && break
  [ $((SECONDS - start)) -ge $max_wait ] && break
  if [ -n "$(gpu_pids all)" ]; then
    echo "--- 새 GPU 프로세스가 감지되어 바로 다시 시도합니다"
    sleep 1
    continue
  fi
  echo "--- 모듈이 남아 ${wait_step}초 뒤 다시 시도합니다"
  sleep $wait_step
done
why
exit 1
)`
}

// restoreScript 는 이 도구가 멈춘 서비스·컨테이너를 다시 켜고 modprobe·udev 차단을 푼다. 못 켠 것은 GI_WHY= 줄로 찍는다.
const restoreScript = `(
state=${GI_STOP_STATE:-` + stopStateFile + `}
modprobe_dir=${GI_MODPROBED:-/run/modprobe.d}
modprobe_helper=${GI_MODPROBE_HELPER:-/run/gpu_install.modprobe}
blocked_log=${GI_BLOCKED_LOG:-/run/gpu_install.blocked}
systemd_run_dir=${GI_SYSTEMD_RUN:-/run/systemd/system}
command -v udevadm >/dev/null 2>&1 && udevadm control --start-exec-queue --timeout=0 2>/dev/null || true
if [ -s "$blocked_log" ]; then
  echo "--- 설치 중 차단한 외부 모듈 로드 시도"
  awk '!seen[$0]++ {print "  " $0; if (++n == 10) exit}' "$blocked_log"
fi
rm -f "$modprobe_dir/00-gpu_install.conf" "$modprobe_dir/zz-gpu_install.conf" "$modprobe_helper" "$blocked_log"
if lsmod 2>/dev/null | grep -q '^nvidia ' && [ ! -e /dev/nvidiactl ]; then
  command -v nvidia-modprobe >/dev/null 2>&1 && nvidia-modprobe >/dev/null 2>&1 || true
fi
if lsmod 2>/dev/null | grep -q '^nvidia_uvm ' && [ ! -e /dev/nvidia-uvm ]; then
  command -v nvidia-modprobe >/dev/null 2>&1 && nvidia-modprobe -u >/dev/null 2>&1 || true
fi
[ -s $state ] || exit 0
rc=0
# 잠근 서비스를 먼저 풀어야 다시 켤 수 있다.
# RHEL8 의 systemctl 은 unmask --runtime 을 못 하므로 잠금 링크를 직접 지운다.
for n in $(sed -n 's/^mask //p' $state); do
  l=$systemd_run_dir/${n%.service}.service
  if [ "$(readlink $l)" = /dev/null ]; then rm -f $l; systemctl daemon-reload; fi
done
l=0
for n in $(sed -n 's/^lock //p' $state); do
  d=$systemd_run_dir/${n%.service}.service.d
  [ -f $d/gpu_install.conf ] && { rm -f $d/gpu_install.conf; rmdir $d 2>/dev/null; l=1; }
done
[ $l = 1 ] && systemctl daemon-reload
while read -r k n; do
  case "$k" in mask|lock|modprobe) continue ;; esac
  echo "--- 다시 시작: $k $n"
  if [ "$k" = unit ]; then timeout 90 systemctl start "$n" </dev/null; else timeout 90 "$k" start "$n" </dev/null; fi ||
    { echo "GI_WHY=$n"; rc=1; }
done <$state
rm -f $state
exit $rc
)`

// AskKillJobs 는 드라이버를 설치할 서버에서 GPU 를 쓰는 프로세스를 보여 주고 강제 종료할지 한 번만 묻는다.
// y 면 설치 직전에 종료하고, n 이면 그 서버는 종료도 설치도 하지 않고 fail 로 둔다(fail_list.retry 에 남는다).
func AskKillJobs(in *bufio.Reader, out io.Writer, ts []*Target) error {
	var cand []*Target
	for _, t := range ts {
		if t.Fail == "" && t.Skip == "" && t.Status.GPUs > 0 && len(t.Status.GPUProcs) > 0 {
			cand = append(cand, t)
		}
	}
	if len(cand) == 0 {
		return nil
	}
	fmt.Fprintln(out, red+"GPU 를 사용 중인 프로세스가 있는 서버 (PID 사용자 실행시간 이름):")
	for _, t := range cand {
		fmt.Fprintf(out, "  %s\n", t.Host)
		for _, p := range t.Status.GPUProcs {
			fmt.Fprintf(out, "    %s\n", p)
		}
	}
	fmt.Fprintln(out, "y 를 입력하면 위 서버에서 설치 직전에 GPU 를 쓰는 프로세스를 모두 강제 종료합니다(그 사이 새로 시작한 것도 포함).")
	fmt.Fprintln(out, "프로세스를 다시 띄우는 서비스(화면 관리자 gdm 포함)·컨테이너도 멈추며, 그 안의 다른 작업도 끊깁니다. 멈춘 서비스·컨테이너는 설치가 끝나면 다시 켭니다.")
	fmt.Fprintln(out, "n 을 입력하면 위 서버는 설치하지 않습니다."+reset)
	for {
		fmt.Fprintf(out, "위 %d대의 프로세스를 강제 종료하고 설치할까요? y/n: ", len(cand))
		s, err := in.ReadString('\n')
		switch strings.TrimSpace(s) {
		case "y", "Y":
			for _, t := range cand {
				t.KillJobs = true
			}
			return nil
		case "n", "N":
			for _, t := range cand {
				t.Fail = "gpu in use(not killed)"
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("강제 종료 여부를 받지 못했습니다: %w", err)
		}
		fmt.Fprintln(out, "잘못된 입력입니다.")
	}
}

// KillAll 은 설치할 모든 서버에서 GPU 를 쓰는 프로세스를 종료하게 한다. 프로세스는 작업 시작 전에만 확인하고
// (AskKillJobs 에서 n 인 서버는 빠진다), 시작한 뒤에 생긴 것은 묻지 않고 종료한다.
func KillAll(out io.Writer, ts []*Target) {
	n := 0
	for _, t := range ts {
		if t.Fail == "" && t.Skip == "" && !t.DcgmOnly && !t.RemoveOnly {
			t.KillJobs = true
			n++
		}
	}
	if n > 0 {
		fmt.Fprintln(out, red+"드라이버를 설치하는 서버에서는 GPU 를 쓰는 프로세스를 모두 강제 종료합니다(작업을 시작한 뒤 생긴 것 포함, DCGM 은 설치하는 동안 중지)."+reset)
	}
}

// splitBusy 는 드라이버를 설치할 서버 중 현황 수집 때 GPU 를 쓰는 프로세스가 있던 서버(busy)를 나눈다.
func splitBusy(ts []*Target) (free, busy []*Target) {
	for _, t := range ts {
		if t.Fail == "" && t.Skip == "" && !t.DcgmOnly && !t.RemoveOnly && t.Status.GPUs > 0 && len(t.Status.GPUProcs) > 0 {
			busy = append(busy, t)
		} else {
			free = append(free, t)
		}
	}
	return free, busy
}

// installInOrder 는 프로세스가 없는 서버를 먼저 모두 끝낸 뒤, 프로세스가 있는 서버를 진행할지 묻고 설치한다.
// n 이거나 답을 받지 못하면 그 서버는 설치하지 않는다.
func installInOrder(in *bufio.Reader, out io.Writer, ts []*Target, parallel int, install func(*Target)) {
	free, busy := splitBusy(ts)
	KillAll(out, free)
	RunParallel(free, parallel, install)
	if len(busy) == 0 {
		return
	}
	fmt.Fprintln(out, "\n프로세스가 없는 서버의 작업이 끝났습니다.")
	if err := AskKillJobs(in, out, busy); err != nil {
		fmt.Fprintln(out, err)
		for _, t := range busy {
			t.Fail = "gpu in use(not killed)"
		}
		return
	}
	KillAll(out, busy)
	RunParallel(busy, parallel, install)
}

// killJobs 는 GPU 를 쓰는 프로세스를 종료하고 모듈을 내린다. 모듈이나 프로세스가 남으면 t.Fail 을 채우고
// rc!=0 을 돌려준다(설치하지 않는다). rc<0 이면 원격 스크립트가 아직 돌고 있을 수 있다.
func killJobs(cfg *Config, t *Target, l *hostLog, again int) int {
	l.say("GPU 사용 프로세스 강제 종료·모듈 언로드 중")
	out, rc := l.run(cfg, "GPU 사용 프로세스 강제 종료·모듈 언로드", gpuKillScript(again), killTimeout)
	if rc != 0 {
		t.Fail = "gpu process kill failed"
		l.say("fail: GPU 사용 프로세스 종료 또는 모듈 언로드에 실패했습니다(rc=%d)", rc)
		l.sayWhy(out)
	}
	return rc
}

// sayWhy 는 원격 출력의 GI_WHY= 줄을 화면에도 보여 준다(최대 10줄, 전체는 호스트 로그에 있다).
func (l *hostLog) sayWhy(out string) {
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(line, "GI_WHY="); ok && n < 10 {
			l.say("  원인: %s", v)
			n++
		}
	}
}

// restoreStopped 는 설치하느라 멈춘 서비스·컨테이너를 다시 켠다. 못 켜도 설치 결과는 바꾸지 않는다.
func restoreStopped(cfg *Config, l *hostLog) {
	if out, rc := l.run(cfg, "멈춘 서비스 다시 시작", restoreScript, killTimeout); rc != 0 {
		l.say("경고: 멈춘 서비스·컨테이너를 모두 다시 켜지 못했습니다. 대상 서버에서 확인하세요")
		l.sayWhy(out)
	}
}
