# archify2xhtml

archify 안내 페이지의 원본(`*.archify.md`)을 Confluence 소스 편집기에 붙여 넣을 수 있는 XHTML 과 첨부용 PNG 로 바꿉니다. 모든 도구의 문서에 함께 쓰는 공용 스크립트입니다.

archify 가 만든 **HTML 은 입력으로 쓸 수 없습니다.** 그 HTML 을 만든 원본 `.archify.md` 를 넣습니다.

> 이 도구는 100% 신뢰하기보다는 참고용(보조 도구)으로 사용하는 것을 권장합니다. Confluence 에 저장하기 전에 미리 보기로 표와 그림을 확인하세요.

## 1. 설치 방법

빌드는 필요 없습니다. 아래 세 가지가 있는 PC 에서 실행합니다. 폐쇄망 서버에서 실행하는 도구가 아닙니다.

| 필요한 것 | 설명 |
|---|---|
| Node.js 18 이상 | npm 패키지는 설치하지 않습니다. |
| archify 스킬 | 기본 위치는 `~/.claude/skills/archify` 입니다. 다른 곳에 있으면 `--archify <폴더>` 나 환경변수 `ARCHIFY_DIR` 로 지정합니다. |
| Chrome 또는 Edge | 그림을 PNG 로 만들 때 씁니다. 찾지 못하면 환경변수 `ARCHIFY_CHROME` 에 실행 파일 경로를 넣습니다. Linux 에는 한글 글꼴(Noto Sans CJK KR)도 필요합니다. |

## 2. 사용 방법

```bash
# 먼저 다른 폴더에 만들어 확인합니다.
node tools/archify2xhtml/archify2xhtml.mjs <원본.archify.md> <출력폴더> --name <문서이름>

# 예: ip_change 안내
node tools/archify2xhtml/archify2xhtml.mjs /c/통합/wt-ip/docs/guide/ip-change-guide.archify.md ./out --name ip_change_guide

# 이미 있는 문서를 새로 만든 것으로 바꿉니다.
node tools/archify2xhtml/archify2xhtml.mjs <원본.archify.md> <도구>_docs --name <문서이름> --force
```

Confluence 에 올리는 순서:

1. 만들어진 PNG 를 페이지에 먼저 첨부합니다. 파일 이름은 바꾸지 않습니다.
2. 편집 화면에서 소스 편집기(`<>`)를 엽니다.
3. `.xhtml` 내용을 모두 붙여 넣고 저장합니다.

PNG 이름은 archify 원본의 그림 id 로 정해집니다(`install-flow` → `guide_install_flow.png`). 손으로 만든 PNG 와 이름이 다르면 새 PNG 를 첨부해야 합니다.

### 원복 방법

- 새로 만든 파일: 실행이 끝나면 화면에 나오는 파일을 지웁니다.
- `--force` 로 덮어쓴 파일: 커밋된 파일이면 `git checkout -- <파일>` 로 되돌립니다. 커밋하지 않은 내용은 되돌릴 수 없습니다.
- Confluence 페이지: "페이지 기록"에서 이전 버전으로 복원합니다.

## 3. 옵션별 상세 설명

| 옵션 | 설명 | 기본값 |
|---|---|---|
| `--name <이름>` | XHTML 파일 이름(확장자 제외) | 원본 파일 이름 |
| `--prefix <접두어>` | 그림 PNG 이름 앞에 붙일 값 | `guide_` |
| `--width <px>` | 본문에 보일 그림 너비 | `900` |
| `--no-png` | PNG 를 만들지 않고 XHTML 만 만듭니다. | PNG 도 만듦 |
| `--no-number` | 제목 앞에 `1.` 같은 번호를 붙이지 않습니다. | 붙임 |
| `--toc` | 결론 아래에 목차 매크로를 넣습니다. | 넣지 않음 |
| `--force` | 이미 있는 파일을 덮어씁니다. 없으면 아무것도 바꾸지 않고 멈춥니다. | 멈춤 |
| `--lf` | 줄바꿈을 LF 로 씁니다. | CRLF |
| `--archify <폴더>` | archify 스킬 폴더 | `~/.claude/skills/archify` |
| `-h` | 사용법을 보여 줍니다. | |

### archify 블록이 바뀌는 모양

문장은 바꾸지 않고 그대로 옮깁니다. STE100 이나 질문형 제목으로 쓰려면 archify 원본을 그렇게 씁니다.

| archify 원본 | Confluence |
|---|---|
| 맨 위 결론 | `info` 매크로(제목 "결론") |
| 근거 목록, `@answer scope` | 글머리 목록, "기준: ..." 한 줄 |
| `## 제목` | 번호가 붙은 `h2` |
| 그림(`@workflow` 등) | PNG 첨부 그림과 그림 제목 |
| `@steps` | 번호·단계·설명 표 |
| 표, `@facts` | 표. `{good:..}`, `{caution:..}`, `{bad:..}` 는 초록·노랑·빨강 `status` 매크로 |
| `@callout` | `note`, `info`, `tip`, `warning` 매크로 |
| 코드 블록, `@code`, diff | `code` 매크로. `@code` 는 지정한 커밋이 아니라 지금 파일에서 읽습니다. |
| `- [ ]` 점검 목록 | Confluence 작업 목록 |
| `@image` | 출력 폴더로 복사한 첨부 그림 |
| `@chart`(CSV) | 데이터 표. CSV 값 안에 쉼표가 있으면 열이 어긋납니다. CSV 가 아니면 건너뛰고 "주의"로 알려 줍니다. |
| `mermaid` 차트 | 그림으로 바꾸지 못해 원문을 `code` 매크로로 넣고 "주의"로 알려 줍니다. |
| `@source` | 맨 아래 "참고한 소스" 목록 |

그림 속 이동, 확대, 테마 전환 같은 동작은 옮겨지지 않습니다. 본문의 출처·그림 노드 링크는 글자만 남습니다.

## 4. 문서별 설명

| 파일 | 역할 |
|---|---|
| `archify2xhtml.mjs` | 변환 스크립트. 원본 해석과 그림 그리기는 설치된 archify(`explainer/parse.mjs`, `explainer/inline.mjs`, `bin/archify.mjs deliver`, `bin/export-svg.mjs`)를 씁니다. archify 를 업데이트한 뒤 오류가 나면 이 부분부터 확인합니다. |
| `README.md` | 이 문서 |
