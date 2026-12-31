# 업무정리툴 문서 안내

- **도구 이름**: 업무정리툴 (`업무정리툴.exe`, 예전 이름 업무량 도움툴·worklog-autofill)
- **하는 일**: 인시던트 목록과 기준표로 업무량 엑셀의 새 행을 만듭니다.
- **기준**: v0.27.0 (소스: `worklog-autofill` 브랜치, 배포: `worklog-autofill-dist` 브랜치)
- **본문 파일**: [`worklog.xhtml`](./worklog.xhtml) (사용 가이드·기능 설명)
- **archify 원본**: [`worklog.archify.md`](./worklog.archify.md)
- **단독 HTML**: [`worklog_archify.html`](./worklog_archify.html) (브라우저로 열어 봄) (사용 가이드·기능 설명)
- **archify 원본**: [`worklog.archify.md`](./worklog.archify.md)
- **단독 HTML**: [`worklog_archify.html`](./worklog_archify.html) (브라우저로 열어 봄) (사용 가이드·기능 설명)
- **archify 원본**: [`worklog.archify.md`](./worklog.archify.md)
- **단독 HTML**: [`worklog_archify.html`](./worklog_archify.html) (브라우저로 열어 봄)
- **권하는 페이지 제목**: 업무정리툴 사용 안내 (업무량 엑셀 작성)

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다. 이미 있는 페이지면 그대로 씁니다.
2. 이 폴더의 PNG 10장을 모두 선택해 **먼저 첨부**합니다. **파일 이름을 바꾸지 마십시오.** 본문이 이름으로 그림을 찾습니다.
3. 편집 화면에서 소스 편집기(`<>`)를 열고 기존 내용을 모두 지웁니다.
4. `worklog.xhtml` 내용을 전부 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

## 그림 번호

| 번호 | 파일 | 있는 절 |
|---|---|---|
| 그림 1 | `worklog_flow.png` | 1. 처음에는 어떤 순서로 쓰나요? (빠른 시작) |
| 그림 2 | `worklog_input.png` | 2. 파일은 어디에 넣나요? (1·2번 화면) |
| 그림 3 | `worklog_table.png` | 3. 표의 각 부분은 무엇을 하나요? (3 확인하고 수정) |
| 그림 4 | `worklog_list.png` | 4. 항목이 틀리면 어떻게 바꾸나요? (목록과 자동 기능) |
| 그림 5 | `worklog_detail.png` | 4. 항목이 틀리면 어떻게 바꾸나요? (목록과 자동 기능) |
| 그림 6 | `worklog_review.png` | 5. 엑셀을 만들기 전에 무엇을 보나요? (최종 점검) |
| 그림 7 | `worklog_guide.png` | 6. 이미 만든 업무량 줄은 어떻게 넣나요? (붙여넣기) |
| 그림 8 | `worklog_set_score.png` | 7. 설정에서는 무엇을 정하나요? |
| 그림 9 | `worklog_set_auto.png` | 7. 설정에서는 무엇을 정하나요? |
| 그림 10 | `worklog_set_host.png` | 7. 설정에서는 무엇을 정하나요? |

화면 그림은 시험용 예시 값으로 실제 화면을 시험 환경(Linux 헤드리스 Chromium)에서 찍고, 설명 위치에 빨간 상자와 번호를 더했습니다. 그림 1 은 흐름을 그린 것입니다.

## 단독 HTML 다시 만들기

```bash
# archify: https://github.com/tt-a1i/archify (3.5.0, 4e9bcf3) 의 archify 폴더
node <archify 폴더>/bin/archify.mjs finalize explainer worklog.archify.md worklog_archify.html
```

`worklog.xhtml` 은 맨 위 경로 칸과 번호표가 있어 변환 스크립트 결과가 아니라 직접 만든 파일입니다. 내용을 고치면 두 파일을 함께 고칩니다.

## 올리기 전에 볼 것

11절에 실제 Windows 에서 확인하지 않은 동작을 적었습니다. 확인한 항목은 11절에서 지우십시오.
