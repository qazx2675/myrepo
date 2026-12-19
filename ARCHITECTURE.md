# ARCHITECTURE

cmdpick 의 구조입니다. 무엇을 바꾸려면 어느 파일을 보면 되는지 찾는 용도입니다.

## 1. 구성 요소와 흐름

```
사용자 (csh/tcsh/bash)
  │  cmdpick [서버] ['명령']
  ▼
/usr/local/bin/cmdpick  (링크)  →  cmdpick.sh (bash 래퍼)
  │  readlink 로 실제 위치 확인, HISTORY_FILE 결정·export, exec
  ▼
cmdpick_os8 (Go 바이너리, /dev/tty 에 화면을 그림)
  │
  ├─ capture      명령 실행 (이 서버: bash -c, 한 서버: ssh) → 파이프로 읽기 → 화면용으로 정리
  ├─ select/doc   화면 칸 ↔ 바이트 위치, 드래그·키보드 선택 → 선택한 글자
  ├─ suggest      선택 → 필터 후보 → 원본 바이트로 실제 실행해 검증 → 후보 최대 6개
  ├─ template/loop  템플릿 + 칸 + 조건 → for 반복문 글
  ├─ runner       미리보기, 위험 확인, bash -n, 실행·취소, gossh 에 터미널 넘기기
  └─ history      공용 기록 파일 읽기·추가 (flock + O_APPEND 한 번)
  ▼
끝날 때 고른 명령을 표준 출력에 글자로 출력
```

- **화면은 `/dev/tty` 에만 씁니다.** 표준 출력에는 끝날 때 고른 명령만 나가므로 `$(cmdpick ...)` 로 받을 수 있습니다.
- 명령은 **터미널 없이 파이프로** 실행합니다. 캡처한 출력이 실제 파이프라인(`명령 | awk ...`)에 들어가는 입력과 같습니다.
- 후보 필터는 화면용으로 정리한 글이 아니라 **캡처한 원본 바이트**로 실행해서 검증합니다.

## 2. 파일별 역할

### 2.1 Go 소스 (모두 `package main`, 표준 라이브러리만)

| 파일 | 역할 |
|---|---|
| `main.go` | 명령줄(인자 0~2개, `-h`), `/dev/tty` 열기, 끝에 고른 명령 출력 |
| `types.go` | 부분들이 함께 쓰는 자료형 (Capture, Selection, Candidate, LoopSpec, Entry 등) |
| `quote.go`, `quote_tcsh.go` | **셸 따옴표를 붙이는 유일한 곳.** bash 와 tcsh 가 같게 읽는 따옴표(`!` 처리), `{}` 가 따옴표 안에 있는지 판단 |
| `capture.go` | 명령 실행(60초·5MB 제한), `ssh` 인자(`sshArgs`), 색 코드·제어 문자 제거 |
| `doc.go`, `width.go` | 화면 칸 ↔ 바이트 위치(탭, 한글 2칸), 글자 너비 |
| `select.go` | 드래그/키보드 선택 만들기, 선택한 글자 얻기 |
| `suggest.go` | 후보 규칙(필드, 구분자, 값으로 줄 찾기, 위치), 후보 검증 |
| `template.go` | 템플릿과 조건을 **데이터**로 정의 (새 템플릿은 여기와 `loop.go` 의 `buildParts`) |
| `loop.go` | 템플릿 → 반복문 글, `templateFromFilter`(L 키), gossh 명령 |
| `hostfile.go` | 호스트 목록 해석(`node[001-100]`, 쉼표, `#`), 직접 적은 이름의 임시 호스트 파일 |
| `danger.go` | 위험한 명령 판정 (gossh `danger.go` 규칙의 복사 + 셸 낱말 처리) |
| `runner.go` | 미리보기·위험 확인, `bash -n` 검사, 실행·취소(프로세스 그룹), gossh 에 터미널 넘기기 |
| `history.go`, `histlock_*.go` | 기록 파일 형식(탭, `\t` `\n` `\\` 이스케이프), 읽기, 잠금과 추가, 비밀번호 의심 검사 |
| `screen.go`, `tty_linux.go`, `tty_other.go` | 터미널 열기·복원, raw 모드, 마우스 모드(`?1002h` 끌기 포함), 줄 단위 갱신 |
| `input.go`, `mouse.go`, `hotkey.go` | 키·마우스·붙여넣기 이벤트, 한/영 전환 키 |
| `textfield.go`, `hangul.go`, `editor.go` | 한 줄 입력칸, 두벌식 한글 조합(toolhub 에서 복사), 반복문 직접 편집용 여러 줄 편집기 |
| `app.go` | 상태, 이벤트 루프, 포커스, 공통 키 |
| `app_cmd.go`, `app_loop.go`, `app_hist.go`, `app_out.go` | 명령 탭, 반복문 탭, 기록 탭, 결과 영역(선택·후보) |
| `app_dialog.go`, `app_draw.go` | 미리보기·질문·저장 창, 화면 그리기 도구 |
| `*_test.go` | 단위 시험 |

### 2.2 셸·설치·시험

| 파일 | 역할 |
|---|---|
| `cmdpick.sh` | 래퍼. 실제 위치 옆의 `cmdpick_os8` 실행, `HISTORY_FILE` 결정, 실행 파일이 없으면 한글 오류 |
| `install.sh` | 설치/제거. `PREFIX` 로 위치 변경, 기록 파일은 없을 때만 0666 으로 생성, 교체 파일은 시각이 붙은 백업 |
| `build.sh` | `go vet` 후 정적 빌드 |
| `demo/test.sh` | 임시 폴더에 예제와 nslookup 흉내를 만들어 체험, `--check` 자체 점검 |
| `test/e2e.py` | 가상 터미널로 실제 바이너리를 조작하는 종단 시험 |
| `test/screens.txt` | 화면 예시 |
| `dragtest/` | 터미널이 마우스 끌기를 보내는지 확인하는 작은 도구 (`go.mod` 가 따로 있어 메인 빌드에 들어가지 않음) |

### 2.3 설치 후 파일 위치 (`PREFIX` 기본 `/usr/local`)

```
$PREFIX/bin/cmdpick                          → 링크 → $PREFIX/lib/cmdpick/cmdpick.sh
$PREFIX/lib/cmdpick/cmdpick.sh
$PREFIX/lib/cmdpick/cmdpick_os8
$PREFIX/lib/cmdpick/cmdpick_history.tsv      공용 기록 (0666, 제거해도 남음)
$PREFIX/lib/cmdpick/backup/<날짜-시각>/       바뀐 기존 파일의 복사본
```

## 3. 설계

### 3.1 후보 만들기 (`suggest.go`)

선택에서 후보를 만들고 **모두 실제로 실행**합니다. 추정 후보는 출력에 선택한 글자가 들어 있어야 보이고, "정확한 글자" 후보는 출력이 선택한 글자와 같을 때만 보입니다. 맞는 후보가 없으면 틀린 명령을 보이지 않고 알려 줍니다. 줄 번호를 쓰는 후보에는 "고정 위치" 표시가 붙습니다.

### 3.2 반복문 (`template.go`, `loop.go`)

- `for` 만 만듭니다. `while` 은 만들지 않습니다. 값은 `mapfile` + `for` 로 받아 공백·`*` 가 있는 값도 한 값입니다.
- `{}` 는 따옴표 붙은 변수로 바뀝니다. `{}` 가 작은따옴표 안에 있으면 오류를 내고 만들지 않습니다.
- 로컬 반복문은 항상 `bash` 로 실행하고 `bash -n` 으로 먼저 검사합니다. 원격 반복문은 `ssh host 'bash -s' <<'EOF'` 로 보내 로그인 셸 영향을 없앱니다.
- 호스트 파일: `gossh -w` 로 각 서버에서 실행하는 형태와, 이 서버에서 이름만 값으로 쓰는 형태가 있습니다.

### 3.3 실행과 취소 (`runner.go`)

raw 모드에서는 `Ctrl+C` 가 명령에 가지 않으므로 cmdpick 이 받아 **프로세스 그룹 전체**에 신호를 보냅니다. 원격 서버의 프로세스는 계속될 수 있어 화면이 알려 줍니다. 위험한 명령이 gossh 로 갈 때는 화면을 잠시 닫고 터미널을 gossh 에 넘겨, gossh 가 직접 확인을 묻게 합니다.

### 3.4 기록 (`history.go`)

한 줄 = 시간, 이름, 설명, 대상, 명령(+반복문이면 템플릿과 칸 값). 탭·줄바꿈·역슬래시는 이스케이프해서 여러 줄 반복문도 한 줄에 둡니다. 추가는 `flock` 을 잡고 `O_APPEND` 로 한 번 씁니다. **바이너리는 기록 파일을 만들지 않습니다**(`O_CREATE` 없음): 설치 스크립트가 0666 으로 만듭니다. 모든 사용자가 쓸 수 있으므로 읽는 쪽은 각 줄을 믿지 않고, 제어 문자를 지워 보여 주고, 열기만 하고 실행하지 않습니다.

### 3.5 결정 사항

| 결정 | 이유 |
|---|---|
| Go 표준 라이브러리만, 정적 바이너리 | 폐쇄망 서버에 Go 도 모듈도 없음. `vendor/` 대신 빌드된 바이너리를 같이 둠 |
| toolhub 의 터미널 코드를 복사 | 이미 동작하는 raw 모드·마우스·한글 조합. toolhub 자체는 바꾸지 않음. 끌기(`?1002h`)만 새로 추가 |
| 한 서버는 시스템 `ssh` (`BatchMode`, `ConnectTimeout=10`, `StrictHostKeyChecking=accept-new`) | 암호 요구 없이 오류로 끝남. 처음 보는 서버 키는 등록, 바뀐 키는 거부 |
| 한 서버의 필터는 관리 서버에서, 여러 서버는 각 서버에서 | gossh 가 서버 이름을 줄 앞에 붙이므로 |
| 위험 규칙은 gossh 규칙의 복사 | 같은 판정을 쓰되 놓치는 경우도 같다는 점을 문서에 적음 |
| 래퍼가 `HISTORY_FILE` 을 export | 바이너리는 환경 변수만 읽음. 기본은 래퍼 옆 파일 |
| 설치는 임시 이름으로 먼저 복사한 뒤 `mv` | 도중에 실패해도 기존 설치가 반쯤 바뀌지 않고, 실행 중인 파일도 교체 가능 |
| 제거는 설치한 것만, 기록·백업은 보존 | 기록은 팀의 자산 |

## 4. 어디를 고치나

| 하고 싶은 일 | 볼 파일 |
|---|---|
| 새 반복문 템플릿·조건 | `template.go` (정의), `loop.go` (`buildParts`), `loop_test.go` |
| 후보 규칙 추가 | `suggest.go`, `suggest_test.go` |
| 위험 명령 규칙 | `danger.go` (gossh 와 같게 유지) |
| 키·화면 | `app*.go`, `test/screens.txt` 와 `test/e2e.py` |
| 기록 형식 | `history.go` (이전 줄을 읽을 수 있게 유지) |
| 설치 위치·백업 | `install.sh`, README 1 절, PR_CHECKLIST |
