# gosh 자동 실행 — 대화형 로그인(ssh 접속 등) 때 이 서버가 etc/autostart.conf 의 호스트 이름 패턴과 맞으면
# 로그인 셸을 gosh 로 바꾼다 (exec: 접속 하나에 gosh 하나, 접속을 끊으면 함께 끝남).
#
# 쓰는 법: ~/.login 맨 끝(내 계정만) 또는 /etc/csh.login 맨 끝(이 서버 모든 계정)에 아래 한 줄을 넣는다.
#   if ( { /usr/bin/timeout 5 /usr/bin/test -r __GOSH_HOME__/autostart.csh } ) source __GOSH_HOME__/autostart.csh
# NFS 가 마운트되지 않았거나 응답이 없으면(5초) 이 파일을 읽지 않고 평소 셸 그대로다.
#
# 자동 실행하지 않는 경우: scp·ssh 명령 실행(비대화형), 이미 gosh 안, 이 서버에서 gosh 를 쓰는 중(su - 등),
#   GOSH_NO_AUTO 환경변수, ~/.gosh/noauto 파일.  이유 보기: __GOSH_HOME__/bin/gosh -autostart-check -v
# 이번 한 번만 평소 셸로:  ssh -t 서버 env GOSH_NO_AUTO=1 tcsh -l
if ( $?prompt && ! $?GOSH_ACTIVE && ! $?GOSH_NO_AUTO ) then
    # $status 는 endif 같은 줄에서도 바뀌므로 검사 바로 뒤에 받아 둔다
    set _gosh_auto=1
    if ( -x /usr/bin/timeout ) then
        /usr/bin/timeout 5 __GOSH_HOME__/bin/gosh -autostart-check
        set _gosh_auto=$status
    else
        __GOSH_HOME__/bin/gosh -autostart-check
        set _gosh_auto=$status
    endif
    if ( "$_gosh_auto" == "0" ) then
        unset _gosh_auto
        exec __GOSH_HOME__/bin/gosh -auto
    endif
    unset _gosh_auto
endif
