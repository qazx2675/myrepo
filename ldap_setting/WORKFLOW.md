# 작업 흐름도 — ldap_setting (LDAP · DNS · NTP · autofs 일괄 적용)

자산현황을 읽어 사이트별 적용 스크립트를 만들고 `gossh`로 배포한 뒤 `ldap_check`로 검증하는 흐름입니다.
옵션은 [README.md](README.md), 파일별 역할은 [ARCHITECTURE.md](ARCHITECTURE.md)를 참고하세요.

```mermaid
flowchart TD
    A["준비<br/>conf/ldap_config.conf · conf/assets.txt (hostname site, 탭/공백)"] --> B["1) deploy_ldap.sh -infra X -dry-run<br/>무엇이 바뀔지 확인 (파일 변경 없음)"]
    B --> C["2) ldap-config-engine -host 소수노드<br/>로그인 · id · ls /appl 확인"]
    C --> D{"문제 없음?"}
    D -- 아니오 --> R["rollback (.bak.시각 복원) · 원인 수정"] --> B
    D -- 예 --> E["3) deploy_ldap.sh -infra X<br/>전체 적용 + 검증"]
    E --> F["엔진: 자산현황을 사이트별로 묶음"]
    F --> G["사이트별 적용 스크립트 1개 생성<br/>(노드별 아님 → gossh 호출은 사이트 수만큼)"]
    G --> H["base64 파이프로 gossh 전송 · 실행"]
    H --> I["노드 현장 판정<br/>RHEL 버전 · hostname s4 예외"]
    I --> J["대상 파일 키 단위 갱신<br/>ldap.conf · autofs_ldap_auth.conf · autofs.conf<br/>nslcd/sssd · resolv.conf · ntp/chrony · auto.appl · auto.master"]
    J --> K["변경 전 원본 .bak.시각 백업<br/>바뀐 게 없으면 NOCHANGE"]
    K --> L["바뀐 파일에 대응하는 서비스만 재시작<br/>nslcd · sssd · autofs · ntpd · chronyd"]
    L --> M["ldap_check.sh 로 3중 교차 검증<br/>(4) 나중에 -check-only 로 재검증)"]
    M --> N["무작위 노드 몇 대 직접 확인"]
```

<details><summary>SVG 이미지로 보기 (workflow.svg)</summary>

![작업 흐름도](workflow.svg)

</details>

## 대화형 실행 — ldap_change.sh (적용, 체크, 되돌리기)

`ldap_change.sh` 가 위 흐름을 묻는 대로 답하며 실행합니다 (`scripts/run.sh` 대체). `-h` 로 옵션과 주제별 설명을 볼 수 있습니다.

```mermaid
flowchart TD
    A["ldap_change.sh [-check | -rollback] [-hosts 파일] [-p]"] --> B{"-h 가 있나?"}
    B -- 예 --> H["도움말만 보여 주고 끝 (종료 코드 0, 모르는 주제는 2)"]
    B -- 아니오 --> C["엔진·gossh·설정·자산현황·ldap_check.sh 를 모두 확인 (질문 전)"]
    C --> D["user 선택(LDAPC_USER 또는 메뉴) → 대상 확인<br/>{user}.txt 또는 -hosts 파일(work/ 폴더에 hostname 파일 + targets.txt)"]
    D --> E["인프라 선택 또는 수동 입력(설정 추가 / 일회성 / CCC)<br/>CCC 는 번호(1~3자리) 입력 · 미등록 서버는 사이트 선택(일회성 제외)"]
    E --> F["재시작 Y/N → (N 이고 일반 인프라면) auto.appl 을 /root 로 이동 Y/N"]
    F --> G["dry-run → 요약(대상·인프라·사이트·URI 순서·IP/VIP·양식) → 적용할까요? y/N"]
    G --> I["적용 → 적용에 성공한 노드만 체크<br/>실패 노드는 따로 표시, 일부 실패면 종료 코드 3"]
    I --> J["다음 할 일: 이동했다면 gossh mv_appl.sh 와 -check 명령(절대경로) 안내"]
```

IP 변경 툴과 연계할 때는 `ip_change.sh` 가 OK 노드의 "hostname 새IP" 를 넘겨 이 스크립트를 `-hosts` 로 실행합니다 (`../ip_change/WORKFLOW.md`).
