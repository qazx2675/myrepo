#!/bin/bash
c=/etc/sssd/sssd.conf
site=$(awk -F= '/^ldap_uri/{print $2}' $c)
if [ -z "$site" ]; then
  echo "FAIL ldap_site empty"
else
  echo "INFO ldap $site"
fi
