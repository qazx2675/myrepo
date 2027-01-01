# rgrep 문서 안내

- **도구 이름**: rgrep (R그랩)
- **하는 일**: 색인 없이 여러 파일을 동시에 읽어 찾는 `grep`·`egrep` 대체 도구입니다.
- **기준**: rgrep 0.1.0, gosh 1.32.0. NFS 와 실제 사내 서버에서는 아직 시험하지 않았습니다.
- **권하는 페이지 제목**: rgrep 사용 안내 (grep 대신 쓰는 병렬 검색)

## 파일

| 파일 | 역할 |
|---|---|
| `rgrep.xhtml` | Confluence 소스 편집기에 붙여 넣을 본문 |
| `guide_rgrep_flow.png` | 본문 5절의 그림 (먼저 첨부) |
| `rgrep.archify.md` | 원본. 고칠 때는 이 파일을 고칩니다 |
| `rgrep_archify.html` | 브라우저로 여는 안내 페이지 |

## Confluence 에 올리는 순서

1. 페이지를 만들고 한 번 저장합니다.
2. `guide_rgrep_flow.png` 를 **먼저 첨부**합니다. 파일 이름을 바꾸지 마십시오.
3. 편집 화면에서 소스 편집기(`<>`)를 열고 `rgrep.xhtml` 내용을 모두 붙여 넣습니다.
4. **Apply** 후 저장합니다.

이미 올린 fastfind 페이지는 Confluence 에서 직접 지우거나 보관 처리해야 합니다.

## 다시 만들기

그림은 브라우저 없이 따로 그려 넣었습니다. 본문만 다시 만들 때:

```bash
node tools/archify2xhtml/archify2xhtml.mjs rgrep_docs/rgrep.archify.md rgrep_docs --name rgrep --no-png --toc --force
```
