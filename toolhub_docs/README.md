# 통합관리툴 문서 안내

- **도구 이름**: 통합관리툴 toolhub (명령 mn, mnc)
- **하는 일**: 도구 폴더 목록 TUI, 고른 폴더로 셸 이동, 도구별 추천 작업과 질문 검색. 예전 mn 을 대체합니다.
- **상태**: 새 문서 (2026-12-19)
- **본문 파일**: [`toolhub.xhtml`](./toolhub.xhtml)
- **작성 방식**: archify 원본(`*.archify.md`)을 질문-답변 형식으로 쓰고, `tools/archify2xhtml` 과 같은 규칙으로 XHTML 과 PNG 를 만들었습니다. 같은 내용의 archify 페이지(`*_archify.html`)도 함께 있습니다.

## Confluence 에 올리는 방법

페이지마다 아래 순서로 올립니다. 그림은 첨부파일 이름(`ri:attachment`)으로 연결되므로 **파일 이름을 바꾸지 마십시오.**

### `toolhub.xhtml` — 통합관리툴 사용 안내 (본문)

1. 페이지에 그림 4장(PNG)을 먼저 첨부합니다: `term_toolhub_list.png`, `term_toolhub_rec.png`, `term_toolhub_search.png`, `term_toolhub_q.png`
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `toolhub.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

본문 구성:

- 0. toolhub: 도구 요약 (핵심 사실)
- 1. toolhub: 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기)
- 2. toolhub: 처음 사용하기 전에 무엇을 준비하나? (설치)
- 3. 툴 목록 화면은 어떻게 보이나?
- 4. 추천작업 탭과 질문 검색은 어떻게 쓰나?
- 5. 화면에서 쓰는 키는 무엇인가?
- 6. 설정 파일은 어떻게 적나?
- 7. toolhub: 문제가 생기면?
- 8. toolhub: 자주 묻는 질문 (FAQ)
- toolhub: 참고한 소스
