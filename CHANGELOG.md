# CHANGELOG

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
