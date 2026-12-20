# CHANGELOG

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
