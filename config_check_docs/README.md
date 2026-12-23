# config_check 문서 안내

- **도구 이름**: config_check (실행 파일 config_check.sh, Bash)
- **하는 일**: 여러 HPC 서버의 OS 설정을 점검합니다. 사용자가 고르면 설정을 적용합니다(y 또는 set). 적용 뒤 다시 점검하고 결과 리포트(벤더별 코멘트 포함)를 출력합니다.
- **본문 파일**: [`config_check.xhtml`](./config_check.xhtml)
- **작성 방식**: ASD-STE100 규칙(짧은 문장, 한 단계에 한 동작, 도구 이름 반복)의 질문-답변 형식. Confluence Intelligence 가 각 절만 읽어도 답할 수 있도록 작성했습니다.

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다. 이미 있는 페이지면 그대로 씁니다.
2. 이 폴더의 PNG 4장을 **먼저** 페이지에 첨부합니다. 모두 선택해 한 번에 끌어다 놓습니다. **파일 이름을 바꾸지 마십시오.** 본문이 이름으로 그림을 찾습니다.
3. 편집 화면에서 소스 편집기(`<>`)를 열고 기존 내용을 모두 지웁니다.
4. `config_check.xhtml` 내용을 전부 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

## 그림 번호

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `guide_config_check_flow.png` | 3. config_check: 실행 모드 3가지는 어떻게 다른가? |
| 그림 2 | `term_cc_check.png` | 4. config_check: 표준 작업 절차는 무엇인가? (안전 순서) |
| 그림 3 | `term_cc_set.png` | 4. config_check: 표준 작업 절차는 무엇인가? (안전 순서) |
| 그림 4 | `term_cc_comment.png` | 5. 결과 리포트는 어떻게 읽나? |

흐름도는 master 의 `HPC/config_check/workflow.svg` 를 PNG 로 바꾼 것입니다(다른 상자에 가려진 "종료" 상자만 위로 옮김). 화면은 스크립트를 실제로 실행한 것이고, gossh 응답은 가짜 서버 값입니다. 회사 hostname·IP 는 없습니다.

## 본문 구성

`config_check.xhtml`:

- 0. config_check: 도구 요약 (핵심 사실)
- 1. config_check: 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기)
- 2. config_check: 처음 사용하기 전에 무엇을 준비하나?
- 3. config_check: 실행 모드 3가지는 어떻게 다른가?
- 4. config_check: 표준 작업 절차는 무엇인가? (안전 순서)
- 5. 결과 리포트는 어떻게 읽나?
- 6. auto_setup·setup_check 와는 어떻게 연결하나?
- 7. config_check: 설정·파일 참고표
- 8. config_check: 문제가 생기면? (롤백 포함)
- 9. config_check: 자주 묻는 질문 (FAQ)
