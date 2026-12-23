#!/bin/bash
s=$(systemctl is-active chronyd)
if [ "$s" != active ]; then
  echo "FAIL chrony $s"
  exit 1
fi
echo "OK"
