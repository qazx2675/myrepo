# CHANGELOG

## 2026-12-23 — v1.14.0 (번들 gossh 를 -J 있는 새 판으로)

- 사용자 선택: 번들 bin/gossh 를 gossh-standalone b57e9d1(master d7c6fc1 과 같은 소스)로 바꿈. `gossh -w 호스트파일 -J 경유서버 "명령"` 이면 모든 대상을 경유 서버를 거쳐 접속(경유 서버 계정 root·포트 22 고정), DNS 조회 한 번
- 명령을 원격에 넘기는 방식은 그대로: cmdpick R 로 넣은 명령을 새 gossh 로 직접·-J 경유 모두, 원격 tcsh·bash 에서 후보 8개 확인
- gosh 의 ssh·scp 경유(F3)는 gossh 를 건드리지 않음(그대로). help.txt 에 gossh -J 한 줄, README 예시 한 줄
- 번들 goscp 는 그대로(599bb58, 브랜치 최신은 7ef1581)
- 서버에 /usr/local/bin/gossh 가 있으면 PATH 순서상 그쪽이 먼저 실행됨
- 업그레이드: bin/gossh, bin/gosh(버전), etc/help.txt(고친 적 없으면)

## 2026-12-23 — v1.13.1 (번들 cmdpick v0.3.2: R 로 넣은 명령이 예전 gossh 에서도 그대로)

- 사용자 보고: cmdpick 명령을 gossh 로 보내면 syntax error, R 로 넣어도 안 됨. 실제 gossh 로 재현: 명령 앞뒤 따옴표를 잘라 내는 예전 gossh(strings.Trim)는 R 모양 끝 ' 를 잘라 원격 Unmatched ' / unexpected EOF. 번들·master gossh 는 R 이 됨. 큰따옴표로 감싸면 어느 gossh 든 awk syntax error
- cmdpick v0.3.2: R 모양 안에 따옴표 없이(역슬래시로) 넣어 예전 gossh·원격 bash·tcsh 모두 그대로. R 안내는 밝은 노랑 바탕 검은 글자. 한글 입력 상태에서 누른 R(ㄱ·ㄲ)·A·Q 도 같은 키로 (예전엔 한글 상태 R 이 아무 일 없음)
- 원인은 아직 확정 아님: 사용자 쪽 /usr/local/bin/gossh 가 쓰이고, 최신 gossh(-J 있는 판)에서는 예전 R 모양도 실제로 됨
- help.txt cmdpick 줄에 R 설명 한 줄
- 업그레이드: bin/cmdpick, bin/gosh(버전), etc/help.txt(고친 적 없으면)

## 2026-12-23 — v1.13.0 (경유 서버 이름은 예시로만, install.sh 기본값 없음)

- 사용자 선택: 공개 저장소의 문서·도움말·설치·시험·화면에서 실제 경유 서버 이름을 빼고 예시 이름 `jumphost` 로 씀 (예전 커밋 기록은 그대로)
- install.sh: "경유 서버 이름 (Enter=넣지 않음):" 으로 기본값 없음. 이름을 적으면 지금처럼 ~/.cshrc 끝에 한 줄, 그냥 Enter·n 이면 넣지 않고 넣을 줄만 안내. 이미 GOSH_SSH_JUMP 줄이 있으면 그대로
- 동작 변화 없음: 경유·F3 안내는 사용자가 설정한 이름을 그대로 보여 줌
- docs/confluence 그림 중 이름이 보이던 6장을 다시 찍음 (파일 이름·번호 그대로)
- 업그레이드: bin/gosh(버전 표시), etc/gosh.csh(주석 한 줄), etc/help.txt(고친 적 없으면)

## 2026-12-23 — v1.12.0 (install.sh 가 ~/.cshrc 에 경유 서버 한 줄)

- 사용자 요청: "install.sh에는 ~/.cshrc에도 추가 해줘". 설치 끝에 경유 서버 이름을 한 번 묻고, 실행한 계정의 ~/.cshrc 끝에 `setenv GOSH_SSH_JUMP 이름` 한 줄만 더함
- 기존 내용은 그대로(끝에 줄바꿈이 없으면 줄바꿈부터), 먼저 ~/.cshrc.gosh-bak.날짜 백업, 권한·소유자 그대로. .cshrc 가 없으면 그 한 줄로 새로 만듦. ~/.tcshrc 가 있으면 tcsh 가 읽는 그쪽에
- 묻지 않음: 이미 GOSH_SSH_JUMP 줄(주석 포함)이 있을 때(두 번 설치해도 한 줄), -y·터미널 없음(넣을 줄만 안내)
- 고치지 않음: n, 링크, 쓸 수 없음, 백업 실패, 쓸 수 없는 이름. 어느 경우든 설치는 계속
- 시험: install_test.go (새 파일·줄바꿈 없는 600 파일·두 번 설치·n·주석 줄·링크·.tcshrc·잘못된 이름·쓸 수 없음·-y·터미널 없음, 일찍 exit 하는 .cshrc 끝 값도 gosh 가 읽음)
- 업그레이드: bin/gosh(버전 표시만), 새 install.sh 로 실행하면 줄이 없을 때 한 번 물음. etc 는 v1.11.0 과 같음
- 문서: docs/confluence 에 Confluence 등록용 저장 형식 XHTML 두 판(그림 첨부 판, gosh-guide.html 첨부 판), 그림 36장(v1.12.0 새 화면: 경유 안내·F3·Tab 설명·install.sh 질문·cmdpick·F2), 한 파일 HTML 안내, build.py·check.py

## 2026-12-23 — v1.11.0 (F3 으로 ssh·scp 경유 켜기/끄기)

- 사용자 요청: "F3으로 해당기능 온오프를 진행하겠다. 온오프시도시 메시지도 나와야함". 셸 프롬프트에서 F3 = 이 창의 경유 끄기/켜기, 누를 때마다 한 줄 메시지(경유 서버 이름, 끌 때는 예전처럼 먼저 접속해야 한다는 안내)
- 새 창은 켜진 상태로 시작, 경유 서버 이름은 그대로 ~/.cshrc 의 GOSH_SSH_JUMP. 변수가 없으면 F3 은 넣을 줄만 안내. 직접 setenv 하면 다시 켜짐, unsetenv 끄기도 그대로
- 치던 줄·커서는 메시지 아래에 그대로 다시 그림. 하위 셸에 아무것도 보내지 않아 csh 변수·기록에 흔적 없음
- 프롬프트가 아닐 때(vim·less·top·원격 ssh·기록 검색·붙여넣기 확인 중) F3 은 지금처럼 그 프로그램·화면 몫 (vim F3 표 정렬 그대로)
- 접속 때 나오는 경유 안내의 "끄기" 를 F3 으로, 상태바 프롬프트 안내 끝에 F3 경유 끄기/켜기 (경유 서버가 있을 때만, 좁으면 먼저 빠짐), help.txt 한 줄
- 업그레이드: bin/gosh, etc/help.txt(고친 적 없으면)

## 2026-12-23 — v1.10.0 (직접 닿지 않는 서버는 경유 서버로 ssh -J)

- 사용자 요청: ssh 접속 때 경유 서버를 거치는 `ssh -J 경유서버 대상`. 사용자가 정한 것: 경유 서버는 .cshrc 에서 설정, 가벼운 ping 으로 안 닿으면 경유, scp 도 같은 방식, gossh·goscp 는 영향 없음, 간결한 안내, csh 사용·지금까지 고친 기능 그대로
- `setenv GOSH_SSH_JUMP jumphost` (~/.cshrc 또는 세션 중) 이 있을 때만 동작. gosh.csh 가 프롬프트마다 값을 알려 주고, 친 setenv·unsetenv 도 따라감 (사용자 precmd 가 있어도 .cshrc 값은 반영)
- gosh 는 친 `ssh`·`scp` 줄 앞에 `<설치경로>/bin/gosh -sshjump` 를 붙이고, 그 gosh 가 하위 셸의 실제 변수를 다시 보고 ssh -G(별칭)·ping 1회(1초)로 판단해 ssh `-J`, scp `-o ProxyJump=` 를 붙여 exec. 경유할 때만 안내 두 줄
- 그대로: 변수 없음, gossh·goscp, 이미 -J·ProxyJump·ProxyCommand(줄·ssh 설정), 대상·지금 서버가 경유 서버, alias, 원격 둘인 scp, ping 없음, OpenSSH 7.3 미만(안내 뒤 직접)
- 사용자 요청: install.sh 와 브랜치에 toolhub 최신본 포함, mn "자주 검색됨" 횟수가 쌓이게. 원인: gosh 설치본엔 기록 파일(etc/mn_stats.log)이 없었고 toolhub·gosh 둘 다 파일을 만들지 않아 횟수가 안 쌓였음
- install.sh: 새 설치·업그레이드(바뀐 것이 없을 때도) 모두 etc/mn_stats.log 가 없을 때만 빈 파일(666)로 만듦. 있으면 내용·권한 그대로, 못 만들면 안내만 하고 설치는 계속
- 번들 toolhub 를 최신 소스(master 9c22f0e, toolhub 브랜치 d4b7948: 추천작업에서 지워진 deploy_ldap.sh 명령 제거)로 다시 빌드. recommend.conf.sample 은 같음. 고친 dir.conf·recommend.conf 는 그대로
- 설치본으로 확인: mn 번호+Enter, mn 화면 마우스 더블클릭, lk Esc+번호 이동이 모두 자주 검색됨에 올라감
- 업그레이드: bin/gosh, bin/toolhub, etc/gosh.csh, etc/help.txt(고친 적 없으면), etc/mn_stats.log 새로(없을 때)

## 2026-12-23 — v1.9.2 (번들 cmdpick v0.3.1: gossh·pdsh 로 보낼 모양)

- 사용자 보고: cmdpick 이 만든 `awk 'NR==6{print $2,$3,$4}'` 를 gossh·pdsh 로 보내면 `{print ,,}` syntax error. 큰따옴표로 감싸면 csh 가 `$2` 를 빈 값으로 바꾸는 것이 원인 (cmdpick·gosh 잘못 아님, 따옴표 방식 문제)
- bin/cmdpick 을 cmdpick 브랜치 acb9363 (v0.3.1) 로 교체: 후보에서 `R` 을 누르면 명령 전체를 작은따옴표 한 단어로 입력줄에 넣고 커서를 맨 앞에 둠 → 앞에 `gossh -w hosts` 나 `pdsh -w 서버` 를 써 넣고 Enter. Enter 는 그대로
- gosh 코드는 그대로 (업그레이드로 바뀌는 파일: bin/cmdpick, bin/gosh 버전 표기)

## 2026-12-23 — v1.9.1 (번들 cmdpick v0.3.0)

- 사용자 요청: cmdpick 이 더 다양한 선택을 지원. `df -h` 에서 파티션과 `%` 를 뺀 숫자를 Ctrl 로 함께 골라도 명령이 나옴
- 단위 뺀 숫자, IP 자리, 괄호·따옴표 안 값, `키=값`, 확장자 뺀 이름. 한 줄만 골라도 첫 후보는 모든 줄에서 같은 칸. 딱 맞는 명령이 없으면 가장 비슷한 명령을 `비슷함:` 표시로
- 예전에 되던 선택의 후보는 그대로. gosh 코드는 바뀌지 않음 (업그레이드는 bin/cmdpick 과 버전 표기가 든 bin/gosh)

## 2026-12-23 — v1.9.0 (lk Esc 이동을 mn "자주 검색됨"에 더하기)

- 사용자 선택(B안): Esc+번호(1~9)·대문자(A~Z)로 실제 이동한 경우 1회를 mn(toolhub)의 "자주 검색됨" 횟수에 더함. 폴더가 없어 못 가면, `lk 이름` 으로 직접 이동하면 세지 않음
- toolhub 와 같은 파일·형식: `MN_STATS` 또는 dir.conf 폴더의 `mn_stats.log` 에 `<시각>\t<dir.conf 의 이름>` 한 줄. dir.conf 에 없는 폴더는 기록하지 않음 (링크로 같은 폴더면 같은 것으로 봄)
- 안전: 기록은 이동과 따로 뒤에서 하고 앞 기록이 안 끝났으면(NFS 지연) 건너뜀, 파일은 만들지 않고 쓸 수 없으면 조용히 건너뜀, 링크·FIFO 는 따라가지 않음, `setenv GOSH_MN_STATS off` 로 끔
- toolhub 는 그대로 (업그레이드는 bin/gosh 만)

## 2026-12-22 — v1.8.3 (프롬프트가 아래 상태창에 가려지던 문제)

- 사용자 보고: 언젠가부터 프롬프트가 아래 상태창 두 줄 자리에 가려져 안 보임, exit 뒤 다시 들어가면 정상
- 재현: less·top·vim 처럼 화면 전체를 쓰는 프로그램이 떠 있는 동안 터미널 창 크기를 바꾸고(ETX 다시 연결 포함) 끝내면, 터미널이 되돌린 커서가 상태줄 자리에 놓임. 스크롤 영역 밖이라 줄바꿈해도 밀리지 않아 그 뒤 프롬프트·출력이 계속 상태창에 가려짐
- 고침: 프롬프트마다 커서가 상태창 자리에 있으면 프롬프트 줄을 셸 영역 마지막 줄로 끌어올림 (이미 셸 영역 안이면 화면 변화 없음). ssh 에서 돌아올 때도 원격이 남긴 스크롤 영역을 먼저 풀고 자리를 만듦. 소프트 리셋(\e[!p, tput init 등)으로 풀린 스크롤 영역도 다시 잡음
- 끌어올릴 때 예전 상태줄 글자가 위쪽에 한 줄 남을 수 있음 (화면이 넘어가면 사라짐)

## 2026-12-22 — v1.8.2 (다른 서버에서 바꾼 hl 이 열려 있던 창에도 바로)

- 사용자 보고: 다른 서버에서 hl 을 지정하면, 이미 열려 있던 창에는 다시 접속해야 보였음
- 원인 1: 떠 있던 프롬프트는 예전 hl 목록을 들고 있어서, 그 창의 첫 명령(ls)에는 반영이 안 되고 그다음 프롬프트부터 반영됨 → 명령을 실행할 때도 목록이 바뀌었는지 보고 바로 반영
- 원인 2: NFS 는 stat 만 하면 최대 수십 초 묵은 시각을 줌 → hl·lk 목록 파일은 열어서 시각을 읽음 (서버에 다시 물어봄)
- 저장 자리·파일 형식은 그대로 (hl 은 lk 와 같은 `<설치경로>/var/`), 업그레이드는 bin/gosh 만

## 2026-12-22 — v1.8.1 (패턴 밖 서버로 ssh 할 때도 상태창 내림)

- 사용자 요청: autostart.conf 호스트 규칙이 아닌 서버로 ssh 해도, 그 서버에 있는 동안 아래 상태창·lk 줄을 내리고 화면 전체(행 수)를 넘기며, 나와서 돌아오면 다시 띄움 (v1.6.1 은 패턴 서버만)
- 그대로: 패턴 서버의 원격 gosh 이어 가기, `ssh 호스트 명령`·`-T`·`-N`·scp 는 상태창 유지, GOSH_SSH_AUTO off 는 원격 gosh 이어 가기만 끔

## 2026-12-22 — v1.8.0 (Tab 목록 다듬기, cmdpick 번들)

- 사용자 선택: Tab 개선 A~D (E 서비스 상태 색은 뺌). 사용자 조건: 지금까지 만든 기능은 동작 변화·버그 없이 그대로
- A: Tab 목록에 짧은 설명 (systemctl·journalctl·ls·dnf·nmcli·ip 등은 한글, 그 밖의 옵션은 man 의 첫 문장). 끄기: `etc/complete.conf` 에 `desc off`, 설명 고치기 `desc 명령 항목 설명`
- B: `ls -la` 처럼 붙여 쓴 짧은 옵션이 모두 그 명령의 옵션이면 Tab 으로 확정 (예전엔 삐 소리)
- C: 줄에 이미 친 옵션은 다음 목록에서 뺌
- D: 옵션 목록에서 짧은 옵션은 한 줄로 먼저, 긴 옵션은 아래
- cmdpick v0.2.0 을 번들에 넣음 (`bin/cmdpick`): 결과·붙여넣은 글을 끌어 awk/grep/sed 명령을 만들고 Enter 로 gosh 입력줄에 넣음 (실행 안 함). gosh 는 `/tmp/gosh_pick_<uid>_<pid>` 를 다음 프롬프트에서 읽어 입력줄에 넣고, 붙여넣은 글이면 커서를 맨 앞에 둠 (본인 소유 일반 파일만)
- install.sh: 업그레이드하면 `bin/cmdpick` 이 새로 생기고, v1.7.0 기본 help.txt 를 새 사용법으로 바꿈

## 2026-12-22 — v1.7.0 (Tab 으로 옵션·하위 명령 완성)

- 사용자 요청: 명령 옵션과 `systemctl status` 같은 하위 명령 자동완성. 사용자 조건: 지금까지 만든 기능은 동작 변화·버그 없이 그대로
- 명령 뒤 Tab: 하위 명령(systemctl, journalctl, service, hostnamectl, timedatectl, firewall-cmd, nmcli, ip, dnf/yum, rpm, tuned-adm, chronyc, virsh, ipmitool, podman/docker, git 등), 2단 하위 명령(nmcli con up, ip addr show, dnf clean all), 옵션 값(--type=, -u 유닛, --zone=)
- 서비스·유닛 이름은 /etc·/usr/lib systemd 유닛 폴더에서 (systemctl 을 실행하지 않음). `sshd` 처럼 .service 는 줄여 보여 주고, 점을 치면 전체 이름
- `-` 로 시작하는 단어: 표의 옵션, 표에 없는 명령은 man 페이지(로컬 .gz)에서 옵션을 뽑음. `--opt=` 처럼 값을 받는 옵션은 띄어쓰기 없이 이어 침
- `sudo 명령` 도 같은 완성, `sudo` 바로 뒤는 명령 이름
- 기존 동작 유지: 첫 단어 명령 완성, cd 폴더 완성, lk 이름, $변수, 경로(/ ./ ~), 호스트 이름, 대소문자 설정 그대로. 표에 후보가 없으면 예전처럼 파일 이름
- 표 덧붙이기: `etc/complete.conf` (예시 `etc/complete.conf.sample`, 업그레이드가 건드리지 않음)
- install.sh: v1.6.1 기본 help.txt 도 새 사용법으로 바꿈

## 2026-12-21 — v1.6.1 (ssh 로 넘어가도 상태창 하나)

- 사용자 보고 수정: a서버 gosh 에서 b서버로 넘어가면 아래 상태창이 두 겹으로 쌓이던 문제. autostart.conf 패턴 서버로 ssh 하는 동안 우리 상태창·lk 줄을 내리고 화면 전체를 넘김 → 원격 gosh 상태창 하나만 보임. 돌아오면 다시 띄움
- 실제 sshd 로 3번 오가기(lk 줄 있을 때 포함): 상태창 늘 하나, 화면 크기 원격 29·복귀 28/29 정상. 4단 연결·scp·명령 ssh 그대로, 90번 왕복 누적 없음

## 2026-12-21 — v1.6.0 (공용 서버로 ssh 하면 gosh 이어 가기)

- 사용자 설명: 우리 소유 서버엔 설치할 수 있지만 공용 서버엔 설정을 넣을 수 없어서, 우리 서버의 gosh 에서 공용 서버로 접속할 때 gosh 를 이어서 띄우려는 것
- gosh 안에서 `ssh 호스트` 가 etc/autostart.conf 패턴과 맞으면 `ssh -t 호스트 '…'` 로 바꿔, 원격에서 같은 NFS 경로의 gosh 를 띄움 (원격 서버엔 설정 없음). NFS 에 5초 안에 닿지 않으면 평소 로그인 셸
- 원격 gosh 는 새 옵션 `-remote`: 하위 셸을 로그인 셸로(~/.login 적용), 뜨지 못하면 평소 로그인 셸로
- 원격 명령 있는 ssh, scp, -T·-N·-f, 따옴표·파이프가 든 줄은 그대로. `setenv GOSH_SSH_AUTO off` 로 끔
- 실제 sshd 로 80번 왕복·4단 연결 시험: 원격 gosh 누적 없음, 우리 gosh 메모리 약 11.5MB 에서 멈춤
- v1.5.0 의 로그인 파일 한 줄 방식은 우리 서버용 선택 사항으로 남김
- 사용자 보고 수정: top·less 같은 화면 프로그램을 끄면 프롬프트가 아래 상태줄·lk 줄에 생겨 clear 해야 돌아오던 문제. 프로그램이 셸 영역 아래 줄로 커서를 옮기면 셸 영역 마지막 줄로 맞춤
- install.sh: v1.5.1 기본 help.txt 도 새 사용법으로 바꿈

## 2026-12-21 — v1.5.1 (lk 10번째부터 A~Z 칸)

- lk 바로가기 칸: 1~9 다음 10번째부터 A~Z. 빈 줄에서 Esc 누르고 대문자(Shift+글자)로 이동 (사용자 선택: 소문자는 "Esc 로 한글 끄고 바로 명령" 과 겹쳐서 평소 입력 그대로). Esc 와 대문자가 한 번에 들어와도 이동, Alt+P/N 앞부분 검색은 그대로
- `lk -n 이름 칸` 에 A~Z 칸 지정 (소문자로 적어도 됨), 목록·아래 줄·상태줄 안내에 칸 표시
- install.sh: v1.5.0 기본 help.txt 도 새 사용법으로 바꿈

## 2026-12-21 — v1.5.0 (ssh 로그인 때 자동 실행)

- 지정한 호스트 이름(`etc/autostart.conf`, 예 `svr*`)의 서버에 대화형으로 로그인하면 NFS 경로의 gosh 를 바로 띄움. `~/.login` 또는 `/etc/csh.login` 끝에 한 줄 (install.sh 가 실제 경로를 넣어 보여 줌)
- 로그인 셸을 gosh 로 바꿔(exec) 접속 하나에 gosh 하나. ssh 로 오가며 80번 시험: 프로세스 누적 없음, gosh 메모리 약 11MB 에서 멈춤, 6단 연결도 모두 정리
- 평소 셸 그대로: 패턴이 다른 서버, NFS 미마운트·5초 무응답, scp·명령 실행, 이미 gosh 안, 같은 서버에서 gosh 사용 중, `GOSH_NO_AUTO`·`~/.gosh/noauto`. gosh 가 뜨지 못하면 평소 셸로 이어 감
- 새 옵션 `-autostart-check [-v]`, `-auto`. 새 파일 `autostart.csh`, `etc/autostart.conf.sample`
- install.sh: autostart.csh·.cshrc 도 바뀐 경우에만 다시 쓰고 미리 보기에 표시, 고친 autostart.conf 는 그대로. v1.4.4 기본 help.txt 도 새 사용법으로 바꿈

## 2026-12-21 — v1.4.4 (hl 목록 저장)

- hl 지정 목록을 exit 뒤에도 남도록 저장 (lk 와 같은 자리: `<설치경로>/var/hl.<사용자>`, 못 쓰면 `~/.gosh/hl`). 다른 창에서 바꾼 것도 다음 프롬프트·hl 명령에 반영. 업그레이드는 `var/` 를 그대로 두므로 목록이 유지됨
- v1.4.3 까지는 hl 목록이 그 세션에만 있었으므로, 업그레이드 뒤 한 번만 다시 지정하면 됨
- install.sh: v1.4.3 기본 help.txt 도 새 사용법으로 바꿈

## 2026-12-21 — v1.4.3 (ls 위에 hl 한 줄, 업그레이드는 바뀐 파일만)

- 화면에 바로 나오는 `ls` 위에 그 폴더에서 hl 로 지정한 항목을 `★ hl: 이름  이름` 한 줄로 먼저 보여 줌 (종류별 색). ls 출력 자체는 그대로이고 파이프·리다이렉션·여러 명령·글로브·여러 폴더 인자에는 붙이지 않음. `setenv GOSH_HL_LS off` 로 끔
- install.sh 업그레이드: 바뀌는 파일 목록(이전 버전 → 새 버전)을 먼저 보여 주고 확인받은 뒤 바뀐 파일만 바꿈. 같은 파일·맞게 있는 링크·.cshrc·VERSION 은 건드리지 않고, 바뀐 게 없으면 그냥 끝냄
- install.sh: 고쳐 쓴 `etc/vimrc` 도 help.txt·dir.conf 처럼 보존(새 기본본은 `vimrc.new`), 고친 적 없는 예전 기본본은 새 기본본으로. v1.4.2 기본 help.txt 도 새 사용법으로 바꿈

## 2026-12-21 — v1.4.2 (vim 치트시트 F6)

- vim 치트시트를 F6 으로 열고 닫음 (현업 GNOME Terminal 이 F1 을 터미널 도움말로 가져감). F1·`\?` 도 그대로 동작. 노란 줄 `F6 = 닫기 · 다시 F6 = 열기`, vim 상태줄 `F6 치트시트`, F5 명령 찾기·사용법·문서도 F6 으로
- 점검: GNOME Terminal 기본 단축키는 F1(도움말)·F10(메뉴)·F11(전체 화면). gosh 가 쓰는 F2~F6·F9 와는 겹치지 않음. F1 을 되살리는 터미널 설정 방법을 README 에 적음
- install.sh: v1.4.1 기본 help.txt 도 새 사용법으로 바꿈

## 2026-12-21 — v1.4.1 (lk 이동은 Esc+번호, 번호 바꾸기)

- lk: 현업 GNOME Terminal·ETX 가 Alt+번호를 먼저 가져가서, 번호 이동을 Esc+번호(빈 줄에서 Esc 를 누르고 3초 안에 번호)로 안내. 아래 줄 머리말 `lk(Esc+번호)›`, 사용법·문서·화면도 Esc+번호로. 터미널이 넘겨 주면 Alt+번호도 그대로 동작
- lk: `lk -n 이름 번호` 로 번호 바꾸기 (그 자리로 옮기고 나머지는 한 칸씩 밀림, 이름 Tab 완성)

## 2026-12-20 — v1.4.0 (lk 바로가기, vim 치트시트 기본값, 한글 상태 명령, Ctrl+R 전체 기록)

- lk 바로가기: 아래 줄 이름 앞에 번호(1~9), `Alt+번호` 로 바로 이동. `Esc` 를 누른 뒤 번호로도 이동(3초 안, 빈 줄일 때), 숫자가 아닌 키면 바로 평소 입력. 치던 줄은 이동 뒤 돌려 놓음
- lk 바로가기: `lk -s 이름 [경로]` 등록, `lk 이름` 이동, `lk` 목록, `lk -d 이름` 지우기. 등록한 이름을 상태줄 바로 아래 줄에 화면 너비에 맞춰 나열(많으면 최대 3줄, 지금 폴더 반전·없는 폴더 줄 그음). 이름 Tab 완성. 사용법에 "이름은 짧게" 권장. 저장은 기록 폴더의 `lk.<사용자>`
- Vim: 치트시트 기본 위치를 오른쪽 옆으로, vim 을 열면 자동으로 열림(`:Cheat 자동끔`·`GOSH_CHEAT_AUTO=off` 로 끔, 90칸 미만·vimdiff 는 안 엶). 맨 위에 노란 `F1 = 닫기 · 다시 F1 = 열기` 줄
- Vim: 시스템 입력기가 한글 상태여도 일반 모드 명령(i dd yy u x …)이 동작 (두벌식 자모 langmap)
- Vim: 마우스 휠 스크롤 (VIMINIT 때문에 빠졌던 vim 기본 `mouse=a` 를 되살림, `GOSH_VIM_MOUSE=off` 로 끔)
- Ctrl+R: gosh 기록 파일 전체(서버별 기록 포함)와 tcsh `~/.history`(`$histfile`)까지 검색
- 상태줄 문구: "회색 제안 넣기" → "회색 제안 완성"

## 2026-12-20 — v1.3.0 (붙여넣기 안전장치, csh 사용감 되돌리기)

- 붙여넣기 안전장치: 엑셀·메모장 등에서 여러 줄을 붙여넣으면 바로 실행하지 않고 줄 수·처음 3줄을 보여 주며 묻습니다 — `y` 차례로 실행(줄마다 위험 명령 가드 그대로), `e` 탭·줄바꿈을 공백으로 한 줄에 넣기, `Esc`·`n`·Enter 취소(기본). 탭이 있으면 표(엑셀) 데이터라고 알려 줌
  - 한 줄 + 끝 줄바꿈은 입력줄에만 넣고 Enter 를 기다림
  - 붙여넣기 표시(bracketed paste)가 없는 터미널도 한 번에 몰려 온 여러 줄을 붙여넣기로 봄
  - 명령 실행 중 붙여넣은 여러 줄도 상태바에서 물음 (vim 등 전체 화면·raw 모드 프로그램은 그대로)
  - ssh·gossh 원격 셸 안은 보호하지 못함 (문서에 적음). `GOSH_PASTE=run` 이면 예전처럼 바로 실행
- csh 사용감: `${#배열}`·`${%이름}` 을 bash 로 넘기던 문제 수정 (csh 가 처리)
- csh 사용감: `unset` 을 `unsetenv; unset` 으로 바꾸지 않음. 같은 이름 환경변수가 있으면 안내만
- csh 사용감: Esc 두 번 = 이름 완성 (csh `set filec`), 줄 끝 Ctrl+D = 완성 후보 목록 (tcsh)
- csh 사용감: ↑↓ 는 친 글자와 상관없이 바로 앞·뒤 명령. 앞부분 찾기는 Alt+P / Alt+N (tcsh Esc-p)
- tcsh 에 `set complete=enhance`(또는 `igncase`)가 있으면 gosh 완성도 대소문자 무시 (enhance 는 - 와 _ 도 같게)
- `GOSH_GHOST=off` 로 회색 제안 끄기
- install.sh: 고친 적 없는 예전 기본 `etc/help.txt` 는 업그레이드 때 새 사용법으로 바꿈 (고친 파일은 그대로 두고 `.new` 를 옆에)

## 2026-12-20 — v1.2.3

- Tab 은 언제나 csh 처럼 파일·명령 이름 완성. 회색 제안(예전 명령)이 떠 있어도 Tab 으로는 들어가지 않음 (예: `cat ` 뒤 Tab 이 예전 `cat 파일` 을 채우던 문제)
- 회색 제안은 → 로만 넣음 (End·Ctrl+E 는 줄 끝 이동만). 한 단어만 넣기는 Ctrl+→ / Alt+F 그대로

## 2026-12-20 — v1.2.2

- Vim 치트시트(F1) 위치를 아래 / 오른쪽 옆 중에서 고름: `:Cheat 오른쪽`, `:Cheat 아래`, 치트시트 창 안에서 `m`. 오른쪽에는 폭 44칸짜리 좁은 판을 띄우고, 고른 위치를 기억해 다음에도 그 자리에 엶. vimdiff 에서는 비교 줄맞춤을 지키려고 늘 아래
- F5 명령 찾기에 "치트시트 위치" 항목 추가

## 2026-12-20 — v1.2.1 (bash 로그인 서버에서 기본 모드로 떨어지던 문제)

- 원인: Windows 를 거쳐 줄 끝에 CR 이 붙은 `etc/gosh.csh` 를 tcsh 가 잘못 읽어 프롬프트 표지(OSC 7766)를 만들지 못함 → 초기화 문자열(`^M`, `…6;P;/usr/bin…`)이 화면에 새고 기본(패스스루) 모드로 동작
- gosh 가 `etc/gosh.csh`·`etc/vimrc` 에 CR 이 있으면 CR 을 뺀 사본(개인 임시 폴더, 0700)을 만들어 쓰고 끝나면 지움. 파일이 없거나 비면 바이너리에 든 기본본으로 동작
- 표지 문자(ESC, BEL)를 gosh 가 환경변수로 넘겨 `printf` 결과에 기대지 않음
- 그래도 프롬프트를 못 찾으면 새어 나온 초기화 문자열을 지우고 확인 방법(`gosh -doctor`, 다시 설치, exit)을 한 번 보여 줌
- `-shell`·`GOSH_SHELL` 에 bash 등 csh/tcsh 가 아닌 셸을 주면 알리고 무시 (로그인 셸이 bash 여도 tcsh 를 띄움)
- `gosh -doctor`: 설정 파일의 CR 여부, 하위 셸 버전, 로그인 셸이 bash 일 때 안내

## 2026-12-20 — v1.2.0 (설치: Windows 경유·NFS 공유 경로)

- install.sh: 인자 없이 실행하면 설치 경로를 묻고, 원본·경로·파일시스템을 보여 준 뒤 확인을 받고 설치 (`-y` 로 생략)
- install.sh: Windows 에서 받아 옮긴 사본도 설치 — CRLF 줄바꿈을 LF 로, 빠진 실행 권한을 되살리고, 글자 파일로 바뀐 링크(hl ipinfo unzi mnc)를 새로 만듦. 링크를 못 만드는 파일시스템이면 작은 실행 스크립트로 대신
- install.sh: 설치 전 `SHA256SUMS` 와 ELF 머리로 바이너리 변형 확인, 설치 뒤 gosh 실행 확인
- install.sh (NFS): root squash 로 쓸 수 없을 때 안내, 업그레이드 때 실행 파일을 지우지 않고 `.이름.old.날짜` 로 옮겨 다른 서버에서 실행 중인 gosh 보호(7일 뒤 정리), 다른 계정이 읽을 수 있게 권한 정리, `/opt/gosh` 기본값 대신 경로를 물음
- 명령 기록: 설치 폴더가 NFS 등 네트워크 파일시스템이면 서버마다 `var/history.<서버이름>` 로 나눔. `gosh -doctor` 가 실제 기록 파일과 NFS 여부를 표시
- 한 파일 설치본 `dist/gosh-linux-amd64.tar.gz` (권한·링크·LF 보존) 와 `dist/gosh/SHA256SUMS` 를 setup.sh 가 만듦
- `.gitattributes`: Windows 체크아웃에서도 글자 파일은 LF, 바이너리는 변환하지 않음. 링크는 저장소에서 빼고 설치 때 만듦
- 번들 gossh·goscp·toolhub 를 원본 소스에서 새로 빌드 (BUNDLE.md)

## 2026-12-20 — v1.1.3

- Vim F5 · `:Find 단어` 명령 찾기: 하고 싶은 일을 한글(또는 영어)로 치면 맞는 vim 명령 70여 개 중에서 골라 보여 줌 (예: 줄 삭제, 바꾸기, 줄번호, 한글 깨짐)
- 치트시트·도움말에서 예전 정렬 방식(`\t` `\v` `\h`, `:Vv` `:Vh` `:Vt`) 안내를 뺌 (F3·F4 로 통일, 예전 키는 손에 익은 사람을 위해 동작만 남김)
- 상태바 Vim 안내에 F5 명령 찾기 추가

## 2026-12-20 — v1.1.2

- Vim F4: 편(또는 합친) 직후 같은 자리에서 다시 F4 를 누르면 바꾸기 전 모양 그대로 되돌림 (가로·세로가 섞인 줄, 들여쓰기 포함). 그사이 내용을 고쳤으면 보통 규칙대로 동작
- Vim F1 치트시트·F2 도움말에 되돌리기(u, Ctrl+R, ., :e!)·기본 편집(dd yy p x)·이동·찾기(gg G /단어 n) 설명 추가

## 2026-12-20 — v1.1.1 (실제 사용 화면 점검 뒤 수정)

- hl: 탭·줄바꿈 바로 뒤 이름(ls 의 두 번째 열, 줄 첫머리)이 강조되지 않던 문제 수정
- hl: `ls /다른/폴더` 처럼 다른 디렉토리를 가리키는 명령의 출력에서는 이름 강조를 멈춤 (같은 이름 파일이 잘못 칠해지지 않게, 절대 경로는 그대로 강조)
- hl: `cd A; ls; cd B; ls` 처럼 한 줄 안에서 여러 번 옮겨도 출력마다 디렉토리를 다시 확인
- Ctrl+R 검색 줄 이름을 "기록 검색"으로, 검색·위험 명령 확인 중에 상태바 안내가 바로 바뀌도록 수정

## 2026-12-20 — v1.1.0 (사용자 요청 10건 반영)

- Vim: F3 표 정렬 · F4 펴기/합치기를 선택 없이 바로(커서 문단), 입력·일반·선택 모드 모두 동작. `:T` `:V` 명령 추가
- Vim: 치트시트(F1)·경로 창(F2)이 열려 있어도 `:q` 한 번에 종료 (QuitPre)
- 위험 명령 가드: `yes` 만으로는 실행하지 않고 `yes <명령>` 을 그대로 입력해야 실행. 공백·따옴표·옵션 순서·묶은 옵션은 무시하고 비교, 틀리면 이유를 보여 주고 다시 입력
- hl: 글자열이 아니라 경로 기준 — 지정한 디렉토리에서만 이름으로, 절대 경로는 어디서나. 앞뒤가 이름 글자면 칠하지 않음 (`/tmp/auto_setup`, `auto_setup_old` 제외). `cd 경로; ls` 처럼 한 줄 안에서 이동해도 따라감
- hl: 색을 종류별로 고정 (디렉토리 · 스크립트 · 텍스트 · 바이너리/명령), 상태바에서 hl 목록 제거, `hl` 목록에 종류·경로 표시
- 상태바·도움말 표기: `^R` → `Ctrl+R 기록 검색`, `→ 제안 수락` → `→ 회색 제안 넣기`, `^C`·`^Space` → `Ctrl+C`·`Ctrl+Space`
- F2 를 "경로 및 도움말"로: 위쪽 gosh 사용법(`etc/help.txt`, 고치면 바로 반영) + 설정 파일 위치 + 아래쪽 toolhub 경로 목록(종류별 색). `gosh -paths` 추가, Vim F2 도 같은 내용을 아래 창으로
- Vim F1 치트시트 가독성: 구역 정리, 키·명령·디렉토리·스크립트 색, 어두운 팝업
- install.sh: 고친 `etc/help.txt` 는 덮어쓰지 않고 새 기본본을 `help.txt.new` 로 둠. `etc/dir.conf.sample` 추가

## 2026-12-19 — v1.0.1 (실제 터미널 화면 점검 뒤 수정)

- 명령 색: export·for·do·done 등 bash 문법 단어와 `$(hostname)`·`2>&1` 안 글자가 '없는 명령' 빨강으로 보이던 문제 수정 (bash 문법은 청록)
- install.sh: gosh 를 쓰는 중에도 업그레이드되도록 임시 이름으로 복사 후 rename (Text file busy 방지)
- ipinfo: 역방향 조회가 안 되는 IP 는 이름 칸에 '-' 대신 IP 를 그대로 표시
- vimrc: 상태줄 끝에 '\' 가 보이던 문제 수정

## 2026-12-19 — v1.0.0 (첫 구현)

PLAN.md 1~5단계 구현.

- PTY 래퍼: csh/tcsh 무수정 실행, `<GOSH_HOME>` 자동 탐지, 하단 1줄 상태바(DECSTBM + TIOCSWINSZ), exit·SIGHUP·SIGWINCH 처리
- 라인 에디터: 고스트 제안(→/Tab/End), Ctrl+R 퍼지 검색, Tab 완성(명령·파일·호스트), 기록 앞부분 탐색, 명령 색 표시
- hl 세션 강조 (ANSI 안전, Alt-Screen 일시정지, 빈 프롬프트 회색 안내, 파이프 필터 모드)
- 두벌식 오토마타(Ctrl+Space / F9), 시스템 IME 한글 감지 시 `IME:SYS`, Vim ESC 자동 EN
- root 위험 명령 가드 (프롬프트 직접 입력만, 스크립트 무간섭), `sudo` 위험 명령 확인
- 2단계 bash 브리지 (export/unset/VAR=값 → csh, bash 전용 문법 → bash -c, `:b` `:c`)
- ipinfo (gossh 호스트 형식, DHCP MAC `/user/caedhcp/{3옥텟}`), unzi (14개 형식, 경로 탈출 방지)
- 격리 vimrc (`\v` `\h` `\t`, `:Vv` `:Vh` `:Vt`, F1 치트시트, vimdiff 보호)
- 사용성 추가: 실행 중 미리 친 글자를 다음 프롬프트 편집기로 이어받기, 여러 줄 붙여넣기 줄별 실행,
  exit 때 tcsh 의 남는 출력 숨김, `ghist`, `gosh -doctor`, 중첩 실행 방지, 좁은 터미널 대응
- 번들: gossh, goscp, toolhub(mn/mnc) — BUNDLE.md
- 오프라인 빌드(setup.sh, vendor), install.sh, 통합 시험(e2e_test.go), 리소스 점검(test/resource_check.sh)

태그: `gosh-v1.0.0` (CHANGELOG 2026-12-19 항목, 저장소에 여러 프로젝트가 있어 gosh- 접두어를 붙임)
