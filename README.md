# 업무량 자동완성 (배포용)

인시던트 목록 CSV와 `날짜 인시던트번호` 목록으로 업무량 엑셀의 새 행을 만들어 줍니다. 폐쇄망용이며 외부로 통신하지 않습니다.

| 파일 | 용도 |
|---|---|
| `worklog-autofill.exe` | 엑셀을 만드는 프로그램 v0.2.0. 설치 없이 실행합니다. 엑셀이 필요합니다. |
| `사용법.md` | 처음 설정과 사용 순서 |
| `extension/` | (선택) 크롬 확장 "인시던트 이어보기" v1.4.0. 이 프로그램에는 필요 없습니다. |
| `incident-scroll-viewer-extension.zip` | 위 `extension/` 폴더를 압축한 파일(반입용) |

## 설치

1. 이 브랜치를 ZIP 으로 받아 쓰기 권한이 있는 폴더에 풉니다.
2. 이전 버전을 쓰고 있었다면 프로그램을 끄고 `worklog-autofill.exe` 만 바꿉니다. 기준표와 학습 내용(`worklog-data.json`)은 그대로 이어집니다.
3. `사용법.md` 를 따라 합니다.

## 되돌리기

이전 버전 v0.1.1 은 커밋 `0fab36d3` 에 있습니다. 그 커밋의 `worklog-autofill.exe` 로 바꾸면 됩니다. 저장된 내용을 모두 지우려면 같은 폴더의 `worklog-data.json` 과 `worklog-draft.json` 을 지웁니다.

## 주의

실제 인시던트 CSV, DRM 이 걸린 파일, 실제 기준표, 회사 프록시 환경에서는 시험하지 못했습니다. 결과는 초안이므로 확인한 뒤 쓰세요. 사용으로 생긴 문제는 사용자 책임입니다.

소스: `worklog-autofill`, `incident-scroll-viewer` 브랜치
