set -u

CR="$(printf '\r')"
NL='
'
TAB="$(printf '\t')"

WORK_DIR="/tmp/esxi_vmdel_$$"
mkdir -p "$WORK_DIR" || {
  echo "VMRES|ALL|FAIL|cannot_create_workdir"
  exit 1
}
trap 'rm -r -f -- "$WORK_DIR"' EXIT INT TERM

flatten_str() {
  _fs="$1"
  while :; do
    case "$_fs" in
      *"$CR"*) _fs="${_fs%%"$CR"*} ${_fs#*"$CR"}" ;;
      *) break ;;
    esac
  done
  while :; do
    case "$_fs" in
      *"$NL"*) _fs="${_fs%%"$NL"*} ${_fs#*"$NL"}" ;;
      *) break ;;
    esac
  done
  while :; do
    case "$_fs" in
      *"|"*) _fs="${_fs%%|*} ${_fs#*|}" ;;
      *) break ;;
    esac
  done
  printf '%s' "$_fs"
}

flatten_file() {
  _ff="$1"
  _out=""
  if [ -f "$_ff" ]; then
    while IFS= read -r _fl || [ -n "$_fl" ]; do
      _fl="${_fl%"$CR"}"
      if [ -n "$_out" ]; then
        _out="${_out} ${_fl}"
      else
        _out="$_fl"
      fi
    done < "$_ff"
  fi
  flatten_str "$_out"
}

trim_ws() {
  _ts="$1"
  while :; do
    case "$_ts" in
      " "*|"$TAB"*) _ts="${_ts#?}" ;;
      *) break ;;
    esac
  done
  while :; do
    case "$_ts" in
      *" "|*"$TAB"|*"$CR") _ts="${_ts%?}" ;;
      *) break ;;
    esac
  done
  printf '%s' "$_ts"
}

emit_res() {
  _ev_vm="$1"
  _ev_st="$2"
  _ev_dt="$(flatten_str "$3")"
  printf 'VMRES|%s|%s|%s\n' "$_ev_vm" "$_ev_st" "$_ev_dt"
}

ALLVMS="$WORK_DIR/allvms"
vim-cmd vmsvc/getallvms > "$ALLVMS" 2>"$WORK_DIR/getallvms.err" || {
  err_msg="$(flatten_file "$WORK_DIR/getallvms.err")"
  emit_res "ALL" "FAIL" "getallvms_failed:${err_msg}"
  exit 1
}

wait_step() {
  if usleep 500000 >/dev/null 2>&1; then
    return 1
  fi
  sleep 1
  return 2
}

get_vm_line() {
  _target="$1"
  _file="$2"
  (
    set -f
    while IFS= read -r _l || [ -n "$_l" ]; do
      _l="${_l%"$CR"}"
      IFS=" $TAB"
      set -- $_l
      _id="${1:-}"
      _nm="${2:-}"
      case "$_id" in
        ""|*[!0-9]*) continue ;;
      esac
      if [ "$_nm" = "$_target" ]; then
        printf '%s\n' "$_l"
        exit 0
      fi
    done < "$_file"
  )
}

get_vmid() {
  (
    set -f
    IFS=" $TAB"
    set -- $1
    printf '%s' "${1:-}"
  )
}

parse_vmx_path() {
  _pv_line="$1"
  ds=""
  rel_dir=""
  case "$_pv_line" in
    *"["*"]"*) ;;
    *) return 1 ;;
  esac
  _after_open="${_pv_line#*[}"
  ds="${_after_open%%]*}"
  _after_close="${_after_open#*]}"
  while :; do
    case "$_after_close" in
      " "*|"$TAB"*) _after_close="${_after_close#?}" ;;
      *) break ;;
    esac
  done
  case "$_after_close" in
    *.vmx*) _rel_vmx="${_after_close%%.vmx*}.vmx" ;;
    *) return 1 ;;
  esac
  case "$_rel_vmx" in
    */*) rel_dir="${_rel_vmx%/*}" ;;
    *) rel_dir="" ;;
  esac
  return 0
}

get_power_state() {
  _vmid="$1"
  _out="$(vim-cmd vmsvc/power.getstate "$_vmid" 2>/dev/null || true)"
  case "$_out" in
    *"Powered off"*) echo "powered_off" ;;
    *"Powered on"*) echo "powered_on" ;;
    *"Suspended"*) echo "suspended" ;;
    *) echo "unknown" ;;
  esac
}

find_world_id() {
  _target="$1"
  _wid=""
  _pf="$WORK_DIR/proclist_${_target}.tmp"
  esxcli vm process list > "$_pf" 2>/dev/null || { rm -r -f -- "$_pf"; return 0; }
  while IFS= read -r _pl || [ -n "$_pl" ]; do
    _pl="${_pl%"$CR"}"
    case "$_pl" in
      ""|" "*|"$TAB"*) ;;
      *) _wid="" ;;
    esac
    _tr="$(trim_ws "$_pl")"
    case "$_tr" in
      "World ID:"*)
        _wid="$(trim_ws "${_tr#World ID:}")"
        ;;
      "Display Name:"*)
        _dn="$(trim_ws "${_tr#Display Name:}")"
        if [ "$_dn" = "$_target" ] && [ -n "$_wid" ]; then
          printf '%s' "$_wid"
          rm -r -f -- "$_pf"
          return 0
        fi
        ;;
    esac
  done < "$_pf"
  rm -r -f -- "$_pf"
}

is_safe_rel_dir() {
  case "$1" in
    ""|"."|".."|/*|../*|*/..|*/../*) return 1 ;;
  esac
  return 0
}

is_safe_ds() {
  case "$1" in
    ""|"."|".."|*/*|*".."*) return 1 ;;
  esac
  return 0
}

is_safe_vm_dir() {
  case "$1" in
    /vmfs/volumes/*/*) ;;
    *) return 1 ;;
  esac
  case "$1" in
    *".."*|"/vmfs/volumes/"|"/vmfs/volumes/*/"|*/) return 1 ;;
  esac
  return 0
}

resolve_real() {
  _p="$1"
  _rp="$(readlink -f "$_p" 2>/dev/null || true)"
  if [ -n "$_rp" ]; then
    printf '%s\n' "$_rp"
    return 0
  fi
  printf '%s\n' "$_p"
}

is_dir_referenced_by_file() {
  _target_dir="$1"
  _file="$2"
  _target_real="$(resolve_real "$_target_dir")"
  _parent="${_target_dir%/*}"
  _target_ds="${_parent##*/}"
  _target_rel="${_target_dir##*/}"

  while IFS= read -r _rl || [ -n "$_rl" ]; do
    _rl="${_rl%"$CR"}"
    case "$_rl" in
      [0-9]*) ;;
      *) continue ;;
    esac
    if ! parse_vmx_path "$_rl"; then
      continue
    fi
    if [ -z "$ds" ] || [ -z "$rel_dir" ]; then
      continue
    fi
    if [ "$ds" = "$_target_ds" ] && [ "$rel_dir" = "$_target_rel" ]; then
      return 0
    fi
    _cand="/vmfs/volumes/${ds}/${rel_dir}"
    if [ "$_cand" = "$_target_dir" ]; then
      return 0
    fi
    _cand_real="$(resolve_real "$_cand")"
    if [ "$_cand_real" = "$_target_real" ]; then
      return 0
    fi
  done < "$_file"
  return 1
}

wait_for_stop() {
  _vmid="$1"
  _timeout_sec="$2"
  _max_half=$((_timeout_sec * 2))
  _elapsed_half=0
  while [ "$_elapsed_half" -lt "$_max_half" ]; do
    _st="$(get_power_state "$_vmid")"
    if [ "$_st" = "powered_off" ]; then
      return 0
    fi
    wait_step
    _elapsed_half=$((_elapsed_half + $?))
  done
  _st="$(get_power_state "$_vmid")"
  [ "$_st" = "powered_off" ]
}

wait_for_world_gone() {
  _vm="$1"
  _timeout_sec="$2"
  _max_half=$((_timeout_sec * 2))
  _elapsed_half=0
  while [ "$_elapsed_half" -lt "$_max_half" ]; do
    _wid="$(find_world_id "$_vm")"
    if [ -z "$_wid" ]; then
      return 0
    fi
    wait_step
    _elapsed_half=$((_elapsed_half + $?))
  done
  [ -z "$(find_world_id "$_vm")" ]
}

delete_one_vm() {
  vm="$1"
  line="$(get_vm_line "$vm" "$ALLVMS")"

  if [ "$DRYRUN" = "1" ]; then
    if [ -n "$line" ]; then
      vmid="$(get_vmid "$line")"
      vm_dir=""
      if parse_vmx_path "$line" && is_safe_ds "$ds" && is_safe_rel_dir "$rel_dir"; then
        vm_dir="/vmfs/volumes/${ds}/${rel_dir}"
      fi
      state="$(get_power_state "$vmid")"
      emit_res "$vm" "DRYRUN" "vmid=${vmid} state=${state} dir=${vm_dir}"
      return 0
    fi

    found_dirs=""
    for d in /vmfs/volumes/*/"$vm"; do
      if [ -d "$d" ] && is_safe_vm_dir "$d"; then
        if [ -n "$found_dirs" ]; then
          found_dirs="${found_dirs},${d}"
        else
          found_dirs="$d"
        fi
      fi
    done
    if [ -n "$found_dirs" ]; then
      emit_res "$vm" "DRYRUN" "unregistered leftover_dir=${found_dirs}"
    else
      emit_res "$vm" "NOT_FOUND" "ready_to_create"
    fi
    return 0
  fi

  action="DELETED"
  vm_dir=""
  vmid=""

  if [ -n "$line" ]; then
    vmid="$(get_vmid "$line")"
    if parse_vmx_path "$line" && is_safe_ds "$ds" && is_safe_rel_dir "$rel_dir"; then
      vm_dir="/vmfs/volumes/${ds}/${rel_dir}"
    fi

    state="$(get_power_state "$vmid")"
    if [ "$state" != "powered_off" ]; then
      vim-cmd vmsvc/power.off "$vmid" >/dev/null 2>&1 || true
      if ! wait_for_stop "$vmid" "$STOP_TIMEOUT"; then
        wid="$(find_world_id "$vm")"
        if [ -n "$wid" ]; then
          esxcli vm process kill --type=hard --world-id="$wid" >/dev/null 2>&1 || true
          if ! wait_for_world_gone "$vm" 5; then
            wid="$(find_world_id "$vm")"
            if [ -n "$wid" ]; then
              esxcli vm process kill --type=force --world-id="$wid" >/dev/null 2>&1 || true
              wait_for_world_gone "$vm" 5 || true
            fi
          fi
        fi
      fi
    fi

    destroy_err="$WORK_DIR/destroy_${vm}.err"
    if ! vim-cmd vmsvc/destroy "$vmid" >/dev/null 2>"$destroy_err"; then
      unreg_err="$WORK_DIR/unreg_${vm}.err"
      if ! vim-cmd vmsvc/unregister "$vmid" >/dev/null 2>"$unreg_err"; then
        post_check_file="$WORK_DIR/post_err_${vm}.allvms"
        vim-cmd vmsvc/getallvms > "$post_check_file" 2>/dev/null || true
        if [ -n "$(get_vm_line "$vm" "$post_check_file")" ]; then
          dmsg="$(flatten_file "$destroy_err")"
          emit_res "$vm" "FAIL" "destroy_failed:${dmsg}"
          return 1
        fi
      fi
    fi

    fresh_allvms="$WORK_DIR/fresh_${vm}.allvms"
    vim-cmd vmsvc/getallvms > "$fresh_allvms" 2>/dev/null || : > "$fresh_allvms"

    if [ -n "$vm_dir" ] && [ -d "$vm_dir" ] && is_safe_vm_dir "$vm_dir"; then
      if ! is_dir_referenced_by_file "$vm_dir" "$fresh_allvms"; then
        rm -r -f -- "$vm_dir" 2>/dev/null || true
      fi
    fi
  else
    action="CLEANED_DIR"
    cleaned_any=0
    fresh_allvms="$WORK_DIR/fresh_${vm}.allvms"
    cp "$ALLVMS" "$fresh_allvms" 2>/dev/null || : > "$fresh_allvms"
    wid="$(find_world_id "$vm")"
    for d in /vmfs/volumes/*/"$vm"; do
      if [ ! -d "$d" ]; then
        continue
      fi
      if ! is_safe_vm_dir "$d"; then
        continue
      fi
      if is_dir_referenced_by_file "$d" "$fresh_allvms"; then
        emit_res "$vm" "FAIL" "dir_referenced_by_other_vm:${d}"
        return 1
      fi
      if [ -n "$wid" ]; then
        emit_res "$vm" "FAIL" "process_still_running:wid=${wid}"
        return 1
      fi
      rm -r -f -- "$d" 2>/dev/null || true
      cleaned_any=1
    done
    if [ "$cleaned_any" -eq 0 ]; then
      emit_res "$vm" "NOT_FOUND" "already_clean"
      return 0
    fi
  fi

  verify_allvms="$WORK_DIR/verify_${vm}.allvms"
  if ! vim-cmd vmsvc/getallvms > "$verify_allvms" 2>/dev/null; then
    emit_res "$vm" "FAIL" "verify_getallvms_failed"
    return 1
  fi
  if [ -n "$(get_vm_line "$vm" "$verify_allvms")" ]; then
    emit_res "$vm" "FAIL" "still_in_inventory"
    return 1
  fi

  if [ -n "$vm_dir" ] && [ -e "$vm_dir" ]; then
    emit_res "$vm" "FAIL" "dir_still_exists:${vm_dir}"
    return 1
  fi
  for d in /vmfs/volumes/*/"$vm"; do
    if [ -e "$d" ]; then
      if ! is_dir_referenced_by_file "$d" "$verify_allvms"; then
        emit_res "$vm" "FAIL" "dir_still_exists:${d}"
        return 1
      fi
    fi
  done

  rem_wid="$(find_world_id "$vm")"
  if [ -n "$rem_wid" ]; then
    emit_res "$vm" "FAIL" "process_still_running:wid=${rem_wid}"
    return 1
  fi

  emit_res "$vm" "$action" "verified_clean"
  return 0
}

idx=0
for vm in $TARGET_VMS; do
  idx=$((idx + 1))
  res_file="$WORK_DIR/res_${idx}"
  ( delete_one_vm "$vm" > "$res_file" 2>&1 ) &
done

wait

i=1
while [ "$i" -le "$idx" ]; do
  if [ -f "$WORK_DIR/res_${i}" ]; then
    cat "$WORK_DIR/res_${i}"
  fi
  i=$((i + 1))
done
