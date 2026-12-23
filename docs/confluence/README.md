# gosh 사용 안내를 Confluence 에 올리기

이 폴더의 파일은 `python3 docs/confluence/build.py` 로 만들고 `python3 docs/confluence/check.py` 로 점검합니다 (gosh v1.16.0 기준, 절 14개, 그림 37장).

| 파일 | 쓰는 곳 |
|---|---|
| `gosh-confluence.xhtml` | **판 A (그림 넣기)**: 본문. 그림은 첨부 파일 이름(`gosh-01-…png`)으로 연결됨 |
| `images/gosh-NN-*.png` | 판 A 에서 페이지에 첨부할 그림 37장 (영문 이름, 번호로 겹치지 않음) |
| `gosh-confluence-noimage.xhtml` | **판 B (그림 안 될 때)**: 본문. 절마다 "첨부한 gosh-guide.html 의 「번호. 제목」 그림 n-m 참고" |
| `gosh-guide.html` | 판 B 에서 첨부할 안내 파일. 그림까지 한 파일(약 3MB)이라 폐쇄망에서도 열림. 절·그림 번호는 두 본문과 같음 |

## 판 A: 그림이 본문에 바로 보이게

Confluence 의 저장 형식(storage format)은 그림을 `<ac:image><ri:attachment ri:filename="이름"/></ac:image>` 로 넣고, **같은 이름의 파일이 그 페이지에 첨부돼 있어야** 보입니다. 순서가 중요합니다.

1. 새 페이지를 만들고 제목(예: `gosh 사용 안내`)만 넣어 **게시**합니다.
2. 페이지의 `…` → **첨부 파일** 에서 `images/` 폴더의 png 37장을 한 번에 끌어다 놓습니다. 이름은 바꾸지 않습니다.
3. 페이지 편집 → 툴바의 소스 편집기(`<>`) 를 열고, `gosh-confluence.xhtml` 내용을 전부 붙여 넣은 뒤 저장·게시합니다.
4. 그림이 모두 보이는지 확인합니다. 빠진 그림은 첨부 이름이 본문의 이름과 다른 경우입니다.

소스 편집기(Storage Format Source Editor)는 **Confluence Data Center** 앱입니다. Data Center 9.2.14 이상(9.2.x)·10.2.3 이상(10.2.x) 에는 함께 들어 있지만 기본은 꺼져 있어, 관리자가 켜고 권한을 줘야 툴바에 보입니다. 다른 Data Center 판은 관리자가 Marketplace 에서 설치합니다.

툴바에 `<>` 가 없으면 소스 편집기를 쓸 수 없는 것입니다. 관리자에게 켜 달라고 하거나, 아래 REST API 를 쓰거나, 판 B 를 씁니다.

## 판 B: 그림 대신 HTML 안내를 첨부

1. 새 페이지를 만들어 게시하고, `gosh-guide.html` 을 첨부합니다.
2. 소스 편집기가 있으면 `gosh-confluence-noimage.xhtml` 을 붙여 넣습니다. 본문 첫머리에 첨부 파일 링크가 걸리고, 절마다 "화면: 첨부한 gosh-guide.html 의 「11. 경유 서버 (ssh -J) 와 F3 켜기/끄기」 그림 11-1~11-3 참고" 처럼 나옵니다.
3. 소스 편집기가 없으면 `gosh-confluence-noimage.xhtml` 을 브라우저로 열어 본문을 복사해 편집기에 붙여 넣어도 됩니다(제목·목록·글은 살고, 안내 상자·목차 매크로는 빠질 수 있음).

Confluence 는 html 첨부를 페이지 안에서 바로 보여 주지 않는 경우가 많습니다. 읽는 사람은 첨부를 내려받아 브라우저로 엽니다.

## (선택) REST API 로 올리기 (Data Center)

소스 편집기가 없을 때 쓰는 방법입니다. 본인 Confluence 주소와 개인 액세스 토큰(PAT)을 직접 넣습니다.

- 그림 첨부는 `POST /rest/api/content/{페이지ID}/child/attachment` 에 `X-Atlassian-Token: nocheck` 헤더를 붙여 보냅니다.
- 본문은 `PUT /rest/api/content/{페이지ID}` 로 바꿉니다. `body.storage.representation` 은 `storage`, `version.number` 는 지금 판 + 1 입니다.

```bash
CONF=https://confluence.회사도메인    # 본인 Confluence 주소
PAGE=123456                           # 페이지 ID (페이지 정보에서 확인)
for f in images/gosh-*.png; do
  curl -sS -H "Authorization: Bearer $PAT" -H "X-Atlassian-Token: nocheck" \
       -F "file=@$f" "$CONF/rest/api/content/$PAGE/child/attachment" >/dev/null
done
```

## Confluence Cloud 이면

Cloud 편집기에는 저장 형식을 붙여 넣는 소스 편집기가 없습니다. Cloud 에서는 REST API(저장 형식 본문 + 첨부)로 올리거나 판 B 를 씁니다. 사내 Confluence 가 Cloud 인지 Data Center 인지에 따라 고르십시오.

## 다시 만들기

본문은 `build.py` 의 `SECTIONS` 한곳에서 세 파일을 만듭니다. 글이나 그림을 바꾸면 다시 실행하고 `check.py` 로 XML 문법, 그림 이름과 `images/` 파일 대조, 가이드 그림 번호, 토큰·사내 주소 같은 글자를 점검합니다. 새 화면은 `src/` 에, 예전 화면은 `docs/showcase/img/` 에 있습니다.

참고(공식 문서): [Confluence Storage Format](https://confluence.atlassian.com/doc/confluence-storage-format-790796544.html), [Storage Format Source Editor](https://confluence.atlassian.com/source/getting-started-with-storage-format-source-editor-277251157.html), [REST API 로 첨부 올리기](https://confluence.atlassian.com/confkb/using-the-confluence-rest-api-to-upload-an-attachment-to-one-or-more-pages-1014274390.html)
