# PR_CHECKLIST.md

- [ ] 빌드 성공 (오프라인: `./setup.sh` — vendor 기준)
- [ ] 테스트 통과 (`go test -mod=vendor ./...`, tcsh 가 있으면 e2e 포함)
- [ ] 실제 환경 또는 시뮬레이터로 최소 1개 시나리오 검증
  - [ ] RHEL 8.10 GNOME Terminal: `gosh` 진입 → 명령 → `exit` 복귀, 상태바 표시
  - [ ] 공용 NFS 계정: `source /경로/.cshrc` → `gosh` → `exit`, 다른 사용자 세션 영향 없음
  - [ ] ibus 한글 입력 → `IME:SYS`, Ctrl+Space/F9 두벌식, vim ESC 자동 EN
  - [ ] vim / vimdiff 에서 F1·`\v` `\h` `\t`·diff 보호
  - [ ] `./deploy.sh` 안의 위험 명령이 막히지 않고, `>` 파일에 제어 문자가 없는지
  - [ ] `bash test/resource_check.sh` 통과 (유휴 CPU 0, RSS ≤25MB, NLWP ≤8, 누수 0)
- [ ] CHANGELOG.md 항목 추가
- [ ] README.md 관련 표/설명 갱신 필요 여부 확인
- [ ] 흐름이 바뀌었으면 WORKFLOW.md / workflow.svg / ARCHITECTURE.md 갱신
- [ ] dist/gosh/bin/gosh 를 다시 빌드해 커밋했는지 (`./setup.sh`)
