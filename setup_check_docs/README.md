# setup_check 문서 안내

- **도구 이름**: setup_check (프로그램 new_setup, 바이너리 bin/new_setup, RHEL 6 용 bin/new_setup_os6)
- **하는 일**: 새로 OS 를 설치한 서버의 설치 상태를 판정합니다. 결과를 8열 표(hostname|상태|설정체크|CPU테스트|stress-ng|H/T|OS|비고)로 출력합니다.
- **본문 파일**: [`setup_check.xhtml`](./setup_check.xhtml)
- **작성 방식**: ASD-STE100 규칙(짧은 문장, 한 단계에 한 동작, 도구 이름 반복)의 질문-답변 형식. Confluence Intelligence 가 각 절만 읽어도 답할 수 있도록 작성했습니다.

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다. 이미 있는 페이지면 그대로 씁니다.
2. 이 폴더의 PNG 5장을 **먼저** 페이지에 첨부합니다. 모두 선택해 한 번에 끌어다 놓습니다. **파일 이름을 바꾸지 마십시오.** 본문이 이름으로 그림을 찾습니다.
3. 편집 화면에서 소스 편집기(`<>`)를 열고 기존 내용을 모두 지웁니다.
4. `setup_check.xhtml` 내용을 전부 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

## 그림 번호

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `term_sc_basic.png` | 3.1 결과 표는 어떻게 읽나? |
| 그림 2 | `term_sc_judge.png` | 4. -run 은 어떤 순서로 진행하나? |
| 그림 3 | `term_sc_endtime.png` | 4. -run 은 어떤 순서로 진행하나? |
| 그림 4 | `term_sc_auto.png` | 4.1 -run -auto 는 무엇이 다른가? |
| 그림 5 | `term_sc_report.png` | 4.2 -run 화면 키 |

화면은 도구의 시험용 데모(가짜 서버)로 실제 스크립트를 실행해 찍었습니다. 그림 4 는 아래쪽 로그 창을 잘라 냈습니다. 회사 hostname·IP 는 없습니다.

## 본문 구성

`setup_check.xhtml`:

- 0. setup_check: 도구 요약 (핵심 사실)
- 1. setup_check: 어떤 일을 하려면 어떤 명령을 실행하나? (명령 찾기)
- 2. setup_check: 처음 사용하기 전에 무엇을 준비하나?
- 3. 기본 판정은 어떻게 하나?
- 4. -run 은 어떤 순서로 진행하나?
- 5. 설정 파일(new_setup.conf)의 키는 무엇인가?
- 6. 결과 파일과 종료 코드는 무엇인가?
- 7. setup_check: 문제가 생기면?
- 8. setup_check: 자주 묻는 질문 (FAQ)
