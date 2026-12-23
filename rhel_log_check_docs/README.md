# 레드햇 log check 문서 안내

- **도구 이름**: 레드햇 log check (rhel-health-check 바이너리 + health_check.sh)
- **하는 일**: 여러 RHEL·Rocky 서버의 치명 장애 로그, 재부팅 전후 로그, OS 설치일, CPU·메모리 90% 이상 시점을 읽기 전용으로 점검합니다.
- **기준**: `rhel-log-health-check` 브랜치 `755f548e` (2026-12-17). 2026-12-23 에 다시 확인했고 이 판이 최신입니다.

## 어느 것을 올리나

| 판 | 본문 | 먼저 첨부할 파일 | 언제 쓰나 |
|---|---|---|---|
| 이미지 판 | `rhel_log_check.xhtml` | `images/` 안의 PNG 4장 모두 | 기본. 그림이 본문 제자리에 나옵니다. |
| 가이드 첨부 판 | `rhel_log_check_guide_attach.xhtml` | `rhel_log_check_guide.html` 1개 | 그림이 안 나올 때. 그림 자리마다 가이드의 절 제목과 그림 번호를 적었습니다. |

두 판은 그림 자리만 다르고 본문은 같습니다. 한 페이지에는 하나만 올립니다.

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다. 이미 있는 페이지면 그대로 씁니다.
2. 위 표의 파일을 페이지에 첨부합니다. `images` 폴더에서는 PNG 를 모두 선택해 한 번에 끌어다 놓습니다. **파일 이름을 바꾸지 마십시오.** 본문이 이름으로 그림을 찾습니다.
3. 편집 화면에서 소스 편집기(`<>`)를 열고 기존 내용을 모두 지웁니다.
4. `.xhtml` 파일 내용을 전부 붙여 넣고 **Apply** 후 저장합니다.
5. 이미지 판에서 그림이 안 나오면 `rhel_log_check_guide.html` 을 첨부하고, 본문을 `rhel_log_check_guide_attach.xhtml` 내용으로 바꿉니다.

- 소스 편집기(`<>`)가 있는 Confluence 를 기준으로 합니다. 버튼이 없으면 관리자에게 Source Editor 앱을 문의하십시오.
- 첨부한 HTML 은 내려받아 Chrome·Edge 로 엽니다. 그림까지 한 파일에 들어 있고 인터넷 연결은 필요 없습니다.
- 12월 19일 판을 이미 올렸다면 `term_rhel_ask.png`(새 그림), `term_rhel_summary.png`, `term_rhel_detail.png`(새로 찍음)를 다시 첨부합니다. `guide_rhel_flow.png` 는 그대로입니다.

## 그림 번호

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `term_rhel_ask.png` | 3. 실행하면 무엇을 묻나? |
| 그림 2 | `guide_rhel_flow.png` | 4. 점검은 어떤 순서로 진행되나? |
| 그림 3 | `term_rhel_summary.png` | 5. 리포트는 어떻게 읽나? |
| 그림 4 | `term_rhel_detail.png` | 5. 리포트는 어떻게 읽나? |

화면은 가짜 gossh 와 시험 로그로 실제 바이너리를 실행한 것입니다. 회사 hostname·IP 는 없습니다.

## 2026-12-23 에 바뀐 것 (도구는 그대로, 설명만 보완)

- 3절: 빠져 있던 0번 질문(호스트 목록 파일)과 질문 화면을 더했습니다.
- 5절: 화면 2장을 `health_check.sh` 로 다시 실행해 찍었습니다. 예전 화면은 제목의 명령과 리포트 저장 위치가 맞지 않았습니다.
- 0·8·9절: 바이너리를 직접 실행할 때의 저장 위치, 설치일 `확인 불가`, 넓은 글자(`；` `＜`)의 뜻을 더했습니다.

## 다른 파일

- `rhel_log_check.archify.md`: 원본. 두 `.xhtml` 과 `rhel_log_check_guide.html` 은 이 파일에서 만들었습니다.
- `rhel_log_check_archify.html`: 2026-12-19 에 archify 로 만든 예전 판입니다. 이번 보완이 들어 있지 않으므로 첨부하지 마십시오.
