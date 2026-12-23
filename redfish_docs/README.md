# 레드피시 환경설정 체크툴 (redfish) 문서 안내

- **도구 이름**: redfish (bash bios.sh, 실행 파일 bin/biostool)
- **하는 일**: BMC Redfish API 로 BIOS 표준값 점검·전체비교·Pending 설정, BMC 계정 생성·비밀번호 변경, 관리망 계정 점검(access·cron·fix)을 합니다.
- **상태**: 2026-12-24 갱신
- **본문 파일**: [`redfish.xhtml`](./redfish.xhtml), [`redfish_guide.xhtml`](./redfish_guide.xhtml)
- **작성 방식**: archify 원본(`*.archify.md`)을 질문-답변 형식으로 쓰고, `tools/archify2xhtml` 과 같은 규칙으로 XHTML 과 PNG 를 만들었습니다. 같은 내용의 archify 페이지(`*_archify.html`)도 함께 있습니다.

**2026-12-19 갱신 내용**: `redfish.xhtml` 에 5-1절 "관리망 계정은 어떻게 점검하고 조치하나? (access, access -cron, fix)" 를 추가하고 명령 찾기 표·도구 요약·5.1 계정 생성(TUI 안 진행, 재점검 결과 갱신)을 고쳤습니다. 변경 안내 `redfish_guide.xhtml` 의 터미널 화면 3장은 원본 README 에 기록된 랩 mock BMC 실행 결과를 그대로 그림으로 만든 것입니다(계정·IP 는 mock 시험값). 같은 날 bios-collect ffe845fa 의 `bash bios.sh account -from <todo·로그>` 와 서버별 관리자 계정(`rf.conf` 의 `host:<호스트>_user`, `bash encrypt.sh rf-host <호스트>`)도 5-1절·5-1.1 과 변경 안내 5-1절에 반영했습니다.

**2026-12-24 갱신 내용**: 상세 참고 문서 `redfish.xhtml` 의 5-1절에도 안내 페이지와 같은 그림 5장을 넣었습니다. 두 페이지 모두 같은 PNG 5장을 첨부합니다.

**2026-12-21 갱신 내용**: bios-collect 8ab818d0 기준으로, 로그인 확인(`access`·`-cron`·`fix`·점검 끝 계정 단계)의 기본이 user1 유무·로그인만 보고 user2 는 `-user2`, 권한 비교는 `-role` 을 줄 때만 보는 동작을 `redfish.xhtml`(도구 요약·명령 찾기·4장 계정 생성 질문·5-1절)과 `redfish_guide.xhtml`(1·3·4·5·6·7·8절)에 반영했습니다. 기본 access 화면 `term_rf_access_user1.png` 는 원본 README 에 기록된 랩 mock 실행 결과를 그림으로 만든 것입니다. 기존 `term_rf_access.png`·`term_rf_fix.png` 는 `-user2` 를 줬을 때의 화면으로 설명을 바꿨습니다.

## Confluence 에 올리는 방법

페이지마다 아래 순서로 올립니다. 그림은 첨부파일 이름(`ri:attachment`)으로 연결되므로 **파일 이름을 바꾸지 마십시오.**

### `redfish.xhtml` — 상세 참고 문서 (질문-답변)

1. 이 폴더의 PNG 5장을 **먼저** 페이지에 첨부합니다. 모두 선택해 한 번에 끌어다 놓습니다.
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `redfish.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

그림 번호:

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `guide_acct_flow.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (access, access -cron, fix) |
| 그림 2 | `term_rf_access_user1.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (access, access -cron, fix) |
| 그림 3 | `term_rf_access.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (access, access -cron, fix) |
| 그림 4 | `term_rf_cron.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (access, access -cron, fix) |
| 그림 5 | `term_rf_fix.png` | 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (access, access -cron, fix) |

본문 구성:

- 0. redfish: 도구 요약 (핵심 사실)
- 1. redfish: 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기)
- 2. redfish: 처음 사용하기 전에 무엇을 준비하나?
- 3. 비밀번호 암호화와 벤더 암호화 키는 어떻게 만드나?
- 4. BIOS 점검·전체비교·수정은 어떻게 실행하나? (bash bios.sh)
- 5. BMC 계정은 어떻게 만들고 비밀번호는 어떻게 바꾸나?
- 5-1. 관리망 계정은 어떻게 점검하고 조치하나? (access, access -cron, fix)
- 6. 실제 장비에 처음 적용할 때는 어떤 순서로 하나? (표준 안전 절차)
- 7. redfish: 설정·옵션·결과 파일·상태 코드 참고표
- 8. redfish: 문제가 생기면? (진단·백업·롤백)
- 9. redfish: 자주 묻는 질문 (FAQ)

### `redfish_guide.xhtml` — 변경 안내와 관리망 계정 점검 (그림·화면 포함, archify)

1. 페이지에 그림 5장(PNG)을 먼저 첨부합니다: `guide_acct_flow.png`, `term_rf_access_user1.png`, `term_rf_access.png`, `term_rf_cron.png`, `term_rf_fix.png`
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `redfish_guide.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

본문 구성:

- 1. redfish: 무엇이 바뀌었나?
- 2. 관리망 계정 점검은 어떤 순서로 쓰나?
- 3. 계정 접근 확인(access)은 어떻게 하나?
- 4. cron 점검은 어떻게 등록하고 무엇을 남기나?
- 5. 조치(fix)는 어떻게 하나?
- 5-1. cron 결과로 계정을 만들고, 벤더 계정이 안 되는 서버는 어떻게 하나?
- 6. redfish: 점검 끝 계정 추가는 어떻게 바뀌었나?
- 7. redfish: 처음 쓸 때 무엇을 준비하나?
- 8. redfish: 문제가 생기면?
- 9. redfish: 자주 묻는 질문 (FAQ)
- redfish: 참고한 소스
