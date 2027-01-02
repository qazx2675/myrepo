# ARCHITECTURE.md

| 폴더/파일 | 역할 |
|---|---|
| main.go | 멀티콜 진입점 (gosh / ipinfo / unzi / hl), gosh 옵션, 하위 셸 선택 |
| internal/autostart/ | 이어 갈 호스트 패턴(etc/autostart.conf) 읽기·비교, 대화형 ssh 줄에서 대상 호스트 찾기 |
| internal/sshjump/sshjump.go | `gosh -sshjump ssh|scp …`: GOSH_SSH_JUMP 가 있으면 ssh -G·ping 1회로 직접 닿는지 보고 -J / -o ProxyJump 를 붙여 exec |
| internal/shell/sshauto.go | gosh 안 `ssh 호스트` → `ssh -t 호스트 '…gosh -remote…'` 로 바꿔 원격에서 gosh 이어 띄우기, 대화형 ssh 동안 상태창 내리기(handOff·takeBack, 패턴과 상관없이), 프롬프트마다 커서를 상태창 위로(keepAboveBar), GOSH_SSH_JUMP 가 있으면 ssh·scp 줄 앞에 gosh -sshjump(jumpWrap), 프롬프트 F3 으로 이 창의 경유 끄기·켜기(toggleJump, 하위 셸엔 아무것도 안 보냄) |
| internal/shell/argdesc.go | Tab 목록 한글 설명 표 (`desc 명령 항목 설명`, etc/complete.conf 로 덧붙이기·`desc off`) |
| internal/shell/argcomp.go | Tab 인자 완성: 하위 명령·옵션 표(+ etc/complete.conf), systemd 유닛 폴더, man 페이지 옵션 추출 (명령 실행 없음) |
| autostart.go | 로그인 자동 실행·-remote: 호스트 패턴(etc/autostart.conf)·터미널·겹침 검사(-autostart-check), 실패 시 평소 셸로 |
| share/autostart.csh | 로그인 셸에서 source 하는 자동 실행 스크립트 (install.sh 가 설치 경로를 넣어 <GOSH_HOME>/autostart.csh 로) |
| cmd_tools.go | ipinfo · unzi · hl(필터·제어) 명령 구현 |
| cmd_doctor.go | `-doctor` 대시보드 (화면·한 줄 요약) |
| doctor_act.go | `-doctor` 의 U(교체)·F(강제 종료) 화면과 확인 입력 |
| internal/sess/ | 세션·표지·설치 점검 수집 (/proc 읽기만). 신호를 보내는 곳은 act.go 하나 |
| internal/term/ | kspart·doctor 가 같이 쓰는 터미널 raw 모드·입력 |
| internal/shell/session.go | PTY 세션 본체: 하위 셸 실행, 메인 루프, 출력 처리(프롬프트 표지·에코 거르기·Alt-Screen·스크롤 영역), 종료·시그널 |
| internal/shell/upgrade.go | 접속을 끊지 않는 교체: 요청 받기, 새 파일 확인, 상태 넘기기(exec), 이어받기 |
| internal/shell/editor.go | 라인 에디터: 키 처리, 고스트·기록·Ctrl+R·가드 확인·붙여넣기, 화면 그리기 |
| internal/shell/complete.go | Tab 완성 (명령·파일·호스트), 명령 존재 캐시 |
| internal/shell/status.go | 하단 상태바 (+ 아래 줄 lk 바로가기 목록) |
| internal/shell/bars.go | 창 크기 변경(SIGWINCH)·화면 지우기 때 상태창을 맨 아래 한 벌로 유지 |
| internal/shell/lk.go | lk 바로가기: 등록·이동·목록·지우기·번호 바꾸기(-n), 상태줄 아래 줄 배치(너비에 맞춰 최대 3줄), Esc+번호 이동 |
| internal/shell/paste.go | 여러 줄 붙여넣기 안전장치 (y 실행 · e 한 줄 · Esc 취소) |
| internal/shell/builtins.go | 내장 명령(help, ghist), F2 도구 도움말, mn cd 파일 처리, cmdpick 입력줄 파일(gosh_pick_<uid>_<pid>, 본인 소유 일반 파일만) |
| internal/shell/mnstats.go | lk Esc 이동을 mn(toolhub) mn_stats.log 에 한 줄 더하기 (뒤에서, 파일 안 만듦, GOSH_MN_STATS off) |
| internal/shell/hlstore.go | hl 지정 목록 저장·불러오기 (var/hl.<사용자> 또는 ~/.gosh/hl, 다른 창·다른 서버 변경을 명령마다 반영, NFS 묵은 시각 피하려 열어서 읽기) |
| internal/shell/hlpath.go | hl 경로 기준 강조: 대상 해석, 디렉토리별 강조 글자열, 실행 중 디렉토리 변화 추적, hl 제어 파일 |
| internal/screen/ | 터미널로 나가는 글자를 한 벌 더 읽어 화면·지난 줄을 기억하는 작은 화면 (커서·스크롤 영역·줄 접힘을 따라감, Alt-Screen·상태창 제외). tmux 와 견주는 시험 있음 |
| internal/shell/save.go | `save`·`resume`: 언제 저장할지, 이어받기, 원격 gosh 의 save 를 바깥 gosh 로 넘기기(표지 `7766;S;`, 환경변수 GOSH_OUTER), 교체 때 화면 넘기기(memfd) |
| internal/shell/savestore.go | 저장 파일 `sessions.<uid>/<이름>.screen` 쓰기·읽기·목록 (머리 2줄 + gzip, 새 파일에 쓰고 이름 바꾸기, 읽을 때 글자와 색만 남김) |
| internal/shell/savepick.go | `gosh -r` 목록 화면 |
| internal/split/ | 나눈 화면의 바깥 프로그램 (`gosh -split`). app.go 는 메인 루프, pane.go 는 칸 하나(PTY·상태), layout.go 는 배치 나무, draw.go 는 그리기, menu.go 는 F8 메뉴와 상자, find.go 는 작업 찾기, input.go 는 키와 마우스, select.go 는 칸 안에서 골라 복사하기와 붙여넣기, point.go 는 다른 창 찾기, store.go 는 기록·배치 저장 |
| internal/xclip/ | X11 의 복사 자리(PRIMARY, CLIPBOARD)에 글을 넣고 읽는 작은 클라이언트. 밖의 프로그램이나 라이브러리를 쓰지 않습니다 |
| internal/vt/ | 칸 하나의 터미널 화면(Alt-Screen 포함)과, 바뀐 칸만 내보내는 `Frame`. 칸이 커진 직후 옛 줄 수로 온 스크롤 영역은 화면 전체로 본다 (vim 8.0). internal/screen 에서 갈라짐. tmux 와 견주는 시험 있음 |
| internal/recent/ | 작업 기록 쓰기·읽기 (`recent.<uid>/<이름>/<서버>.<연월>.jsonl`), 사용자 이름 |
| internal/shell/split.go | 칸 안의 gosh 가 바깥에 알리는 신호(OSC 7717)와 평소 gosh 의 작업 기록 |
| internal/shell/vt.go | 하위 셸 출력 파서 (OSC 7766 표지, CSI) |
| internal/shell/input.go | 키 입력 파서 (ESC 시퀀스, 붙여넣기) |
| internal/shell/pty.go | PTY 열기, 창 크기, raw 모드 |
| internal/shell/linebuf.go | 입력 줄 편집 상태 (커서, 지우기, 붙이기) |
| internal/hangul/ | 두벌식 한글 오토마타 |
| internal/guard/ | root 위험 명령 패턴, `yes <명령>` 확인 입력 비교(공백·옵션 순서 무시) |
| internal/guard/vim.go | vim 출력이 파이프·파일·명령 치환으로 가는 줄 찾기, `grep ARGS FILE` 제안 (`CheckVim`, editor.go 의 `blockVim` 이 씀) |
| cmd/kspart/ | kspart TUI (화면 흐름, 파티션 표, 입력 위젯, 터미널) — 별도 실행 파일 `bin/kspart` |
| internal/kspart/ | 호스트 파일·df -h·free -gh 읽기, kickstart/PXE 다시 쓰기, `ssh root@서버` 스캔·적용·원복 (경유는 sshjump.Route) |
| internal/bridge/ | bash → csh 변환 / bash 위임 판단 |
| internal/hl/ | 출력 스트림 강조 필터 (ANSI 안전, 이름 경계 검사), 파일 종류 판별과 종류별 색 |
| internal/guide/ | F2 "도구 도움말"(help.txt 의 `== 도구` + 안내)과 `gosh -h` 전체 설명 |
| internal/history/ | 격리 기록 (O_APPEND, 잠금 없음), 고스트 제안, 퍼지 검색 (Ctrl+R 은 기록 파일 전체와 tcsh ~/.history 까지) |
| internal/hosts/ | gossh 형식 호스트 파일, 범위 확장 |
| internal/dhcp/ | /user/caedhcp/{3옥텟} ISC DHCP 파싱·캐시 |
| internal/unzi/ | 압축 형식 판별·해제 (경로 탈출 방지) |
| internal/width/ | 터미널 표시 폭 (한글 2칸) |
| internal/home/ | <GOSH_HOME> 자동 탐지, 기록 파일 위치 |
| share/etc/gosh.csh | 하위 셸에 source 되는 세션 초기화 (프롬프트 표지, edit 끄기, PATH, VIMINIT) |
| share/etc/vimrc | 격리 Vim 설정 (F6·F1 치트시트 오른쪽 자동 열림, F3 표 정렬, F4 펴기/합치기, F5 명령 찾기, 한글 상태 명령 langmap, 마우스 휠, vimdiff 보호) |
| share/cshrc | NFS 공용 계정용 `.cshrc` 틀 (gosh 별칭만 등록) |
| share/bin/mn | toolhub 래퍼 (mn/mnc), cd 파일 |
| internal/rundir | 실행 중 파일의 자리와 이름 |
| dist/gosh/ | 그대로 복사해 쓰는 <GOSH_HOME> (빌드된 gosh + 번들 도구) |
| setup.sh / install.sh | 오프라인 빌드 / 설치 |
| e2e_test.go | 실제 tcsh 위 PTY 통합 시험 |
| test/resource_check.sh | 커널·리소스 기준 점검 |

수정 요청이 "단축키 추가"면 internal/shell/editor.go 의 `promptKey`, "상태바 문구"면 status.go,
"바로가기"면 internal/shell/lk.go, "위험 명령 추가"면 internal/guard, "bash 문법 추가"면 internal/bridge, "Vim 기능"이면 share/etc/vimrc 만 보면 됩니다.

작업 흐름도는 [WORKFLOW.md](WORKFLOW.md) 참고.

## 화면 나누기 (v1.35.0, internal/split)

바깥 `gosh -split` 이 칸마다 PTY 를 열고 같은 실행 파일을 `-nested` 로 띄웁니다. 칸의 gosh 는 평소 코드입니다.

1. 칸의 출력은 `vt.Screen` 이 받아 화면으로 기억합니다.
2. 칸의 gosh 는 상태줄을 그리지 않고 신호로 보냅니다: `S` 상태줄, `L` lk 줄, `R` 명령 시작, `P` 프롬프트(끝 코드), `U`·`D` 지난 출력. ssh 너머 gosh 는 소문자 `s`·`l` 을 씁니다.
3. 바깥은 모든 칸을 `vt.Frame` 에 모아, 지난번과 다른 칸만 터미널에 씁니다. 쓰기는 따로 도는 고루틴이 하고, 앞 장을 다 쓴 뒤에만 다음 장을 그립니다. 느린 접속에서도 입력이 밀리지 않습니다.
4. 키는 지금 칸에 그대로 넘깁니다. 바깥은 나누기 키(F8)와 Alt+방향키(옆 칸으로)만 골라냅니다. 크게 커진 전체 화면 프로그램에는 Alt+방향키도 그대로 넘깁니다.
5. 마우스(input.go, select.go): 터미널은 칸을 몰라 끌면 옆 칸까지 고릅니다. 그래서 나눈 동안에는 바깥이 마우스를 받아(1002, 1006) 칸 옮기기와 고르기를 직접 합니다. 고르는 동안은 누른 순간의 모습(`vt.Screen.View`)을 보여 주므로 새 출력이 와도 흔들리지 않습니다. 안의 프로그램에는 F8 m 으로 켰을 때와 크게 본 때(vim 은 빼고)만 넘깁니다. 칸 하나만 창 전체로 보이면 마우스를 받지 않고 터미널에 맡깁니다.
6. 복사(internal/xclip): GNOME Terminal 은 OSC 52 를 모르므로 X 의 PRIMARY 와 CLIPBOARD 에 직접 넣습니다. Wayland 의 GNOME 은 XWayland 의 두 자리를 Wayland 와 이어 줍니다. X 접속은 처음 복사하거나 붙일 때 엽니다. 셸에 `DISPLAY` 가 없으면 부모 프로세스를 따라 올라가며 찾고(display.go), sshd 를 만나면 그만둡니다. 제어열(OSC 52)은 쓰지 않습니다: VTE 0.52 는 글자로 찍습니다.
7. 더 고르기(select.go 의 chosen): 고른 자리는 밀려난 줄 수를 더한 번호(`vt.Screen.Gone`)로 기억해, 출력이 이어져도 남습니다. VTE 는 Shift 를 누른 누르기를 안에 알려 주지 않습니다(0.52, 0.76 에서 확인). 그래서 고른 것이 있는 동안만 움직임을 모두 받아(1003), Shift 를 누른 채 0.15초 멈춘 자리를 누른 자리로 봅니다.
8. 다른 창 찾기(point.go, internal/sess/find.go, internal/shell/here.go): `/tmp/gosh_find_<uid>_<pid>` 를 만들고 그 gosh 에 SIGWINCH 를 보냅니다. 받은 gosh 가 파일을 지우는 것이 대답입니다. SIGWINCH 는 모르는 프로그램도 죽이지 않아 예전 판에 보내도 됩니다. 표시는 DECSCNM(`\e[?5h`)과 창 제목만 쓰고 글자를 쓰지 않습니다. 글자나 제어열 중간에는 끼어들지 않습니다. 작업 공간은 누른 쪽이 X 에서 제목으로 창을 찾아 읽습니다(internal/xclip/where.go). 바로 보이지 않거나 자리를 모르면 `/tmp/gosh_long_<uid>_<pid>` 로 한 번 더 부탁해 10초 내내 깜빡이게 합니다. 1.35.6 까지의 gosh 는 이 이름을 몰라 세 번만 깜빡입니다.

`GOSH_SPLIT_PANE`(칸의 터미널 이름)이 자기 터미널과 같을 때만 신호를 보냅니다. 그래서 칸에서 띄운 xterm·tmux 안의 gosh 는 평소대로 돕니다.

## 접속을 끊지 않는 교체 (v1.20.0)

표지 파일 `<GOSH_HOME>/run/<서버이름>/gosh_ver_<uid>_<pid>` (못 쓰면 `$TMPDIR|/tmp`), 0600 (run 폴더에서는 0644), 첫 줄 `gosh-session 1`)

| 항목 | 뜻 |
|---|---|
| version, pid, start, home | 버전, PID, 시작 틱, 설치 경로 |
| caps | `upgrade` 가 있으면 교체를 지원 |
| seq, state | 받은 요청 수, 마지막 요청의 상태 (`waiting`·`done`·`failed 이유`) |

흐름

1. `-doctor` 가 표지·주인·실행 파일·시작 틱을 다시 확인하고 SIGUSR1 을 보냄 (pidfd, 옛 커널은 kill). 표지에 `upgrade` 가 없으면 보내지 않음.
2. 세션은 빈 프롬프트가 될 때까지 기다림 (`upIdle`).
3. `<GOSH_HOME>/bin/gosh` 를 열어 주인·권한·ELF 여부를 보고(스크립트는 exec 뒤 세션이 끊기므로 거절), 그 fd 를 `-handoff-check` 로 시험 실행 (3초).
4. 읽는 고루틴을 시한으로 세우고, 3 에서 시험한 것과 똑같은 상태를(그새 바뀌었으면 3 부터 다시) 파이프에 담아 같은 fd 로 exec (`-resume-fd N`). PID 가 같으므로 하위 셸은 계속 자식임.
5. exec 전의 모든 실패는 예전 세션이 그대로 계속함. exec 뒤에는 되돌아갈 수 없으므로 3 에서 같은 상태로 미리 시험함.
6. exec 뒤에 이어받지 못하면(오류·panic) 원래 stty 로 되돌림. PTY 와 하위 셸이 확인되면 먼저 셸이 끝날 때까지 글자만 옮겨 줌 (`Rescue`).

믿는 주인: root, 세션 사용자, 세션을 처음 시작한 실행 파일의 주인(관리자 계정이 NFS 에 설치한 경우, 교체 뒤에도 이어짐). 아무나 쓸 수 있으면 거절하고, root 세션이거나 다른 사용자의 파일이면 그룹이 쓸 수 있어도 거절.

표지는 10분마다 다시 씀 (systemd-tmpfiles 가 /tmp 의 10일 지난 파일을 지움. 지워지면 1.19.0 이하로 보임).

## 실행 중 파일 자리 (v1.25.0, internal/rundir)

- 세션 시작 때 `rundir.Prepare` 가 한 번 정하고 하위 셸에 `GOSH_RUN` 으로 알린다. `hl`·`mn`·`cmdpick` 은 그 값을 쓰고, 없으면 `/tmp`.
- 폴더 주인은 안의 이름을 바꿀 수 있으므로 root·설치 폴더 주인·나 가 주인인 폴더만 쓴다. 새로 만드는 것은 root 와 설치 폴더 주인만.
- 교체(handoff)는 `RunDir` 를 넘긴다. 1.24.0 에서 올라온 세션은 비어 있어 `/tmp` 를 계속 쓴다.
- gosh 는 cd·pick·hl 파일을 `/tmp` 에서도 읽는다 (예전 판 도구가 거기에 적음).
- 시작할 때 `sweepRuntime` 이 끝난 gosh 의 내 파일을 지운다.

상태 구분

| 구분 | 항목 |
|---|---|
| 넘김 | PTY fd, 하위 셸 PID, 원래 stty, 화면 크기·프롬프트·커서 위치, 별칭, PATH, 완성 설정, 한영 상태, F3·F4 켜기/끄기, csh 기록 경로, vimrc 임시 사본, 요청 번호. 기록 파일이 없으면 기록 일부 |
| 메모리 파일로 넘김 | 지금까지의 화면 (`RecFD`, 못 넘기면 빈 화면부터). 저장 이름·이어받기 표시는 JSON 에 |
| 다시 만듦 | 기록·lk·hl(파일에서), 명령 목록, 사용자·호스트 이름, 입력기 안내 |
| 버림 | 상태줄 알림, Esc 대기, 검색 캐시, 저장하지 못한 hl 목록 |

넘겨주기 형식: `gosh-handoff 1` 줄 + JSON (60KB 이내). fd 와 파이프는 close-on-exec 이고 환경변수는 쓰지 않으므로 하위 프로세스에 남지 않음.

강제 종료(F)는 SIGTERM 을 보내고 5초 뒤에도 남으면 다시 확인하고 SIGKILL 을 보냄. 1.18.0·1.19.0 은 SIGTERM 에 하위 셸을 끊고 stty 를 되돌린 뒤 끝나며, SIGUSR1 에는 아무 일도 없음 (실측).
