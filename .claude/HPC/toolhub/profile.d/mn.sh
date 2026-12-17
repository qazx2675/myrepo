# toolhub-hook
# /etc/profile.d/mn.sh - toolhub(mn, mnc) 의 cd 연동 (bash)
#
# toolhub 가 "$HOME/.mn_cd" 에 쓴 `cd "<경로>"` 한 줄을 실행 직후 source 한다.
# (mn.sh 는 실행할 때마다 이 파일을 먼저 비운다.)
if [ -n "$BASH_VERSION" ]; then
    mn() { MN_HOOK=1 bash /usr/local/lib/toolhub/mn.sh tui "$@"; . "$HOME/.mn_cd"; }
    mnc() { MN_HOOK=1 bash /usr/local/lib/toolhub/mn.sh list "$@"; . "$HOME/.mn_cd"; }
fi
