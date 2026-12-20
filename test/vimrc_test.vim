" gosh vimrc 시험 — go test 의 TestVimrc 가 vim -Nu NONE -es -S 로 실행한다.
" 결과는 $VT_OUT 파일에 PASS 또는 실패 목록으로 남긴다.
source $GOSH_HOME/etc/vimrc
let g:fail = []
function! Check(name, want)
  let got = getline(1, '$')
  if got != a:want
    call add(g:fail, a:name . ': ' . string(got))
  endif
endfunction
" F3: 커서 문단만 표 정렬
enew!
call setline(1, ['a bb c', 'ddd e ff', '', 'x y', 'zz w'])
call cursor(1, 1)
call GoshF3(0)
call Check('F3 문단', ['a    bb  c', 'ddd  e   ff', '', 'x y', 'zz w'])
" F4: 펴기 → 다시 누르면 합치기
enew!
call setline(1, ['a b c', '', 'keep me'])
call cursor(1, 1)
call GoshF4(0)
call Check('F4 펴기', ['a', 'b', 'c', '', 'keep me'])
call cursor(2, 1)
call GoshF4(0)
call Check('F4 합치기', ['a b c', '', 'keep me'])
" :T :V 범위
enew!
call setline(1, ['a bb', 'ccc d', 'e f'])
2,3T
call Check(':T', ['a bb', 'ccc  d', 'e    f'])
1,2V
call Check(':V', ['a', 'bb', 'ccc', 'd', 'e    f'])
" 빈 줄에서 F3 은 아무것도 바꾸지 않는다
enew!
call setline(1, [''])
call GoshF3(0)
call Check('F3 빈 줄', [''])
" vimdiff 에서는 정렬하지 않는다
enew!
call setline(1, ['a b c'])
set diff
call GoshF4(0)
call Check('diff 보호', ['a b c'])
set nodiff
" F1(아래 창 방식)·F2 를 열고 QuitPre 가 함께 닫는지
let g:gosh_no_popup = 1
enew!
call GoshCheat()
if bufwinnr('__gosh_cheat__') < 0 | call add(g:fail, 'F1 창이 안 열림') | endif
call GoshPaths()
if bufwinnr('__gosh_paths__') < 0 | call add(g:fail, 'F2 창이 안 열림') | endif
if bufname('%') =~# '^__gosh_' | call add(g:fail, 'F2 뒤 커서가 원래 창에 없음') | endif
doautocmd QuitPre
if winnr('$') != 1 | call add(g:fail, 'QuitPre 뒤 남은 창 ' . winnr('$')) | endif
call writefile(empty(g:fail) ? ['PASS'] : g:fail, $VT_OUT)
qa!
