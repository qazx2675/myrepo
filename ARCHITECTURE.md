# ARCHITECTURE

toolhub(`mn` = TUI, `mnc` = 목록만)의 구조입니다. 무엇을 바꾸려면 어느 파일을 보면 되는지 찾는 용도입니다.

## 1. 구성 요소와 흐름

```
사용자 (csh/tcsh/bash)
  │  mn / mnc
  ▼
셸 훅  /etc/profile.d/mn.csh | mn.sh      (별칭 또는 함수)
  │  bash /usr/local/lib/toolhub/mn.sh <tui|list> [인자...] ; source $HOME/.mn_cd
  ▼
mn.sh (bash 래퍼)
  │  설정 경로 결정, ~/.mn_cd 비우기
  │  toolhub_os8 --conf <dir.conf> --rec <recommend.conf> --cd-file ~/.mn_cd --mode <tui|list> [인자...]
  ▼
toolhub_os8 (Go 바이너리)
  ├─ dir.conf 읽기        (/etc/dir/dir.conf, 읽기 전용)
  ├─ recommend.conf 읽기  (dir.conf 와 같은 폴더)
  ├─ list 모드 / 인자 있음 → 목록·검색·번호 이동·-r 출력 (TUI 없음)
  └─ tui 모드, 인자 없음, 입출력이 터미널 → TUI
        │  이동할 때 ~/.mn_cd 에 한 줄 기록:  cd "<경로>"
        ▼
셸 훅이 ~/.mn_cd 를 source → 현재 셸의 폴더가 바뀜
```

핵심 규칙:

1. 설정 파일은 읽기만 합니다. `dir.conf` 는 절대 바꾸지 않습니다.
2. 자식 프로세스는 부모 셸의 폴더를 바꿀 수 없습니다. 그래서 `~/.mn_cd` 파일을 거칩니다(3.3).
3. 추천 작업의 명령은 실행하지 않고 출력만 합니다.

## 2. 파일별 역할

### 2.1 Go 소스 (모두 `package main`, 표준 라이브러리만)

| 파일 | 역할 |
|---|---|
| `main.go` | 진입점. 앞쪽 플래그(`--conf --rec --cd-file --mode --no-mouse --hangul-key`) 해석, 설정 경로 기본값, 설정 읽기, TUI 또는 목록 분기, 종료 코드 |
| `model.go` | 데이터 형식: `Item`(항목), `Conf`(dir.conf), 구역 문자열, 경로 번호 조회 |
| `conf.go` | `dir.conf` 해석. 예전 `mn` 의 `parse_conf` 와 같은 규칙(CR 제거, 이어진 줄, 구역, `~`, 경로 번호) |
| `rec.go` | 추천 목록 해석(`[도구]`, `K`/`O`/`Q`/`A`/`D`), 내장 목록 위에 `recommend.conf` 합치기(`mergeRec`), `dir.conf` 항목 연결 |
| `recdefault.go`, `recommend.default.conf` | 내장 추천 목록. `//go:embed` 로 바이너리에 들어감(`defaultRec`). 목록을 고치면 다시 빌드해 바이너리를 커밋 |
| `search.go` | 질문 검색 엔진. 질문 정규화(`N대` → 여러서버), 낱말 뽑기(영문 낱말, 한글 두 글자 묶음), 필드 무게·idf 점수(`buildQIndex`, `Search`), 명령의 옵션 찾기(`taskOpts`, `commandWords`) |
| `recsearch.go` | 추천작업 화면 2번째 줄 검색창: 입력마다 검색, 결과 선택·실행 |
| `hangul.go` | 두벌식 자판 → 한글 조합(초·중·종성, 쌍자음, 겹모음, 겹받침, 받침 넘김, 자모 단위 지우기) |
| `searchbox.go` | 검색창 입력 상자: 한/영 모드, 조합 중 글자, 붙여넣기, `검색[한]:`/`검색[영]:` 표시 |
| `hotkey.go` | 한/영 전환 키 해석(`--hangul-key`, `MN_HANGUL_KEY`; f2~f9, ctrl-space, ctrl-영문자) |
| `cli.go` | 목록 모드: 목록 출력(`showEntries`), 번호 이동, 검색, `-r` 출력, 도움말. 예전 `mn` 출력과 같게 유지 |
| `stats.go` | 사용 횟수: `mn_stats.log` 에 이동 한 줄 추가(`RecordMove`, 파일은 만들지 않음), 끝 4MB 읽기(`LoadStats`), 순위(`Top`) |
| `cd.go` | `~/.mn_cd` 에 `cd "<경로>"` 기록. 안전하지 않은 문자 거부 |
| `tui.go` | TUI 상태(탭, 선택, 필터, 숫자 입력)와 행 동작, 화면 그리기 |
| `input.go` | 입력 바이트 해석: 키, 방향키 시퀀스, 나뉘어 들어온 시퀀스 합치기, 단독 Esc(25 ms) |
| `mouse.go` | SGR 마우스 이벤트 해석, 히트 테스트(탭, 행, 버튼), 더블클릭(400 ms) |
| `screen.go` | 프레임 버퍼와 줄 비교: 바뀐 줄만 모아 `write` 한 번으로 보냄 |
| `width.go` | 표시 폭 계산(한글 등 넓은 문자 2열), 자르기·채우기 |
| `tty_linux.go` | 터미널 raw 모드(TCGETS/TCSETS), 창 크기(TIOCGWINSZ), SIGWINCH |
| `tty_other.go` | Linux 가 아닌 환경용 빈 구현(빌드가 깨지지 않게) |
| `*_test.go`, `testdata/` | 단위 시험과 시험용 설정 파일 |

> `tui.go` `input.go` `mouse.go` `screen.go` `width.go` `tty_*.go` 는 pm_monitor 의 터미널 코드(`tty_linux.go`, `render.go`의 `runeWidth` 등, `tui.go` 의 `parseKeys`)를 **복사**해 온 것입니다. 프로젝트 사이에서 import 하지 않습니다. `parseKeys` 는 덜 들어온 시퀀스를 버리므로 복사본에서 합치도록 바꿨습니다.

### 2.2 셸·설치·시험

| 파일 | 역할 |
|---|---|
| `mn.sh` | bash 래퍼. `MN_CONF_FILE=""` 변수, 심볼릭 링크를 따라 자기 폴더 찾기, `~/.mn_cd` 비우기(umask 077), 바이너리 실행 후 종료 코드 그대로 반환 |
| `profile.d/mn.csh`, `profile.d/mn.sh` | `mn`, `mnc` 정의. 첫 줄 `# toolhub-hook` 표시로 예전 훅과 구분 |
| `install.sh` | 설치와 `--uninstall`. 예전 `mn` 파일을 `backup-orig/{bin,profile.d}` 로 보관·복원. 시험용 `INSTALL_*` 변수 |
| `build.sh` | 빌드 호스트에서 `go vet`, `go test`, `go build -trimpath` → `toolhub_os8` (Go 1.26.5 확인) |
| `recommend.conf.sample` | 현장 추가용 `recommend.conf` 형식 안내(전부 주석). 설치할 때 `/etc/dir/recommend.conf` 가 없으면 복사 |
| `test/parity.sh` | 예전 `mn` 과 출력·종료 코드·cd 파일 비교 |
| `test/install_test.sh` | 임시 폴더에서 설치·재설치·제거·복원 시험 |
| `test/perf_check.py`, `test/gen_big.sh` | 속도 시험, 큰 시험 데이터 만들기 |
| `demo/test.sh` | 랩 .60 데모(`/tmp/test.sh` 로 복사해 실행). `auto` = 통합 점검 + 속도 시험 |
| `demo/make_bundle.sh` | .58 에서 빌드·시험 후 `/tmp/test.sh` + `/tmp/toolhub_demo` 묶음(tar) 생성 |
| `test/integ_check.py` | 통합 점검(동등성, csh/tcsh/bash 이동, PTY 키보드·마우스, 터미널 복원, `-r`) |
| `test/pty_smoke.py` | TUI 빠른 PTY 점검(종료 경로·복원 순서) |
| `test/oldmn/` | 비교용 예전 `mn` 사본과 샘플 `dir.conf` |

### 2.3 설치 후 파일 위치

| 위치 | 내용 |
|---|---|
| `/usr/local/lib/toolhub/mn.sh`, `toolhub_os8` | 래퍼, 바이너리 |
| `/usr/local/lib/toolhub/backup-orig/bin/`, `profile.d/` | 예전 `mn`, `mn-restore`, `mn.csh`, `mn.sh` |
| `/etc/profile.d/mn.csh`, `mn.sh` | toolhub 훅 |
| `/etc/dir/dir.conf` | 도구 목록(기존, 변경 없음) |
| `/etc/dir/recommend.conf` | 추천 작업 |
| `$HOME/.mn_cd` | 이동 줄(실행할 때마다 비워짐, 모드 0600) |

## 3. 설계

### 3.1 화면 갱신과 속도 (계획서 9 절)

목표는 키 입력이나 클릭에 끊김·깜빡임·쌓이는 지연이 없는 것입니다.

1. **한 번 읽기**: 시작할 때 두 설정 파일을 읽고 해석해 모든 행, 표시 폭, 검색용 소문자 텍스트를 메모리에 둡니다. 이후 파일을 읽지 않습니다. 검색도 메모리 필터입니다.
2. **입력 묶음 처리**: 입력은 고루틴 하나가 읽습니다. 한 번 읽을 때 준비된 바이트를 모두 가져와 모든 이벤트를 적용한 뒤 프레임을 **한 번만** 그립니다. 키·휠이 몰려도 프레임이 쌓이지 않습니다.
3. **줄 비교**: 프레임은 메모리 버퍼에 그리고, 이전 프레임의 줄과 비교해 **바뀐 줄만** 커서 이동 + 줄 끝까지 지우기와 함께 씁니다. 전체 화면 지우기를 쓰지 않으므로 깜빡이지 않습니다. 바뀐 줄이 없으면 아무것도 쓰지 않습니다. 보내는 건 `write` 한 번입니다.
4. **유휴 0**: 입력이 없으면 읽기에서 막혀 기다립니다. 타이머와 폴링이 없습니다.
5. **크기 변경**: SIGWINCH 를 받으면 새 크기를 읽고 전체 화면을 한 번 그립니다.
6. **Esc 처리**: ESC 는 키이면서 방향키·마우스 시퀀스의 첫 바이트입니다. 읽기 끝에 ESC 만 있으면 25 ms 타이머를 시작하고, 그 안에 바이트가 없으면 Esc 키로 봅니다. 바이트가 오면 앞 시퀀스와 합칩니다(ssh 에서 시퀀스가 둘로 나뉘어 들어오는 경우). 이 타이머가 유일한 타이머입니다.
7. **측정 장치**: 환경 변수 `MN_FRAME_MARK=1` 이면 입력 묶음을 처리할 때마다(바뀐 줄이 없어도) `ESC]9999;<번호>BEL` 을 씁니다. 터미널은 모르는 OSC 를 무시합니다. 변수가 없으면 쓰지 않습니다. 성능 시험(`test/perf_check.py`)이 이 표식으로 프레임 끝을 찾습니다.

속도 목표(.60 에서 측정):

| 측정 항목 | 목표 |
|---|---|
| 시작 → 첫 전체 프레임 | ≤ 100 ms |
| 키·클릭 → 프레임 완료 p95 / 최대 | ≤ 16 ms / ≤ 50 ms |
| Esc 키 → 프레임 완료(25 ms 대기 포함) | ≤ 50 ms |
| 1초에 키·휠 200회 | 마지막 입력 후 50 ms 이내에 마지막 프레임 |
| 창 안에서 ↓ 한 칸의 출력 | ≤ 2 KB (바뀐 줄만) |
| 목록이 스크롤되는 ↓ (120x50) | ≤ 6 KB (목록 행과 상세 영역) |
| 10초 유휴 | 0 바이트 기록, CPU ≤ 1 % |
| 1000행 전체 프레임 Go 벤치마크 | ≤ 1 ms |

### 3.2 터미널 복원

시작할 때 대체 화면과 마우스 보고를 켭니다: `ESC[?1049h ESC[?1000h ESC[?1006h`. 마우스 이벤트는 SGR 형식 `ESC[<b;x;yM`(누름) / `m`(뗌)이며 버튼 64/65 는 휠입니다.

종료할 때는 raw 모드, 마우스 모드, 대체 화면을 모두 끕니다(`ESC[?1006l ESC[?1000l ESC[?1049l`). 복원 경로는 정상 종료, 오류, 패닉(지연된 recover), SIGINT, SIGTERM, SIGHUP 모두입니다. `kill -9` 처럼 막을 수 없는 종료만 복원되지 않으며, 그때는 `reset` 을 입력합니다.

마우스 모드가 켜져 있어도 GNOME Terminal 에서는 Shift+드래그로 글자를 선택해 복사할 수 있습니다. 히트 테스트는 표시 폭을 쓰므로 한글(2열)도 정확히 맞습니다.

### 3.3 왜 `~/.mn_cd` 파일인가

프로그램은 부모 셸의 현재 폴더를 바꿀 수 없습니다. 예전 `mn` 이 이미 쓰던 방식을 그대로 이어서 호환을 유지합니다.

- 프로그램이 `cd "<경로>"` 한 줄을 `~/.mn_cd` 에 씁니다. 경로에 `"` `` ` `` `$` `\` 줄바꿈이 있으면 거부합니다(source 할 때 명령으로 해석될 수 있기 때문). 폴더가 있는지는 확인하지 않습니다(`cd` 오류는 셸이 보여 줍니다).
- 별칭/함수가 프로그램이 끝난 직후 그 파일을 `source` 합니다.
- `mn.sh` 가 실행할 때마다 먼저 파일을 비웁니다. 그래서 프로그램이 오류로 끝나거나 이동하지 않아도 예전 `cd` 가 다시 실행되지 않습니다.

csh 에서는 `alias mn 'bash .../mn.sh tui \!* ; source $HOME/.mn_cd'` 형태입니다.

### 3.4 결정 사항

| 결정 | 이유 |
|---|---|
| 표준 라이브러리 TUI (bubbletea 사용 안 함) | 폐쇄망에서 외부 모듈 없이 빌드·배포. 정적 바이너리 하나. 렌더 루프가 작아 속도를 직접 통제. 비용은 마우스 해석·히트 테스트 직접 구현(약 150줄) |
| `dir.conf` 를 예전 `mn` 과 같은 규칙으로 해석 | 기존 파일을 고치지 않고 그대로 사용. 경로 번호가 예전 `mn` 과 같아야 함(`test/parity.sh` 로 검증) |
| `recommend.conf` 를 별도 파일로 | `dir.conf` 형식을 건드리지 않음. 같은 폴더에 둠 |
| `mn.sh` 래퍼 + Go 바이너리 짝 | 프로젝트 규칙(bash 와 Go 는 짝). 설정 경로를 빈 변수 하나 `MN_CONF_FILE` 로 고정 가능 |
| 예전 `mn` 을 지우지 않고 `backup-orig/` 로 이동 | 언제든 `install.sh --uninstall` 로 되돌림. 재설치 때는 백업을 건드리지 않음 |
| 훅 파일 이름을 예전과 같게 | 설치만으로 예전 훅이 대체됨. `# toolhub-hook` 표시로 toolhub 파일을 구분 |
| `mn <인자>` 가 `mnc` 와 같음 | 예전 습관(`mn 3`)이 그대로 동작 |
| 추천 명령은 출력만 | 실행은 사용자가 확인한 뒤 직접 |
| Go 1.20 호환(`go.mod` 의 `go 1.20`) | 빌드는 1.26.5 로 하되 문법·API 는 1.20 수준 유지 |
| 바이너리 `toolhub_os8` 커밋, `vendor/` 없음 | 폐쇄망에 Go 가 없음. 외부 모듈이 없어 vendor 도 필요 없음 |
| os6 용은 만들지 않음 | 대상은 RHEL 8.10 |
| 질문 검색은 AI 없이 낱말 점수 | 폐쇄망·외부 모듈 금지. 한글 두 글자 묶음으로 조사·어미가 달라도 맞고(설정파일을 → 설정·정파·파일), 필드 무게로 도구 이름·K 가 설명보다 앞섬. 못 찾는 질문은 K 낱말을 더해 고침(시험 문장 자체를 넣지 않음) |
| 추천 목록을 바이너리에 내장(`go:embed`) + 파일 합치기 | 배포 브랜치 바이너리만으로 보임. 현장 파일은 같은 Q 로 덮어쓰거나 더함. 예전 샘플의 Q 글을 그대로 둬 예전 `recommend.conf` 와 겹치지 않음 |
| 옵션 설명은 명령에 나온 옵션만 | 따옴표 안, `|`·`>`·`&`·`;` 뒤는 옵션이 아님(`"yum -y"`, `sort -u`). 명령이 다른 도구(gossh)면 그 도구의 `O` 를 씀 |
| 검색창 전용 두벌식 조합 | GNOME Terminal 에서 Shift+Space 한/영 전환이 안 되는 서버용. 입력기(ibus) 설정을 바꾸지 않음. Shift+Space 는 터미널이 공백과 같은 바이트로 보내 구분 불가 → F2 기본, 키는 변수로 |

## 4. 어디를 고치나

| 하고 싶은 일 | 볼 파일 |
|---|---|
| `dir.conf` 해석 규칙 | `conf.go`(+ `conf_test.go`, `testdata/`) |
| 추천 작업 형식·연결 규칙 | `rec.go` |
| 내장 추천 작업 내용 | `recommend.default.conf`(+ `catalog_test.go`: 옵션 설명 누락, 작업 수, 예시 질문 순위) |
| 질문 검색 순위·옵션 찾기 | `search.go`(+ `search_test.go`), 화면은 `recsearch.go` |
| 한글 입력·전환 키 | `hangul.go`, `searchbox.go`, `hotkey.go` |
| `mnc` 출력 형식, 검색, 도움말 | `cli.go`(+ `test/parity.sh` 로 예전 `mn` 과 비교) |
| TUI 키·행 동작 | `tui.go`, `input.go` |
| 마우스 | `mouse.go` |
| 깜빡임·속도 | `screen.go`, 3.1 |
| 한글 폭 | `width.go` |
| 자주 검색됨 칸·기록 | `stats.go`(+ `stats_test.go`), 화면은 `tui.go` 의 `listLines` |
| 이동 파일 | `cd.go`, `mn.sh`, `profile.d/*` |
| 설치·복원 | `install.sh`(+ `test/install_test.sh`) |
