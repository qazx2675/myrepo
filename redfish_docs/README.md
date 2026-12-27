# 레드피시 환경설정 체크툴 (redfish) 문서 안내

- **도구 이름**: redfish (bash bios.sh, 실행 파일 bin/biostool)
- **하는 일**: BMC Redfish API 로 BIOS 표준값 점검·전체비교·수정(다음 재부팅 때 반영)을 합니다. BMC 계정 생성·비밀번호 변경·관리망 계정 점검은 `auth_info` 가 합니다.
- **상태**: 2026-12-26 갱신
- **본문 파일**: [`redfish.xhtml`](./redfish.xhtml), [`redfish_guide.xhtml`](./redfish_guide.xhtml)
- **작성 방식**: archify 원본(`*.archify.md`)을 질문-답변 형식으로 쓰고, `tools/archify2xhtml` 과 같은 규칙으로 XHTML 과 PNG 를 만들었습니다. 같은 내용의 archify 페이지(`*_archify.html`)도 함께 있습니다.

**이번에 다시 올릴 것** (bios-collect `c825fadd`, auth_info-dist `c7d46b7`, 2026-12-26): 두 페이지 모두 PNG 와 본문을 바꿉니다. 이미 올린 페이지면 같은 이름의 첨부를 새 파일로 덮어쓰고 새 PNG 를 더 첨부한 뒤 본문을 다시 붙여 넣습니다.

- `bios.sh`(BIOS) 와 `auth_info`(계정) 의 역할을 나눠 적었습니다.
- Supermicro·조립 서버 수정(4.5절), 동시 실행 수 바꾸기와 최대 수·열린 파일 수 한도(4.9절), `rf.conf` 고르기(3.1절), 100MB 자동 정리(7.3절), 화면의 한글과 파일의 코드 대조표(7.5절), 한글 화면 자동 맞춤(8.3절)을 넣었습니다.
- `-J` / `REDFISH_SSH_JUMP` 경유 접속과 `hw_info` 넘기기(0, 1, 4.1, 7.1절), 2026-12-26 대상·경로·재시도(`#user-xml`)·`-cron-line`·`fix`·`passwd` 수정 사항(0, 4.7, 4.8, 5.2, 5-1, 7.1, 7.3절)을 반영했습니다.
- 화면 그림은 모두 새로 찍었습니다(모의 BMC, 이름·IP·계정은 시험값).

계정 생성과 결과 화면(`auth_info`)은 [`auth_info_docs/`](../auth_info_docs/README.md) 에 따로 있습니다.

## Confluence 에 올리는 방법

페이지마다 아래 순서로 올립니다. 그림은 첨부파일 이름(`ri:attachment`)으로 연결되므로 **파일 이름을 바꾸지 마십시오.**

### `redfish.xhtml` — 상세 참고 문서 (질문-답변)

1. 이 폴더의 PNG 10장을 **먼저** 페이지에 첨부합니다. 모두 선택해 한 번에 끌어다 놓습니다.
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `redfish.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

그림 번호:

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `term_rf_check.png` | 4.2 TUI 는 어떤 순서로 진행되나? |
| 그림 2 | `term_rf_compare.png` | 4.4 전체비교의 기준 서버는 어떻게 정하나? |
| 그림 3 | `term_rf_edit.png` | 4.5 BIOS 값을 수정하려면? (e 키, 3가지 방법) |
| 그림 4 | `term_rf_edit2.png` | 4.5 BIOS 값을 수정하려면? (e 키, 3가지 방법) |
| 그림 5 | `guide_acct_flow.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (auth_info verify, auth_info fix) |
| 그림 6 | `term_rf_access_user1.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (auth_info verify, auth_info fix) |
| 그림 7 | `term_rf_access.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (auth_info verify, auth_info fix) |
| 그림 8 | `term_rf_cron.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (auth_info verify, auth_info fix) |
| 그림 9 | `term_rf_fix.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (auth_info verify, auth_info fix) |
| 그림 10 | `term_rf_fix_done.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (auth_info verify, auth_info fix) |

본문 구성:

- 0. redfish: 도구 요약 (핵심 사실)
- 1. redfish: 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기)
- 2. redfish: 처음 사용하기 전에 무엇을 준비하나?
- 3. 비밀번호 암호화와 벤더 암호화 키는 어떻게 만드나?
- 4. BIOS 점검·전체비교·수정은 어떻게 실행하나? (bash bios.sh)
- 5. BMC 계정은 어떻게 만들고 비밀번호는 어떻게 바꾸나?
- 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (auth_info verify, auth_info fix)
- 6. 실제 장비에 처음 적용할 때는 어떤 순서로 하나? (표준 안전 절차)
- 7. redfish: 설정·옵션·결과 파일·상태 코드 참고표
- 8. redfish: 문제가 생기면? (진단·백업·롤백)
- 9. redfish: 자주 묻는 질문 (FAQ)

### `redfish_guide.xhtml` — 관리망 계정 점검 안내 (그림·화면 포함, archify)

1. 페이지에 그림 6장(PNG)을 먼저 첨부합니다: `guide_acct_flow.png`, `term_rf_access_user1.png`, `term_rf_access.png`, `term_rf_cron.png`, `term_rf_fix.png`, `term_rf_fix_done.png`
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `redfish_guide.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

본문 구성:

- 1. redfish: 하려는 일에 맞는 명령은 무엇인가?
- 2. redfish: 관리망 계정 점검은 어떤 순서로 쓰나?
- 3. redfish: 로그인 확인(verify)은 어떻게 하나?
- 4. redfish: cron 점검은 어떻게 등록하고 무엇을 남기나?
- 5. redfish: 조치(fix)는 어떻게 하나?
- 5-1. redfish: cron 결과로 계정을 만들고, 벤더 계정이 안 되는 서버는 어떻게 하나?
- 6. redfish: BIOS 점검 화면에서 바로 계정을 만들려면?
- 7. redfish: 처음 쓸 때 무엇을 준비하나?
- 8. redfish: 문제가 생기면?
- 9. redfish: 자주 묻는 질문 (FAQ)
