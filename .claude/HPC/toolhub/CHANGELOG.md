# CHANGELOG

## v0.2.0 (2026-12-13)

### 추가
- **질문 검색**: 추천작업 화면 2번째 줄(도구 탭 위)에 검색창. `/` 또는 클릭으로 입력하고, "1000대 서버의 ldap 설정파일을 그룹별로 확인하려면?" 같은 일반 질문으로 맞는 작업을 찾습니다. AI 없이 낱말 점수(도구 이름·K·Q·A·D·O 무게)로 동작합니다. `mnc -q "질문"` 은 화면 없이 상위 5개를 출력합니다.
- **옵션 설명**: `O -옵션 설명` 줄. 명령에 나온 옵션이 상세 창과 `mnc -q` 에 `옵션 -x: 설명` 으로 보입니다. 다른 도구 작업이 gossh 를 쓰면 gossh 옵션 설명이 보입니다.
- **내장 추천 작업**: HPC·공통 도구 19개, 작업 60개(`recommend.default.conf`)를 바이너리에 내장(`go:embed`). `recommend.conf` 가 없어도 보이며, 있으면 그 위에 합칩니다(같은 Q 는 파일 쪽 A·D, 새 Q·도구는 추가).
- **검색창 한/영 전환**: F2(기본)로 영문 ↔ 한글. 두벌식 조합(쌍자음, 겹모음, 겹받침, 받침 넘김), Backspace 자모 단위, 숫자·기호·공백 그대로, 붙여넣은 한글 그대로. 상태에 `검색[한]:` / `검색[영]:`. 키는 `mn.sh` 의 `HANGUL_KEY` 또는 `MN_HANGUL_KEY`(f2~f9, ctrl-space, ctrl-영문자 단 c h i j m 제외)로 바꿉니다. 틀린 값이면 F2 와 한글 안내.
- `mnc -r` 은 이름에 공백이 있는 도구(`GPU 체크스크립트`)도 받습니다.

### 바뀜
- `recommend.conf.sample` 은 형식 안내(전부 주석)가 되었습니다. 설치는 여전히 `recommend.conf` 가 없을 때만 복사합니다.
- 화면: 추천작업 화면의 도구 탭이 한 줄 아래(3번째 줄)로 내려갔습니다.

### 알려진 한계
- 한글 입력은 toolhub 검색창 안에서만 됩니다(csh·vi, 명령줄 인자 변환 없음).
- 질문 검색은 낱말이 겹쳐야 찾습니다. 못 찾는 질문은 `recommend.conf` 의 `K` 줄에 낱말을 더하면 됩니다.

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
