# toolhub(mn·mnc) 는 어떻게 동작하고, 팀원은 어떻게 쓰나요? {#toolhub-plan}

`mn` 을 입력하면 흩어진 HPC·공통 툴을 한 화면(TUI)에서 보고, 고른 툴 폴더로 **현재 쉘이 바로 이동**합니다. `mnc` 는 화면 없이 목록만 출력하고, `mnc 1` 처럼 번호로 이동합니다.

- 툴 위치는 지금 쓰는 설정 파일 `/etc/dir/dir.conf` 를 고치지 않고 그대로 읽습니다. 기존 mn 스크립트는 설치 때 백업하고 새 `mn` 으로 바꿉니다.
- 추천작업은 같은 폴더의 `recommend.conf` 에 `[툴]` 섹션과 Q·A·D 줄로 적고, 별도 탭에서 봅니다.
- 마우스로 하는 모든 동작을 키보드로도 할 수 있습니다. 번호를 치고 Enter 를 눌러도 이동합니다.
- 키를 누르면 16ms 안에 화면이 바뀌는 것을 목표로 하고, 랩에서 자동으로 측정합니다.

@answer scope="계획 2판(승인 전) · RHEL 8.10 관리서버 · csh/tcsh/bash · 그놈 터미널"
@meta locale=ko
@source plan title="toolhub 계획서 2판 (작업용 영문 원본)" path=계획서.en.md
@source mn title="기존 mn 스크립트 (dir_route 브랜치)" url=https://github.com/qazx2675/myrepo/tree/dir_route

## 파일과 프로그램은 어떻게 연결되나요? {#how-it-works}

@architecture id=th-parts title="mn·mnc 실행 구조"
| role frontend | 사용자 쉘 |
| role backend | 실행 프로그램 |
| role database | 설정·전달 파일 |
| shell | csh alias mn·mnc | frontend |
| wrapper | mn.sh (MN_CONF_FILE="") | backend |
| bin | toolhub_os8 | backend |
| dirconf | dir.conf (기존 양식) | database |
| recconf | recommend.conf | database |
| cdfile | ~/.mn_cd | database |
| shell > wrapper | 실행 |
| wrapper > bin | tui·list 모드 | emphasis |
| bin > dirconf | 툴 목록 읽기 |
| bin > recconf | 추천작업 읽기 |
| bin > cdfile | cd 한 줄 쓰기 |
| cdfile > shell | source 로 이동 | emphasis |

@steps id=th-steps
| s-shell | csh alias mn·mnc | `mn` 은 TUI 모드, `mnc` 는 목록 모드로 `mn.sh` 를 실행합니다. 끝난 뒤 `~/.mn_cd` 를 source 합니다. | th-parts | shell |
| s-wrap | mn.sh (MN_CONF_FILE="") | 빈 변수 `MN_CONF_FILE` 이 비어 있으면 `$MN_CONF`, 그것도 비면 `/etc/dir/dir.conf` 를 씁니다. 실행 전에 `~/.mn_cd` 를 비웁니다. | th-parts | wrapper |
| s-bin | toolhub_os8 | Go 표준 라이브러리로 만든 정적 바이너리입니다. TUI 와 목록 출력을 모두 맡습니다. | th-parts | bin |
| s-dir | dir.conf (기존 양식) | 기존 mn 과 같은 규칙으로 읽습니다. 경로 항목 번호도 같습니다. | th-parts | dirconf |
| s-rec | recommend.conf | `dir.conf` 와 같은 폴더에서 찾습니다. 섹션 이름이 툴 이름이나 경로 마지막 폴더 이름과 같으면 연결합니다. | th-parts | recconf |
| s-cd | ~/.mn_cd | 경로를 고르면 `cd "<경로>"` 한 줄을 씁니다. 프로그램은 부모 쉘 위치를 바꿀 수 없어서 기존 mn 과 같은 방식을 씁니다. | th-parts | cdfile |

## mn 과 mnc 는 무엇이 다른가요? {#cli}

| 명령 | 하는 일 |
| --- | --- |
| `mn` | TUI 를 엽니다. 마우스와 키보드로 고릅니다. |
| `mn 3` | `mnc 3` 과 같습니다. 예전처럼 번호로 바로 이동합니다. |
| `mnc` | TUI 없이 툴 목록만 출력합니다. 기존 `mn -l` 과 같은 모양입니다. |
| `mnc 1` | 1번 경로 항목(툴 폴더)으로 이동합니다. |
| `mnc gossh` | 검색합니다. 경로가 1개만 맞고 다른 항목이 안 맞으면 바로 이동합니다. |
| `mnc -r` | 추천작업이 있는 툴 목록을 출력합니다. |
| `mnc -r gossh 1` | gossh 1번 추천 명령만 출력합니다. 복사용입니다. |
| `mn --no-mouse` | 마우스 없이 엽니다. 마우스 드래그로 글자를 고를 수 있습니다. |

## 첫 화면(툴 목록)은 어떻게 보이나요? {#screen-home}

```text title="툴 목록 화면 (80칸 예시)"
 [ 툴 목록 ]  [ 추천작업 ]                          q 종료  ? 도움말
─────────────────────────────────────────────────────────────────────
 HPC
  - [1] /appl/tools/OS_config_check    os 체크 스크립트
  - [2] /appl/tools/pm_monitor         OS 설치 모니터링 (★추천 3)
 툴사용법
  공통
   - gossh                             gossh -w a "uptime" (★추천 5)
─────────────────────────────────────────────────────────────────────
 [2] /appl/tools/pm_monitor
 OS 설치 모니터링 (설명 여러 줄)
 번호+Enter: 이동   Enter/더블클릭: 이동   r: 추천작업   /: 검색
 [ 이동 ] [ 추천 ]
```

- 목록 모양과 번호는 기존 mn 과 같습니다. 팀원이 이미 아는 화면에서 시작합니다.
- `★추천 N` 은 그 툴에 등록된 추천작업 수입니다.
- 추천작업은 첫 화면에 펼치지 않습니다. 탭이나 `r` 키로 들어갑니다.

## 추천작업 탭은 어떻게 보이나요? {#screen-rec}

```text title="추천작업 화면 (툴마다 탭 하나)"
 [ 툴 목록 ]  [ 추천작업 ]                          q 종료  ? 도움말
─────────────────────────────────────────────────────────────────────
 < gossh >  pm_monitor   setup_check   auto_setup   (목록에 없음) foo
─────────────────────────────────────────────────────────────────────
 1. Q 여러 서버에 같은 명령을 동시에 실행하려면?
 2. Q 서버로 파일을 복사하려면?
─────────────────────────────────────────────────────────────────────
 A  gossh -w a "uptime"
 D  -w 는 호스트 파일, a 는 그룹 이름
 번호+Enter·더블클릭: 명령 출력 후 종료   ←/→: 툴 탭
```

- 툴 탭을 누르면 그 툴의 질문(Q) 목록이 나옵니다.
- 질문을 고르면 아래에 명령(A)과 설명(D)이 보입니다.
- `dir.conf` 에 없는 툴의 섹션도 탭으로 보이고 `(목록에 없음)` 표시가 붙습니다.

## 키보드만으로 다 되나요? {#keys}

| 키 | 동작 |
| --- | --- |
| ↑/↓, j/k | 행을 고릅니다. |
| PgUp/PgDn, g/G | 한 화면씩 넘기거나 맨 위·맨 아래로 갑니다. |
| 번호 + Enter | 툴 목록에서는 그 번호 폴더로 이동합니다. 추천작업에서는 그 번호 명령을 출력합니다. |
| Enter | 고른 행을 실행합니다. |
| Tab | 툴 목록과 추천작업 탭을 오갑니다. |
| ←/→ | 추천작업의 툴 탭을 바꿉니다. |
| `r` | 고른 툴의 추천작업을 엽니다. |
| `/` | 검색합니다. 치는 대로 목록이 줄어듭니다. |
| `q`, Esc | 한 단계 뒤로 갑니다. 첫 화면에서는 끝냅니다. |

마우스는 같은 동작을 클릭으로 합니다. 탭·행·버튼을 누르고, 고른 행을 한 번 더 누르거나 더블클릭하면 실행합니다. 휠로 스크롤합니다.

## 팀원은 어떤 순서로 쓰나요? {#user-flow}

@workflow id=user-flow-wf title="팀원 사용 흐름"
| lane open | 열기 |
| lane pick | 고르기 |
| lane done | 결과 |
| login | 관리서버 로그인 | external | open |
| run | mn 입력 | frontend | open |
| what | 할 일을 아나? | backend | pick |
| list | 툴 목록에서 선택 | backend | pick |
| rec | 추천작업 탭에서 Q 선택 | backend | pick |
| move | 툴 폴더로 이동 | frontend | done |
| cmd | 명령 출력·복사 | frontend | done |
| login > run | |
| run > what | |
| what > list | 예 |
| what > rec | 아니오 |
| list > move | 번호·Enter·클릭 | emphasis |
| rec > cmd | 번호·Enter·클릭 | emphasis |

@steps id=flow-steps
| f-run | mn 입력 | 로그인 쉘(csh)에서 `mn` 만 입력하면 툴 목록 화면이 열립니다. 번호를 이미 알면 `mnc 3` 으로 바로 갑니다. | user-flow-wf | run |
| f-list | 툴 목록에서 선택 | 방향키·번호·클릭으로 행을 고릅니다. `/` 로 이름·설명을 검색합니다. | user-flow-wf | list |
| f-move | 툴 폴더로 이동 | 경로 항목에서 실행하면 화면이 닫히고 쉘이 그 폴더에 있습니다. | user-flow-wf | move |
| f-rec | 추천작업 탭에서 Q 선택 | 어떤 툴을 쓸지 모르면 추천작업 탭에서 상황(Q)을 읽고 고릅니다. | user-flow-wf | rec |
| f-cmd | 명령 출력·복사 | 화면이 닫히고 명령이 터미널에 남습니다. 복사해서 필요한 값만 바꿔 실행합니다. | user-flow-wf | cmd |

## 버벅임과 렉은 어떻게 막고 어떻게 시험하나요? {#speed}

화면을 그리는 방법 네 가지로 막습니다.

- 설정 파일은 시작할 때 한 번만 읽고, 모든 행을 메모리에 둡니다.
- 키가 한꺼번에 들어오면 모두 반영한 뒤 화면을 **한 번만** 그립니다. 휠을 빨리 돌려도 화면이 밀리지 않습니다.
- 화면 전체를 지우지 않고 **바뀐 줄만** 다시 씁니다. 깜빡임이 없고 원격 접속에서도 가볍습니다.
- 아무 입력이 없으면 아무것도 하지 않습니다. 대기 중 CPU 와 출력은 0 입니다.
- Esc 키만은 방향키 신호의 시작과 구별하려고 25ms 를 기다립니다. 그래서 Esc 목표는 50ms 입니다.

| 측정 항목 | 목표 |
| --- | --- |
| 시작 후 첫 화면 | 100ms 이하 |
| 키·클릭 후 화면 완료 (95%) | 16ms 이하 |
| 키·클릭 후 화면 완료 (최대) | 50ms 이하 |
| 1초에 200번 연속 입력 | 밀림 없음, 마지막 입력 후 50ms 안에 완료 |
| ↓ 한 번에 보내는 양 | 바뀐 줄만, 2KB 이하 |
| 10초 대기 | 출력 0바이트, CPU 1% 이하 |

@callout level=note title="시험 방법"
랩 .60 에서 큰 시험 데이터(툴 1000개, 추천 50툴×20개)로 가상 터미널(pty)에 키와 클릭을 넣고 화면 완료 시각을 잽니다.
측정할 때만 켜는 표시(`MN_FRAME_MARK=1`)로 화면 한 장이 끝난 시점을 찾습니다. 목표 하나라도 못 넘으면 제작 완료가 아닙니다.
.58 에서 ssh 로 접속한 경우도 재서 참고 수치로 보고합니다.

## 마우스는 정말 되나요? {#mouse}

| 항목 | 내용 |
| --- | --- |
| 방식 | 터미널 마우스 보고(`ESC[?1000h`, SGR `ESC[?1006h`)를 켭니다. 그놈 터미널이 지원합니다. |
| 한글 폭 | 한글은 2칸으로 계산해 클릭 위치를 맞춥니다. pm_monitor 의 폭 계산 코드를 재사용합니다. |
| 복사 | 마우스 보고가 켜져 있으면 일반 드래그가 막힙니다. Shift+드래그로 복사합니다. |
| tmux·screen | 설정(`set -g mouse on`)에 따라 클릭이 안 올 수 있습니다. 키보드는 항상 됩니다. |
| 종료 | 정상 종료, 오류, Ctrl+C, 강제 종료 신호 때 모두 마우스 모드와 화면을 되돌립니다. |

## 설정 파일은 어떻게 적나요? {#config}

```text title="/etc/dir/dir.conf (기존 양식 그대로)"
[HPC]
/appl/tools/pm_monitor | OS 설치 모니터링
[툴사용법/공통]
gossh | gossh -w a "uptime" 처럼 사용
```

```text title="/etc/dir/recommend.conf (새 파일)"
[gossh]
Q 여러 서버에 같은 명령을 동시에 실행하려면?
A gossh -w a "uptime"
D -w 는 호스트 파일, a 는 그룹 이름

Q 서버로 파일을 복사하려면?
A gossh -w a -c /tmp/x.sh /tmp/
```

- `[gossh]` 는 `dir.conf` 의 `gossh` 항목과 연결됩니다. 경로 항목은 마지막 폴더 이름(`pm_monitor`)으로 연결됩니다.
- `A` 줄이 여러 개면 여러 줄 명령이 됩니다. 규칙에 맞지 않는 줄은 건너뛰고 줄 번호를 경고로 보여 줍니다.
- 위 명령은 계획서용 예시입니다. 실제 내용은 제작 때 gossh README 의 옵션으로 채웁니다.

## 설치하면 기존 mn 은 어떻게 되나요? {#install}

- 처음 설치할 때 `install.sh` 가 기존 `/usr/local/bin/mn`, `mn-restore`, `/etc/profile.d/mn.csh`·`mn.sh` 를 `backup-orig/` 로 옮깁니다. 다시 설치하거나 업그레이드해도 이 백업은 그대로입니다.
- 같은 이름의 새 `mn.csh`·`mn.sh` 가 `mn` 과 `mnc` 를 등록합니다. 예전 mn 과 새 mn 이 동시에 응답하지 않습니다.
- `dir.conf` 는 건드리지 않습니다. 기존 `mn add`·`mn edit` 는 없어지므로 설정은 편집기로 고칩니다.
- 설치 전에 열려 있던 쉘은 다시 로그인하거나 `source /etc/profile.d/mn.csh` 를 해야 새 mn 이 됩니다.
- 원복: `install.sh --uninstall` 이 새 파일을 지우고 `backup-orig/` 의 기존 mn 을 되돌립니다.

## 데모는 어떻게 시험하나요? {#demo}

```bash title="랩 .60 에서 실행"
bash /tmp/test.sh          # 데모 tcsh 를 엽니다. mn 또는 mnc 입력
bash /tmp/test.sh big      # 큰 데이터(툴 1000개)로 열어 속도를 느껴 봅니다
bash /tmp/test.sh auto     # 자동 점검과 속도 측정, 항목별 PASS/FAIL
bash /tmp/test.sh clean    # /tmp/toolhub_demo 를 지웁니다
```

- 데모는 `/tmp/toolhub_demo` 안에서만 동작하고, 설치된 mn 은 건드리지 않습니다.
- 데모 쉘을 끝내려면 `exit` 를 입력합니다. 원복: `bash /tmp/test.sh clean` 다음에 `rm -f /tmp/test.sh`.

## 승인 전에 무엇을 확인하면 되나요? {#review}

- [ ] 툴 목록·추천작업 화면 모양과 키 배치가 원하는 모습인가
- [ ] `mn` 에 인자를 주면 `mnc` 처럼 동작(`mn 3` → 이동)하는 것이 괜찮은가
- [ ] 기존 `mn add`·`mn edit`·`mn-restore` 를 없애도 되는가
- [ ] 클릭 규칙: 이미 선택된 행을 한 번 더 누르면 실행하는 방식이 괜찮은가
- [ ] 속도 목표(키 후 16ms, 최대 50ms)가 충분한가
- [ ] 제작 때 Go CLI 참고 스킬 `samber/cc-skills-golang@golang-cli` (43K 설치)를 설치할 것인가
