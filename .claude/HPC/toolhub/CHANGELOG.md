# CHANGELOG

## v0.1.0 (2026-12-12)

첫 배포. 예전 bash 스크립트 `mn` 을 대체합니다.

### 추가
- **`mn`**: TUI. `툴 목록` 탭과 `추천작업` 탭(도구마다 탭 하나, 질문과 답변). 키보드만으로 모든 동작, 마우스는 선택 사항(클릭, 더블클릭, 휠, 버튼). `mn --no-mouse` 로 마우스 모드 없이 시작.
- **`mnc`**: 화면 없이 목록만 출력. `mnc <번호>` 이동, `mnc <키워드>` 검색, `mnc -r` / `-r <도구>` / `-r <도구> <번호>` 추천 작업 보기와 명령 복사, `mnc -h` 도움말. 출력은 예전 `mn` 과 같습니다(안내 줄만 `mnc <번호>`).
- `mn <인자>` 는 `mnc <인자>` 와 같습니다(예전 습관 `mn 3` 유지). 표준 출력이 터미널이 아니면 `mn` 도 목록을 출력합니다.
- **`recommend.conf`**: `dir.conf` 와 같은 폴더의 새 파일. `[도구]` 구역과 `Q`/`A`/`D` 줄. 샘플 `recommend.conf.sample`(gossh, pm_monitor 등).
- **`dir.conf`** 는 예전 `mn` 형식 그대로 읽습니다(변경 없음). 경로 번호는 예전 `mn` 과 같습니다.
- 속도 설계: 입력 묶음당 프레임 한 번, 바뀐 줄만 출력, 유휴 시 출력 0. 측정용 `MN_FRAME_MARK=1`.
- 터미널 복원: 정상 종료, 오류, 패닉, SIGINT/SIGTERM/SIGHUP 에서 마우스 모드·raw 모드·대체 화면을 끕니다.
- `mn.sh` 래퍼와 변수 `MN_CONF_FILE=""`(설정 경로 고정용).
- `install.sh`: 처음 설치할 때 예전 `mn` 파일을 `/usr/local/lib/toolhub/backup-orig/` 로 옮겨 두고, `--uninstall` 로 복원합니다. 시험용 변수 `INSTALL_LIB`, `INSTALL_BIN`, `INSTALL_PROFILED`, `INSTALL_CONF_DIR`.
- 셸 훅 `profile.d/mn.csh`, `profile.d/mn.sh`(`# toolhub-hook` 표시).
- `test/parity.sh`(예전 `mn` 과 비교), `test/install_test.sh`, 데모 `bash /tmp/test.sh [auto|big|clean]`.
- 빌드된 `toolhub_os8`(linux/amd64 정적 바이너리) 커밋. `vendor/` 없음(표준 라이브러리만 사용).

### 알려진 한계
- 실제 마우스·체감 속도는 회사 서버의 GNOME Terminal 에서 사람이 확인해야 합니다. 랩 점검은 논리와 시간만 증명합니다.
- 설치 전에 열어 둔 셸은 다시 로그인할 때까지 예전 별칭을 씁니다.
- 설정 파일 편집(예전 `mn add`, `mn edit`, `mn-restore`)은 없습니다. `dir.conf` 는 편집기로 고칩니다.
