# pm_monitor 문서 안내

- **도구 이름**: pm_monitor (프로그램 install_mn, 버전 v0.5.0)
- **하는 일**: PM(물리 서버) 의 OS 설치 진행, yum update 후 커널 변경, 서버 설정을 1분마다 감시해 화면(TUI)으로 보여 줍니다.
- **실행**: bash install_mn.sh <호스트파일> [oklist.txt] (root 로 실행)
- **본문 파일**: [`pm_monitor.xhtml`](./pm_monitor.xhtml)
- **작성 방식**: ASD-STE100 규칙(짧은 문장, 한 단계에 한 동작, 도구 이름 반복)의 질문-답변 형식. Confluence Intelligence 가 각 절만 읽어도 답할 수 있도록 작성했습니다.

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다. 이미 있는 페이지면 그대로 씁니다.
2. 이 폴더의 PNG 6장을 **먼저** 페이지에 첨부합니다. 모두 선택해 한 번에 끌어다 놓습니다. **파일 이름을 바꾸지 마십시오.** 본문이 이름으로 그림을 찾습니다.
3. 편집 화면에서 소스 편집기(`<>`)를 열고 기존 내용을 모두 지웁니다.
4. `pm_monitor.xhtml` 내용을 전부 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

## 그림 번호

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `guide_pm_monitor_flow.png` | 3. OS 설치 상태는 어떻게 판정하나? |
| 그림 2 | `term_pm_main.png` | 4. 화면 키는 무엇인가? |
| 그림 3 | `term_pm_c.png` | 4. 화면 키는 무엇인가? |
| 그림 4 | `term_pm_r.png` | 4. 화면 키는 무엇인가? |
| 그림 5 | `term_pm_l_diff.png` | 6.2 기준표 oklist.txt 형식 |
| 그림 6 | `term_pm_y.png` | 7. yum update 모드는 어떻게 쓰나? (v0.4.0) |

흐름도는 master 의 `HPC/pm_monitor/workflow.svg` 를 PNG 로 바꾼 것입니다. 화면은 도구의 데모(가짜 서버 33대)로 실제 프로그램을 실행해 찍었습니다. 회사 hostname·IP 는 없습니다.

## 본문 구성

`pm_monitor.xhtml`:

- 0. pm_monitor: 도구 요약 (핵심 사실)
- 1. pm_monitor: 어떤 일을 하려면 어떤 명령이나 키를 쓰나? (명령 찾기)
- 2. pm_monitor: 처음 사용하기 전에 무엇을 준비하나?
- 3. OS 설치 상태는 어떻게 판정하나?
- 4. 화면 키는 무엇인가?
- 5. 백그라운드 수집은 어떻게 동작하나?
- 6. 서버 설정 조사(l), 기준표(oklist), res 파일은 어떻게 쓰나? (v0.5.0)
- 7. yum update 모드는 어떻게 쓰나? (v0.4.0)
- 8. 설정 파일(pm_monitor.conf)의 키는 무엇인가?
- 9. pm_monitor: 문제가 생기면?
- 10. pm_monitor: 자주 묻는 질문 (FAQ)
