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
| cmd_tools.go | ipinfo · unzi · hl(필터·제어) · `-doctor` 명령 구현 |
| internal/shell/session.go | PTY 세션 본체: 하위 셸 실행, 메인 루프, 출력 처리(프롬프트 표지·에코 거르기·Alt-Screen·스크롤 영역), 종료·시그널 |
| internal/shell/editor.go | 라인 에디터: 키 처리, 고스트·기록·Ctrl+R·가드 확인·붙여넣기, 화면 그리기 |
| internal/shell/complete.go | Tab 완성 (명령·파일·호스트), 명령 존재 캐시 |
| internal/shell/status.go | 하단 상태바 (+ 아래 줄 lk 바로가기 목록) |
| internal/shell/bars.go | 창 크기 변경(SIGWINCH)·화면 지우기 때 상태창을 맨 아래 한 벌로 유지 |
| internal/shell/lk.go | lk 바로가기: 등록·이동·목록·지우기·번호 바꾸기(-n), 상태줄 아래 줄 배치(너비에 맞춰 최대 3줄), Esc+번호 이동 |
| internal/shell/paste.go | 여러 줄 붙여넣기 안전장치 (y 실행 · e 한 줄 · Esc 취소) |
| internal/shell/builtins.go | 내장 명령(help, ghist), F2 경로 및 도움말, mn cd 파일 처리, cmdpick 입력줄 파일(/tmp/gosh_pick_<uid>_<pid>, 본인 소유 일반 파일만) |
| internal/shell/mnstats.go | lk Esc 이동을 mn(toolhub) mn_stats.log 에 한 줄 더하기 (뒤에서, 파일 안 만듦, GOSH_MN_STATS off) |
| internal/shell/hlstore.go | hl 지정 목록 저장·불러오기 (var/hl.<사용자> 또는 ~/.gosh/hl, 다른 창·다른 서버 변경을 명령마다 반영, NFS 묵은 시각 피하려 열어서 읽기) |
| internal/shell/hlpath.go | hl 경로 기준 강조: 대상 해석, 디렉토리별 강조 글자열, 실행 중 디렉토리 변화 추적, hl 제어 파일 |
| internal/shell/vt.go | 하위 셸 출력 파서 (OSC 7766 표지, CSI) |
| internal/shell/input.go | 키 입력 파서 (ESC 시퀀스, 붙여넣기) |
| internal/shell/pty.go | PTY 열기, 창 크기, raw 모드 |
| internal/shell/linebuf.go | 입력 줄 편집 상태 (커서, 지우기, 붙이기) |
| internal/hangul/ | 두벌식 한글 오토마타 |
| internal/guard/ | root 위험 명령 패턴, `yes <명령>` 확인 입력 비교(공백·옵션 순서 무시) |
| internal/bridge/ | bash → csh 변환 / bash 위임 판단 |
| internal/hl/ | 출력 스트림 강조 필터 (ANSI 안전, 이름 경계 검사), 파일 종류 판별과 종류별 색 |
| internal/guide/ | F2 "경로 및 도움말" 화면: help.txt 렌더링, toolhub 목록 실행, 경로 종류별 색 |
| internal/history/ | 격리 기록 (O_APPEND, 잠금 없음), 고스트 제안, 퍼지 검색 (Ctrl+R 은 기록 파일 전체와 tcsh ~/.history 까지) |
| internal/hosts/ | gossh 형식 호스트 파일, 범위 확장 |
| internal/dhcp/ | /user/caedhcp/{3옥텟} ISC DHCP 파싱·캐시 |
| internal/unzi/ | 압축 형식 판별·해제 (경로 탈출 방지) |
| internal/width/ | 터미널 표시 폭 (한글 2칸) |
| internal/home/ | <GOSH_HOME> 자동 탐지, 기록 파일 위치 |
| share/etc/gosh.csh | 하위 셸에 source 되는 세션 초기화 (프롬프트 표지, edit 끄기, PATH, VIMINIT) |
| share/etc/vimrc | 격리 Vim 설정 (F6·F1 치트시트 오른쪽 자동 열림, F3 표 정렬, F4 펴기/합치기, F5 명령 찾기, 한글 상태 명령 langmap, 마우스 휠, vimdiff 보호) |
| share/cshrc | NFS 공용 계정용 `.cshrc` 틀 (gosh 별칭만 등록) |
| share/bin/mn | toolhub 래퍼 (mn/mnc), /tmp cd 파일 |
| dist/gosh/ | 그대로 복사해 쓰는 <GOSH_HOME> (빌드된 gosh + 번들 도구) |
| setup.sh / install.sh | 오프라인 빌드 / 설치 |
| e2e_test.go | 실제 tcsh 위 PTY 통합 시험 |
| test/resource_check.sh | 커널·리소스 기준 점검 |

수정 요청이 "단축키 추가"면 internal/shell/editor.go 의 `promptKey`, "상태바 문구"면 status.go,
"바로가기"면 internal/shell/lk.go, "위험 명령 추가"면 internal/guard, "bash 문법 추가"면 internal/bridge, "Vim 기능"이면 share/etc/vimrc 만 보면 됩니다.

작업 흐름도는 [WORKFLOW.md](WORKFLOW.md) 참고.
