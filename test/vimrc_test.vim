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
" F4 두 번: 가로·세로가 섞인 문단도 처음 모양 그대로 돌아온다 (들여쓰기 포함)
enew!
call setline(1, ['web01 web02', '  web03', 'web04', '', 'tail'])
call cursor(1, 1)
call GoshF4(0)
call Check('F4 섞임 펴기', ['web01', 'web02', 'web03', 'web04', '', 'tail'])
call cursor(3, 1)
call GoshF4(0)
call Check('F4 섞임 되돌림', ['web01 web02', '  web03', 'web04', '', 'tail'])
" 되돌린 뒤 다시 누르면 다시 편다 (계속 왕복)
call GoshF4(0)
call Check('F4 다시 펴기', ['web01', 'web02', 'web03', 'web04', '', 'tail'])
" 펴고 나서 내용을 고치면 기록을 버리고 보통 규칙(모두 한 항목 → 합치기)
call setline(2, 'web02x')
call GoshF4(0)
call Check('F4 고친 뒤', ['web01 web02x web03 web04', '', 'tail'])
" 합친 뒤 바로 F4 도 처음 모양으로
enew!
call setline(1, ['a', '   b', 'c'])
call GoshF4(0)
call Check('F4 합치기', ['a b c'])
call GoshF4(0)
call Check('F4 합침 되돌림', ['a', '   b', 'c'])
" :T :V 범위
enew!
silent! %delete _
call setline(1, ['', 'a', '', '', 'b', '  ', ''])
call GoshDelBlank()
call Check('F7 빈 줄 삭제', ['a', 'b', '  '])
call GoshDelBlank()
call Check('F7 빈 줄 없음', ['a', 'b', '  '])
silent! %delete _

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
" 기본 위치는 오른쪽 옆 (저장한 값·변수 없을 때)
call GoshCheat()
if bufwinnr('__gosh_cheat__') < 0 || winwidth(bufwinnr('__gosh_cheat__')) >= &columns
  call add(g:fail, '기본 위치가 오른쪽 옆이 아님')
endif
if empty(filter(getbufline(winbufnr(bufwinnr('__gosh_cheat__')), 1, 3), 'v:val =~# "F6 = 닫기"'))
  call add(g:fail, 'F6 닫기 안내가 위쪽에 없음')
endif
" F6 (GNOME Terminal 이 F1 을 가져갈 때 쓰는 키) 으로 닫고 다시 연다
if maparg('<F6>', 'n') !~# 'GoshCheat' || maparg('<F6>', 'i') !~# 'GoshCheat'
  call add(g:fail, 'F6 이 치트시트에 묶여 있지 않음')
endif
call feedkeys("\<F6>", 'xt')
if bufwinnr('__gosh_cheat__') >= 0 | call add(g:fail, 'F6 으로 안 닫힘') | endif
call feedkeys("\<F6>", 'xt')
if bufwinnr('__gosh_cheat__') < 0 | call add(g:fail, 'F6 으로 안 열림') | endif
call GoshCheat()
let g:gosh_cheat_pos = 'bottom'
call GoshCheat()
if bufwinnr('__gosh_cheat__') < 0 | call add(g:fail, 'F1 창이 안 열림') | endif
" 치트시트 위치: 안에서 m → 오른쪽 옆(세로 분할), 다시 m → 아래. 고른 위치는 파일에 남는다
let cw = bufwinnr('__gosh_cheat__')
let ch = winheight(cw)
execute cw . 'wincmd w'
call GoshCheatMove()
let cw = bufwinnr('__gosh_cheat__')
if cw < 0
  call add(g:fail, 'm 뒤 치트시트가 없음')
elseif winwidth(cw) >= &columns || winheight(cw) <= ch
  call add(g:fail, 'm 뒤 오른쪽 옆이 아님 ' . winwidth(cw) . 'x' . winheight(cw))
endif
if get(readfile(expand('~/.cache/gosh/vim_cheat_pos')), 0, '') !=# 'right'
  call add(g:fail, '오른쪽 위치가 저장 안 됨')
endif
if bufname('%') =~# '^__gosh_' | call add(g:fail, 'm 뒤 커서가 원래 창에 없음') | endif
call GoshCheat()
unlet! g:gosh_cheat_pos
call GoshCheat()
if winwidth(bufwinnr('__gosh_cheat__')) >= &columns | call add(g:fail, '저장된 오른쪽 위치로 다시 안 열림') | endif
" vimdiff 에서는 저장값과 상관없이 아래
call GoshCheat()
set diff
call GoshCheat()
if winwidth(bufwinnr('__gosh_cheat__')) < &columns | call add(g:fail, 'diff 인데 오른쪽에 열림') | endif
call GoshCheat()
set nodiff
execute bufwinnr('__gosh_cheat__') . 'wincmd w'
call GoshCheat()
call GoshCheat()
execute bufwinnr('__gosh_cheat__') . 'wincmd w'
call GoshCheatMove()
if get(readfile(expand('~/.cache/gosh/vim_cheat_pos')), 0, '') !=# 'bottom'
  call add(g:fail, '아래 위치가 저장 안 됨')
endif
if winwidth(bufwinnr('__gosh_cheat__')) < &columns | call add(g:fail, '다시 m 뒤 아래가 아님') | endif
" :Cheat 오른쪽 / :Cheat 아래 (편집 창에서 바로)
Cheat 오른쪽
if winwidth(bufwinnr('__gosh_cheat__')) >= &columns | call add(g:fail, ':Cheat 오른쪽 이 오른쪽이 아님') | endif
if bufname('%') =~# '^__gosh_' | call add(g:fail, ':Cheat 뒤 커서가 원래 창에 없음') | endif
Cheat 아래
if winwidth(bufwinnr('__gosh_cheat__')) < &columns | call add(g:fail, ':Cheat 아래 가 아래가 아님') | endif
if len(filter(range(1, winnr('$')), 'bufname(winbufnr(v:val)) ==# "__gosh_cheat__"')) != 1 | call add(g:fail, ':Cheat 뒤 치트시트 창이 하나가 아님') | endif
call GoshPaths()
if bufwinnr('__gosh_paths__') < 0 | call add(g:fail, 'F2 창이 안 열림') | endif
if bufname('%') =~# '^__gosh_' | call add(g:fail, 'F2 뒤 커서가 원래 창에 없음') | endif
" F5 명령 찾기 (아래 창 방식)
call GoshFind('줄 삭제')
let fw = bufwinnr('__gosh_find__')
if fw < 0
  call add(g:fail, 'F5 창이 안 열림')
else
  let fl = getbufline(winbufnr(fw), 1, '$')
  if empty(filter(copy(fl), 'v:val =~# "^ dd "'))
    call add(g:fail, 'F5 줄 삭제 에 dd 없음: ' . string(fl))
  endif
endif
call GoshFind('되돌리기')
let fl = getbufline(winbufnr(bufwinnr('__gosh_find__')), 1, '$')
if empty(filter(copy(fl), 'v:val =~# "^ u "'))
  call add(g:fail, 'F5 되돌리기 에 u 없음: ' . string(fl))
endif
call GoshFind('없는말zzz')
let fl = getbufline(winbufnr(bufwinnr('__gosh_find__')), 1, '$')
if empty(filter(copy(fl), 'v:val =~# "맞는 명령이 없습니다"'))
  call add(g:fail, 'F5 없는 말 안내 없음')
endif
doautocmd QuitPre
if winnr('$') != 1 | call add(g:fail, 'QuitPre 뒤 남은 창 ' . winnr('$')) | endif
" 팝업 방식 명령 찾기도 오류 없이 열리고 닫히는지
let g:gosh_no_popup = 0
call GoshFind('바꾸기')
doautocmd QuitPre
" :Cheat 자동끔 / 자동켬 은 파일에 남는다
Cheat 자동끔
if get(readfile(expand('~/.cache/gosh/vim_cheat_auto')), 0, '') !=# '0' | call add(g:fail, '자동끔 저장 안 됨') | endif
Cheat 자동켬
if get(readfile(expand('~/.cache/gosh/vim_cheat_auto')), 0, '') !=# '1' | call add(g:fail, '자동켬 저장 안 됨') | endif
" 한글 상태(두벌식 자모)로 친 일반 모드 명령: ㅇㅇ = dd, ㅕ = u (langmap 은 실제로 친 키에만 적용 → feedkeys)
enew!
call setline(1, ['one', 'two', 'three'])
normal! gg
call feedkeys("ㅇㅇ", "xt")
if getline(1, '$') != ['two', 'three'] | call add(g:fail, 'ㅇㅇ 이 dd 로 동작 안 함: ' . string(getline(1, '$'))) | endif
call feedkeys("ㅕ", "xt")
if getline(1, '$') != ['one', 'two', 'three'] | call add(g:fail, 'ㅕ 가 u 로 동작 안 함: ' . string(getline(1, '$'))) | endif
call feedkeys("ㅑ한글\<Esc>", "xt")
if getline(1) !=# '한글one' | call add(g:fail, 'ㅑ(i) 뒤 입력한 한글이 그대로가 아님: ' . getline(1)) | endif
call writefile(empty(g:fail) ? ['PASS'] : g:fail, $VT_OUT)
qa!
