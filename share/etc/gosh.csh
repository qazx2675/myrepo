# gosh 세션 초기화 — gosh 가 하위 csh/tcsh 시작 직후 한 번 source 한다.
# 시스템·사용자 설정 파일은 건드리지 않고 이 세션 안에서만 적용된다. 직접 source 할 필요는 없다.
#
# 하는 일
#  1) 프롬프트 앞뒤에 보이지 않는 표지(OSC 7766)를 붙여 gosh 가 프롬프트 위치를 안다
#  2) tcsh 줄 편집(edit)을 끈다 — 입력 편집은 gosh 라인 에디터가 맡는다
#  3) PATH 끝에 <GOSH_HOME>/bin 을 붙인다 (시스템 설치본 우선, 없으면 번들 폴백)
#  4) VIMINIT 으로 격리 vimrc 를 쓴다 (/etc/vimrc, ~/.vimrc 무수정)
# 표지 문자(ESC, BEL)는 gosh 가 환경변수로 넘겨 준다. 직접 source 했을 때만 printf 로 만든다.
if ( $?GOSH_E && $?GOSH_B ) then
    set _ge="$GOSH_E"
    set _gb="$GOSH_B"
else
    set _ge=`printf '\033'`
    set _gb=`printf '\007'`
endif
if ( $?edit ) unset edit
if ( $?prompt ) then
    set _gp="$prompt:q"
else
    set _gp="%n@%m:%~%# "
endif
if ( "$_gp:q" == "" ) set _gp="%n@%m:%~%# "
# 나눈 화면(gosh -split)의 칸에서만 마지막 명령의 끝 코드를 함께 알린다
set _gx=""
if ( $?GOSH_SPLIT_PANE || $?GOSH_SPLIT_VIA ) set _gx=";%?"
set prompt="%{${_ge}]7766;A${_gx}${_gb}%}${_gp}%{${_ge}]7766;B${_gb}%}"
unset _gp
if ( $?GOSH_HOME ) then
    if ( "$path" !~ *"$GOSH_HOME/bin"* ) set path=( $path:q "$GOSH_HOME/bin" )
    if ( $?GOSH_VIMRC ) then
        setenv VIMINIT "source $GOSH_VIMRC"
    else
        setenv VIMINIT "source $GOSH_HOME/etc/vimrc"
    endif
endif
# 자동으로 뜬 gosh(경유해 들어간 서버·autostart)에서만: grep·egrep 을 번들 rgrep 으로 바꾼다.
# alias 라서 직접 친 명령에만 적용되고 스크립트는 원래 grep 을 쓴다. 끄기: setenv GOSH_NO_RGREP 1
if ( $?GOSH_RGREP && $?GOSH_HOME && $?prompt && ! $?GOSH_NO_RGREP ) then
    foreach _gn ( grep egrep )
        if ( ! -x "$GOSH_HOME/lnk/$_gn" ) continue
        set noglob
        set _gw=(`alias $_gn | tr -d '()'`)
        if ( $#_gw == 0 ) then
            alias $_gn "$GOSH_HOME/lnk/$_gn"
        else if ( "$_gw[1]" == "grep" || "$_gw[1]" == "egrep" ) then
            # 원래 alias 의 옵션(--color=auto 등)은 그대로 둔다
            alias $_gn "$GOSH_HOME/lnk/$_gw[1] $_gw[2-]"
        endif
        unset noglob
    end
    if ( $?_gw ) unset _gw
endif
# 지금 PATH 와 alias 이름을 gosh 에 알린다 (명령 색 표시·Tab 완성용, 화면에는 보이지 않음)
set _ga=`alias | awk '{print $1}'`
# tcsh 의 complete 설정(enhance·igncase = 대소문자 무시 완성)도 알려 gosh 완성이 따라간다
set _gc=""
if ( $?complete ) eval 'set _gc="$complete"'
# tcsh 기록 파일 위치도 알려 Ctrl+R 이 예전 csh 기록까지 찾게 한다
set _gh=""
if ( $?histfile ) eval 'set _gh="$histfile"'
# 경유 서버(setenv GOSH_SSH_JUMP jumphost)도 알려 ssh·scp 가 직접 닿지 않을 때 경유하게 한다 (없으면 아무 일 없음)
set _gj=""
if ( $?GOSH_SSH_JUMP ) eval 'set _gj="$GOSH_SSH_JUMP:q"'
echo -n "${_ge}]7766;P;${PATH}${_gb}${_ge}]7766;L;${_ga}${_gb}${_ge}]7766;C;${_gc}${_gb}${_ge}]7766;H;${_gh}${_gb}${_ge}]7766;J;${_gj}${_gb}"
unset _gj
unset _gh
unset _ga
# 사용자가 precmd 를 쓰지 않을 때만: 프롬프트마다
#  - PATH 를 gosh 에 알려 명령 색·Tab 완성에 쓴다
#  - 사용자가 set prompt 로 프롬프트를 바꿔 표지가 사라졌으면 다시 붙인다
if ( "`alias precmd`" == "" ) alias precmd 'set _gc=""; if ( $?complete ) eval '"'"'set _gc="$complete"'"'"'; set _gj=""; if ( $?GOSH_SSH_JUMP ) eval '"'"'set _gj="$GOSH_SSH_JUMP:q"'"'"'; echo -n "${_ge}]7766;P;${PATH}${_gb}${_ge}]7766;C;${_gc}${_gb}${_ge}]7766;J;${_gj}${_gb}"; set _gok=0; if ( "$prompt:q" =~ *7766* ) set _gok=1; if ( $_gok == 0 ) set prompt="%{${_ge}]7766;A${_gx}${_gb}%}${prompt:q}%{${_ge}]7766;B${_gb}%}"'
