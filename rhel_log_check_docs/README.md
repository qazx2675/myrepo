# 레드햇 log check 문서 안내

- **도구 이름**: 레드햇 log check (rhel-health-check 바이너리 + health_check.sh)
- **하는 일**: 여러 RHEL·Rocky 서버의 치명 장애 로그, 재부팅 전후 로그, OS 설치일, CPU·메모리 90% 이상 시점을 읽기 전용으로 점검합니다.
- **상태**: 새 문서 (2026-12-19)
- **본문 파일**: [`rhel_log_check.xhtml`](./rhel_log_check.xhtml)
- **작성 방식**: archify 원본(`*.archify.md`)을 질문-답변 형식으로 쓰고, `tools/archify2xhtml` 과 같은 규칙으로 XHTML 과 PNG 를 만들었습니다. 같은 내용의 archify 페이지(`*_archify.html`)도 함께 있습니다.

## Confluence 에 올리는 방법

페이지마다 아래 순서로 올립니다. 그림은 첨부파일 이름(`ri:attachment`)으로 연결되므로 **파일 이름을 바꾸지 마십시오.**

### `rhel_log_check.xhtml` — 레드햇 log check 사용 안내 (본문)

1. 페이지에 그림 3장(PNG)을 먼저 첨부합니다: `guide_rhel_flow.png`, `term_rhel_summary.png`, `term_rhel_detail.png`
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `rhel_log_check.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다.

본문 구성:

- 0. 도구 요약 (핵심 사실)
- 1. 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기)
- 2. 처음 사용하기 전에 무엇을 준비하나?
- 3. 실행하면 무엇을 묻나?
- 4. 점검은 어떤 순서로 진행되나?
- 5. 리포트는 어떻게 읽나?
- 6. 무엇을 치명 장애로 잡나?
- 7. 재부팅과 last 대조는 어떻게 보나?
- 8. 문제가 생기면?
- 9. 자주 묻는 질문 (FAQ)
- 참고한 소스
