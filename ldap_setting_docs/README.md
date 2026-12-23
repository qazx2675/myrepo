# ldap_setting 문서 안내

- **도구 이름**: ldap_setting (./ldap_change.sh + bin/ldap-config-engine_os8)
- **하는 일**: 여러 서버의 LDAP·DNS·NTP·autofs 설정을 인프라·사이트 기준값으로 바꿉니다. 해당 키만 바꾸고 원본은 백업합니다.
- **상태**: 2026-12-19 갱신
- **본문 파일**: [`ldap_setting.xhtml`](./ldap_setting.xhtml)
- **작성 방식**: archify 원본(`*.archify.md`)을 질문-답변 형식으로 쓰고, `tools/archify2xhtml` 과 같은 규칙으로 XHTML 과 PNG 를 만들었습니다. 같은 내용의 archify 페이지(`*_archify.html`)도 함께 있습니다.

**2026-12-19 갱신 내용**: 예전 `ldap_setting.xhtml`(2026-11-18, `scripts/run.sh`·`deploy_ldap.sh` 기준)은 지금 코드와 맞지 않아(`run.sh` 삭제, 엔진 이름 `_os8`) `ldap_change.sh` 기준 운영자 안내로 바꿨습니다. 원본은 ip-ldap-change-standalone 브랜치의 `ldap-setting-guide.archify.md`(12-07)이고, 12-08~12-14 변경(인프라에 없는 사이트 경고 후 실행, 이미 같은 값 표시, 자산현황 문제 시 최종 확인까지 진행, 다른 /root/auto.appl 무시, 자산현황 셋째 칸 무시)을 "1. 2026-12-07 이후 무엇이 바뀌었나요?" 에 더했습니다. 예전 판은 git 이력에 있습니다.

## Confluence 에 올리는 방법

페이지마다 아래 순서로 올립니다. 그림은 첨부파일 이름(`ri:attachment`)으로 연결되므로 **파일 이름을 바꾸지 마십시오.**

### `ldap_setting.xhtml` — 사용 안내 (질문-답변, archify)

1. 페이지에 그림 4장(PNG)을 먼저 첨부합니다: `guide_main_flow.png`, `guide_manual_flow.png`, `guide_base_flow.png`, `guide_edit_flow.png`
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `ldap_setting.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

본문 구성:

- 0. ldap_setting: 도구 요약 (핵심 사실)
- 1. ldap_setting: 2026-12-07 이후 무엇이 바뀌었나요?
- 2. 어떤 명령으로 무엇을 하나요?
- 3. ldap_setting: 처음에 무엇을 준비하나요?
- 4. 전체 작업은 어떤 순서로 진행되나요?
- 5. 새 인프라는 어떻게 입력해서 저장하나요?
- 6. 표준본은 어떻게 불러오나요?
- 7. 설정 파일 미리보기와 공통 양식은 어떻게 쓰나요?
- 8. 체크, 되돌리기, 새 IP 목록은 어떻게 쓰나요?
- 9. 화면에서 쓰는 키는 무엇인가요?
- 10. ldap_setting: 문제가 생기면 어떻게 하나요?
- 11. ldap_setting: 자주 묻는 질문 (FAQ)
- ldap_setting: 참고한 소스
