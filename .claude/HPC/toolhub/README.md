# toolhub (명령 `mn`, `mnc`) — HPC 도구 모음 TUI

관리 서버에 있는 도구를 한 곳에 모아 보여 주고, 고른 도구의 폴더로 현재 셸을 이동시키는 도구입니다. 도구마다 추천 작업(질문과 명령)도 보여 줍니다. 예전 bash 스크립트 `mn` 을 **대체**합니다. 설치하면 `mn` 은 TUI(화면)이고, `mnc` 는 화면 없이 목록만 출력합니다.

Go 표준 라이브러리만 쓰는 바이너리(`toolhub_os8`) + bash 래퍼(`mn.sh`) 한 쌍입니다. 외부 모듈이 없으므로 `vendor/` 가 없습니다. 대상은 RHEL 8.10 관리 서버(csh/tcsh 로그인, GNOME Terminal, 폐쇄망)입니다.

> 구조: [ARCHITECTURE.md](ARCHITECTURE.md) · 변경 시 점검: [PR_CHECKLIST.md](PR_CHECKLIST.md) · 변경 이력: [CHANGELOG.md](CHANGELOG.md) · 시험 명령 모음: [사용법.txt](사용법.txt) · 계획: [계획서.md](계획서.md)

⚠️ **주의사항 (Disclaimer)**
본 도구는 100% 신뢰하기보다는 참고용(보조 도구)으로 사용하는 것을 권장합니다. 추천 작업의 명령은 예시입니다. toolhub 는 명령을 실행하지 않고 보여 주기만 하므로, 복사해 실행하기 전에 호스트 파일 이름과 옵션이 현재 작업에 맞는지 직접 확인하세요.

## 1. 빌드 및 설치 방법

### 1.1 폐쇄망(회사) 환경 — 빌드 불필요

회사 서버에는 Go 가 없습니다. 빌드된 `toolhub_os8`(linux/amd64 정적 바이너리)을 저장소에 함께 커밋해 두었습니다. 폴더를 통째로 옮기면 됩니다.

```bash
# 인터넷이 되는 환경에서 폴더를 압축 (저장소의 toolhub 브랜치 또는 .claude/HPC/toolhub)
tar czf toolhub.tar.gz toolhub
# 폐쇄망 서버에서
tar xzf toolhub.tar.gz
cd toolhub
chmod +x install.sh mn.sh toolhub_os8      # 실행 권한이 빠졌을 때만
sudo ./install.sh                          # root 로 실행
```

설치가 하는 일:

1. **처음 설치할 때만** 예전 `mn` 파일을 `/usr/local/lib/toolhub/backup-orig/` 로 **옮겨 둡니다**(삭제하지 않습니다).
2. `mn.sh`, `toolhub_os8` 을 `/usr/local/lib/toolhub/` 에 복사합니다.
3. 셸 훅 `mn.csh`, `mn.sh` 를 `/etc/profile.d/` 에 복사합니다(예전 훅과 파일 이름이 같으므로 대체됩니다).
4. `dir.conf` 는 만들지도 바꾸지도 않습니다. `recommend.conf` 는 **없을 때만** `recommend.conf.sample` 을 `/etc/dir/` 에 복사합니다.
5. 끝에 되돌리는 방법을 출력합니다.

이미 열려 있는 셸은 예전 별칭을 그대로 씁니다. **다시 로그인**하거나 아래를 실행하세요.

```csh
source /etc/profile.d/mn.csh      # csh/tcsh
```
```bash
source /etc/profile.d/mn.sh       # bash
```

### 1.2 되돌리기 (예전 `mn` 복원)

```bash
sudo ./install.sh --uninstall
```

- 설치한 파일(`mn.sh`, `toolhub_os8`, toolhub 훅)을 지웁니다. `# toolhub-hook` 표시가 없는 `/etc/profile.d/mn.*` 는 지우지 않습니다.
- `backup-orig/` 의 예전 파일을 제자리로 되돌립니다: `/usr/local/bin/mn`, `/usr/local/bin/mn-restore`, `/etc/profile.d/mn.csh`, `/etc/profile.d/mn.sh`. 제자리에 이미 파일이 있으면 덮어쓰지 않고 건너뜁니다.
- `dir.conf`, `recommend.conf` 는 그대로 둡니다.
- 열려 있는 셸은 로그아웃 후 다시 로그인하면 예전 `mn` 으로 돌아갑니다.

`backup-orig/` 의 모양입니다. 직접 꺼내 되돌려도 됩니다.

```
/usr/local/lib/toolhub/backup-orig/
├── bin/mn
├── bin/mn-restore
├── profile.d/mn.csh
└── profile.d/mn.sh
```

다시 설치하거나 업그레이드할 때는 `backup-orig/` 가 이미 있으므로 건드리지 않고 toolhub 파일만 교체합니다.

### 1.3 설치 없이 써 보기

```bash
bash mn.sh tui          # TUI
bash mn.sh list         # 목록 (mnc 와 같음)
```

설치하지 않으면 호출한 셸의 폴더를 바꿀 수 없습니다. `이동: <경로>` 를 출력하므로 직접 `cd` 하세요.

### 1.4 소스를 고쳐서 다시 빌드할 때 (Go 가 있는 호스트)

```bash
bash build.sh          # go vet + go test 후 toolhub_os8 빌드 (Go 1.26.5 확인, CGO_ENABLED=0)
```

- `go.mod` 는 `go 1.20` 기준입니다. 더 새로운 문법·표준 라이브러리 API 를 쓰지 마세요.
- **소스를 바꿨다면 `toolhub_os8` 을 재빌드해 함께 커밋**해야 합니다. `.gitignore` 로 바이너리를 제외하지 마세요. `vendor/` 는 넣지 않습니다.
- 랩 .58 에서 빌드하고 .60 에서 시험합니다.

## 2. 사용 방법

```bash
mn                 # TUI 시작
mnc                # 도구 목록만 출력 (화면 없음)
mnc 3              # 경로 항목 3 으로 이동
mnc gossh          # 이름·설명에서 검색 (경로 항목이 하나만 맞으면 바로 이동)
mnc -r             # 추천 작업이 있는 도구 목록
mnc -r gossh       # gossh 의 추천 작업 전체
mnc -r gossh 1     # gossh 추천 작업 1 번의 명령만 (복사용)
```

`mn 3`, `mn gossh` 처럼 `mn` 에 인자를 주면 `mnc` 와 똑같이 동작합니다(예전 습관 유지). 표준 출력이 터미널이 아니면(파이프 등) `mn` 도 목록을 출력합니다.

이동은 예전 `mn` 과 같은 방식입니다. 프로그램이 `$HOME/.mn_cd` 에 `cd "<경로>"` 한 줄을 쓰고, 별칭(csh) 또는 함수(bash)가 실행 직후 그 파일을 `source` 합니다. 그래서 현재 셸이 옮겨집니다.

### 2.1 키·마우스 요약 (TUI)

화면은 탭 두 개입니다: `툴 목록`(첫 화면)과 `추천작업`(도구마다 탭 하나, 질문과 답변). **키보드만으로 모든 동작**을 할 수 있고, 마우스는 선택 사항입니다.

| 키 | 동작 |
|---|---|
| ↑/↓, `j`/`k` | 이전/다음 행 선택 |
| PgUp/PgDn, Home/End, `g`/`G` | 한 페이지 스크롤, 첫/마지막 행 |
| 숫자, 그다음 Enter | 툴 목록: 그 경로 번호로 이동. 추천작업: 그 Q 번호 선택 후 실행. Backspace 한 자리 지움, Esc 전부 지움 |
| Enter | 선택한 행의 동작 실행 |
| Tab | 메인 탭 전환 (툴 목록 ↔ 추천작업) |
| ←/→ | 추천작업에서 도구 탭 전환 |
| `r` | 선택한 도구의 추천 작업 열기 |
| `/` | 검색(입력하는 대로 필터). Enter 는 필터 유지, Esc 는 필터 지움 |
| `?` | 도움말 |
| `q`, Esc | 한 단계 뒤로. 첫 화면에서는 종료 |
| Ctrl+C | 즉시 종료 (터미널은 복원됨) |

| 마우스 | 동작 |
|---|---|
| 탭 이름 클릭 | 그 탭 열기 |
| 행 클릭 | 선택. 선택된 행을 다시 클릭하거나 400 ms 안에 두 번 클릭하면 행 동작 실행 |
| 휠 | 한 번에 3행 스크롤 |
| `[ 이동 ]`, `[ 추천 ]` 클릭 | 그 버튼 실행 |

행 동작:

- 경로 항목: 이동 줄을 기록하고 종료합니다. `이동: <경로>` 를 출력합니다.
- 추천 작업이 있는 일반 항목: 추천 탭을 엽니다. 없으면 설명만 보여 줍니다.
- 추천 작업: 종료하면서 명령(과 설명)을 터미널에 출력합니다. 마우스로 복사해 쓰세요.
- `(★추천 N)` 은 연결된 추천 작업의 개수입니다.

### 2.2 설정 파일

| 파일 | 위치 | 설명 |
|---|---|---|
| `dir.conf` | `/etc/dir/dir.conf` | 도구 목록. **예전 `mn` 형식 그대로**. toolhub 는 읽기만 하고 바꾸지 않습니다. 편집기로 직접 고칩니다. |
| `recommend.conf` | `dir.conf` 와 같은 폴더 | 도구별 추천 작업. toolhub 에서 새로 생긴 파일입니다. |

#### dir.conf (예전 `mn` 형식)

```
# 주석
[HPC]
/appl/tools/pm_monitor | OS 설치 모니터링
~/work/config_check    | os 체크 스크립트
   (앞에 공백이 있는 줄은 앞 항목의 설명 줄)

[툴사용법/공통]
gossh | gossh -w a "uptime"
```

- 빈 줄과 `#` 줄은 무시합니다. 줄 끝 CR 은 지웁니다.
- `[섹션]`, `[섹션/하위]` 로 구역을 나눕니다. 첫 구역 앞의 항목은 `기타` 구역입니다.
- 항목은 `이름 | 설명` 이며 첫 번째 `|` 에서 나눕니다.
- `/` 또는 `~` 로 시작하는 이름은 **경로 항목**(이동 가능)입니다. `~` 는 `$HOME` 입니다.
- 경로 항목은 파일 순서대로 모든 구역에 걸쳐 1, 2, 3, … 번호를 받습니다. 이 번호는 예전 `mn` 과 같습니다.
- 그 밖의 항목은 일반 항목(도구 이름, 명령, 메모)입니다.

#### recommend.conf (신규)

```
# 주석
[gossh]
Q 여러 서버에서 같은 명령을 동시에 실행하려면?
A gossh -w hosts.txt "uptime"
D -w 는 호스트 목록 파일이다.

Q 여러 서버로 파일을 복사하려면?
A gossh -w hosts.txt -c /tmp/x.sh /tmp/
```

- `[이름]` 은 도구 구역을 시작합니다.
- `Q 글` 은 추천 작업(질문) 하나를 시작합니다.
- `A 글` 은 그 작업의 명령 한 줄입니다. `A` 줄이 여러 개이면 여러 줄 명령입니다.
- `D 글` 은 설명 한 줄입니다.
- 빈 줄, `#` 줄은 무시합니다. 그 밖의 줄은 건너뛰고 상태 줄에 줄 번호와 함께 경고합니다.
- `[이름]` 이 `dir.conf` 의 일반 항목 이름과 같거나, 경로 항목의 마지막 폴더 이름과 같으면 연결됩니다(영문은 대소문자 무시). 연결되지 않은 구역도 탭이 생기며 이름 뒤에 `(목록에 없음)` 이 붙습니다.
- 파일이 없으면 추천작업 탭에 "recommend.conf 없음"과 찾은 경로를 보여 줍니다.

## 3. 옵션별 상세 설명

### 3.1 명령

| 명령 | 동작 |
|---|---|
| `mnc`, `mnc -l`, `mnc ls` | 전체 도구 목록 출력. TUI 를 시작하지 않음 |
| `mnc <번호>` | 경로 항목 `<번호>` 로 이동 |
| `mnc <키워드...>` | 이름·설명 검색(영문 대소문자 무시, 부분 일치). 경로 일치가 정확히 하나이고 일반 일치가 없으면 바로 이동, 아니면 일치 목록과 `번호로 이동: mnc <번호>` 안내 |
| `mnc -r` | 추천 작업이 있는 도구를 번호와 함께 출력 (`[1] gossh (6개)`) |
| `mnc -r <도구>` | 그 도구의 Q/A/D 전체를 번호와 함께 출력 (`A` 는 `$ `, `D` 는 `# ` 가 앞에 붙음) |
| `mnc -r <도구> <번호>` | 그 작업의 `A` 줄(명령)만 출력 — 복사용 |
| `mnc -h`, `--help`, `help` | 도움말과 설정 파일 경로 |
| `mn` | TUI 시작 (터미널이 아니면 목록) |
| `mn <인자...>` | `mnc <인자...>` 와 같음 |
| `mn --no-mouse` | 마우스 모드 없이 TUI 시작 |

종료 코드: 0 정상(TUI 의 q·Ctrl+C 포함), 1 인자 오류·일치 없음·안전하지 않은 경로(경로를 출력하고 "직접 cd 하세요" 안내), 2 설정 파일 오류·`mn.sh` 가 바이너리를 못 찾음·잘못된 모드, 128+n TUI 가 시그널 n 으로 끝남(SIGINT 130, SIGTERM 143, SIGHUP 129). `-r` 에서 `recommend.conf` 가 없으면 1 입니다(목록·TUI 는 추천 없이 동작).

색은 터미널에 출력할 때만 켜지며 `NO_COLOR` 가 비어 있지 않으면 꺼집니다(예전 `mn` 과 같은 규칙).

### 3.2 설정 경로

`mn.sh` 맨 위의 변수 하나로 `dir.conf` 경로를 고정할 수 있습니다.

```bash
MN_CONF_FILE=""       # 비어 있으면 ${MN_CONF:-/etc/dir/dir.conf} 를 쓴다. 고정하려면 경로를 적는다.
```

우선순위: `MN_CONF_FILE` → 환경 변수 `MN_CONF` → `/etc/dir/dir.conf`. `recommend.conf` 는 항상 `dir.conf` 와 같은 폴더에서 찾습니다. 설치한 `/usr/local/lib/toolhub/mn.sh` 를 직접 고치면 다음 `install.sh` 때 덮어써지므로, 고정이 필요하면 소스의 `mn.sh` 를 고쳐서 다시 설치하세요.

### 3.3 설치 스크립트 시험용 환경 변수

`install.sh` 는 아래 변수를 하나라도 지정하면 root 확인을 건너뛰고 지정한 폴더에만 설치합니다(시스템 파일을 건드리지 않고 시험할 때 사용).

| 변수 | 기본값 | 설명 |
|---|---|---|
| `INSTALL_LIB` | `/usr/local/lib/toolhub` | `mn.sh`, `toolhub_os8`, `backup-orig/` |
| `INSTALL_BIN` | `/usr/local/bin` | 예전 `mn`, `mn-restore` 가 있던 곳 |
| `INSTALL_PROFILED` | `/etc/profile.d` | 셸 훅 |
| `INSTALL_CONF_DIR` | `/etc/dir` | `dir.conf`, `recommend.conf` |

### 3.4 데모 (랩 .60)

설치된 `mn` 을 건드리지 않고 `/tmp` 안에서만 체험합니다.

```bash
bash /tmp/test.sh          # 데모 도구 폴더·설정을 만들고 tcsh 를 시작. mn 또는 mnc 를 입력해 보고, 마치면 exit
bash /tmp/test.sh auto     # 자동 점검 + 속도 시험. 항목마다 PASS/FAIL 과 측정값 출력
bash /tmp/test.sh big      # 큰 데이터(항목 1000개, 도구 50개)로 데모 셸 시작 — 속도 체감용
bash /tmp/test.sh clean    # /tmp/toolhub_demo 삭제
```

데모를 되돌리려면 `bash /tmp/test.sh clean; rm -f /tmp/test.sh`.

### 3.5 문제 해결

| 증상 | 조치 |
|---|---|
| 프로그램이 죽은 뒤 터미널이 이상함(마우스를 움직이면 글자가 찍힘, 입력이 안 보임) | `reset` 을 입력하고 Enter. 정상 종료·Ctrl+C·시그널에서는 스스로 복원합니다 |
| tmux/screen 에서 마우스가 안 됨 | tmux: `set -g mouse on`. 키보드는 항상 동작합니다. 또는 `mn --no-mouse` |
| 마우스 모드에서 글자를 복사하고 싶음 | GNOME Terminal 에서 **Shift+드래그** 로 선택. 또는 `mn --no-mouse` |
| 설치했는데 예전 `mn` 이 실행됨 | 열려 있는 셸이 예전 별칭을 쓰는 것입니다. 다시 로그인하거나 `source /etc/profile.d/mn.csh` (bash 는 `mn.sh`) |
| `mn` 을 입력해도 폴더가 안 바뀜 | 훅이 로드되지 않았습니다(위와 같이 처리). `bash mn.sh` 로 직접 부르면 폴더를 바꿀 수 없습니다 |
| `오류: 설정 파일을 읽을 수 없습니다` (종료 코드 2) | `/etc/dir/dir.conf` 가 없거나 읽을 수 없음. `MN_CONF=/경로/dir.conf mnc` 로 확인 |
| `오류: toolhub_os8 실행 파일을 찾을 수 없습니다` | `mn.sh` 와 같은 폴더에 `toolhub_os8` 이 없음. `install.sh` 로 다시 설치 |
| 추천작업 탭에 "recommend.conf 없음" | `dir.conf` 와 같은 폴더에 `recommend.conf` 를 둡니다(샘플: `recommend.conf.sample`) |
| `오류: 경로에 사용할 수 없는 문자` | 경로에 `"` `` ` `` `$` `\` 줄바꿈이 있어 이동하지 않음. 표시된 경로로 직접 `cd` |

## 4. 문서별 설명

| 파일 | 설명 |
|---|---|
| `README.md` | 이 문서 |
| `ARCHITECTURE.md` | 구성 요소, 파일별 역할, 화면 갱신·속도 설계, 터미널 복원, 설계 결정 |
| `PR_CHECKLIST.md` | 코드를 바꾼 뒤 커밋·푸시 전에 확인할 목록 |
| `CHANGELOG.md` | 버전별 변경 이력 |
| `사용법.txt` | 대상 서버에 코드 가져오기부터 설치·사용·복원까지의 명령 모음 |
| `계획서.md`, `계획서.en.md` | 승인된 계획서(한글, 작업용 영문) |
| `mn.sh` | bash 래퍼. 설정 경로 결정, `~/.mn_cd` 비우기, 바이너리 실행 |
| `toolhub_os8` | 빌드된 정적 바이너리(커밋됨) |
| `install.sh` | 설치(예전 `mn` 백업 포함)와 `--uninstall`(복원 포함) |
| `build.sh` | 빌드 호스트에서 `toolhub_os8` 빌드 |
| `profile.d/mn.csh`, `profile.d/mn.sh` | `mn`, `mnc` 별칭/함수. 실행 직후 `~/.mn_cd` 를 source |
| `recommend.conf.sample` | 추천 작업 샘플 |
| `go.mod`, `*.go`, `*_test.go`, `testdata/` | Go 소스와 단위 시험 (파일별 역할은 ARCHITECTURE.md) |
| `test/parity.sh` | 예전 `mn` 과 출력 비교 |
| `test/install_test.sh` | 설치·제거 시험(임시 폴더에서만 동작) |
| `test/perf_check.py`, `test/gen_big.sh`, `demo/test.sh` | 속도 시험, 큰 시험 데이터, 데모 |
| `test/integ_check.py`, `test/pty_smoke.py` | 통합 점검, TUI PTY 빠른 점검 |
| `demo/make_bundle.sh` | 데모 묶음 만들기(.58) — 배포: `scp toolhub_demo.tar.gz root@192.168.0.60:/root/ && ssh root@192.168.0.60 'tar -C / -xf /root/toolhub_demo.tar.gz'` |

## 5. 전역 명령어로 사용하기

`sudo ./install.sh` 가 곧 전역 설치입니다. 설치 뒤 모든 사용자가 로그인할 때 `/etc/profile.d/mn.csh`(csh/tcsh) 또는 `mn.sh`(bash)가 `mn`, `mnc` 를 정의합니다.

| 설치되는 곳 | 내용 |
|---|---|
| `/usr/local/lib/toolhub/mn.sh`, `toolhub_os8` | 래퍼와 바이너리 |
| `/usr/local/lib/toolhub/backup-orig/` | 예전 `mn` 파일 보관 |
| `/etc/profile.d/mn.csh`, `/etc/profile.d/mn.sh` | `mn`, `mnc` 정의 |
| `/etc/dir/recommend.conf` | 없을 때만 샘플 복사 |

되돌리기는 1.2 를 보세요(`sudo ./install.sh --uninstall`).
