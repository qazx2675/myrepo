# PR_CHECKLIST.md — ldap_setting

- [ ] 오프라인 빌드 성공 (`./setup.sh`)
- [ ] 단위 테스트 통과 (`go test ./...`)
- [ ] `go vet ./...` 통과
- [ ] `bash -n setup.sh scripts/deploy_ldap.sh test_all.sh` 통과
- [ ] `./test_all.sh` 왕복 테스트 통과 (PASS 22 / FAIL 0)
- [ ] `apply_body.sh` 를 고쳤다면 `../ldap_check/ldap_check.sh` 의 대응 검사도 같이 고쳤는지
- [ ] `conf/ldap_config.conf.sample` 을 고쳤다면 `../ldap_check/ldap_config.conf.sample` 도 같이 고쳤는지
- [ ] 멱등성 확인 (같은 스크립트를 두 번 돌렸을 때 두 번째는 `NOCHANGE`)
- [ ] 롤백 확인 — 적용 후 `-rollback` 하면 **원본과 완전히 일치**하는지 (특히 여러 번 고치는 ldap.conf)
- [ ] 백업이 한 실행에서 파일당 한 번만 생성되는지 (`.bak.<시점>` 이 파일당 1개)
- [ ] 서비스 재시작 표를 고쳤다면 `lib_common.sh` 한 곳만 고쳤는지 (apply/rollback 양쪽에 반영됨)
- [ ] `-dry-run` 출력이 실제 변경과 일치하는지 확인
- [ ] 실제 노드 또는 `-root` fixture 로 최소 1개 시나리오 검증
- [ ] 설정 변경을 적용했다면 **무작위 서버 몇 대를 직접 확인한 결과**를 PR 에 기재
- [ ] `conf/ldap_config.conf` / `conf/assets.txt` 실물(bindpw 포함)이 커밋에 들어가지 않았는지 확인
- [ ] CHANGELOG.md 항목 추가
- [ ] README.md 옵션 표 갱신 필요 여부 확인
- [ ] `ldap_change.sh` 를 고쳤다면: `bash -n ldap_change.sh`, `bash test_change.sh`(전체), 도움말(`-h` 모든 옵션·주제)의 설명과 예시 출력이 실제와 같은지, `bash test_link_ssh.sh`(podman 이 있는 장비)
- [ ] `ldap_change.sh` 가 비밀번호(bindpw, SSH 비밀번호)를 LOG, 화면, 임시 파일, 인자, 환경변수에 남기지 않는지 (`test_change.sh` 마지막의 검색이 0건)
- [ ] `ip_change.sh` 연계(`ldap_change_tool`)를 건드렸다면 두 툴의 연계 시험(`test_change.sh link_*`)과 `../ip_change` 문서도 같이 고쳤는지

- [ ] `-host-file` 을 쓸 때 site 판정이 **항상** `-assets`(자산현황)에서 이뤄지는지, 호스트 목록 파일에 site 정보가 새어 들어가지 않는지 확인
- [ ] `update.sh` 로 갱신해도 `conf/ldap_config.conf`, `conf/assets.txt` 실제 값이 바뀌지 않는지 확인
