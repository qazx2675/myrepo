# gosh 문서 안내

- **도구 이름**: gosh (csh 위에서 도는 셸 도우미: 회색 제안, 기록 검색, Tab 완성, 붙여넣기 안전장치)
- **기준**: `gosh` 브랜치 `3450b770` (v1.25.4)
- **2026-12-30 추가**: 14절의 마우스 설명만 v1.27.0 에 맞게 고쳤습니다(vim 마우스 끌기 = 터미널 복사). 그림은 그대로입니다.
- **원본**: `gosh` 브랜치의 `docs/confluence`. 그림은 `images/` 없이 본문과 같은 폴더에 두었습니다. **2026-12-24 부터 두 `.xhtml` 은 원본과 다릅니다.** 맨 위 경로 칸, 0절(도구 요약·명령 찾기), 16절(문제), 17절(FAQ)을 여기서 더했습니다. 원본을 `build.py` 로 다시 만들어 가져오면 이 부분이 없어지므로 다시 넣어야 합니다.

## 화면 나누기 페이지 (2027-01-02, v1.35.3)

- **권하는 페이지 제목**: gosh 화면 나누기 사용 안내 (gosh -split)
- **본문 파일**: [`gosh-split.xhtml`](./gosh-split.xhtml)
- **먼저 첨부할 파일**: `gosh-split-flow.png`, `gosh-split-01-four.png` ~ `gosh-split-08-user.png` (9장)
- **archify 원본**: [`gosh-split.archify.md`](./gosh-split.archify.md)
- **단독 HTML**: [`gosh-split_archify.html`](./gosh-split_archify.html) (브라우저로 열어 봄)
- **기준**: `gosh-split` 브랜치 v1.35.3. 화면은 시험 환경(VTE 0.76)에서 실제로 실행해 찍었습니다. 서버 이름과 폴더는 지어낸 예시입니다. 실제 ETX 에서 확인하지 않은 동작은 17절에 적었습니다.

원본을 고친 뒤 다시 만드는 방법입니다. 맨 위 경로 칸과 0절(도구 요약)은 변환 뒤에 더한 것이므로 다시 넣습니다.

```bash
node tools/archify2xhtml/archify2xhtml.mjs gosh_docs/gosh-split.archify.md ./out --name gosh-split --prefix gosh-split- --no-number --toc --no-png
node <archify 폴더>/bin/archify.mjs finalize explainer gosh_docs/gosh-split.archify.md gosh_docs/gosh-split_archify.html
```

`gosh-confluence.xhtml` 에는 명령 찾기 행과 19절만 더했습니다. 그림은 그대로입니다.

## 어느 것을 올리나

| 판 | 본문 | 먼저 첨부할 파일 | 언제 쓰나 |
|---|---|---|---|
| 이미지 판 | `gosh-confluence.xhtml` | 이 폴더의 PNG 37장 모두 (`gosh-01-*.png` ~ `gosh-37-*.png`) | 기본. 그림이 본문 제자리에 나옵니다. |
| 가이드 첨부 판 | `gosh-confluence-noimage.xhtml` | `gosh-guide.html` 1개 | 그림이 안 나올 때 |

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다. 이미 있는 페이지면 그대로 씁니다.
2. 위 표의 파일을 **먼저** 페이지에 첨부합니다. PNG 는 모두 선택해 한 번에 끌어다 놓습니다. **파일 이름을 바꾸지 마십시오.**
3. 편집 화면에서 소스 편집기(`<>`)를 열고 기존 내용을 모두 지웁니다.
4. `.xhtml` 파일 내용을 전부 붙여 넣고 **Apply** 후 저장합니다. 맨 위 **툴/스크립트 경로** 칸에 경로를 적습니다. 필요 없으면 그 표를 지웁니다.

### v1.16.0~v1.17.0 문서를 이미 올렸다면

그림은 그대로입니다. 본문만 새 `.xhtml` 로 바꿉니다. 가이드 첨부 판이면 `gosh-guide.html` 도 새 파일로 바꿉니다. 맨 위 경로 칸에 적어 둔 경로는 다시 적습니다.

### v1.15.0 문서를 이미 올렸다면

1. 새 그림 `gosh-37-tab-remote-quote.png` 한 장만 더 첨부합니다. 나머지 그림 이름과 내용은 그대로입니다. 가이드 첨부 판이면 `gosh-guide.html` 을 새 파일로 바꿉니다.
2. 본문을 새 `.xhtml` 로 바꿉니다. 맨 위 경로 칸에 적어 둔 경로는 다시 적습니다.

## 본문 구성

- 0. gosh 도구 요약 (핵심 사실), 키와 명령 찾기
- 1. gosh 시작하기와 설치
- 2. 상태줄, 회색 제안, 기록 검색
- 3. Tab 완성: 이름, 옵션, 하위 명령
- 4. Ctrl+R 은 예전 기록 전체에서
- 5. 여러 줄 붙여넣기 안전장치
- 6. 위험 명령 확인
- 7. F2 경로 및 도움말
- 8. 바로가기 lk (Esc+번호)
- 9. hl 강조
- 10. 다른 서버로 gosh 이어 가기
- 11. 경유 서버 (ssh -J) 와 F3 켜기/끄기
- 12. cmdpick: 결과에서 끌어서 명령 만들기
- 13. mn (toolhub) 경로 이동과 자주 검색됨
- 14. Vim: 치트시트와 F3~F6
- 15. 멈춘 서버: 최소 셸(ssh -min)과 접속 취소
- 16. gosh 에 문제가 생기면?
- 17. gosh 자주 묻는 질문 (FAQ)
- 18. 회사 도구 옵션 회색 안내
- 19. 화면 나누기 (gosh -split)
