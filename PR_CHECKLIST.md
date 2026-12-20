# PR_CHECKLIST.md

- [ ] 빌드 성공 (오프라인: `./setup.sh` — vendor 기준)
- [ ] 테스트 통과 (`go test -mod=vendor ./...`, tcsh 가 있으면 e2e 포함)
- [ ] 실제 환경 또는 시뮬레이터로 최소 1개 시나리오 검증
  - [ ] RHEL 8.10 GNOME Terminal: `gosh` 진입 → 명령 → `exit` 복귀, 상태바 표시
  - [ ] 공용 NFS 계정: `source /경로/.cshrc` → `gosh` → `exit`, 다른 사용자 세션 영향 없음
  - [ ] ibus 한글 입력 → `IME:SYS`, Ctrl+Space/F9 두벌식, vim ESC 자동 EN
  - [ ] vim / vimdiff 에서 F1·F2·F3·F4(입력 모드 포함)·`:q` 한 번 종료·diff 보호 (Vim 8.0 은 F1 이 아래 창)
  - [ ] GNOME Terminal 이 F1 을 도움말로 가져가지 않는지 (가져가면 `\?`)
  - [ ] root 가드: `yes <명령>` 그대로 입력해야 실행, 공백·옵션 순서 달라도 실행
  - [ ] hl: 지정한 디렉토리에서만 이름 강조, 다른 경로의 같은 이름은 강조 안 됨
  - [ ] F2: 사용법 아래 toolhub 경로 목록, 경로 종류별 색
  - [ ] `./deploy.sh` 안의 위험 명령이 막히지 않고, `>` 파일에 제어 문자가 없는지
  - [ ] `bash test/resource_check.sh` 통과 (유휴 CPU 0, RSS ≤25MB, NLWP ≤8, 누수 0)
- [ ] CHANGELOG.md 항목 추가
- [ ] README.md 관련 표/설명 갱신 필요 여부 확인
- [ ] 흐름이 바뀌었으면 WORKFLOW.md / workflow.svg / ARCHITECTURE.md 갱신
- [ ] dist/gosh/bin/gosh 를 다시 빌드해 커밋했는지 (`./setup.sh`)
