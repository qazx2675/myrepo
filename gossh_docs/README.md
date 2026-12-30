# gossh 문서 안내

- **도구 이름**: gossh (병렬 SSH 실행 도구 v2). 같은 실행 파일을 pdsh 이름으로도 씁니다.
- **하는 일**: 여러 서버(수천 대)에 같은 명령을 동시에 SSH 로 실행하고 결과를 호스트: 출력줄 형태로 모아 보여 줍니다.
- **상태**: 2026-12-24 갱신
- **본문 파일**: [`gossh.xhtml`](./gossh.xhtml), [`gossh_usage_guide.xhtml`](./gossh_usage_guide.xhtml), [`gossh_guide.xhtml`](./gossh_guide.xhtml)
- **작성 방식**: archify 원본(`*.archify.md`)을 질문-답변 형식으로 쓰고, `tools/archify2xhtml` 과 같은 규칙으로 XHTML 과 PNG 를 만들었습니다. 같은 내용의 archify 페이지(`*_archify.html`)도 함께 있습니다.

**2026-12-30 갱신 내용**: `gossh.xhtml`(5-2절)과 `gossh_usage_guide.xhtml` 에 서버 사양 조사 `-spec` 을 더했습니다. 새 그림은 없습니다.

**2026-12-24 갱신 내용**: `gossh.xhtml` 에 그림을 넣고, 2026-12-23 에 바뀐 도구 동작(`-J`·`-Jc` 점프 서버 경유, `-b` 이름 줄을 `-w` 목록에 다시 쓰기, 접속불가 한 줄에 한 대, `svr1`·`svr01` 구분)을 더했습니다. 새 화면 `term_gossh_b.png`·`term_gossh_b_reuse.png` 는 가짜 서버로 실제 실행한 것이고, `term_gossh_jump.png` 는 `gossh -h -J` 의 내장 예시입니다. 사용 가이드의 `workflow.svg` 는 PNG(`guide_gossh_workflow.png`)로 바꿨습니다.

**2026-12-19 갱신 내용**: `-p` 비밀번호의 keyboard-interactive 전송(12-10), `gossh_os6` 다시 제공(12-10), `-sv`·`-lu` 실행 중 Ctrl+C 처리(12-11), 위험 명령 확인 재입력 붙여넣기 수정(11-27)을 `gossh.xhtml`·`gossh_usage_guide.xhtml` 에 반영하고, 변경 안내 `gossh_guide.xhtml`(+ archify 원본 `gossh_guide.archify.md`, 페이지 `gossh_guide_archify.html`)을 추가했습니다.

## Confluence 에 올리는 방법

페이지마다 아래 순서로 올립니다. 그림은 첨부파일 이름(`ri:attachment`)으로 연결되므로 **파일 이름을 바꾸지 마십시오.**

### `gossh.xhtml` — 상세 참고 문서 (질문-답변)

1. 페이지에 그림 6장(PNG)을 **먼저** 첨부합니다. 폴더의 PNG 를 모두 첨부해도 됩니다.
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `gossh.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

그림 번호:

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `term_gossh_p.png` | 2.3 인증은 어떻게 하나? |
| 그림 2 | `term_gossh_b.png` | 4. 같은 결과 묶기(-b)는 어떻게 쓰나? |
| 그림 3 | `term_gossh_b_reuse.png` | 4. 같은 결과 묶기(-b)는 어떻게 쓰나? |
| 그림 4 | `term_gossh_sv.png` | 5. 여러 명령의 조사 표(-sv)는 어떻게 만드나? |
| 그림 5 | `term_gossh_jump.png` | 7-1. 직접 접속이 안 되는 서버는 어떻게 하나? (-J 점프 서버 경유, 2026-12-23) |
| 그림 6 | `guide_ctrlc_flow.png` | 8.2 Ctrl+C 동작 (1초 안에 누른 횟수) |

본문 구성:

- 0. gossh: 도구 요약 (핵심 사실)
- 1. gossh: 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기)
- 2. gossh: 처음 사용하기 전에 무엇을 준비하나?
- 3. 기본 명령 실행은 어떻게 하나?
- 4. 같은 결과 묶기(-b)는 어떻게 쓰나?
- 5. 여러 명령의 조사 표(-sv)는 어떻게 만드나?
- 5-1. 접속 user 조회(-lu)는 어떻게 하나?
- 6. 기준 서버와 비교·설정 복사(-rpm, -tmp, -limit, -tl)는 어떻게 하나?
- 7. 한 서버에 대화형으로 접속(-i &lt;호스트&gt;)하려면?
- 7-1. 직접 접속이 안 되는 서버는 어떻게 하나? (-J 점프 서버 경유, 2026-12-23)
- 8. 실행 중에 어떻게 제어하나? (-m, Ctrl+C)
- 9. OS 설치 중 서버 거르기(-pm)와 autofs 보호는 무엇인가?
- 10. 위험 명령은 어떻게 차단되나? (강제 실행 절차)
- 11. gossh: 옵션·결과 파일 참고표
- 12. gossh: 문제가 생기면?
- 13. gossh: 자주 묻는 질문 (FAQ)

### `gossh_usage_guide.xhtml` — 사용 가이드 (초보자용)

1. 페이지에 그림 1장(PNG)을 먼저 첨부합니다: `guide_gossh_workflow.png`
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `gossh_usage_guide.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

본문 구성:

- 1. gossh 는 무엇인가?
- 2. gossh 는 어떻게 실행하나?
- 3. 상황별로 어떻게 쓰나? (Q&amp;A)
- 4. 꼭 알아야 할 주의사항은?

### `gossh_guide.xhtml` — 2026-11~12 변경 안내 (그림·화면 포함, archify)

1. 페이지에 그림 4장(PNG)을 먼저 첨부합니다: `guide_auth_flow.png`, `term_gossh_p.png`, `guide_ctrlc_flow.png`, `term_gossh_sv.png`
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `gossh_guide.xhtml` 내용을 모두 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

본문 구성:

- 1. gossh: 무엇이 바뀌었나?
- 2. 비밀번호(-p)는 어떤 순서로 쓰나?
- 3. OS6 관리 서버에서는 어떤 파일을 쓰나?
- 4. -sv·-lu 실행 중 Ctrl+C 는 어떻게 동작하나?
- 5. 위험 명령 확인의 재입력은 무엇이 나아졌나?
- 6. gossh: 문제가 생기면?
- 7. gossh: 자주 묻는 질문 (FAQ)
- gossh: 참고한 소스
