# CHANGELOG

## [0.1.0] - 2026-12-23

### 추가
- `run.txt` 의 bash 체크 스크립트를 읽기만 해서 설정 파일·명령어·기준값·출력 문구를 찾아 보여 주는 TUI.
- `-list`(전체 요약), `-result <파일>`(OK/FAIL 표), `-version`.
- 고른 스크립트와 메모로 외부 AI 에 옮겨 적을 짧은 프롬프트 만들기. 선택·메모는 `.chkscan_state.json` 에 저장.
- 실행 래퍼 `chkscan.sh`(빈 변수 3개, 로케일 보정), `build.sh`, 정적 바이너리 `chkscan_os8`.
- 가상 데이터 `demo/`.
- CI(`.github/workflows/chkscan.yml`).
