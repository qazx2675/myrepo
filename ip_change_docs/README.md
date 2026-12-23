# ip_change 문서 안내

- **도구 이름**: ip_change (ip_change.sh + bin/ip-change-engine_os8)
- **하는 일**: RHEL 6~10 노드의 IP·게이트웨이를 설정 파일에서만 일괄 변경합니다(DHCP 전환·새 프로필·백업·롤백).
- **상태**: 2026-12-24 갱신
- **본문 파일**: [`ip_change.xhtml`](./ip_change.xhtml), [`ip_change_guide.xhtml`](./ip_change_guide.xhtml)
- **작성 방식**: archify 원본(`*.archify.md`)을 질문-답변 형식으로 쓰고, `tools/archify2xhtml` 과 같은 규칙으로 XHTML 과 PNG 를 만들었습니다. 같은 내용의 archify 페이지(`*_archify.html`)도 함께 있습니다.

**2026-12-24 갱신 내용**: 상세 참고 문서 `ip_change.xhtml` 에도 안내 페이지와 같은 그림 10장을 넣었습니다. 두 페이지 모두 같은 PNG 10장을 첨부합니다.

**2026-12-19 갱신 내용**: `ip_change_guide.xhtml` 을 2026-12-07 판(b80b9cd2, 실제 터미널 화면 8장 + 흐름도 2장)으로 바꿨습니다. 예전 그림 `guide_ipchange_flow.png`, `guide_node_flow.png` 는 `guide_wrapper_diagram.png`, `guide_node_diagram.png` 로 바뀌었으니 Confluence 첨부도 새 이름으로 올립니다. `ip_change.xhtml` 에는 대상 노드 gzip 필요, 명령 길이 상한(90000 바이트), `-machine`(auto_setup 전용) 안내를 더했습니다.

## Confluence 에 올리는 방법

페이지마다 아래 순서로 올립니다. 그림은 첨부파일 이름(`ri:attachment`)으로 연결되므로 **파일 이름을 바꾸지 마십시오.**

### `ip_change.xhtml` — 상세 참고 문서 (질문-답변)

1. 이 폴더의 PNG 10장을 **먼저** 페이지에 첨부합니다. 모두 선택해 한 번에 끌어다 놓습니다.
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `ip_change.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

그림 번호:

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `guide_wrapper_diagram.png` | 5. ip_change.sh 로 IP 를 바꾸려면? (권장 흐름) |
| 그림 2 | `term_wrapper_check.png` | 5. ip_change.sh 로 IP 를 바꾸려면? (권장 흐름) |
| 그림 3 | `term_wrapper_apply.png` | 5. ip_change.sh 로 IP 를 바꾸려면? (권장 흐름) |
| 그림 4 | `term_help.png` | 6. 엔진 ip-change-engine_os8 을 직접 실행하려면? |
| 그림 5 | `term_check.png` | 7.2 적용하기 전에 바뀔 내용만 보려면? (-check) |
| 그림 6 | `term_fail.png` | 7.4 키 인증이 안 되는 서버(비밀번호 서버)는 어떻게 하나요? (-p) |
| 그림 7 | `term_oldgw.png` | 7.6 "예전 게이트웨이가 남아 있음" WARN 이 나오면? |
| 그림 8 | `term_oldgw_fix.png` | 7.6 "예전 게이트웨이가 남아 있음" WARN 이 나오면? |
| 그림 9 | `guide_node_diagram.png` | 8. ip_change 는 무엇을 바꾸고 무엇을 바꾸지 않나요? |
| 그림 10 | `term_rollback.png` | 10.2 되돌리는 명령은 무엇인가요? |

본문 구성:

- 0. ip_change: 도구 요약 (핵심 사실)
- 1. Confluence Intelligence 에 이렇게 질문하세요
- 2. 용어는 무슨 뜻인가요?
- 3. ip_change: 어떤 일을 하려면 어떤 명령을 실행하나요? (명령 찾기)
- 4. ip_change: 처음 사용하기 전에 무엇을 준비하나요?
- 5. ip_change.sh 로 IP 를 바꾸려면? (권장 흐름)
- 6. 엔진 ip-change-engine_os8 을 직접 실행하려면?
- 7. 상황별로 ip_change 를 어떻게 실행하나요?
- 8. ip_change 는 무엇을 바꾸고 무엇을 바꾸지 않나요?
- 9. 결과 표와 OK·WARN·FAIL 은 어떻게 읽나요?
- 10. 바꾼 IP 를 되돌리려면? (백업과 롤백)
- 11. ip_change 의 로그와 이력은 어디에 있나요?
- 12. ip_change: 옵션·설정 참고표
- 13. auto_setup 의 m 메뉴로 IP 를 바꾸려면? (os8_mgmt 전용)
- 14. ip_change: 문제가 생기면?
- 15. 안전 규칙은 무엇인가요?
- 16. ip_change: 자주 묻는 질문 (FAQ)

### `ip_change_guide.xhtml` — 흐름도·실제 화면 안내 (archify)

1. 페이지에 그림 10장(PNG)을 먼저 첨부합니다: `term_help.png`, `guide_wrapper_diagram.png`, `term_wrapper_check.png`, `term_wrapper_apply.png`, `term_check.png`, `guide_node_diagram.png`, `term_oldgw.png`, `term_oldgw_fix.png`, `term_fail.png`, `term_rollback.png`
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `ip_change_guide.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

본문 구성:

- 1. 사용법은 어디서 볼 수 있나요?
- 2. ip_change.sh 는 어떤 순서로 실행되나요?
- 3. 노드에서는 어떤 일이 일어나나요?
- 4. 방식 칸의 값은 무엇을 뜻하나요?
- 5. 결과 상태는 무엇을 뜻하나요?
- 6. 되돌리려면 어떻게 하나요?
- 7. 실행하기 전에 무엇을 확인하나요?
- ip_change: 참고한 소스
