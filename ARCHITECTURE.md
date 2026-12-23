# ARCHITECTURE

| 파일·폴더 | 역할 |
|---|---|
| `chkscan.sh` | 래퍼. 빈 변수 3개(RUN_SH·RUN_TXT·SCRIPT_DIR) 검사, 로케일 보정, `chkscan_os8` 실행 |
| `main.go` | 옵션 처리, 경로 검사(종료 코드 2), `-list`·`-result`·TUI 선택 |
| `list.go` | `run.txt` 읽기, 경로 풀기, 텍스트 디코딩(UTF-8·EUC-KR, CRLF), `run.sh` 의 export 값 |
| `analyze.go` | bash 소스 → 구문 트리 → 파일·명령·기준값·출력 문구(`Analysis`). 못 정하는 값은 `?` |
| `report.go` | 요약 줄, 프롬프트 글, 결과 파일 연결, 결과 표 |
| `state.go` | 선택·메모를 `.chkscan_state.json` 에 저장·불러오기(임시 파일 → 이름 변경) |
| `tui.go` | tcell 화면과 키 처리 |
| `*_test.go` | 단위 시험 |
| `demo/` | 가상 `run.sh`·`run.txt`·`scripts/`·`result.txt` |
| `build.sh` | `CGO_ENABLED=0 -trimpath` 정적 빌드 → `chkscan_os8` |
| `chkscan_os8` | 커밋된 바이너리(linux/amd64) |
| `.gitattributes` | `* text eol=lf`, 바이너리는 `binary` |

흐름: `run.txt` → `list.go` → `analyze.go` → `report.go` → `tui.go`/`main.go`. 어느 단계도 체크 스크립트를 실행하지 않는다.

CI 는 저장소 루트의 `.github/workflows/chkscan.yml`(이 폴더가 바뀔 때만 실행).
