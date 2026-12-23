# ldap_check 문서 안내

- **도구 이름**: ldap_check (단독 bash ldap_check.sh)
- **하는 일**: LDAP·DNS·NTP·autofs 설정이 인프라·사이트 기준값과 같은지 읽기 전용으로 검증합니다(RHEL 6~10).
- **상태**: 2026-12-19 갱신
- **본문 파일**: [`ldap_check.xhtml`](./ldap_check.xhtml), [`ldap_check_guide.xhtml`](./ldap_check_guide.xhtml)
- **작성 방식**: archify 원본(`*.archify.md`)을 질문-답변 형식으로 쓰고, `tools/archify2xhtml` 과 같은 규칙으로 XHTML 과 PNG 를 만들었습니다. 같은 내용의 archify 페이지(`*_archify.html`)도 함께 있습니다.

**2026-12-19 갱신 내용**: VIP 대역, storage 가 같은 사이트 판별, CCC 인프라, 자산현황 셋째 칸 무시, 기대값 지정 모드와 /appl 마운트 확인(12-16 판)을 `ldap_check.xhtml` 3.4절·6절에 더하고 변경 안내를 추가했습니다.

## Confluence 에 올리는 방법

페이지마다 아래 순서로 올립니다. 그림은 첨부파일 이름(`ri:attachment`)으로 연결되므로 **파일 이름을 바꾸지 마십시오.**

### `ldap_check.xhtml` — 상세 참고 문서 (질문-답변)

1. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
2. `ldap_check.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

본문 구성:

- 0. ldap_check: 도구 요약 (핵심 사실)
- 1. ldap_check: 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기)
- 2. ldap_check: 처음 사용하기 전에 무엇을 준비하나?
- 3. ldap_check 는 무엇을 어떻게 점검하나?
- 4. ldap_check: 결과는 어떻게 읽나?
- 5. 기준 파일(ldap_config.conf)의 키는 무엇인가?
- 6. ldap_check: 문제가 생기면?
- 7. ldap_check: 자주 묻는 질문 (FAQ)

### `ldap_check_guide.xhtml` — 2026-12 변경 안내 (그림 포함, archify)

1. 페이지에 그림 1장(PNG)을 먼저 첨부합니다: `guide_mount_flow.png`
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `ldap_check_guide.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

본문 구성:

- 1. ldap_check: 무엇이 바뀌었나?
- 2. /appl 마운트 확인은 어떻게 동작하나?
- 3. CCC 인프라는 어떻게 점검하나?
- 4. ldap_check: 문제가 생기면?
- 5. ldap_check: 자주 묻는 질문 (FAQ)
- ldap_check: 참고한 소스
