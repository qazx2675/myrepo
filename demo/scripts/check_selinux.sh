#!/bin/bash
f=/etc/selinux/config
v=$(grep ^SELINUX= $f | cut -d= -f2)
if [ "$v" = disabled ]; then
  echo "OK"
else
  echo "FAIL selinux $v"
fi
