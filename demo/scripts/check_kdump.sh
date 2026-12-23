#!/bin/bash
want=$(get_kdump_size $(uname -r))
now=$(cat /sys/kernel/kexec_crash_size)
if [ "$now" = "$want" ]; then
  echo "OK"
else
  echo "FAIL kdump $now"
fi
