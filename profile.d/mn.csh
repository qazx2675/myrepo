# toolhub-hook
# /etc/profile.d/mn.csh - toolhub(mn, mnc) 의 cd 연동 (csh/tcsh)
#
# 스크립트는 부모 쉘의 현재 디렉터리를 바꿀 수 없으므로,
# toolhub 가 "$HOME/.mn_cd" 에 쓴 `cd "<경로>"` 한 줄을 실행 직후 source 한다.
# mn.sh 는 실행할 때마다 이 파일을 먼저 비우므로 오류로 끝나도 source 는 안전하다.
# 예전 mn 과 같은 파일 이름이라 설치하면 예전 훅을 대체한다.
alias mn 'env MN_HOOK=1 bash /usr/local/lib/toolhub/mn.sh tui \!* ; source $HOME/.mn_cd'
alias mnc 'env MN_HOOK=1 bash /usr/local/lib/toolhub/mn.sh list \!* ; source $HOME/.mn_cd'
