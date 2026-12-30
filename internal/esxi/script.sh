set -u

WORK_DIR="/tmp/esxi_vmdel_$$"
mkdir -p "$WORK_DIR" || {
  echo "VMRES|ALL|FAIL|cannot_create_workdir"
  exit 1
}
trap 'rm -r -f -- "$WORK_DIR"' EXIT INT TERM

ALLVMS="$WORK_DIR/allvms"
vim-cmd vmsvc/getallvms > "$ALLVMS" 2>"$WORK_DIR/getallvms.err" || {
  err_msg="$(tr '\n\r|' '   ' < "$WORK_DIR/getallvms.err" 2>/dev/null)"
  echo "VMRES|ALL|FAIL|getallvms_failed:${err_msg}"
  exit 1
}

wait_step() {
  if command -v usleep >/dev/null 2>&1; then
    usleep 500000 2>/dev/null
    return 1
  fi
  sleep 1
  return 2
}

emit_res() {
  vm="$1"
  status="$2"
  detail="$3"
  detail="$(printf '%s' "$detail" | tr '\r\n|' '   ')"
  echo "VMRES|${vm}|${status}|${detail}"
}

get_vm_line() {
  target="$1"
  file="$2"
  awk -v target="$target" '
    $1 ~ /^[0-9]+$/ && $2 == target {
      print
      exit
    }
  ' "$file"
}

get_power_state() {
  vmid="$1"
  out="$(vim-cmd vmsvc/power.getstate "$vmid" 2>/dev/null || true)"
  case "$out" in
    *"Powered off"*) echo "powered_off" ;;
    *"Powered on"*) echo "powered_on" ;;
    *"Suspended"*) echo "suspended" ;;
    *) echo "unknown" ;;
  esac
}

find_world_id() {
  target="$1"
  esxcli vm process list 2>/dev/null | awk -v target="$target" '
    /^[^[:space:]]/ { wid = "" }
    /^[[:space:]]*World ID:[[:space:]]*/ {
      sub(/^[[:space:]]*World ID:[[:space:]]*/, "")
      sub(/[[:space:]]*$/, "")
      wid = $0
    }
    /^[[:space:]]*Display Name:[[:space:]]*/ {
      sub(/^[[:space:]]*Display Name:[[:space:]]*/, "")
      sub(/[[:space:]]*$/, "")
      if ($0 == target && wid != "") {
        print wid
        exit
      }
    }
  '
}

is_safe_rel_dir() {
  rel="$1"
  case "$rel" in
    ""|"."|".."|/*|../*|*/..|*/../*) return 1 ;;
  esac
  return 0
}

is_safe_ds() {
  ds="$1"
  case "$ds" in
    ""|"."|".."|*/*|*".."*) return 1 ;;
  esac
  return 0
}

is_safe_vm_dir() {
  d="$1"
  case "$d" in
    /vmfs/volumes/*/*) ;;
    *) return 1 ;;
  esac
  case "$d" in
    *".."*|"/vmfs/volumes/"|"/vmfs/volumes/*/"|*/) return 1 ;;
  esac
  return 0
}

resolve_real() {
  p="$1"
  if command -v readlink >/dev/null 2>&1; then
    rp="$(readlink -f "$p" 2>/dev/null || true)"
    if [ -n "$rp" ]; then
      echo "$rp"
      return 0
    fi
  fi
  echo "$p"
}

is_dir_referenced_by_file() {
  target_dir="$1"
  file="$2"
  target_real="$(resolve_real "$target_dir")"
  target_ds="$(basename "$(dirname "$target_dir")")"
  target_rel="$(basename "$target_dir")"

  while IFS= read -r line; do
    case "$line" in
      [0-9]*) ;;
      *) continue ;;
    esac
    ds="$(printf '%s\n' "$line" | sed -n 's/.*\[\([^]]*\)\][[:space:]][[:space:]]*.*/\1/p')"
    rel_vmx="$(printf '%s\n' "$line" | sed -n 's/.*\[[^]]*\][[:space:]][[:space:]]*\(.*\.vmx\).*/\1/p')"
    if [ -z "$ds" ] || [ -z "$rel_vmx" ]; then
      continue
    fi
    case "$rel_vmx" in
      */*) rel_dir="${rel_vmx%/*}" ;;
      *) continue ;;
    esac
    if [ "$ds" = "$target_ds" ] && [ "$rel_dir" = "$target_rel" ]; then
      return 0
    fi
    cand="/vmfs/volumes/${ds}/${rel_dir}"
    if [ "$cand" = "$target_dir" ]; then
      return 0
    fi
    cand_real="$(resolve_real "$cand")"
    if [ "$cand_real" = "$target_real" ]; then
      return 0
    fi
  done < "$file"
  return 1
}

wait_for_power_off() {
  vmid="$1"
  timeout_sec="$2"
  max_half=$((timeout_sec * 2))
  elapsed_half=0
  while [ "$elapsed_half" -lt "$max_half" ]; do
    st="$(get_power_state "$vmid")"
    if [ "$st" = "powered_off" ]; then
      return 0
    fi
    wait_step
    elapsed_half=$((elapsed_half + $?))
  done
  st="$(get_power_state "$vmid")"
  [ "$st" = "powered_off" ]
}

wait_for_world_gone() {
  vm="$1"
  timeout_sec="$2"
  max_half=$((timeout_sec * 2))
  elapsed_half=0
  while [ "$elapsed_half" -lt "$max_half" ]; do
    wid="$(find_world_id "$vm")"
    if [ -z "$wid" ]; then
      return 0
    fi
    wait_step
    elapsed_half=$((elapsed_half + $?))
  done
  [ -z "$(find_world_id "$vm")" ]
}

delete_one_vm() {
  vm="$1"
  line="$(get_vm_line "$vm" "$ALLVMS")"

  if [ "$DRYRUN" = "1" ]; then
    if [ -n "$line" ]; then
      vmid="$(printf '%s\n' "$line" | awk '{print $1}')"
      ds="$(printf '%s\n' "$line" | sed -n 's/.*\[\([^]]*\)\][[:space:]][[:space:]]*.*/\1/p')"
      rel_vmx="$(printf '%s\n' "$line" | sed -n 's/.*\[[^]]*\][[:space:]][[:space:]]*\(.*\.vmx\).*/\1/p')"
      rel_dir=""
      case "$rel_vmx" in
        */*) rel_dir="${rel_vmx%/*}" ;;
      esac
      vm_dir=""
      if is_safe_ds "$ds" && is_safe_rel_dir "$rel_dir"; then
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
    vmid="$(printf '%s\n' "$line" | awk '{print $1}')"
    ds="$(printf '%s\n' "$line" | sed -n 's/.*\[\([^]]*\)\][[:space:]][[:space:]]*.*/\1/p')"
    rel_vmx="$(printf '%s\n' "$line" | sed -n 's/.*\[[^]]*\][[:space:]][[:space:]]*\(.*\.vmx\).*/\1/p')"
    rel_dir=""
    case "$rel_vmx" in
      */*) rel_dir="${rel_vmx%/*}" ;;
    esac
    if is_safe_ds "$ds" && is_safe_rel_dir "$rel_dir"; then
      vm_dir="/vmfs/volumes/${ds}/${rel_dir}"
    fi

    state="$(get_power_state "$vmid")"
    if [ "$state" != "powered_off" ]; then
      vim-cmd vmsvc/power.off "$vmid" >/dev/null 2>&1 || true
      if ! wait_for_power_off "$vmid" "$POWEROFF_TIMEOUT"; then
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
        # Re-check if VM is already gone from inventory before reporting failure.
        post_check_file="$WORK_DIR/post_err_${vm}.allvms"
        vim-cmd vmsvc/getallvms > "$post_check_file" 2>/dev/null || true
        if [ -n "$(get_vm_line "$vm" "$post_check_file")" ]; then
          dmsg="$(tr '\r\n|' '   ' < "$destroy_err" 2>/dev/null)"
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
    # Not in inventory: clean leftover /vmfs/volumes/*/<vm> directories if unreferenced and not running.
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

  # Post-delete verification: ensure immediate recreation is safe.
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
