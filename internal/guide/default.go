package guide

// DefaultHelp 는 <GOSH_HOME>/etc/help.txt 가 없을 때 쓰는 내장본이다 (share/etc/help.txt 와 같아야 한다).
const DefaultHelp = `# gosh 사용법입니다. gosh -h 는 전부, F2 · help 는 "== 도구" 구역만 보여 줍니다.
# 이 파일을 고치면 다음 F2 부터 바로 바뀝니다 (다시 빌드할 필요 없음).
# 형식: '== 제목' 은 구역 제목, '키  설명' 처럼 두 칸 이상 띄우면 왼쪽을 키로 보고 노란색으로 맞춥니다.
#       '#' 로 시작하는 줄은 보이지 않습니다. F2 에 남기려면 "== 도구" 제목을 지우지 마세요.
== 입력 편집
→                   회색 제안 완성: 치는 동안 예전 기록에서 이어질 명령이 회색으로 보이면 → 로만 넣습니다 (끄려면 setenv GOSH_GHOST off)
Ctrl+→ 또는 Alt+F   회색 제안을 한 단어만 넣기
Tab 또는 Esc Esc   명령·파일·폴더·호스트 이름 완성 (여러 개면 목록) — 회색 제안은 넣지 않음
                   명령 뒤에선 하위 명령·옵션·서비스 이름도 (systemctl st→status, sshd), -로 시작하면 옵션
                   목록에 짧은 설명이 붙고 짧은 옵션은 한 줄로 먼저 · ls -la 처럼 붙여 써도 확정 · 친 옵션은 목록에서 빠짐
                   gossh·pdsh·ssh 로 보내는 명령도 (따옴표 안 포함): gossh -w 호스트파일 "systemc → "systemctl (후보는 이 서버 기준)
                   설명 끄기: <설치경로>/etc/complete.conf 에 desc off 한 줄 (예시 complete.conf.sample)
Ctrl+D (줄 끝)      완성 후보 목록만 보기 (tcsh 와 같음) · set complete=enhance 면 대소문자 무시
Ctrl+R              기록 검색: 예전에 친 명령을 글자 몇 개로 찾습니다 (↑↓ 고르기 · Enter 넣기 · ESC 취소)
                    gosh 기록 전체와 tcsh ~/.history 까지 찾습니다
↑ / ↓               csh 처럼 바로 앞 / 뒤 명령    Alt+P / Alt+N  지금 친 앞부분으로 시작하는 기록만
Ctrl+A / Ctrl+E     줄 처음 / 줄 끝          Ctrl+← / Ctrl+→  단어 단위 이동
Ctrl+W / U / K      단어 / 앞쪽 / 뒤쪽 지우기    Ctrl+Y  지운 내용 다시 붙이기
Alt+.               이전 명령의 마지막 인자 넣기  Ctrl+L  화면 지우기
Ctrl+C              입력 취소                Ctrl+D  빈 줄에서 gosh 종료
(공백)명령          공백으로 시작한 명령은 기록에 남지 않습니다
여러 줄 붙여넣기    바로 실행하지 않고 묻습니다: y 차례로 실행 · e 한 줄로 넣기 · Esc 취소(기본)
                    한 줄 + 줄바꿈은 입력줄에만 넣고 Enter 를 기다립니다 (GOSH_PASTE=run 이면 예전처럼)
== 다른 서버로 이어 가기
ssh 호스트           etc/autostart.conf 의 호스트(예 svr*)면 접속한 서버에서도 gosh 가 이어서 뜸 (그 서버엔 설정 없음, NFS 에 닿지 않으면 평소 셸)
경유 서버           ~/.cshrc 에 setenv GOSH_SSH_JUMP jumphost → ping 이 안 닿는 서버는 ssh·scp 가 jumphost 경유(-J)로 접속
                    (F3 으로 이 창만 끄기·켜기 · gossh·goscp 와 이미 -J 를 쓴 줄은 그대로)
ssh -min 서버       최소 셸(/bin/sh)로 접속: autofs·NFS 가 멈춰 로그인 셸이 안 뜨는 서버용 (경유도 그대로, 나가기 exit)
                    명령은 로컬 폴더에서만 찾음. /usr/bin/uptime 처럼 전체 경로도 됨. 멈춘 폴더로 cd·ls 하거나 df 를 치면 다시 멈춤
ssh 가 멈추면       로그인 뒤 10초 넘게 셸이 안 뜨면 묻습니다: y 최소 셸로 · n 계속 기다리기 · Ctrl+C 취소
                    셸이 뜨기 전 Ctrl+C 는 언제나 접속 취소 · F4 로 이 창만 묻기 끄기·켜기 · 이미 들어간 뒤 멈추면 Enter 다음 ~. 으로 끊기
== 화면 나누기 (gosh -split)
gosh -split         창 하나에 터미널 네 개 (gosh -split 6 처럼 1~9개) · gosh -split -r  지난번 배치와 화면으로
다른 칸 클릭        그 칸으로 옮겨 바로 침 (F8 없이, 누른 것이 vim 등에 가지 않음)
끌기                누른 칸 안에서만 골라 바로 복사 · 두 번 눌러 단어 · 세 번 눌러 줄 · 칸이 좁아 접힌 줄은 한 줄로 복사
더 고르기           끌어 둔 뒤 (엔터로 출력이 나와도) Shift 를 누른 채 끝으로 가서 누르기 · Ctrl+누르기 · 오른쪽 단추 메뉴 "여기까지 고르기"
붙여넣기            가운데 단추 · Ctrl+Shift+V · 오른쪽 단추 메뉴 (터미널 자체 메뉴는 Shift+오른쪽 단추)
Alt+방향키          옆 칸으로 (크게 커진 vim 등에서는 그 프로그램에 그대로 감 → F8 다음 1~9)
F8 두 번            지금 칸을 크게 · 다시 두 번 누르면 원래대로 (vim·top·srv_handover 는 저절로 커졌다가 돌아옴)
F8 다음 Enter · x    새 터미널 열기 · 터미널 닫기 (exit 를 쳐도 닫힘, 옆 칸이 자리를 채움)
F8 다음 1~9         번호로 칸 옮기기         F8 다음 | · -  좌우 · 위아래로 나누기      F8 다음 h  칸만 빼기 (계속 돎)
F8 다음 마우스      노란 경계를 끌면 크기가 바뀜 (┼ 를 끌면 가로세로 함께) · 제목 단추로 나누기·크게·닫기 (Esc 로 끝)
                    왼쪽 목록의 터미널을 누르면 이름과 메모 적기
왼쪽 "다른 창" 클릭  그 창이 깜빡이고 제목과 탭 이름이 10초 동안 ● 이 창 으로 바뀜 (안 보이는 창은 10초 내내 깜빡임)
F8 다음 l · n · /    레이아웃 고르기·저장 · 이름과 메모 · 작업 찾기 (명령·서버·폴더·출력값, → 로 그때 출력 보기)
F8 다음 b · u · m    왼쪽 목록 숨기기 · 사용자 이름 고르기 · 마우스: 평소 → 안의 프로그램에 넘기기 → 끄기
F8 다음 f · q       F8 키를 프로그램에 보내기 · 모두 끝내기
PgUp · 마우스 휠    지난 출력 보기 (아무 키나 누르면 맨 아래로)
점의 색             노랑 깜빡임 실행 중 · 초록 성공 · 빨강 실패 · 파랑 ssh·전체 화면 프로그램 · 회색 대기
작업 기록 끄기      setenv GOSH_RECENT off (출력 기록만 끄기 setenv GOSH_SAVE off) · 글쇠 바꾸기 setenv GOSH_SPLIT_KEY f12
== 바로가기 lk
lk -s 이름          지금 폴더를 바로가기로 등록 (이름은 짧게 권장: 2~6자, 예 lk -s as)
lk 이름             그 폴더로 이동          lk  목록 · lk -d 이름  지우기
lk -n 이름 칸       칸 바꾸기: 1~9, 10번째부터 A~Z (예: lk -n as 1, lk -n logs B → 나머지는 한 칸씩 밀림)
Esc 다음 칸         빈 줄에서 Esc 를 누르고 3초 안에 번호(1~9)나 대문자(A~Z): 아래 줄 그 칸 폴더로 이동 (다른 키면 평소 입력)
상태줄 아래 줄      등록한 이름이 보입니다 (지금 폴더는 반전, 이 서버에 없는 폴더는 줄 그음)
== 한영
Ctrl+Space 또는 F9  한영 전환 (두벌식)        ESC  영문으로 (Vim 에서도)
시스템 입력기       ibus·fcitx 로 친 한글이 들어오면 상태바에 [IME:SYS]
== 강조 hl
hl 이름...          파일·폴더·명령 지정: 그 경로가 있는 디렉토리에서만 이름을 강조, 절대 경로는 어디서나
hl · hl -d · hl -c  목록 · 해제 · 전체 해제 (지정한 목록은 exit 뒤에도 남고 다른 창에도 반영)
ls 위 ★ hl 줄       화면에 바로 나오는 ls 위에 그 폴더의 hl 항목을 한 줄로 먼저 보여 줌 (ls 출력은 그대로, 끄기 setenv GOSH_HL_LS off)
색                  @DIR 디렉토리 @SCRIPT 스크립트(.sh 등) @TEXT 텍스트(.txt 등) @BIN 바이너리·명령
명령 | hl 단어      파이프 출력에서 글자 그대로 강조 (파일로 > 저장하면 색 없음)
== bash 습관
export K=V          setenv 로 바꿔 실행      K=V → set    (unset 은 csh 그대로, 환경변수는 unsetenv)
$(..) 2>&1 for 등   bash 로 자동 실행         :b 명령  bash 로 강제     :c 명령  변환 없이 csh 로
== 도구
ipinfo              ipinfo 호스트... · ipinfo -w hosts.txt · ipinfo -mac -w hosts.txt
unzi                unzi 파일... [-C 폴더] [-l 목록] [-o 덮어쓰기]
mn · mnc            경로 이동: mn 번호 · mn 키워드 · mn (화면에서 고르기) · mnc (목록)
                    mn·mnc 가 보여 주는 경로 목록은 <설치경로>/etc/dir.conf 에서 고칩니다
gossh · goscp       병렬 SSH · 병렬 복사 (서버에 설치본이 있으면 그쪽 우선)
                    gossh -w 호스트파일 -J 경유서버 "명령" → 모든 대상을 경유 서버를 거쳐 (경유 서버는 root·포트 22)
                    gossh -w 호스트파일 -spec → 서버 사양 항목을 글자로 골라 표로 (-spec AGK 처럼 바로)
                    gossh -b 로 묶인 요약 줄(svr[01-10],db1)은 그대로 -w 호스트파일에 넣어 씀
                    goscp -w 목록 → 목록 한 줄에 "서버 파일 /목적지" 세 칸이면 서버마다 다른 파일 (보내기 전 표로 보여 줌)
cmdpick 명령        명령 결과를 띄워 필요한 글자를 끌면 awk/grep/sed 후보 · Enter 하면 그 명령이 입력줄에 (실행은 Enter 한 번 더)
                    cmdpick 만 치고 결과 칸에 글을 붙여 넣어도 됨 (필터만 넣고 커서는 맨 앞) · Ctrl+끌기(또는 A)로 영역 더하기
                    gossh·pdsh 로 보낼 때는 후보에서 R (노란 칸): 따옴표 없는 한 단어로 넣고 커서 맨 앞 → 앞에 gossh -w 호스트파일
save 이름           이 창의 화면을 이름으로 계속 저장 (그만두기 save -off). 이름을 안 붙인 창은 파일로 남지 않음
gosh -r [이름]      새 터미널에서 저장한 화면을 다시 보고 이어서 씀 (이름이 없으면 목록, gosh 안에서는 resume)
                    화면 글자와 색만 되살림 (ssh 접속·실행 중이던 명령은 아님) · 같은 계정을 쓰는 사람은 볼 수 있음
                    서버에 다른 save 명령이 있으면 그쪽이 실행됨 → gosh -save 이름
ghist [단어]        지난 명령 검색 화면 (Ctrl+R 과 같음, 단어를 주면 미리 넣음) · Enter 는 입력줄에 넣기만
                    ghist -l [단어]  화면 없이 목록만 출력
사내 도구 안내      hl 로 지정한 스크립트·실행파일은 bash 스크립트 처럼 이름을 다 치면 옵션이 회색으로 보임 (입력되지는 않음)
                    예: hl config_check.sh → bash config_check.sh · 해제 hl -d · 안내 전체 끄기 setenv GOSH_GHOST off
kspart [호스트파일]  PXE 설치 대상의 kickstart 파티션 바꾸기 (원본은 그대로, 사본을 만들고 PXE 파일은 백업)
                    서버 목록: setenv GOSH_PXE_SERVERS pxe01,pxe02 · TFTP 폴더: GOSH_PXE_TFTP (기본 /var/lib/tftpboot)
                    키: F12 다음·적용 · F7 뒤로 · Tab 표↔설정 · 적용은 yes 를 쳐야 함 · 원복은 메뉴의 2
rgrep [옵션] 패턴    egrep 과 같은 옵션, 색인 없이 여러 파일을 동시에 검색 (-r 폴더 전체)
                    동시에 읽는 수: -j N 또는 RGREP_JOBS (NFS 기본 8) · rgrep -h 도움말
                    grep·egrep 대신 쓰기: rgrep --link (되돌리기 --unlink)
                    경유해 들어간 서버의 gosh 에서는 grep·egrep 이 자동으로 rgrep (끄기: setenv GOSH_NO_RGREP 1)
srv_handover        서비스 이관 대상 서버 점검·기록 화면 (접속·HT 점검, 이관 기록, 요청 문구, 현황 요약 s, 주간 메일 w)
                    srv_handover check 점검 1회 · cron install|remove 로 08:00·14:00·16:30 자동 점검
                    --auto 2시간마다 HW장애만 재조사 · --reset 점검 상태 초기화
== Vim (gosh 안에서 연 vim)
F6 (또는 F1)        Vim 치트시트 닫기/열기 (vim 을 열면 오른쪽에 자동으로 열림 · :Cheat 아래 / 창 안에서 m 으로 위치 바꿈)
#                   GNOME Terminal 은 F1 을 터미널 도움말로 가져가서 F6 을 같이 씁니다   F2  도구
:Cheat 오른쪽/아래  치트시트 위치 (창 안에선 m) · :Cheat 자동끔 / 자동켬  자동으로 열기 끄기/켜기
한글 상태 명령      입력기가 한글이어도 일반 모드의 i dd yy u x 등이 동작 · 마우스로 끌면 터미널 복사 · 휠은 커서 이동(화면 끝에서 스크롤)
F5 · :Find 단어     명령 찾기: 하고 싶은 일을 한글로 치면 맞는 vim 명령을 보여 줌 (예: 줄 삭제, 바꾸기)
F7                  빈 줄 모두 삭제 (:g/^$/d · u 로 되돌리기)
F3                  표 정렬: 커서가 있는 문단(빈 줄 사이)을 열 맞춤, 선택했으면 선택 줄만
F4                  펴기/합치기: 여러 항목 줄은 1줄 1항목, 한 항목씩이면 한 줄로 · 바로 다시 F4 는 원래 모양
:q                  도움말 창이 열려 있어도 한 번에 종료
u / Ctrl+R          되돌리기 / 다시 하기 (F3·F4 도 u 한 번에 되돌아감)   .  방금 한 일 반복
:e!                 저장한 상태로 다시 읽기 (저장 전 고친 내용 버림)
dd yy p x           줄 삭제 · 줄 복사 · 붙여넣기 · 글자 삭제 (3dd 처럼 숫자를 붙이면 여러 줄)
gg G /단어 n        처음 · 끝 · 단어 찾기 · 다음 찾기
== 안전
위험 명령           root 에서 rm -rf / · dd of=/dev/sd* · mkfs 등은 yes 와 명령을 그대로 입력해야 실행
vim 결과를 파이프로  vim 출력이 파이프·파일·명령 치환으로 가면 화면이 안 보인 채 멈춰서 실행하지 않음 (끄기 GOSH_GUARD off)
                    vim FILE | grep X 꼴은 "grep X FILE 로 할까요? [y/N]" (y 만 실행) · 그래도 쓰려면 \vim
exit                원래 csh 로 돌아가기
`
