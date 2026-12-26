# ARCHITECTURE

cmdpick v0.3 의 구조입니다. 무엇을 바꾸려면 어느 파일을 보면 되는지 찾는 용도입니다.

## 1. 구성 요소와 흐름

```
사용자 (csh/tcsh/bash, 또는 gosh)
  │  cmdpick ['명령']
  ▼
cmdpick (gosh 번들: <GOSH_HOME>/bin/cmdpick) 또는 $PREFIX/bin/cmdpick → cmdpick.sh → cmdpick_os8
  │  /dev/tty 에 화면을 그림
  ├─ capture      명령 실행 (bash -c) → 파이프로 읽기 → 화면용으로 정리
  │               또는 명령 칸이 비었을 때 붙여넣은 글 (Capture.Pasted)
  ├─ select/doc   화면 칸 ↔ 바이트 위치, 드래그·Ctrl+드래그·키보드 선택 → 선택한 글자
  ├─ suggest      선택 → 필터 후보 → 원본 바이트로 실제 실행해 검증 → 후보 최대 6개
  └─ runner       위험한 명령 확인(서버 이름 입력), 실행·취소
  ▼
후보에서 Enter → inject: 셸 입력줄에 명령을 넣음 (실행 안 함)
  ├─ gosh 안 (GOSH_PID): $GOSH_RUN(없으면 /tmp)/gosh_pick_<uid>_<gosh pid> (0600, O_EXCL) → gosh 가 다음 프롬프트 입력줄에
  └─ gosh 밖: TIOCSTI (에코 끄고), 붙여넣은 글이면 Ctrl+A 로 커서 맨 앞 (tcsh·bash)
     막히면 표준 출력에 명령을 출력
```

- 명령은 **터미널 없이 파이프로** 실행합니다. 캡처한 출력이 실제 파이프라인(`명령 | awk ...`)에 들어가는 입력과 같습니다.
- 후보 필터는 화면용으로 정리한 글이 아니라 **원본 바이트**로 실행해서 검증합니다. 붙여넣은 글도 같은 방법입니다.

## 2. 파일별 역할

### 2.1 Go 소스 (모두 `package main`, 표준 라이브러리만)

| 파일 | 역할 |
|---|---|
| `main.go` | 명령줄(인자 0~1개, `-h`), `/dev/tty` 열기, 끝에 입력줄에 넣기 |
| `inject.go`, `inject_linux.go` | 고른 명령을 셸 입력줄에 넣기 (gosh 파일 / TIOCSTI), 커서 맨 앞 |
| `types.go` | 함께 쓰는 자료형 (Capture, Selection, Candidate) |
| `quote.go`, `quote_tcsh.go` | 셸 따옴표 (bash 와 tcsh 가 같게 읽는 따옴표, `!` 처리) |
| `pipe.go` | 명령과 필터 잇기 (`group`, `pipeTo`) |
| `capture.go` | 명령 실행(60초·5MB 제한), 색 코드·제어 문자 제거 |
| `doc.go`, `width.go` | 화면 칸 ↔ 바이트 위치(탭, 한글 2칸), 글자 너비 |
| `select.go` | 드래그/키보드 선택 만들기, 영역 더하기, 선택한 글자 얻기 |
| `suggest.go` | 후보 규칙(필드, 구분자, 값으로 줄 찾기, 위치), 후보 검증 |
| `suggest_part.go` | 필드 전체로 안 되는 선택의 규칙(단위 뺀 숫자, IP 자리, 괄호, 키=값, 확장자, 이들을 섞은 영역), 비슷한 명령 |
| `danger.go` | 위험한 명령 판정 (gossh `danger.go` 규칙의 복사 + 셸 낱말 처리) |
| `runner.go` | 위험 확인, 실행·취소(프로세스 그룹) |
| `screen.go`, `tty_linux.go`, `tty_other.go` | 터미널 열기·복원, raw 모드, 마우스 모드(`?1002h` 끌기), 줄 단위 갱신 |
| `input.go`, `mouse.go`, `hotkey.go` | 키·마우스(Ctrl 비트 포함)·붙여넣기 이벤트, 한/영 전환 키 |
| `textfield.go`, `hangul.go` | 한 줄 입력칸, 두벌식 한글 조합(toolhub 에서 복사) |
| `app.go` | 상태, 이벤트 루프, 포커스, 키 |
| `app_cmd.go`, `app_out.go` | 명령 칸과 붙여넣기, 결과 영역(선택·후보·Enter, R = gossh·pdsh 용 한 단어 `remoteText`, 안은 따옴표 없이 `bareRemote`(quote.go)) |
| `app_dialog.go`, `app_draw.go` | 위험 확인 창, 화면 그리기 도구 |
| `*_test.go` | 단위 시험 |

### 2.2 셸·설치·시험

| 파일 | 역할 |
|---|---|
| `cmdpick.sh` | 래퍼. 실제 위치 옆의 `cmdpick_os8` 실행, 없으면 한글 오류 |
| `install.sh` | 설치/제거. `PREFIX` 로 위치 변경, 교체 파일은 시각이 붙은 백업 |
| `build.sh` | `go vet` 후 정적 빌드 |
| `demo/test.sh` | 임시 폴더에 예제와 nslookup 흉내를 만들어 체험, `--check` 자체 점검 |
| `test/e2e.py` | tcsh(와 gosh) 안에서 실제 바이너리를 조작하는 종단 시험 (pyte) |
| `dragtest/` | 터미널이 마우스 끌기를 보내는지 확인하는 작은 도구 |

## 3. 설계

### 3.1 후보 만들기 (`suggest.go`)

선택에서 후보를 만들고 **모두 실제로 실행**합니다. 추정 후보는 출력에 선택한 글자가 들어 있어야 보이고, "정확한 텍스트" 후보는 출력이 선택한 글자와 같을 때만 보입니다. 규칙은 다음 순서이고, 앞에서 찾으면 뒤는 쓰지 않습니다.

1. `suggest.go`: 필드 전체와 구분자 조각 (v0.2 와 같은 결과). 키가 줄마다 다른 자리에 있으면 `키=값` 명령을 맨 앞에 더함
2. `suggest_part.go` `parts`: 필드의 일부. 고른 줄만 뽑는 명령(`NR==n`)이 선택과 똑같이 나와야 그 규칙을 씀
3. `fallback`, `perLine`, `partPerLine`: 글자 위치, 줄마다 다른 규칙
4. `similar`: 딱 맞는 명령이 없을 때만. `Candidate.Similar` 와 `비슷함:` 표시가 붙고, 출력에 선택한 글자가 들어 있어야 함

2 번에서 열 전체 명령은 모든 줄의 모양을 보고 `{…}`, `NR>1{…}`, `모양 조건{…}` 중 하나를 고릅니다. Go 로 먼저 맞춰 보지만 화면에 나오는 것은 항상 실제 awk 로 실행한 결과입니다.

### 3.2 입력줄에 넣기 (`inject.go`)

- 실행하지 않고 넣기만 합니다. 사용자가 셸에서 읽고 Enter 를 누릅니다.
- gosh 안: gosh 가 입력을 맡으므로 TIOCSTI 를 쓰면 하위 셸 입력 대기열에 들어가 gosh 편집기와 어긋납니다. 그래서 파일로 넘기고 gosh 가 다음 프롬프트에서 편집기에 넣습니다. 파일은 지우고 `O_EXCL|O_NOFOLLOW` 0600 으로 새로 만들고, gosh 는 본인 소유의 일반 파일만 읽습니다.
- gosh 밖: TIOCSTI 동안 에코를 꺼서 글자가 두 번 보이지 않게 합니다. 셸이 읽을 때 직접 그립니다.

### 3.3 결정 사항

| 결정 | 이유 |
|---|---|
| Go 표준 라이브러리만, 정적 바이너리 | 폐쇄망 서버에 Go 도 모듈도 없음 |
| v0.2 에서 반복문·기록·여러 서버·원격 실행을 뺌 | 사용자와 정한 간소화 시안: 드래그로 명령 받기와 입력줄에 넣기만 |
| Enter 는 실행하지 않음 | 입력줄에서 한 번 더 확인하고 고쳐 쓸 수 있게 |
| 위험 규칙은 gossh 규칙의 복사 | 같은 판정을 쓰되 놓치는 경우도 같다는 점을 문서에 적음 |
