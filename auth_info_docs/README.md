# auth_info 문서 안내

- **도구 이름**: auth_info (BMC 계정 생성·확인 도구, 결과 화면 `auth_info`)
- **하는 일**: 여러 서버의 BMC 에 공용 계정 user1·user2 를 만들고 확인합니다. 안 된 서버만 다시 실행합니다.
- **기준**: `auth_info-dist` 브랜치 `ad6fa22` (2026-12-24). 화면 6장은 모의 BMC 에서 실제로 실행한 결과입니다(이름·IP·계정은 시험값). 실제 iLO·iDRAC·XCC 와 실제 RHEL6 서버에서는 아직 확인하지 않았습니다.
- **권하는 페이지 제목**: auth_info 사용 안내 (BMC 계정 생성·확인)

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다.
2. 이 폴더의 PNG 7장을 모두 선택해 **먼저 첨부**합니다. **파일 이름을 바꾸지 마십시오.** 본문이 이름으로 그림을 찾습니다.
3. 편집 화면에서 소스 편집기(`<>`)를 열고 `auth_info.xhtml` 내용을 모두 붙여 넣습니다.
4. **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

그림이 안 나오면 `auth_info_archify.html` 을 내려받아 Chrome·Edge 로 엽니다. 그림까지 한 파일에 들어 있고 인터넷 연결은 필요 없습니다.

## 그림 번호

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `guide_use_flow.png` | 2. 전체 순서는 어떻게 되나? |
| 그림 2 | `term_ai_create.png` | 5. 계정은 어떻게 만드나? |
| 그림 3 | `term_ai_warn.png` | 5. 계정은 어떻게 만드나? |
| 그림 4 | `term_ai_main.png` | 6. auth_info 화면은 어떻게 보나? |
| 그림 5 | `term_ai_rerun.png` | 7. 안 된 서버만 다시 실행하려면? |
| 그림 6 | `term_ai_done.png` | 7. 안 된 서버만 다시 실행하려면? |
| 그림 7 | `term_ai_menu.png` | 8. 관리자 ID·비밀번호를 고치려면? |

## 다른 파일

- `auth_info.archify.md`: 원본. `auth_info.xhtml` 과 `auth_info_archify.html` 은 이 파일에서 만들었습니다.
- `auth_info_archify.html`: archify 로 만든 단독 안내 페이지.
