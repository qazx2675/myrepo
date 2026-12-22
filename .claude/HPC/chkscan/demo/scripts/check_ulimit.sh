#!/bin/bash
MIN=65536
conf=/etc/security/limits.conf
cur=$(awk '$3=="nofile"{print $4}' $conf | tail -1)
if [ "${cur:-0}" -ge $MIN ]; then
  echo "OK"
else
  echo "FAIL ulimit nofile $cur"
fi
