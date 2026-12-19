# gosh — 지금 터미널 세션에만 gosh 별칭을 등록한다 (공용 ~/.cshrc·시스템 파일 무수정).
#
#   source /경로/gosh/.cshrc     → 이후 gosh 입력으로 시작, exit 로 원래 csh 복귀
#
# tcsh 는 $_ 로 이 파일 위치를 스스로 찾는다. 찾지 못하면 아래 _gosh_fallback 경로를 쓴다
# (install.sh 가 설치할 때 실제 경로로 바꿔 둔다).
set _gosh_fallback="__GOSH_HOME__"
set _gosh_home=""
set _gosh_cmd=($_)
if ( $#_gosh_cmd >= 2 ) then
    if ( "$_gosh_cmd[1]" == "source" && -f "$_gosh_cmd[2]" ) then
        set _gosh_home=`dirname "$_gosh_cmd[2]"`
        set _gosh_home=`cd "$_gosh_home" && pwd`
    endif
endif
if ( "$_gosh_home" == "" ) set _gosh_home="$_gosh_fallback"
if ( ! -x "$_gosh_home/bin/gosh" ) set _gosh_home="$_gosh_fallback"
if ( -x "$_gosh_home/bin/gosh" ) then
    alias gosh "$_gosh_home/bin/gosh"
    if ( $?prompt ) echo "gosh 준비됨: gosh 입력으로 시작, exit 로 복귀  ($_gosh_home)"
else
    echo "gosh: 실행 파일을 찾지 못했습니다. $_gosh_home/bin/gosh 또는 이 파일의 _gosh_fallback 경로를 확인하세요."
endif
unset _gosh_fallback _gosh_cmd _gosh_home
