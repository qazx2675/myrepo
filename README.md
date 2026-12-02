# IP 변경 + LDAP 변경 툴

| 폴더 | 내용 |
|---|---|
| `ip_change/` | IP 변경 툴. 실행: `./ip_change.sh` |
| `ldap_setting/` | LDAP 변경 툴. 실행: `./ldap_change.sh` |
| `ldap_check/` | LDAP 툴이 쓰는 체크 스크립트 |

IP 변경과 LDAP 변경은 각각 따로 실행할 수 있습니다. IP 변경에 이어서 LDAP 변경까지 하려면 `ip_change.sh` 위쪽의 `ldap_change_tool=""` 에 `ldap_change.sh` 의 절대경로를 적으십시오.

## 설치 (폐쇄망, 빌드 불필요)

1. 세 폴더를 내려받습니다. `ldap_check` 를 `ldap_setting` 과 나란히 두지 않으면 `ldap_change.sh` 의 `ldap_check_dir` 에 경로를 적습니다.
2. 실행 권한을 줍니다: `chmod +x ip_change/*.sh ip_change/bin/* ldap_setting/*.sh ldap_setting/bin/* ldap_check/*.sh`
3. `ldap_setting/conf` 의 `ldap_config.conf.sample`, `assets.txt.sample` 을 `.sample` 을 뺀 이름으로 복사해 값을 채우고 `chmod 600 ldap_setting/conf/ldap_config.conf` 를 실행합니다.
4. 두 스크립트의 `user_route` 를 채웁니다. 작업 서버에는 `gossh` 가, 대상 노드에는 `gzip` 이 필요합니다.

사용법은 두 스크립트의 `-h`, `-h <옵션 또는 주제>` 와 각 폴더의 README 를 보십시오.

## 확인 상태

- 자동 테스트 전체 통과 (2026-12-02, 이 브랜치의 커밋과 배포용 `ldap-config-engine_os8` 기준): test_all 198, test_change 150, test_service 50, test_check 22, test_tui 16, test_link_ssh 10, test_vip_ssh 6, test_mount_kill 4, Go vet/test (ldap_setting, ip_change). 실패 0.
- **미확인**: 처음 쓰는 사람의 입력 화면 사용(U-10), 운영 장비의 실제 /appl 마운트(M-13), 실제 LDAP 로그인과 운영 서비스 재시작. 운영에서는 1~2대로 먼저 확인하십시오.
- 양식이나 VIP 를 쓴 새 `ldap_config.conf` 를 예전 엔진과 함께 쓰지 마십시오.
